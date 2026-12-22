// The shell of Orb's two streams, each its own page of the window: the Feed
// of posts and the Goals. It shows the list of the section the window
// focuses beside the post or goal being read, its comments and the
// composer; the window's sidebar switches sections, never the shell. All
// data and every change go through the Go bridge (mygo.call("GoalsBridge.…"));
// Go pushes theme:sync, feed:focus, surface:update and context:sync.
"use strict";

const call = (method, ...args) => window.mygo.call("GoalsBridge." + method, ...args);

const S = {
  lang: "en",
  ctx: { branches: {} },
  mode: "goals",
  // view is each section's view (ADR 023): the Feed's inbox, activity or
  // archived; the Goals' all or archived. query is each section's search;
  // matches the keys it found, null while no search runs.
  view: { posts: "inbox", goals: "all" },
  query: { posts: "", goals: "" },
  matches: null,
  feed: { posts: [], goals: [], archived: [], decisions: [], projects: [], tags: [] },
  // seen is when the user last opened each post (its updatedAt then), so a
  // live card shows what changed since; prevSeen keeps the time before the
  // current visit for the stage's "since you last looked" line.
  seen: load("orb.feed.seen", {}),
  prevSeen: {},
  // views are the searches the user saved, per section.
  views: load("orb.feed.views", []),
  // collapsed are the project groups the user folded in the Goals list.
  collapsed: load("orb.goals.collapsed", {}),
  sel: null,
  // last is what each section had selected, to come back to.
  last: { posts: null, goals: null },
  detail: null,
  detailJSON: "",
  replyTo: "",
  quote: null,
  // drafts keeps what the user typed and has not sent, by post or goal and
  // by the thread it answers ("" for a new comment), so a draft stays where
  // it was written. replyBy is the thread each post or goal was answering.
  drafts: {},
  replyBy: {},
  // agent is the branch agent whose session the stage shows instead of its
  // goal ({goalId, taskId, sessionId, pinned}), session that session.
  agent: null,
  session: null,
};

// VIEWS are each section's views, in menu order (ADR 023).
const VIEWS = { posts: ["inbox", "activity", "archived"], goals: ["all","user_goal","assistant_tracking","completed","archived"] };
const VIEW_ICON = { inbox: "inbox", activity: "activity", archived: "archive", all: "target" };
const $ = (id) => document.getElementById(id);

// load and store keep small per-viewer conveniences (what was seen, saved
// views) in the web view's storage; they fall back quietly without it.
function load(key, fallback) {
  try {
    const v = JSON.parse(localStorage.getItem(key) || "null");
    return v ?? fallback;
  } catch {
    return fallback;
  }
}
function store(key, value) {
  try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* storage is a convenience */ }
}

function T(key, n) {
  if (key.startsWith("view.") && workLabels[key.slice(5)]) return W(key.slice(5));
  const dict = I18N[S.lang] || I18N.en;
  const s = dict[key] ?? I18N.en[key] ?? key;
  return n === undefined ? s : s.replace("%d", String(n)).replace("%s", String(n));
}

// keys is a shortcut hint, one Sunbeam keycap per key, shown only while ⌘ is
// held (body.cmd-held).
const keys = (...ks) => h("span", { class: "keys", "aria-hidden": "true" }, ks.map((k) => h("kbd", { class: "kbd", text: k })));

const same = (a, b) => !!a && !!b && a.kind === b.kind && a.id === b.id;

function since(iso) {
  const ms = Date.now() - new Date(iso).getTime();
  const m = Math.floor(ms / 60000);
  if (m < 1) return T("time.now");
  if (m < 60) return T("time.m", m);
  if (m < 1440) return T("time.h", Math.floor(m / 60));
  return T("time.d", Math.floor(m / 1440));
}

const stamp = (iso) => new Date(iso).toLocaleString(S.lang === "zh-Hans" ? "zh-CN" : "en-US", { dateStyle: "medium", timeStyle: "short" });

// ---- Tooltips and toasts ----

const Tip = {
  el: null, timer: 0, owner: null,
  at(x, y, text) {
    const el = this.el;
    el.textContent = text;
    el.classList.add("on");
    const r = el.getBoundingClientRect();
    el.style.left = Math.min(window.innerWidth - r.width - 8, Math.max(8, x + 12)) + "px";
    el.style.top = (y + 18 + r.height > window.innerHeight ? y - r.height - 10 : y + 18) + "px";
  },
  below(target) {
    const text = target.dataset.tip;
    if (!text) return;
    const el = this.el;
    el.textContent = text;
    el.classList.add("on");
    const t = target.getBoundingClientRect(), r = el.getBoundingClientRect();
    const left = Math.min(window.innerWidth - r.width - 8, Math.max(8, t.left + t.width / 2 - r.width / 2));
    const top = t.bottom + 6 + r.height > window.innerHeight ? t.top - r.height - 6 : t.bottom + 6;
    el.style.left = left + "px";
    el.style.top = top + "px";
  },
  hide() {
    clearTimeout(this.timer);
    this.owner = null;
    this.el.classList.remove("on");
  },
};

function bindTips() {
  Tip.el = $("tip");
  document.addEventListener("pointerover", (e) => {
    const target = e.target.closest?.("[data-tip]");
    if (target === Tip.owner) return;
    Tip.hide();
    if (!target) return;
    Tip.owner = target;
    Tip.timer = setTimeout(() => Tip.below(target), 380);
  });
  document.addEventListener("pointerdown", () => Tip.hide(), true);
  document.addEventListener("scroll", () => Tip.hide(), true);
  document.addEventListener("focusin", (e) => {
    const target = e.target.closest?.("[data-tip]");
    if (target && e.target.matches(":focus-visible")) { Tip.owner = target; Tip.below(target); }
  });
  document.addEventListener("focusout", () => Tip.hide());
}

let toastTimer = 0;
// toast shows text. undo is {label, run}; the toast stays long enough to use it.
function toast(text, kind, undo) {
  const el = $("toast");
  const kids = [h("i", { class: "dot " + (kind === "error" ? "warning" : "success") }), h("span", { text: String(text) })];
  if (undo) kids.push(h("button", { type: "button", class: "undo", onclick: (e) => { e.stopPropagation(); el.classList.remove("on"); undo.run(); } }, undo.label));
  el.replaceChildren(...kids);
  el.classList.add("on");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove("on"), undo ? 6000 : 2600);
}

function failed(err) {
  toast(String(err?.message || err).includes("not-delivered") ? T("notDelivered") : T("failed"), "error");
}

// ---- Evidence ----

// refs is a row of evidence pills, one for each piece of work a claim rests
// on: the branch that did it and the files it touched, in plain sight. A pill
// opens the goal the branch serves only from another page; on that goal's own
// page, where the branch is listed, it is a plain label.
function refs(list) {
  return h("span", { class: "refs" }, list.map((ref) => {
    const b = S.ctx.branches?.[ref.sessionId];
    const here = S.detail?.kind === "goal" && S.detail.id === b?.goalId;
    const paths = ref.filePaths || [];
    const files = paths.length > 1 ? paths[0] + " " + T("moreFiles", paths.length - 1) : paths[0] || "";
    const kids = [icon("git-branch"), h("span", { class: "title", text: b?.task || b?.goal || T("orb") }),
      files ? [h("span", { class: "sep", text: "·" }), h("span", { class: "files", text: files })] : null];
    if (!b || here) return h("span", { class: "ref" }, kids);
    return h("button", { class: "ref", onclick: () => call("SelectGoal", b.goalId).catch(failed) }, kids, icon("arrow-up-right"));
  }));
}

// ---- Data ----

async function loadContext() {
  S.ctx = await call("GetContext");
}

// treeSig is the open goal's task tree as the feed has it: its branches and
// the progress strip, whose estimates move with the clock, not the detail.
function treeSig() {
  const row = S.detail?.kind === "goal" ? find(S.detail) : null;
  return row ? JSON.stringify([row.pace, row.tasks]) : "";
}

async function loadFeed() {
  const tree = treeSig();
  const wasStale=S.feed.stale; S.feed = await call("Directory");if(wasStale!==S.feed.stale)S.detailJSON="";
  renderMaster();
  if (S.agent) renderAgent();
  const list = visible();
  if (S.sel && removed.has(S.sel.kind + ":" + S.sel.id) && !list.some((r) => same(r, S.sel))) {
    S.sel = null;
    S.detail = null;
  }
  if (!S.sel || !find(S.sel)) {
    if (S.sel && S.detail && same(S.sel, S.detail)) return loadDetail();
    if (list[0]) select(list[0], false);
    else { S.sel = null; S.detail = null; renderStage(); }
    return;
  }
  return loadDetail(tree !== treeSig());
}

