//! Spec v1 catalog and bounded settings forms, ported from
//! infrastructure/plugins/builtins.go and core/plugin/settings.go.
use super::*;

pub(super) fn protected(id: &str) -> bool {
    matches!(id, "orb.approval" | "orb.plugins" | "orb.evals")
}

pub(super) fn builtin(id: &str) -> bool {
    BUILT_INS.iter().any(|entry| entry.0 == id)
}

pub(super) fn optional(id: &str) -> bool {
    matches!(id, "orb.lookout" | "orb.inherit" | "orb.appearance")
}

pub(super) const BUILT_INS: &[(&str, &str, &str, &str, &str)] = &[
    (
        "orb.voice",
        "Voice",
        "语音",
        "audio-lines",
        "Hearing, turn-taking, and how Orb speaks.",
    ),
    (
        "orb.agent",
        "Agent",
        "智能体",
        "bot",
        "Plans goals and hands branches to coding agents.",
    ),
    (
        "orb.memory",
        "Memory",
        "记忆",
        "brain",
        "What Orb remembers about you and your work.",
    ),
    (
        "orb.surface",
        "Goals and posts",
        "目标和动态",
        "layout-dashboard",
        "How Orb writes goals and Feed posts.",
    ),
    (
        "orb.lookout",
        "Lookout",
        "留意",
        "radar",
        "The read-only patrol of goals and sessions.",
    ),
    (
        "orb.inherit",
        "Inherit",
        "继承",
        "download",
        "Offers other agents' setups.",
    ),
    (
        "orb.appearance",
        "Appearance",
        "外观",
        "palette",
        "Whether Orb may change its own look.",
    ),
    (
        "orb.approval",
        "Approvals",
        "审批",
        "shield-check",
        "The permission ceiling and approval policy.",
    ),
    (
        "orb.plugins",
        "Plugins",
        "插件",
        "puzzle",
        "Loads, checks, and swaps plugins.",
    ),
    (
        "orb.evals",
        "Evaluations",
        "评测",
        "gauge",
        "Judges every change Orb makes to itself.",
    ),
];

fn integer(title: &str, min: i64, max: i64, default: i64) -> Value {
    json!({"type":"integer","title":title,"minimum":min,"maximum":max,"default":default})
}

pub(super) fn schema(id: &str) -> Value {
    let props = match id {
        "orb.voice" => json!({
            "reply_length":{"type":"string","title":"Spoken replies","enum":["short","normal"],"x-labels":["Short","Normal"],"default":"short"},
            "end_of_turn_ms":integer("Pause before answering",200,2000,500),
            "continuation_ms":integer("Continuation pause",400,2000,900),
            "onset_ms":integer("Speech onset",40,400,120),
            "backchannel":{"type":"boolean","title":"Small acknowledgements","default":true},
            "backchannel_ms":integer("Backchannel window",50,800,200),
            "stage_sentences":integer("Stage sentences",1,6,2),
            "stage_runes":integer("Stage length",40,600,180)
        }),
        "orb.lookout" => json!({"interval_min":integer("Patrol interval",1,180,15)}),
        "orb.surface" => json!({"enrich_timeout_s":integer("Note enrichment",5,120,30)}),
        "orb.appearance" => {
            json!({"self_look":{"type":"boolean","title":"Orb may change its look","default":true}})
        }
        _ => return Value::Null,
    };
    json!({"type":"object","properties":props})
}

pub(super) fn values(schema: &Value, saved: &Value, patch: &Value) -> Result<Value> {
    ensure!(
        schema["type"] == "object",
        "This plugin has no configurable settings."
    );
    let props = schema["properties"]
        .as_object()
        .context("Missing settings schema.")?;
    let mut out = json!({});
    for (key, spec) in props {
        ensure!(
            !key.is_empty() && (1..=40).contains(&s(spec, "title").chars().count()),
            "Invalid settings title."
        );
        ensure!(
            matches!(s(spec, "type"), "boolean" | "integer" | "string" | "number"),
            "Unsupported setting type."
        );
        if let Some(value) = spec.get("default") {
            check_value(spec, value)?;
            out[key] = value.clone();
        }
    }
    for data in [saved, patch] {
        if data.is_null() {
            continue;
        }
        for (key, value) in data.as_object().context("Settings must be an object.")? {
            let spec = props.get(key).context("Unknown setting.")?;
            check_value(spec, value)?;
            out[key] = value.clone();
        }
    }
    Ok(out)
}

