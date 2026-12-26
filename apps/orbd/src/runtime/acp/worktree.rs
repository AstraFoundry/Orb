//! Session ids are generated locally. Model arguments never supply branch
//! names, Git options, or destinations for checkout or deletion.
use super::*;
use std::os::unix::fs::DirBuilderExt;
use tokio::process::Command;
static GIT: AsyncMutex<()> = AsyncMutex::const_new(());
async fn git(path: &Path, args: &[&str]) -> Result<std::process::Output> {
    Ok(timeout(
        CONTROL,
        Command::new("git")
            .current_dir(path)
            .kill_on_drop(true)
            .env("LC_ALL", "C")
            .env("GIT_TERMINAL_PROMPT", "0")
            .env_remove("GIT_DIR")
            .env_remove("GIT_WORK_TREE")
            .args(["-c", "core.hooksPath=/dev/null"])
            .args(args)
            .output(),
    )
    .await??)
}
pub(super) async fn allocate(path: &Path, key: &str) -> Result<Option<(PathBuf, String)>> {
    let _guard = GIT.lock().await;
    let top = git(path, &["rev-parse", "--show-toplevel"]).await?;
    if !top.status.success() {
        ensure!(
            top.stderr.starts_with(b"fatal: not a git repository"),
            "cannot identify project repository"
        );
        return Ok(None);
    }
    let root = PathBuf::from(std::str::from_utf8(&top.stdout)?.trim_end()).canonicalize()?;
    let head = git(
        &root,
        &["rev-parse", "--verify", "--quiet", "HEAD^{commit}"],
    )
    .await?;
    if head.status.code() == Some(1) {
        return Ok(None);
    }
    ensure!(head.status.success(), "cannot identify project HEAD");
    let commit = std::str::from_utf8(&head.stdout)?.trim();
    let mut folder = root.clone();
    for component in [".orb", "worktrees"] {
        folder.push(component);
        if let Err(err) = std::fs::DirBuilder::new().mode(0o700).create(&folder)
            && err.kind() != std::io::ErrorKind::AlreadyExists
        {
            return Err(err.into());
        }
        ensure!(
            folder.symlink_metadata()?.is_dir(),
            "invalid worktree directory"
        );
    }
    let short = Uuid::parse_str(key)?.simple().to_string();
    let name = format!("project-{}", &short[..12]);
    let branch = format!("orb/{name}");
    let dir = folder.join(name);
    ensure!(!dir.try_exists()?, "project checkout already exists");
    let out = git(
        &root,
        &[
            "worktree",
            "add",
            "--no-track",
            "-b",
            &branch,
            "--",
            dir.to_str().context("invalid path")?,
            commit,
        ],
    )
    .await?;
    ensure!(
        out.status.success(),
        "could not create an isolated project checkout"
    );
    Ok(Some((dir, branch)))
}
