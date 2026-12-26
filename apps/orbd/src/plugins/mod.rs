//! Native plugin host. Port of orbd/infrastructure/plugins and core/plugin.
//! Keep immutable generation content separate from live handles and the
//! editable directory. A failed stage never takes down a working scope.
mod catalog;
mod compat;
mod disk;
mod drafts;
mod lifecycle;
mod manifest;
mod projection;
mod stage;
#[cfg(test)]
mod tests;
mod web;

use crate::{runtime::Runtime, store::now};
use anyhow::{Context, Result, bail, ensure};
use parking_lot::RwLock;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::{
    collections::{BTreeMap, HashMap},
    fs,
    path::{Path, PathBuf},
    sync::{
        Arc,
        atomic::{AtomicBool, AtomicU16, Ordering},
    },
    time::Duration,
};
use tokio::sync::{Mutex, watch};
use tokio_util::sync::CancellationToken;
use uuid::Uuid;

fn s<'a>(v: &'a Value, key: &str) -> &'a str {
    v[key].as_str().unwrap_or("")
}
fn list(v: &Value) -> &[Value] {
    v.as_array().map(Vec::as_slice).unwrap_or_default()
}
fn valid_id(id: &str) -> bool {
    id.len() >= 2 && manifest::valid_name(id)
}

#[derive(Clone)]
pub struct Plugins(Arc<Inner>);

struct Inner {
    dir: PathBuf,
    shutdown: CancellationToken,
    changes: watch::Sender<u64>,
    db: RwLock<Registry>,
    // Serialize writers without blocking readers during process startup.
    write: Mutex<()>,
    signing_key: [u8; 32],
    port: AtomicU16,
    running: AtomicBool,
    language: RwLock<String>,
    busy: AtomicBool,
    drafts_disabled: AtomicBool,
}

#[derive(Default, Clone)]
struct Registry {
    plugins: BTreeMap<String, Record>,
    changes: Vec<Value>,
    undo: BTreeMap<String, Value>,
    drafts: drafts::Drafts,
}

#[derive(Default, Clone, Serialize, Deserialize)]
#[serde(default)]
struct Record {
    enabled: bool,
    granted: Vec<Value>,
    live: u64,
    dev: bool,
    path: PathBuf,
    settings: Value,
    source: String,
    installed_at: String,
    proposal: u64,
    queued: u64,
    asked: Vec<Value>,
    generations: Vec<Value>,
    digest: String,
    #[serde(skip)]
    package: Option<Arc<Package>>,
    #[serde(skip)]
    scope: Option<Arc<stage::Scope>>,
    #[serde(skip)]
    problem: String,
}

impl Record {
    fn latest(&self) -> u64 {
        self.generations
            .iter()
            .filter_map(|g| g["n"].as_u64())
            .max()
            .unwrap_or(0)
    }
    fn pick(&self) -> u64 {
        if self.live > 0 {
            self.live
        } else {
            self.latest()
        }
    }
    fn name<'a>(&'a self, id: &'a str) -> &'a str {
        self.package
            .as_ref()
            .map(|pkg| s(&pkg.manifest, "name"))
            .unwrap_or(id)
    }
    fn updated(&self) -> &str {
        self.generations
            .first()
            .map(|g| s(g, "at"))
            .unwrap_or(&self.installed_at)
    }
    fn active(&self, id: &str) -> bool {
        self.enabled && (catalog::builtin(id) || self.scope.is_some())
    }
    fn schema(&self, id: &str) -> Value {
        if catalog::builtin(id) {
            catalog::schema(id)
        } else {
            self.package
                .as_ref()
                .map(|p| p.manifest["settings"].clone())
                .unwrap_or_default()
        }
    }
}

#[derive(Default)]
struct Package {
    dir: PathBuf,
    manifest: Value,
    permissions: Vec<Value>,
    contributions: Vec<Value>,
    views: Vec<Value>,
    prompts: Vec<(String, String, bool)>,
    sources: BTreeMap<String, Value>,
    entries: BTreeMap<String, String>,
    zh: BTreeMap<String, String>,
}

impl Package {
    fn items(&self, key: &str) -> &[Value] {
        list(&self.manifest["contributes"][key])
    }
}

