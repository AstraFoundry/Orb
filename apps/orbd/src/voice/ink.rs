//! Display revision protocol shared by native and cascade sessions.
//! Port of infrastructure/realtime/cascade/{ink_stream,repair,display} and
//! packages/core/ink.Scene. Each gesture is validated before preview. We
//! partition the final validated geometry into ordered packets instead of
//! authorizing a prefix of an incomplete tool proposal. Only the host's
//! synchronous ready receipt can publish a new version of a layer.
use super::{
    Turn, Voice,
    desktop::{self, COLORS},
    llm::{fallback, value},
};
use anyhow::{Result, anyhow, bail, ensure};
use serde_json::{Value, json};
use uuid::Uuid;

#[derive(Default)]
pub(super) struct Canvas {
    layers: Vec<Value>,
    generation: u64,
    uncertain: bool,
}
struct Plan {
    generation: u64,
    mark: Value,
    projection: String,
    slot: Option<usize>,
    prior: Option<String>,
    base: Option<String>,
    translate: bool,
}
impl Canvas {
    pub fn invalidate(&mut self) {
        self.layers.clear();
        self.generation = self.generation.wrapping_add(1);
        self.uncertain = false;
    }
    // Only paint attributes and extents are exposed. Never include the
    // actual host keys, scene digests, text contents or captured pixels.
    pub fn describe(&self) -> Value {
        let mut layers = vec![];
        for (i, v) in self.layers.iter().enumerate() {
            let mut parts = vec![];
            let mut bounds = [1000, 1000, 0, 0];
            for (n, stroke) in value(v, "path").split('|').enumerate() {
                let mut bbox = [1000, 1000, 0, 0];
                let mut color = fallback(value(v, "color"), "blue");
                for pair in stroke.split_whitespace() {
                    let pair = if let Some((style, coords)) = pair.split_once(':') {
                        color = style.trim_end_matches('!');
                        coords
                    } else {
                        pair
                    };
                    if let Ok((x, y)) = xy(pair) {
                        for b in [&mut bounds, &mut bbox] {
                            b[0] = b[0].min(x);
                            b[1] = b[1].min(y);
                            b[2] = b[2].max(x);
                            b[3] = b[3].max(y);
                        }
                    }
                }
                if n < 16 {
                    parts.push(json!({"member":n+1,"color":color,"bounds":bbox}))
                }
            }
            layers.push(
                json!({"layer":i+1,"tool":v["tool"],"square":v["square"]==true,"bounds":bounds,
                "members":parts,"total_members":value(v,"path").split('|').count()}),
            );
        }
        json!({"layers":layers,"outcome_unknown":self.uncertain})
    }
    fn plan(&self, args: &Value) -> Result<Plan> {
        ensure!(
            !self.uncertain && args["op"] == "ink",
            "No confirmed canvas"
        );
        let edit = fallback(value(args, "edit"), "new");
        let mut target = None;
        let mut base = None;
        let mut prior = None;
        let mut translate = false;
        let mut mark = if edit == "new" {
            desktop::fields(args, &["edit", "ink"])?;
            args["ink"].clone()
        } else {
            let i = args["layer"]
                .as_u64()
                .filter(|n| (1..=32).contains(n))
                .ok_or_else(|| anyhow!("Select a confirmed drawing layer"))?
                as usize
                - 1;
            let parent = self
                .layers
                .get(i)
                .ok_or_else(|| anyhow!("No confirmed layer"))?;
            let key = value(parent, "id").to_string();
            if edit == "add_detail" {
                desktop::fields(args, &["edit", "layer", "ink"])?;
                base = Some(key);
                ensure!(
                    parent["tool"] != "text"
                        && (parent["square"] == true) == (args["ink"]["square"] == true),
                    "Mismatched canvas projection"
                );
                args["ink"].clone()
            } else {
                target = Some(i);
                prior = Some(key);
                match edit {
                    "replace_layer" => {
                        desktop::fields(args, &["edit", "layer", "ink"])?;
                        args["ink"].clone()
                    }
                    "translate" | "recolor" => {
                        translate = edit == "translate";
                        transform(parent, args, translate)?
                    }
                    _ => bail!("Unknown layer edit"),
                }
            }
        };
        ensure!(target.is_some() || self.layers.len() < 32, "Canvas is full");
        ensure!(mark.is_object(), "Expected geometry");
        // Local IDs are private revision capabilities on DisplayBoard. A
        // provider may reuse a temporary stroke ID or omit it altogether.
        mark["id"] = json!(Uuid::new_v4().simple().to_string());
        if mark.get("phase").is_none() {
            mark["phase"] = json!("ready");
        }
        if mark.get("seq").is_none() {
            mark["seq"] = json!(0);
        }
        let projection = desktop::ink_projection(&mark)?;
        if let Some(i) = target {
            ensure!(
                projection != desktop::ink_projection(&self.layers[i])?,
                "No geometry change"
            );
        }
        let total = self
            .layers
            .iter()
            .enumerate()
            .filter(|(i, _)| Some(*i) != target)
            .map(|(_, m)| point_count(m))
            .sum::<usize>()
            + point_count(&mark);
        ensure!(total <= 8192, "Canvas point budget exceeded");
        Ok(Plan {
            generation: self.generation,
            mark,
            projection,
            slot: target,
            prior,
            base,
            translate,
        })
    }
    fn commit(&mut self, plan: Plan, receipt: &Value) -> Result<usize> {
        ensure!(
            self.generation == plan.generation && !self.uncertain,
            "Retired canvas"
        );
        if receipt["status"] != "ink_ready"
            || receipt["projection"] != plan.projection
            || (receipt["translated"] == true) != plan.translate
            || receipt["retired"] == true
            || receipt.get("error").is_some()
        {
            self.invalidate();
            self.uncertain = true;
            bail!("Ink projection not confirmed")
        }
        let slot = plan.slot.unwrap_or(self.layers.len());
        if let Some(index) = plan.slot {
            ensure!(
                self.layers
                    .get(index)
                    .is_some_and(|v| v["id"] == plan.prior.as_deref().unwrap_or("")),
                "Layer no longer available"
            );
            self.layers[index] = plan.mark;
        } else {
            self.layers.push(plan.mark)
        }
        self.generation = self.generation.wrapping_add(1);
        Ok(slot + 1)
    }
}
fn point_count(v: &Value) -> usize {
    value(v, "path").bytes().filter(|&b| b == b',').count()
}
fn xy(pair: &str) -> Result<(i32, i32)> {
    let (x, y) = pair
        .split_once(',')
        .ok_or_else(|| anyhow!("Invalid point"))?;
    let x = x.parse::<i32>()?;
    let y = y.parse::<i32>()?;
    ensure!(
        (0..=1000).contains(&x) && (0..=1000).contains(&y),
        "Point outside canvas"
    );
    Ok((x, y))
}
fn transform(parent: &Value, args: &Value, translate: bool) -> Result<Value> {
    let (dx, dy, color) = if translate {
        desktop::fields(args, &["edit", "layer", "member", "dx", "dy"])?;
        let delta = |field: &str| -> Result<i32> {
            let v = args[field]
                .as_i64()
                .ok_or_else(|| anyhow!("Missing translation"))?;
            ensure!((-1000..=1000).contains(&v), "Invalid translation");
            Ok(v as i32)
        };
        (delta("dx")?, delta("dy")?, "")
    } else {
        desktop::fields(args, &["edit", "layer", "member", "color"])?;
        let color = value(args, "color");
        ensure!(COLORS.contains(&color), "Invalid color");
        (0, 0, color)
    };
    let which = args.get("member").map(|v| v.as_u64().unwrap_or(0));
    let mut found = false;
    let mut strokes = vec![];
    let mut result = parent.clone();
    for (n, part) in value(parent, "path").split('|').enumerate() {
        if which.is_some_and(|k| k != n as u64 + 1) {
            strokes.push(part.trim().to_owned());
            continue;
        }
        found = true;
        let mut points = vec![];
        for (index, word) in part.split_whitespace().enumerate() {
            let (prefix, point) = word.split_once(':').unwrap_or(("", word));
            let (x, y) = xy(point)?;
            let (x, y) = (x + dx, y + dy);
            ensure!(
                (0..=1000).contains(&x) && (0..=1000).contains(&y),
                "Requested movement leaves canvas"
            );
            let style = if translate || index > 0 {
                prefix.to_owned()
            } else if parent["tool"] == "text" {
                String::new()
            } else if prefix.ends_with('!') {
                format!("{color}!")
            } else {
                color.to_owned()
            };
            points.push(if style.is_empty() {
                format!("{x},{y}")
            } else {
                format!("{style}:{x},{y}")
            });
        }
        strokes.push(points.join(" "));
    }
    ensure!(found, "Missing stroke");
    if !translate && (which.is_none() || parent["tool"] == "text") {
        result["color"] = json!(color);
    }
    result["path"] = json!(strokes.join(" | "));
    Ok(result)
}

