// Plugin host: runs one plugin web entry in a sandboxed frame and speaks
// orb-bridge/1 for it (docs/plugins/ui-contract.md §3). The frame is served
// from orbd's loopback origin without allow-same-origin, so it cannot reach
// this page, its storage or the Go bridge; it can only post messages here.
// This page relays them to the PluginBridge Go service, which knows from
// the calling page which plugin view it is, so an entry acts only as itself.
"use strict";

(() => {
  const B = "orb-bridge/1";
  const call = (method, ...args) => window.mygo.call("PluginBridge." + method, ...args);
  // The theme variables an entry may use, in the contract's names.
  const COLORS = ["--canvas", "--card", "--text", "--muted", "--faint", "--border", "--accent", "--accent-text",
    "--success", "--danger", "--warning", "--info"];
  const FIXED = {
    "--font-text": '"IBM Plex Sans", "PingFang SC", -apple-system, BlinkMacSystemFont, sans-serif',
    "--font-display": '"Fraunces", "Songti SC", Georgia, serif',
    "--font-mono": '"JetBrains Mono", "SF Mono", ui-monospace, Menlo, monospace',
    "--radius-card": "14px",
    "--radius-control": "10px",
  };

  let frame = null;
  let theme = null;
  let ready = false;

  const vars = (th) => {
    const out = { ...FIXED };
    for (const k of COLORS) if (th && th.colors && th.colors[k]) out[k] = th.colors[k];
    return out;
  };
  const post = (m) => { if (frame && frame.contentWindow) frame.contentWindow.postMessage({ bridge: B, ...m }, "*"); };
  const applyTheme = (th) => {
    if (!th) return;
    theme = th;
    document.documentElement.style.colorScheme = th.dark ? "dark" : "light";
    if (ready) post({ type: "theme", dark: !!th.dark, vars: vars(th) });
  };

  async function onMessage(e, init) {
    if (!frame || e.source !== frame.contentWindow) return;
    const m = e.data;
    if (!m || typeof m !== "object" || m.bridge !== B) return;
    switch (m.type) {
      case "ready":
        ready = true;
        post({
          type: "init", props: init.props || {}, lang: init.lang, plugin: init.plugin, view: init.view,
          settings: init.settings || {}, theme: { dark: !!(theme && theme.dark), vars: vars(theme) },
        });
        break;
      case "resize": {
        const h = Number(m.height);
        if (Number.isFinite(h)) call("Resize", Math.round(h)).catch(() => {});
        break;
      }
      case "call": {
        const id = m.id;
        try {
          const value = await call("Call", m.action && typeof m.action === "object" ? m.action : {});
          post({ type: "result", id, ok: true, value: value === undefined ? null : value });
        } catch (err) {
          post({ type: "result", id, ok: false, error: String((err && err.message) || err) });
        }
        break;
      }
      case "open":
        if (typeof m.path === "string") call("Open", m.path).catch(() => {});
        break;
    }
  }

  async function boot() {
    const init = await call("Init");
    if (!init || !init.src) return;
    theme = init.theme || null;
    applyTheme(theme);
    window.mygo.on("theme:sync", applyTheme);
    window.addEventListener("message", (e) => { onMessage(e, init); });
    frame = document.createElement("iframe");
    frame.setAttribute("sandbox", "allow-scripts");
    frame.setAttribute("referrerpolicy", "no-referrer");
    frame.title = init.title || "";
    frame.src = init.src;
    document.body.append(frame);
  }

  boot().catch(() => {});
})();
