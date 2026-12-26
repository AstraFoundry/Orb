//! Keep the Go catalogs readable across a daemon rollback. Only non-secret
//! profile metadata reaches disk. Each secret is looked up for one use.
use super::*;
use std::{fs, io::Write, os::unix::fs::PermissionsExt};
use voice::Profile;
const LOCAL: &[(&str, &str)] = &[
    ("asr", "qwen3-asr-1.7b"),
    ("asr", "qwen3-asr-0.6b"),
    ("tts", "qwen3-tts-0.6b"),
    ("tts", "qwen3-tts-1.7b"),
    ("tts", "kokoro"),
    ("tts", "macos-say"),
    ("realtime", "cascade"),
];
pub(super) fn read_json(path: &Path, default: Value) -> Result<Value> {
    match fs::read(path) {
        Ok(data) if data.iter().all(u8::is_ascii_whitespace) => Ok(default),
        Ok(data) => Ok(serde_json::from_slice(&data)?),
        Err(err) if err.kind() == std::io::ErrorKind::NotFound => Ok(default),
        Err(err) => Err(err.into()),
    }
}
pub(super) fn write_json(path: &Path, value: &Value) -> Result<()> {
    let mut tmp =
        tempfile::NamedTempFile::new_in(path.parent().context("missing catalog directory")?)?;
    tmp.as_file()
        .set_permissions(fs::Permissions::from_mode(0o600))?;
    serde_json::to_writer_pretty(&mut tmp, value)?;
    tmp.write_all(b"\n")?;
    tmp.as_file().sync_all()?;
    tmp.persist(path)?;
    Ok(())
}
#[cfg(target_os = "macos")]
pub(super) fn secret(account: &str, write: Option<&str>) -> Result<String> {
    use security_framework::passwords::{get_generic_password, set_generic_password};
    let service = "si.astrafoundry.orb";
    if let Some(value) = write {
        set_generic_password(service, account, value.as_bytes())
            .context("Keychain write failed")?;
        return Ok(String::new());
    }
    Ok(String::from_utf8(
        get_generic_password(service, account).context("missing Keychain item")?,
    )?)
}
#[cfg(not(target_os = "macos"))]
pub(super) fn secret(_: &str, _: Option<&str>) -> Result<String> {
    bail!("Apple Keychain is unavailable")
}

