use super::*;
use axum::{
    body::{Body, Bytes},
    extract::{
        State,
        ws::{
            CloseFrame, WebSocket, WebSocketUpgrade, close_code,
            rejection::WebSocketUpgradeRejection,
        },
    },
    http::{HeaderMap, StatusCode, header},
    response::{IntoResponse, Response},
    routing::{get, post},
};
use futures_util::{
    SinkExt, StreamExt,
    stream::{self, SplitSink, SplitStream},
};
use std::convert::Infallible;
use subtle::ConstantTimeEq;
use tokio::{
    task::JoinSet,
    time::{self, Instant, MissedTickBehavior, timeout},
};

const VERSION: u64 = 1;
const PING_INTERVAL: Duration = Duration::from_secs(15);

#[derive(Clone)]
struct Endpoint<R> {
    rt: R,
    host: Host,
    token: Arc<str>,
    shutdown: CancellationToken,
}

pub(super) fn routes<R: Control>(
    rt: R,
    host: Host,
    token: String,
    shutdown: CancellationToken,
) -> Router {
    Router::new()
        .route("/orb", get(upgrade::<R>))
        .route("/lifecycle/shutdown-if-idle", post(retire::<R>))
        .with_state(Endpoint {
            rt,
            host,
            token: token.into(),
            shutdown,
        })
}

fn foreign(headers: &HeaderMap) -> bool {
    headers
        .get_all(header::ORIGIN)
        .iter()
        .any(|value| !value.is_empty())
}

fn authenticated(expected: &str, offered: &str) -> bool {
    !expected.is_empty() && bool::from(expected.as_bytes().ct_eq(offered.as_bytes()))
}

async fn retire<R: Control>(State(endpoint): State<Endpoint<R>>, headers: HeaderMap) -> Response {
    if foreign(&headers) {
        return StatusCode::FORBIDDEN.into_response();
    }
    let bearer = headers
        .get(header::AUTHORIZATION)
        .and_then(|s| s.to_str().ok())
        .and_then(|s| s.strip_prefix("Bearer "))
        .unwrap_or_default()
        .trim();
    if !authenticated(&endpoint.token, bearer) {
        return StatusCode::UNAUTHORIZED.into_response();
    }
    if endpoint.shutdown.is_cancelled() {
        return StatusCode::SERVICE_UNAVAILABLE.into_response();
    }
    let idle = endpoint.rt.prepare_shutdown();
    let reply = if idle {
        "{\"shutdown\":true}\n"
    } else {
        "{\"shutdown\":false}\n"
    };
    // Signal graceful shutdown only after HTTP has taken the response data.
    let body = stream::unfold(Some(reply), move |state| {
        let shutdown = endpoint.shutdown.clone();
        async move {
            if let Some(reply) = state {
                Some((
                    Ok::<_, Infallible>(Bytes::from_static(reply.as_bytes())),
                    None,
                ))
            } else {
                if idle {
                    shutdown.cancel();
                }
                None
            }
        }
    });
    (
        [(header::CONTENT_TYPE, "application/json")],
        Body::from_stream(body),
    )
        .into_response()
}

async fn upgrade<R: Control>(
    State(endpoint): State<Endpoint<R>>,
    headers: HeaderMap,
    upgrade: Result<WebSocketUpgrade, WebSocketUpgradeRejection>,
) -> Response {
    if foreign(&headers) {
        return StatusCode::FORBIDDEN.into_response();
    }
    if endpoint.shutdown.is_cancelled() {
        return StatusCode::SERVICE_UNAVAILABLE.into_response();
    }
    let upgrade = match upgrade {
        Ok(upgrade) => upgrade,
        Err(error) => return error.into_response(),
    };
    upgrade
        .max_frame_size(MAX_MESSAGE)
        .max_message_size(MAX_MESSAGE)
        .on_upgrade(move |socket| async move {
            tokio::select! {
                biased;
                _ = endpoint.shutdown.cancelled() => {},
                _ = connection(&endpoint, socket) => {},
            }
        })
}

#[derive(Deserialize)]
struct Greeting {
    token: String,
    version: u64,
    capabilities: Option<Vec<String>>,
}

