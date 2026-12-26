//! Port of Orb's Republic wire mapping (Go infrastructure/llm). Provider
//! metadata is transport state, never part of the public conversation.
use anyhow::{Result, anyhow, bail, ensure};
use futures_util::StreamExt;
use reqwest::{Client, Response, Url};
use serde_json::{Value, json};
use std::{collections::BTreeMap, sync::OnceLock, time::Duration};

/// Ephemeral, deliberately not serializable or printable. Secrets stay out of snapshots.
#[derive(Clone, Default)]
pub struct Profile {
    pub provider: String,
    pub model: String,
    pub base_url: String,
    pub key: String,
    pub account_id: String,
}

pub(super) fn value<'a>(v: &'a Value, key: &str) -> &'a str {
    v[key].as_str().unwrap_or_default()
}

pub(super) fn fallback<'a>(v: &'a str, default: &'a str) -> &'a str {
    if v.trim().is_empty() {
        default
    } else {
        v.trim()
    }
}

pub(super) fn client() -> Result<Client> {
    static HTTP: OnceLock<Client> = OnceLock::new();
    if let Some(c) = HTTP.get() {
        return Ok(c.clone());
    }
    let c = Client::builder()
        .connect_timeout(Duration::from_secs(12))
        .timeout(Duration::from_secs(120))
        .redirect(reqwest::redirect::Policy::none())
        .build()?;
    let _ = HTTP.set(c.clone());
    Ok(c)
}

pub(super) fn endpoint(raw: &str, default: &str, suffix: &str) -> Result<Url> {
    let base = fallback(raw, default).trim_end_matches('/');
    let mut url = Url::parse(base).map_err(|_| anyhow!("Invalid provider endpoint"))?;
    validate_url(&url, false)?;
    if !suffix.is_empty() && !url.path().ends_with(suffix) {
        let path = format!("{}{}", url.path().trim_end_matches('/'), suffix);
        url.set_path(&path);
    }
    Ok(url)
}

pub(super) fn validate_url(url: &Url, ws: bool) -> Result<()> {
    let host = url.host_str().unwrap_or_default();
    let local = matches!(host, "localhost" | "[::1]")
        || host
            .parse::<std::net::IpAddr>()
            .is_ok_and(|x| x.is_loopback());
    ensure!(
        url.password().is_none()
            && url.username().is_empty()
            && !host.is_empty()
            && url.fragment().is_none(),
        "Invalid provider address"
    );
    let schemes = if ws { ("wss", "ws") } else { ("https", "http") };
    ensure!(
        url.scheme() == schemes.0 || (url.scheme() == schemes.1 && local),
        "Provider requires an encrypted connection"
    );
    Ok(())
}

pub(super) async fn send(request: reqwest::RequestBuilder) -> Result<Response> {
    let response = request
        .send()
        .await
        .map_err(|_| anyhow!("Could not reach the selected provider"))?;
    ensure!(
        response.status().is_success(),
        "Provider returned HTTP {}",
        response.status().as_u16()
    );
    Ok(response)
}

pub(super) fn bearer(b: reqwest::RequestBuilder, key: &str) -> reqwest::RequestBuilder {
    if key.is_empty() {
        b
    } else {
        b.bearer_auth(key)
    }
}

