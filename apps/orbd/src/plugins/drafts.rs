//! Offline, declarative self-improvement. The planner can edit inert text,
//! run static checks, and request a decision. Only the authenticated desktop
//! can make that decision. Neither checks nor a planner's account of user
//! intent are evidence of approval. No evaluator or provider is invoked.
use super::*;
use sha2::{Digest, Sha256};

const PREFIX: &str = "harness-review-";
const SPEC: &str = "Write orb-plugin.json (spec 1). Use an unreserved id, name, semantic version, description, permissions [\"harness\"], and contributes. Only prompts [{slot,file}] and patches [{plugin,settings}] for configurable built-ins are allowed. Prompt files must be Markdown. Use append-only fragments in voice.instructions, voice.persona, agent.main, agent.worker, surface.writing or memory.consolidate. No executable, test data, scoring, grants, or activation. Write the full candidate, then check and propose it. Only the desktop user may approve.";
const TOOLS: &[(&str, &str, &[&str])] = &[
    (
        "orb_plugin_list",
        "List plugin ids, generations and draft status.",
        &[],
    ),
    (
        "orb_plugin_view",
        "Inspect a draft or the current plugin metadata.",
        &["id"],
    ),
    (
        "orb_plugin_spec",
        "Read the permitted declarative draft format.",
        &[],
    ),
    (
        "orb_plugin_write",
        "Write one text file to a private, inactive plugin draft.",
        &["id", "path", "content"],
    ),
    (
        "orb_plugin_check",
        "Validate a draft offline. Does not run an evaluation or grant approval.",
        &["id"],
    ),
    (
        "orb_plugin_propose",
        "Submit the exact checked draft for human review. Never activates a change.",
        &["id", "why"],
    ),
    (
        "orb_plugin_discard",
        "Discard an unsubmitted draft only.",
        &["id"],
    ),
];

#[derive(Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub(super) struct Drafts {
    items: BTreeMap<String, Draft>,
    declined: BTreeMap<String, String>,
}

#[derive(Clone, Serialize, Deserialize, Default)]
struct Draft {
    base: String,
    files: BTreeMap<String, String>,
    attempts: u8,
    at: String,
    why: String,
    checked: String,
    review: String,
}

fn hash(v: &impl Serialize) -> Result<String> {
    Ok(format!("{:x}", Sha256::digest(serde_json::to_vec(v)?)))
}

fn base(db: &Registry) -> Result<String> {
    // Include effective inputs and the last change to distinguish an ABA
    // rollback. Draft creation never alters the live generation or its history.
    hash(&(&db.plugins, db.changes.first().map(|v| s(v, "id"))))
}

fn eligible(db: &Registry, id: &str) -> Result<()> {
    ensure!(
        valid_id(id) && !catalog::builtin(id),
        "Use a non-reserved plugin ID."
    );
    if let Some(r) = db.plugins.get(id) {
        ensure!(
            r.source == "orb"
                && !r.dev
                && r.proposal == 0
                && r.queued == 0
                && r.granted.iter().all(|p| p["kind"] == "harness")
                && r.package.as_ref().is_some_and(|p| p.manifest["contributes"]
                    .as_object()
                    .is_some_and(|groups| groups
                        .keys()
                        .all(|key| matches!(key.as_str(), "prompts" | "patches")))),
            "Only a settled, Orb-authored plugin may be revised."
        );
    }
    Ok(())
}

fn valid_file(path: &str) -> bool {
    if path == disk::MANIFEST {
        return true;
    }
    path.len() <= 160
        && path.ends_with(".md")
        && path.split('/').count() <= 6
        && path.split('/').all(|p| {
            !p.starts_with('.')
                && !p.is_empty()
                && p.bytes()
                    .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'_' | b'-' | b'.'))
        })
}

impl Draft {
    fn digest(&self, id: &str) -> Result<String> {
        hash(&(id, &self.base, &self.files))
    }

