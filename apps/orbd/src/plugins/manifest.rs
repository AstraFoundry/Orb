//! Static checks from Orb Plugin Spec v1. Files and declarations are checked
//! before asking for permission, with no hooks, network or model execution.
use super::*;
use semver::{Version, VersionReq};
use std::{collections::HashSet, os::unix::fs::PermissionsExt};

const GROUPS: &[(&str, &str)] = &[
    ("skills", "path"),
    ("connectors", "id"),
    ("prompts", "slot"),
    ("patches", "plugin"),
    ("hooks", "event"),
    ("triggers", "id"),
    ("agents", "id"),
    ("context", "id"),
    ("intents", "phrases"),
    ("cards", "id"),
    ("pages", "id"),
    ("blocks", "name"),
    ("tools", "name"),
    ("themes", "id"),
    ("evals", "file"),
];
pub(super) fn valid_name(x: &str) -> bool {
    !x.is_empty()
        && x.len() <= 48
        && !x.starts_with('-')
        && x.bytes()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
}

pub(super) fn budget(slot: &str) -> Result<usize> {
    Ok(match slot {
        "voice.persona" => 600,
        "voice.instructions" => 1600,
        "agent.main" => 3000,
        "agent.worker" | "surface.writing" => 2000,
        "memory.consolidate" => 800,
        _ => bail!("Unknown prompt slot."),
    })
}

