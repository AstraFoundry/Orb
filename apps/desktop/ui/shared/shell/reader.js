"use strict";

// The host owns navigation. This document owns only the reader, including
// its drafts and frozen list. There is no work or permission bridge here.
const call = (name, ...args) => window.mygo.call("FeedBridge." + name, ...args);
const paper = document.querySelector("#paper"),
  head = document.querySelector("#head");
const main = document.querySelector("#reading"),
  statusLine = document.querySelector("#status");
const feedback = document.querySelector("#feedback"),
  prefs = document.querySelector("#prefs"),
  choices = document.querySelector("#choices");
let lang = "en",
  labels = {},
  mode = "for-you",
  page = { stories: [], profile: {} },
  active = null,
  article = null,
  query = "";
let generation = 0,
  pending = false,
  incoming = false,
  previousTop = 0,
  toastTimer,
  expiryTimer,
  target = "",
  awake = false,
  reasonStoryId = "",
  lastReceipt = "";
const drafts = new Map(),
  attempts = new Map(),
  decoded = new Map();
const T = (key) => labels[key] || key;
const id = () => Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");
const text = (tag, value, cls) => h(tag, { class: cls, text: value });
const btn = (key, fn, cls) => h("button", { type: "button", class: cls, onclick: fn, text: T(key) });
const ib = (key, glyph, fn, cls = "icon-button") =>
  h("button", { type: "button", class: cls, "aria-label": T(key), "data-tip": T(key), onclick: fn }, icon(glyph));
const hostOf = (raw) => {
  try {
    return new URL(raw).hostname;
  } catch {
    return "";
  }
};
const relative = (at) => {
  const m = Math.round((new Date(at) - Date.now()) / 60000);
  if (Math.abs(m) < 1) return T("now");
  const f = new Intl.RelativeTimeFormat(lang, { numeric: "auto" });
  return Math.abs(m) < 60
    ? f.format(m, "minute")
    : Math.abs(m) < 1440
      ? f.format(Math.round(m / 60), "hour")
      : f.format(Math.round(m / 1440), "day");
};
function formatShortDate(at) {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(lang, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}
function notify(key, button, fn) {
  clearTimeout(toastTimer);
  feedback.replaceChildren(text("span", T(key)));
  if (button)
    feedback.append(
      btn(button, () => {
        feedback.replaceChildren();
        fn();
      }),
    );
  toastTimer = setTimeout(() => feedback.replaceChildren(), 7000);
}
function fail(retry) {
  statusLine.replaceChildren(
    h(
      "div",
      { class: "status-pill" },
      h("span", { class: "status-dot failed", "aria-hidden": "true" }),
      text("span", T("failed")),
      btn("retry", retry, "status-action"),
    ),
  );
}
function banner() {
  statusLine.replaceChildren();
  if (incoming)
    statusLine.append(
      h(
        "div",
        { class: "status-pill" },
        h("span", { class: "status-dot", "aria-hidden": "true" }),
        btn(incoming, () => {
          active = null;
          load(mode);
        }),
      ),
    );
  else if (page.profile.paused)
    statusLine.append(
      h(
        "div",
        { class: "status-pill" },
        h("span", { class: "status-dot paused", "aria-hidden": "true" }),
        btn("paused", settings),
      ),
    );
}
function drawHead() {
  const tools = h(
    "div",
    { class: "utility" },
    btn("edit", () => editFeed(), "feed-edit"),
    ib("search", "search", toggleSearch),
    ib("controls", "sliders", settings),
  );
  head.replaceChildren(
    text("strong", T("title")),
    h(
      "nav",
      {},
      ["for-you", "latest", "discussions", "saved"].map((key) =>
        h("button", {
          type: "button",
          "aria-pressed": String(mode === key && !active),
          text: T(key),
          onclick: () => {
            query = "";
            load(key);
          },
        }),
      ),
    ),
    tools,
  );
}
let searchTimer;
function toggleSearch() {
  const existing = head.querySelector(".search-slot");
  if (existing) {
    existing.remove();
    clearTimeout(searchTimer);
    query = "";
    load(mode);
    return;
  }
  if (active) back();
  const input = h("input", {
    type: "search",
    placeholder: T("search"),
    "aria-label": T("search"),
    oninput: () => {
      query = input.value.trim().toLowerCase();
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => load(mode), 180);
    },
  });
  const slot = h(
    "div",
    { class: "search-slot" },
    h("div", { class: "search-field-wrap" }, icon("search"), input),
    ib("close", "x", toggleSearch),
  );
  head.append(slot);
  input.focus();
}
function byline(st, cls = "byline") {
  const items = [text("b", st.author)];
  if (st.topic) items.push(text("span", st.topic, "topic"));
  items.push(h("time", { datetime: st.at, text: relative(st.at), title: new Date(st.at).toLocaleString(lang) }));
  return h("div", { class: cls }, ...items);
}
async function decode(st) {
  const p = st.preview;
  if (!p?.alt || !p.small?.startsWith("data:image/")) return false;
  try {
    let img = decoded.get(st.id);
    if (!img || img.src !== p.small) {
      img = new Image();
      img.alt = p.alt;
      img.src = p.small;
      img.style.objectFit = p.fit === "cover" ? "cover" : "contain";
      await img.decode();
      if (!img.naturalWidth) return false;
      decoded.set(st.id, img);
    }
    return true;
  } catch {
    return false;
  }
}
async function promote(st, img) {
  if (!st.preview.asset || !img.isConnected || img.dataset.promoted) return;
  img.dataset.promoted = "1";
  try {
    const src = await call("Image", st.id, st.preview.asset);
    if (!src.startsWith("data:image/")) return;
    const large = new Image();
    large.src = src;
    await large.decode();
    if (img.isConnected && large.naturalWidth) img.src = src;
  } catch {
    /* The verified small rendition remains in place. */
  }
}
const prefetch = new IntersectionObserver(
  (entries) => {
    for (const entry of entries)
      if (entry.isIntersecting) {
        const st = page.stories.find((st) => st.id === entry.target.dataset.story);
        if (st) promote(st, entry.target.querySelector("img"));
        prefetch.unobserve(entry.target);
      }
  },
  { root: paper, rootMargin: "100% 0px" },
);

