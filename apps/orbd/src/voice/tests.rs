//! Loopback-only integration tests. The HTTP model, realtime service, and
//! desktop peer below have no keys or access to an actual speech device.
use super::*;
use crate::store::Store;
use axum::{
    Json, Router,
    body::{Body, Bytes},
    routing::{get, post},
};
use futures_util::{SinkExt, StreamExt};
use std::sync::atomic::{AtomicUsize, Ordering};
use tokio::{
    net::{TcpListener, TcpStream},
    sync::Notify,
};
use tokio_tungstenite::{
    MaybeTlsStream, WebSocketStream, accept_async, connect_async, tungstenite::Message,
};

fn runtime() -> (tempfile::TempDir, Runtime) {
    let dir = tempfile::tempdir().unwrap();
    let rt = Runtime::open(
        dir.path(),
        Store::open(dir.path()).unwrap(),
        Host::new(),
        CancellationToken::new(),
    )
    .unwrap();
    (dir, rt)
}
async fn serve(app: Router) -> (String, tokio::task::JoinHandle<()>) {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let base = listener.local_addr().unwrap();
    let job = tokio::spawn(async move { axum::serve(listener, app).await.unwrap() });
    (format!("http://{base}"), job)
}
async fn until(rt: &Runtime, condition: impl Fn(&Value) -> bool) -> Value {
    let mut events = rt.subscribe();
    timeout(Duration::from_secs(5), async {
        loop {
            let v = rt.snapshot();
            if condition(&v) {
                return v;
            }
            events.changed().await.unwrap();
        }
    })
    .await
    .expect("voice transition timed out")
}

#[tokio::test]
async fn typed_turn_waits_for_tool_then_persists_only_public_reply() {
    let seen = Arc::new(AtomicUsize::new(0));
    let calls = seen.clone();
    let app=Router::new()
        .route("/v1/models",get(||async{Json(json!({"data":[{"id":"local-test"}]}))}))
        .route("/v1/chat/completions",post(move |Json(v):Json<Value>|{
            let index=calls.fetch_add(1,Ordering::SeqCst);
            async move{
                let messages=v["messages"].as_array().unwrap();
                let last=messages.last().unwrap();
                let event=if index==0{
                    assert_eq!(last["role"],"user");
                    assert!(v["tools"].as_array().unwrap().iter().any(|v|v["function"]["name"]=="get_current_time"));
                    json!({"content":"discard this draft","tool_calls":[{"id":"clock-1","index":0,"type":"function","function":{"name":"get_current_time","arguments":"{}"}}]})
                }else{
                    assert_eq!(last["role"],"tool");
                    assert_eq!(last["tool_call_id"],"clock-1");
                    let clock:Value=serde_json::from_str(value(last,"content")).unwrap();
                    assert!(clock["time"].is_string());
                    json!({"content":"<think:hidden>private</think:hidden>Clock read."})
                };
                let data=json!({"choices":[{"delta":event,"finish_reason":"stop"}]});
                ([("content-type","text/event-stream")],format!("data: {data}\r\n\r\ndata: [DONE]\r\n\r\n"))
            }
        }));
    let (base, job) = serve(app).await;
    let (_dir, rt) = runtime();
    rt.dispatch(
        "connectBrain",
        json!({"brain":{"provider":"local","base_url":format!("{base}/v1"),"model":"local-test"}}),
    )
    .await
    .unwrap();
    rt.dispatch("say", json!({"text":"Read the clock."}))
        .await
        .unwrap();
    let state = until(&rt, |s| s["Voice"]["Phase"] == "off").await;
    assert_eq!(state["Voice"]["Problem"], "");
    let turns = state["Conversation"].as_array().unwrap();
    assert_eq!(turns.len(), 2);
    assert_eq!(turns[0]["Typed"], true);
    assert_eq!(turns[1]["Text"], "Clock read.");
    assert_eq!(turns[1]["Done"], true);
    assert_eq!(turns[1]["Spoken"], 0);
    assert!(!rt.host().connected());
    assert_eq!(seen.load(Ordering::SeqCst), 2);
    rt.shutdown().await;
    job.abort();
}

