// LiteXML to DOM: every block of a post or goal document, the ChartSpec
// charts as inline SVG, and mermaid flowcharts laid out here, offline.
// Content only ever reaches the DOM as text nodes and attributes.
"use strict";

const SVGNS = "http://www.w3.org/2000/svg";

// h builds an element: h("div", {class: "x", tip: "…", onclick: fn}, kids…).
// "svg:" names an SVG element.
function h(tag, props, ...kids) {
  const svg = tag.startsWith("svg:");
  const el = svg ? document.createElementNS(SVGNS, tag.slice(4)) : document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === "text") el.textContent = v;
    else if (k === "tip") el.dataset.tip = v;
    else if (k === "style") for (const [p, val] of Object.entries(v)) el.style.setProperty(p, val);
    else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid == null || kid === false) continue;
    el.append(kid instanceof Node ? kid : String(kid));
  }
  return el;
}

// icon is one of the inlined Lucide icons.
function icon(name) {
  const el = document.createElement("span");
  el.className = "icon";
  el.innerHTML = ICONS[name] || "";
  return el;
}

const INLINE = new Set(["b", "i", "u", "s", "code", "a", "br", "evidence"]);
// Asks already drawn in this window, keyed kind:id:block.
const shownAsks = new Set();

// Doc renders one detail. env carries what the document reaches outside
// itself: copy, sessions, marks, and the bridge's actions.
class Doc {
  constructor(detail, env) {
    this.d = detail;
    this.env = env;
  }

  blocks(list, parent) {
    for (const b of list || []) {
      const el = this.block(b);
      if (el) parent.append(el);
    }
    return parent;
  }

  block(b) {
    const T = this.env.T;
    switch (b.tag) {
      case "headline":
        return null;
      case "why":
        return this.inline(h("div", { class: "why", "data-block": b.id, "data-rank": this.d.rank, "data-status": this.d.status }), b, h("span"));
      case "takeaways":
        return h("ul", { class: "takeaways", "data-block": b.id },
          (b.children || []).map((li) => this.inline(h("li", { "data-block": li.id }), li)));
      case "section":
        return this.blocks(b.children, h("div", { class: "section", "data-block": b.id },
          b.attrs?.title ? h("h2", { text: b.attrs.title }) : null));
      case "p":
        // A paragraph of bare text is Markdown as its author wrote it (the
        // composer keeps an event's text verbatim), drawn by the same
        // DOM-only renderer as comments. LiteXML inline markup keeps its own.
        if (!b.children?.length) return h("div", { class: "md", "data-block": b.id }, markdown(b.text || "", this.env));
        return this.inline(h("p", { "data-block": b.id }), b);
      case "ul":
      case "ol":
        return h(b.tag, { "data-block": b.id }, (b.children || []).map((li) => {
          const el = this.inline(h("li", { "data-block": li.id }), li);
          for (const c of li.children || []) if (!INLINE.has(c.tag)) el.append(this.block(c) || "");
          return el;
        }));
      case "table":
        return h("div", { class: "table", "data-block": b.id }, h("table", null, h("tbody", null,
          (b.children || []).map((tr) => h("tr", null,
            (tr.children || []).map((cell) => this.inline(h(cell.tag === "th" ? "th" : "td", { "data-block": cell.id }), cell)))))));
      case "codeblock":
        return this.code(b, b.attrs?.lang || "", b.text || "");
      case "mermaid":
        return this.mermaid(b);
      case "chart":
        return chart(b.text || "", T);
      case "diff":
        return this.diff(b);
      case "img":
        return this.media(b, false);
      case "dynamic":
        return this.media(b, true);
      case "widget":
        return this.widget(b);
      case "alert":
        return this.inline(h("div", { class: "alert", "data-block": b.id, "data-type": b.attrs?.type || "info" },
          icon(b.attrs?.type === "warning" || b.attrs?.type === "danger" ? "triangle-alert" : b.attrs?.type === "success" ? "circle-check" : "info")), b, h("div"));
      case "details": {
        const el = h("details", { "data-block": b.id, open: b.attrs?.open === "true" },
          h("summary", null, icon("chevron-right"), b.attrs?.summary || ""));
        el.append(this.blocks(b.children, h("div", { class: "inner" })));
        return el;
      }
      case "steps":
        return h("ol", { class: "steps", "data-block": b.id }, (b.children || []).map((step) =>
          h("li", { "data-block": step.id }, h("div", null,
            step.attrs?.title ? h("b", { class: "title", text: step.attrs.title }) : null,
            this.inline(h("div", { class: "text" }), step)))));
      case "ask":
        return this.ask(b);
      case "evidence":
        return this.env.refs(refsOf(b));
      default:
        return this.inline(h("p", { "data-block": b.id }), b);
    }
  }

  // inline appends a block's text and inline children to target (or el).
  inline(el, b, target) {
    const into = target || el;
    if (target) el.append(target);
    if (b.text) into.append(b.text);
    for (const c of b.children || []) {
      if (INLINE.has(c.tag)) into.append(this.span(c));
      if (c.tail) into.append(c.tail);
    }
    return el;
  }

  span(b) {
    const wrap = (tag) => this.inline(h(tag), b);
    switch (b.tag) {
      case "b": return wrap("strong");
      case "i": return wrap("em");
      case "u": return wrap("u");
      case "s": return wrap("s");
      case "code": return wrap("code");
      case "br": return h("br");
      case "a": {
        const href = b.attrs?.href || "";
        const ref = orbRef(href);
        if (ref) return refPill(ref, plainText(b).trim(), this.env);
        return this.inline(h("a", { tip: href, onclick: (e) => { e.preventDefault(); this.env.openURL(href); } }), b);
      }
      case "evidence": {
        const el = this.env.refs(refsOf(b));
        el.classList.add("inline-refs");
        return el;
      }
    }
    return document.createTextNode(b.text || "");
  }

