//! Connector sessions, hooks and dynamically resolved views. A stage owns
//! its child processes. kill_on_drop also covers timeout during initialization.
use super::*;
use std::{collections::VecDeque, process::Stdio, time::Instant};
use tokio::{
    io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader},
    process::{Child, ChildStdin, ChildStdout, Command},
    time::timeout,
};

const MAX_REPLY: u64 = 1 << 20;

pub(super) struct Scope {
    pub pkg: Arc<Package>,
    pub n: u64,
    pub previous: u64,
    pub token: String,
    pub tools: Vec<Value>,
    pub views: RwLock<Vec<Value>>,
    sessions: HashMap<String, Arc<Mutex<Session>>>,
    settings: Value,
    lang: String,
    checked: RwLock<HashMap<String, Instant>>,
    failures: RwLock<VecDeque<Instant>>,
}

fn command(dir: &Path, file: &str, settings: &Value, lang: &str) -> Result<Command> {
    let mut cmd = Command::new(disk::file(dir, file)?);
    cmd.current_dir(dir)
        .env_clear()
        .kill_on_drop(true)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    // Do not leak inherited provider credentials to an approved process.
    for key in [
        "PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "TZ",
    ] {
        if let Some(value) = std::env::var_os(key) {
            cmd.env(key, value);
        }
    }
    cmd.env("ORB_PLUGIN_SETTINGS", settings.to_string())
        .env("ORB_LANGUAGE", lang);
    Ok(cmd)
}

async fn hook(
    dir: &Path,
    file: &str,
    settings: &Value,
    lang: &str,
    input: &Value,
) -> Result<Value> {
    let mut child = command(dir, file, settings, lang)?.spawn()?;
    let mut stdin = child.stdin.take().context("Missing hook input.")?;
    stdin.write_all(format!("{input}\n").as_bytes()).await?;
    drop(stdin);
    let mut data = vec![];
    child
        .stdout
        .take()
        .context("Missing hook output.")?
        .take(MAX_REPLY + 1)
        .read_to_end(&mut data)
        .await?;
    ensure!(
        data.len() <= MAX_REPLY as usize && child.wait().await?.success(),
        "Plugin hook failed."
    );
    if data.iter().all(|c| c.is_ascii_whitespace()) {
        return Ok(json!({}));
    }
    Ok(serde_json::from_slice(&data)?)
}

enum Transport {
    Stdio {
        _child: Child,
        input: ChildStdin,
        output: BufReader<ChildStdout>,
    },
    Http {
        client: reqwest::Client,
        url: reqwest::Url,
        bearer: Option<String>,
        session: Option<String>,
    },
}

struct Session {
    channel: Transport,
    sequence: u64,
}

#[cfg(target_os = "macos")]
async fn secret(name: &str) -> Result<String> {
    // Read by service only, matching infrastructure/keychain.ReadService.
    let data = Command::new("/usr/bin/security")
        .args([
            "find-generic-password",
            "-w",
            "-s",
            &format!("orb.plugin.{name}"),
        ])
        .kill_on_drop(true)
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .output()
        .await?;
    ensure!(data.status.success(), "Plugin secret unavailable.");
    let key =
        String::from_utf8(data.stdout).map_err(|_| anyhow::anyhow!("Plugin secret is invalid."))?;
    Ok(key.trim_end().to_owned())
}
#[cfg(not(target_os = "macos"))]
async fn secret(_name: &str) -> Result<String> {
    bail!("Plugin credentials require macOS Keychain.")
}