#[tokio::test]
async fn typed_interrupt_retires_late_http_completion() {
    let notified = Arc::new(Notify::new());
    let signal = notified.clone();
    let app = Router::new().route(
        "/v1/chat/completions",
        post(move |Json(v): Json<Value>| {
            let signal = signal.clone();
            async move {
                let first = v["messages"].as_array().unwrap().last().unwrap()["content"] == "first";
                if first {
                    signal.notify_one();
                    tokio::time::sleep(Duration::from_millis(250)).await;
                }
                Json(json!({"choices":[{"message":{"content":if first{"late"}else{"current"}}}]}))
            }
        }),
    );
    let (base, job) = serve(app).await;
    let (_dir, rt) = runtime();
    rt.dispatch("settings",json!({"settings":{"Brain":"local","BrainModel":"unit","BrainBaseURL":format!("{base}/v1")}})).await.unwrap();
    rt.dispatch("say", json!({"text":"first"})).await.unwrap();
    timeout(Duration::from_secs(3), notified.notified())
        .await
        .unwrap();
    rt.dispatch("interrupt", json!({})).await.unwrap();
    rt.dispatch("say", json!({"text":"second"})).await.unwrap();
    until(&rt, |s| s["Voice"]["Phase"] == "off").await;
    tokio::time::sleep(Duration::from_millis(300)).await;
    let s = rt.snapshot();
    let turns = s["Conversation"].as_array().unwrap();
    assert_eq!(
        turns.iter().map(|t| value(t, "Text")).collect::<Vec<_>>(),
        ["first", "second", "current"]
    );
    rt.shutdown().await;
    job.abort();
}
#[tokio::test]
async fn actual_speech_wire_preserves_partial_samples_and_rejects_truncation() {
    let app = Router::new()
        .route(
            "/v1/audio/transcriptions",
            post(|body: Bytes| async move {
                assert!(body.windows(4).any(|x| x == b"RIFF"));
                assert!(body.windows(4).any(|x| x == b"WAVE"));
                Json(json!({"text":"transcript"}))
            }),
        )
        .route(
            "/v1/audio/speech",
            post(|Json(v): Json<Value>| async move {
                assert_eq!(v["response_format"], "pcm");
                let mut pieces = vec![vec![0], vec![64, 0, 192]];
                if v["input"] == "broken" {
                    pieces.push(vec![127]);
                }
                let stream =
                    futures_util::stream::iter(pieces.into_iter().map(Ok::<_, std::io::Error>));
                Body::from_stream(stream)
            }),
        );
    let (base, job) = serve(app).await;
    let p = Profile {
        provider: "openai-compatible".into(),
        base_url: format!("{base}/v1"),
        ..Default::default()
    };
    let dir = tempfile::tempdir().unwrap();
    let local = models::Local::default();
    let text = audio::transcribe(&local, dir.path(), &p, &[0.; 320], "")
        .await
        .unwrap();
    assert_eq!(text, "transcript");
    let speech = audio::Speech {
        dir: dir.path(),
        profile: &p,
        local: &local,
        voice: "",
        language: "en",
    };
    let mut samples = vec![];
    speech
        .synthesize("hello", |pcm| {
            samples.extend_from_slice(pcm);
            Ok(())
        })
        .await
        .unwrap();
    assert_eq!(samples, [0.5, -0.5]);
    assert!(speech.synthesize("broken", |_| Ok(())).await.is_err());
    job.abort();
}

