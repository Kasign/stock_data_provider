#!/usr/bin/env node
// 本地 UI 走查：用真实 Chrome + CDP 检查 10 个一级 Tab、页内横向 Tab、双主题与多宽度。
// 只用 Node 内置能力（fetch / WebSocket），不依赖 Playwright；CI 不跑，作为发版前证据。
//
// 用法：
//   CHROME_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
//   node tests/visual-audit.mjs --base http://127.0.0.1:8123
//
// 参数：
//   --base <url>     被检查的站点，默认 http://127.0.0.1:8123
//   --widths <list>  参与检查的宽度，默认 1440,390
//   --shots <dir>    截图输出目录，给了才截图
//   --mock           以演示数据模式（?mock=1）检查，用于验证 mock 覆盖到的页面
//   --mock           以演示数据模式（?mock=1）检查，用于验证 mock 覆盖到的页面
//   --keep-open      检查结束后不关闭浏览器（调试用）
//
// 退出码：0 表示无控制台异常、无横向溢出、10 个 Tab 与横向 Tab 全部可切换。

import { spawn } from "node:child_process";
import { mkdir, writeFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const args = process.argv.slice(2);
const argOf = (name, fallback) => {
  const index = args.indexOf(name);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};

const BASE = argOf("--base", "http://127.0.0.1:8123").replace(/\/$/, "");
const WIDTHS = argOf("--widths", "1440,390").split(",").map((value) => Number(value.trim())).filter(Boolean);
const SHOTS = argOf("--shots", "");
const PORT = Number(argOf("--port", "9333"));
const USE_MOCK = args.includes("--mock");
const CHROME = process.env.CHROME_PATH ||
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const TABS = ["market", "stocks", "watchlist", "research", "screening", "quant", "chat", "learn", "system", "settings"];
const THEMES = ["dark", "light"];

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function launchChrome() {
  const profile = path.join(tmpdir(), "stock-webui-audit-" + process.pid);
  await rm(profile, { recursive: true, force: true });
  const child = spawn(CHROME, [
    "--headless=new",
    "--disable-gpu",
    "--no-first-run",
    "--no-default-browser-check",
    `--remote-debugging-port=${PORT}`,
    `--user-data-dir=${profile}`,
    "--window-size=1440,1000",
    "about:blank"
  ], { stdio: "ignore" });

  for (let attempt = 0; attempt < 40; attempt += 1) {
    await sleep(250);
    try {
      const response = await fetch(`http://127.0.0.1:${PORT}/json/version`);
      if (response.ok) return child;
    } catch {
      // 浏览器还没起来，继续等。
    }
  }
  throw new Error("Chrome 未能在预期时间内启动，请确认 CHROME_PATH 指向可执行文件。");
}

function connect(wsUrl) {
  const socket = new WebSocket(wsUrl);
  let nextId = 0;
  const pending = new Map();
  const events = [];

  socket.addEventListener("message", (event) => {
    const message = JSON.parse(event.data);
    if (message.id && pending.has(message.id)) {
      const { resolve, reject } = pending.get(message.id);
      pending.delete(message.id);
      if (message.error) reject(new Error(JSON.stringify(message.error)));
      else resolve(message.result);
      return;
    }
    if (message.method) events.push(message);
  });

  const ready = new Promise((resolve) => socket.addEventListener("open", resolve));
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++nextId;
    pending.set(id, { resolve, reject });
    socket.send(JSON.stringify({ id, method, params }));
  });

  return { socket, ready, send, events };
}

function takeErrors(events) {
  const errors = [];
  for (const event of events.splice(0)) {
    if (event.method === "Runtime.exceptionThrown") {
      const details = event.params.exceptionDetails;
      errors.push("异常：" + (details.exception?.description || details.text));
    }
    if (event.method === "Runtime.consoleAPICalled" && event.params.type === "error") {
      errors.push("控制台：" + event.params.args.map((arg) => arg.value ?? arg.description).join(" "));
    }
  }
  return errors;
}

const chrome = await launchChrome();
const targets = await (await fetch(`http://127.0.0.1:${PORT}/json/list`)).json();
const page = targets.find((target) => target.type === "page");
const { socket, ready, send, events } = connect(page.webSocketDebuggerUrl);
await ready;
await send("Page.enable");
await send("Runtime.enable");

const evaluate = async (expression) => {
  const result = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
  if (result.exceptionDetails) {
    throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
  }
  return result.result?.value;
};

if (SHOTS) await mkdir(SHOTS, { recursive: true });

if (SHOTS) await mkdir(SHOTS, { recursive: true });

const problems = [];
const summary = [];

for (const theme of THEMES) {
  for (const width of WIDTHS) {
    await send("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: width < 500 });
    await send("Page.navigate", { url: `${BASE}/?audit=${theme}-${width}${USE_MOCK ? "&mock=1" : ""}` });
    await sleep(3000);
    await evaluate(`localStorage.setItem('stock-provider-webui.theme.v1', ${JSON.stringify(theme)})`);
    // 主题在模块加载时应用，改存储后需要真正重载一次。
    await send("Page.reload", { ignoreCache: false });
    await sleep(3500);
    takeErrors(events);

    const applied = await evaluate("document.documentElement.getAttribute('data-theme')");
    if (applied !== theme) problems.push(`${theme}/${width}: 主题未生效，实际 ${applied}`);

    for (const tab of TABS) {
      const state = await evaluate(`(async () => {
        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
        document.querySelector('.nav-link[data-view="${tab}"]').click();
        await sleep(220);
        const tabs = [...document.querySelectorAll('#${tab}-view .subview-tab')];
        for (const item of tabs) { item.click(); await sleep(140); }
        const visible = [...document.querySelectorAll('.view')].filter((node) => !node.hidden).map((node) => node.id);
        return {
          hash: location.hash,
          visible,
          subs: tabs.length,
          overflow: document.documentElement.scrollWidth - window.innerWidth
        };
      })()`);

      if (state.overflow > 1) problems.push(`${theme}/${width}/${tab}: 横向溢出 ${state.overflow}px`);
      if (state.visible.length !== 1 || state.visible[0] !== `${tab}-view`) {
        problems.push(`${theme}/${width}/${tab}: 可见视图异常 ${state.visible.join(",") || "无"}`);
      }
      summary.push(`${theme}/${width}/${tab} hash=${state.hash} subs=${state.subs}`);

      if (SHOTS) {
        const shot = await send("Page.captureScreenshot", { format: "png" });
        await writeFile(path.join(SHOTS, `${theme}-${width}-${tab}.png`), Buffer.from(shot.data, "base64"));
      }

      const errors = takeErrors(events);
      for (const error of errors) problems.push(`${theme}/${width}/${tab}: ${error}`);
    }
  }
}

if (problems.length) {
  console.log("发现问题：");
  for (const problem of problems) console.log("  - " + problem);
} else {
  console.log(`检查通过：${THEMES.length} 个主题 × ${WIDTHS.length} 个宽度 × ${TABS.length} 个 Tab，无控制台异常与横向溢出。`);
}
console.log(summary.join("\n"));

if (!args.includes("--keep-open")) {
  socket.close();
  chrome.kill("SIGTERM");
}
process.exit(problems.length ? 1 : 0);
