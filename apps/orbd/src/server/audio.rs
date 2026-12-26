//! 16 kHz microphone and 24 kHz playback, mono PCM16 little endian. The
//! device's started and drained receipts are separate from completion of TTS.
use super::*;
use serde::Serialize;
use tokio::sync::oneshot;

const AUDIO_IN: u8 = 1;
const AUDIO_OUT: u8 = 2;
const MIC_SAMPLES: usize = 320;
const INTERRUPTED: &str = "Orb playback was interrupted.";

pub(super) struct Capture {
    peer_id: u64,
    tx: mpsc::Sender<Vec<f32>>,
}

#[derive(Default)]
pub(super) struct Device {
    levels: Levels,
    batch: Option<Batch>,
}

#[derive(Default, Deserialize, Serialize)]
#[serde(rename_all = "PascalCase", default)]
struct Levels {
    #[serde(alias = "mic")]
    mic: Meter,
    #[serde(alias = "speaker")]
    speaker: Meter,
}

#[derive(Default, Deserialize, Serialize)]
#[serde(rename_all = "PascalCase", default)]
struct Meter {
    #[serde(alias = "level")]
    level: f32,
    #[serde(alias = "bands")]
    bands: [f32; 24],
}

impl Device {
    pub(super) fn silent() -> Value {
        json!(Levels::default())
    }
}

struct Batch {
    id: String,
    started: watch::Sender<bool>,
    completed: oneshot::Sender<()>,
    // Taking this receiver seals the batch and prohibits further writes.
    drain: Option<oneshot::Receiver<()>>,
}

impl Batch {
    fn meta(&self) -> Value {
        json!({"response_id":self.id,"sample_rate":24000})
    }
}

/// Only the exact batch whose waiter was dropped can be flushed. A canceled
/// older future must never clear speech that started after a reconnect.
struct Drain {
    peer: Arc<Peer>,
    id: String,
    result: oneshot::Receiver<()>,
}

impl Drop for Drain {
    fn drop(&mut self) {
        self.peer.flush_batch(Some(&self.id));
    }
}

impl Peer {
    pub(super) fn set_levels(&self, value: Value) {
        if let Ok(levels) = serde_json::from_value::<Levels>(value) {
            self.device.lock().unwrap().levels = levels;
        }
    }

    pub(super) fn detach(&self) {
        *self.device.lock().unwrap() = Device::default();
    }

    pub(super) fn receipt(&self, receipt: &Envelope) {
        let mut device = self.device.lock().unwrap();
        let Some(batch) = device.batch.as_ref() else {
            return;
        };
        if receipt.payload["response_id"].as_str() != Some(&batch.id) {
            return;
        }
        match receipt.kind.as_str() {
            "playback.started" => {
                if !*batch.started.borrow() {
                    batch.started.send_replace(true);
                }
            }
            "playback.completed" if batch.drain.is_none() && *batch.started.borrow() => {
                let batch = device.batch.take().unwrap();
                let _ = batch.completed.send(());
            }
            "playback.cancelled" => device.batch = None,
            _ => {}
        }
    }

    fn flush_batch(&self, expected: Option<&str>) {
        let mut device = self.device.lock().unwrap();
        if let Some(batch) = &device.batch
            && expected.is_none_or(|id| id == batch.id)
        {
            let _ = self.event("playback.flush", "", batch.meta());
            device.batch = None;
        }
    }
}

impl Host {
    pub async fn request_mic(&self) -> Result<()> {
        self.action("mic.request", Value::Null).await.map(|_| ())
    }

    pub async fn start_mic(&self) -> Result<mpsc::Receiver<Vec<f32>>> {
        let _op = self.0.mic_op.lock().await;
        let peer = self.peer()?;
        if !peer.has(AUDIO) {
            bail!("Microphone audio unavailable");
        }
        let (tx, rx) = mpsc::channel(128);
        // Install before asking the host. The first hardware callback can
        // arrive before the host returns its mic.start result.
        *self.0.capture.lock().unwrap() = Some(Capture {
            peer_id: peer.id,
            tx,
        });
        if let Err(error) = self.action_on(&peer, "mic.start", Value::Null).await {
            self.0.capture.lock().unwrap().take();
            return Err(error);
        }
        Ok(rx)
    }

    pub(super) async fn attach(&self, peer: &Arc<Peer>) {
        let _op = self.0.mic_op.lock().await;
        if !peer.has(AUDIO) {
            return;
        }
        {
            let mut capture = self.0.capture.lock().unwrap();
            let Some(input) = capture.as_mut() else {
                return;
            };
            if input.tx.is_closed() || input.peer_id == peer.id {
                return;
            }
            input.peer_id = peer.id;
        }
        // Reattach the device only. The original explicit request to open a
        // conversation or play a briefing must not be replayed.
        if self
            .action_on(peer, "mic.start", Value::Null)
            .await
            .is_err()
            && !peer.closed.is_cancelled()
        {
            self.0.capture.lock().unwrap().take();
        }
    }

