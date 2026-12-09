// 演示数据开关与请求拦截。
//
// 开启方式：地址栏加 ?mock=1（会记住到当前标签页的 sessionStorage），关闭：?mock=0。
// 只在 mock 模式下生效，生产路径不受影响；页面上会固定显示"演示数据"横幅，
// 任何截图或截图外传都不会被误认为真实行情。

import {
  mockAnnouncements,
  mockBars,
  mockBoards,
  mockBreadth,
  mockBundle,
  mockChipDistribution,
  mockDataSources,
  mockDiagnostics,
  mockFundamentals,
  mockHealth,
  mockHotStocks,
  mockLimitPool,
  mockMarketCapitalFlow,
  mockMarketIndices,
  mockMarketSentimentHistory,
  mockMarketStocks,
  mockProfile,
  mockQuote,
  mockQuotes,
  mockSearch,
  mockSectors,
  mockRunAggregate,
  mockRunResults,
  mockStockCapitalFlow,
  mockValuations
} from "./fixtures.js";

const STORAGE_KEY = "stock-provider-webui.mock.v1";

// 演示 Run 的运行时状态：创建后先 running，8 秒后 succeeded；取消则进入 cancelled。
const runStates = new Map();
const BANNER_ID = "mock-data-banner";

function storage() {
  try {
    return globalThis.sessionStorage;
  } catch {
    return null;
  }
}

