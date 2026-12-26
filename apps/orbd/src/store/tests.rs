use super::*;

#[test]
fn upgrade_without_overwriting_go_rows() -> Result<()> {
    let temp = tempfile::tempdir()?;
    let db = Connection::open(temp.path().join("orb.db"))?;
    db.execute_batch(
        "CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY,applied_at TEXT NOT NULL)",
    )?;
    for (i, sql) in MIGRATIONS.iter().take(2).enumerate() {
        db.execute_batch(sql)?;
        db.execute(
            "INSERT INTO schema_migrations VALUES (?,?)",
            params![i + 1, now()],
        )?;
    }
    db.execute("INSERT INTO settings VALUES(1,'en','balanced','ask','/workspace','local','qwen','','','','','')",[])?;
    drop(db);
    let store = Store::open(temp.path())?;
    let mut settings = store.snapshot()?["Settings"].clone();
    assert_eq!(settings["BrainModel"], "qwen");
    settings["ASRSource"] = json!("local");
    settings["Suggestions"] = json!(["  spaced  ", "", "a", "b", "c", "d", "e", "f"]);
    store.save_settings(&settings)?;
    store.set_onboarded()?;
    store.save_agent_pref("local", true)?;
    let task = json!({"ID":"r","State":"completed","Owner":"local","Result":"token=secret","UpdatedAt":now()});
    store.save_task(&task)?;
    store.save_task(&json!({"ID":"r","State":"completed","Owner":"local","Result":"revision","UpdatedAt":now()}))?;
    drop(store);
    let store = Store::open(temp.path())?;
    let state = store.snapshot()?;
    assert_eq!(
        state["Settings"]["Suggestions"],
        json!(["spaced", "a", "b", "c", "d", "e"])
    );
    assert_eq!(state["Settings"]["ASRSource"], "local");
    assert_eq!(state["Onboarded"], true);
    assert_eq!(store.agent_prefs()?["local"], true);
    store.with(|db| {
        let data: Vec<u8> = db.query_row("SELECT result FROM work_results", [], |r| r.get(0))?;
        assert_eq!(
            serde_json::from_slice::<Value>(&data)?["body"],
            "[redacted]"
        );
        assert_eq!(
            db.query_row("SELECT count(*) FROM schema_migrations", [], |r| r
                .get::<_, usize>(0))?,
            MIGRATIONS.len()
        );
        Ok(())
    })
}
#[test]
fn failed_import_rolls_back_both_journals() -> Result<()> {
    let temp = tempfile::tempdir()?;
    fs::write(temp.path().join("tasks.json"), br#"[{"ID":"record"}]"#)?;
    fs::write(temp.path().join("sessions.json"), b"[")?;
    assert!(Store::open(temp.path()).is_err());
    let db = Connection::open(temp.path().join("orb.db"))?;
    assert_eq!(
        db.query_row("SELECT count(*) FROM runtime_tasks", [], |r| r
            .get::<_, i64>(0))?,
        0
    );
    Ok(())
}
#[test]
fn journal_and_bilingual_search_are_scoped() -> Result<()> {
    let temp = tempfile::tempdir()?;
    let store = Store::open(temp.path())?;
    store.save_branch_journal(
        &json!({"ID":"branch","Status":"waiting","Pending":{"ID":"prompt"}}),
        &[json!({"Seq":3,"Kind":"tool","Text":"checking"})],
    )?;
    assert_eq!(store.timeline("branch")?[0]["Text"], "checking");
    for (id, speaker) in [("1", "user"), ("2", "orb")] {
        store.save_turn(&json!({"ID":id,"Speaker":speaker,"At":now(),"Text":"Latency with 互斥竞态 conditions","Done":true}))?;
    }
    let matches = store.search_context(
        &json!({"text":"竞态 latency","speaker":"user","kinds":["turn"],"limit":1}),
    )?;
    assert_eq!(matches[0]["record"]["id"], "1");
    assert!(store.search_context(&json!({"text":"orb"}))?.is_empty());
    store.save_turn(&json!({"ID":"1","Text":"replacement","Speaker":"user"}))?;
    assert_eq!(store.search_context(&json!({"text":"latency"}))?.len(), 1);
    assert!(
        store
            .search_context(&json!({"text":"latency","speaker":"user","kinds":["goal"]}))
            .is_err()
    );
    Ok(())
}
#[test]
fn reject_sqlite_links_without_touching_their_target() -> Result<()> {
    use std::os::unix::fs::symlink;
    let temp = tempfile::tempdir()?;
    let external = temp.path().join("unrelated");
    fs::write(&external, "ordinary text")?;
    for name in [
        "orb.db",
        "orb.db-wal",
        "orb.db-shm",
        "orb.db-journal",
        "tasks.json",
        "sessions.json",
    ] {
        let dir = temp.path().join(format!("case-{name}"));
        fs::create_dir(&dir)?;
        symlink(&external, dir.join(name))?;
        assert!(Store::open(&dir).is_err(), "{name}");
        assert_eq!(fs::read_to_string(&external)?, "ordinary text");
    }
    let hard = temp.path().join("case-hardlink");
    fs::create_dir(&hard)?;
    fs::hard_link(&external, hard.join("orb.db"))?;
    assert!(Store::open(&hard).is_err());
    assert_eq!(fs::read_to_string(&external)?, "ordinary text");
    Ok(())
}
