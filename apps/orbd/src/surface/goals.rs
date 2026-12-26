//! GoalBook port. The task file is the recovery input. The immutable board
//! journal is a projection, never a source of execution receipts.
use super::*;

pub(super) fn load(dir: &Dir) -> Result<Value> {
    let mut file = dir.state("tasks.json", json!({}))?;
    ensure!(matches!(s(&file, "owner"), "" | "local"), Missing);
    array(&mut file, "tasks")?;
    array(&mut file, "requests")?;
    Ok(file)
}
pub(super) fn status<'a>(file: &Value, doc: &'a Value) -> &'a str {
    let tasks = items(&file["tasks"]);
    let has = |key: &str| tasks.iter().any(|t| t["status"] == key);
    if file["archived"] == true || (tasks.is_empty() && doc["attrs"]["status"] == "archived") {
        "archived"
    } else if file["muted"] == true || s(&doc["attrs"], "muted").eq_ignore_ascii_case("true") {
        s(&doc["attrs"], "status")
    } else if has("needs-you") {
        "needs-you"
    } else if tasks.is_empty() || has("running") || has("queued") {
        "active"
    } else if has("failed") {
        "needs-you"
    } else if has("waiting-external") {
        "waiting-external"
    } else if has("done") {
        "completed"
    } else {
        "archived"
    }
}
fn limit(v: &str, n: usize) -> String {
    v.trim().chars().take(n).collect()
}
fn request(file: &mut Value, r: &Value) -> Result<()> {
    let text = limit(s(r, "text"), 8000);
    ensure!(!text.is_empty(), Invalid);
    let mut row = json!({"text":text,"at":now()});
    for k in ["taskId", "conversation"] {
        if !s(r, k).is_empty() {
            row[k] = r[k].clone()
        }
    }
    array(file, "requests")?.push(row);
    Ok(())
}
fn validate_links(tasks: &[Value]) -> Result<()> {
    // Kahn traversal bounds stack use even for a long imported task chain.
    let mut count = HashMap::new();
    let mut children: HashMap<&str, Vec<&str>> = HashMap::new();
    for task in tasks {
        let id = s(task, "id");
        ensure!(valid_id(id) && !count.contains_key(id), Invalid);
        let mut deps = HashSet::new();
        for dep in items(&task["dependsOn"]) {
            let key = dep.as_str().ok_or(Invalid)?;
            ensure!(valid_id(key) && deps.insert(key), Invalid);
        }
        let parent = s(task, "parentId");
        if !parent.is_empty() {
            deps.insert(parent);
        }
        count.insert(id, deps.len());
        for dep in deps {
            children.entry(dep).or_default().push(id);
        }
    }
    let mut queue = count
        .iter()
        .filter(|(_, n)| **n == 0)
        .map(|(id, _)| *id)
        .collect::<Vec<_>>();
    let mut visited = 0;
    while let Some(id) = queue.pop() {
        visited += 1;
        for child in children.get(id).into_iter().flatten() {
            let n = count.get_mut(child).ok_or(Invalid)?;
            *n -= 1;
            if *n == 0 {
                queue.push(child)
            }
        }
    }
    ensure!(visited == tasks.len(), Invalid);
    Ok(())
}
fn update(file: &mut Value, id: &str, branch: &Value, accepting: bool) -> Result<()> {
    ensure!(
        branch.is_object() && (s(branch, "goalId").is_empty() || branch["goalId"] == id),
        Invalid
    );
    let tasks = array(file, "tasks")?;
    let mut key = s(branch, "id").to_owned();
    if key.is_empty() {
        key = format!("t{}", uuid::Uuid::new_v4().simple());
    }
    ensure!(valid_id(&key) && !key.starts_with("manual-"), Invalid);
    let at = now();
    let index = tasks.iter().position(|t| t["id"] == key);
    let mut row = if let Some(i) = index {
        tasks[i].clone()
    } else {
        ensure!(accepting, Conflict);
        json!({"id":key,"goalId":id,"status":"queued","createdAt":at})
    };
    let attempt = num(branch, "attempt");
    let previous = num(&row, "attempt");
    ensure!(
        attempt >= 0 && (attempt == 0 || attempt >= previous),
        Conflict
    );
    if attempt > previous {
        ensure!(accepting, Conflict);
        for k in ["activity", "outcome", "receipt", "sessionId", "artifacts"] {
            remove(&mut row, k)
        }
        row["attempt"] = json!(attempt);
        row["status"] = json!("queued");
    } else {
        if !s(branch, "receipt").is_empty() && !s(&row, "receipt").is_empty() {
            ensure!(branch["receipt"] == row["receipt"], Conflict);
        }
        if matches!(s(&row, "status"), "done" | "failed" | "cancelled")
            && !s(branch, "status").is_empty()
        {
            ensure!(branch["status"] == row["status"], Conflict);
        }
    }
    for k in [
        "parentId",
        "title",
        "status",
        "activity",
        "outcome",
        "agentId",
        "sessionId",
        "model",
        "branch",
        "dispatchKey",
        "receipt",
    ] {
        if !s(branch, k).trim().is_empty() {
            row[k] = branch[k].clone();
        }
    }
    for k in ["artifacts", "dependsOn"] {
        if !branch[k].is_null() {
            ensure!(
                branch[k].is_array() && items(&branch[k]).iter().all(Value::is_string),
                Invalid
            );
            row[k] = branch[k].clone();
        }
    }
    let title = limit(s(&row, "title"), 240);
    ensure!(!title.is_empty(), Invalid);
    row["title"] = json!(title);
    if !s(&row, "outcome").is_empty() {
        row["outcome"] = json!(limit(s(&row, "outcome"), 2000))
    }
    match s(&row, "status") {
        "done" | "failed" | "cancelled" => {
            if s(branch, "activity").is_empty() {
                remove(&mut row, "activity")
            }
        }
        "queued" | "running" | "needs-you" | "waiting-external" => (),
        _ => bail!(Invalid),
    }
    if !s(&row, "activity").is_empty() {
        row["activity"] = json!(limit(
            &s(&row, "activity")
                .split_whitespace()
                .collect::<Vec<_>>()
                .join(" "),
            200
        ))
    }
    row["updatedAt"] = json!(at);
    if let Some(i) = index {
        tasks[i] = row;
    } else {
        tasks.push(row);
    }
    validate_links(tasks)
}
impl View<'_> {
    fn save_goal(&mut self, id: &str, file: &Value, mut doc: Value) -> Result<Value> {
        let dir = Dir::target(self.store, "goal", id, true)?;
        let mut ids = Vec::<&str>::new();
        for t in items(&file["tasks"]) {
            let sess = s(t, "sessionId");
            if !sess.is_empty() && !ids.contains(&sess) {
                ids.push(sess);
            }
            let files = items(&t["artifacts"])
                .iter()
                .filter_map(Value::as_str)
                .filter(|f| !f.is_empty() && !f.contains("://"))
                .collect::<Vec<_>>();
            crate::store::context::upsert(
                self.db,
                &json!({"id":format!("goal-task:{id}:{}",s(t,"id")),"kind":"goal","title":t["title"],"body":t["outcome"],"updated_at":t["updatedAt"],"evidence":{"goal_id":id,"session_id":sess,"file_paths":files}}),
            )?;
        }
        let mut sessions = json!({"sessionIds":ids});
        if file["triggerIds"].is_array() {
            sessions["triggerIds"] = file["triggerIds"].clone();
        } else {
            let previous = dir.state("sessions.json", Value::Null)?;
            if !items(&previous["triggerIds"]).is_empty() {
                sessions["triggerIds"] = previous["triggerIds"].clone();
            }
        }
        let st = status(file, &doc).to_owned();
        let rewrite = doc["attrs"]["status"] != st;
        doc["attrs"]["status"] = json!(st);
        let encoded = xml::encode(&doc)?;
        xml::parse(encoded.as_bytes(), "goal", id)?;
        dir.child("assets", true)?;
        dir.write_state("tasks.json", file)?;
        dir.write_state("sessions.json", &sessions)?;
        if rewrite {
            dir.write("goal.xml", encoded.as_bytes())?;
        }
        self.notify("goal", id, "state", 0);
        self.detail("goal", id, true)
    }
    pub(super) fn mark(&mut self, kind: &str, id: &str, op: &str) -> Result<Value> {
        let story = kind == "post" && reader::is_story(self.db, id)?;
        let d = if story {
            reader::check_mark(self.db, id)?;
            Dir::target(self.store, kind, id, false)?.document(kind, id)?;
            Value::Null
        } else {
            self.detail(kind, id, false)?
        };
        let on = matches!(op, "archive" | "delete");
        let archive = matches!(op, "archive" | "unarchive");
        let key = if archive { "archivedAt" } else { "deletedAt" };
        let dir = Dir::target(self.store, kind, id, false)?;
        let mut file = if kind == "goal" {
            load(&dir)?
        } else {
            dir.state("delivery.json", json!({"pinned":false,"muted":false}))?
        };
        ensure!(file.is_object(), Invalid);
        if kind == "goal" && on {
            ensure!(
                !pending(&d)
                    && board::settled(&d["board"])
                    && !board::children(self.db, id, false)?,
                Conflict
            );
        }
        if kind == "goal" && archive {
            file["archived"] = json!(on);
            let mut doc = d["document"].clone();
            // Force a status rewrite even when unarchiving an empty goal.
            doc["attrs"]["status"] = json!("");
            self.save_goal(id, &file, doc)?;
        } else {
            if !on {
                remove(&mut file, key)
            } else if !marked(&file, key) {
                file[key] = json!(now());
            }
            if story {
                let hidden = marked(&file, "deletedAt") || marked(&file, "archivedAt");
                self.db.execute(
                    "UPDATE stories SET hidden=? WHERE id=?",
                    params![hidden, id],
                )?;
            }
            dir.write_state(
                if kind == "goal" {
                    "tasks.json"
                } else {
                    "delivery.json"
                },
                &file,
            )?;
            if kind == "goal" {
                self.detail(kind, id, false)?;
            }
            self.notify(kind, id, "state", 0);
        }
        Ok(if archive {
            json!({"archived":on})
        } else {
            json!({"deleted":on})
        })
    }
}
impl Store {
    pub fn open_goal(&self, title: &str, brief: &str, first: &Value) -> Result<Value> {
        let (title, brief) = (limit(title, 240), limit(brief, 4000));
        ensure!(
            !title.is_empty()
                && !brief.is_empty()
                && !title.contains('\0')
                && !brief.contains('\0'),
            Invalid
        );
        self.surface(|view|{
            let id=format!("g{}",uuid::Uuid::new_v4().simple());
            let mut file=json!({"tasks":[],"requests":[],"owner":"local"});
            if !s(first,"text").trim().is_empty(){request(&mut file,first)?;}
            let doc=json!({"kind":"goal","attrs":{"version":"1","id":id},"blocks":[{"id":"b-1","tag":"headline","text":title},{"id":"b-2","tag":"why","text":brief}]});
            let result=view.save_goal(&id,&file,doc)?;
            view.notify("goal",&id,"document",0);
            Ok(result)
        })
    }
    pub fn goal(&self, id: &str) -> Result<Value> {
        self.surface(|v| {
            ensure!(
                !marked(&load(&Dir::target(self, "goal", id, false)?)?, "deletedAt"),
                Missing
            );
            let mut d = v.detail("goal", id, true)?;
            projects::apply(&projects::registry(self)?, &mut d);
            Ok(d)
        })
    }
    pub fn goals(&self) -> Result<Vec<Value>> {
        self.surface(|v| {
            let mut goals = v.details("goal", false)?;
            let registry = projects::registry(self)?;
            for d in &mut goals {
                projects::apply(&registry, d);
            }
            Ok(goals)
        })
    }
    pub fn attach_goal(&self, id: &str, r: &Value) -> Result<Value> {
        self.surface(|v| {
            let d = v.detail("goal", id, false)?;
            let mut file = load(&Dir::target(self, "goal", id, false)?)?;
            ensure!(
                !marked(&file, "deletedAt")
                    && d["board"]["state"] == "active"
                    && d["status"] != "archived",
                Conflict
            );
            request(&mut file, r)?;
            v.save_goal(id, &file, d["document"].clone())
        })
    }
    pub fn upsert_branch(&self, id: &str, branch: &Value) -> Result<Value> {
        self.surface(|v| {
            let d = v.detail("goal", id, false)?;
            let mut file = load(&Dir::target(self, "goal", id, false)?)?;
            ensure!(
                !marked(&file, "deletedAt") && file["archived"] != true,
                Conflict
            );
            update(&mut file, id, branch, d["board"]["state"] == "active")?;
            v.save_goal(id, &file, d["document"].clone())
        })
    }
    /// Call after reattaching runtime tasks. Never re-submit an interrupted
    /// command: only reconcile durable, owner-matched receipts.
    pub fn recover_branches(&self) -> Result<usize> {
        self.surface(|v|{
            let mut changed=0;
            let mut q=v.db.prepare("SELECT substr(key,15) FROM meta WHERE key LIKE 'surface-reply:%'")?;
            let deliveries=q.query_map([],|row|row.get::<_,String>(0))?.collect::<rusqlite::Result<Vec<_>>>()?;
            for task_id in deliveries{v.deliver(&task_id)?;}
            for d in v.details("goal",false)?{
                let id=s(&d,"id");
                let mut file=load(&Dir::target(self,"goal",id,false)?)?;
                if file["archived"]==true{continue}
                let start=changed;
                for t in array(&mut file,"tasks")?{
                    if !matches!(s(t,"status"),"running"|"queued"|"needs-you"|"waiting-external"){continue}
                    let receipt=s(t,"receipt");
                    let record:Option<String>=v.db.query_row("SELECT payload_json FROM runtime_tasks WHERE id=? AND json_extract(payload_json,'$.Owner')='local'",[receipt],|r|r.get(0)).optional()?;
                    let task:Value=record.as_deref().map(serde_json::from_str).transpose()?.unwrap_or_default();
                    let (state,outcome)=match s(&task,"State"){
                        "completed"=>("done",s(&task,"Result")),
                        "cancelled"=>("cancelled",""),
                        "failed"=>("failed",s(&task,"Error")),
                        "" if matches!(s(t,"status"),"running"|"queued")=>("failed","Interrupted before a durable execution receipt was recorded."),
                        _=>continue
                    };
                    t["status"]=json!(state);t["outcome"]=json!(crate::store::redact(&limit(outcome,2000)));t["updatedAt"]=json!(now());
                    remove(t,"activity");
                    changed+=1;
                }
                if changed>start{v.save_goal(id,&file,d["document"].clone())?;}
            }
            Ok(changed)
        })
    }
}

