//! Read-only project inspection. Follow the exclusions and limits in
//! infrastructure/folders. Keep the current workspace as a second boundary.
use super::*;
use std::{collections::VecDeque, fs, io::Read, os::unix::fs::OpenOptionsExt};
fn private(name: &str) -> bool {
    let n = name.to_ascii_lowercase();
    matches!(
        n.as_str(),
        ".ssh" | ".gnupg" | ".aws" | ".kube" | ".docker" | "keychains" | "cookies" | "library"
    ) || [".env", "id_rsa", "id_ed25519"]
        .iter()
        .any(|p| n.starts_with(p))
        || [".pem", ".key", ".p12", ".keychain-db"]
            .iter()
            .any(|p| n.ends_with(p))
        || ["credential", "secret", "token"]
            .iter()
            .any(|p| n.contains(p))
}
fn skipped(name: &str) -> bool {
    matches!(
        name,
        ".git"
            | "node_modules"
            | "vendor"
            | "DerivedData"
            | ".build"
            | "dist"
            | "target"
            | ".next"
            | ".venv"
            | "__pycache__"
            | ".cache"
    )
}
impl Runtime {
    pub(super) fn project_path(&self, path: &str) -> Result<PathBuf> {
        ensure!(
            Path::new(path).is_absolute(),
            "an absolute path is required"
        );
        let home =
            PathBuf::from(std::env::var_os("HOME").context("missing home")?).canonicalize()?;
        let root = PathBuf::from(required(&self.settings(), "Workspace")?).canonicalize()?;
        let actual = Path::new(path).canonicalize()?;
        let relative = actual
            .strip_prefix(home)
            .context("outside allowed folders")?;
        ensure!(
            actual.starts_with(root)
                && !actual.starts_with(self.dir().canonicalize()?)
                && relative
                    .iter()
                    .all(|part| part.to_str().is_some_and(|n| !private(n))),
            "outside allowed folders"
        );
        Ok(actual)
    }
    pub(super) fn inspect(&self, method: &str, args: &Value) -> Result<Value> {
        let root = self.project_path(required(args, "path")?)?;
        if method == "read_text_file" {
            let file = fs::OpenOptions::new()
                .read(true)
                .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
                .open(root)?;
            ensure!(file.metadata()?.is_file(), "expected a regular file");
            let mut bytes = vec![];
            file.take(16 << 10).read_to_end(&mut bytes)?;
            ensure!(!bytes.contains(&0), "expected text");
            if let Err(e) = std::str::from_utf8(&bytes) {
                ensure!(
                    e.error_len().is_none() && bytes.len() == 16 << 10,
                    "invalid text"
                );
                bytes.truncate(e.valid_up_to());
            }
            return Ok(json!({"text":redact(std::str::from_utf8(&bytes)?)}));
        }
        let depth = args["depth"].as_u64().unwrap_or(1).clamp(1, 3);
        let mut queue = VecDeque::from([(root, 0)]);
        let mut entries = vec![];
        while let Some((folder, d)) = queue.pop_front() {
            if d >= depth {
                continue;
            }
            let mut rows = fs::read_dir(folder)?.collect::<std::io::Result<Vec<_>>>()?;
            rows.sort_by_key(|e| e.file_name());
            for row in rows {
                let kind = row.file_type()?;
                let name = row.file_name();
                let Some(n) = name.to_str() else {
                    continue;
                };
                if private(n) || kind.is_symlink() || (!kind.is_dir() && !kind.is_file()) {
                    continue;
                }
                if kind.is_dir() && !skipped(n) {
                    queue.push_back((row.path(), d + 1));
                }
                entries.push(json!({"path":row.path(),"dir":kind.is_dir(),"size":if kind.is_file(){row.metadata()?.len()}else{0}}));
                if entries.len() == 300 {
                    return Ok(json!({"entries":entries,"truncated":true}));
                }
            }
        }
        Ok(json!({"entries":entries}))
    }
}
