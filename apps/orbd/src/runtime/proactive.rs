//! The committed rule revision is checked again after every asynchronous
//! observation. A changed script or web page can supply evidence, never grants.
use super::*;
use catalog::{read_json, write_json};
use chrono::{DateTime, Datelike, Local, TimeDelta, TimeZone, Timelike, Utc};
use sha2::{Digest, Sha256};
use std::fs;
const ZERO: &str = "0001-01-01T00:00:00Z";

fn fields(spec: &str) -> Result<[u64; 5]> {
    let words: Vec<_> = spec.split_whitespace().collect();
    ensure!(words.len() == 5, "expected a five-field schedule");
    let mut sets = [0u64; 5];
    for (i, (min, max)) in [(0, 59), (0, 23), (1, 31), (1, 12), (0, 7)]
        .into_iter()
        .enumerate()
    {
        for part in words[i].split(',') {
            let (body, step) = part.split_once('/').unwrap_or((part, "1"));
            let step = step.parse::<usize>()?;
            ensure!(step > 0, "invalid cron step");
            let (lo, hi) = if body == "*" {
                (min, max)
            } else {
                let (l, h) = body.split_once('-').unwrap_or((body, body));
                (l.parse::<usize>()?, h.parse::<usize>()?)
            };
            ensure!(lo >= min && hi <= max && lo <= hi, "invalid cron range");
            for n in (lo..=hi).step_by(step) {
                sets[i] |= 1 << if i == 4 { n % 7 } else { n };
            }
        }
    }
    Ok(sets)
}

