//! The same pinned speech.cpp 0.8.11 GGUF catalog as infrastructure/speechmodel.
//! No client-provided model string becomes a file name or a command.
use anyhow::{Result, anyhow, bail, ensure};
use base64::{Engine, engine::general_purpose::STANDARD};
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::{
    path::{Path, PathBuf},
    process::Stdio,
    time::Duration,
};
use tokio::{
    io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader},
    process::{Child, ChildStdin, ChildStdout, Command},
    sync::Mutex,
    time::timeout,
};

use super::{
    audio::{decode_pcm, pcm16, resample},
    llm::value,
};

#[derive(Clone, Copy)]
struct Artifact {
    id: &'static str,
    file: &'static str,
    url: &'static str,
    digest: &'static str,
    size: u64,
}

const FILES: [Artifact; 4] = [
    Artifact {
        id: "qwen3-asr-1.7b-gguf-q8",
        file: "Qwen3-ASR-1.7B-Q8_0.gguf",
        url: "https://huggingface.co/sakasegawa/Qwen3-ASR-1.7B-GGUF/resolve/81e2423d24073cdeeccb5951df16accc89e075a2/Qwen3-ASR-1.7B-Q8_0.gguf",
        digest: "5f219b78a1d9c3b9e97da27708b36f8a0bc1bfc1650b541c0a6dbaf87c9a62d0",
        size: 2176109216,
    },
    Artifact {
        id: "qwen3-asr-0.6b-gguf-q8",
        file: "Qwen3-ASR-0.6B-Q8_0.gguf",
        url: "https://huggingface.co/sakasegawa/Qwen3-ASR-0.6B-GGUF/resolve/ee78f8709547f39bea3b924a16c72403826cac92/Qwen3-ASR-0.6B-Q8_0.gguf",
        digest: "416e10c15b4a3d9002bd337d18fc450233fdf68502b6e10d1379d2789838afd0",
        size: 841502336,
    },
    Artifact {
        id: "qwen3-tts-0.6b-gguf-q8",
        file: "Qwen3-TTS-12Hz-0.6B-CustomVoice-Q8_0.gguf",
        url: "https://huggingface.co/sakasegawa/Qwen3-TTS-12Hz-0.6B-CustomVoice-GGUF/resolve/fd9df9364613a92a86b4137074bc281204823033/Qwen3-TTS-12Hz-0.6B-CustomVoice-Q8_0.gguf",
        digest: "f606ea3981aa42762b16db9a94826d2d560eb60f0b102001618f40d5a2f78cc6",
        size: 1213534464,
    },
    Artifact {
        id: "qwen3-tts-1.7b-gguf-q8",
        file: "Qwen3-TTS-12Hz-1.7B-CustomVoice-Q8_0.gguf",
        url: "https://huggingface.co/sakasegawa/Qwen3-TTS-12Hz-1.7B-CustomVoice-GGUF/resolve/a72e6c6575d67652488cdffc1c863215a9899978/Qwen3-TTS-12Hz-1.7B-CustomVoice-Q8_0.gguf",
        digest: "1bc0ef69547c003507b6536639a6080c8856382f4d0963b15d4475528330592d",
        size: 2287780352,
    },
];

fn artifact(model: &str) -> Option<Artifact> {
    let name = model
        .trim_start_matches("local:")
        .trim_end_matches("-gguf-q8");
    FILES
        .iter()
        .find(|a| a.id.trim_end_matches("-gguf-q8") == name)
        .copied()
}

pub fn model_path(dir: &Path, model: &str) -> Option<PathBuf> {
    artifact(model).map(|a| dir.join("models").join(a.id).join(a.file))
}

