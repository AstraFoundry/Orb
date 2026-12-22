"use strict";
let workLabels = {},
  pendingCard = null,
  focusedDecisionCard = "";
const W = (key) => workLabels[key] || key;
const workID = () => Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");
const workButton = (key, fn, cls = "work-btn") => h("button", { type: "button", text: W(key), class: cls, onclick: fn });
const requests = new Map(),
  sending = new Set(),
  visits = new Map();
const lanes = ["backlog", "in-progress", "waiting", "done"];
function boardGroups(rows) {
  const view = S.view.goals;
  const done = (r) => ["completed", "retired"].includes(r.state);
  rows = rows.filter((r) => (view === "completed" ? done(r) : !done(r) && (view === "all" || view === r.source)));
  if (view === "all") return projectGroups(rows);
  const ordered = [];
  const sorted = rows.slice().sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
  function add(row, depth) {
    if (ordered.some((i) => i.id === row.id)) return;
    ordered.push({ ...row, depth });
    for (const r of sorted) if (r.parent === row.id) add(r, depth + 1);
  }
  for (const r of sorted) if (!r.parent || !rows.some((x) => x.id === r.parent)) add(r, 0);
  return [{ key: view, label: W(view), rows: ordered }];
}
function popup(title) {
  const body = h("div", { class: "orb-dialog-body" }, h("div", { class: "orb-dialog-head" }, h("h2", { text: title })));
  const dialog = h("dialog", { class: "orb-dialog work-dialog", "aria-label": title }, body);
  dialog.addEventListener("close", () => dialog.remove());
  dialog.addEventListener("click", (e) => {
    if (e.target === dialog) dialog.close();
  });
  dialog.addEventListener("keydown", (e) => e.stopPropagation());
  document.body.append(dialog);
  return { dialog, body };
}
function startGoal() {
  const { dialog, body } = popup(W("new"));
  const field = h("textarea", {
    class: "orb-editor",
    placeholder: W("outcome"),
    "aria-label": W("outcome"),
    onkeydown: (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        submit();
      }
    },
  });
  const submit = async () => {
    const text = field.value.trim();
    if (!text) return;
    try {
      await call("Start", text);
      dialog.close();
    } catch (e) {
      failed(e);
    }
  };
  body.append(
    field,
    h(
      "div",
      { class: "orb-dialog-actions" },
      h("button", { type: "button", class: "orb-dialog-cancel", text: W("cancel"), onclick: () => dialog.close() }),
      h("button", { type: "button", class: "orb-dialog-primary", text: W("new"), onclick: submit }),
    ),
  );
  dialog.showModal();
  field.focus();
}
function flashCard(id) {
  const el = document.querySelector('[data-card="' + CSS.escape(id) + '"]');
  el?.scrollIntoView({ block: "center" });
  el?.focus({ preventScroll: true });
}
function selectField(values, current) {
  return h(
    "select",
    {},
    values.map(([key, label]) => h("option", { value: key, text: label, selected: key === current })),
  );
}
function editor(b, card) {
  const { dialog, body } = popup(card?.title || W("edit"));
  const ops = card
    ? ["title", "next", "order", ...(card.tasks?.length ? [] : ["move"])]
    : [
        "title",
        "criteria",
        "next",
        "source",
        "parent",
        "order",
        "add",
        ...(b.state === "active" ? ["pause", "complete", "retire"] : b.state === "paused" ? ["resume", "retire"] : ["reopen"]),
      ];
  const op = selectField(
    ops.map((k) => [k, W(k)]),
    ops[0],
  );
  op.setAttribute("aria-label", W("edit"));
  const panel = h("div", { class: "orb-dialog-panel" }),
    message = h("div", { role: "status" });
  let base = b.revision,
    field,
    subtree,
    fingerprint,
    requestId,
    newCard;
  function update() {
    const key = op.value;
    newCard = "manual-" + workID();
    subtree = null;
    message.replaceChildren();
    panel.replaceChildren();
    const value = card ? (key === "next" ? card.note : card[key]) : b[key];
    if (key === "source")
      field = selectField(
        ["user_goal", "assistant_tracking"].map((k) => [k, W(k)]),
        value,
      );
    else if (key === "move")
      field = selectField(
        lanes.map((k) => [k, W(k)]),
        card.lane,
      );
    else if (key === "parent")
      field = selectField(
        [["", W("top")], ...S.feed.goals.filter((r) => r.id !== b.id).map((r) => [r.id, r.headline])],
        value || "",
      );
    else if (key === "order") field = h("input", { type: "number", min: 0, value });
    else if (["pause", "resume", "retire", "complete", "reopen"].includes(key)) field = null;
    else field = h("textarea", {
      class: "orb-editor",
      text: value || "",
      placeholder: W(key),
      onkeydown: (e) => {
        if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !e.isComposing) {
          e.preventDefault();
          if (!save.disabled) save.click();
        }
      },
    });
    if (field) {
      field.setAttribute("aria-label", W(key));
      panel.append(field);
    }
    if (key === "reopen") {
      const parents = [];
      let parent = b.parent;
      while (parent) {
        const p = S.feed.goals.find((r) => r.id === parent);
        if (!p || parents.includes(p)) break;
        parents.push(p);
        parent = p.parent;
      }
      const closed = parents.filter((p) => p.state !== "active");
      if (closed.length) {
        subtree = h("input", { type: "checkbox" });
        panel.append(
          h("label", {}, subtree, W("ancestors")),
          h(
            "ul",
            {},
            closed.map((r) => h("li", { text: r.headline })),
          ),
        );
      }
    }
    if (key === "complete" || key === "retire") {
      const ids = new Set([b.id]);
      let size = 0;
      while (ids.size !== size) {
        size = ids.size;
        for (const r of S.feed.goals) if (ids.has(r.parent)) ids.add(r.id);
      }
      if (ids.size > 1) {
        subtree = h("input", { type: "checkbox" });
        panel.append(
          h("label", {}, subtree, W("subtree")),
          h(
            "ul",
            {},
            S.feed.goals.filter((r) => ids.has(r.id) && r.id !== b.id).map((r) => h("li", { text: r.headline })),
          ),
        );
      }
    }
  }
  op.onchange = update;
  update();
  const save = h(
    "button",
    {
      type: "button",
      class: "orb-dialog-primary",
      text: W("save"),
      onclick: async () => {
        const cmd = {
          op: op.value,
          base,
          cardId: op.value === "add" ? newCard : card?.id || "",
          value: field?.value || "",
          position: op.value === "order" ? Number(field.value) : 0,
          subtree: !!subtree?.checked,
        };
        if (JSON.stringify(cmd) !== fingerprint) {
          fingerprint = JSON.stringify(cmd);
          requestId = workID();
        }
        save.disabled = true;
        try {
          await call("Change", b.id, { ...cmd, requestId });
          dialog.close();
          await loadFeed();
          if (card) flashCard(card.id);
        } catch (e) {
          message.textContent = W("failed");
          if (String(e).includes("conflict")) {
            const latest = await call("Board", b.id, 0);
            if (latest.revision !== base) {
              const subject = card ? latest.cards?.find((c) => c.id === card.id) : latest;
              message.textContent =
                W("conflict") + " · " + (subject?.[card && op.value === "next" ? "note" : op.value] || latest.title);
              base = latest.revision;
            }
          }
        } finally {
          save.disabled = false;
        }
      },
    },
  );
  body.append(
    op,
    panel,
    message,
    h(
      "div",
      { class: "orb-dialog-actions" },
      h("button", { type: "button", class: "orb-dialog-cancel", text: W("cancel"), onclick: () => dialog.close() }),
      save,
    ),
  );
  dialog.showModal();
}
function versionDialog(b, start) {
  const { dialog, body } = popup(W("version"));
  const panel = h("section", { class: "orb-dialog-panel" });
  async function show(n) {
    try {
      const item = await call("Board", b.id, n);
      const differences = [];
      const compare = (field, from, to) => {
        if (from !== to) differences.push(h("li", { text: field + " · " + (from || "—") + " → " + (to || "—") }));
      };
      if (n !== b.revision) {
        for (const key of ["title", "criteria", "next", "state", "parent", "order"]) compare(W(key), item[key], b[key]);
        for (const id of new Set([...(item.cards || []), ...(b.cards || [])].map((c) => c.id))) {
          const describe = (x) => {
            const c = x.cards?.find((c) => c.id === id && !c.removed);
            return c ? [W(c.lane), c.title, c.note].filter(Boolean).join(" · ") : "";
          };
          compare("#" + id, describe(item), describe(b));
        }
      }
      panel.replaceChildren(
        ...(differences.length > 0
          ? [h("section", {}, h("strong", { text: W("changes") + " · v" + n + " → v" + b.revision }), h("ul", {}, differences))]
          : []),
        h("b", { text: "v" + n + " · " + stamp(item.updatedAt) }),
        h("p", { text: item.title }),
        h("p", { text: item.criteria }),
        h("p", { text: item.next }),
        h(
          "ul",
          {},
          (item.cards || [])
            .filter((c) => !c.removed)
            .map((c) => h("li", { text: W(c.lane) + " · " + c.title + " " + (c.note || "") })),
        ),
        h(
          "div",
          { class: "orb-version-nav" },
          n > 1 && workButton("previous", () => show(n - 1)),
          n < b.revision && workButton("newer", () => show(n + 1)),
          n < b.revision &&
            workButton("restore", async () => {
              try {
                await call("Change", b.id, { op: "restore", base: b.revision, historical: n, requestId: workID() });
                dialog.close();
                loadFeed();
              } catch (e) {
                failed(e);
              }
            }),
        ),
      );
    } catch (e) {
      failed(e);
    }
  }
  body.append(
    panel,
    h(
      "div",
      { class: "orb-dialog-actions" },
      h("button", { type: "button", class: "orb-dialog-primary", text: W("close"), onclick: () => dialog.close() }),
    ),
  );
  dialog.showModal();
  show(start);
}
function liveBoard(d, row) {
  const b = d.board;
  const readonly = d.status === "archived" || S.feed.stale;
  const key = "orb.board." + d.id;
  if (!visits.has(d.id)) visits.set(d.id, load(key, 0));
  const before = visits.get(d.id);
  store(key, b.revision);
  const root = h("section", { class: "work-board", "aria-label": W("latest") });
  if (S.feed.stale) root.append(h("aside", { text: W("stale") }));
  const bar = h(
    "div",
    { class: "work-bar" },
    h("span", { class: "sync", text: W(b.state) + " · " + since(b.updatedAt), title: stamp(b.updatedAt) }),
    h("span", { class: "spacer" }),
    h("button", { class: "work-btn", title: W("version"), text: "v" + b.revision, onclick: () => versionDialog(b, b.revision) }),
    !readonly && workButton("edit", () => editor(b)),
    !readonly &&
      workButton(
        "add",
        () => {
          editor(b);
          const op = document.querySelector(".work-dialog select");
          op.value = "add";
          op.onchange();
        },
        "work-primary",
      ),
  );
  root.append(bar);
  if (before && before < b.revision) root.append(workButton("changes", () => versionDialog(b, before)));
  for (const field of ["criteria", "next"])
    if (b[field]) root.append(h("div", { class: "work-line" }, h("b", { text: W(field) }), h("span", { text: b[field] })));
  const last = d.results?.find((r) => r.id === b.lastSuccess);
  if (last?.body)
    root.append(
      h(
        "div",
        { class: "work-line" },
        h("b", { text: W("conclusion") }),
        h("span", { text: last.body.split("\n")[0].slice(0, 160) }),
      ),
    );
  const grid = h("div", { class: "work-grid" });
  for (const lane of lanes) {
    const cards = (b.cards || [])
      .filter((c) => c.lane === lane && !c.removed)
      .sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
    const col = h(
      "section",
      { class: "work-lane " + lane },
      h("div", { class: "lane-title" }, h("i"), W(lane), h("span", { text: cards.length })),
    );
    for (const card of cards) {
      const threads = (d.comments?.threads || []).filter((th) => th.cardId === card.id);
      const count = threads.reduce((n, th) => n + th.comments.length, 0);
      const task = card.tasks?.[0];
      const note = card.note || task?.activity || task?.outcome;
      const owner = task?.agentId || T("you");
      const waiting =
        task && ["waiting-external", "failed", "needs-you", "cancelled"].includes(task.status)
          ? W(task.status === "failed" ? "taskFailed" : task.status)
          : "";
      const pending = threads.flatMap((th) => th.comments).filter((c) => c.ask && !c.ask.answered && !c.ask.expired);
      const attached = (task?.artifacts || []).map((a) => a.ref || a.title).filter(Boolean);
      const deps = (task?.dependsOn || []).map((id) => b.cards.find((c) => c.id === id)?.title || id);
      const box = h(
        "section",
        { class: "work-card", tabindex: "0", "data-card": card.id },
        h("div", { class: "work-title", text: card.title }),
        waiting && h("small", { text: waiting }),
        pending.length > 0 &&
          h("button", {
            class: "task-link",
            text: pending[0].text,
            onclick: () => {
              focusedDecisionCard = card.id;
              renderComposer();
              document.querySelector(".composer .decision button")?.focus();
            },
          }),
        attached.length > 0 && h("small", { text: attached.join(" · ") }),
        note && h("p", { text: note }),
        deps.length > 0 && h("small", { text: W("dependencies") + " · " + deps.join(", ") }),
        h(
          "div",
          { class: "card-tools" },
          h("span", { text: owner, title: W("owner") }),
          h("span", { class: "spacer" }),
          h(
            "button",
            {
              title: W("reply"),
              "aria-label": W("reply") + " · " + card.title,
              onclick: () => {
                S.card = { ...card, goal: d.id, revision: b.revision };
                S.replyTo = "";
                S.quote = null;
                renderComposer();
                focusInput();
                if (count)
                  document
                    .querySelector('[data-thread="' + CSS.escape(threads[0].id) + '"]')
                    ?.scrollIntoView({ block: "center" });
              },
            },
            icon("message-circle"),
            count || null,
          ),
          !readonly &&
            h(
              "button",
              { title: W("edit"), "aria-label": W("edit") + " · " + card.title, onclick: () => editor(b, card) },
              icon("pencil"),
            ),
        ),
      );
      if (task?.sessionId)
        box.append(
          h(
            "button",
            { class: "task-link", onclick: () => openAgent(row, row.tasks.find((t) => t.id === task.id) || task) },
            icon("git-branch"),
            task.branch || W("details"),
          ),
        );
      col.append(box);
    }
    grid.append(col);
  }
  root.append(grid);
  if (pendingCard?.goal === b.id) {
    const key = pendingCard.card;
    pendingCard = null;
    requestAnimationFrame(() => flashCard(key));
  }
  for (const id of b.triggerIds || []) {
    const check = S.ctx.schedules?.[id];
    if (!check) continue;
    root.append(
      h(
        "div",
        { class: "work-line" },
        h("b", { text: check.name }),
        h("span", {
          text: [
            check.last && W("checked") + " " + stamp(check.last),
            check.outcome,
            check.enabled && b.state === "active" ? check.next && W("scheduled") + " " + stamp(check.next) : W("paused"),
          ]
            .filter(Boolean)
            .join(" · "),
        }),
      ),
    );
  }
  if (d.results?.length) {
    const items = h("section", { class: "results" }, h("b", { text: W("results") }));
    for (const r of d.results) {
      const content = h("section", {}, body(r.body));
      const item = h("details", {}, h("summary", { text: stamp(r.at) + " · " + r.state }), content);
      if (r.managed) {
        item.ontoggle = async () => {
          if (!item.open) return;
          try {
            const markdown = await call("Result", d.id, r.id);
            content.replaceChildren(body(markdown));
            item.ontoggle = null;
          } catch (err) {
            failed(err);
          }
        };
      }
      items.append(item);
    }
    root.append(items);
  }
  return root;
}
