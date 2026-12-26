//! Local surfaces. Keep disk state, SQLite projections and the reader's
//! privacy boundary under one writer. Call the runtime only after commit.
use crate::store::{Store, now};
use anyhow::{Result, bail, ensure};
use files::Dir;
use rusqlite::{Connection, OptionalExtension, params};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::{
    collections::{HashMap, HashSet},
    future::Future,
    pin::Pin,
    sync::Arc,
};

mod board;
mod decisions;
mod files;
mod followup;
mod goals;
mod mcp;
mod projects;
mod publish;
mod reader;
mod validate;
mod xml;
pub use mcp::start_mcp;
mod interactions;
mod transport;
pub(crate) use transport::html;
pub use transport::router;
#[cfg(test)]
mod tests;

pub(crate) type Handler =
    Arc<dyn Fn(Value) -> Pin<Box<dyn Future<Output = Result<bool>> + Send>> + Send + Sync>;
impl Store {
    pub fn set_surface_handler<F, T>(&self, handler: F)
    where
        F: Fn(Value) -> T + Send + Sync + 'static,
        T: Future<Output = Result<bool>> + Send + 'static,
    {
        *self.handler.write() = Some(Arc::new(move |v| Box::pin(handler(v))));
    }
    fn surface<T>(&self, op: impl FnOnce(&mut View<'_>) -> Result<T>) -> Result<T> {
        let mut events = Vec::new();
        let value = self.write(|db| {
            let mut view = View {
                store: self,
                db,
                events: &mut events,
            };
            let result = op(&mut view)?;
            // Publish after commit so a listener can never see a rolled-back
            // revision. A process restart forces subscribers to reload.
            let mut q = db.prepare(
                "SELECT target,revision FROM surface_outbox e WHERE e.kind='goal' AND EXISTS (SELECT 1 FROM board_heads h WHERE h.goal_id=e.target AND h.owner='local') ORDER BY seq",
            )?;
            let mut rows = q.query([])?;
            while let Some(row) = rows.next()? {
                let (id, rev): (String, i64) = (row.get(0)?, row.get(1)?);
                view.notify("goal", &id, "goal.updated", rev);
            }
            if !view.events.is_empty() {
                db.execute("DELETE FROM surface_outbox WHERE kind='goal' AND EXISTS (SELECT 1 FROM board_heads h WHERE h.goal_id=surface_outbox.target AND h.owner='local')", [])?;
            }
            let mut queued=db.prepare("SELECT target,revision FROM surface_outbox WHERE kind='story' ORDER BY seq")?;
            let mut stories=queued.query([])?;
            let mut drained=false;
            while let Some(row)=stories.next()?{
                let id:String=row.get(0)?;
                match reader::check(db,&id){
                    Ok(())=>view.notify("post",&id,"feed.updated",row.get(1)?),
                    Err(e) if is_missing(&e)=>(),
                    Err(e)=>return Err(e)
                }
                drained=true;
            }
            if drained {db.execute("DELETE FROM surface_outbox WHERE kind='story'",[])?;}
            Ok(result)
        })?;
        for event in events {
            let _ = self.updates.send(event);
        }
        Ok(value)
    }
}
struct View<'a> {
    store: &'a Store,
    db: &'a Connection,
    events: &'a mut Vec<Value>,
}
#[derive(Debug)]
enum Problem {
    Invalid,
    Conflict,
    Missing,
}
use Problem::*;
impl std::fmt::Display for Problem {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(match self {
            Invalid => "invalid surface",
            Conflict => "surface conflict",
            Missing => "surface or asset not found",
        })
    }
}
impl std::error::Error for Problem {}
fn is_missing(e: &anyhow::Error) -> bool {
    matches!(e.downcast_ref::<Problem>(), Some(Missing))
}
fn valid_id(id: &str) -> bool {
    (1..=128).contains(&id.len())
        && id.as_bytes()[0].is_ascii_alphanumeric()
        && id
            .bytes()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, b'-' | b'_'))
}
fn s<'a>(v: &'a Value, key: &str) -> &'a str {
    v[key].as_str().unwrap_or("")
}
fn num(v: &Value, key: &str) -> i64 {
    v[key].as_i64().unwrap_or_default()
}
fn items(v: &Value) -> &[Value] {
    v.as_array().map(Vec::as_slice).unwrap_or_default()
}
fn array<'a>(v: &'a mut Value, key: &str) -> Result<&'a mut Vec<Value>> {
    ensure!(v.is_object(), Invalid);
    if v[key].is_null() {
        v[key] = json!([])
    }
    v[key].as_array_mut().ok_or(Invalid.into())
}
fn remove(v: &mut Value, key: &str) {
    if let Some(o) = v.as_object_mut() {
        o.remove(key);
    }
}
fn decode<T: serde::de::DeserializeOwned>(bytes: &[u8]) -> Result<T> {
    Ok(serde_json::from_slice(bytes).map_err(|_| Invalid)?)
}
fn fingerprint(input: &impl Serialize) -> Result<Vec<u8>> {
    use sha2::Digest;
    // encoding/json.Marshal escapes these five characters even inside strings.
    let encoded = serde_json::to_string(input)?
        .replace('<', "\\u003c")
        .replace('>', "\\u003e")
        .replace('&', "\\u0026")
        .replace('\u{2028}', "\\u2028")
        .replace('\u{2029}', "\\u2029");
    Ok(sha2::Sha256::digest(encoded.as_bytes()).to_vec())
}
fn hex(bytes: &[u8]) -> String {
    bytes.iter().map(|b| format!("{b:02x}")).collect()
}
fn pending(d: &Value) -> bool {
    items(&d["document"]["blocks"]).iter().any(|b| {
        b["tag"] == "ask"
            && !matches!(
                s(&d["answers"][s(b, "id")], "status"),
                "submitted" | "settled"
            )
    }) || items(&d["comments"]["threads"])
        .iter()
        .flat_map(|th| items(&th["comments"]))
        .any(|c| {
            c["ask"].is_object()
                && c["ask"]["expired"] != true
                && s(&c["ask"], "answered").is_empty()
        })
}
fn summary(d: &Value) -> Value {
    let mut out = json!({});
    for k in [
        "kind",
        "id",
        "headline",
        "topicKey",
        "goalId",
        "postKind",
        "rank",
        "status",
        "updatedAt",
    ] {
        if !d[k].is_null() {
            out[k] = d[k].clone()
        }
    }
    out
}
fn compact(v: &mut Value) {
    let mut budget = 256 << 10;
    if let Some(rows) = v["results"].as_array_mut() {
        for row in rows {
            let body = s(row, "body");
            if body.len() > 8192 || body.len() > budget {
                row["body"] = json!(body.chars().take(160).collect::<String>());
                row["managed"] = json!(true);
            } else {
                budget -= body.len()
            }
        }
    }
}
fn marked(v: &Value, key: &str) -> bool {
    !matches!(s(v, key), "" | "0001-01-01T00:00:00Z")
}
fn comments(dir: &Dir) -> Result<Value> {
    let mut state = dir.state("comments.json", json!({"snapshot":0,"threads":[]}))?;
    array(&mut state, "threads")?;
    ensure!(
        state["deliveries"].is_null() || state["deliveries"].is_object(),
        Invalid
    );
    Ok(state)
}
impl View<'_> {
    fn notify(&mut self, kind: &str, id: &str, event: &str, revision: i64) {
        let mut v = json!({"kind":kind,"id":id,"type":event});
        if revision > 0 {
            v["revision"] = json!(revision);
        }
        self.events.push(v)
    }
    fn detail(&self, kind: &str, id: &str, include_results: bool) -> Result<Value> {
        if kind == "post" {
            reader::check(self.db, id)?;
        }
        let dir = Dir::target(self.store, kind, id, false)?;
        let (doc, mut at) = dir.document(kind, id)?;
        let comments = comments(&dir)?;
        for c in items(&comments["threads"])
            .iter()
            .flat_map(|th| items(&th["comments"]))
        {
            if s(c, "createdAt") > at.as_str() {
                at = s(c, "createdAt").to_string()
            }
        }
        let answers = dir.state("answers.json", json!({}))?;
        ensure!(answers.is_object(), Invalid);
        let mut d = json!({"kind":kind,"id":id,"headline":xml::by_tag(&doc,"headline"),"updatedAt":at,"comments":{"threads":comments["threads"],"snapshot":num(&comments,"snapshot")},"answers":answers});
        for (k, a) in [
            ("topicKey", "topic"),
            ("goalId", "goal"),
            ("postKind", "kind"),
            ("rank", "rank"),
            ("status", "status"),
        ] {
            if !s(&doc["attrs"], a).is_empty() {
                d[k] = doc["attrs"][a].clone()
            }
        }
        let rank = |r: &str| match r {
            "blocking" => 3,
            "speak" => 2,
            "quiet" => 1,
            _ => 0,
        };
        if rank(s(&comments, "rank")) > rank(s(&d, "rank")) {
            d["rank"] = comments["rank"].clone();
        }
        d["document"] = doc;
        if kind == "goal" {
            let file = goals::load(&dir)?;
            let deleted = marked(&file, "deletedAt");
            d["tasks"] = json!({"tasks":file["tasks"],"requests":file["requests"]});
            d["status"] = json!(goals::status(&file, &d["document"]));
            for (k, name) in [("sessions", "sessions.json"), ("worktree", "worktree.json")] {
                let data = dir.state(name, Value::Null)?;
                if !data.is_null() {
                    d[k] = data
                }
            }
            let board = board::project(self.db, &d, &file, deleted)?;
            d["headline"] = board["title"].clone();
            if s(&board, "updatedAt") > s(&d, "updatedAt") {
                d["updatedAt"] = board["updatedAt"].clone()
            }
            if d["status"] != "archived" {
                if board["state"] == "completed" {
                    d["status"] = json!("completed")
                } else if d["status"] == "completed" {
                    d["status"] = json!("active")
                }
            }
            d["board"] = board;
            if include_results && !deleted {
                let rows = board::results(self.db, id)?;
                if !rows.is_empty() {
                    d["results"] = json!(rows);
                }
            }
        } else {
            let delivery = dir.state("delivery.json", Value::Null)?;
            if !delivery.is_null() {
                d["delivery"] = delivery;
            }
        }
        Ok(d)
    }
    fn details(&self, kind: &str, archived: bool) -> Result<Vec<Value>> {
        let mut out = Vec::new();
        for id in Dir::list(self.store, kind)? {
            if kind == "post" && reader::is_story(self.db, &id)? {
                continue;
            }
            let d = match self.detail(kind, &id, false) {
                Err(e) if is_missing(&e) => continue,
                v => v?,
            };
            let (deleted, marked_archive) = if kind == "goal" {
                let file = goals::load(&Dir::target(self.store, kind, &id, false)?)?;
                (
                    marked(&file, "deletedAt"),
                    file["archived"] == true
                        || (d["status"] == "archived" && items(&file["tasks"]).is_empty()),
                )
            } else {
                (
                    marked(&d["delivery"], "deletedAt"),
                    marked(&d["delivery"], "archivedAt"),
                )
            };
            if !deleted && (marked_archive == archived || (kind == "goal" && !archived)) {
                out.push(d)
            }
        }
        out.sort_by(|a, b| {
            s(b, "updatedAt")
                .cmp(s(a, "updatedAt"))
                .then(s(a, "id").cmp(s(b, "id")))
        });
        Ok(out)
    }
    fn actions(&self) -> Result<Value> {
        let goals = self.details("goal", false)?;
        let posts = self.details("post", false)?;
        let pending = goals
            .iter()
            .chain(&posts)
            .filter(|d| pending(d))
            .collect::<Vec<_>>();
        let legacy = posts.iter().map(summary).collect::<Vec<_>>();
        let notices = crate::store::feed_rows(self.db)?;
        Ok(
            json!({"pending":pending,"legacy":legacy,"results":board::results(self.db,"")?,"notices":notices}),
        )
    }
}
