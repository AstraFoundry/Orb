// All package content is generated under a private temporary directory.
// No network, provider, Keychain or installed plugin is required.
use super::*;
use axum::{
    Router,
    body::{Body, to_bytes},
    http::{Request, StatusCode},
    routing::any,
};
use std::os::unix::fs::{PermissionsExt, symlink};
use tempfile::{TempDir, tempdir};
use tower::ServiceExt;

fn open(root: &Path) -> Plugins {
    Plugins::open(root, watch::channel(0).0, CancellationToken::new()).unwrap()
}

fn sample() -> Value {
    json!({"id":"times","spec":1,"name":"Times","description":"A clock.","version":"1.0.0","permissions":["window","harness"],
        "contributes":{"pages":[{"id":"today","title":"Today","entry":"app.html"}],
        "cards":[{"id":"small","slot":"home.board","view":"card.json"}],
        "patches":[{"plugin":"orb.voice","settings":{"onset_ms":80}}],
        "prompts":[{"slot":"agent.main","file":"note.md"}]}})
}

fn write_manifest(dir: &Path, manifest: &Value) {
    fs::write(dir.join(disk::MANIFEST), manifest.to_string()).unwrap();
}

fn source() -> TempDir {
    let src = tempdir().unwrap();
    write_manifest(src.path(), &sample());
    fs::write(src.path().join("app.html"), "<p>Local</p>").unwrap();
    fs::write(src.path().join("note.md"), "Daily plan").unwrap();
    let card =
        json!({"title":"Small","source":{"kind":"static"},"tree":{"type":"text","text":"Ready"}});
    fs::write(src.path().join("card.json"), card.to_string()).unwrap();
    src
}

async fn install(host: &Plugins, src: &Path) {
    host.mutate("installPlugin", &json!({"text":src}))
        .await
        .unwrap();
}

async fn enable(host: &Plugins) {
    host.mutate("enablePlugin", &json!({"id":"times","on":true}))
        .await
        .unwrap();
}

#[tokio::test]
async fn protected_builtins_typed_settings_and_persistent_undo() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    assert_eq!(
        list(&host.snapshot()["Plugins"]).len(),
        catalog::BUILT_INS.len()
    );
    for id in ["orb.evals", "orb.approval", "orb.plugins"] {
        for cmd in ["removePlugin", "enablePlugin", "configurePlugin"] {
            assert!(
                host.mutate(cmd, &json!({"id":id,"on":false,"raw":{"enabled":false}}))
                    .await
                    .is_err()
            );
        }
        assert!(host.enabled(id));
    }
    for bad in [
        json!({"onset_ms":401}),
        json!({"onset_ms":"120"}),
        json!({"other":true}),
        json!({"reply_length":"always"}),
    ] {
        assert!(
            host.mutate("configurePlugin", &json!({"id":"orb.voice","raw":bad}))
                .await
                .is_err()
        );
    }
    assert_eq!(host.effective("orb.voice")["onset_ms"], 120);
    host.mutate(
        "configurePlugin",
        &json!({"id":"orb.voice","raw":{"onset_ms":150}}),
    )
    .await
    .unwrap();
    let change = host.snapshot()["Changes"][0]["id"].clone();
    let host = open(home.path());
    assert_eq!(host.effective("orb.voice")["onset_ms"], 150);
    host.mutate("undoChange", &json!({"id":change}))
        .await
        .unwrap();
    assert_eq!(host.effective("orb.voice")["onset_ms"], 120);
    assert!(
        host.mutate("undoChange", &json!({"id":change}))
            .await
            .is_err()
    );
    host.mutate("enablePlugin", &json!({"id":"orb.lookout","on":false}))
        .await
        .unwrap();
    assert!(!open(home.path()).enabled("orb.lookout"));
}