fn candidates(dir: &Path, a: Artifact) -> Vec<PathBuf> {
    let own = dir.join("models").join(a.id).join(a.file);
    let mut paths = vec![own];
    if let Some(home) = std::env::var_os("HOME") {
        paths.push(
            Path::new(&home)
                .join("Library/Application Support/Arion/models")
                .join(a.id)
                .join(a.file),
        );
        paths.push(
            Path::new(&home)
                .join("Library/Caches/speech.cpp/models")
                .join(a.file),
        );
    }
    paths
}
/// The settings view can verify expected length without hashing gigabytes.
/// The worker independently checks the pinned digest before loading.
pub fn installed_model(dir: &Path, model: &str) -> Option<PathBuf> {
    if model.trim_start_matches("local:") == "kokoro" {
        let mut roots = Vec::new();
        if let Some(path) = std::env::var_os("ORB_MODELS_DIR") {
            roots.push(PathBuf::from(path));
        }
        roots.push(dir.join("models"));
        if let Some(home) = std::env::var_os("HOME") {
            roots.push(PathBuf::from(home).join("Library/Application Support/Arion/models"));
        }
        return roots
            .into_iter()
            .map(|root| root.join("kokoro-int8-multi-lang-v1_1"))
            .find(|dir| {
                [
                    "model.int8.onnx",
                    "voices.bin",
                    "tokens.txt",
                    "lexicon-us-en.txt",
                    "lexicon-zh.txt",
                    "phone-zh.fst",
                    "date-zh.fst",
                    "number-zh.fst",
                ]
                .iter()
                .all(|n| dir.join(n).is_file())
            })
            .map(|dir| dir.join("model.int8.onnx"));
    }
    let a = artifact(model)?;
    candidates(dir, a)
        .into_iter()
        .find(|p| p.metadata().is_ok_and(|m| m.is_file() && m.len() == a.size))
}

async fn verify(path: &Path, a: Artifact) -> Result<()> {
    let mut file = tokio::fs::File::open(path).await?;
    ensure!(
        file.metadata().await?.len() == a.size,
        "Speech model file is incomplete"
    );
    let mut buf = vec![0; 1 << 20];
    let mut hash = Sha256::new();
    loop {
        let n = file.read(&mut buf).await?;
        if n == 0 {
            break;
        }
        hash.update(&buf[..n]);
    }
    ensure!(
        format!("{:x}", hash.finalize()) == a.digest,
        "The speech model could not be verified"
    );
    Ok(())
}

// Same public Silero asset as infrastructure/speechmodel/vad.go. Only
// provision it as part of an explicit local ASR installation on macOS.
#[cfg(target_os = "macos")]
async fn install_vad(dir: &Path) -> Result<()> {
    if super::sherpa::vad(dir).is_some() {
        return Ok(());
    }
    let root = dir.join("models");
    tokio::fs::create_dir_all(&root).await?;
    let staged = tempfile::tempdir_in(&root)?;
    let dir = staged.path().join("models");
    tokio::fs::create_dir(&dir).await?;
    let file = dir.join("silero_vad.onnx");
    let mut output = tokio::fs::File::create(&file).await?;
    let http = reqwest::Client::builder()
        .https_only(true)
        .timeout(Duration::from_secs(60))
        .build()?;
    let mut response =
        super::llm::send(http.get(
            "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx",
        ))
        .await?;
    let mut n = 0;
    while let Some(chunk) = response.chunk().await? {
        n += chunk.len();
        ensure!(n <= 16 * 1024 * 1024, "Invalid Silero model size");
        output.write_all(&chunk).await?;
    }
    output.sync_all().await?;
    drop(output);
    ensure!(
        n > 0 && super::sherpa::vad(staged.path()).is_some(),
        "Invalid Silero model"
    );
    tokio::fs::rename(file, root.join("silero_vad.onnx")).await?;
    Ok(())
}

