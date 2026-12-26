//! Port of infrastructure/store. Reuse the shipping SQL, including its version
//! numbers, so a Go or Rust process can take over the same closed database.
use anyhow::{Context, Result, bail, ensure};
use chrono::{DateTime, Utc};
use rusqlite::{
    Connection, OptionalExtension, TransactionBehavior, params, params_from_iter,
    types::Value as Sql,
};
use serde_json::{Value, json};
use std::{
    fs,
    os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt, PermissionsExt},
    path::Path,
    sync::{Arc, LazyLock, Mutex},
    time::Duration,
};

pub(crate) mod context;
#[cfg(test)]
mod tests;

const MIGRATIONS: &[&str] = &[
    include_str!("../../infrastructure/store/migrations/001_init.sql"),
    include_str!("../../infrastructure/store/migrations/002_session_activity.sql"),
    include_str!("../../infrastructure/store/migrations/003_runtime_convergence.sql"),
    include_str!("../../infrastructure/store/migrations/004_context_fts.sql"),
    include_str!("../../infrastructure/store/migrations/005_speech_sources.sql"),
    include_str!("../../infrastructure/store/migrations/006_branch_journal.sql"),
    include_str!("../../infrastructure/store/migrations/007_orb_style.sql"),
    include_str!("../../infrastructure/store/migrations/008_suggestions.sql"),
    include_str!("../../infrastructure/store/migrations/009_boards.sql"),
    include_str!("../../infrastructure/store/migrations/010_editorial.sql"),
    include_str!("../../infrastructure/store/migrations/011_reader_runs.sql"),
];

#[derive(Clone)]
pub struct Store {
    db: Arc<Mutex<Connection>>,
    pub(crate) data_dir: Arc<std::path::PathBuf>,
    pub(crate) handler: Arc<parking_lot::RwLock<Option<crate::surface::Handler>>>,
    pub(crate) updates: tokio::sync::broadcast::Sender<Value>,
}

pub(crate) fn now() -> String {
    Utc::now().to_rfc3339_opts(chrono::SecondsFormat::Nanos, true)
}
const ZERO: &str = "0001-01-01T00:00:00Z";
fn stamp(v: &str) -> Result<String> {
    if v.is_empty() || v == ZERO {
        return Ok(String::new());
    }
    Ok(DateTime::parse_from_rfc3339(v)?
        .with_timezone(&Utc)
        .to_rfc3339_opts(chrono::SecondsFormat::AutoSi, true))
}

pub(crate) fn redact(s: &str) -> String {
    // Keep the gateway/detail.go redaction policy for managed Markdown.
    static SECRET: LazyLock<regex::Regex> = LazyLock::new(|| {
        regex::Regex::new(
        r#"(?i)(?:\b(?:authorization|api[_-]?key|access[_-]?token|token|password|secret)\s*[:=]\s*(?:bearer\s+)?)(?:"[^"]*"|'[^']*'|[^\s,;]+)|\bbearer\s+[A-Z0-9_.~+/-]+=*|\b(?:sk-|ghp_|github_pat_)[A-Z0-9_-]+"#
    ).expect("gateway redaction rule")
    });
    SECRET.replace_all(s, "[redacted]").into_owned()
}

fn migrate(conn: &mut Connection) -> Result<()> {
    conn.execute_batch("CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)")?;
    for (i, sql) in MIGRATIONS.iter().enumerate() {
        let ver = i as i64 + 1;
        let tx = conn.transaction_with_behavior(TransactionBehavior::Immediate)?;
        if !tx.query_row(
            "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=?)",
            [ver],
            |r| r.get::<_, bool>(0),
        )? {
            tx.execute_batch(sql)
                .with_context(|| format!("migrate orb.db to {ver}"))?;
            tx.execute(
                "INSERT INTO schema_migrations VALUES (?,?)",
                params![ver, now()],
            )?;
        }
        tx.commit()?;
    }
    Ok(())
}

