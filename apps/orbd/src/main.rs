//! The resident service owns the lock for the lifetime of all its workers.
use anyhow::{Context, Result, bail, ensure};
use orbd::{runtime::Runtime, server, store::Store, surface};
use serde_json::json;
use std::{
    env,
    fs::{self, File, OpenOptions, TryLockError},
    io::Write,
    os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt, PermissionsExt},
    path::{Path, PathBuf},
    time::Duration,
};
use tokio::{
    net::TcpListener,
    signal::unix::{SignalKind, signal},
};
use tokio_util::sync::CancellationToken;

const USAGE: &str = "orbd [-data-dir directory] [install|uninstall]";
fn home() -> Result<PathBuf> {
    Ok(env::var_os("HOME")
        .filter(|s| !s.is_empty())
        .context("missing HOME")?
        .into())
}

fn main() -> Result<()> {
    let mut args = env::args().skip(1);
    if args.next().as_deref() == Some("--acp-mount") {
        let agent = args.next().context("missing agent")?;
        let session = args.next().context("missing session lease")?;
        ensure!(args.next().is_none(), "unexpected agent argument");
        return orbd::runtime::supervise(&agent, &session);
    }
    run()
}

#[tokio::main]
async fn run() -> Result<()> {
    let mut args = env::args().skip(1);
    let mut dir = env::var_os("ORB_DATA_DIR")
        .filter(|s| !s.is_empty())
        .map(PathBuf::from);
    let mut operation = None;
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "-h" | "-help" | "--help" => {
                println!("{USAGE}");
                return Ok(());
            }
            "-data-dir" | "--data-dir" => dir = Some(args.next().context(USAGE)?.into()),
            "install" | "uninstall" if operation.is_none() => operation = Some(arg),
            _ => {
                let value = arg
                    .strip_prefix("--data-dir=")
                    .or_else(|| arg.strip_prefix("-data-dir="))
                    .context(USAGE)?;
                dir = Some(value.into());
            }
        }
    }
    let dir = std::path::absolute(match dir {
        Some(d) => d,
        None => home()?.join("Library/Application Support/Orb"),
    })?;
    if let Some(operation) = operation {
        return launch_agent(&dir, &operation);
    }
    serve(&dir).await
}

fn lock(dir: &Path) -> Result<Option<File>> {
    fs::DirBuilder::new()
        .recursive(true)
        .mode(0o700)
        .create(dir)?;
    let file = OpenOptions::new()
        .mode(0o600)
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .custom_flags(libc::O_NOFOLLOW)
        .open(dir.join("orbd.lock"))?;
    match file.try_lock() {
        Ok(()) => Ok(Some(file)),
        Err(TryLockError::WouldBlock) => Ok(None),
        Err(TryLockError::Error(e)) => Err(e.into()),
    }
}

fn publish(path: &Path, data: &[u8]) -> Result<()> {
    let mut tmp = tempfile::NamedTempFile::new_in(path.parent().context("missing parent")?)?;
    tmp.as_file()
        .set_permissions(fs::Permissions::from_mode(0o600))?;
    tmp.write_all(data)?;
    tmp.as_file().sync_all()?;
    tmp.persist(path)?;
    Ok(())
}

#[cfg(not(target_os = "macos"))]
fn launch_agent(_: &Path, _: &str) -> Result<()> {
    bail!("LaunchAgents require macOS")
}
#[cfg(target_os = "macos")]
fn launch_agent(dir: &Path, op: &str) -> Result<()> {
    use std::process::{Command, Stdio};
    let label = "si.astrafoundry.orbd";
    let domain = format!("gui/{}", rustix::process::getuid().as_raw());
    let service = format!("{domain}/{label}");
    let root = home()?.join("Library/LaunchAgents");
    let path = root.join(format!("{label}.plist"));
    let loaded = Command::new("/bin/launchctl")
        .args(["print", &service])
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()?
        .success();
    if op == "uninstall" {
        if loaded {
            ensure!(
                Command::new("/bin/launchctl")
                    .args(["bootout", &service])
                    .status()?
                    .success(),
                "bootout failed"
            );
        }
        if let Err(e) = fs::remove_file(path)
            && e.kind() != std::io::ErrorKind::NotFound
        {
            return Err(e.into());
        }
    } else if !loaded {
        drop(lock(dir)?.context("daemon must be idle for installation")?);
        fs::DirBuilder::new()
            .recursive(true)
            .mode(0o700)
            .create(root)?;
        let exe = env::current_exe()?;
        let exe = quick_xml::escape::escape(exe.to_str().context("invalid executable path")?);
        let data = quick_xml::escape::escape(dir.to_str().context("invalid data path")?);
        let contents = format!(
            r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "https://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>{label}</string>
<key>ProgramArguments</key><array><string>{exe}</string><string>-data-dir</string><string>{data}</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
</dict></plist>"#
        );
        publish(&path, contents.as_bytes())?;
        ensure!(
            Command::new("/bin/launchctl")
                .args(["bootstrap", &domain])
                .arg(path)
                .status()?
                .success(),
            "bootstrap failed"
        );
    }
    Ok(())
}

struct Record(PathBuf);
impl Drop for Record {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.0);
    }
}
async fn serve(dir: &Path) -> Result<()> {
    let Some(_guard) = lock(dir)? else {
        return Ok(());
    };
    let mut term = signal(SignalKind::terminate())?;
    let mut interrupt = signal(SignalKind::interrupt())?;
    let listener = TcpListener::bind(("127.0.0.1", 0)).await?;
    let mut key = [0; 32];
    getrandom::fill(&mut key)
        .map_err(|_| anyhow::anyhow!("operating system entropy unavailable"))?;
    let token = key.iter().map(|b| format!("{b:02x}")).collect::<String>();
    let exe = env::current_exe()?.canonicalize()?;
    let m = exe.metadata()?;
    let endpoint = json!({"port":listener.local_addr()?.port(),"token":token,"pid":std::process::id(),
        "build":{"version":option_env!("ORB_BUILD_VERSION").unwrap_or("dev"),"path":exe,
        "dev":m.dev(),"ino":m.ino(),"size":m.size(),"mtime":m.mtime()*1_000_000_000+m.mtime_nsec()}});
    let store = Store::open(dir)?;
    let stop = CancellationToken::new();
    let host = server::Host::new();
    let runtime = Runtime::open(dir, store.clone(), host.clone(), stop.clone())?;
    let router = server::router(runtime.clone(), host, token.clone(), stop.clone())
        .merge(runtime.plugins().router(listener.local_addr()?.port()))
        .merge(surface::router(
            store,
            dir.into(),
            token,
            runtime.changes(),
            stop.clone(),
        ));
    let record = dir.join("orbd.json");
    let data = serde_json::to_vec(&endpoint)?;
    ensure!(data.len() <= 4096, "discovery record too large");
    publish(&record, &data)?;
    let _record = Record(record);
    runtime.start().await?;
    let serve = axum::serve(listener, router)
        .with_graceful_shutdown(stop.clone().cancelled_owned())
        .into_future();
    tokio::pin!(serve);
    let outcome = tokio::select! {
        result = &mut serve => Some(result),
        _ = stop.cancelled() => None,
        _ = term.recv() => None,
        _ = interrupt.recv() => None,
    };
    stop.cancel();
    runtime.shutdown().await;
    if let Some(result) = outcome {
        result?
    } else if let Ok(result) = tokio::time::timeout(Duration::from_secs(3), serve).await {
        result?
    }
    Ok(())
}
