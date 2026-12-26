//! Reader state is scoped to the local profile. Recheck source and topic
//! grants on every read, including open cursors, assets and vote retries.
use super::*;
use base64::{Engine, engine::general_purpose::STANDARD as B64};
use chrono::{DateTime, Utc};
use interactions::Reply;
use sha2::{Digest, Sha256};
use std::collections::VecDeque;
struct Cursor {
    mode: String,
    query: String,
    revision: i64,
    expires: Option<DateTime<Utc>>,
    remaining: VecDeque<(String, Value)>,
}
#[derive(Default, Clone)]
pub(super) struct Pages(Arc<parking_lot::Mutex<VecDeque<(String, Cursor)>>>);
fn defaults() -> Value {
    json!({"instructions":"","revision":0,"interests":null,"sources":null,"mutedTopics":null,"mutedSources":null,"paused":false,"alerts":false,"intervalMinutes":60,"quietStart":22,"quietEnd":8})
}
fn strings<'a>(v: &'a Value, key: &str) -> impl Iterator<Item = &'a str> {
    items(&v[key]).iter().filter_map(Value::as_str)
}
fn allows(p: &Value, source: &str) -> bool {
    strings(p, "sources").any(|x| x == source) && !strings(p, "mutedSources").any(|x| x == source)
}
pub(super) fn visible(p: &Value, st: &Value) -> bool {
    allows(p, s(st, "source"))
        && !strings(p, "mutedTopics").any(|x| x.to_lowercase() == s(st, "topic").to_lowercase())
}
pub(super) fn profile(db: &Connection) -> Result<Value> {
    let data: Option<Vec<u8>> = db
        .query_row(
            "SELECT CAST(profile AS BLOB) FROM reader_profile WHERE id=1",
            [],
            |r| r.get(0),
        )
        .optional()?;
    let mut p = defaults();
    if let Some(bytes) = data {
        let data: Value = serde_json::from_slice(&bytes)?;
        for (k, v) in data.as_object().ok_or(Invalid)? {
            p[k] = v.clone();
        }
        validate(&p)?;
    }
    Ok(p)
}
#[derive(Default)]
struct Plan {
    rules: Vec<(String, String)>,
    expires: Option<DateTime<Utc>>,
}
fn timestamp(v: &str) -> Option<DateTime<Utc>> {
    DateTime::parse_from_rfc3339(v)
        .ok()
        .map(|at| at.with_timezone(&Utc))
}
fn compile(raw: &str, at: Option<DateTime<Utc>>) -> Result<Plan> {
    ensure!(raw.len() <= 8192 && !raw.contains('\0'), Invalid);
    let mut plan = Plan::default();
    for line in raw
        .lines()
        .map(str::trim)
        .filter(|x| !x.is_empty() && !x.starts_with("# "))
    {
        ensure!(line.len() <= 1024 && plan.rules.len() < 48, Invalid);
        let (kind, v) = line
            .strip_prefix("- ")
            .and_then(|x| x.split_once(':'))
            .unwrap_or(("cover", line));
        ensure!(
            matches!(
                kind,
                "only"
                    | "exclude"
                    | "focus"
                    | "less"
                    | "source"
                    | "cover"
                    | "style"
                    | "language"
                    | "depth"
                    | "visual"
                    | "layout"
            ),
            Invalid
        );
        let (value, until) = v
            .trim()
            .split_once(" | until=")
            .map_or((v.trim(), None), |(v, t)| (v.trim(), Some(t)));
        ensure!(!value.is_empty(), Invalid);
        if let Some(until) = until {
            let t = timestamp(until).ok_or(Invalid)?;
            ensure!(t.timestamp() > -62135596800, Invalid);
            if at.is_some_and(|now| now >= t) {
                continue;
            }
            plan.expires = Some(plan.expires.map_or(t, |old| old.min(t)));
        }
        plan.rules.retain(|(k, v)| match kind {
            "language" | "layout" | "depth" => k != kind,
            "focus" | "less" => {
                !matches!(k.as_str(), "focus" | "less") || v.to_lowercase() != value.to_lowercase()
            }
            _ => k != kind || v.to_lowercase() != value.to_lowercase(),
        });
        plan.rules.push((kind.into(), value.into()));
    }
    Ok(plan)
}
fn validate(p: &Value) -> Result<()> {
    ensure!(
        p["instructions"].is_string() && p["paused"].is_boolean() && p["alerts"].is_boolean(),
        Invalid
    );
    compile(s(p, "instructions"), None)?;
    ensure!(
        (5..=1440).contains(&num(p, "intervalMinutes"))
            && (0..=23).contains(&num(p, "quietStart"))
            && (0..=23).contains(&num(p, "quietEnd")),
        Invalid
    );
    for key in [
        "sources",
        "interests",
        "mutedTopics",
        "mutedSources",
        "history",
    ] {
        let list = &p[key];
        let limit = if key == "sources" { 24 } else { 100 };
        ensure!(
            list.is_null() || list.is_array() && items(list).len() <= limit,
            Invalid
        );
        for entry in items(list) {
            let text = entry.as_str().ok_or(Invalid)?;
            if key == "history" {
                continue;
            }
            ensure!(
                text.trim() == text
                    && !text.is_empty()
                    && text.len() <= 1024
                    && !text.contains('\0'),
                Invalid
            );
            if key == "sources" {
                let url = reqwest::Url::parse(text).map_err(|_| Invalid)?;
                ensure!(
                    url.scheme() == "https"
                        && url.host_str().is_some()
                        && url.username().is_empty()
                        && url.password().is_none()
                        && url.fragment().is_none()
                        && url.query().is_none()
                        && !text.contains('\\'),
                    Invalid
                );
            }
        }
    }
    Ok(())
}
fn edit(db: &Connection, raw: &[u8], reset: bool) -> Result<Reply> {
    let current = profile(db)?;
    let mut next: Value = decode(raw)?;
    let schema = defaults();
    let rev = num(&current, "revision");
    ensure!(
        next.as_object()
            .ok_or(Invalid)?
            .iter()
            .all(|(k, v)| match k.as_str() {
                "action" => v.is_string(),
                "history" => v.is_null() || v.is_array(),
                _ if schema.get(k).is_none() => false,
                _ if schema[k].is_i64() => v.is_i64(),
                _ if schema[k].is_boolean() => v.is_boolean(),
                _ if schema[k].is_string() => v.is_string(),
                _ => v.is_null() || v.is_array(),
            }),
        Invalid
    );
    if rev != num(&next, "revision") {
        return Ok(Reply::conflict(current));
    }
    let action = s(&next, "action").to_string();
    if reset {
        next = defaults();
    } else {
        for (k, v) in schema.as_object().ok_or(Invalid)? {
            if next.get(k).is_none() {
                next[k] = if v.is_i64() { json!(0) } else { v.clone() };
            }
        }
        remove(&mut next, "action");
        let mut history = items(&current["history"]).to_vec();
        match action.as_str() {
            "" | "refresh" => {
                if current["instructions"] != next["instructions"] {
                    history.truncate(2);
                    history.insert(0, current["instructions"].clone())
                }
            }
            "undo" => {
                ensure!(!history.is_empty(), Invalid);
                next = current.clone();
                next["instructions"] = history.remove(0);
            }
            "forget" => {
                next = current.clone();
                next["instructions"] = json!("");
                history.clear();
            }
            _ => bail!(Invalid),
        }
        if history.is_empty() {
            remove(&mut next, "history")
        } else {
            next["history"] = json!(history);
        }
    }
    validate(&next)?;
    next["revision"] = json!(rev.checked_add(1).ok_or(Invalid)?);
    if reset || action == "forget" {
        db.execute_batch(
            "DELETE FROM reader_runs;DELETE FROM research_checks WHERE source<>'alert';",
        )?;
    }
    if reset {
        db.execute_batch("DELETE FROM reader_commands;DELETE FROM research_checks;UPDATE stories SET feedback=json_set(json_remove(CAST(feedback AS TEXT),'$.votedAt'),'$.vote',0,'$.reason','','$.revision',coalesce(json_extract(CAST(feedback AS TEXT),'$.revision'),0)+1)")?;
    }
    if !reset && action == "refresh" {
        db.execute(
            "UPDATE research_checks SET checked=0 WHERE source!='alert'",
            [],
        )?;
    }
    for src in strings(&current, "sources").filter(|src| !allows(&next, src)) {
        db.execute("DELETE FROM reader_runs WHERE source=?", [src])?;
        db.execute("DELETE FROM research_checks WHERE source=?", [src])?;
    }
    db.execute(
        "INSERT OR REPLACE INTO reader_profile VALUES (1,?)",
        [serde_json::to_vec(&next)?],
    )?;
    Ok(Reply::ok(next))
}
pub(super) fn is_story(db: &Connection, id: &str) -> Result<bool> {
    Ok(id.starts_with("story-")
        || db.query_row(
            "SELECT EXISTS(SELECT 1 FROM stories WHERE id=?)",
            [id],
            |r| r.get::<_, bool>(0),
        )?)
}
pub(super) fn check_mark(db: &Connection, id: &str) -> Result<()> {
    // Hidden stories can be restored, but source revocation still applies.
    let data: Vec<u8> = db
        .query_row(
            "SELECT CAST(story AS BLOB) FROM stories WHERE id=?",
            [id],
            |r| r.get(0),
        )
        .optional()?
        .ok_or(Missing)?;
    let st: Value = serde_json::from_slice(&data)?;
    ensure!(st["id"] == id && visible(&profile(db)?, &st), Missing);
    Ok(())
}
pub(super) fn check(db: &Connection, id: &str) -> Result<()> {
    if is_story(db, id)? {
        story(db, &profile(db)?, id)?;
    }
    Ok(())
}
pub(super) fn story(db: &Connection, p: &Value, id: &str) -> Result<Value> {
    let (data,small,feedback,comments,participated):(Vec<u8>,String,Vec<u8>,i64,bool)=db.query_row("SELECT CAST(story AS BLOB),preview,CAST(feedback AS BLOB),comments,participated FROM stories WHERE hidden=0 AND id=?",[id],|r|Ok((r.get(0)?,r.get(1)?,r.get(2)?,r.get(3)?,r.get(4)?))).optional()?.ok_or(Missing)?;
    let mut st: Value = serde_json::from_slice(&data)?;
    ensure!(
        st["id"] == id && visible(p, &st) && st["preview"].is_object(),
        Missing
    );
    st["preview"]["small"] = json!(small);
    st["feedback"] = serde_json::from_slice(&feedback)?;
    ensure!(st["feedback"].is_object(), Invalid);
    st["comments"] = json!(comments);
    st["participated"] = json!(participated);
    Ok(st)
}
fn stories(db: &Connection, p: &Value) -> Result<Vec<Value>> {
    let mut q = db.prepare("SELECT id FROM stories WHERE hidden=0 ORDER BY id")?;
    let mut out = Vec::new();
    for id in q.query_map([], |r| r.get::<_, String>(0))? {
        match story(db, p, &id?) {
            Err(e) if is_missing(&e) => (),
            data => out.push(data?),
        }
    }
    Ok(out)
}
fn edition(db: &Connection, p: &Value) -> Result<Value> {
    let mut out = json!({});
    if p["paused"] == true {
        return Ok(out);
    }
    let mut latest = 0;
    let mut next = i64::MAX;
    for src in strings(p, "sources").filter(|s| allows(p, s)) {
        let (checked,outcome,at):(i64,String,i64)=db.query_row("SELECT r.checked,r.outcome,COALESCE(c.checked,0) FROM reader_runs r LEFT JOIN research_checks c USING(source) WHERE r.source=?",[src],|r|Ok((r.get(0)?,r.get(1)?,r.get(2)?))).optional()?.unwrap_or_default();
        if checked > latest {
            latest = checked;
            out["checked"] = json!(DateTime::<Utc>::from_timestamp_millis(checked));
            out["outcome"] = json!(outcome);
        }
        next = next.min(at.saturating_add(num(p, "intervalMinutes") * 60));
    }
    if next != i64::MAX {
        out["next"] = json!(DateTime::<Utc>::from_timestamp(next, 0));
    }
    Ok(out)
}
fn preview(view: &View<'_>, st: &mut Value) -> Result<()> {
    use image::{ImageFormat, ImageReader, Limits, codecs::jpeg::JpegEncoder};
    fn decode_jpeg(data: &[u8], digest: &str) -> Result<image::DynamicImage> {
        ensure!(
            data.len() <= 16 << 20 && hex(&Sha256::digest(data)) == digest,
            Invalid
        );
        let mut reader = ImageReader::with_format(std::io::Cursor::new(data), ImageFormat::Jpeg);
        let mut limits = Limits::default();
        limits.max_alloc = Some(64 << 20);
        limits.max_image_width = Some(8192);
        limits.max_image_height = Some(8192);
        reader.limits(limits);
        Ok(reader.decode()?)
    }
    let p = &st["preview"];
    let encoded = s(p, "small").trim_start_matches("data:image/jpeg;base64,");
    if encoded.len() <= 24 << 20
        && let Ok(bytes) = B64.decode(encoded)
        && decode_jpeg(&bytes, s(p, "smallDigest")).is_ok()
    {
        return Ok(());
    }
    let id = s(st, "id").to_owned();
    let path = s(p, "asset").strip_prefix("assets/").ok_or(Invalid)?;
    let dir = Dir::target(view.store, "post", &id, false)?;
    let source = dir
        .asset(&path.split('/').collect::<Vec<_>>())
        .and_then(|data| decode_jpeg(&data, s(p, "digest")));
    let (url, digest) = match source {
        Ok(im) => {
            let width = im.width().min(384);
            let height = (im.height() * width / im.width()).max(1);
            let small = im.resize_exact(width, height, image::imageops::FilterType::Nearest);
            let mut bytes = vec![];
            JpegEncoder::new_with_quality(&mut bytes, 88).encode_image(&small)?;
            let digest = hex(&Sha256::digest(&bytes));
            (
                format!("data:image/jpeg;base64,{}", B64.encode(bytes)),
                digest,
            )
        }
        Err(_) if p["kind"] == "illustration" => {
            // Only restore exact, digest-identified local artwork. Never
            // substitute another image for a missing original.
            let (preview, bytes) = publish::prepare(&Value::Null, p)?;
            ensure!(
                preview["digest"] == p["digest"] && preview["asset"] == p["asset"],
                Invalid
            );
            dir.child("assets", true)?.write(path, &bytes)?;
            (
                s(&preview, "small").to_string(),
                s(&preview, "smallDigest").to_string(),
            )
        }
        Err(e) => return Err(e),
    };
    view.db.execute("UPDATE stories SET preview=?,story=json_set(CAST(story AS TEXT),'$.preview.smallDigest',?) WHERE id=?",params![url,digest,id])?;
    st["preview"]["small"] = json!(url);
    st["preview"]["smallDigest"] = json!(digest);
    Ok(())
}
#[derive(Deserialize, Serialize, Default)]
#[serde(default, deny_unknown_fields, rename_all = "camelCase")]
struct Vote {
    request_id: String,
    base: i64,
    value: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    reason: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    saved: Option<bool>,
}
fn vote(db: &Connection, id: &str, input: Vote) -> Result<Reply> {
    let mut f = story(db, &profile(db)?, id)?["feedback"].clone();
    ensure!(
        !input.request_id.is_empty() && input.request_id.len() <= 128,
        Invalid
    );
    let combined = format!(
        "{id}{}",
        serde_json::to_string(&input)?
            .replace('<', "\\u003c")
            .replace('>', "\\u003e")
            .replace('&', "\\u0026")
            .replace('\u{2028}', "\\u2028")
            .replace('\u{2029}', "\\u2029")
    );
    let hash = hex(&Sha256::digest(
        combined
            .split_whitespace()
            .collect::<Vec<_>>()
            .join(" ")
            .to_lowercase()
            .as_bytes(),
    )[..16]);
    let saved: Option<(String, Vec<u8>)> = db
        .query_row(
            "SELECT fingerprint,response FROM reader_commands WHERE id=?",
            [&input.request_id],
            |r| Ok((r.get(0)?, r.get(1)?)),
        )
        .optional()?;
    if let Some((old, response)) = saved {
        return Ok(if hash == old {
            Reply::ok(serde_json::from_slice(&response)?)
        } else {
            Reply::conflict(f)
        });
    }
    if input.base != num(&f, "revision") {
        return Ok(Reply::conflict(f));
    }
    if let Some(saved) = input.saved {
        f["saved"] = json!(saved)
    } else {
        ensure!(
            (-1..=1).contains(&input.value)
                && (input.reason.is_empty()
                    || input.value < 0
                        && matches!(
                            input.reason.as_str(),
                            "duplicate" | "evidence" | "topic" | "source"
                        )),
            Invalid
        );
        if input.value == 0 {
            remove(&mut f, "votedAt")
        } else if num(&f, "vote") != input.value || s(&f, "reason") != input.reason {
            f["votedAt"] = json!(now());
        }
        f["vote"] = json!(input.value);
        if input.reason.is_empty() {
            remove(&mut f, "reason")
        } else {
            f["reason"] = json!(input.reason);
        }
    }
    f["revision"] = json!(input.base.checked_add(1).ok_or(Invalid)?);
    let bytes = serde_json::to_vec(&f)?;
    db.execute(
        "UPDATE stories SET feedback=? WHERE id=?",
        params![bytes, id],
    )?;
    db.execute(
        "INSERT INTO reader_commands VALUES(?,?,?)",
        params![input.request_id, hash, bytes],
    )?;
    Ok(Reply::ok(f))
}
#[derive(Default, Deserialize)]
#[serde(deny_unknown_fields, default)]
struct Receipts {
    ids: Vec<String>,
    through: HashMap<String, u64>,
}
impl View<'_> {
    pub(super) fn reader(
        &mut self,
        path: &[&str],
        query: &HashMap<String, String>,
        body: &[u8],
        pages: &Pages,
    ) -> Result<Reply> {
        let get = |key: &str| query.get(key).map_or("", String::as_str);
        match path {
            ["feed", "preferences"] => {
                let r = edit(self.db, body, get("reset") == "1")?;
                if r.status == 200 {
                    pages.0.lock().clear();
                    self.notify(
                        "post",
                        "preferences",
                        "feed.updated",
                        num(&r.value, "revision"),
                    );
                }
                Ok(r)
            }
            ["feed", "unread"] => {
                let st = stories(self.db, &profile(self.db)?)?;
                Ok(Reply::ok(json!(
                    st.iter()
                        .filter(|st| st["participated"] == true
                            && num(st, "comments") > num(&st["feedback"], "readThrough"))
                        .count()
                )))
            }
            ["feed", "stories"] => self.page(
                get("mode"),
                get("q").trim().to_lowercase(),
                get("cursor"),
                pages,
            ),
            ["feed", "receipts"] => {
                let r: Receipts = decode(body)?;
                ensure!(r.ids.len() + r.through.len() <= 128, Invalid);
                let p = profile(self.db)?;
                for id in r.ids {
                    let mut st = story(self.db, &p, &id)?;
                    preview(self, &mut st).map_err(|_| Missing)?;
                    self.db.execute("UPDATE stories SET feedback=json_set(CAST(feedback AS TEXT),'$.seenAt',?) WHERE id=? AND json_extract(CAST(feedback AS TEXT),'$.seenAt') IS NULL",params![now(),id])?;
                }
                for (id, n) in &r.through {
                    let st = story(self.db, &p, id)?;
                    if *n <= num(&st, "comments") as u64
                        && *n > num(&st["feedback"], "readThrough") as u64
                    {
                        self.db.execute("UPDATE stories SET feedback=json_set(CAST(feedback AS TEXT),'$.readThrough',?) WHERE id=?",params![n,id])?;
                    }
                }
                if !r.through.is_empty() {
                    self.notify("post", "story-read", "read", 0);
                }
                Ok(Reply::ok(json!(true)))
            }
            ["posts", id, "vote"] => {
                let r = vote(self.db, id, decode(body)?)?;
                if r.status == 200 {
                    self.notify("post", id, "feedback", num(&r.value, "revision"))
                }
                Ok(r)
            }
            _ => bail!(Missing),
        }
    }
    fn page(&self, mode: &str, query: String, cursor: &str, pages: &Pages) -> Result<Reply> {
        let mode = if mode.is_empty() { "for-you" } else { mode };
        ensure!(
            matches!(mode, "for-you" | "latest" | "saved" | "discussions") && query.len() <= 512,
            Invalid
        );
        let p = profile(self.db)?;
        let rev = num(&p, "revision");
        let mut out = json!({"stories":[],"edition":edition(self.db,&p)?,"profile":p});
        let now = Utc::now();
        let mut current = if cursor.is_empty() {
            let all = stories(self.db, &p)?;
            let plan = compile(s(&p, "instructions"), Some(now))?;
            let (ranked, signals) = rank(&p, all, mode, &plan, now);
            let mut expires = if mode == "for-you" {
                plan.expires
            } else {
                None
            };
            if let Some(last) = signals.last() {
                if mode == "for-you"
                    && let Some(t) = timestamp(s(last, "expires"))
                {
                    expires = Some(expires.map_or(t, |e| e.min(t)));
                }
                out["signals"] = json!(signals.iter().take(32).collect::<Vec<_>>());
            }
            let remaining = ranked
                .iter()
                .filter(|st| {
                    query.is_empty()
                        || ["title", "summary", "topic", "author", "source", "quote"]
                            .map(|k| s(st, k))
                            .join(" ")
                            .to_lowercase()
                            .contains(&query)
                })
                .map(|st| (s(st, "id").to_string(), st["signals"].clone()))
                .collect();
            Cursor {
                mode: mode.into(),
                query,
                revision: rev,
                expires,
                remaining,
            }
        } else {
            let cache = pages.0.lock();
            let Some((_, cur)) = cache.iter().find(|(id, _)| id == cursor) else {
                return Ok(Reply::conflict(out));
            };
            if cur.mode != mode
                || cur.query != query
                || cur.revision != rev
                || cur.expires.is_some_and(|at| at <= now)
            {
                return Ok(Reply::conflict(out));
            }
            Cursor {
                mode: mode.into(),
                query,
                revision: rev,
                expires: cur.expires,
                remaining: cur.remaining.clone(),
            }
        };
        if let Some(at) = current.expires {
            out["validUntil"] = json!(at);
        }
        let list = array(&mut out, "stories")?;
        while list.len() < 16 {
            let Some((id, signals)) = current.remaining.pop_front() else {
                break;
            };
            let mut st = match story(self.db, &p, &id) {
                Err(e) if is_missing(&e) => continue,
                r => r?,
            };
            if preview(self, &mut st).is_err() {
                continue;
            }
            if !signals.is_null() {
                st["signals"] = signals;
            }
            list.push(st);
        }
        if !current.remaining.is_empty() {
            let key = uuid::Uuid::new_v4().simple().to_string();
            out["cursor"] = json!(key);
            let mut cache = pages.0.lock();
            if cache.len() >= 128 {
                cache.pop_front();
            }
            cache.push_back((key, current));
        }
        Ok(Reply::ok(out))
    }
}