#[tokio::test]
async fn generation_approval_pins_bytes_then_rollback_reloads_from_archive() {
    let home = tempdir().unwrap();
    let src = source();
    let host = open(home.path());
    install(&host, src.path()).await;
    assert!(!host.enabled("times"));
    assert!(host.feed().is_empty());
    enable(&host).await;
    assert_eq!(host.feed()[0]["ID"], "plugin-times");
    assert!(host.prompt("agent.main").is_empty());
    assert!(host.act("plugin-times", "invalid").await.is_err());
    fs::write(src.path().join("note.md"), "Second draft").unwrap();
    assert!(host.act("plugin-times", "on").await.unwrap());
    assert!(host.prompt("agent.main").contains("Daily plan"));
    assert_eq!(host.effective("orb.voice")["onset_ms"], 80);
    assert_eq!(host.snapshot()["Views"][0]["tree"]["text"], "Ready");
    host.mutate("reloadPlugin", &json!({"id":"times"}))
        .await
        .unwrap();
    assert!(host.prompt("agent.main").contains("Second draft"));
    let mut next = sample();
    next["permissions"]
        .as_array_mut()
        .unwrap()
        .push("feed".into());
    write_manifest(src.path(), &next);
    host.mutate("reloadPlugin", &json!({"id":"times"}))
        .await
        .unwrap();
    assert_eq!(host.feed().len(), 1);
    assert_eq!(host.scope("times").unwrap().n, 2);
    assert!(host.act("plugin-times", "not-now").await.unwrap());
    assert!(host.feed().is_empty());
    host.mutate("rollbackPlugin", &json!({"id":"times","n":1}))
        .await
        .unwrap();
    let host = open(home.path());
    host.restore().await;
    assert!(host.prompt("agent.main").contains("Daily plan"));
    host.mutate("removePlugin", &json!({"id":"times"}))
        .await
        .unwrap();
    assert_eq!(host.effective("orb.voice")["onset_ms"], 120);
    assert_eq!(
        fs::read_to_string(src.path().join("note.md")).unwrap(),
        "Second draft"
    );
    let change = host.snapshot()["Changes"][0]["id"].clone();
    host.mutate("undoChange", &json!({"id":change}))
        .await
        .unwrap();
    assert_eq!(host.scope("times").unwrap().n, 1);
}

#[tokio::test]
async fn bad_reload_does_not_displace_live_scope_and_archive_tamper_fails_closed() {
    let home = tempdir().unwrap();
    let src = source();
    let host = open(home.path());
    install(&host, src.path()).await;
    enable(&host).await;
    host.act("plugin-times", "on").await.unwrap();
    fs::write(
        src.path().join("app.html"),
        "<script src='https://example.invalid/x.js'></script>",
    )
    .unwrap();
    assert!(
        host.mutate("reloadPlugin", &json!({"id":"times"}))
            .await
            .is_err()
    );
    assert_eq!(host.scope("times").unwrap().n, 1);
    let path = home.path().join("plugins/.archive/times/1/note.md");
    fs::write(path, "Edited after approval").unwrap();
    let host = open(home.path());
    host.restore().await;
    assert!(!host.enabled("times"));
    assert_eq!(host.effective("orb.voice")["onset_ms"], 120);
    assert!(host.prompt("agent.main").is_empty());
}

#[tokio::test]
async fn staged_swap_waits_for_idle_and_duplicate_patches_are_rejected() {
    let home = tempdir().unwrap();
    let src = source();
    let host = open(home.path());
    install(&host, src.path()).await;
    enable(&host).await;
    host.0.busy.store(true, Ordering::Release);
    host.act("plugin-times", "on").await.unwrap();
    assert!(!host.enabled("times"));
    host.0.busy.store(false, Ordering::Release);
    host.watch(&mut HashMap::new()).await;
    assert!(host.enabled("times"));
    let mut second = sample();
    second["id"] = "another".into();
    let other = source();
    write_manifest(other.path(), &second);
    install(&host, other.path()).await;
    host.mutate("enablePlugin", &json!({"id":"another","on":true}))
        .await
        .unwrap();
    assert!(host.act("plugin-another", "on").await.is_err());
    assert!(!host.enabled("another"));
    assert_eq!(host.effective("orb.voice")["onset_ms"], 80);
}