function find(t) {
  if (t?.kind === "decision") return decisionRows().find((r) => same(r, t));
  return [...S.feed.posts, ...S.feed.goals, ...(S.feed.archived || [])].find((r) => same(r, t));
}

// decisionRows are the queue's questions as list rows.
const decisionRows = () => (S.feed.decisions || []).map((d) => ({ ...d, kind: "decision", id: d.key.replace(/^decision:/, ""), target: { kind: d.kind, id: d.id } }));

const projectOf = (id) => (S.feed.projects || []).find((p) => p.id === id);

let detailSeq = 0;
async function loadDetail(treeMoved) {
  const t = S.sel;
  if (!t) return;
  const row = find(t);
  const seq = ++detailSeq;
  if (t.kind === "decision") {
    S.detailJSON = "";
    S.detail = row ? { kind: "decision", id: row.id, decision: row } : null;
    renderStage();
    return;
  }
  if (row?.derived) {
    S.detailJSON = "";
    S.detail = { kind: "goal", id: row.id, headline: row.headline, status: row.status, document: { blocks: [] }, derived: true };
    renderStage();
    return;
  }
  try {
    const d = await call("GetDetail", t.kind, t.id);
    if (seq !== detailSeq || !same(S.sel, t)) return;
    const keep = S.detail && same(S.detail, t);
    const json = JSON.stringify(d);
    if (keep && json === S.detailJSON) {
      if (treeMoved) renderStage(true);
      return;
    }
    S.detail = d;
    S.detailJSON = json;
    renderStage(keep);
  } catch (err) {
    if(seq===detailSeq){if(!same(S.detail,t))S.detail=null;S.feed.stale=true;renderStage(true)}
  }
}

let refreshTimer = 0;
function refreshSoon() {
  clearTimeout(refreshTimer);
  refreshTimer = setTimeout(() => loadFeed().catch(() => {}), 120);
}

// hideRemoved leaves out the rows that just left list, "active" or
// "archived"; a deleted row left both.
function hideRemoved(rows, list = "active") {
  return (rows || []).filter((r) => {
    const gone = removed.get(r.kind + ":" + r.id);
    return gone !== list && gone !== "all";
  });
}

// inArchived reports whether the section shows its Archived filter.
const inArchived = () => !S.query[S.mode] && S.view[S.mode] === "archived";

// groups are the section's list as the user reads it, top to bottom: each
// {key, label, icon, note, rows}. visible() is their rows in that order, so
// j/k walk the list as drawn.
function groups() {
  const archived = (kind) => hideRemoved((S.feed.archived || []).filter((r) => r.kind === kind), "archived");
  const posts = S.mode === "posts";
  const out = [];
  const push = (key, label, rows, extra) => { if (rows.length) out.push({ key, label, rows, ...extra }); };
  if (S.query[S.mode]) {
    // A search looks through the whole section, every view at once.
    const hit = (r) => !S.matches || S.matches.has(targetKey(r));
    const pool = posts
      ? [...decisionRows(), ...hideRemoved(S.feed.posts), ...archived("post")]
      : [...hideRemoved(S.feed.goals), ...archived("goal")];
    push("results", T("results"), pool.filter(hit), { note: String(pool.filter(hit).length) });
    return out;
  }
  if (!posts) {
    if (S.view.goals === "archived") return [{ key: "archived", rows: archived("goal") }];
    return boardGroups(hideRemoved(S.feed.goals));
  }
  if (S.view.posts === "archived") return [{ key: "archived", rows: archived("post") }];
  const live = hideRemoved(S.feed.posts);
  if (S.view.posts === "activity") {
    return [{ key: "activity", rows: live.filter((p) => p.layer === "activity") }];
  }
  const questions = decisionRows().filter((r) => !removed.has(targetKey(r)));
  // A post blocking on its goal's question is that question: the queue
  // lists the question, and the post reads as a brief.
  const asking = new Set(questions.map((q) => q.goalId || (q.target.kind === "goal" ? q.target.id : "")).filter(Boolean));
  const blocking = (p) => p.layer === "now" && !asking.has(p.goalId);
  const now = [...questions, ...live.filter(blocking)];
  push("now", T("needsYou"), now, { note: String(now.length), tone: "warning" });
  const briefs = live.filter((p) => !blocking(p) && p.layer !== "activity");
  const unread = briefs.filter(isUnread).length;
  push("brief", T("briefs"), [...briefs.filter((p) => p.pinned), ...briefs.filter((p) => !p.pinned)],
    { note: unread ? T("unreadN", unread) : "" });
  return out;
}

// projectGroups files goals under their projects: projects with a goal
// that needs the user first, then the most recently active; goals in no
// project come last.
function projectGroups(goals) {
  const by = new Map();
  for (const g of goals) {
    const key = g.projectId || "";
    if (!by.has(key)) by.set(key, []);
    by.get(key).push(g);
  }
  const waiting = (rows) => rows.filter((g) => g.status === "needs-you").length;
  const latest = (rows) => Math.max(...rows.map((g) => Date.parse(g.updatedAt || 0)));
  const keys = [...by.keys()].sort((a, b) => {
    if (!a !== !b) return a ? -1 : 1;
    const wa = waiting(by.get(a)), wb = waiting(by.get(b));
    if (!wa !== !wb) return wa ? -1 : 1;
    return latest(by.get(b)) - latest(by.get(a));
  });
  return keys.map((key) => {
    const rows = by.get(key);
    const p = projectOf(key);
    const parts = [];
    const w = waiting(rows), running = rows.filter((g) => g.status === "active").length;
    if (w) parts.push(T("needYouN", w));
    if (running) parts.push(T("inProgressN", running));
    const folded = !!S.collapsed[key || "-"];
    return { key: "project:" + key, fold: key || "-", folded, label: p?.name || T("noProject"), project: p || null, note: parts.join(" · "), rows, tone: w ? "warning" : "" };
  });
}

// visible is the rows the user can reach: a folded project's goals are
// out of the way until it opens.
function visible() {
  return groups().flatMap((g) => (g.folded ? [] : g.rows));
}

function toggleGroup(fold) {
  if (S.collapsed[fold]) delete S.collapsed[fold];
  else S.collapsed[fold] = true;
  store("orb.goals.collapsed", S.collapsed);
  renderMaster();
}

const isUnread = (r) => r.kind === "post" && !!r.updatedAt && (!S.seen[targetKey(r)] || Date.parse(r.updatedAt) > Date.parse(S.seen[targetKey(r)]));

// markSeen remembers the user opened a post as it is now.
function markSeen(r) {
  if (!r || r.kind !== "post" || !r.updatedAt) return;
  const key = targetKey(r);
  if (S.seen[key] === r.updatedAt) return;
  S.prevSeen[key] = S.seen[key] || "";
  S.seen[key] = r.updatedAt;
  const keys = Object.keys(S.seen);
  if (keys.length > 400) for (const k of keys.slice(0, keys.length - 400)) delete S.seen[k];
  store("orb.feed.seen", S.seen);
}

// ---- Drafts ----

const targetKey = (t) => (t ? t.kind + ":" + t.id : "");
const draftKey = (t, thread) => targetKey(t) + "|" + (thread || (S.card?.goal===t.id ? "card/"+S.card.id : ""));
const draftOf = (t, thread) => S.drafts[draftKey(t, thread)] || "";

function setDraft(t, thread, text) {
  const k = draftKey(t, thread);
  if (text.trim()) S.drafts[k] = text;
  else delete S.drafts[k];
}

const hasDrafts = (t) => Object.keys(S.drafts).some((k) => k.startsWith(targetKey(t) + "|"));

// markDraft shows or hides the Draft mark on a list row.
function markDraft(t) {
  const row = $("list").querySelector(`[data-key="${CSS.escape(targetKey(t))}"] .foot`);
  if (!row) return;
  const mark = row.querySelector(".draft");
  if (hasDrafts(t) && !mark) row.prepend(h("span", { class: "draft", text: T("draft") }));
  if (!hasDrafts(t) && mark) mark.remove();
}

// answer moves the composer to a thread ("" for a new comment); the draft
// of the thread left stays with it.
function answer(thread) {
  S.card=null;
  S.replyTo = thread || "";
  S.quote = null;
  if (S.sel) S.replyBy[targetKey(S.sel)] = S.replyTo;
  renderStage(true);
  focusInput();
}

