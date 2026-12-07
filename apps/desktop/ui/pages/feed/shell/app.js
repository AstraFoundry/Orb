// The feed shell: the list of posts and goals beside the one being read,
// its comments and the composer. All data and every change go through the
// Go bridge (mygo.call("FeedBridge.…")); Go pushes theme:sync, feed:focus,
// surface:update and context:sync.
"use strict";

const call = (method, ...args) => window.mygo.call("FeedBridge." + method, ...args);

const S = {
  lang: "en",
  ctx: { sessions: [], agents: [], marks: {}, mentions: [] },
  mode: "posts",
  filter: "all",
  feed: { posts: [], goals: [] },
  sel: null,
  detail: null,
  detailJSON: "",
  replyTo: "",
  quote: null,
  mention: null,
  draft: "",
};

const FILTERS = ["all", "blocking", "deliverables", "watch", "ideas"];
const $ = (id) => document.getElementById(id);

function T(key, n) {
  const dict = I18N[S.lang] || I18N.en;
  const s = dict[key] ?? I18N.en[key] ?? key;
  return n === undefined ? s : s.replace("%d", String(n));
}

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

// ---- Agents and sessions ----

function mark(id) {
  const m = S.ctx.marks?.[id];
  if (m?.color) return h("img", { class: "mark", src: m.src, alt: "" });
  if (m) return h("span", { class: "mark", style: { "--src": `url("${m.src}")` } });
  return h("span", { class: "mark letter", text: (id || "?").slice(0, 1) });
}

const agentName = (id) => S.ctx.agents.find((a) => a.id === id)?.name || id;
const sessionOf = (id) => S.ctx.sessions.find((s) => s.id === id);

function marks(ids, max = 4) {
  if (!ids?.length) return null;
  return h("span", { class: "marks", tip: ids.map(agentName).join(", ") }, ids.slice(0, max).map(mark));
}

// refs is a row of evidence pills, "session · #span", each opening its
// session; the files it touched are in its tooltip.
function refs(list) {
  return h("span", { class: "refs" }, list.map((ref) => {
    const s = sessionOf(ref.sessionId);
    const span = "#" + ref.entryStart + (ref.entryEnd > ref.entryStart ? "–" + ref.entryEnd : "");
    const tip = ref.filePaths?.length ? ref.filePaths.join("\n") : T("openSession");
    return h("button", { class: "ref", tip, onclick: () => call("OpenSession", ref.sessionId).catch(failed) },
      s ? mark(s.agent) : null,
      h("span", { class: "title", text: s?.title || ref.sessionId }),
      h("span", { class: "sep", text: "·" }),
      h("span", { class: "span", text: span }));
  }));
}

// ---- Data ----

async function loadContext() {
  S.ctx = await call("GetContext");
}

async function loadFeed() {
  S.feed = await call("Feed");
  renderMaster();
  const list = visible();
  if (!S.sel || !find(S.sel)) {
    if (S.sel && S.detail && same(S.sel, S.detail)) return loadDetail();
    if (list[0]) select(list[0], false);
    else { S.sel = null; S.detail = null; renderStage(); }
    return;
  }
  return loadDetail();
}

function find(t) {
  return [...S.feed.posts, ...S.feed.goals].find((r) => same(r, t));
}

