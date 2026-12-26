//! Port of core/project/registry.go and goal.FileInto. A folder is an
//! observed source, never permission to move a manually filed goal.
use super::*;
use base64::{Engine, engine::general_purpose::STANDARD as B64};
use sha2::{Digest, Sha256};
use std::{
    collections::BTreeSet,
    fs,
    path::{Path, PathBuf},
};

fn words(raw: &str) -> String {
    raw.split_whitespace().collect::<Vec<_>>().join(" ")
}
fn normalize(raw: &str) -> Result<String> {
    let raw = raw.trim().trim_start_matches('#').to_lowercase();
    let part = |v: &str| {
        v.split(|c: char| !c.is_alphanumeric() && c != '_')
            .filter(|v| !v.is_empty())
            .collect::<Vec<_>>()
            .join("-")
    };
    let tag = if let Some((k, value)) = raw.split_once(':') {
        let (key, value) = (part(k), part(value));
        ensure!(!key.is_empty() && !value.is_empty(), Invalid);
        format!("{key}:{value}")
    } else {
        part(&raw)
    };
    ensure!(!tag.is_empty() && tag.chars().count() <= 32, Invalid);
    Ok(tag)
}
fn canonical(reg: &Value, name: &str) -> String {
    items(&reg["tags"])
        .iter()
        .find(|t| t["name"] == name || items(&t["aliases"]).iter().any(|a| a == name))
        .map_or(name, |t| s(t, "name"))
        .to_owned()
}
fn in_use(reg: &Value) -> Vec<String> {
    let used = reg["goals"]
        .as_object()
        .into_iter()
        .flat_map(|m| m.values())
        .flat_map(|f| items(&f["tags"]))
        .filter_map(Value::as_str)
        .collect::<HashSet<_>>();
    items(&reg["tags"])
        .iter()
        .map(|v| s(v, "name"))
        .filter(|t| used.contains(t))
        .map(str::to_string)
        .collect()
}
fn set_tags(reg: &mut Value, id: &str, raw: &Value) -> Result<()> {
    ensure!(raw.is_array(), Invalid);
    let mut names = vec![];
    for tag in items(raw) {
        let name = canonical(reg, &normalize(tag.as_str().ok_or(Invalid)?)?);
        if !names.contains(&name) {
            names.push(name)
        }
    }
    ensure!(names.len() <= 4, Invalid);
    let tags = array(reg, "tags")?;
    for name in &names {
        if !tags.iter().any(|t| t["name"] == *name) {
            tags.push(json!({"name":name}));
        }
    }
    reg["goals"][id]["tags"] = json!(names);
    ensure!(in_use(reg).len() <= 20, Invalid);
    Ok(())
}
fn home_path(raw: &str) -> Result<(PathBuf, PathBuf)> {
    let path = Path::new(raw.trim());
    ensure!(path.is_absolute(), Invalid);
    let home = fs::canonicalize(std::env::var_os("HOME").ok_or(Invalid)?).map_err(|_| Invalid)?;
    let real = fs::canonicalize(path).map_err(|_| Invalid)?;
    ensure!(real != home && real.starts_with(&home), Invalid);
    Ok((home, real))
}
fn metadata_file(path: &Path) -> Option<String> {
    use std::io::Read;
    use std::os::unix::fs::OpenOptionsExt;
    let input = fs::OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)
        .ok()?;
    let meta = input.metadata().ok()?;
    if !meta.is_file() || meta.len() > 4096 {
        return None;
    }
    let mut data = String::new();
    input.take(4097).read_to_string(&mut data).ok()?;
    (data.len() <= 4096).then_some(data)
}
fn work_folder(raw: &str) -> Result<String> {
    let (home, real) = home_path(raw)?;
    ensure!(real.is_dir(), Invalid);
    for dir in real.ancestors().take_while(|d| *d != home) {
        let git = dir.join(".git");
        if let Ok(meta) = git.symlink_metadata() {
            if meta.is_file()
                && let Some(data) = metadata_file(&git)
                && let Some(info) = data.trim().strip_prefix("gitdir:")
                && let Ok(link) = fs::canonicalize(dir.join(info.trim()))
                && link.starts_with(&home)
            {
                let common = metadata_file(&link.join("commondir"))
                    .and_then(|s| fs::canonicalize(link.join(s.trim())).ok())
                    .or_else(|| link.parent()?.parent().map(Path::to_owned));
                if let Some(common) = common
                    && common.ends_with(".git")
                    && let Some(main) = common.parent()
                    && main.starts_with(&home)
                    && main != home
                {
                    return Ok(main.to_string_lossy().into_owned());
                }
            }
            return Ok(dir.to_string_lossy().into_owned());
        }
    }
    Ok(real.to_string_lossy().into_owned())
}
fn icon(raw: &str) -> Result<String> {
    let (home, real) = home_path(raw)?;
    let data = Dir::read_under(&home, real.strip_prefix(&home)?, 1 << 20)?;
    let ext = real
        .extension()
        .and_then(|v| v.to_str())
        .unwrap_or("")
        .to_lowercase();
    let mime = match ext.as_str() {
        "png" if data.starts_with(b"\x89PNG\r\n\x1a\n") => "image/png",
        "jpg" | "jpeg" if data.starts_with(b"\xff\xd8\xff") => "image/jpeg",
        "gif" if data.starts_with(b"GIF87a") || data.starts_with(b"GIF89a") => "image/gif",
        "ico" if data.starts_with(b"\0\0\x01\0") => "image/x-icon",
        "webp" if data.starts_with(b"RIFF") && data.get(8..12) == Some(b"WEBP") => "image/webp",
        "svg"
            if std::str::from_utf8(&data)
                .is_ok_and(|v| v.trim_start().starts_with("<svg") && html(&data).is_ok()) =>
        {
            "image/svg+xml"
        }
        _ => bail!(Invalid),
    };
    Ok(format!("data:{mime};base64,{}", B64.encode(data)))
}
pub(super) fn registry(store: &Store) -> Result<Value> {
    let mut r = Dir::root(store, true)?.json("projects.json", json!({}))?;
    for key in ["projects", "tags"] {
        ensure!(array(&mut r, key)?.iter().all(Value::is_object), Invalid);
    }
    if r["goals"].is_null() {
        r["goals"] = json!({});
    }
    ensure!(
        r["goals"]
            .as_object()
            .is_some_and(|m| m.values().all(Value::is_object)),
        Invalid
    );
    Ok(r)
}
pub(super) fn apply(r: &Value, goal: &mut Value) {
    let f = &r["goals"][s(goal, "id")];
    if let Some(p) = items(&r["projects"])
        .iter()
        .find(|p| p["id"] == f["project"] && !s(p, "id").is_empty())
    {
        goal["projectId"] = p["id"].clone();
        goal["project"] = p["name"].clone();
    }
    if f["tags"].is_array() {
        goal["tags"] = f["tags"].clone();
    }
}
fn by_folder(r: &Value, folder: &str) -> Option<String> {
    items(&r["projects"])
        .iter()
        .find(|p| {
            items(&p["sources"])
                .iter()
                .any(|src| matches!(s(src, "kind"), "repo" | "folder") && src["ref"] == folder)
        })
        .map(|p| s(p, "id").to_owned())
}
fn file(reg: &mut Value, id: &str, req: &Value) -> Result<()> {
    ensure!(req.is_object(), Invalid);
    let clean = words(s(req, "project"))
        .chars()
        .take(60)
        .collect::<String>();
    let mut pid = s(&reg["goals"][id], "project").to_string();
    let at = now();
    if !clean.is_empty() {
        let all = array(reg, "projects")?;
        if let Some(existing) = all
            .iter()
            .find(|p| words(s(p, "name")).to_lowercase() == clean.to_lowercase())
        {
            pid = s(existing, "id").to_owned();
        } else {
            let hash = Sha256::digest(format!("{}\0{at}", clean.to_lowercase()).as_bytes());
            pid = format!("p{}", hex(&hash[..8]));
            all.push(json!({"id":pid,"name":clean,"createdAt":at,"updatedAt":at}));
        }
        reg["goals"][id]["project"] = json!(pid);
        reg["goals"][id]["manual"] = json!(true);
    }
    let (source, image, glyph, color) = (
        s(req, "source"),
        s(req, "icon"),
        s(req, "glyph").trim(),
        s(req, "color").trim().to_ascii_uppercase(),
    );
    if !source.is_empty() || !image.is_empty() || !glyph.is_empty() || !color.is_empty() {
        let folder = if source.is_empty() {
            None
        } else {
            Some(work_folder(source)?)
        };
        if let Some(folder) = folder.as_deref() {
            ensure!(by_folder(reg, folder).is_none_or(|x| x == pid), Conflict);
        }
        let p = array(reg, "projects")?
            .iter_mut()
            .find(|p| p["id"] == pid)
            .ok_or(Invalid)?;
        if let Some(folder) = folder {
            let src = json!({"kind":"folder","ref":folder});
            let sources = array(p, "sources")?;
            if !sources.contains(&src) {
                sources.push(src)
            }
        }
        if !image.is_empty() {
            icon(image)?;
            p["icon"] = json!(image);
        }
        if !glyph.is_empty() || !color.is_empty() {
            // The same glyph catalogue is used by the desktop (core/project/glyphs.go).
            let glyphs = "plane house code music book-open briefcase heart camera shopping-cart graduation-cap globe rocket wrench palette dumbbell utensils car gamepad-2 leaf mic film flask-conical landmark baby piggy-bank sparkles brain newspaper paw-print sprout";
            ensure!(
                glyphs.split_ascii_whitespace().any(|g| g == glyph)
                    && color.len() == 7
                    && color.starts_with('#')
                    && color[1..].bytes().all(|c| c.is_ascii_hexdigit()),
                Invalid
            );
            p["glyph"] = json!(glyph);
            p["color"] = json!(color);
        }
        p["updatedAt"] = json!(at);
    }
    if !req["tags"].is_null() {
        set_tags(reg, id, &req["tags"])?;
    }
    Ok(())
}
impl View<'_> {
    fn owns_goal(&self, id: &str) -> Result<bool> {
        let dir = match Dir::target(self.store, "goal", id, false) {
            Err(e) if is_missing(&e) => return Ok(false),
            r => r?,
        };
        let state = match goals::load(&dir) {
            Err(e) if is_missing(&e) => return Ok(false),
            r => r?,
        };
        Ok(!marked(&state, "deletedAt")
            && !self.db.query_row(
                "SELECT EXISTS(SELECT 1 FROM board_heads WHERE goal_id=? AND owner<>'local')",
                [id],
                |r| r.get::<_, bool>(0),
            )?)
    }
    fn store_registry(&mut self, r: &Value, changed: BTreeSet<String>) -> Result<()> {
        if changed.is_empty() {
            return Ok(());
        }
        Dir::root(self.store, true)?.write("projects.json", &serde_json::to_vec(r)?)?;
        for id in changed {
            self.notify("goal", &id, "state", 0)
        }
        Ok(())
    }
    pub(super) fn projects(&self) -> Result<Value> {
        self.project_view(true)
    }
    fn project_view(&self, with_icons: bool) -> Result<Value> {
        let mut r = registry(self.store)?;
        let mut out = json!({"goals":{},"projects":[]});
        let mut hidden = BTreeSet::new();
        let mut local = BTreeSet::new();
        let goals = r["goals"].as_object_mut().ok_or(Invalid)?;
        for id in goals.keys().cloned().collect::<Vec<_>>() {
            let f = &goals[&id];
            let pid = s(f, "project").to_owned();
            if !self.owns_goal(&id)? {
                hidden.insert(pid);
                goals.remove(&id);
                continue;
            }
            if !pid.is_empty() {
                out["goals"][&id]["project"] = json!(pid);
                local.insert(pid);
            }
            if !items(&f["tags"]).is_empty() {
                out["goals"][&id]["tags"] = f["tags"].clone();
            }
        }
        for (i, p) in items(&r["projects"]).iter().enumerate() {
            if hidden.contains(s(p, "id")) && !local.contains(s(p, "id")) {
                continue;
            }
            let mut row = json!({});
            for k in ["id", "name", "sources", "glyph", "color"] {
                if !p[k].is_null() {
                    row[k] = p[k].clone();
                }
            }
            if with_icons
                && i < 64
                && !s(p, "icon").is_empty()
                && let Ok(url) = icon(s(p, "icon"))
            {
                row["icon"] = json!(url);
            }
            array(&mut out, "projects")?.push(row);
        }
        out["tags"] = json!(in_use(&r));
        Ok(out)
    }
}
impl Store {
    pub fn file_goal(&self, id: &str, req: &Value) -> Result<Value> {
        self.surface(|v| {
            ensure!(v.owns_goal(id)?, Missing);
            let mut d = v.detail("goal", id, false)?;
            let mut r = registry(self)?;
            file(&mut r, id, req)?;
            let mut changed = BTreeSet::from([id.to_owned()]);
            if !s(req, "source").is_empty() {
                let folder = work_folder(s(req, "source"))?;
                let pid = s(&r["goals"][id], "project").to_owned();
                for (other, item) in r["goals"].as_object_mut().ok_or(Invalid)? {
                    if item["folder"] == folder
                        && s(item, "project").is_empty()
                        && item["manual"] != true
                        && v.owns_goal(other)?
                    {
                        item["project"] = json!(pid);
                        changed.insert(other.clone());
                    }
                }
            }
            v.store_registry(&r, changed)?;
            apply(&r, &mut d);
            if req["tags"].is_array() && items(&req["tags"]).is_empty() {
                d["tags"] = json!([]);
            }
            Ok(d)
        })
    }
    pub fn merge_tags(&self, from: &str, into: &str) -> Result<()> {
        self.surface(|v| {
            let mut r = registry(self)?;
            let from = normalize(from)?;
            let into = canonical(&r, &normalize(into)?);
            if from == into {
                return Ok(());
            }
            let mut aliases = vec![json!(from)];
            let tags = array(&mut r, "tags")?;
            tags.retain(|tag| {
                if tag["name"] == from {
                    aliases.extend(items(&tag["aliases"]).iter().cloned());
                    false
                } else {
                    true
                }
            });
            if let Some(target) = tags.iter_mut().find(|t| t["name"] == into) {
                let list = array(target, "aliases")?;
                for a in aliases {
                    if !list.contains(&a) {
                        list.push(a)
                    }
                }
            } else {
                tags.push(json!({"name":into,"aliases":aliases}));
            }
            let mut changed = BTreeSet::new();
            for (id, filing) in r["goals"].as_object_mut().ok_or(Invalid)? {
                if !v.owns_goal(id)? {
                    continue;
                }
                changed.insert(id.clone());
                let mut next = vec![];
                for t in items(&filing["tags"]) {
                    let name = if *t == from { json!(into) } else { t.clone() };
                    if !next.contains(&name) {
                        next.push(name)
                    }
                }
                if !next.is_empty() {
                    filing["tags"] = Value::Array(next);
                }
            }
            v.store_registry(&r, changed)
        })
    }
    pub fn project_vocabulary(&self) -> Result<Value> {
        self.surface(|v| {
            let r = registry(self)?;
            let view = v.project_view(false)?;
            let names = items(&view["projects"])
                .iter()
                .map(|p| s(p, "name"))
                .collect::<Vec<_>>();
            let mut unfiled = json!({});
            for (id, f) in r["goals"].as_object().ok_or(Invalid)? {
                if !s(f, "folder").is_empty() && s(f, "project").is_empty() && v.owns_goal(id)? {
                    unfiled[id] = f["folder"].clone();
                }
            }
            Ok(json!({"projects":names,"tags":view["tags"],"unfiled":unfiled}))
        })
    }
    pub fn see_goal_folder(&self, id: &str, cwd: &str) -> Result<()> {
        let folder = work_folder(cwd)?;
        self.surface(|v| {
            ensure!(v.owns_goal(id)?, Missing);
            let mut r = registry(self)?;
            let auto = by_folder(&r, &folder);
            let before = r["goals"][id].clone();
            r["goals"][id]["folder"] = json!(folder);
            if before["manual"] != true
                && let Some(pid) = auto
            {
                r["goals"][id]["project"] = json!(pid);
            }
            if r["goals"][id] != before {
                v.store_registry(&r, BTreeSet::from([id.to_owned()]))?
            }
            Ok(())
        })
    }
}
