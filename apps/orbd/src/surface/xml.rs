//! LiteXML parsing. Mixed content uses text before children and a tail on
//! each child, preserving inline markup across status-only edits.
use super::*;
use quick_xml::{Reader, escape::unescape, events::Event};
use std::collections::HashSet;

fn append_text(stack: &mut [Value], t: &str) -> Result<()> {
    let Some(parent) = stack.last_mut() else {
        ensure!(t.trim().is_empty(), Invalid);
        return Ok(());
    };
    let (node, key) = if let Some(child) = parent
        .get_mut("children")
        .and_then(Value::as_array_mut)
        .and_then(|c| c.last_mut())
    {
        (child, "tail")
    } else {
        (parent, "text")
    };
    if let Value::String(s) = &mut node[key] {
        s.push_str(t)
    } else {
        node[key] = Value::String(t.into())
    }
    Ok(())
}
fn assign(nodes: &mut [Value], seen: &mut HashSet<String>, next: &mut usize) {
    for n in nodes {
        if s(n, "id").is_empty() && n["tag"] != "ask" {
            loop {
                *next += 1;
                let id = format!("b-{next}");
                if seen.insert(id.clone()) {
                    n["id"] = json!(id);
                    break;
                }
            }
        }
        if let Some(children) = n["children"].as_array_mut() {
            assign(children, seen, next)
        }
    }
}
pub fn parse(bytes: &[u8], kind: &str, id: &str) -> Result<Value> {
    parse_document(bytes, kind, id, true)
}
fn parse_document(bytes: &[u8], kind: &str, id: &str, fill: bool) -> Result<Value> {
    ensure!(
        bytes.len() <= files::MAX_XML && !bytes.contains(&0),
        Invalid
    );
    let mut reader = Reader::from_reader(bytes);
    reader.config_mut().expand_empty_elements = true;
    let mut stack = Vec::<Value>::new();
    let mut seen = HashSet::new();
    let mut doc = Value::Null;
    loop {
        match reader.read_event()? {
            Event::Start(e) => {
                ensure!(stack.len() < 64 && doc.is_null(), Invalid);
                let tag = std::str::from_utf8(e.name().as_ref())?.to_owned();
                ensure!(!tag.contains(':'), Invalid);
                let mut block = json!({"tag":tag,"id":""});
                for attr in e.attributes() {
                    let attr = attr?;
                    let name = std::str::from_utf8(attr.key.as_ref())?;
                    ensure!(!name.contains(':') && name != "xmlns", Invalid);
                    let value = attr.unescape_value()?.into_owned();
                    if name == "id" {
                        ensure!(!value.is_empty(), Invalid);
                        if !stack.is_empty() {
                            ensure!(seen.insert(value.clone()), Invalid);
                            block["id"] = json!(value);
                            continue;
                        }
                        ensure!(value == id, Invalid);
                    }
                    block["attrs"][name] = json!(value);
                }
                stack.push(block);
            }
            Event::Text(t) => append_text(&mut stack, &t.xml10_content()?)?,
            Event::CData(t) => append_text(&mut stack, &t.xml10_content()?)?,
            Event::GeneralRef(r) => {
                append_text(&mut stack, &unescape(&format!("&{};", r.decode()?))?)?
            }
            Event::Comment(_) => (),
            Event::End(_) => {
                let mut b = stack.pop().ok_or(Invalid)?;
                if let Some(parent) = stack.last_mut() {
                    if matches!(
                        s(&b, "tag"),
                        "section"
                            | "takeaways"
                            | "ul"
                            | "ol"
                            | "table"
                            | "tr"
                            | "steps"
                            | "ask"
                            | "details"
                            | "alert"
                    ) && !items(&b["children"]).iter().any(|c| {
                        matches!(
                            s(c, "tag"),
                            "a" | "code"
                                | "br"
                                | "u"
                                | "s"
                                | "b"
                                | "i"
                                | "evidence"
                                | "ref"
                                | "ask"
                        )
                    }) {
                        if s(&b, "text").trim().is_empty() {
                            remove(&mut b, "text")
                        }
                        if let Some(children) = b["children"].as_array_mut() {
                            for child in children {
                                if s(child, "tail").trim().is_empty() {
                                    remove(child, "tail")
                                }
                            }
                        }
                    }
                    array(parent, "children")?.push(b);
                } else {
                    ensure!(b["tag"] == kind && s(&b, "text").trim().is_empty(), Invalid);
                    let mut blocks = b["children"].take().as_array().cloned().unwrap_or_default();
                    for c in &mut blocks {
                        ensure!(s(c, "tail").trim().is_empty(), Invalid);
                        remove(c, "tail");
                    }
                    if fill {
                        assign(&mut blocks, &mut seen, &mut 0);
                    }
                    b["attrs"]["id"] = json!(id);
                    doc = json!({"kind":kind,"attrs":b["attrs"],"blocks":blocks});
                }
            }
            Event::Eof => break,
            _ => bail!(Invalid),
        }
    }
    ensure!(stack.is_empty() && !doc.is_null(), Invalid);
    Ok(doc)
}
fn encode_node(out: &mut String, node: &Value, root: bool) {
    let (tag, children) = if root {
        (s(node, "kind"), "blocks")
    } else {
        (s(node, "tag"), "children")
    };
    out.push('<');
    out.push_str(tag);
    let mut attrs = node["attrs"].as_object().cloned().unwrap_or_default();
    if !s(node, "id").is_empty() {
        attrs.insert("id".into(), node["id"].clone());
    }
    attrs.sort_keys();
    for (k, v) in attrs {
        out.push_str(&format!(
            " {k}=\"{}\"",
            escape(v.as_str().unwrap_or_default(), true)
        ));
    }
    out.push('>');
    out.push_str(&escape(s(node, "text"), false));
    for child in items(&node[children]) {
        encode_node(out, child, false)
    }
    out.push_str("</");
    out.push_str(tag);
    out.push('>');
    out.push_str(&escape(s(node, "tail"), false));
}
pub fn encode(doc: &Value) -> Result<String> {
    let mut out = String::new();
    encode_node(&mut out, doc, true);
    ensure!(out.len() <= files::MAX_XML, Invalid);
    Ok(out)
}
pub fn plain(b: &Value) -> String {
    let mut text = s(b, "text").to_owned();
    for child in items(&b["children"]) {
        text.push_str(&plain(child));
        text.push_str(s(child, "tail"));
    }
    text
}
pub fn by_tag(doc: &Value, tag: &str) -> String {
    items(&doc["blocks"])
        .iter()
        .find(|b| b["tag"] == tag)
        .map(|b| plain(b).trim().to_string())
        .unwrap_or_default()
}
pub fn has_id(blocks: &Value, id: &str) -> bool {
    items(blocks)
        .iter()
        .any(|b| b["id"] == id || has_id(&b["children"], id))
}
// Canonical encoding/xml text and attribute escaping matters to clients
// carrying a block revision across a daemon upgrade.
fn escape(s: &str, attribute: bool) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '&' => out.push_str("&amp;"),
            '"' => out.push_str("&#34;"),
            '\'' => out.push_str("&#39;"),
            '\r' => out.push_str("&#xD;"),
            '\t' => out.push_str("&#x9;"),
            '\n' if attribute => out.push_str("&#xA;"),
            _ => out.push(c),
        }
    }
    out
}
pub fn revision(block: &Value) -> String {
    use sha2::Digest;
    let mut out = String::new();
    let mut b = block.clone();
    remove(&mut b, "tail");
    encode_node(&mut out, &b, false);
    hex(&sha2::Sha256::digest(out.as_bytes()))
}
pub fn outline(blocks: &Value) -> Vec<Value> {
    items(blocks)
        .iter()
        .map(|b| {
            let mut item = json!({"id":b["id"],"tag":b["tag"],"revision":revision(b)});
            let title = s(&b["attrs"], "title");
            let text = if title.is_empty() {
                s(b, "text")
            } else {
                title
            };
            let label = text
                .split_whitespace()
                .collect::<Vec<_>>()
                .join(" ")
                .chars()
                .take(96)
                .collect::<String>();
            if !label.is_empty() {
                item["label"] = json!(label);
            }
            if !items(&b["children"]).is_empty() {
                item["children"] = json!(outline(&b["children"]));
            }
            item
        })
        .collect()
}
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Patch {
    pub id: String,
    pub revision: String,
    pub xml: String,
}
fn fragment(raw: &str) -> Result<Value> {
    let xml = format!("<goal>{raw}</goal>");
    let mut doc = parse_document(xml.as_bytes(), "goal", "fragment", false).map_err(|_| Invalid)?;
    let blocks = array(&mut doc, "blocks")?;
    ensure!(blocks.len() == 1, Invalid);
    Ok(blocks.remove(0))
}
fn collect_ids(blocks: &Value, ids: &mut HashSet<String>) -> Result<()> {
    for block in items(blocks) {
        let id = s(block, "id");
        ensure!(id.is_empty() || ids.insert(id.into()), Conflict);
        collect_ids(&block["children"], ids)?;
    }
    Ok(())
}
fn replace(blocks: &mut Value, key: &str, next: Value) -> Result<()> {
    for block in blocks.as_array_mut().ok_or(Invalid)? {
        if block["id"] == key {
            *block = next;
            return Ok(());
        }
        if has_id(&block["children"], key) {
            return replace(&mut block["children"], key, next);
        }
    }
    bail!(Conflict)
}
pub fn edit(doc: &mut Value, patches: &[Patch], append: &[String]) -> Result<()> {
    let mut seen = HashSet::new();
    collect_ids(&doc["blocks"], &mut seen)?;
    let mut targets = HashSet::new();
    for p in patches {
        ensure!(!p.id.is_empty() && targets.insert(p.id.clone()), Conflict);
    }
    for p in patches {
        let current = interactions::find(&doc["blocks"], &p.id).ok_or(Conflict)?;
        ensure!(revision(current) == p.revision, Conflict);
        let mut subtree = HashSet::new();
        collect_ids(&current["children"], &mut subtree)?;
        ensure!(subtree.is_disjoint(&targets), Conflict);
        let mut node = fragment(&p.xml)?;
        ensure!(
            node["tag"] == current["tag"] && (node["id"] == p.id || node["id"] == ""),
            Invalid
        );
        node["id"] = json!(p.id);
        if !current["tail"].is_null() {
            node["tail"] = current["tail"].clone();
        }
        let mut new_ids = HashSet::new();
        collect_ids(&node["children"], &mut new_ids)?;
        ensure!(
            new_ids.intersection(&seen).all(|i| subtree.contains(i)),
            Conflict
        );
        seen.extend(new_ids);
        assign(std::slice::from_mut(&mut node), &mut seen, &mut 0);
        replace(&mut doc["blocks"], &p.id, node)?;
    }
    for raw in append {
        let node = fragment(raw)?;
        ensure!(!s(&node, "id").is_empty(), Invalid);
        array(doc, "blocks")?.push(node);
    }
    let mut assigned = HashSet::new();
    collect_ids(&doc["blocks"], &mut assigned)?;
    seen.extend(assigned);
    assign(array(doc, "blocks")?, &mut seen, &mut 0);
    Ok(())
}