    fn checked_dir(&self, id: &str, db: &Registry) -> Result<tempfile::TempDir> {
        eligible(db, id)?;
        ensure!(
            self.base == base(db)?,
            "The harness changed. Discard this draft and start again."
        );
        ensure!(
            self.files.len() <= 8 && self.files.values().map(String::len).sum::<usize>() <= 24576,
            "Draft size exceeded."
        );
        let manifest = self
            .files
            .get(disk::MANIFEST)
            .context("Write orb-plugin.json first.")?;
        let m: Value = serde_json::from_str(manifest).context("Invalid plugin manifest.")?;
        ensure!(
            m["permissions"] == json!(["harness"])
                && m.as_object().is_some_and(|obj| obj.keys().all(|k| matches!(
                    k.as_str(),
                    "spec"
                        | "id"
                        | "name"
                        | "description"
                        | "version"
                        | "permissions"
                        | "contributes"
                ))),
            "Draft permissions must be exactly harness."
        );
        let c = &m["contributes"];
        let groups = c.as_object().context("Missing draft contributions.")?;
        ensure!(
            groups
                .keys()
                .all(|k| matches!(k.as_str(), "prompts" | "patches"))
                && (!list(&c["prompts"]).is_empty() || !list(&c["patches"]).is_empty()),
            "Only prompt fragments and built-in setting patches can be reviewed."
        );
        let mut files = std::collections::BTreeSet::from([disk::MANIFEST]);
        for prompt in list(&c["prompts"]) {
            let path = s(prompt, "file");
            ensure!(
                path.ends_with(".md") && valid_file(path) && s(prompt, "mode").is_empty(),
                "Draft prompts must append local Markdown."
            );
            files.insert(path);
        }
        ensure!(
            self.files.keys().map(String::as_str).eq(files),
            "Include exactly the declared prompt files."
        );
        for patch in list(&c["patches"]) {
            let target = s(patch, "plugin");
            ensure!(
                catalog::builtin(target) && !catalog::protected(target),
                "Protected or unknown patch target."
            );
        }
        // Materialize only the JSON object and declared Markdown, in a fresh
        // private directory. No paths into an existing tree or user checkout.
        let dir = tempfile::tempdir()?;
        for (path, text) in &self.files {
            ensure!(valid_file(path), "Invalid draft path.");
            let dest = dir.path().join(path);
            fs::create_dir_all(dest.parent().context("Missing draft parent.")?)?;
            fs::write(dest, text)?;
        }
        let package = manifest::check(dir.path(), Some(id))?;
        db.validate_scope(id, &package)?;
        Ok(dir)
    }

    fn status(&self) -> &str {
        if !self.review.is_empty() {
            "proposed"
        } else {
            "draft"
        }
    }
}

impl Drafts {
    pub(super) fn feed(&self, zh: bool) -> Vec<Value> {
        self.items.iter().filter(|(_,d)|!d.review.is_empty()).map(|(id,d)|{
            let (title,warning,accept,decline)=if zh{
                (format!("审查 Orb 生成的修改 {id}"),"需要 harness 权限。只通过静态检查，未运行评测。以下理由和文件内容由模型提供。","批准并启用","拒绝")
            }else{
                (format!("Review generated change to {id}"),"Requires harness permission. Static checks only. No evaluation has run. The model supplied the explanation and files below.","Approve and activate","Reject")
            };
            let mut body=format!("{warning}\n\n{}",d.why);
            for(path,text) in &d.files{body.push_str(&format!("\n\n{path}\n{text}"));}
            json!({"ID":d.review,"Plugin":id,"Source":"Plugins","Kind":"suggestion","CreatedAt":d.at,
                "Title":title,"Body":body,"Actions":[
                    {"ID":"not-now","Label":decline,"Kind":"reject","Ref":id},
                    {"ID":"on","Label":accept,"Kind":"plugin-on","Ref":id,"Option":d.review}]})
        }).collect()
    }

    pub(super) fn project(&self, db: &Registry, plugins: &mut Vec<Value>) {
        for (id, d) in &self.items {
            if !db.plugins.contains_key(id) {
                plugins.push(json!({"id":id,"name":id,"source":"orb","status":d.status(),"optional":true,"updated_at":d.at}));
            }
        }
    }
}

impl Plugins {
    pub fn planner_tools() -> Vec<Value> {
        TOOLS.iter().map(|(name,desc,required)|{
            let mut fields=json!({});
            for key in *required{fields[*key]=json!({"type":"string"});}
            json!({"type":"function","function":{"name":name,"description":desc,
                "parameters":{"type":"object","required":required,"properties":fields,"additionalProperties":false}}})
        }).collect()
    }

