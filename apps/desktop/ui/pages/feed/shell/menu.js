// The context menu of a post or goal, opened by a right-click on its row or
// on its open document. It offers only what applies to that item; nothing
// shows disabled.
"use strict";

// menuItems lists the menu's groups for one item. it is {kind, id, headline,
// pinned, muted, goalId, branch, worktree, selected}; act carries the
// actions: open, openGoal, setDelivery and copy. A goal has no mute or
// archive in the shell, so it offers opening and copying only.
function menuItems(it, act, T) {
  const go = [];
  if (!it.selected) go.push({ icon: "arrow-up-right", label: T("menu.open"), run: () => act.open() });
  if (it.kind === "post" && it.goalId) go.push({ icon: "target", label: T("menu.openGoal"), run: () => act.openGoal(it.goalId) });
  const set = [];
  if (it.kind === "post") {
    set.push(
      { icon: it.pinned ? "pin-off" : "pin", label: T(it.pinned ? "unpin" : "pin"), run: () => act.setDelivery(it.id, !it.pinned, !!it.muted) },
      { icon: it.muted ? "bell" : "bell-off", label: T(it.muted ? "unmute" : "mute"), run: () => act.setDelivery(it.id, !!it.pinned, !it.muted) });
  }
  const copy = [];
  if (it.headline) copy.push({ icon: "copy", label: T("menu.copyHeadline"), run: () => act.copy(it.headline) });
  if (it.kind === "goal" && it.branch) copy.push({ icon: "git-branch", label: T("menu.copyBranch"), run: () => act.copy(it.branch) });
  if (it.kind === "goal" && it.worktree) copy.push({ icon: "file", label: T("menu.copyWorktree"), run: () => act.copy(it.worktree) });
  return [go, set, copy].filter((g) => g.length);
}

// menuPlace keeps a w×h menu opened at (x, y) inside a vw×vh window, a
// margin from its edges: it opens below and right of the pointer, and flips
// to the other side where it would not fit.
function menuPlace(x, y, w, h, vw, vh, margin = 8) {
  const left = x + w + margin > vw ? x - w : x;
  const top = y + h + margin > vh ? y - h : y;
  return {
    left: Math.max(margin, Math.min(left, vw - w - margin)),
    top: Math.max(margin, Math.min(top, vh - h - margin)),
  };
}

const Menu = {
  el: null, owner: null,
  // open shows groups at (x, y); owner is the element it belongs to, marked
  // while the menu is open.
  open(x, y, groups, owner) {
    this.close();
    if (!groups.length) return;
    const el = h("div", { class: "menu", role: "menu" });
    groups.forEach((g, i) => {
      if (i) el.append(h("div", { class: "sep", role: "separator" }));
      for (const item of g) {
        el.append(h("button", {
          role: "menuitem", tabindex: "-1",
          onclick: () => { this.close(); item.run(); },
        }, icon(item.icon), h("span", { text: item.label })));
      }
    });
    document.body.append(el);
    const r = el.getBoundingClientRect();
    const at = menuPlace(x, y, r.width, r.height, window.innerWidth, window.innerHeight);
    el.style.left = at.left + "px";
    el.style.top = at.top + "px";
    this.el = el;
    this.owner = owner || null;
    this.owner?.classList.add("menu-on");
    el.querySelector("button")?.focus({ preventScroll: true });
  },
  close() {
    if (!this.el) return;
    const back = this.el.contains(document.activeElement);
    this.el.remove();
    this.el = null;
    this.owner?.classList.remove("menu-on");
    if (back && this.owner?.isConnected) this.owner.focus?.({ preventScroll: true });
    this.owner = null;
  },
  // key moves through the open menu and closes it on Escape or Tab; it
  // reports whether it took the key.
  key(e) {
    if (!this.el) return false;
    const items = [...this.el.querySelectorAll("button")];
    const i = items.indexOf(document.activeElement);
    switch (e.key) {
      case "Escape": case "Tab": this.close(); break;
      case "ArrowDown": items[(i + 1) % items.length]?.focus(); break;
      case "ArrowUp": items[(i - 1 + items.length) % items.length]?.focus(); break;
      case "Home": items[0]?.focus(); break;
      case "End": items[items.length - 1]?.focus(); break;
      case "Enter": case " ": if (i >= 0) items[i].click(); break;
      default: return !e.metaKey && e.key !== "Meta";
    }
    e.preventDefault();
    return true;
  },
};

function bindMenu() {
  document.addEventListener("pointerdown", (e) => { if (Menu.el && !Menu.el.contains(e.target)) Menu.close(); }, true);
  document.addEventListener("scroll", (e) => { if (Menu.el && !Menu.el.contains(e.target)) Menu.close(); }, true);
  document.addEventListener("wheel", (e) => { if (Menu.el && !Menu.el.contains(e.target)) Menu.close(); }, { capture: true, passive: true });
  document.addEventListener("keydown", (e) => { if (Menu.key(e)) e.stopImmediatePropagation(); }, true);
  window.addEventListener("blur", () => Menu.close());
  window.addEventListener("resize", () => Menu.close());
}