  code(b, lang, text) {
    const T = this.env.T;
    const hot = (this.d.comments?.threads || []).some((t) => t.blockId === b.id);
    return h("div", { class: "card-code", "data-block": b.id, "data-hot": hot },
      h("div", { class: "bar" }, icon("code"), h("span", { class: "lang", text: lang }),
        h("button", { class: "ghost", tip: T("copy"), "aria-label": T("copy"), onclick: () => this.env.copy(text) }, icon("copy"))),
      h("pre", null, h("code", { text })));
  }

  mermaid(b) {
    const T = this.env.T;
    const source = (b.text || "").trim();
    const drawn = flowchart(source);
    const pre = h("pre", { text: source, hidden: !!drawn });
    const kind = source.split(/\s/)[0] || "mermaid";
    return h("div", { class: "diagram", "data-block": b.id },
      h("div", { class: "bar" }, icon("workflow"), h("span", { class: "lang", text: "mermaid · " + kind }),
        drawn ? h("button", { class: "ghost", tip: T("source"), "aria-label": T("source"), onclick: () => { pre.hidden = !pre.hidden; } }, icon("code")) : null,
        h("button", { class: "ghost", tip: T("copy"), "aria-label": T("copy"), onclick: () => this.env.copy(source) }, icon("copy"))),
      drawn ? h("div", { class: "view" }, drawn) : null,
      pre);
  }

  diff(b) {
    const a = b.attrs || {};
    const files = Number(a.files || 0);
    const tip = [a.branch, a.worktree].filter(Boolean).join("\n");
    return h("div", null, h("span", { class: "diff", "data-block": b.id, tip: tip || null },
      icon("file-diff"),
      h("span", { class: "add", text: "+" + (a.added || 0) }),
      h("span", { class: "del", text: "−" + (a.removed || 0) }),
      files > 0 ? h("span", { text: files === 1 ? this.env.T("file") : this.env.T("filesN", files) }) : null,
      a.branch ? h("span", { class: "br" }, icon("git-branch"), a.branch) : null));
  }

  media(b, dynamic) {
    const a = b.attrs || {};
    const label = dynamic ? a.title || a.src : a.alt || a.src;
    const box = h("div", { class: "media", "data-block": b.id },
      h("div", { class: "placeholder" }, icon(dynamic ? "app-window" : "image"), label || ""));
    this.env.asset(a.src || "").then((asset) => {
      if (!asset?.url) return;
      const el = dynamic
        ? h("iframe", { sandbox: "allow-scripts", loading: "lazy", referrerpolicy: "no-referrer", title: label || "", src: asset.url })
        : h("img", { alt: label || "", src: asset.url, loading: "lazy" });
      box.replaceChildren(el);
    }, () => {});
    return box;
  }

  // widget frames a plugin's block (docs/plugins/ui-contract.md §4) and
  // speaks orb-bridge/1 for it. While its plugin is off the block keeps a
  // quiet placeholder with its title; the document keeps the block, so
  // turning the plugin back on restores it.
  widget(b) {
    const a = b.attrs || {};
    const label = h("span", { text: a.name || "" });
    const box = h("div", { class: "media widget", "data-block": b.id },
      h("div", { class: "placeholder" }, icon("app-window"), label));
    let props = {};
    try { props = JSON.parse(b.text || "{}"); } catch { props = {}; }
    if (!this.env.widget) return box;
    this.env.widget(a.plugin || "", a.name || "").then((w) => {
      if (w && w.title) label.textContent = w.title;
      if (!w || !w.url) return;
      const frame = h("iframe", { sandbox: "allow-scripts", referrerpolicy: "no-referrer", title: w.title || a.name || "", src: w.url });
      widgetFrames.add({ frame, props, plugin: a.plugin, name: a.name, act: this.env.widgetAction });
      box.replaceChildren(frame);
    }, () => {});
    return box;
  }

  ask(b) {
    const T = this.env.T;
    const answer = this.d.answers?.[b.id];
    const options = (b.children || []).filter((o) => o.tag === "option");
    const question = (b.text || "").trim();
    // The page redraws on every store update; only an unanswered ask seen for
    // the first time plays its entrance.
    const key = this.d.kind + ":" + this.d.id + ":" + b.id;
    const enter = !answer && !shownAsks.has(key);
    shownAsks.add(key);
    const row = h("div", { class: "options" + (enter ? " enter" : "") });
    const card = h("div", { class: "ask", "data-block": b.id }, question ? h("div", { class: "q", text: question }) : null, row);
    for (const [i, o] of options.entries()) {
      const value = o.attrs?.value || "";
      const chosen = answer && answer.value === value;
      const rec = !answer && b.attrs?.recommend === value;
      const btn = h("button", {
        class: "option" + (chosen ? " chosen" : ""), disabled: !!answer, tip: rec ? T("recommended") : null,
        onclick: () => {
          for (const other of row.querySelectorAll("button")) other.disabled = true;
          btn.classList.add("chosen");
          btn.prepend(icon("check"));
          this.env.answer(b.id, value).catch(() => {
            for (const other of row.querySelectorAll("button")) other.disabled = false;
            btn.classList.remove("chosen");
            btn.querySelector(".icon")?.remove();
          });
        },
      }, chosen ? icon("check") : rec ? h("i", { class: "rec" }) : null, (o.text || "").trim());
      btn.style.setProperty("--i", i);
      row.append(btn);
    }
    if (answer) row.append(h("span", { class: "state", text: T("answered") }));
    return card;
  }
}

