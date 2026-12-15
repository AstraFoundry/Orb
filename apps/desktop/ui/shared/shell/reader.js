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
  awake = false;
const drafts = new Map(),
  attempts = new Map(),
  decoded = new Map();
const T = (key) => labels[key] || key;
const id = () => Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");
const text = (tag, value, cls) => h(tag, { class: cls, text: value });
const btn = (key, fn, cls) => h("button", { type: "button", class: cls, onclick: fn, text: T(key) });
const ib = (key, glyph, fn) => h("button", { type: "button", title: T(key), "aria-label": T(key), onclick: fn }, icon(glyph));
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
function notify(key, button, fn) {
  clearTimeout(toastTimer);
  feedback.replaceChildren(T(key));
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
  statusLine.replaceChildren(T("failed"), btn("retry", retry));
}
function banner() {
  statusLine.replaceChildren();
  if (incoming)
    statusLine.append(
      btn(incoming, () => {
        active = null;
        load(mode);
      }),
    );
  else if (page.profile.paused) statusLine.append(btn("paused", settings));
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
  let input = head.querySelector("input");
  if (input) {
    input.remove();
    clearTimeout(searchTimer);
    query = "";
    load(mode);
    return;
  }
  if (active) back();
  input = h("input", {
    type: "search",
    placeholder: T("search"),
    "aria-label": T("search"),
    oninput: () => {
      query = input.value.trim().toLowerCase();
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => load(mode), 180);
    },
  });
  head.append(input);
  input.focus();
}
function byline(st) {
  return h(
    "div",
    { class: "byline" },
    text("b", st.author),
    h("time", { datetime: st.at, text: relative(st.at), title: new Date(st.at).toLocaleString(lang) }),
  );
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
for (const dialog of [prefs, choices]) dialog.addEventListener("close", watch);

function reactions(st) {
  const f = st.feedback;
  const react = (key, glyph, value) =>
    h(
      "button",
      { "aria-pressed": String(f.vote === value), onclick: () => mutate(st, { value: f.vote === value ? 0 : value }) },
      icon(glyph),
      T(key),
    );
  const comments = h(
    "button",
    { "aria-label": T("comments"), onclick: () => (active ? join() : read(st, true)) },
    icon("message-circle"),
    String(st.comments || 0) + " " + T("comments"),
  );
  return h(
    "div",
    { class: "reactions", "data-reactions": st.id },
    react("like", "thumb-up", 1),
    react("dislike", "thumb-down", -1),
    comments,
    h(
      "button",
      {
        title: T(f.saved ? "remove" : "save"),
        "aria-label": T(f.saved ? "remove" : "save"),
        "aria-pressed": String(f.saved),
        onclick: () => mutate(st, { saved: !f.saved }),
      },
      icon("bookmark"),
    ),
    ib("options", "more", () => options(st)),
  );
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
        mutate(st, intent.saved !== undefined ? { saved: prior.saved } : { value: prior.vote, reason: prior.reason || "" }, true),
      );
    if (intent.value === -1 && !intent.reason && !undo) options(st, true);
  } catch (err) {
    if (String(err).includes("conflict")) fail(() => load(mode));
    else fail(() => mutate(st, intent, undo, requestId));
  }
}
function options(st, reasons = false) {
  const form = h("form", { method: "dialog" });
  const option = (key, fn) =>
    form.append(
      btn(key, () => {
        choices.close();
        fn();
      }),
    );
  if (reasons) {
    for (const key of ["duplicate", "evidence", "source", "topic"]) option(key, () => mutate(st, { value: -1, reason: key }));
  } else {
    form.append(
      text("h2", T("why")),
      text("p", st.why),
      text("p", (st.signals || []).map(T).join(" · ")),
      text("p", new URL(st.source).hostname),
    );
    option("read", () => call("OpenURL", st.source));
    option("blockTopic", () => apply({ ...page.profile, mutedTopics: [...(page.profile.mutedTopics || []), st.topic] }));
    option("blockSource", () => apply({ ...page.profile, mutedSources: [...(page.profile.mutedSources || []), st.source] }));
    option("delete", async () => {
      try {
        await call("Delete", st.id, true);
        load(mode);
      } catch {
        fail(() => options(st));
      }
    });
  }
  option("close", () => {});
  choices.replaceChildren(form);
  stopSeen();
  choices.showModal();
}
function drawList() {
  stopSeen();
  prefetch.disconnect();
  const rows = [];
  for (const st of page.stories) {
    if (!decoded.has(st.id) || (mode === "saved" && !st.feedback.saved)) continue;

    const img = decoded.get(st.id);
    const headline = h("button", { class: "headline", text: st.title, onclick: () => read(st) });
    const row = h(
      "article",
      { class: rows.length ? "standard" : "lead", "data-story": st.id },
      h("figure", {}, img),
      h("section", {}, byline(st), h("h2", {}, headline), text("p", st.summary), reactions(st)),
    );
    rows.push(row);
  }
  if (!rows.length) {
    const empty = h("div", { class: "empty" }, text("h2", T("empty")));
    if (!page.profile.sources?.length) empty.append(btn("setup", settings, "primary"));
    rows.push(empty);
  }
  if (page.cursor) rows.push(btn("more", () => load(mode, true), "load-next primary"));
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
function showArticle() {
  const st = active,
    p = st.preview;
  const img = decoded.get(st.id);
  const body = h(
    "section",
    { class: "story" },
    btn("back", back, "text-action"),
    text("h1", st.title),
    byline(st),
    h("figure", {}, img),
    text("small", (p.kind === "illustration" ? T("illustration") + " · " : "") + p.credit + " · " + p.alt),
    text("p", st.summary),
    text("aside", st.why),
    reactions(st),
    text("h2", T("fact")),
    text("blockquote", st.quote),
    h(
      "button",
      { class: "text-action", onclick: () => call("OpenURL", st.source) },
      icon("globe"),
      new URL(st.source).hostname + " · " + new Date(st.sourceAt).toLocaleString(lang),
      icon("arrow-up-right"),
    ),
  );
  const parts = article.document.blocks.filter((b) => b.tag === "p");
  for (const [index, key] of [
    [2, "analysis"],
    [3, "limit"],
  ])
    if (parts[index]) {
      const block = parts[index],
        p = text("p", block.text);
      body.append(text("h2", T(key)), p);
      if (block.id)
        body.append(
          btn(
            "quote",
            () => {
              const range = window.getSelection();
              const selection =
                range && p.contains(range.anchorNode) && p.contains(range.focusNode) ? range.toString().trim() : "";
              join("", { blockId: block.id, quote: (selection || block.text).slice(0, 1600) });
            },
            "text-action",
          ),
        );
    }
  for (const thread of article.comments.threads || []) {
    const c = thread.comments[0];
    if (c?.id.startsWith("correction-") && c.role !== "human")
      body.append(text("h2", T("correction")), text("blockquote", c.text));
  }
  const discussion = h("div", { id: "discussion" });
  body.append(discussion);
  main.replaceChildren(body);
  comments();
  body.querySelector("button")?.focus({ preventScroll: true });
}
let replying = "",
  quote = null;
function join(parent = "", anchor = null) {
  replying = parent;
  quote = anchor;
  comments();
  main.querySelector("textarea")?.focus();
}
function comments() {
  const panel = main.querySelector("#discussion");
  if (!panel) return;
  const st = active;
  const comment = (c) =>
    h(
      "div",
      { class: c.parentId ? "response" : "" },
      h(
        "div",
        { class: "byline" },
        text("b", c.role === "human" ? T("you") : c.agentId || st.author),
        text("time", relative(c.createdAt)),
      ),
      text("p", c.text),
      btn("reply", () => join(c.id), "text-action"),
      c.role === "human" && btn("reviewRequest", () => editFeed(c.text), "text-action"),
    );
  const key = JSON.stringify([st.id, replying, quote]);
  const input = h("textarea", {
    placeholder: T("draft"),
    "aria-label": T("draft"),
    oninput: () => {
      drafts.set(key, input.value);
      attempts.delete(key);
    },
  });
  input.value = drafts.get(key) || "";
  const threads = article.comments.threads || [];
  const parent = threads.flatMap((t) => t.comments).find((c) => c.id === replying);
  const compose = h(
    "div",
    {},
    parent && text("blockquote", parent.text),
    quote && text("blockquote", quote.quote),
    input,
    h(
      "div",
      { class: "read-actions" },
      btn("send", () => send(false), "primary"),
      btn("delegate", () => send(true)),
      (parent || quote) && btn("close", () => join()),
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
    text("h2", T("comments")),
    ...threads.map((t) => h("div", { class: "thread" }, t.quote && text("blockquote", t.quote), t.comments.map(comment))),
    compose,
  );
  const snapshot = article.comments.snapshot;
  st.comments = snapshot;
  if (snapshot > 0 && awake && !document.hidden)
    call("Receipts", [], { [st.id]: snapshot })
      .then(() => {
        st.feedback.readThrough = snapshot;
      })
      .catch(() => fail(() => comments()));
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

function readingControls(form, profile, values) {
  const status = h("div", { role: "status" });
  const rules = h("div", { class: "rule-list" });
  const box = h("section", { class: "reading-controls" }, rules, status);
  let draft = profile.instructions || "",
    undo = false,
    seq = 0;
  const actions = form.querySelector(".read-actions");
  const submit = actions.querySelector("[type=submit]");
  const refresh = btn("checkNow", () => {
    if (form.reportValidity()) apply({ ...values(), instructions: draft, action: "refresh" });
  });
  async function preview(markdown, restore = false) {
    const current = ++seq;
    submit.disabled = refresh.disabled = true;
    try {
      const result = await call("Preview", markdown);
      if (current !== seq) return;
      draft = markdown;
      undo = restore;
      submit.disabled = false;
      refresh.disabled = submit.disabled || undo || form.elements.pause.checked;
      rules.replaceChildren();
      for (const r of result.rules || []) {
        rules.append(
          h(
            "div",
            { class: "preference" },
            text("span", T("rule_" + r.kind)),
            text("b", r.value),
            r.until && text("small", T("until") + " " + new Date(r.until).toLocaleDateString(lang)),
          ),
        );
      }
      status.textContent = restore || markdown !== (profile.instructions || "") ? T("reviewHint") : "";
    } catch {
      if (current === seq) status.textContent = T("ruleInvalid");
    }
  }
  preview(draft);
  const files = h("details", {}, text("summary", T("manage")));
  if (profile.history?.length) files.append(btn("restore", () => preview(profile.history[0], true)));
  const input = h("input", { type: "file", accept: ".md,text/markdown,text/plain", hidden: true });
  input.onchange = async () => {
    try {
      const file = input.files[0];
      if (!file) return;
      submit.disabled = refresh.disabled = true;
      ++seq;
      if (file.size > 8192) {
        status.textContent = T("ruleInvalid");
        return;
      }
      await preview(await file.text());
    } catch {
      status.textContent = T("failed");
    }
  };
  files.append(
    input,
    btn("import", () => input.click()),
    btn("export", () => {
      const url = URL.createObjectURL(new Blob([draft], { type: "text/markdown" }));
      h("a", { href: url, download: "FEED.md" }).click();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
    }),
  );
  if (draft || profile.history?.length)
    files.append(
      btn("forget", () => {
        status.replaceChildren(btn("forgetConfirm", () => apply({ ...profile, action: "forget" })));
      }),
    );
  files.append(
    btn("reset", () => {
      status.replaceChildren(btn("resetConfirm", () => apply(profile, true), "text-action"));
    }),
  );
  const signals = h("details", { hidden: true }, text("summary", T("recentSignals")));
  const schedule = text("small", "");
  function populate(fresh) {
    if (fresh.profile.revision !== profile.revision) {
      ++seq;
      submit.disabled = refresh.disabled = true;
      status.textContent = T("conflict");
      return;
    }
    for (const s of fresh.signals || []) {
      if (new Date(s.expires) < new Date()) continue;
      const row = h(
        "div",
        { class: "signal" },
        text("b", (s.weight > 0 ? "+ " : "− ") + s.value),
        text("small", T("until") + " " + new Date(s.expires).toLocaleDateString(lang)),
        btn("clearVote", async () => {
          try {
            const next = await call("Vote", s.id, { requestId: id(), value: 0, base: s.revision });
            const st = page.stories.find((x) => x.id === s.id);
            if (st) {
              st.feedback = next;
              if (!active) drawList();
              else if (st === active) showArticle();
            }
            row.remove();
            incoming = "adjusted";
            banner();
          } catch {
            status.textContent = T("conflict");
          }
        }),
      );
      if (s.kind === "topic")
        row.append(btn("pin", () => editFeed(T(s.weight > 0 ? "rule_focus" : "rule_less") + " " + s.value)));
      signals.append(row);
      signals.hidden = false;
    }
    const e = fresh.edition;
    schedule.textContent = profile.paused
      ? T("paused")
      : e?.next
        ? [
            T("edition") + " " + (new Date(e.next) <= new Date() ? T("checkDue") : new Date(e.next).toLocaleString(lang)),
            e.outcome && T(e.outcome === "failed" ? "checkFailed" : e.outcome),
          ]
            .filter(Boolean)
            .join(" · ")
        : "";
  }
  box.append(signals, files);
  form.insertBefore(box, form.children[1]);
  form.querySelector(".delivery").append(h("div", { class: "schedule" }, schedule, refresh));
  form.elements.pause.onchange = () => {
    refresh.disabled = submit.disabled || undo || form.elements.pause.checked;
  };
  form.onsubmit = (e) => {
    e.preventDefault();
    if (!submit.disabled) apply(undo ? { ...profile, action: "undo" } : { ...values(), instructions: draft });
  };
  call("Page", mode, "", query)
    .then(populate)
    .catch(() => {
      status.textContent = T("failed");
    });
}

function settings() {
  const p = { ...page.profile };
  const form = h(
    "form",
    {},
    h(
      "div",
      { class: "preference-title" },
      text("h2", T("controls")),
      btn("edit", () => editFeed(), "feed-edit"),
    ),
  );
  function field(key, type = "text", min, max) {
    const el = h(type === "urls" ? "textarea" : "input", { name: key, type: type === "urls" ? null : type, min, max });
    const value = p[key];
    if (type === "checkbox") el.checked = !!value;
    else el.value = Array.isArray(value) ? value.join(type === "urls" ? "\n" : ", ") : (value ?? "");
    return h("label", {}, type === "checkbox" ? [el, " ", T(key)] : [T(key), el]);
  }
  const map = {
    sources: "sources",
    interests: "interests",
    pause: "paused",
    alerts: "alerts",
    interval: "intervalMinutes",
    start: "quietStart",
    end: "quietEnd",
    mutedTopics: "mutedTopics",
    mutedSources: "mutedSources",
  };
  for (const [key, property] of Object.entries(map)) if (key !== property) p[key] = p[property];
  form.append(
    field("interests"),
    field("sources", "urls"),
    field("interval", "number", 5, 1440),
    field("pause", "checkbox"),
    field("alerts", "checkbox"),
    h("div", { class: "hours" }, field("start", "number", 0, 23), field("end", "number", 0, 23)),
    field("mutedTopics"),
    field("mutedSources", "urls"),
  );
  const out = () =>
    Object.fromEntries(
      Object.keys(map).map((key) => {
        const input = form.elements.namedItem(key);
        const v =
          input.type === "checkbox"
            ? input.checked
            : input.type === "number"
              ? input.valueAsNumber
              : input.value
                  .split(input.tagName === "TEXTAREA" ? /\n/ : /[,，]/)
                  .map((s) => s.trim())
                  .filter(Boolean);
        return [map[key], v];
      }),
    );
  form.append(
    h(
      "div",
      { class: "read-actions" },
      btn("cancel", () => prefs.close()),
      h("button", { type: "submit", class: "primary", text: T("apply") }),
    ),
  );
  const delivery = h("details", { class: "delivery", open: !p.sources?.length }, text("summary", T("delivery")));
  delivery.append(...form.querySelectorAll(":scope > label, :scope > .hours"));
  form.insertBefore(delivery, form.querySelector(".read-actions"));
  delivery.append(text("p", T("privacy")));
  readingControls(form, page.profile, () => ({ ...out(), revision: p.revision }));
  prefs.replaceChildren(form);
  stopSeen();
  prefs.showModal();
}
function invalidatePermissions() {
  clearTimeout(expiryTimer);
  ++generation;
  active = article = null;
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
    }
    if (e.key === "Escape" && !choices.open && !prefs.open) {
      if (active) back();
      else if (head.querySelector("input")) toggleSearch();
    }
  });
  target = await call("Focus");
  awake = await call("Active");
  await load(target ? "latest" : mode);
}
boot().catch(() => fail(boot));
