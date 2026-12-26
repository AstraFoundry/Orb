//! Audio boundary shared by cascade and native realtime transports.
//! Wire formats and voices follow infrastructure/speech and speechregistry.
use super::{
    Profile,
    llm::{bearer, client, endpoint, events, fallback, send, value},
    models::Local,
};
use anyhow::{Result, anyhow, bail, ensure};
use base64::{Engine, engine::general_purpose::STANDARD};
use futures_util::StreamExt;
use reqwest::multipart::{Form, Part};
use serde_json::json;
use std::path::Path;

pub(super) fn pcm16(audio: &[f32]) -> Result<Vec<u8>> {
    let mut out = Vec::with_capacity(audio.len() * 2);
    for &x in audio {
        ensure!(x.is_finite(), "Invalid audio");
        out.extend_from_slice(&((x.clamp(-1., 1.) * 32768.).round() as i16).to_le_bytes());
    }
    Ok(out)
}
pub(super) fn decode_pcm(buf: &[u8]) -> Result<Vec<f32>> {
    let (samples, rest) = buf.as_chunks::<2>();
    ensure!(rest.is_empty(), "Incomplete PCM audio");
    Ok(samples
        .iter()
        .map(|&b| i16::from_le_bytes(b) as f32 / 32768.)
        .collect())
}

pub(super) fn resample(samples: &[f32], from: usize, to: usize) -> Vec<f32> {
    if samples.is_empty() || from == 0 || to == 0 {
        return vec![];
    }
    if from == to {
        return samples.to_vec();
    }
    (0..(samples.len() * to + from / 2) / from)
        .map(|n| {
            let index = n * from / to;
            let frac = (n * from % to) as f32 / to as f32;
            let a = samples[index];
            let b = samples.get(index + 1).copied().unwrap_or(a);
            a + (b - a) * frac
        })
        .collect()
}
fn wav(pcm: &[f32]) -> Result<Vec<u8>> {
    let raw = pcm16(pcm)?;
    let len = u32::try_from(raw.len())?;
    let mut buf = b"RIFF".to_vec();
    buf.extend((len + 36).to_le_bytes());
    buf.extend(b"WAVEfmt ");
    buf.extend(16u32.to_le_bytes());
    buf.extend(1u16.to_le_bytes());
    buf.extend(1u16.to_le_bytes());
    buf.extend(16000u32.to_le_bytes());
    buf.extend(32000u32.to_le_bytes());
    buf.extend(2u16.to_le_bytes());
    buf.extend(16u16.to_le_bytes());
    buf.extend(b"data");
    buf.extend(len.to_le_bytes());
    buf.extend(raw);
    Ok(buf)
}
fn wave_data(buf: &[u8]) -> Result<Vec<f32>> {
    ensure!(
        buf.starts_with(b"RIFF") && buf.get(8..12) == Some(b"WAVE"),
        "Invalid WAV audio"
    );
    let mut i = 12;
    let mut rate = 0;
    while i + 8 <= buf.len() {
        let tag = &buf[i..i + 4];
        let n = u32::from_le_bytes(buf[i + 4..i + 8].try_into()?) as usize;
        i += 8;
        let chunk = buf
            .get(i..i + n)
            .ok_or_else(|| anyhow!("Incomplete WAV audio"))?;
        match tag {
            b"fmt " => {
                ensure!(
                    chunk.len() >= 16 && chunk[0..4] == [1, 0, 1, 0] && chunk[14..16] == [16, 0],
                    "Unsupported WAV format"
                );
                rate = u32::from_le_bytes(chunk[4..8].try_into()?) as usize;
                ensure!((8000..=96000).contains(&rate), "Invalid WAV rate");
            }
            b"data" if rate > 0 => return Ok(resample(&decode_pcm(chunk)?, rate, 24000)),
            _ => (),
        }
        i += n + n % 2;
    }
    bail!("Missing WAV samples")
}
const DASH: &str = "/api/v1/services/aigc/multimodal-generation/generation";