async fn greet(ws: &mut WebSocket, token: &str) -> Result<Vec<&'static str>, &'static str> {
    let hello = timeout(TIMEOUT, ws.recv()).await;
    let Ok(Some(Ok(Message::Text(raw)))) = hello else {
        return Err("Unauthorized");
    };
    let envelope: Envelope = serde_json::from_str(&raw).map_err(|_| "Unauthorized")?;
    let greeting: Greeting =
        serde_json::from_value(envelope.payload).map_err(|_| "Unauthorized")?;
    if envelope.kind != "hello" || !authenticated(token, &greeting.token) {
        return Err("Unauthorized");
    }
    if greeting.version != VERSION {
        return Err("Unsupported Orb protocol version");
    }
    let offered = greeting.capabilities.unwrap_or_default();
    Ok([AUDIO, RECEIPTS, ACTIONS, INPUT_GATE]
        .into_iter()
        .filter(|cap| offered.iter().any(|v| v == cap))
        .collect())
}

async fn reject(ws: &mut WebSocket, reason: &'static str) {
    let _ = timeout(
        TIMEOUT,
        ws.send(Message::Close(Some(CloseFrame {
            code: close_code::POLICY,
            reason: reason.into(),
        }))),
    )
    .await;
}

struct Lease<'a>(&'a Host, Arc<Peer>);

impl Drop for Lease<'_> {
    fn drop(&mut self) {
        self.1.closed.cancel();
        self.1.detach();
        let mut current = self.0.0.lease.lock().unwrap();
        if current.as_ref().is_some_and(|p| Arc::ptr_eq(p, &self.1)) {
            *current = None;
        }
    }
}

async fn connection<R: Control>(endpoint: &Endpoint<R>, mut socket: WebSocket) -> Result<()> {
    let caps = match greet(&mut socket, &endpoint.token).await {
        Ok(caps) => caps,
        Err(reason) => {
            reject(&mut socket, reason).await;
            return Ok(());
        }
    };
    let host = &endpoint.host;
    let (out, messages) = mpsc::channel(256);
    let peer = Arc::new(Peer {
        id: host.next(),
        capabilities: caps,
        out,
        closed: endpoint.shutdown.child_token(),
        calls: Mutex::default(),
        device: Mutex::default(),
    });
    // Subscribe before taking the snapshot. No other producer can enqueue
    // an action ahead of the greeting and initial state.
    let changes = endpoint.rt.subscribe();
    peer.event(
        "welcome",
        "",
        json!({
            "version": VERSION, "daemon":"orbd", "capabilities":peer.capabilities
        }),
    )?;
    peer.event("state.snapshot", "", endpoint.rt.snapshot())?;
    let lease = {
        let mut current = host.0.lease.lock().unwrap();
        if current.is_none() {
            *current = Some(peer.clone());
            Some(Lease(host, peer.clone()))
        } else {
            None
        }
    };
    let Some(_lease) = lease else {
        reject(&mut socket, "Orb already has a connected host").await;
        return Ok(());
    };

    let (writer, reader) = socket.split();
    let (calls, queue) = mpsc::channel(64);
    // Dropping the other futures closes both halves, the watch subscription,
    // pending OAuth jobs and the microphone attach, before releasing the lease.
    tokio::select! {
        biased;
        _ = peer.closed.cancelled() => Ok(()),
        result = write_loop(writer, messages) => result,
        result = read_loop(host, &peer, reader, calls) => result,
        result = commands(&endpoint.rt, &peer, queue) => result,
        result = publish(&endpoint.rt, &peer, changes) => result,
        _ = async { host.attach(&peer).await; std::future::pending::<()>().await } => Ok(()),
    }
}

async fn write_loop(
    mut writer: SplitSink<WebSocket, Message>,
    mut messages: mpsc::Receiver<Message>,
) -> Result<()> {
    while let Some(frame) = messages.recv().await {
        timeout(TIMEOUT, writer.send(frame)).await??;
    }
    Ok(())
}

