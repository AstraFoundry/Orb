//! Exercise the wire boundary against a real local WebSocket and synthetic
//! device. No desktop session, external network, agent, or provider is used.
use super::*;
use futures_util::{SinkExt, StreamExt};
use std::{net::SocketAddr, sync::atomic::AtomicBool};
use tokio::{
    net::{TcpListener, TcpStream},
    sync::Notify,
    time::timeout,
};
use tokio_tungstenite::{
    MaybeTlsStream, WebSocketStream, connect_async,
    tungstenite::{
        Message as Frame, client::IntoClientRequest, protocol::frame::coding::CloseCode,
    },
};

type Client = WebSocketStream<MaybeTlsStream<TcpStream>>;
const TEST_KEY: &str = "local-test-only";
const ALL: [&str; 4] = [AUDIO, RECEIPTS, ACTIONS, INPUT_GATE];

#[derive(Clone)]
struct TestControl {
    host: Host,
    updates: watch::Sender<u64>,
    idle: Arc<AtomicBool>,
    finish_auth: Arc<Notify>,
}

impl Control for TestControl {
    fn snapshot(&self) -> Value {
        json!({"counter":*self.updates.borrow()})
    }
    fn subscribe(&self) -> watch::Receiver<u64> {
        self.updates.subscribe()
    }
    fn levels(&self) -> Value {
        self.host.levels()
    }
    async fn dispatch(&self, method: &str, args: Value) -> Result<Value> {
        match method {
            "connectBrain" => self.finish_auth.notified().await,
            "increment" => {
                self.updates.send_modify(|v| *v += 1);
            }
            "echo" => {}
            _ => bail!("Unknown command"),
        }
        Ok(args)
    }
    fn prepare_shutdown(&self) -> bool {
        self.idle.load(Ordering::SeqCst)
    }
}

struct Fixture {
    rt: TestControl,
    addr: SocketAddr,
    shutdown: CancellationToken,
    server: tokio::task::JoinHandle<()>,
}

impl Drop for Fixture {
    fn drop(&mut self) {
        self.shutdown.cancel();
        self.server.abort();
    }
}

impl Fixture {
    async fn open() -> Self {
        let rt = TestControl {
            host: Host::new(),
            updates: watch::channel(0).0,
            idle: Arc::default(),
            finish_auth: Arc::default(),
        };
        let shutdown = CancellationToken::new();
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        let app = socket::routes(
            rt.clone(),
            rt.host.clone(),
            TEST_KEY.into(),
            shutdown.clone(),
        );
        let signal = shutdown.clone();
        let server = tokio::spawn(async move {
            axum::serve(listener, app)
                .with_graceful_shutdown(signal.cancelled_owned())
                .await
                .unwrap();
        });
        Self {
            rt,
            addr,
            server,
            shutdown,
        }
    }

    fn url(&self) -> String {
        format!("ws://{}/orb", self.addr)
    }

    async fn hello(&self, token: &str, version: u32, caps: &[&str]) -> Client {
        let (mut client, _) = connect_async(self.url()).await.unwrap();
        send(
            &mut client,
            json!({"type":"hello","payload":{
                "token":token,"version":version,"capabilities":caps
            }}),
        )
        .await;
        client
    }

    async fn connect(&self, caps: &[&str]) -> Client {
        let mut client = self.hello(TEST_KEY, 1, caps).await;
        let welcome = event(&mut client, "welcome").await;
        assert_eq!(welcome["payload"]["daemon"], "orbd");
        assert_eq!(welcome["payload"]["version"], 1);
        assert!(welcome["payload"].get("token").is_none());
        assert_eq!(
            event(&mut client, "state.snapshot").await["payload"],
            self.rt.snapshot()
        );
        client
    }

    async fn detached(&self) {
        timeout(TIMEOUT, async {
            while self.rt.host.connected() {
                tokio::task::yield_now().await;
            }
        })
        .await
        .unwrap();
    }
}

async fn send(client: &mut Client, msg: Value) {
    client
        .send(Frame::Text(msg.to_string().into()))
        .await
        .unwrap();
}
async fn receive(client: &mut Client) -> Frame {
    timeout(TIMEOUT, client.next())
        .await
        .expect("frame timeout")
        .unwrap()
        .unwrap()
}
async fn read(client: &mut Client) -> Value {
    serde_json::from_str(&receive(client).await.into_text().unwrap()).unwrap()
}
async fn event(client: &mut Client, kind: &str) -> Value {
    let e = read(client).await;
    assert_eq!(e["type"], kind, "{e}");
    e
}
async fn refused(mut client: Client) {
    let Frame::Close(Some(close)) = receive(&mut client).await else {
        panic!("host was accepted");
    };
    assert_eq!(close.code, CloseCode::Policy);
}

