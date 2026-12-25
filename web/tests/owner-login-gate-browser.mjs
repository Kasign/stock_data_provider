import assert from "node:assert/strict";
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const contentTypes = { ".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8" };
const server = createServer(async (request, response) => {
  const url = new URL(request.url || "/", "http://127.0.0.1");
  if (url.pathname.endsWith("/api/v1/owner/setup") && request.method === "GET") {
    response.writeHead(200, { "content-type": "application/json" });
    response.end(JSON.stringify({ schema_version: "1.0.0", mode: "login" }));
    return;
  }
  if (url.pathname.endsWith("/api/v1/owner/session") && request.method === "GET") {
    response.writeHead(401, { "content-type": "application/json" });
    response.end(JSON.stringify({ error: { class: "unauthenticated", code: "server.session_unauthenticated", message: "未登录" } }));
    return;
  }
  if (url.pathname.includes("/api/")) {
    response.writeHead(503, { "content-type": "application/json" });
    response.end(JSON.stringify({ error: { code: "fixture.unavailable", message: "isolated browser fixture" } }));
    return;
  }
  const target = path.resolve(webRoot, "." + (url.pathname === "/" ? "/index.html" : url.pathname));
  if (target !== webRoot && !target.startsWith(webRoot + path.sep)) {
    response.writeHead(403); response.end("Forbidden"); return;
  }
  try {
    const body = await readFile(target);
    response.writeHead(200, { "content-type": contentTypes[path.extname(target)] || "application/octet-stream", "cache-control": "no-store" });
    response.end(body);
  } catch {
    response.writeHead(404); response.end("Not found");
  }
});
await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
const address = server.address();
assert.ok(address && typeof address === "object");
const baseUrl = "http://127.0.0.1:" + address.port;
let browser;
try {
  browser = await chromium.launch({ headless: true });
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
  const loginCssResponses = [];
  page.on("response", response => {
    if (new URL(response.url()).pathname === "/owner-login.css") loginCssResponses.push(response.status());
  });
  await page.goto(baseUrl, { waitUntil: "load" });
  await page.locator("#owner-login-gate:not([hidden])").waitFor({ state: "visible" });
  await page.locator("#owner-login-password").waitFor({ state: "visible" });
  assert.deepEqual(loginCssResponses, [200], "Owner login CSS must be served successfully");
  const layout = await page.locator("#owner-login-gate").evaluate(element => {
    const rect = element.getBoundingClientRect();
    const style = getComputedStyle(element);
    return {
      position: style.position,
      display: style.display,
      top: rect.top,
      left: rect.left,
      width: rect.width,
      height: rect.height,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight
    };
  });
  assert.equal(layout.position, "fixed", "login gate must be fixed to the viewport");
  assert.equal(layout.display, "grid", "login gate must use its full-screen layout");
  assert.equal(layout.top, 0);
  assert.equal(layout.left, 0);
  assert.equal(layout.width, layout.viewportWidth);
  assert.equal(layout.height, layout.viewportHeight);
  assert.equal(await page.locator("#owner-login-form").isVisible(), true);
  assert.equal(await page.locator("#settings-form").isVisible(), false, "unauthenticated workspace controls must remain hidden behind the blocking gate");
  console.log("Owner login gate browser acceptance passed: stylesheet loaded and login gate covers the full viewport.");
} finally {
  if (browser) await browser.close();
  await new Promise(resolve => server.close(resolve));
}
