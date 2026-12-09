// The shell of Orb's two streams, each its own page of the window: the Feed
// of posts and the Goals. It shows the list of the section the window
// focuses beside the post or goal being read, its comments and the
// composer; the window's sidebar switches sections, never the shell. All
// data and every change go through the Go bridge (mygo.call("FeedBridge.…"));
// Go pushes theme:sync, feed:focus, surface:update and context:sync.
"use strict";

const call = (method, ...args) => window.mygo.call("FeedBridge." + method, ...args);

const S = {
  lang: "en",
  ctx: { branches: {} },
  mode: "posts",
  filter: "all",
  feed: { posts: [], goals: [] },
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

const FILTERS = ["all", "blocking", "deliverables", "watch", "ideas"];
const $ = (id) => document.getElementById(id);

function T(key, n) {
  const dict = I18N[S.lang] || I18N.en;
  const s = dict[key] ?? I18N.en[key] ?? key;
  return n === undefined ? s : s.replace("%d", String(n));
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
function toast(text, kind) {
  const el = $("toast");
  el.replaceChildren(h("i", { class: "dot " + (kind === "error" ? "warning" : "success") }), text);
  el.classList.add("on");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove("on"), 2600);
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
  S.feed = await call("Feed");
  renderMaster();
  if (S.agent) renderAgent();
  const list = visible();
  if (!S.sel || !find(S.sel)) {
    if (S.sel && S.detail && same(S.sel, S.detail)) return loadDetail();
    if (list[0]) select(list[0], false);
    else { S.sel = null; S.detail = null; renderStage(); }
    return;
  }
  return loadDetail(tree !== treeSig());
}

function find(t) {
  return [...S.feed.posts, ...S.feed.goals].find((r) => same(r, t));
}

let detailSeq = 0;
async function loadDetail(treeMoved) {
  const t = S.sel;
  if (!t) return;
  const row = find(t);
  const seq = ++detailSeq;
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
    if (seq === detailSeq) { S.detail = null; renderStage(); }
  }
}

let refreshTimer = 0;
function refreshSoon() {
  clearTimeout(refreshTimer);
  refreshTimer = setTimeout(() => loadFeed().catch(() => {}), 120);
}

function visible() {
  if (S.mode === "goals") return S.feed.goals;
  const keep = S.feed.posts.filter((p) => {
    switch (S.filter) {
      case "blocking": return p.rank === "blocking";
      case "deliverables": return p.postKind === "deliverable";
      case "watch": return p.postKind === "watch" || p.postKind === "brief";
      case "ideas": return p.postKind === "idea";
    }
    return true;
  });
  return [...keep.filter((p) => !p.muted), ...keep.filter((p) => p.muted)];
}

// ---- Drafts ----

const targetKey = (t) => (t ? t.kind + ":" + t.id : "");
const draftKey = (t, thread) => targetKey(t) + "|" + (thread || "");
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
  S.replyTo = thread || "";
  S.quote = null;
  if (S.sel) S.replyBy[targetKey(S.sel)] = S.replyTo;
  renderStage(true);
  focusInput();
}

function select(row, scroll = true) {
  const t = { kind: row.kind, id: row.id };
  if (!same(S.sel, t)) {
    S.agent = null;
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
  for (const el of $("list").children) el.setAttribute("aria-selected", el.dataset.key === t.kind + ":" + t.id);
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
    if (S.agent && S.agent.goalId !== t.id) { S.agent = null; S.session = null; }
    S.filter = "all";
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
  call("ReportView", S.sel?.kind || "", S.sel?.id || "", S.filter).catch(() => {});
}

function renderMaster() {
  const posts = S.mode === "posts";
  $("master").setAttribute("aria-label", T(posts ? "feed" : "goals"));
  $("filters").hidden = !posts;
  $("filters").replaceChildren(...(posts ? FILTERS.map((f) =>
    h("button", { class: "chip", "aria-pressed": S.filter === f, onclick: () => { S.filter = f; report(); renderMaster(); const first = visible()[0]; if (first && !visible().some((r) => same(r, S.sel))) select(first); } }, T(f))) : []));
  const list = visible();
  const rows = list.map((r) => (r.kind === "goal" ? goalRow(r) : postRow(r)));
  $("list").replaceChildren(...(rows.length ? rows : [h("div", { class: "empty", text: T(posts ? "noneHere" : "noGoals") })]));
}

function rowShell(r, kids) {
  return h("div", {
    class: "row" + (r.muted ? " muted" : ""), role: "option", tabindex: "-1",
    "data-key": r.kind + ":" + r.id, "data-rank": r.rank || null, "data-status": r.kind === "goal" ? r.status : null,
    "aria-selected": same(r, S.sel), onclick: () => select(r, false),
  }, kids);
}

const KIND_ICON = { deliverable: "package", brief: "file-text", watch: "eye", idea: "lightbulb" };

function postRow(r) {
  const tools = h("span", { class: "tools" },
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
      r.goalTitle ? h("span", { class: "goal" }, icon("target"), h("span", { text: r.goalTitle })) : null,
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
      r.branch ? h("span", { class: "branch", tip: r.worktree || null }, icon("git-branch"), h("span", { text: r.branch })) : null),
  ]);
}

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
    return row ? { owner: rowEl, row, d: null } : null;
  }
  const doc = el.closest?.("article.doc[data-key]");
  if (doc && S.detail && targetKey(S.detail) === doc.dataset.key) return { owner: doc, row: find(S.detail) || {}, d: S.detail };
  return null;
}

