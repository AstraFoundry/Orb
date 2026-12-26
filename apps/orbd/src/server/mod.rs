//! Orb Client Protocol v1. This ports the single-owner lease and correlated
//! actions from orbd/internal/server and packages/core/protocol. The original
//! host boundary follows Qwen-Live-Harness and qwen-audio-agent.
//!
//! The reader stays independent of command execution. A desktop may need to
//! service a microphone request before the command that created it can finish.
mod actions;
mod audio;
mod socket;
#[cfg(test)]
mod tests;

use crate::runtime::Runtime;
use actions::Calls;
pub use actions::ComputerTiming;
use anyhow::{Result, anyhow, bail};
use audio::{Capture, Device};
use axum::{Router, extract::ws::Message};
use serde::Deserialize;
use serde_json::{Value, json};
use std::{
    sync::{
        Arc, Mutex,
        atomic::{AtomicU64, Ordering},
    },
    time::Duration,
};
use tokio::sync::{broadcast, mpsc, watch};
use tokio_util::sync::CancellationToken;

const MAX_MESSAGE: usize = 8 << 20;
const TIMEOUT: Duration = Duration::from_secs(3);
const NO_HOST: &str = "Orb is waiting for the desktop app.";
const AUDIO: &str = "audio.pcm16";
const RECEIPTS: &str = "playback.receipts";
const ACTIONS: &str = "host.actions";
const INPUT_GATE: &str = "host.input-gate";

/// The daemon owns one Host across desktop reconnections.
#[derive(Clone)]
pub struct Host(Arc<Inner>);

struct Inner {
    lease: Mutex<Option<Arc<Peer>>>,
    sequence: AtomicU64,
    timings: broadcast::Sender<ComputerTiming>,
    mic_op: tokio::sync::Mutex<()>,
    capture: Mutex<Option<Capture>>,
}

/// Device state and pending actions belong to this connection, never a
/// replacement that happens to have the same capabilities.
struct Peer {
    id: u64,
    capabilities: Vec<&'static str>,
    out: mpsc::Sender<Message>,
    closed: CancellationToken,
    calls: Mutex<Calls>,
    device: Mutex<Device>,
}

impl Default for Host {
    fn default() -> Self {
        Self::new()
    }
}

impl Host {
    pub fn new() -> Self {
        Self(Arc::new(Inner {
            lease: Mutex::default(),
            sequence: AtomicU64::new(1),
            timings: broadcast::channel(128).0,
            mic_op: tokio::sync::Mutex::new(()),
            capture: Mutex::default(),
        }))
    }

    pub fn connected(&self) -> bool {
        self.peer().is_ok()
    }

    fn next(&self) -> u64 {
        self.0.sequence.fetch_add(1, Ordering::Relaxed)
    }

    fn peer(&self) -> Result<Arc<Peer>> {
        self.0
            .lease
            .lock()
            .unwrap()
            .as_ref()
            .filter(|peer| !peer.closed.is_cancelled())
            .cloned()
            .ok_or_else(|| anyhow!(NO_HOST))
    }
}

impl Peer {
    fn has(&self, capability: &str) -> bool {
        self.capabilities.contains(&capability)
    }

    fn send(&self, message: Message) -> Result<()> {
        // A slow host must never turn a missing frame, cancellation or
        // control reply into an apparent success. Retire the whole lease.
        if self.closed.is_cancelled() || self.out.try_send(message).is_err() {
            self.closed.cancel();
            bail!(NO_HOST);
        }
        Ok(())
    }

    fn event(&self, kind: &str, id: &str, payload: Value) -> Result<()> {
        self.send(message(kind, id, payload, ""))
    }
}

#[derive(Deserialize)]
struct Envelope {
    #[serde(rename = "type")]
    kind: String,
    #[serde(default)]
    id: String,
    #[serde(default)]
    payload: Value,
    #[serde(default)]
    error: String,
}

fn message(kind: &str, id: &str, payload: Value, error: &str) -> Message {
    let mut frame = json!({"type":kind});
    if !id.is_empty() {
        frame["id"] = id.into();
    }
    if !payload.is_null() {
        frame["payload"] = payload;
    }
    if !error.is_empty() {
        frame["error"] = error.into();
    }
    Message::Text(frame.to_string().into())
}

// Keep transport tests independent of ACP processes, databases and providers.
trait Control: Send + Sync + Clone + 'static {
    fn snapshot(&self) -> Value;
    fn subscribe(&self) -> watch::Receiver<u64>;
    fn levels(&self) -> Value;
    fn dispatch(&self, method: &str, args: Value) -> impl Future<Output = Result<Value>> + Send;
    fn prepare_shutdown(&self) -> bool;
}

impl Control for Runtime {
    fn snapshot(&self) -> Value {
        Runtime::snapshot(self)
    }
    fn subscribe(&self) -> watch::Receiver<u64> {
        Runtime::subscribe(self)
    }
    fn levels(&self) -> Value {
        Runtime::levels(self)
    }
    async fn dispatch(&self, method: &str, args: Value) -> Result<Value> {
        Runtime::dispatch(self, method, args).await
    }
    fn prepare_shutdown(&self) -> bool {
        Runtime::prepare_shutdown(self)
    }
}

pub fn router(rt: Runtime, host: Host, token: String, shutdown: CancellationToken) -> Router {
    socket::routes(rt, host, token, shutdown)
}
