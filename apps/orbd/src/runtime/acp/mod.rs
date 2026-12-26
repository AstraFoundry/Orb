//! ACP mounts, control operations, independent session workers and journals.
mod journal;
mod peer;
mod worktree;
use super::*;
use peer::Peer;
pub use peer::supervise;
use tokio::{
    sync::{Mutex as AsyncMutex, oneshot},
    time::timeout,
};

const CONTROL: Duration = Duration::from_secs(15);
const PROBE: Duration = Duration::from_secs(45);
const CANCEL: Duration = Duration::from_secs(5);

pub(super) struct Agents {
    catalog: RwLock<Vec<Value>>,
    sessions: RwLock<HashMap<String, Arc<Session>>>,
    probing: Mutex<bool>,
}
struct Session {
    current: Mutex<Value>,
    peer: Arc<AsyncMutex<Option<Peer>>>,
    cancel: Mutex<Option<CancellationToken>>,
    pending: Mutex<Option<Answer>>,
}
struct Answer {
    request: String,
    options: Vec<String>,
    reply: oneshot::Sender<String>,
}
impl Session {
    fn new(current: Value) -> Self {
        Self {
            current: Mutex::new(current),
            peer: Default::default(),
            cancel: Default::default(),
            pending: Default::default(),
        }
    }
    fn update(&self, rt: &Runtime, patch: Value) -> Result<()> {
        let mut state = self.current.lock();
        let mut next = state.clone();
        merge(&mut next, patch);
        next["UpdatedAt"] = json!(now());
        rt.store().save_session(&next)?;
        *state = next;
        rt.changed();
        Ok(())
    }
}
impl Agents {
    pub(super) fn open(store: &Store, snapshot: &Value) -> Result<Self> {
        let catalog = peer::catalog(&store.agent_prefs()?);
        let mut sessions = HashMap::new();
        let bindings = store.gateway_sessions()?;
        for mut entry in items(&snapshot["Sessions"]).iter().cloned() {
            if let Some(binding) = bindings.iter().find(|b| {
                b["ID"] == entry["ID"] && b["AgentID"] == entry["AgentID"] && b["Owner"] == "local"
            }) {
                let original = entry.clone();
                merge(&mut entry, binding.clone());
                merge(&mut entry, original);
            }
            if entry.get("Cwd").is_none() {
                continue;
            }
            if matches!(s(&entry, "Status"), "starting" | "working" | "waiting") {
                entry["Status"] = json!("failed");
                entry["Problem"] =
                    json!("The daemon stopped during this turn. No work was resubmitted.");
                entry["Pending"] = Value::Null;
                entry["UpdatedAt"] = json!(now());
                store.save_session(&entry)?;
            }
            sessions.insert(s(&entry, "ID").to_owned(), Arc::new(Session::new(entry)));
        }
        Ok(Self {
            catalog: RwLock::new(catalog),
            sessions: RwLock::new(sessions),
            probing: Mutex::default(),
        })
    }
    pub(super) fn snapshot(&self) -> Value {
        json!(*self.catalog.read())
    }
    pub(super) fn busy(&self) -> bool {
        self.sessions.read().values().any(|sess| {
            sess.cancel.lock().is_some()
                || matches!(s(&sess.current.lock(), "Status"), "waiting-external")
        })
    }
    pub(super) fn enable(&self, store: &Store, key: &str, on: bool) -> Result<()> {
        let mut catalog = self.catalog.write();
        let agent = catalog
            .iter_mut()
            .find(|v| v["ID"] == key)
            .context("agent is not in catalog")?;
        store.save_agent_pref(key, on)?;
        agent["Enabled"] = json!(on);
        Ok(())
    }
    fn lookup(&self, agent: &str) -> Result<Value> {
        let list = self.catalog.read();
        let row = list
            .iter()
            .find(|v| v["ID"] == agent)
            .context("unknown agent")?;
        ensure!(
            row["Enabled"] == true && row["Availability"] == "ready",
            "agent is unavailable or disabled"
        );
        Ok(row.clone())
    }
    fn get(&self, key: &str) -> Result<Arc<Session>> {
        self.sessions
            .read()
            .get(key)
            .cloned()
            .context("unknown session")
    }
}
impl Runtime {
    pub(super) fn probe_agents(&self) {
        let mut busy = self.0.agents.probing.lock();
        if *busy {
            return;
        }
        *busy = true;
        drop(busy);
        let rt = self.clone();
        self.0.jobs.spawn(async move{
            let prefs=rt.store().agent_prefs().unwrap_or_default();
            let mut catalog=peer::catalog(&prefs);
            for agent in &mut catalog {if agent["Availability"]!="missing" {agent["Availability"]=json!("probing");}}
            *rt.0.agents.catalog.write()=catalog.clone();
            rt.changed();
            let probes=catalog.into_iter().filter(|a|a["Availability"]=="probing").map(|row|{
                let rt=rt.clone();
                async move{
                    let status=tokio::select!{
                        _=rt.0.stop.cancelled()=>return,
                        result=timeout(PROBE,Peer::probe(&row))=>match result{
                            Ok(Ok(status))=>status,
                            Ok(Err(err)) if err.to_string()=="ACP authentication required"=>json!({"Availability":"needs-auth","Problem":"Sign in to this agent before using it."}),
                            _=>json!({"Availability":"broken","Problem":"The ACP agent could not start a session."}),
                        }
                    };
                    let mut agents=rt.0.agents.catalog.write();
                    if let Some(v)=agents.iter_mut().find(|v|v["ID"]==row["ID"]){
                        merge(v,status);
                        v["ProbedAt"]=json!(now());
                        let enabled=rt.store().agent_prefs().map(|p|p[s(v,"ID")].as_bool().unwrap_or(v["Availability"]=="ready")).unwrap_or(false);
                        v["Enabled"]=json!(enabled);
                    }
                    rt.changed();
                }
            });
            futures_util::future::join_all(probes).await;
            *rt.0.agents.probing.lock()=false;
        });
    }
    pub(super) fn session(&self, key: &str) -> Result<Value> {
        Ok(self.0.agents.get(key)?.current.lock().clone())
    }
    pub(super) async fn open_session(&self, request: &Value, by: &str) -> Result<String> {
        ensure!(request.is_object(), "missing session request");
        let key = required(request, "Agent")?;
        self.0.agents.lookup(key)?;
        let settings = self.settings();
        let mut cwd = s(request, "Cwd").trim();
        if cwd.is_empty() {
            cwd = s(&settings, "Workspace");
        }
        let path = PathBuf::from(cwd)
            .canonicalize()
            .context("invalid workspace")?;
        ensure!(path.is_dir(), "workspace must be a directory");
        let prompt = s(request, "Prompt").trim();
        let mut title = s(request, "Title").trim().to_owned();
        if title.is_empty() {
            title = prompt.chars().take(80).collect();
        }
        let sid = id();
        let at = now();
        let mut state = json!({"ID":sid,"AgentID":key,"Title":title,"Cwd":path,
            "Status":"starting","CreatedAt":at,"UpdatedAt":at,"Unread":0});
        if by == "orb" {
            let allocation = worktree::allocate(&path, &sid).await?;
            if let Some((checkout, branch)) = allocation {
                state["Cwd"] = json!(checkout);
                state["WorktreePath"] = json!(checkout);
                state["WorktreeBranch"] = json!(branch);
            }
            state["Owner"] = json!("local");
            state["Role"] = json!("project");
            state["BranchID"] = request["BranchID"].clone();
            state["GoalID"] = request["GoalID"].clone();
        }
        self.store().save_session(&state)?;
        let session = Arc::new(Session::new(state));
        self.0
            .agents
            .sessions
            .write()
            .insert(sid.clone(), session.clone());
        if let Err(error) = self.run(session.clone(), prompt, by) {
            session.update(self, json!({"Status":"failed","Problem":error.to_string()}))?;
            return Err(error);
        }
        Ok(sid)
    }
    pub(super) async fn prompt(&self, key: &str, text: &str, by: &str) -> Result<()> {
        ensure!(!text.trim().is_empty(), "empty prompt");
        let session = self.0.agents.get(key)?;
        self.run(session, text.trim(), by)
    }
    fn run(&self, session: Arc<Session>, text: &str, by: &str) -> Result<()> {
        let mut slot = session
            .peer
            .clone()
            .try_lock_owned()
            .context("session is busy")?;
        let state = session.current.lock().clone();
        ensure!(state["Status"] != "closed", "session is closed");
        let agent = self.0.agents.lookup(s(&state, "AgentID"))?;
        let rt = self.clone();
        let text = text.to_owned();
        let by = by.to_owned();
        let cancel = self.0.stop.child_token();
        session.update(
            self,
            json!({"Status":"starting","Problem":"","Summary":"","StopReason":"","Pending":null}),
        )?;
        *session.cancel.lock() = Some(cancel.clone());
        self.0.jobs.spawn(async move{
            let result=session.turn(&rt,&agent,&state,&mut slot,&text,&by,&cancel).await;
            session.pending.lock().take();
            let cancelled=cancel.is_cancelled();
            let patch=if cancelled {
                if let Some(p)=slot.take(){p.close().await;}
                json!({"Status":"idle","StopReason":"cancelled","Pending":null,"Activity":""})
            }else{
                match result {
                    Ok((stop,summary))=>json!({"Status":"idle","StopReason":stop,"Summary":summary,"Pending":null,"Activity":""}),
                    Err(error)=>{
                        if let Some(p)=slot.take(){p.close().await;}
                        json!({"Status":"failed","Problem":redact(&error.to_string()),"Pending":null,"Activity":""})
                    }
                }
            };
            let _=session.finish(&rt,patch);
            session.cancel.lock().take();
            drop(slot);
            rt.changed();
        });
        Ok(())
    }
    pub(super) async fn control_session(&self, method: &str, args: &Value) -> Result<()> {
        let session = self.0.agents.get(required(args, "id")?)?;
        match method {
            "markRead" => session.update(self, json!({"Unread":0})),
            "answer" => {
                let req = required(args, "request_id")?;
                let opt = required(args, "option_id")?;
                let mut guard = session.pending.lock();
                let question = guard.as_ref().context("no pending request")?;
                ensure!(
                    question.request == req && question.options.iter().any(|o| o == opt),
                    "invalid or expired option"
                );
                let reply = guard.take().context("no pending request")?;
                reply
                    .reply
                    .send(opt.to_owned())
                    .map_err(|_| anyhow::anyhow!("request expired"))
            }
            "cancel" | "close" => {
                if let Some(cancel) = session.cancel.lock().as_ref() {
                    cancel.cancel();
                }
                if method == "close" {
                    let mut slot =
                        timeout(CANCEL + Duration::from_secs(1), session.peer.lock()).await?;
                    if let Some(p) = slot.take() {
                        p.close().await;
                    }
                    session.update(self, json!({"Status":"closed","Pending":null}))?;
                }
                Ok(())
            }
            _ => bail!("unknown session action"),
        }
    }
}
impl Session {
    #[allow(clippy::too_many_arguments)]
    async fn turn(
        &self,
        rt: &Runtime,
        agent: &Value,
        state: &Value,
        slot: &mut Option<Peer>,
        text: &str,
        by: &str,
        cancel: &CancellationToken,
    ) -> Result<(String, String)> {
        let cwd = Path::new(required(state, "Cwd")?);
        let mut remote = s(state, "RemoteID").to_owned();
        if slot.is_none() {
            let mut peer = tokio::select! {
                _=cancel.cancelled()=>bail!("session cancelled"),
                boot=timeout(CONTROL,Peer::boot(agent,cwd,s(state,"ID")))=>boot.context("ACP initialization timed out")??,
            };
            let mut servers = Vec::new();
            if peer.init["agentCapabilities"]["mcpCapabilities"]["http"] == true {
                servers = rt.plugins().mcp_servers();
                if state["Role"] == "project"
                    && let Some(server) = rt.0.surface_mcp.read().get(s(agent, "ID"))
                {
                    servers.push(server.clone());
                }
            }
            let limit = if agent["ID"] == "codex" {
                PROBE
            } else {
                CONTROL
            };
            let opened = tokio::select! {
                _=cancel.cancelled()=>bail!("session cancelled"),
                result=timeout(limit,peer.open(cwd,&remote,json!(servers)))=>result.context("ACP session timed out")??,
            };
            remote = required(&opened, "sessionId")?.into();
            self.update(rt, json!({"RemoteID":remote}))?;
            if state["Role"] == "project" {
                rt.store().save_gateway_session(&self.current.lock())?;
            }
            *slot = Some(peer);
        }
        if text.is_empty() {
            return Ok((String::new(), String::new()));
        }
        let peer = slot.as_mut().context("missing ACP peer")?;
        self.update(rt, json!({"Status":"working"}))?;
        self.log(rt, json!({"Kind":"user","Text":text,"By":by}))?;
        let extra = rt.plugins().prompt("agent.worker");
        let instruction = if extra.is_empty() {
            text.to_owned()
        } else {
            format!("{text}\n\n{extra}")
        };
        let seq = peer
            .request(
                "session/prompt",
                json!({"sessionId":remote,"prompt":[{"type":"text","text":instruction}]}),
            )
            .await?;
        let mut summary = String::new();
        loop {
            let msg = tokio::select! {
                biased;
                _=cancel.cancelled()=>{
                    let _=timeout(CANCEL,async{
                        peer.send(json!({"method":"session/cancel","params":{"sessionId":remote}})).await?;
                        loop{
                            let m=peer.receive().await?;
                            if m.get("method").is_none() && m["id"]==seq{break;}
                            peer.reject(&m).await?;
                        }
                        Ok::<_,anyhow::Error>(())
                    }).await;
                    bail!("session cancelled")
                },
                msg=peer.receive()=>msg?,
            };
            if msg.get("method").is_none() {
                if msg["id"] != seq {
                    continue;
                }
                ensure!(msg.get("error").is_none(), "ACP prompt failed");
                let stop = required(&msg["result"], "stopReason")?;
                ensure!(
                    matches!(
                        stop,
                        "end_turn" | "cancelled" | "max_tokens" | "max_turn_requests" | "refusal"
                    ),
                    "unknown ACP stop reason"
                );
                return Ok((stop.into(), summary));
            }
            let p = &msg["params"];
            if p["sessionId"] != remote {
                peer.reject(&msg).await?;
                continue;
            }
            match s(&msg, "method") {
                "session/update" => self.event(rt, &p["update"], &mut summary)?,
                "session/request_permission" if !msg["id"].is_null() => {
                    let selected = self.permission(rt, p, cancel).await?;
                    let outcome = match selected {
                        Some(option) => json!({"outcome":"selected","optionId":option}),
                        None => json!({"outcome":"cancelled"}),
                    };
                    peer.send(json!({"id":msg["id"],"result":{"outcome":outcome}}))
                        .await?;
                }
                _ => peer.reject(&msg).await?,
            }
        }
    }
}
