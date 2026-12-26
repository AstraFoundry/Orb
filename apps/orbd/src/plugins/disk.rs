//! Archive checked bytes before asking for permissions. Never run code from
//! the mutable source path, and never rewrite a linked developer directory.
use super::*;
use sha2::{Digest, Sha256};
use std::io::{Read, Write};
use std::os::unix::fs::{OpenOptionsExt, PermissionsExt};

pub(super) const MANIFEST: &str = "orb-plugin.json";
const MAX_FILE: u64 = 1 << 20;

pub(super) fn safe_dir(dir: &Path) -> Result<()> {
    if !dir.exists() {
        fs::create_dir(dir)?;
    }
    ensure!(
        fs::symlink_metadata(dir)?.is_dir(),
        "Invalid plugin directory."
    );
    Ok(())
}

pub(super) fn file(dir: &Path, relative: &str) -> Result<PathBuf> {
    ensure!(
        !relative.is_empty() && !relative.contains(['\\', '\0', ':']) && !relative.starts_with('/'),
        "Invalid plugin file."
    );
    let mut path = dir.to_path_buf();
    for part in relative.split('/') {
        ensure!(
            !matches!(part, "" | "." | ".."),
            "Path escapes the plugin folder."
        );
        path.push(part);
        ensure!(
            !fs::symlink_metadata(&path)?.is_symlink(),
            "Linked files are not permitted in a plugin."
        );
    }
    ensure!(fs::metadata(&path)?.is_file(), "Invalid plugin file.");
    Ok(path)
}

fn bounded(path: &Path, limit: u64) -> Result<Vec<u8>> {
    let f = fs::OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)?;
    ensure!(
        f.metadata()?.is_file() && f.metadata()?.len() <= limit,
        "Invalid or oversized plugin file."
    );
    let mut bytes = Vec::new();
    f.take(limit + 1).read_to_end(&mut bytes)?;
    ensure!(bytes.len() as u64 <= limit, "Oversized plugin file.");
    Ok(bytes)
}

pub(super) fn read(dir: &Path, relative: &str) -> Result<String> {
    Ok(String::from_utf8(bounded(
        &file(dir, relative)?,
        MAX_FILE,
    )?)?)
}

pub(super) fn load(path: &Path, fallback: Value) -> Result<Value> {
    if !path.try_exists()? {
        return Ok(fallback);
    }
    let data = bounded(path, 16 << 20)?;
    if data.is_empty() {
        return Ok(fallback);
    }
    Ok(serde_json::from_slice(&data)?)
}

fn write(path: &Path, value: &Value) -> Result<()> {
    let mut temp =
        tempfile::NamedTempFile::new_in(path.parent().context("Missing plugin directory.")?)?;
    serde_json::to_writer(&mut temp, value)?;
    temp.write_all(b"\n")?;
    temp.as_file().sync_all()?;
    temp.persist(path)?;
    Ok(())
}

/// A journal bridges the three files of the existing Go storage layout.
/// Repeating an interrupted commit during open is idempotent.
pub(super) fn save(root: &Path, registry: &Registry) -> Result<()> {
    let transaction = json!({"plugins":registry.plugins,"changes":registry.changes,"undo":registry.undo,"drafts":registry.drafts});
    write(&root.join(".transaction.json"), &transaction)?;
    finish(root, &transaction)
}

fn finish(root: &Path, transaction: &Value) -> Result<()> {
    ensure!(
        transaction["plugins"].is_object()
            && transaction["changes"].is_array()
            && transaction["undo"].is_object(),
        "Invalid plugin journal."
    );
    write(
        &root.join("state.json"),
        &json!({"plugins":transaction["plugins"]}),
    )?;
    write(&root.join("changes.json"), &transaction["changes"])?;
    write(&root.join("undo.json"), &transaction["undo"])?;
    if let Some(drafts) = transaction.get("drafts") {
        write(&root.join("reviews.json"), drafts)?;
    }
    fs::remove_file(root.join(".transaction.json"))?;
    Ok(())
}