type Peer = WebSocketStream<MaybeTlsStream<TcpStream>>;
async fn send<S: tokio::io::AsyncRead + tokio::io::AsyncWrite + Unpin>(
    ws: &mut WebSocketStream<S>,
    v: Value,
) {
    ws.send(Message::Text(v.to_string().into())).await.unwrap();
}
async fn wait_event(ws: &mut Peer, kind: &str) -> Value {
    timeout(Duration::from_secs(4), async {
        loop {
            let msg = ws.next().await.unwrap().unwrap();
            if msg.is_binary() {
                continue;
            }
            let v: Value = serde_json::from_str(msg.to_text().unwrap()).unwrap();
            if v["type"] == kind {
                return v;
            }
        }
    })
    .await
    .expect("missing host event")
}
async fn peer(rt: &Runtime) -> (Peer, tokio::task::JoinHandle<()>) {
    let token = Uuid::new_v4().to_string();
    let app = crate::server::router(
        rt.clone(),
        rt.host().clone(),
        token.clone(),
        CancellationToken::new(),
    );
    let (url, server) = serve(app).await;
    let (mut peer, _) = connect_async(format!("{}/orb", url.replace("http://", "ws://")))
        .await
        .unwrap();
    send(
        &mut peer,
        json!({"type":"hello","payload":{"token":token,"version":1,
        "capabilities":["audio.pcm16","playback.receipts","host.actions","host.input-gate"]}}),
    )
    .await;
    wait_event(&mut peer, "welcome").await;
    wait_event(&mut peer, "state.snapshot").await;
    (peer, server)
}
#[tokio::test]
async fn realtime_transcript_and_playback_need_correlated_receipts() {
    let (_dir, rt) = runtime();
    let (mut desktop, server) = peer(&rt).await;
    let voice = Voice::new();
    let stop = CancellationToken::new();
    voice.0.state.lock().mic = Some(Microphone {
        id: 1,
        stop: stop.clone(),
        commands: None,
    });
    let socket = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let profile = Profile {
        provider: "openai".into(),
        base_url: format!("ws://{}", socket.local_addr().unwrap()),
        model: "mock".into(),
        ..Default::default()
    };
    let session = tokio::spawn({
        let voice = voice.clone();
        let rt = rt.clone();
        async move { native::run(&voice, &rt, 1, &profile).await }
    });
    let (conn, _) = timeout(Duration::from_secs(3), socket.accept())
        .await
        .unwrap()
        .unwrap();
    let mut provider = accept_async(conn).await.unwrap();
    let setup = provider.next().await.unwrap().unwrap();
    let setup: Value = serde_json::from_slice(&setup.into_data()).unwrap();
    assert_eq!(setup["type"], "session.update");
    send(&mut provider, json!({"type":"session.updated"})).await;
    let mic = wait_event(&mut desktop, "action.request").await;
    assert_eq!(mic["payload"]["action"], "mic.start");
    send(&mut desktop, json!({"type":"action.result","id":mic["id"]})).await;
    for event in [
        json!({"type":"input_audio_buffer.speech_started"}),
        json!({"type":"conversation.item.input_audio_transcription.completed","transcript":"uncorrelated"}),
        json!({"type":"input_audio_buffer.speech_started","item_id":"empty"}),
        json!({"type":"conversation.item.input_audio_transcription.completed","item_id":"empty","transcript":" "}),
        json!({"type":"conversation.item.input_audio_transcription.completed","item_id":"empty","transcript":"late"}),
        json!({"type":"input_audio_buffer.speech_started","item_id":"a"}),
        json!({"type":"conversation.item.input_audio_transcription.completed","item_id":"wrong","transcript":"ignored"}),
        json!({"type":"response.created","response":{"id":"b"}}),
        json!({"type":"response.output_audio.delta","response_id":"b","delta":"AEA="}),
        json!({"type":"response.output_audio_transcript.delta","response_id":"b","delta":"Spoken."}),
        json!({"type":"response.done","response":{"id":"b","status":"completed"}}),
        json!({"type":"conversation.item.input_audio_transcription.completed","item_id":"a","transcript":"recorded"}),
    ] {
        send(&mut provider, event).await;
    }
    let batch = wait_event(&mut desktop, "playback.begin").await["payload"].clone();
    wait_event(&mut desktop, "playback.end").await;
    let state = rt.snapshot();
    assert_eq!(state["Conversation"][0]["Text"], "recorded");
    assert_eq!(state["Conversation"][1]["Text"], "Spoken.");
    assert_eq!(state["Conversation"][1]["Spoken"], 0);
    assert_eq!(state["Conversation"][1]["Done"], false);
    send(
        &mut desktop,
        json!({"type":"playback.started","payload":batch}),
    )
    .await;
    send(
        &mut desktop,
        json!({"type":"playback.completed","payload":batch}),
    )
    .await;
    let s = until(&rt, |v| v["Conversation"][1]["Done"] == true).await;
    assert_eq!(s["Conversation"][1]["Spoken"], 7);
    session.abort();
    server.abort();
}
#[tokio::test]
async fn reviewed_desktop_action_retires_its_frame_and_hides_tokens() {
    let (_dir, rt) = runtime();
    let (mut desktop, server) = peer(&rt).await;
    let voice = Voice::new();
    let t = voice
        .begin(&rt, Some(("request", true)), None, false)
        .unwrap();
    let worker = tokio::spawn(async move {
        let mut owner = desktop::Desktop::default();
        let observed = owner.step(&t, &json!({"op":"observe"}), "").await.unwrap();
        assert_eq!(observed["status"], "observed");
        assert!(observed.get("frame").is_none());
        let receipt = owner
            .step(&t, &json!({"op":"click","target":1}), "")
            .await
            .unwrap();
        assert!(receipt.get("frame").is_none());
        assert_eq!(receipt["recovery"], "stop");
        let duplicate = owner
            .step(&t, &json!({"op":"click","target":1}), "")
            .await
            .unwrap();
        assert_eq!(duplicate["delivery"], "not_sent");
        t.finish(None);
    });
    let req = wait_event(&mut desktop, "action.request").await;
    assert_eq!(req["payload"]["args"]["op"], "observe");
    send(&mut desktop,json!({"type":"action.result","id":req["id"],"payload":{"status":"observed","items":[{"id":1}],"frame":"host-private"}})).await;
    let req = wait_event(&mut desktop, "action.request").await;
    assert_eq!(req["payload"]["args"]["frame"], "host-private");
    assert!(req["payload"]["args"]["review_scope"].is_string());
    send(&mut desktop, json!({"type":"action.ready","id":req["id"]})).await;
    assert_eq!(
        wait_event(&mut desktop, "action.commit").await["id"],
        req["id"]
    );
    send(
        &mut desktop,
        json!({"type":"action.result","id":req["id"],"payload":{"status":"delivery_unknown"}}),
    )
    .await;
    worker.await.unwrap();
    server.abort();
}

