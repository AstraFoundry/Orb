use super::*;

impl Plugins {
    pub fn snapshot(&self) -> Value {
        let db = self.0.db.read();
        let zh = *self.0.language.read() == "zh-Hans";
        let mut plugins = vec![];
        let mut views = vec![];
        let mut tools = vec![];
        let mut themes = vec![];
        let mut patches: BTreeMap<String, Vec<Value>> = BTreeMap::new();
        for (id, r, pkg) in db.active() {
            let Some(scope) = &r.scope else { continue };
            for mut view in scope.views.read().iter().cloned() {
                if let Some(entry) = view.as_object_mut().and_then(|m| m.remove("entry")) {
                    view["web"] = self
                        .web_path(id, r.live, entry.as_str().unwrap_or(""))
                        .into();
                }
                if view["updated_at"].is_null() {
                    view["updated_at"] = r.updated().into();
                }
                if zh
                    && !pkg.zh.is_empty()
                    && let Some(tree) = view.get_mut("tree")
                {
                    let mut translated = tree.clone();
                    localize(&mut translated, &pkg.zh);
                    if manifest::validate_tree(&translated).is_ok() {
                        *tree = translated;
                    }
                }
                views.push(view);
            }
            for mut tool in pkg.items("tools").iter().cloned() {
                let pages = tool.as_object_mut().and_then(|m| m.remove("pages"));
                let action = tool.as_object_mut().and_then(|m| m.remove("action"));
                tools.push(json!({"plugin":id,"tool":tool,"pages":pages,"action":action}));
            }
            for mut theme in pkg.items("themes").iter().cloned() {
                theme["plugin"] = id.into();
                themes.push(theme);
            }
            for patch in pkg.items("patches") {
                if let Some(settings) = patch["settings"].as_object() {
                    for (key, value) in settings {
                        patches
                            .entry(s(patch, "plugin").into())
                            .or_default()
                            .push(json!({"key":key,"value":value,"by":id}));
                    }
                }
            }
        }
        let mut decorate = |id: &str, r: &Record, mut p: Value| {
            let schema = r.schema(id);
            if let Ok(values) = catalog::values(&schema, &r.settings, &Value::Null) {
                p["settings"] = json!({"schema":schema,"values":values});
            }
            if let Some(changes) = patches.remove(id) {
                p["patched"] = json!(changes);
            }
            p["updated_at"] = r.updated().into();
            p
        };
        for &(id, en, zh_name, icon, desc) in catalog::BUILT_INS {
            let r = &db.plugins[id];
            plugins.push(decorate(id,r,json!({"id":id,"name":if zh{zh_name}else{en},"icon":icon,"description":desc,
                "source":"builtin","optional":catalog::optional(id),"protected":catalog::protected(id),"status":if r.enabled{"on"}else{"off"}})));
        }
        let mut extra = vec![];
        for (id, r) in db.plugins.iter().filter(|(id, _)| !catalog::builtin(id)) {
            let status = if r.active(id) {
                "on"
            } else if r.proposal > 0 {
                "proposed"
            } else if !r.problem.is_empty() {
                if r.live > 0 { "failed" } else { "invalid" }
            } else {
                "off"
            };
            let mut generations = r.generations.clone();
            for generation in &mut generations {
                generation["live"] = (r.active(id) && generation["n"] == r.live).into();
                if let Some(g) = generation.as_object_mut() {
                    g.remove("digest");
                    g.remove("bullets");
                }
            }
            let mut p = json!({"id":id,"name":r.name(id),"source":r.source,"status":status,
                "optional":true,"generation":r.live,"generations":generations,"path":r.path});
            if !r.problem.is_empty() {
                p["problems"] = json!([{"message":r.problem}]);
            }
            if let Some(pkg) = &r.package {
                for field in ["icon", "description", "version"] {
                    p[field] = s(&pkg.manifest, field).into();
                }
                p["contributes"] = json!(pkg.contributions);
                let mut permissions = pkg.permissions.clone();
                for perm in &mut permissions {
                    perm["granted"] = catalog::has(&r.granted, perm).into();
                }
                p["permissions"] = json!(permissions);
            }
            extra.push(decorate(id, r, p));
        }
        db.drafts.project(&db, &mut extra);
        extra.sort_by(|a, b| s(a, "name").cmp(s(b, "name")));
        plugins.extend(extra);
        json!({"Plugins":plugins,"Views":views,"Tools":tools,"Themes":themes,"Changes":db.changes})
    }
}

/// Translate human-readable labels only. Data keys, tool names, option
/// values, commands and action arguments must keep their original meaning.
fn localize(node: &mut Value, table: &BTreeMap<String, String>) {
    let replace = |node: &mut Value, key: &str| {
        let label = s(node, key);
        if !label.is_empty()
            && let Some(value) = table.get(label)
            && !value.trim().is_empty()
            && value.chars().count() <= 2000
        {
            node[key] = json!(value);
        }
    };
    for key in [
        "text",
        "title",
        "detail",
        "label",
        "value",
        "trailing",
        "placeholder",
    ] {
        replace(node, key);
    }
    if let Some(action) = node.get_mut("action") {
        replace(action, "text");
        replace(action, "confirm");
    }
    if let Some(options) = node.get_mut("options").and_then(Value::as_array_mut) {
        for option in options {
            replace(option, "label");
        }
    }
    if let Some(children) = node.get_mut("children").and_then(Value::as_array_mut) {
        for child in children {
            localize(child, table);
        }
    }
}