fn deepseek(base: &str, tool: &str) -> Result<reqwest::Url> {
    endpoint(
        base.trim_end_matches('/').trim_end_matches("/v1"),
        "https://api.deepseek.com",
        &format!("/v1/tools/{tool}"),
    )
}
pub(super) async fn transcribe(
    local: &Local,
    dir: &Path,
    p: &Profile,
    pcm: &[f32],
    prompt: &str,
) -> Result<String> {
    ensure!(
        !pcm.is_empty() && pcm.len() <= 16000 * 60,
        "Invalid audio duration"
    );
    let key = &p.key;
    let model = &p.model;
    let url = &p.base_url;
    let req = match p.provider.as_str() {
        "qwen" | "local" | "speech.cpp" | "qwen-local" => {
            return local.transcribe(dir, model, pcm, prompt).await;
        }
        "dashscope" => {
            let url = endpoint(
                url.trim_end_matches('/')
                    .trim_end_matches("/compatible-mode/v1"),
                "https://dashscope.aliyuncs.com",
                DASH,
            )?;
            let mut messages = vec![];
            if !prompt.is_empty() {
                messages.push(json!({"role":"system","content":[{"text":prompt}]}))
            }
            messages.push(json!({"role":"user","content":[{"audio":format!("data:audio/wav;base64,{}",STANDARD.encode(wav(pcm)?))}]}));
            client()?.post(url).json(&json!({"model":fallback(model,"qwen3-asr-flash").trim_end_matches("-realtime"),"input":{"messages":messages}}))
        }
        "deepseek" | "openai" | "openai-compatible" => {
            let file = Part::bytes(wav(pcm)?)
                .file_name("turn.wav")
                .mime_str("audio/wav")?;
            let mut form = Form::new().part("file", file);
            let url = if p.provider == "deepseek" {
                deepseek(url, "asr")?
            } else {
                form = form.text("model", fallback(model, "gpt-transcribe").to_string());
                if !prompt.is_empty() {
                    form = form.text("prompt", prompt.to_string());
                }
                endpoint(url, "https://api.openai.com/v1", "/audio/transcriptions")?
            };
            client()?.post(url).multipart(form)
        }
        _ => bail!("Unknown transcription provider"),
    };
    let mut text = String::new();
    events(send(bearer(req, key)).await?, |v| {
        if let Some(s) = v["text"].as_str() {
            text.push_str(s)
        } else if let Some(list) = v["output"]["choices"][0]["message"]["content"].as_array() {
            for line in list {
                text.push_str(value(line, "text"))
            }
        } else if v["type"] != "stream.done" {
            bail!("Unexpected transcription response")
        }
        Ok(())
    })
    .await?;
    Ok(text.trim().to_string())
}

