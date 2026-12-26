//! Port of the mixed-language tokeniser in core/contextindex/tokens.go.
//! The speaker is attribution, never evidence for a conversation match.
use super::*;
use regex::Regex;
use std::collections::HashSet;

fn tokens(s: &str, cjk_only: bool) -> Vec<String> {
    static CJK: LazyLock<Regex> =
        LazyLock::new(|| Regex::new(r"[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}]").unwrap());
    let mut words = Vec::new();
    let mut set = HashSet::new();
    let mut word = String::new();
    let mut previous = None;
    let mut pair = false;
    let mut add = |s: String| {
        if set.insert(s.clone()) {
            words.push(s)
        }
    };
    for ch in s.chars().chain([' ']) {
        if CJK.is_match(ch.encode_utf8(&mut [0; 4])) {
            if !word.is_empty() {
                add(std::mem::take(&mut word));
            }
            if let Some(prev) = previous {
                add(format!("{prev}{ch}"));
                pair = true;
            }
            previous = Some(ch);
        } else {
            if let Some(prev) = previous.take()
                && !pair
            {
                add(format!("{prev}"))
            }
            pair = false;
            if !cjk_only && ch.is_alphanumeric() {
                word.extend(ch.to_lowercase())
            } else if !word.is_empty() {
                add(std::mem::take(&mut word))
            }
        }
    }
    words
}
fn excerpt(s: &str, keys: &[String]) -> String {
    let text = s.trim();
    let n = text.chars().count();
    if n <= 160 {
        return text.into();
    }
    let lower = text.to_lowercase();
    let first = keys.iter().filter_map(|k| lower.find(k)).min().unwrap_or(0);
    let offset = lower[..first]
        .chars()
        .count()
        .saturating_sub(80)
        .min(n - 160);
    let mut result: String = text.chars().skip(offset).take(160).collect();
    if offset > 0 {
        result.insert(0, '…')
    }
    if offset + 160 < n {
        result.push('…')
    }
    result
}

pub(crate) fn upsert(db: &Connection, v: &Value) -> Result<()> {
    let (id, kind, title, body) = (
        string(v, "id"),
        string(v, "kind"),
        string(v, "title"),
        string(v, "body"),
    );
    ensure!(!id.trim().is_empty(), "missing context record id");
    let evidence = &v["evidence"];
    let files = evidence["file_paths"]
        .as_array()
        .filter(|a| !a.is_empty())
        .or_else(|| v["files"].as_array())
        .cloned()
        .unwrap_or_default();
    let updated = match v["updated_at"].as_str() {
        Some(s) if !s.is_empty() => stamp(s)?,
        _ => now(),
    };
    db.execute(
        "DELETE FROM context_fts WHERE rowid=(SELECT rowid FROM context_records WHERE id=?)",
        [&id],
    )?;
    let row:i64=db.query_row("INSERT INTO context_records(id,kind,title,body,files_json,goal_id,session_id,post_id,entry_start,entry_end,noise,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET kind=excluded.kind,title=excluded.title,body=excluded.body,files_json=excluded.files_json,goal_id=excluded.goal_id,session_id=excluded.session_id,post_id=excluded.post_id,entry_start=excluded.entry_start,entry_end=excluded.entry_end,noise=excluded.noise,updated_at=excluded.updated_at RETURNING rowid",params![id,kind,title,body,serde_json::to_string(&files)?,string(evidence,"goal_id"),string(evidence,"session_id"),string(evidence,"post_id"),evidence["entry_start"].as_i64().unwrap_or(0),evidence["entry_end"].as_i64().unwrap_or(0),v["noise"].as_bool().unwrap_or(false),updated],|r|r.get(0))?;
    let (index_title, refs) = if kind == "turn" {
        (String::new(), String::new())
    } else {
        (
            title,
            files
                .iter()
                .filter_map(Value::as_str)
                .collect::<Vec<_>>()
                .join(" "),
        )
    };
    let cjk = tokens(&format!("{index_title}\n{body}\n{refs}"), true).join(" ");
    db.execute(
        "INSERT INTO context_fts(rowid,title,body,files,cjk) VALUES(?,?,?,?,?)",
        params![row, index_title, body, refs, cjk],
    )?;
    Ok(())
}

