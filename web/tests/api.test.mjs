import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  analysisHealth,
  analysisLiveness,
  changeOwnerPassword,
  createAnonymousOwnerSession,
  setOwnerPasswordLogin,
  clearOwnerSessionMemory,
  cancelResearchflowRun,
  createResearchflowRun,
  createQuantResearchRun,
  getQuantStrategies,
  createQuantStrategy,
  appendQuantStrategyVersion,
  getQuantResearchRunView,
  getQuantResearchResultsView,
  getQuantResearchStrategyEvaluationView,
  getOwnerSession,
  loginOwnerSession,
  logoutOwnerSession,
  restoreOwnerSession,
  rotateOwnerSession,
  getResearchflowRun,
  listResearchflowRuns,
  getResearchflowRunResults,
  getRuntimeConfig,
  probeLLMGateway,
  getResearchflowTemplates,
  getDailyBars,
  getChipDistribution,
  getCapitalFlow,
  getIndexCatalog,
  getIndexConstituents,
  getIndexDailyBars,
  getMarketSession,
  getStockPriceLimitRule,
  getStockTradingStatus,
  getTradingCalendar,
  getDataSources,
  getDataSourceDiagnostics,
  getDataSourceProbeHistory,
  runDataSourceProbe,
  getMarketQuotes,
  getMarketStocks,
  getMarketBundle,
  getMarketValuations,
  getStockProfile,
  getStockBoards,
  getStockFundamentals,
  getStockAnnouncements,
  getMarketSectors,
  getMarketCapitalFlow,
  getQuote,
  searchStocks
} from "../src/api.js";
import { QUANT_RESEARCH_TEMPLATE } from "../src/researchflow-flow.js";

function jsonResponse(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers }
  });
}