fn interested(text: &str, term: &str) -> bool {
    static LATIN: std::sync::LazyLock<regex::Regex> =
        std::sync::LazyLock::new(|| regex::Regex::new(r"[\p{Latin}\p{Nd}]").unwrap());
    let word = |ch: Option<char>| ch.is_some_and(|c| LATIN.is_match(c.encode_utf8(&mut [0; 4])));
    let t = term.trim().to_lowercase();
    !t.is_empty()
        && text.match_indices(&t).any(|(offset, _)| {
            !(word(t.chars().next()) && word(text[..offset].chars().next_back())
                || word(t.chars().next_back()) && word(text[offset + t.len()..].chars().next()))
        })
}
fn rank(
    p: &Value,
    all: Vec<Value>,
    mode: &str,
    plan: &Plan,
    now: DateTime<Utc>,
) -> (Vec<Value>, Vec<Value>) {
    let mut signals = vec![];
    let mut topics = HashMap::new();
    let mut sources = HashMap::new();
    for st in &all {
        let f = &st["feedback"];
        let Some(at) = timestamp(s(f, "votedAt")) else {
            continue;
        };
        let expires = at + chrono::Duration::days(7);
        if expires < now
            || num(f, "vote") == 0
            || matches!(s(f, "reason"), "duplicate" | "evidence")
        {
            continue;
        }
        let weight = num(f, "vote") as f64
            * 0.6
            * (-((now - at).num_seconds().max(0) as f64) / (72. * 3600.)).exp2();
        let kind = if f["reason"] == "source" {
            "source"
        } else {
            "topic"
        };
        let value = s(st, kind);
        if value.is_empty() {
            continue;
        }
        if kind == "source" {
            *sources.entry(value.to_string()).or_insert(0.0) += weight
        } else {
            *topics.entry(value.to_lowercase()).or_insert(0.0) += weight
        }
        signals.push(json!({"id":st["id"],"revision":f["revision"],"kind":kind,"value":value,"weight":weight,"expires":expires}));
    }
    signals.sort_by(|a, b| {
        s(b, "expires")
            .cmp(s(a, "expires"))
            .then(s(a, "id").cmp(s(b, "id")))
    });
    let mut scored = Vec::new();
    for mut st in all {
        remove(&mut st, "signals");
        let f = &st["feedback"];
        if mode == "saved" && f["saved"] != true
            || mode == "discussions" && st["participated"] != true
        {
            continue;
        }
        let mut score = 0.0;
        if mode == "for-you" {
            if f["reason"] == "duplicate" {
                continue;
            }
            let at = timestamp(s(&st, "at")).unwrap_or(DateTime::UNIX_EPOCH);
            score = 3.0 / (1.0 + (now - at).num_seconds().max(0) as f64 / 86400.0);
            if !marked(f, "seenAt") {
                score += 1.0
            }
            if num(f, "vote") < 0 {
                score -= 5.0
            }
            if f["saved"] == true {
                score += 0.25
            }
            let text = ["topic", "title", "summary"]
                .map(|k| s(&st, k))
                .join(" ")
                .to_lowercase();
            let mut focus = strings(p, "interests").any(|i| interested(&text, i));
            let (mut excluded, mut only, mut hit, mut less) = (false, false, false, false);
            for (kind, v) in &plan.rules {
                match kind.as_str() {
                    "source" => focus |= st["source"] == *v,
                    "focus" => focus |= interested(&text, v),
                    "only" => {
                        only = true;
                        hit |= interested(&text, v);
                    }
                    "less" => less |= interested(&text, v),
                    "exclude" => excluded |= interested(&text, v),
                    _ => (),
                }
            }
            if excluded || only && !hit {
                continue;
            }
            let mut labels = vec![];
            if less {
                score -= 4.0
            } else if focus || hit {
                score += 4.0;
                labels.push("interest")
            }
            let topic = topics
                .get(&s(&st, "topic").to_lowercase())
                .copied()
                .unwrap_or(0.0)
                .clamp(-0.9, 0.9);
            let source = sources
                .get(s(&st, "source"))
                .copied()
                .unwrap_or(0.0)
                .clamp(-0.9, 0.9);
            score += (topic + source).clamp(-0.9, 0.9);
            if topic > 0.0 {
                labels.push("similar")
            }
            if labels.is_empty() {
                labels.push("discovery")
            }
            st["signals"] = json!(labels);
        }
        scored.push((score, st));
    }
    scored.sort_by(|(a, x), (b, y)| {
        b.total_cmp(a)
            .then(s(y, "at").cmp(s(x, "at")))
            .then(s(x, "id").cmp(s(y, "id")))
    });
    let mut pool = VecDeque::from(scored);
    let mut out = Vec::<Value>::new();
    while !pool.is_empty() {
        let mut index = 0;
        if mode == "for-you"
            && let Some(prev) = out.last()
        {
            let mut best = f64::NEG_INFINITY;
            for (i, (base, st)) in pool.iter().take(10).enumerate() {
                let mut score = *base;
                if st["author"] == prev["author"] {
                    score -= 0.6
                }
                if s(st, "topic").to_lowercase() == s(prev, "topic").to_lowercase() {
                    score -= 1.0
                }
                if out.len() % 6 == 5
                    && st["signals"][0] == "discovery"
                    && num(&st["feedback"], "vote") >= 0
                {
                    score += 0.4
                }
                if score > best {
                    index = i;
                    best = score
                }
            }
        }
        if let Some((_, st)) = pool.remove(index) {
            out.push(st)
        }
    }
    (out, signals)
}