#[tokio::test]
async fn checked_manifest_and_archive_block_escape_and_invalid_grants() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    let src = source();
    for field in [
        json!(["window"]),
        json!(["window", "harness", "root"]),
        json!(["window", "harness", "secrets"]),
    ] {
        let mut m = sample();
        m["permissions"] = field;
        write_manifest(src.path(), &m);
        assert!(manifest::check(src.path(), None).is_err());
    }
    let mut m = sample();
    m["contributes"]["patches"][0]["plugin"] = "orb.evals".into();
    write_manifest(src.path(), &m);
    assert!(manifest::check(src.path(), None).is_err());
    write_manifest(src.path(), &sample());
    assert!(disk::file(src.path(), "../app.html").is_err());
    assert!(disk::file(src.path(), "/app.html").is_err());
    symlink(home.path(), src.path().join("linked")).unwrap();
    assert!(
        host.mutate("installPlugin", &json!({"text":src.path()}))
            .await
            .is_err()
    );
    assert_eq!(list(&host.snapshot()["Changes"]).len(), 0);
}

#[tokio::test]
async fn signed_entry_is_declared_generation_specific_and_revoked_on_disable() {
    let home = tempdir().unwrap();
    let src = source();
    let host = open(home.path());
    install(&host, src.path()).await;
    enable(&host).await;
    host.act("plugin-times", "on").await.unwrap();
    let router = host
        .router(19479)
        .merge(Router::new().route("/surface/{*path}", any(|| async { StatusCode::NOT_FOUND })));
    let get = |path: &str| {
        router
            .clone()
            .oneshot(Request::builder().uri(path).body(Body::empty()).unwrap())
    };
    let snap = host.snapshot();
    let path = s(&snap["Views"][1], "web");
    let resp = get(path).await.unwrap();
    assert_eq!(resp.status(), StatusCode::OK);
    assert_eq!(resp.headers()["cache-control"], "no-store");
    assert!(
        resp.headers()["content-security-policy"]
            .to_str()
            .unwrap()
            .contains("connect-src 'none'")
    );
    assert_eq!(
        to_bytes(resp.into_body(), 1024).await.unwrap(),
        "<p>Local</p>"
    );
    for bad in [
        format!("{path}0"),
        path.replace("/1/", "/2/"),
        host.web_path("times", 1, "note.md"),
    ] {
        assert_eq!(get(&bad).await.unwrap().status(), StatusCode::FORBIDDEN);
    }
    host.mutate("enablePlugin", &json!({"id":"times","on":false}))
        .await
        .unwrap();
    assert_eq!(get(path).await.unwrap().status(), StatusCode::FORBIDDEN);
}

#[tokio::test]
async fn mcp_auth_uses_fresh_scoped_tokens_and_never_runs_before_consent() {
    let home = tempdir().unwrap();
    let src = tempdir().unwrap();
    let host = open(home.path());
    let manifest = json!({"spec":1,"id":"times","version":"1.0.0","name":"Times","description":"A clock.","permissions":["exec"],
        "contributes":{"connectors":[{"id":"math","command":"server.sh"}]}});
    write_manifest(src.path(), &manifest);
    // Minimal deterministic stdio peer, written by this test. Ids increase
    // only for requests, not notifications. No installed helpers are run.
    let file = src.path().join("server.sh");
    fs::write(
        &file,
        r#"#!/bin/sh
n=0
while IFS= read -r request; do
    case "$request" in
        *notifications/initialized*) continue;;
        *tools/list*) body='{"tools":[{"name":"count","inputSchema":{"type":"object"}}]}';;
        *tools/call*) body='{"structuredContent":{"n":5}}';;
        *) body='{}';;
    esac
    n=$((n+1))
    printf '{"jsonrpc":"2.0","id":%d,"result":%s}\n' "$n" "$body"