function onContextMenu(e) {
  const t = menuTarget(e.target);
  if (!t) return;
  e.preventDefault();
  Tip.hide();
  const { row, d } = t;
  const base = d || row;
  const delivery = d?.delivery || row;
  const it = {
    kind: base.kind, id: base.id, headline: d?.headline || row.headline,
    pinned: !!delivery.pinned, muted: !!delivery.muted, goalId: base.goalId || row.goalId,
    branch: row.branch, worktree: row.worktree, selected: same(S.sel, base),
  };
  Menu.open(e.clientX, e.clientY, menuItems(it, {
    open: () => select(row),
    openGoal: (id) => call("SelectGoal", id).catch(failed),
    setDelivery, copy: copyText,
  }, T), t.owner);
}

// ---- Stage ----

function env() {
  const d = S.detail;
  return {
    T, refs,
    copy: copyText,
    openURL: (href) => call("OpenURL", href).catch(failed),
    asset: (src) => call("Asset", d.kind, d.id, src),
    answer: (askId, value) => call("PostAnswer", d.kind, d.id, askId, value).catch((err) => { failed(err); throw err; }),
  };
}

function renderStage(keepScroll) {
  if (S.agent && S.detail?.kind === "goal" && S.detail.id === S.agent.goalId) return renderAgent();
  const stage = $("stage");
  const prev = stage.querySelector(".stage-scroll");
  const top = keepScroll && prev ? prev.scrollTop : 0;
  const d = S.detail;
  if (!d) {
    const posts = S.mode === "posts";
    stage.replaceChildren(h("div", { class: "pick", text: visible().length ? T(posts ? "pick" : "pickGoal") : T(posts ? "noneHere" : "noGoals") }));
    return;
  }
  const row = find(d) || {};
  const doc = h("article", { class: "doc", "data-key": d.kind + ":" + d.id });
  doc.append(header(d, row));
  doc.append(h("h1", { class: "headline", text: d.headline || row.headline || "" }));
  doc.append(meta(d, row));
  if (!d.derived) new Doc(d, env()).blocks(d.document?.blocks, doc);
  if (d.kind === "goal") doc.append(workflow(row));
  if (row.requests?.length) doc.append(requests(row.requests));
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
  } else {
    pills.push(h("span", { class: "pill" }, icon(KIND_ICON[d.postKind] || "file-text"), h("span", { text: T("kind." + (d.postKind || "brief")) })));
    if (d.rank === "blocking") pills.push(h("span", { class: "pill" }, h("i", { class: "dot warning" }), h("span", { text: T("rank.blocking") })));
    if (d.goalId) {
      const goal = S.feed.goals.find((g) => g.id === d.goalId);
      pills.push(h("button", { class: "pill", onclick: () => call("SelectGoal", d.goalId).catch(failed) },
        icon("target"), h("span", { text: goal?.headline || row.goalTitle || d.goalId }), icon("arrow-up-right")));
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

// requests are what the user asked that Orb folded into the goal.
function requests(list) {
  return h("div", { class: "requests" }, h("h4", { text: T("requests") }), list.map((q) =>
    h("div", { class: "request" }, h("span", { class: "q", text: "“" + q.text + "”" }),
      q.at ? h("span", { class: "time", tip: stamp(q.at), text: since(q.at) }) : null)));
}

// ---- Comments ----

function comments(d) {
  const threads = d.comments?.threads || [];
  const n = threads.reduce((a, t) => a + (t.comments?.length || 0), 0);
  const box = h("section", { class: "comments", "aria-label": T("comments") },
    h("h4", null, T("comments"), n ? h("span", { class: "n", text: String(n) }) : null),
    d.kind === "goal" ? postLinks(find(d)?.posts) : null);
  if (!threads.length) box.append(h("div", { class: "empty", style: { padding: "0" }, text: T("noComments") }));
  for (const t of threads) {
    if (!t.comments?.length) continue;
    const [root, ...rest] = t.comments;
    const el = h("div", { class: "thread" }, comment(root, t, true));
    if (rest.length) el.append(h("div", { class: "replies" }, rest.map((c) => comment(c, t, false))));
    box.append(el);
  }
  return box;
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
    root && t.quote ? h("div", { class: "quote", onclick: () => flash(t.blockId) }, h("span", { text: t.quote })) : null,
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
// in its thread instead. Answering it settles the comment and the branch.
function decisionStrip(d) {
  const pending = pendingAsks(d);
  if (!pending.length) return null;
  const { c, t } = pending[0];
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
    h("button", { class: "link", onclick: () => { S.replyTo = t.id; S.quote = null; S.replyBy[targetKey(d)] = t.id; renderStage(true); focusInput(); } }, T("reply")));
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
  const send = h("button", { class: "send", "aria-label": T("send"), tip: T("send"), onclick: () => submit() }, icon("arrow-up"));
  const field = h("div", { class: "field" }, input);
  const syncSend = () => { if (draftOf(d, S.replyTo).trim()) { if (!send.isConnected) field.append(send); } else send.remove(); };
  syncSend();
  const context = [];
  if (S.replyTo) {
    const t = d.comments?.threads?.find((x) => x.id === S.replyTo);
    context.push(h("div", { class: "context" }, icon("corner-down-right"), h("span", { text: T("reply") + " · " + (t ? author(t.comments[0]) : "") }),
      h("button", { class: "ghost", tip: T("close"), "aria-label": T("close"), onclick: () => answer("") }, icon("x"))));
  } else if (S.quote) {
    context.push(h("div", { class: "context" }, icon("message-circle"), h("span", { class: "q", text: "“" + S.quote.quote + "”" }),
      h("button", { class: "ghost", tip: T("close"), "aria-label": T("close"), onclick: () => { S.quote = null; renderComposer(); } }, icon("x"))));
  }
  const review = h("button", { class: "review", tip: T("askReviewD"), onclick: () => askReview() }, icon("user-check"), T("askReview"));
  composerEl.replaceChildren(h("div", { class: "inner" }, decisionStrip(d), context, h("div", { class: "compose" }, field, review)));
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

async function submit() {
  const d = S.detail;
  if (!d) return;
  const parent = S.replyTo, quote = S.quote, text = draftOf(d, parent).trim();
  if (!text) return;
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

async function askReview() {
  const d = S.detail;
  if (!d) return;
  const parent = S.replyTo;
  const text = draftOf(d, parent).trim() || T("reviewAsk");
  optimistic(text);
  setDraft(d, parent, "");
  S.replyTo = ""; S.quote = null; S.replyBy[targetKey(d)] = "";
  renderStage(true);
  markDraft(d);
  try { await call("AskReview", d.kind, d.id, parent, text); } catch (err) { failed(err); }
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
  if (e.key === "Escape" && S.agent) { e.preventDefault(); closeAgent(); return; }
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
  window.mygo.on("theme:sync", applyTheme);
  window.mygo.on("surface:update", refreshSoon);
  let contextTimer = 0;
  window.mygo.on("context:sync", () => {
    clearTimeout(contextTimer);
    contextTimer = setTimeout(() => loadContext().then(loadFeed).catch(() => {}), 300);
  });
  window.mygo.on("feed:focus", focusTarget);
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
  // Orb sets the filter as the user's chip does.
  window.mygo.on("feed:filter", (f) => {
    if (!FILTERS.includes(f)) return;
    S.filter = f;
    renderMaster();
    const first = visible()[0];
    if (first && !visible().some((r) => same(r, S.sel))) select(first);
    else report();
  });
  applyTheme(await call("GetThemeLang"));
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