impl Registry {
    fn record(&self, id: &str) -> Result<&Record> {
        self.plugins
            .get(id)
            .context("That plugin is not installed.")
    }
    fn record_mut(&mut self, id: &str) -> Result<&mut Record> {
        self.plugins
            .get_mut(id)
            .context("That plugin is not installed.")
    }
    fn active(&self) -> Vec<(&str, &Record, &Package)> {
        let mut active = self
            .plugins
            .iter()
            .filter_map(|(id, r)| {
                if !r.active(id) {
                    return None;
                }
                Some((id.as_str(), r, r.package.as_deref()?))
            })
            .collect::<Vec<_>>();
        active.sort_by_key(|(_, r, _)| &r.installed_at);
        active
    }

    fn validate_scope(&self, id: &str, pkg: &Package) -> Result<()> {
        for req in list(&pkg.manifest["requires"]) {
            let mut parts = req
                .as_str()
                .context("Missing dependency ID.")?
                .splitn(2, '@');
            let dep = parts.next().unwrap_or_default();
            ensure!(
                dep != id && self.record(dep)?.active(dep),
                "Required plugin is off."
            );
            if let Some(range) = parts.next() {
                let version = self
                    .record(dep)?
                    .package
                    .as_ref()
                    .map(|p| s(&p.manifest, "version"))
                    .unwrap_or("1.0.0");
                ensure!(
                    semver::VersionReq::parse(range)?.matches(&semver::Version::parse(version)?),
                    "Incompatible plugin dependency."
                );
            }
        }
        let mut patches = std::collections::HashSet::new();
        let mut slots: HashMap<&str, (usize, bool)> = HashMap::new();
        for package in self
            .active()
            .into_iter()
            .filter(|(owner, _, _)| *owner != id)
            .map(|(_, _, pkg)| pkg)
            .chain(std::iter::once(pkg))
        {
            for patch in package.items("patches") {
                let target = s(patch, "plugin");
                ensure!(
                    !catalog::protected(target),
                    "Protected plugin cannot be changed."
                );
                let schema = if target == id {
                    pkg.manifest["settings"].clone()
                } else {
                    self.record(target)?.schema(target)
                };
                catalog::values(&schema, &Value::Null, &patch["settings"])?;
                for key in patch["settings"]
                    .as_object()
                    .context("Invalid patch.")?
                    .keys()
                {
                    ensure!(
                        patches.insert((target, key)),
                        "Another plugin already changes {key}."
                    );
                }
            }
            for (slot, text, replace) in &package.prompts {
                let (used, replaced) = slots.entry(slot).or_default();
                ensure!(
                    !*replaced && (!*replace || *used == 0),
                    "Conflicting prompt replacements."
                );
                *used += text.chars().count() + if *used == 0 { 0 } else { 2 };
                ensure!(
                    *used <= manifest::budget(slot)?,
                    "Combined prompt exceeds its slot."
                );
                *replaced = *replace;
            }
        }
        Ok(())
    }

    fn change(&mut self, id: &str, kind: &str, old: Option<&Record>, undo_of: Option<&str>) {
        let change = Uuid::new_v4().to_string();
        for ch in &mut self.changes {
            if ch["plugin"] == id {
                ch["undoable"] = false.into();
                if Some(s(ch, "id")) == undo_of {
                    ch["undone"] = change.clone().into();
                }
            }
        }
        let name = self
            .plugins
            .get(id)
            .or(old)
            .map(|r| r.name(id))
            .unwrap_or(id);
        let title = match kind {
            "installed" => "Installed",
            "updated" => "Updated",
            "enabled" => "Turned on",
            "disabled" => "Turned off",
            "removed" => "Removed",
            "rollback" => "Rolled back",
            "tuned" => "Configured",
            _ => "Changed",
        };
        self.changes.insert(
            0,
            json!({"id":change,"at":now(),"kind":kind,"plugin":id,"by":"user",
            "title":format!("{title} {name}"),"undoable":undo_of.is_none()}),
        );
        self.changes.truncate(200);
        self.undo.retain(|_, v| v["plugin"] != id);
        if undo_of.is_none() {
            self.undo.insert(change,json!({"kind":kind,"plugin":id,"prior":old,"previous":old.map(|r|r.live).unwrap_or(0),
                "settings":old.map(|r|&r.settings),"enabled":old.is_some_and(|r|r.enabled)}));
        }
    }
}

