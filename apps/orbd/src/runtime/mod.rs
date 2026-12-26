//! Application facade, single-process lifecycle and snapshot composition.
//! Wire field names follow packages/core/application and protocol/command.go.
mod acp;
#[doc(hidden)]
pub use acp::supervise;
mod catalog;
mod folders;
mod knowledge;
mod memory;
mod oauth;
mod planner;
mod proactive;
mod tools;
use crate::{
    plugins::Plugins,
    server::Host,
    store::{Store, now, redact},
    voice::{self, Voice},
};
use anyhow::{Context, Result, bail, ensure};
use parking_lot::{Mutex, RwLock};
use serde_json::{Value, json};
use std::{
    collections::HashMap,
    path::{Path, PathBuf},
    sync::Arc,
    time::Duration,
};
use tokio::sync::watch;
use tokio_util::{sync::CancellationToken, task::TaskTracker};
use uuid::Uuid;

#[derive(Clone)]
pub struct Runtime(Arc<Inner>);

struct Inner {
    dir: PathBuf,
    store: Store,
    host: Host,
    stop: CancellationToken,
    jobs: TaskTracker,
    admission: Mutex<Admission>,
    changed: watch::Sender<u64>,
    state: RwLock<Value>,
    voice: Voice,
    plugins: Plugins,
    agents: acp::Agents,
    surface_mcp: RwLock<HashMap<String, Value>>,
    tasks: Mutex<HashMap<String, planner::Running>>,
    capacity: tokio::sync::Semaphore,
    page: Mutex<tools::Page>,
    catalog: tokio::sync::Mutex<()>,
    activity: Mutex<()>,
    scheduler: RwLock<Value>,
}
#[derive(Default)]
struct Admission {
    closing: bool,
    active: usize,
}
struct Permit(Runtime);
impl Drop for Permit {
    fn drop(&mut self) {
        self.0.0.admission.lock().active -= 1;
    }
}