// Every preview is an immutable prefix. A lift is sent with at least two
// points. A delta omits style. The final packet repeats the full geometry
// and is required to extend the staged prefix exactly by the host.
fn packets(mark: &Value, display: bool) -> Vec<Value> {
    let count = point_count(mark);
    if count <= 8 || mark["tool"] == "text" {
        return vec![mark.clone()];
    }
    let max_packets = if display { 64 } else { 5 };
    let chunk = count.div_ceil(max_packets).max(8);
    let mut paths = vec![];
    let mut current = Vec::new();
    for (i, stroke) in value(mark, "path").split('|').enumerate() {
        if i > 0 {
            current.push("|");
        }
        let points = stroke.split_whitespace().collect::<Vec<_>>();
        for (index, pair) in points.iter().enumerate() {
            current.push(pair);
            if current.len() >= chunk && index > 0 && index + 2 != points.len() {
                paths.push(current.join(" "));
                current.clear();
            }
        }
    }
    if !current.is_empty() {
        paths.push(current.join(" "));
    }
    if paths.len() < 2 {
        return vec![mark.clone()];
    }
    let mut out = vec![];
    for (i, path) in paths.into_iter().enumerate() {
        if i == 0 {
            let mut begin = mark.clone();
            begin["phase"] = json!("begin");
            begin["path"] = json!(path);
            out.push(begin);
        } else {
            out.push(json!({"id":mark["id"],"seq":i,"phase":"delta","path":path}));
        }
    }
    out.push(json!({"id":mark["id"],"seq":out.len(),"phase":"ready","path":mark["path"]}));
    out
}

