//! Stage an archived generation without mutating the live registry. Only
//! after the files, permissions, settings and processes pass do we publish it.
use super::*;

impl Plugins {
    async fn install(&self, db: &mut Registry, source: &str) -> Result<()> {
        let source = source.trim();
        ensure!(
            !source.is_empty() && !source.starts_with('-'),
            "Invalid plugin source."
        );
        let clone = if disk::is_git(source) {
            Some(disk::clone_source(source).await?)
        } else {
            None
        };
        let path = clone
            .as_ref()
            .map(|tmp| tmp.path())
            .unwrap_or_else(|| Path::new(source))
            .canonicalize()?;
        ensure!(path.is_dir(), "Expected a plugin directory.");
        let import = if path.join(disk::MANIFEST).try_exists()? {
            None
        } else {
            Some(compat::import(&path)?)
        };
        let path = import
            .as_ref()
            .map(|dir| dir.path().to_owned())
            .unwrap_or(path);
        let mut record = Record {
            dev: clone.is_none() && import.is_none(),
            source: "user".into(),
            installed_at: now(),
            ..Record::default()
        };
        if record.dev {
            record.path = path.clone();
        }
        let id = serde_json::from_str::<Value>(&disk::read(&path, disk::MANIFEST)?)?["id"]
            .as_str()
            .context("Missing plugin identifier.")?
            .to_owned();
        ensure!(
            valid_id(&id) && !db.plugins.contains_key(&id),
            "Invalid or already installed plugin."
        );
        let package = disk::archive(&self.0.dir, &path, Some(&id), &mut record)?;
        if package.manifest["settings"].is_object() {
            record.settings =
                catalog::values(&package.manifest["settings"], &Value::Null, &Value::Null)?;
        }
        record.package = Some(Arc::new(package));
        db.plugins.insert(id.clone(), record);
        db.change(&id, "installed", None, None);
        Ok(())
    }

    async fn undo(&self, db: &mut Registry, change: &str) -> Result<()> {
        let entry = db
            .changes
            .iter()
            .find(|v| v["id"] == change && v["undoable"] == true)
            .context("That change can no longer be undone.")?;
        let id = s(entry, "plugin").to_owned();
        let data = db
            .undo
            .get(change)
            .context("This change has no rollback data.")?;
        ensure!(
            s(data, "plugin") == id && (catalog::builtin(&id) || valid_id(&id)),
            "Invalid undo record."
        );
        let current = db.plugins.get(&id).cloned();
        let kind = s(entry, "kind").to_owned();
        let mut previous = match data.get("prior") {
            Some(v) if !v.is_null() => Some(serde_json::from_value::<Record>(v.clone())?),
            _ if kind == "installed" => None,
            _ => {
                // Previous Go versions stored only the changed attributes.
                let mut record = current.clone().context("Original plugin is unavailable.")?;
                match kind.as_str() {
                    "enabled" | "disabled" => record.enabled = data["enabled"] == true,
                    "updated" | "rollback" => {
                        record.live = data["previous"]
                            .as_u64()
                            .context("Previous generation is unavailable.")?
                    }
                    "tuned" => record.settings = data["settings"].clone(),
                    _ => bail!("Original plugin is unavailable."),
                }
                Some(record)
            }
        };
        if let Some(record) = &mut previous {
            record.proposal = 0;
            record.queued = 0;
            record.asked.clear();
            if let Some(current) = &current {
                record.granted = current.granted.clone();
                record.generations = current.generations.clone();
                record.digest = current.digest.clone();
            }
            let package = if catalog::builtin(&id) {
                ensure!(
                    record.enabled || catalog::optional(&id),
                    "Required built-in plugin."
                );
                None
            } else {
                Some(Arc::new(disk::archived(
                    &self.0.dir,
                    &id,
                    record.pick(),
                    record,
                )?))
            };
            record.package = package.clone();
            record.scope = None;
            db.plugins.insert(id.clone(), record.clone());
            if record.enabled
                && let Some(pkg) = package
            {
                self.stage(db, &id, pkg).await?;
            }
        } else {
            ensure!(!catalog::builtin(&id), "Required built-in plugin.");
            db.plugins.remove(&id);
        }
        let reverse = match kind.as_str() {
            "installed" => "removed",
            "removed" => "installed",
            "enabled" => "disabled",
            "disabled" => "enabled",
            "tuned" => "tuned",
            _ => "rollback",
        };
        db.change(&id, reverse, current.as_ref(), Some(change));
        Ok(())
    }