pub(super) fn check(dir: &Path, expected: Option<&str>) -> Result<Package> {
    let m: Value = serde_json::from_str(&disk::read(dir, disk::MANIFEST)?)
        .context("Invalid plugin manifest.")?;
    let id = s(&m, "id");
    ensure!(
        valid_id(id) && expected.is_none_or(|wanted| id == wanted),
        "Invalid or changed plugin ID."
    );
    ensure!(m["spec"] == 1, "Unsupported plugin spec.");
    ensure!(
        m.as_object()
            .context("Expected plugin fields.")?
            .keys()
            .all(|key| matches!(
                key.as_str(),
                "spec"
                    | "name"
                    | "id"
                    | "description"
                    | "author"
                    | "version"
                    | "icon"
                    | "engines"
                    | "requires"
                    | "settings"
                    | "permissions"
                    | "contributes"
            )),
        "Unknown manifest key."
    );
    ensure!(
        (1..=40).contains(&s(&m, "name").trim().chars().count())
            && (1..=120).contains(&s(&m, "description").trim().chars().count())
            && s(&m, "author").chars().count() <= 200,
        "Invalid plugin name or description."
    );
    Version::parse(s(&m, "version")).context("Invalid plugin version.")?;
    if let Some(range) = m["engines"]["orb"].as_str() {
        ensure!(
            VersionReq::parse(range)?.matches(&Version::new(1, 0, 0)),
            "Incompatible Orb version."
        );
    }
    let mut pkg = Package {
        dir: dir.to_owned(),
        ..Package::default()
    };
    if m["settings"].is_object() {
        catalog::values(&m["settings"], &Value::Null, &Value::Null)?;
    } else {
        ensure!(m["settings"].is_null(), "Invalid settings schema.");
    }
    for key in ["permissions", "requires"] {
        ensure!(
            m.get(key)
                .is_none_or(|v| v.is_array() && list(v).iter().all(Value::is_string)),
            "Expected a list of strings."
        );
    }
    let mut dependencies = HashSet::new();
    for entry in list(&m["requires"]) {
        let mut parts = entry
            .as_str()
            .context("Invalid requirement.")?
            .splitn(2, '@');
        let dep = parts.next().unwrap_or_default();
        ensure!(
            dep != id && (valid_id(dep) || catalog::builtin(dep)) && dependencies.insert(dep),
            "Invalid or duplicate requirement."
        );
        if let Some(range) = parts.next() {
            VersionReq::parse(range)?;
        }
    }
    if dir.join("locales/zh-Hans.json").try_exists()? {
        pkg.zh = serde_json::from_str(&disk::read(dir, "locales/zh-Hans.json")?)
            .context("Invalid plugin locale.")?;
    }
    let mut declared = HashSet::new();
    for permission in list(&m["permissions"]) {
        let value = permission.as_str().context("Invalid permission.")?;
        if declared.insert(value) {
            pkg.permissions.push(catalog::permission(value, false)?);
        }
    }
    let contributes = &m["contributes"];
    if !contributes.is_null() {
        for (key, entries) in contributes.as_object().context("Expected contributions.")? {
            ensure!(
                GROUPS.iter().any(|(group, _)| key == group) && entries.is_array(),
                "Unknown or invalid contribution group."
            );
        }
    }
    let mut identifiers = HashSet::new();
    for &(group, field) in GROUPS {
        for item in list(&contributes[group]) {
            check_fields(group, item)?;
            let key = s(item, field);
            ensure!(
                item.is_object() && (!key.is_empty() || group == "intents"),
                "Incomplete {group} contribution."
            );
            if matches!(
                group,
                "cards"
                    | "pages"
                    | "blocks"
                    | "themes"
                    | "connectors"
                    | "agents"
                    | "triggers"
                    | "context"
            ) {
                ensure!(valid_name(key), "Invalid contribution ID.");
            }
            if !matches!(group, "intents" | "hooks" | "prompts" | "patches") {
                let namespace = if matches!(group, "cards" | "pages" | "blocks") {
                    "view"
                } else {
                    group
                };
                ensure!(
                    identifiers.insert((namespace, key)),
                    "Duplicate contribution ID."
                );
            }
            if matches!(group, "cards" | "pages" | "blocks" | "tools" | "themes") {
                ensure!(
                    declared.contains("window"),
                    "Window permission is required."
                );
            }
            match group {
                "prompts" => {
                    ensure!(
                        declared.contains("harness"),
                        "Prompt permissions are missing."
                    );
                    let text = disk::read(dir, s(item, "file"))?;
                    let replace = item["mode"] == "replace";
                    ensure!(
                        !text.trim().is_empty()
                            && (s(item, "mode").is_empty() || replace && key == "voice.persona"),
                        "Invalid prompt mode."
                    );
                    let body = format!("## {}\n{}", s(&m, "name"), text.trim_end());
                    ensure!(
                        body.chars().count() <= budget(key)?,
                        "Prompt slot exceeds budget."
                    );
                    pkg.prompts.push((key.to_owned(), body, replace));
                }
                "patches" => {
                    ensure!(!catalog::protected(key), "Protected built-in plugin.");
                    ensure!(item["settings"].is_object(), "Invalid settings patch.");
                    if catalog::builtin(key) {
                        ensure!(declared.contains("harness"), "Missing harness permission.");
                        catalog::values(&catalog::schema(key), &Value::Null, &item["settings"])?;
                    } else {
                        ensure!(valid_id(key) && key != id, "Invalid patch target.");
                    }
                }
                "hooks" | "connectors" => {
                    let executable = s(item, "command");
                    if !executable.is_empty() {
                        ensure!(declared.contains("exec"), "Execution permission required.");
                        let binary = disk::file(dir, executable)?;
                        ensure!(
                            fs::metadata(binary)?.permissions().mode() & 0o111 != 0,
                            "Plugin command is not executable."
                        );
                    }
                    if group == "hooks" {
                        ensure!(
                            !executable.is_empty()
                                && matches!(
                                    key,
                                    "session.start"
                                        | "turn.user"
                                        | "turn.done"
                                        | "tool.before"
                                        | "tool.after"
                                        | "task.done"
                                        | "goal.opened"
                                        | "goal.done"
                                        | "feed.posted"
                                ),
                            "Invalid hook event."
                        );
                        if let Some(pattern) = item["match"].as_str() {
                            regex::Regex::new(pattern)?;
                        }
                    } else {
                        let url = s(item, "url");
                        ensure!(
                            url.is_empty() != executable.is_empty(),
                            "Choose one connector transport."
                        );
                        if !url.is_empty() {
                            let url = reqwest::Url::parse(url)?;
                            ensure!(
                                url.scheme() == "https"
                                    && url.username().is_empty()
                                    && url.password().is_none(),
                                "Connector needs HTTPS."
                            );
                            let host = url.host_str().context("Missing host.")?;
                            ensure!(
                                declared.contains(format!("network:{host}").as_str()),
                                "Missing connector network permission."
                            );
                        }
                        if !s(item, "secret").is_empty() {
                            ensure!(
                                declared
                                    .contains(format!("secrets:{}", s(item, "secret")).as_str()),
                                "Missing Keychain permission."
                            );
                        }
                    }
                }
                "cards" | "pages" | "blocks" => {
                    if group == "cards" {
                        ensure!(
                            matches!(s(item, "slot"), "home.board" | "plugin.detail"),
                            "Unknown card slot."
                        );
                    }
                    let web = s(item, "entry");
                    let mut view = json!({"plugin":id,"id":key,"title":s(item,"title"),"icon":s(item,"icon"),
                        "order":item["order"].as_i64().unwrap_or(0),"sidebar":item["sidebar"]==true,
                        "slot":match group{"cards"=>s(item,"slot"),"pages"=>"page",_=>"widget"}});
                    if !web.is_empty() {
                        ensure!(
                            group != "cards" && s(item, "view").is_empty(),
                            "Invalid web view."
                        );
                        let html = disk::read(dir, web)?;
                        web::validate_entry(&html)?;
                        pkg.entries.insert(web.into(), html);
                        view["entry"] = web.into();
                    } else {
                        ensure!(group != "blocks", "A widget needs an HTML entry.");
                        let file: Value = serde_json::from_str(&disk::read(dir, s(item, "view"))?)?;
                        ensure!(
                            (1..=80).contains(&s(&file, "title").chars().count()),
                            "A view needs a title."
                        );
                        for field in ["title", "icon"] {
                            if s(&view, field).is_empty() {
                                view[field] = s(&file, field).into();
                            }
                        }
                        let source = &file["source"];
                        match s(source, "kind") {
                            "static" => {
                                validate_tree(&file["tree"])?;
                                view["tree"] = file["tree"].clone();
                            }
                            "tool" | "model" => {
                                let model = source["kind"] == "model";
                                ensure!(
                                    !s(source, if model { "prompt" } else { "tool" })
                                        .trim()
                                        .is_empty(),
                                    "Invalid view source."
                                );
                                if let Some(every) = source["every"].as_str() {
                                    ensure!(
                                        period(every)? >= if model { 600 } else { 10 },
                                        "View refresh is too frequent."
                                    );
                                }
                                pkg.sources.insert(key.into(), source.clone());
                            }
                            _ => bail!("Unsupported view source."),
                        }
                    }
                    pkg.views.push(view);
                }
                "tools" => {
                    ensure!(
                        matches!(s(item, "risk"), "read" | "write" | "destructive")
                            && !s(item, "description").trim().is_empty(),
                        "Page tool needs a description and risk."
                    );
                    validate_action(&item["action"])?;
                }
                "themes" => {
                    let accent = s(item, "accent");
                    ensure!(
                        (accent.is_empty() && item["orb"].is_object())
                            || (accent.len() == 7
                                && accent.starts_with('#')
                                && accent[1..].bytes().all(|b| b.is_ascii_hexdigit())),
                        "Invalid theme accent."
                    );
                }
                "skills" => {
                    let path = if key == "." {
                        "SKILL.md".into()
                    } else {
                        format!("{key}/SKILL.md")
                    };
                    let text = disk::read(dir, &path)?;
                    ensure!(
                        text.starts_with("---") && text.chars().count() <= 100_000,
                        "Invalid skill file."
                    );
                }
                "evals" => {
                    // Validate schema only. A declaration never certifies a
                    // passing score or grants authority to a plugin.
                    let mut seen = HashSet::new();
                    for line in disk::read(dir, key)?
                        .lines()
                        .filter(|s| !s.trim().is_empty())
                    {
                        let case: Value = serde_json::from_str(line)?;
                        ensure!(
                            seen.len() < 60
                                && !s(&case, "id").is_empty()
                                && seen.insert(s(&case, "id").to_owned()),
                            "Invalid eval ID or count."
                        );
                        ensure!(
                            s(&case, "say").is_empty() != s(&case, "view").is_empty()
                                && case["expect"].as_object().is_some_and(|o| !o.is_empty()),
                            "Invalid eval declaration."
                        );
                    }
                }
                "agents" => {
                    disk::file(dir, s(item, "instructions"))?;
                }
                "intents" => validate_action(&item["action"])?,
                _ => {}
            }
            let kind = match group {
                "patches" => "patch",
                "context" => "context",
                _ => group.trim_end_matches('s'),
            };
            let name = [
                "title", "name", "id", "file", "event", "plugin", "path", "slot",
            ]
            .iter()
            .map(|k| s(item, k))
            .find(|v| !v.is_empty())
            .unwrap_or(kind);
            pkg.contributions
                .push(json!({"kind":kind,"id":key,"name":name,"target":s(item,"slot")}));
        }
    }
    pkg.manifest = m;
    Ok(pkg)
}