/// Handle UTF-8 and SSE boundaries independently of the TCP read size.
/// Limits apply before JSON parsing, including when no newline arrives.
pub(super) async fn events(
    resp: Response,
    mut receive: impl FnMut(Value) -> Result<()>,
) -> Result<()> {
    let mut buf = Vec::new();
    let mut event = Vec::new();
    let mut plain = Vec::new();
    let mut seen = false;
    let mut total = 0;
    let mut stream = resp.bytes_stream();
    const LIMIT: usize = 16 * 1024 * 1024;
    let dispatch = |data: &[u8], receive: &mut dyn FnMut(Value) -> Result<()>| -> Result<()> {
        if data == b"[DONE]" {
            return receive(json!({"type":"stream.done"}));
        }
        receive(super::proposal::decode(data)?)
    };
    loop {
        let done = match stream.next().await {
            Some(chunk) => {
                let c = chunk.map_err(|_| anyhow!("The provider stream broke"))?;
                total += c.len();
                ensure!(total <= 64 * 1024 * 1024, "Provider stream too large");
                buf.extend_from_slice(&c);
                false
            }
            None => {
                buf.extend_from_slice(b"\n\n");
                true
            }
        };
        let mut start = 0;
        while let Some(p) = buf[start..].iter().position(|&b| b == b'\n') {
            let raw = &buf[start..start + p];
            start += p + 1;
            let line = raw.strip_suffix(b"\r").unwrap_or(raw);
            if line.is_empty() {
                if !event.is_empty() {
                    dispatch(&event, &mut receive)?;
                    event.clear();
                }
            } else if let Some(data) = line.strip_prefix(b"data:") {
                seen = true;
                if !event.is_empty() {
                    event.push(b'\n')
                }
                event.extend_from_slice(data.strip_prefix(b" ").unwrap_or(data));
            } else if !seen
                && !line.starts_with(b":")
                && !line.starts_with(b"event:")
                && !line.starts_with(b"id:")
                && !line.starts_with(b"retry:")
            {
                plain.extend_from_slice(line);
                if let Ok(v) = super::proposal::decode(&plain) {
                    receive(v)?;
                    plain.clear();
                }
            }
            ensure!(
                plain.len() + event.len() <= LIMIT,
                "Provider event too large"
            );
        }
        buf.drain(..start);
        ensure!(buf.len() <= LIMIT, "Provider event too large");
        if done {
            break;
        }
    }
    ensure!(plain.is_empty(), "Incomplete provider event");
    Ok(())
}

#[derive(Clone, Copy, PartialEq)]
enum Wire {
    Chat,
    Responses,
    Anthropic,
    Gemini,
    Ollama,
}

fn wire(p: &Profile) -> Result<(Wire, Url)> {
    ensure!(!p.model.trim().is_empty(), "Choose a language model");
    let (w, default, path) = match p.provider.as_str() {
        "openai" => (Wire::Responses, "https://api.openai.com/v1", "/responses"),
        "openrouter" => (
            Wire::Responses,
            "https://openrouter.ai/api/v1",
            "/responses",
        ),
        "chatgpt" => (
            Wire::Responses,
            "https://chatgpt.com/backend-api/codex",
            "/responses",
        ),
        "anthropic" | "anthropic-compatible" => {
            (Wire::Anthropic, "https://api.anthropic.com/v1", "/messages")
        }
        "google" | "gemini" => (
            Wire::Gemini,
            "https://generativelanguage.googleapis.com/v1beta",
            "",
        ),
        "deepseek" => (Wire::Chat, "https://api.deepseek.com", "/chat/completions"),
        "dashscope" => (
            Wire::Chat,
            "https://dashscope.aliyuncs.com/compatible-mode/v1",
            "/chat/completions",
        ),
        "local"
            if Url::parse(&p.base_url).is_ok_and(|u| {
                u.port() == Some(11434) && matches!(u.path(), "/" | "/api" | "/api/")
            }) =>
        {
            (Wire::Ollama, "", "/api/chat")
        }
        "local" => (Wire::Chat, "http://127.0.0.1:8080/v1", "/chat/completions"),
        "openai-compatible" => (Wire::Chat, "", "/chat/completions"),
        _ => bail!("Unsupported language model provider"),
    };
    // Orb infrastructure/llm/codex.go. Account-scoped OAuth tokens can
    // only reach the fixed official API and cannot follow redirects.
    if p.provider == "chatgpt" {
        ensure!(
            p.base_url.is_empty() || p.base_url.trim_end_matches('/') == default,
            "Invalid ChatGPT endpoint"
        );
        ensure!(
            !p.account_id.trim().is_empty() && !p.key.trim().is_empty(),
            "Missing ChatGPT authorization"
        );
    }
    let mut url = endpoint(&p.base_url, default, "")?;
    if w == Wire::Gemini {
        if url.path() == "/" {
            url.set_path("/v1beta")
        }
        url.path_segments_mut()
            .map_err(|_| anyhow!("Invalid Gemini endpoint"))?
            .pop_if_empty()
            .push("models")
            .push(&format!(
                "{}:streamGenerateContent",
                p.model.trim_start_matches("models/")
            ));
        url.query_pairs_mut().append_pair("alt", "sse");
    } else {
        if w == Wire::Anthropic && url.path() == "/" {
            url.set_path("/v1")
        }
        let path = if w == Wire::Ollama && url.path().trim_end_matches('/') == "/api" {
            "/chat"
        } else {
            path
        };
        url = endpoint(url.as_str(), "", path)?;
    }
    Ok((w, url))
}