impl Store {
    pub fn upsert_context(&self, v: &Value) -> Result<()> {
        self.write(|db| upsert(db, v))
    }
    pub fn search_context(&self, q: &Value) -> Result<Vec<Value>> {
        let keys = tokens(&string(q, "text"), false);
        if keys.is_empty() {
            return Ok(vec![]);
        }
        let pattern = keys
            .iter()
            .map(|k| format!("\"{k}\""))
            .collect::<Vec<_>>()
            .join(" AND ");
        let kinds = q["kinds"].as_array().cloned().unwrap_or_default();
        let (speaker, order) = (string(q, "speaker"), string(q, "order"));
        for k in &kinds {
            ensure!(
                matches!(
                    k.as_str(),
                    Some("turn" | "entry" | "goal" | "post" | "tool" | "diff" | "comment")
                ),
                "invalid record kind"
            );
        }
        if !speaker.is_empty() || !order.is_empty() {
            ensure!(
                kinds == [json!("turn")]
                    && matches!(speaker.as_str(), "" | "user" | "orb")
                    && matches!(order.as_str(), "" | "earliest" | "latest"),
                "invalid conversation filter"
            )
        }
        let sort = match order.as_str() {
            "earliest" => "rtrim(r.updated_at,'Z') ASC,r.rowid ASC",
            "latest" => "rtrim(r.updated_at,'Z') DESC,r.rowid DESC",
            _ => "r.noise,bm25(context_fts),r.updated_at DESC",
        };
        let limit = q["limit"].as_i64().filter(|v| *v > 0).unwrap_or(8).min(50);
        let query=format!("SELECT r.id,r.kind,r.title,r.body,r.files_json,r.goal_id,r.session_id,r.post_id,r.entry_start,r.entry_end,r.noise,r.updated_at,bm25(context_fts)
        FROM context_fts JOIN context_records r ON r.rowid=context_fts.rowid
        WHERE context_fts MATCH ?1 AND (r.kind!='turn' OR r.rowid IN (SELECT rowid FROM context_fts WHERE context_fts MATCH ?2))
        AND (?3='' OR r.goal_id=?3) AND (?4='' OR r.session_id=?4) AND (?5='' OR r.title=?5)
        AND (?6='[]' OR r.kind IN (SELECT value FROM json_each(?6))) ORDER BY {sort} LIMIT ?7");
        self.with(|db|{
            let mut stmt=db.prepare(&query)?;
            let mut rows=stmt.query(params![pattern,format!("{{body cjk}} : ({pattern})"),string(q,"goal_id"),string(q,"session_id"),speaker,serde_json::to_string(&kinds)?,limit])?;
            let mut result=vec![];
            while let Some(row)=rows.next()?{
                let s=|i:usize|row.get::<_,String>(i);
                let files:Vec<String>=serde_json::from_str(&s(4)?)?;
                let text=if s(1)?=="turn"{s(3)?}else{format!("{}\n{}\n{}",s(2)?,s(3)?,files.join(" "))};
                result.push(json!({"snippet":excerpt(&text,&keys),"score":-row.get::<_,f64>(12)?,"record":{
                    "id":s(0)?,"kind":s(1)?,"title":s(2)?,"body":s(3)?,"files":files,"updated_at":s(11)?,"noise":row.get::<_,bool>(10)?,
                    "evidence":{"goal_id":s(5)?,"session_id":s(6)?,"post_id":s(7)?,"entry_start":row.get::<_,i64>(8)?,"entry_end":row.get::<_,i64>(9)?,"file_paths":files}
                }}));
            }
            Ok(result)
        })
    }
    pub fn read_evidence(&self, v: &Value) -> Result<String> {
        let (sid, post, goal) = (
            string(v, "session_id"),
            string(v, "post_id"),
            string(v, "goal_id"),
        );
        let (start, end) = (
            v["entry_start"].as_i64().unwrap_or(0),
            v["entry_end"].as_i64().unwrap_or(0),
        );
        ensure!(start <= end, "invalid range");
        self.with(|db|{
            let span=!sid.is_empty() && (start!=0||end!=0);
            let mut out=vec![];
            if span{
                let mut st=db.prepare("SELECT seq,kind,text FROM entries WHERE session_id=?1 AND seq BETWEEN ?2 AND ?3 UNION ALL SELECT seq,kind,text FROM branch_entries WHERE session_id=?1 AND seq BETWEEN ?2 AND ?3 ORDER BY seq")?;
                let mut rows=st.query(params![sid,start,end])?;
                while let Some(r)=rows.next()?{out.push(format!("[{}] {}: {}",r.get::<_,i64>(0)?,r.get::<_,String>(1)?,r.get::<_,String>(2)?));}
                if !out.is_empty(){return Ok(out.join("\n"))}
            }
            let (field,id)=if span{("session_id",sid)}else if !post.is_empty(){("post_id",post)}else if !goal.is_empty(){("goal_id",goal)}else{("session_id",sid)};
            if id.is_empty(){return Ok(String::new())}
            let mut stmt=db.prepare(&format!("SELECT id,kind,title,body FROM context_records WHERE {field}=? AND (NOT ? OR (entry_end>=? AND entry_start<=? AND (entry_start>0 OR entry_end>0))) ORDER BY updated_at,id"))?;
            let mut rows=stmt.query(params![id,span,start,end])?;
            while let Some(r)=rows.next()?{
                let s=|i:usize|r.get::<_,String>(i);
                out.push(if s(1)?=="turn"{format!("[turn {}] {}: {}",s(0)?,s(2)?,s(3)?)}else{format!("[{}] {}",s(1)?,if s(2)?.is_empty(){s(3)?}else{format!("{}\n{}",s(2)?,s(3)?)})});
            }
            Ok(out.join("\n"))
        })
    }
}