/// Preserve the old surface and all historical board checkpoints. Only the
/// current, local owner's branch and request book moves to the destination.
/// Validate the entire set before touching any source.
impl Store {
    pub fn merge_goals(&self, into: &str, from: &[String]) -> Result<Value> {
        ensure!(!from.is_empty(), Invalid);
        self.surface(|v| {
            let mut seen = HashSet::new();
            let mut task_ids = HashSet::new();
            let mut originals = vec![];
            let mut tasks = vec![];
            let mut requests = vec![];
            let mut triggers = vec![];
            for id in std::iter::once(into).chain(from.iter().map(String::as_str)) {
                ensure!(seen.insert(id), Invalid);
                let d = v.detail("goal", id, false)?;
                let dir = Dir::target(self, "goal", id, false)?;
                let file = load(&dir)?;
                ensure!(
                    file["archived"] != true
                        && !marked(&file, "deletedAt")
                        && !(items(&file["tasks"]).is_empty() && d["status"] == "archived"),
                    Conflict
                );
                for task in items(&file["tasks"]) {
                    ensure!(
                        task.is_object()
                            && valid_id(s(task, "id"))
                            && task_ids.insert(s(task, "id").to_string()),
                        Invalid
                    );
                    ensure!(
                        s(task, "goalId").is_empty() || task["goalId"] == id,
                        Conflict
                    );
                    let mut next = task.clone();
                    next["goalId"] = json!(into);
                    tasks.push(next);
                }
                requests.extend(items(&file["requests"]).iter().cloned());
                for item in items(&file["triggerIds"])
                    .iter()
                    .chain(items(&d["sessions"]["triggerIds"]))
                {
                    if !triggers.contains(item) {
                        triggers.push(item.clone())
                    }
                }
                originals.push((id, file, d["document"].clone(), d["sessions"].clone()));
            }
            validate_links(&tasks)?;
            let mut files = vec![];
            for (id, old, _, _) in &originals {
                let mut file = old.clone();
                if *id == into {
                    file["tasks"] = json!(tasks);
                    file["requests"] = json!(requests);
                    file["triggerIds"] = json!(triggers);
                } else {
                    file["tasks"] = json!([]);
                    file["requests"] = json!([]);
                    file["triggerIds"] = json!([]);
                    file["archived"] = json!(true);
                }
                files.push(file);
            }
            let mut applied = 0;
            let save = (|| -> Result<Value> {
                for ((id, _, doc, _), file) in originals.iter().zip(files.iter()) {
                    applied += 1;
                    v.save_goal(id, file, doc.clone())?;
                }
                v.detail("goal", into, true)
            })();
            if save.is_err() {
                // SQLite rolls back on error. Restore already replaced files
                // under the same lock so a failed batch cannot half-archive.
                for (id, file, doc, sessions) in originals.iter().take(applied).rev() {
                    let dir = Dir::target(self, "goal", id, false)?;
                    dir.write_state("tasks.json", file)?;
                    dir.write_state("sessions.json", sessions)?;
                    dir.write("goal.xml", xml::encode(doc)?.as_bytes())?;
                }
            }
            save
        })
    }
    /// Explicit maintenance operation. Never run on opening a database.
    pub fn archive_settled(&self) -> Result<usize> {
        self.archive_settled_at(chrono::Utc::now())
    }
    pub(super) fn archive_settled_at(&self, clock: chrono::DateTime<chrono::Utc>) -> Result<usize> {
        let threshold = clock - chrono::Duration::days(7);
        self.surface(|v| {
            let mut count = 0;
            for d in v.details("goal", false)? {
                if d["status"] != "completed"
                    || chrono::DateTime::parse_from_rfc3339(s(&d, "updatedAt"))? > threshold
                {
                    continue;
                }
                match v.mark("goal", s(&d, "id"), "archive") {
                    Ok(_) => count += 1,
                    Err(e) if matches!(e.downcast_ref::<Problem>(), Some(Conflict)) => (),
                    Err(e) => return Err(e),
                }
            }
            Ok(count)
        })
    }
}