done
"#,
    )
    .unwrap();
    fs::set_permissions(file, fs::Permissions::from_mode(0o700)).unwrap();
    let router = host.router(19234);
    install(&host, src.path()).await;
    enable(&host).await;
    assert!(host.mcp_servers().is_empty());
    assert!(host.voice_tools().is_empty());
    host.act("plugin-times", "on").await.unwrap();
    let mcp = host.mcp_servers();
    assert_eq!(mcp.len(), 1);
    assert_eq!(host.voice_tools()[0]["function"]["name"], "times__count");
    assert_eq!(
        host.call_voice("times__count", &json!({})).await.unwrap()["n"],
        5
    );
    assert!(host.call_voice("other__count", &json!({})).await.is_err());
    let auth = s(&mcp[0]["headers"][0], "value");
    assert!(!host.snapshot().to_string().contains(auth));
    let call = |token: &str, origin: bool| {
        let mut req = Request::builder()
            .method("POST")
            .uri("/surface/plugin-mcp/times")
            .header("content-type", "application/json")
            .header("authorization", token);
        if origin {
            req = req.header("origin", "https://example.invalid");
        }
        router.clone().oneshot(
            req.body(Body::from(
                json!({"id":19,"method":"tools/call","params":{"name":"count","arguments":{}}})
                    .to_string(),
            ))
            .unwrap(),
        )
    };
    assert_eq!(
        call("Bearer invalid", false).await.unwrap().status(),
        StatusCode::FORBIDDEN
    );
    assert_eq!(
        call(auth, true).await.unwrap().status(),
        StatusCode::FORBIDDEN
    );
    let resp = call(auth, false).await.unwrap();
    assert_eq!(resp.status(), StatusCode::OK);
    let body: Value =
        serde_json::from_slice(&to_bytes(resp.into_body(), 2048).await.unwrap()).unwrap();
    assert_eq!(body["result"]["content"][0]["text"], r#"{"n":5}"#);
    host.mutate("reloadPlugin", &json!({"id":"times"}))
        .await
        .unwrap();
    assert_eq!(
        call(auth, false).await.unwrap().status(),
        StatusCode::FORBIDDEN
    );
    host.mutate("removePlugin", &json!({"id":"times"}))
        .await
        .unwrap();
    assert!(host.mcp_servers().is_empty());
}

#[tokio::test]
async fn imports_are_copied_and_keep_review_for_prompt_and_network_changes() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    let src = tempdir().unwrap();
    fs::write(
        src.path().join("SKILL.md"),
        "---\nname: week-plan\ndescription: Plan a week.\n---\nStart with Monday.",
    )
    .unwrap();
    install(&host, src.path()).await;
    assert!(!src.path().join(disk::MANIFEST).exists());
    assert!(!host.enabled("week-plan"));
    assert!(!host.0.db.read().plugins["week-plan"].dev);
    let extension = tempdir().unwrap();
    fs::write(
        extension.path().join("gemini-extension.json"),
        r#"{"name":"brief","version":"1.0.0"}"#,
    )
    .unwrap();
    fs::write(extension.path().join("GEMINI.md"), "Summarize plans.").unwrap();
    install(&host, extension.path()).await;
    host.mutate("enablePlugin", &json!({"id":"brief","on":true}))
        .await
        .unwrap();
    assert_eq!(host.feed()[0]["ID"], "plugin-brief");
    assert_eq!(host.prompt("agent.main"), "");
    host.act("plugin-brief", "on").await.unwrap();
    assert!(host.prompt("agent.main").contains("Summarize plans."));
    let plugin = tempdir().unwrap();
    fs::create_dir(plugin.path().join(".claude-plugin")).unwrap();
    fs::write(
        plugin.path().join(".claude-plugin/plugin.json"),
        r#"{"name":"plan-utils","mcpServers":{"ping":{"url":"https://example.invalid/mcp"}}}"#,
    )
    .unwrap();
    install(&host, plugin.path()).await;
    host.mutate("enablePlugin", &json!({"id":"plan-utils","on":true}))
        .await
        .unwrap();
    assert!(s(&host.feed()[0], "Body").contains("example.invalid"));
    // No approval is given to the network declaration.
    assert!(!host.enabled("plan-utils"));
    assert!(host.mcp_servers().is_empty());
}