pub(super) fn period(text: &str) -> Result<u64> {
    let (amount, factor) = if let Some(x) = text.strip_suffix('s') {
        (x, 1)
    } else if let Some(x) = text.strip_suffix('m') {
        (x, 60)
    } else if let Some(x) = text.strip_suffix('h') {
        (x, 3600)
    } else {
        bail!("Invalid view refresh interval.")
    };
    amount
        .parse::<u64>()?
        .checked_mul(factor)
        .context("Invalid refresh interval.")
}

pub(super) fn validate_action(a: &Value) -> Result<()> {
    match s(a,"kind"){
        "open"=>ensure!(regex::Regex::new(r"^/(?:|feed|goals|triggers|models|plugins|settings)(?:/[A-Za-z0-9._-]{1,80})?$|^/x/[a-z0-9][a-z0-9.-]{0,63}/[a-z0-9][a-z0-9-]{0,47}$")?.is_match(s(a,"path")) && !s(a,"path").contains(".."),"Invalid local page."),
        "tool"=>ensure!(!s(a,"tool").is_empty() && (a["args"].is_null() || a["args"].is_object()),"Invalid plugin tool."),
        "say"=>ensure!(!s(a,"text").trim().is_empty(),"Empty message."),
        "set"=>ensure!(!s(a,"key").is_empty(),"Missing setting key."),
        "refresh"=>{},
        _=>bail!("Unsupported view action."),
    }
    Ok(())
}

