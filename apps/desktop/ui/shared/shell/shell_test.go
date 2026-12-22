package shell

import (
	"io/fs"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestFrontendServesShellAndFonts(t *testing.T) {
	fsys := Frontend()
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(string(index), -1) {
		if _, err := fs.Stat(fsys, src[1]); err != nil {
			t.Errorf("index.html links %s: %v", src[1], err)
		}
	}
	css, err := fs.ReadFile(fsys, "style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, font := range regexp.MustCompile(`url\("(fonts/[^"]+)"\)`).FindAllStringSubmatch(string(css), -1) {
		if _, err := fs.Stat(fsys, font[1]); err != nil {
			t.Errorf("style.css loads %s: %v", font[1], err)
		}
	}
}

// TestI18NKeysMatch keeps the shell's two languages in step.
func TestI18NKeysMatch(t *testing.T) {
	data, err := fs.ReadFile(Assets, "i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	zh := strings.Index(src, `"zh-Hans": {`)
	if zh < 0 {
		t.Fatal("no zh-Hans dictionary")
	}
	key := regexp.MustCompile(`(?m)(?:^\s*|[{,]\s*)"?([a-zA-Z][\w.-]*)"?:\s`)
	keys := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, m := range key.FindAllStringSubmatch(s, -1) {
			out[m[1]] = true
		}
		return out
	}
	en, cn := keys(src[:zh]), keys(src[zh+len(`"zh-Hans": {`):])
	delete(en, "en")
	for k := range en {
		if !cn[k] {
			t.Errorf("zh-Hans lacks %q", k)
		}
	}
	for k := range cn {
		if !en[k] {
			t.Errorf("en lacks %q", k)
		}
	}
}

// TestMarkdownRenderer exercises render.js's markdown() with a minimal DOM shim
// under node when node is available.
func TestMarkdownRenderer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	renderJS, err := fs.ReadFile(Assets, "render.js")
	if err != nil {
		t.Fatal(err)
	}
	harness := domShim + string(renderJS) + `
const env = { T: (k) => k, copy: () => {} };
const render = (s) => markdown(s, env).toHTML();

// Inline formatting, @mentions, and underscore identifiers.
assert.strictEqual(
  render("Hi @codex, see **bold**, *em*, ~~old~~, \x60once_do\x60 and foo_bar_baz"),
  '<p>Hi <span class="at">@codex</span>, see <strong>bold</strong>, <em>em</em>, <s>old</s>, <code>once_do</code> and foo_bar_baz</p>'
);

// Links, autolinks, and unsafe URL rejection.
assert.strictEqual(
  render("[docs](https://example.com/a_(b)) and https://orb.dev/x."),
  '<p><a href="https://example.com/a_(b)">docs</a> and <a href="https://orb.dev/x">https://orb.dev/x</a>.</p>'
);
assert.strictEqual(
  render("[bad](javascript:alert(1)) <script>x</script>"),
  '<p>[bad](javascript:alert(1)) &lt;script&gt;x&lt;/script&gt;</p>'
);

// Code block with language and copy button, no @mention or HTML parsing inside.
const codeHTML = render("~~~go\n// @codex <tag>\nfunc f() {}\n~~~");
assert(codeHTML.includes('<span class="lang">go</span>'), codeHTML);
assert(codeHTML.includes('<code>// @codex &lt;tag&gt;\nfunc f() {}</code>'), codeHTML);

// Headings, blockquotes, lists, task lists, and GFM tables.
assert.strictEqual(render("## Title\n\n> Quoted **note**"), '<h2>Title</h2><blockquote><p>Quoted <strong>note</strong></p></blockquote>');
assert.strictEqual(
  render("- [x] done\n- [ ] todo\n  - nested"),
  '<ul><li class="task"><span class="md-check checked" aria-hidden="true"><span class="icon"><svg/></span></span>done</li><li class="task"><span class="md-check" aria-hidden="true"></span>todo<ul><li>nested</li></ul></li></ul>'
);
assert.strictEqual(
  render("| Key | Val |\n| --- | ---: |\n| \x60a\x60 | 1 |"),
  '<div class="table"><table><thead><tr><th>Key</th><th>Val</th></tr></thead><tbody><tr><td><code>a</code></td><td>1</td></tr></tbody></table></div>'
);
`
	cmd := exec.Command(node, "-e", harness)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("markdown renderer test failed: %v\n%s", err, out)
	}
}

// TestPostBodyRendersRich exercises render.js's Doc on a post body under
// node: a paragraph of plain text goes through the same Markdown renderer
// as comments, while LiteXML inline markup and dynamic blocks keep theirs.
func TestPostBodyRendersRich(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	renderJS, err := fs.ReadFile(Assets, "render.js")
	if err != nil {
		t.Fatal(err)
	}
	harness := domShim + string(renderJS) + `
let assetSrc = "";
const env = { T: (k) => k, copy: () => {}, refs: () => document.createElement("span"),
  asset: (src) => { assetSrc = src; return { then: (ok) => ok({ url: "http://127.0.0.1/sandbox/x?token=t" }) }; } };
const doc = (blocks) => new Doc({ kind: "post", id: "p1", comments: { threads: [] } }, env).blocks(blocks, document.createElement("article")).toHTML();

// A body written as Markdown, as the composer stores an event's text, renders rich.
const body = doc([{ tag: "p", id: "b1", text: "Shipped the **upload** fix.\n\n- retry \x60PUT\x60\n- [notes](https://orb.dev/n)" }]);
assert(body.startsWith('<article><div class="md" data-block="b1">'), body);
assert(body.includes("<strong>upload</strong>"), body);
assert(body.includes("<ul><li>retry <code>PUT</code></li>"), body);
assert(body.includes('<a href="https://orb.dev/n"'), body);

// Raw HTML in a body stays text.
assert(doc([{ tag: "p", id: "b2", text: "<img src=x onerror=alert(1)>" }]).includes("&lt;img src=x onerror=alert(1)&gt;"));

// LiteXML inline markup keeps its own rendering and stays one paragraph.
assert.strictEqual(
  doc([{ tag: "p", id: "b3", text: "Before ", children: [{ tag: "b", text: "bold", tail: " after" }] }]),
  '<article><p data-block="b3">Before <strong>bold</strong> after</p></article>'
);

// A dynamic block still mounts in a sandboxed iframe.
const dyn = doc([{ tag: "dynamic", id: "b4", attrs: { src: "assets/tuner.html", title: "Tuner" } }]);
assert.strictEqual(assetSrc, "assets/tuner.html");
assert(dyn.includes('<iframe sandbox="allow-scripts"'), dyn);

// A plugin widget mounts its signed entry in a sandboxed iframe; while its
// plugin is off it keeps a placeholder with its title.
env.widget = (plugin, name) => ({ then: (ok) => ok(plugin === "focus-timer"
  ? { url: "http://127.0.0.1/surface/plugin/focus-timer/2/burndown.html?sig=s", title: "Burndown" }
  : { url: "", title: "Weather" }) });
env.widgetAction = async () => {};
const wOn = doc([{ tag: "widget", id: "b5", attrs: { plugin: "focus-timer", name: "burndown" }, text: '{"days":[3,5]}' }]);
assert(wOn.includes('<iframe sandbox="allow-scripts"'), wOn);
assert(wOn.includes("surface/plugin/focus-timer/2/burndown.html"), wOn);
assert.strictEqual(widgetFrames.size, 1);
assert.deepStrictEqual([...widgetFrames][0].props, { days: [3, 5] });
const wOff = doc([{ tag: "widget", id: "b6", attrs: { plugin: "weather", name: "today" }, text: "{}" }]);
assert(!wOff.includes("<iframe"), wOff);
assert(wOff.includes("Weather"), wOff);
`
	cmd := exec.Command(node, "-e", harness)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("post body render test failed: %v\n%s", err, out)
	}
}

// domShim is a minimal DOM for running the shell's scripts under node.
const domShim = `
const assert = require("assert");
class Node {}
class TextNode extends Node {
  constructor(t) { super(); this.textContent = String(t); }
  toHTML() { return this.textContent.replace(/&/g,"&amp;").replace(/</g,"&lt;").replace(/>/g,"&gt;"); }
}
class Fragment extends Node {
  constructor() { super(); this.children = []; }
  append(...kids) { for (const k of kids) this.children.push(k instanceof Node ? k : new TextNode(k)); }
  toHTML() { return this.children.map((c) => c.toHTML()).join(""); }
}
class Element extends Node {
  constructor(tag) { super(); this.tag = tag; this.attrs = {}; this.dataset = {}; this.style = { setProperty: () => {} }; this.children = []; this._html = null; }
  set className(v) { this.attrs.class = v; }
  set textContent(v) { this.children = [new TextNode(v)]; }
  set innerHTML(v) { this._html = v; }
  setAttribute(k, v) { this.attrs[k] = v; }
  addEventListener() {}
  append(...kids) { for (const k of kids) this.children.push(k instanceof Node ? k : new TextNode(k)); }
  replaceChildren(...kids) { this.children = []; this.append(...kids); }
  toHTML() {
    const a = Object.entries(this.attrs).map(([k, v]) => " " + k + '="' + String(v).replace(/"/g, "&quot;") + '"').join("");
    if (this.tag === "br" || this.tag === "hr") return "<" + this.tag + a + ">";
    const inner = this._html !== null ? this._html : this.children.map((c) => c.toHTML()).join("");
    return "<" + this.tag + a + ">" + inner + "</" + this.tag + ">";
  }
}
global.Node = Node;
global.ICONS = { code: "<svg/>", copy: "<svg/>", check: "<svg/>" };
global.document = {
  createElement: (tag) => new Element(tag),
  createElementNS: (_, tag) => new Element(tag),
  createTextNode: (t) => new TextNode(t),
  createDocumentFragment: () => new Fragment(),
};
`

// TestWorkflowLayout exercises flow.js's canvas columns and diff under node.
func TestWorkflowLayout(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	flowJS, err := fs.ReadFile(Assets, "flow.js")
	if err != nil {
		t.Fatal(err)
	}
	harness := string(flowJS) + `
const assert = require("assert");
const t = (id, more) => Object.assign({ id, status: "queued" }, more);
const { cols } = flowColumns([
  t("repro"), t("review", { dependsOn: ["repro"] }), t("fix", { dependsOn: ["repro"] }),
  t("test", { parentId: "fix", dependsOn: ["fix"] }), t("docs"), t("ship", { dependsOn: ["test", "review", "gone"] }),
  t("a", { dependsOn: ["b"] }), t("b", { dependsOn: ["a"] }),
]);
const ids = cols.map((c) => c.map((x) => x.id).join(","));
// Branches start beside Orb, then sit one column right of the latest branch
// they flow from; unknown dependencies are ignored and a cycle does not hang.
assert.strictEqual(ids[0], "repro,docs");
assert(ids[1].startsWith("review,fix") || ids[1].startsWith("fix,review"), ids[1]);
assert(ids[2].startsWith("test"), ids[2]);
assert.strictEqual(ids[3], "ship");
assert.strictEqual(cols.flat().length, 8);
assert.strictEqual(edgeState("running"), "live");
assert.strictEqual(edgeState("waiting-external"), "wait");
assert.deepStrictEqual(diffLines("a\nb\nc", "a\nB\nc"), [" a", "-b", "+B", " c"]);
assert.deepStrictEqual(diffLines("", "x"), ["+x"]);
`
	cmd := exec.Command(node, "-e", harness)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("workflow layout test failed: %v\n%s", err, out)
	}
}

// TestTaskTreePace renders flow.js's progress strip and a running node under
// node with a minimal DOM shim.
func TestTaskTreePace(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	var src strings.Builder
	for _, name := range []string{"i18n.js", "render.js", "flow.js"} {
		data, err := fs.ReadFile(Assets, name)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(data)
		src.WriteString("\n")
	}
	harness := `
const assert = require("assert");
class Node {}
class Text extends Node { constructor(t) { super(); this.text = String(t); } }
class El extends Node {
  constructor(tag) { super(); this.tag = tag; this.attrs = {}; this.dataset = {}; this.kids = []; this.css = {};
    this.style = { setProperty: (k, v) => { this.css[k] = v; } }; }
  set textContent(v) { this.kids = [new Text(v)]; }
  get textContent() { return this.kids.map((k) => k instanceof Text ? k.text : k.textContent).join(""); }
  set innerHTML(v) {}
  setAttribute(k, v) { this.attrs[k] = v; }
  addEventListener() {}
  append(...kids) { for (const k of kids) this.kids.push(k instanceof Node ? k : new Text(k)); }
  get className() { return this.attrs.class || ""; }
  find(cls) { if (this.className.split(" ").includes(cls)) return this; for (const k of this.kids) { const f = k instanceof El && k.find(cls); if (f) return f; } return null; }
}
global.Node = Node;
global.ICONS = {};
global.document = { createElement: (t) => new El(t), createElementNS: (_, t) => new El(t), createTextNode: (t) => new Text(t) };
global.S = { lang: "en", ctx: { agents: {} } };
global.T = (k) => I18N[S.lang][k] ?? k;
` + src.String() + `
// Each state with branches gets a segment sized by its count, labelled in
// the tree's words; the estimate and what it rests on sit at the end.
const strip = pace({ done: 2, running: 1, waiting: 0, failed: 1, left: "≈15m left", leftTip: "From how long the finished branches took." });
const bar = strip.find("bar");
assert.deepStrictEqual(bar.kids.map((s) => [s.className, s.css["flex-grow"]]), [["done", "2"], ["running", "1"], ["failed", "1"]]);
assert.strictEqual(bar.attrs["aria-label"], "Done 2 · Running 1 · Failed 1");
assert.strictEqual(strip.find("left").textContent, "≈15m left");
assert.strictEqual(strip.find("left").dataset.tip, "From how long the finished branches took.");

// Nothing to go on: no estimate, never an empty "unknown".
S.lang = "zh-Hans";
const quiet = pace({ done: 1, running: 0, waiting: 3, failed: 0 });
assert.strictEqual(quiet.find("left"), null);
assert.strictEqual(quiet.find("bar").attrs["aria-label"], "已完成 1 · 等待中 3");

// A running node carries its own estimate beside its status.
const n = flowNode({ id: "g" }, { id: "t", title: "Switch", status: "running", left: "粗估还需 5 分钟", leftTip: "tip" }, 0);
assert.strictEqual(n.find("foot").textContent, "进行中粗估还需 5 分钟");
assert.strictEqual(flowNode({ id: "g" }, { id: "u", title: "Shots", status: "queued" }, 0).find("left"), null);
`
	cmd := exec.Command(node, "-e", harness)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("task tree pace test failed: %v\n%s", err, out)
	}
}

// TestDeleteConfirmUsesTheShellDialog keeps the delete confirmation off the
// browser's window.confirm and on the shell's alert dialog.
func TestDeleteConfirmUsesTheShellDialog(t *testing.T) {
	app, err := fs.ReadFile(Assets, "app.js")
	if err != nil {
		t.Fatal(err)
	}
	menu, err := fs.ReadFile(Assets, "menu.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(app), "window.confirm") || strings.Contains(string(menu), "window.confirm") {
		t.Fatal("delete confirmation still uses window.confirm")
	}
	if !strings.Contains(string(menu), `role: "alertdialog"`) || !strings.Contains(string(app), "Dialog.ask") {
		t.Fatal("delete confirmation is not the shell alert dialog")
	}
}

// TestContextMenu exercises menu.js's items and placement under node.
func TestContextMenu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	menuJS, err := fs.ReadFile(Assets, "menu.js")
	if err != nil {
		t.Fatal(err)
	}
	harness := string(menuJS) + `
const assert = require("assert");
const T = (k) => k;
const calls = [];
const act = {
  open: () => calls.push(["open"]),
  openGoal: (id) => calls.push(["openGoal", id]),
  setDelivery: (...a) => calls.push(["setDelivery", ...a]),
  copy: (s) => calls.push(["copy", s]),
  archive: (kind, id) => calls.push(["archive", kind, id]),
  unarchive: (kind, id) => calls.push(["unarchive", kind, id]),
  remove: (kind, id) => calls.push(["remove", kind, id]),
};
const labels = (groups) => groups.map((g) => g.map((i) => i.label));

// A post offers open, its goal, pin and mute, copying its headline, archive and delete.
const post = menuItems({ kind: "post", id: "p1", headline: "Ship it", pinned: false, muted: true, goalId: "g1" }, act, T);
assert.deepStrictEqual(labels(post), [["menu.open", "menu.openGoal"], ["pin", "unmute"], ["menu.copyHeadline"], ["menu.archive", "menu.delete"]]);
post.flat().forEach((i) => i.run());
assert.deepStrictEqual(calls.splice(0), [["open"], ["openGoal", "g1"], ["setDelivery", "p1", true, true], ["setDelivery", "p1", false, false], ["copy", "Ship it"], ["archive", "post", "p1"], ["remove", "post", "p1"]]);

// Selected, without a goal, pinned: no Open and no Open goal.
assert.deepStrictEqual(labels(menuItems({ kind: "post", id: "p2", headline: "x", pinned: true, selected: true }, act, T)), [["unpin", "mute"], ["menu.copyHeadline"], ["menu.archive", "menu.delete"]]);

// A goal never offers pin or mute; branch and worktree only when known.
const goal = menuItems({ kind: "goal", id: "g1", headline: "Goal", branch: "feat/x", worktree: "/w/x", pinned: true }, act, T);
assert.deepStrictEqual(labels(goal), [["menu.open"], ["menu.copyHeadline", "menu.copyBranch", "menu.copyWorktree"], ["menu.archive", "menu.delete"]]);
goal.flat().slice(1).forEach((i) => i.run());
assert.deepStrictEqual(calls.splice(0), [["copy", "Goal"], ["copy", "feat/x"], ["copy", "/w/x"], ["archive", "goal", "g1"], ["remove", "goal", "g1"]]);
assert.deepStrictEqual(labels(menuItems({ kind: "goal", id: "g2", headline: "G", selected: true }, act, T)), [["menu.copyHeadline"], ["menu.archive", "menu.delete"]]);
assert.deepStrictEqual(labels(menuItems({ kind: "goal", id: "g3", headline: "Soon", derived: true }, act, T)), [["menu.open"], ["menu.copyHeadline"]]);

// An archived item offers Unarchive in place of Archive; a post loses pin and mute.
const shelved = menuItems({ kind: "post", id: "p4", headline: "Old", pinned: true, archived: true, selected: true }, act, T);
assert.deepStrictEqual(labels(shelved), [["menu.copyHeadline"], ["menu.unarchive", "menu.delete"]]);
shelved[1][0].run();
assert.deepStrictEqual(calls.splice(0), [["unarchive", "post", "p4"]]);

// The menu stays inside the window, flipping at the right and bottom edges.
assert.deepStrictEqual(menuPlace(100, 100, 200, 150, 1000, 800), { left: 100, top: 100 });
assert.deepStrictEqual(menuPlace(950, 780, 200, 150, 1000, 800), { left: 750, top: 630 });
assert.deepStrictEqual(menuPlace(50, 50, 200, 150, 220, 160), { left: 8, top: 8 });
`
	cmd := exec.Command(node, "-e", harness)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("context menu test failed: %v\n%s", err, out)
	}
}

// TestUnifiedDialogSystem verifies shared Sunbeam tokens, stylesheet load order,
// calm text-input focus styles, the single-dismiss restraint rule (footer Cancel
// without a duplicate header ×), and startGoal's segmented mode behavior.
func TestUnifiedDialogSystem(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := fs.ReadFile(Assets, name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	indexHTML := read("index.html")
	styleCSS := read("style.css")
	readerCSS := read("reader.css")
	boardCSS := read("board.css")
	readerJS := read("reader.js")
	boardJS := read("board.js")

	// index.html loads style.css before board.css so shared tokens and dialog rules cascade cleanly.
	styleIdx := strings.Index(indexHTML, `href="style.css"`)
	boardIdx := strings.Index(indexHTML, `href="board.css"`)
	if styleIdx < 0 || boardIdx < 0 || styleIdx > boardIdx {
		t.Fatalf("index.html must load style.css before board.css (style=%d board=%d)", styleIdx, boardIdx)
	}

	// Shared Sunbeam well/pressed tokens and feedFade live in style.css, not duplicated in reader.css.
	if !strings.Contains(styleCSS, `:root[data-theme="dark"]`) {
		t.Error(`style.css missing :root[data-theme="dark"] fallback block`)
	}
	for _, tok := range []string{"--well-face:", "--well-shadow:", "--flat-face-pressed:", "@keyframes feedFade"} {
		if !strings.Contains(styleCSS, tok) {
			t.Errorf("style.css missing shared token/rule %q", tok)
		}
		if strings.Contains(readerCSS, tok) {
			t.Errorf("reader.css still duplicates %q", tok)
		}
	}

	// Text inputs and textareas use calm border shifts, not harsh 2px solid outlines, and editors set resize: none.
	for _, check := range []struct {
		file, name, snippet string
	}{
		{"style.css", "dialog editor resize: none", "resize: none;"},
		{"style.css", "dialog editor outline: none", "outline: none;\n  border-color: color-mix(in srgb, var(--text) 22%, transparent);"},
		{"reader.css", "prefs editor outline: none", "#prefs .prefs-editor:focus-visible {\n  outline: none;"},
		{"reader.css", "discussion textarea outline: none", "#reading #discussion textarea:focus-visible {\n  outline: none;"},
	} {
		src := styleCSS
		if check.file == "reader.css" {
			src = readerCSS
		}
		if !strings.Contains(src, check.snippet) {
			t.Errorf("%s missing %s", check.file, check.name)
		}
	}
	if strings.Contains(boardCSS, "resize: vertical") {
		t.Error("board.css still allows resize: vertical on dialog textareas")
	}

	// Non-text controls keep keyboard :focus-visible outline.
	if !strings.Contains(styleCSS, ":focus-visible { outline: 2px solid var(--text); outline-offset: 2px; border-radius: 6px; }") {
		t.Error("style.css lost global :focus-visible outline for non-text controls")
	}

	// Restraint rule: action dialogs keep footer Cancel without a duplicate header ×.
	if strings.Contains(readerJS, `ib("close", "x", () => prefs.close())`) {
		t.Error("reader.js #prefs must not pair a header × close button with footer Cancel")
	}
	if !strings.Contains(readerJS, `btn("cancel", () => prefs.close(), "prefs-cancel")`) {
		t.Error("reader.js #prefs lost footer Cancel button")
	}
	if !strings.Contains(boardJS, `if (e.target === dialog) dialog.close();`) {
		t.Error("board.js popup() must close on backdrop click")
	}
	if strings.Contains(boardJS, `icon("x")`) {
		t.Error("board.js dialogs must not render a duplicate header × close button")
	}
	if !regexp.MustCompile(`"orb-dialog-actions"\s*\},\s*h\("button",\s*\{\s*type:\s*"button",\s*class:\s*"orb-dialog-primary",\s*text:\s*W\("close"\)`).MatchString(boardJS) {
		t.Error("board.js versionDialog() must wrap Close inside .orb-dialog-actions")
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	harness := `
const assert = require("assert");
class Node {}
class El extends Node {
  constructor(tag, props = {}, ...kids) {
    super();
    this.tag = tag;
    this.attrs = {};
    this.listeners = {};
    this.kids = [];
    this.value = "";
    this.open = false;
    this.removed = false;
    for (const [k, v] of Object.entries(props || {})) {
      if (v == null || v === false) continue;
      if (k === "text") this.textContent = v;
      else if (k === "class") this.attrs.class = v;
      else if (k.startsWith("on")) this.listeners[k.slice(2)] = [v];
      else this.attrs[k] = String(v);
    }
    this.append(...kids.flat().filter(Boolean));
  }
  get className() { return this.attrs.class || ""; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k]; }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  dispatch(type, ev = {}) { for (const fn of this.listeners[type] || []) fn({ target: this, preventDefault() {}, stopPropagation() {}, ...ev }); }
  append(...kids) { for (const k of kids.flat()) if (k != null && k !== false) this.kids.push(k); }
  focus() { this.focused = true; }
  showModal() { this.open = true; }
  close() { this.open = false; this.dispatch("close"); }
  remove() { this.removed = true; }
  all(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const k of this.kids) if (k instanceof El) k.all(pred, out);
    return out;
  }
}
const appended = [];
global.document = { body: { append: (el) => appended.push(el) }, querySelector: () => null };
global.h = (tag, props, ...kids) => new El(tag, props, ...kids);
const started = [];
global.call = async (method, arg) => { started.push([method, arg]); };
global.failed = (e) => { throw e; };
global.crypto = { getRandomValues: (a) => a };
` + boardJS + `
workLabels = {
  new: "新目标",
  cancel: "取消",
  outcome: "描述你想要的结果",
};

(async () => {
  startGoal();
  const dialog = appended[appended.length - 1];
  assert.strictEqual(dialog.tag, "dialog");
  assert(dialog.className.includes("orb-dialog") && dialog.className.includes("work-dialog"), dialog.className);
  assert.strictEqual(dialog.open, true);

  // Restraint rule: no header close × button and no fake mode tabs; footer has Cancel + primary.
  const allButtons = dialog.all((el) => el.tag === "button");
  assert.strictEqual(allButtons.some((b) => b.textContent === "×" || b.attrs["aria-label"] === "Close"), false);
  assert.strictEqual(dialog.all((el) => el.className === "orb-seg").length, 0);
  const cancelBtn = dialog.all((el) => el.className === "orb-dialog-cancel")[0];
  const submitBtn = dialog.all((el) => el.className === "orb-dialog-primary")[0];
  assert(cancelBtn && submitBtn, "missing footer cancel/primary buttons");

  const field = dialog.all((el) => el.tag === "textarea")[0];
  assert.strictEqual(field.className, "orb-editor");
  field.value = "上线 v2";

  // ⌘+Enter submits raw goal text directly.
  field.dispatch("keydown", { metaKey: true, key: "Enter", isComposing: false });
  await new Promise((r) => setImmediate(r));
  assert.deepStrictEqual(started, [["Start", "上线 v2"]]);
  assert.strictEqual(dialog.open, false);

  // Clicking backdrop (target === dialog) closes; clicking body does not.
  startGoal();
  const d2 = appended[appended.length - 1];
  const body2 = d2.kids[0];
  d2.dispatch("click", { target: body2 });
  assert.strictEqual(d2.open, true);
  d2.dispatch("click", { target: d2 });
  assert.strictEqual(d2.open, false);
})().catch((e) => { console.error(e); process.exit(1); });
`
	cmd := exec.Command(node, "-e", harness)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("unified dialog system test failed: %v\n%s", err, out)
	}
}
