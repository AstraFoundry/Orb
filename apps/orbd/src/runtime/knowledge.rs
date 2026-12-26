//! Local skill and library discovery. Only an explicit scan command reads
//! supported agents' configurations. A registration does not execute code.
use super::*;
use catalog::{read_json, write_json};
use std::collections::BTreeMap;
use std::{
    fs,
    io::Read,
    os::unix::fs::{DirBuilderExt, OpenOptionsExt},
};

fn private_dir(path: &Path) -> Result<()> {
    if let Err(e) = fs::DirBuilder::new().mode(0o700).create(path)
        && e.kind() != std::io::ErrorKind::AlreadyExists
    {
        return Err(e.into());
    }
    ensure!(path.symlink_metadata()?.is_dir(), "invalid data directory");
    Ok(())
}
pub(super) fn text_file(path: &Path, limit: usize) -> Result<String> {
    let file = fs::OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)?;
    ensure!(file.metadata()?.is_file(), "expected a regular file");
    let mut data = String::new();
    file.take(limit as u64 + 1).read_to_string(&mut data)?;
    ensure!(data.len() <= limit, "file too large");
    Ok(data)
}
pub(super) fn valid_key(key: &str) -> bool {
    !key.is_empty()
        && key.len() <= 64
        && key.as_bytes()[0].is_ascii_alphanumeric()
        && key
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_'))
}
fn stable(name: &str) -> String {
    let slug: String = name
        .to_lowercase()
        .chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '.') {
                c
            } else {
                '-'
            }
        })
        .take(48)
        .collect();
    if slug.is_empty() { "item".into() } else { slug }
}
fn documents(root: &Path, depth: u8, out: &mut Vec<PathBuf>) -> Result<()> {
    if depth == 0 || out.len() >= 2048 || !root.symlink_metadata().is_ok_and(|m| m.is_dir()) {
        return Ok(());
    }
    for entry in fs::read_dir(root)? {
        let entry = entry?;
        let typ = entry.file_type()?;
        if typ.is_dir() {
            documents(&entry.path(), depth - 1, out)?;
        } else if typ.is_file() && entry.file_name() == "SKILL.md" {
            out.push(entry.path());
        }
        if out.len() >= 2048 {
            break;
        }
    }
    Ok(())
}
fn doc_row(path: &Path, origin: &str) -> Result<Value> {
    let text = text_file(path, 128000)?;
    let mut name = path
        .parent()
        .and_then(Path::file_name)
        .unwrap_or_default()
        .to_string_lossy()
        .into_owned();
    let mut info = String::new();
    if let Some(body) = text
        .strip_prefix("---\n")
        .and_then(|v| v.split_once("\n---").map(|p| p.0))
    {
        for line in body.lines() {
            if let Some((k, v)) = line.split_once(':') {
                let value = v.trim().trim_matches(['\'', '"']);
                match k {
                    "name" if !value.is_empty() => name = value.into(),
                    "description" => info = value.chars().take(240).collect(),
                    _ => {}
                }
            }
        }
    }
    Ok(
        json!({"ID":format!("skill:{origin}:{}",stable(&name)),"Kind":"skill","Name":name,"Path":path,"Summary":redact(&info),"Origin":origin}),
    )
}
fn collect(home: &Path) -> Result<BTreeMap<String, (Value, Value)>> {
    let mut found = BTreeMap::new();
    for (origin, relative, field) in [
        ("claude", ".claude.json", "mcpServers"),
        ("codex", ".codex/config.toml", "mcp_servers"),
        ("cursor", ".cursor/mcp.json", "mcpServers"),
        ("gemini", ".gemini/settings.json", "mcpServers"),
        ("agy", ".gemini/config/mcp_config.json", "mcpServers"),
        ("opencode", ".config/opencode/opencode.json", "mcp"),
        ("kimi", ".kimi-code/mcp.json", "mcpServers"),
        ("qwen", ".qwen/settings.json", "mcpServers"),
    ] {
        let file = home.join(relative);
        if !file.try_exists()? {
            continue;
        }
        let raw = text_file(&file, 2 << 20)?;
        let doc: Value = if relative.ends_with(".toml") {
            serde_json::to_value(
                toml::from_str::<toml::Value>(&raw)
                    .map_err(|_| anyhow::anyhow!("invalid agent configuration"))?,
            )?
        } else {
            serde_json::from_str(&raw).context("invalid agent configuration")?
        };
        if let Some(servers) = doc[field].as_object() {
            for (name, server) in servers {
                let key = format!("mcp:{origin}:{}", stable(name));
                let transport = if server["url"].is_string() {
                    if server["type"] == "sse" {
                        "sse"
                    } else {
                        "http"
                    }
                } else {
                    "stdio"
                };
                let row = json!({"Kind":"mcp","Name":name,"Origin":origin,"Path":file,"ID":key,"Summary":transport});
                ensure!(
                    found.insert(key, (row, server.clone())).is_none(),
                    "ambiguous connector id"
                );
            }
        }
    }
    for (origin, sub) in [
        ("claude", ".claude/skills"),
        ("codex", ".codex/skills"),
        ("cursor", ".cursor/skills"),
        ("agy", ".gemini/config/skills"),
        ("agy", ".gemini/antigravity-cli/builtin/skills"),
        ("qwen", ".qwen/skills"),
        ("agents", ".agents/skills"),
    ] {
        let mut paths = Vec::new();
        documents(&home.join(sub), 6, &mut paths)?;
        for path in paths {
            let row = doc_row(&path, origin)?;
            found.insert(s(&row, "ID").to_owned(), (row, Value::Null));
        }
    }
    for (origin, sub) in [
        ("claude", ".claude/CLAUDE.md"),
        ("codex", ".codex/AGENTS.md"),
        ("opencode", ".config/opencode/AGENTS.md"),
    ] {
        let path = home.join(sub);
        if path.symlink_metadata().is_ok_and(|m| m.is_file()) {
            let name = path.file_name().context("invalid rule")?.to_string_lossy();
            let key = format!("rule:{origin}:{}", stable(&name));
            let row = json!({"ID":key,"Kind":"rule","Name":name,"Origin":origin,"Path":path});
            found.insert(key, (row, Value::Null));
        }
    }
    Ok(found)
}
fn connector(source: &Value, server: &Value) -> Result<Value> {
    let name = required(source, "Name")?;
    let account = stable(name);
    let mut row = json!({"id":source["ID"],"origin":source["Origin"],"path":source["Path"],"name":name,
        "transport":source["Summary"],"enabled":server["disabled"]!=true&&server["enabled"]!=false});
    if source["Summary"] == "stdio" {
        let argv = items(&server["command"]);
        let program = server["command"]
            .as_str()
            .or_else(|| argv.first().and_then(Value::as_str))
            .context("missing command")?;
        ensure!(
            redact(program) == program && !program.contains(['\n', '\r']),
            "unsafe connector executable"
        );
        row["command"] = json!(program);
        let mut args = vec![];
        for (index, arg) in argv
            .iter()
            .skip(1)
            .chain(items(&server["args"]))
            .enumerate()
        {
            let arg = arg.as_str().context("invalid connector argument")?;
            if redact(arg) != arg
                || args.last().is_some_and(|prev: &String| {
                    matches!(
                        prev.as_str(),
                        "--token" | "--api-key" | "--password" | "--secret"
                    )
                })
            {
                catalog::secret(&format!("mcp/{account}/arg/{index}"), Some(arg))?;
                args.push("[redacted]".into());
            } else {
                args.push(arg.to_owned());
            }
        }
        row["args"] = json!(args);
    } else {
        let url = reqwest::Url::parse(required(server, "url")?)?;
        ensure!(
            matches!(url.scheme(), "http" | "https")
                && url.username().is_empty()
                && url.password().is_none()
                && url.query().is_none()
                && url.fragment().is_none(),
            "connector credentials belong in the Keychain"
        );
        row["url"] = json!(url.as_str());
    }
    for (field, prefix) in [("env", ""), ("headers", "header/")] {
        let mut keys = vec![];
        if let Some(values) = server[field].as_object() {
            for (k, v) in values {
                let value = v.as_str().context("invalid connector setting")?;
                catalog::secret(&format!("mcp/{account}/{prefix}{k}"), Some(value))?;
                keys.push(k);
            }
        }
        row[field] = json!(keys);
    }
    Ok(row)
}
impl Runtime {
    pub(super) fn load_libraries(&self) -> Result<()> {
        let memory = self.dir().join("memory");
        private_dir(&memory)?;
        private_dir(&memory.join("default"))?;
        let mut names = vec![];
        for d in fs::read_dir(&memory)? {
            let d = d?;
            let key = d.file_name().to_string_lossy().into_owned();
            if d.file_type()?.is_dir() && valid_key(&key) {
                names.push(key);
            }
        }
        names.sort();
        let catalog = self.borrowed()?;
        let connections = items(&catalog["mcp"])
            .iter()
            .map(|r| {
                json!({"ID":r["id"],"Name":r["name"],"Transport":r["transport"],
            "Summary":r["transport"],"Enabled":r["enabled"]==true})
            })
            .collect::<Vec<_>>();
        let mut state = self.0.state.write();
        state["Libraries"] = json!(names);
        state["Connectors"] = json!(connections);
        drop(state);
        let mut paths = vec![];
        documents(&self.dir().join("skills"), 4, &mut paths)?;
        for path in paths {
            if let Ok(mut row) = doc_row(&path, "orb") {
                row["Kind"] = json!("document");
                row["Description"] = row["Summary"].clone();
                row["Status"] = json!("ready");
                self.store().save_skill(&row)?;
            }
        }
        Ok(())
    }
    fn borrowed(&self) -> Result<Value> {
        let mut data = read_json(&self.dir().join("borrowed.json"), json!({}))?;
        ensure!(data.is_object(), "invalid registration catalog");
        for field in ["mcp", "skills", "rules"] {
            if data[field].is_null() {
                data[field] = json!([]);
            }
            ensure!(data[field].is_array(), "invalid borrowed catalog");
        }
        Ok(data)
    }
    pub(super) async fn knowledge(&self, method: &str, args: &Value) -> Result<()> {
        if method == "learn" {
            let target = required(args, "text")?;
            let agents = self.0.agents.snapshot();
            let author = items(&agents)
                .iter()
                .find(|a| a["Enabled"] == true && a["Availability"] == "ready")
                .context("no enabled agent is available to author the skill")?;
            let folder = self.dir().join("skills");
            private_dir(&folder)?;
            let key = id();
            let root = folder.join(&key);
            private_dir(&root)?;
            let prompt = format!(
                "Author a reusable, documented Orb skill in SKILL.md in this directory for the following user request. Include front matter with name and description. Work only in this directory. Never save credentials or user-specific answers. Do not run the skill. Request follows.\n{target}"
            );
            let sid = self
                .open_session(
                    &json!({"Agent":author["ID"],"Cwd":root,"Title":target,"Prompt":prompt}),
                    "you",
                )
                .await?;
            let mut row = json!({"ID":key,"Name":target,"Target":target,"Kind":"document","Status":"learning","CreatedAt":now(),"Path":root.join("SKILL.md")});
            self.store().save_skill(&row)?;
            let rt = self.clone();
            self.0.jobs.spawn(async move{
                let mut changes=rt.subscribe();
                loop{
                    let Ok(status)=rt.session(&sid) else{break};
                    if matches!(s(&status,"Status"),"closed"|"idle"|"failed"){
                        match doc_row(&root.join("SKILL.md"),"orb"){
                            Ok(doc) if status["StopReason"]=="end_turn"=>{
                                let _=rt.store().delete_skill(&key);
                                row["ID"]=doc["ID"].clone();row["Name"]=doc["Name"].clone();row["Description"]=doc["Summary"].clone();
                                row["Status"]=json!("ready");
                            }
                            _=>{row["Status"]=json!("failed");row["Problem"]=json!("No skill document was confirmed.");}
                        }
                        let _=rt.store().save_skill(&row);rt.changed();break;
                    }
                    tokio::select!{_=rt.0.stop.cancelled()=>break,r=changes.changed()=>if r.is_err(){break;}}
                }
            });
            return Ok(());
        }
        let _guard = self.0.activity.lock();
        let mut data = self.borrowed()?;
        let path = self.dir().join("borrowed.json");
        if method == "removeConnector" {
            let key = required(args, "id")?;
            let list = data["mcp"].as_array_mut().context("invalid registration")?;
            let n = list.len();
            list.retain(|r| r["id"] != key);
            ensure!(list.len() != n, "unknown connector");
            write_json(&path, &data)?;
            return self.load_libraries();
        }
        let home = PathBuf::from(std::env::var_os("HOME").context("missing home")?);
        let mut found = collect(&home)?;
        if method == "borrow" {
            let selected = args["ids"].as_array().context("missing selection")?;
            let prior = self.0.state.read()["Borrowables"].clone();
            for item in selected {
                let id = item.as_str().context("invalid selection")?;
                let (row, _) = found.get(id).context("selection is no longer available")?;
                let before = by_id(&prior, id)?;
                ensure!(
                    before["Path"] == row["Path"] && before["Name"] == row["Name"],
                    "configuration changed, scan again"
                );
            }
            for item in selected {
                let (row, server) = &found[item.as_str().context("invalid selection")?];
                let field = match s(row, "Kind") {
                    "skill" => "skills",
                    "rule" => "rules",
                    _ => "mcp",
                };
                let entry = if field == "mcp" {
                    connector(row, server)?
                } else {
                    json!({"id":row["ID"],"name":row["Name"],"origin":row["Origin"],"path":row["Path"]})
                };
                let list = data[field].as_array_mut().context("invalid registration")?;
                list.retain(|old| old["id"] != *item);
                list.push(entry);
                if field == "skills" {
                    self.store().save_skill(&json!({"ID":item,"Name":row["Name"],"Kind":"borrowed","Origin":row["Origin"],
                        "Path":row["Path"],"Description":row["Summary"],"Status":"ready","CreatedAt":now()}))?;
                }
            }
            write_json(&path, &data)?;
            self.load_libraries()?;
        }
        for (key, (row, _)) in &mut found {
            row["Borrowed"] = json!(
                ["mcp", "skills", "rules"]
                    .into_iter()
                    .flat_map(|f| items(&data[f]))
                    .any(|x| x["id"] == *key)
            );
        }
        self.0.state.write()["Borrowables"] =
            json!(found.into_values().map(|(r, _)| r).collect::<Vec<_>>());
        Ok(())
    }
    pub(super) fn skill_read(&self, name: &str, args: &Value) -> Result<Value> {
        let st = self.store().snapshot()?;
        let skills = items(&st["Skills"]).iter().filter(|row| {
            row["Status"] == "ready" && matches!(s(row, "Kind"), "document" | "borrowed")
        });
        if name == "list_skills" {
            return Ok(json!({"names":skills.map(|r|s(r,"Name")).collect::<Vec<_>>()}));
        }
        let title = required(args, "name")?;
        let matches = skills
            .filter(|row| row["Name"] == title)
            .collect::<Vec<_>>();
        ensure!(matches.len() == 1, "skill name is absent or ambiguous");
        let path = PathBuf::from(required(matches[0], "Path")?);
        let root = if path.is_dir() {
            path
        } else {
            path.parent().context("invalid skill path")?.to_owned()
        };
        let relative = if s(args, "file").is_empty() {
            "SKILL.md"
        } else {
            required(args, "file")?
        };
        let mut file = root.clone();
        for component in Path::new(relative).components() {
            let std::path::Component::Normal(segment) = component else {
                bail!("expected a skill-relative path")
            };
            file.push(segment);
            ensure!(!file.symlink_metadata()?.is_symlink(), "invalid skill path");
        }
        ensure!(
            file.canonicalize()?.starts_with(root.canonicalize()?),
            "outside skill"
        );
        Ok(json!({"text":text_file(&file,128000)?}))
    }
}