pub(super) fn validate_tree(tree: &Value) -> Result<()> {
    fn visit(node: &Value, depth: usize, count: &mut usize) -> Result<()> {
        *count += 1;
        ensure!(
            *count <= 200 && depth <= 8,
            "View exceeds component limits."
        );
        let kind = s(node, "type");
        ensure!(
            matches!(
                s(node, "tone"),
                "" | "default"
                    | "muted"
                    | "faint"
                    | "accent"
                    | "success"
                    | "danger"
                    | "warning"
                    | "info"
            ),
            "Unknown view tone."
        );
        for field in [
            "title",
            "value",
            "trailing",
            "label",
            "placeholder",
            "text",
            "detail",
        ] {
            let cap = if matches!(field, "text" | "detail") {
                2000
            } else {
                120
            };
            ensure!(
                s(node, field).chars().count() <= cap,
                "Oversized view text."
            );
        }
        let children = list(&node["children"]);
        ensure!(
            children.is_empty() || matches!(kind, "stack" | "row" | "section" | "list"),
            "Unexpected child nodes."
        );
        match kind {
            "stack" | "row" | "divider" | "spacer" => {}
            "section" | "item" => ensure!(!s(node, "title").is_empty(), "Title required."),
            "text" | "markdown" | "badge" => {
                ensure!(!s(node, "text").trim().is_empty(), "Text required.")
            }
            "icon" => ensure!(valid_name(s(node, "icon")), "Invalid icon."),
            "stat" => ensure!(
                !s(node, "label").is_empty() && !s(node, "value").is_empty(),
                "Incomplete stat."
            ),
            "progress" => ensure!(
                node["progress"]
                    .as_f64()
                    .is_some_and(|x| (0.0..=1.0).contains(&x)),
                "Invalid progress."
            ),
            "list" => ensure!(
                children.iter().all(|v| v["type"] == "item"),
                "Expected list items."
            ),
            "image" => ensure!(
                regex::Regex::new(r"^data:image/(png|jpeg|webp|svg\+xml);base64,[a-zA-Z0-9+/=]+$")?
                    .is_match(s(node, "src")),
                "Expected an embedded image."
            ),
            "chart" => ensure!(node["chart"].is_object(), "Missing chart."),
            "time" => {
                chrono::DateTime::parse_from_rfc3339(s(node, "until"))?;
            }
            "button" | "toggle" | "select" | "field" => {
                ensure!(node["action"].is_object(), "Missing action.")
            }
            _ => bail!("Unknown view component."),
        }
        if node["action"].is_object() {
            validate_action(&node["action"])?;
        }
        for child in children {
            visit(child, depth + 1, count)?;
        }
        Ok(())
    }
    visit(tree, 1, &mut 0)
}

