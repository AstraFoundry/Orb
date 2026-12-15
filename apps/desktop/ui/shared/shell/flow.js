// A goal's workflow canvas and a branch agent's session page.
//
// The canvas draws how Orb dispatched the goal: Orb on the left, each branch
// one column right of the latest branch it flows from (its parent and the
// branches it depends on), lines carrying the work between them, and each
// branch's agent and latest state. Clicking a branch whose agent has a
// session opens that session read-only: what Orb asked, the agent's plan,
// and its turn as it streams, the present at the bottom and earlier turns
// above it. The user watches agents here; they still talk only to Orb.
"use strict";

// Canvas nodes already drawn in this window, keyed goal:branch, so only new
// branches spring in as Orb adds them.
const shownNodes = new Set();

const settled = (s) => s === "done" || s === "failed" || s === "cancelled";

// flowsFrom lists the branches t flows from: those it depends on, then its
// parent, each once and only if the goal has it.
function flowsFrom(t, byId) {
  const out = [];
  for (const id of [...(t.dependsOn || []), t.parentId]) {
    if (id && byId.has(id) && !out.includes(id)) out.push(id);
  }
  return out;
}

// flowColumns places each branch one column right of the latest branch it
// flows from; branches that flow from none start beside Orb. Each column is
// ordered by where its branches come from, which keeps the lines short.
function flowColumns(tasks) {
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const col = new Map();
  const visiting = new Set();
  const colOf = (t) => {
    if (col.has(t.id)) return col.get(t.id);
    if (visiting.has(t.id)) return 0; // a cycle the backend let through
    visiting.add(t.id);
    const from = flowsFrom(t, byId);
    const c = from.length ? 1 + Math.max(...from.map((id) => colOf(byId.get(id)))) : 0;
    visiting.delete(t.id);
    col.set(t.id, c);
    return c;
  };
  const cols = [];
  for (const t of tasks) (cols[colOf(t)] ||= []).push(t);
  const rank = new Map();
  for (let c = 0; c < cols.length; c++) {
    const list = cols[c] || (cols[c] = []);
    if (c > 0) {
      const key = (t) => {
        const from = flowsFrom(t, byId);
        return from.reduce((sum, id) => sum + rank.get(id), 0) / from.length;
      };
      list.sort((a, b) => key(a) - key(b));
    }
    list.forEach((t, i) => rank.set(t.id, i - (list.length - 1) / 2));
  }
  return { cols, byId };
}

// edgeState says what a line into a branch carries: work flowing into it
// now, work it finished, work it still waits for, or nothing.
function edgeState(to) {
  switch (to) {
    case "running": case "needs-you": return "live";
    case "done": return "done";
    case "failed": return "failed";
    case "cancelled": return "off";
  }
  return "wait";
}

// agentMark is an agent's LobeHub mark: trusted vendored SVG source from Go.
function agentMark(a, size) {
  const el = h("span", { class: "mark" + (a?.color ? " color" : ""), style: size ? { "--mark": size + "px" } : null });
  if (a?.mark) el.innerHTML = a.mark;
  else el.append(icon("terminal"));
  return el;
}

function branchLine(t) {
  // Go words the line: why a queued branch waits, else its outcome or activity.
  return t.line ?? (settled(t.status) && t.outcome ? t.outcome : t.activity);
}

// The strip's parts, in DeepSeek Harness Timeline's order (done, active,
// pending, blocked), each worded as the tree words that status.
const PACE = { done: "task.done", running: "task.running", waiting: "pace.waiting", failed: "task.failed" };

// pace is the progress strip over the tree: the branches by where they stand,
// one segment per state as Timeline's segmented bar (Progress.tsx), and,
// while a branch runs, how long the open ones may still take. Go words the
// estimate and what it rests on (goal.Pace); Orb leaves it out when it has
// nothing to go on.
function pace(p) {
  const parts = Object.keys(PACE).filter((k) => p[k] > 0);
  const label = parts.map((k) => T(PACE[k]) + " " + p[k]).join(" · ");
  return h("div", { class: "pace" },
    h("div", { class: "bar", role: "img", "aria-label": label, tip: label },
      parts.map((k) => h("span", { class: k, style: { "flex-grow": String(p[k]) } }))),
    p.left ? h("span", { class: "left", tip: p.leftTip, text: p.left }) : null);
}