struct Pending {
    voice: Voice,
    generation: u64,
    sent: bool,
}
impl Drop for Pending {
    fn drop(&mut self) {
        if self.sent {
            let mut c = self.voice.0.canvas.lock();
            if c.generation == self.generation {
                c.invalidate();
                c.uncertain = true;
            }
        }
    }
}
async fn project(
    turn: &Turn,
    frame: &str,
    mark: &Value,
    display: Option<(&Plan, &mut Pending)>,
) -> Result<Value> {
    let mut display = display;
    let mut cleanup = desktop::Discard {
        turn: turn.clone(),
        frame: frame.to_owned(),
    };
    for mut packet in packets(mark, display.is_some()) {
        let ready = packet["phase"] == "ready";
        let expected = format!("ink_{}", value(&packet, "phase"));
        let mut step = json!({"op":if display.is_some(){"display_ink"}else{"ink"},"frame":frame});
        if let Some((plan, pending)) = display.as_mut() {
            if let Some(key) = &plan.prior {
                step["prior_ink"] = json!(key);
                if ready {
                    packet["replace"] = json!(true);
                }
            }
            if ready {
                step["verify_ink"] = json!(true);
                pending.sent = true;
                if plan.translate {
                    step["translate_ink"] = json!(true);
                }
            }
        }
        step["ink"] = packet;
        let receipt = desktop::host(turn, step).await?;
        if display.is_some()
            && matches!(
                value(&receipt, "status").split(':').next(),
                Some("display_changed" | "display_disabled")
            )
        {
            turn.voice.0.canvas.lock().invalidate();
            bail!("Host display changed")
        }
        ensure!(
            receipt["status"] == expected && receipt.get("error").is_none(),
            "Ink update rejected"
        );
        if ready {
            cleanup.frame.clear();
            return Ok(receipt);
        }
        ensure!(
            receipt.get("projection").is_none()
                && receipt["translated"] != true
                && receipt["retired"] != true,
            "Invalid preview receipt"
        );
    }
    bail!("Missing final drawing")
}
pub(super) async fn window(turn: &Turn, step: &Value) -> Result<Value> {
    let frame = value(step, "frame");
    let receipt = project(turn, frame, &step["ink"], None).await?;
    ensure!(
        receipt["status"] == "ink_ready" && receipt.get("projection").is_none(),
        "Window mark unconfirmed"
    );
    Ok(
        json!({"status":"ink_ready","effect":"Window overlay only. Input requires a new observation."}),
    )
}
pub(super) async fn display(turn: &Turn, args: &Value) -> Result<Value> {
    let plan = turn.voice.0.canvas.lock().plan(args)?;
    let mut start = json!({"op":"display_begin"});
    if let Some(key) = &plan.base {
        start["prior_ink"] = json!(key);
    }
    let begin = desktop::host(turn, start).await?;
    let frame = value(&begin, "frame");
    if begin["status"] != "canvas" || frame.is_empty() {
        if matches!(
            value(&begin, "status").split(':').next(),
            Some("display_changed" | "display_disabled")
        ) {
            turn.voice.0.canvas.lock().invalidate();
        }
        bail!("Canvas unavailable")
    }
    let mut pending = Pending {
        voice: turn.voice.clone(),
        generation: plan.generation,
        sent: false,
    };
    let receipt = project(turn, frame, &plan.mark, Some((&plan, &mut pending))).await?;
    let mut canvas = turn.voice.0.canvas.lock();
    let slot = canvas.commit(plan, &receipt)?;
    pending.sent = false;
    let layer = canvas.describe()["layers"][slot - 1].clone();
    Ok(
        json!({"status":"ink_ready","layer":slot,"geometry":layer,"effect":"Only the primary display overlay was changed. Do not redraw."}),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    fn draw() -> Value {
        json!({"op":"ink","ink":{"tool":"pen","color":"blue","path":"100,100 120,100 | red!:200,200 300,300 200,300 200,200"}})
    }
    fn commit(canvas: &mut Canvas, plan: Plan) -> usize {
        let receipt =
            json!({"status":"ink_ready","translated":plan.translate,"projection":plan.projection});
        canvas.commit(plan, &receipt).unwrap()
    }

    #[test]
    fn revision_rebinds_only_the_selected_layer() {
        let mut canvas = Canvas::default();
        let p = canvas.plan(&draw()).unwrap();
        let id = p.mark["id"].clone();
        assert_eq!(commit(&mut canvas, p), 1);
        let p=canvas.plan(&json!({"op":"ink","edit":"add_detail","layer":1,"ink":{"tool":"pen","path":"100,110 120,110"}})).unwrap();
        assert_eq!(p.base.as_deref(), id.as_str());
        assert!(p.prior.is_none());
        assert_eq!(commit(&mut canvas, p), 2);
        let detail = canvas.layers[1].clone();
        let p = canvas
            .plan(&json!({"op":"ink","edit":"translate","layer":1,"member":2,"dx":10,"dy":5}))
            .unwrap();
        assert_eq!(p.prior.as_deref(), id.as_str());
        assert_eq!(
            p.mark["path"],
            "100,100 120,100 | red!:210,205 310,305 210,305 210,205"
        );
        assert!(p.translate);
        assert_ne!(p.mark["id"], id);
        assert_eq!(commit(&mut canvas, p), 1);
        let p = canvas
            .plan(&json!({"op":"ink","edit":"recolor","layer":1,"member":2,"color":"teal"}))
            .unwrap();
        assert_ne!(p.prior.as_deref(), id.as_str());
        assert!(p.mark["path"].as_str().unwrap().contains("teal!"));
        assert_eq!(commit(&mut canvas, p), 1);
        assert_eq!(canvas.layers[1], detail);
        assert!(
            canvas
                .plan(&json!({"op":"ink","edit":"translate","layer":1,"dx":-500,"dy":0}))
                .is_err()
        );
        let view = canvas.describe();
        assert!(!view.to_string().contains(value(&canvas.layers[0], "id")));
        assert_eq!(
            view["layers"][0]["members"][1]["bounds"],
            json!([210, 205, 310, 305])
        );
    }

    #[test]
    fn projection_mismatch_retires_all_unsafe_references() {
        let mut c = Canvas::default();
        let p = c.plan(&draw()).unwrap();
        assert!(
            c.commit(
                p,
                &json!({"status":"ink_ready","projection":"not a receipt"})
            )
            .is_err()
        );
        assert_eq!(c.describe()["outcome_unknown"], true);
        assert!(c.plan(&draw()).is_err());
        c.invalidate();
        let active = c.plan(&draw()).unwrap();
        c.invalidate();
        let receipt = json!({"status":"ink_ready","projection":active.projection});
        assert!(c.commit(active, &receipt).is_err());
        assert!(c.layers.is_empty());
    }

    #[test]
    fn preview_sequence_preserves_lifts_and_requires_an_identical_tail() {
        let paths = (0..47)
            .map(|i| format!("{i},0 {i},1"))
            .collect::<Vec<_>>()
            .join(" | ");
        let mark = json!({"id":"drawing","tool":"pen","color":"blue","path":paths,"phase":"ready","seq":0});
        let packets = packets(&mark, true);
        assert!(packets.len() > 2);
        assert_eq!(packets[0]["phase"], "begin");
        let final_packet = packets.last().unwrap();
        assert_eq!(final_packet["phase"], "ready");
        assert_eq!(final_packet["path"], paths);
        let mut pieces = Vec::new();
        for (i, p) in packets[..packets.len() - 1].iter().enumerate() {
            assert_eq!(p["seq"], i);
            assert_eq!(p["id"], "drawing");
            if i > 0 {
                assert_eq!(p["phase"], "delta");
                assert!(p.get("tool").is_none());
            }
            pieces.push(value(p, "path"));
        }
        assert_eq!(pieces.join(" "), paths);
        assert!(desktop::ink_projection(&json!({"id":"x","tool":"pen","phase":"ready","seq":0,"path":"red!:1,1 2,2 2,1 3,4"})).is_err());
    }
}