// refsOf reads an evidence block: its own pointer, or its refs.
function refsOf(b) {
  const read = (x) => {
    const a = x.attrs || {};
    if (!a.session) return null;
    const [lo, hi] = String(a.seq || "").split("-").map(Number);
    return {
      goalId: a.goal || "", sessionId: a.session, entryStart: lo || 0, entryEnd: hi || lo || 0,
      filePaths: (a.files || "").split(",").map((f) => f.trim()).filter(Boolean),
    };
  };
  return [read(b), ...(b.children || []).map(read)].filter(Boolean);
}

// ---- Charts ----

const PALETTE = ["var(--text)", "var(--warning)", "var(--info)", "var(--success)", "var(--danger)", "var(--muted)"];

function niceMax(v) {
  if (v <= 0) return 1;
  const exp = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 2, 2.5, 5, 10]) if (v <= m * exp) return m * exp;
  return 10 * exp;
}

const fmt = (v) => (Math.round(v * 100) / 100).toLocaleString();

// chart draws a ChartSpec v1 as SVG with a legend; hovering a category or
// a slice shows its values.
function chart(text, T) {
  let spec;
  try { spec = JSON.parse(text); } catch { return null; }
  if (!spec || !Array.isArray(spec.series) || !Array.isArray(spec.data) || !spec.series.length || !spec.data.length) return null;
  const labels = spec.data.map((row) => String(row[spec.x] ?? ""));
  const values = spec.series.map((s) => spec.data.map((row) => Number(row[s.key]) || 0));
  const name = (s) => s.label || s.key;
  const box = h("div", { class: "chart" });
  const W = 600, H = 190;
  const svg = h("svg:svg", { viewBox: `0 0 ${W} ${H}`, role: "img" });
  box.append(svg);
  const legend = h("div", { class: "legend" });
  if (spec.type === "pie") {
    const total = values[0].reduce((a, b) => a + b, 0) || 1;
    const cx = H / 2, cy = H / 2, R = H / 2 - 4, r = R - 30;
    let a0 = -Math.PI / 2;
    values[0].forEach((v, i) => {
      const a1 = a0 + (v / total) * Math.PI * 2;
      const large = a1 - a0 > Math.PI ? 1 : 0;
      const p = (rad, ang) => `${cx + rad * Math.cos(ang)} ${cy + rad * Math.sin(ang)}`;
      const d = `M ${p(R, a0)} A ${R} ${R} 0 ${large} 1 ${p(R, a1)} L ${p(r, a1)} A ${r} ${r} 0 ${large} 0 ${p(r, a0)} Z`;
      const tip = `${labels[i]}  ${fmt(v)} · ${Math.round((v / total) * 100)}%`;
      const slice = h("svg:path", { d, style: { fill: PALETTE[i % PALETTE.length], stroke: "var(--canvas)", "stroke-width": "2" } });
      hover(slice, tip, slice);
      svg.append(slice);
      legend.append(h("span", null, h("i", { style: { background: PALETTE[i % PALETTE.length] } }), `${labels[i]} ${fmt(v)}`));
      a0 = a1;
    });
    svg.append(h("svg:text", { x: cx, y: cy + 4, "text-anchor": "middle", style: { "font-size": "13px", fill: "var(--text)" }, text: fmt(total) }));
    box.append(legend);
    return box;
  }
  const left = 34, bottom = 22, top = 6;
  const pw = W - left, ph = H - bottom - top;
  const max = niceMax(Math.max(0, ...values.flat()));
  const y = (v) => top + ph - (v / max) * ph;
  for (let i = 0; i <= 2; i++) {
    const yy = top + (ph * i) / 2;
    svg.append(h("svg:line", { x1: left, x2: W, y1: yy, y2: yy, style: { stroke: "var(--hairline)", "stroke-width": "1" } }));
    svg.append(h("svg:text", { x: 0, y: yy + 3.5, text: fmt((max * (2 - i)) / 2) }));
  }
  const slot = pw / labels.length;
  const cxOf = (i) => left + slot * i + slot / 2;
  labels.forEach((l, i) => svg.append(h("svg:text", { x: cxOf(i), y: H - 6, "text-anchor": "middle", text: l })));
  const series = h("svg:g");
  svg.append(series);
  if (spec.type === "bar") {
    const group = slot * 0.62, bw = group / values.length;
    values.forEach((vals, s) => vals.forEach((v, i) => {
      const x = left + slot * i + (slot - group) / 2 + bw * s;
      series.append(h("svg:rect", { x: x + 1, y: y(v), width: Math.max(1, bw - 2), height: top + ph - y(v), rx: 2, style: { fill: PALETTE[s % PALETTE.length] } }));
    }));
  } else {
    values.forEach((vals, s) => {
      const color = PALETTE[s % PALETTE.length];
      const pts = vals.map((v, i) => [cxOf(i), y(v)]);
      if (spec.type === "area") {
        const d = `M ${pts[0][0]} ${top + ph} ` + pts.map((p) => `L ${p[0]} ${p[1]}`).join(" ") + ` L ${pts[pts.length - 1][0]} ${top + ph} Z`;
        series.append(h("svg:path", { d, style: { fill: color, opacity: "0.14" } }));
      }
      if (spec.type !== "scatter") {
        series.append(h("svg:polyline", { points: pts.map((p) => p.join(",")).join(" "), style: { fill: "none", stroke: color, "stroke-width": "1.75", "stroke-linejoin": "round", "stroke-linecap": "round" } }));
      }
      pts.forEach((p) => series.append(h("svg:circle", { cx: p[0], cy: p[1], r: spec.type === "scatter" ? 3.5 : 2.5, style: { fill: color } })));
    });
  }
  const guide = h("svg:line", { y1: top, y2: top + ph, style: { stroke: "var(--border)", "stroke-width": "1", opacity: "0" } });
  svg.append(guide);
  labels.forEach((l, i) => {
    const tip = [l, ...spec.series.map((s, k) => `${name(s)}  ${fmt(values[k][i])}`)].join("\n");
    const hit = h("svg:rect", { class: "hit", x: left + slot * i, y: top, width: slot, height: ph });
    hover(hit, tip, null, () => { guide.setAttribute("x1", cxOf(i)); guide.setAttribute("x2", cxOf(i)); guide.style.opacity = "1"; }, () => { guide.style.opacity = "0"; });
    svg.append(hit);
  });
  spec.series.forEach((s, k) => legend.append(h("span", null, h("i", { style: { background: PALETTE[k % PALETTE.length] } }), name(s))));
  box.append(legend);
  return box;
}