#[test]
fn caption_boundaries_respect_unicode_and_keep_the_complete_note() {
    assert_eq!(stage_caption("Version 1.2. Next."), "Version 1.2. Next.");
    assert_eq!(stage_caption("One. Two! Three"), "One.");
    let many = "中".repeat(181);
    assert_eq!(stage_caption(&many).chars().count(), 180);
}

#[tokio::test]
async fn revoked_screen_request_cannot_resume_on_a_new_grant() {
    let (_dir, rt) = runtime();
    let (mut desktop, server) = peer(&rt).await;
    let v = Voice::new();
    let t = v.begin(&rt, Some(("read", true)), None, false).unwrap();
    let command = tokio::spawn({
        let t = t.clone();
        async move {
            let mut session = cascade::Session::new("read".into());
            session.run(&t,"view","computer_step",json!({"mode":"inspect","request":"read",
                "keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"observe"}}),true).await.unwrap()
        }
    });
    let req = wait_event(&mut desktop, "action.request").await;
    v.revoke_visual();
    assert_eq!(
        wait_event(&mut desktop, "action.cancel").await["id"],
        req["id"]
    );
    let result = command.await.unwrap();
    assert_eq!(result["error"], "visual_permission_revoked");
    let mut controls = desktop::Desktop::default();
    assert!(
        controls
            .step(&t, &json!({"op":"observe"}), "read")
            .await
            .is_err()
    );
    let next = v.begin(&rt, Some(("new", true)), None, false).unwrap();
    assert!(t.stop.is_cancelled());
    assert!(!next.visual.is_cancelled());
    next.finish(None);
    server.abort();
}

#[tokio::test]
async fn interrupted_caption_keeps_no_unheard_bytes_or_stale_completion() {
    let (_dir, rt) = runtime();
    let voice = Voice::new();
    let a = voice
        .begin(&rt, Some(("request", true)), None, false)
        .unwrap();
    a.caption("First. Second. Third.", vec![]).unwrap();
    voice
        .dispatch(rt.clone(), "interrupt", json!({}))
        .await
        .unwrap();
    let b = voice.begin(&rt, Some(("next", true)), None, false).unwrap();
    assert!(a.caption("stale", vec![]).is_err());
    a.finish(None);
    assert!(voice.busy());
    b.caption("new", vec![]).unwrap();
    b.finish(None);
    let state = rt.snapshot();
    assert_eq!(state["Conversation"][1]["Text"], "First.");
    assert_eq!(state["Conversation"][1]["Interrupted"], true);
    assert_eq!(state["Conversation"][1]["Done"], true);
    assert_eq!(state["Conversation"][1]["Spoken"], 0);
    assert_eq!(state["Conversation"][3]["Text"], "new");
    assert!(!voice.busy());
}
#[test]
fn model_identifiers_do_not_become_paths() {
    let root = std::path::Path::new("/unused");
    assert!(model_path(root, "../qwen3-asr-1.7b").is_none());
    assert!(model_path(root, "local:unknown").is_none());
    assert_eq!(
        model_path(root, "local:qwen3-asr-1.7b").unwrap(),
        root.join("models/qwen3-asr-1.7b-gguf-q8/Qwen3-ASR-1.7B-Q8_0.gguf")
    );
    assert_eq!(voices("orb:deepseek")[1]["Language"], "en");
    assert_eq!(voices("local:kokoro")[0]["ID"], "zf_001");
}

#[tokio::test]
async fn host_attested_incremental_ink_is_revised_by_private_identity() {
    let (_dir, rt) = runtime();
    let (mut peer, server) = peer(&rt).await;
    let voice = Voice::new();
    let mut original = String::new();
    for pass in 0..2 {
        let arg = if pass == 0 {
            json!({"op":"ink","ink":{"id":"untrusted","tool":"pen","path":"0,0 5,5 15,15 20,20 40,40 65,65 80,80 90,90 95,95 100,100 120,120"}})
        } else {
            json!({"op":"ink","edit":"translate","layer":1,"dx":10,"dy":20})
        };
        let t = voice
            .begin(&rt, Some(("current request", true)), None, false)
            .unwrap();
        let worker = tokio::spawn(async move {
            let mut tool = cascade::Session::new("current request".into());
            let result = tool
                .run(
                    &t,
                    "update",
                    "annotate_screen",
                    json!({"mode":"ink","request":"current request","action":arg}),
                    true,
                )
                .await
                .unwrap();
            t.finish(None);
            result
        });
        let next = wait_event(&mut peer, "action.request").await;
        assert_eq!(next["payload"]["args"]["op"], "display_begin");
        send(&mut peer,json!({"type":"action.result","id":next["id"],"payload":{"status":"canvas","frame":"lease"}})).await;
        let mut mark = Value::Null;
        let mut sequence = 0;
        loop {
            let next = wait_event(&mut peer, "action.request").await;
            let step = &next["payload"]["args"];
            let p = &step["ink"];
            assert_eq!(step["frame"], "lease");
            assert_eq!(p["seq"], sequence);
            assert_ne!(p["id"], "untrusted");
            if pass == 1 {
                assert_eq!(step["prior_ink"], original)
            } else {
                assert!(step.get("prior_ink").is_none())
            }
            let ready = p["phase"] == "ready";
            let mut reply = json!({"status":format!("ink_{}",value(p,"phase"))});
            if ready {
                assert_eq!(step["verify_ink"], true);
                assert!(!mark.is_null());
                assert_eq!(mark["id"], p["id"]);
                mark["phase"] = json!("ready");
                mark["path"] = p["path"].clone();
                reply["projection"] = json!(desktop::ink_projection(&mark).unwrap());
                if pass == 0 {
                    original = value(p, "id").to_owned();
                } else {
                    assert_ne!(p["id"], original);
                    assert_eq!(p["replace"], true);
                    assert_eq!(step["translate_ink"], true);
                    reply["translated"] = json!(true);
                }
            } else {
                assert!(step.get("verify_ink").is_none());
                if sequence == 0 {
                    mark = p.clone();
                    assert_eq!(p["phase"], "begin");
                } else {
                    assert_eq!(p["phase"], "delta");
                }
            }
            send(
                &mut peer,
                json!({"type":"action.result","id":next["id"],"payload":reply}),
            )
            .await;
            if ready {
                break;
            }
            sequence += 1;
        }
        let result = worker.await.unwrap();
        assert_eq!(result["status"], "ink_ready");
        assert_eq!(result["layer"], 1);
        assert!(!result.to_string().contains(&original));
    }
    assert_eq!(
        voice.0.canvas.lock().describe()["layers"][0]["bounds"],
        json!([10, 20, 130, 140])
    );
    server.abort();
}