impl Plugins {
    pub fn open(
        dir: &Path,
        changes: watch::Sender<u64>,
        shutdown: CancellationToken,
    ) -> Result<Self> {
        let root = dir.join("plugins");
        let db = disk::open(&root)?;
        let mut signing_key = [0; 32];
        getrandom::fill(&mut signing_key)
            .map_err(|_| anyhow::anyhow!("Plugin signing key unavailable."))?;
        Ok(Self(Arc::new(Inner {
            dir: root,
            shutdown,
            changes,
            db: RwLock::new(db),
            write: Mutex::new(()),
            signing_key,
            port: AtomicU16::new(0),
            running: AtomicBool::new(false),
            language: RwLock::new("en".into()),
            busy: AtomicBool::new(false),
            drafts_disabled: AtomicBool::new(false),
        })))
    }

    fn touch(&self) {
        self.0
            .changes
            .send_modify(|revision| *revision = revision.wrapping_add(1));
    }

    fn commit(&self, db: Registry) -> Result<()> {
        disk::save(&self.0.dir, &db)?;
        *self.0.db.write() = db;
        self.touch();
        Ok(())
    }

    pub fn start(&self, rt: Runtime) {
        if self.0.running.swap(true, Ordering::AcqRel) {
            return;
        }
        let manager = self.clone();
        *self.0.language.write() = s(&rt.settings(), "Language").to_owned();
        self.0
            .drafts_disabled
            .store(rt.settings()["SelfImprove"] == "off", Ordering::Release);
        tokio::spawn(async move {
            let work = async {
                manager.restore().await;
                let mut seen = HashMap::new();
                loop {
                    tokio::time::sleep(Duration::from_millis(750)).await;
                    *manager.0.language.write() = s(&rt.settings(), "Language").to_owned();
                    manager.0.busy.store(rt.plugin_busy(), Ordering::Release);
                    manager
                        .0
                        .drafts_disabled
                        .store(rt.settings()["SelfImprove"] == "off", Ordering::Release);
                    if !rt.plugin_busy() {
                        manager.watch(&mut seen).await;
                    }
                }
            };
            tokio::select! {_ = manager.0.shutdown.cancelled()=>{},_ = work=>{}}
            for record in manager.0.db.write().plugins.values_mut() {
                record.scope = None;
            }
        });
    }

    async fn restore(&self) {
        let _lock = self.0.write.lock().await;
        let mut db = self.0.db.read().clone();
        let mut pending = db
            .plugins
            .iter()
            .filter(|(id, r)| !catalog::builtin(id) && r.enabled && r.live > 0)
            .map(|(id, _)| id.clone())
            .collect::<Vec<_>>();
        while !pending.is_empty() {
            let count = pending.len();
            let mut retry = Vec::new();
            for id in pending {
                let Ok(record) = db.record(&id) else { continue };
                let Some(pkg) = record.package.clone() else {
                    continue;
                };
                if let Err(error) = db.validate_scope(&id, &pkg) {
                    db.plugins.get_mut(&id).unwrap().problem = error.to_string();
                    retry.push(id);
                    continue;
                }
                if let Err(error) = self.stage(&mut db, &id, pkg).await {
                    db.plugins.get_mut(&id).unwrap().problem = error.to_string();
                }
            }
            if retry.len() == count {
                break;
            }
            pending = retry;
        }
        *self.0.db.write() = db;
        self.touch();
    }

    async fn watch(&self, seen: &mut HashMap<String, String>) {
        let queued = self
            .0
            .db
            .read()
            .plugins
            .iter()
            .filter(|(_, r)| r.queued > 0)
            .map(|(id, _)| id.clone())
            .collect::<Vec<_>>();
        for id in queued {
            let _ = self.mutate("promote", &json!({"id":id})).await;
        }
        let active = self
            .0
            .db
            .read()
            .plugins
            .iter()
            .filter(|(_, r)| r.enabled && r.dev && r.proposal == 0)
            .map(|(id, r)| (id.clone(), r.path.clone(), r.digest.clone()))
            .collect::<Vec<_>>();
        for (id, path, digest) in active {
            let Ok(Ok(current)) = tokio::task::spawn_blocking(move || disk::digest(&path)).await
            else {
                continue;
            };
            if current == digest {
                seen.remove(&id);
                continue;
            }
            if seen.insert(id.clone(), current.clone()) != Some(current) {
                continue;
            }
            let result = self.mutate("watch", &json!({"id":id})).await;
            if let Err(error) = result {
                if let Some(record) = self.0.db.write().plugins.get_mut(&id) {
                    record.problem = error.to_string();
                }
                self.touch();
            }
            seen.remove(&id);
        }
        let scopes = self
            .0
            .db
            .read()
            .active()
            .into_iter()
            .filter_map(|(_, r, _)| r.scope.clone())
            .collect::<Vec<_>>();
        for scope in scopes {
            if scope.refresh_due().await {
                self.touch();
            }
            if scope.unhealthy() {
                let _ = self
                    .mutate(
                        "recover",
                        &json!({"id":s(&scope.pkg.manifest,"id"),"n":scope.n}),
                    )
                    .await;
            }
        }
    }

