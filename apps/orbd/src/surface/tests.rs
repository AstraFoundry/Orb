use super::*;
use axum::{
    Router,
    body::{Body, to_bytes},
    http::Request,
};
use std::{fs, os::unix::fs::symlink};
use tempfile::{TempDir, tempdir};
use tokio_util::sync::CancellationToken;
use tower::ServiceExt;

fn fresh() -> Result<(TempDir, Store)> {
    let temp = tempdir()?;
    let store = Store::open(temp.path())?;
    Ok((temp, store))
}
fn app(store: &Store) -> Router {
    router(
        store.clone(),
        store.data_dir.as_ref().clone(),
        "host-secret".into(),
        tokio::sync::watch::channel(0).0,
        CancellationToken::new(),
    )
}
async fn send(router: &Router, method: &str, path: &str, body: Value) -> Result<(u16, Value)> {
    let response = router
        .clone()
        .oneshot(
            Request::builder()
                .method(method)
                .uri(format!("/surface/{path}"))
                .header("authorization", "Bearer host-secret")
                .body(Body::from(body.to_string()))?,
        )
        .await?;
    let status = response.status().as_u16();
    let body = to_bytes(response.into_body(), 16 << 20).await?;
    let value =
        serde_json::from_slice(&body).unwrap_or_else(|_| json!(String::from_utf8_lossy(&body)));
    Ok((status, value))
}
#[test]
fn interrupted_branches_reconcile_from_receipts_after_restart() -> Result<()> {
    let (temp, store) = fresh()?;
    let goal = store.open_goal(
        "A < B & B < C",
        "多语言 & XML",
        &json!({"text":"do work","taskId":"r1","conversation":"voice"}),
    )?;
    let id = s(&goal, "id");
    assert_eq!(goal["headline"], "A < B & B < C");
    assert_eq!(goal["board"]["revision"], 1);
    for (branch, receipt) in [("a", "r1"), ("b", "missing"), ("c", "live")] {
        store.upsert_branch(id,&json!({"id":branch,"receipt":receipt,"status":"running","attempt":1,"title":"Task","sessionId":format!("session-{branch}")}))?;
    }
    store.save_task(
        &json!({"ID":"r1","State":"completed","Owner":"local","Result":"Done","UpdatedAt":now()}),
    )?;
    store.save_task(&json!({"ID":"live","State":"running","Owner":"local","UpdatedAt":now()}))?;
    drop(store);
    let store = Store::open(temp.path())?;
    assert_eq!(store.recover_branches()?, 2);
    assert_eq!(store.recover_branches()?, 0);
    let detail = store.goal(id)?;
    assert_eq!(detail["tasks"]["tasks"][0]["status"], "done");
    assert_eq!(detail["tasks"]["tasks"][1]["status"], "failed");
    assert_eq!(detail["tasks"]["tasks"][2]["status"], "running");
    assert_eq!(
        detail["sessions"]["sessionIds"],
        json!(["session-a", "session-b", "session-c"])
    );
    assert_eq!(detail["results"][0]["body"], "Done");
    assert_eq!(detail["board"]["lastSuccess"], "r1");
    let revision = detail["board"]["revision"].clone();
    let activity = store.upsert_branch(id, &json!({"id":"c","activity":"generating"}))?;
    assert_eq!(activity["board"]["revision"], revision);
    assert!(
        store
            .upsert_branch(
                id,
                &json!({"id":"a","attempt":2,"status":"running","receipt":"r2"})
            )
            .is_ok()
    );
    assert!(
        store
            .upsert_branch(
                id,
                &json!({"id":"a","attempt":1,"status":"done","receipt":"r1"})
            )
            .is_err()
    );
    assert_eq!(store.goal(id)?["results"][0]["id"], "r1");
    Ok(())
}
#[tokio::test]
async fn board_edit_replays_survive_restart_and_cannot_forge_execution() -> Result<()> {
    let (temp, store) = fresh()?;
    let g = store.open_goal("Before", "Criteria", &Value::Null)?;
    let id = s(&g, "id");
    let path = format!("goals/{id}/commands");
    let router = app(&store);
    let title = json!({"requestId":"rename","base":1,"op":"title","value":"Updated & kept"});
    let (code, first) = send(&router, "POST", &path, title.clone()).await?;
    assert_eq!(code, 200, "{first}");
    assert_eq!(first["revision"], 2);
    let (code, next) = send(
        &router,
        "POST",
        &path,
        json!({"requestId":"note","base":1,"op":"next","value":"Continue"}),
    )
    .await?;
    assert_eq!(code, 200);
    assert_eq!(next["revision"], 3);
    assert_eq!(
        send(
            &router,
            "POST",
            &path,
            json!({"requestId":"stale","base":1,"op":"title","value":"No"})
        )
        .await?,
        (409, next.clone())
    );
    assert_eq!(
        send(
            &router,
            "POST",
            &path,
            json!({"requestId":"rename","base":3,"op":"next","value":"No"})
        )
        .await?
        .0,
        409
    );
    drop(router);
    drop(store);
    let store = Store::open(temp.path())?;
    let router = app(&store);
    assert_eq!(send(&router, "POST", &path, title).await?, (200, first));
    let b = store.upsert_branch(
        id,
        &json!({"id":"branch","title":"Still running","status":"running"}),
    )?;
    assert_eq!(b["headline"], "Updated & kept");
    let revision = b["board"]["revision"].clone();
    let forged =
        json!({"requestId":"forged","op":"move","base":revision,"cardId":"branch","value":"done"});
    assert_eq!(send(&router, "POST", &path, forged).await?.0, 400);
    let restored = send(
        &router,
        "POST",
        &path,
        json!({"requestId":"restore","op":"restore","base":revision,"historical":1}),
    )
    .await?;
    assert_eq!(restored.0, 200);
    assert_eq!(restored.1["title"], "Before");
    assert_eq!(restored.1["cards"][0]["lane"], "in-progress");
    assert_eq!(
        send(&router, "DELETE", &format!("goals/{id}"), Value::Null)
            .await?
            .0,
        409
    );
    Ok(())
}
#[tokio::test]
async fn tree_integrity_and_removal_guard() -> Result<()> {
    let (_temp, store) = fresh()?;
    let p = store.open_goal("Parent", "Parent work", &Value::Null)?;
    let child = store.open_goal("Child", "Child work", &Value::Null)?;
    let router = app(&store);
    let root = format!("goals/{}", s(&p, "id"));
    let branch = format!("goals/{}", s(&child, "id"));
    assert_eq!(
        send(
            &router,
            "POST",
            &format!("{branch}/commands"),
            json!({"requestId":"parent","base":1,"op":"parent","value":p["id"]})
        )
        .await?
        .0,
        200
    );
    assert_eq!(
        send(
            &router,
            "POST",
            &format!("{root}/commands"),
            json!({"requestId":"cycle","base":1,"op":"parent","value":child["id"]})
        )
        .await?
        .0,
        400
    );
    assert_eq!(send(&router, "DELETE", &root, Value::Null).await?.0, 409);
    assert_eq!(
        send(
            &router,
            "POST",
            &format!("{root}/commands"),
            json!({"requestId":"retire","base":1,"op":"retire","subtree":true})
        )
        .await?
        .0,
        200
    );
    assert_eq!(store.goal(s(&child, "id"))?["board"]["state"], "retired");
    assert_eq!(
        send(
            &router,
            "POST",
            &format!("{branch}/commands"),
            json!({"requestId":"open","base":3,"op":"reopen","subtree":true})
        )
        .await?
        .0,
        200
    );
    assert_eq!(store.goal(s(&p, "id"))?["board"]["state"], "active");
    Ok(())
}
#[tokio::test]
async fn receipt_scope_deletion_and_compaction() -> Result<()> {
    let (_temp, store) = fresh()?;
    let long = "答".repeat(4096);
    let g = store.open_goal(
        "Verified",
        "History",
        &json!({"text":"scope","taskId":"bound"}),
    )?;
    let id = s(&g, "id");
    for (key, owner) in [("bound", "local"), ("free", "local"), ("private", "other")] {
        store.save_task(
            &json!({"ID":key,"State":"completed","Result":long,"Owner":owner,"UpdatedAt":now()}),
        )?;
    }
    let router = app(&store);
    let (status, actions) = send(&router, "GET", "actions?compact=1", Value::Null).await?;
    assert_eq!(status, 200);
    assert_eq!(items(&actions["results"]).len(), 1);
    assert_eq!(actions["results"][0]["id"], "free");
    assert_eq!(actions["results"][0]["managed"], true);
    assert_eq!(s(&actions["results"][0], "body").chars().count(), 160);
    for path in [
        "results?receipt=private",
        "results?receipt=bound",
        &format!("results?goal={id}&receipt=free"),
    ] {
        assert_eq!(send(&router, "GET", path, Value::Null).await?.0, 404);
    }
    let url = format!("results?goal={id}&receipt=bound");
    assert_eq!(send(&router, "GET", &url, Value::Null).await?.1, long);
    assert_eq!(
        send(&router, "DELETE", &format!("goals/{id}"), Value::Null)
            .await?
            .0,
        200
    );
    assert_eq!(send(&router, "GET", &url, Value::Null).await?.0, 404);
    assert_eq!(
        send(&router, "POST", &format!("goals/{id}/restore"), Value::Null)
            .await?
            .0,
        200
    );
    assert_eq!(send(&router, "GET", &url, Value::Null).await?.1, long);
    Ok(())
}
#[tokio::test]
async fn comment_idempotency_diffs_and_retry_with_callback() -> Result<()> {
    use std::sync::atomic::{AtomicUsize, Ordering};
    let (_temp, store) = fresh()?;
    let calls = Arc::new(AtomicUsize::new(0));
    let count = calls.clone();
    store.set_surface_handler(move |event| {
        let attempt = count.fetch_add(1, Ordering::SeqCst);
        async move {
            assert_eq!(event["type"], "reply");
            assert_eq!(event["delegate"], false);
            if attempt == 0 {
                bail!("dispatch unavailable")
            }
            Ok(true)
        }
    });
    let goal = store.open_goal("A", "B", &Value::Null)?;
    let id = s(&goal, "id");
    let detail = store.upsert_branch(id, &json!({"id":"task","title":"Collect"}))?;
    let router = app(&store);
    let path = format!("goals/{id}/comments");
    let input = json!({"requestId":"edit","cardId":"task","anchorRevision":detail["board"]["revision"],"setNext":true,"text":"Check the source"});
    assert_eq!(send(&router, "POST", &path, input.clone()).await?.0, 201);
    assert_eq!(send(&router, "POST", &path, input).await?.0, 200);
    assert_eq!(calls.load(Ordering::SeqCst), 0);
    let d = store.goal(id)?;
    assert_eq!(d["board"]["cards"][0]["note"], "Check the source");
    assert_eq!(d["comments"]["snapshot"], 2);
    let input = json!({"requestId":"discuss","text":"@worker Hi"});
    for code in [502, 200, 200] {
        assert_eq!(send(&router, "POST", &path, input.clone()).await?.0, code);
    }
    assert_eq!(calls.load(Ordering::SeqCst), 2);
    assert_eq!(store.goal(id)?["comments"]["snapshot"], 3);
    assert_eq!(
        send(
            &router,
            "POST",
            &path,
            json!({"requestId":"discuss","text":"different"})
        )
        .await?
        .0,
        409
    );
    Ok(())
}
#[tokio::test]
async fn auth_origin_and_sandbox_capabilities_are_path_scoped() -> Result<()> {
    let (_temp, store) = fresh()?;
    let dir = Dir::target(&store, "goal", "demo", true)?.child("assets", true)?;
    dir.write("a.html", b"<p>safe</p>")?;
    dir.write("b.html", b"<p>other</p>")?;
    let router = app(&store);
    let path = "/surface/sandbox/goal/demo/a.html";
    let scoped = transport::sandbox_key("host-secret", path);
    for (url, expected) in [
        (format!("{path}?token={scoped}"), 200),
        (
            format!("/surface/sandbox/goal/demo/b.html?token={scoped}"),
            401,
        ),
        (format!("/surface/actions?token={scoped}"), 401),
        (
            "/surface/actions?token=host-secret&token=host-secret".into(),
            401,
        ),
    ] {
        let response = router
            .clone()
            .oneshot(Request::builder().uri(url).body(Body::empty())?)
            .await?;
        assert_eq!(response.status().as_u16(), expected);
        assert_eq!(response.headers()["cache-control"], "no-store");
        if expected == 200 {
            assert!(
                response.headers()["content-security-policy"]
                    .to_str()?
                    .contains("sandbox allow-scripts")
            )
        }
    }
    let req = Request::builder()
        .method("POST")
        .uri("/surface/goals/demo/comments")
        .header("host", "127.0.0.1:5050")
        .header("origin", "http://example.com")
        .header("x-orb-token", "host-secret")
        .body(Body::empty())?;
    assert_eq!(router.oneshot(req).await?.status(), 403);
    for html in [
        "<script src='/local'></script>",
        "<img src='https&#58;//external'>",
        "<iframe></iframe>",
        "document['cookie']",
        "sessionStorage.getItem('x')",
    ] {
        assert!(super::html(html.as_bytes()).is_err(), "{html}")
    }
    Ok(())
}
#[test]
fn no_directory_or_file_link_can_escape_managed_state() -> Result<()> {
    let (temp, store) = fresh()?;
    let outside = temp.path().join("outside");
    fs::create_dir(&outside)?;
    fs::write(outside.join("target"), b"unchanged")?;
    let dir = Dir::target(&store, "goal", "demo", true)?;
    let location = temp.path().join("surfaces/goals/demo");
    symlink(&outside, location.join(".state"))?;
    assert!(dir.write_state("tasks.json", &json!({})).is_err());
    symlink(outside.join("target"), location.join("goal.xml"))?;
    assert!(dir.write("goal.xml", b"changed").is_err());
    assert_eq!(fs::read(outside.join("target"))?, b"unchanged");
    let assets = dir.child("assets", true)?;
    symlink(&outside, location.join("assets/linked"))?;
    assert!(dir.asset(&["linked", "target"]).is_err());
    assert!(dir.asset(&["..", "target"]).is_err());
    assets.write(".secret", b"hidden")?;
    assert!(dir.asset(&[".secret"]).is_err());
    Ok(())
}