#[tokio::test]
async fn locale_switch_only_changes_labels_and_rejects_unrecognized_manifest_fields() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    let src = source();
    fs::create_dir(src.path().join("locales")).unwrap();
    fs::write(
        src.path().join("locales/zh-Hans.json"),
        r#"{"Ready":"已准备","small":"不应替换","times":"不应替换"}"#,
    )
    .unwrap();
    install(&host, src.path()).await;
    enable(&host).await;
    host.act("plugin-times", "on").await.unwrap();
    *host.0.language.write() = "zh-Hans".into();
    let view = host.snapshot()["Views"][0].clone();
    assert_eq!(view["tree"]["text"], "已准备");
    assert_eq!(view["plugin"], "times");
    assert_eq!(view["id"], "small");
    *host.0.language.write() = "en".into();
    assert_eq!(host.snapshot()["Views"][0]["tree"]["text"], "Ready");
    let mut invalid = sample();
    invalid["contributes"]["pages"][0]["unknown"] = true.into();
    write_manifest(src.path(), &invalid);
    assert!(manifest::check(src.path(), None).is_err());
}

fn candidate(onset: u64) -> Value {
    json!({"spec":1,"id":"timing","name":"Timing","description":"Speech onset timing.","version":"1.0.0",
        "permissions":["harness"],"contributes":{"patches":[{"plugin":"orb.voice","settings":{"onset_ms":onset}}]}})
}

async fn write_draft(host: &Plugins, m: &Value) {
    host.call_planner(
        "orb_plugin_write",
        &json!({"id":"timing","path":"orb-plugin.json","content":m.to_string()}),
    )
    .await
    .unwrap();
}

async fn submit_draft(host: &Plugins, onset: u64) -> String {
    write_draft(host, &candidate(onset)).await;
    let check = host
        .call_planner("orb_plugin_check", &json!({"id":"timing"}))
        .await
        .unwrap();
    assert_eq!(check["status"], "checked", "{check}");
    let pending = host
        .call_planner(
            "orb_plugin_propose",
            &json!({"id":"timing","why":"Try a different onset."}),
        )
        .await
        .unwrap();
    assert_eq!(pending["status"], "awaiting_user");
    assert_eq!(pending["evaluated"], false);
    let feed = host.feed();
    assert_eq!(feed.len(), 1);
    s(&feed[0], "ID").to_owned()
}

#[tokio::test]
async fn offline_proposals_only_activate_through_an_independent_desktop_decision() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    let first = submit_draft(&host, 140).await;
    assert_eq!(host.effective("orb.voice")["onset_ms"], 120);
    assert!(!home.path().join("plugins/.archive/timing").exists());
    assert!(
        host.mutate("enablePlugin", &json!({"id":"timing","on":true}))
            .await
            .is_err()
    );
    assert!(
        host.call_planner("orb_plugin_discard", &json!({"id":"timing"}))
            .await
            .is_err()
    );
    assert!(
        host.call_planner("orb_plugin_approve", &json!({"id":"timing"}))
            .await
            .is_err()
    );
    assert!(host.act(&first, "not-now").await.unwrap());
    assert!(host.feed().is_empty());
    assert_eq!(host.effective("orb.voice")["onset_ms"], 120);
    let second = submit_draft(&host, 150).await;
    let host = open(home.path());
    assert_eq!(host.feed()[0]["ID"], second);
    assert!(host.act(&first, "on").await.is_err());
    assert!(host.act(&second, "on").await.unwrap());
    assert_eq!(host.effective("orb.voice")["onset_ms"], 150);
    assert!(host.act(&second, "on").await.is_err());
    let third = submit_draft(&host, 180).await;
    assert_eq!(host.effective("orb.voice")["onset_ms"], 150);
    assert!(host.act(&third, "on").await.unwrap());
    assert_eq!(host.effective("orb.voice")["onset_ms"], 180);
    let snap = host.snapshot();
    assert_eq!(snap["Changes"][0]["by"], "orb");
    host.mutate("undoChange", &json!({"id":snap["Changes"][0]["id"]}))
        .await
        .unwrap();
    assert_eq!(host.effective("orb.voice")["onset_ms"], 150);
}