async fn read_loop(
    host: &Host,
    peer: &Arc<Peer>,
    mut reader: SplitStream<WebSocket>,
    commands: mpsc::Sender<Envelope>,
) -> Result<()> {
    let mut deadline = Instant::now() + PING_INTERVAL;
    let mut ping = None;
    loop {
        let frame = tokio::select! {
            biased;
            _ = time::sleep_until(deadline) => {
                if ping.is_some() { bail!("Desktop ping timed out"); }
                let nonce = Bytes::copy_from_slice(&host.next().to_be_bytes());
                peer.send(Message::Ping(nonce.clone()))?;
                ping = Some(nonce);
                deadline = Instant::now() + TIMEOUT;
                continue;
            }
            msg = reader.next() => match msg {
                Some(msg) => msg?,
                None => return Ok(()),
            }
        };
        let raw = match frame {
            Message::Text(raw) => raw,
            Message::Binary(bytes) => {
                host.capture(peer, &bytes)?;
                continue;
            }
            Message::Pong(nonce) => {
                if ping.as_ref() == Some(&nonce) {
                    ping = None;
                    deadline = Instant::now() + PING_INTERVAL;
                }
                continue;
            }
            Message::Ping(_) => continue, // tungstenite answers automatically
            Message::Close(_) => return Ok(()),
        };
        let envelope: Envelope = serde_json::from_str(&raw)?;
        match envelope.kind.as_str() {
            "command" if !envelope.id.is_empty() => {
                commands
                    .try_send(envelope)
                    .map_err(|_| anyhow!("Desktop command queue full"))?;
            }
            "action.ready" | "action.result" => peer.reply(envelope, &host.0.timings)?,
            "playback.started" | "playback.completed" | "playback.cancelled" => {
                if peer.has(RECEIPTS) {
                    peer.receipt(&envelope);
                }
            }
            "host.levels" => {
                if peer.has(AUDIO) {
                    peer.set_levels(envelope.payload);
                }
            }
            _ => bail!("Invalid desktop message"),
        }
    }
}

async fn commands<R: Control>(
    rt: &R,
    peer: &Arc<Peer>,
    mut queue: mpsc::Receiver<Envelope>,
) -> Result<()> {
    let mut sign_ins = JoinSet::new();
    loop {
        let Some(mut call) = (tokio::select! {
            result = sign_ins.join_next(), if !sign_ins.is_empty() => {
                if let Some(result) = result { result??; }
                continue;
            }
            cmd = queue.recv() => cmd,
        }) else {
            return Ok(());
        };
        let method = call.payload["method"]
            .as_str()
            .unwrap_or_default()
            .to_owned();
        let args = call
            .payload
            .get_mut("args")
            .map(Value::take)
            .unwrap_or_default();
        let args = if args.is_null() { json!({}) } else { args };
        if method == "connectBrain" && args["brain"]["provider"] == "chatgpt" {
            // Waiting for an OAuth redirect must not block ordinary commands.
            let (rt, peer) = (rt.clone(), peer.clone());
            sign_ins.spawn(async move {
                send_result(&peer, &call.id, rt.dispatch(&method, args).await)
            });
        } else {
            let result = if method.is_empty() || !args.is_object() {
                Err(anyhow!("Invalid command payload"))
            } else {
                rt.dispatch(&method, args).await
            };
            send_result(peer, &call.id, result)?;
        }
    }
}

fn send_result(peer: &Peer, id: &str, result: Result<Value>) -> Result<()> {
    match result {
        Ok(value) => peer.event("result", id, value),
        Err(error) => peer.send(message("result", id, Value::Null, &error.to_string())),
    }
}

async fn publish<R: Control>(rt: &R, peer: &Peer, mut changes: watch::Receiver<u64>) -> Result<()> {
    let mut ticker = time::interval(Duration::from_secs(1) / 30);
    ticker.set_missed_tick_behavior(MissedTickBehavior::Skip);
    let mut last = Device::silent();
    loop {
        tokio::select! {
            change = changes.changed() => {
                change?;
                peer.event("state.snapshot", "", rt.snapshot())?;
            }
            _ = ticker.tick() => {
                let now = rt.levels();
                if now != last {
                    last = now.clone();
                    peer.event("levels", "", now)?;
                }
            }
        }
    }
}