fn s<'a>(v: &'a Value, name: &str) -> &'a str {
    v[name].as_str().unwrap_or_default()
}
fn required<'a>(v: &'a Value, name: &str) -> Result<&'a str> {
    let text = s(v, name).trim();
    ensure!(!text.is_empty(), "missing {name}");
    Ok(text)
}
fn items(v: &Value) -> &[Value] {
    v.as_array().map(Vec::as_slice).unwrap_or_default()
}
fn by_id<'a>(v: &'a Value, id: &str) -> Result<&'a Value> {
    items(v)
        .iter()
        .find(|x| x["ID"] == id)
        .context("item is no longer available")
}
fn merge(out: &mut Value, src: Value) {
    if let (Some(dst), Value::Object(obj)) = (out.as_object_mut(), src) {
        dst.extend(obj);
    }
}
fn id() -> String {
    Uuid::new_v4().to_string()
}
fn dep(ready: bool, detail: &str) -> Value {
    json!({"State":if ready {"ready"} else {"not-ready"},"Detail":detail,"Progress":-1})
}
fn defaults() -> Value {
    let home = std::env::var_os("HOME")
        .map(PathBuf::from)
        .unwrap_or_default();
    let workspace = if home.join("code").is_dir() {
        home.join("code")
    } else {
        home
    };
    let locale = ["LC_ALL", "LANG"]
        .into_iter()
        .filter_map(|k| std::env::var(k).ok())
        .find(|v| !v.trim().is_empty())
        .unwrap_or_default();
    json!({"Language":if locale.to_lowercase().contains("zh"){"zh-Hans"}else{"en"},
        "Proactivity":"balanced","Visual":"live","Approval":"allow-reads","Workspace":workspace,
        "Brain":"deepseek","BrainModel":"deepseek-flash","Voice":"af_sarah","BrainBaseURL":"",
        "HoldToTalk":"","QuietFrom":"","QuietUntil":"","Realtime":"","RealtimeModel":"",
        "ASRSource":"","ASRModel":"","TTSSource":"","TTSModel":"","BrainProfile":"",
        "MemoryLibrary":"","Orb":{},"Suggestions":[],"SelfImprove":"","Theme":""})
}
impl Runtime {
    pub fn open(dir: &Path, store: Store, host: Host, stop: CancellationToken) -> Result<Self> {
        let changed = watch::channel(0).0;
        let mut settings = defaults();
        let snapshot = store.snapshot()?;
        merge(&mut settings, snapshot["Settings"].clone());
        let plugins = Plugins::open(dir, changed.clone(), stop.clone())?;
        let agents = acp::Agents::open(&store, &snapshot)?;
        let state = json!({"Settings":settings,"Voice":{"Phase":"off"},"Page":{},
            "Health":{"Hearing":dep(false,""),"Voice":dep(false,""),"Brain":dep(false,""),
                "Microphone":dep(false,""),"CheckedAt":now()},
            "Daemon":dep(true,""),"Libraries":[],"Borrowables":[],"Connectors":[],"Voices":[]});
        let rt = Self(Arc::new(Inner {
            dir: dir.into(),
            store,
            host,
            stop,
            changed,
            jobs: TaskTracker::new(),
            admission: Mutex::default(),
            state: RwLock::new(state),
            voice: Voice::new(),
            agents,
            plugins,
            capacity: tokio::sync::Semaphore::new(2),
            surface_mcp: Default::default(),
            tasks: Mutex::default(),
            page: Mutex::default(),
            catalog: tokio::sync::Mutex::new(()),
            scheduler: Default::default(),
            activity: Mutex::default(),
        }));
        rt.refresh_catalog()?;
        rt.load_libraries()?;
        rt.init_scheduler(&snapshot)?;
        rt.recover_tasks(&snapshot)?;
        let weak = Arc::downgrade(&rt.0);
        rt.store().set_surface_handler(move |event| {
            let weak = weak.clone();
            async move {
                let rt = Runtime(weak.upgrade().context("runtime stopped")?);
                rt.surface_event(event).await
            }
        });
        Ok(rt)
    }
    pub async fn start(&self) -> Result<()> {
        let agents = items(&self.0.agents.snapshot())
            .iter()
            .map(|v| s(v, "ID").to_owned())
            .collect::<Vec<_>>();
        let servers =
            crate::surface::start_mcp(self.store().clone(), &agents, self.0.stop.clone()).await?;
        *self.0.surface_mcp.write() = servers;
        self.0.plugins.start(self.clone());
        self.probe_agents();
        self.start_scheduler();
        Ok(())
    }
    pub fn dir(&self) -> &Path {
        &self.0.dir
    }
    pub fn store(&self) -> &Store {
        &self.0.store
    }
    pub fn plugins(&self) -> &Plugins {
        &self.0.plugins
    }
    pub fn plugin_busy(&self) -> bool {
        matches!(
            s(&self.0.voice.snapshot(), "Phase"),
            "hearing" | "thinking" | "speaking" | "starting"
        )
    }
    pub async fn plugin_say(&self, text: &str) -> Result<()> {
        self.0.voice.speak(self.clone(), text).await?;
        Ok(())
    }
    pub fn host(&self) -> &Host {
        &self.0.host
    }
    pub fn settings(&self) -> Value {
        self.0.state.read()["Settings"].clone()
    }
    pub fn changes(&self) -> watch::Sender<u64> {
        self.0.changed.clone()
    }
    pub fn changed(&self) {
        self.0.changed.send_modify(|v| *v = v.wrapping_add(1));
    }
    pub fn subscribe(&self) -> watch::Receiver<u64> {
        self.0.changed.subscribe()
    }
    pub fn levels(&self) -> Value {
        self.0.voice.levels()
    }
    pub fn snapshot(&self) -> Value {
        let mut out = self
            .store()
            .snapshot()
            .unwrap_or_else(|_| json!({"Daemon":{"State":"unavailable","Progress":-1}}));
        let failed = out["Daemon"]["State"] == "unavailable";
        merge(&mut out, self.0.state.read().clone());
        let schedules = self.0.scheduler.read();
        out["Triggers"] = json!(
            schedules["Rules"]
                .as_object()
                .into_iter()
                .flat_map(|rules| rules.values())
                .map(|r| &r["Trigger"])
                .collect::<Vec<_>>()
        );
        drop(schedules);
        out["Agents"] = self.0.agents.snapshot();
        merge(&mut out, self.0.plugins.snapshot());
        if let Some(feed) = out["Feed"].as_array_mut() {
            feed.extend(self.0.plugins.feed());
            feed.sort_by(|a, b| s(b, "CreatedAt").cmp(s(a, "CreatedAt")));
        }
        let voice = self.0.voice.snapshot();
        if voice["Phase"].is_string() {
            out["Voice"] = voice;
        } else {
            merge(&mut out, voice);
        }
        if failed {
            out["Daemon"] =
                json!({"State":"unavailable","Detail":"Storage unavailable","Progress":-1});
        }
        out
    }
    fn admit(&self) -> Result<Permit> {
        let mut gate = self.0.admission.lock();
        ensure!(
            !gate.closing && !self.0.stop.is_cancelled(),
            "daemon shutting down"
        );
        gate.active += 1;
        Ok(Permit(self.clone()))
    }
    pub fn prepare_shutdown(&self) -> bool {
        let mut gate = self.0.admission.lock();
        if gate.closing {
            return true;
        }
        if gate.active > 0
            || self.0.voice.busy()
            || self.0.agents.busy()
            || !self.0.tasks.lock().is_empty()
        {
            return false;
        }
        gate.closing = true;
        true
    }
    pub async fn shutdown(&self) {
        self.0.admission.lock().closing = true;
        self.0.stop.cancel();
        self.0.voice.shutdown().await;
        self.0.jobs.close();
        let _ = tokio::time::timeout(Duration::from_secs(5), self.0.jobs.wait()).await;
    }
    fn patch(&self, fields: &Value) -> Result<()> {
        let mut state = self.0.state.write();
        let mut next = state["Settings"].clone();
        for (name, value) in fields.as_object().context("invalid settings update")? {
            ensure!(next.get(name).is_some(), "invalid setting {name}");
            match name.as_str() {
                "SelfImprove" => {
                    ensure!(
                        matches!(value.as_str(), Some("" | "off" | "ask" | "auto")),
                        "invalid self-improvement policy"
                    );
                    next[name] = value.clone();
                }
                "Suggestions" => {
                    let values = value.as_array().context("invalid suggestions")?;
                    ensure!(values.iter().all(Value::is_string), "invalid suggestion");
                    next[name] = json!(
                        values
                            .iter()
                            .filter_map(Value::as_str)
                            .map(str::trim)
                            .filter(|x| !x.is_empty())
                            .take(6)
                            .collect::<Vec<_>>()
                    );
                }
                "Orb" => {
                    let obj = value.as_object().context("invalid Orb style")?;
                    for (k, v) in obj {
                        match k.as_str() {
                            "reactivity" | "liveliness" => {
                                ensure!(v.as_u64().is_some_and(|n| n <= 100), "invalid movement")
                            }
                            "material" | "color" | "eyes" | "mood" => {
                                ensure!(v.is_string(), "invalid style value")
                            }
                            _ => bail!("invalid style field"),
                        }
                    }
                    next[name] = value.clone();
                }
                _ => {
                    ensure!(value.is_string(), "invalid setting {name}");
                    next[name] = value.clone();
                }
            }
        }
        self.store().save_settings(&next)?;
        let revoked = matches!(s(&state["Settings"], "Visual"), "on-demand" | "live")
            && !matches!(s(&next, "Visual"), "on-demand" | "live");
        state["Settings"] = next;
        drop(state);
        if revoked {
            self.0.voice.revoke_visual();
            self.host().cancel_input();
        }
        self.changed();
        Ok(())
    }
    pub fn record_turn(&self, turn: &Value) -> Result<()> {
        required(turn, "ID")?;
        ensure!(
            matches!(s(turn, "Speaker"), "user" | "orb"),
            "invalid speaker"
        );
        self.store().save_turn(turn)?;
        if turn["Speaker"] == "user" && turn["Done"] == true {
            self.0.page.lock().begin_turn(s(turn, "ID"));
        }
        self.changed();
        Ok(())
    }
    pub fn publish_voice_note(&self, short: &str, body: &str) -> Result<()> {
        self.store().save_note(&id(), short, body)?;
        self.changed();
        Ok(())
    }
    pub async fn dispatch(&self, method: &str, args: Value) -> Result<Value> {
        let _permit = self.admit()?;
        ensure!(args.is_object() || args.is_null(), "invalid arguments");
        let key = s(&args, "id");
        let on = match args.get("on") {
            None => false,
            Some(x) => x.as_bool().context("invalid switch")?,
        };
        let text = s(&args, "text");
        let result = match method {
            "listen" | "say" | "interrupt" | "previewVoice" => {
                return self.0.voice.dispatch(self.clone(), method, args).await;
            }
            "requestMicrophone" => {
                self.host().request_mic().await?;
                self.0.state.write()["Health"]["Microphone"] = dep(true, "");
                Value::Null
            }
            "settings" => {
                if let Some(p) = args.get("settings") {
                    self.patch(p)?;
                    self.refresh_catalog()?;
                }
                Value::Null
            }
            "completeOnboarding" => {
                self.store().set_onboarded()?;
                Value::Null
            }
            "setPage" => {
                self.set_page(&args["page"])?;
                Value::Null
            }
            "timeline" => return self.store().timeline(key),
            "probeAgents" => {
                self.probe_agents();
                Value::Null
            }
            "enableAgent" => {
                self.0.agents.enable(self.store(), key, on)?;
                Value::Null
            }
            "openSession" => json!(self.open_session(&args["session"], "you").await?),
            "prompt" => {
                self.prompt(key, text, "you").await?;
                Value::Null
            }
            "cancel" | "close" | "answer" | "markRead" => {
                self.control_session(method, &args).await?;
                Value::Null
            }
            "dismiss" | "act" => {
                self.act(method, key, s(&args, "option_id")).await?;
                Value::Null
            }
            "enableTrigger" | "deleteTrigger" => {
                self.trigger(method, key, on)?;
                Value::Null
            }
            "forget" => {
                self.store().delete_fact(key)?;
                Value::Null
            }
            "deleteSkill" => {
                self.store().delete_skill(key)?;
                Value::Null
            }
            "learn" | "borrow" | "scanBorrowables" | "removeConnector" => {
                self.knowledge(method, &args).await?;
                Value::Null
            }
            "connectBrain" | "setBrainModel" | "useBrainSource" | "connectSpeech"
            | "useSpeechSource" | "selectSpeechModel" | "installSpeechModel" | "installModel" => {
                self.models(method, &args).await?;
                Value::Null
            }
            "installPlugin" | "enablePlugin" | "reloadPlugin" | "rollbackPlugin"
            | "removePlugin" | "configurePlugin" | "runViewAction" | "callViewAction"
            | "undoChange" => {
                if matches!(method, "runViewAction" | "callViewAction") {
                    ensure!(args["action"].is_object(), "missing view action")
                }
                self.0.plugins.dispatch(self.clone(), method, args).await?
            }
            _ => bail!("unknown daemon command"),
        };
        self.changed();
        Ok(result)
    }
}

#[cfg(test)]
mod tests;