// Only these descriptors can supply SQL identifiers. SQLite stores JSON as
// TEXT (or the empty string for a nil pointer), Go timestamps in UTC.
struct Table {
    name: &'static str,
    columns: &'static str,
    order: &'static str,
}
const SETTINGS: Table = Table {
    name: "settings",
    columns: "language proactivity approval workspace brain brain_model brain_base_url voice hold_to_talk quiet_from quiet_until realtime realtime_model brain_profile visual memory_library asr_source asr_model tts_source tts_model orb_style suggestions",
    order: "WHERE id=1",
};
const TURNS: Table = Table {
    name: "turns",
    columns: "id speaker text spoken done interrupted typed actions_json at",
    order: "ORDER BY rtrim(at,'Z') DESC,rowid DESC LIMIT 200",
};
const SESSIONS: Table = Table {
    name: "sessions",
    columns: "id agent_id remote_id title cwd status problem summary activity stop_reason pending_json plan_json unread created_at updated_at",
    order: "ORDER BY updated_at DESC,rowid DESC",
};
const BRANCH: Table = Table {
    name: "branch_sessions",
    columns: "id agent_id title status problem activity stop_reason pending_json plan_json created_at updated_at",
    order: "ORDER BY updated_at DESC,id",
};
const ENTRIES: Table = Table {
    name: "entries",
    columns: "session_id seq at kind text tool_json plan_json permission_json answer by",
    order: "WHERE session_id=? ORDER BY seq",
};
const BRANCH_ENTRIES: Table = Table {
    name: "branch_entries",
    columns: "session_id seq at kind text tool_json permission_json answer by",
    order: "WHERE session_id=? ORDER BY seq",
};
const FEED: Table = Table {
    name: "feed_items",
    columns: "id kind title body source session_id trigger_id skill_id actions_json spoken urgent created_at resolved_at",
    order: "WHERE resolved_at='' ORDER BY created_at DESC,rowid DESC",
};
const TRIGGERS: Table = Table {
    name: "triggers",
    columns: "id name kind spec instruction by_orb enabled last_fired next_fire last_outcome created_at",
    order: "ORDER BY created_at,id",
};
const SKILLS: Table = Table {
    name: "skills",
    columns: "id name kind description target commands_json origin status problem path used_at created_at",
    order: "ORDER BY created_at,id",
};
const FACTS: Table = Table {
    name: "facts",
    columns: "id text source at",
    order: "ORDER BY at,id",
};

fn field(col: &str) -> String {
    if col == "orb_style" {
        return "Orb".into();
    }
    col.trim_end_matches("_json")
        .split('_')
        .map(|part| match part {
            "id" | "asr" | "tts" | "url" => part.to_uppercase(),
            _ => part[..1].to_uppercase() + &part[1..],
        })
        .collect()
}
fn suggestions(v: &Value) -> Value {
    let Some(items) = v.as_array() else {
        return Value::Null;
    };
    if items.iter().any(|s| !s.is_string()) {
        return Value::Null;
    }
    let clean = items
        .iter()
        .filter_map(Value::as_str)
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .take(6)
        .collect::<Vec<_>>();
    if clean.is_empty() {
        Value::Null
    } else {
        json!(clean)
    }
}
fn string(v: &Value, key: &str) -> String {
    v[key].as_str().unwrap_or_default().to_string()
}