pub async fn install_model(dir: &Path, model: &str) -> Result<()> {
    let a = artifact(model).ok_or_else(|| anyhow!("Unsupported speech model"))?;
    #[cfg(target_os = "macos")]
    if a.id.starts_with("qwen3-asr") {
        install_vad(dir).await?;
    }
    let path = model_path(dir, model).unwrap();
    if verify(&path, a).await.is_ok() {
        return Ok(());
    }
    let dest = path.parent().unwrap();
    tokio::fs::create_dir_all(dest).await?;
    let staged = tempfile::NamedTempFile::new_in(dest)?;
    let mut file = tokio::io::BufWriter::with_capacity(
        1024 * 1024,
        tokio::fs::File::from_std(staged.reopen()?),
    );
    let http = reqwest::Client::builder()
        .https_only(true)
        .connect_timeout(Duration::from_secs(20))
        .read_timeout(Duration::from_secs(60))
        .redirect(reqwest::redirect::Policy::limited(6))
        .build()?;
    let mut response = super::llm::send(http.get(a.url)).await?;
    ensure!(
        response.content_length().is_none_or(|n| n == a.size),
        "Unexpected speech model size"
    );
    let mut size = 0_u64;
    let mut hash = Sha256::new();
    while let Some(chunk) = response
        .chunk()
        .await
        .map_err(|_| anyhow!("Speech model download interrupted"))?
    {
        size += chunk.len() as u64;
        ensure!(size <= a.size, "Speech model download too large");
        hash.update(&chunk);
        file.write_all(&chunk).await?;
    }
    ensure!(
        size == a.size && format!("{:x}", hash.finalize()) == a.digest,
        "Unverified speech model"
    );
    file.flush().await?;
    file.get_ref().sync_all().await?;
    drop(file);
    staged.persist(path)?;
    Ok(())
}

fn worker_path() -> Result<PathBuf> {
    let mut paths = Vec::new();
    if let Ok(exe) = std::env::current_exe()
        && let Some(dir) = exe.parent()
    {
        paths.push(dir.join("asr/speech"));
        paths.push(dir.join("../Resources/asr/speech"));
    }
    paths.push("/Applications/Orb.app/Contents/Resources/asr/speech".into());
    paths.push(
        Path::new(env!("CARGO_MANIFEST_DIR")).join("../desktop/resources/darwin-arm64/asr/speech"),
    );
    paths.push("/Applications/Arion.app/Contents/Resources/asr/speech".into());
    paths
        .into_iter()
        .find(|p| p.is_file())
        .ok_or_else(|| anyhow!("Speech worker is not installed"))
}

struct Worker {
    _child: Child,
    input: ChildStdin,
    events: BufReader<ChildStdout>,
    model: PathBuf,
    rate: usize,
}

impl Worker {
    async fn start(model: PathBuf) -> Result<Self> {
        let threads = std::thread::available_parallelism().map_or(2, |n| n.get().clamp(2, 8));
        let mut child = Command::new(worker_path()?)
            .arg("worker")
            .arg(&model)
            .arg("--threads")
            .arg(threads.to_string())
            .arg("--no-warmup")
            .env("SPEECH_NO_UPDATE_CHECK", "1")
            .kill_on_drop(true)
            .stderr(Stdio::null())
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()?;
        let mut worker = Worker {
            input: child.stdin.take().unwrap(),
            events: BufReader::new(child.stdout.take().unwrap()),
            _child: child,
            model,
            rate: 24000,
        };
        let msg = worker.next().await?;
        ensure!(
            msg["type"] == "ready" && msg["protocol"] == 3,
            "Unsupported speech.cpp worker protocol"
        );
        if let Some(n) = msg["model"]["sample_rate"].as_u64() {
            ensure!((8000..=192000).contains(&n), "Invalid worker sample rate");
            worker.rate = n as usize;
        }
        Ok(worker)
    }

    async fn next(&mut self) -> Result<Value> {
        let mut line = Vec::new();
        let n = timeout(
            Duration::from_secs(90),
            (&mut self.events)
                .take(8 << 20)
                .read_until(b'\n', &mut line),
        )
        .await??;
        ensure!(
            n > 0 && line.ends_with(b"\n"),
            "Speech worker closed without a full event"
        );
        Ok(serde_json::from_slice(&line)?)
    }

    async fn write(&mut self, v: Value) -> Result<()> {
        let mut bytes = serde_json::to_vec(&v)?;
        bytes.push(b'\n');
        self.input.write_all(&bytes).await?;
        self.input.flush().await?;
        Ok(())
    }
}