function select(row, scroll = true) {
  const t = { kind: row.kind, id: row.id };
  if (!same(S.sel, t)) {
    S.card=null;S.agent = null;
    S.session = null;
    // Come back to the thread this post or goal was answering, if a draft
    // waits there.
    const thread = S.replyBy[targetKey(t)] || "";
    S.replyTo = draftOf(t, thread) ? thread : "";
    S.quote = null;
  }
  S.sel = t;
  S.last[S.mode] = t;
  report();
  markSeen(row);
  for (const el of $("list").querySelectorAll(".row")) {
    el.setAttribute("aria-selected", el.dataset.key === t.kind + ":" + t.id);
    if (el.dataset.key === t.kind + ":" + t.id) el.classList.remove("unread");
  }
  if (scroll) $("list").querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  loadDetail();
}

// focusTarget shows the section the window focuses, "post" for the Feed or
// "goal" for the Goals, and the post or goal it names; naming none, the
// section comes back to what it had selected.
function focusTarget(t) {
  if (!t?.kind) return;
  const mode = t.kind === "goal" ? "goals" : "posts";
  const switched = mode !== S.mode;
  S.mode = mode;
  if (t.id) {
    S.card=null;
    if (S.agent && S.agent.goalId !== t.id) { S.agent = null; S.session = null; }
    S.view = { posts: "inbox", goals: "all" };
    S.query = { posts: "", goals: "" };
    S.matches = null;
    S.sel = { kind: t.kind, id: t.id };
  } else if (switched) {
    S.sel = S.last[mode];
  } else {
    return;
  }
  if (switched) { S.detail = null; S.detailJSON = ""; }
  renderMaster();
  const row = S.sel && find(S.sel);
  if (row) select(row);
  else if (visible()[0]) select(visible()[0], false);
  else { S.sel = null; renderStage(); }
}

// ---- Master list ----

// report tells Orb what the shell shows, so it sees the page as the user
// does: the post or goal selected and the Feed's filter.
function report() {
  const kind = S.sel?.kind === "decision" ? "" : S.sel?.kind || "";
  call("ReportView", kind, kind ? S.sel.id : "", S.view[S.mode], S.query[S.mode]).catch(() => {});
}

function renderMaster() {
  // A row on its way out keeps its element until the motion ends; takeAway
  // renders the list then.
  if (leaving) return;
  const posts = S.mode === "posts";
  $("master").setAttribute("aria-label", T(posts ? "feed" : "goals"));
  renderHead();
  const list = groups();
  const kids = [];
  const headed = list.length > 1 || list.some((g) => g.project !== undefined || g.key === "now" || g.key === "results");
  for (const g of list) {
    if (headed) kids.push(groupHead(g));
    if (g.folded) continue;
    for (const r of g.rows) kids.push(r.kind === "goal" ? goalRow(r) : r.kind === "decision" ? decisionRow(r) : postRow(r));
  }
  const moved = measure();
  $("list").replaceChildren(...(kids.length ? kids : [h("div", { class: "empty", text: emptyText() })]));
  settle(moved);
}

// measure and settle animate rows that changed place (a pin, a new rank,
// a project folding): each row starts where it was and springs to where it
// is now, so the eye follows it instead of losing it (FLIP).
function measure() {
  const at = new Map();
  for (const el of $("list").querySelectorAll(".row[data-key], .group-h[data-key]")) at.set(el.dataset.key, el.getBoundingClientRect().top);
  return at;
}

function settle(was) {
  if (!was.size || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  for (const el of $("list").querySelectorAll(".row[data-key], .group-h[data-key]")) {
    const before = was.get(el.dataset.key);
    if (before === undefined) continue;
    const dy = before - el.getBoundingClientRect().top;
    if (Math.abs(dy) < 1) continue;
    el.animate([{ transform: `translateY(${dy}px)` }, { transform: "translateY(0)" }],
      { duration: 460, easing: "cubic-bezier(0.34, 1.32, 0.64, 1)" });
  }
}

function emptyText() {
  if (S.query[S.mode]) return T("noMatches");
  if (S.mode === "goals") return T(inArchived() ? "noneHere" : "noGoals");
  return T(S.view.posts === "inbox" ? "allClear" : "noneHere");
}

// groupHead names a group: a project with its mark and how its goals
// stand, or a layer of the Feed with its count.
function groupHead(g) {
  const mark = g.project !== undefined ? projectMark(g.project) : null;
  const kids = [mark, g.tone && !mark ? h("i", { class: "dot " + g.tone }) : null,
    h("span", { class: "label", text: g.label || "" }),
    g.note ? h("span", { class: "note", text: g.note }) : null];
  if (g.fold === undefined) return h("div", { class: "group-h" + (g.tone ? " " + g.tone : ""), role: "presentation", "data-key": "head:" + g.key }, kids);
  // A project's head folds its goals away; folded, it still says how they stand.
  return h("button", {
    class: "group-h fold" + (g.tone ? " " + g.tone : "") + (g.folded ? " folded" : ""), "data-key": "head:" + g.key,
    "aria-expanded": String(!g.folded), tip: T(g.folded ? "expandProject" : "collapseProject"),
    onclick: () => toggleGroup(g.fold),
  }, h("span", { class: "chev" }, icon("chevron-right")), kids);
}

// projectMark is a project's icon, the image Orb found for it; without one,
// a quiet folder.
function projectMark(p, size) {
  const cls = "pmark" + (size === "s" ? " s" : "");
  if (p?.icon) return h("img", { class: cls, src: p.icon, alt: "", draggable: "false" });
  // No image marks it: the glyph and color the superagent chose (ADR 024).
  if (p?.glyph && ICONS[p.glyph] && /^#[0-9a-f]{6}$/i.test(p.color || "")) {
    return h("span", { class: cls + " glyph" + (lightColor(p.color) ? " light" : ""), style: { background: p.color } }, icon(p.glyph));
  }
  return h("span", { class: cls + " none" }, icon("folder"));
}

// lightColor reports whether ink, not white, reads on a project's color.
function lightColor(hex) {
  const n = parseInt(hex.slice(1), 16);
  return 0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255) > 165;
}

// renderHead draws the section's search field and its view menu.
function renderHead() {
  const head = $("filters");
  const mode = S.mode;
  let input = head.querySelector("input.search-field");
  if (!input) {
    input = h("input", {
      class: "search-field", type: "search", spellcheck: "false", autocomplete: "off",
      oninput: (e) => setQuery(e.target.value),
      onkeydown: (e) => {
        if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); if (input.value) setQuery(""); input.blur(); }
        if (e.key === "Enter" || e.key === "ArrowDown") { e.preventDefault(); input.blur(); const first = visible()[0]; if (first) select(first); }
      },
    });
    head.replaceChildren(
      h("label", { class: "search" }, icon("search"), input, keys("⌘", "K")),
      h("div", { class: "view-row" }));
  }
  input.placeholder = T("searchHint");
  input.setAttribute("aria-label", T("search"));
  if (document.activeElement !== input && input.value !== S.query[mode]) input.value = S.query[mode];
  const saved = savedView();
  const label = saved ? saved.name : T("view." + S.view[mode]);
  const viewBtn = h("button", { class: "view-btn", "aria-haspopup": "menu", onclick: (e) => openViews(e.currentTarget) },
    icon(saved ? "bookmark" : VIEW_ICON[S.view[mode]] || "list-checks"), h("span", { text: S.query[mode] && !saved ? T("results") : label }), icon("chevron-down"));
  const tools = [];
  if (S.query[mode] && !saved) {
    tools.push(h("button", { class: "ghost", tip: T("saveView"), "aria-label": T("saveView"), onclick: saveView }, icon("bookmark")));
  }
  if(mode==="goals") tools.push(workButton("new",startGoal));
  head.querySelector(".view-row").replaceChildren(viewBtn, h("span", { class: "spacer" }), ...tools);
}

// savedView is the saved view whose search is the one shown, if any.
const savedView = () => S.query[S.mode] && S.views.find((v) => v.section === S.mode && v.query === S.query[S.mode]);

// openViews opens the view menu: the section's views, then the user's
// saved searches, and removing the one shown.
function openViews(owner) {
  const r = owner.getBoundingClientRect();
  const mode = S.mode;
  const current = !S.query[mode] ? S.view[mode] : "";
  const built = VIEWS[mode].map((v) => ({ icon: v === current ? "check" : VIEW_ICON[v], label: T("view." + v), run: () => pickView(v) }));
  const mine = S.views.filter((v) => v.section === mode).map((v) => ({
    icon: S.query[mode] === v.query ? "check" : "bookmark", label: v.name, run: () => setQuery(v.query, true),
  }));
  const saved = savedView();
  const remove = saved ? [{ icon: "x", label: T("removeView"), run: () => removeView(saved) }] : [];
  Menu.open(r.left, r.bottom + 4, [built, mine, remove].filter((g) => g.length), owner);
}

function pickView(v) {
  S.view[S.mode] = v;
  setQuery("", true);
}

function saveView() {
  const q = S.query[S.mode].trim();
  if (!q || savedView()) return;
  S.views.push({ section: S.mode, name: q, query: q });
  store("orb.feed.views", S.views);
  renderHead();
  toast(T("viewSaved"));
}