impl Table {
    fn boolean(&self, col: &str) -> bool {
        matches!(
            col,
            "done" | "interrupted" | "typed" | "urgent" | "by_orb" | "enabled"
        ) || col == "spoken" && self.name == "feed_items"
    }
    fn read(&self, db: &Connection, ids: &[&str]) -> Result<Vec<Value>> {
        let mut stmt = db.prepare(&format!(
            "SELECT {} FROM {} {}",
            self.columns.replace(' ', ","),
            self.name,
            self.order
        ))?;
        let mut rows = stmt.query(params_from_iter(ids))?;
        let mut output = Vec::new();
        let fields = self
            .columns
            .split_whitespace()
            .map(|col| (col, field(col)))
            .collect::<Vec<_>>();
        while let Some(row) = rows.next()? {
            let mut v = json!({});
            for (i, (col, key)) in fields.iter().enumerate() {
                let col = *col;
                if col == "session_id" && self.name.ends_with("entries") {
                    continue;
                }
                let value = if self.boolean(col) {
                    json!(row.get::<_, bool>(i)?)
                } else if matches!(col, "seq" | "unread" | "spoken") {
                    json!(row.get::<_, i64>(i)?)
                } else {
                    let s: String = row.get(i)?;
                    match col {
                        "suggestions" => suggestions(&serde_json::from_str(&s).unwrap_or_default()),
                        "orb_style" => serde_json::from_str::<Value>(&s)
                            .ok()
                            .filter(|v| v.is_object())
                            .unwrap_or_else(|| json!({})),
                        _ if col.ends_with("_json") => {
                            if s.is_empty() {
                                Value::Null
                            } else {
                                serde_json::from_str(&s)?
                            }
                        }
                        _ if is_timestamp(col) => {
                            if s.is_empty() {
                                json!(ZERO)
                            } else {
                                json!(stamp(&s)?)
                            }
                        }
                        _ => json!(s),
                    }
                };
                v[key] = value;
            }
            output.push(v);
        }
        Ok(output)
    }
    fn save(&self, db: &Connection, v: &Value) -> Result<()> {
        ensure!(v.is_object(), "record must be an object");
        let settings = self.name == "settings";
        let journal = self.name.ends_with("entries");
        if !settings {
            ensure!(
                !string(v, if journal { "SessionID" } else { "ID" })
                    .trim()
                    .is_empty(),
                "missing record id"
            );
        }
        let mut values = Vec::<Sql>::new();
        let mut columns = Vec::new();
        if settings {
            columns.push("id");
            values.push(1_i64.into());
        }
        for col in self.columns.split_whitespace() {
            columns.push(col);
            let data = &v[field(col)];
            let sql = if self.boolean(col) {
                Sql::Integer(i64::from(data.as_bool().unwrap_or(false)))
            } else if matches!(col, "seq" | "spoken" | "unread") {
                Sql::Integer(data.as_i64().unwrap_or_default())
            } else if col == "suggestions" || col == "orb_style" || col.ends_with("_json") {
                let nested = if col == "suggestions" {
                    suggestions(data)
                } else {
                    data.clone()
                };
                Sql::Text(if nested.is_null() {
                    String::new()
                } else {
                    serde_json::to_string(&nested)?
                })
            } else {
                let s = data.as_str().unwrap_or_default();
                Sql::Text(if is_timestamp(col) {
                    stamp(s)?
                } else {
                    s.to_owned()
                })
            };
            values.push(sql);
        }
        let updates = columns
            .iter()
            .skip(if journal { 2 } else { 1 })
            .map(|k| format!("{k}=excluded.{k}"))
            .collect::<Vec<_>>()
            .join(",");
        let q = format!(
            "INSERT INTO {}({}) VALUES ({}) ON CONFLICT({}) DO UPDATE SET {updates}",
            self.name,
            columns.join(","),
            vec!["?"; columns.len()].join(","),
            if journal { "session_id,seq" } else { "id" }
        );
        db.execute(&q, params_from_iter(values))?;
        Ok(())
    }
}
fn is_timestamp(col: &str) -> bool {
    matches!(
        col,
        "created_at" | "updated_at" | "resolved_at" | "last_fired" | "next_fire" | "used_at" | "at"
    )
}

