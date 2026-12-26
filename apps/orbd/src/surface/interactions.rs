use super::*;

// Keep the Go field ordering for replay across upgrades.
#[derive(Deserialize, Serialize, Default)]
#[serde(default, deny_unknown_fields, rename_all = "camelCase")]
pub(super) struct Input {
    pub set_next: bool,
    pub card_id: String,
    pub anchor_revision: i64,
    pub request_id: String,
    pub delegate: bool,
    pub text: String,
    pub parent_id: String,
    pub block_id: String,
    pub quote: String,
    pub review: bool,
}
#[derive(Deserialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
struct Review {
    text: String,
    #[serde(default)]
    parent_id: String,
}
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Answer {
    value: String,
    #[serde(default)]
    status: String,
}
pub(super) struct Reply {
    pub status: u16,
    pub value: Value,
    pub callback: Option<Value>,
}
impl Reply {
    pub fn ok(v: Value) -> Self {
        Self {
            status: 200,
            value: v,
            callback: None,
        }
    }
    pub fn conflict(v: Value) -> Self {
        Self {
            status: 409,
            value: v,
            callback: None,
        }
    }
}
pub(super) fn find<'a>(blocks: &'a Value, id: &str) -> Option<&'a Value> {
    items(blocks).iter().find_map(|b| {
        if b["id"] == id {
            Some(b)
        } else {
            find(&b["children"], id)
        }
    })
}
fn locate<'a>(state: &'a Value, id: &str) -> Option<(usize, &'a Value)> {
    items(&state["threads"])
        .iter()
        .enumerate()
        .find_map(|(i, t)| {
            items(&t["comments"])
                .iter()
                .find(|c| c["id"] == id)
                .map(|c| (i, c))
        })
}
fn push(state: &mut Value, i: usize, mut comment: Value) -> Result<Value> {
    let seq = num(state, "snapshot").checked_add(1).ok_or(Invalid)?;
    state["snapshot"] = json!(seq);
    comment["depth"] = json!(1);
    comment["sequence"] = json!(seq);
    comment["createdAt"] = json!(now());
    array(&mut state["threads"][i], "comments")?.push(comment.clone());
    Ok(comment)
}
impl View<'_> {
    pub(super) fn human(
        &mut self,
        kind: &str,
        id: &str,
        body: &[u8],
        review: bool,
    ) -> Result<Reply> {
        let input = if review {
            let r: Review = decode(body)?;
            Input {
                text: r.text,
                parent_id: r.parent_id,
                review: true,
                ..Default::default()
            }
        } else {
            decode(body)?
        };
        self.comment(kind, id, input, json!({"role":"human"}))
    }
    pub(super) fn comment(
        &mut self,
        kind: &str,
        id: &str,
        input: Input,
        mut comment: Value,
    ) -> Result<Reply> {
        ensure!(
            !input.text.trim().is_empty()
                && input.text.len() <= 64 << 10
                && input.quote.len() <= 8 << 10,
            Invalid
        );
        ensure!(
            input.request_id.is_empty() || valid_id(&input.request_id),
            Invalid
        );
        ensure!(!input.review || kind == "goal", Invalid);
        ensure!(
            !input.set_next
                || (kind == "goal"
                    && !input.review
                    && !input.delegate
                    && !input.request_id.is_empty()
                    && !input.card_id.is_empty()
                    && input.anchor_revision > 0
                    && input.parent_id.is_empty()),
            Invalid
        );
        let d = self.detail(kind, id, false)?;
        let dir = Dir::target(self.store, kind, id, false)?;
        let mut state = comments(&dir)?;
        let human = comment["role"] == "human";
        let cid = if !human && !s(&comment, "id").is_empty() {
            s(&comment, "id").to_owned()
        } else if input.request_id.is_empty() {
            uuid::Uuid::new_v4().simple().to_string()
        } else {
            format!("human-{}", input.request_id)
        };
        let fp = hex(&fingerprint(&input)?);
        let mut status = 201;
        let i;
        if let Some((idx, old)) = locate(&state, &cid) {
            ensure!(state["deliveries"][&cid]["fingerprint"] == fp, Conflict);
            comment = old.clone();
            if state["deliveries"][&cid]["claimed"] == true
                || input.set_next && locate(&state, &format!("diff-{cid}")).is_some()
            {
                return Ok(Reply::ok(comment));
            }
            status = 200;
            i = idx;
        } else {
            comment["text"] = json!(input.text);
            comment["id"] = json!(cid);
            if input.parent_id.is_empty() {
                let mut thread = json!({"id":cid,"comments":[]});
                if !input.card_id.is_empty() {
                    ensure!(
                        kind == "goal"
                            && input.block_id.is_empty()
                            && input.quote.is_empty()
                            && input.anchor_revision >= 0,
                        Invalid
                    );
                    let b = board::read(self.db, id, input.anchor_revision)?;
                    let card = items(&b["cards"])
                        .iter()
                        .find(|c| c["id"] == input.card_id && c["removed"] != true)
                        .ok_or(Invalid)?;
                    thread["cardId"] = json!(input.card_id);
                    thread["anchorRevision"] = b["revision"].clone();
                    thread["quote"] = card["title"].clone();
                } else {
                    ensure!(input.anchor_revision == 0, Invalid);
                    if !input.block_id.is_empty() || !input.quote.is_empty() {
                        let b = find(&d["document"]["blocks"], &input.block_id).ok_or(Invalid)?;
                        ensure!(
                            !input.block_id.is_empty() && xml::plain(b).contains(&input.quote),
                            Invalid
                        );
                        thread["blockId"] = json!(input.block_id);
                        if !input.quote.is_empty() {
                            thread["quote"] = json!(input.quote);
                        }
                    }
                }
                let threads = array(&mut state, "threads")?;
                i = threads.len();
                threads.push(thread);
            } else {
                ensure!(
                    input.card_id.is_empty()
                        && input.block_id.is_empty()
                        && input.quote.is_empty()
                        && input.anchor_revision == 0,
                    Invalid
                );
                let (idx, parent) = locate(&state, &input.parent_id).ok_or(Invalid)?;
                ensure!(human || parent["role"] == "human", Conflict);
                i = idx;
                comment["parentId"] = json!(input.parent_id);
            }
            comment = push(&mut state, i, comment)?;
        }
        if !input.request_id.is_empty() {
            state["deliveries"][&cid] = json!({"fingerprint":fp,"claimed":!input.set_next});
        }
        if input.set_next {
            let before = board::read(self.db, id, input.anchor_revision)?;
            let prior = items(&before["cards"])
                .iter()
                .find(|c| c["id"] == input.card_id && c["removed"] != true)
                .ok_or(Conflict)?;
            let after = self.change(
                &d,
                board::Change {
                    request_id: cid.clone(),
                    base: input.anchor_revision,
                    op: "next".into(),
                    card_id: input.card_id.clone(),
                    value: input.text.clone(),
                    ..Default::default()
                },
            )?;
            let current = items(&after["cards"])
                .iter()
                .find(|c| c["id"] == input.card_id)
                .ok_or(Conflict)?;
            let text = format!(
                "v{} → v{} · {}\n− {}\n+ {}",
                input.anchor_revision,
                num(&after, "revision"),
                s(current, "title"),
                s(prior, "note"),
                s(current, "note")
            );
            push(
                &mut state,
                i,
                json!({"id":format!("diff-{cid}"),"parentId":cid,"agentId":"orb","role":"executor","text":text}),
            )?;
        }
        if kind == "post" && reader::is_story(self.db, id)? {
            self.db.execute("UPDATE stories SET comments=max(comments,?1),participated=participated OR ?2,feedback=CASE WHEN ?2 THEN json_set(CAST(feedback AS TEXT),'$.readThrough',max(?1,coalesce(json_extract(CAST(feedback AS TEXT),'$.readThrough'),0))) ELSE feedback END WHERE id=?3",params![num(&state,"snapshot"),human,id])?;
        }
        dir.write_state("comments.json", &state)?;
        self.notify(kind, id, "comment", 0);
        let callback=(human&&!input.set_next).then(||{
            static MENTION:std::sync::LazyLock<regex::Regex>=std::sync::LazyLock::new(||regex::Regex::new(r"(?:^|\s)@([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})\b").unwrap());
            let mentioned=if input.review{None}else{MENTION.captures(&input.text)};
            let agent=mentioned.as_ref().and_then(|c|c.get(1)).map_or("",|m|m.as_str());
            let context=if !input.review&&!input.delegate {
                let data=json!({"document":d["document"],"board":d["board"],"discussion":state["threads"][i]});
                crate::store::redact(&data.to_string())
            } else {String::new()};
            json!({"context":context,"type":if input.review{"review"}else if !input.parent_id.is_empty(){"words"}else{"reply"},"kind":kind,"id":id,"text":input.text,"commentId":cid,"parentId":input.parent_id,"agent":agent,"snapshot":comment["sequence"],"cardId":input.card_id,"delegate":input.delegate})
        });
        Ok(Reply {
            status,
            value: comment,
            callback,
        })
    }
    pub(super) fn answer(&mut self, kind: &str, id: &str, ask: &str, body: &[u8]) -> Result<Reply> {
        let mut a: Answer = decode(body)?;
        if a.status.is_empty() {
            a.status = "submitted".into();
        }
        ensure!(
            matches!(a.status.as_str(), "submitted" | "draft") && !ask.trim().is_empty(),
            Invalid
        );
        let mut d = self.detail(kind, id, false)?;
        let dir = Dir::target(self.store, kind, id, false)?;
        let comment_ask = items(&d["comments"]["threads"])
            .iter()
            .flat_map(|t| items(&t["comments"]))
            .find(|c| c["ask"]["id"] == ask);
        if let Some(c) = comment_ask {
            ensure!(
                a.status == "submitted"
                    && c["ask"]["expired"] != true
                    && items(&c["ask"]["options"])
                        .iter()
                        .any(|v| v["value"] == a.value),
                Invalid
            );
            let answered = s(&c["ask"], "answered");
            if !answered.is_empty() {
                ensure!(answered == a.value, Conflict);
                return Ok(Reply::ok(
                    json!({"askId":ask,"value":a.value,"status":"settled"}),
                ));
            }
        } else {
            let block = find(&d["document"]["blocks"], ask).ok_or(Invalid)?;
            ensure!(
                block["tag"] == "ask"
                    && items(&block["children"])
                        .iter()
                        .any(|c| c["tag"] == "option" && c["attrs"]["value"] == a.value),
                Invalid
            );
        }
        let current = &d["answers"][ask];
        if matches!(s(current, "status"), "submitted" | "settled") {
            ensure!(
                current["value"] == a.value && a.status == "submitted",
                Conflict
            );
            return Ok(Reply::ok(current.clone()));
        }
        let session_id = comment_ask
            .map(|comment| decisions::active_session(self.db, &d, comment, ask, &a.value))
            .transpose()?;
        let feed_id = s(&d, "topicKey").strip_prefix("feed:").unwrap_or_default();
        let decision = comment_ask.is_some()
            || s(&d, "topicKey").starts_with("feed:")
            || s(&d, "topicKey").starts_with("inherit:");
        let answer = json!({"askId":ask,"status":a.status,"value":a.value,"updatedAt":now()});
        let callback=(a.status=="submitted").then(||json!({"type":if decision{"ask"}else{"reply"},"kind":kind,"id":id,"askId":ask,"value":a.value,"text":format!("Answer to {ask}: {}",a.value),"commentAsk":comment_ask.is_some(),"sessionId":session_id,"feedId":feed_id}));
        d["answers"][ask] = answer.clone();
        dir.write_state("answers.json", &d["answers"])?;
        self.notify(kind, id, "answer", 0);
        Ok(Reply {
            status: 200,
            value: answer,
            callback,
        })
    }
    fn finish(&mut self, event: &Value, success: bool) -> Result<Value> {
        let kind = s(event, "kind");
        let id = s(event, "id");
        let dir = Dir::target(self.store, kind, id, false)?;
        let ask = s(event, "askId");
        if !ask.is_empty() {
            let mut answers = dir.state("answers.json", json!({}))?;
            ensure!(
                answers[ask]["status"] == "submitted" && answers[ask]["value"] == event["value"],
                Conflict
            );
            if success {
                answers[ask]["status"] = json!("settled");
                answers[ask]["note"] = json!("Done.");
                answers[ask]["updatedAt"] = json!(now());
                if event["commentAsk"] == true {
                    let mut state = comments(&dir)?;
                    for t in array(&mut state, "threads")? {
                        for c in array(t, "comments")? {
                            if c["ask"]["id"] == ask {
                                remove(&mut c["ask"], "expired");
                                c["ask"]["answered"] = event["value"].clone();
                            }
                        }
                    }
                    dir.write_state("comments.json", &state)?;
                }
            } else {
                remove(&mut answers, ask);
            }
            dir.write_state("answers.json", &answers)?;
            self.notify(kind, id, "answer", 0);
            return Ok(answers[ask].clone());
        }
        let cid = s(event, "commentId");
        if cid.starts_with("human-") && !success {
            let mut state = comments(&dir)?;
            ensure!(state["deliveries"][cid].is_object(), Conflict);
            state["deliveries"][cid]["claimed"] = json!(false);
            dir.write_state("comments.json", &state)?;
        }
        Ok(Value::Null)
    }
}
pub(super) async fn dispatch(store: Store, mut reply: Reply) -> Result<Reply> {
    let Some(mut event) = reply.callback.take() else {
        return Ok(reply);
    };
    let handler = store.handler.read().clone();
    let decision = event["type"] == "ask";
    let mut result = match &handler {
        Some(f) => f(event.clone()).await,
        None => Ok(false),
    };
    let settled = decision && matches!(result, Ok(true));
    if matches!(result, Ok(false)) {
        if decision {
            result = Err(Missing.into())
        } else if event["type"] == "words"
            && let Some(f) = handler
        {
            event["type"] = json!("reply");
            result = f(event.clone()).await;
        }
    }
    if settled || result.is_err() {
        let success = result.is_ok();
        let saved =
            tokio::task::spawn_blocking(move || store.surface(|v| v.finish(&event, success)))
                .await??;
        if success {
            reply.value = saved;
        } else {
            reply.value = json!({"saved":reply.value,"error":"Saved, but dispatch failed."});
            reply.status = 502;
        }
    }
    Ok(reply)
}