fn text_parts(content: &Value) -> Vec<Value> {
    if let Some(parts) = content.as_array() {
        return parts.clone();
    }
    content
        .as_str()
        .filter(|s| !s.is_empty())
        .map(|s| vec![json!({"type":"text","text":s})])
        .unwrap_or_default()
}

fn encode(w: Wire, p: &Profile, messages: Vec<Value>, tools: Vec<Value>) -> Result<Value> {
    if matches!(w, Wire::Chat | Wire::Ollama) {
        let mut req = json!({"model":p.model,"messages":messages,"stream":true});
        if !tools.is_empty() {
            req["tools"] = json!(tools)
        }
        if p.provider == "deepseek"
            && (p.base_url.is_empty()
                || Url::parse(&p.base_url)
                    .ok()
                    .is_some_and(|u| u.host_str() == Some("api.deepseek.com")))
        {
            req["thinking"] = json!({"type":"disabled"});
        }
        return Ok(req);
    }
    let mut system = Vec::new();
    let mut history = Vec::new();
    let mut names = BTreeMap::new();
    for m in &messages {
        let role = value(m, "role");
        if role == "system" || role == "developer" {
            system.push(value(m, "content"));
            continue;
        }
        let mut parts = Vec::new();
        if role == "tool" {
            let id = value(m, "tool_call_id");
            parts.push(match w {
                Wire::Responses=>json!({"type":"function_call_output","call_id":id,"output":m["content"]}),
                Wire::Anthropic=>json!({"type":"tool_result","tool_use_id":id,"content":m["content"]}),
                _=>json!({"functionResponse":{"name":names.get(id).copied().unwrap_or(value(m,"name")),"response":{"result":m["content"]}}})
            });
        } else {
            for part in text_parts(&m["content"]) {
                if let Some(image) = part["image_url"]["url"].as_str() {
                    if w == Wire::Responses {
                        parts.push(json!({"type":"input_image","image_url":image}));
                        continue;
                    }
                    let (mime, data) = image
                        .strip_prefix("data:")
                        .and_then(|s| s.split_once(";base64,"))
                        .ok_or_else(|| anyhow!("Expected inline image"))?;
                    parts.push(if w==Wire::Anthropic {json!({"type":"image","source":{"type":"base64","media_type":mime,"data":data}})} else {json!({"inlineData":{"mimeType":mime,"data":data}})});
                } else if let Some(text) = part["text"].as_str() {
                    parts.push(match w {
                        Wire::Gemini=>json!({"text":text}),
                        Wire::Responses=>json!({"type":if role=="assistant"{"output_text"}else{"input_text"},"text":text}),
                        _=>json!({"type":"text","text":text})
                    })
                }
            }
            if w == Wire::Responses && !parts.is_empty() {
                history.push(json!({"role":role,"content":parts}));
                parts.clear();
            }
            for call in m["tool_calls"].as_array().into_iter().flatten() {
                let (id, f) = (value(call, "id"), &call["function"]);
                names.insert(id, value(f, "name"));
                let args: Value = serde_json::from_str(fallback(value(f, "arguments"), "{}"))?;
                parts.push(match w {
                    Wire::Responses=>json!({"type":"function_call","call_id":id,"name":f["name"],"arguments":f["arguments"]}),
                    Wire::Anthropic=>json!({"type":"tool_use","id":id,"name":f["name"],"input":args}),
                    _=>{
                        let mut part=json!({"functionCall":{"name":f["name"],"args":args}});
                        if let Some(signature)=call.get("thoughtSignature"){part["thoughtSignature"]=signature.clone()}
                        part
                    }
                });
            }
        }
        if parts.is_empty() {
            continue;
        }
        match w {
            Wire::Responses => history.extend(parts),
            Wire::Gemini => history
                .push(json!({"role":if role=="assistant"{"model"}else{"user"},"parts":parts})),
            _ => history.push(
                json!({"role":if role=="assistant"{"assistant"}else{"user"},"content":parts}),
            ),
        }
    }
    let definitions:Vec<_>=tools.iter().map(|t|{
        let f=t.get("function").unwrap_or(t);
        match w {
            Wire::Responses=>json!({"type":"function","name":f["name"],"description":f["description"],"parameters":f["parameters"]}),
            Wire::Anthropic=>json!({"name":f["name"],"description":f["description"],"input_schema":f["parameters"]}),
            _=>f.clone()
        }
    }).collect();
    let sys = system.join("\n\n");
    let mut request = match w {
        Wire::Responses => {
            json!({"model":p.model,"instructions":sys,"input":history,"store":false,"stream":true})
        }
        Wire::Anthropic => {
            json!({"model":p.model,"system":sys,"messages":history,"max_tokens":8192,"stream":true})
        }
        _ => json!({"systemInstruction":{"parts":[{"text":sys}]},"contents":history}),
    };
    if !definitions.is_empty() {
        request["tools"] = if w == Wire::Gemini {
            json!([{"functionDeclarations":definitions}])
        } else {
            json!(definitions)
        };
    }
    Ok(request)
}