// Seen is independent of opening, voting and discussion. A single clipped
// frame, hidden tab or route change interrupts the continuous second.
const starts = new Map(),
  receipts = new Set(),
  seen = new Set();
let animation = 0,
  flushTimer;
function stopSeen() {
  starts.clear();
  cancelAnimationFrame(animation);
  animation = 0;
}
function checkSeen() {
  animation = 0;
  if (document.hidden || !awake || active || prefs.open || choices.open) {
    stopSeen();
    return;
  }
  const top = head.getBoundingClientRect().bottom,
    bottom = paper.getBoundingClientRect().bottom;
  const now = performance.now();
  for (const el of main.querySelectorAll("article")) {
    const key = el.dataset.story;
    if (seen.has(key)) continue;
    const r = el.getBoundingClientRect(),
      img = el.querySelector("img");
    const visible = Math.max(0, Math.min(bottom, r.bottom) - Math.max(top, r.top));
    if (!img?.complete || !img.naturalWidth || r.height < 1 || visible < 0.75 * Math.min(r.height, bottom - top)) {
      starts.delete(key);
      continue;
    }
    if (!starts.has(key)) starts.set(key, now);
    if (now - starts.get(key) >= 1000) {
      starts.delete(key);
      seen.add(key);
      receipts.add(key);
      clearTimeout(flushTimer);
      flushTimer = setTimeout(flush, 350);
    }
  }
  if (starts.size) animation = requestAnimationFrame(checkSeen);
}
async function flush() {
  const ids = Array.from(receipts).slice(0, 100);
  if (!ids.length) return;
  try {
    await call("Receipts", ids, {});
    for (const key of ids) receipts.delete(key);
  } catch {}
  if (receipts.size) flushTimer = setTimeout(flush, 4000);
}
function watch() {
  if (!animation) animation = requestAnimationFrame(checkSeen);
}
paper.addEventListener("scroll", watch, { passive: true });
window.addEventListener("resize", watch);
document.addEventListener("visibilitychange", () => {
  stopSeen();
  watch();
});
for (const dialog of [prefs, choices]) {
  dialog.addEventListener("close", watch);
  dialog.addEventListener("click", (e) => {
    if (e.target === dialog) dialog.close();
  });
}

