//! Durable routing for work explicitly requested from a surface. The
//! originating thread, independent of conversation text, owns the reply.
use super::*;
use crate::store::redact;

fn target(event: &Value) -> Result<Value> {
    let kind = s(event, "kind");
    let id = s(event, "id");
    ensure!(matches!(kind, "goal" | "post") && valid_id(id), Invalid);
    Ok(
        json!({"kind":kind,"id":id,"commentId":s(event,"commentId"),"askId":s(event,"askId"),"type":s(event,"type")}),
    )
}
fn routing(db: &Connection, key: &str) -> Result<Vec<Value>> {
    let raw: Option<String> = db
        .query_row("SELECT value FROM meta WHERE key=?", [key], |r| r.get(0))
        .optional()?;
    Ok(raw
        .as_deref()
        .map(serde_json::from_str)
        .transpose()?
        .unwrap_or_default())
}
impl Store {
    pub fn reply_surface(&self, event: &Value, text: &str) -> Result<()> {
        let mut route = target(event)?;
        route["discussion"] = json!(true);
        self.surface(|v| v.reply(&route, text))
    }
    pub fn bind_surface_task(&self, event: &Value, task_id: &str) -> Result<()> {
        ensure!(!task_id.is_empty(), Invalid);
        let route = target(event)?;
        self.surface(|v|{
            ensure!(v.db.query_row("SELECT EXISTS(SELECT 1 FROM runtime_tasks WHERE id=? AND json_extract(payload_json,'$.Owner')='local')",[task_id],|r|r.get::<_,bool>(0))?,Missing);
            let key=format!("surface-reply:{task_id}");
            let mut targets=routing(v.db,&key)?;
            if !targets.contains(&route){
                targets.push(route);
                v.db.execute("INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)",params![key,serde_json::to_string(&targets)?])?;
            }
            // A very short task may have finished before its ID was bound.
            v.deliver(task_id)
        })
    }
    pub(crate) fn terminal_receipt(&self, task_id: &str) -> Result<()> {
        self.surface(|v|{
            let mut q=v.db.prepare("SELECT g.goal_id FROM goal_receipts g JOIN board_heads h USING(goal_id) WHERE g.receipt=? AND h.owner='local' AND h.deleted=0")?;
            let ids=q.query_map([task_id],|r|r.get::<_,String>(0))?.collect::<rusqlite::Result<Vec<_>>>()?;
            for id in ids{v.detail("goal",&id,false)?;}
            v.deliver(task_id)?;
            v.notify("","","action.updated",0);
            Ok(())
        })
    }
}
impl View<'_> {
    fn reply(&mut self, route: &Value, text: &str) -> Result<()> {
        if text.trim().is_empty() {
            return Ok(());
        }
        let kind = s(route, "kind");
        let id = s(route, "id");
        let parent = s(route, "commentId");
        let ask = s(route, "askId");
        let key = if !parent.is_empty() {
            if route["discussion"] == true {
                format!("answer-{parent}")
            } else {
                format!("receipt-{parent}")
            }
        } else if !ask.is_empty() {
            format!("receipt-ask-{ask}")
        } else {
            bail!(Invalid)
        };
        let d = self.detail(kind, id, false)?;
        let seen = items(&d["comments"]["threads"])
            .iter()
            .flat_map(|th| items(&th["comments"]))
            .any(|c| c["id"] == key);
        if seen {
            return Ok(());
        }
        if kind == "goal" {
            ensure!(
                !marked(
                    &goals::load(&Dir::target(self.store, kind, id, false)?)?,
                    "deletedAt"
                ),
                Missing
            );
        }
        let mut text = redact(text.trim());
        if text.len() > 64 << 10 {
            text.truncate(
                text.char_indices()
                    .take_while(|(i, _)| *i < (64 << 10) - 4)
                    .last()
                    .map(|(i, _)| i)
                    .unwrap_or_default(),
            );
            text.push('…');
        }
        let input = interactions::Input {
            text,
            parent_id: parent.into(),
            ..Default::default()
        };
        let role = if route["type"] == "review" {
            "reviewer"
        } else {
            "executor"
        };
        self.comment(
            kind,
            id,
            input,
            json!({"id":key,"agentId":"orb","role":role}),
        )?;
        Ok(())
    }
    pub(super) fn deliver(&mut self, task_id: &str) -> Result<()> {
        let key = format!("surface-reply:{task_id}");
        let routes = routing(self.db, &key)?;
        if routes.is_empty() {
            return Ok(());
        }
        let result: Option<Vec<u8>> = self
            .db
            .query_row(
                "SELECT result FROM work_results WHERE receipt=? AND owner='local'",
                [task_id],
                |r| r.get(0),
            )
            .optional()?;
        let Some(bytes) = result else { return Ok(()) };
        let result: Value = serde_json::from_slice(&bytes)?;
        let mut q=self.db.prepare("SELECT g.goal_id,json_extract(CAST(r.snapshot AS TEXT),'$.title') FROM goal_receipts g JOIN board_heads h USING(goal_id) JOIN board_revisions r USING(goal_id,revision) WHERE h.owner='local' AND h.deleted=0 AND g.receipt=? ORDER BY g.goal_id")?;
        let links = q
            .query_map([task_id], |r| {
                Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?))
            })?
            .collect::<rusqlite::Result<Vec<_>>>()?;
        for route in routes {
            let mut text = if result["state"] == "cancelled" {
                "The task was cancelled."
            } else {
                s(&result, "body")
            }
            .to_owned();
            if result["state"] == "completed" {
                for (id, title) in &links {
                    let url = format!("orb://goal/{id}");
                    if valid_id(id) && route["id"] != *id && !text.contains(&url) {
                        text.push_str(&format!(
                            "\n\n[{}]({url})",
                            title.replace('[', "\\[").replace(']', "\\]")
                        ));
                    }
                }
            }
            match self.reply(&route, &text) {
                Err(e) if is_missing(&e) => (),
                r => r?,
            }
        }
        self.db.execute("DELETE FROM meta WHERE key=?", [key])?;
        Ok(())
    }
}