#[derive(Default)]
struct Call {
    id: String,
    name: String,
    args: String,
    signature: Option<Value>,
}
#[derive(Default)]
struct Reply {
    content: String,
    private: String,
    calls: BTreeMap<usize, Call>,
    items: BTreeMap<String, usize>,
    done: bool,
}

impl Reply {
    fn parse(&mut self, w: Wire, event: Value) -> Result<()> {
        let kind = value(&event, "type");
        ensure!(
            event["error"].is_null()
                && !matches!(kind, "error" | "response.failed" | "response.incomplete"),
            "Provider rejected the completion"
        );
        if kind == "stream.done" {
            self.done |= w == Wire::Chat;
            return Ok(());
        }
        let idx = event["index"].as_u64().unwrap_or(0) as usize;
        match w {
            Wire::Chat | Wire::Ollama => {
                let choice = if w == Wire::Chat {
                    &event["choices"][0]
                } else {
                    &event
                };
                let msg = choice.get("message").unwrap_or(&choice["delta"]);
                let reason = value(choice, "finish_reason");
                ensure!(
                    !matches!(reason, "length" | "content_filter"),
                    "The response was incomplete"
                );
                self.done |= !reason.is_empty()
                    || event["done"] == true
                    || (w == Wire::Chat && choice["message"].is_object());
                self.content.push_str(value(msg, "content"));
                self.private.push_str(value(msg, "reasoning_content"));
                for (n, t) in msg["tool_calls"]
                    .as_array()
                    .into_iter()
                    .flatten()
                    .enumerate()
                {
                    let c = self
                        .calls
                        .entry(t["index"].as_u64().map_or(n, |i| i as usize))
                        .or_default();
                    if let Some(id) = t["id"].as_str() {
                        c.id = id.to_string()
                    }
                    let f = &t["function"];
                    c.name.push_str(value(f, "name"));
                    if let Some(args) = f["arguments"].as_str() {
                        c.args.push_str(args)
                    } else if f["arguments"].is_object() {
                        c.args = f["arguments"].to_string()
                    }
                }
            }
            Wire::Responses => match kind {
                "response.output_text.delta" => self.content.push_str(value(&event, "delta")),
                "response.output_item.added" | "response.output_item.done"
                    if event["item"]["type"] == "function_call" =>
                {
                    let it = &event["item"];
                    let n = event["output_index"]
                        .as_u64()
                        .map_or(self.calls.len(), |i| i as usize);
                    let id = value(it, "id");
                    let index = *self.items.entry(id.to_string()).or_insert(n);
                    let c = self.calls.entry(index).or_default();
                    if !value(it, "call_id").is_empty() {
                        c.id = value(it, "call_id").to_string()
                    }
                    if !value(it, "name").is_empty() {
                        c.name = value(it, "name").to_string()
                    }
                    if !value(it, "arguments").is_empty() {
                        c.args = value(it, "arguments").to_string()
                    }
                }
                "response.function_call_arguments.delta"
                | "response.function_call_arguments.done" => {
                    let index = self
                        .items
                        .get(value(&event, "item_id"))
                        .copied()
                        .or_else(|| event["output_index"].as_u64().map(|i| i as usize))
                        .unwrap_or(idx);
                    let c = self.calls.entry(index).or_default();
                    if let Some(args) = event["arguments"].as_str() {
                        c.args = args.to_string()
                    } else {
                        c.args.push_str(value(&event, "delta"))
                    }
                }
                "response.completed" | "" => {
                    let response = event.get("response").unwrap_or(&event);
                    ensure!(
                        matches!(value(response, "status"), "" | "completed"),
                        "Incomplete provider response"
                    );
                    self.done = kind == "response.completed" || response["status"] == "completed";
                    let fill_text = self.content.is_empty();
                    let fill_calls = self.calls.is_empty();
                    for (n, obj) in response["output"]
                        .as_array()
                        .into_iter()
                        .flatten()
                        .enumerate()
                    {
                        if fill_text && obj["type"] == "message" {
                            for p in obj["content"].as_array().into_iter().flatten() {
                                if p["type"] == "output_text" || p["type"] == "text" {
                                    self.content.push_str(value(p, "text"))
                                }
                            }
                        }
                        if fill_calls && obj["type"] == "function_call" {
                            self.calls.insert(
                                n,
                                Call {
                                    id: value(obj, "call_id").into(),
                                    name: value(obj, "name").into(),
                                    args: value(obj, "arguments").into(),
                                    ..Default::default()
                                },
                            );
                        }
                    }
                }
                _ => {}
            },
            Wire::Anthropic => match kind {
                "message" => {
                    ensure!(
                        event["stop_reason"] != "max_tokens",
                        "Incomplete model response"
                    );
                    for (n, block) in event["content"]
                        .as_array()
                        .into_iter()
                        .flatten()
                        .enumerate()
                    {
                        match value(block, "type") {
                            "text" => self.content.push_str(value(block, "text")),
                            "tool_use" => {
                                self.calls.insert(
                                    n,
                                    Call {
                                        id: value(block, "id").into(),
                                        name: value(block, "name").into(),
                                        args: block["input"].to_string(),
                                        ..Default::default()
                                    },
                                );
                            }
                            _ => (),
                        }
                    }
                    self.done = true;
                }
                "content_block_start" if event["content_block"]["type"] == "tool_use" => {
                    let block = &event["content_block"];
                    self.calls.insert(
                        idx,
                        Call {
                            id: value(block, "id").into(),
                            name: value(block, "name").into(),
                            args: if block["input"].as_object().is_some_and(|v| !v.is_empty()) {
                                block["input"].to_string()
                            } else {
                                String::new()
                            },
                            ..Default::default()
                        },
                    );
                }
                "content_block_delta" => {
                    let d = &event["delta"];
                    self.content.push_str(value(d, "text"));
                    if let Some(args) = d["partial_json"].as_str() {
                        self.calls.entry(idx).or_default().args.push_str(args)
                    }
                }
                "message_stop" => self.done = true,
                "message_delta" => ensure!(
                    event["delta"]["stop_reason"] != "max_tokens",
                    "Incomplete model response"
                ),
                _ => {}
            },
            Wire::Gemini => {
                let candidate = &event["candidates"][0];
                for part in candidate["content"]["parts"]
                    .as_array()
                    .into_iter()
                    .flatten()
                {
                    if part["thought"] == true {
                        continue;
                    }
                    self.content.push_str(value(part, "text"));
                    if let Some(f) = part.get("functionCall") {
                        self.calls.insert(
                            self.calls.len(),
                            Call {
                                id: value(f, "id").into(),
                                name: value(f, "name").into(),
                                args: f["args"].to_string(),
                                signature: part.get("thoughtSignature").cloned(),
                            },
                        );
                    }
                }
                if let Some(reason) = candidate["finishReason"].as_str() {
                    ensure!(reason == "STOP", "Incomplete Gemini response");
                    self.done = true;
                }
            }
        }
        ensure!(
            self.content.len() + self.private.len() < 4 * 1024 * 1024 && self.calls.len() <= 128,
            "Completion too large"
        );
        Ok(())
    }