function removeView(v) {
  S.views = S.views.filter((x) => x !== v);
  store("orb.feed.views", S.views);
  renderHead();
}

// setQuery searches the section; Go matches words and facets (ADR 023).
let searchSeq = 0;
let searchTimer = 0;
function setQuery(q, now) {
  S.query[S.mode] = q;
  clearTimeout(searchTimer);
  const run = async () => {
    const seq = ++searchSeq;
    const text = S.query[S.mode].trim();
    if (!text) S.matches = null;
    else {
      const keys = await call("Search", text).catch(() => null);
      if (seq !== searchSeq) return;
      S.matches = keys ? new Set(keys) : null;
    }
    report();
    renderMaster();
    const list = visible();
    if (list.some((r) => same(r, S.sel))) return;
    if (list[0]) select(list[0], false);
    else { S.sel = null; S.detail = null; S.detailJSON = ""; renderStage(); }
  };
  if (now) {
    const input = $("filters").querySelector("input.search-field");
    if (input) input.value = q;
    run();
  } else searchTimer = setTimeout(run, 140);
}

function focusSearch() {
  const input = $("filters").querySelector("input.search-field");
  if (!input) return;
  input.focus();
  input.select();
}

function rowShell(r, kids) {
  return h("div", {
    class: "row" + (r.muted ? " muted" : "") + (r.kind === "decision" ? " decision-row" : "") + (isUnread(r) && !same(r, S.sel) ? " unread" : ""), role: "option", tabindex: "-1",
    "data-key": r.kind + ":" + r.id, "data-rank": r.rank || null, "data-status": r.kind === "goal" ? r.status : null,
    "aria-selected": same(r, S.sel), onclick: () => select(r, false),
  }, kids);
}

const KIND_ICON = { deliverable: "package", brief: "file-text", watch: "eye", idea: "lightbulb" };

function postRow(r) {
  const tools = r.archived ? null : h("span", { class: "tools" },
    h("button", { class: "ghost", tip: T(r.pinned ? "unpin" : "pin"), "aria-label": T(r.pinned ? "unpin" : "pin"), onclick: (e) => { e.stopPropagation(); setDelivery(r.id, !r.pinned, r.muted); } }, icon(r.pinned ? "pin-off" : "pin")),
    h("button", { class: "ghost", tip: T(r.muted ? "unmute" : "mute"), "aria-label": T(r.muted ? "unmute" : "mute"), onclick: (e) => { e.stopPropagation(); setDelivery(r.id, r.pinned, !r.muted); } }, icon(r.muted ? "bell" : "bell-off")));
  return rowShell(r, [
    h("div", { class: "top" }, icon(KIND_ICON[r.postKind] || "file-text"), T("kind." + (r.postKind || "brief")),
      r.pinned ? icon("pin") : null,
      h("span", { class: "time", tip: stamp(r.updatedAt), text: since(r.updatedAt) })),
    h("h3", { text: r.headline }),
    r.why ? h("div", { class: "why", text: r.why }) : null,
    h("div", { class: "foot" },
      hasDrafts(r) ? h("span", { class: "draft", text: T("draft") }) : null,
      r.goalTitle ? h("span", { class: "goal" }, r.projectId ? projectMark(projectOf(r.projectId), "s") : icon("target"), h("span", { text: r.goalTitle })) : null,
      r.comments ? h("span", { class: "count", tip: T("commentsN", r.comments) }, icon("message-circle"), String(r.comments)) : null,
      tools),
  ]);
}

function goalRow(r) {
  return rowShell(r, [
    h("div", { class: "top" }, h("i", { class: "dot " + statusTone(r.status) }), T("goal." + (r.status || "active")),
      h("span", { class: "time", tip: stamp(r.updatedAt), text: since(r.updatedAt) })),
    h("h3", { text: r.headline }),
    r.now ? h("div", { class: "why", text: r.now }) : null,
    h("div", { class: "foot" },
      hasDrafts(r) ? h("span", { class: "draft", text: T("draft") }) : null,
      r.progress ? h("span", { class: "count", text: r.progress }) : null,
      (r.tags || []).slice(0, 2).map((tag) => h("button", { class: "tag", tip: T("searchTag"), onclick: (e) => { e.stopPropagation(); setQuery("tag:" + tag, true); } }, icon("tag"), h("span", { text: tag }))),
      r.branch ? h("span", { class: "branch", tip: r.worktree || null }, icon("git-branch"), h("span", { text: r.branch })) : null),
  ]);
}

// decisionRow is one question in the queue: what is asked, where, and how
// long it has waited.
function decisionRow(r) {
  const p = projectOf(r.projectId);
  return rowShell(r, [
    h("div", { class: "top" }, h("i", { class: "dot warning" }), T("askWaiting"),
      h("span", { class: "time", tip: stamp(r.at), text: since(r.at) })),
    h("h3", { text: firstLine(r.question) }),
    h("div", { class: "foot" },
      h("span", { class: "goal" }, p ? projectMark(p, "s") : icon(r.target.kind === "goal" ? "target" : "file-text"), h("span", { text: r.title }))),
  ]);
}

// quoteTerm quotes a facet value with spaces, so "project:Tokyo trip" stays one term.
const quoteTerm = (v) => (/\s/.test(v) ? '"' + v + '"' : v);

const firstLine = (text) => String(text || "").split("\n").find((l) => l.trim()) || "";

const statusTone = (s) => ({ "needs-you": "warning", "waiting-external": "info", completed: "success", archived: "faint" })[s] || "";

async function setDelivery(id, pinned, muted) {
  const row = S.feed.posts.find((p) => p.id === id);
  if (row) Object.assign(row, { pinned, muted });
  if (S.detail?.id === id && S.detail.delivery) Object.assign(S.detail.delivery, { pinned, muted });
  renderMaster();
  if (S.detail?.id === id) renderStage(true);
  try { await call("SetDelivery", id, pinned, muted); } catch (err) { failed(err); refreshSoon(); }
}

const copyText = (text) => call("CopyText", text).then(() => toast(T("copied")), failed);

// ---- Context menu ----

// menuTarget is the post or goal a right-click lands on: a row of the list,
// or the document open on the stage.
function menuTarget(el) {
  const rowEl = el.closest?.("#list .row[data-key]");
  if (rowEl) {
    const row = visible().find((r) => targetKey(r) === rowEl.dataset.key);
    return row && row.kind !== "decision" ? { owner: rowEl, row, d: null } : null;
  }
  const doc = el.closest?.("article.doc[data-key]");
  if (doc && S.detail && targetKey(S.detail) === doc.dataset.key) return { owner: doc, row: find(S.detail) || {}, d: S.detail };
  return null;
}

function onContextMenu(e) {
  e.preventDefault();
  if (Dialog.el) return;
  const t = menuTarget(e.target);
  if (!t) return;
  Tip.hide();
  const { row, d } = t;
  const base = d || row;
  const delivery = d?.delivery || row;
  const it = {
    kind: base.kind, id: base.id, headline: d?.headline || row.headline,
    pinned: !!delivery.pinned, muted: !!delivery.muted, goalId: base.goalId || row.goalId,
    branch: row.branch, worktree: row.worktree, selected: same(S.sel, base),
    derived: !!(base.derived || row.derived), archived: !!row.archived,
  };
  Menu.open(e.clientX, e.clientY, menuItems(it, {
    open: () => select(row),
    openGoal: (id) => call("SelectGoal", id).catch(failed),
    setDelivery, copy: copyText, archive: archiveItem, unarchive: unarchiveItem, remove: removeItem,
  }, T), t.owner);
}

// removed hides a post or goal the user just moved out of a list, by key:
// the list it left ("active" or "archived", "all" for a delete), until they
// undo, so a refresh does not show it there while the list is catching up.
const removed = new Map();

function removeItem(kind, id) {
  Dialog.ask(
    T(kind === "goal" ? "menu.deleteGoalConfirm" : "menu.deletePostConfirm"),
    T("menu.delete"), T("menu.cancel"),
  ).then((ok) => { if (ok) takeAway(kind, id, { method: "SetDeleted", on: true, done: "menu.deleted", strike: true }); });
}

// archiveItem needs no confirmation: the toast offers Undo.
function archiveItem(kind, id) {
  takeAway(kind, id, { method: "SetArchived", on: true, done: "menu.archived", strike: true });
}

// unarchiveItem moves an item from Archived back to its section.
function unarchiveItem(kind, id) {
  takeAway(kind, id, { method: "SetArchived", on: false, done: "menu.unarchived", strike: false });
}