// workflow draws the goal's canvas, or that Orb is still planning it.
function workflow(row) {
  const list = row.tasks || [];
  const box = h("div", { class: "branches" }, h("h4", null, T("workflow"), row.progress ? h("span", { class: "n", text: row.progress }) : null));
  if (row.pace && list.length) box.append(pace(row.pace));
  if (!list.length) {
    box.append(h("div", { class: "planning" }, h("i", { class: "status running" }), h("span", { text: T("planning") })));
    return box;
  }
  const { cols, byId } = flowColumns(list);
  const nodes = new Map();
  const orb = h("div", { class: "flow-orb" }, h("span", { class: "avatar orb" }), h("span", { text: T("orb") }));
  const edges = h("svg:svg", { class: "flow-edges", "aria-hidden": "true" });
  const lane = h("div", { class: "flow-lane" }, edges,
    h("div", { class: "flow-col" }, orb),
    cols.map((c, i) => h("div", { class: "flow-col" }, c.map((t) => {
      const n = flowNode(row, t, i);
      nodes.set(t.id, n);
      return n;
    }))));
  box.append(h("div", { class: "flow scroll" }, lane));
  const draw = () => drawEdges(lane, edges, list, byId, nodes, orb);
  requestAnimationFrame(draw);
  new ResizeObserver(draw).observe(lane);
  return box;
}

function flowNode(row, t, col) {
  const a = S.ctx.agents?.[t.agentId];
  const key = row.id + ":" + t.id;
  const enter = !shownNodes.has(key);
  shownNodes.add(key);
  const opens = !!t.sessionId;
  const name = a?.name || (t.agentId ? t.agentId : T("unassigned"));
  const line = branchLine(t);
  return h(opens ? "button" : "div", {
    class: "flow-node " + t.status + (enter ? " enter" : "") + (t.agentId ? "" : " unassigned"),
    style: { "--i": String(col) },
    "data-task": t.id,
    "aria-label": opens ? T("openSession").replace("%s", name) + " · " + t.title : null,
    onclick: opens ? () => openAgent(row, t) : null,
  },
    h("div", { class: "who" }, t.agentId ? agentMark(a) : h("span", { class: "mark none" }), h("span", { class: "name", text: name }),
      opens ? h("span", { class: "go" }, icon("chevron-right")) : null),
    h("div", { class: "t", text: t.title }),
    line ? h("div", { class: "a", text: line }) : null,
    h("div", { class: "foot" }, h("i", { class: "status " + t.status }), h("span", { text: T("task." + t.status) }),
      t.left ? h("span", { class: "left", tip: t.leftTip, text: t.left }) : null,
      t.attempt ? h("span", { class: "try", text: t.attempt }) : null));
}

// drawEdges lays the lines between the nodes where the browser placed them.
// Layout offsets ignore the nodes' entrance transforms, so lines are drawn
// where the nodes come to rest.
function drawEdges(lane, svg, list, byId, nodes, orb) {
  if (!lane.isConnected) return;
  const box = (el) => ({ x: el.offsetLeft, y: el.offsetTop, w: el.offsetWidth, h: el.offsetHeight });
  svg.setAttribute("width", String(lane.scrollWidth));
  svg.setAttribute("height", String(lane.scrollHeight));
  const kids = [];
  for (const t of list) {
    const to = nodes.get(t.id);
    if (!to) continue;
    const b = box(to);
    const from = flowsFrom(t, byId);
    for (const id of from.length ? from : [null]) {
      const a = box(id ? nodes.get(id) : orb);
      const x1 = a.x + a.w, y1 = a.y + a.h / 2, x2 = b.x, y2 = b.y + b.h / 2;
      const dx = Math.max(14, (x2 - x1) / 2);
      const state = edgeState(t.status);
      kids.push(h("svg:path", { class: "edge " + state, d: `M${x1} ${y1} C${x1 + dx} ${y1} ${x2 - dx} ${y2} ${x2 - 3} ${y2}` }));
      kids.push(h("svg:circle", { class: "tip " + state, cx: x2 - 3, cy: y2, r: 2.5 }));
    }
  }
  svg.replaceChildren(...kids);
}

