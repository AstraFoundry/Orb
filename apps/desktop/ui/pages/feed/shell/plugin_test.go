package shell

import (
	"io/fs"
	"os/exec"
	"strings"
	"testing"
)

// TestPluginHostRelaysOnlyItsFrame runs plugin.js under node with a small
// shim: the host greets its own frame once it is ready, relays resize,
// call and open to PluginBridge, answers calls with result, forwards theme
// changes, and ignores messages from any other window or without the
// orb-bridge/1 tag (docs/plugins/ui-contract.md §3).
func TestPluginHostRelaysOnlyItsFrame(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	js, err := fs.ReadFile(Assets, "plugin.js")
	if err != nil {
		t.Fatal(err)
	}
	html, err := fs.ReadFile(Assets, "plugin.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), "frame-src http://127.0.0.1:*") || !strings.Contains(string(html), "connect-src 'none'") {
		t.Fatal("plugin.html must allow only loopback frames and no connections")
	}
	harness := `
const assert = require("assert");
const calls = [], posted = [], listeners = {}, handlers = {};
const frameWin = { postMessage: (m) => posted.push(m) };
let frame = null;
global.window = {
  mygo: {
    call: async (name, ...args) => {
      calls.push([name, ...args]);
      if (name === "PluginBridge.Init") return { src: "http://127.0.0.1:9/surface/plugin/p/1/a.html?sig=x", title: "T",
        plugin: "p", view: "v", lang: "en", props: { n: 1 }, settings: {}, theme: { dark: false, colors: { "--text": "#111", "--secret": "x" } } };
      if (name === "PluginBridge.Call") { if (args[0].kind === "boom") throw new Error("nope"); return { ok: 1 }; }
      return null;
    },
    on: (ev, fn) => { handlers[ev] = fn; },
  },
  addEventListener: (ev, fn) => { listeners[ev] = fn; },
};
global.document = {
  documentElement: { style: {} },
  createElement: () => (frame = { setAttribute(k, v) { this[k] = v; }, contentWindow: frameWin }),
  body: { append: () => {} },
};
` + string(js) + `
const tick = () => new Promise((r) => setTimeout(r, 0));
(async () => {
  await tick(); await tick();
  assert.strictEqual(frame.sandbox, "allow-scripts");
  assert.ok(frame.src.startsWith("http://127.0.0.1:"));
  const send = (m, source = frameWin) => listeners.message({ source, data: m });

  send({ bridge: "orb-bridge/1", type: "ready" }, {});
  send({ type: "ready" });
  await tick();
  assert.strictEqual(posted.length, 0, "foreign or untagged messages must be ignored");

  send({ bridge: "orb-bridge/1", type: "ready" });
  await tick();
  const init = posted.shift();
  assert.strictEqual(init.type, "init");
  assert.deepStrictEqual(init.props, { n: 1 });
  assert.strictEqual(init.theme.vars["--text"], "#111");
  assert.strictEqual(init.theme.vars["--secret"], undefined, "only contract variables reach the frame");
  assert.ok(init.theme.vars["--font-text"]);

  send({ bridge: "orb-bridge/1", type: "resize", height: 321.4 });
  send({ bridge: "orb-bridge/1", type: "open", path: "/feed" });
  send({ bridge: "orb-bridge/1", type: "call", id: 7, action: { kind: "tool", tool: "start" } });
  send({ bridge: "orb-bridge/1", type: "call", id: 8, action: { kind: "boom" } });
  await tick(); await tick();
  const names = calls.map((c) => c[0]);
  assert.ok(names.includes("PluginBridge.Resize"));
  assert.deepStrictEqual(calls.find((c) => c[0] === "PluginBridge.Resize")[1], 321);
  assert.deepStrictEqual(calls.find((c) => c[0] === "PluginBridge.Open")[1], "/feed");
  const r7 = posted.find((m) => m.id === 7), r8 = posted.find((m) => m.id === 8);
  assert.deepStrictEqual([r7.type, r7.ok, r7.value], ["result", true, { ok: 1 }]);
  assert.deepStrictEqual([r8.ok, r8.error], [false, "nope"]);

  handlers["theme:sync"]({ dark: true, colors: { "--text": "#eee" } });
  const th = posted.find((m) => m.type === "theme");
  assert.deepStrictEqual([th.dark, th.vars["--text"]], [true, "#eee"]);
})().catch((e) => { console.error(e); process.exit(1); });
`
	if out, err := exec.Command(node, "-e", harness).CombinedOutput(); err != nil {
		t.Fatalf("plugin host test failed: %v\n%s", err, out)
	}
}