// IDs, display labels and preview languages are shared with the voice
// picker. Resolve external IDs exclusively against the selected provider.
type Preset = (&'static str, &'static str, &'static str);
fn catalog(source: &str) -> &'static [Preset] {
    match source
        .trim_start_matches("orb:")
        .trim_start_matches("local:")
    {
        "deepseek" => &[("stella", "Stella", "zh-Hans"), ("tide", "Tide", "en")],
        "openai" | "openai-compatible" => &[
            ("alloy", "Alloy", "en"),
            ("coral", "Coral", "en"),
            ("nova", "Nova", "en"),
            ("sage", "Sage", "en"),
            ("shimmer", "Shimmer", "en"),
        ],
        "dashscope" => &[
            ("Cherry", "Cherry", "zh-Hans"),
            ("Serena", "Serena", "zh-Hans"),
            ("Ethan", "Ethan", "en"),
            ("Chelsie", "Chelsie", "en"),
            ("Vivian", "Vivian", "zh-Hans"),
            ("Ryan", "Ryan", "en"),
        ],
        "macos-say" => &[
            ("system-zh", "Tingting (macOS)", "zh-Hans"),
            ("system-en", "Samantha (macOS)", "en"),
        ],
        "kokoro" | "kokoro-int8-multi-lang-v1_1" => &[
            ("zf_001", "小北", "zh-Hans"),
            ("af_maple", "af_maple", "en"),
            ("af_sol", "af_sol", "en"),
            ("bf_vale", "bf_vale", "en"),
        ],
        "local" | "qwen" | "speech.cpp" | "qwen-local" | "qwen3-tts-1.7b" | "qwen3-tts-0.6b"
        | "" => &[
            ("vivian", "Vivian", "zh-Hans"),
            ("serena", "Serena", "zh-Hans"),
            ("ryan", "Ryan", "en"),
            ("aiden", "Aiden", "en"),
            ("uncle_fu", "Uncle Fu", "zh-Hans"),
            ("dylan", "Dylan", "zh-Hans"),
            ("eric", "Eric", "zh-Hans"),
        ],
        _ => &[],
    }
}
pub fn voices(source: &str) -> serde_json::Value {
    serde_json::Value::Array(
        catalog(source)
            .iter()
            .map(|(id, name, language)| json!({"ID":id,"Name":name,"Language":language}))
            .collect(),
    )
}
pub(super) fn preview_language(source: &str, voice: &str) -> Option<&'static str> {
    catalog(source).iter().find(|v| v.0 == voice).map(|v| v.2)
}
fn canonical(provider: &str, name: &str, default: &'static str) -> &'static str {
    catalog(provider)
        .iter()
        .find(|v| v.0.eq_ignore_ascii_case(name.trim()))
        .map_or(default, |v| v.0)
}

pub(super) struct Speech<'a> {
    pub local: &'a Local,
    pub dir: &'a Path,
    pub profile: &'a Profile,
    pub voice: &'a str,
    pub language: &'a str,
}