pub(super) fn open(root: &Path) -> Result<Registry> {
    safe_dir(root)?;
    safe_dir(&root.join(".archive"))?;
    let journal = load(&root.join(".transaction.json"), Value::Null)?;
    if !journal.is_null() {
        finish(root, &journal)?;
    }
    let state = load(&root.join("state.json"), json!({}))?;
    let mut registry = Registry {
        drafts: serde_json::from_value(load(&root.join("reviews.json"), json!({}))?)?,
        ..Registry::default()
    };
    if let Some(plugins) = state["plugins"].as_object() {
        for (id, raw) in plugins {
            ensure!(
                catalog::builtin(id) || valid_id(id),
                "Invalid installed plugin ID."
            );
            let mut data = raw.clone();
            for key in ["granted", "asked", "generations"] {
                if data[key].is_null() {
                    data[key] = json!([]);
                }
            }
            let mut record: Record = serde_json::from_value(data)?;
            if catalog::builtin(id) {
                if !catalog::optional(id) {
                    record.enabled = true;
                }
            } else {
                let n = record.pick();
                match archived(root, id, n, &record) {
                    Ok(pkg) => record.package = Some(Arc::new(pkg)),
                    Err(error) => record.problem = error.to_string(),
                }
            }
            registry.plugins.insert(id.clone(), record);
        }
    }
    for (id, ..) in catalog::BUILT_INS {
        registry
            .plugins
            .entry((*id).to_owned())
            .or_insert_with(|| Record {
                enabled: true,
                source: "builtin".into(),
                installed_at: now(),
                ..Record::default()
            });
    }
    registry.changes = list(&load(&root.join("changes.json"), json!([]))?).to_vec();
    registry.changes.truncate(200);
    let undo = load(&root.join("undo.json"), json!({}))?;
    if undo.is_object() {
        registry.undo = serde_json::from_value(undo)?;
    }
    Ok(registry)
}

pub(super) fn tree(root: &Path, copy: Option<&Path>) -> Result<String> {
    struct Tree {
        hash: Sha256,
        files: usize,
        size: u64,
    }
    fn visit(tree: &mut Tree, src: &Path, out: Option<&Path>, depth: usize) -> Result<()> {
        ensure!(
            depth < 32 && fs::symlink_metadata(src)?.is_dir(),
            "Invalid plugin directory."
        );
        let mut entries = fs::read_dir(src)?.collect::<std::io::Result<Vec<_>>>()?;
        entries.sort_by_key(|e| e.file_name());
        for entry in entries {
            let name = entry.file_name();
            if name == ".git" {
                continue;
            }
            tree.files += 1;
            ensure!(tree.files <= 8192, "Too many plugin files.");
            let src = entry.path();
            let kind = entry.file_type()?;
            let dest = out.map(|base| base.join(&name));
            tree.hash.update(name.as_encoded_bytes());
            tree.hash.update([0]);
            if kind.is_dir() {
                if let Some(path) = &dest {
                    fs::create_dir(path)?;
                }
                tree.hash.update(b"directory");
                visit(tree, &src, dest.as_deref(), depth + 1)?;
                tree.hash.update(b"end");
            } else {
                ensure!(
                    kind.is_file(),
                    "Plugin archives cannot contain links or devices."
                );
                let mode = fs::metadata(&src)?.permissions().mode() & 0o777;
                let bytes = bounded(&src, 64 << 20)?;
                tree.size += bytes.len() as u64;
                ensure!(tree.size <= 128 << 20, "Plugin archive too large.");
                tree.hash.update(mode.to_le_bytes());
                tree.hash.update((bytes.len() as u64).to_le_bytes());
                tree.hash.update(&bytes);
                if let Some(path) = dest {
                    let mut f = fs::OpenOptions::new()
                        .create_new(true)
                        .write(true)
                        .open(path)?;
                    f.write_all(&bytes)?;
                    f.set_permissions(fs::Permissions::from_mode(mode))?;
                }
            }
        }
        Ok(())
    }
    let mut scan = Tree {
        hash: Sha256::new(),
        files: 0,
        size: 0,
    };
    visit(&mut scan, root, copy, 0)?;
    Ok(format!("{:x}", scan.hash.finalize()))
}