impl Store {
    pub fn open(dir: &Path) -> Result<Self> {
        ensure!(!dir.as_os_str().is_empty(), "data directory is required");
        fs::DirBuilder::new()
            .recursive(true)
            .mode(0o700)
            .create(dir)?;
        for name in ["orb.db", "orb.db-wal", "orb.db-shm", "orb.db-journal"] {
            let file = dir.join(name);
            if let Ok(m) = file.symlink_metadata() {
                ensure!(m.is_file() && m.nlink() == 1, "unsafe SQLite file");
            }
        }
        let path = dir.join("orb.db");
        // Restrict the inode through its descriptor before SQLite creates
        // sidecars. No symlink traversal or URI interpretation is needed.
        let handle = fs::OpenOptions::new()
            .read(true)
            .write(true)
            .create(true)
            .truncate(false)
            .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
            .mode(0o600)
            .open(&path)?;
        let meta = handle.metadata()?;
        ensure!(meta.is_file() && meta.nlink() == 1, "unsafe SQLite file");
        handle.set_permissions(fs::Permissions::from_mode(0o600))?;
        drop(handle);
        let mut db = Connection::open_with_flags(
            &path,
            rusqlite::OpenFlags::SQLITE_OPEN_READ_WRITE
                | rusqlite::OpenFlags::SQLITE_OPEN_NO_MUTEX
                | rusqlite::OpenFlags::SQLITE_OPEN_NOFOLLOW,
        )?;
        db.busy_timeout(Duration::from_millis(5000))?;
        db.execute_batch(
            "PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON;",
        )?;
        migrate(&mut db)?;
        let tx = db.transaction_with_behavior(TransactionBehavior::Immediate)?;
        import_legacy(&tx, dir)?;
        tx.commit()?;
        for name in ["orb.db-wal", "orb.db-shm"] {
            let path = dir.join(name);
            if path.exists() {
                let handle = fs::OpenOptions::new()
                    .read(true)
                    .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
                    .open(path)?;
                let meta = handle.metadata()?;
                ensure!(meta.is_file() && meta.nlink() == 1, "unsafe SQLite sidecar");
                handle.set_permissions(fs::Permissions::from_mode(0o600))?;
            }
        }
        Ok(Self {
            db: Arc::new(Mutex::new(db)),
            data_dir: Arc::new(dir.to_owned()),
            handler: Default::default(),
            updates: tokio::sync::broadcast::channel(128).0,
        })
    }
    pub fn with<T>(&self, f: impl FnOnce(&Connection) -> Result<T>) -> Result<T> {
        let db = self
            .db
            .lock()
            .map_err(|_| anyhow::anyhow!("database unavailable"))?;
        f(&db)
    }
    pub fn write<T>(&self, f: impl FnOnce(&Connection) -> Result<T>) -> Result<T> {
        self.with(|db| {
            let tx = rusqlite::Transaction::new_unchecked(db, TransactionBehavior::Immediate)?;
            let value = f(&tx)?;
            tx.commit()?;
            Ok(value)
        })
    }
    pub fn snapshot(&self) -> Result<Value> {
        self.with(|db|{
            let tx=db.unchecked_transaction()?;
            let mut sessions=SESSIONS.read(&tx,&[])?;
            sessions.extend(BRANCH.read(&tx,&[])?);
            sessions.sort_by(|a,b|b["UpdatedAt"].as_str().cmp(&a["UpdatedAt"].as_str()));
            let mut turns=TURNS.read(&tx,&[])?;
            turns.reverse();
            let tasks=payloads(&tx,"SELECT payload_json FROM runtime_tasks ORDER BY rtrim(updated_at,'Z') DESC,id")?;
            let onboarded:bool=tx.query_row("SELECT EXISTS(SELECT 1 FROM meta WHERE key='onboarded' AND value='1')",[],|r|r.get(0))?;
            let mut v=json!({"Onboarded":onboarded,"Conversation":turns,"Tasks":tasks,"Sessions":sessions,"Feed":FEED.read(&tx,&[])?,"Triggers":TRIGGERS.read(&tx,&[])?,"Skills":SKILLS.read(&tx,&[])?,"Facts":FACTS.read(&tx,&[])?});
            if let Some(mut settings)=SETTINGS.read(&tx,&[])?.pop(){
                for field in ["SelfImprove","Theme"]{
                    if let Some(value)=tx.query_row("SELECT value FROM meta WHERE key=?",[format!("settings/{field}")],|r|r.get::<_,String>(0)).optional()?{
                        settings[field]=json!(value);
                    }
                }
                v["Settings"]=settings;
            }
            tx.commit()?;
            Ok(v)
        })
    }
    pub fn save_settings(&self, v: &Value) -> Result<()> {
        self.write(|db| {
            SETTINGS.save(db, v)?;
            for key in ["SelfImprove", "Theme"] {
                if let Some(text) = v[key].as_str() {
                    db.execute(
                        "INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)",
                        params![format!("settings/{key}"), text],
                    )?;
                }
            }
            Ok(())
        })
    }
    pub fn set_onboarded(&self) -> Result<()> {
        self.with(|db|{db.execute("INSERT INTO meta(key,value) VALUES('onboarded','1') ON CONFLICT(key) DO UPDATE SET value='1'",[])?;Ok(())})
    }
    pub fn agent_prefs(&self) -> Result<Value> {
        self.with(|db| {
            let mut prefs = json!({});
            let mut q = db.prepare("SELECT agent_id,enabled FROM agent_prefs")?;
            let mut rows = q.query([])?;
            while let Some(r) = rows.next()? {
                prefs[r.get::<_, String>(0)?] = json!(r.get::<_, bool>(1)?);
            }
            Ok(prefs)
        })
    }
    pub fn save_agent_pref(&self, id: &str, enabled: bool) -> Result<()> {
        ensure!(!id.is_empty(), "missing agent id");
        self.with(|db|{db.execute("INSERT INTO agent_prefs VALUES (?,?) ON CONFLICT(agent_id) DO UPDATE SET enabled=excluded.enabled",params![id,enabled])?;Ok(())})
    }
    pub fn save_session(&self, v: &Value) -> Result<()> {
        if v["Role"] != "project" || v["Owner"] != "local" {
            return self.with(|db| SESSIONS.save(db, v));
        }
        let previous = self.write(|db| {
            let raw: Option<String> = db
                .query_row(
                    "SELECT pending_json FROM sessions WHERE id=?",
                    [string(v, "ID")],
                    |r| r.get(0),
                )
                .optional()?;
            let old: Value = raw
                .filter(|s| !s.is_empty())
                .as_deref()
                .map(serde_json::from_str)
                .transpose()?
                .unwrap_or_default();
            SESSIONS.save(db, v)?;
            save_binding(db, v)?;
            Ok(old)
        })?;
        if v["Status"] == "starting"
            && !string(v, "GoalID").is_empty()
            && !string(v, "Cwd").is_empty()
            && let Err(err) = self.see_goal_folder(&string(v, "GoalID"), &string(v, "Cwd"))
        {
            tracing::debug!(%err,"session directory unavailable for project filing");
        }
        if previous != v["Pending"]
            && let Err(err) = self.sync_decision(v, &previous)
        {
            tracing::warn!(%err,"could not mirror branch permission");
        }
        Ok(())
    }
    pub fn save_gateway_session(&self, v: &Value) -> Result<()> {
        self.with(|db| save_binding(db, v))
    }
    pub fn gateway_sessions(&self) -> Result<Vec<Value>> {
        self.with(|db| payloads(db, "SELECT payload_json FROM gateway_sessions ORDER BY id"))
    }
    pub fn save_trigger(&self, v: &Value) -> Result<()> {
        self.with(|db| TRIGGERS.save(db, v))
    }
    pub fn save_skill(&self, v: &Value) -> Result<()> {
        self.with(|db| SKILLS.save(db, v))
    }
    pub fn save_fact(&self, v: &Value) -> Result<()> {
        self.with(|db| FACTS.save(db, v))
    }
    pub fn save_feed_item(&self, v: &Value) -> Result<()> {
        self.with(|db| FEED.save(db, v))?;
        let _ = self
            .updates
            .send(json!({"kind":"","id":"","type":"action.updated"}));
        Ok(())
    }
    pub fn feed(&self) -> Result<Vec<Value>> {
        self.with(|db| FEED.read(db, &[]))
    }
    pub fn delete_trigger(&self, id: &str) -> Result<()> {
        self.with(|db| {
            db.execute("DELETE FROM triggers WHERE id=?", [id])?;
            Ok(())
        })
    }
    pub fn delete_fact(&self, id: &str) -> Result<()> {
        self.with(|db| {
            db.execute("DELETE FROM facts WHERE id=?", [id])?;
            Ok(())
        })
    }
    pub fn delete_skill(&self, id: &str) -> Result<()> {
        self.with(|db| {
            db.execute("DELETE FROM skills WHERE id=?", [id])?;
            Ok(())
        })
    }
    pub fn timeline(&self, id: &str) -> Result<Value> {
        self.with(|db| {
            let branch: bool = db.query_row(
                "SELECT EXISTS(SELECT 1 FROM branch_sessions WHERE id=?)",
                [id],
                |r| r.get(0),
            )?;
            Ok(json!(
                if branch { BRANCH_ENTRIES } else { ENTRIES }.read(db, &[id])?
            ))
        })
    }
    pub fn append_entry(&self, id: &str, v: &Value) -> Result<()> {
        let mut entry = v.clone();
        ensure!(entry.is_object(), "invalid entry");
        entry["SessionID"] = json!(id);
        self.with(|db| ENTRIES.save(db, &entry))?;
        if v["Kind"] == "permission"
            && let Err(err) = self.log_decision(id, v)
        {
            tracing::warn!(%err,"could not mirror permission answer");
        }
        Ok(())
    }
    pub fn save_branch_journal(&self, session: &Value, entries: &[Value]) -> Result<()> {
        self.write(|db| {
            BRANCH.save(db, session)?;
            let id = string(session, "ID");
            db.execute("DELETE FROM branch_entries WHERE session_id=?", [&id])?;
            for entry in &entries[entries.len().saturating_sub(400)..] {
                let mut entry = entry.clone();
                ensure!(entry.is_object(), "invalid entry");
                entry["SessionID"] = json!(id);
                BRANCH_ENTRIES.save(db, &entry)?;
            }
            Ok(())
        })
    }
    pub fn save_turn(&self, v: &Value) -> Result<()> {
        self.write(|db|{
            TURNS.save(db,v)?;
            context::upsert(db,&json!({"id":v["ID"],"kind":"turn","title":v["Speaker"],"body":v["Text"],"updated_at":v["At"]}))
        })
    }
    pub fn save_task(&self, v: &Value) -> Result<()> {
        self.write(|db| save_task(db, v))?;
        if v["Owner"] == "local"
            && matches!(
                v["State"].as_str(),
                Some("completed" | "failed" | "cancelled")
            )
            && let Err(err) = self.terminal_receipt(&string(v, "ID"))
        {
            tracing::warn!(%err,"could not deliver terminal result to surface");
        }
        Ok(())
    }
    pub fn save_note(&self, id: &str, title: &str, body: &str) -> Result<()> {
        ensure!(!id.is_empty(), "missing receipt id");
        let at = Utc::now();
        let note =
            json!({"id":id,"title":redact(title),"body":redact(body),"state":"note","at":at});
        self.with(|db| {
            db.execute(
                "INSERT INTO work_results VALUES (?,'local','voice',?,?) ON CONFLICT DO NOTHING",
                params![id, at.timestamp_nanos_opt(), serde_json::to_vec(&note)?],
            )?;
            Ok(())
        })
    }
    pub fn schedule_allowed(&self, id: &str) -> Result<bool> {
        self.with(|db| Ok(db.query_row("SELECT NOT EXISTS(SELECT 1 FROM board_heads h JOIN board_revisions r USING(goal_id,revision), json_each(CAST(r.snapshot AS TEXT),'$.triggerIds') t WHERE t.value=? AND (h.deleted<>0 OR json_extract(CAST(r.snapshot AS TEXT),'$.state')<>'active' OR json_extract(CAST(r.snapshot AS TEXT),'$.status')='archived'))",[id],|r|r.get(0))?))
    }
}
fn save_task(db: &Connection, v: &Value) -> Result<()> {
    let id = string(v, "ID");
    ensure!(!id.is_empty(), "missing task id");
    let updated = stamp(&string(v, "UpdatedAt"))?;
    db.execute("INSERT INTO runtime_tasks VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET payload_json=excluded.payload_json,updated_at=excluded.updated_at",params![id,serde_json::to_string(v)?,updated])?;
    record_result(db, v)
}
fn record_result(db: &Connection, v: &Value) -> Result<()> {
    let state = string(v, "State");
    if !matches!(state.as_str(), "completed" | "failed" | "cancelled") {
        return Ok(());
    }
    let body = string(v, if state == "failed" { "Error" } else { "Result" });
    let at = stamp(&string(v, "UpdatedAt"))?;
    let nanos = if at.is_empty() {
        0
    } else {
        DateTime::parse_from_rfc3339(&at)?
            .timestamp_nanos_opt()
            .context("time outside receipt range")?
    };
    let mut r = json!({"id":v["ID"],"state":state,"body":redact(&body),"at":if at.is_empty(){ZERO}else{&at}});
    if v["Sessions"].as_array().is_some_and(|s| !s.is_empty()) {
        r["sessions"] = v["Sessions"].clone();
    }
    let files: Vec<_> = v["Artifacts"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|a| a["Ref"].as_str())
        .filter(|a| !a.is_empty())
        .map(redact)
        .collect();
    if !files.is_empty() {
        r["files"] = json!(files);
    }
    db.execute(
        "INSERT INTO work_results VALUES (?,?,?,?,?) ON CONFLICT DO NOTHING",
        params![
            string(v, "ID"),
            string(v, "Owner"),
            string(v, "ConversationID"),
            nanos,
            serde_json::to_vec(&r)?
        ],
    )?;
    Ok(())
}
fn save_binding(db: &Connection, v: &Value) -> Result<()> {
    let id = string(v, "ID");
    ensure!(!id.is_empty(), "missing gateway session id");
    db.execute("INSERT INTO gateway_sessions VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET agent_id=excluded.agent_id,owner=excluded.owner,role=excluded.role,payload_json=excluded.payload_json,updated_at=excluded.updated_at",params![id,string(v,"AgentID"),string(v,"Owner"),string(v,"Role"),serde_json::to_string(v)?,stamp(&string(v,"UpdatedAt"))?])?;
    Ok(())
}
fn payloads(db: &Connection, query: &str) -> Result<Vec<Value>> {
    let mut q = db.prepare(query)?;
    let mut rows = q.query([])?;
    let mut result = Vec::new();
    while let Some(row) = rows.next()? {
        result.push(serde_json::from_str(&row.get::<_, String>(0)?)?);
    }
    Ok(result)
}
fn import_legacy(db: &Connection, dir: &Path) -> Result<()> {
    for (name, table) in [
        ("tasks.json", "runtime_tasks"),
        ("sessions.json", "gateway_sessions"),
    ] {
        if db
            .query_row(&format!("SELECT 1 FROM {table} LIMIT 1"), [], |r| {
                r.get::<_, i64>(0)
            })
            .optional()?
            .is_some()
        {
            continue;
        }
        let path = dir.join(name);
        match path.symlink_metadata() {
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => continue,
            Ok(meta) if meta.is_file() => {}
            _ => bail!("invalid journal file {name}"),
        }
        let file = fs::OpenOptions::new()
            .read(true)
            .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
            .open(path)?;
        let meta = file.metadata()?;
        ensure!(meta.is_file() && meta.nlink() == 1, "unsafe legacy journal");
        let rows: Option<Vec<Value>> = serde_json::from_reader(std::io::BufReader::new(file))
            .with_context(|| format!("read {name}"))?;
        for v in rows.unwrap_or_default() {
            if table == "runtime_tasks" {
                save_task(db, &v)?
            } else {
                save_binding(db, &v)?
            }
        }
    }
    for v in payloads(
        db,
        "SELECT payload_json FROM runtime_tasks WHERE NOT EXISTS (SELECT 1 FROM work_results WHERE receipt=runtime_tasks.id)",
    )? {
        record_result(db, &v)?;
    }
    Ok(())
}

pub(crate) fn feed_rows(db: &Connection) -> Result<Vec<Value>> {
    FEED.read(db, &[])
}

// The Go driver supplies fresh, populated and pre-migration temporary DBs.
#[cfg(test)]
#[path = "../../tests/dbinterop/driver.rs"]
mod dbinterop;
