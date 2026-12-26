//! Per-lease correlation and the inputgate.BeforeDispatch handshake. Approval
//! remains local to the Mac. A hold only delays authorizing a reviewed step.
use super::*;
use std::collections::HashMap;
use tokio::{
    sync::oneshot,
    time::{Instant, timeout},
};

const STEP: &str = "computer.step";
const PREVIEW: &str = "computer.preview";

fn action_timeout(name: &str) -> Duration {
    match name {
        "mic.start" | "mic.request" => Duration::from_secs(120),
        "computer.discard-ink" => Duration::from_secs(2),
        "computer.warm_window" | "computer.frame" | PREVIEW => Duration::from_millis(1800),
        _ => Duration::from_secs(25),
    }
}

#[derive(Default)]
pub(super) struct Calls {
    pending: HashMap<String, Pending>,
    held: bool,
    // A short bounded tail permits timing-only observations of retired
    // actions. It contains neither arguments nor the reply body.
    timings: HashMap<String, Instant>,
}

struct Pending {
    result: oneshot::Sender<Result<Value>>,
    step: bool,
    cancellable: bool,
    ready: bool,
    stale: bool,
}

#[derive(Clone, Debug, Deserialize)]
pub struct ComputerTiming {
    #[serde(skip)]
    pub action_id: String,
    #[serde(skip)]
    pub late: bool,
    #[serde(skip)]
    pub round_trip: Duration,
    pub elapsed_us: i64,
    #[serde(default)]
    pub review_us: i64,
    #[serde(default)]
    pub dispatch_us: i64,
    #[serde(default)]
    pub first_paint_us: i64,
    #[serde(default)]
    pub last_paint_us: i64,
}

/// Removing the waiter and queuing cancellation is synchronous. This also
/// covers a dropped future (barge-in or an enclosing deadline).
struct Ticket<'a> {
    peer: &'a Peer,
    id: String,
}

impl Drop for Ticket<'_> {
    fn drop(&mut self) {
        let mut calls = self.peer.calls.lock().unwrap();
        if calls
            .pending
            .remove(&self.id)
            .is_some_and(|p| p.cancellable)
        {
            let _ = self.peer.event("action.cancel", &self.id, Value::Null);
        }
    }
}

impl Host {
    pub fn subscribe_timing(&self) -> broadcast::Receiver<ComputerTiming> {
        self.0.timings.subscribe()
    }

    pub async fn action(&self, name: &str, args: Value) -> Result<Value> {
        self.action_on(&self.peer()?, name, args).await
    }

    pub(super) async fn action_on(
        &self,
        peer: &Arc<Peer>,
        name: &str,
        args: Value,
    ) -> Result<Value> {
        if !peer.has(ACTIONS) || name == STEP && !peer.has(INPUT_GATE) {
            bail!(NO_HOST);
        }
        let mut action = json!({"action":name});
        if !args.is_null() {
            action["args"] = args;
        }
        let ticket = Ticket {
            peer,
            id: self.next().to_string(),
        };
        let (tx, rx) = oneshot::channel();
        {
            let mut calls = peer.calls.lock().unwrap();
            let held = calls.held;
            calls.pending.insert(
                ticket.id.clone(),
                Pending {
                    result: tx,
                    step: name == STEP,
                    cancellable: matches!(name, STEP | PREVIEW),
                    ready: false,
                    stale: held,
                },
            );
            if name == STEP && self.0.timings.receiver_count() > 0 {
                calls
                    .timings
                    .retain(|_, start| start.elapsed() < action_timeout(STEP));
                if calls.timings.len() < 128 {
                    calls.timings.insert(ticket.id.clone(), Instant::now());
                }
            }
            peer.event("action.request", &ticket.id, action)?;
        }
        tokio::select! {
            biased;
            _ = peer.closed.cancelled() => Err(anyhow!(NO_HOST)),
            result = timeout(action_timeout(name), rx) => {
                result.map_err(|_| anyhow!("Host action timed out"))?
                    .map_err(|_| anyhow!("Host action cancelled"))?
            }
        }
    }

    /// A tentative interruption invalidates a prior screen read. The host
    /// may continue audio while any active step waits for the turn to settle.
    pub fn hold_input(&self) {
        if let Ok(peer) = self.peer() {
            let mut calls = peer.calls.lock().unwrap();
            calls.held = true;
            for pending in calls.pending.values_mut().filter(|p| p.step) {
                pending.stale = true;
            }
        }
    }

    pub fn resume_input(&self) {
        if let Ok(peer) = self.peer() {
            let mut calls = peer.calls.lock().unwrap();
            calls.held = false;
            for (id, pending) in calls.pending.iter_mut() {
                if pending.step && pending.ready {
                    pending.stale = false;
                    pending.ready = false;
                    let _ = peer.event("action.recheck", id, Value::Null);
                }
            }
        }
    }

    /// A changed turn or withdrawn grant retires both pending reviews and
    /// previews. Replies for the old IDs cannot satisfy a new action.
    pub fn cancel_input(&self) {
        if let Ok(peer) = self.peer() {
            let mut calls = peer.calls.lock().unwrap();
            calls.held = false;
            calls.pending.retain(|id, pending| {
                if pending.cancellable {
                    let _ = peer.event("action.cancel", id, Value::Null);
                }
                !pending.cancellable
            });
        }
    }
}

impl Peer {
    pub(super) fn reply(
        &self,
        reply: Envelope,
        timings: &broadcast::Sender<ComputerTiming>,
    ) -> Result<()> {
        let mut calls = self.calls.lock().unwrap();
        let id = &reply.id;
        if reply.kind == "action.ready" {
            let held = calls.held;
            let Some(pending) = calls.pending.get_mut(id) else {
                return Ok(());
            };
            if !pending.step || !reply.error.is_empty() {
                let entry = calls.pending.remove(id).unwrap();
                if entry.cancellable {
                    self.event("action.cancel", id, Value::Null)?;
                }
                let _ = entry.result.send(Err(anyhow!("Unexpected input review")));
                return Ok(());
            }
            if held {
                pending.ready = true;
            } else if std::mem::take(&mut pending.stale) {
                self.event("action.recheck", id, Value::Null)?;
            } else {
                self.event("action.commit", id, Value::Null)?;
            }
            return Ok(());
        }

        let pending = calls.pending.remove(id);
        if let Some(start) = calls.timings.remove(id)
            && start.elapsed() <= action_timeout(STEP)
            && let Some(value) = reply.payload.get("timing")
            && let Ok(mut event) = serde_json::from_value::<ComputerTiming>(value.clone())
        {
            event.action_id = id.clone();
            event.late = pending.is_none();
            event.round_trip = start.elapsed();
            let _ = timings.send(event);
        }
        if let Some(entry) = pending {
            let result = if reply.error.is_empty() {
                Ok(reply.payload)
            } else {
                Err(anyhow!(reply.error))
            };
            let _ = entry.result.send(result);
        }
        Ok(())
    }
}