// takeAway moves the row out of the list (struck through first for an
// archive or delete) while Orb records the change, method called with on,
// then offers Undo, which calls it with !on. A failure puts the row back.
async function takeAway(kind, id, { method, on, done, strike }) {
  const key = kind + ":" + id;
  const wasOpen = same(S.sel, { kind, id });
  const from = method === "SetDeleted" ? "all" : inArchived() ? "archived" : "active";
  const saved = call(method, kind, id, on).then(() => null, (err) => err || new Error("failed"));
  await leave(key, strike);
  removed.set(key, from);
  if (wasOpen) {
    S.sel = null;
    S.detail = null;
    S.detailJSON = "";
  }
  renderMaster();
  if (wasOpen) {
    const next = visible()[0];
    if (next) select(next, false);
    else renderStage();
  }
  const err = await saved;
  if (err) {
    removed.delete(key);
    failed(err);
    renderMaster();
    refreshSoon();
    return;
  }
  toast(T(done), "", { label: T("menu.undo"), run: () => bringBack(kind, id, method, !on) });
  refreshSoon();
}

function bringBack(kind, id, method, value) {
  const key = kind + ":" + id;
  const gone = removed.get(key);
  removed.delete(key);
  renderMaster();
  call(method, kind, id, value).then(() => {
    refreshSoon();
  }, (err) => {
    removed.set(key, gone);
    failed(err);
    renderMaster();
  });
}

// leaving counts rows in motion; renderMaster waits for them.
let leaving = 0;

