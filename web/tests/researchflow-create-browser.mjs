// 浏览器验收：通过表单创建任务的完整 Researchflow 主流程。
// 覆盖"能用"的核心链路：填表提交 → POST /researchflow/runs → Run/Stage 聚合轮询 →
// 降级领域结果渲染（非完整报告）。验证浏览器全程不请求旧 /analysis 端点。
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const screenshotDir = path.resolve(webRoot, "..", "browser-screenshots");
const viewports = [{ width: 1280, height: 900 }];

const stages = [
  { stage_code: "quant.sma20", status: "succeeded" },
  { stage_code: "quant.factor", status: "succeeded" },
  { stage_code: "quant.trend", status: "succeeded" },
  { stage_code: "quant.risk", status: "degraded" },
  { stage_code: "quant.strategy.evaluate", status: "succeeded" }
].map((stage, index) => ({
  schema_version: "1.1.0",
  stage_ref: "stage-" + (index + 1),
  run_ref: "run-created-1",
  stage_code: stage.stage_code,
  status: stage.status,
  version: 1,
  required: stage.stage_code !== "quant.strategy.evaluate",
  dependency_stage_refs: [],
  retry_policy_ref: "",
  reason_codes: stage.status === "degraded" ? ["RISK_FACTS_STALE"] : [],
  output_ref: stage.status === "skipped" ? null : "out-" + (index + 1),
  created_at: "2026-11-28T02:00:00Z"
}));

const resultsResponse = {
  schema_version: "1.1.0",
  run_ref: "run-created-1",
  resource_kind: "authorized_domain_results",
  results: [
    {
      result_id: "res-ind", result_type: "indicator", scope: { symbol: "600519.SH" },
      system_as_of: "2026-11-27", quality_status: "valid", result_status: "succeeded",
      authorization_ref: "auth-ind", payload_schema_version: "1.0.0",
      payload: { indicator_code: "sma20", value: 1680.5 }
    },
    {
      result_id: "res-factor", result_type: "factor", scope: { symbol: "600519.SH" },
      system_as_of: "2026-11-27", quality_status: "valid", result_status: "succeeded",
      authorization_ref: "auth-factor", payload_schema_version: "1.0.0",
      payload: { factor_code: "momentum_20d", value: 0.081 }
    },
    {
      result_id: "res-trend", result_type: "trend", scope: { symbol: "600519.SH" },
      system_as_of: "2026-11-27", quality_status: "valid", result_status: "succeeded",
      authorization_ref: "auth-trend", payload_schema_version: "1.0.0",
      payload: { direction: "up", strength: 0.62 }
    },
    {
      result_id: "res-risk", result_type: "risk", scope: { symbol: "600519.SH" },
      system_as_of: "2026-11-27", quality_status: "restricted", result_status: "degraded",
      authorization_ref: "auth-risk", payload_schema_version: "1.0.0"
    }
  ]
};

const server = createServer(async (req, res) => {
  const pathname = decodeURIComponent(new URL(req.url || "/", "http://127.0.0.1").pathname);
  const target = path.resolve(webRoot, "." + (pathname === "/" ? "/index.html" : pathname));
  if (target !== webRoot && !target.startsWith(webRoot + path.sep)) {
    res.writeHead(403); res.end("Forbidden"); return;
  }
  try {
    const body = await readFile(target);
    const ext = path.extname(target);
    const type = ext === ".html" ? "text/html; charset=utf-8" : ext === ".css" ? "text/css; charset=utf-8" : [".js", ".mjs"].includes(ext) ? "text/javascript; charset=utf-8" : "application/octet-stream";
    res.writeHead(200, { "content-type": type, "cache-control": "no-store" });
    res.end(body);
  } catch {
    res.writeHead(404); res.end("Not found");
  }
});

await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
const address = server.address();
assert.ok(address && typeof address === "object");
const baseUrl = "http://127.0.0.1:" + address.port;
let browser;

