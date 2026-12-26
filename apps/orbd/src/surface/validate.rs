//! LiteXML vocabulary and evidence checks from core/surface/validator.go.
use super::*;
#[derive(Debug)]
pub struct Issues(pub Vec<Value>);
impl std::fmt::Display for Issues {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("orb-check rejected the surface")
    }
}
impl std::error::Error for Issues {}
pub fn evidence(db: &Connection, sid: &str, first: i64, last: i64) -> Result<bool> {
    if sid.trim() != sid || sid.is_empty() || first < 0 || first > last {
        return Ok(false);
    }
    Ok(db.query_row("SELECT EXISTS(
        SELECT 1 FROM entries WHERE session_id=?1 AND (?3=0 OR seq BETWEEN ?2 AND ?3)
        UNION ALL SELECT 1 FROM branch_entries WHERE session_id=?1 AND (?3=0 OR seq BETWEEN ?2 AND ?3)
        UNION ALL SELECT 1 FROM context_records WHERE session_id=?1 AND (?3=0 OR entry_end>=?2 AND entry_start<=?3 AND entry_end>0)
        UNION ALL SELECT 1 FROM gateway_sessions WHERE ?3=0 AND id=?1 AND owner='local')",params![sid,first,last],|r|r.get(0))?)
}
fn in_list(value: &str, list: &str) -> bool {
    list.split_ascii_whitespace().any(|s| s == value)
}
fn allowed(parent: &str, child: &str) -> bool {
    let body = in_list(
        child,
        "section p ul ol table codeblock mermaid chart diff img dynamic widget alert details steps ask evidence ref",
    );
    let inline = in_list(child, "b i u s code a br evidence ref ask");
    match parent {
        "goal" | "post" => body || matches!(child, "headline" | "why" | "takeaways"),
        "takeaways" | "ul" | "ol" => child == "li",
        "table" => child == "tr",
        "tr" => matches!(child, "th" | "td"),
        "steps" => child == "step",
        "ask" => child == "option",
        "headline" | "why" | "p" | "option" | "b" | "i" | "u" | "s" | "a" => {
            inline && (parent != "option" || child != "ask")
        }
        "section" | "li" | "th" | "td" | "alert" | "details" | "step" => body || inline,
        "evidence" => child == "ref",
        _ => false,
    }
}
fn attrs(tag: &str, a: &Value) -> bool {
    let keys = match tag {
        "goal" => "version id status status-detail",
        "post" => "version id topic goal kind rank",
        "step" | "section" => "title",
        "codeblock" => "lang",
        "diff" => "src branch added removed files worktree",
        "img" => "src alt",
        "dynamic" => "src title",
        "widget" => "plugin name",
        "alert" => "type",
        "details" => "summary open",
        "ask" => "recommend",
        "option" => "value",
        "evidence" | "ref" => "goal session seq files",
        "a" => "href",
        _ => "",
    };
    a.as_object()
        .is_none_or(|o| o.keys().all(|k| in_list(k, keys)))
}
fn chart(raw: &str) -> bool {
    let Ok(v) = serde_json::from_str::<Value>(raw) else {
        return false;
    };
    let x = s(&v, "x");
    if v["version"] != 1
        || !in_list(s(&v, "type"), "line bar area scatter pie")
        || x.trim().is_empty()
        || items(&v["series"]).is_empty()
        || items(&v["data"]).is_empty()
    {
        return false;
    }
    let mut keys = HashSet::new();
    for row in items(&v["series"]) {
        let k = s(row, "key");
        if k.trim().is_empty() || k == x || !keys.insert(k) {
            return false;
        }
    }
    items(&v["data"]).iter().all(|row| {
        (row[x].is_number() || row[x].is_string()) && keys.iter().all(|k| row[*k].is_number())
    })
}
fn mermaid(raw: &str) -> bool {
    use std::sync::LazyLock;
    static DIRECTIVE: LazyLock<regex::Regex> =
        LazyLock::new(|| regex::Regex::new(r"(?mi)^\s*(?:%%\{|---\s*$|click\s|link\s)").unwrap());
    static EDGE: LazyLock<regex::Regex> =
        LazyLock::new(|| regex::Regex::new(r"(?:--[-.>]*|==[=>]*|\.-?[.>]+)$").unwrap());
    let mut lines = raw.trim().lines();
    let header = lines
        .next()
        .unwrap_or("")
        .split_whitespace()
        .collect::<Vec<_>>();
    let Some(&tag) = header.first() else {
        return false;
    };
    if !in_list(
        tag,
        "flowchart graph sequenceDiagram classDiagram stateDiagram stateDiagram-v2 erDiagram gantt pie journey gitGraph mindmap timeline",
    ) || DIRECTIVE.is_match(raw)
    {
        return false;
    }
    let flow = matches!(tag, "graph" | "flowchart");
    if flow && (header.len() != 2 || !in_list(header[1], "TB TD BT RL LR")) {
        return false;
    }
    let mut depth = 0;
    let mut any = false;
    for line in lines
        .map(str::trim)
        .filter(|l| !l.is_empty() && !l.starts_with("%%"))
    {
        any = true;
        let first = line.split_whitespace().next().unwrap_or("");
        if flow && first == "subgraph"
            || tag == "sequenceDiagram" && in_list(first, "loop alt opt par critical break rect")
        {
            depth += 1;
        }
        if line == "end" {
            depth -= 1;
        }
        if depth < 0 || flow && EDGE.is_match(line) {
            return false;
        }
        let mut stack = vec![];
        let (mut escaped, mut quoted) = (false, false);
        for ch in line.chars() {
            if escaped {
                escaped = false;
                continue;
            }
            if quoted && ch == '\\' {
                escaped = true;
                continue;
            }
            if ch == '"' {
                quoted = !quoted;
                continue;
            }
            if quoted {
                continue;
            }
            match ch {
                '[' => stack.push(']'),
                '(' => stack.push(')'),
                ')' | ']' if stack.pop() != Some(ch) => return false,
                _ => (),
            }
        }
        if quoted || !stack.is_empty() {
            return false;
        }
    }
    depth == 0 && any
}
fn content(db: &Connection, dir: Option<&Dir>, b: &Value) -> Result<bool> {
    let a = &b["attrs"];
    Ok(match s(b, "tag") {
        "ask" => {
            let id = s(b, "id");
            let mut values = HashSet::new();
            id.split('-').all(|part| {
                !part.is_empty()
                    && part
                        .bytes()
                        .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit())
            }) && s(b, "text").trim().is_empty()
                && !items(&b["children"]).is_empty()
                && items(&b["children"]).iter().all(|o| {
                    let v = s(&o["attrs"], "value");
                    o["tag"] == "option"
                        && !v.is_empty()
                        && v == v.trim()
                        && values.insert(v)
                        && !xml::plain(o).trim().is_empty()
                        && s(o, "tail").trim().is_empty()
                })
                && (a.get("recommend").is_none() || values.contains(s(a, "recommend")))
        }
        "chart" => chart(s(b, "text")),
        "mermaid" => mermaid(s(b, "text")),
        "widget" => false, // No declared plugin schema is available in this view.
        "evidence" if s(a, "session").is_empty() && !items(&b["children"]).is_empty() => true,
        "evidence" | "ref" => {
            let seq = s(a, "seq");
            let (l, r) = seq.split_once('-').unwrap_or((seq, seq));
            match (l.parse(), r.parse()) {
                (Ok(l), Ok(r)) => evidence(db, s(a, "session"), l, r)?,
                _ => false,
            }
        }
        "diff" if s(a, "src").is_empty() => true,
        "diff" | "img" | "dynamic" => {
            let Some(path) = s(a, "src").strip_prefix("assets/") else {
                return Ok(false);
            };
            let Some(data) =
                dir.and_then(|dir| dir.asset(&path.split('/').collect::<Vec<_>>()).ok())
            else {
                return Ok(false);
            };
            b["tag"] != "dynamic"
                || ([".html", ".htm"]
                    .iter()
                    .any(|ext| path.to_ascii_lowercase().ends_with(ext))
                    && html(&data).is_ok())
        }
        "a" => {
            let href = s(a, "href");
            !href.contains('\\')
                && !href.chars().any(char::is_control)
                && ((href.starts_with('#') && href.len() > 1)
                    || reqwest::Url::parse(href).is_ok_and(|u| {
                        matches!(u.scheme(), "http" | "https")
                            && u.host_str().is_some()
                            && u.username().is_empty()
                            && u.password().is_none()
                    }))
        }
        _ => true,
    })
}
fn visit(
    db: &Connection,
    dir: Option<&Dir>,
    issues: &mut Vec<Value>,
    parent: &str,
    blocks: &Value,
) -> Result<()> {
    for b in items(blocks) {
        let tag = s(b, "tag");
        let id = s(b, "id");
        if !allowed(parent, tag) {
            issues.push(
                json!({"blockId":id,"message":format!("Unsupported {tag} item inside {parent}.")}),
            );
        } else if !attrs(tag, &b["attrs"]) {
            issues.push(json!({"blockId":id,"message":format!("Unsupported attribute on {tag}.")}));
        } else if id.is_empty()
            || id.len() > 128
            || !id
                .bytes()
                .all(|x| x.is_ascii_alphanumeric() || matches!(x, b'_' | b'-'))
        {
            issues.push(json!({"blockId":id,"message":"Use a unique stable block ID."}));
        } else if !content(db, dir, b)? {
            issues.push(json!({"blockId":id,"message":format!("Check {tag} content, referenced assets or recorded evidence.")}));
        }
        visit(db, dir, issues, tag, &b["children"])?;
    }
    Ok(())
}
pub fn document(db: &Connection, dir: Option<&Dir>, doc: &Value) -> Result<()> {
    let mut issues = vec![];
    let a = &doc["attrs"];
    if !attrs(s(doc, "kind"), a)
        || !matches!(s(a, "version"), "" | "1")
        || !matches!(
            s(a, "status"),
            "" | "active" | "completed" | "waiting-external" | "archived" | "needs-you"
        )
    {
        issues.push(json!({"message":"Check root attributes and use LiteXML version 1."}));
    }
    if items(&doc["blocks"])
        .iter()
        .filter(|b| b["tag"] == "headline" && !xml::plain(b).trim().is_empty())
        .count()
        != 1
    {
        issues.push(json!({"message":"Include one nonempty headline at the root."}));
    }
    visit(db, dir, &mut issues, s(doc, "kind"), &doc["blocks"])?;
    ensure!(issues.is_empty(), Issues(issues));
    Ok(())
}