#[tokio::test]
async fn authentication_version_origin_capabilities_and_exclusive_lease() {
    let f = Fixture::open().await;
    let mut request = f.url().into_client_request().unwrap();
    request
        .headers_mut()
        .insert("Origin", "https://example.org".parse().unwrap());
    let Err(tokio_tungstenite::tungstenite::Error::Http(reply)) = connect_async(request).await
    else {
        panic!("origin was not rejected");
    };
    assert_eq!(reply.status(), 403);
    refused(f.hello("wrong", 1, &ALL).await).await;
    refused(f.hello(TEST_KEY, 2, &ALL).await).await;
    let mut first = f.hello(TEST_KEY, 1, &["unknown", ACTIONS, ACTIONS]).await;
    assert_eq!(
        event(&mut first, "welcome").await["payload"]["capabilities"],
        json!([ACTIONS])
    );
    event(&mut first, "state.snapshot").await;
    refused(f.hello(TEST_KEY, 1, &ALL).await).await;
    assert!(f.rt.host.action("computer.step", json!({})).await.is_err());
    assert!(f.rt.host.play(&[0.5]).is_err());
    first
        .send(Frame::Binary(vec![1; 641].into()))
        .await
        .unwrap();
    f.detached().await;
    let mut next = f.connect(&ALL).await;
    next.send(Frame::Binary(vec![1; 639].into())).await.unwrap();
    f.detached().await;
}

#[tokio::test]
async fn shutdown_is_authenticated_gated_and_answers_before_exit() {
    let f = Fixture::open().await;
    let url = format!("http://{}/lifecycle/shutdown-if-idle", f.addr);
    let http = reqwest::Client::builder()
        .no_proxy()
        .timeout(TIMEOUT)
        .build()
        .unwrap();
    assert_eq!(http.get(&url).send().await.unwrap().status(), 405);
    for token in ["", "incorrect"] {
        assert_eq!(
            http.post(&url)
                .bearer_auth(token)
                .send()
                .await
                .unwrap()
                .status(),
            401
        );
    }
    let post = || http.post(&url).bearer_auth(TEST_KEY);
    assert_eq!(
        post()
            .header("Origin", "https://example.org")
            .send()
            .await
            .unwrap()
            .status(),
        403
    );
    assert_eq!(
        post().send().await.unwrap().text().await.unwrap(),
        "{\"shutdown\":false}\n"
    );
    assert!(!f.shutdown.is_cancelled());
    f.rt.idle.store(true, Ordering::SeqCst);
    assert_eq!(
        post().send().await.unwrap().text().await.unwrap(),
        "{\"shutdown\":true}\n"
    );
    timeout(TIMEOUT, f.shutdown.cancelled()).await.unwrap();
}

#[tokio::test]
async fn commands_preserve_ids_and_oauth_does_not_block_snapshots_or_errors() {
    let f = Fixture::open().await;
    let mut client = f.connect(&ALL).await;
    send(&mut client,json!({"type":"command","id":"auth","payload":{"method":"connectBrain","args":{"brain":{"provider":"chatgpt"}}}})).await;
    send(
        &mut client,
        json!({"type":"command","id":"one","payload":{"method":"increment","args":{"by":1}}}),
    )
    .await;
    let pair = [read(&mut client).await, read(&mut client).await];
    assert!(pair.contains(&json!({"type":"result","id":"one","payload":{"by":1}})));
    assert!(pair.contains(&json!({"type":"state.snapshot","payload":{"counter":1}})));
    send(
        &mut client,
        json!({"type":"command","id":"unknown","payload":{"method":"missing"}}),
    )
    .await;
    let error = event(&mut client, "result").await;
    assert_eq!(error["id"], "unknown");
    assert_eq!(error["error"], "Unknown command");
    f.rt.finish_auth.notify_one();
    assert_eq!(event(&mut client, "result").await["id"], "auth");
    send(
        &mut client,
        json!({"type":"command","payload":{"method":"echo"}}),
    )
    .await;
    f.detached().await;
}

fn action(host: &Host, name: &'static str) -> tokio::task::JoinHandle<Result<Value>> {
    let host = host.clone();
    tokio::spawn(async move { host.action(name, json!({"op":"click"})).await })
}