/** 读取 ?mock= 参数并记住，返回当前是否启用。 */
export function mockEnabled() {
  const store = storage();
  try {
    const params = new URLSearchParams(globalThis.location?.search || "");
    if (params.has("mock")) {
      const on = ["1", "true", "yes"].includes(String(params.get("mock")).toLowerCase());
      if (store) {
        if (on) store.setItem(STORAGE_KEY, "1");
        else store.removeItem(STORAGE_KEY);
      }
      return on;
    }
    return store?.getItem(STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

function mockDelay(payload) {
  // 轻微延迟，让加载态也能被看到。
  return new Promise((resolve) => {
    globalThis.setTimeout(() => resolve(payload), 90 + Math.random() * 160);
  });
}

function query(path) {
  const index = path.indexOf("?");
  return index === -1 ? new URLSearchParams() : new URLSearchParams(path.slice(index + 1));
}

function pathOnly(path) {
  const index = path.indexOf("?");
  return index === -1 ? path : path.slice(0, index);
}

/**
 * 命中演示数据时返回响应对象，未命中返回 undefined（继续走真实请求）。
 */
function statusForRun(runRef) {
  const state = runStates.get(runRef) || { createdAt: 0, canceled: false };
  if (state.canceled) return "cancelled";
  if (Date.now() - state.createdAt < 8000) return "running";
  return "succeeded";
}

export function mockResponse(path, { method = "GET", body } = {}) {
  if (String(path).includes("researchflow/runs") && String(method).toUpperCase() === "POST") {
    try {
      const stack = String(new Error().stack || "").split("\n").slice(1, 6).join(" <- ");
      (globalThis.__postStacks = globalThis.__postStacks || []).push(stack);
    } catch {}
  }
  if (!mockEnabled()) return undefined;
  const clean = pathOnly(String(path || ""));
  const params = query(String(path || ""));
  const verb = String(method || "GET").toUpperCase();

  if (clean === "/healthz" || clean === "/api/readyz") return mockDelay(mockHealth());

  if (clean === "/api/v1/owner/setup") return mockDelay({ mode: "login" });
  if (clean === "/api/v1/owner/session") {
    if (verb === "POST") return mockDelay({ csrf_token: "mock-csrf", expires_at: new Date(Date.now() + 86400000).toISOString() });
    return mockDelay({ authenticated: true, expires_at: new Date(Date.now() + 86400000).toISOString() });
  }
  if (clean === "/api/v1/owner/session/csrf") return mockDelay({ csrf_token: "mock-csrf" });

  if (clean === "/api/v1/market/indices") return mockDelay(mockMarketIndices());
  if (clean === "/api/v1/market/breadth") return mockDelay(mockBreadth());
  if (clean === "/api/v1/market/sectors") {
    return mockDelay(mockSectors({
      type: params.get("type") || "industry",
      limit: params.get("limit") || 10,
      direction: params.get("direction") || "up",
      sortBy: params.get("sort_by") || "change_percent"
    }));
  }
  if (clean === "/api/v1/market/limit-pools") {
    return mockDelay(mockLimitPool({ type: params.get("type") || "up", limit: params.get("limit") || 30 }));
  }
  if (clean === "/api/v1/market/hot-stocks") {
    return mockDelay(mockHotStocks({ type: params.get("type") || "popular", limit: params.get("limit") || 20 }));
  }
  if (clean === "/api/v1/market/capital-flow") {
    return mockDelay(mockMarketCapitalFlow({ start: params.get("start") || "", end: params.get("end") || "" }));
  }
  if (clean === "/api/v1/market/sentiment/history") {
    return mockDelay(mockMarketSentimentHistory({
      start: params.get("start") || "",
      end: params.get("end") || "",
      limit: params.get("limit") || 120
    }));
  }
  if (clean === "/api/v1/market/sentiment") return mockDelay({ score: 62.4, quality_status: "valid", quality_reasons: [] });
  if (clean === "/api/v1/market/stocks") {
    return mockDelay(mockMarketStocks({ page: params.get("page") || 1, pageSize: params.get("page_size") || 50 }));
  }
  if (clean === "/api/v1/market/quotes") return mockDelay(mockQuotes(params.get("symbols")));
  if (clean === "/api/v1/market/session") {
    return mockDelay({ session: "closed", session_label: "演示：已收盘", as_of: new Date().toISOString(), quality_status: "valid" });
  }

  if (clean === "/api/v1/data-sources") return mockDelay(mockDataSources());
  if (clean === "/api/v1/data-sources/diagnostics") return mockDelay(mockDiagnostics());
  if (clean === "/api/v1/data-sources/probe") return mockDelay({ items: [], total: 0, status: "ok", quality_status: "valid" });

  if (clean === "/api/v1/researchflow/runs") {
    const runRef = "run-mock-" + String(Date.now()).slice(-6);
    if (verb === "POST") {
      runStates.set(runRef, { createdAt: Date.now(), canceled: false });
      const aggregate = mockRunAggregate(runRef, "running");
      return mockDelay({ ...aggregate.run, run_id: runRef, run: aggregate.run });
    }
    const snapshot = [...runStates.keys()].map((ref) => mockRunAggregate(ref, statusForRun(ref)));
    return mockDelay({ items: snapshot, total: snapshot.length, quality_status: "valid" });
  }
  const cancelMatch = clean.match(/^\/api\/v1\/researchflow\/runs\/([^/]+)\/cancel$/);
  if (cancelMatch && verb === "POST") {
    const runRef = decodeURIComponent(cancelMatch[1]);
    runStates.set(runRef, { ...runStates.get(runRef), canceled: true });
    return mockDelay({ run_ref: runRef, status: "cancelling" });
  }
  const attemptsMatch = clean.match(/^\/api\/v1\/researchflow\/runs\/([^/]+)\/attempts$/);
  if (attemptsMatch && verb === "GET") {
    const runRef = decodeURIComponent(attemptsMatch[1]);
    const aggregate = mockRunAggregate(runRef, statusForRun(runRef));
    const attempts = aggregate.stages.flatMap((stage, index) => {
      if (["pending", "blocked"].includes(stage.status)) return [];
      const failed = stage.status === "failed";
      return [{
        schema_version: "1.0.0",
        attempt_ref: runRef + "-attempt-" + (index + 1),
        run_ref: runRef,
        stage_ref: stage.stage_ref,
        attempt_no: 1,
        status: stage.status === "running" ? "running" : failed ? "failed" : stage.status,
        started_at: stage.started_at,
        finished_at: stage.status === "running" ? null : stage.finished_at,
        fault_ref: failed ? "mock://fault/" + (index + 1) : null,
        output_ref: stage.status === "succeeded" ? stage.output_ref : null
      }];
    });
    return mockDelay({ schema_version: "1.0.0", run_ref: runRef, attempts });
  }
  const runMatch = clean.match(/^\/api\/v1\/researchflow\/runs\/([^/]+)(\/results)?$/);
  if (runMatch) {
    const runRef = decodeURIComponent(runMatch[1]);
    if (runMatch[2]) return mockDelay(mockRunResults(runRef));
    return mockDelay(mockRunAggregate(runRef, statusForRun(runRef)));
  }

  if (clean === "/api/v1/stocks/search") return mockDelay(mockSearch(params.get("q") || params.get("query") || ""));

  const stockMatch = clean.match(/^\/api\/v1\/stocks\/([^/]+)\/(profile|boards|fundamentals|announcements|chip-distribution|capital-flow|price-limit-rule|trading-status)$/);
  if (stockMatch) {
    const symbol = decodeURIComponent(stockMatch[1]);
    switch (stockMatch[2]) {
      case "profile": return mockDelay(mockProfile(symbol));
      case "boards": return mockDelay(mockBoards(symbol));
      case "fundamentals":
        return mockDelay(mockFundamentals(symbol, { year: params.get("year"), quarter: params.get("quarter") }));
      case "announcements":
        return mockDelay(mockAnnouncements(symbol, { page: params.get("page") || 1, pageSize: params.get("page_size") || 20 }));
      case "chip-distribution": return mockDelay(mockChipDistribution(symbol));
      case "capital-flow": return mockDelay(mockStockCapitalFlow(symbol));
      case "price-limit-rule":
        return mockDelay({ symbol, trade_date: params.get("date") || "", limit_up_percent: 10, limit_down_percent: -10, quality_status: "valid" });
      case "trading-status":
        return mockDelay({ symbol, trade_date: params.get("date") || "", status: "normal", status_label: "正常交易", quality_status: "valid" });
      default: break;
    }
  }

  if (clean === "/api/v1/market/valuations") return mockDelay(mockValuations(String(params.get("symbols") || "").split(",")[0]));

  const quoteMatch = clean.match(/^\/api\/v1\/quotes\/([^/]+)$/);
  if (quoteMatch) return mockDelay(mockQuote(decodeURIComponent(quoteMatch[1])));

  const barsMatch = clean.match(/^\/api\/v1\/bars\/([^/]+)\/daily$/);
  if (barsMatch) {
    const symbol = decodeURIComponent(barsMatch[1]);
    return mockDelay({
      symbol,
      period: "1d",
      adjustment_basis: params.get("adjustment") || "forward_adjusted",
      volume_unit: "shares",
      amount_unit: "CNY",
      quality_status: "valid",
      warnings: [],
      bars: mockBars(symbol, Number(params.get("limit")) || 120)
    });
  }

  const bundleMatch = clean.match(/^\/api\/v1\/bundles\/([^/]+)$/);
  if (bundleMatch) return mockDelay(mockBundle(decodeURIComponent(bundleMatch[1])));

  return undefined;
}

function bannerMarkup() {
  return `
    <div id="${BANNER_ID}" role="status" aria-live="polite">
      <span class="mock-banner-badge">演示数据</span>
      <span class="mock-banner-text">当前页面使用本地生成的示例数据，<strong>不是真实行情</strong>；关闭演示后恢复服务端请求。</span>
      <button type="button" class="mock-banner-close">关闭演示</button>
    </div>`;
}

/** 在页面顶部固定一条横幅，避免演示数据被当成真实数据。 */
export function installMockBanner(doc = globalThis.document) {
  if (!doc || !mockEnabled()) return;
  if (doc.getElementById(BANNER_ID)) return;
  const holder = doc.createElement("div");
  holder.innerHTML = bannerMarkup().trim();
  const banner = holder.firstElementChild;
  banner.querySelector(".mock-banner-close")?.addEventListener("click", () => {
    try {
      storage()?.removeItem(STORAGE_KEY);
    } catch {
      // 存储不可用时只做跳转。
    }
    const url = new URL(globalThis.location.href);
    url.searchParams.set("mock", "0");
    globalThis.location.replace(url.toString());
  });
  doc.body.prepend(banner);
  doc.body.dataset.mock = "on";
  // 演示模式下自动加载第一页全市场行情，省掉"先点按钮才有数据"的空转。
  globalThis.setTimeout(() => {
    const button = doc.querySelector("#load-market-stocks");
    const empty = doc.querySelector("#market-stocks-body .table-empty");
    if (button && !button.disabled && empty) button.click();
  }, 900);
  // 演示模式下自动加载第一页全市场行情，省掉"先点按钮才有数据"的空转。
  globalThis.setTimeout(() => {
    const button = doc.querySelector("#load-market-stocks");
    const empty = doc.querySelector("#market-stocks-body .table-empty");
    if (button && !button.disabled && empty) button.click();
  }, 900);
  doc.documentElement.dataset.mock = "on";
}