// hover shows tip by the pointer while it rests on el.
function hover(el, tip, hot, enter, leave) {
  el.addEventListener("pointerenter", () => { hot?.classList.add("hot"); enter?.(); });
  el.addEventListener("pointermove", (e) => Tip.at(e.clientX, e.clientY, tip));
  el.addEventListener("pointerleave", () => { hot?.classList.remove("hot"); leave?.(); Tip.hide(); });
}

// ---- Mermaid flowcharts ----

const NODE = /^([A-Za-z0-9_\u00c0-\uffff]+)(\(\((.*?)\)\)|\(\[(.*?)\]\)|\[\[(.*?)\]\]|\{\{(.*?)\}\}|\[(.*?)\]|\((.*?)\)|\{(.*?)\})?/;
const EDGE = /^\s*(?:--\s+([^-|>][^>]*?)\s+-->|(-->|---|-\.->|==>|--x|--o|<-->))\s*(?:\|([^|]*)\|)?\s*/;

// flowchart lays a "flowchart" or "graph" diagram out in ranks and draws
// it; null for any other diagram, which shows as its source.
function flowchart(source) {
  const lines = source.split(/\n|;/).map((l) => l.trim()).filter((l) => l && !l.startsWith("%%"));
  const head = /^(flowchart|graph)\s*(LR|RL|TD|TB|BT)?\s*$/i.exec(lines.shift() || "");
  if (!head) return null;
  const dir = (head[2] || "TD").toUpperCase();
  const nodes = new Map(), edges = [];
  const node = (m) => {
    const id = m[1];
    const label = m[3] ?? m[4] ?? m[5] ?? m[6] ?? m[7] ?? m[8] ?? m[9];
    const shape = m[3] != null ? "circle" : m[6] != null || m[9] != null ? "diamond" : m[8] != null || m[4] != null ? "round" : "rect";
    const n = nodes.get(id) || { id, label: id, shape: "rect", order: nodes.size };
    if (label != null) { n.label = label.replace(/^"|"$/g, ""); n.shape = shape; }
    nodes.set(id, n);
    return n;
  };
  for (const line of lines) {
    if (/^(subgraph|end|style|classDef|class|click|linkStyle)\b/.test(line)) continue;
    let rest = line, m = NODE.exec(rest);
    if (!m) return null;
    let from = node(m);
    rest = rest.slice(m[0].length);
    while (rest.trim()) {
      const e = EDGE.exec(rest);
      if (!e) return null;
      rest = rest.slice(e[0].length);
      m = NODE.exec(rest);
      if (!m) return null;
      const to = node(m);
      edges.push({ from: from.id, to: to.id, label: e[1] || e[3] || "", dashed: e[2] === "-.->" });
      rest = rest.slice(m[0].length);
      from = to;
    }
  }
  if (!nodes.size) return null;
  // Ranks: longest path from the sources, back edges ignored.
  const out = new Map([...nodes.keys()].map((k) => [k, []]));
  for (const e of edges) out.get(e.from).push(e.to);
  const rank = new Map(), state = new Map();
  const back = new Set();
  const visit = (id) => {
    state.set(id, 1);
    for (const to of out.get(id)) {
      if (state.get(to) === 1) { back.add(id + ">" + to); continue; }
      if (!state.get(to)) visit(to);
    }
    state.set(id, 2);
  };
  for (const id of nodes.keys()) if (!state.get(id)) visit(id);
  const order = [...nodes.keys()];
  for (let pass = 0; pass < nodes.size; pass++) {
    for (const e of edges) {
      if (back.has(e.from + ">" + e.to)) continue;
      const r = (rank.get(e.from) || 0) + 1;
      if (r > (rank.get(e.to) || 0)) rank.set(e.to, r);
    }
  }
  const measure = document.createElement("canvas").getContext("2d");
  measure.font = "500 12px " + getComputedStyle(document.body).getPropertyValue("--font-ui");
  for (const n of nodes.values()) {
    const w = Math.ceil(measure.measureText(n.label).width);
    n.w = n.shape === "diamond" ? w + 44 : n.shape === "circle" ? w + 28 : w + 26;
    n.h = n.shape === "diamond" ? 46 : 34;
    n.rank = rank.get(n.id) || 0;
  }
  const horizontal = dir === "LR" || dir === "RL";
  const ranks = [];
  for (const id of order) (ranks[nodes.get(id).rank] ||= []).push(nodes.get(id));
  const GAP_MAIN = 58, GAP_CROSS = 22;
  const mainSize = ranks.map((rs) => Math.max(...(rs || []).map((n) => (horizontal ? n.w : n.h)), 0));
  const crossSize = ranks.map((rs) => (rs || []).reduce((a, n) => a + (horizontal ? n.h : n.w), 0) + GAP_CROSS * Math.max(0, (rs || []).length - 1));
  const crossMax = Math.max(...crossSize);
  let main = 0;
  ranks.forEach((rs, r) => {
    let cross = (crossMax - crossSize[r]) / 2;
    for (const n of rs || []) {
      const ms = horizontal ? n.w : n.h, cs = horizontal ? n.h : n.w;
      const m0 = main + (mainSize[r] - ms) / 2;
      if (horizontal) { n.x = m0; n.y = cross; } else { n.x = cross; n.y = m0; }
      cross += cs + GAP_CROSS;
    }
    main += mainSize[r] + GAP_MAIN;
  });
  const width = horizontal ? main - GAP_MAIN : crossMax, height = horizontal ? crossMax : main - GAP_MAIN;
  if (dir === "RL" || dir === "BT") for (const n of nodes.values()) { if (horizontal) n.x = width - n.x - n.w; else n.y = height - n.y - n.h; }
  const P = 8;
  const svg = h("svg:svg", { viewBox: `${-P} ${-P} ${width + 2 * P} ${height + 2 * P}`, width: width + 2 * P, role: "img" });
  const id = "arrow-" + Math.random().toString(36).slice(2, 8);
  svg.append(h("svg:defs", null, h("svg:marker", { id, viewBox: "0 0 10 10", refX: 9, refY: 5, markerWidth: 7, markerHeight: 7, orient: "auto-start-reverse" }, h("svg:path", { d: "M 0 0 L 10 5 L 0 10 z" }))));
  const edgeLayer = h("svg:g");
  svg.append(edgeLayer);
  for (const e of edges) {
    const a = nodes.get(e.from), b = nodes.get(e.to);
    let sx, sy, ex, ey, d;
    if (horizontal) {
      const fwd = b.x >= a.x + a.w;
      sx = fwd ? a.x + a.w : a.x; sy = a.y + a.h / 2; ex = fwd ? b.x : b.x + b.w; ey = b.y + b.h / 2;
      if (a.rank === b.rank) { sx = a.x + a.w / 2; sy = a.y + a.h; ex = b.x + b.w / 2; ey = b.y; }
      const dx = Math.max(24, Math.abs(ex - sx) / 2) * (fwd ? 1 : -1);
      d = a.rank === b.rank ? `M ${sx} ${sy} L ${ex} ${ey}` : `M ${sx} ${sy} C ${sx + dx} ${sy}, ${ex - dx} ${ey}, ${ex} ${ey}`;
    } else {
      const fwd = b.y >= a.y + a.h;
      sx = a.x + a.w / 2; sy = fwd ? a.y + a.h : a.y; ex = b.x + b.w / 2; ey = fwd ? b.y : b.y + b.h;
      const dy = Math.max(20, Math.abs(ey - sy) / 2) * (fwd ? 1 : -1);
      d = `M ${sx} ${sy} C ${sx} ${sy + dy}, ${ex} ${ey - dy}, ${ex} ${ey}`;
    }
    const g = h("svg:g", { class: "edge" }, h("svg:path", { d, "marker-end": `url(#${id})`, "stroke-dasharray": e.dashed ? "4 3" : null }));
    if (e.label) {
      const mx = (sx + ex) / 2, my = (sy + ey) / 2;
      const w = Math.ceil(measure.measureText(e.label).width * 0.9) + 10;
      g.append(h("svg:rect", { x: mx - w / 2, y: my - 9, width: w, height: 18, rx: 4 }), h("svg:text", { x: mx, y: my + 3.5, "text-anchor": "middle", text: e.label }));
    }
    edgeLayer.append(g);
  }
  for (const n of nodes.values()) {
    const g = h("svg:g", { class: "node" });
    const cx = n.x + n.w / 2, cy = n.y + n.h / 2;
    if (n.shape === "diamond") g.append(h("svg:polygon", { points: `${cx},${n.y} ${n.x + n.w},${cy} ${cx},${n.y + n.h} ${n.x},${cy}` }));
    else if (n.shape === "circle") g.append(h("svg:ellipse", { cx, cy, rx: n.w / 2, ry: n.h / 2 }));
    else g.append(h("svg:rect", { x: n.x, y: n.y, width: n.w, height: n.h, rx: n.shape === "round" ? n.h / 2 : 8 }));
    g.append(h("svg:text", { x: cx, y: cy + 4, "text-anchor": "middle", text: n.label }));
    svg.append(g);
  }
  return svg;
}

