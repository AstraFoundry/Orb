use super::*;
use std::fs;

fn runtime(dir: &Path) -> Runtime {
    Runtime::open(
        dir,
        Store::open(dir).unwrap(),
        Host::new(),
        CancellationToken::new(),
    )
    .unwrap()
}

#[tokio::test]
async fn invalid_settings_have_no_partial_effect_after_restart() {
    let tmp = tempfile::tempdir().unwrap();
    let rt = runtime(tmp.path());
    rt.dispatch("settings",json!({"settings":{"Language":"en","Approval":"ask","Suggestions":["  pending  ","","next"]}})).await.unwrap();
    for bad in [
        json!({"Approval":"allow-reads","Unknown":true}),
        json!({"Approval":null}),
        json!({"Voice":23}),
        json!({"Suggestions":["go",null]}),
    ] {
        assert!(
            rt.dispatch("settings", json!({"settings":bad}))
                .await
                .is_err()
        );
        assert_eq!(rt.settings()["Approval"], "ask");
    }
    rt.shutdown().await;
    drop(rt);
    let rt = runtime(tmp.path());
    assert_eq!(rt.settings()["Suggestions"], json!(["pending", "next"]));
    assert_eq!(rt.settings()["Approval"], "ask");
    rt.shutdown().await;
}

#[tokio::test]
async fn shutdown_closes_admission_only_after_work_finishes() {
    let tmp = tempfile::tempdir().unwrap();
    let rt = runtime(tmp.path());
    let work = rt.admit().unwrap();
    assert!(!rt.prepare_shutdown());
    drop(work);
    assert!(rt.prepare_shutdown());
    assert!(rt.prepare_shutdown());
    assert!(rt.dispatch("completeOnboarding", json!({})).await.is_err());
    assert_eq!(rt.snapshot()["Onboarded"], false);
    rt.shutdown().await;
}

#[tokio::test]
async fn abandoned_turns_are_reconciled_once_without_relaunching_any_agent() {
    let tmp = tempfile::tempdir().unwrap();
    let store = Store::open(tmp.path()).unwrap();
    let at = now();
    store.save_session(&json!({"ID":"s1","Cwd":tmp.path(),"Status":"waiting","Pending":{"ID":"pending"},"CreatedAt":at,"UpdatedAt":at})).unwrap();
    store.save_task(&json!({"Owner":"local","ID":"r1","State":"delegated","Sessions":["s1"],"CreatedAt":at,"UpdatedAt":at})).unwrap();
    drop(store);
    for _ in 0..2 {
        let rt = runtime(tmp.path());
        let snapshot = rt.snapshot();
        assert_eq!(snapshot["Tasks"][0]["State"], "failed");
        assert_eq!(snapshot["Sessions"][0]["Status"], "failed");
        assert!(snapshot["Sessions"][0]["Pending"].is_null());
        assert!(
            rt.dispatch(
                "answer",
                json!({"id":"s1","request_id":"pending","option_id":"yes"})
            )
            .await
            .is_err()
        );
        let receipts = rt
            .store()
            .with(|db| {
                Ok(db.query_row(
                    "SELECT COUNT(*) FROM work_results WHERE receipt='r1'",
                    [],
                    |row| row.get::<_, i64>(0),
                )?)
            })
            .unwrap();
        assert_eq!(receipts, 1);
        rt.shutdown().await;
    }
}

#[test]
fn paired_markdown_generation_survives_restart_and_refuses_ambiguous_edits() {
    let tmp = tempfile::tempdir().unwrap();
    let rt = runtime(tmp.path());
    rt.memory_action(&json!({"action":"append","document":"user","content":"Brief answers"}))
        .unwrap();
    rt.memory_action(&json!({"action":"append","document":"memory","content":"east east"}))
        .unwrap();
    let revision = fs::read_to_string(tmp.path().join("memory/default/current")).unwrap();
    assert!(
        rt.memory_action(
            &json!({"action":"replace","document":"memory","old_text":"east","new_text":"north"})
        )
        .is_err()
    );
    assert_eq!(
        fs::read_to_string(tmp.path().join("memory/default/current")).unwrap(),
        revision
    );
    assert!(
        rt.memory_action(
            &json!({"action":"append","document":"memory","content":"password=redacted"})
        )
        .is_err()
    );
    drop(rt);
    let rt = runtime(tmp.path());
    assert!(rt.preferences().unwrap().contains("Brief answers"));
    assert_eq!(
        rt.memory_action(&json!({"action":"read","document":"memory"}))
            .unwrap()["content"],
        "east east"
    );
}

#[test]
fn skill_files_must_be_contained_regular_files() {
    let tmp = tempfile::tempdir().unwrap();
    let root = tmp.path().join("skills/work/status");
    fs::create_dir_all(&root).unwrap();
    fs::write(
        root.join("SKILL.md"),
        "---\nname: Status\n---\nCheck results.",
    )
    .unwrap();
    fs::write(tmp.path().join("private"), "hidden").unwrap();
    std::os::unix::fs::symlink(tmp.path().join("private"), root.join("alias")).unwrap();
    let rt = runtime(tmp.path());
    let v = rt
        .skill_read("view_skill", &json!({"name":"Status"}))
        .unwrap();
    assert!(s(&v, "text").contains("Check results."));
    for name in ["alias", "../../../private", "/private"] {
        assert!(
            rt.skill_read("view_skill", &json!({"name":"Status","file":name}))
                .is_err()
        );
    }
}

#[tokio::test]
async fn nondelegating_comment_cannot_open_a_task_or_treat_a_mention_as_a_mount() {
    let tmp = tempfile::tempdir().unwrap();
    let rt = runtime(tmp.path());
    let event = json!({"type":"reply","kind":"goal","id":"g1","text":"@agent please discuss","commentId":"r","agent":"codex","context":"A discussion."});
    assert!(rt.surface_event(event).await.is_err());
    assert!(items(&rt.snapshot()["Tasks"]).is_empty());
    rt.shutdown().await;
}

#[tokio::test]
async fn removed_subscription_cannot_be_reactivated_by_the_agent() {
    let tmp = tempfile::tempdir().unwrap();
    let rt = runtime(tmp.path());
    let spec = json!({"name":"Update","kind":"schedule","spec":"0 9 * * 1-5","instruction":"Report progress."});
    let created = rt.subscription("subscribe", &spec).unwrap();
    let key = s(&created, "id");
    rt.trigger("enableTrigger", key, false).unwrap();
    assert_eq!(rt.snapshot()["Triggers"][0]["Enabled"], false);
    rt.subscription("unsubscribe", &created).unwrap();
    assert!(rt.trigger("enableTrigger", key, true).is_err());
    assert!(rt.subscription("subscribe",&json!({"spec":"*/0 * * * *","name":"Update","kind":"schedule","instruction":"Report progress."})).is_err());
    drop(rt);
    assert_eq!(runtime(tmp.path()).snapshot()["Triggers"], json!([]));
}
