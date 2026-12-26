// Invoked by the Go integration test, never from production code.
use super::*;

#[test]
#[ignore = "run via go test -tags=rustinterop -count=1 ./tests/dbinterop"]
fn cross_language() -> Result<()> {
    let root = std::path::PathBuf::from(
        std::env::var_os("ORB_DB_INTEROP_ROOT").context("missing Go tempdir")?,
    );
    ensure!(
        fs::read(root.join("test.marker"))? == b"rustinterop",
        "expected the isolated Go test directory"
    );
    for mode in ["go", "rust", "upgrade"] {
        let dir = root.join(mode);
        let store = Store::open(&dir)?;
        let state = store.snapshot()?;
        match mode {
            "go" => {
                assert_eq!(state["Settings"]["Language"], "zh-CN");
                assert_eq!(state["Settings"]["BrainBaseURL"], "https://example.org");
                assert_eq!(state["Settings"]["Orb"]["material"], "glass");
                assert_eq!(
                    state["Settings"]["Suggestions"],
                    json!(["检查迁移", "Read notes"])
                );
                assert_eq!(state["Sessions"][0]["Activity"], "building");
                assert_eq!(state["Tasks"][0]["State"], "delegated");
                assert_eq!(state["Conversation"][0]["Text"], "问候");
                assert_eq!(state["Feed"][0]["Urgent"], true);
                assert_eq!(store.timeline("s")?[0]["Tool"]["Output"], "go-output");
                assert_eq!(store.timeline("b")?[0]["Text"], "go-branch");
                assert_eq!(store.gateway_sessions()?[0]["RemoteID"], "native");
                assert_eq!(store.agent_prefs()?["assistant"], true);
            }
            "upgrade" => {
                assert_eq!(state["Settings"]["BrainModel"], "legacy");
                assert_eq!(state["Settings"]["Language"], "en");
            }
            _ => assert!(state.get("Settings").is_none()),
        }
        let mut settings = state.get("Settings").cloned().unwrap_or_else(|| json!({}));
        settings["BrainModel"] = json!("updated");
        settings["ASRSource"] = json!("local");
        settings["Suggestions"] = json!(["Next revision", "归档"]);
        store.save_settings(&settings)?;
        store.set_onboarded()?;
        let at = "2026-11-04T12:00:00.123456789Z";
        store.save_session(&json!({"ID":"s","AgentID":"assistant","Status":"idle","CreatedAt":at,"UpdatedAt":at,"Activity":"finished"}))?;
        store.append_entry(
            "s",
            &json!({"Seq":2,"Kind":"agent","Text":"from Rust","At":at}),
        )?;
        store.save_branch_journal(&json!({"ID":"b","AgentID":"assistant","Title":"branch","Status":"idle","CreatedAt":at,"UpdatedAt":at}),&[json!({"Seq":7,"Kind":"agent","Text":"rust-branch","At":at})])?;
        store.save_turn(
            &json!({"ID":"rust-turn","Speaker":"orb","Text":"答复","At":at,"Done":true}),
        )?;
        store.save_task(&json!({"ID":"job","Owner":"local","Objective":"exercise storage","Origin":"client","State":"completed","Result":"rust result","UpdatedAt":at,"CreatedAt":at,"Sessions":["s"],"Artifacts":[{"Kind":"file","Ref":"summary.md"}]}))?;
        store.save_gateway_session(&json!({"ID":"s","AgentID":"assistant","RemoteID":"rust-native","Owner":"local","Role":"project","CreatedAt":at,"UpdatedAt":at}))?;
        store.save_agent_pref("assistant", false)?;
        let goal = store.open_goal(
            "Go ↔ Rust",
            "Check the receipt",
            &json!({"text":"review","taskId":"job"}),
        )?;
        assert_eq!(goal["board"]["lastSuccess"], "job");
        fs::write(dir.join("goal.id"), goal["id"].as_str().context("goal ID")?)?;
    }
    Ok(())
}