#[tokio::test]
async fn permission_requires_live_matching_goal_session_and_option() -> Result<()> {
    let (_temp, store) = fresh()?;
    let goal = store.open_goal("Runtime", "Session decision", &Value::Null)?;
    let id = s(&goal, "id");
    store.upsert_branch(
        id,
        &json!({"id":"job","title":"Check","sessionId":"s1","agentId":"agent","status":"running"}),
    )?;
    let mut session = json!({"ID":"s1","AgentID":"agent","Owner":"local","Role":"project","GoalID":id,"BranchID":"job","Status":"waiting","Pending":{"ID":"question","Title":"Read?","Detail":"secret=value","Options":[{"ID":"yes-id","Kind":"allow_once","Name":"Allow"}]}});
    store.save_session(&session)?;
    let router = app(&store);
    let (code, actions) = send(&router, "GET", "actions", Value::Null).await?;
    assert_eq!(code, 200);
    let ask = &actions["pending"][0]["comments"]["threads"][0]["comments"][0]["ask"];
    assert_eq!(ask["id"], "question");
    assert_eq!(ask["detail"], "[redacted]");
    let target = format!("goals/{id}/answers/question");
    assert_eq!(
        send(&router, "POST", &target, json!({"value":"invalid"}))
            .await?
            .0,
        400
    );
    let called = Arc::new(std::sync::atomic::AtomicUsize::new(0));
    let counter = called.clone();
    store.set_surface_handler(move |event| {
        counter.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        async move {
            assert_eq!(event["type"], "ask");
            assert_eq!(event["commentAsk"], true);
            assert_eq!(event["sessionId"], "s1");
            assert_eq!(event["value"], "yes-id");
            Ok(true)
        }
    });
    for _ in 0..2 {
        let answer = send(&router, "POST", &target, json!({"value":"yes-id"})).await?;
        assert_eq!(answer.0, 200, "{}", answer.1);
        assert_eq!(answer.1["status"], "settled");
    }
    assert_eq!(called.load(std::sync::atomic::Ordering::SeqCst), 1);
    session["Pending"]["ID"] = json!("expired");
    store.save_session(&session)?;
    session["Pending"] = Value::Null;
    session["Status"] = json!("working");
    store.save_session(&session)?;
    assert_eq!(
        send(
            &router,
            "POST",
            &format!("goals/{id}/answers/expired"),
            json!({"value":"yes-id"})
        )
        .await?
        .0,
        400
    );
    assert!(!pending(&store.goal(id)?));
    Ok(())
}
#[tokio::test]
async fn followups_only_reach_their_owner_thread_once_across_restart() -> Result<()> {
    let (temp, store) = fresh()?;
    let goal = store.open_goal("Follow", "Thread routing", &Value::Null)?;
    let id = s(&goal, "id");
    let router = app(&store);
    for k in ["first", "second", "unrelated"] {
        assert_eq!(
            send(
                &router,
                "POST",
                &format!("goals/{id}/comments"),
                json!({"text":"Run","requestId":k,"delegate":true})
            )
            .await?
            .0,
            201
        );
    }
    let mut task = json!({"ID":"receipt","Owner":"local","State":"running","UpdatedAt":now()});
    store.save_task(&task)?;
    let origin =
        |k: &str| json!({"id":id,"kind":"goal","type":"reply","commentId":format!("human-{k}")});
    store.bind_surface_task(&origin("first"), "receipt")?;
    drop(router);
    drop(store);
    let store = Store::open(temp.path())?;
    task["State"] = json!("completed");
    task["Result"] = json!("Run finished. token=private");
    store.save_task(&task)?;
    store.bind_surface_task(&origin("second"), "receipt")?;
    store.bind_surface_task(&origin("second"), "receipt")?;
    store.save_task(&task)?;
    let d = store.goal(id)?;
    let threads = items(&d["comments"]["threads"]);
    assert_eq!(d["comments"]["snapshot"], 5);
    assert_eq!(
        threads[0]["comments"][1]["text"],
        "Run finished. [redacted]"
    );
    assert_eq!(threads[1]["comments"][1]["parentId"], "human-second");
    assert_eq!(items(&threads[2]["comments"]).len(), 1);
    Ok(())
}
#[tokio::test]
async fn human_comment_context_excludes_other_threads_and_private_results() -> Result<()> {
    let (_temp, store) = fresh()?;
    let d = store.open_goal(
        "Objective",
        "Only this goal",
        &json!({"text":"request","taskId":"private"}),
    )?;
    let id = s(&d, "id");
    store.save_task(&json!({"ID":"private","Owner":"local","State":"completed","Result":"private report","UpdatedAt":now()}))?;
    let router = app(&store);
    let path = format!("goals/{id}/comments");
    send(&router, "POST", &path, json!({"text":"other thread"})).await?;
    store.set_surface_handler(move |e| async move {
        let input = s(&e, "context");
        assert!(input.contains("Objective"));
        assert!(input.contains("my comment"));
        assert!(!input.contains("other thread"));
        assert!(!input.contains("private report"));
        Ok(true)
    });
    assert_eq!(
        send(&router, "POST", &path, json!({"text":"my comment"}))
            .await?
            .0,
        201
    );
    Ok(())
}
#[tokio::test]
async fn legacy_post_drafts_submissions_and_archive_roundtrip() -> Result<()> {
    let (_temp, store) = fresh()?;
    let dir = Dir::target(&store, "post", "post-id", true)?;
    dir.write("post.xml",br#"<post version="1" topic="feed:notice" rank="blocking"><headline>Pick</headline><ask id="choice"><option value="choice-A">First</option><option value="choice-B">Second</option></ask></post>"#)?;
    store.set_surface_handler(|e| async move {
        Ok(e["type"] == "ask" && e["feedId"] == "notice" && e["value"] == "choice-B")
    });
    let router = app(&store);
    let path = "posts/post-id/answers/choice";
    assert_eq!(
        send(
            &router,
            "POST",
            path,
            json!({"value":"choice-A","status":"draft"})
        )
        .await?
        .1["status"],
        "draft"
    );
    assert_eq!(
        send(&router, "POST", path, json!({"value":"bogus"}))
            .await?
            .0,
        400
    );
    let (code, response) = send(&router, "POST", path, json!({"value":"choice-B"})).await?;
    assert_eq!(code, 200);
    assert_eq!(response["status"], "settled");
    assert_eq!(
        send(&router, "POST", path, json!({"value":"choice-A"}))
            .await?
            .0,
        409
    );
    assert_eq!(
        send(&router, "POST", "feed/post-id/archive", Value::Null)
            .await?
            .0,
        200
    );
    assert_eq!(
        send(&router, "GET", "posts", Value::Null).await?.1,
        json!([])
    );
    assert_eq!(
        send(&router, "GET", "posts?archived=1", Value::Null)
            .await?
            .1[0]["id"],
        "post-id"
    );
    Ok(())
}
#[tokio::test]
async fn reader_votes_profile_changes_and_revocation_are_durable() -> Result<()> {
    use base64::{Engine, engine::general_purpose::STANDARD as B64};
    use sha2::Digest;
    let (_temp, store) = fresh()?;
    let router = app(&store);
    let page = send(&router, "GET", "feed/stories", Value::Null).await?.1;
    let mut p = page["profile"].clone();
    assert_eq!(p["intervalMinutes"], 60);
    assert_eq!(p["revision"], 0);
    p["instructions"] = json!("- focus: process isolation");
    p["sources"] = json!(["https://example.org/news"]);
    let updated = send(&router, "PUT", "feed/preferences", p.clone()).await?;
    assert_eq!(updated.0, 200);
    assert_eq!(send(&router, "PUT", "feed/preferences", p).await?.0, 409);
    let mut picture = vec![];
    image::codecs::jpeg::JpegEncoder::new(&mut picture)
        .encode_image(&image::RgbImage::new(16, 16))?;
    let small = format!("data:image/jpeg;base64,{}", B64.encode(&picture));
    let digest = hex(&sha2::Sha256::digest(&picture));
    let st = json!({"id":"story-example","at":now(),"source":"https://example.org/news","topic":"Development","title":"Process isolation","preview":{"smallDigest":digest}});
    store.with(|db|{
        db.execute("INSERT INTO stories VALUES('story-example','topic','https://example.org/news','edition',?,?,?,3,1,0)",params![serde_json::to_vec(&st)?,small,serde_json::to_vec(&json!({"revision":0,"vote":0,"saved":false}))?])?;
        Ok(())
    })?;
    let dir = Dir::target(&store, "post", "story-example", true)?;
    dir.write(
        "post.xml",
        b"<post><headline>Process isolation</headline></post>",
    )?;
    dir.child("assets", true)?.write("image.jpg", &picture)?;
    let result = send(&router, "GET", "feed/stories", Value::Null).await?;
    assert_eq!(result.1["stories"][0]["signals"][0], "interest");
    assert_eq!(send(&router, "GET", "feed/unread", Value::Null).await?.1, 1);
    let receipts = json!({"ids":["story-example"],"through":{"story-example":3}});
    assert_eq!(
        send(&router, "POST", "feed/receipts", receipts).await?.0,
        200
    );
    assert_eq!(send(&router, "GET", "feed/unread", Value::Null).await?.1, 0);
    let vote = json!({"requestId":"new","base":0,"value":1});
    for _ in 0..2 {
        let feedback = send(&router, "PUT", "posts/story-example/vote", vote.clone()).await?;
        assert_eq!(feedback.1["revision"], 1);
    }
    assert_eq!(
        send(&router, "POST", "posts/story-example/archive", Value::Null)
            .await?
            .0,
        200
    );
    assert_eq!(
        send(&router, "GET", "feed/stories", Value::Null).await?.1["stories"],
        json!([])
    );
    assert_eq!(
        send(
            &router,
            "POST",
            "posts/story-example/unarchive",
            Value::Null
        )
        .await?
        .0,
        200
    );
    assert_eq!(
        send(&router, "GET", "posts/story-example", Value::Null)
            .await?
            .0,
        200
    );
    let mut revoke = updated.1;
    revoke["sources"] = json!([]);
    assert_eq!(
        send(&router, "PUT", "feed/preferences", revoke).await?.0,
        200
    );
    assert_eq!(
        send(&router, "PUT", "posts/story-example/vote", vote)
            .await?
            .0,
        404
    );
    assert_eq!(
        send(&router, "GET", "posts/story-example", Value::Null)
            .await?
            .0,
        404
    );
    assert_eq!(
        send(
            &router,
            "GET",
            "assets/post/story-example/image.jpg",
            Value::Null
        )
        .await?
        .0,
        404
    );
    assert_eq!(
        send(&router, "GET", "feed/stories", Value::Null).await?.1["stories"],
        json!([])
    );
    Ok(())
}
#[tokio::test]
async fn mcp_tokens_roles_validation_and_revision_checked_edits() -> Result<()> {
    let (_temp, store) = fresh()?;
    let d = store.open_goal("Test", "Initial", &Value::Null)?;
    let id = s(&d, "id");
    let stop = CancellationToken::new();
    let servers = start_mcp(store.clone(), &["one".into(), "two".into()], stop.clone()).await?;
    let server = &servers["one"];
    let url = s(server, "url");
    let token = s(&server["headers"][0], "value");
    let client = reqwest::Client::new();
    let base = || client.post(url).header("Authorization", token);
    let request = json!({"id":1,"jsonrpc":"2.0","method":"tools/list"});
    assert_eq!(
        client
            .post(url)
            .header("Authorization", s(&servers["two"]["headers"][0], "value"))
            .json(&request)
            .send()
            .await?
            .status(),
        401
    );
    assert_eq!(
        base()
            .header("Origin", "http://localhost")
            .json(&request)
            .send()
            .await?
            .status(),
        401
    );
    let methods: Value = base().json(&request).send().await?.json().await?;
    assert_eq!(items(&methods["result"]["tools"]).len(), 6);
    let call = |name: &str, args: Value| {
        let req=base().json(&json!({"id":2,"jsonrpc":"2.0","method":"tools/call","params":{"name":name,"arguments":args}}));
        async move { req.send().await.unwrap().json::<Value>().await.unwrap()["result"].clone() }
    };
    let open = call(
        "orb_surface_open",
        json!({"id":id,"kind":"goal","writing_spec":true}),
    )
    .await;
    let result: Value = serde_json::from_str(s(&open["content"][0], "text"))?;
    let current = &result["outline"][1];
    let patch = json!({"kind":"goal","id":id,"patches":[{"id":current["id"],"revision":current["revision"],"xml":"<why>Updated <b>content</b>.</why>"}]});
    assert_eq!(
        call("orb_surface_patch", patch.clone()).await["isError"],
        false
    );
    assert_eq!(call("orb_surface_patch", patch).await["isError"], true);
    assert_eq!(
        xml::by_tag(&store.goal(id)?["document"], "why"),
        "Updated content."
    );
    assert_eq!(
        call(
            "orb_surface_asset",
            json!({"kind":"goal","id":id,"html":"<iframe></iframe>"})
        )
        .await["isError"],
        true
    );
    assert_eq!(call("orb_surface_check",json!({"kind":"goal","id":id,"xml":"<goal><headline>Bad</headline><a href='javascript:alert(1)'>Go</a></goal>"})).await["isError"],true);
    for role in ["human", "reviewer"] {
        assert_eq!(
            call(
                "orb_post_comment",
                json!({"kind":"goal","id":id,"text":"approval","role":role})
            )
            .await["isError"],
            true
        );
    }
    assert_eq!(
        call(
            "orb_post_comment",
            json!({"kind":"goal","id":id,"text":"report","role":"executor"})
        )
        .await["isError"],
        false
    );
    let c = &store.goal(id)?["comments"]["threads"][0]["comments"][0];
    assert_eq!(c["agentId"], "one");
    stop.cancel();
    Ok(())
}

#[tokio::test]
async fn go_trigger_link_is_preserved_and_respects_pause_across_restart() -> Result<()> {
    let (temp, store) = fresh()?;
    let dir = Dir::target(&store, "goal", "legacy", true)?;
    dir.write("goal.xml",br#"<goal version="1" id="legacy" status="active"><headline>Monitoring</headline><why>Observe</why></goal>"#)?;
    dir.write_state(
        "sessions.json",
        &json!({"sessionIds":[],"triggerIds":["schedule"]}),
    )?;
    dir.write_state(
        "tasks.json",
        &json!({"owner":"local","tasks":[],"requests":[]}),
    )?;
    let d = store.goal("legacy")?;
    assert_eq!(d["board"]["source"], "assistant_tracking");
    store.attach_goal("legacy", &json!({"text":"Continue"}))?;
    assert!(store.schedule_allowed("schedule")?);
    let path = "goals/legacy/commands";
    let reply = send(
        &app(&store),
        "POST",
        path,
        json!({"requestId":"pause","op":"pause","base":d["board"]["revision"]}),
    )
    .await?;
    assert_eq!(reply.0, 200);
    drop(store);
    let store = Store::open(temp.path())?;
    assert!(!store.schedule_allowed("schedule")?);
    assert!(store.schedule_allowed("other")?);
    assert_eq!(
        send(
            &app(&store),
            "POST",
            path,
            json!({"requestId":"resume","op":"resume","base":reply.1["revision"]})
        )
        .await?
        .0,
        200
    );
    assert!(store.schedule_allowed("schedule")?);
    Ok(())
}
#[tokio::test]
async fn foreign_owner_files_and_receipts_remain_private() -> Result<()> {
    let (_temp, store) = fresh()?;
    let dir = Dir::target(&store, "goal", "other", true)?;
    dir.write(
        "goal.xml",
        b"<goal><headline>Personal project</headline></goal>",
    )?;
    dir.write_state(
        "tasks.json",
        &json!({"owner":"other","tasks":[],"requests":[{"taskId":"r"}]}),
    )?;
    dir.child("assets", true)?.write("text.txt", b"private")?;
    store.save_task(&json!({"Owner":"other","State":"completed","ID":"r","Result":"sensitive","UpdatedAt":now()}))?;
    let router = app(&store);
    assert!(store.goals()?.is_empty());
    for path in [
        "goals/other",
        "goals/other/board",
        "assets/goal/other/text.txt",
        "results?receipt=r&goal=other",
        "results?receipt=r",
    ] {
        assert_eq!(send(&router, "GET", path, Value::Null).await?.0, 404);
    }
    assert_eq!(
        send(
            &router,
            "POST",
            "goals/other/comments",
            json!({"text":"reply"})
        )
        .await?
        .0,
        404
    );
    Ok(())
}

#[test]
fn merge_moves_branch_receipts_and_archives_sources_after_full_validation() -> Result<()> {
    let (temp, store) = fresh()?;
    let dst = store.open_goal("Release", "Validate", &json!({"text":"first"}))?;
    let source = store.open_goal(
        "Regression",
        "Test",
        &json!({"text":"second","taskId":"work"}),
    )?;
    let into = s(&dst, "id");
    let src = s(&source, "id");
    store.upsert_branch(src,&json!({"id":"job","title":"Tests","status":"done","sessionId":"session","receipt":"work","outcome":"Ready"}))?;
    store.save_task(&json!({"ID":"work","State":"completed","Result":"Report","Owner":"local","UpdatedAt":now()}))?;
    assert!(
        store
            .merge_goals(into, &[src.to_owned(), src.to_owned()])
            .is_err()
    );
    assert_eq!(items(&store.goal(src)?["tasks"]["tasks"]).len(), 1);
    assert!(items(&store.goal(into)?["tasks"]["tasks"]).is_empty());
    let private = Dir::target(&store, "goal", "private", true)?;
    private.write("goal.xml", b"<goal><headline>Not ours</headline></goal>")?;
    private.write_state(
        "tasks.json",
        &json!({"owner":"someone-else","requests":[],"tasks":[]}),
    )?;
    assert!(
        store
            .merge_goals(into, &[src.to_owned(), "private".into()])
            .is_err()
    );
    assert!(
        store
            .file_goal("private", &json!({"project":"other"}))
            .is_err()
    );
    let merged = store.merge_goals(into, &[src.to_owned()])?;
    assert_eq!(merged["tasks"]["tasks"][0]["goalId"], into);
    assert_eq!(merged["tasks"]["requests"][1]["text"], "second");
    assert_eq!(merged["sessions"]["sessionIds"], json!(["session"]));
    assert_eq!(merged["board"]["lastSuccess"], "work");
    assert_eq!(merged["results"][0]["body"], "Report");
    drop(store);
    let store = Store::open(temp.path())?;
    let old = store.goal(src)?;
    assert_eq!(old["status"], "archived");
    assert_eq!(old["board"]["cards"][0]["removed"], true);
    assert!(items(&old["tasks"]["tasks"]).is_empty());
    assert!(store.merge_goals(into, &[src.to_owned()]).is_err());
    Ok(())
}
#[tokio::test]
async fn project_registry_preserves_manual_choices_and_normalizes_aliases() -> Result<()> {
    let (_temp, store) = fresh()?;
    let folder = tempfile::tempdir_in(std::env::var_os("HOME").unwrap())?;
    let root = folder.path().join("repo");
    fs::create_dir_all(root.join(".git"))?;
    fs::create_dir_all(root.join("nested"))?;
    let first = store.open_goal("Release", "Plan", &Value::Null)?;
    let second = store.open_goal("Tests", "Scope", &Value::Null)?;
    let a = s(&first, "id");
    let b = s(&second, "id");
    let mut events = store.updates.subscribe();
    store.see_goal_folder(b, root.join("nested").to_str().unwrap())?;
    assert_eq!(
        store.project_vocabulary()?["unfiled"][b],
        root.to_str().unwrap()
    );
    let request = json!({"project":"  Console  App  ","tags":["#Review","Area:Build Health","review"],"glyph":"code","color":"#aabbff","source":root});
    let filed = store.file_goal(a, &request)?;
    assert_eq!(filed["tags"], json!(["review", "area:build-health"]));
    assert_eq!(filed["project"], "Console App");
    assert_eq!(store.goal(b)?["projectId"], filed["projectId"]);
    store.file_goal(b, &json!({"project":"Manual","tags":["testing"]}))?;
    store.see_goal_folder(b, root.to_str().unwrap())?;
    assert_eq!(store.goal(b)?["project"], "Manual");
    assert!(store.file_goal(b, &json!({"source":root})).is_err());
    assert!(
        store
            .file_goal(b, &json!({"tags":["a","b","c","d","e"]}))
            .is_err()
    );
    store.merge_tags("review", "testing")?;
    assert_eq!(
        store.goal(a)?["tags"],
        json!(["testing", "area:build-health"])
    );
    let d = store.file_goal(
        a,
        &json!({"tags":["review","testing"],"project":"console APP"}),
    )?;
    assert_eq!(d["projectId"], filed["projectId"]);
    assert_eq!(d["tags"], json!(["testing"]));
    let view = send(&app(&store), "GET", "projects", Value::Null).await?.1;
    assert_eq!(view["projects"][0]["color"], "#AABBFF");
    assert_eq!(view["tags"], json!(["testing"]));
    assert_eq!(view["goals"][b]["tags"], json!(["testing"]));
    assert!(view["goals"][b].get("manual").is_none());
    assert_eq!(events.try_recv()?["type"], "state");
    Ok(())
}
#[tokio::test]
async fn offline_publisher_requires_permission_verbatim_quote_and_fresh_snapshot() -> Result<()> {
    let (temp, store) = fresh()?;
    let router = app(&store);
    let source = "https://example.org/local-fixture";
    let mut p = send(&router, "GET", "feed/stories", Value::Null).await?.1["profile"].clone();
    let evidence = json!({"source":source,"author":"Fixture","text":"The change covers two reviewed branches.","at":now(),"profileRevision":1});
    let draft = json!({"subject":"Review process","title":"Review covers two branches","summary":"Two branches are covered by this change.","topic":"Engineering","quote":"two reviewed branches","why":"Relevant to the current process.","analysis":"The branches can be compared.","limit":"The duration was not measured.","relation":"git","alt":"Two branches from the same commit"});
    assert!(
        store
            .publish_story(&evidence, &draft, &Value::Null)
            .is_err()
    );
    p["sources"] = json!([source]);
    let updated = send(&router, "PUT", "feed/preferences", p).await?;
    assert_eq!(updated.0, 200);
    let mut stale = evidence.clone();
    stale["profileRevision"] = json!(0);
    assert!(store.publish_story(&stale, &draft, &Value::Null).is_err());
    let mut invalid = draft.clone();
    invalid["quote"] = json!("Unverified text");
    assert!(
        store
            .publish_story(&evidence, &invalid, &Value::Null)
            .is_err()
    );
    let mut events = store.updates.subscribe();
    let story = store.publish_story(&evidence, &draft, &Value::Null)?;
    let id = s(&story, "id");
    assert_eq!(
        events.try_recv()?,
        json!({"kind":"post","id":id,"type":"feed.updated","revision":1})
    );
    assert!(
        store
            .publish_story(&evidence, &draft, &Value::Null)
            .is_err()
    );
    assert_eq!(
        send(&router, "GET", "posts", Value::Null).await?.1,
        json!([])
    );
    assert_eq!(
        send(&router, "GET", "feed/stories", Value::Null).await?.1["stories"][0]["id"],
        id
    );
    let correction = json!({"correctionOf":id,"quote":"covers two reviewed branches","analysis":"The original text clarifies scope."});
    for _ in 0..2 {
        store.publish_story(&evidence, &correction, &Value::Null)?;
    }
    drop(router);
    drop(store);
    let store = Store::open(temp.path())?;
    let d = send(&app(&store), "GET", &format!("posts/{id}"), Value::Null)
        .await?
        .1;
    assert_eq!(d["comments"]["snapshot"], 1);
    assert_eq!(d["document"]["blocks"][3]["text"], draft["quote"]);
    assert_eq!(d["headline"], draft["title"]);
    Ok(())
}

#[test]
fn archive_requires_explicit_call_and_seven_days_without_changes() -> Result<()> {
    use chrono::{Duration, Utc};
    let (temp, store) = fresh()?;
    let waiting = store.open_goal("Needs clarification", "Next step", &Value::Null)?;
    let closed = store.open_goal("Closed", "Has a receipt", &Value::Null)?;
    let id = s(&closed, "id");
    store.upsert_branch(
        id,
        &json!({"id":"build","title":"Build","outcome":"Complete","status":"done","receipt":"job"}),
    )?;
    store.save_task(
        &json!({"ID":"job","Owner":"local","State":"completed","Result":"OK","UpdatedAt":now()}),
    )?;
    let completed = store.goal(id)?;
    assert_eq!(completed["status"], "completed");
    let time =
        chrono::DateTime::parse_from_rfc3339(s(&completed, "updatedAt"))?.with_timezone(&Utc);
    drop(store);
    let store = Store::open(temp.path())?;
    assert_eq!(store.goal(id)?["status"], "completed");
    assert_eq!(store.archive_settled()?, 0);
    assert_eq!(
        store.archive_settled_at(time + Duration::days(7) - Duration::seconds(1))?,
        0
    );
    assert_eq!(store.archive_settled_at(time + Duration::days(7))?, 1);
    assert_eq!(store.goal(id)?["status"], "archived");
    assert_eq!(store.goal(s(&waiting, "id"))?["status"], "active");
    assert_eq!(store.archive_settled_at(time + Duration::days(30))?, 0);
    Ok(())
}

#[tokio::test]
async fn local_preview_repair_checks_asset_identity() -> Result<()> {
    let (_temp, store) = fresh()?;
    let router = app(&store);
    let source = "https://example.org/recovery";
    let mut profile = send(&router, "GET", "feed/stories", Value::Null).await?.1["profile"].clone();
    profile["sources"] = json!([source]);
    assert_eq!(
        send(&router, "PUT", "feed/preferences", profile).await?.0,
        200
    );
    let evidence = json!({"source":source,"text":"The version history was updated.","author":"Reviewer","at":now(),"profileRevision":1});
    let draft = json!({"title":"Updated history","summary":"The version history changed.","subject":"History","topic":"Versions","quote":"version history","why":"Review the change","analysis":"Previous branches can be compared.","limit":"No further evidence","relation":"git","alt":"Branch and merge diagram"});
    let story = store.publish_story(&evidence, &draft, &Value::Null)?;
    let id = s(&story, "id");
    let path = s(&story["preview"], "asset")
        .strip_prefix("assets/")
        .unwrap();
    let dir = Dir::target(&store, "post", id, false)?;
    let assets = dir.child("assets", false)?;
    let original = dir.asset(&[path])?;
    assets.write(path, b"corrupt image")?;
    store.with(|db| {
        db.execute("UPDATE stories SET preview='' WHERE id=?", [id])?;
        Ok(())
    })?;
    let listing = send(&router, "GET", "feed/stories", Value::Null).await?;
    assert_eq!(listing.1["stories"][0]["id"], id);
    assert_eq!(dir.asset(&[path])?, original);
    Ok(())
}