fn occurrence<T: TimeZone>(rule: &Value, after: DateTime<Utc>, zone: T) -> Result<DateTime<Utc>> {
    let trigger = &rule["Trigger"];
    let spec = required(trigger, "Spec")?;
    if trigger["Kind"] == "reminder" {
        let start = DateTime::parse_from_rfc3339(spec)?.with_timezone(&zone);
        let repeat = s(rule, "Repeat");
        if start.with_timezone(&Utc) > after || matches!(s(trigger, "LastFired"), "" | ZERO) {
            return Ok(start.to_utc());
        }
        let mut day = after.with_timezone(&zone).date_naive();
        for _ in 0..15 {
            let valid = match repeat {
                "daily" => true,
                "weekly" => day.weekday() == start.weekday(),
                "weekdays" => day.weekday().number_from_monday() <= 5,
                _ => bail!("invalid repeat"),
            };
            if valid
                && let Some(time) = zone
                    .from_local_datetime(&day.and_time(start.time()))
                    .earliest()
                && time.to_utc() > after
            {
                return Ok(time.to_utc());
            }
            day = day.succ_opt().context("date overflow")?;
        }
        bail!("unreachable occurrence")
    }
    if let Some(raw) = spec.strip_prefix("every ") {
        let duration = humantime::parse_duration(raw.trim())?;
        ensure!(duration.as_secs() >= 60, "minimum interval is one minute");
        return after
            .checked_add_signed(TimeDelta::from_std(duration)?)
            .context("invalid duration");
    }
    let set = fields(spec)?;
    let wild = spec
        .split_whitespace()
        .map(|x| x == "*")
        .collect::<Vec<_>>();
    let mut current = DateTime::from_timestamp(after.timestamp().div_euclid(60) * 60, 0)
        .context("invalid timestamp")?;
    let end = after + TimeDelta::days(366 * 8);
    while current < end {
        current += TimeDelta::minutes(1);
        let time = current.with_timezone(&zone);
        let test = |field: usize, n: u32| set[field] & (1 << n) != 0;
        let dom = test(2, time.day());
        let dow = test(4, time.weekday().num_days_from_sunday());
        let day = if wild[2] || wild[4] {
            dom && dow
        } else {
            dom || dow
        };
        if !day || !test(3, time.month()) || !test(1, time.hour()) {
            current += TimeDelta::minutes(i64::from(59 - time.minute()));
            continue;
        }
        if test(0, time.minute()) {
            return Ok(current);
        }
    }
    bail!("no upcoming occurrence")
}
fn next(rule: &Value, at: DateTime<Utc>) -> Result<String> {
    let zone = s(rule, "TimeZone");
    let result = if zone.is_empty() {
        occurrence(rule, at, Local)?
    } else {
        occurrence(rule, at, zone.parse::<chrono_tz::Tz>()?)?
    };
    Ok(result.to_rfc3339())
}
fn fingerprint(path: &Path, depth: u8, remaining: &mut usize, digest: &mut Sha256) -> Result<()> {
    if depth == 0 || *remaining == 0 {
        return Ok(());
    }
    let meta = path.symlink_metadata()?;
    if meta.is_symlink() {
        return Ok(());
    }
    digest.update(path.as_os_str().as_encoded_bytes());
    if meta.is_file() {
        *remaining -= 1;
        digest.update(meta.len().to_be_bytes());
        let modified = meta
            .modified()?
            .duration_since(std::time::UNIX_EPOCH)?
            .as_nanos();
        digest.update(modified.to_be_bytes());
    } else if meta.is_dir() {
        let mut entries = fs::read_dir(path)?
            .take(*remaining)
            .collect::<std::io::Result<Vec<_>>>()?;
        entries.sort_by_key(|d| d.file_name());
        for e in entries {
            fingerprint(&e.path(), depth - 1, remaining, digest)?;
        }
    }
    Ok(())
}
async fn observe(trigger: &Value) -> Result<String> {
    let spec = required(trigger, "Spec")?;
    let mut hash = Sha256::new();
    if trigger["Kind"] == "watch-path" {
        let path = PathBuf::from(spec);
        ensure!(path.is_absolute(), "watch requires an absolute path");
        let mut count = 2000;
        fingerprint(&path, 9, &mut count, &mut hash)?;
    } else {
        let url = reqwest::Url::parse(spec)?;
        ensure!(
            url.scheme() == "https" && url.username().is_empty() && url.password().is_none(),
            "invalid watch URL"
        );
        let mut response = reqwest::Client::builder()
            .redirect(reqwest::redirect::Policy::none())
            .timeout(Duration::from_secs(20))
            .build()?
            .get(url)
            .send()
            .await?;
        ensure!(response.status().is_success(), "watch request failed");
        let mut size = 0;
        while let Some(chunk) = response.chunk().await? {
            size += chunk.len();
            ensure!(size <= 2 << 20, "watch response too large");
            hash.update(chunk);
        }
    }
    Ok(format!("{:x}", hash.finalize()))
}
impl Runtime {
    pub(super) fn init_scheduler(&self, db: &Value) -> Result<()> {
        let path = self.dir().join("proactive.json");
        let mut scheduler = read_json(&path, json!({}))?;
        ensure!(scheduler.is_object(), "invalid proactive state");
        if scheduler["Rules"].is_null() {
            scheduler["Rules"] = json!({});
            for t in items(&db["Triggers"]) {
                scheduler["Rules"][required(t, "ID")?] = json!({"Trigger":t});
            }
        }
        let rules = scheduler["Rules"]
            .as_object_mut()
            .context("invalid rules")?;
        for (key, rule) in rules {
            let tr = &rule["Trigger"];
            ensure!(key == required(tr, "ID")?, "rule id mismatch");
            if tr["Enabled"] == true
                && matches!(s(tr, "Kind"), "schedule" | "reminder")
                && matches!(s(tr, "NextFire"), "" | ZERO)
            {
                rule["Trigger"]["NextFire"] = json!(next(rule, Utc::now())?);
            }
        }
        self.persist_schedule(scheduler)
    }
    fn persist_schedule(&self, value: Value) -> Result<()> {
        write_json(&self.dir().join("proactive.json"), &value)?;
        *self.0.scheduler.write() = value;
        self.changed();
        Ok(())
    }
    pub(super) fn trigger(&self, method: &str, key: &str, on: bool) -> Result<()> {
        let _lock = self.0.activity.lock();
        let mut value = self.0.scheduler.read().clone();
        let rules = value["Rules"].as_object_mut().context("missing rules")?;
        let rule = rules.get_mut(key).context("unknown trigger")?;
        if method == "deleteTrigger" {
            rules.remove(key);
            self.store().delete_trigger(key)?;
        } else {
            rule["Trigger"]["Enabled"] = json!(on);
            if on && matches!(s(&rule["Trigger"], "Kind"), "schedule" | "reminder") {
                rule["Trigger"]["NextFire"] = json!(next(rule, Utc::now())?);
            }
            rule["Revision"] = json!(id());
        }
        self.persist_schedule(value)
    }
    pub(super) fn subscription(&self, name: &str, args: &Value) -> Result<Value> {
        let _lock = self.0.activity.lock();
        let mut value = self.0.scheduler.read().clone();
        let rules = value["Rules"].as_object_mut().context("missing rules")?;
        if name == "unsubscribe" {
            let key = required(args, "id")?;
            ensure!(
                rules.get(key).is_some_and(|r| r["Subscription"] == true),
                "only agent subscriptions can be removed"
            );
            rules.remove(key);
            self.persist_schedule(value)?;
            return Ok(json!({"ok":true}));
        }
        ensure!(
            rules.values().filter(|r| r["Subscription"] == true).count() < 8,
            "subscription limit reached"
        );
        let key = id();
        let spec = required(args, "spec")?;
        let kind = required(args, "kind")?;
        let mut rule = json!({"Subscription":true,"Revision":id(),"Trigger":{"ID":key,"Kind":kind,"Name":required(args,"name")?,
            "Spec":spec,"Enabled":true,"ByOrb":true,"Instruction":required(args,"instruction")?,"CreatedAt":now()}});
        match kind {
            "schedule" => rule["Trigger"]["NextFire"] = json!(next(&rule, Utc::now())?),
            "session" => ensure!(
                matches!(
                    spec.split(':').next(),
                    Some("finished" | "failed" | "waiting")
                ),
                "invalid session event"
            ),
            "watch-path" => ensure!(
                Path::new(spec).is_absolute(),
                "absolute watch path required"
            ),
            "watch-url" => ensure!(
                reqwest::Url::parse(spec)?.scheme() == "https",
                "HTTPS required"
            ),
            _ => bail!("unsupported subscription"),
        }
        rules.insert(key.clone(), rule);
        self.persist_schedule(value)?;
        Ok(json!({"id":key}))
    }
    fn fire(&self, expected: &Value, observed: Option<String>) -> Result<()> {
        let _permit = self.admit()?;
        let _lock = self.0.activity.lock();
        let key = required(&expected["Trigger"], "ID")?;
        let mut value = self.0.scheduler.read().clone();
        let rule = &mut value["Rules"][key];
        if *rule != *expected
            || rule["Trigger"]["Enabled"] != true
            || !self.store().schedule_allowed(key)?
        {
            return Ok(());
        }
        if let Some(hash) = observed {
            if rule["Fingerprint"] == hash {
                return Ok(());
            }
            let first = s(rule, "Fingerprint").is_empty();
            rule["Fingerprint"] = json!(hash);
            if first {
                return self.persist_schedule(value);
            }
        }
        let trigger = rule["Trigger"].clone();
        rule["Trigger"]["LastFired"] = json!(now());
        if trigger["Kind"] == "reminder" && matches!(s(rule, "Repeat"), "" | "once") {
            rule["Trigger"]["Enabled"] = json!(false);
            rule["Trigger"]["NextFire"] = json!(ZERO);
        } else if matches!(s(&trigger, "Kind"), "schedule" | "reminder") {
            rule["Trigger"]["NextFire"] = json!(next(rule, Utc::now())?);
        }
        self.persist_schedule(value)?;
        if trigger["Kind"] == "reminder" {
            self.publish_card(&json!({"ID":id(),"Kind":"brief","Source":"Orb","TriggerID":key,"Title":trigger["Name"],"Body":trigger["Instruction"],"Urgent":true,"CreatedAt":now()}))?;
        } else {
            self.submit(required(&trigger, "Instruction")?, "trigger", "", "", key)?;
        }
        Ok(())
    }
    pub(super) fn session_trigger(&self, sess: &Value) -> Result<()> {
        let event = match s(sess, "Status") {
            "failed" => "failed",
            "waiting" => "waiting",
            _ => "finished",
        };
        let state = self.0.scheduler.read().clone();
        for rule in state["Rules"]
            .as_object()
            .into_iter()
            .flat_map(|v| v.values())
        {
            let t = &rule["Trigger"];
            if t["Enabled"] == true
                && t["Kind"] == "session"
                && (t["Spec"] == event || t["Spec"] == format!("{event}:{}", s(sess, "AgentID")))
            {
                self.fire(rule, None)?;
            }
        }
        Ok(())
    }
    pub(super) fn start_scheduler(&self) {
        let rt = self.clone();
        self.0.jobs.spawn(async move {
            let mut tick = tokio::time::interval(Duration::from_secs(1));
            tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);
            let mut watch = tokio::time::Instant::now();
            let start = Utc::now();
            let mut overdue = Vec::new();
            let mut initial = true;
            loop {
                tokio::select! {_=rt.0.stop.cancelled()=>break,_=tick.tick()=>{}}
                let state = rt.0.scheduler.read().clone();
                let Some(rows) = state["Rules"].as_object() else {
                    break;
                };
                let sample = tokio::time::Instant::now() >= watch;
                if sample {
                    watch = tokio::time::Instant::now() + Duration::from_secs(60);
                }
                if initial {
                    overdue = rows
                        .values()
                        .filter_map(|rule| {
                            let t = &rule["Trigger"];
                            let deadline = DateTime::parse_from_rfc3339(s(t, "NextFire"))
                                .ok()?
                                .to_utc();
                            (deadline <= start
                                && t["Enabled"] == true
                                && matches!(s(t, "Kind"), "schedule" | "reminder"))
                            .then(|| (deadline, s(t, "ID").to_owned()))
                        })
                        .collect();
                    overdue.sort();
                    initial = false;
                }
                for (key, rule) in rows {
                    let t = &rule["Trigger"];
                    if t["Enabled"] != true || !rt.store().schedule_allowed(key).unwrap_or(false) {
                        continue;
                    }
                    match s(t, "Kind") {
                        "schedule" | "reminder" => {
                            let Ok(due) = DateTime::parse_from_rfc3339(s(t, "NextFire")) else {
                                continue;
                            };
                            let offset = overdue
                                .iter()
                                .position(|(_, id)| id == key)
                                .unwrap_or_default();
                            let now = Utc::now();
                            if due.to_utc() <= now
                                && now >= start + TimeDelta::seconds(30 * offset as i64)
                            {
                                let _ = rt.fire(rule, None);
                            }
                        }
                        "watch-path" | "watch-url" if sample => {
                            let result =
                                tokio::select! {_=rt.0.stop.cancelled()=>return,v=observe(t)=>v};
                            if let Ok(hash) = result {
                                let _ = rt.fire(rule, Some(hash));
                            }
                        }
                        _ => {}
                    }
                }
            }
        });
    }
    pub(super) fn publish_card(&self, card: &Value) -> Result<()> {
        self.store().save_feed_item(card)?;
        self.changed();
        if self.host().connected() {
            let host = self.host().clone();
            let card = card.clone();
            let stop = self.0.stop.clone();
            self.0.jobs.spawn(async move {
                tokio::select! {_=stop.cancelled()=>{},_=host.action("notification.show",card)=>{}}
            });
        }
        Ok(())
    }
    pub(super) async fn act(&self, method: &str, key: &str, option: &str) -> Result<()> {
        if self
            .plugins()
            .act(
                key,
                if method == "dismiss" {
                    "not-now"
                } else {
                    option
                },
            )
            .await?
        {
            self.changed();
            return Ok(());
        }
        let mut card = self
            .store()
            .feed()?
            .into_iter()
            .find(|v| v["ID"] == key)
            .context("feed item no longer available")?;
        if method == "act" {
            let action = by_id(&card["Actions"], option)?;
            match s(action, "Kind") {
                "open-session" | "open-url" => return Ok(()),
                "approve" | "reject" => {
                    self.control_session("answer",&json!({"id":card["SessionID"],"request_id":key,"option_id":action["Option"]})).await?;
                }
                "accept" if !s(&card, "TriggerID").is_empty() => {
                    self.trigger("enableTrigger", s(&card, "TriggerID"), true)?
                }
                "ask" | "accept" => {
                    self.submit(required(action, "Ref")?, "client", "", "", key)?;
                }
                _ => bail!("unsupported feed action"),
            }
        }
        card["ResolvedAt"] = json!(now());
        self.store().save_feed_item(&card)?;
        self.changed();
        Ok(())
    }
}