    pub async fn call_planner(&self, name: &str, args: &Value) -> Result<Value> {
        let (_, _, fields) = TOOLS
            .iter()
            .find(|(tool, _, _)| *tool == name)
            .context("Unsupported draft operation.")?;
        let map = args.as_object().context("Expected draft arguments.")?;
        ensure!(
            map.len() == fields.len() && fields.iter().all(|k| args[*k].is_string()),
            "Missing or unsupported draft fields. Model assertions cannot grant consent."
        );
        if name == "orb_plugin_spec" {
            return Ok(json!({"spec":SPEC}));
        }
        let _writer = self.0.write.lock().await;
        ensure!(
            !self.0.shutdown.is_cancelled(),
            "Plugin manager is stopping."
        );
        let mut db = self.0.db.read().clone();
        let id = s(args, "id");
        if name == "orb_plugin_list" {
            let installed=db.plugins.iter().map(|(id,r)|json!({"id":id,"source":r.source,"generation":r.live,"enabled":r.active(id)})).collect::<Vec<_>>();
            let drafts = db
                .drafts
                .items
                .iter()
                .map(|(id, d)| json!({"id":id,"status":d.status()}))
                .collect::<Vec<_>>();
            return Ok(json!({"installed":installed,"drafts":drafts}));
        }
        if name == "orb_plugin_view" {
            if let Some(d) = db.drafts.items.get(id) {
                return Ok(
                    json!({"id":id,"status":d.status(),"files":d.files,"attempts":d.attempts}),
                );
            }
            let r = db.record(id)?;
            return Ok(
                json!({"id":id,"name":r.name(id),"source":r.source,"generation":r.live,"enabled":r.active(id)}),
            );
        }
        let mut draft = db.drafts.items.get(id).cloned().unwrap_or_default();
        ensure!(
            draft.review.is_empty(),
            "A pending review belongs to the user."
        );
        if name == "orb_plugin_discard" {
            db.drafts.items.remove(id).context("No draft to discard.")?;
            self.commit(db)?;
            return Ok(json!({"id":id,"status":"discarded"}));
        }
        ensure!(
            !self.0.drafts_disabled.load(Ordering::Acquire),
            "Self-improvement is off."
        );
        eligible(&db, id)?;
        let generation = base(&db)?;
        if draft.base.is_empty() {
            ensure!(
                name == "orb_plugin_write" && db.drafts.items.len() < 16,
                "No draft, or draft limit reached."
            );
            draft.base = generation.clone();
        }
        ensure!(
            draft.base == generation,
            "The harness changed. Discard this draft and start again."
        );
        ensure!(
            draft.attempts < 3,
            "Three failed checks. Discard the draft before starting over."
        );
        draft.at = now();
        let result = match name {
            "orb_plugin_write" => {
                let path = s(args, "path");
                let content = s(args, "content");
                ensure!(
                    valid_file(path) && content.len() <= 24576 && !content.contains('\0'),
                    "Invalid draft path or content."
                );
                draft.files.insert(path.into(), content.into());
                ensure!(
                    draft.files.len() <= 8
                        && draft.files.values().map(String::len).sum::<usize>() <= 24576,
                    "Draft size exceeded."
                );
                draft.checked.clear();
                json!({"id":id,"status":"draft","path":path})
            }
            "orb_plugin_check" => match draft.checked_dir(id, &db) {
                Ok(_) => {
                    draft.checked = draft.digest(id)?;
                    json!({"id":id,"status":"checked","evaluated":false,"active":false})
                }
                Err(e) => {
                    draft.attempts += 1;
                    draft.checked.clear();
                    json!({"id":id,"status":"invalid","problem":e.to_string(),"attempts_left":3-draft.attempts})
                }
            },
            "orb_plugin_propose" => {
                let why = s(args, "why").trim();
                ensure!(
                    !why.is_empty() && why.chars().count() <= 800,
                    "Explain why in at most 800 characters."
                );
                ensure!(
                    draft.checked == draft.digest(id)?,
                    "Check this exact draft before proposing it."
                );
                ensure!(
                    db.drafts.declined.get(id) != Some(&draft.checked),
                    "This draft was declined."
                );
                draft.checked_dir(id, &db)?;
                draft.review = format!("{PREFIX}{}", Uuid::new_v4());
                draft.why = why.into();
                json!({"id":id,"status":"awaiting_user","evaluated":false,"active":false})
            }
            _ => bail!("Unsupported operation."),
        };
        db.drafts.items.insert(id.to_owned(), draft);
        self.commit(db)?;
        Ok(result)
    }

    pub(super) async fn review_draft(&self, key: &str, option: &str) -> Result<bool> {
        if !key.starts_with(PREFIX) {
            return Ok(false);
        }
        ensure!(
            matches!(option, "on" | "not-now"),
            "Unknown review decision."
        );
        let _writer = self.0.write.lock().await;
        ensure!(
            !self.0.shutdown.is_cancelled(),
            "Plugin manager is stopping."
        );
        let mut db = self.0.db.read().clone();
        let id = db
            .drafts
            .items
            .iter()
            .find(|(_, d)| d.review == key)
            .map(|(id, _)| id.clone())
            .context("This review has expired.")?;
        let draft = db.drafts.items.remove(&id).context("Missing review.")?;
        if option == "not-now" {
            db.drafts.declined.insert(id, draft.checked);
            self.commit(db)?;
            return Ok(true);
        }
        ensure!(
            !self.0.drafts_disabled.load(Ordering::Acquire) && !self.0.busy.load(Ordering::Acquire),
            "Enable self-improvement and wait for the current turn to finish."
        );
        ensure!(
            draft.checked == draft.digest(&id)?,
            "The proposed files changed."
        );
        let dir = draft.checked_dir(&id, &db)?;
        let prior = db.plugins.get(&id).cloned();
        let mut record = prior.clone().unwrap_or_else(|| Record {
            source: "orb".into(),
            installed_at: now(),
            ..Record::default()
        });
        let pkg = Arc::new(disk::archive(
            &self.0.dir,
            dir.path(),
            Some(&id),
            &mut record,
        )?);
        // The capability is conferred here, once, by the user's decision.
        record.granted = vec![catalog::permission("harness", true)?];
        record.live = record.latest();
        db.plugins.insert(id.clone(), record);
        self.stage(&mut db, &id, pkg).await?;
        let kind = if prior.is_some() {
            "updated"
        } else {
            "installed"
        };
        db.change(&id, kind, prior.as_ref(), None);
        db.changes[0]["by"] = "orb".into();
        self.commit(db)?;
        Ok(true)
    }
}
