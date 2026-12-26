//! Mirror only live gateway permissions. The option ID goes back to the
//! runtime unchanged, where the active oneshot is the final authority.
use super::*;
use crate::store::redact;

pub(super) fn active_session(
    db: &Connection,
    goal: &Value,
    comment: &Value,
    ask: &str,
    option: &str,
) -> Result<String> {
    let reference = items(&comment["evidenceRefs"]).first().ok_or(Conflict)?;
    let sid = s(reference, "sessionId");
    ensure!(
        goal["kind"] == "goal" && reference["goalId"] == goal["id"] && !sid.is_empty(),
        Conflict
    );
    let payload:Option<String>=db.query_row("SELECT payload_json FROM gateway_sessions WHERE id=? AND owner='local' AND role='project'",[sid],|r|r.get(0)).optional()?;
    let session: Value = serde_json::from_str(&payload.ok_or(Conflict)?)?;
    ensure!(
        session["ID"] == sid
            && session["GoalID"] == goal["id"]
            && session["AgentID"] == comment["agentId"]
            && session["Status"] == "waiting",
        Conflict
    );
    let pending = &session["Pending"];
    ensure!(
        pending["ID"] == ask && items(&pending["Options"]).iter().any(|o| o["ID"] == option),
        Conflict
    );
    ensure!(
        items(&goal["tasks"]["tasks"])
            .iter()
            .any(|task| task["id"] == session["BranchID"]
                && task["sessionId"] == sid
                && task["agentId"] == session["AgentID"]
                && matches!(
                    s(task, "status"),
                    "running" | "needs-you" | "waiting-external" | "queued"
                )),
        Conflict
    );
    Ok(sid.to_owned())
}
impl Store {
    pub(crate) fn sync_decision(&self, session: &Value, old: &Value) -> Result<()> {
        let id = s(session, "GoalID");
        let sid = s(session, "ID");
        let branch = s(session, "BranchID");
        if id.is_empty() || sid.is_empty() || branch.is_empty() {
            return Ok(());
        }
        self.surface(|v|{
            let dir=Dir::target(self,"goal",id,false)?;
            let file=goals::load(&dir)?;
            ensure!(!marked(&file,"deletedAt")&&file["archived"]!=true,Missing);
            let task=items(&file["tasks"]).iter().find(|t|t["id"]==branch&&t["agentId"]==session["AgentID"]).ok_or(Missing)?;
            ensure!(s(task,"sessionId").is_empty()||task["sessionId"]==sid,Conflict);
            let pending=&session["Pending"];
            let mut state=comments(&dir)?;
            if !s(old,"ID").is_empty()&&old["ID"]!=pending["ID"]{
                let mut changed=false;
                for t in array(&mut state,"threads")?{
                    for comment in array(t,"comments")?{
                        if comment["ask"]["id"]==old["ID"]&&s(&comment["ask"],"answered").is_empty()&&comment["evidenceRefs"][0]["sessionId"]==sid{
                            comment["ask"]["expired"]=json!(true);changed=true;
                        }
                    }
                }
                if changed{dir.write_state("comments.json",&state)?;v.notify("goal",id,"comment",0);}
            }
            let key=s(pending,"ID");
            if key.is_empty()||session["Status"]!="waiting"{return Ok(())}
            if items(&state["threads"]).iter().flat_map(|th|items(&th["comments"])).any(|c|c["ask"]["id"]==key){return Ok(())}
            let mut options=vec![];
            for o in items(&pending["Options"]){
                let class=match s(o,"Kind"){"allow_once"=>"allow-once","allow_always"=>"allow-always","reject_once"|"reject_always"=>"reject",_=>bail!(Invalid)};
                ensure!(!s(o,"ID").is_empty(),Invalid);
                options.push(json!({"value":o["ID"],"label":redact(s(o,"Name")),"kind":class}));
            }
            ensure!(!options.is_empty(),Invalid);
            let title=s(pending,"Title").trim();
            let input=interactions::Input{text:if title.is_empty(){"A branch needs your permission.".into()}else{redact(title)},card_id:branch.into(),..Default::default()};
            let comment=json!({"id":format!("d-{key}"),"agentId":session["AgentID"],"role":"executor",
                "evidenceRefs":[{"goalId":id,"sessionId":sid,"entryStart":0,"entryEnd":0}],
                "ask":{"id":key,"detail":redact(s(pending,"Detail")),"options":options}});
            v.comment("goal",id,input,comment)?;
            Ok(())
        })
    }
    // A choice made in the Session window must settle the same surface ask.
    pub(crate) fn log_decision(&self, sid: &str, entry: &Value) -> Result<()> {
        let answer = s(entry, "Answer");
        let permission = &entry["Permission"];
        let key = s(permission, "ID");
        if answer.is_empty() || key.is_empty() {
            return Ok(());
        }
        let Some(choice) = items(&permission["Options"])
            .iter()
            .find(|o| o["Name"] == answer)
        else {
            return Ok(());
        };
        self.surface(|v|{
            let id:Option<String>=v.db.query_row("SELECT json_extract(payload_json,'$.GoalID') FROM gateway_sessions WHERE id=? AND owner='local' AND role='project'",[sid],|r|r.get(0)).optional()?.flatten();
            let Some(id)=id else{return Ok(())};
            let dir=Dir::target(self,"goal",&id,false)?;
            goals::load(&dir)?;
            let mut state=comments(&dir)?;
            let mut changed=false;
            for t in array(&mut state,"threads")?{
                for c in array(t,"comments")?{
                    if c["ask"]["id"]==key&&c["evidenceRefs"][0]["sessionId"]==sid&&s(&c["ask"],"answered").is_empty()&&items(&c["ask"]["options"]).iter().any(|v|v["value"]==choice["ID"]){
                        remove(&mut c["ask"],"expired");
                        c["ask"]["answered"]=choice["ID"].clone();changed=true;
                    }
                }
            }
            if changed{dir.write_state("comments.json",&state)?;v.notify("goal",&id,"comment",0);}
            Ok(())
        })
    }
}