    fn finish(self) -> Result<Value> {
        ensure!(self.done, "The model stream ended before completion");
        let visible = public_text(&self.content)?;
        let mut message = json!({"role":"assistant","content":visible});
        if !self.calls.is_empty() {
            let mut calls = Vec::new();
            for (_, mut call) in self.calls {
                ensure!(!call.name.is_empty(), "Tool name missing");
                if call.id.is_empty() {
                    call.id = uuid::Uuid::new_v4().simple().to_string();
                }
                let args = fallback(&call.args, "{}");
                super::proposal::arguments(args)?;
                let mut obj = json!({"type":"function","id":call.id,"function":{"name":call.name,"arguments":args}});
                if let Some(signature) = call.signature {
                    obj["thoughtSignature"] = signature
                }
                calls.push(obj);
            }
            message["tool_calls"] = json!(calls);
            if !self.private.is_empty() {
                message["reasoning_content"] = json!(self.private)
            }
        }
        Ok(message)
    }
}

/// Compatible servers may frame non-public metadata inside the text stream.
/// Parse the paired wire tag and its optional suffix, never user vocabulary.
fn public_text(mut raw: &str) -> Result<String> {
    let mut out = String::new();
    while let Some(i) = raw.find("<think") {
        ensure!(!raw[..i].contains("</think"), "Unmatched model metadata");
        out.push_str(&raw[..i]);
        raw = &raw[i..];
        if raw.len() > 6 && !matches!(raw.as_bytes()[6], b':' | b'>') {
            out.push_str(&raw[..6]);
            raw = &raw[6..];
            continue;
        }
        let (tag, rest) = raw
            .split_once('>')
            .ok_or_else(|| anyhow!("Unterminated model metadata"))?;
        ensure!(
            tag == "<think"
                || tag.strip_prefix("<think:").is_some_and(|s| !s.is_empty()
                    && s.bytes()
                        .all(|c| c.is_ascii_alphanumeric() || b"_.-".contains(&c))),
            "Malformed model metadata"
        );
        let close = format!("</{}>", &tag[1..]);
        let (body, rest) = rest
            .split_once(&close)
            .ok_or_else(|| anyhow!("Unterminated model metadata"))?;
        ensure!(
            !body.contains("<think") && !body.contains("</think"),
            "Mismatched model metadata"
        );
        raw = rest;
    }
    ensure!(!raw.contains("</think"), "Unmatched model metadata");
    out.push_str(raw);
    Ok(out)
}

