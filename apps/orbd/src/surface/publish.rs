//! Local, evidence-gated edition publishing. Port of publishEdition,
//! correctEdition and preparePreview from infrastructure/surface. Callers
//! supply source text and reviewed artwork. This module never fetches URLs.
use super::*;
use base64::{Engine, engine::general_purpose::STANDARD as B64};
use chrono::{DateTime, Utc};
use image::{DynamicImage, ImageFormat, ImageReader, Limits, codecs::jpeg::JpegEncoder};
use sha2::{Digest, Sha256};

fn key(text: &str) -> String {
    let canonical = text
        .split_whitespace()
        .collect::<Vec<_>>()
        .join(" ")
        .to_lowercase();
    hex(&Sha256::digest(canonical.as_bytes())[..16])
}
fn stamp(raw: &str) -> Result<DateTime<Utc>> {
    Ok(DateTime::parse_from_rfc3339(raw)
        .map_err(|_| Invalid)?
        .with_timezone(&Utc))
}
fn required<'a>(v: &'a Value, k: &str) -> Result<&'a str> {
    let raw = s(v, k);
    ensure!(
        !raw.trim().is_empty() && raw.len() <= 12000 && !raw.contains('\0'),
        Invalid
    );
    Ok(raw)
}
fn rendition(image: &DynamicImage, width: u32) -> Result<(Vec<u8>, u32, u32)> {
    let w = width.min(image.width());
    let h = (image.height() * w / image.width()).max(1);
    let resized = image
        .resize_exact(w, h, image::imageops::FilterType::Nearest)
        .to_rgb8();
    let mut out = vec![];
    JpegEncoder::new_with_quality(&mut out, 88)
        .encode_image(&resized)
        .map_err(|_| Invalid)?;
    Ok((out, w, h))
}
pub(super) fn prepare(draft: &Value, art: &Value) -> Result<(Value, Vec<u8>)> {
    let alt = if s(art, "alt").is_empty() {
        s(draft, "alt")
    } else {
        s(art, "alt")
    }
    .trim();
    ensure!(
        alt.chars().count() >= 6 && alt.len() <= 900 && draft["title"] != alt,
        Invalid
    );
    let original = s(art, "original");
    let relation = if s(art, "relation").is_empty() {
        s(draft, "relation")
    } else {
        s(art, "relation")
    };
    let mut p =
        json!({"fit":"contain","alt":alt,"credit":"Orb","kind":"illustration","rights":"Orb"});
    let bytes = if !original.is_empty() {
        ensure!(
            original.len() <= 24 << 20 && art["reviewed"] == true,
            Invalid
        );
        let kind = required(art, "kind")?;
        ensure!(
            matches!(kind, "photo" | "chart" | "screenshot" | "poster"),
            Invalid
        );
        if kind == "photo" {
            p["fit"] = json!("cover")
        }
        p["kind"] = json!(kind);
        p["credit"] = json!(required(art, "credit")?);
        p["rights"] = json!(required(art, "rights")?);
        B64.decode(original).map_err(|_| Invalid)?
    } else {
        // Reuse only the relevant original artwork already bundled in Orb.
        let motif: &[u8] = match relation {
            "cache" => include_bytes!("../../../../packages/core/editorial/art/cache.png"),
            "voice" => include_bytes!("../../../../packages/core/editorial/art/voice.png"),
            "git" => include_bytes!("../../../../packages/core/editorial/art/git.png"),
            _ => bail!(Invalid),
        };
        p["relation"] = json!(relation);
        motif.to_vec()
    };
    ensure!(bytes.len() <= 16 << 20, Invalid);
    let format = image::guess_format(&bytes).map_err(|_| Invalid)?;
    ensure!(
        matches!(format, ImageFormat::Jpeg | ImageFormat::Png),
        Invalid
    );
    let input = || ImageReader::with_format(std::io::Cursor::new(&bytes), format);
    let (w, h) = input().into_dimensions().map_err(|_| Invalid)?;
    ensure!(
        (320..=8192).contains(&w) && (180..=8192).contains(&h) && w * h <= 16_000_000,
        Invalid
    );
    let mut stream = input();
    let mut limits = Limits::default();
    limits.max_alloc = Some(96 << 20);
    stream.limits(limits);
    let image = stream.decode().map_err(|_| Invalid)?;
    let (large, w, h) = rendition(&image, 1440)?;
    let (small, _, _) = rendition(&image, 384)?;
    ensure!(large.len() <= 16 << 20 && small.len() <= 180_000, Invalid);
    let digest = hex(&Sha256::digest(&large));
    p["asset"] = json!(format!("assets/{digest}.jpg"));
    p["digest"] = json!(digest);
    p["width"] = json!(w);
    p["height"] = json!(h);
    p["smallDigest"] = json!(hex(&Sha256::digest(&small)));
    p["small"] = json!(format!("data:image/jpeg;base64,{}", B64.encode(&small)));
    Ok((p, large))
}
fn guard(p: &Value, e: &Value, topic: &str) -> Result<()> {
    ensure!(
        p["paused"] != true && reader::visible(p, &json!({"topic":topic,"source":e["source"]})),
        Missing
    );
    if let Some(revision) = e.get("profileRevision") {
        ensure!(*revision == p["revision"], Conflict);
    }
    if let Some(expiry) = e.get("validUntil") {
        ensure!(
            stamp(expiry.as_str().ok_or(Invalid)?)? > Utc::now(),
            Conflict
        );
    }
    Ok(())
}
impl Store {
    /// Publish a verified article or append a correction to the existing
    /// discussion. No HTTP or MCP tool can submit its own evidence or grants.
    pub fn publish_story(&self, evidence: &Value, draft: &Value, artwork: &Value) -> Result<Value> {
        let source = required(evidence, "source")?;
        let text = s(evidence, "text");
        let quote = required(draft, "quote")?;
        let analysis = required(draft, "analysis")?;
        ensure!(
            (8..=500).contains(&quote.chars().count()) && text.contains(quote),
            Invalid
        );
        let correction = s(draft, "correctionOf");
        if !correction.is_empty() {
            return self.surface(|v| {
                let p = reader::profile(v.db)?;
                let st = reader::story(v.db, &p, correction)?;
                guard(&p, evidence, s(&st, "topic"))?;
                ensure!(st["source"] == source, Invalid);
                if st["quote"] == quote {
                    return Ok(st);
                }
                let cid = format!("correction-{}", key(quote));
                let d = v.detail("post", correction, false)?;
                if items(&d["comments"]["threads"])
                    .iter()
                    .flat_map(|t| items(&t["comments"]))
                    .any(|c| c["id"] == cid)
                {
                    return Ok(st);
                }
                let input = interactions::Input {
                    text: format!("“{quote}”\n\n{analysis}"),
                    ..Default::default()
                };
                v.comment(
                    "post",
                    correction,
                    input,
                    json!({"id":cid,"role":"executor","agentId":"orb"}),
                )?;
                reader::story(v.db, &p, correction)
            });
        }
        let subject = key(required(draft, "subject")?);
        let id = format!("story-{subject}");
        let title = required(draft, "title")?;
        let summary = required(draft, "summary")?;
        let why = required(draft, "why")?;
        let topic = required(draft, "topic")?;
        let limit = required(draft, "limit")?;
        let author = required(evidence, "author")?;
        let source_at = stamp(s(evidence, "at"))?;
        ensure!(
            source_at.timestamp() > -62135596800
                && source_at <= Utc::now() + chrono::Duration::minutes(1),
            Invalid
        );
        ensure!(
            title.len() <= 512
                && summary.len() <= 1500
                && title.trim() != summary.trim()
                && analysis != quote,
            Invalid
        );
        let p = self.with(reader::profile)?;
        guard(&p, evidence, topic)?;
        let (mut preview, large) = prepare(draft, artwork)?;
        let small = preview["small"].take();
        remove(&mut preview, "small");
        let fingerprint = key(text);
        let mut st = json!({"id":id,"subject":subject,"title":title,"summary":summary,"topic":topic,"quote":quote,"why":why,
            "author":author,"source":source,"at":now(),"sourceAt":source_at,"preview":preview,"comments":0,"participated":false,"feedback":{"revision":0,"vote":0,"saved":false}});
        if draft["timely"] == true {
            st["timely"] = json!(true);
        }
        let blocks = [
            ("headline", title),
            ("why", why),
            ("p", summary),
            ("p", quote),
            ("p", analysis),
            ("p", limit),
            ("p", source),
        ]
        .iter()
        .enumerate()
        .map(|(i, (tag, text))| json!({"tag":tag,"id":format!("b-{}",i+1),"text":text}))
        .collect::<Vec<_>>();
        let doc = json!({"kind":"post","attrs":{"id":id,"topic":id,"kind":"brief","rank":"quiet"},"blocks":blocks});
        let raw = xml::encode(&doc)?;
        let parsed = xml::parse(raw.as_bytes(), "post", &id)?;
        self.surface(|v|{
            let current=reader::profile(v.db)?;
            guard(&current,evidence,topic)?;
            ensure!(current["revision"]==p["revision"],Conflict);
            let duplicate:bool=v.db.query_row("SELECT EXISTS(SELECT 1 FROM stories WHERE id=? OR subject=? OR (source=? AND fingerprint=?))",params![id,subject,source,fingerprint],|row|row.get(0))?;
            ensure!(!duplicate,Conflict);
            let dir=Dir::target(self,"post",&id,true)?;
            match dir.document("post",&id){
                Ok((old,_))=>ensure!(old==parsed,Conflict),
                Err(e) if is_missing(&e)=>(),
                Err(e)=>return Err(e)
            }
            let file=s(&preview,"asset").strip_prefix("assets/").ok_or(Invalid)?;
            dir.child("assets",true)?.write(file,&large)?;
            dir.child(".state",true)?;
            dir.write("post.xml",raw.as_bytes())?;
            v.db.execute("INSERT INTO stories(id,subject,source,fingerprint,story,preview,feedback) VALUES(?,?,?,?,?,?,?)",params![id,subject,source,fingerprint,serde_json::to_vec(&st)?,small.as_str().ok_or(Invalid)?,serde_json::to_vec(&st["feedback"])?])?;
            v.db.execute("INSERT INTO surface_outbox(kind,target,revision) VALUES('story',?,1)",[&id])?;
            reader::story(v.db,&current,&id)
        })
    }
}