function reactions(st) {
  const f = st.feedback;
  const react = (key, glyph, value) =>
    h(
      "button",
      {
        type: "button",
        "aria-label": T(key),
        "data-tip": T(key),
        "aria-pressed": String(f.vote === value),
        onclick: () => mutate(st, { value: f.vote === value ? 0 : value }),
      },
      icon(glyph),
    );
  const count = st.comments || 0;
  const commentsBtn = h(
    "button",
    {
      type: "button",
      "aria-label": T("comments"),
      "data-tip": T("comments"),
      onclick: () => (active ? join() : read(st, true)),
    },
    icon("message-circle"),
    count > 0 && text("span", String(count), "comment-count"),
  );
  return h(
    "div",
    { class: "reactions", "data-reactions": st.id },
    react("like", "thumb-up", 1),
    react("dislike", "thumb-down", -1),
    commentsBtn,
    h(
      "button",
      {
        type: "button",
        class: "save-btn",
        "aria-label": T(f.saved ? "remove" : "save"),
        "data-tip": T(f.saved ? "remove" : "save"),
        "aria-pressed": String(f.saved),
        onclick: () => mutate(st, { saved: !f.saved }),
      },
      icon("bookmark"),
    ),
    ib("options", "more", () => options(st)),
  );
}
function closeInlineReasons() {
  reasonStoryId = "";
  for (const el of main.querySelectorAll(".inline-reasons")) el.remove();
}
function showInlineReasons(st) {
  closeInlineReasons();
  const anchor = main.querySelector('[data-reactions="' + CSS.escape(st.id) + '"]');
  if (!anchor) return;
  reasonStoryId = st.id;
  const strip = h(
    "div",
    { class: "inline-reasons", role: "group", "aria-label": T("dislike") },
    ["duplicate", "evidence", "source", "topic"].map((key) =>
      btn(
        key,
        () => {
          closeInlineReasons();
          mutate(st, { value: -1, reason: key });
        },
        "reason-pill",
      ),
    ),
    ib("close", "x", closeInlineReasons),
  );
  anchor.after(strip);
  strip.querySelector("button")?.focus({ preventScroll: true });
}
async function mutate(st, intent, undo = false, requestId = id()) {
  const prior = st.feedback;
  try {
    const next = await call("Vote", st.id, { ...intent, base: prior.revision, requestId });
    if (st.feedback.revision > next.revision) return;
    st.feedback = next;
    if (mode === "for-you" && intent.value !== undefined) {
      incoming = "adjusted";
      banner();
    }
    const el = main.querySelector('[data-reactions="' + CSS.escape(st.id) + '"]');
    const pos = el ? [...el.children].indexOf(document.activeElement) : -1;
    const replacement = reactions(st);
    el?.replaceWith(replacement);
    if (pos >= 0) replacement.children[pos]?.focus({ preventScroll: true });
    if (mode === "saved" && !next.saved && !active) drawList();
    if (!undo)
      notify("updated", "undo", () =>
        mutate(
          st,
          intent.saved !== undefined ? { saved: prior.saved } : { value: prior.vote, reason: prior.reason || "" },
          true,
        ),
      );
    if (intent.value === -1 && !intent.reason && !undo) showInlineReasons(st);
    else if (intent.value !== -1 && reasonStoryId === st.id) closeInlineReasons();
  } catch (err) {
    if (String(err).includes("conflict")) fail(() => load(mode));
    else fail(() => mutate(st, intent, undo, requestId));
  }
}
function options(st) {
  const form = h("form", { method: "dialog" });
  const closeBtn = ib("close", "x", () => choices.close());
  const host = hostOf(st.source);
  const metaParts = [];
  if (st.why) metaParts.push(text("p", st.why));
  const sigText = (st.signals || []).map(T).join(" · ");
  if (sigText) metaParts.push(text("p", sigText));
  if (host) metaParts.push(text("p", host, "mono-num"));
  const row = (key, glyph, fn, destructive = false) =>
    h(
      "button",
      {
        type: "button",
        class: destructive ? "choice-row is-destructive" : "choice-row",
        onclick: () => {
          choices.close();
          fn();
        },
      },
      icon(glyph),
      text("span", T(key)),
    );
  form.append(
    h("div", { class: "choice-head" }, text("h2", T("why")), closeBtn),
    metaParts.length ? h("div", { class: "choice-meta" }, ...metaParts) : null,
    h(
      "div",
      { class: "choice-list" },
      host ? row("read", "arrow-up-right", () => call("OpenURL", st.source)) : null,
      row("blockTopic", "tag", () => apply({ ...page.profile, mutedTopics: [...(page.profile.mutedTopics || []), st.topic] })),
      row("blockSource", "bell-off", () =>
        apply({ ...page.profile, mutedSources: [...(page.profile.mutedSources || []), st.source] }),
      ),
      h("div", { class: "choice-sep", role: "separator" }),
      row(
        "delete",
        "trash",
        async () => {
          try {
            await call("Delete", st.id, true);
            load(mode);
          } catch {
            fail(() => options(st));
          }
        },
        true,
      ),
    ),
  );
  choices.replaceChildren(form);
  stopSeen();
  choices.showModal();
}
function drawList() {
  stopSeen();
  prefetch.disconnect();
  closeInlineReasons();
  const rows = [];
  for (const st of page.stories) {
    if (!decoded.has(st.id) || (mode === "saved" && !st.feedback.saved)) continue;
    const isLead = rows.length === 0;
    const img = decoded.get(st.id);
    const headline = h("button", { type: "button", class: "headline", text: st.title, onclick: () => read(st) });
    const fig = h("figure", {}, img);
    const copyCol = h("section", {}, byline(st), h("h2", {}, headline), text("p", st.summary), reactions(st));
    const row = h(
      "article",
      { class: isLead ? "lead" : "standard", "data-story": st.id },
      isLead ? [fig, copyCol] : [copyCol, fig],
    );
    rows.push(row);
  }
  if (!rows.length) {
    const empty = h(
      "div",
      { class: "empty" },
      h("div", { class: "empty-well" }, icon("book-open")),
      text("h2", T("empty")),
    );
    if (mode === "for-you" && !query) empty.append(text("p", T("setup")));
    rows.push(empty);
  }
  if (page.cursor) rows.push(btn("more", () => load(mode, true), "load-next"));
  main.replaceChildren(...rows);
  for (const row of main.querySelectorAll("article")) prefetch.observe(row);
  watch();
}
// Preserve the current article and scroll position when a temporary rule ends.
function scheduleExpiry() {
  clearTimeout(expiryTimer);
  if (!page.validUntil) return;
  const delay = Date.parse(page.validUntil) - Date.now();
  if (delay > 0) {
    expiryTimer = setTimeout(scheduleExpiry, Math.min(delay, 2147483647));
    return;
  }
  incoming = "adjusted";
  banner();
}
async function load(next, more = false) {
  if (more && page.validUntil && Date.parse(page.validUntil) <= Date.now()) more = false;
  if (more && pending) return;
  const seq = ++generation;
  pending = true;
  const search = head.querySelector("input");
  try {
    const result = await call("Page", next, more ? page.cursor : "", query);
    if (seq !== generation) return;
    const valid = await Promise.all((result.stories || []).map(decode));
    if (seq !== generation) return;
    result.stories = (result.stories || []).filter((_, i) => valid[i]);
    if (more) {
      result.stories = [...page.stories, ...result.stories];
      result.signals = page.signals;
      result.edition = page.edition;
    }
    page = result;
    mode = next;
    active = null;
    article = null;
    lastReceipt = "";
    incoming = false;
    scheduleExpiry();
    for (const key of decoded.keys()) if (!page.stories.some((st) => st.id === key)) decoded.delete(key);
    call("Select", "");
    banner();
    if (!search || (!query && document.activeElement !== search)) drawHead();
    drawList();
    if (!more) paper.scrollTop = 0;
    if (target) {
      const st = page.stories.find((s) => s.id === target);
      if (st) {
        target = "";
        read(st);
      } else if (page.cursor) {
        pending = false;
        return load(mode, true);
      } else {
        target = "";
        fail(() => load(mode));
      }
    }
  } catch {
    if (seq === generation) fail(() => load(next, more));
  } finally {
    if (seq === generation) pending = false;
  }
}
function back() {
  ++generation;
  pending = false;
  const old = active?.id;
  active = null;
  article = null;
  lastReceipt = "";
  call("Select", "");
  drawHead();
  drawList();
  paper.scrollTop = previousTop;
  if (old) main.querySelector('[data-story="' + CSS.escape(old) + '"] .headline')?.focus({ preventScroll: true });
}
async function read(st, discussion = false) {
  const seq = ++generation;
  if (!active) previousTop = paper.scrollTop;
  try {
    const detail = await call("Article", st.id);
    if (seq !== generation) return;
    if (active?.id !== st.id) {
      replying = "";
      quote = null;
      lastReceipt = "";
    }
    active = st;
    article = detail;
    call("Select", st.id);
    stopSeen();
    prefetch.disconnect();
    drawHead();
    showArticle();
    paper.scrollTop = 0;
    if (discussion) join();
  } catch (err) {
    if (seq !== generation) return;
    if (String(err).includes("unavailable")) {
      invalidatePermissions();
      load(mode);
      return;
    }
    fail(() => read(st, discussion));
  }
}
function sourceLinkButton(st) {
  const host = hostOf(st.source);
  const dateText = formatShortDate(st.sourceAt || st.at);
  if (!host) return null;
  return h(
    "button",
    {
      type: "button",
      class: "source-link",
      onclick: () => call("OpenURL", st.source),
    },
    icon("globe"),
    text("span", host),
    dateText && h("span", { class: "sep", "aria-hidden": "true", text: "·" }),
    dateText && text("span", dateText, "mono-num"),
    icon("arrow-up-right"),
  );
}
function showArticle() {
  const st = active,
    p = st.preview || {};
  const img = decoded.get(st.id);
  const captionParts = [];
  if (p.kind === "illustration") captionParts.push(T("illustration"));
  if (p.credit) captionParts.push(p.credit);
  const captionText = captionParts.length ? captionParts.join(" · ") : p.alt || "";
  const sourceBtn = sourceLinkButton(st);
  const body = h(
    "section",
    { class: "story" },
    h("button", { type: "button", class: "text-action back-btn", onclick: back }, icon("arrow-left"), text("span", T("back"))),
    byline(st, "byline story-kicker"),
    text("h1", st.title),
    st.summary && text("p", st.summary, "story-deck"),
    sourceBtn && h("div", { class: "story-meta-strip" }, sourceBtn),
    img && h("figure", { class: "story-hero" }, img),
    captionText && text("figcaption", captionText, "story-caption"),
    st.why && text("aside", st.why, "why-note"),
    st.quote &&
      h(
        "div",
        { class: "editorial-block evidence-block" },
        text("h2", T("fact")),
        text("blockquote", st.quote),
        (() => {
          const prov = sourceLinkButton(st);
          return prov ? h("div", { class: "evidence-provenance" }, prov) : null;
        })(),
      ),
  );
  const parts = article.document.blocks.filter((b) => b.tag === "p");
  for (const [index, key] of [
    [2, "analysis"],
    [3, "limit"],
  ])
    if (parts[index]) {
      const block = parts[index],
        para = text("p", block.text);
      const sec = h("div", { class: "editorial-block" }, text("h2", T(key)), para);
      if (block.id)
        sec.append(
          h(
            "button",
            {
              type: "button",
              class: "text-action quote-btn",
              onclick: () => {
                const range = window.getSelection();
                const selection =
                  range && para.contains(range.anchorNode) && para.contains(range.focusNode) ? range.toString().trim() : "";
                join("", { blockId: block.id, quote: (selection || block.text).slice(0, 1600) });
              },
            },
            icon("message-circle"),
            text("span", T("quote")),
          ),
        );
      body.append(sec);
    }
  for (const thread of article.comments.threads || []) {
    const c = thread.comments[0];
    if (c?.id.startsWith("correction-") && c.role !== "human")
      body.append(
        h(
          "div",
          { class: "editorial-block correction-block" },
          h("h2", {}, h("span", { class: "correction-dot", "aria-hidden": "true" }), text("span", T("correction"))),
          text("blockquote", c.text),
        ),
      );
  }
  body.append(h("div", { class: "story-reactions-footer" }, reactions(st)));
  const discussion = h("div", { id: "discussion" });
  body.append(discussion);
  main.replaceChildren(body);
  comments();
  body.querySelector(".back-btn")?.focus({ preventScroll: true });
}
let replying = "",
  quote = null;