pub async fn complete(p: &Profile, messages: Vec<Value>, tools: Vec<Value>) -> Result<Value> {
    stream(p, messages, tools, |_| {}).await
}

pub(super) async fn stream(
    p: &Profile,
    messages: Vec<Value>,
    tools: Vec<Value>,
    mut delta: impl FnMut(&str),
) -> Result<Value> {
    let (w, url) = wire(p)?;
    let mut req = client()?.post(url);
    req = match w {
        Wire::Anthropic => req
            .header("x-api-key", &p.key)
            .header("anthropic-version", "2023-06-01"),
        Wire::Gemini => req.header("x-goog-api-key", &p.key),
        Wire::Responses if p.provider == "chatgpt" => bearer(req, &p.key)
            .header("ChatGPT-Account-ID", &p.account_id)
            .header("originator", "orb")
            .header("accept", "text/event-stream"),
        _ => bearer(req, &p.key),
    };
    let body = encode(w, p, messages, tools)?;
    let resp = send(req.json(&body)).await?;
    let mut output = Reply::default();
    let mut sent = 0;
    events(resp, |event| {
        output.parse(w, event)?;
        let tail = &output.content[sent..];
        // Delay a possible in-band envelope until its closing marker arrives.
        if !tail.is_empty() && !tail.contains('<') {
            delta(tail);
            sent = output.content.len();
        }
        Ok(())
    })
    .await?;
    let message = output.finish()?;
    if let Some(tail) = value(&message, "content").get(sent..)
        && !tail.is_empty()
    {
        delta(tail)
    }
    Ok(message)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn fragments_are_joined_once_and_private_data_is_omitted() {
        let mut r = Reply::default();
        let events = [
            json!({"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"item","call_id":"call","name":"inspect"}}),
            json!({"type":"response.function_call_arguments.delta","item_id":"item","delta":"{\"key\":"}),
            json!({"type":"response.function_call_arguments.delta","item_id":"item","delta":"5}"}),
            json!({"type":"response.output_item.done","item":{"type":"function_call","id":"item","call_id":"call","name":"inspect","arguments":"{\"key\":5}"}}),
            json!({"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","text":"hidden"}]}}),
        ];
        for e in events {
            r.parse(Wire::Responses, e).unwrap()
        }
        let out = r.finish().unwrap();
        assert_eq!(out["tool_calls"].as_array().unwrap().len(), 1);
        assert_eq!(out["tool_calls"][0]["id"], "call");
        assert_eq!(
            out["tool_calls"][0]["function"]["arguments"],
            r#"{"key":5}"#
        );
        assert_eq!(out["content"], "");
        assert!(public_text("draft<think>unfinished").is_err());
        assert!(public_text("<think:a>bad</think:b>").is_err());
        assert_eq!(
            public_text("pre<think>hidden</think>post").unwrap(),
            "prepost"
        );
    }
    #[test]
    fn sse_end_does_not_upgrade_an_incomplete_response() {
        let mut r = Reply::default();
        r.parse(
            Wire::Responses,
            json!({"type":"response.output_text.delta","delta":"partial"}),
        )
        .unwrap();
        r.parse(Wire::Responses, json!({"type":"stream.done"}))
            .unwrap();
        assert!(r.finish().is_err());
        let mut r = Reply::default();
        assert!(
            r.parse(Wire::Chat, json!({"choices":[{"finish_reason":"length"}]}))
                .is_err()
        );
    }
    #[test]
    fn anthropic_and_gemini_preserve_tool_results_without_a_second_call() {
        let mut r = Reply::default();
        r.parse(
            Wire::Anthropic,
            json!({"type":"message","content":[
                {"type":"thinking","thinking":"private"},
                {"type":"text","text":"visible"},
                {"type":"tool_use","id":"item","name":"clock","input":{"n":4}}
            ]}),
        )
        .unwrap();
        let msg = r.finish().unwrap();
        assert_eq!(msg["content"], "visible");
        let p = Profile::default();
        let result = json!({"role":"tool","tool_call_id":"item","content":"result"});
        let body = encode(
            Wire::Anthropic,
            &p,
            vec![msg.clone(), result.clone()],
            vec![],
        )
        .unwrap();
        assert_eq!(body["messages"][1]["content"][0]["tool_use_id"], "item");
        let body = encode(Wire::Gemini, &p, vec![msg, result], vec![]).unwrap();
        assert_eq!(
            body["contents"][1]["parts"][0]["functionResponse"]["name"],
            "clock"
        );
        let mut g = Reply::default();
        g.parse(Wire::Gemini,json!({"candidates":[{"content":{"parts":[{"thought":true,"text":"private"},{"text":"visible"}]},"finishReason":"STOP"}]})).unwrap();
        assert_eq!(g.finish().unwrap()["content"], "visible");
    }
    #[test]
    fn oauth_requires_official_endpoint_and_account() {
        let mut p = Profile {
            provider: "chatgpt".into(),
            model: "model".into(),
            ..Default::default()
        };
        assert!(wire(&p).is_err());
        p.key = uuid::Uuid::new_v4().to_string();
        p.account_id = uuid::Uuid::new_v4().to_string();
        p.base_url = "https://chatgpt.com.example.org/backend-api/codex".into();
        assert!(wire(&p).is_err());
        p.base_url.clear();
        assert_eq!(
            wire(&p).unwrap().1.as_str(),
            "https://chatgpt.com/backend-api/codex/responses"
        );
    }
}
