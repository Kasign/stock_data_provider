import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdir, readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import {
  makeRunAggregate,
  makeResultsResponse
} from "./fixtures/researchflow.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const screenshotDir = path.resolve(root, "../browser-screenshots/run-flow-outcomes");
await mkdir(screenshotDir, { recursive: true });

// 服务端 Run 历史摘要不包含证券列表；本测试只用 RunRef 打开真实聚合与结果接口。
const historyItems = [
  { run_ref: "run-partial", status: "partial", template_ref: "quant.research", template_version: "1.4.0", system_as_of: "2026-10-30T06:20:00Z", created_at: "2026-10-30T06:20:00Z", started_at: "2026-10-30T06:20:01Z", finished_at: "2026-10-30T06:21:00Z", result_available: true, termination_reason: null },
  { run_ref: "run-failed", status: "failed", template_ref: "quant.research", template_version: "1.4.0", system_as_of: "2026-10-30T06:19:00Z", created_at: "2026-10-30T06:19:00Z", started_at: "2026-10-30T06:19:01Z", finished_at: "2026-10-30T06:19:30Z", result_available: true, termination_reason: "market_snapshot_failed" },
  { run_ref: "run-strategy-only", status: "succeeded", template_ref: "quant.research", template_version: "1.4.0", system_as_of: "2026-10-30T06:22:00Z", created_at: "2026-10-30T06:22:00Z", started_at: "2026-10-30T06:22:01Z", finished_at: "2026-10-30T06:22:30Z", result_available: true, termination_reason: null },
  { run_ref: "run-unavailable", status: "succeeded", template_ref: "quant.research", template_version: "1.4.0", system_as_of: "2026-10-30T06:18:00Z", created_at: "2026-10-30T06:18:00Z", started_at: "2026-10-30T06:18:01Z", finished_at: "2026-10-30T06:18:30Z", result_available: true, termination_reason: null },
  { run_ref: "run-race-a", status: "succeeded", template_ref: "quant.research", template_version: "1.4.0", system_as_of: "2026-10-30T06:17:00Z", created_at: "2026-10-30T06:17:00Z", started_at: "2026-10-30T06:17:01Z", finished_at: "2026-10-30T06:17:30Z", result_available: true, termination_reason: null },
  { run_ref: "run-race-b", status: "running", template_ref: "quant.research", template_version: "1.4.0", system_as_of: "2026-10-30T06:16:00Z", created_at: "2026-10-30T06:16:00Z", started_at: "2026-10-30T06:16:01Z", finished_at: null, result_available: false, termination_reason: null }
];
const server = createServer(async (req, res) => {
  const p = decodeURIComponent(new URL(req.url || "/", "http://127.0.0.1").pathname);
  const file = path.resolve(root, "." + (p === "/" ? "/index.html" : p));
  if (file !== root && !file.startsWith(root + path.sep)) {
    res.writeHead(403);
    res.end();
    return;
  }
  try {
    const body = await readFile(file), ext = path.extname(file);
    res.writeHead(200, { "content-type": ext === ".html" ? "text/html; charset=utf-8" : ext === ".css" ? "text/css; charset=utf-8" : "text/javascript; charset=utf-8", "cache-control": "no-store" });
    res.end(body);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((ok, fail) => { server.once("error", fail); server.listen(0, "127.0.0.1", ok); });
const addr = server.address();
assert.ok(addr && typeof addr === "object");

let browser, releaseA, startA, releasePartialAttempts, startPartialAttempts;
const startedA = new Promise(resolve => startA = resolve);
const partialAttemptsStarted = new Promise(resolve => startPartialAttempts = resolve);
let aggregateAttempts = 0;
const resultReads = [];
const strategyReads = [];
try {
  browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
  await context.addInitScript(() => {
    localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({ marketBase: "/", analysisBase: "/" }));
  });
  const page = await context.newPage(), pageErrors = [];
  page.on("pageerror", e => pageErrors.push(e.message));
  await page.route("**/*", async route => {
    const p = new URL(route.request().url()).pathname;
    const json = (status, body) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (p === "/api/v1/owner/setup" && route.request().method() === "GET") return json(200, { mode: "login" });
    if (p === "/api/v1/owner/session" && route.request().method() === "GET") return json(200, { authenticated: true, expires_at: "2026-10-30T12:00:00Z" });
    if (p === "/api/v1/owner/session/csrf" && route.request().method() === "POST") return json(200, { authenticated: true, csrf_token: "run-flow-outcomes-csrf" });
    if (p === "/api/v1/researchflow/runs" && route.request().method() === "GET") {
      return json(200, { schema_version: "1.0.0", items: historyItems, next_cursor: null });
    }
    const attemptsMatch = p.match(/^\/api\/v1\/researchflow\/runs\/(run-[a-z-]+)\/attempts$/);
    if (attemptsMatch) {
      const runRef = attemptsMatch[1];
      if (runRef === "run-partial") {
        startPartialAttempts();
        await new Promise(resolve => releasePartialAttempts = resolve);
      }
      return json(200, { schema_version: "1.1.0", run_ref: runRef, attempts: [] });
    }
    const aggregateMatch = p.match(/^\/api\/v1\/researchflow\/runs\/(run-[a-z-]+)$/);
    if (aggregateMatch) {
      const runRef = aggregateMatch[1];
      if (runRef === "run-race-a") {
        // 保留旧用例的慢响应竞态：A 的聚合请求在切换到 B 前不返回。
        startA();
        await new Promise(resolve => releaseA = resolve);
      }
      if (runRef === "run-unavailable" && aggregateAttempts++ === 0) return json(503, { error: "Run 聚合暂不可用" });
      if (runRef === "run-partial") {
        return json(200, makeRunAggregate({
          runRef,
          runStatus: "partial",
          stageStatuses: {
            "quant.sma20": "succeeded",
            "quant.factor": "degraded",
            "quant.trend": "succeeded",
            "quant.risk": "succeeded"
          },
          reasonCodes: { "quant.factor": ["factor_quality_degraded"] }
        }));
      }
      if (runRef === "run-failed") {
        return json(200, makeRunAggregate({
          runRef,
          runStatus: "failed",
          stageStatuses: {
            "quant.sma20": "failed",
            "quant.factor": "succeeded",
            "quant.trend": "succeeded",
            "quant.risk": "succeeded"
          },
          reasonCodes: { "quant.sma20": ["market_snapshot_failed"] }
        }));
      }
      if (runRef === "run-strategy-only") {
        return json(200, makeRunAggregate({ runRef, runStatus: "succeeded", stageStatuses: { "quant.strategy.evaluate": "succeeded" } }));
      }
      if (runRef === "run-race-b") return json(200, makeRunAggregate({ runRef, runStatus: "running" }));
      return json(200, makeRunAggregate({ runRef }));
    }
    const resultsMatch = p.match(/^\/api\/v1\/researchflow\/runs\/(run-[a-z-]+)\/results$/);
    if (resultsMatch) {
      const runRef = resultsMatch[1];
      resultReads.push(runRef);
      if (runRef === "run-failed") return json(200, makeResultsResponse({ runRef, resultTypes: [] }));
      if (runRef === "run-strategy-only") return json(404, { error: "没有通用领域结果" });
      if (runRef === "run-partial") return json(200, makeResultsResponse({ runRef, qualityStatus: "partial", resultStatus: "partial" }));
      return json(200, makeResultsResponse({ runRef }));
    }
    const backtestOutputMatch = p.match(/^\/api\/v1\/researchflow\/runs\/(run-[a-z-]+)\/stages\/quant\\.backtest\/output$/);
    if (backtestOutputMatch) return json(404, { error: "该 Run 不包含日线回测 Stage" });
    const strategyOutputMatch = p.match(/^\/api\/v1\/researchflow\/runs\/(run-[a-z-]+)\/stages\/quant\.strategy\.evaluate\/output$/);
    if (strategyOutputMatch) {
      const runRef = strategyOutputMatch[1];
      strategyReads.push(runRef);
      return json(200, {
        schema_version: "1.1.0", run_ref: runRef, stage_code: "quant.strategy.evaluate",
        output_type: "quant.strategy_evaluation", output_schema_version: "2.0.0",
        payload: {
          schema_version: "2.0.0", run_ref: runRef, entry_status: "matched", exit_status: "not_matched", strategy_ref: "strategy_momentum", strategy_version: 2,
          security_id: "600000.SH", trade_date: "2026-10-30", system_as_of: "2026-10-30T15:59:59Z",
          status: "matched", rule_results: [{
          group: "entry", rule_id: "momentum_5d", status: "matched", actual: "0.05",
          result_type: "factor", result_id: "quant_result:sha256:" + "c".repeat(64)
        }]
        }
      });
    }
    const reportMatch = p.match(/^\/api\/v1\/researchflow\/runs\/(run-[a-z-]+)\/result$/);
    if (reportMatch && reportMatch[1] === "run-strategy-only") return json(404, { error: "没有完整报告" });
    if (p.includes("/api/") || p.endsWith("/readyz")) return json(503, { error: "fixture endpoint unavailable" });
    return route.continue();
  });
  await page.goto("http://127.0.0.1:" + addr.port, { waitUntil: "load" });
  await page.locator('.nav-link[data-view="research"]').click();
  await page.locator('[data-subview-tabs="research"] [data-subview="run"]').click();
  await page.locator("#tasks-view").waitFor({ state: "visible" });
  await page.waitForFunction(() => document.querySelector("#owner-session-status-pill")?.dataset.sessionMode === "logged_in" && document.querySelector("#owner-login-gate")?.hidden === true);
  // 1. partial：Stage 降级 + 授权领域结果降级渲染。
  await page.locator('[data-open-run-ref="run-partial"]').click();
  await page.locator("#run-flow-dialog[open]").waitFor();
  await page.waitForFunction(() => document.querySelector("#task-run-status-pill")?.dataset.runStatus === "partial");
  const attemptsStartedBeforeAggregateWait = await Promise.race([
    partialAttemptsStarted.then(() => true),
    new Promise(resolve => setTimeout(() => resolve(false), 3000))
  ]);
  assert.equal(attemptsStartedBeforeAggregateWait, true, "Attempt history request must start without waiting for the Run aggregate");
  assert.equal(await page.locator("#task-events .run-flow-node").count(), 5, "Run/Stage flow includes the optional strategy Stage while Attempt history is pending");
  assert.match(await page.locator("#task-status-pill").textContent(), /部分完成/);
  assert.match(await page.locator("#task-run-status-pill").textContent(), /部分结果/);
  assert.equal(await page.locator("#task-events .run-flow-node").count(), 5);
  assert.equal(await page.locator("#task-events .event-row-degraded").count(), 1, "degraded stage keeps its status in the aggregate projection");
  await page.locator('#task-events .event-row-degraded button[data-task-event-sequence]').click();
  assert.match(await page.locator("#task-event-json").textContent(), /"stage_code": "quant.factor"/);
  assert.match(await page.locator("#task-event-json").textContent(), /factor_quality_degraded/);
  assert.match(await page.locator("#task-result-note").textContent(), /非完整研究报告/);
  assert.ok(resultReads.includes("run-partial"));
  releasePartialAttempts?.();
  await page.locator("#close-run-flow-dialog").click();
  await page.locator("#run-flow-dialog:not([open])").waitFor({ state: "hidden" });
  // 2. failed：失败状态由 Stage reason_codes 驱动，不伪造事件详情。
  await page.locator('[data-open-run-ref="run-failed"]').click();
  await page.locator("#run-flow-dialog[open]").waitFor();
  await page.waitForFunction(() => document.querySelector("#task-run-status-pill")?.dataset.runStatus === "failed");
  assert.match(await page.locator("#task-status-pill").textContent(), /执行失败/);
  assert.equal(await page.locator("#task-error").getAttribute("role"), "alert");
  assert.equal(await page.locator("#task-error-title").textContent(), "任务执行失败");
  assert.equal(await page.locator("#task-error-message").isVisible(), false, "failure detail is not fabricated from Stage reason codes");
  assert.equal(await page.locator("#task-error-code").textContent(), "", "Run history summary does not invent a Run-level failure code from a Stage reason");
  await page.locator('#task-events [data-task-event-sequence="1"]').click();
  assert.match(await page.locator("#task-event-json").textContent(), /market_snapshot_failed/,
    "the actual failure reason remains available on its Stage detail");
  assert.match(await page.locator("#task-run-status-pill").textContent(), /分析失败/);
  assert.ok(resultReads.includes("run-failed"));
  await page.locator("#close-run-flow-dialog").click();
  await page.locator("#run-flow-dialog:not([open])").waitFor({ state: "hidden" });
  // 3. Run 聚合暂不可用：无结果读取，刷新后恢复并读取降级结果。
  await page.locator('[data-open-run-ref="run-unavailable"]').click();
  await page.locator("#run-flow-dialog[open]").waitFor();
  await page.waitForFunction(() => document.querySelector("#task-poll-label")?.textContent.includes("Run 状态刷新失败"));
  assert.equal(resultReads.includes("run-unavailable"), false, "no results read while Run aggregate is unavailable");
  assert.match(await page.locator("#task-status-pill").textContent(), /状态刷新失败/);
  await page.locator("#refresh-task").click();
  await page.waitForFunction(() => document.querySelector("#task-run-status-pill")?.dataset.runStatus === "succeeded", null, { timeout: 10000 });
  assert.equal(aggregateAttempts, 2, "aggregate endpoint retried exactly once on refresh");
  assert.ok(resultReads.includes("run-unavailable"));
  assert.equal(await page.locator(".analysis-result-card").count(), 4);
  await page.locator("#close-run-flow-dialog").click();
  await page.locator("#run-flow-dialog:not([open])").waitFor({ state: "hidden" });
  // 4. 通用结果与完整报告均不可用时，仍显示独立持久化的策略 Stage Output。
  await page.locator('[data-open-run-ref="run-strategy-only"]').click();
  await page.locator("#run-flow-dialog[open]").waitFor();
  await page.waitForFunction(() => document.querySelector("#task-run-status-pill")?.dataset.runStatus === "succeeded");
  await page.locator(".strategy-evaluation-block").waitFor({ state: "visible" });
  const strategyOnlyText = await page.locator("#task-result-structured").textContent();
  assert.match(strategyOnlyText, /通用研究结果/);
  assert.match(strategyOnlyText, /策略评估结果/);
  assert.match(strategyOnlyText, /策略条件已满足/);
  assert.match(strategyOnlyText, /规则已匹配/);
  assert.match(strategyOnlyText, /实际值 0.05/);
  assert.match(strategyOnlyText, /来源 因子 ResultID quant_result:sha256:/, "strategy output shows the original Quant Result ID");
  assert.ok(resultReads.includes("run-strategy-only"));
  assert.ok(strategyReads.includes("run-strategy-only"));
  await page.locator("#close-run-flow-dialog").click();
  await page.locator("#run-flow-dialog:not([open])").waitFor({ state: "hidden" });
  // 5. 慢响应竞态：切到 B 后，A 的迟到聚合响应不得覆盖当前 Run 或触发结果读取。
  await page.locator('[data-open-run-ref="run-race-a"]').click();
  await page.locator("#run-flow-dialog[open]").waitFor();
  await startedA;
  await page.locator("#close-run-flow-dialog").click();
  await page.locator("#run-flow-dialog:not([open])").waitFor({ state: "hidden" });
  await page.locator('[data-open-run-ref="run-race-b"]').click();
  await page.locator("#run-flow-dialog[open]").waitFor();
  await page.waitForFunction(() => document.querySelector("#task-id-value")?.textContent === "run-race-b" && document.querySelector("#task-status-pill")?.textContent.includes("执行中"));
  assert.equal(await page.locator("#task-run-status-pill").getAttribute("data-run-status"), "unknown");
  releaseA();
  await page.waitForTimeout(150);
  assert.equal(await page.locator("#task-id-value").textContent(), "run-race-b");
  assert.match(await page.locator("#task-status-pill").textContent(), /执行中/);
  assert.equal(resultReads.includes("run-race-a"), false, "stale Run response must not read results");
  assert.deepEqual(pageErrors, []);
  await page.screenshot({ path: path.join(screenshotDir, "1280x900.png"), fullPage: false, animations: "disabled" });
  console.log("PASS Run Flow partial, failed, aggregate recovery, strategy-only output and stale-response isolation");
  await context.close();
} finally {
  if (browser) await browser.close();
  await new Promise(resolve => server.close(resolve));
}