impl Session {
    async fn connect(
        dir: &Path,
        item: &Value,
        settings: &Value,
        lang: &str,
    ) -> Result<(Self, Vec<Value>)> {
        let key = if !s(item, "secret").is_empty() {
            Some(secret(s(item, "secret")).await?)
        } else {
            None
        };
        let channel = if !s(item, "command").is_empty() {
            let mut cmd = command(dir, s(item, "command"), settings, lang)?;
            for arg in list(&item["args"]) {
                cmd.arg(arg.as_str().context("Invalid connector argument.")?);
            }
            if let Some(vars) = item["env"].as_object() {
                for (name, value) in vars {
                    ensure!(!name.starts_with("ORB_"), "Reserved connector variable.");
                    cmd.env(name, value.as_str().context("Invalid connector variable.")?);
                }
            }
            if let Some(value) = key {
                cmd.env("ORB_PLUGIN_SECRET", value);
            }
            let mut child = cmd.spawn()?;
            let input = child.stdin.take().context("Missing MCP input.")?;
            let output = BufReader::new(child.stdout.take().context("Missing MCP output.")?);
            Transport::Stdio {
                _child: child,
                input,
                output,
            }
        } else {
            let client = reqwest::Client::builder()
                .https_only(true)
                .redirect(reqwest::redirect::Policy::none())
                .build()?;
            Transport::Http {
                client,
                url: reqwest::Url::parse(s(item, "url"))?,
                bearer: key,
                session: None,
            }
        };
        let mut connection = Self {
            channel,
            sequence: 0,
        };
        connection.rpc("initialize",json!({"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"orb","version":"1.0.0"}})).await?;
        connection
            .rpc("notifications/initialized", json!({}))
            .await?;
        let listed = connection.rpc("tools/list", json!({})).await?;
        let tools = listed["tools"]
            .as_array()
            .context("Invalid MCP tool list.")?;
        Ok((connection, tools.clone()))
    }

    async fn rpc(&mut self, method: &str, params: Value) -> Result<Value> {
        let notification = method.starts_with("notifications/");
        let mut msg = json!({"jsonrpc":"2.0","method":method,"params":params});
        if !notification {
            self.sequence += 1;
            msg["id"] = self.sequence.into();
        }
        let reply: Value = match &mut self.channel {
            Transport::Stdio { input, output, .. } => {
                input.write_all(format!("{msg}\n").as_bytes()).await?;
                input.flush().await?;
                if notification {
                    return Ok(Value::Null);
                }
                loop {
                    let mut line = String::new();
                    output.take(MAX_REPLY + 1).read_line(&mut line).await?;
                    ensure!(
                        !line.is_empty() && line.len() <= MAX_REPLY as usize,
                        "Invalid MCP response."
                    );
                    let data: Value = if let Some(size) = line.strip_prefix("Content-Length:") {
                        let size: usize = size.trim().parse()?;
                        ensure!(size <= MAX_REPLY as usize, "Oversized MCP reply.");
                        let mut separator = String::new();
                        output.take(16).read_line(&mut separator).await?;
                        ensure!(separator.trim().is_empty(), "Unsupported MCP header.");
                        let mut bytes = vec![0; size];
                        output.read_exact(&mut bytes).await?;
                        serde_json::from_slice(&bytes)?
                    } else {
                        serde_json::from_str(&line)?
                    };
                    if data["id"] == self.sequence {
                        break data;
                    }
                }
            }
            Transport::Http {
                client,
                url,
                bearer,
                session,
            } => {
                let mut post = client
                    .post(url.clone())
                    .header("Accept", "application/json, text/event-stream")
                    .json(&msg);
                if let Some(token) = bearer {
                    post = post.bearer_auth(token);
                }
                if let Some(sid) = session.as_ref() {
                    post = post.header("Mcp-Session-Id", sid);
                }
                let mut response = post
                    .send()
                    .await
                    .map_err(|_| anyhow::anyhow!("Plugin connector failed."))?;
                ensure!(
                    response.status().is_success(),
                    "Plugin connector rejected the request."
                );
                if let Some(sid) = response.headers().get("Mcp-Session-Id") {
                    *session = Some(sid.to_str()?.to_owned());
                }
                if notification {
                    return Ok(Value::Null);
                }
                let mut bytes = Vec::new();
                while let Some(data) = response.chunk().await? {
                    ensure!(
                        bytes.len() + data.len() <= MAX_REPLY as usize,
                        "Oversized MCP reply."
                    );
                    bytes.extend_from_slice(&data);
                }
                if let Ok(data) = serde_json::from_slice(&bytes) {
                    data
                } else {
                    std::str::from_utf8(&bytes)?
                        .lines()
                        .filter_map(|line| line.strip_prefix("data:"))
                        .filter_map(|s| serde_json::from_str::<Value>(s.trim()).ok())
                        .find(|v| v["id"] == self.sequence)
                        .context("Invalid MCP response.")?
                }
            }
        };
        ensure!(
            reply["id"] == self.sequence
                && reply.get("result").is_some()
                && reply["result"]["isError"] != true,
            "Plugin request failed."
        );
        Ok(reply["result"].clone())
    }
}

impl Scope {
    pub async fn open(pkg: Arc<Package>, n: u64, settings: &Value, lang: &str) -> Result<Self> {
        let mut sessions = HashMap::new();
        let mut tools = Vec::new();
        for connector in pkg.items("connectors") {
            let (session, declared) = timeout(
                Duration::from_secs(20),
                Session::connect(&pkg.dir, connector, settings, lang),
            )
            .await??;
            let client = Arc::new(Mutex::new(session));
            for mut tool in declared {
                let name = s(&tool, "name").to_owned();
                ensure!(
                    name.len() <= 128
                        && name
                            .bytes()
                            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.')),
                    "Invalid tool name."
                );
                if tool["inputSchema"].is_null() {
                    tool["inputSchema"] = json!({"type":"object"});
                }
                ensure!(
                    tool["inputSchema"].is_object(),
                    "Invalid tool input schema."
                );
                ensure!(
                    !name.is_empty() && sessions.insert(name, client.clone()).is_none(),
                    "Duplicate or empty connector tool."
                );
                tools.push(tool);
            }
        }
        for item in pkg.items("hooks") {
            timeout(
                Duration::from_secs(20),
                hook(&pkg.dir, s(item, "command"), settings, lang, &json!({})),
            )
            .await??;
        }
        let scope = Self {
            views: RwLock::new(pkg.views.clone()),
            pkg,
            previous: 0,
            n,
            settings: settings.clone(),
            lang: lang.into(),
            token: Uuid::new_v4().simple().to_string(),
            tools,
            sessions,
            checked: RwLock::default(),
            failures: RwLock::default(),
        };
        scope.refresh(None).await?;
        Ok(scope)
    }

    fn note_failure(&self) {
        let mut errors = self.failures.write();
        errors.retain(|time| time.elapsed() < Duration::from_secs(600));
        errors.push_back(Instant::now());
        errors.truncate(3);
    }

    pub fn unhealthy(&self) -> bool {
        self.failures
            .read()
            .iter()
            .filter(|time| time.elapsed() < Duration::from_secs(600))
            .count()
            >= 3
    }

    pub async fn call(&self, name: &str, args: &Value) -> Result<Value> {
        let client = self
            .sessions
            .get(name)
            .context("Unknown tool for this plugin.")?;
        let arguments = if args.is_null() {
            json!({})
        } else {
            args.clone()
        };
        ensure!(arguments.is_object(), "Invalid tool arguments.");
        let query = async {
            let mut session = client.lock().await;
            let response = session
                .rpc("tools/call", json!({"name":name,"arguments":arguments}))
                .await?;
            if let Some(result) = response.get("structuredContent") {
                return Ok(result.clone());
            }
            let raw = response["content"][0]["text"]
                .as_str()
                .context("Missing plugin tool output.")?;
            Ok(serde_json::from_str(raw).unwrap_or_else(|_| raw.into()))
        };
        let result = timeout(Duration::from_secs(5), query)
            .await
            .unwrap_or_else(|_| Err(anyhow::anyhow!("Plugin tool timed out.")));
        if result.is_err() {
            self.note_failure();
        }
        result
    }

    pub async fn refresh(&self, only: Option<&str>) -> Result<()> {
        for (id, source) in &self.pkg.sources {
            if only.is_some_and(|requested| requested != id) {
                continue;
            }
            self.checked.write().insert(id.clone(), Instant::now());
            if source["kind"] == "model" {
                if let Some(view) = self
                    .views
                    .write()
                    .iter_mut()
                    .find(|v| v["id"] == id.as_str())
                {
                    view["problem"] = "The model view is awaiting a provider.".into();
                }
                continue;
            }
            let result = self
                .call(s(source, "tool"), &json!({}))
                .await
                .and_then(|node| {
                    manifest::validate_tree(&node)?;
                    Ok(node)
                });
            let mut views = self.views.write();
            let view = views
                .iter_mut()
                .find(|v| v["id"] == id.as_str())
                .context("No view.")?;
            match result {
                Ok(node) => {
                    view["tree"] = node;
                    view["updated_at"] = now().into();
                    view.as_object_mut().unwrap().remove("problem");
                }
                Err(error) => {
                    view["problem"] = "This view could not be refreshed.".into();
                    return Err(error);
                }
            }
        }
        Ok(())
    }

    pub async fn refresh_due(&self) -> bool {
        let mut changed = false;
        for (id, source) in &self.pkg.sources {
            if let Ok(secs) = manifest::period(s(source, "every"))
                && self
                    .checked
                    .read()
                    .get(id)
                    .is_none_or(|last| last.elapsed().as_secs() >= secs)
            {
                let _ = self.refresh(Some(id)).await;
                changed = true;
            }
        }
        changed
    }
}

impl Plugins {
    pub async fn before_tool(&self, name: &str, args: &Value) -> Result<()> {
        let scopes = self
            .0
            .db
            .read()
            .active()
            .into_iter()
            .filter_map(|(_, r, _)| r.scope.clone())
            .collect::<Vec<_>>();
        for scope in scopes {
            for item in scope
                .pkg
                .items("hooks")
                .iter()
                .filter(|item| item["event"] == "tool.before")
            {
                let pattern = s(item, "match");
                // The manifest pattern matches a registered tool name only,
                // never user utterances, completion criteria or candidate text.
                if !pattern.is_empty() && !regex::Regex::new(pattern)?.is_match(name) {
                    continue;
                }
                let budget = Duration::from_millis(
                    item["timeout_ms"].as_u64().unwrap_or(1500).clamp(1, 20_000),
                );
                let payload = json!({"tool":name,"arguments":args});
                match timeout(
                    budget,
                    hook(
                        &scope.pkg.dir,
                        s(item, "command"),
                        &scope.settings,
                        &scope.lang,
                        &payload,
                    ),
                )
                .await
                {
                    Ok(Ok(decision)) if matches!(s(&decision, "decision"), "deny" | "ask") => {
                        bail!("A plugin stopped this tool.")
                    }
                    Ok(Ok(_)) => {}
                    _ => scope.note_failure(),
                }
            }
        }
        Ok(())
    }
}

impl Plugins {
    /// Only expose connector tools from live, approved generations. The
    /// namespace separator is outside the plugin identifier alphabet.
    pub fn voice_tools(&self) -> Vec<Value> {
        let db = self.0.db.read();
        let mut out = Vec::new();
        for (id, record, _) in db.active() {
            let Some(scope) = &record.scope else { continue };
            for tool in &scope.tools {
                let name = format!("{id}__{}", s(tool, "name"));
                out.push(json!({"type":"function","function":{
                    "name":name,"description":s(tool,"description"),"parameters":tool["inputSchema"]
                }}));
            }
        }
        out
    }

    pub async fn call_voice(&self, name: &str, args: &Value) -> Result<Value> {
        let (id, tool) = name.split_once("__").context("Not a plugin tool.")?;
        let scope = self.scope(id)?;
        scope.call(tool, args).await
    }
}