    pub(super) async fn mutate(&self, method: &str, args: &Value) -> Result<()> {
        let _writer = self.0.write.lock().await;
        ensure!(
            !self.0.shutdown.is_cancelled(),
            "Plugin manager is stopping."
        );
        let mut db = self.0.db.read().clone();
        let id = s(args, "id");
        if method == "installPlugin" {
            self.install(&mut db, s(args, "text")).await?;
            return self.commit(db);
        }
        if method == "undoChange" {
            self.undo(&mut db, id).await?;
            return self.commit(db);
        }
        let old = db.record(id)?.clone();
        let mut prior = old.clone();
        let builtin = catalog::builtin(id);
        if method == "removePlugin" || (method == "enablePlugin" && args["on"] != true) {
            ensure!(
                !builtin || (method == "enablePlugin" && catalog::optional(id)),
                "This built-in plugin must stay installed and active."
            );
            for (_, _, pkg) in db.active() {
                ensure!(
                    !list(&pkg.manifest["requires"])
                        .iter()
                        .any(|x| x.as_str().and_then(|v| v.split('@').next()) == Some(id))
                        && !pkg.items("patches").iter().any(|p| p["plugin"] == id),
                    "An active plugin depends on this plugin."
                );
            }
            if method == "removePlugin" {
                // Developer directories are owned by the user. Archive bytes
                // stay available for undo, independent of that directory.
                db.plugins.remove(id);
                db.change(id, "removed", Some(&old), None);
            } else {
                if !old.enabled && old.proposal == 0 && old.queued == 0 {
                    return Ok(());
                }
                let p = db.record_mut(id)?;
                p.enabled = false;
                p.proposal = 0;
                p.asked.clear();
                p.queued = 0;
                p.scope = None;
                db.change(id, "disabled", Some(&old), None);
            }
            return self.commit(db);
        }
        if method == "configurePlugin" {
            ensure!(
                !catalog::protected(id) && args["raw"].is_object(),
                "Invalid plugin settings."
            );
            let updated = catalog::values(&old.schema(id), &old.settings, &args["raw"])?;
            db.record_mut(id)?.settings = updated;
            if !builtin && old.active(id) {
                let pkg = Arc::new(disk::archived(&self.0.dir, id, old.live, &old)?);
                self.stage(&mut db, id, pkg).await?;
            }
            db.change(id, "tuned", Some(&old), None);
            return self.commit(db);
        }
        if builtin {
            ensure!(
                method == "enablePlugin" && args["on"] == true,
                "Built-in plugins have no external generations."
            );
            if !old.enabled {
                db.record_mut(id)?.enabled = true;
                db.change(id, "enabled", Some(&old), None);
                self.commit(db)?;
            }
            return Ok(());
        }
        let mut kind = if old.enabled { "updated" } else { "enabled" };
        let record = db.record_mut(id)?;
        if old.proposal > 0 {
            ensure!(
                matches!(method, "answer" | "recover"),
                "Review the pending plugin version first."
            );
        }
        let generation = match method {
            "enablePlugin" => old.pick(),
            "watch" | "reloadPlugin" => {
                if method == "watch" && (!old.dev || !old.enabled) {
                    return Ok(());
                }
                let folder = if old.dev {
                    old.path.clone()
                } else {
                    self.0.dir.join(id)
                };
                if folder.is_dir() {
                    let pkg = disk::archive(&self.0.dir, &folder, Some(id), record)?;
                    if !old.enabled {
                        record.package = Some(Arc::new(pkg));
                    }
                } else {
                    ensure!(!old.dev, "Plugin source is unavailable.");
                }
                record.latest()
            }
            "rollbackPlugin" => {
                let n = args["n"].as_u64().context("Missing generation.")?;
                ensure!(
                    n > 0 && n != old.live,
                    "Generation is unavailable or already live."
                );
                kind = "rollback";
                n
            }
            "answer" => {
                ensure!(old.proposal > 0, "This plugin has no pending request.");
                record.proposal = 0;
                record.asked.clear();
                if args["answer"] != "on" {
                    return self.commit(db);
                }
                for mut grant in old.asked.clone() {
                    grant["granted"] = true.into();
                    if !catalog::has(&record.granted, &grant) {
                        record.granted.push(grant);
                    }
                }
                prior.proposal = 0;
                prior.asked.clear();
                old.proposal
            }
            "promote" => {
                if old.queued == 0 {
                    return Ok(());
                }
                record.queued = 0;
                old.queued
            }
            "recover" => {
                if args["n"] != old.live || !old.active(id) {
                    return Ok(());
                }
                let target = old.scope.as_ref().map(|live| live.previous).unwrap_or(0);
                if target == 0 {
                    record.problem = "The plugin failed repeatedly.".into();
                    record.scope = None;
                    record.enabled = false;
                    db.change(id, "disabled", Some(&old), None);
                    return self.commit(db);
                }
                kind = "rollback";
                target
            }
            _ => bail!("Unknown plugin operation."),
        };
        let package = Arc::new(disk::archived(&self.0.dir, id, generation, record)?);
        let missing = package
            .permissions
            .iter()
            .filter(|p| !catalog::has(&record.granted, p))
            .cloned()
            .collect::<Vec<_>>();
        if !missing.is_empty() || (method == "watch" && old.source == "orb") {
            ensure!(
                method != "answer",
                "Plugin permissions changed during review."
            );
            record.asked = missing;
            record.proposal = generation;
            return self.commit(db);
        }
        if self.0.busy.load(Ordering::Acquire) && method != "recover" {
            record.queued = generation;
            return self.commit(db);
        }
        record.live = generation;
        record.queued = 0;
        self.stage(&mut db, id, package).await?;
        if let Some(scope) = db.record_mut(id)?.scope.as_mut().and_then(Arc::get_mut) {
            // Automatic recovery never points back at the version that failed.
            if method != "recover" && old.live != generation {
                scope.previous = old.live;
            }
        }
        db.change(id, kind, Some(&prior), None);
        self.commit(db)
    }