// leave plays a row's exit: with strike, a line first draws through its
// headline; then the row slides out to the left and the rows below close
// the gap. It resolves at once when the row is not shown or the user asks
// for reduced motion.
async function leave(key, strike) {
  const row = [...$("list").children].find((el) => el.dataset.key === key);
  if (!row || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  leaving++;
  try {
    row.classList.add("leaving");
    const title = strike && row.querySelector("h3");
    if (title) {
      const line = h("span", { class: "strike", text: title.textContent });
      title.replaceChildren(line);
      await line.animate([{ backgroundSize: "0% 1.5px" }, { backgroundSize: "100% 1.5px" }],
        { duration: 300, easing: "cubic-bezier(0.65, 0, 0.35, 1)", fill: "forwards" }).finished;
    }
    await row.animate([{ transform: "translateX(0)", opacity: 1 }, { transform: "translateX(-100%)", opacity: 0 }],
      { duration: 240, delay: 90, easing: "cubic-bezier(0.55, 0, 1, 0.45)", fill: "forwards" }).finished;
    const height = row.offsetHeight + "px";
    await row.animate([{ height, paddingTop: "11px", paddingBottom: "11px", borderBottomWidth: "1px" },
      { height: "0px", paddingTop: "0px", paddingBottom: "0px", borderBottomWidth: "0px" }],
      { duration: 200, easing: "cubic-bezier(0.22, 1, 0.36, 1)", fill: "forwards" }).finished;
  } catch {
    // An interrupted animation still ends the exit.
  } finally {
    leaving--;
  }
}

// ---- Stage ----

function env() {
  const d = S.detail;
  return {
    T, refs,
    copy: copyText,
    openURL: (href) => {
      const ref = orbRef(href);
      if (ref) return openRef(ref.kind, ref.id);
      call("OpenURL", href).catch(failed);
    },
    openRef, refTitle,
    asset: (src) => call("Asset", d.kind, d.id, src),
    widget: (plugin, name) => call("Widget", plugin, name),
    widgetAction: (plugin, name, action) => call("WidgetAction", plugin, name, action),
    answer: (askId, value) => call("PostAnswer", d.kind, d.id, askId, value).catch((err) => { failed(err); throw err; }),
  };
}

function renderStage(keepScroll) {
  if (S.agent && S.detail?.kind === "goal" && S.detail.id === S.agent.goalId) return renderAgent();
  const stage = $("stage");
  const prev = stage.querySelector(".stage-scroll");
  const top = keepScroll && prev ? prev.scrollTop : 0;
  const d = S.detail;
  if (d?.kind === "decision") return renderDecision(d.decision, top);
  if (!d) {
    const posts = S.mode === "posts";
    stage.replaceChildren(h("div", { class: "pick", text: visible().length ? T(posts ? "pick" : "pickGoal") : T(posts || inArchived() ? "noneHere" : "noGoals") }));
    return;
  }
  const row = find(d) || {};
  const doc = h("article", { class: "doc", "data-key": d.kind + ":" + d.id });
  doc.append(header(d, row));
  doc.append(h("h1", { class: "headline", text: d.headline || row.headline || "" }));
  if(d.board){
 doc.classList.add("board-doc");
 doc.append(liveBoard(d,row));
 }else doc.append(meta(d, row));
 const original=d.board?h("details",{class:"work-extra"},h("summary",{text:W("details")})):doc;
  if (!d.derived) new Doc(d, env()).blocks(d.document?.blocks, original);
  if(d.kind==="goal")original.append(workflow(row));
  if(d.board)doc.append(original);
  const sheet = h("div", { class: "sheet" }, doc);
  if (!d.derived) sheet.append(comments(d));
  const scroll = h("div", { class: "stage-scroll scroll" }, sheet);
  const typing = document.activeElement?.closest?.(".composer") ? document.activeElement.selectionStart : null;
  stage.replaceChildren(scroll);
  if (!d.derived) stage.append(composer(d));
  scroll.scrollTop = top;
  if (typing !== null && keepScroll) {
    const input = composerEl?.querySelector("input");
    input?.focus();
    input?.setSelectionRange(typing, typing);
  }
  if (keepScroll) doc.style.animation = "none";
}

function header(d, row) {
  const pills = [];
  if (d.kind === "goal") {
    pills.push(h("span", { class: "pill" }, h("i", { class: "dot " + statusTone(d.status) }), h("span", { text: T("goal." + (d.status || "active")) })));
    const p = projectOf(row.projectId);
    if (p) pills.push(h("button", { class: "pill", tip: T("projectGoals"), onclick: () => setQuery("project:" + quoteTerm(p.name), true) }, projectMark(p, "s"), h("span", { text: p.name })));
    for (const tag of row.tags || []) pills.push(h("button", { class: "pill tag", tip: T("searchTag"), onclick: () => setQuery("tag:" + tag, true) }, icon("tag"), h("span", { text: tag })));
  } else {
    pills.push(h("span", { class: "pill" }, icon(KIND_ICON[d.postKind] || "file-text"), h("span", { text: T("kind." + (d.postKind || "brief")) })));
    if (d.rank === "blocking") pills.push(h("span", { class: "pill" }, h("i", { class: "dot warning" }), h("span", { text: T("rank.blocking") })));
    if (d.goalId) {
      const goal = S.feed.goals.find((g) => g.id === d.goalId);
      const p = projectOf(row.projectId);
      pills.push(h("button", { class: "pill", onclick: () => call("SelectGoal", d.goalId).catch(failed) },
        p ? projectMark(p, "s") : icon("target"), h("span", { text: goal?.headline || row.goalTitle || d.goalId }), icon("arrow-up-right")));
    }
  }
  const tools = [];
  if (d.kind === "post" && d.delivery) {
    const { pinned, muted } = d.delivery;
    tools.push(
      h("button", { class: "ghost", tip: T(pinned ? "unpin" : "pin"), "aria-label": T(pinned ? "unpin" : "pin"), onclick: () => setDelivery(d.id, !pinned, muted) }, icon(pinned ? "pin-off" : "pin")),
      h("button", { class: "ghost", tip: T(muted ? "unmute" : "mute"), "aria-label": T(muted ? "unmute" : "mute"), onclick: () => setDelivery(d.id, pinned, !muted) }, icon(muted ? "bell" : "bell-off")));
  }
  return h("div", { class: "head" }, pills, h("span", { class: "spacer" }), tools);
}

// meta is when the post or goal last changed; how far a goal has come heads
// its branches.
function meta(d, row) {
  return h("div", { class: "meta" },
    h("span", { class: "time", tip: stamp(d.updatedAt || row.updatedAt), text: since(d.updatedAt || row.updatedAt) }));
}

// ---- Comments ----

function comments(d) {
  const threads = d.comments?.threads || [];
  const n = threads.reduce((a, t) => a + (t.comments?.length || 0), 0);
  const box = h("section", { class: "comments", "aria-label": T("comments") },
    h("h4", null, T("comments"), n ? h("span", { class: "n", text: String(n) }) : null),
    d.kind === "goal" ? postLinks(find(d)?.posts) : null);
  const followUps = d.kind === "goal" ? find(d)?.followUps || [] : [];
  if (!threads.length && !followUps.length) box.append(h("div", { class: "empty", style: { padding: "0" }, text: T("noComments") }));
  // Threads and follow-ups interleave by when they were written. On a post
  // the user saw before, a line marks where what is new begins.
  const seenAt = d.kind === "post" ? Date.parse(S.prevSeen[targetKey(d)] || "") : NaN;
  let marked = !(seenAt > 0);
  const mark = (at) => {
    if (marked || !(Date.parse(at || 0) > seenAt)) return;
    marked = true;
    box.append(h("div", { class: "since", role: "separator" }, h("span", { text: T("sinceSeen") })));
  };
  let next = 0;
  const before = (q, t) => t.comments?.[0] && Date.parse(q.at || 0) < Date.parse(t.comments[0].createdAt || 0);
  for (const t of threads) {
    if (!t.comments?.length) continue;
    while (next < followUps.length && before(followUps[next], t)) box.append(followUp(followUps[next++]));
    mark(t.comments[t.comments.length - 1]?.createdAt);
    const [root, ...rest] = t.comments;
    const el = h("div", { class: "thread","data-thread":t.id }, comment(root, t, true));
    if (rest.length) el.append(h("div", { class: "replies" }, rest.map((c) => comment(c, t, false))));
    box.append(el);
  }
  while (next < followUps.length) box.append(followUp(followUps[next++]));
  return box;
}

// followUp is what the user added to the goal outside its comments, read as
// their comment with where they said it: to Orb, or in a comment elsewhere
// (a pill opens it). It has no thread of its own to answer.
function followUp(q) {
  const where = q.sourceKind
    ? h("button", { class: "role link-pill", onclick: () => openRef(q.sourceKind, q.sourceId) }, h("span", { text: T("followUpComment") }), icon("arrow-up-right"))
    : h("span", { class: "role", text: T("followUpTalk") });
  return h("div", { class: "thread" }, h("div", { class: "comment" }, h("span", { class: "avatar human", text: T("you").slice(0, 1) }), h("div", null,
    h("div", { class: "who" }, h("b", { text: T("you") }), where,
      q.at ? h("span", { class: "time", tip: stamp(q.at), text: since(q.at) }) : null),
    body(q.text))));
}

// openRef opens a goal or post Orb names in its own pages.
function openRef(kind, id) {
  call(kind === "goal" ? "SelectGoal" : "SelectPost", id).catch(failed);
}

// refTitle is how a link to a goal or post is named when its text is only
// the address: the headline the shell already has.
function refTitle(kind, id) {
  const list = kind === "goal" ? S.feed.goals : S.feed.posts;
  return list?.find((x) => x.id === id)?.headline || "";
}

// postLinks open, in the Feed, the posts Orb wrote about a goal; they head
// the goal's comments, where the talk about that work continues.
function postLinks(posts) {
  if (!posts?.length) return null;
  return h("div", { class: "post-links" }, posts.map((p) =>
    h("button", { class: "pill", tip: T("openPost"), "aria-label": T("openPost") + ": " + p.headline, onclick: () => call("SelectPost", p.id).catch(failed) },
      icon("file-text"), h("span", { text: p.headline }), icon("arrow-up-right"))));
}

// author names who wrote a comment: the user, or Orb. Work Orb handed off
// speaks as Orb, under the name of the branch it came from.
function author(c) {
  if (c.role === "human") return T("you");
  for (const ref of c.evidenceRefs || []) {
    const b = S.ctx.branches?.[ref.sessionId];
    if (b?.task) return T("orb") + " · " + b.task;
  }
  return T("orb");
}

function avatar(c) {
  if (c.role === "human") return h("span", { class: "avatar human", text: T("you").slice(0, 1) });
  return h("span", { class: "avatar orb" });
}

// body renders a comment's Markdown and @mentions as DOM nodes.
function body(text) {
  return h("div", { class: "body" }, markdown(text, env()));
}

// comment is one comment. Reply shows while the pointer is on it, and
// answers its thread; a thread with an unsent draft says so at its root,
// where clicking takes the draft up again.
function comment(c, t, root) {
  const replying = root && S.replyTo === t.id;
  const drafted = root && !replying && !!draftOf(S.sel, t.id);
  const tool = c.pending ? null : drafted
    ? h("button", { class: "link draft", onclick: () => answer(t.id) }, T("draft"))
    : h("button", { class: "link reply" + (replying ? " on" : ""), "aria-pressed": replying, onclick: () => answer(replying ? "" : t.id) }, T("reply"));
  return h("div", { class: "comment" + (c.pending ? " pending" : "") }, avatar(c), h("div", null,
    h("div", { class: "who" }, h("b", { text: author(c) }),
      c.role !== "human" ? h("span", { class: "role", text: T("role." + c.role) }) : null,
      h("span", { class: "time", tip: stamp(c.createdAt), text: since(c.createdAt) }),
      h("span", { class: "spacer" }), tool),
    root && t.quote ? h("div", { class: "quote", onclick: () => t.cardId?flashCard(t.cardId):flash(t.blockId) }, h("span", { text: t.quote })) : null,
    body(c.text),
    c.ask ? askState(c.ask) : null,
    c.evidenceRefs?.length ? h("div", { class: "actions" }, refs(c.evidenceRefs)) : null));
}

// askState is where a comment's decision stands, in the comment itself. A
// pending one is answered in the strip above the composer, the one place
// to act; once decided, the comment keeps the answer.
function askState(ask) {
  if (ask.answered) {
    const o = (ask.options || []).find((x) => x.value === ask.answered);
    return h("div", { class: "ask-state done" }, icon("check"), h("span", { text: o?.label || ask.answered }));
  }
  if (ask.expired) return h("div", { class: "ask-state", text: T("askExpired") });
  return h("div", { class: "ask-state waiting" }, h("i", { class: "dot warning" }), h("span", { text: T("askWaiting") }));
}

// pendingAsks are the decisions Orb waits on in this post or goal's
// comments, oldest first, with their threads.
function pendingAsks(d) {
  const out = [];
  for (const t of d.comments?.threads || []) {
    for (const c of t.comments || []) {
      if (c.ask && !c.ask.answered && !c.ask.expired) out.push({ c, t });
    }
  }
  return out;
}

// decisionStrip pins the oldest pending decision above the composer: who
// asks, what, the literal command, and the answers; Reply answers in words
// in its thread. Only an option can settle the permission.
function decisionStrip(d) {
  const pending = pendingAsks(d);
  if (!pending.length) return null;
  const { c, t } = pending.find(item=>item.t.cardId===focusedDecisionCard)||pending[0];
  const ask = c.ask;
  const row = h("div", { class: "options" });
  for (const o of ask.options || []) {
    const rec = ask.recommended === o.value;
    const btn = h("button", {
      class: "option" + (rec ? " primary" : ""), tip: rec ? T("recommended") : null,
      onclick: () => {
        for (const other of row.querySelectorAll("button")) other.disabled = true;
        btn.classList.add("chosen");
        call("PostAnswer", d.kind, d.id, ask.id, o.value).then(() => loadDetail(), (err) => {
          failed(err);
          for (const other of row.querySelectorAll("button")) other.disabled = false;
          btn.classList.remove("chosen");
        });
      },
    }, o.kind === "reject" ? h("span", { class: "deny" }, icon("x")) : null, o.label, rec ? keys("⌘", "↵") : null);
    row.append(btn);
  }
  row.append(h("span", { class: "spacer" }),
    h("button", { class: "link", onclick: () => { S.card=null; S.replyTo = t.id; S.quote = null; S.replyBy[targetKey(d)] = t.id; renderStage(true); focusInput(); } }, T("reply")));
  return h("div", { class: "decision" },
    h("div", { class: "who" }, h("i", { class: "dot warning" }), h("b", { text: author(c) }),
      pending.length > 1 ? h("span", { class: "n", text: "1 / " + pending.length }) : null),
    h("div", { class: "q", text: c.text }),
    ask.detail ? h("code", { class: "detail", text: ask.detail }) : null,
    row);
}

function flash(blockId) {
  const el = document.querySelector(`.doc [data-block="${CSS.escape(blockId || "")}"]`);
  if (!el) return;
  el.scrollIntoView({ block: "center", behavior: "smooth" });
  el.animate([{ background: "var(--accent-soft)" }, { background: "transparent" }], { duration: 1400, easing: "ease-out" });
}

// ---- Decision queue ----

// pendingChoice is an answer the user gave in the queue but Orb has not
// received yet: it waits a few seconds for Undo, then goes (ADR 023).
const pendingChoices = new Map();
const UNDO_MS = 5000;

// renderDecision is a question from the queue on the stage: where it was
// asked, what and why, the literal command, and the choices, Orb's
// recommendation first in yellow; ⌘↵ takes it and 1–9 the others.
function renderDecision(dec, top) {
  const stage = $("stage");
  if (!dec) { stage.replaceChildren(h("div", { class: "pick", text: T("allClear") })); return; }
  const p = projectOf(dec.projectId);
  const where = h("button", { class: "pill", tip: T(dec.target.kind === "goal" ? "openGoal" : "openPost"), onclick: () => openRef(dec.target.kind, dec.target.id) },
    p ? projectMark(p, "s") : icon(dec.target.kind === "goal" ? "target" : "file-text"), h("span", { text: dec.title }), icon("arrow-up-right"));
  const options = [...(dec.options || [])].sort((a, b) => (b.value === dec.recommended) - (a.value === dec.recommended));
  const row = h("div", { class: "options" });
  options.forEach((o, i) => {
    const rec = o.value === dec.recommended;
    row.append(h("button", {
      class: "option" + (rec ? " primary" : ""), "data-n": String(i + 1), tip: rec ? T("recommended") : null,
      onclick: () => choose(dec, o),
    }, o.kind === "reject" ? h("span", { class: "deny" }, icon("x")) : null, o.label, rec ? keys("⌘", "↵") : keys(String(i + 1))));
  });
  const card = h("div", { class: "decision big" },
    h("div", { class: "who" }, h("i", { class: "dot warning" }), h("b", { text: dec.who }),
      h("span", { class: "time", tip: stamp(dec.at), text: since(dec.at) })),
    h("div", { class: "q" }, markdown(dec.question, env())),
    dec.detail ? h("code", { class: "detail", text: dec.detail }) : null,
    row,
    h("div", { class: "aside" }, h("button", { class: "link", onclick: () => discuss(dec) }, T("discuss"))));
  const doc = h("article", { class: "doc decision-doc", "data-key": targetKey(dec) },
    h("div", { class: "head" }, where), card);
  const scroll = h("div", { class: "stage-scroll scroll" }, h("div", { class: "sheet" }, doc));
  stage.replaceChildren(scroll);
  scroll.scrollTop = top || 0;
}

// discuss opens the goal or post where the question was asked, its thread
// ready for an answer in words.
function discuss(dec) {
  S.replyBy[dec.target.kind + ":" + dec.target.id] = dec.threadId;
  openRef(dec.target.kind, dec.target.id);
}

// choose answers a question from the queue. The row leaves at once and the
// next question takes the stage; Orb gets the answer after the Undo window.
async function choose(dec, option) {
  const key = targetKey(dec);
  if (pendingChoices.has(key)) return;
  const list = visible();
  const i = list.findIndex((r) => same(r, dec));
  // The queue moves on to the next question, then to what follows.
  const isQ = (r) => r.kind === "decision";
  const next = list.slice(i + 1).find(isQ) || list.slice(0, i).find(isQ) || list[i + 1] || list[i - 1];
  const send = () => {
    const pending = pendingChoices.get(key);
    if (!pending) return;
    clearTimeout(pending.timer);
    pendingChoices.delete(key);
    call("PostAnswer", dec.target.kind, dec.target.id, dec.askId, option.value).then(refreshSoon, (err) => {
      removed.delete(key);
      failed(err);
      renderMaster();
    });
  };
  pendingChoices.set(key, { send, timer: setTimeout(send, UNDO_MS) });
  await leave(key, false);
  removed.set(key, "all");
  renderMaster();
  if (next && !same(next, dec)) select(next, false);
  else { S.sel = null; S.detail = null; renderStage(); }
  toast(T("chose", option.label), "", {
    label: T("menu.undo"), run: () => {
      const pending = pendingChoices.get(key);
      if (!pending) return;
      clearTimeout(pending.timer);
      pendingChoices.delete(key);
      removed.delete(key);
      renderMaster();
      const row = find(dec);
      if (row) select(row);
    },
  });
}

// flushChoices sends every answer still waiting for its Undo window, when
// the page goes away.
function flushChoices() {
  for (const pending of [...pendingChoices.values()]) pending.send();
}

// ---- Composer ----

let composerEl = null;

function composer(d) {
  composerEl = h("footer", { class: "composer" });
  renderComposer();
  return composerEl;
}

function renderComposer() {
  if (!composerEl || !S.detail) return;
  const d = S.detail;
  const input = h("input", {
    type: "text", placeholder: T("commentHint"), "aria-label": T("commentHint"), value: draftOf(d, S.replyTo), spellcheck: "false",
    oninput: (e) => { setDraft(d, S.replyTo, e.target.value); syncSend(); markDraft(d); },
    onkeydown: (e) => onKey(e),
  });
  // One send key, an icon in the field: it rests until there is something
  // to send. A review is asked for in words, like any other request.
  const send = h("button", { class: "send", "aria-label": T("send"), tip: T("send"), onclick: () => submit() }, icon("arrow-up"));
  const field = h("div", { class: "field" }, input, send);
  const syncSend = () => { send.disabled = !draftOf(d, S.replyTo).trim(); };
  syncSend();
  const context = [];
 if(S.card?.goal===d.id)context.push(h("div",{class:"context"},icon("message-circle"),h("span",{text:S.card.title}),workButton("cancel",()=>answer(""))));
 if (S.replyTo) {
    const t = d.comments?.threads?.find((x) => x.id === S.replyTo);
    context.push(h("div", { class: "context" }, icon("corner-down-right"), h("span", { text: T("reply") + " · " + (t ? author(t.comments[0]) : "") }),
      h("button", { class: "ghost", tip: T("close"), "aria-label": T("close"), onclick: () => answer("") }, icon("x"))));
  } else if (S.quote) {
    context.push(h("div", { class: "context" }, icon("message-circle"), h("span", { class: "q", text: "“" + S.quote.quote + "”" }),
      h("button", { class: "ghost", tip: T("close"), "aria-label": T("close"), onclick: () => { S.quote = null; renderComposer(); } }, icon("x"))));
  }
  composerEl.replaceChildren(h("div", { class: "inner" }, decisionStrip(d), context, h("div", { class: "compose" }, field,S.card?.goal===d.id?workButton("setNext",()=>{
 const value=input.value.trim();if(!value)return;
 const {dialog,body}=popup(W("confirmNext"));
 body.append(h("p",{text:S.card.title}),h("blockquote",{text:value}),h("div",{class:"orb-dialog-actions"},h("button",{type:"button",class:"orb-dialog-cancel",text:W("cancel"),onclick:()=>dialog.close()}),h("button",{type:"button",class:"orb-dialog-primary",text:W("save"),onclick:()=>{dialog.close();if(S.detail?.id===d.id&&input.isConnected)submit(false,true)}})));
 dialog.showModal();
 }):null,d.board?workButton("delegate",()=>submit(true)):null)));
}

function focusInput() {
  const input = composerEl?.querySelector("input");
  if (!input) return;
  input.focus();
  input.setSelectionRange(input.value.length, input.value.length);
}

function onKey(e) {
  if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); submit(); }
  if (e.key === "Escape") answer("");
}