// ---- The agent's session page ----

let sessionSeq = 0;
let goalScroll = 0;

function openAgent(row, t) {
  goalScroll = $("stage").querySelector(".stage-scroll")?.scrollTop || 0;
  S.agent = { goalId: row.id, taskId: t.id, sessionId: t.sessionId, pinned: true };
  S.session = null;
  renderAgent();
  loadSession();
}

function closeAgent() {
  if (!S.agent) return;
  S.agent = null;
  S.session = null;
  renderStage();
  const scroll = $("stage").querySelector(".stage-scroll");
  if (scroll) scroll.scrollTop = goalScroll;
}

async function loadSession() {
  const a = S.agent;
  if (!a) return;
  const seq = ++sessionSeq;
  try {
    const s = await call("GetSession", a.sessionId);
    if (seq !== sessionSeq || S.agent !== a) return;
    S.session = s;
  } catch {
    if (seq !== sessionSeq || S.agent !== a) return;
    S.session = { id: a.sessionId, entries: [], missing: true };
  }
  renderAgent();
}

// agentTask is the branch the page is about, as the goal list has it now.
function agentTask() {
  const row = S.feed.goals.find((g) => g.id === S.agent?.goalId);
  return { row, task: row?.tasks?.find((t) => t.id === S.agent.taskId) };
}

// renderAgent draws the page, or brings the page already shown up to date
// in place so reading, selection and scroll survive streaming.
function renderAgent() {
  const a = S.agent;
  const stage = $("stage");
  let page = stage.querySelector(".agent-page");
  if (!page || page.dataset.session !== a.sessionId) {
    const scroll = h("div", { class: "stage-scroll scroll" },
      h("article", { class: "doc agent-doc" }, h("div", { class: "tl past" }), h("div", { class: "tl now" }), h("div", { class: "tail" })));
    scroll.addEventListener("scroll", () => {
      if (S.agent === a) a.pinned = scroll.scrollTop + scroll.clientHeight >= scroll.scrollHeight - 24;
    }, { passive: true });
    page = h("div", { class: "agent-page", "data-session": a.sessionId }, h("header", { class: "agent-bar" }), scroll);
    stage.replaceChildren(page);
  }
  const { row, task } = agentTask();
  const s = S.session;
  const agentId = s?.agentId || task?.agentId;
  const info = S.ctx.agents?.[agentId];
  page.querySelector(".agent-bar").replaceChildren(
    h("span", { class: "back" }, h("button", { class: "ghost", tip: T("back"), "aria-label": T("back"), onclick: closeAgent }, icon("arrow-left")), keys("⌘", "[")),
    agentMark(info, 22),
    h("div", { class: "who" },
      h("div", { class: "title", text: task?.title || s?.title || "" }),
      h("div", { class: "sub" }, h("span", { text: info?.name || agentId || "" }),
        row ? h("button", { class: "goal", onclick: closeAgent }, icon("target"), h("span", { text: row.headline })) : null)),
    task ? h("span", { class: "pill" }, h("i", { class: "status " + task.status }), h("span", { text: T("task." + task.status) }),
      task.attempt ? h("span", { class: "try", text: task.attempt }) : null) : null);

  const scroll = page.querySelector(".stage-scroll");
  const doc = page.querySelector(".agent-doc");
  const past = doc.querySelector(".tl.past"), now = doc.querySelector(".tl.now"), tail = doc.querySelector(".tail");
  if (!s) { tail.replaceChildren(); return; }
  const entries = s.entries || [];
  // The present is the latest turn: from Orb's latest instruction on.
  let cut = -1;
  for (let i = entries.length - 1; i >= 0; i--) if (entries[i].kind === "user") { cut = i; break; }
  if (cut < 0) cut = 0;
  const items = (list) => list.map((e) => ({ key: "e" + e.seq, sig: JSON.stringify(e) + openSig(e), draw: () => entry(e, s) }));
  const present = items(entries.slice(cut));
  if (s.plan?.length) present.splice(entries[cut]?.kind === "user" ? 1 : 0, 0, { key: "plan", sig: JSON.stringify(s.plan), draw: () => plan(s.plan) });
  sync(past, items(entries.slice(0, cut)));
  sync(now, present);
  past.hidden = cut === 0;

  const working = s.status === "working" || s.status === "starting";
  const busyTool = entries.some((e) => e.kind === "tool" && (e.tool?.status === "in_progress" || e.tool?.status === "pending"));
  tail.replaceChildren(...[
    working && s.activity && !busyTool ? h("div", { class: "e-now" }, h("i", { class: "status running" }), h("span", { text: s.activity })) : null,
    s.status === "failed" && s.problem ? h("div", { class: "alert", "data-type": "danger" }, icon("circle-alert"), h("div", { text: s.problem })) : null,
    !entries.length ? h("div", { class: "empty", text: T("noActivity") }) : null,
  ].filter(Boolean));
  if (a.pinned) scroll.scrollTop = scroll.scrollHeight;
}