#[tokio::test]
async fn held_input_rechecks_with_audio_live_and_new_turn_cancels_old_review() {
    let f = Fixture::open().await;
    let host = &f.rt.host;
    let mut client = f.connect(&ALL).await;
    let task = action(host, "computer.step");
    let id = event(&mut client, "action.request").await["id"].clone();
    host.hold_input();
    send(&mut client, json!({"type":"action.ready","id":id})).await;
    send(
        &mut client,
        json!({"type":"host.levels","payload":{"Mic":{"Level":0.25}}}),
    )
    .await;
    assert_eq!(
        event(&mut client, "levels").await["payload"]["Mic"]["Level"],
        0.25
    );
    host.resume_input();
    assert_eq!(event(&mut client, "action.recheck").await["id"], id);
    send(&mut client, json!({"type":"action.ready","id":id})).await;
    assert_eq!(event(&mut client, "action.commit").await["id"], id);
    send(
        &mut client,
        json!({"type":"action.result","id":id,"payload":"ok"}),
    )
    .await;
    assert_eq!(task.await.unwrap().unwrap(), "ok");
    let mut times = host.subscribe_timing();
    let step = action(host, "computer.step");
    let old = event(&mut client, "action.request").await["id"].clone();
    host.cancel_input();
    assert_eq!(event(&mut client, "action.cancel").await["id"], old);
    assert!(step.await.unwrap().is_err());
    let next = action(host, "computer.preview");
    let new = event(&mut client, "action.request").await["id"].clone();
    send(&mut client,json!({"type":"action.result","id":old,"payload":{"timing":{"elapsed_us":37,"last_paint_us":31},"frame":"discard"}})).await;
    let timing = timeout(TIMEOUT, times.recv()).await.unwrap().unwrap();
    assert!(timing.late);
    assert_eq!(timing.last_paint_us, 31);
    assert_eq!(timing.action_id, old);
    assert!(!next.is_finished());
    next.abort();
    assert_eq!(event(&mut client, "action.cancel").await["id"], new);
}

#[tokio::test]
async fn playback_requires_started_sealed_and_matching_drain_and_fences_old_waiters() {
    let f = Fixture::open().await;
    let host = &f.rt.host;
    let mut client = f.connect(&ALL).await;
    host.play(&[-2., -0.5, 0., 0.5, 2.]).unwrap();
    let id = event(&mut client, "playback.begin").await["payload"].clone();
    assert_eq!(id["sample_rate"], 24000);
    assert_eq!(
        receive(&mut client).await.into_data()[..],
        [2, 0, 128, 0, 192, 0, 0, 0, 64, 255, 127]
    );
    let mut start = host.playback_start().unwrap();
    send(
        &mut client,
        json!({"type":"playback.completed","payload":id}),
    )
    .await;
    send(&mut client, json!({"type":"playback.started","payload":id})).await;
    timeout(TIMEOUT, start.changed()).await.unwrap().unwrap();
    assert!(*start.borrow());
    let receipt = host.seal_playback();
    assert_eq!(event(&mut client, "playback.end").await["payload"], id);
    assert!(host.play(&[0.1]).is_err());
    send(
        &mut client,
        json!({"type":"playback.completed","payload":{"response_id":"wrong"}}),
    )
    .await;
    send(
        &mut client,
        json!({"type":"command","id":"barrier","payload":{"method":"echo"}}),
    )
    .await;
    event(&mut client, "result").await;
    assert!(host.playing());
    send(
        &mut client,
        json!({"type":"playback.completed","payload":id}),
    )
    .await;
    timeout(TIMEOUT, receipt).await.unwrap().unwrap();
    assert!(!host.playing());
    host.play(&[0.1]).unwrap();
    let old = host.seal_playback();
    host.flush();
    host.play(&[0.1]).unwrap();
    drop(old);
    assert!(host.playing());
    let done = host.seal_playback();
    drop(client);
    assert!(timeout(TIMEOUT, done).await.unwrap().is_err());
    f.detached().await;
    assert!(!host.playing());
}

#[tokio::test]
async fn microphone_accepts_first_frame_reconnects_and_orders_stop() {
    let f = Fixture::open().await;
    let host = &f.rt.host;
    let mut client = f.connect(&ALL).await;
    let mut input = tokio::spawn({
        let h = host.clone();
        async move { h.start_mic().await }
    });
    let mut capture = None;
    for phase in 0..2 {
        if phase == 1 {
            client = f.connect(&ALL).await;
        }
        let req = event(&mut client, "action.request").await;
        assert_eq!(req["payload"]["action"], "mic.start");
        let mut bytes = vec![0; 641];
        bytes[0] = 1;
        bytes[2] = 64;
        client.send(Frame::Binary(bytes.into())).await.unwrap();
        send(&mut client, json!({"type":"action.result","id":req["id"]})).await;
        if phase == 0 {
            capture = Some((&mut input).await.unwrap().unwrap());
        }
        let data = timeout(TIMEOUT, capture.as_mut().unwrap().recv())
            .await
            .unwrap()
            .unwrap();
        assert_eq!(data.len(), 320);
        assert_eq!(data[0], 0.5);
        if phase == 0 {
            client.close(None).await.unwrap();
            f.detached().await;
        }
    }
    let stop = tokio::spawn({
        let h = host.clone();
        async move { h.stop_mic().await }
    });
    let req = event(&mut client, "action.request").await;
    assert_eq!(req["payload"]["action"], "mic.stop");
    send(&mut client, json!({"type":"action.result","id":req["id"]})).await;
    stop.await.unwrap().unwrap();
    assert!(capture.as_mut().unwrap().recv().await.is_none());
}