let detailSeq = 0;
async function loadDetail() {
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
    if (keep && json === S.detailJSON) return;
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

function select(row, scroll = true) {
  const t = { kind: row.kind, id: row.id };
  if (!same(S.sel, t)) {
    S.replyTo = "";
    S.quote = null;
  }
  S.sel = t;
  for (const el of $("list").children) el.setAttribute("aria-selected", el.dataset.key === t.kind + ":" + t.id);
  if (scroll) $("list").querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  loadDetail();
}

function focusTarget(t) {
  if (!t?.id) return;
  S.mode = t.kind === "goal" ? "goals" : "posts";
  S.filter = "all";
  S.sel = t;
  renderMaster();
  select(find(t) || t);
}

// ---- Master list ----

function renderMaster() {
  $("modes").replaceChildren(...["posts", "goals"].map((m) =>
    h("button", { role: "tab", "aria-selected": S.mode === m, onclick: () => { S.mode = m; S.sel = null; renderMaster(); const first = visible()[0]; if (first) select(first); else { S.detail = null; renderStage(); } } }, T(m))));
  $("filters").replaceChildren(...(S.mode === "posts" ? FILTERS.map((f) =>
    h("button", { class: "chip", "aria-pressed": S.filter === f, onclick: () => { S.filter = f; renderMaster(); const first = visible()[0]; if (first && !visible().some((r) => same(r, S.sel))) select(first); } }, T(f))) : []));
  $("filters").hidden = S.mode !== "posts";
  const list = visible();
  const rows = list.map((r) => (r.kind === "goal" ? goalRow(r) : postRow(r)));
  $("list").replaceChildren(...(rows.length ? rows : [h("div", { class: "empty", text: T("noneHere") })]));
}

function rowShell(r, kids) {
  return h("div", {
    class: "row" + (r.muted ? " muted" : ""), role: "option", tabindex: "-1",
    "data-key": r.kind + ":" + r.id, "data-rank": r.rank || null, "data-status": r.kind === "goal" ? r.status : null,
    "aria-selected": same(r, S.sel), onclick: () => select(r, false),
  }, h("span", { class: "bar" }), h("div", null, kids));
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
    h("div", { class: "foot" }, marks(r.agents),
      r.comments ? h("span", { class: "count", tip: T("commentsN", r.comments) }, icon("message-circle"), String(r.comments)) : null,
      tools),
  ]);
}