test("WebUI API 客户端不再暴露旧 Analysis 请求入口", async () => {
  const source = await readFile(new URL("../src/api.js", import.meta.url), "utf8");
  for (const name of ["createAnalysisTask", "getAnalysisRun", "getAnalysisTask", "getAnalysisTaskEvents"]) {
    assert.doesNotMatch(source, new RegExp("export function " + name + "\\("), "旧 Analysis helper 必须删除：" + name);
  }
  assert.doesNotMatch(source, /\/api\/v1\/analysis\//, "WebUI API 客户端不得再构造旧 Analysis 请求路径");
});


test("routes all Data and analysis calls through the single Root Server path", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({ status: "ok", sources: [] });
  };
  try {
    const legacySettings = { marketBase: "/market-api", analysisBase: "/analysis-api", apiKey: "legacy-secret" };
    await getDataSources(legacySettings);
    await analysisHealth(legacySettings);
    assert.deepEqual(requests.map(request => request.url), ["/api/v1/data-sources", "/api/readyz"]);
    assert.ok(requests.every(request => request.headers["X-API-Key"] === undefined));
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("reads Data and Researchflow APIs through the same Root Server without client API keys", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({ run: { run_ref: "run-1" }, stages: [] });
  };
  try {
    const settings = { marketBase: "/", analysisBase: "/" };
    await getQuote(settings, "600519.SH");
    await getResearchflowRun(settings, "run-1");

    assert.equal(requests[0].url, "/api/v1/quotes/600519.SH");
    assert.equal(requests[0].headers["X-API-Key"], undefined);
    assert.equal(requests[1].url, "/api/v1/researchflow/runs/run-1");
    assert.equal(Object.hasOwn(requests[0].headers, "X-API-Key"), false);
    assert.equal(Object.hasOwn(requests[1].headers, "X-API-Key"), false);
    assert.equal(Object.hasOwn(requests[0].headers, "Authorization"), false,
      "Data reads must not carry the Owner Bearer credential");
    assert.equal(Object.hasOwn(requests[1].headers, "Authorization"), false,
      "Researchflow reads must not carry the Owner Bearer credential");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("读取策略评估 Stage Output 使用 Owner Session Run 路径", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({
      schema_version: "1.1.0", run_ref: "run-1",
      stage_code: "quant.strategy.evaluate", output_type: "quant.strategy_evaluation",
      output_schema_version: "2.0.0",
      payload: {
        schema_version: "2.0.0", run_ref: "run-1", strategy_ref: "strategy_demo", strategy_version: 1,
        security_id: "600519.SH", trade_date: "2026-11-27",
        system_as_of: "2026-11-27T15:00:00Z",
        status: "matched",
        rule_results: [{ rule_id: "rule-1", status: "matched", actual: "0.05" }]
      }
    });
  };
  try {
    const result = await getQuantResearchStrategyEvaluationView({ analysisBase: "/" }, "run-1");
    assert.equal(result.runRef, "run-1");
    assert.equal(requests[0].url, "/api/v1/researchflow/runs/run-1/stages/quant.strategy.evaluate/output");
    assert.equal(Object.hasOwn(requests[0].headers, "Authorization"), false);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("按 Owner Session 分页读取服务端 Researchflow Run 历史", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({ schema_version: "1.0.0", items: [], next_cursor: "next-page" });
  };
  try {
    const response = await listResearchflowRuns({ analysisBase: "/" }, { limit: 20, cursor: "cursor value" });
    assert.equal(response.next_cursor, "next-page");
    assert.equal(requests[0].url, "/api/v1/researchflow/runs?limit=20&cursor=cursor+value");
    assert.equal(requests[0].headers["X-API-Key"], undefined);
    assert.equal(requests[0].headers.Authorization, undefined);
    await assert.rejects(listResearchflowRuns({ analysisBase: "/" }, { limit: 0 }), /1 到 50/);
    await assert.rejects(listResearchflowRuns({ analysisBase: "/" }, { cursor: " " }), /游标无效/);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("preserves structured server error code, HTTP status and request ID", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({
    error: { code: "run_not_finished", message: "run result is not ready" }
  }, 409, { "X-Request-ID": "req-webui-123" });
  try {
    await assert.rejects(
      getResearchflowRun({ analysisBase: "/" }, "run-pending"),
      (error) => {
        assert.equal(error.message, "run result is not ready");
        assert.equal(error.status, 409);
        assert.equal(error.code, "run_not_finished");
        assert.equal(error.requestId, "req-webui-123");
        return true;
      }
    );
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("uses the Root Server health, provider and daily-bars routes without a browser API key", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({ status: "ok", items: [] });
  };
  try {
    const settings = {
      marketBase: "/",
      analysisBase: "/"
    };
    await analysisLiveness(settings);
    await analysisHealth(settings);
    await getDataSources(settings);
    await getDailyBars(settings, "600519.SH", { limit: 120, adjustment: "forward_adjusted" });

    assert.equal(requests[0].url, "/healthz");
    assert.equal(requests[1].url, "/api/readyz");
    assert.equal(requests[2].url, "/api/v1/data-sources");
    assert.equal(requests[3].url, "/api/v1/bars/600519.SH/daily?limit=120&adjustment=forward_adjusted");
    assert.equal(Object.hasOwn(requests[0].headers, "X-API-Key"), false);
    assert.equal(Object.hasOwn(requests[1].headers, "X-API-Key"), false);
    assert.equal(requests[2].headers["X-API-Key"], undefined);
    assert.equal(requests[3].headers["X-API-Key"], undefined);

    await getDailyBars(settings, "600519.SH", {
      limit: 60, adjustment: "none", start: "2026-10-01", end: "2026-10-23"
    });
    assert.equal(
      requests[4].url,
      "/api/v1/bars/600519.SH/daily?limit=60&adjustment=none&start=2026-10-01&end=2026-10-23"
    );
    assert.equal(requests[4].headers["X-API-Key"], undefined);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("preserves bounded diagnostics for non-JSON reverse-proxy errors", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response("upstream unavailable ".repeat(50), {
    status: 502,
    statusText: "Bad Gateway",
    headers: { "Content-Type": "text/plain", "X-Request-ID": "req-proxy-502" }
  });
  try {
    await assert.rejects(
      getQuote({ marketBase: "/" }, "600519.SH"),
      (error) => {
        assert.equal(error.status, 502);
        assert.equal(error.code, "http_error");
        assert.equal(error.requestId, "req-proxy-502");
        assert.ok(error.message.length <= 500, "proxy response text should be bounded");
        assert.match(error.message, /upstream unavailable/);
        return true;
      }
    );
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("bounds oversized JSON error messages and keeps plain JSON string diagnostics", async () => {
  const originalFetch = globalThis.fetch;
  const cases = [
    { body: { error: { code: "upstream_error", message: "x".repeat(800) } }, expectedLength: 500 },
    { body: "upstream says unavailable", expectedMessage: "upstream says unavailable" }
  ];
  try {
    for (const item of cases) {
      globalThis.fetch = async () => new Response(JSON.stringify(item.body), {
        status: 502,
        statusText: "Bad Gateway",
        headers: { "Content-Type": "application/json" }
      });
      await assert.rejects(
        getResearchflowRun({ analysisBase: "/" }, "run-error"),
        (error) => {
          assert.equal(error.status, 502);
          if (item.expectedLength) assert.equal(error.message.length, item.expectedLength);
          if (item.expectedMessage) assert.equal(error.message, item.expectedMessage);
          return true;
        }
      );
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("prefers request IDs from the structured error envelope when both forms exist", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({
    error: {
      code: "task_not_found",
      message: "task does not exist",
      request_id: "req-from-body"
    }
  }, 404, { "X-Request-ID": "req-from-header" });
  try {
    await assert.rejects(
      getResearchflowRun({ analysisBase: "/" }, "missing-run"),
      (error) => {
        assert.equal(error.status, 404);
        assert.equal(error.code, "task_not_found");
        assert.equal(error.requestId, "req-from-body");
        return true;
      }
    );
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("reads existing chip-distribution and capital-flow endpoints with the market API key", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    if (String(url).includes("chip-distribution")) {
      return jsonResponse({ symbol: "600519.SH", average_cost: 1234.5, profit_ratio: 0.62, source: "fixture", quality_status: "degraded" });
    }
    return jsonResponse({ symbol: "600519.SH", main_net_inflow_yuan: 1500000, inflow_5d_yuan: null, observations: 1, source: "fixture", quality_status: "valid" });
  };
  try {
    const settings = { marketBase: "/" };
    const [chip, flow] = await Promise.all([
      getChipDistribution(settings, "600519.SH"),
      getCapitalFlow(settings, "600519.SH")
    ]);
    assert.equal(chip.average_cost, 1234.5);
    assert.equal(flow.main_net_inflow_yuan, 1500000);
    assert.deepEqual(requests.map((item) => item.url).sort(), [
      "/api/v1/stocks/600519.SH/capital-flow",
      "/api/v1/stocks/600519.SH/chip-distribution"
    ]);
    assert.ok(requests.every((item) => item.headers["X-API-Key"] === undefined));
    assert.ok(requests.every((item) => item.credentials === "same-origin"));
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("searches stocks by Chinese name through the authenticated market API and forwards cancellation", async () => {
  const originalFetch = globalThis.fetch;
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url: String(url), ...init };
    return jsonResponse({
      query: "贵州茅台",
      total: 1,
      items: [{ symbol: "600519.SH", code: "600519", name: "贵州茅台", exchange: "SH" }]
    });
  };
  const controller = new AbortController();
  try {
    const result = await searchStocks(
      { marketBase: "/" },
      " 贵州茅台 ",
      { limit: 10, signal: controller.signal, timeoutMs: 0 }
    );
    assert.equal(request.url, "/api/v1/stocks/search?q=%E8%B4%B5%E5%B7%9E%E8%8C%85%E5%8F%B0&limit=10");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.signal, controller.signal);
    assert.equal(result.items[0].symbol, "600519.SH");
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("preserves the full 401/403/404/503 HTTP error matrix without converting failures to data", async () => {
  const originalFetch = globalThis.fetch;
  const cases = [
    { status: 401, code: "auth_required", message: "credentials required" },
    { status: 403, code: "access_denied", message: "permission denied" },
    { status: 404, code: "quote_not_found", message: "quote does not exist" },
    { status: 503, code: "provider_unavailable", message: "upstream provider unavailable" }
  ];
  try {
    for (const item of cases) {
      globalThis.fetch = async () => jsonResponse({
        error: { code: item.code, message: item.message, request_id: "req-" + item.status }
      }, item.status);

      await assert.rejects(
        getQuote({ marketBase: "/" }, "600519.SH"),
        (error) => {
          assert.equal(error.status, item.status);
          assert.equal(error.code, item.code);
          assert.equal(error.message, item.message);
          assert.equal(error.requestId, "req-" + item.status);
          return true;
        },
        "HTTP " + item.status + " must reject rather than return an empty/success payload"
      );
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("propagates ordinary fetch network failures so the UI can classify them for retry", async () => {
  const originalFetch = globalThis.fetch;
  const failure = new TypeError("Failed to fetch");
  globalThis.fetch = async () => { throw failure; };
  try {
    await assert.rejects(
      getQuote({ marketBase: "/" }, "600519.SH"),
      (error) => error === failure
    );
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("newly integrated market endpoints encode symbols, preserve explicit source and date filters", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({ quality_status: "valid", items: [] });
  };
  try {
    const settings = { marketBase: "/" };
    await getMarketSession(settings);
    await getIndexCatalog(settings, { tag: "industry" });
    await getIndexConstituents(settings, "IDX/000300", { source: "tushare", asOf: "2026-10-28" });
    await getIndexDailyBars(settings, "IDX/000300", { source: "hithink", start: "2026-10-01", end: "2026-10-28" });
    await getStockPriceLimitRule(settings, "600519.SH", "2026-10-28");
    await getStockTradingStatus(settings, "600519.SH", "2026-10-28", { asOf: "2026-10-29T09:00:00+08:00" });

    assert.equal(requests[0].url, "/api/v1/market/session");
    assert.equal(requests[1].url, "/api/v1/market/index-catalog?tag=industry");
    assert.equal(requests[2].url, "/api/v1/market/indices/IDX%2F000300/constituents?source=tushare&as_of=2026-10-28");
    assert.equal(requests[3].url, "/api/v1/market/indices/IDX%2F000300/daily?start=2026-10-01&end=2026-10-28&source=hithink");
    assert.equal(requests[4].url, "/api/v1/stocks/600519.SH/price-limit-rule?date=2026-10-28");
    assert.equal(requests[5].url, "/api/v1/stocks/600519.SH/trading-status?date=2026-10-28&as_of=2026-10-29T09%3A00%3A00%2B08%3A00");
    assert.ok(requests.every(request => request.headers["X-API-Key"] === undefined));
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("validates trading calendar dates and range before issuing requests", async () => {
  const originalFetch = globalThis.fetch;
  let count = 0;
  globalThis.fetch = async () => { count += 1; return jsonResponse({ items: [] }); };
  try {
    const settings = { marketBase: "/" };
    await assert.rejects(getTradingCalendar(settings, { start: "2026-02-30", end: "2026-10-01" }), /有效的开始和结束日期/);
    await assert.rejects(getTradingCalendar(settings, { start: "2026-10-02", end: "2026-10-01" }), /开始日期不能晚于结束日期/);
    await getTradingCalendar(settings, { start: "2026-10-01", end: "2026-10-29" });
    assert.equal(count, 1);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("rejects malformed or reversed dates before issuing market requests", async () => {
  const originalFetch = globalThis.fetch;
  let count = 0;
  globalThis.fetch = async () => { count += 1; return jsonResponse({}); };
  try {
    const settings = { marketBase: "/" };
    await assert.rejects(getIndexDailyBars(settings, "000300.SH", { start: "2026-02-30", end: "2026-10-01" }), /有效的开始和结束日期/);
    await assert.rejects(getIndexDailyBars(settings, "000300.SH", { start: "2026-10-02", end: "2026-10-01" }), /开始日期不能晚于结束日期/);
    await assert.rejects(getStockPriceLimitRule(settings, "600519.SH", "2026-1-01"), /有效的交易日期/);
    assert.equal(count, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("reads provider runtime diagnostics with the market API key and caller signal", async () => {
  const originalFetch = globalThis.fetch;
  const controller = new AbortController();
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url: String(url), ...init };
    return jsonResponse({
      items: [{
        provider: "eastmoney",
        capabilities: [{
          capability: "quote",
          status: "not_observed",
          consecutive_failures: 0,
          total_success: 0,
          total_failure: 0,
          last_success_at: null,
          last_failure_at: null,
          open_until: null
        }]
      }],
      scope: ["quote", "daily_bars"],
      observed_from: "in_process_circuit_breaker"
    });
  };
  try {
    const result = await getDataSourceDiagnostics({ marketBase: "/" }, controller.signal);
    assert.equal(result.observed_from, "in_process_circuit_breaker");
    assert.equal(request.url, "/api/v1/data-sources/diagnostics");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.signal, controller.signal);
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("requests the explicit watchlist symbols through the bounded batch-quote endpoint", async () => {
  const originalFetch = globalThis.fetch;
  const controller = new AbortController();
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url: String(url), ...init };
    return jsonResponse({
      items: [{ symbol: "600519.SH", quote: { current_price: 1500 }, quality_status: "valid" }],
      total: 1,
      succeeded: 1,
      failed: 0,
      fetched_at: "2026-10-30T07:00:00Z",
      quality_status: "valid"
    });
  };
  try {
    const result = await getMarketQuotes({
      marketBase: "/"
    }, ["600519.SH"], controller.signal, { timeoutMs: 0 });
    assert.equal(result.succeeded, 1);
    assert.equal(request.url, "/api/v1/market/quotes?symbols=600519.SH");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.signal, controller.signal);
    await assert.rejects(getMarketQuotes({ marketBase: "/" }, ["600519.SH", "600519.SH"]), /不允许重复/);
    await assert.rejects(getMarketQuotes({ marketBase: "/" }, Array.from({ length: 51 }, (_, index) => String(600000 + index))), /1–50/);
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("queries market-wide capital-flow history with validated date range and authenticated cancellation", async () => {
  const originalFetch = globalThis.fetch;
  const controller = new AbortController();
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url: String(url), ...init };
    return jsonResponse({
      start_date: "2026-10-01", end_date: "2026-10-30", total: 1,
      items: [{ trade_date: "2026-10-30", net_amount_cny: 1500000000, net_amount_rate_percent: 0.35 }],
      source: "tushare", source_version: "moneyflow_mkt_dc", fetched_at: "2026-10-30T08:00:00Z",
      quality_status: "degraded", quality_reasons: ["源端时间精度不足"]
    });
  };
  try {
    const result = await getMarketCapitalFlow({ marketBase: "/" },
      { start: "2026-10-01", end: "2026-10-30", signal: controller.signal });
    assert.equal(result.items[0].net_amount_cny, 1500000000);
    assert.equal(request.url, "/api/v1/market/capital-flow?start=2026-10-01&end=2026-10-30");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.signal, controller.signal);
    await assert.rejects(getMarketCapitalFlow({}, { start: "2026-02-30", end: "2026-10-30" }), /有效的开始和结束日期/);
    await assert.rejects(getMarketCapitalFlow({}, { start: "2026-10-02", end: "2026-10-01" }), /不能晚于/);
    await assert.rejects(getMarketCapitalFlow({}, { start: "2020-01-01", end: "2026-10-30" }), /不能超过 2000/);
    const endTime = Date.parse("2026-10-30T00:00:00Z");
    const startFor2000Days = new Date(endTime - 1999 * 86400000).toISOString().slice(0, 10);
    const startFor2001Days = new Date(endTime - 2000 * 86400000).toISOString().slice(0, 10);
    await getMarketCapitalFlow({ marketBase: "/" }, { start: startFor2000Days, end: "2026-10-30" });
    await assert.rejects(getMarketCapitalFlow({}, { start: startFor2001Days, end: "2026-10-30" }), /不能超过 2000/);
  } finally { globalThis.fetch = originalFetch; }
});


test("runs validated Provider probes with the Owner Session CSRF token", async () => {
  const originalFetch = globalThis.fetch;
  let request;
  globalThis.fetch = async (url, init) => {
    if (String(url).endsWith("/api/v1/owner/session") && init.method === "POST") {
      return jsonResponse({ csrf_token: "probe-csrf-token", authenticated: true });
    }
    request = { url: String(url), ...init };
    return jsonResponse({ run_id: "probe-1", status: "degraded", items: [] });
  };
  try {
    const settings = { marketBase: "/" };
    await loginOwnerSession(settings, "test-password");
    const controller = new AbortController();
    const result = await runDataSourceProbe(settings, {
      scope: "core",
      timeoutSeconds: 8,
      checks: ["connectivity", "contract", "quality", "freshness", "cross_provider", "storage"],
      markets: ["SH_MAIN"],
      symbols: ["600519.sh"],
      capabilities: ["quote", "daily_bars"]
    }, controller.signal);
    assert.equal(result.run_id, "probe-1");
    assert.equal(request.url, "/api/v1/data-sources/probe");
    assert.equal(request.method, "POST");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.headers["X-CSRF-Token"], "probe-csrf-token");
    assert.equal(request.signal, controller.signal);
    assert.deepEqual(JSON.parse(request.body), {
      scope: "core", timeout_seconds: 8,
      checks: ["connectivity", "contract", "quality", "freshness", "cross_provider", "storage"],
      markets: ["SH_MAIN"], symbols: ["600519.SH"], capabilities: ["quote", "daily_bars"]
    });
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("validates Provider probe dimensions, scope, timeout, capabilities, market and symbol before network access", async () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => { calls += 1; return jsonResponse({}); };
  try {
    const settings = { marketBase: "/" };
    const invalid = [
      { scope: "unknown" }, { timeoutSeconds: 0 }, { timeoutSeconds: 31 },
      { checks: ["quality", "quality"] }, { checks: ["made_up"] },
      { capabilities: [] }, { capabilities: ["made_up"] },
      { markets: ["SH_MAIN", "SZ_MAIN"] }, { markets: ["HK"] },
      { symbols: ["600519"] }, { symbols: ["600519.SH", "000001.SZ"] }
    ];
    for (const options of invalid) {
      await assert.rejects(runDataSourceProbe(settings, options));
    }
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("reads bounded persisted Provider probe history through the Root Server", async () => {
  const originalFetch = globalThis.fetch;
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url: String(url), ...init };
    return jsonResponse({ total: 1, items: [{ run_id: "probe-history-1" }] });
  };
  try {
    const controller = new AbortController();
    const result = await getDataSourceProbeHistory(
      { marketBase: "/" },
      { limit: 20, signal: controller.signal }
    );
    assert.equal(result.items[0].run_id, "probe-history-1");
    assert.equal(request.url, "/api/v1/data-sources/probe/history?limit=20");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.signal, controller.signal);
    await assert.rejects(getDataSourceProbeHistory({ marketBase: "/" }, { limit: 0 }));
    await assert.rejects(getDataSourceProbeHistory({ marketBase: "/" }, { limit: 101 }));
  } finally {
    globalThis.fetch = originalFetch;
  }
});



test("板块排行请求透传排序维度、方向与行业/概念类别", async () => {
  const originalFetch = globalThis.fetch;
  let request;
  globalThis.fetch = async (url, init) => {
    request = { url: String(url), ...init };
    return jsonResponse({ category: "industry", direction: "down", sort_by: "change_5d", items: [] });
  };
  try {
    const result = await getMarketSectors(
      { marketBase: "/" },
      { type: "concept", limit: 20, direction: "down", sortBy: "change_5d" }
    );
    assert.equal(result.sort_by, "change_5d");
    assert.equal(request.url, "/api/v1/market/sectors?type=concept&limit=20&direction=down&sort_by=change_5d");
    assert.equal(request.headers["X-API-Key"], undefined);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("sets bounded timeouts for full-market pages and watchlist batch quotes", async () => {
  const originalFetch = globalThis.fetch;
  const signals = [];
  globalThis.fetch = async (_url, init) => new Promise((_resolve, reject) => {
    signals.push(init.signal);
    init.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
  });
  const assertTimeout = (error) => {
    assert.equal(error.code, "request_timeout");
    assert.equal(error.timeout, true);
    assert.match(error.message, /请求超过/);
    return true;
  };
  try {
    await assert.rejects(
      getMarketStocks({ marketBase: "/" }, { page: 2, pageSize: 50, timeoutMs: 5 }),
      assertTimeout
    );
    await assert.rejects(
      getMarketQuotes({ marketBase: "/" }, ["600519.SH"], undefined, { timeoutMs: 5 }),
      assertTimeout
    );
    assert.equal(signals.length, 2);
    assert.ok(signals.every((signal) => signal.aborted), "timed-out market fetches must abort their underlying requests");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("sets timeouts for single-stock bundle, legacy quote, daily bars and stock search requests", async () => {
  const originalFetch = globalThis.fetch;
  const signals = [];
  globalThis.fetch = async (_url, init) => new Promise((_resolve, reject) => {
    signals.push(init.signal);
    init.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
  });
  const assertTimeout = (error) => {
    assert.equal(error.code, "request_timeout");
    assert.equal(error.timeout, true);
    assert.match(error.message, /请求超过/);
    return true;
  };
  const settings = { marketBase: "/" };
  try {
    await assert.rejects(getMarketBundle(settings, "600519.SH", { timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getQuote(settings, "600519.SH", undefined, { timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getDailyBars(settings, "600519.SH", { limit: 120, timeoutMs: 5 }), assertTimeout);
    await assert.rejects(searchStocks(settings, "贵州茅台", { timeoutMs: 5 }), assertTimeout);
    assert.equal(signals.length, 4);
    assert.ok(signals.every((signal) => signal.aborted), "timed-out requests must abort their underlying fetches");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("sets timeouts for all individual stock research data endpoints", async () => {
  const originalFetch = globalThis.fetch;
  const signals = [];
  globalThis.fetch = async (_url, init) => new Promise((_resolve, reject) => {
    signals.push(init.signal);
    init.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
  });
  const assertTimeout = (error) => {
    assert.equal(error.code, "request_timeout");
    assert.equal(error.timeout, true);
    return true;
  };
  const settings = { marketBase: "/" };
  try {
    await assert.rejects(getMarketValuations(settings, ["600519.SH"], undefined, { timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getStockProfile(settings, "600519.SH", undefined, { timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getStockBoards(settings, "600519.SH", undefined, { timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getStockFundamentals(settings, "600519.SH", { year: 2025, quarter: 3, timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getStockAnnouncements(settings, "600519.SH", { page: 1, pageSize: 20, timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getChipDistribution(settings, "600519.SH", undefined, { timeoutMs: 5 }), assertTimeout);
    await assert.rejects(getCapitalFlow(settings, "600519.SH", undefined, { timeoutMs: 5 }), assertTimeout);
    assert.equal(signals.length, 7);
    assert.ok(signals.every((signal) => signal.aborted), "timed-out research fetches must abort their underlying requests");
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("Owner Session uses same-origin cookies and keeps CSRF only in runtime memory", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    if (String(url).endsWith("/api/v1/owner/session") && init.method === "POST") {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "login-csrf-token", expires_at: "2026-11-17T10:00:00Z" });
    }
    if (String(url).endsWith("/api/v1/owner/session") && init.method === "GET") {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, expires_at: "2026-11-17T10:00:00Z" });
    }
    if (String(url).endsWith("/api/v1/owner/session/csrf")) {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "restored-csrf-token" });
    }
    if (String(url).endsWith("/api/v1/owner/session/rotate")) {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "rotated-csrf-token", expires_at: "2026-11-17T10:00:00Z" });
    }
    return new Response(null, { status: 204 });
  };
  const settings = { analysisBase: "/" };
  try {
    await loginOwnerSession(settings, "管理员密码");
    assert.equal(requests[0].url, "/api/v1/owner/session");
    assert.equal(requests[0].method, "POST");
    assert.equal(requests[0].credentials, "same-origin");
    assert.equal(requests[0].headers["Content-Type"], "application/json");
    assert.equal(requests[0].headers["X-API-Key"], undefined);
    assert.equal(requests[0].headers.Authorization, undefined);
    assert.deepEqual(JSON.parse(requests[0].body), { password: "管理员密码" });

    clearOwnerSessionMemory();
    const restored = await restoreOwnerSession(settings);
    assert.equal(restored.csrf_token, "restored-csrf-token");
    assert.equal(requests[1].method, "GET");
    assert.equal(requests[2].method, "POST");
    assert.equal(requests[2].headers["X-CSRF-Token"], undefined);

    await rotateOwnerSession(settings);
    assert.equal(requests[3].headers["X-CSRF-Token"], "restored-csrf-token");
    await logoutOwnerSession(settings);
    assert.equal(requests[4].method, "DELETE");
    assert.equal(requests[4].headers["X-CSRF-Token"], "rotated-csrf-token");

    assert.ok(requests.every((request) => request.credentials === "same-origin"),
      "every Owner Session operation must rely on same-origin browser cookies");
    assert.ok(requests.every((request) =>
      request.headers["X-API-Key"] === undefined && request.headers.Authorization === undefined
    ), "Owner Session operations must never receive market API keys or Owner Bearer credentials");
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("Owner password login can switch to anonymous sessions and back with a new password", async () => {
  clearOwnerSessionMemory();
  const requests = [];
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (url, init = {}) => {
    const record = { url: String(url), method: init.method || "GET", headers: init.headers || {}, body: init.body ? JSON.parse(init.body) : null };
    requests.push(record);
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "login-csrf" });
    }
    if (record.url === "/api/v1/owner/password-login" && record.method === "PUT" && record.body.enabled === false) {
      return jsonResponse({ schema_version: "1.0.0", mode: "open" });
    }
    if (record.url === "/api/v1/owner/session/anonymous" && record.method === "POST") {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "anonymous-csrf" });
    }
    if (record.url === "/api/v1/owner/password-login" && record.method === "PUT" && record.body.enabled === true) {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "new-login-csrf" });
    }
    throw new Error("unexpected request " + record.url);
  };
  try {
    const settings = {};
    await loginOwnerSession(settings, "current-password");
    await setOwnerPasswordLogin(settings, false);
    assert.equal(requests[1].url, "/api/v1/owner/password-login");
    assert.equal(requests[1].headers["X-CSRF-Token"], "login-csrf");
    assert.deepEqual(requests[1].body, { enabled: false });
    await createAnonymousOwnerSession(settings);
    assert.equal(requests[2].url, "/api/v1/owner/session/anonymous");
    await setOwnerPasswordLogin(settings, true, "new-owner-password");
    assert.equal(requests[3].headers["X-CSRF-Token"], "anonymous-csrf");
    assert.deepEqual(requests[3].body, { enabled: true, new_password: "new-owner-password" });
    await assert.rejects(setOwnerPasswordLogin(settings, true, "short"), /至少需要 8 个字符/);
  } finally {
    globalThis.fetch = originalFetch;
    clearOwnerSessionMemory();
  }
});

test("Owner password change validates UTF-8 byte limits and clears runtime CSRF state", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    if (init.method === "POST") {
      return jsonResponse({ schema_version: "1.0.0", authenticated: true, csrf_token: "password-change-csrf" });
    }
    return new Response(null, { status: 204 });
  };
  const settings = { analysisBase: "/" };
  try {
    await loginOwnerSession(settings, "current-password");
    await assert.rejects(changeOwnerPassword(settings, "x".repeat(1025), "new-password"), /1–1024 字节/);
    await assert.rejects(changeOwnerPassword(settings, "current-password", "新".repeat(342)), /1–1024 字节/);
    assert.equal(requests.length, 1, "invalid password lengths must not issue HTTP requests");

    await changeOwnerPassword(settings, "current-password", "new-password");
    assert.equal(requests[1].method, "PUT");
    assert.equal(requests[1].url, "/api/v1/owner/password");
    assert.equal(requests[1].credentials, "same-origin");
    assert.equal(requests[1].headers["X-CSRF-Token"], "password-change-csrf");
    assert.equal(requests[1].headers["X-API-Key"], undefined);
    assert.equal(requests[1].headers.Authorization, undefined);
    assert.deepEqual(JSON.parse(requests[1].body), {
      current_password: "current-password", new_password: "new-password"
    });
    await assert.rejects(logoutOwnerSession(settings), /没有可用的 CSRF Token/);
    assert.equal(requests.length, 2, "password change must clear the in-memory CSRF token");
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});


test("wrong current password does not discard a still-valid Owner CSRF token", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    if (init.method === "POST") return jsonResponse({ csrf_token: "valid-session-csrf" });
    if (init.method === "PUT") {
      return jsonResponse({ error: { code: "server.current_password_rejected", message: "current password is invalid" } }, 401);
    }
    return new Response(null, { status: 204 });
  };
  const settings = { analysisBase: "/" };
  try {
    await loginOwnerSession(settings, "current-password");
    await assert.rejects(changeOwnerPassword(settings, "wrong-password", "new-password"), /current password is invalid/);
    await logoutOwnerSession(settings);
    assert.equal(requests[2].headers["X-CSRF-Token"], "valid-session-csrf",
      "a rejected current password must not clear the authenticated session's CSRF token");
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("creates Researchflow runs through Root Server with body idempotency and CSRF", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    requests.push(record);
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ csrf_token: "researchflow-csrf" });
    }
    return jsonResponse({ run: { run_ref: "run:researchflow:1" } }, 201);
  };
  try {
    const settings = { analysisBase: "/legacy", apiKey: "must-not-leak" };
    await loginOwnerSession(settings, "test-password");
    const command = {
      schema_version: "1.1.0",
      idempotency_key: "idem-1",
      template_ref: "quant.research",
      template_version: "3.0.0",
      input_snapshot_refs: [],
      parameters: {}
    };
    const controller = new AbortController();
    const result = await createResearchflowRun(settings, command, { signal: controller.signal });

    assert.equal(result.run.run_ref, "run:researchflow:1");
    const request = requests[1];
    assert.equal(request.url, "/api/v1/researchflow/runs");
    assert.equal(request.method, "POST");
    assert.equal(request.headers["Content-Type"], "application/json");
    assert.equal(request.headers["X-CSRF-Token"], "researchflow-csrf");
    assert.equal(request.headers["Idempotency-Key"], undefined,
      "Researchflow idempotency_key belongs in the CreateRun body, not a legacy header");
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.headers.Authorization, undefined);
    assert.equal(request.credentials, "same-origin");
    assert.notEqual(request.signal, controller.signal,
      "the create request composes its Run budget with caller cancellation");
    assert.equal(request.signal.aborted, false);
    assert.deepEqual(JSON.parse(request.body), command);
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("reads and cancels Researchflow runs with canonical run refs", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    requests.push(record);
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ csrf_token: "researchflow-csrf" });
    }
    return jsonResponse({ run: { run_ref: "run:researchflow:a/b" }, stages: [] });
  };
  try {
    const settings = {};
    await loginOwnerSession(settings, "test-password");
    const controller = new AbortController();
    await getResearchflowRun(settings, "run:researchflow:a/b", controller.signal);
    await cancelResearchflowRun(settings, "run:researchflow:a/b", controller.signal);

    const read = requests[1];
    assert.equal(read.url, "/api/v1/researchflow/runs/run%3Aresearchflow%3Aa%2Fb");
    assert.equal(read.method, "GET");
    assert.equal(read.body, undefined);
    assert.equal(read.headers["X-CSRF-Token"], undefined);
    assert.equal(read.headers["X-API-Key"], undefined);
    assert.equal(read.headers.Authorization, undefined);
    assert.equal(read.signal, controller.signal);

    const cancel = requests[2];
    assert.equal(cancel.url, "/api/v1/researchflow/runs/run%3Aresearchflow%3Aa%2Fb/cancel");
    assert.equal(cancel.method, "POST");
    assert.equal(cancel.body, undefined);
    assert.equal(cancel.headers["X-CSRF-Token"], "researchflow-csrf");
    assert.equal(cancel.headers["Content-Type"], undefined);
    assert.equal(cancel.headers["X-API-Key"], undefined);
    assert.equal(cancel.headers.Authorization, undefined);
    assert.equal(cancel.credentials, "same-origin");
    assert.equal(cancel.signal, controller.signal);
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("rejects invalid Researchflow helper inputs before any network request", async () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => {
    calls += 1;
    return jsonResponse({});
  };
  try {
    await assert.rejects(createResearchflowRun({}, null), /对象/);
    await assert.rejects(createResearchflowRun({}, []), /对象/);
    await assert.rejects(getResearchflowRun({}, "  run:1  "), /无效/);
    await assert.rejects(getResearchflowRun({}, "r".repeat(256)), /无效/);
    await assert.rejects(getResearchflowRunResults({}, "  run:1  "), /无效/);
    await assert.rejects(cancelResearchflowRun({}, ""), /无效/);
    assert.equal(calls, 0, "invalid helper inputs must fail before fetch");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("Researchflow mutating helpers require an in-memory CSRF token", async () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  globalThis.fetch = async () => {
    calls += 1;
    return jsonResponse({});
  };
  clearOwnerSessionMemory();
  try {
    await assert.rejects(createResearchflowRun({}, { schema_version: "1.1.0" }), /CSRF/);
    await assert.rejects(cancelResearchflowRun({}, "run:researchflow:1"), /CSRF/);
    assert.equal(calls, 0, "mutating helpers must fail before fetch without CSRF");
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("marks a timed-out Researchflow creation as an unknown outcome without retry", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  let createSignal;
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    requests.push(record);
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ csrf_token: "researchflow-csrf" });
    }
    createSignal = init.signal;
    return new Promise((_resolve, reject) => {
      init.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
    });
  };
  try {
    await loginOwnerSession({}, "test-password");
    const command = {
      schema_version: "1.1.0",
      idempotency_key: "idem-researchflow-timeout",
      template_ref: "quant.research",
      template_version: "3.0.0",
      input_snapshot_refs: [],
      parameters: {}
    };
    await assert.rejects(
      createResearchflowRun({}, command, { timeoutMs: 5 }),
      (error) => {
        assert.equal(error.code, "request_timeout");
        assert.equal(error.timeout, true);
        assert.equal(error.creationOutcomeUnknown, true,
          "an unknown submit result must not be presented as a safe failure");
        assert.match(error.message, /不要盲目重复提交/);
        return true;
      }
    );
    const createRequests = requests.filter((request) => request.url === "/api/v1/researchflow/runs");
    assert.equal(createRequests.length, 1, "Researchflow creation must not retry automatically");
    assert.equal(createSignal.aborted, true);
    assert.equal(JSON.parse(createRequests[0].body).idempotency_key, "idem-researchflow-timeout");
    assert.equal(createRequests[0].headers["Idempotency-Key"], undefined);
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("does not mark ordinary Researchflow creation failures as unknown", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    requests.push(record);
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ csrf_token: "researchflow-csrf" });
    }
    return jsonResponse({ error: { code: "run_conflict", message: "Run already exists" } }, 409);
  };
  try {
    await loginOwnerSession({}, "test-password");
    await assert.rejects(
      createResearchflowRun({}, { schema_version: "1.1.0", idempotency_key: "idem-1" }),
      (error) => {
        assert.equal(error.code, "run_conflict");
        assert.equal(error.status, 409);
        assert.equal(error.creationOutcomeUnknown, undefined);
        assert.doesNotMatch(error.message, /不要盲目重复提交/);
        return true;
      }
    );
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("reads authorized Researchflow results as domain results, not a full report", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({
      resource_kind: "authorized_domain_results",
      results: [{ result_type: "factor", resource_ref: "result:factor:1" }]
    });
  };
  try {
    const controller = new AbortController();
    const result = await getResearchflowRunResults({}, "run:researchflow:a/b", { signal: controller.signal });
    assert.equal(result.resource_kind, "authorized_domain_results");
    assert.deepEqual(result.results, [{ result_type: "factor", resource_ref: "result:factor:1" }]);

    const request = requests[0];
    assert.equal(request.url, "/api/v1/researchflow/runs/run%3Aresearchflow%3Aa%2Fb/results");
    assert.equal(request.method, "GET");
    assert.equal(request.body, undefined);
    assert.equal(request.headers["X-CSRF-Token"], undefined);
    assert.equal(request.headers["X-API-Key"], undefined);
    assert.equal(request.headers.Authorization, undefined);
    assert.equal(request.credentials, "same-origin");
    assert.notEqual(request.signal, controller.signal,
      "a bounded results read wraps the caller signal so it can abort the underlying fetch");
    assert.equal(request.signal.aborted, false);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("preserves structured errors from authorized Researchflow results", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => jsonResponse({
    error: {
      code: "researchflow.result_read_unavailable",
      message: "结果读取未装配",
      request_id: "req-researchflow-results"
    }
  }, 503, { "X-Request-ID": "req-header-should-not-win" });
  try {
    await assert.rejects(
      getResearchflowRunResults({}, "run:researchflow:1"),
      (error) => {
        assert.equal(error.code, "researchflow.result_read_unavailable");
        assert.equal(error.status, 503);
        assert.equal(error.requestId, "req-researchflow-results");
        assert.match(error.message, /结果读取未装配/);
        return true;
      }
    );
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("forwards caller cancellation through Researchflow helper timeouts", async () => {
  const originalFetch = globalThis.fetch;
  const requestSignals = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    if (String(url) === "/api/v1/owner/session" && init.method === "POST") {
      return jsonResponse({ csrf_token: "researchflow-csrf" });
    }
    requestSignals.push(init.signal);
    return new Promise((_resolve, reject) => {
      init.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
    });
  };
  try {
    await loginOwnerSession({}, "test-password");

    const createController = new AbortController();
    const createPromise = createResearchflowRun(
      {},
      { schema_version: "1.1.0", idempotency_key: "idem-cancel" },
      { signal: createController.signal, timeoutMs: 30000 }
    );
    createController.abort();
    await assert.rejects(createPromise, (error) => error.name === "AbortError");
    assert.equal(requestSignals[0].aborted, true);

    requestSignals.length = 0;
    const resultsController = new AbortController();
    const resultsPromise = getResearchflowRunResults(
      {},
      "run:researchflow:1",
      { signal: resultsController.signal, timeoutMs: 30000 }
    );
    resultsController.abort();
    await assert.rejects(resultsPromise, (error) => error.name === "AbortError");
    assert.equal(requestSignals[0].aborted, true);
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("createQuantResearchRun 构造 1.1.0 命令并经 Root Server 创建，幂等键只在 body", async () => {
  const originalFetch = globalThis.fetch;
  let captured = null;
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    if (url === "/api/v1/owner/session" && init.method === "POST") {
      return jsonResponse({ csrf_token: "qr-csrf" });
    }
    if (url === "/api/v1/researchflow/runs" && init.method === "POST") {
      captured = { url: String(url), ...init };
      return jsonResponse({ run: { run_ref: "run:quant:1" } }, 201);
    }
    throw new Error("unexpected fetch: " + url);
  };
  try {
    const settings = { analysisBase: "/legacy", apiKey: "must-not-leak" };
    await loginOwnerSession(settings, "pw");
    const runRef = await createQuantResearchRun(settings, {
      symbol: "600519.SH",
      idempotencyKey: "quant-idem-1",
      factorCode: "momentum_5d",
      asOfDate: "2026-11-27"
    });
    assert.equal(runRef.run.run_ref, "run:quant:1");
    assert.equal(captured.url, "/api/v1/researchflow/runs");
    assert.equal(captured.method, "POST");
    assert.equal(captured.headers["X-CSRF-Token"], "qr-csrf");
    assert.equal(captured.headers["Idempotency-Key"], undefined);
    assert.equal(captured.headers["X-API-Key"], undefined);
    const body = JSON.parse(captured.body);
    assert.equal(body.schema_version, "1.1.0");
    assert.equal(body.idempotency_key, "quant-idem-1");
    assert.equal(body.template_ref, "quant.research");
    assert.equal(body.template_version, QUANT_RESEARCH_TEMPLATE.version);
    assert.deepEqual(Object.keys(body.parameters), ["stages"]);
    assert.equal(body.parameters.stages["quant.risk"].symbol, "600519.SH");
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("createQuantResearchRun 非法输入在 fetch 前失败", async () => {
  const originalFetch = globalThis.fetch;
  let called = false;
  globalThis.fetch = async () => { called = true; throw new Error("should not fetch"); };
  try {
    await assert.rejects(createQuantResearchRun({}, { symbol: "bad", idempotencyKey: "k" }), /标的格式/);
    await assert.rejects(createQuantResearchRun({}, { symbol: "600519.SH", idempotencyKey: "" }), /幂等键/);
    assert.equal(called, false, "非法输入不得触发网络请求");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("getQuantResearchRunView 返回投影后的 Run/Stage 状态视图", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (url) => {
    if (url === "/api/v1/researchflow/runs/run%3Aquant%3A1") {
      return jsonResponse({
        schema_version: "1.0.0",
        run: { run_ref: "run:quant:1", status: "running", template_ref: "quant.research", template_version: "3.0.0" },
        stages: [{ stage_ref: "s1", run_ref: "run:quant:1", stage_code: "quant.sma20", status: "succeeded",
          output_ref: "out-1", reason_codes: [], required: true }],
        result_summary: null
      });
    }
    throw new Error("unexpected fetch: " + url);
  };
  try {
    const view = await getQuantResearchRunView({}, "run:quant:1");
    assert.equal(view.runRef, "run:quant:1");
    assert.equal(view.status, "running");
    assert.equal(view.terminal, false);
    assert.equal(view.stages.length, 1);
    assert.equal(view.stages[0].stageCode, "quant.sma20");
    assert.equal(view.events, undefined);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("getQuantResearchResultsView 授权领域结果投影为降级视图，非完整报告", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (url) => {
    if (url === "/api/v1/researchflow/runs/run%3Aquant%3A1/results") {
      return jsonResponse({
        schema_version: "1.1.0",
        run_ref: "run:quant:1",
        resource_kind: "authorized_domain_results",
        results: [{
          schema_version: "1.0.0", result_id: "res-1", result_type: "risk", scope: "600519.SH",
          system_as_of: "2026-11-27T08:00:00Z", quality_status: "unknown", result_status: "rejected",
          authorization_ref: "auth-1", payload_schema_version: "1.0.0"
        }]
      });
    }
    throw new Error("unexpected fetch: " + url);
  };
  try {
    const view = await getQuantResearchResultsView({}, "run:quant:1");
    assert.equal(view.isFullReport, false);
    assert.equal(view.resourceKind, "authorized_domain_results");
    assert.equal(view.items.length, 1);
    assert.equal(view.items[0].hasPayload, false);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("运行配置状态走 Owner Session 只读端点，不携带 API Key 或 Bearer", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({
      schema_version: "1.0.0",
      llm: { configured: false, allowed_models: [], api_key_configured: false },
      notification: { configuration_available: true, channels: [] }
    });
  };
  try {
    const result = await getRuntimeConfig({ analysisBase: "/" });
    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/owner/runtime-config");
    assert.equal(requests[0].method, "GET");
    assert.equal(requests[0].credentials, "same-origin");
    assert.equal(requests[0].headers["X-API-Key"], undefined);
    assert.equal(requests[0].headers.Authorization, undefined);
    assert.equal(result.schema_version, "1.0.0");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("LLM 网关自检是带 CSRF 的 POST，不携带 API Key 或 Bearer", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    requests.push(record);
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ csrf_token: "probe-csrf" });
    }
    return jsonResponse({ schema_version: "1.0.0", pass: false, reason: "llm_gateway_not_configured" });
  };
  try {
    const settings = { analysisBase: "/", apiKey: "must-not-leak" };
    await loginOwnerSession(settings, "test-password");
    const result = await probeLLMGateway(settings);
    const probe = requests[1];
    assert.equal(probe.url, "/api/v1/owner/runtime-config/llm-probe");
    assert.equal(probe.method, "POST");
    assert.equal(probe.headers["X-CSRF-Token"], "probe-csrf");
    assert.equal(probe.headers["X-API-Key"], undefined);
    assert.equal(probe.headers.Authorization, undefined);
    assert.equal(probe.credentials, "same-origin");
    assert.equal(result.pass, false);
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("模板清单是只读 GET，不带 CSRF", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({
      schema_version: "1.0.0",
      templates: [{ template_ref: "quant.research", template_version: "3.0.0", output_kind: "summary_only" }],
      complete_report_available: false,
      blocker: "news_feed_sources_not_configured"
    });
  };
  try {
    const result = await getResearchflowTemplates({ analysisBase: "/" });
    assert.equal(requests.length, 1);
    assert.equal(requests[0].url, "/api/v1/owner/researchflow/templates");
    assert.equal(requests[0].method, "GET");
    assert.equal(requests[0].headers["X-CSRF-Token"], undefined);
    assert.equal(result.blocker, "news_feed_sources_not_configured");
  } finally {
    globalThis.fetch = originalFetch;
  }
});


test("Quant 策略列表支持不透明游标并走 Owner Session GET", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), ...init });
    return jsonResponse({ schema_version: "2.0.0", items: [], next_cursor: null });
  };
  try {
    const result = await getQuantStrategies({ analysisBase: "/" }, { limit: 30, cursor: "cursor value" });
    assert.equal(result.items.length, 0);
    assert.equal(requests[0].url, "/api/v1/owner/quant/strategies?limit=30&cursor=cursor+value");
    assert.equal(requests[0].method, "GET");
    assert.equal(requests[0].credentials, "same-origin");
    assert.equal(requests[0].headers["X-CSRF-Token"], undefined);
    assert.equal(requests[0].headers.Authorization, undefined);
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

test("Quant 策略创建和追加版本使用 Owner Session CSRF 与固定请求契约", async () => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const request = { url: String(url), ...init };
    requests.push(request);
    if (request.url === "/api/v1/owner/session" && request.method === "POST") {
      return jsonResponse({ csrf_token: "quant-strategy-csrf" });
    }
    return jsonResponse({ strategy_ref: "strategy_test", version: request.url.endsWith("/versions") ? 2 : 1 });
  };
  try {
    const settings = { analysisBase: "/" };
    await loginOwnerSession(settings, "test-password");
    const definition = {
      name: "均线策略",
      description: "",
      rule_set_version: "rules.v2",
      algorithm_version: "strategy-evaluator.v2",
      rules: {
        entry: { combination: "all", rules: [{ rule_id: "entry", metric_code: "sma", schema_version: "1.0.0", algorithm_version: "sma20-decimal-exact-v1", operator: "gt", threshold: "10" }] },
        exit: { combination: "all", rules: [{ rule_id: "exit", metric_code: "sma", schema_version: "1.0.0", algorithm_version: "sma20-decimal-exact-v1", operator: "lt", threshold: "8" }] }
      },
      parameter_schema: { type: "object" },
      default_parameters: {}
    };
    await createQuantStrategy(settings, definition);
    await appendQuantStrategyVersion(settings, "strategy_test", 1, definition);

    assert.equal(requests[1].url, "/api/v1/owner/quant/strategies");
    assert.equal(requests[1].method, "POST");
    assert.equal(requests[1].headers["X-CSRF-Token"], "quant-strategy-csrf");
    assert.deepEqual(JSON.parse(requests[1].body), { schema_version: "2.0.0", definition });
    assert.equal(requests[2].url, "/api/v1/owner/quant/strategies/strategy_test/versions");
    assert.equal(requests[2].method, "POST");
    assert.equal(requests[2].headers["X-CSRF-Token"], "quant-strategy-csrf");
    assert.deepEqual(JSON.parse(requests[2].body), {
      schema_version: "2.0.0", expected_version: 1, definition
    });
    assert.ok(requests.every(request => request.headers.Authorization === undefined));
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
});