fn check_fields(group: &str, item: &Value) -> Result<()> {
    let fields = match group {
        "skills" => "path",
        "connectors" => "id command args env url secret",
        "prompts" => "slot file mode",
        "patches" => "plugin settings",
        "hooks" => "event match command timeout_ms",
        "triggers" => "id kind spec prompt",
        "agents" => "id name instructions tools model",
        "context" => "id tool every max_chars",
        "intents" => "phrases action",
        "cards" => "id slot view order",
        "pages" => "id title icon view entry sidebar",
        "blocks" => "name title entry props",
        "tools" => "name description risk parameters pages action",
        "themes" => "id name accent orb",
        "evals" => "file",
        _ => bail!("Unknown manifest contribution."),
    };
    for (key, v) in item.as_object().context("Invalid manifest entry.")? {
        ensure!(
            fields.split_whitespace().any(|k| k == key),
            "Unknown {group} field {key}."
        );
        let valid = match key.as_str() {
            "args" | "pages" | "phrases" => v.is_array() && list(v).iter().all(Value::is_string),
            "env" => v.as_object().is_some_and(|o| {
                o.iter()
                    .all(|(k, v)| !k.starts_with("ORB_") && v.is_string())
            }),
            "settings" | "action" | "props" | "parameters" | "orb" => v.is_object(),
            "order" | "timeout_ms" | "max_chars" => v.is_i64(),
            "sidebar" => v.is_boolean(),
            _ => v.is_string(),
        };
        ensure!(valid, "Invalid {group} field {key}.");
    }
    let label = |key| (1..=40).contains(&s(item, key).trim().chars().count());
    let tool = |name: &str| {
        name.len() <= 64
            && name.starts_with(|c: char| c.is_ascii_lowercase())
            && name
                .bytes()
                .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == b'_')
    };
    match group {
        "prompts" => ensure!(
            matches!(s(item, "mode"), "" | "replace"),
            "Invalid prompt mode."
        ),
        "patches" => ensure!(
            item["settings"]
                .as_object()
                .is_some_and(|obj| !obj.is_empty()),
            "Empty patch."
        ),
        "hooks" => {
            if let Some(ms) = item["timeout_ms"].as_u64() {
                let cap = if item["event"] == "turn.user" {
                    300
                } else {
                    10000
                };
                ensure!((100..=cap).contains(&ms), "Invalid hook timeout.");
            } else {
                ensure!(item.get("timeout_ms").is_none(), "Invalid hook timeout.");
            }
        }
        "connectors" => {
            let name = s(item, "secret");
            ensure!(
                name.is_empty()
                    || name.len() <= 128
                        && name.starts_with(|x: char| x.is_ascii_alphanumeric())
                        && name
                            .bytes()
                            .all(|c| c.is_ascii_alphanumeric() || matches!(c, b'.' | b'-' | b'_')),
                "Invalid plugin secret name."
            );
        }
        "triggers" => {
            let spec = s(item, "spec").trim();
            let valid = match s(item, "kind") {
                "cron" => spec.split_whitespace().count() == 5,
                "interval" => period(spec).is_ok_and(|value| value > 0),
                "once" => chrono::DateTime::parse_from_rfc3339(spec).is_ok(),
                "file_watch" | "webhook" => !spec.is_empty(),
                "url_watch" => reqwest::Url::parse(spec).is_ok_and(|u| {
                    u.scheme() == "https" && u.password().is_none() && u.username().is_empty()
                }),
                "session_finished" => matches!(
                    spec.split(':').next(),
                    Some("finished" | "waiting" | "failed")
                ),
                _ => false,
            };
            ensure!(
                valid && !s(item, "prompt").trim().is_empty(),
                "Invalid plugin trigger."
            );
        }
        "agents" => ensure!(
            label("name")
                && matches!(s(item, "tools"), "read-only" | "default")
                && s(item, "model").chars().count() <= 80,
            "Invalid worker preset."
        ),
        "context" => ensure!(
            tool(s(item, "tool"))
                && matches!(s(item, "every"), "turn" | "session")
                && item["max_chars"]
                    .as_u64()
                    .is_some_and(|n| (1..=1500).contains(&n)),
            "Invalid context source."
        ),
        "intents" => ensure!(
            list(&item["phrases"])
                .iter()
                .any(|v| v.as_str().is_some_and(|x| !x.trim().is_empty())),
            "Missing intent phrase."
        ),
        "pages" => ensure!(label("title"), "Invalid page title."),
        "blocks" => ensure!(
            label("title") && item["props"].is_object(),
            "Invalid widget."
        ),
        "tools" => ensure!(
            tool(s(item, "name"))
                && !list(&item["pages"]).is_empty()
                && list(&item["pages"]).iter().all(|p| p.as_str().is_some_and(
                    |path| path == "*" || path.starts_with('/') && !path.contains("..")
                )),
            "Invalid page tool."
        ),
        "themes" => ensure!(label("name"), "Invalid theme name."),
        _ => {}
    }
    Ok(())
}