try {
  browser = await chromium.launch({ headless: true });
  for (const viewport of viewports) {
    const context = await browser.newContext({ viewport, reducedMotion: "reduce" });
    await context.addInitScript(() => {
      localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({
        marketBase: "/", analysisBase: "/", apiKey: ""
      }));
    });
    const page = await context.newPage();
    const pageErrors = [];
    page.on("pageerror", (error) => pageErrors.push(error.message));

    let createRequests = 0;
    let strategyListReads = 0;
    let runPolls = 0;
    let resultReads = 0;
    let csrfHeaderSeen = false;
    let legacyCalls = 0;
    let lastCreateBody = null;
    let factorCreateRequests = 0;
    let factorRunPolls = 0;
    let factorResultReads = 0;
    let factorCsrfHeaderSeen = false;
    const factorCreateBodies = [];

    await page.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      const pathname = url.pathname;
      const method = route.request().method();
      const json = (status, body) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

      if (pathname.includes("/api/v1/analysis/")) {
        legacyCalls += 1;
        return json(410, { error: "legacy analysis endpoint is retired" });
      }
      if (pathname === "/api/v1/owner/setup") return json(200, { mode: "login" });
      if (pathname === "/api/v1/owner/session" && method === "GET") return json(200, { authenticated: true, expires_at: "2026-11-28T12:00:00Z" });
      if (pathname === "/api/v1/owner/session/csrf" && method === "POST") return json(200, { authenticated: true, csrf_token: "browser-create-csrf" });
      if (pathname === "/api/v1/owner/researchflow/templates" && method === "GET") {
        return json(200, {
          templates: [
            { template_ref: "quant.factor.research", template_version: "1.0.0" },
            { template_ref: "quant.factor.research.series", template_version: "1.0.0" }
          ],
          complete_report_available: false
        });
      }
      if (pathname === "/api/v1/researchflow/runs" && method === "GET") {
        return json(200, {
          schema_version: "1.0.0",
          items: [{
            run_ref: "run-created-1", status: "succeeded",
            template_ref: "quant.research", template_version: "1.4.1",
            system_as_of: "2026-11-28T02:00:00Z", created_at: "2026-11-28T02:00:00Z",
            started_at: "2026-11-28T02:00:01Z", finished_at: "2026-11-28T02:01:00Z",
            result_available: true, termination_reason: null
          }],
          next_cursor: null
        });
      }
      if (pathname === "/api/v1/owner/quant/strategies" && method === "GET") {
        strategyListReads += 1;
        return json(200, {
          schema_version: "2.0.0",
          items: [{
            strategy_ref: "strategy_test", current_version: 2,
            created_at: "2026-11-20T08:00:00Z", updated_at: "2026-11-22T08:00:00Z",
            name: "20日动量策略", description: "",
            rule_set_version: "rules.v2", algorithm_version: "strategy-evaluator.v2",
            rules: {
              entry: { combination: "all", rules: [{
                rule_id: "entry_momentum", metric_code: "momentum_20d",
                schema_version: "1.0.0", algorithm_version: "1.0.0",
                operator: "gt", threshold: "0.05"
              }] },
              exit: { combination: "all", rules: [{
                rule_id: "exit_momentum", metric_code: "momentum_20d",
                schema_version: "1.0.0", algorithm_version: "1.0.0",
                operator: "lt", threshold: "-0.02"
              }] }
            },
            parameter_schema: { type: "object" }, default_parameters: {}
          }],
          next_cursor: null
        });
      }

      if (pathname === "/api/v1/market/latest-trading-day" && method === "GET") {
        return json(200, { trading_day: "2026-11-27" });
      }
      if (pathname === "/api/v1/researchflow/runs" && method === "POST") {
        let requestBody = {};
        try { requestBody = JSON.parse(route.request().postData() || "{}"); } catch {}
        if (requestBody.template_ref === "quant.factor.research" ||
            requestBody.template_ref === "quant.factor.research.series") {
          factorCreateRequests += 1;
          factorCsrfHeaderSeen = route.request().headers()["x-csrf-token"] === "browser-create-csrf";
          factorCreateBodies.push(requestBody);
          const series = requestBody.template_ref === "quant.factor.research.series";
          const runRef = series ? "factor-run-series" : "factor-run-single";
          return json(200, {
            schema_version: "1.1.0",
            run: {
              run_ref: runRef, status: "created", version: 1,
              system_as_of: "2026-12-28T02:00:00Z", template_ref: requestBody.template_ref,
              template_version: "1.0.0", input_snapshot_refs: [], correlation_id: runRef,
              created_at: "2026-12-28T02:00:00Z"
            },
            stages: [{
              run_ref: runRef, stage_ref: runRef + "-stage", stage_code: requestBody.template_ref,
              status: "succeeded", required: true, output_ref: runRef + "-output",
              reason_codes: [], diagnostic_refs: []
            }]
          });
        }
        createRequests += 1;
        csrfHeaderSeen = route.request().headers()["x-csrf-token"] === "browser-create-csrf";
        try { lastCreateBody = JSON.parse(route.request().postData() || "{}"); } catch {}
        return json(200, {
          schema_version: "1.1.0",
          run: {
            run_ref: "run-created-1", status: "created", version: 1,
            system_as_of: "2026-11-28T02:00:00Z", deadline_at: "2026-11-28T03:00:00Z",
            template_ref: "quant.research", template_version: "1.4.1",
            template_fingerprint: "fp", input_snapshot_refs: [], correlation_id: "corr",
            created_at: "2026-11-28T02:00:00Z"
          },
          stages
        });
      }
      if (pathname === "/api/v1/researchflow/runs/run-created-1/stages/quant.backtest/output") {
        return json(404, { error: "backtest stage is not part of this Run" });
      }
      if (pathname === "/api/v1/researchflow/runs/run-created-1/stages/quant.strategy.evaluate/output") {
        return json(200, {
          schema_version: "1.1.0",
          run_ref: "run-created-1",
          stage_code: "quant.strategy.evaluate",
          output_type: "quant.strategy_evaluation",
          output_schema_version: "2.0.0",
          payload: {
            schema_version: "2.0.0", run_ref: "run-created-1",
            strategy_ref: "strategy_test",
            strategy_version: 2,
            security_id: "600519.SH",
            trade_date: "2026-11-27",
            system_as_of: "2026-11-28T02:00:00Z",
            status: "matched", entry_status: "matched", exit_status: "matched",
            rule_results: [
              { group: "entry", rule_id: "entry_momentum", result_id: "res-factor", result_type: "factor", status: "matched", actual: "0.081" },
              { group: "exit", rule_id: "exit_momentum", result_id: "res-factor", result_type: "factor", status: "matched", actual: "-0.03" }
            ]
          },
          quality_summary: { status: "valid", entry_status: "matched", exit_status: "matched", rules: 2 }
        });
      }
      const factorRunMatch = pathname.match(/\/api\/v1\/researchflow\/runs\/(factor-run-single|factor-run-series)(?:\/(results))?$/);
      if (factorRunMatch) {
        const series = factorRunMatch[1] === "factor-run-series";
        const runRef = factorRunMatch[1];
        if (factorRunMatch[2] === "results") {
          factorResultReads += 1;
          return json(200, {
            resource_kind: "authorized_domain_results",
            run_ref: runRef,
            results: [{
              result_id: series ? "factor-series-result" : "factor-single-result",
              result_type: series ? "factor_research_series" : "factor_research",
              result_status: "completed", quality_status: "valid", scope: {},
              system_as_of: "2026-12-28T02:00:00Z",
              authorization_ref: series ? "auth-factor-series" : "auth-factor-single",
              payload: series ? {
                factor_code: "momentum_5d", decision_count: 2,
                ic_series: { sample_count: 2, mean: 0.12, sample_std_dev: 0.05, icir: 2.4, positive_ratio: 1 },
                decisions: [
                  { decision_date: "2026-10-29", sample_count: 12, rank_ic: 0.1, rank_ic_status: "completed", group_return_status: "completed", top_bottom_spread: 0.04 },
                  { decision_date: "2026-10-30", sample_count: 12, rank_ic: 0.14, rank_ic_status: "completed", group_return_status: "completed", top_bottom_spread: 0.05 }
                ],
                group_return_series: { groups: [{ group: 1, decision_count: 2, mean_return: 0.02 }] }
              } : {
                factor_code: "momentum_5d", rank_ic: 0.18, rank_ic_status: "completed",
                sample_count: 12, group_return_status: "completed", top_bottom_spread: 0.05,
                decision_date: "2026-10-30", forward_return_trading_days: 5,
                forward_return_start_date: "2026-10-31", forward_return_end_date: "2026-11-07",
                groups: [
                  { group: 1, sample_count: 4, return: 0.01 },
                  { group: 2, sample_count: 4, return: 0.02 },
                  { group: 3, sample_count: 4, return: 0.06 }
                ],
                exclusions: []
              }
            }]
          });
        }
        factorRunPolls += 1;
        return json(200, {
          schema_version: "1.1.0",
          run: {
            run_ref: runRef, status: "succeeded", version: 2,
            system_as_of: "2026-12-28T02:00:00Z",
            template_ref: series ? "quant.factor.research.series" : "quant.factor.research",
            template_version: "1.0.0", input_snapshot_refs: [], correlation_id: runRef,
            created_at: "2026-12-28T02:00:00Z", finished_at: "2026-12-28T02:01:00Z"
          },
          stages: [{
            run_ref: runRef, stage_ref: runRef + "-stage",
            stage_code: series ? "quant.factor.research.series" : "quant.factor.research",
            status: "succeeded", required: true, output_ref: runRef + "-output",
            reason_codes: [], diagnostic_refs: []
          }],
          result_summary: null
        });
      }
      const runMatch = pathname.match(/\/api\/v1\/researchflow\/runs\/(run-created-1)(?:\/(results))?$/);
      if (runMatch) {
        if (runMatch[2] === "results") {
          resultReads += 1;
          return json(200, resultsResponse);
        }
        runPolls += 1;
        return json(200, {
          schema_version: "1.1.0",
          run: {
            run_ref: "run-created-1", status: "succeeded", version: 3,
            system_as_of: "2026-11-28T02:00:00Z", deadline_at: "2026-11-28T03:00:00Z",
            template_ref: "quant.research", template_version: "1.4.1",
            template_fingerprint: "fp", input_snapshot_refs: [], correlation_id: "corr",
            created_at: "2026-11-28T02:00:00Z", finished_at: "2026-11-28T02:01:00Z"
          },
          stages
        });
      }
      if (pathname.includes("/api/") || /\/(?:health\/ready|readyz)$/.test(pathname)) {
        return json(503, { error: "researchflow-create fixture: endpoint not included" });
      }
      return route.continue();
    });

    await page.goto(baseUrl, { waitUntil: "load", timeout: 30000 });
    await page.waitForFunction(() => document.querySelector("#owner-session-status-pill")?.dataset.sessionMode === "logged_in" && document.querySelector("#owner-login-gate")?.hidden === true);
    assert.deepEqual(pageErrors, [], "应用启动时不应有未捕获异常: " + pageErrors.join(" | "));
    await page.locator('.nav-link[data-view="research"]').click();
    await page.waitForTimeout(0);
    assert.deepEqual(pageErrors, [], "研究中心导航切换时不应有未捕获异常: " + pageErrors.join(" | "));
    assert.equal(await page.evaluate(() => window.location.hash), "#research",
      "研究中心导航点击必须切换到研究路由");
    await page.locator("#research-view").waitFor({ state: "visible" });
    await page.locator('[data-subview-tabs="research"] [data-subview="run"]').click();
    await page.locator("#research-panel-run").waitFor({ state: "visible" });
    await page.locator("#tasks-view").waitFor({ state: "visible" });
    await page.locator('[data-open-run-ref="run-created-1"]').waitFor({ state: "visible" });
    assert.equal(await page.locator("#recent-runs-count").textContent(), "1 条",
      "登录后研究历史必须来自服务端 Run 列表");
    await page.locator("#task-symbols").fill("600519");
    await page.locator("#idempotency-key").fill("browser-create-key");
    // 策略下拉框采用按需加载；真实用户打开下拉框时会触发 focus 读取。
    await page.locator("#task-strategy").focus();
    await page.locator("#task-strategy option[value=" + '"strategy_test|2"' + "]").waitFor({ state: "attached" });
    await page.locator("#task-strategy").selectOption("strategy_test|2");
    await page.locator("#create-task-button").click();

    // 创建走新 API；终态后读取降级结果。
    await page.waitForFunction(() => document.querySelector("#task-result-section") && !document.querySelector("#task-result-section").hidden, null, { timeout: 15000 });
    await page.waitForFunction(() => (document.querySelector("#task-result-structured")?.children.length || 0) > 0, null, { timeout: 10000 }).catch(async (error) => {
      const debug = await page.evaluate(() => ({
        resultNote: document.querySelector("#task-result-note")?.textContent || "",
        resultHTML: document.querySelector("#task-result-structured")?.innerHTML || "",
        taskError: document.querySelector("#task-error")?.textContent || "",
        taskStatus: document.querySelector("#task-status-pill")?.textContent || "",
        runStatus: document.querySelector("#task-run-status-pill")?.textContent || ""
      }));
      throw new Error(error.message + " debug=" + JSON.stringify({ debug, createRequests, runPolls, resultReads, pageErrors }));
    });

    assert.equal(strategyListReads, 1, "打开策略下拉框必须读取一次服务端策略列表");
    assert.equal(createRequests, 1, "表单创建必须恰好调用一次 Researchflow 创建端点");
    assert.equal(csrfHeaderSeen, true, "创建请求必须携带 Owner Session CSRF Token");
    assert.ok(runPolls >= 1, "必须轮询 Run/Stage 聚合状态");
    assert.equal(resultReads, 1, "终态后读取一次授权领域结果");
    assert.equal(legacyCalls, 0, "浏览器全程不得请求旧 Analysis 端点");

    // 创建命令字段符合 create-run-request 1.1.0。
    assert.equal(lastCreateBody?.schema_version, "1.1.0");
    assert.equal(lastCreateBody?.template_ref, "quant.research");
    assert.equal(lastCreateBody?.template_version, "1.4.1");
    assert.equal(lastCreateBody?.idempotency_key, "browser-create-key");
    assert.deepEqual(lastCreateBody?.input_snapshot_refs, []);
    assert.equal(lastCreateBody?.parameters?.stages?.["quant.risk"]?.symbol, "600519.SH", "六位代码须补交易所后缀");
    assert.equal(lastCreateBody?.parameters?.stages?.["quant.sma20"]?.symbol, "600519.SH");
    assert.deepEqual(lastCreateBody?.parameters?.stages?.["quant.strategy.evaluate"], {
      strategy_ref: "strategy_test",
      strategy_version: 2
    }, "Run must pin the selected immutable strategy version");
    assert.deepEqual(lastCreateBody?.parameters?.stages?.["quant.factor"]?.factor_codes, [],
      "browser leaves factor selection to the Server using the pinned strategy version");

    // 结果区明确非完整报告，四类结果卡，risk 无 payload。
    const note = await page.locator("#task-result-note").textContent();
    assert.match(note, /非完整研究报告/);
    const cards = await page.locator(".analysis-result-card-heading strong").allTextContents();
    assert.deepEqual(cards, ["指标结果", "因子结果", "趋势结果", "风险结果"]);
    const riskText = await page.locator(".analysis-result-card").last().textContent();
    assert.match(riskText, /仅状态/);
    assert.doesNotMatch(riskText, /indicator_code|factor_code/, "risk 卡不得渲染 payload");

    // Stage 聚合投影为四个基础 Stage 加一个可选策略 Stage，含 degraded 警示。
    assert.equal(await page.locator("#task-events .run-flow-node").count(), 5);
    assert.equal(await page.locator("#task-events .event-row-degraded").count(), 1);

    assert.deepEqual(pageErrors, [], "页面不应有未捕获异常: " + pageErrors.join(" | "));
    await page.screenshot({ path: path.join(screenshotDir, viewport.width + "x" + viewport.height + "-researchflow-create.png"), fullPage: false, animations: "disabled" });
    console.log("PASS Researchflow create flow at " + viewport.width + "px");

    // 横截面因子研究浏览器验收：单日与多日期分别创建 Run，并读取授权结果。
    await page.locator('.nav-link[data-view="quant"]').click();
    await page.locator("#quant-view").waitFor({ state: "visible" });
    await page.locator("#quant-tab-factor").click();
    await page.waitForFunction(() => {
      const button = document.querySelector("#quant-factor-submit");
      return button && !button.disabled;
    }, null, { timeout: 10000 });
    await page.waitForFunction(() =>
      document.querySelector("#quant-factor-decision-date")?.value === "2026-11-27" &&
      document.querySelector("#quant-factor-history-start-date")?.value === "2026-08-29",
      null, { timeout: 10000 }
    );
    await page.locator("#quant-factor-symbols").fill("600519.SH\n000001.SZ");
    await page.locator("#quant-factor-history-start-date").fill("2026-09-01");
    await page.locator("#quant-factor-decision-date").fill("2026-10-30");
    await page.locator("#quant-factor-submit").click();
    await page.waitForFunction(() =>
      (document.querySelector("#quant-factor-result-summary")?.children.length || 0) >= 7,
      null, { timeout: 15000 }
    ).catch(async (error) => {
      const debug = await page.evaluate(() => ({
        capability: document.querySelector("#quant-factor-capability")?.textContent || "",
        buttonDisabled: document.querySelector("#quant-factor-submit")?.disabled,
        feedback: document.querySelector("#quant-factor-feedback")?.textContent || "",
        runMeta: document.querySelector("#quant-factor-run-meta")?.textContent || "",
        summary: document.querySelector("#quant-factor-result-summary")?.textContent || "",
        tables: document.querySelector("#quant-factor-result-tables")?.textContent || "",
        pageHash: window.location.hash
      }));
      throw new Error(error.message + " factorDebug=" + JSON.stringify({
        debug, factorCreateRequests, factorRunPolls, factorResultReads, factorCreateBodies, pageErrors
      }));
    });
    assert.equal(factorCreateRequests, 1, "单日因子研究必须创建一个独立 Run");
    assert.equal(factorResultReads, 1, "单日因子研究终态后必须读取授权结果");
    assert.equal(factorCsrfHeaderSeen, true, "因子研究创建必须携带 Owner Session CSRF Token");
    assert.equal(factorCreateBodies[0]?.template_ref, "quant.factor.research");
    assert.deepEqual(factorCreateBodies[0]?.input_snapshot_refs, []);
    assert.deepEqual(factorCreateBodies[0]?.parameters?.snapshot_request?.universe?.symbols, ["000001.SZ", "600519.SH"]);
    assert.equal(factorCreateBodies[0]?.parameters?.snapshot_request?.decision_as_of, "2026-10-30T07:00:00Z");
    assert.match(await page.locator("#quant-factor-result-tables").textContent(), /分层收益/);
    assert.match(await page.locator("#quant-factor-result-summary").textContent(), /Rank IC/);

    await page.locator("#quant-factor-mode").selectOption("series");
    await page.locator("#quant-factor-decision-dates").fill("2026-10-29\n2026-10-30");
    await page.locator("#quant-factor-submit").click();
    await page.waitForFunction(() =>
      (document.querySelector("#quant-factor-result-summary")?.children.length || 0) >= 9,
      null, { timeout: 15000 }
    );
    assert.equal(factorCreateRequests, 2, "多日期因子研究必须创建第二个独立 Run");
    assert.equal(factorResultReads, 2, "多日期因子研究终态后必须读取授权结果");
    assert.equal(factorRunPolls, 2, "两种研究方式都必须轮询各自的 Run");
    assert.equal(factorCreateBodies[1]?.template_ref, "quant.factor.research.series");
    assert.deepEqual(
      factorCreateBodies[1]?.parameters?.snapshot_batch_request?.requests?.map(item => item.decision_date),
      ["2026-10-29", "2026-10-30"]
    );
    assert.match(await page.locator("#quant-factor-result-tables").textContent(), /逐日 IC 与分层收益/);
    assert.match(await page.locator("#quant-factor-result-summary").textContent(), /平均 Rank IC/);
    assert.deepEqual(pageErrors, [], "因子研究页面不应有未捕获异常: " + pageErrors.join(" | "));
    console.log("PASS cross-sectional factor research browser flow at " + viewport.width + "px");

    // 新浏览器上下文没有旧 localStorage；登录后仍应从服务端恢复同一条 Run 历史。
    const secondContext = await browser.newContext({ viewport, reducedMotion: "reduce" });
    await secondContext.addInitScript(() => {
      localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({
        marketBase: "/", analysisBase: "/", apiKey: ""
      }));
    });
    const secondPage = await secondContext.newPage();
    const secondPageErrors = [];
    secondPage.on("pageerror", (error) => secondPageErrors.push(error.message));
    await secondPage.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      const pathname = url.pathname;
      const method = route.request().method();
      const json = (status, body) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
      if (pathname === "/api/v1/owner/setup") return json(200, { mode: "login" });
      if (pathname === "/api/v1/owner/session" && method === "GET") return json(200, { authenticated: true, expires_at: "2026-11-28T12:00:00Z" });
      if (pathname === "/api/v1/owner/session/csrf" && method === "POST") return json(200, { authenticated: true, csrf_token: "browser-create-csrf" });
      if (pathname === "/api/v1/researchflow/runs" && method === "GET") {
        return json(200, {
          schema_version: "1.0.0",
          items: [{
            run_ref: "run-created-1", status: "succeeded",
            template_ref: "quant.research", template_version: "1.4.1",
            system_as_of: "2026-11-28T02:00:00Z", created_at: "2026-11-28T02:00:00Z",
            started_at: "2026-11-28T02:00:01Z", finished_at: "2026-11-28T02:01:00Z",
            result_available: true, termination_reason: null
          }],
          next_cursor: null
        });
      }
      if (pathname.startsWith("/api/")) return json(503, { error: "cross-browser history fixture: endpoint not included" });
      return route.continue();
    });
    await secondPage.goto(baseUrl, { waitUntil: "load", timeout: 30000 });
    await secondPage.waitForFunction(() => document.querySelector("#owner-session-status-pill")?.dataset.sessionMode === "logged_in" && document.querySelector("#owner-login-gate")?.hidden === true);
    await secondPage.locator('.nav-link[data-view="research"]').click();
    await secondPage.locator('[data-subview-tabs="research"] [data-subview="run"]').click();
    await secondPage.locator("#tasks-view").waitFor({ state: "visible" });
    await secondPage.locator('[data-open-run-ref="run-created-1"]').waitFor({ state: "visible" });
    assert.equal(await secondPage.evaluate(() => localStorage.getItem("stock-provider-webui.recent-runs.v1")), null,
      "新浏览器没有本地历史副本");
    assert.deepEqual(secondPageErrors, [], "新浏览器恢复服务端历史不应产生未捕获异常");
    await secondContext.close();
    await context.close();
  }
} finally {
  if (browser) await browser.close();
  await new Promise((resolve) => server.close(resolve));
}