// ---- Markdown (for comments) ----

const MD_FENCE = /^ {0,3}(`{3,}|~{3,})([^\n]*)$/;
const MD_HEADING = /^ {0,3}(#{1,6})(?:\s+(.*?))?\s*#*\s*$/;
const MD_HR = /^ {0,3}(?:[-*_]\s*){3,}$/;
const MD_QUOTE = /^ {0,3}>\s?(.*)$/;
const MD_UL = /^(\s*)([-*+])\s+(.*)$/;
const MD_OL = /^(\s*)(\d+)\.\s+(.*)$/;
const MD_TASK = /^\[([ xX])\]\s+(.*)$/;
const MD_TABLE_SEP = /^\s*\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)+\|?\s*$|^\s*\|\s*:?-{3,}:?\s*\|\s*$/;
const MD_SAFE_URL = /^(?:https?:\/\/|mailto:)/i;

// orbRef reads an internal link, orb://goal/<id> or orb://post/<id>, the
// way Orb names a goal or post it opened in a comment or document.
const ORB_REF = /^orb:\/\/(goal|post)\/([A-Za-z0-9_.:-]{1,128})$/;
function orbRef(href) {
  const m = ORB_REF.exec(String(href || ""));
  return m ? { kind: m[1], id: m[2] } : null;
}

// refPill draws an internal link as a small pill that opens the goal or post
// in its own page. Its words are the link's text, else the headline the
// shell knows, else the address.
function refPill(ref, label, env) {
  const text = label || env?.refTitle?.(ref.kind, ref.id) || ref.id;
  return h("button", {
    class: "pill ref", tip: T(ref.kind === "goal" ? "openGoal" : "openPost"),
    onclick: (e) => { e.preventDefault(); e.stopPropagation(); env?.openRef?.(ref.kind, ref.id); },
  }, icon(ref.kind === "goal" ? "target" : "file-text"), h("span", { text }), icon("arrow-up-right"));
}

// markdown renders CommonMark + GFM tables/strikethrough/tasks + @mentions
// strictly as DOM nodes (no innerHTML).
function markdown(text, env) {
  const lines = String(text || "").replace(/\r\n?/g, "\n").split("\n");
  const frag = document.createDocumentFragment();
  for (const node of mdBlocks(lines, env)) frag.append(node);
  return frag;
}

function mdSplitRow(line) {
  let s = line.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  const cells = [];
  let cur = "";
  for (let i = 0; i < s.length; i++) {
    if (s[i] === "\\" && s[i + 1] === "|") { cur += "|"; i++; }
    else if (s[i] === "|") { cells.push(cur.trim()); cur = ""; }
    else cur += s[i];
  }
  cells.push(cur.trim());
  return cells;
}

function mdIsTable(lines, i) {
  return i + 1 < lines.length && lines[i].includes("|") && MD_TABLE_SEP.test(lines[i + 1]);
}

function mdIsBlockStart(lines, i) {
  const line = lines[i];
  return MD_FENCE.test(line) || MD_HEADING.test(line) || MD_HR.test(line) ||
    MD_QUOTE.test(line) || MD_UL.test(line) || MD_OL.test(line) || mdIsTable(lines, i);
}

function mdBlocks(lines, env) {
  const out = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i++; continue; }

    // Fenced code block.
    const fence = MD_FENCE.exec(line);
    if (fence) {
      const ch = fence[1][0], len = fence[1].length;
      const lang = fence[2].trim().split(/\s+/)[0] || "";
      const close = new RegExp(`^ {0,3}${ch}{${len},}\\s*$`);
      const body = [];
      i++;
      while (i < lines.length && !close.test(lines[i])) { body.push(lines[i]); i++; }
      if (i < lines.length) i++;
      const code = body.join("\n");
      const T = env?.T || ((k) => k);
      out.push(h("div", { class: "card-code" },
        h("div", { class: "bar" }, icon("code"), h("span", { class: "lang", text: lang }),
          env?.copy ? h("button", { class: "ghost", tip: T("copy"), "aria-label": T("copy"), onclick: () => env.copy(code) }, icon("copy")) : null),
        h("pre", null, h("code", { text: code }))));
      continue;
    }

    // Heading.
    const head = MD_HEADING.exec(line);
    if (head) {
      out.push(h("h" + head[1].length, null, mdInline(head[2] || "", env)));
      i++;
      continue;
    }

    // Horizontal rule.
    if (MD_HR.test(line)) {
      out.push(h("hr"));
      i++;
      continue;
    }

    // Blockquote.
    if (MD_QUOTE.test(line)) {
      const inner = [];
      while (i < lines.length && MD_QUOTE.test(lines[i])) {
        inner.push(MD_QUOTE.exec(lines[i])[1]);
        i++;
      }
      out.push(h("blockquote", null, mdBlocks(inner, env)));
      continue;
    }

    // GFM pipe table.
    if (mdIsTable(lines, i)) {
      const headers = mdSplitRow(lines[i]);
      const aligns = mdSplitRow(lines[i + 1]).map((c) => {
        const l = c.startsWith(":"), r = c.endsWith(":");
        return l && r ? "center" : r ? "right" : l ? "left" : null;
      });
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].trim() && lines[i].includes("|")) {
        rows.push(mdSplitRow(lines[i]));
        i++;
      }
      out.push(h("div", { class: "table" }, h("table", null,
        h("thead", null, h("tr", null, headers.map((c, k) => h("th", { style: aligns[k] ? { "text-align": aligns[k] } : null }, mdInline(c, env))))),
        rows.length ? h("tbody", null, rows.map((row) => h("tr", null,
          headers.map((_, k) => h("td", { style: aligns[k] ? { "text-align": aligns[k] } : null }, mdInline(row[k] || "", env)))))) : null)));
      continue;
    }

    // Ordered / unordered list (with nested indentation and task checkboxes).
    const ul = MD_UL.exec(line), ol = ul ? null : MD_OL.exec(line);
    if (ul || ol) {
      const { el, next } = mdList(lines, i, env);
      out.push(el);
      i = next;
      continue;
    }

    // Paragraph: consecutive lines joined with <br>.
    const para = [];
    while (i < lines.length && lines[i].trim() && !mdIsBlockStart(lines, i)) {
      para.push(lines[i]);
      i++;
    }
    const p = h("p");
    para.forEach((l, idx) => {
      if (idx > 0) p.append(h("br"));
      for (const n of mdInline(l, env)) p.append(n);
    });
    out.push(p);
  }
  return out;
}

function mdList(lines, start, env) {
  const firstUL = MD_UL.exec(lines[start]);
  const ordered = !firstUL;
  const first = firstUL || MD_OL.exec(lines[start]);
  const baseIndent = first[1].length;
  const list = h(ordered ? "ol" : "ul", ordered && first[2] !== "1" ? { start: first[2] } : null);
  let i = start;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      if (i + 1 < lines.length) {
        const nextM = ordered ? MD_OL.exec(lines[i + 1]) : MD_UL.exec(lines[i + 1]);
        if (nextM && nextM[1].length === baseIndent) { i++; continue; }
      }
      break;
    }
    const m = ordered ? MD_OL.exec(line) : MD_UL.exec(line);
    if (!m || m[1].length !== baseIndent) break;
    i++;
    let content = m[3];
    const nested = [];
    while (i < lines.length && lines[i].trim()) {
      const subUL = MD_UL.exec(lines[i]), subOL = MD_OL.exec(lines[i]);
      const sub = subUL || subOL;
      if (sub && sub[1].length > baseIndent) { nested.push(lines[i]); i++; continue; }
      if (sub && sub[1].length <= baseIndent) break;
      const lead = /^(\s+)/.exec(lines[i]);
      if (lead && lead[1].length > baseIndent) {
        if (nested.length) nested.push(lines[i]);
        else content += "\n" + lines[i].trim();
        i++;
        continue;
      }
      break;
    }
    const task = !ordered ? MD_TASK.exec(content) : null;
    const li = h("li", task ? { class: "task" } : null);
    if (task) {
      const checked = task[1] !== " ";
      li.append(h("span", { class: "md-check" + (checked ? " checked" : ""), "aria-hidden": "true" }, checked ? icon("check") : null));
      content = task[2];
    }
    content.split("\n").forEach((part, idx) => {
      if (idx > 0) li.append(h("br"));
      for (const n of mdInline(part, env)) li.append(n);
    });
    if (nested.length) {
      const strip = nested.reduce((min, l) => Math.min(min, /^(\s*)/.exec(l)[1].length), Infinity);
      for (const b of mdBlocks(nested.map((l) => l.slice(strip)), env)) li.append(b);
    }
    list.append(li);
  }
  return { el: list, next: i };
}

function mdFindClose(s, start, delim, wordBoundary) {
  let i = start;
  while (i <= s.length - delim.length) {
    if (s[i] === "\\") { i += 2; continue; }
    if (s[i] === "`") {
      let n = 1;
      while (s[i + n] === "`") n++;
      const end = s.indexOf("`".repeat(n), i + n);
      if (end >= 0) { i = end + n; continue; }
    }
    if (s.startsWith(delim, i) && i > start && !/\s/.test(s[i - 1])) {
      if (!wordBoundary || !/[A-Za-z0-9]/.test(s[i + delim.length] || "")) return i;
    }
    i++;
  }
  return -1;
}