pub(super) fn digest(root: &Path) -> Result<String> {
    tree(root, None)
}

pub(super) fn archived(root: &Path, id: &str, n: u64, record: &Record) -> Result<Package> {
    ensure!(valid_id(id) && n > 0, "Generation is unavailable.");
    let generation = record
        .generations
        .iter()
        .find(|g| g["n"] == n)
        .context("Unknown plugin generation.")?;
    let dir = root.join(".archive").join(id);
    ensure!(
        fs::symlink_metadata(&dir)?.is_dir(),
        "Invalid archive path."
    );
    let dir = dir.join(n.to_string());
    ensure!(fs::symlink_metadata(&dir)?.is_dir(), "Invalid generation.");
    if let Some(expected) = generation["digest"].as_str() {
        ensure!(
            digest(&dir)? == expected,
            "The archived plugin files changed."
        );
    }
    manifest::check(&dir, Some(id))
}

pub(super) fn archive(
    root: &Path,
    source: &Path,
    expected: Option<&str>,
    record: &mut Record,
) -> Result<Package> {
    let path = source.canonicalize()?;
    let archive = root.join(".archive");
    ensure!(
        !archive.starts_with(&path) && !path.starts_with(&archive),
        "Invalid source folder."
    );
    let stage = tempfile::Builder::new()
        .prefix(".stage-")
        .tempdir_in(root)?;
    let hash = tree(&path, Some(stage.path()))?;
    let mut pkg = manifest::check(stage.path(), expected)?;
    let id = s(&pkg.manifest, "id");
    let base = archive.join(id);
    safe_dir(&base)?;
    let mut n = record
        .latest()
        .checked_add(1)
        .context("Invalid generation.")?;
    while base.join(n.to_string()).try_exists()? {
        n = n.checked_add(1).context("Invalid generation.")?;
    }
    pkg.dir = base.join(n.to_string());
    fs::rename(stage.path(), &pkg.dir)?;
    record.digest = hash.clone();
    record.generations.insert(0,json!({"n":n,"version":pkg.manifest["version"],"at":now(),"by":record.source,"digest":hash}));
    if record.generations.len() > 20 {
        let remove = if record.generations[20]["n"] == record.live {
            19
        } else {
            20
        };
        record.generations.remove(remove);
    }
    Ok(pkg)
}

pub(super) fn is_git(source: &str) -> bool {
    !source.starts_with('-')
        && !source.contains("::")
        && !source.chars().any(char::is_control)
        && (source.starts_with("https://")
            || source.starts_with("ssh://")
            || source.starts_with("git@")
            || (!source.contains("://") && !source.contains(':') && source.ends_with(".git")))
}

pub(super) async fn clone_source(source: &str) -> Result<tempfile::TempDir> {
    ensure!(is_git(source), "Unsupported Git address.");
    let dir = tempfile::tempdir()?;
    let mut git = tokio::process::Command::new("git");
    git.env("GIT_TERMINAL_PROMPT", "0")
        .env("GIT_ALLOW_PROTOCOL", "https:ssh:file")
        .args([
            "-c",
            "core.hooksPath=/dev/null",
            "clone",
            "--depth=1",
            "--no-recurse-submodules",
            "--",
            source,
        ])
        .arg(dir.path())
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .kill_on_drop(true);
    let result = tokio::time::timeout(Duration::from_secs(60), git.status()).await??;
    ensure!(result.success(), "Git could not fetch that plugin.");
    Ok(dir)
}