fn brain_info(provider: &str) -> Result<(&'static str, &'static str, &'static str)> {
    Ok(match provider {
        "deepseek" => (
            "openai-compatible",
            "https://api.deepseek.com",
            "deepseek-flash",
        ),
        "openai" => (
            "openai-compatible",
            "https://api.openai.com/v1",
            "gpt-6.2-sol",
        ),
        "chatgpt" => (
            "codex",
            "https://chatgpt.com/backend-api/codex",
            "gpt-6.2-sol",
        ),
        "anthropic" => (
            "anthropic",
            "https://api.anthropic.com/v1",
            "claude-sonnet-5-5",
        ),
        "google" => (
            "gemini",
            "https://generativelanguage.googleapis.com/v1beta",
            "gemini-3.8-flash",
        ),
        "dashscope" => (
            "openai-compatible",
            "https://dashscope.aliyuncs.com/compatible-mode/v1",
            "qwen-plus",
        ),
        "openrouter" => (
            "openai-compatible",
            "https://openrouter.ai/api/v1",
            "openai/gpt-6.2-sol",
        ),
        "openai-compatible" => ("openai-compatible", "", "gpt-6.2-sol"),
        "anthropic-compatible" => ("anthropic", "", "claude-sonnet-5-5"),
        "local" => ("openai-compatible", "", "local"),
        _ => bail!("unknown brain provider"),
    })
}
fn recover_provider(p: &Value) -> &str {
    if let Some(name) = s(p, "KeyRef").strip_prefix("brain/") {
        if name == "deepseek-shared" {
            return "deepseek";
        }
        if brain_info(name).is_ok() {
            return name;
        }
    }
    match s(p, "Kind") {
        "codex" => "chatgpt",
        "gemini" => "google",
        "anthropic" if s(p, "BaseURL").is_empty() => "anthropic",
        "anthropic" => "anthropic-compatible",
        _ => match reqwest::Url::parse(s(p, "BaseURL"))
            .ok()
            .and_then(|v| v.host_str().map(str::to_owned))
            .as_deref()
        {
            Some("api.openai.com") => "openai",
            Some("api.deepseek.com") => "deepseek",
            Some("openrouter.ai") => "openrouter",
            Some("127.0.0.1" | "localhost" | "[::1]") | None => "local",
            _ => "openai-compatible",
        },
    }
}
fn base(raw: &str, ws: bool) -> Result<String> {
    let address = reqwest::Url::parse(raw.trim()).context("invalid endpoint")?;
    let local = matches!(
        address.host_str(),
        Some("localhost" | "127.0.0.1" | "[::1]")
    );
    ensure!(
        address.has_host()
            && address.username().is_empty()
            && address.password().is_none()
            && address.query().is_none()
            && address.fragment().is_none()
            && (address.scheme() == "https"
                || (ws && address.scheme() == "wss")
                || (local && address.scheme() == "http")),
        "endpoint requires HTTPS or loopback and no credentials"
    );
    Ok(address.as_str().trim_end_matches('/').to_owned())
}
fn speech_model(kind: &str, p: &str) -> Result<&'static str> {
    Ok(match (kind, p) {
        ("asr", "deepseek") => "deepseek-asr",
        ("tts", "deepseek") => "deepseek-tts",
        ("asr", "openai" | "openai-compatible") => "gpt-transcribe",
        ("tts", "openai" | "openai-compatible") => "gpt-4o-mini-tts",
        ("asr", "dashscope") => "qwen3-asr-flash",
        ("tts", "dashscope") => "qwen3-tts-flash",
        ("realtime", "openai") => "gpt-realtime-2.1",
        ("realtime", "dashscope") => "qwen-omni-turbo-realtime",
        ("realtime", "gemini") => "gemini-4-live",
        _ => bail!("unknown speech source"),
    })
}
fn source(kind: &str) -> Result<(&'static str, &'static str, &'static str)> {
    Ok(match kind {
        "asr" => ("ASRSource", "ASRModel", "ASRSources"),
        "tts" => ("TTSSource", "TTSModel", "TTSSources"),
        "realtime" => ("Realtime", "RealtimeModel", "RealtimeSources"),
        _ => bail!("unknown model kind"),
    })
}
fn selected(st: &Value, kind: &str) -> Result<String> {
    let configured = s(st, source(kind)?.0);
    Ok(match (kind, configured) {
        ("asr", "") => "local:qwen3-asr-1.7b".into(),
        ("tts", "") => "local:qwen3-tts-0.6b".into(),
        ("realtime", "" | "cascade") => "local:cascade".into(),
        ("realtime", p) => format!("orb:{p}"),
        (_, p) => p.into(),
    })
}
async fn validate_profile(provider: &str, endpoint: &str, key: &str) -> Result<Vec<String>> {
    let client = reqwest::Client::builder()
        .timeout(Duration::from_secs(15))
        .redirect(reqwest::redirect::Policy::none())
        .build()?;
    let endpoint = base(endpoint, false)?;
    let request = client.get(format!("{endpoint}/models"));
    let request = match provider {
        "anthropic" | "anthropic-compatible" => request
            .header("x-api-key", key)
            .header("anthropic-version", "2023-06-01"),
        "google" | "gemini" => request.header("x-goog-api-key", key),
        _ if key.is_empty() => request,
        _ => request.bearer_auth(key),
    };
    let response = request
        .send()
        .await
        .map_err(|_| anyhow::anyhow!("cannot reach provider"))?;
    ensure!(
        response.status().is_success(),
        "provider rejected model discovery"
    );
    let body: Value = response.json().await.context("invalid model catalog")?;
    let rows = body
        .get("data")
        .or_else(|| body.get("models"))
        .and_then(Value::as_array)
        .context("missing model catalog")?;
    Ok(rows
        .iter()
        .filter_map(|p| p["id"].as_str().or_else(|| p["name"].as_str()))
        .map(|n| n.trim_start_matches("models/").to_string())
        .collect())
}
impl Runtime {
    fn brains(&self) -> Result<Vec<Value>> {
        let rows = read_json(&self.dir().join("models.json"), json!([]))?;
        let mut list = rows.as_array().context("invalid brain catalog")?.clone();
        let st = self.settings();
        if list.is_empty() && matches!(s(&st, "Brain"), "local" | "openai-compatible") {
            let local = st["Brain"] == "local";
            let url = if local && s(&st, "BrainBaseURL").is_empty() {
                "http://127.0.0.1:8080/v1"
            } else {
                s(&st, "BrainBaseURL")
            };
            list.push(json!({"ID":st["Brain"],"Kind":"openai-compatible","Model":st["BrainModel"],"BaseURL":url,
                "KeyRef":if local{""}else{"brain/openai-compatible"}}));
        }
        Ok(list)
    }
    fn speech_profiles(&self) -> Result<Vec<Value>> {
        let doc = read_json(&self.dir().join("speech.json"), json!({"profiles":[]}))?;
        Ok(items(&doc["profiles"]).to_vec())
    }
    pub(super) fn refresh_catalog(&self) -> Result<()> {
        let settings = self.settings();
        let profiles = self.brains()?;
        let speech = self.speech_profiles()?;
        let mut view = json!({});
        let mut brain_rows = vec![];
        let mut names = vec![];
        for p in &profiles {
            let provider = recover_provider(p);
            names.push(s(p, "ID"));
            let active = if s(&settings, "BrainProfile").is_empty() {
                brain_rows.is_empty()
            } else {
                p["ID"] == settings["BrainProfile"]
            };
            brain_rows.push(
                json!({"ID":format!("orb:{provider}"),"From":"orb","Provider":provider,
                "Model":p["Model"],"BaseURL":p["BaseURL"],"Models":p["Models"],"InUse":active}),
            );
        }
        view["BrainSources"] = json!(brain_rows);
        view["BrainProfiles"] = json!(names);
        let mut health = self.0.state.read()["Health"].clone();
        let active = brain_rows.iter().find(|x| x["InUse"] == true);
        health["Brain"] = dep(
            active.is_some(),
            active.map(|p| s(p, "Model")).unwrap_or_default(),
        );
        for kind in ["asr", "tts", "realtime"] {
            let current = selected(&settings, kind)?;
            if kind == "tts" {
                view["Voices"] = voice::voices(&current);
            }
            let mut rows = vec![];
            for &(_, model) in LOCAL.iter().filter(|(k, _)| *k == kind) {
                let key = format!("local:{model}");
                let size = voice::installed_model(self.dir(), model)
                    .and_then(|p| p.metadata().ok())
                    .map(|m| m.len())
                    .unwrap_or(0);
                let available = size > 0
                    || model == "cascade"
                    || (model == "macos-say" && Path::new("/usr/bin/say").is_file());
                let row = json!({"ID":key,"Kind":kind,"From":"local","Provider":"local","Model":model,"Models":[model],
                    "InUse":key==current,"State":if available{"ready"}else{"missing"},"SizeBytes":size,"Done":size,"Total":size,
                    "Recommended":rows.is_empty()});
                if kind == "asr" && rows.is_empty() {
                    view["SpeechModel"] = row.clone();
                    view["SpeechModel"]["Name"] = json!(model);
                }
                rows.push(row);
            }
            for p in speech.iter().filter(|p| p["kind"] == kind) {
                let key = format!("orb:{}", s(p, "provider"));
                rows.push(json!({"ID":key,"From":"orb","Kind":kind,"Provider":p["provider"],"Model":p["model"],
                    "Models":[p["model"]],"BaseURL":p["base_url"],"Region":p["region"],"InUse":key==current,"State":"ready"}));
            }
            if kind != "realtime" {
                let active = rows.iter().find(|p| p["InUse"] == true);
                health[if kind == "asr" { "Hearing" } else { "Voice" }] = dep(
                    active.is_some_and(|p| p["State"] == "ready"),
                    active.map(|p| s(p, "Model")).unwrap_or_default(),
                );
            }
            view[source(kind)?.2] = json!(rows);
        }
        health["CheckedAt"] = json!(now());
        view["Health"] = health;
        merge(&mut self.0.state.write(), view);
        Ok(())
    }
    pub async fn model_profile(&self, kind: &str) -> Result<Profile> {
        let settings = self.settings();
        if kind == "brain" {
            let list = self.brains()?;
            let chosen = s(&settings, "BrainProfile");
            let p = list
                .iter()
                .find(|p| chosen.is_empty() || p["ID"] == chosen)
                .context("Connect a language model first.")?;
            let provider = recover_provider(p);
            let (_, default, _) = brain_info(provider)?;
            let account = format!("brain/{provider}");
            let mut account_id = String::new();
            let key = if provider == "local" {
                String::new()
            } else {
                ensure!(p["KeyRef"] == account, "invalid brain credential reference");
                if provider == "chatgpt" {
                    let token = super::oauth::access_token().await?;
                    account_id = super::oauth::account_id()?;
                    token
                } else {
                    secret(&account, None)?
                }
            };
            let mut url = s(p, "BaseURL");
            if url.is_empty() {
                url = default;
            }
            let endpoint = base(url, false)?;
            if !default.is_empty() && provider != "dashscope" {
                ensure!(endpoint == default, "provider endpoint mismatch");
            }
            return Ok(Profile {
                provider: provider.into(),
                key,
                base_url: endpoint,
                model: required(p, "Model")?.into(),
                account_id,
            });
        }
        let current = selected(&settings, kind)?;
        if let Some(model) = current.strip_prefix("local:") {
            ensure!(LOCAL.contains(&(kind, model)), "invalid local speech model");
            return Ok(Profile {
                provider: if kind == "realtime" {
                    "cascade"
                } else {
                    "local"
                }
                .into(),
                model: model.into(),
                ..Default::default()
            });
        }
        let provider = current
            .strip_prefix("orb:")
            .context("unknown speech provider")?;
        let list = self.speech_profiles()?;
        let found = list
            .iter()
            .find(|p| p["kind"] == kind && p["provider"] == provider);
        if kind == "realtime" && found.is_none() {
            return Ok(Profile {
                provider: "cascade".into(),
                ..Default::default()
            });
        }
        let p = found.context("speech provider is unavailable")?;
        let key_ref = required(p, "key_ref")?;
        ensure!(
            ["asr", "tts", "realtime", "brain"]
                .iter()
                .any(|k| key_ref == format!("{k}/{provider}")),
            "invalid speech credential reference"
        );
        let key = secret(key_ref, None)?;
        Ok(Profile {
            provider: provider.into(),
            key,
            base_url: s(p, "base_url").into(),
            model: required(p, "model")?.into(),
            ..Default::default()
        })
    }
    pub(super) async fn models(&self, method: &str, args: &Value) -> Result<()> {
        let _guard = self.0.catalog.lock().await;
        let target = s(args, "id");
        match method {
            "installModel" | "installSpeechModel" => {
                let model = if method == "installSpeechModel" {
                    "local:qwen3-asr-1.7b"
                } else {
                    target
                };
                ensure!(
                    voice::model_path(self.dir(), model).is_some(),
                    "unknown local model"
                );
                let mut state = self.0.state.write();
                if state["SpeechModel"]["State"] == "downloading" {
                    return Ok(());
                }
                state["SpeechModel"]["State"] = json!("downloading");
                drop(state);
                let rt = self.clone();
                let model = model.to_owned();
                self.0.jobs.spawn(async move{
                    let result=tokio::select!{_=rt.0.stop.cancelled()=>return,r=voice::install_model(rt.dir(),&model)=>r};
                    let _=rt.refresh_catalog();
                    if result.is_err(){
                        let mut st=rt.0.state.write();
                        st["SpeechModel"]["State"]=json!("failed");
                        st["SpeechModel"]["Problem"]=json!("Model installation failed.");
                    }
                    rt.changed();
                });
                return Ok(());
            }
            "connectBrain" | "setBrainModel" | "useBrainSource" => {
                let mut list = self.brains()?;
                let provider = if method == "connectBrain" {
                    required(&args["brain"], "provider")?
                } else {
                    target.trim_start_matches("orb:")
                };
                let (kind, default, model) = brain_info(provider)?;
                let existing = list.iter().position(|p| recover_provider(p) == provider);
                let index = if method == "connectBrain" && provider == "chatgpt" {
                    let models = super::oauth::connect(self.0.stop.clone()).await?;
                    let requested = s(&args["brain"], "model").trim();
                    let chosen = if requested.is_empty() {
                        models.first().map_or(model, String::as_str)
                    } else {
                        requested
                    };
                    ensure!(
                        models.is_empty() || models.iter().any(|m| m == chosen),
                        "unknown ChatGPT model"
                    );
                    let mut row = json!({"ID":provider,"Kind":kind,"Model":chosen,"BaseURL":default,"KeyRef":"brain/chatgpt","Models":models});
                    if let Some(i) = existing {
                        row["ID"] = list[i]["ID"].clone();
                        list[i] = row;
                        i
                    } else {
                        list.push(row);
                        list.len() - 1
                    }
                } else if method == "connectBrain" {
                    let req = &args["brain"];
                    let mut endpoint = s(req, "base_url");
                    if !default.is_empty() && (provider != "dashscope" || endpoint.is_empty()) {
                        endpoint = default;
                    }
                    let endpoint = base(endpoint, false)?;
                    let key = s(req, "key").trim();
                    ensure!(
                        (provider == "local" && key.is_empty())
                            || (provider != "local"
                                && !key.is_empty()
                                && !key.contains(['\n', '\r'])),
                        "invalid credential"
                    );
                    let models = validate_profile(provider, &endpoint, key).await?;
                    let selected = if s(req, "model").trim().is_empty() {
                        models.first().map_or(model, String::as_str)
                    } else {
                        s(req, "model")
                    };
                    let mut row = json!({"ID":provider,"Kind":kind,"Model":selected,"BaseURL":endpoint,"KeyRef":"","Models":models});
                    if !key.is_empty() {
                        let account = format!("brain/{provider}");
                        secret(&account, Some(key))?;
                        row["KeyRef"] = json!(account);
                    }
                    if let Some(i) = existing {
                        row["ID"] = list[i]["ID"].clone();
                        list[i] = row;
                        i
                    } else {
                        list.push(row);
                        list.len() - 1
                    }
                } else {
                    existing.context("unknown brain source")?
                };
                if method == "setBrainModel" {
                    list[index]["Model"] = json!(required(args, "text")?);
                }
                if method != "useBrainSource" {
                    write_json(&self.dir().join("models.json"), &json!(list))?;
                }
                let p = &list[index];
                self.patch(&json!({"Brain":provider,"BrainProfile":p["ID"],"BrainModel":p["Model"],"BrainBaseURL":s(p,"BaseURL")}))?;
            }
            _ => {
                let req = &args["speech"];
                let kind = if method == "connectSpeech" {
                    required(req, "kind")?
                } else {
                    required(args, "kind")?
                };
                let (field, model_field, _) = source(kind)?;
                let mut profiles = self.speech_profiles()?;
                let provider = if method == "connectSpeech" {
                    required(req, "provider")?
                } else {
                    target.strip_prefix("orb:").unwrap_or_default()
                };
                let (name, model) = if let Some(model) = target
                    .strip_prefix("local:")
                    .filter(|_| method != "connectSpeech")
                {
                    ensure!(LOCAL.contains(&(kind, model)), "invalid local model");
                    (
                        if kind == "realtime" {
                            "cascade"
                        } else {
                            target
                        }
                        .to_owned(),
                        model.to_owned(),
                    )
                } else {
                    let fallback = speech_model(kind, provider)?;
                    let model = if method == "connectSpeech" {
                        let key = required(req, "key")?;
                        ensure!(!key.contains(['\r', '\n']), "invalid credential");
                        let mut url = s(req, "base_url").to_owned();
                        if url.is_empty() {
                            url = match provider {
                                "gemini" => brain_info("google")?.1.into(),
                                "dashscope" if s(req, "region") == "intl" => {
                                    "https://dashscope-intl.aliyuncs.com/compatible-mode/v1".into()
                                }
                                _ => brain_info(provider)?.1.into(),
                            };
                        }
                        let url = base(&url, kind == "realtime")?;
                        let check = if url.starts_with("wss://") {
                            brain_info(provider)?.1
                        } else {
                            &url
                        };
                        validate_profile(provider, check, key).await?;
                        let account = format!("{kind}/{provider}");
                        secret(&account, Some(key))?;
                        let model = if s(req, "model").trim().is_empty() {
                            fallback
                        } else {
                            s(req, "model")
                        };
                        profiles.retain(|p| p["provider"] != provider || p["kind"] != kind);
                        profiles.push(json!({"kind":kind,"provider":provider,"model":model,"key_ref":account,"region":s(req,"region"),"base_url":url}));
                        model.to_owned()
                    } else {
                        let row = profiles
                            .iter_mut()
                            .find(|p| p["provider"] == provider && p["kind"] == kind)
                            .context("unknown speech source")?;
                        if method == "selectSpeechModel" {
                            row["model"] = json!(required(args, "text")?);
                        }
                        required(row, "model")?.to_owned()
                    };
                    if method != "useSpeechSource" {
                        write_json(
                            &self.dir().join("speech.json"),
                            &json!({"profiles":profiles}),
                        )?;
                    }
                    (
                        if kind == "realtime" {
                            provider.to_owned()
                        } else {
                            format!("orb:{provider}")
                        },
                        model,
                    )
                };
                self.patch(&json!({(field):name,(model_field):model}))?;
            }
        }
        self.refresh_catalog()
    }
}