function mdParseLink(s, start) {
  let depth = 0, i = start + 1;
  while (i < s.length) {
    if (s[i] === "\\") { i += 2; continue; }
    if (s[i] === "`") {
      let n = 1;
      while (s[i + n] === "`") n++;
      const end = s.indexOf("`".repeat(n), i + n);
      if (end >= 0) { i = end + n; continue; }
    }
    if (s[i] === "[") depth++;
    else if (s[i] === "]") {
      if (depth === 0) break;
      depth--;
    }
    i++;
  }
  if (i >= s.length || s[i + 1] !== "(") return null;
  const label = s.slice(start + 1, i);
  let j = i + 2, pDepth = 0;
  while (j < s.length) {
    if (s[j] === "\\") { j += 2; continue; }
    if (s[j] === "(") pDepth++;
    else if (s[j] === ")") {
      if (pDepth === 0) break;
      pDepth--;
    }
    j++;
  }
  if (j >= s.length) return null;
  let dest = s.slice(i + 2, j).trim();
  const titleM = /\s+(?:"[^"]*"|'[^']*')$/.exec(dest);
  if (titleM) dest = dest.slice(0, titleM.index).trim();
  if (dest.startsWith("<") && dest.endsWith(">")) dest = dest.slice(1, -1);
  return { label, href: dest, end: j + 1 };
}

