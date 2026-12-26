//! core/goal/board.go and infrastructure/store/boards.go. Commands change
//! plan fields, never the task projection or the underlying receipts.
use super::*;
fn zero(n: &i64) -> bool {
    *n == 0
}
#[derive(Serialize, Deserialize, Default)]
#[serde(default, deny_unknown_fields, rename_all = "camelCase")]
pub(super) struct Change {
    pub request_id: String,
    pub base: i64,
    pub op: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub card_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub value: String,
    #[serde(skip_serializing_if = "zero")]
    pub position: i64,
    #[serde(skip_serializing_if = "zero")]
    pub historical: i64,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub subtree: bool,
}
pub(super) fn results(db: &Connection, id: &str) -> Result<Vec<Value>> {
    let mut query=db.prepare("SELECT result FROM work_results r WHERE owner='local' AND
        ((?1='' AND NOT EXISTS (SELECT 1 FROM goal_receipts g WHERE g.receipt=r.receipt)) OR
          EXISTS (SELECT 1 FROM goal_receipts g JOIN board_heads h USING(goal_id) WHERE h.deleted=0 AND h.owner=r.owner AND g.goal_id=?1 AND g.receipt=r.receipt))
        ORDER BY at DESC,receipt")?;
    let mut rows = query.query([id])?;
    let mut out = vec![];
    while let Some(row) = rows.next()? {
        let v: Value = serde_json::from_slice(&row.get::<_, Vec<u8>>(0)?)?;
        if !id.is_empty() || !s(&v, "body").is_empty() {
            out.push(v)
        }
    }
    Ok(out)
}
pub(super) fn children(db: &Connection, id: &str, open_only: bool) -> Result<bool> {
    Ok(db.query_row("SELECT EXISTS (SELECT 1 FROM board_heads h JOIN board_revisions r USING(goal_id,revision)
        WHERE h.owner='local' AND h.deleted=0 AND json_extract(CAST(r.snapshot AS TEXT),'$.parent')=? AND
        (?=0 OR json_extract(CAST(r.snapshot AS TEXT),'$.state') NOT IN ('completed','retired')))",params![id,open_only],|row|row.get(0))?)
}
pub(super) fn read(db: &Connection, id: &str, rev: i64) -> Result<Value> {
    let bytes:Vec<u8>=db.query_row("SELECT r.snapshot FROM board_heads h JOIN board_revisions r USING(goal_id)
       WHERE h.owner='local' AND h.goal_id=?1 AND r.revision=CASE WHEN ?2=0 THEN h.revision ELSE ?2 END",params![id,rev],|r|r.get(0)).optional()?.ok_or(Missing)?;
    let b: Value = serde_json::from_slice(&bytes)?;
    ensure!(
        b["id"] == id && b["fields"].is_object() && (b["cards"].is_null() || b["cards"].is_array()),
        Invalid
    );
    Ok(b)
}
fn write(
    db: &Connection,
    b: &mut Value,
    actor: &str,
    reason: &str,
    changed: Vec<Value>,
) -> Result<()> {
    let rev = num(b, "revision").checked_add(1).ok_or(Invalid)?;
    b["revision"] = json!(rev);
    b["actor"] = json!(actor);
    b["reason"] = json!(reason);
    b["changed"] = json!(changed);
    b["updatedAt"] = json!(now());
    let id = s(b, "id");
    db.execute(
        "INSERT INTO board_revisions VALUES(?,?,?)",
        params![id, rev, serde_json::to_vec(b)?],
    )?;
    ensure!(
        db.execute(
            "INSERT INTO board_heads(goal_id,owner,revision) VALUES(?,'local',?)
        ON CONFLICT(goal_id) DO UPDATE SET revision=excluded.revision WHERE owner='local'",
            params![id, rev]
        )? == 1,
        Missing
    );
    db.execute(
        "INSERT INTO surface_outbox(kind,target,revision) VALUES('goal',?,?)",
        params![id, rev],
    )?;
    Ok(())
}
fn checkpoint(input: &Value) -> Value {
    let mut b = input.clone();
    if let Some(cards) = b["cards"].as_array_mut() {
        for c in cards {
            if let Some(tasks) = c.get_mut("tasks").and_then(Value::as_array_mut) {
                for t in tasks {
                    remove(t, "activity");
                    remove(t, "updatedAt");
                }
            }
        }
    }
    b
}
fn lane(tasks: &[Value]) -> &'static str {
    if tasks
        .iter()
        .any(|t| matches!(s(t, "status"), "needs-you" | "failed" | "waiting-external"))
    {
        "waiting"
    } else if tasks.iter().any(|t| t["status"] == "running") {
        "in-progress"
    } else if tasks.iter().any(|t| t["status"] == "queued") {
        "backlog"
    } else {
        "done"
    }
}
pub(super) fn settled(b: &Value) -> bool {
    let cards = items(&b["cards"]).iter().filter(|c| c["removed"] != true);
    let done = cards
        .clone()
        .flat_map(|c| items(&c["tasks"]))
        .filter(|t| t["status"] == "done")
        .map(|t| s(t, "id"))
        .collect::<HashSet<_>>();
    cards.into_iter().all(|c| {
        c["lane"] == "done"
            && items(&c["tasks"]).iter().all(|t| {
                matches!(s(t, "status"), "done" | "failed" | "cancelled")
                    && items(&t["dependsOn"])
                        .iter()
                        .all(|v| v.as_str().is_some_and(|id| done.contains(id)))
            })
    })
}
pub(super) fn project(db: &Connection, d: &Value, file: &Value, deleted: bool) -> Result<Value> {
    let id = s(d, "id");
    let owner: Option<String> = db
        .query_row("SELECT owner FROM board_heads WHERE goal_id=?", [id], |r| {
            r.get(0)
        })
        .optional()?;
    ensure!(owner.as_deref().is_none_or(|o| o == "local"), Missing);
    let mut b = if owner.is_some() {
        read(db, id, 0)?
    } else {
        json!({"id":id,"fields":{},"revision":0,"state":"active","order":0,"cards":[]})
    };
    for (list, key) in [("tasks", "receipt"), ("requests", "taskId")] {
        for receipt in items(&file[list])
            .iter()
            .map(|v| s(v, key))
            .filter(|s| !s.is_empty())
        {
            db.execute(
                "INSERT INTO goal_receipts(goal_id,receipt) VALUES(?,?) ON CONFLICT DO NOTHING",
                params![id, receipt],
            )?;
        }
    }
    let before = checkpoint(&b);
    let fields = b["fields"].clone();
    if num(&fields, "title") == 0 {
        b["title"] = d["headline"].clone();
    }
    if num(&fields, "criteria") == 0 {
        b["criteria"] = json!(xml::by_tag(&d["document"], "why"));
    }
    let triggers = if !items(&d["sessions"]["triggerIds"]).is_empty() {
        &d["sessions"]["triggerIds"]
    } else {
        &file["triggerIds"]
    };
    let tracking = !items(triggers).is_empty();
    if tracking {
        b["triggerIds"] = triggers.clone()
    } else {
        remove(&mut b, "triggerIds")
    }
    if num(&fields, "source") == 0 {
        b["source"] = json!(if tracking {
            "assistant_tracking"
        } else {
            "user_goal"
        });
    }
    b["status"] = d["status"].clone();
    let cards = array(&mut b, "cards")?;
    let mut by_task = HashMap::new();
    for (i, c) in cards.iter().enumerate() {
        ensure!(c.is_object(), Invalid);
        for t in items(&c["tasks"]) {
            by_task.insert(s(t, "id").to_string(), i);
        }
    }
    let mut grouped = vec![vec![]; cards.len()];
    for task in items(&file["tasks"]) {
        ensure!(task.is_object() && !s(task, "id").is_empty(), Invalid);
        let i = *by_task.entry(s(task, "id").to_string()).or_insert_with(|| {
            let i = cards.len();
            cards.push(json!({"id":task["id"],"title":task["title"],"order":i}));
            grouped.push(vec![]);
            i
        });
        grouped[i].push(task.clone());
    }
    for (c, tasks) in cards.iter_mut().zip(grouped) {
        if tasks.is_empty() {
            if !items(&c["tasks"]).is_empty() {
                c["removed"] = json!(true)
            }
            continue;
        }
        remove(c, "removed");
        c["lane"] = json!(lane(&tasks));
        if num(&fields, &format!("title/{}", s(c, "id"))) == 0 {
            c["title"] = tasks[0]["title"].clone();
        }
        c["tasks"] = Value::Array(tasks);
    }
    // Older Go checkpoints encode a nil cards slice as null. Do not
    // advance history just because Rust computes an empty vector.
    if before["cards"].is_null() && items(&b["cards"]).is_empty() {
        b["cards"] = Value::Null;
    }
    if b["status"] != "completed" {
        remove(&mut b["fields"], "reopen");
    }
    if b["state"] == "active"
        && b["status"] == "completed"
        && num(&fields, "reopen") == 0
        && settled(&b)
        && !pending(d)
        && !children(db, id, true)?
    {
        b["state"] = json!("completed");
    }
    if b["state"] == "completed" && !settled(&b) {
        b["state"] = json!("active");
    }
    for (state, key) in [("", "lastResult"), ("completed", "lastSuccess")] {
        let receipt:Option<String>=db.query_row("SELECT r.receipt FROM work_results r JOIN goal_receipts g ON r.receipt=g.receipt
            WHERE g.goal_id=?1 AND r.owner='local' AND (?2='' OR json_extract(CAST(r.result AS TEXT),'$.state')=?2)
            ORDER BY r.at DESC,r.receipt LIMIT 1",params![id,state],|r|r.get(0)).optional()?;
        if let Some(receipt) = receipt {
            b[key] = json!(receipt)
        } else {
            remove(&mut b, key)
        }
    }
    let after = checkpoint(&b);
    if before != after {
        let changed = items(&after["cards"])
            .iter()
            .enumerate()
            .filter(|(i, c)| before["cards"][*i] != **c)
            .map(|(_, c)| c["id"].clone())
            .collect();
        write(db, &mut b, "orb", "progress", changed)?;
    }
    db.execute(
        "UPDATE board_heads SET deleted=?1 WHERE goal_id=?2 AND deleted<>?1",
        params![deleted, id],
    )?;
    Ok(b)
}
fn edit(db: &Connection, mut b: Value, c: &Change) -> Result<Value> {
    let rev = num(&b, "revision");
    ensure!((1..=rev).contains(&c.base), Conflict);
    let next = rev.checked_add(1).ok_or(Invalid)?;
    let x = c.value.trim();
    ensure!(x.chars().count() <= 4000, Invalid);
    let id = &c.card_id;
    let key = if id.is_empty() {
        c.op.clone()
    } else {
        format!("{}/{id}", c.op)
    };
    ensure!(num(&b["fields"], &key) <= c.base, Conflict);
    let idx = items(&b["cards"]).iter().position(|card| card["id"] == *id);
    if !id.is_empty() && c.op != "add" {
        ensure!(
            idx.is_some_and(|i| b["cards"][i]["removed"] != true),
            Missing
        )
    }
    match c.op.as_str() {
        "title" | "next" | "order" => {
            let target = if let Some(i) = idx {
                &mut b["cards"][i]
            } else {
                &mut b
            };
            match c.op.as_str() {
                "title" => {
                    ensure!(!x.is_empty() && x.chars().count() <= 240, Invalid);
                    target["title"] = json!(x);
                }
                "order" => {
                    ensure!(c.position >= 0, Invalid);
                    target["order"] = json!(c.position);
                }
                _ => {
                    let k = if idx.is_some() { "note" } else { "next" };
                    if x.is_empty() {
                        remove(target, k)
                    } else {
                        target[k] = json!(x)
                    }
                }
            }
        }
        "criteria" => {
            ensure!(idx.is_none() && !x.is_empty(), Invalid);
            b["criteria"] = json!(x)
        }
        "source" => {
            ensure!(
                idx.is_none() && matches!(x, "user_goal" | "assistant_tracking"),
                Invalid
            );
            b["source"] = json!(x)
        }
        "add" => {
            ensure!(
                idx.is_none()
                    && id.starts_with("manual-")
                    && !x.is_empty()
                    && x.chars().count() <= 240,
                Invalid
            );
            let cards = array(&mut b, "cards")?;
            cards.push(json!({"id":id,"title":x,"lane":"backlog","order":cards.len()}));
        }
        "move" => {
            let i = idx.ok_or(Invalid)?;
            let card = &b["cards"][i];
            ensure!(items(&card["tasks"]).is_empty(), Invalid);
            ensure!(
                matches!(x, "backlog" | "in-progress" | "waiting")
                    || (x == "done"
                        && !s(card, "note").is_empty()
                        && num(&b["fields"], &format!("next/{id}")) <= c.base),
                Invalid
            );
            b["cards"][i]["lane"] = json!(x);
        }
        "restore" => {
            ensure!(idx.is_none() && c.historical >= 1 && c.base == rev, Invalid);
            let old = read(db, s(&b, "id"), c.historical)?;
            for k in ["title", "criteria", "next"] {
                if old[k].is_null() {
                    remove(&mut b, k)
                } else {
                    b[k] = old[k].clone()
                }
                b["fields"][k] = json!(next);
            }
            for i in 0..items(&b["cards"]).len() {
                let card = &b["cards"][i];
                if card["removed"] == true {
                    continue;
                }
                if let Some(prev) = items(&old["cards"])
                    .iter()
                    .find(|p| p["id"] == card["id"] && p["removed"] != true)
                {
                    for (k, name) in [("title", "title"), ("note", "next"), ("order", "order")] {
                        if prev[k].is_null() {
                            remove(&mut b["cards"][i], k)
                        } else {
                            b["cards"][i][k] = prev[k].clone()
                        }
                        b["fields"][format!("{name}/{}", s(prev, "id"))] = json!(next);
                    }
                }
            }
        }
        _ => bail!(Invalid),
    }
    if b["state"] == "completed" && !settled(&b) {
        b["state"] = json!("active");
    }
    b["fields"][key] = json!(next);
    Ok(b)
}
fn transitions(view: &View<'_>, root: &Value, c: &Change) -> Result<Vec<Value>> {
    ensure!(c.base == num(root, "revision"), Conflict);
    ensure!(c.card_id.is_empty(), Invalid);
    let id = s(root, "id");
    let mut b = root.clone();
    if c.op == "pause" || c.op == "resume" {
        b["state"] = match (c.op.as_str(), s(root, "state")) {
            ("pause", "active") => json!("paused"),
            ("resume", "paused") => json!("active"),
            _ => bail!(Invalid),
        };
        return Ok(vec![b]);
    }
    let details = view.details("goal", false)?;
    let tree = details
        .iter()
        .map(|d| (s(d, "id"), d))
        .collect::<HashMap<_, _>>();
    let mut out = vec![];
    let mut seen = HashSet::new();
    if c.op == "parent" || c.op == "reopen" {
        seen.insert(id);
        let mut parent = if c.op == "parent" {
            c.value.as_str()
        } else {
            s(root, "parent")
        };
        let mut chain = vec![];
        while !parent.is_empty() {
            ensure!(seen.insert(parent), Invalid);
            let ancestor = &tree.get(parent).ok_or(Missing)?["board"];
            ensure!(ancestor["status"] != "archived", Missing);
            if c.op == "parent" {
                ensure!(
                    !matches!(s(ancestor, "state"), "completed" | "retired"),
                    Conflict
                );
            }
            chain.push(ancestor.clone());
            parent = s(ancestor, "parent");
        }
        if c.op == "parent" {
            if c.value.is_empty() {
                remove(&mut b, "parent")
            } else {
                b["parent"] = json!(c.value)
            }
            return Ok(vec![b]);
        }
        for mut ancestor in chain.into_iter().rev().chain([b]) {
            if ancestor["state"] == "active" {
                continue;
            }
            ensure!(ancestor["id"] == id || c.subtree, Invalid);
            ancestor["state"] = json!("active");
            ancestor["fields"]["reopen"] = json!(num(&ancestor, "revision") + 1);
            out.push(ancestor);
        }
    } else {
        let mut queue = std::collections::VecDeque::from([id]);
        while let Some(key) = queue.pop_front() {
            ensure!(seen.insert(key), Invalid);
            for d in &details {
                if d["board"]["parent"] == key {
                    queue.push_back(s(d, "id"));
                }
            }
            let d = tree.get(key).ok_or(Missing)?;
            let mut b = d["board"].clone();
            if key != id && matches!(s(&b, "state"), "completed" | "retired") {
                continue;
            }
            ensure!(
                (key == id || c.subtree) && !pending(d) && settled(&b),
                Invalid
            );
            if c.op == "complete" {
                let evidence = items(&b["cards"]).iter().any(|card| {
                    card["removed"] != true
                        && (!s(card, "note").is_empty()
                            || items(&card["tasks"]).iter().any(|t| {
                                t["status"] == "done"
                                    && (!s(t, "outcome").is_empty()
                                        || !items(&t["artifacts"]).is_empty())
                            }))
                });
                ensure!(evidence || !s(&b, "lastSuccess").is_empty(), Invalid);
                b["state"] = json!("completed");
            } else {
                b["state"] = json!("retired");
            }
            out.push(b);
        }
    }
    Ok(out)
}
impl View<'_> {
    pub(super) fn change(&self, d: &Value, c: Change) -> Result<Value> {
        ensure!(
            valid_id(&c.request_id) && (c.card_id.is_empty() || valid_id(&c.card_id)),
            Invalid
        );
        let id = s(d, "id");
        let file = goals::load(&Dir::target(self.store, "goal", id, false)?)?;
        ensure!(
            !marked(&file, "deletedAt") && file["archived"] != true,
            Conflict
        );
        let digest = fingerprint(&c)?;
        let saved: Option<(Vec<u8>, i64)> = self
            .db
            .query_row(
                "SELECT fingerprint,revision FROM board_commands WHERE goal_id=? AND request_id=?",
                params![id, c.request_id],
                |r| Ok((r.get(0)?, r.get(1)?)),
            )
            .optional()?;
        if let Some((old, rev)) = saved {
            ensure!(old == digest, Conflict);
            return read(self.db, id, rev);
        }
        let mut current = d["board"].clone();
        let edits = match c.op.as_str() {
            "pause" | "resume" | "parent" | "complete" | "retire" | "reopen" => {
                transitions(self, &current, &c)?
            }
            _ => {
                let before = current.clone();
                let edited = edit(self.db, before.clone(), &c)?;
                let mut diff = edited.clone();
                diff["fields"] = before["fields"].clone();
                if diff == before { vec![] } else { vec![edited] }
            }
        };
        for mut b in edits {
            if b == current {
                continue;
            }
            if !matches!(c.op.as_str(), "order" | "move") {
                b["fields"]["scope"] = json!(num(&b, "revision") + 1);
            }
            let cards = if c.card_id.is_empty() {
                vec![]
            } else {
                vec![json!(c.card_id)]
            };
            write(self.db, &mut b, "user", &c.op, cards)?;
            if b["id"] == id {
                current = b;
            }
        }
        self.db.execute(
            "INSERT INTO board_commands VALUES(?,?,?,?)",
            params![id, c.request_id, digest, num(&current, "revision")],
        )?;
        Ok(current)
    }
    pub(super) fn result(&self, goal: &str, receipt: &str) -> Result<Value> {
        if !goal.is_empty() {
            let file = goals::load(&Dir::target(self.store, "goal", goal, false)?)?;
            ensure!(!marked(&file, "deletedAt"), Missing);
            self.detail("goal", goal, false)?;
        }
        let data:Vec<u8>=self.db.query_row("SELECT r.result FROM work_results r WHERE owner='local' AND receipt=?1 AND
            ((?2='' AND NOT EXISTS(SELECT 1 FROM goal_receipts b WHERE r.receipt=b.receipt)) OR
             EXISTS(SELECT 1 FROM goal_receipts b JOIN board_heads h USING(goal_id) WHERE b.receipt=r.receipt AND h.goal_id=?2 AND h.owner=r.owner AND h.deleted=0))",
            params![receipt,goal],|r|r.get(0)).optional()?.ok_or(Missing)?;
        Ok(serde_json::from_slice::<Value>(&data)?["body"].clone())
    }
}
