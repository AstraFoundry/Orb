use super::*;
use std::collections::HashSet;

fn detail(v: &Value, key: &str, n: usize) -> String {
    redact(s(v, key)).chars().take(n).collect()
}
impl Session {
    pub(super) fn log(&self, rt: &Runtime, mut entry: Value) -> Result<()> {
        let mut state = self.current.lock();
        let sid = s(&state, "ID").to_owned();
        let timeline = rt.store().timeline(&sid)?;
        let previous = items(&timeline).last();
        let mut seq = previous.and_then(|e| e["Seq"].as_u64()).unwrap_or(0) + 1;
        if let Some(prev) = previous
            && prev["Kind"] == entry["Kind"]
            && entry["Kind"] == "agent"
        {
            entry["Text"] = json!(format!("{}{}", s(prev, "Text"), s(&entry, "Text")));
            seq -= 1;
        }
        if entry["Kind"] == "tool" {
            for row in items(&timeline)
                .iter()
                .rev()
                .take_while(|e| e["Kind"] != "user")
            {
                if row["Tool"]["ID"] == entry["Tool"]["ID"] {
                    let mut tool = row["Tool"].clone();
                    merge(&mut tool, entry["Tool"].take());
                    entry["Tool"] = tool;
                    seq = row["Seq"].as_u64().context("missing tool sequence")?;
                    break;
                }
            }
        }
        entry["Seq"] = json!(seq);
        entry["At"] = json!(now());
        rt.store().append_entry(&sid, &entry)?;
        state["UpdatedAt"] = entry["At"].clone();
        if entry["Kind"] != "user" && previous.is_none_or(|p| p["Seq"] != seq) {
            state["Unread"] = json!(state["Unread"].as_u64().unwrap_or(0) + 1);
        }
        rt.store().save_session(&state)?;
        rt.changed();
        Ok(())
    }
    pub(super) fn event(&self, rt: &Runtime, update: &Value, summary: &mut String) -> Result<()> {
        match s(update, "sessionUpdate") {
            "agent_message_chunk" => {
                let block = &update["content"];
                if block["type"] == "text" {
                    let text = s(block, "text");
                    ensure!(
                        summary.len() + text.len() <= 1 << 20,
                        "agent response too large"
                    );
                    summary.push_str(text);
                    self.log(rt, json!({"Kind":"agent","Text":redact(text)}))?;
                } else if block["type"] == "resource_link" {
                    self.log(rt, json!({"Kind":"agent","Text":detail(block,"uri",2048)}))?;
                }
            }
            "agent_thought_chunk" => self.update(rt, json!({"Activity":"Thinking"}))?,
            "plan" => {
                let plan = items(&update["entries"])
                    .iter()
                    .map(|p| json!({"Text":detail(p,"content",160),"Status":s(p,"status")}))
                    .collect::<Vec<_>>();
                self.update(rt, json!({"Plan":plan}))?;
                self.log(rt, json!({"Kind":"plan","Plan":plan}))?;
            }
            "session_info_update" if update["title"].is_string() => {
                self.update(rt, json!({"Title":detail(update,"title",160)}))?
            }
            "tool_call" | "tool_call_update" => {
                let mut tool = json!({"ID":required(update,"toolCallId")?});
                for (src, dst) in [("title", "Title"), ("kind", "Kind"), ("status", "Status")] {
                    if update[src].is_string() {
                        tool[dst] = json!(detail(update, src, 160));
                    }
                }
                if let Some(locations) = update["locations"].as_array() {
                    tool["Locations"] = json!(
                        locations
                            .iter()
                            .filter_map(|e| e["path"].as_str())
                            .map(redact)
                            .collect::<Vec<_>>()
                    );
                }
                let mut diffs = Vec::new();
                let mut output = String::new();
                for block in items(&update["content"]) {
                    if block["type"] == "diff" {
                        diffs.push(json!({"Path":detail(block,"path",1024),"OldText":detail(block,"oldText",16384),"NewText":detail(block,"newText",16384)}));
                    } else if block["content"]["type"] == "text" && output.len() < 4096 {
                        output.push_str(&detail(&block["content"], "text", 4096));
                    }
                }
                if !diffs.is_empty() {
                    tool["Diffs"] = json!(diffs);
                }
                if !output.is_empty() {
                    tool["Output"] = json!(output);
                }
                if tool["Title"].is_string() {
                    self.update(rt, json!({"Activity":tool["Title"]}))?;
                }
                self.log(rt, json!({"Kind":"tool","Tool":tool}))?;
            }
            _ => {}
        }
        Ok(())
    }

