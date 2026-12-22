// Like scripts/duplex/web.py, measure the effect in an isolated browser.
// Only the fixture's search field is writable. The model is scripted and
// the browser adapter below does not exercise the native Mac input gate.
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const { mkdtempSync, rmSync } = require("node:fs");
const { tmpdir } = require("node:os");
const { join } = require("node:path");
const { createInterface } = require("node:readline");
const { test } = require("node:test");

test("a corrected search reaches the requested page once", {
  skip: process.env.ORB_IT !== "1",
  timeout: 90000,
}, async (t) => {
  const { chromium } = require("playwright");
  const dir = mkdtempSync(join(tmpdir(), "orb-turnprobe-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const binary = join(dir, "turnprobe");
  execFileSync("go", ["build", "-tags", "orbqta", "-o", binary, "."], {
    cwd: __dirname, timeout: 60000,
  });
  const browser = await chromium.launch();
  t.after(() => browser.close());

  const context = await browser.newContext({ serviceWorkers: "block" });
  const start = "https://catalog.test/";
  const result = start + "results?q=Vega";
  const navigations = [];
  await context.route("**/*", async (route) => {
    const req = route.request();
    if (req.method() !== "GET" || !req.isNavigationRequest()) return route.abort();
    navigations.push(req.url());
    if (req.url() === start) return route.fulfill({
      contentType: "text/html",
      body: '<form action="/results"><input autofocus aria-label="Catalog" name="q"></form>',
    });
    if (req.url() === result) return route.fulfill({
      contentType: "text/html", body: "<h1>Vega atlas</h1>",
    });
    await route.abort();
  });
  const page = await context.newPage();
  page.setDefaultTimeout(3000);
  const field = page.getByLabel("Catalog");
  const app = "com.google.Chrome";

  const proc = spawn(binary, [], { timeout: 12000 });
  const exit = once(proc, "exit");
  t.after(() => { if (proc.exitCode === null) proc.kill(); });
  const stream = createInterface({ input: proc.stdout })[Symbol.asyncIterator]();
  const send = (kind, data) => proc.stdin.write(JSON.stringify({ kind, ...data }) + "\n");
  async function read(kind) {
    const event = await stream.next();
    assert.equal(event.done, false, "turnprobe exited before " + kind);
    const message = JSON.parse(event.value);
    assert.equal(message.kind, kind);
    return message;
  }
  async function choose(text, mode, args = {}) {
    send("user", { text });
    const msg = await read("model");
    assert.deepEqual(msg.tools, ["select_context"]);
    assert.ok(msg.schemas.select_context.properties.mode.enum.includes(mode));
    send("model", { call: "select_context", args: { mode, ...args } });
  }
  async function propose(args) {
    assert.ok((await read("model")).tools.includes("computer_step"));
    send("model", { call: "computer_step", args });
  }
  async function tool(op) {
    const msg = await read("tool");
    assert.equal(msg.tool, "computer_step");
    assert.equal(msg.args.op, op);
    return msg;
  }
  async function answer(text, { review = false } = {}) {
    await read("model");
    send("model", { text });
    if (review) {
      const check = await read("model");
      assert.deepEqual(check.tools, ["review_readback"]);
      send("model", { call: "review_readback", args: { decision: "release" } });
    }
    assert.equal((await read("text")).text, text);
    assert.equal((await read("done")).interrupted, false);
  }
  const receipt = (status, extra = {}) => send("receipt", { args: { status, app, ...extra } });
  const controls = async () => [{
    id: 1, role: "AXTextField", focused: true, value: await field.inputValue(),
  }];

  await choose("Look up Vela in Chrome.", "control", { activate_app: "Chrome" });
  const launch = await tool("open_app");
  assert.equal(launch.requested_app, "Chrome");
  assert.equal(launch.continue_app, true);
  await page.goto(start);
  receipt("app_frontmost");
  await tool("observe");
  await field.focus();
  receipt("observed", { items: await controls() });
  await answer("The catalog field is empty.", { review: true });

  await choose("I meant Vega.", "clarify_desktop", { correction: true });
  await answer("Search for Vega in Chrome?", { review: true });
  // The first proposal copies an app name absent from the latest reply.
  // Require a bounded model repair before any observation or app launch.
  await choose("Exactement.", "control", { activate_app: "Chrome" });
  const repair = await read("model");
  assert.deepEqual(repair.tools, ["select_context"]);
  assert.ok(repair.schemas.select_context.properties.mode.enum.includes("continue_desktop"));
  send("model", { call: "select_context", args: { mode: "continue_desktop" } });
  assert.equal((await tool("observe")).expected_app, app);
  receipt("observed", { items: await controls() });

  await propose({ op: "type", target: 1, text: "Vega" });
  const edit = await tool("type");
  assert.equal(edit.args.target, 1);
  assert.equal(edit.args.text, "Vega");
  await page.keyboard.insertText(edit.args.text);
  assert.equal(await field.inputValue(), edit.args.text);
  assert.equal(page.url(), start);
  receipt("edit_verified", { items: await controls() });
  await propose({ op: "key", key: "return" });
  assert.deepEqual((await tool("key")).args, { op: "key", key: "return" });
  await page.keyboard.press("Enter");
  receipt("input_delivered", { recovery: "navigate" });
  await tool("observe");
  await page.waitForURL(result);
  const heading = await page.getByRole("heading").innerText();
  assert.equal(heading, "Vega atlas");
  receipt("observed", { items: [{ id: 2, role: "AXHeading", label: heading }] });
  await answer("Vega atlas is visible.", { review: true });
  proc.stdin.end();
  assert.equal((await stream.next()).done, true);
  assert.deepEqual(await exit, [0, null]);
  assert.deepEqual(navigations, [start, result]);
});