    pub(super) fn capture(&self, peer: &Peer, bytes: &[u8]) -> Result<()> {
        if !peer.has(AUDIO) || bytes.len() != 1 + MIC_SAMPLES * 2 || bytes[0] != AUDIO_IN {
            bail!("Invalid microphone frame");
        }
        let mut input = self.0.capture.lock().unwrap();
        if let Some(capture) = input.as_ref()
            && capture.peer_id == peer.id
        {
            let pcm = bytes[1..]
                .as_chunks::<2>()
                .0
                .iter()
                .map(|b| i16::from_le_bytes(*b) as f32 / 32768.0)
                .collect();
            match capture.tx.try_send(pcm) {
                Ok(()) => {}
                Err(mpsc::error::TrySendError::Closed(_)) => *input = None,
                Err(mpsc::error::TrySendError::Full(_)) => {
                    // Never block socket reads or silently splice an
                    // overloaded microphone stream across a missing frame.
                    *input = None;
                    bail!("Microphone consumer fell behind");
                }
            }
        }
        Ok(())
    }

    pub async fn stop_mic(&self) -> Result<()> {
        let _op = self.0.mic_op.lock().await;
        self.0.capture.lock().unwrap().take();
        if let Ok(peer) = self.peer() {
            peer.flush_batch(None);
            tokio::time::timeout(TIMEOUT, self.action_on(&peer, "mic.stop", Value::Null)).await??;
        }
        Ok(())
    }

    pub fn levels(&self) -> Value {
        self.peer()
            .map(|p| json!(p.device.lock().unwrap().levels))
            .unwrap_or_else(|_| Device::silent())
    }

    pub fn playing(&self) -> bool {
        self.peer()
            .is_ok_and(|p| p.device.lock().unwrap().batch.is_some())
    }

    pub fn play(&self, pcm: &[f32]) -> Result<()> {
        if pcm.is_empty() {
            return Ok(());
        }
        if pcm.len() > (MAX_MESSAGE - 1) / 2 {
            bail!("Playback frame too large");
        }
        let peer = self.peer()?;
        if !peer.has(AUDIO) || !peer.has(RECEIPTS) {
            bail!(INTERRUPTED);
        }
        let mut buf = Vec::with_capacity(1 + 2 * pcm.len());
        buf.push(AUDIO_OUT);
        for sample in pcm {
            let scaled = (sample * 32768.0).round() as i16;
            buf.extend_from_slice(&scaled.to_le_bytes());
        }

        let mut device = peer.device.lock().unwrap();
        if device.batch.is_none() {
            let (completed, drain) = oneshot::channel();
            let batch = Batch {
                id: self.next().to_string(),
                started: watch::channel(false).0,
                completed,
                drain: Some(drain),
            };
            peer.event("playback.begin", "", batch.meta())?;
            device.batch = Some(batch);
        }
        if device.batch.as_ref().is_some_and(|b| b.drain.is_none()) {
            bail!("Playback batch is already sealed");
        }
        if let Err(error) = peer.send(Message::Binary(buf.into())) {
            device.batch = None;
            return Err(error);
        }
        Ok(())
    }

    pub fn playback_start(&self) -> Option<watch::Receiver<bool>> {
        let peer = self.peer().ok()?;
        let device = peer.device.lock().unwrap();
        let mut signal = device.batch.as_ref()?.started.subscribe();
        if *signal.borrow() {
            signal.mark_changed();
        }
        Some(signal)
    }

    fn seal(&self) -> Result<Drain> {
        let peer = self.peer()?;
        let mut device = peer.device.lock().unwrap();
        let batch = device.batch.as_mut().ok_or_else(|| anyhow!(INTERRUPTED))?;
        let result = batch
            .drain
            .take()
            .ok_or_else(|| anyhow!("Playback batch is already sealed"))?;
        if let Err(error) = peer.event("playback.end", "", batch.meta()) {
            device.batch = None;
            return Err(error);
        }
        Ok(Drain {
            peer: peer.clone(),
            id: batch.id.clone(),
            result,
        })
    }

    pub fn seal_playback(&self) -> impl Future<Output = Result<()>> + Send + 'static + use<> {
        let drain = self.seal();
        async move {
            let mut drain = drain?;
            match tokio::time::timeout(Duration::from_secs(30), &mut drain.result).await {
                Ok(Ok(())) => Ok(()),
                _ => Err(anyhow!(INTERRUPTED)),
            }
        }
    }

    pub async fn wait_playback(&self) -> Result<()> {
        self.seal_playback().await
    }

    pub fn flush(&self) {
        if let Ok(peer) = self.peer() {
            peer.flush_batch(None);
        }
    }

    pub fn set_playback_gain(&self, gain: f32) {
        if gain.is_finite()
            && let Ok(peer) = self.peer()
        {
            let _ = peer.event("playback.gain", "", json!({"gain":gain.clamp(0.0,1.0)}));
        }
    }
}
