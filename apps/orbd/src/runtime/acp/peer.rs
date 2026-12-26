//! Each live ACP session owns a stdio peer and a process group. Never let
//! output from a cancelled or disconnected peer finish a newer prompt.
use super::*;
use futures_util::StreamExt;
use std::{ffi::OsString, os::unix::fs::PermissionsExt, process::Stdio};
use tokio::{
    io::AsyncWriteExt,
    process::{Child, ChildStdin, ChildStdout, Command},
};
use tokio_util::codec::{FramedRead, LinesCodec};

const MOUNTS: &[(&str, &str, &[&str])] = &[
    ("cursor", "Cursor", &["cursor-agent", "acp"]),
    ("agy", "Antigravity", &["agy", "acp"]),
    ("claude", "Claude Code", &["claude-code-acp"]),
    ("codex", "Codex", &["codex-acp"]),
    ("opencode", "OpenCode", &["opencode", "acp"]),
    ("kimi", "Kimi", &["kimi", "acp"]),
    ("qwen", "Qwen", &["qwen", "--experimental-acp"]),
    ("gemini", "Gemini", &["gemini", "--acp"]),
];

fn search_path() -> Vec<PathBuf> {
    let mut dirs = Vec::new();
    if let Some(home) = std::env::var_os("HOME") {
        let home = PathBuf::from(home);
        for suffix in [
            ".local/bin",
            "bin",
            ".opencode/bin",
            ".kimi-code/bin",
            ".claude/local",
        ] {
            dirs.push(home.join(suffix));
        }
        let mut versions = std::fs::read_dir(home.join(".nvm/versions/node"))
            .into_iter()
            .flatten()
            .filter_map(Result::ok)
            .map(|d| d.path())
            .collect::<Vec<_>>();
        versions.sort_by_cached_key(|d| {
            std::cmp::Reverse(
                d.file_name()
                    .unwrap_or_default()
                    .to_string_lossy()
                    .trim_start_matches('v')
                    .split('.')
                    .map(|n| n.parse::<u32>().unwrap_or(0))
                    .collect::<Vec<_>>(),
            )
        });
        dirs.extend(versions.iter().map(|d| d.join("bin")));
    }
    dirs.extend(
        std::env::split_paths(&std::env::var_os("PATH").unwrap_or_default())
            .filter(|d| d.is_absolute()),
    );
    dirs
}
pub(super) fn catalog(prefs: &Value) -> Vec<Value> {
    let dirs = search_path();
    MOUNTS
        .iter()
        .map(|(key, name, command)| {
            let mut argv = json!(command);
            let program = dirs.iter().map(|dir| dir.join(command[0])).find(|path| {
                path.metadata()
                    .is_ok_and(|m| m.is_file() && m.permissions().mode() & 0o111 != 0)
            });
            let availability = if let Some(p) = program {
                argv[0] = json!(p);
                "unknown"
            } else {
                "missing"
            };
            json!({"ID":key,"Name":name,"Command":argv,"Availability":availability,
            "Enabled":prefs[*key].as_bool().unwrap_or(false)})
        })
        .collect()
}