/// A worker checked out of its slot is killed on cancellation. A later
/// utterance cannot receive an earlier request's transcript or audio.
#[derive(Default)]
pub(super) struct Local {
    asr: Mutex<Option<Worker>>,
    tts: Mutex<Option<Worker>>,
}

impl Local {
    pub async fn close(&self) {
        self.asr.lock().await.take();
        self.tts.lock().await.take();
    }
    async fn checkout(
        slot: &mut Option<Worker>,
        dir: &Path,
        name: &str,
        kind: &str,
    ) -> Result<Worker> {
        let a = artifact(name)
            .filter(|a| a.id.starts_with(kind))
            .ok_or_else(|| anyhow!("Unknown local model"))?;
        if let Some(worker) = slot.take()
            && worker.model.file_name().is_some_and(|n| n == a.file)
        {
            return Ok(worker);
        }
        let paths = candidates(dir, a);
        for path in paths {
            if path.is_file() && verify(&path, a).await.is_ok() {
                return Worker::start(path).await;
            }
        }
        bail!("Download the selected speech model in Models")
    }

    pub async fn prepare_asr(&self, dir: &Path, name: &str) -> Result<()> {
        let mut slot = self.asr.lock().await;
        let worker = Self::checkout(&mut slot, dir, name, "qwen3-asr").await?;
        *slot = Some(worker);
        Ok(())
    }

    pub async fn transcribe(
        &self,
        dir: &Path,
        model: &str,
        pcm: &[f32],
        prompt: &str,
    ) -> Result<String> {
        let mut slot = self.asr.lock().await;
        let mut w = Self::checkout(&mut slot, dir, model, "qwen3-asr").await?;
        let id = uuid::Uuid::new_v4().simple().to_string();
        w.write(json!({"type":"chunk","id":id,"seq":0,"pcm":STANDARD.encode(pcm16(pcm)?)}))
            .await?;
        w.write(json!({"type":"transcribe","id":id,"sample_rate":16000,"prompt":prompt}))
            .await?;
        loop {
            let msg = w.next().await?;
            if msg["id"] != id {
                continue;
            }
            match value(&msg, "type") {
                "end" if msg["stop"] == "complete" => {
                    *slot = Some(w);
                    let text = value(&msg, "text").trim();
                    let found = match text.split_once("<asr_text>") {
                        Some(("", body)) => body,
                        Some((header, body)) if header.starts_with("language ") => {
                            ensure!(
                                !header[9..].trim().is_empty(),
                                "Invalid transcript metadata"
                            );
                            body
                        }
                        _ => text,
                    };
                    return Ok(found.trim().to_string());
                }
                "error" | "end" | "cancelled" => bail!("Speech recognition failed"),
                _ => (),
            }
        }
    }
    pub async fn synthesize(
        &self,
        dir: &Path,
        model: &str,
        text: &str,
        voice: &str,
        lang: &str,
        mut output: impl FnMut(&[f32]) -> Result<()>,
    ) -> Result<()> {
        let mut slot = self.tts.lock().await;
        let mut w = Self::checkout(&mut slot, dir, model, "qwen3-tts").await?;
        let id = uuid::Uuid::new_v4().simple().to_string();
        w.write(json!({"type":"synthesize","id":id,"text":text,"voice":voice,"language":lang}))
            .await?;
        let mut chunks = 0;
        loop {
            let event = w.next().await?;
            if event["id"] != id {
                continue;
            }
            match value(&event, "type") {
                "chunk" => {
                    let raw = STANDARD.decode(value(&event, "pcm"))?;
                    if !raw.is_empty() {
                        output(&resample(&decode_pcm(&raw)?, w.rate, 24000))?;
                        chunks += 1;
                    }
                }
                "end" => {
                    ensure!(
                        chunks > 0 && matches!(value(&event, "stop"), "" | "complete"),
                        "Speech output is incomplete"
                    );
                    *slot = Some(w);
                    return Ok(());
                }
                "error" | "cancelled" => bail!("Speech synthesis failed"),
                _ => (),
            }
        }
    }
}