// optimistic shows the user's comment at once, faded until Go confirms.
function optimistic(text) {
  const d = S.detail;
  S.detailJSON = "";
  const c = { id: "pending", role: "human", text, createdAt: new Date().toISOString(), pending: true };
  d.comments ||= { threads: [] };
  d.comments.threads ||= [];
  const t = S.replyTo && d.comments.threads.find((x) => x.id === S.replyTo);
  if (t) t.comments.push(c);
  else d.comments.threads.push({ id: "pending", blockId: S.quote?.blockId, quote: S.quote?.quote, comments: [c] });
}

async function submit(delegate=false,setNext=false) {
  const d = S.detail;
  if (!d) return;
  const parent = S.replyTo, quote = S.quote, text = draftOf(d, parent).trim();
  if (!text) return;
  if(d.board){
 const card=S.card?.goal===d.id?S.card:null;
 const key=draftKey(d,parent);
 const args={text,parentId:parent,delegate,setNext,cardId:card?.id||"",anchorRevision:card?.revision||0,blockId:quote?.blockId||"",quote:quote?.quote||""};
 const fp=JSON.stringify([key,args]);
 if(sending.has(fp))return;
 sending.add(fp);
 const requestId=requests.get(fp)||workID();requests.set(fp,requestId);
 try{
 await call("Discuss",d.id,{...args,requestId});
 requests.delete(fp);
 if(S.drafts[key]?.trim()===text)delete S.drafts[key];
 if(S.detail?.id===d.id&&draftKey(d,S.replyTo)===key&&!S.drafts[key])answer("");
 }catch(err){
 if(setNext&&String(err).includes("conflict")){
 const latest=await call("Board",d.id,0);
 const note=latest.cards.find(c=>c.id===card.id)?.note;
 toast(W("conflict")+" · "+(note||latest.title));
 if(S.card===card)card.revision=latest.revision;
 }else failed(err)
 }finally{sending.delete(fp);loadDetail()}
 return;
 }
 optimistic(text);
  setDraft(d, parent, "");
  S.replyTo = ""; S.quote = null; S.replyBy[targetKey(d)] = "";
  renderStage(true);
  markDraft(d);
  try {
    await call("PostComment", d.kind, d.id, text, parent, quote?.blockId || "", quote?.quote || "");
  } catch (err) {
    failed(err);
    setDraft(d, parent, text);
    markDraft(d);
  }
  loadDetail();
}

