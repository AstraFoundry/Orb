// No browser profile, external requests, arbitrary URLs or script execution
// from the model. The result number is generated after the sole submission.
const { chromium } = require("playwright");
const { randomInt } = require("node:crypto");
const { createInterface } = require("node:readline");
const assert = require("node:assert/strict");

async function catalog(browser) {
  const context = await browser.newContext({ serviceWorkers: "block" });
  const start = "https://catalog.test/";
  const term = process.argv[2];
  const result = start + "results?" + new URLSearchParams({ q: term });
  let submissions = 0;
  await context.route("**/*", route => {
    const req = route.request();
    if (req.method() !== "GET" || !req.isNavigationRequest()) return route.abort();
    if (req.url() === start) return route.fulfill({
      contentType: "text/html",
      body: '<meta charset="utf-8"><form action="/results"><input autofocus aria-label="Catalog" name="q"></form>',
    });
    if (++submissions !== 1 || req.url() !== result) return route.abort();
    return route.fulfill({
      contentType: "text/html",
      body: '<meta charset="utf-8"><h1>' +
        new URL(req.url()).searchParams.get("q").replaceAll("&", "&amp;").replaceAll("<", "&lt;") +
        " record " + randomInt(100000, 1000000) + "</h1>",
    });
  });
  const page = await context.newPage();
  page.setDefaultTimeout(4000);
  await page.goto(start);
  const field = page.getByLabel("Catalog");
  await field.focus();
  for await (const line of createInterface({ input: process.stdin })) {
    const step = JSON.parse(line);
    switch (step.op) {
      case "read":
        break;
      case "type":
      case "replace":
        assert.equal(await field.inputValue(), step.old || "");
        await field.fill(step.text);
        break;
      case "key":
        assert.equal(step.key, "return");
        assert.equal(await field.inputValue(), term);
        await page.keyboard.press("Enter");
        await page.waitForURL(result);
        break;
      default:
        throw Error("unsupported catalog operation");
    }
    const state = { url: page.url(), submissions };
    if (state.url === start) {
      state.value = await field.inputValue();
      state.focused = await field.evaluate(el => el === document.activeElement);
    } else {
      assert.equal(state.url, result);
      state.heading = await page.getByRole("heading").innerText();
    }
    console.log(JSON.stringify(state));
  }
}
chromium.launch().then(async browser => {
  try { await catalog(browser); } finally { await browser.close(); }
}).catch(err => { console.error(err); process.exitCode = 1; });