function join(parent = "", anchor = null) {
  replying = parent;
  quote = anchor;
  comments();
  main.querySelector("#discussion textarea")?.focus();
}
function commentDepths(list) {
  const byId = new Map(list.map((c) => [c.id, c]));
  const depth = new Map();
  const compute = (c) => {
    if (depth.has(c.id)) return depth.get(c.id);
    if (!c.parentId || !byId.has(c.parentId)) {
      depth.set(c.id, 0);
      return 0;
    }
    const d = Math.min(3, compute(byId.get(c.parentId)) + 1);
    depth.set(c.id, d);
    return d;
  };
  for (const c of list) compute(c);
  return depth;
}
function comments() {
  const panel = main.querySelector("#discussion");
  if (!panel) return;
  const st = active;
  const threads = article.comments.threads || [];
  const totalCount = threads.reduce((sum, t) => sum + (t.comments?.length || 0), 0);
  const renderThread = (t) => {
    const list = t.comments || [];
    const depths = commentDepths(list);
    return h(
      "div",
      { class: "thread" },
      t.quote && text("blockquote", t.quote, "thread-quote"),
      list.map((c) => {
        const d = depths.get(c.id) || (c.parentId ? 1 : 0);
        return h(
          "div",
          {
            class: d > 0 ? "comment-item response" : "comment-item",
            "data-depth": d > 0 ? String(d) : null,
          },
          h(
            "div",
            { class: "byline" },
            text("b", c.role === "human" ? T("you") : c.agentId || st.author),
            h("time", { datetime: c.createdAt, text: relative(c.createdAt) }),
            c.id?.startsWith("correction-") && text("span", T("correction"), "topic"),
          ),
          text("p", c.text),
          h(
            "div",
            { class: "comment-actions" },
            btn("reply", () => join(c.id), "text-action"),
            c.role === "human" && btn("reviewRequest", () => editFeed(c.text), "text-action"),
          ),
        );
      }),
    );
  };
  const key = JSON.stringify([st.id, replying, quote]);
  const input = h("textarea", {
    placeholder: T("draft"),
    "aria-label": T("draft"),
    oninput: () => {
      drafts.set(key, input.value);
      attempts.delete(key);
    },
    onkeydown: (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
        e.preventDefault();
        send(false);
      }
    },
  });
  input.value = drafts.get(key) || "";
  const parent = threads.flatMap((t) => t.comments).find((c) => c.id === replying);
  const contextText = parent?.text || quote?.quote || "";
  const compose = h(
    "div",
    { class: "composer" },
    contextText &&
      h(
        "div",
        { class: "compose-context" },
        text("blockquote", contextText),
        ib("close", "x", () => join()),
      ),
    input,
    h(
      "div",
      { class: "read-actions" },
      btn("delegate", () => send(true), "secondary-pill"),
      btn("send", () => send(false), "primary"),
    ),
  );
  async function send(delegate) {
    if (!input.value.trim() || input.disabled) return;
    const args = attempts.get(key) || { requestId: id(), text: input.value.trim(), parentId: replying, delegate, ...quote };
    attempts.set(key, args);
    input.disabled = true;
    try {
      await call("Discuss", st.id, args);
      drafts.delete(key);
      attempts.delete(key);
      if (active?.id !== st.id) return;
      replying = "";
      quote = null;
      await refreshThread(st);
    } catch (e) {
      input.disabled = false;
      notify(String(e).includes("not-delivered") ? "pending" : "failed", "retry", () => send(delegate));
    }
  }
  panel.replaceChildren(
    h(
      "div",
      { class: "discussion-head" },
      text("h2", T("comments")),
      totalCount > 0 && text("span", String(totalCount), "mono-num"),
    ),
    ...threads.map(renderThread),
    compose,
  );
  const snapshot = article.comments.snapshot;
  st.comments = snapshot;
  const receiptKey = st.id + ":" + snapshot;
  if (snapshot > (st.feedback.readThrough || 0) && receiptKey !== lastReceipt && awake && !document.hidden) {
    lastReceipt = receiptKey;
    call("Receipts", [], { [st.id]: snapshot })
      .then(() => {
        st.feedback.readThrough = snapshot;
      })
      .catch(() => {
        lastReceipt = "";
        fail(() => comments());
      });
  }
}
async function refreshThread(st) {
  const seq = generation;
  try {
    const d = await call("Article", st.id);
    if (active?.id !== st.id || seq !== generation || article.comments.snapshot > d.comments.snapshot) return;
    const focused = main.querySelector("textarea") === document.activeElement;
    const pos = focused ? document.activeElement.selectionStart : 0;
    article = d;
    comments();
    if (focused) {
      const input = main.querySelector("textarea");
      input.focus({ preventScroll: true });
      input.setSelectionRange(pos, pos);
    }
  } catch (err) {
    if (seq !== generation) return;
    if (String(err).includes("unavailable")) {
      invalidatePermissions();
      load(mode);
      return;
    }
    fail(() => refreshThread(st));
  }
}
async function apply(next, reset = false) {
  try {
    await call("Preferences", next, reset);
    prefs.close();
    invalidatePermissions();
    await load(mode);
  } catch (err) {
    const el = prefs.querySelector("[role=status]");
    if (el && prefs.open) el.textContent = T(String(err).includes("conflict") ? "conflict" : "failed");
    else fail(() => apply(next, reset));
  }
}
// Only the reader can send the draft after the native composer opens.
async function editFeed(suggestion = "") {
  try {
    await call("EditPreferences", suggestion);
    prefs.close();
  } catch {
    fail(() => editFeed(suggestion));
  }
}