    pub(super) fn scope(&self, id: &str) -> Result<Arc<stage::Scope>> {
        self.0
            .db
            .read()
            .record(id)?
            .scope
            .clone()
            .context("That plugin is off.")
    }

    pub(super) async fn action(&self, rt: Runtime, args: &Value) -> Result<Value> {
        let id = s(args, "id");
        let scope = self.scope(id)?;
        let view = s(args, "view");
        let action = &args["action"];
        manifest::validate_action(action)?;
        if !view.is_empty() {
            ensure!(
                scope.pkg.views.iter().any(|v| v["id"] == view)
                    || scope.pkg.items("tools").iter().any(|t| t["name"] == view),
                "Unknown plugin view."
            );
        }
        match s(action, "kind") {
            "tool" => {
                let result = scope.call(s(action, "tool"), &action["args"]).await?;
                // Refresh failures must not turn an already committed side effect
                // into an apparent failure and cause the UI to repeat it.
                let _ = scope.refresh(None).await;
                self.touch();
                return Ok(result);
            }
            "set" => {
                self.mutate(
                    "configurePlugin",
                    &json!({"id":id,"raw":{(s(action,"key")):action["value"]}}),
                )
                .await?;
            }
            "say" => rt.plugin_say(s(action, "text")).await?,
            "open" => {} // Native navigation is performed by the desktop.
            "refresh" => {
                scope.refresh(Some(view)).await?;
                self.touch();
            }
            _ => bail!("Unsupported view action."),
        }
        Ok(Value::Null)
    }
}