pub(super) struct Peer {
    child: Child,
    input: ChildStdin,
    output: FramedRead<ChildStdout, LinesCodec>,
    seq: u64,
    pub init: Value,
}
/// A separate Rust monitor holds the session lease until the provider is
/// reaped. The daemon owns the sole writer of the monitor's stdin pipe.
/// Even an abrupt daemon exit closes the pipe and tears down the group.
pub fn supervise(agent: &str, sid: &str) -> Result<()> {
    use sha2::{Digest, Sha256};
    use std::{
        fs::{DirBuilder, OpenOptions},
        os::unix::{
            fs::{DirBuilderExt, OpenOptionsExt},
            process::CommandExt,
        },
        sync::mpsc,
    };
    let mounts = catalog(&json!({}));
    let row = mounts
        .iter()
        .find(|v| v["ID"] == agent)
        .context("unknown mount")?;
    let args = items(&row["Command"]);
    let program = args[0].as_str().context("missing mount")?;
    ensure!(Path::new(program).is_absolute(), "invalid mount");
    let _lease = if sid.is_empty() {
        None
    } else {
        let home = PathBuf::from(std::env::var_os("HOME").context("missing home")?);
        let cache = if cfg!(target_os = "macos") {
            home.join("Library/Caches")
        } else {
            home.join(".cache")
        };
        let root = cache.join("Orb/acp-session-locks");
        DirBuilder::new()
            .recursive(true)
            .mode(0o700)
            .create(&root)?;
        let path = root.join(format!("{:x}.lock", Sha256::digest(sid.as_bytes())));
        let lock = OpenOptions::new()
            .mode(0o600)
            .create(true)
            .truncate(false)
            .read(true)
            .write(true)
            .custom_flags(libc::O_NOFOLLOW)
            .open(path)?;
        lock.try_lock().context("session is busy")?;
        Some(lock)
    };
    let mut provider = std::process::Command::new(program)
        .args(args.iter().skip(1).filter_map(Value::as_str))
        .process_group(0)
        .stdin(Stdio::piped())
        .stdout(Stdio::inherit())
        .stderr(Stdio::null())
        .spawn()?;
    let pid =
        rustix::process::Pid::from_raw(provider.id() as i32).context("invalid provider id")?;
    let mut pipe = provider.stdin.take().context("missing provider stdin")?;
    let (tx, rx) = mpsc::sync_channel::<()>(1);
    std::thread::spawn(move || {
        // The parent may disappear while a provider has a pending request.
        let _ = std::io::copy(&mut std::io::stdin().lock(), &mut pipe);
        drop(pipe);
        let _ = tx.send(());
    });
    loop {
        if provider.try_wait()?.is_some() {
            break;
        }
        if !matches!(
            rx.recv_timeout(Duration::from_millis(100)),
            Err(mpsc::RecvTimeoutError::Timeout)
        ) {
            break;
        }
    }
    let _ = rustix::process::kill_process_group(pid, rustix::process::Signal::TERM);
    for _ in 0..8 {
        if provider.try_wait()?.is_some() && rustix::process::test_kill_process_group(pid).is_err()
        {
            return Ok(());
        }
        std::thread::sleep(Duration::from_millis(50));
    }
    let _ = rustix::process::kill_process_group(pid, rustix::process::Signal::KILL);
    let _ = provider.wait();
    Ok(())
}
impl Peer {
    pub async fn close(mut self) {
        drop(self.input);
        let _ = timeout(Duration::from_secs(1), self.child.wait()).await;
    }
    pub async fn boot(agent: &Value, cwd: &Path, sid: &str) -> Result<Self> {
        let command = items(&agent["Command"]);
        let program = command
            .first()
            .and_then(Value::as_str)
            .context("missing ACP command")?;
        ensure!(Path::new(program).is_absolute(), "agent is unavailable");
        let path = std::env::join_paths(search_path())?;
        let mut cmd = Command::new(std::env::current_exe()?);
        cmd.current_dir(cwd)
            .args(["--acp-mount", required(agent, "ID")?, sid])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::null())
            .kill_on_drop(false)
            .process_group(0)
            .env_clear()
            .env("PATH", path);
        for (k, v) in std::env::vars_os() {
            let key = k.to_string_lossy();
            if matches!(
                key.as_ref(),
                "HOME"
                    | "SHELL"
                    | "LANG"
                    | "TERM"
                    | "USER"
                    | "LOGNAME"
                    | "TMPDIR"
                    | "SSH_AUTH_SOCK"
                    | "XDG_CONFIG_HOME"
                    | "XDG_DATA_HOME"
                    | "SYSTEMROOT"
                    | "SSL_CERT_FILE"
                    | "SSL_CERT_DIR"
            ) || key.starts_with("LC_")
            {
                cmd.env(OsString::from(&k), v);
            }
        }
        let mut child = cmd.spawn().context("ACP peer could not start")?;
        let input = child.stdin.take().context("missing ACP input")?;
        let output = FramedRead::new(
            child.stdout.take().context("missing ACP output")?,
            LinesCodec::new_with_max_length(8 << 20),
        );
        let mut peer = Self {
            child,
            input,
            output,
            seq: 0,
            init: Value::Null,
        };
        let result = peer
            .call(
                "initialize",
                json!({"protocolVersion":1,"clientCapabilities":{},
            "clientInfo":{"name":"orb","version":env!("CARGO_PKG_VERSION")}}),
            )
            .await?;
        ensure!(result["protocolVersion"] == 1, "unsupported ACP version");
        peer.init = result;
        Ok(peer)
    }
    pub async fn send(&mut self, mut message: Value) -> Result<()> {
        message["jsonrpc"] = json!("2.0");
        let mut buf = serde_json::to_vec(&message)?;
        buf.push(b'\n');
        self.input.write_all(&buf).await?;
        self.input.flush().await?;
        Ok(())
    }
    pub async fn receive(&mut self) -> Result<Value> {
        let line = self
            .output
            .next()
            .await
            .context("ACP connection closed")??;
        let message: Value = serde_json::from_str(&line)?;
        ensure!(message["jsonrpc"] == "2.0", "invalid ACP frame");
        Ok(message)
    }
    pub async fn request(&mut self, method: &str, params: Value) -> Result<u64> {
        self.seq = self.seq.checked_add(1).context("ACP sequence exhausted")?;
        self.send(json!({"id":self.seq,"method":method,"params":params}))
            .await?;
        Ok(self.seq)
    }
    pub async fn reject(&mut self, message: &Value) -> Result<()> {
        if let Some(request) = message.get("id") {
            if message["method"] == "session/request_permission" {
                self.send(json!({"id":request,"result":{"outcome":{"outcome":"cancelled"}}}))
                    .await?;
            } else {
                self.send(
                    json!({"id":request,"error":{"code":-32601,"message":"Method not found"}}),
                )
                .await?;
            }
        }
        Ok(())
    }
    pub async fn call(&mut self, method: &str, params: Value) -> Result<Value> {
        let seq = self.request(method, params).await?;
        loop {
            let value = self.receive().await?;
            if value.get("method").is_some() {
                self.reject(&value).await?;
                continue;
            }
            if value["id"] != seq {
                continue;
            }
            ensure!(
                value["error"]["code"] != -32000,
                "ACP authentication required"
            );
            ensure!(
                value.get("error").is_none() && value["result"].is_object(),
                "ACP control request failed"
            );
            return Ok(value["result"].clone());
        }
    }
    pub async fn open(&mut self, cwd: &Path, remote: &str, servers: Value) -> Result<Value> {
        let mut args = json!({"cwd":cwd,"mcpServers":servers});
        let method = if remote.is_empty() {
            "session/new"
        } else {
            args["sessionId"] = json!(remote);
            let caps = &self.init["agentCapabilities"];
            if caps["sessionCapabilities"]["resume"].is_object() {
                "session/resume"
            } else {
                ensure!(
                    caps["loadSession"] == true,
                    "agent cannot resume this session"
                );
                "session/load"
            }
        };
        let mut result = self.call(method, args).await?;
        if remote.is_empty() {
            required(&result, "sessionId")?;
        } else {
            result["sessionId"] = json!(remote);
        }
        Ok(result)
    }
    pub async fn probe(agent: &Value) -> Result<Value> {
        let dir = tempfile::Builder::new()
            .prefix("orb-acp-probe-")
            .tempdir()?;
        let mut peer = Self::boot(agent, dir.path(), "").await?;
        let result = peer.open(dir.path(), "", json!([])).await?;
        let models: Vec<_> = items(&result["models"]["availableModels"])
            .iter()
            .filter_map(|v| v["modelId"].as_str())
            .collect();
        let modes: Vec<_> = items(&result["modes"]["availableModes"])
            .iter()
            .filter_map(|v| v["id"].as_str())
            .collect();
        Ok(
            json!({"Availability":"ready","Problem":"","Version":s(&peer.init["agentInfo"],"version"),
            "CanLoadSession":peer.init["agentCapabilities"]["loadSession"]==true,"Modes":modes,"Models":models}),
        )
    }
}
