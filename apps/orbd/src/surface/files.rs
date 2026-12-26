//! Descriptor-relative access to the Go surface directory. Never follow
//! symbolic links, including ones swapped in between path components.
use super::*;
use rustix::fs::{self as fs, AtFlags, Mode, OFlags};
use rustix::io::Errno;
use std::fs::File;
use std::io::{Read, Write};
use std::os::unix::fs::MetadataExt;

pub const MAX_XML: usize = 1 << 20;
const LIMIT: usize = 16 << 20;
pub struct Dir(File);

fn component(name: &str) -> Result<()> {
    ensure!(
        !matches!(name, "" | "." | "..") && !name.contains(['\\', '/', '\0']),
        Invalid
    );
    Ok(())
}
const DIRECTORY: OFlags = OFlags::RDONLY
    .union(OFlags::CLOEXEC)
    .union(OFlags::NOFOLLOW)
    .union(OFlags::DIRECTORY);
fn missing(err: Errno) -> anyhow::Error {
    match err {
        Errno::NOENT => Missing.into(),
        Errno::LOOP | Errno::NOTDIR | Errno::NAMETOOLONG => Invalid.into(),
        _ => err.into(),
    }
}
impl Dir {
    pub fn read_under(
        root: &std::path::Path,
        name: &std::path::Path,
        limit: usize,
    ) -> Result<Vec<u8>> {
        let mut dir = Self(fs::open(root, DIRECTORY, Mode::empty())?.into());
        let mut path = name.components().peekable();
        while let Some(part) = path.next() {
            let std::path::Component::Normal(part) = part else {
                bail!(Invalid)
            };
            let key = part.to_str().ok_or(Invalid)?;
            if path.peek().is_none() {
                return Ok(dir.read(key, limit)?.0);
            }
            dir = dir.child(key, false)?;
        }
        bail!(Invalid)
    }
    pub fn root(store: &Store, create: bool) -> Result<Self> {
        Self(fs::open(&*store.data_dir, DIRECTORY, Mode::empty())?.into()).child("surfaces", create)
    }
    pub fn child(&self, name: &str, create: bool) -> Result<Self> {
        component(name)?;
        if create {
            match fs::mkdirat(&self.0, name, Mode::from_raw_mode(0o700)) {
                Ok(()) | Err(Errno::EXIST) => (),
                Err(e) => return Err(missing(e)),
            }
        }
        Ok(Self(
            fs::openat(&self.0, name, DIRECTORY, Mode::empty())
                .map_err(missing)?
                .into(),
        ))
    }
    pub fn collection(store: &Store, kind: &str, create: bool) -> Result<Self> {
        let name = match kind {
            "post" => "feed",
            "goal" => "goals",
            _ => bail!(Invalid),
        };
        Self::root(store, create)?.child(name, create)
    }
    pub fn target(store: &Store, kind: &str, id: &str, create: bool) -> Result<Self> {
        ensure!(valid_id(id), Invalid);
        Self::collection(store, kind, create)?.child(id, create)
    }
    pub fn list(store: &Store, kind: &str) -> Result<Vec<String>> {
        let dir = match Self::collection(store, kind, false) {
            Err(e) if is_missing(&e) => return Ok(vec![]),
            r => r?,
        };
        let mut names = vec![];
        for entry in fs::Dir::read_from(&dir.0)? {
            let entry = entry?;
            let Ok(name) = entry.file_name().to_str() else {
                continue;
            };
            if valid_id(name) && dir.child(name, false).is_ok() {
                names.push(name.to_owned())
            }
        }
        names.sort();
        Ok(names)
    }
    fn read(&self, name: &str, limit: usize) -> Result<(Vec<u8>, String)> {
        component(name)?;
        let fd = fs::openat(
            &self.0,
            name,
            OFlags::RDONLY | OFlags::CLOEXEC | OFlags::NOFOLLOW | OFlags::NONBLOCK,
            Mode::empty(),
        )
        .map_err(missing)?;
        let file = File::from(fd);
        let meta = file.metadata()?;
        ensure!(
            meta.is_file() && meta.nlink() == 1 && meta.len() <= limit as u64,
            Invalid
        );
        let mut bytes = Vec::with_capacity(meta.len() as usize);
        file.take(limit as u64 + 1).read_to_end(&mut bytes)?;
        ensure!(bytes.len() <= limit, Invalid);
        Ok((
            bytes,
            chrono::DateTime::<chrono::Utc>::from(meta.modified()?)
                .to_rfc3339_opts(chrono::SecondsFormat::Nanos, true),
        ))
    }
    pub fn asset(&self, parts: &[&str]) -> Result<Vec<u8>> {
        ensure!(
            parts.iter().all(|part| !part.starts_with('.')
                && !part.contains(['%', ':', '?', '#'])
                && !part.chars().any(char::is_control)),
            Invalid
        );
        let (name, parents) = parts.split_last().ok_or(Invalid)?;
        let mut dir = self.child("assets", false)?;
        for p in parents {
            dir = dir.child(p, false)?;
        }
        Ok(dir.read(name, LIMIT)?.0)
    }
    pub fn json(&self, name: &str, default: Value) -> Result<Value> {
        match self.read(name, LIMIT) {
            Err(e) if is_missing(&e) => Ok(default),
            result => Ok(serde_json::from_slice(&result?.0)?),
        }
    }
    pub fn state(&self, name: &str, default: Value) -> Result<Value> {
        match self.child(".state", false) {
            Err(e) if is_missing(&e) => Ok(default),
            r => r?.json(name, default),
        }
    }
    pub fn document(&self, kind: &str, id: &str) -> Result<(Value, String)> {
        let (data, at) = self.read(&format!("{kind}.xml"), MAX_XML)?;
        let document = xml::parse(&data, kind, id).map_err(|_| Invalid)?;
        Ok((document, at))
    }
    pub fn write_state(&self, name: &str, value: &Value) -> Result<()> {
        self.child(".state", true)?
            .write(name, &serde_json::to_vec(value)?)
    }
    pub fn write(&self, name: &str, bytes: &[u8]) -> Result<()> {
        component(name)?;
        ensure!(bytes.len() <= LIMIT, Invalid);
        match fs::statat(&self.0, name, AtFlags::SYMLINK_NOFOLLOW) {
            Err(Errno::NOENT) => (),
            Err(e) => return Err(e.into()),
            Ok(meta) => ensure!(
                fs::FileType::from_raw_mode(meta.st_mode) == fs::FileType::RegularFile
                    && meta.st_nlink == 1,
                Invalid
            ),
        }
        let tmp = format!(".tmp-{}", uuid::Uuid::new_v4());
        let fd = fs::openat(
            &self.0,
            tmp.as_str(),
            OFlags::WRONLY | OFlags::CREATE | OFlags::EXCL | OFlags::NOFOLLOW | OFlags::CLOEXEC,
            Mode::from_raw_mode(0o600),
        )?;
        let result = (|| {
            let mut out = File::from(fd);
            out.write_all(bytes)?;
            out.sync_all()?;
            fs::renameat(&self.0, tmp.as_str(), &self.0, name)?;
            self.0.sync_all()?;
            Ok(())
        })();
        if result.is_err() {
            let _ = fs::unlinkat(&self.0, tmp.as_str(), AtFlags::empty());
        }
        result
    }
}
