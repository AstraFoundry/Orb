//! Map common Agent Skills, Claude Code, and Gemini CLI layouts onto the
//! same checked manifest. No edits to the source folder or shell evaluation.
use super::*;
use std::collections::BTreeSet;

fn slug(name: &str) -> String {
    name.to_ascii_lowercase()
        .split(|c: char| !c.is_ascii_alphanumeric())
        .filter(|part| !part.is_empty())
        .collect::<Vec<_>>()
        .join("-")
        .chars()
        .take(48)
        .collect()
}

fn frontmatter<'a>(text: &'a str, key: &str) -> &'a str {
    text.lines()
        .skip(1)
        .take_while(|line| line.trim() != "---")
        .filter_map(|line| line.split_once(':'))
        .find_map(|(k, v)| (k.trim() == key).then(|| v.trim().trim_matches(['\'', '"'])))
        .unwrap_or_default()
}

fn skills(root: &Path, dir: &Path, out: &mut Vec<String>) -> Result<()> {
    for entry in fs::read_dir(dir)? {
        let entry = entry?;
        let path = entry.path();
        if entry.file_type()?.is_dir() {
            if !matches!(
                entry.file_name().to_str(),
                Some(".git" | "node_modules" | ".claude-plugin")
            ) {
                skills(root, &path, out)?;
            }
        } else if entry.file_name() == "SKILL.md" {
            let dir = dir
                .strip_prefix(root)?
                .to_str()
                .context("Invalid skill path.")?;
            out.push(if dir.is_empty() {
                ".".into()
            } else {
                dir.into()
            });
        }
    }
    Ok(())
}

fn read_object(root: &Path, file: &str) -> Result<Value> {
    let parsed: Value = serde_json::from_str(&disk::read(root, file.trim_start_matches("./"))?)?;
    ensure!(parsed.is_object(), "Expected a JSON object.");
    Ok(parsed)
}

fn rewrite(value: &str) -> String {
    value
        .trim()
        .trim_matches(['\'', '"'])
        .replace("${CLAUDE_PLUGIN_ROOT}", ".")
        .replace("${extensionPath}", ".")
        .replace("${/}", "/")
        .trim_start_matches("./")
        .to_owned()
}

fn servers(input: &Value, grants: &mut BTreeSet<String>, out: &mut Vec<Value>) -> Result<()> {
    let group = input.get("mcpServers").unwrap_or(input);
    for (name, record) in group.as_object().context("Invalid imported connectors.")? {
        let id = slug(name);
        ensure!(
            record.get("headers").is_none(),
            "Configure connector secrets through Keychain."
        );
        let cmd = s(record, "command");
        let mut connector = json!({"id":id});
        if !cmd.is_empty() {
            grants.insert("exec".into());
            connector["command"] = rewrite(cmd).into();
            connector["args"] = json!(
                list(&record["args"])
                    .iter()
                    .filter_map(Value::as_str)
                    .map(rewrite)
                    .collect::<Vec<_>>()
            );
            if let Some(env) = record["env"].as_object() {
                for (k, v) in env {
                    connector["env"][k] =
                        rewrite(v.as_str().context("Invalid environment variable.")?).into();
                }
            }
        } else {
            let raw = record["url"]
                .as_str()
                .or(record["httpUrl"].as_str())
                .context("Missing connector address.")?;
            let url = reqwest::Url::parse(raw)?;
            grants.insert(format!(
                "network:{}",
                url.host_str().context("Missing connector host.")?
            ));
            connector["url"] = raw.into();
        }
        out.push(connector);
    }
    Ok(())
}

fn hooks(input: &Value, out: &mut Vec<Value>) -> Result<()> {
    for (event, groups) in input
        .get("hooks")
        .unwrap_or(input)
        .as_object()
        .context("Invalid imported hooks.")?
    {
        let name = match event.as_str() {
            "PreToolUse" => "tool.before",
            "PostToolUse" => "tool.after",
            "UserPromptSubmit" => "turn.user",
            "SessionStart" => "session.start",
            "Stop" => "turn.done",
            _ => bail!("Unsupported imported hook."),
        };
        for group in list(groups) {
            for hook in list(&group["hooks"]) {
                ensure!(
                    hook["type"] == "command",
                    "Only command hooks are supported."
                );
                out.push(json!({"event":name,"match":s(group,"matcher"),"command":rewrite(s(hook,"command"))}));
            }
        }
    }
    Ok(())
}