function settings() {
  const profile = { ...page.profile };
  const initial = profile.instructions || "";
  let draft = initial,
    undo = false,
    conflicted = false,
    seq = 0,
    validateTimer;
  const status = h("div", { role: "status" });
  const submit = h("button", { type: "submit", class: "primary", text: T("apply") });
  const input = h("textarea", {
    name: "instructions",
    class: "prefs-editor",
    placeholder: labels.prefsPlaceholder || "",
    "aria-label": T("controls"),
    oninput: () => {
      draft = input.value;
      undo = false;
      clearTimeout(validateTimer);
      validateTimer = setTimeout(() => validate(draft), 180);
    },
    onkeydown: (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
        e.preventDefault();
        if (!submit.disabled && !conflicted) form.requestSubmit();
      }
    },
  });
  input.value = initial;

  async function validate(markdown, isUndo = false) {
    const current = ++seq;
    if (conflicted) {
      submit.disabled = true;
      return;
    }
    try {
      await call("Preview", markdown);
      if (current !== seq || conflicted) return;
      draft = markdown;
      undo = isUndo;
      submit.disabled = false;
      status.textContent = "";
    } catch {
      if (current !== seq || conflicted) return;
      submit.disabled = true;
      status.textContent = T("ruleInvalid");
    }
  }

  const actions = h(
    "div",
    { class: "read-actions" },
    profile.history?.length > 0 &&
      btn(
        "undo",
        () => {
          const prev = profile.history[0];
          clearTimeout(validateTimer);
          input.value = prev;
          draft = prev;
          validate(prev, true);
          input.focus();
        },
        "text-action prefs-undo",
      ),
    h("div", { class: "prefs-spacer" }),
    btn("cancel", () => prefs.close(), "prefs-cancel"),
    submit,
  );
  const form = h(
    "form",
    {
      onsubmit: (e) => {
        e.preventDefault();
        if (submit.disabled || conflicted) return;
        if (undo) {
          apply({ ...profile, action: "undo" });
          return;
        }
        const next = { ...profile, instructions: input.value };
        delete next.action;
        delete next.history;
        apply(next);
      },
    },
    h(
      "div",
      { class: "preference-title" },
      h(
        "div",
        { class: "prefs-title-group" },
        text("h2", T("controls")),
        labels.prefsHint &&
          h(
            "button",
            {
              type: "button",
              class: "prefs-info",
              "aria-label": T("prefsHint"),
              "data-tip": T("prefsHint"),
            },
            icon("info"),
          ),
      ),
      ib("close", "x", () => prefs.close()),
    ),
    h(
      "div",
      { class: "prefs-body" },
      input,
      profile.paused && text("p", T("paused"), "prefs-hint"),
      status,
    ),
    actions,
  );
  prefs.replaceChildren(form);
  stopSeen();
  prefs.showModal();
  input.focus({ preventScroll: true });
  input.setSelectionRange(input.value.length, input.value.length);
  if (initial) validate(initial);
  call("Page", mode, "", query)
    .then((fresh) => {
      if (!prefs.open) return;
      if (fresh.profile.revision !== profile.revision) {
        conflicted = true;
        ++seq;
        submit.disabled = true;
        status.textContent = T("conflict");
      }
    })
    .catch(() => {
      if (prefs.open && !status.textContent) status.textContent = T("failed");
    });
}
function invalidatePermissions() {
  clearTimeout(expiryTimer);
  ++generation;
  active = article = null;
  lastReceipt = "";
  pending = false;
  target = "";
  decoded.clear();
  seen.clear();
  receipts.clear();
  stopSeen();
  main.replaceChildren();
  page = { stories: [], profile: {} };
  choices.close();
  feedback.replaceChildren();
}
async function applyTheme(th) {
  if (!th) return;
  const root = document.documentElement;
  for (const [key, val] of Object.entries(th.colors || {})) root.style.setProperty(key, val);
  root.dataset.theme = th.dark ? "dark" : "light";
  root.style.colorScheme = root.dataset.theme;
  const next = th.lang === "zh-Hans" ? "zh-Hans" : "en";
  if (lang !== next || !labels.title) {
    lang = next;
    root.lang = next;
    labels = await call("Labels", next);
    drawHead();
    if (active) showArticle();
    else if (page.stories.length) drawList();
  }
}
function focus(key) {
  if (!key) {
    if (active) back();
    watch();
    return;
  }
  if (active?.id === key) return;
  const st = page.stories.find((s) => s.id === key);
  if (st) read(st);
  else {
    target = key;
    load("latest");
  }
}
function isTyping(el) {
  if (!el) return false;
  const tag = el.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
}
function moveStoryFocus(delta) {
  const headlines = [...main.querySelectorAll("article .headline")];
  if (!headlines.length) return;
  const cur = document.activeElement?.closest?.("article")?.querySelector(".headline");
  const idx = cur ? headlines.indexOf(cur) : -1;
  const next = idx < 0 ? 0 : Math.max(0, Math.min(headlines.length - 1, idx + delta));
  headlines[next].focus();
  headlines[next].closest("article")?.scrollIntoView({ block: "nearest" });
}
async function boot() {
  const paths = {
    "thumb-up": "M7 10v11H3V10h4l5-8c3 0 3 2 2 6h5q3 0 2 4l-2 7q-.5 2-3 2H7",
    "thumb-down": "M7 14V3H3v11h4l5 8c3 0 3-2 2-6h5q3 0 2-4l-2-7q-.5-2-3-2H7",
    sliders: "M3 7h9m4 0h5M3 17h4m4 0h10M16 7a2 2 0 1 1-4 0 2 2 0 1 1 4 0M11 17a2 2 0 1 1-4 0 2 2 0 1 1 4 0",
    more: "M4 12h1m6 0h1m6 0h1",
  };
  for (const [key, d] of Object.entries(paths))
    ICONS[key] =
      '<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="' +
      d +
      '"/></svg>';
  await applyTheme(await call("Theme"));
  window.mygo.on("theme:sync", applyTheme);
  window.mygo.on("reader:focus", focus);
  window.mygo.on("reader:active", (visible) => {
    awake = visible;
    stopSeen();
    watch();
  });
  window.mygo.on("reader:search", (value) => {
    if (active) back();
    query = value.trim().toLowerCase();
    if (!head.querySelector("input")) toggleSearch();
    head.querySelector("input").value = query;
    load(mode);
  });
  window.mygo.on("reader:mode", (key) => {
    query = "";
    load(key);
  });
  window.mygo.on("reader:update", (key) => {
    if (key === "preferences") {
      invalidatePermissions();
      load(mode);
      return;
    }
    if (!key) {
      if (active) {
        const st = active;
        call("Page", mode, "", query)
          .then((next) => {
            if (active !== st) return;
            if (next.profile.revision !== page.profile.revision) {
              invalidatePermissions();
              load(mode);
              return;
            }
            refreshThread(st);
          })
          .catch(() => fail(() => refreshThread(st)));
        return;
      }
      const scroll = paper.scrollTop;
      load(mode).then(() => {
        paper.scrollTop = scroll;
      });
      return;
    }
    if (active?.id === key) {
      refreshThread(active);
      return;
    }
    if (!page.stories.some((s) => s.id === key)) {
      incoming = "fresh";
      banner();
    }
  });
  document.addEventListener("keydown", (e) => {
    if (e.metaKey && e.key === "f") {
      e.preventDefault();
      toggleSearch();
      return;
    }
    if (e.key === "Escape") {
      if (reasonStoryId && !choices.open && !prefs.open) {
        const sid = reasonStoryId;
        closeInlineReasons();
        main
          .querySelector('[data-reactions="' + CSS.escape(sid) + '"] button[aria-pressed="true"]')
          ?.focus({ preventScroll: true });
        return;
      }
      if (!choices.open && !prefs.open) {
        if (active) back();
        else if (head.querySelector("input")) toggleSearch();
      }
      return;
    }
    if (choices.open || prefs.open || isTyping(e.target) || e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === "/") {
      e.preventDefault();
      if (!head.querySelector("input")) toggleSearch();
      else head.querySelector("input").focus();
      return;
    }
    if (!active && (e.key === "j" || e.key === "k")) {
      e.preventDefault();
      moveStoryFocus(e.key === "j" ? 1 : -1);
      return;
    }
    if (active && e.key === "r") {
      const box = main.querySelector("#discussion textarea");
      if (box) {
        e.preventDefault();
        box.focus();
        box.scrollIntoView({ block: "nearest" });
      }
    }
  });
  target = await call("Focus");
  awake = await call("Active");
  await load(target ? "latest" : mode);
}
boot().catch(() => fail(boot));