// sync brings parent's children to items, keyed, redrawing only those whose
// signature changed and leaving the rest where they are.
function sync(parent, items) {
  const old = parent._kids || new Map();
  const next = new Map();
  items.forEach((it, i) => {
    const prev = old.get(it.key);
    const el = prev && prev.sig === it.sig ? prev.el : it.draw();
    next.set(it.key, { sig: it.sig, el });
    const at = parent.children[i];
    if (at !== el) parent.insertBefore(el, at || null);
  });
  while (parent.children.length > items.length) parent.lastElementChild.remove();
  parent._kids = next;
}

// The entries a user expanded, by key.
const opened = new Set();
const openSig = (e) => (opened.has("e" + e.seq) ? "+" : "") + [...opened].filter((k) => k.startsWith("e" + e.seq + "/")).join();

function toggle(key) {
  if (opened.has(key)) opened.delete(key);
  else opened.add(key);
  renderAgent();
}

function entry(e, s) {
  const key = "e" + e.seq;
  switch (e.kind) {
    case "user": {
      const long = (e.text || "").length > 420 || (e.text || "").split("\n").length > 7;
      const open = opened.has(key);
      return h("div", { class: "e-user" },
        h("div", { class: "by" }, h("span", { class: "avatar orb" }), h("span", { text: e.by === "you" ? T("you") : T("orbAsked") })),
        h("div", { class: "q" + (long && !open ? " clamp" : ""), text: e.text }),
        long ? h("button", { class: "link", onclick: () => toggle(key) }, T(open ? "showLess" : "showAll")) : null);
    }
    case "agent":
      return h("div", { class: "e-agent" }, markdown(e.text, env()));
    case "thought": {
      const open = opened.has(key);
      return h("div", { class: "e-thought" },
        h(e.text ? "button" : "span", { class: "label", onclick: e.text ? () => toggle(key) : null },
          icon("brain"), h("span", { text: T("thought") }), e.text ? icon(open ? "chevron-down" : "chevron-right") : null),
        e.text ? h("div", { class: "text" + (open ? "" : " clamp"), text: e.text }) : null);
    }
    case "tool":
      return e.tool ? tool(key, e.tool) : h("div");
    case "permission":
      return permission(e, s);
    case "status": {
      const label = e.text === "end_turn" ? T("turnEnded") : e.text === "cancelled" ? T("task.cancelled") : e.text;
      if (!label || label.startsWith("title:")) return h("div", { hidden: true });
      return h("div", { class: "e-status" }, h("span", { text: label }));
    }
  }
  return h("div", { hidden: true });
}