fn check_value(spec: &Value, value: &Value) -> Result<()> {
    match s(spec, "type") {
        "boolean" => ensure!(value.is_boolean(), "Expected a boolean setting."),
        "integer" | "number" => {
            let n = value.as_f64().context("Expected a numeric setting.")?;
            ensure!(
                spec["type"] != "integer" || n.fract() == 0.,
                "Expected a whole number."
            );
            ensure!(
                spec["minimum"].as_f64().is_none_or(|min| n >= min)
                    && spec["maximum"].as_f64().is_none_or(|max| n <= max),
                "Setting is outside its bounds."
            );
        }
        "string" => ensure!(
            value.as_str().is_some_and(|v| v.chars().count() <= 200),
            "Expected a short string."
        ),
        _ => bail!("Unsupported setting type."),
    }
    if let Some(choices) = spec.get("enum") {
        ensure!(list(choices).contains(value), "Unknown option.");
    }
    Ok(())
}

pub(super) fn permission(name: &str, granted: bool) -> Result<Value> {
    let (kind, scope) = name.split_once(':').unwrap_or((name, ""));
    ensure!(!name.chars().any(char::is_control), "Malformed permission.");
    match kind {
        "network" | "files.read" | "files.write" | "secrets" => {
            ensure!(!scope.trim().is_empty(), "Missing permission scope.")
        }
        "exec" | "feed" | "speak" | "settings" | "harness" | "window" => {
            ensure!(scope.is_empty(), "Unexpected permission scope.")
        }
        _ => bail!("Unknown plugin permission."),
    }
    let mut p = json!({"kind":kind,"granted":granted});
    if !scope.is_empty() {
        p["scope"] = scope.into();
    }
    Ok(p)
}

pub(super) fn has(grants: &[Value], p: &Value) -> bool {
    grants
        .iter()
        .any(|g| g["granted"] == true && g["kind"] == p["kind"] && g["scope"] == p["scope"])
}

pub(super) fn feed(id: &str, record: &Record, zh: bool) -> Value {
    let name = record.name(id);
    let grants = record
        .asked
        .iter()
        .map(|p| {
            let verb = match (s(p, "kind"), zh) {
                ("exec", false) => "Run its own commands",
                ("exec", true) => "运行它自己的命令",
                ("window", false) => "Add something to the window",
                ("window", true) => "在窗口里添加界面",
                ("harness", false) => "Change how Orb speaks and plans",
                ("harness", true) => "调整 Orb 的说话和规划",
                ("secrets", false) => "Read keychain entry",
                ("secrets", true) => "读取钥匙串条目",
                ("network", false) => "Connect to",
                ("network", true) => "连接到",
                ("files.read", false) => "Read files in",
                ("files.read", true) => "读取文件",
                ("files.write", false) => "Write files in",
                ("files.write", true) => "写入文件",
                ("settings", false) => "Change settings",
                ("settings", true) => "更改设置",
                ("feed", false) => "Post to the Feed",
                ("feed", true) => "发布动态",
                ("speak", false) => "Speak unprompted",
                ("speak", true) => "主动开口",
                (other, _) => other,
            };
            format!("{verb} {}", s(p, "scope")).trim().to_owned()
        })
        .collect::<Vec<_>>()
        .join("\n");
    let (title, on, no) = if zh {
        (format!("开启{name}？"), "开启", "暂不")
    } else {
        (format!("Turn on {name}?"), "Turn on", "Not now")
    };
    let option = record.proposal.to_string();
    json!({"ID":format!("plugin-{id}"),"Kind":"suggestion","Title":title,"Body":grants,
        "Plugin":id,"Source":"Plugins","CreatedAt":record.updated(),
        "Actions":[{"ID":"on","Label":on,"Kind":"plugin-on","Ref":id,"Option":option,"Primary":true},
        {"ID":"not-now","Label":no,"Kind":"reject","Ref":id,"Option":option}]})
}