#[tokio::test]
async fn planner_cannot_elevate_privileges_or_change_checked_bytes() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    for bad in [
        json!({"id":"orb.evals","path":"orb-plugin.json","content":"{}"}),
        json!({"id":"timing","path":"../note.md","content":"x"}),
        json!({"id":"timing","path":"hook.sh","content":"x"}),
        json!({"id":"timing","path":"orb-plugin.json","content":"{}","user_asked":true}),
        json!({"id":"timing","path":"orb-plugin.json","content":"{}","granted":true}),
    ] {
        assert!(host.call_planner("orb_plugin_write", &bad).await.is_err());
    }
    let mut bad = candidate(100);
    bad["permissions"] = json!(["exec", "harness"]);
    write_draft(&host, &bad).await;
    let check = host
        .call_planner("orb_plugin_check", &json!({"id":"timing"}))
        .await
        .unwrap();
    assert_eq!(check["status"], "invalid");
    let submit = json!({"id":"timing","why":"test"});
    assert!(
        host.call_planner("orb_plugin_propose", &submit)
            .await
            .is_err()
    );
    write_draft(&host, &candidate(130)).await;
    host.call_planner("orb_plugin_check", &json!({"id":"timing"}))
        .await
        .unwrap();
    write_draft(&host, &candidate(135)).await;
    assert!(
        host.call_planner("orb_plugin_propose", &submit)
            .await
            .is_err()
    );
    assert!(host.feed().is_empty());
    assert!(!host.enabled("timing"));
    assert!(host.mcp_servers().is_empty());
}

#[tokio::test]
async fn pending_proposals_cannot_replay_after_base_changes_or_disabling_improvement() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    let first = submit_draft(&host, 145).await;
    host.mutate(
        "configurePlugin",
        &json!({"id":"orb.voice","raw":{"onset_ms":151}}),
    )
    .await
    .unwrap();
    assert!(host.act(&first, "on").await.is_err());
    assert_eq!(host.effective("orb.voice")["onset_ms"], 151);
    host.act(&first, "not-now").await.unwrap();
    let second = submit_draft(&host, 150).await;
    host.0.drafts_disabled.store(true, Ordering::Release);
    assert!(host.act(&second, "on").await.is_err());
    assert!(host.act(&second, "not-now").await.unwrap());
    assert_eq!(host.effective("orb.voice")["onset_ms"], 151);
}

#[tokio::test]
async fn multi_file_prompt_stays_inert_until_review_and_disappears_on_undo() {
    let home = tempdir().unwrap();
    let host = open(home.path());
    let mut m = candidate(100);
    m["contributes"] = json!({"prompts":[{"slot":"agent.main","file":"prompt/plan.md"}]});
    write_draft(&host, &m).await;
    let check = json!({"id":"timing"});
    let missing = host.call_planner("orb_plugin_check", &check).await.unwrap();
    assert_eq!(missing["status"], "invalid");
    let note = "State assumptions before proposing changes.";
    host.call_planner(
        "orb_plugin_write",
        &json!({"id":"timing","path":"prompt/plan.md","content":note}),
    )
    .await
    .unwrap();
    assert_eq!(
        host.call_planner("orb_plugin_check", &check).await.unwrap()["status"],
        "checked"
    );
    host.call_planner(
        "orb_plugin_propose",
        &json!({"id":"timing","why":"Clarify the scope."}),
    )
    .await
    .unwrap();
    assert!(host.prompt("agent.main").is_empty());
    let feed = host.feed();
    assert!(s(&feed[0], "Body").contains(note));
    assert!(host.act(s(&feed[0], "ID"), "on").await.unwrap());
    assert!(host.prompt("agent.main").contains(note));
    let latest = host.snapshot()["Changes"][0].clone();
    assert!(latest.get("score").is_none());
    host.mutate("undoChange", &json!({"id":latest["id"]}))
        .await
        .unwrap();
    assert!(host.prompt("agent.main").is_empty());
    assert!(!host.enabled("timing"));
}