    pub(super) async fn permission(
        &self,
        rt: &Runtime,
        p: &Value,
        cancel: &CancellationToken,
    ) -> Result<Option<String>> {
        let tool = &p["toolCall"];
        let kind = s(tool, "kind");
        let mut options = vec![];
        let mut ids = HashSet::new();
        for option in items(&p["options"]) {
            let key = required(option, "optionId")?;
            ensure!(ids.insert(key.to_owned()), "duplicate permission option");
            let class = required(option, "kind")?;
            ensure!(
                matches!(
                    class,
                    "allow_once" | "allow_always" | "reject_once" | "reject_always"
                ),
                "unknown permission option"
            );
            options.push(json!({"ID":key,"Name":detail(option,"name",80),"Kind":class}));
        }
        if options.is_empty() || cancel.is_cancelled() {
            return Ok(None);
        }
        let detail_text = [
            "description",
            "command",
            "path",
            "filePath",
            "file_path",
            "url",
            "query",
        ]
        .into_iter()
        .filter_map(|k| tool["rawInput"][k].as_str())
        .collect::<Vec<_>>()
        .join(" ");
        let request = id();
        let pending = json!({"ID":request,"Title":detail(tool,"title",160),"Kind":kind,
            "Detail":redact(&detail_text).chars().take(500).collect::<String>(),"Options":options,"At":now()});
        let sid = s(&self.current.lock(), "ID").to_owned();
        let automatic = rt.settings()["Approval"] == "allow-reads"
            && matches!(kind, "read" | "search" | "think");
        let selected = if let Some(choice) = options
            .iter()
            .find(|opt| automatic && opt["Kind"] == "allow_once")
        {
            Some(s(choice, "ID").to_owned())
        } else {
            let (tx, rx) = oneshot::channel();
            *self.pending.lock() = Some(Answer {
                request: request.clone(),
                options: ids.into_iter().collect(),
                reply: tx,
            });
            self.update(rt, json!({"Status":"waiting","Pending":pending}))?;
            let actions=options.iter().map(|opt|json!({"ID":id(),"Label":opt["Name"],
                "Kind":if matches!(s(opt,"Kind"),"allow_once"|"allow_always"){"approve"}else{"reject"},
                "Ref":sid,"Option":opt["ID"]})).collect::<Vec<_>>();
            let mut card = json!({"ID":request,"Kind":"needs-you","SessionID":sid,"Source":"Orb","Title":pending["Title"],
                "Body":pending["Detail"],"Urgent":true,"Actions":actions,"CreatedAt":now()});
            rt.publish_card(&card)?;
            let reply = tokio::select! {biased; _=cancel.cancelled()=>None, choice=rx=>choice.ok()};
            self.pending.lock().take();
            card["ResolvedAt"] = json!(now());
            rt.store().save_feed_item(&card)?;
            self.update(rt, json!({"Pending":null,"Status":"working"}))?;
            reply
        };
        let answer = options
            .iter()
            .find(|o| o["ID"].as_str() == selected.as_deref())
            .map(|o| s(o, "Name"))
            .unwrap_or_default();
        self.log(
            rt,
            json!({"Kind":"permission","Permission":pending,"Answer":answer}),
        )?;
        if cancel.is_cancelled() {
            return Ok(None);
        }
        Ok(selected)
    }

    pub(super) fn finish(&self, rt: &Runtime, mut patch: Value) -> Result<()> {
        let stop = s(&patch, "StopReason").to_owned();
        if matches!(
            stop.as_str(),
            "refusal" | "max_tokens" | "max_turn_requests"
        ) {
            patch["Status"] = json!("failed");
            patch["Problem"] = json!(stop);
        }
        patch["Summary"] = json!(redact(s(&patch, "Summary")));
        self.log(
            rt,
            json!({"Kind":"status","Text":if stop.is_empty(){s(&patch,"Problem")}else{&stop}}),
        )?;
        self.update(rt, patch)?;
        let state = self.current.lock().clone();
        if state["Role"] == "project" {
            rt.store().save_gateway_session(&state)?;
        }
        if stop == "end_turn" || state["Status"] == "failed" {
            rt.session_trigger(&state)?;
            if state["Role"] != "project" {
                rt.publish_card(&json!({"ID":id(),"Kind":"session-done","Title":state["Title"],"Source":state["AgentID"],
                    "Body":if state["Status"]=="failed"{s(&state,"Problem")}else{s(&state,"Summary")},
                    "SessionID":state["ID"],"CreatedAt":now()}))?;
            }
        }
        Ok(())
    }
}