impl Speech<'_> {
    pub async fn synthesize(
        &self,
        text: &str,
        mut output: impl FnMut(&[f32]) -> Result<()>,
    ) -> Result<()> {
        ensure!(
            !text.trim().is_empty() && !text.contains('\0'),
            "Missing speech text"
        );
        let p = self.profile;
        let id = self.voice;
        let zh = self.language == "zh-Hans"
            || text.chars().any(|c| matches!(c, '\u{3400}'..='\u{9fff}'));
        let lang = if zh { "Chinese" } else { "English" };
        let preset = |zh_id: &'static str, en_id: &'static str| if zh { zh_id } else { en_id };
        let provider = match p.provider.as_str() {
            "local" => match p.model.trim_start_matches("local:") {
                "macos-say" => "macos-say",
                "kokoro" | "kokoro-int8-multi-lang-v1_1" => "kokoro",
                _ => "qwen-local",
            },
            s => s,
        };
        let model = &p.model;
        let url = &p.base_url;
        let key = &p.key;
        let req = match provider {
            "local" | "speech.cpp" | "qwen" | "qwen-local" => {
                let voice = canonical(provider, id, preset("vivian", "ryan"));
                return self
                    .local
                    .synthesize(
                        self.dir,
                        model,
                        text,
                        voice,
                        preset("zh", "en"),
                        &mut output,
                    )
                    .await;
            }
            "macos-say" | "kokoro" => {
                #[cfg(target_os = "macos")]
                {
                    let data = if provider == "kokoro" {
                        super::sherpa::synthesize(self.dir, id, zh, text).await?
                    } else {
                        let temp = tempfile::tempdir()?;
                        let path = temp.path().join("speech.wav");
                        let name = match id {
                            "system-zh" => "Tingting",
                            "system-en" => "Samantha",
                            _ => preset("Tingting", "Samantha"),
                        };
                        let status = tokio::process::Command::new("/usr/bin/say")
                            .args([
                                "-v",
                                name,
                                "--file-format=WAVE",
                                "--data-format=LEI16@24000",
                                "-o",
                            ])
                            .arg(&path)
                            .args(["--", text])
                            .stderr(std::process::Stdio::null())
                            .kill_on_drop(true)
                            .status()
                            .await?;
                        ensure!(status.success(), "System speech failed");
                        wave_data(&tokio::fs::read(path).await?)?
                    };
                    ensure!(!data.is_empty(), "Empty speech output");
                    for chunk in data.chunks(2400) {
                        output(chunk)?
                    }
                    return Ok(());
                }
                #[cfg(not(target_os = "macos"))]
                bail!("This speech source requires macOS");
            }
            "dashscope" => {
                let voice = canonical(provider, id, preset("Cherry", "Ethan"));
                let url = endpoint(
                    url.trim_end_matches('/')
                        .trim_end_matches("/compatible-mode/v1"),
                    "https://dashscope.aliyuncs.com",
                    DASH,
                )?;
                let body = json!({"model":fallback(model,"qwen3-tts-flash").trim_end_matches("-realtime"),
                    "input":{"text":text,"voice":voice,"language_type":lang}});
                let req = client()?
                    .post(url)
                    .header("X-DashScope-SSE", "enable")
                    .json(&body);
                let mut count = 0;
                events(send(bearer(req, key)).await?, |v| {
                    ensure!(
                        v["code"].is_null() && v["error"].is_null(),
                        "Speech provider rejected request"
                    );
                    if let Some(data) = v["output"]["audio"]["data"].as_str()
                        && !data.is_empty()
                    {
                        let raw = STANDARD.decode(data)?;
                        let pcm = if raw.starts_with(b"RIFF") {
                            wave_data(&raw)?
                        } else {
                            decode_pcm(&raw)?
                        };
                        count += pcm.len();
                        output(&pcm)?;
                    }
                    Ok(())
                })
                .await?;
                ensure!(count > 0, "Empty speech output");
                return Ok(());
            }
            "deepseek" => {
                let voice = canonical(provider, id, "stella");
                client()?.post(deepseek(url, "tts")?).json(
                    &json!({"text":text,"voice_id":voice,"format":"pcm","filter_markdown":true}),
                )
            }
            "openai" | "openai-compatible" => {
                let url = endpoint(url, "https://api.openai.com/v1", "/audio/speech")?;
                let voice = canonical(provider, id, "alloy");
                client()?.post(url).json(&json!({"model":fallback(model,"gpt-4o-mini-tts"),"input":text,"voice":voice,"response_format":"pcm"}))
            }
            _ => bail!("Unknown speech provider"),
        };
        let resp = send(bearer(req, key)).await?;
        if let Some(mime) = resp
            .headers()
            .get("content-type")
            .and_then(|m| m.to_str().ok())
        {
            ensure!(
                !mime.contains("json") && !mime.starts_with("text/"),
                "Expected PCM speech"
            );
        }
        let mut stream = resp.bytes_stream();
        let mut raw = vec![];
        let mut count = 0;
        while let Some(next) = stream.next().await {
            let next = next.map_err(|_| anyhow!("Speech stream broke"))?;
            raw.extend_from_slice(&next);
            count += next.len();
            ensure!(count <= 24000 * 2 * 180, "Speech was too long");
            let end = raw.len() & !1;
            if end > 0 {
                for audio in raw[..end].chunks(4800) {
                    output(&decode_pcm(audio)?)?;
                }
                raw.drain(..end);
            }
        }
        ensure!(count > 0 && raw.is_empty(), "Speech output is incomplete");
        Ok(())
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn wire_audio_roundtrip() {
        let raw = pcm16(&[-1., 0., 0.5, 1.]).unwrap();
        assert_eq!(raw, [0, 128, 0, 0, 0, 64, 255, 127]);
        assert_eq!(&decode_pcm(&raw).unwrap()[..3], &[-1., 0., 0.5]);
        assert!(decode_pcm(&raw[..7]).is_err());
        assert!(pcm16(&[f32::NAN]).is_err());
        let data = wav(&[0.125; 320]).unwrap();
        assert_eq!(wave_data(&data).unwrap(), vec![0.125; 480]);
        assert!(wave_data(&data[..682]).is_err());
    }
}