pub(super) fn import(root: &Path) -> Result<tempfile::TempDir> {
    // The copier checks file types, depth, total bytes and file count first.
    let temp = tempfile::tempdir()?;
    let copy = temp.path();
    ensure!(!copy.starts_with(root), "Invalid source.");
    disk::tree(root, Some(copy))?;
    let mut folders = vec![];
    skills(copy, copy, &mut folders)?;
    folders.sort();
    let mut grants = BTreeSet::new();
    let mut connections = vec![];
    let mut actions = vec![];
    let mut prompts = vec![];
    let claude = copy.join(".claude-plugin/plugin.json").exists();
    let gemini = copy.join("gemini-extension.json").exists();
    let (id, name, description, version) = if claude || gemini {
        let m = read_object(
            copy,
            if claude {
                ".claude-plugin/plugin.json"
            } else {
                "gemini-extension.json"
            },
        )?;
        let id = slug(s(&m, "name"));
        let name = m["displayName"].as_str().unwrap_or(&id).to_owned();
        let mut version = s(&m, "version");
        if semver::Version::parse(version).is_err() {
            version = "0.0.0";
        }
        if let Some(servers_json) = m.get("mcpServers") {
            let entries = if servers_json.is_array() {
                list(servers_json)
            } else {
                std::slice::from_ref(servers_json)
            };
            for value in entries {
                let value = if let Some(file) = value.as_str() {
                    read_object(copy, file)?
                } else {
                    value.clone()
                };
                servers(&value, &mut grants, &mut connections)?;
            }
        }
        if claude {
            if copy.join(".mcp.json").is_file() && m.get("mcpServers").is_none() {
                servers(
                    &read_object(copy, ".mcp.json")?,
                    &mut grants,
                    &mut connections,
                )?;
            }
            if let Some(entry) = m.get("hooks") {
                let obj = if let Some(file) = entry.as_str() {
                    read_object(copy, file)?
                } else {
                    entry.clone()
                };
                hooks(&obj, &mut actions)?;
            } else if copy.join("hooks/hooks.json").is_file() {
                hooks(&read_object(copy, "hooks/hooks.json")?, &mut actions)?;
            }
            if !actions.is_empty() {
                grants.insert("exec".to_owned());
            }
        } else {
            ensure!(
                m.get("excludeTools").is_none(),
                "Import does not support Gemini tool exclusions."
            );
            let context = s(&m, "contextFileName");
            if !context.is_empty() || copy.join("GEMINI.md").is_file() {
                grants.insert("harness".to_owned());
                prompts.push(json!({"slot":"agent.main","file":if context.is_empty(){"GEMINI.md".into()}else{rewrite(context)}}));
            }
        }
        (
            id,
            name,
            s(&m, "description").to_owned(),
            version.to_owned(),
        )
    } else {
        let folder = folders.first().context("Unrecognized plugin folder.")?;
        let file = if folder == "." {
            "SKILL.md".into()
        } else {
            format!("{folder}/SKILL.md")
        };
        let text = disk::read(copy, &file)?;
        let name = frontmatter(&text, "name");
        let id = if folders.len() > 1 {
            "imported-skills".to_owned()
        } else {
            slug(name)
        };
        let name = if folders.len() > 1 { &id } else { name };
        (
            id.clone(),
            name.to_owned(),
            frontmatter(&text, "description").to_owned(),
            "0.0.0".into(),
        )
    };
    ensure!(
        !(folders.is_empty() && actions.is_empty() && prompts.is_empty() && connections.is_empty()),
        "No supported plugin contents."
    );
    let description = if description.trim().is_empty() {
        "Imported plugin.".to_owned()
    } else {
        description
    };
    let manifest = json!({"spec":1,"id":id,"name":name.chars().take(40).collect::<String>(),"version":version,
        "description":description.chars().take(120).collect::<String>(),"permissions":grants,
        "contributes":{"skills":folders.into_iter().map(|path|json!({"path":path})).collect::<Vec<_>>(),
            "connectors":connections,"prompts":prompts,"hooks":actions}});
    fs::write(copy.join(disk::MANIFEST), serde_json::to_vec(&manifest)?)?;
    Ok(temp)
}