// ---- Annotating a passage ----

let annotateEl = null;

function plainText(b) {
  let s = b.text || "";
  for (const c of b.children || []) s += plainText(c) + (c.tail || "");
  return s;
}

function findBlock(blocks, id) {
  for (const b of blocks || []) {
    if (b.id === id) return b;
    const hit = findBlock(b.children, id);
    if (hit) return hit;
  }
  return null;
}

function onSelection() {
  annotateEl?.remove();
  annotateEl = null;
  const sel = window.getSelection();
  if (!sel || sel.isCollapsed || !S.detail || S.detail.derived) return;
  const text = sel.toString().replace(/\s+/g, " ").trim();
  if (!text || text.length > 280) return;
  const node = (n) => (n?.nodeType === 1 ? n : n?.parentElement);
  const a = node(sel.anchorNode)?.closest(".doc [data-block]");
  const b = node(sel.focusNode)?.closest(".doc [data-block]");
  if (!a || a !== b) return;
  const block = findBlock(S.detail.document?.blocks, a.dataset.block);
  if (!block || !plainText(block).includes(text)) return;
  const r = sel.getRangeAt(0).getBoundingClientRect();
  annotateEl = h("button", {
    class: "annotate", style: { left: Math.max(8, r.left + r.width / 2 - 44) + "px", top: Math.max(8, r.top - 36) + "px" },
    onmousedown: (e) => e.preventDefault(),
    onclick: () => {
      S.quote = { blockId: block.id, quote: text };
      S.replyTo = "";
      if (S.sel) S.replyBy[targetKey(S.sel)] = "";
      window.getSelection()?.removeAllRanges();
      annotateEl?.remove();
      annotateEl = null;
      renderComposer();
      focusInput();
    },
  }, icon("message-circle"), T("comment"));
  document.body.append(annotateEl);
}

// ---- Keyboard ----

// Window shortcuts the shell receives go to the window: ⌘1–⌘7, ⌘N, ⌘,.
const WINDOW_KEYS = new Set(["1", "2", "3", "4", "5", "6", "7", "n", ","]);

// onCmdKey handles ⌘-shortcuts wherever the focus is in the shell: the
// window's own, ⌘↵ to answer the pending decision with Orb's
// recommendation, ⌘[ to leave an agent's session.
function onCmdKey(e) {
  if (!e.metaKey || e.ctrlKey || e.altKey) return;
  const key = e.key.toLowerCase();
  if (!e.shiftKey && WINDOW_KEYS.has(key)) { e.preventDefault(); call("Shortcut", key).catch(() => {}); return; }
  if (key === "k" && !e.shiftKey) { e.preventDefault(); focusSearch(); return; }
  if (e.key === "Enter") {
    const typing = e.target.closest?.(".composer input")?.value.trim();
    const primary = document.querySelector(".decision .option.primary:not(:disabled)");
    if (primary && !typing) { e.preventDefault(); primary.click(); }
    return;
  }
  if (e.key === "[" && S.agent) { e.preventDefault(); closeAgent(); }
}

// While ⌘ is held the shell shows its shortcut keycaps after a moment, and
// tells the window, whose sidebar shows its own.
let cmdTimer = 0;
let cmdHeld = false;
function holdCmd(held) {
  if (held === cmdHeld) return;
  cmdHeld = held;
  clearTimeout(cmdTimer);
  if (held) cmdTimer = setTimeout(() => document.body.classList.add("cmd-held"), 300);
  else document.body.classList.remove("cmd-held");
  call("HoldCmd", held).catch(() => {});
}

function onListKey(e) {
  if (e.key === "Meta") { holdCmd(true); return; }
  if (e.metaKey) { onCmdKey(e); return; }
  if (cmdHeld) holdCmd(false);
  if (e.target.closest("input, textarea")) return;
  if (Menu.el) return;
  if (e.key === "Escape" && S.agent) { e.preventDefault(); closeAgent(); return; }
  if (e.key === "/") { e.preventDefault(); focusSearch(); return; }
  if (S.detail?.kind === "decision" && /^[1-9]$/.test(e.key)) {
    const btn = document.querySelector(`.decision.big .option[data-n="${e.key}"]`);
    if (btn) { e.preventDefault(); btn.click(); }
    return;
  }
  const list = visible();
  if (!list.length) return;
  const i = list.findIndex((r) => same(r, S.sel));
  if (e.key === "j" || e.key === "ArrowDown") { e.preventDefault(); select(list[Math.min(list.length - 1, i + 1)]); }
  if (e.key === "k" || e.key === "ArrowUp") { e.preventDefault(); select(list[Math.max(0, i - 1)]); }
  if (e.key === "r" && S.detail && !S.detail.derived) { e.preventDefault(); focusInput(); }
}

// ---- Theme ----

function applyTheme(th) {
  if (!th) return;
  const root = document.documentElement;
  if (th.colors) for (const [k, v] of Object.entries(th.colors)) root.style.setProperty(k, v);
  root.dataset.theme = th.dark ? "dark" : "light";
  root.style.colorScheme = th.dark ? "dark" : "light";
  widgetTheme();
  const lang = th.lang === "zh-Hans" ? "zh-Hans" : "en";
  if (lang !== S.lang) {
    S.lang = lang;
    root.lang = lang;
    renderMaster();
    renderStage(true);
  }
}

// ---- Boot ----

async function boot() {
  bindTips();
  bindMenu();
  document.addEventListener("contextmenu", onContextMenu);
  document.addEventListener("mouseup", () => setTimeout(onSelection, 0));
  document.addEventListener("keydown", onListKey);
  document.addEventListener("keyup", (e) => { if (e.key === "Meta" || !e.metaKey) holdCmd(false); });
  window.addEventListener("blur", () => holdCmd(false));
  // The window shows its hints while ⌘ is held there; the shell shows its own with them.
  window.mygo.on("keys:hints", (on) => { if (!cmdHeld) document.body.classList.toggle("cmd-held", !!on); });
  document.addEventListener("click", (e) => {
    const a = e.target.closest?.("a[href]");
    if (a) { e.preventDefault(); call("OpenURL", a.href).catch(failed); }
  });
  window.mygo.on("theme:sync",async th=>{workLabels=await call("Labels",th.lang);applyTheme(th)});
  window.mygo.on("surface:update", refreshSoon);
  let contextTimer = 0;
  window.mygo.on("context:sync", () => {
    clearTimeout(contextTimer);
    contextTimer = setTimeout(() => loadContext().then(loadFeed).catch(() => {}), 300);
  });
  window.mygo.on("feed:focus", focusTarget);
 window.mygo.on("goals:card",({goal,card})=>{
 if(S.detail?.id===goal && document.querySelector(".work-board"))flashCard(card);
 else pendingCard={goal,card};
 });
  // Go words the estimates at each Feed call; while the open goal has a
  // running branch, ask again each minute so they follow the clock.
  setInterval(() => {
    const row = S.detail?.kind === "goal" ? find(S.detail) : null;
    if (row?.pace?.running) loadFeed().catch(() => {});
  }, 60000);
  // An open session page follows its agent as it works.
  window.mygo.on("session:update", (ids) => {
    if (S.agent && (ids || []).includes(S.agent.sessionId)) loadSession();
  });
  // Orb shows a view, or searches, as the user's menu and field do.
  window.mygo.on("feed:filter", (f) => {
    const mode = f === "all" && S.mode === "goals" ? "goals" : "posts";
    if (!VIEWS[mode].includes(f)) return;
    S.view[mode] = f;
    if (mode === S.mode) setQuery("", true);
  });
  window.mygo.on("feed:search", (q) => setQuery(String(q || ""), true));
  window.addEventListener("pagehide", flushChoices);
  document.addEventListener("visibilitychange", () => { if (document.hidden) flushChoices(); });
  const initialTheme=await call("GetThemeLang");
 workLabels=await call("Labels",initialTheme.lang);
 applyTheme(initialTheme);
  await loadContext();
  const focus = await call("GetFocus");
  await loadFeed();
  if (focus?.kind) focusTarget(focus);
}

boot().catch((err) => {
  renderMaster();
  $("stage").replaceChildren(h("div", { class: "pick", text: T("failed") }));
  console.warn("feed shell", String(err));
});
