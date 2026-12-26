//! sherpa-onnx, pinned to Orb's Go runtime. Reuse the same Silero and
//! multi-language Kokoro assets and voice indices on the native host.
use anyhow::{Result, anyhow, ensure};
use sherpa_onnx::{
    GenerationConfig, OfflineTts, OfflineTtsConfig, SileroVadModelConfig, VadModelConfig,
    VoiceActivityDetector,
};
use std::path::{Path, PathBuf};

fn find(dir: &Path, name: &str) -> Option<PathBuf> {
    let mut roots = Vec::new();
    if let Some(env) = std::env::var_os("ORB_MODELS_DIR") {
        roots.push(PathBuf::from(env));
    }
    roots.push(dir.join("models"));
    if let Some(home) = std::env::var_os("HOME") {
        roots.push(PathBuf::from(home).join("Library/Application Support/Arion/models"));
    }
    roots
        .into_iter()
        .map(|p| p.join(name))
        .find(|p| p.is_file())
}

pub(super) fn vad(dir: &Path) -> Option<VoiceActivityDetector> {
    let asset = find(dir, "silero_vad.onnx")?;
    let cfg = VadModelConfig {
        silero_vad: SileroVadModelConfig {
            model: Some(asset.to_str()?.to_string()),
            threshold: 0.5,
            min_silence_duration: 0.03,
            min_speech_duration: 0.03,
            window_size: 512,
            max_speech_duration: 30.0,
        },
        sample_rate: 16000,
        num_threads: 1,
        provider: Some("cpu".into()),
        ..Default::default()
    };
    VoiceActivityDetector::create(&cfg, 30.0)
}

pub(super) async fn synthesize(dir: &Path, id: &str, zh: bool, text: &str) -> Result<Vec<f32>> {
    let model = find(dir, "kokoro-int8-multi-lang-v1_1/model.int8.onnx")
        .ok_or_else(|| anyhow!("Kokoro speech models are not installed"))?;
    let sid = match id {
        "af_maple" => 0,
        "af_sol" => 1,
        "bf_vale" => 2,
        "zf_001" => 3,
        _ => id
            .parse::<i32>()
            .ok()
            .filter(|n| (0..103).contains(n))
            .unwrap_or(if zh { 3 } else { 0 }),
    };
    let text = text.to_string();
    tokio::task::spawn_blocking(move || {
        let dir = model.parent().unwrap();
        let file = |name: &str| -> Result<String> {
            let path = dir.join(name);
            ensure!(path.is_file(), "Incomplete Kokoro speech pack");
            Ok(path.to_string_lossy().into_owned())
        };
        let mut cfg = OfflineTtsConfig::default();
        cfg.model.kokoro.model = Some(file("model.int8.onnx")?);
        cfg.model.kokoro.voices = Some(file("voices.bin")?);
        cfg.model.kokoro.tokens = Some(file("tokens.txt")?);
        cfg.model.kokoro.lexicon =
            Some([file("lexicon-us-en.txt")?, file("lexicon-zh.txt")?].join(","));
        cfg.model.num_threads = 2;
        cfg.model.provider = Some("cpu".into());
        cfg.rule_fsts = Some(
            [
                file("phone-zh.fst")?,
                file("date-zh.fst")?,
                file("number-zh.fst")?,
            ]
            .join(","),
        );
        cfg.max_num_sentences = 1;
        cfg.silence_scale = 1.;
        let engine =
            OfflineTts::create(&cfg).ok_or_else(|| anyhow!("Cannot load Kokoro speech pack"))?;
        let data = engine
            .generate_with_config::<fn(&[f32], f32) -> bool>(
                &text,
                &GenerationConfig {
                    sid,
                    ..Default::default()
                },
                None,
            )
            .ok_or_else(|| anyhow!("Kokoro synthesis failed"))?;
        ensure!(data.sample_rate() > 0, "Missing sample rate");
        Ok(super::audio::resample(
            data.samples(),
            data.sample_rate() as usize,
            24000,
        ))
    })
    .await?
}