    async fn stage(&self, db: &mut Registry, id: &str, pkg: Arc<Package>) -> Result<()> {
        db.validate_scope(id, &pkg)?;
        let record = db.record(id)?;
        ensure!(
            pkg.permissions
                .iter()
                .all(|p| catalog::has(&record.granted, p)),
            "New permissions need approval."
        );
        let lang = self.0.language.read().clone();
        let settings = if pkg.manifest["settings"].is_object() {
            catalog::values(&pkg.manifest["settings"], &record.settings, &Value::Null)?
        } else {
            json!({})
        };
        let scope = stage::Scope::open(pkg.clone(), record.live, &settings, &lang).await?;
        let record = db.record_mut(id)?;
        record.enabled = true;
        record.proposal = 0;
        record.asked.clear();
        record.package = Some(pkg);
        record.scope = Some(Arc::new(scope));
        record.problem.clear();
        Ok(())
    }

    pub fn enabled(&self, id: &str) -> bool {
        self.0
            .db
            .read()
            .plugins
            .get(id)
            .is_some_and(|r| r.active(id))
    }

    pub fn prompt(&self, slot: &str) -> String {
        self.0
            .db
            .read()
            .active()
            .iter()
            .flat_map(|(_, _, pkg)| pkg.prompts.iter())
            .filter(|(name, _, _)| name == slot)
            .map(|(_, body, _)| body.as_str())
            .collect::<Vec<_>>()
            .join("\n\n")
    }

    pub fn effective(&self, id: &str) -> Value {
        let db = self.0.db.read();
        let Some(record) = db.plugins.get(id) else {
            return json!({});
        };
        let schema = record.schema(id);
        let mut settings =
            catalog::values(&schema, &record.settings, &Value::Null).unwrap_or_else(|_| json!({}));
        for (_, _, pkg) in db.active() {
            for patch in pkg.items("patches").iter().filter(|p| p["plugin"] == id) {
                if let Ok(values) = catalog::values(&schema, &settings, &patch["settings"]) {
                    settings = values;
                }
            }
        }
        settings
    }

    pub fn feed(&self) -> Vec<Value> {
        let zh = *self.0.language.read() == "zh-Hans";
        let db = self.0.db.read();
        let mut feed = db.drafts.feed(zh);
        feed.extend(
            db.plugins
                .iter()
                .filter(|(_, r)| r.proposal > 0)
                .map(|(id, r)| catalog::feed(id, r, zh)),
        );
        feed
    }

    pub async fn act(&self, key: &str, option: &str) -> Result<bool> {
        if self.review_draft(key, option).await? {
            return Ok(true);
        }
        let Some(id) = key.strip_prefix("plugin-") else {
            return Ok(false);
        };
        if !self
            .0
            .db
            .read()
            .plugins
            .get(id)
            .is_some_and(|r| r.proposal > 0)
        {
            return Ok(false);
        }
        ensure!(
            matches!(option, "on" | "not-now"),
            "Invalid plugin decision."
        );
        self.mutate("answer", &json!({"id":id,"answer":option}))
            .await?;
        Ok(true)
    }

    pub async fn dispatch(&self, rt: Runtime, method: &str, args: Value) -> Result<Value> {
        self.0.busy.store(rt.plugin_busy(), Ordering::Release);
        if matches!(method, "runViewAction" | "callViewAction") {
            let result = self.action(rt, &args).await?;
            return Ok(if method == "callViewAction" {
                result
            } else {
                Value::Null
            });
        }
        self.mutate(method, &args).await?;
        Ok(Value::Null)
    }
}