function goalRow(r) {
  return rowShell(r, [
    h("div", { class: "top" }, h("i", { class: "dot " + statusTone(r.status) }), T("goal." + (r.status || "active")),
      h("span", { class: "time", tip: stamp(r.updatedAt), text: since(r.updatedAt) })),
    h("h3", { text: r.headline }),
    r.progress ? h("div", { class: "why", text: r.progress }) : null,
    h("div", { class: "foot" }, marks(r.agents),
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

// ---- Stage ----

function env() {
  const d = S.detail;
  return {
    T, refs,
    copy: (text) => call("CopyText", text).then(() => toast(T("copied")), failed),
    openURL: (href) => call("OpenURL", href).catch(failed),
    asset: (src) => call("Asset", d.kind, d.id, src),
    answer: (askId, value) => call("PostAnswer", d.kind, d.id, askId, value).catch((err) => { failed(err); throw err; }),
  };
}

function renderStage(keepScroll) {
  const stage = $("stage");
  const prev = stage.querySelector(".stage-scroll");
  const top = keepScroll && prev ? prev.scrollTop : 0;
  const d = S.detail;
  if (!d) {
    stage.replaceChildren(h("div", { class: "pick", text: visible().length ? T("pick") : T("noneHere") }));
    return;
  }
  const row = find(d) || {};
  const doc = h("article", { class: "doc", "data-key": d.kind + ":" + d.id });
  doc.append(header(d, row));
  doc.append(h("h1", { class: "headline", text: d.headline || row.headline || "" }));
  doc.append(meta(d, row));
  if (!d.derived) new Doc(d, env()).blocks(d.document?.blocks, doc);
  if (row.sessions?.length) doc.append(sessions(row.sessions));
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
      pills.push(h("button", { class: "pill", tip: goal?.branch || null, onclick: () => call("SelectGoal", d.goalId).catch(failed) },
        icon("target"), h("span", { text: goal?.headline || row.goalTitle || d.goalId })));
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

function meta(d, row) {
  const agents = row.agents || [];
  return h("div", { class: "meta" },
    agents.length ? [h("span", { class: "marks" }, agents.map(mark)), h("span", { text: agents.map(agentName).join(", ") }), h("span", { class: "sep", text: "·" })] : null,
    h("span", { class: "time", tip: stamp(d.updatedAt || row.updatedAt), text: since(d.updatedAt || row.updatedAt) }));
}

function sessions(list) {
  return h("div", { class: "sessions" }, h("h4", { text: T("hands") }), h("div", { class: "session-list" }, list.map((s) =>
    h("button", { class: "session", tip: s.id, onclick: () => call("OpenSession", s.id).catch(failed) },
      h("i", { class: "status " + s.status + (s.unread ? " unread" : "") }),
      mark(s.agent),
      h("span", null, h("div", { class: "t", text: s.title }), s.activity ? h("div", { class: "a", text: s.activity }) : null),
      h("span", { class: "s", text: T("session." + s.status) })))));
}

// ---- Comments ----

function comments(d) {
  const threads = d.comments?.threads || [];
  const n = threads.reduce((a, t) => a + (t.comments?.length || 0), 0);
  const box = h("section", { class: "comments", "aria-label": T("comments") },
    h("h4", null, T("comments"), n ? h("span", { class: "n", text: String(n) }) : null));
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

function author(c) {
  if (c.agentId) return agentName(c.agentId);
  return c.role === "human" ? T("you") : T("orb");
}

function avatar(c) {
  if (c.agentId) return h("span", { class: "avatar" }, mark(c.agentId));
  if (c.role === "human") return h("span", { class: "avatar human", text: T("you").slice(0, 1) });
  return h("span", { class: "avatar orb" });
}

// body shows a comment's text with its @mentions set in weight.
function body(text) {
  const el = h("div", { class: "body" });
  for (const part of String(text || "").split(/(@[a-zA-Z0-9][\w-]{0,63})/)) {
    el.append(part.startsWith("@") ? h("span", { class: "at", text: part }) : part);
  }
  return el;
}

function comment(c, t, root) {
  return h("div", { class: "comment" + (c.pending ? " pending" : "") }, avatar(c), h("div", null,
    h("div", { class: "who" }, h("b", { text: author(c) }),
      c.role !== "human" ? h("span", { class: "role", text: T("role." + c.role) }) : null,
      h("span", { class: "time", tip: stamp(c.createdAt), text: since(c.createdAt) })),
    root && t.quote ? h("div", { class: "quote", onclick: () => flash(t.blockId) }, h("span", { text: t.quote })) : null,
    body(c.text),
    (c.evidenceRefs?.length || root) ? h("div", { class: "actions" },
      c.evidenceRefs?.length ? refs(c.evidenceRefs) : null,
      root ? h("button", { class: "link", onclick: () => { S.replyTo = t.id; S.quote = null; renderComposer(); focusInput(); } }, T("reply")) : null) : null));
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
    type: "text", placeholder: T("commentHint"), "aria-label": T("commentHint"), value: S.draft, spellcheck: "false",
    oninput: (e) => { S.draft = e.target.value; updateMention(e.target); syncSend(); },
    onkeydown: (e) => onKey(e),
  });
  const send = h("button", { class: "send", "aria-label": T("send"), tip: T("send"), onclick: () => submit() }, icon("arrow-up"));
  const field = h("div", { class: "field" }, input);
  const syncSend = () => { if (S.draft.trim()) { if (!send.isConnected) field.append(send); } else send.remove(); };
  syncSend();
  const context = [];
  if (S.replyTo) {
    const t = d.comments?.threads?.find((x) => x.id === S.replyTo);
    context.push(h("div", { class: "context" }, icon("corner-down-right"), h("span", { text: T("reply") + " · " + (t ? author(t.comments[0]) : "") }),
      h("button", { class: "ghost", tip: T("close"), "aria-label": T("close"), onclick: () => { S.replyTo = ""; renderComposer(); } }, icon("x"))));
  } else if (S.quote) {
    context.push(h("div", { class: "context" }, icon("message-circle"), h("span", { class: "q", text: "“" + S.quote.quote + "”" }),
      h("button", { class: "ghost", tip: T("close"), "aria-label": T("close"), onclick: () => { S.quote = null; renderComposer(); } }, icon("x"))));
  }
  const review = h("button", { class: "review", tip: T("askReviewD"), onclick: () => askReview() }, icon("user-check"), T("askReview"));
  composerEl.replaceChildren(h("div", { class: "inner" }, context, h("div", { class: "compose" }, field, review)));
  if (S.mention) composerEl.append(mentionList());
}

function focusInput() {
  composerEl?.querySelector("input")?.focus();
}

function updateMention(input) {
  const upto = input.value.slice(0, input.selectionStart ?? input.value.length);
  const m = /(?:^|\s)@([\w-]*)$/.exec(upto);
  const prev = S.mention;
  if (m) {
    const options = (S.ctx.mentions || []).filter((a) => a.id.startsWith(m[1].toLowerCase()));
    S.mention = options.length ? { query: m[1], options, index: Math.min(prev?.index || 0, options.length - 1) } : null;
  } else S.mention = null;
  composerEl.querySelector(".mentions")?.remove();
  if (S.mention) composerEl.append(mentionList());
}

function mentionList() {
  return h("div", { class: "mentions", role: "listbox" }, S.mention.options.map((a, i) =>
    h("button", { role: "option", "aria-selected": i === S.mention.index, onmousedown: (e) => { e.preventDefault(); pickMention(a.id); } },
      mark(a.id), h("span", { class: "id", text: "@" + a.id }), h("span", { class: "name", text: a.name }))));
}

function pickMention(id) {
  const input = composerEl.querySelector("input");
  const at = input.selectionStart ?? input.value.length;
  const before = input.value.slice(0, at).replace(/@([\w-]*)$/, "@" + id + " ");
  S.draft = before + input.value.slice(at);
  S.mention = null;
  renderComposer();
  const next = composerEl.querySelector("input");
  next.focus();
  next.setSelectionRange(before.length, before.length);
}

function onKey(e) {
  if (S.mention) {
    const n = S.mention.options.length;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      S.mention.index = (S.mention.index + (e.key === "ArrowDown" ? 1 : n - 1)) % n;
      composerEl.querySelector(".mentions")?.replaceWith(mentionList());
      return;
    }
    if (e.key === "Enter" || e.key === "Tab") { e.preventDefault(); pickMention(S.mention.options[S.mention.index].id); return; }
    if (e.key === "Escape") { S.mention = null; composerEl.querySelector(".mentions")?.remove(); return; }
  }
  if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); submit(); }
  if (e.key === "Escape") { S.replyTo = ""; S.quote = null; renderComposer(); }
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
  const text = S.draft.trim();
  const d = S.detail;
  if (!text || !d) return;
  const parent = S.replyTo, quote = S.quote;
  optimistic(text);
  S.draft = ""; S.replyTo = ""; S.quote = null; S.mention = null;
  renderStage(true);
  try {
    await call("PostComment", d.kind, d.id, text, parent, quote?.blockId || "", quote?.quote || "");
  } catch (err) {
    failed(err);
    S.draft = text;
  }
  loadDetail();
}

async function askReview() {
  const d = S.detail;
  if (!d) return;
  const text = S.draft.trim() || T("reviewAsk");
  const parent = S.replyTo;
  optimistic(text);
  S.draft = ""; S.replyTo = ""; S.quote = null; S.mention = null;
  renderStage(true);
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

function onListKey(e) {
  if (e.target.closest("input, textarea")) return;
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
  document.addEventListener("mouseup", () => setTimeout(onSelection, 0));
  document.addEventListener("keydown", onListKey);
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
  applyTheme(await call("GetThemeLang"));
  await loadContext();
  const focus = await call("GetFocus");
  await loadFeed();
  if (focus?.id) focusTarget(focus);
}

boot().catch((err) => {
  renderMaster();
  $("stage").replaceChildren(h("div", { class: "pick", text: T("failed") }));
  console.warn("feed shell", String(err));
});