function mdInline(text, env, inLink = false) {
  const s = String(text || "");
  const out = [];
  let buf = "";
  const flush = () => { if (buf) { out.push(document.createTextNode(buf)); buf = ""; } };
  let i = 0;
  while (i < s.length) {
    const ch = s[i];

    // Backslash escape for ASCII punctuation.
    if (ch === "\\" && i + 1 < s.length && /[\\`*_{}[\]()#+\-.!~|>]/.test(s[i + 1])) {
      buf += s[i + 1];
      i += 2;
      continue;
    }

    // Inline code span.
    if (ch === "`") {
      let n = 1;
      while (s[i + n] === "`") n++;
      const end = s.indexOf("`".repeat(n), i + n);
      if (end >= 0) {
        flush();
        let inner = s.slice(i + n, end);
        if (inner.length >= 2 && inner.startsWith(" ") && inner.endsWith(" ") && /\S/.test(inner)) {
          inner = inner.slice(1, -1);
        }
        out.push(h("code", { text: inner }));
        i = end + n;
        continue;
      }
    }

    // Link: [label](url).
    if (ch === "[" && !inLink) {
      const link = mdParseLink(s, i);
      const ref = link && orbRef(link.href);
      if (ref) {
        flush();
        out.push(refPill(ref, link.label.trim(), env));
        i = link.end;
        continue;
      }
      if (link && MD_SAFE_URL.test(link.href)) {
        flush();
        out.push(h("a", { href: link.href, tip: link.href }, mdInline(link.label, env, true)));
        i = link.end;
        continue;
      }
    }

    // Bold + italic, bold, italic, strikethrough.
    if (ch === "*" || ch === "_" || ch === "~") {
      const prev = s[i - 1] || "";
      const wb = ch === "_";
      if (!wb || !/[A-Za-z0-9]/.test(prev)) {
        const delims = ch === "~" ? ["~~"] : [ch + ch + ch, ch + ch, ch];
        let matched = false;
        for (const d of delims) {
          if (!s.startsWith(d, i) || s.length <= i + d.length || /\s/.test(s[i + d.length])) continue;
          const close = mdFindClose(s, i + d.length, d, wb);
          if (close < 0) continue;
          flush();
          const inner = mdInline(s.slice(i + d.length, close), env, inLink);
          if (d === "~~") out.push(h("s", null, inner));
          else if (d.length === 3) out.push(h("strong", null, h("em", null, inner)));
          else if (d.length === 2) out.push(h("strong", null, inner));
          else out.push(h("em", null, inner));
          i = close + d.length;
          matched = true;
          break;
        }
        if (matched) continue;
      }
    }

    // Internal link: bare orb://goal/<id> or orb://post/<id>.
    if (!inLink && ch === "o" && s.startsWith("orb://", i)) {
      const m = /^orb:\/\/(?:goal|post)\/[A-Za-z0-9_.:-]{1,128}/.exec(s.slice(i));
      const ref = m && orbRef(m[0].replace(/[.,;:]+$/, ""));
      if (ref) {
        flush();
        out.push(refPill(ref, "", env));
        i += ("orb://" + ref.kind + "/" + ref.id).length;
        continue;
      }
    }

    // Autolink: bare http(s)://...
    if (!inLink && ch === "h" && (s.startsWith("https://", i) || s.startsWith("http://", i))) {
      const m = /^https?:\/\/[^\s<>]+/.exec(s.slice(i));
      if (m) {
        let url = m[0];
        while (/[.,;:!?'"\]]$/.test(url)) url = url.slice(0, -1);
        while (url.endsWith(")") && (url.match(/\(/g) || []).length < (url.match(/\)/g) || []).length) url = url.slice(0, -1);
        flush();
        out.push(h("a", { href: url, tip: url, text: url }));
        i += url.length;
        continue;
      }
    }

    // @mention (not preceded by email/word chars).
    if (ch === "@" && !/[A-Za-z0-9._%+-]/.test(s[i - 1] || "")) {
      const m = /^@[a-zA-Z0-9][\w-]{0,63}/.exec(s.slice(i));
      if (m) {
        flush();
        out.push(h("span", { class: "at", text: m[0] }));
        i += m[0].length;
        continue;
      }
    }

    buf += ch;
    i++;
  }
  flush();
  return out;
}

// ---- Plugin widgets: orb-bridge/1 (docs/plugins/ui-contract.md §3) ----
//
// Widget frames are served from orbd's loopback origin without
// allow-same-origin, so they reach the shell only by message. The shell
// answers only a frame it made, and runs actions as that frame's widget.

const BRIDGE = "orb-bridge/1";
const widgetFrames = new Set();
const WIDGET_COLORS = ["--canvas", "--card", "--text", "--muted", "--faint", "--border", "--accent", "--accent-text",
  "--success", "--danger", "--warning", "--info"];

function widgetVars() {
  const css = getComputedStyle(document.documentElement);
  const out = {
    "--font-text": css.getPropertyValue("--font-ui").trim(),
    "--font-display": css.getPropertyValue("--font-display").trim(),
    "--font-mono": css.getPropertyValue("--font-mono").trim(),
    "--radius-card": css.getPropertyValue("--r-card").trim(),
    "--radius-control": css.getPropertyValue("--r-control").trim(),
  };
  for (const k of WIDGET_COLORS) out[k] = css.getPropertyValue(k).trim();
  return out;
}

function widgetPost(w, m) {
  if (w.frame.contentWindow) w.frame.contentWindow.postMessage({ bridge: BRIDGE, ...m }, "*");
}

// widgetTheme tells every widget the shell's theme changed.
function widgetTheme() {
  const dark = document.documentElement.dataset.theme === "dark";
  for (const w of widgetFrames) if (w.frame.isConnected) widgetPost(w, { type: "theme", dark, vars: widgetVars() });
}

if (typeof window !== "undefined" && window.addEventListener) window.addEventListener("message", async (e) => {
  let w = null;
  for (const f of widgetFrames) {
    if (!f.frame.isConnected) { widgetFrames.delete(f); continue; }
    if (f.frame.contentWindow === e.source) w = f;
  }
  const m = e.data;
  if (!w || !m || typeof m !== "object" || m.bridge !== BRIDGE) return;
  switch (m.type) {
    case "ready":
      widgetPost(w, { type: "init", props: w.props, lang: document.documentElement.lang || "en", plugin: w.plugin,
        view: w.name, settings: {}, theme: { dark: document.documentElement.dataset.theme === "dark", vars: widgetVars() } });
      break;
    case "resize": {
      const hgt = Number(m.height);
      if (Number.isFinite(hgt)) w.frame.style.height = Math.min(2000, Math.max(100, Math.round(hgt))) + "px";
      break;
    }
    case "call":
      try {
        const value = await w.act(w.plugin, w.name, m.action && typeof m.action === "object" ? m.action : {});
        widgetPost(w, { type: "result", id: m.id, ok: true, value: value === undefined ? null : value });
      } catch (err) {
        widgetPost(w, { type: "result", id: m.id, ok: false, error: String((err && err.message) || err) });
      }
      break;
    case "open":
      if (typeof m.path === "string") w.act(w.plugin, w.name, { kind: "open", path: m.path }).catch(() => {});
      break;
  }
});