const TOOL_ICON = { read: "file-text", edit: "pencil", delete: "x", move: "file", search: "search", execute: "terminal", think: "brain", fetch: "globe" };

function tool(key, t) {
  const open = opened.has(key);
  const busy = t.status === "in_progress" || t.status === "pending";
  // The row opens the call's output; each changed file opens its own diff.
  const more = !!t.output;
  const state = busy ? h("i", { class: "status running" })
    : t.status === "failed" ? h("span", { class: "bad" }, icon("x"))
    : h("span", { class: "ok" }, icon("check"));
  const head = h(more ? "button" : "div", { class: "head", onclick: more ? () => toggle(key) : null },
    icon(TOOL_ICON[t.kind] || "sparkles"), h("span", { class: "title", text: t.title }), state,
    more ? icon(open ? "chevron-down" : "chevron-right") : null);
  const box = h("div", { class: "e-tool" + (busy ? " busy" : "") + (t.status === "failed" ? " failed" : "") }, head);
  if (t.diffs?.length) {
    box.append(h("div", { class: "files" }, t.diffs.map((d, i) => {
      const lines = diffLines(d.old || "", d.new || "");
      const add = lines.filter((l) => l[0] === "+").length, del = lines.filter((l) => l[0] === "-").length;
      const fk = key + "/" + i;
      const fopen = opened.has(fk);
      return h("div", { class: "file" },
        h("button", { class: "diff", onclick: () => toggle(fk) }, icon("file-diff"),
          h("span", { class: "path", text: d.path }), h("span", { class: "add", text: "+" + add }), h("span", { class: "del", text: "−" + del })),
        fopen ? h("pre", { class: "diffview" }, lines.map((l) => h("span", { class: l[0] === "+" ? "a" : l[0] === "-" ? "d" : "c", text: l + "\n" }))) : null);
    })));
  }
  if (open && t.output) box.append(h("pre", { class: "out", text: t.output }));
  return box;
}

function permission(e, s) {
  const p = e.permission || {};
  const waiting = !e.answer && s.status === "waiting";
  return h("div", { class: "e-perm" + (waiting ? " waiting" : "") }, icon("hand"),
    h("div", null,
      h("div", { class: "t", text: p.title || "" }),
      p.detail ? h("div", { class: "detail mono", text: p.detail }) : null,
      h("div", { class: "opts" },
        e.answer ? h("span", { class: "answer" }, icon("check"), h("span", { text: e.answer }))
          : waiting ? h("span", { class: "wait", text: T("permWaiting") }) : null)));
}

function plan(steps) {
  const done = steps.filter((p) => p.status === "completed").length;
  return h("div", { class: "e-plan" },
    h("div", { class: "head" }, icon("list-checks"), h("span", { text: T("plan") }), h("span", { class: "n", text: done + "/" + steps.length })),
    h("ol", null, steps.map((p) => h("li", { class: p.status }, h("i", { class: "box" }, p.status === "completed" ? icon("check") : null), h("span", { text: p.text })))));
}

// diffLines is a line diff of one edit: " " kept, "-" removed, "+" added.
// Large edits fall back to all removed, then all added.
function diffLines(a, b) {
  const x = a ? a.split("\n") : [], y = b ? b.split("\n") : [];
  if (x.length * y.length > 250000) return [...x.map((l) => "-" + l), ...y.map((l) => "+" + l)];
  const n = x.length, m = y.length;
  const L = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) L[i][j] = x[i] === y[j] ? L[i + 1][j + 1] + 1 : Math.max(L[i + 1][j], L[i][j + 1]);
  const out = [];
  let i = 0, j = 0;
  while (i < n && j < m) {
    if (x[i] === y[j]) { out.push(" " + x[i]); i++; j++; }
    else if (L[i + 1][j] >= L[i][j + 1]) out.push("-" + x[i++]);
    else out.push("+" + y[j++]);
  }
  while (i < n) out.push("-" + x[i++]);
  while (j < m) out.push("+" + y[j++]);
  return out;
}
