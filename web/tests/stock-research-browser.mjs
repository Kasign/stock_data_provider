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

const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repositoryRoot = path.resolve(webRoot, "..");
const screenshotDir = path.join(repositoryRoot, "browser-screenshots", "stock-research");
const server = createServer(async (request, response) => {
  const pathname = decodeURIComponent(new URL(request.url || "/", "http://127.0.0.1").pathname);
  const target = path.resolve(webRoot, "." + (pathname === "/" ? "/index.html" : pathname));
  if (target !== webRoot && !target.startsWith(webRoot + path.sep)) {
    response.writeHead(403);
    response.end("Forbidden");
    return;
  }
  try {
    const body = await readFile(target);
    const extension = path.extname(target);
    const contentType = extension === ".html" ? "text/html; charset=utf-8"
      : extension === ".css" ? "text/css; charset=utf-8"
        : [".js", ".mjs"].includes(extension) ? "text/javascript; charset=utf-8"
          : "application/octet-stream";
    response.writeHead(200, { "content-type": contentType, "cache-control": "no-store" });
    response.end(body);
  } catch {
    response.writeHead(404);
    response.end("Not found");
  }
});

await mkdir(screenshotDir, { recursive: true });
await new Promise((resolve, reject) => {
  server.once("error", reject);
  server.listen(0, "127.0.0.1", resolve);
});
const address = server.address();
assert.ok(address && typeof address === "object");
const baseUrl = "http://127.0.0.1:" + address.port;
const openStocksView = async targetPage => {
  const stocksLink = targetPage.locator('.nav-link[data-view="stocks"]');
  if (!(await stocksLink.isVisible())) {
    await targetPage.locator('.nav-link[data-view="market"]').click();
  }
  await stocksLink.click();
};
const openStockFinancialPanel = async (targetPage, symbol) => {
  await openStocksView(targetPage);
  await targetPage.locator("#symbol-input").fill(symbol);
  await targetPage.evaluate(value => { window.location.hash = "#stock/" + value; }, symbol);
  await targetPage.locator("#stock-view").waitFor({ state: "visible" });
  await targetPage.locator('[data-subview-tabs="stock"] [data-subview="financial"]').click();
  await targetPage.locator("#stock-panel-financial").waitFor({ state: "visible" });
};
const openStockOverviewPanel = async (targetPage, symbol) => {
  await openStocksView(targetPage);
  await targetPage.locator("#symbol-input").fill(symbol);
  await targetPage.evaluate(value => { window.location.hash = "#stock/" + value; }, symbol);
  await targetPage.locator("#stock-view").waitFor({ state: "visible" });
  await targetPage.locator("#stock-panel-overview").waitFor({ state: "visible" });
};
function waitWithTimeout(promise, timeoutMs, message) {
  let timer;
  return Promise.race([
    promise,
    new Promise((_, reject) => { timer = setTimeout(() => reject(new Error(message)), timeoutMs); })
  ]).finally(() => clearTimeout(timer));
}
let browser;
let releaseOldRequest;
let oldRequestStarted;
let releasePeriodRequest;
let markPeriodRequestStarted;
let releaseCrossTabResearchRequest;
let markCrossTabResearchRequestStarted;
let markCrossTabResearchRequestSettled;
let crossTabResearchRouteFinished = false;
let crossTabProfileRequestCount = 0;
try {
  browser = await chromium.launch({ headless: true });

  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
  await context.addInitScript(() => {
    localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({
      marketBase: "/market-api", analysisBase: "/analysis-api", apiKey: "research-browser-key"
    }));
    localStorage.setItem("stock-provider-webui.watchlist.v1", JSON.stringify([
      { symbol: "000001.SZ", name: "平安银行", updated_at: "2026-11-03T00:00:00Z" }
    ]));
  });
  const page = await context.newPage();
  const periodRequestStarted = new Promise(resolve => { markPeriodRequestStarted = resolve; });
  const crossTabResearchRequestStarted = new Promise(resolve => { markCrossTabResearchRequestStarted = resolve; });
  const crossTabResearchRequestSettled = new Promise(resolve => { markCrossTabResearchRequestSettled = resolve; });
  const pageErrors = [];
  page.on("pageerror", error => pageErrors.push(error.stack || error.message));
  oldRequestStarted = new Promise(resolve => {
    page.route("**/*", async route => {
      const url = new URL(route.request().url());
      if (url.pathname.includes("/api/v1/market/hot-stocks")) {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({
          items: [{ symbol: "600519.SH", name: "贵州茅台", rank: 1, latest_price: 1500, change: 10, change_percent: 1.2, rank_change: 0 }],
          quality_status: "valid", source: "browser-fixture", fetched_at: "2026-11-03T03:00:00Z"
        }) });
        return;
      }
      if (url.pathname.includes("/api/v1/market/limit-pools")) {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({
          items: [{ symbol: "000001.SZ", name: "平安银行", change_percent: 10, consecutive_boards: 1 }],
          type: "up", total: 1, trade_date: "2026-11-03", quality_status: "valid", source: "browser-fixture", fetched_at: "2026-11-03T03:00:00Z"
        }) });
        return;
      }
      if (url.pathname.includes("/api/v1/market/dragon-tiger")) {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({
          items: [{ symbol: "300750.SZ", name: "宁德时代", change_percent: 2.1, net_buy_amount_cny: 1000000, deal_amount_cny: 5000000, quality_status: "valid" }],
          trade_date: "2026-11-03", page: 1, returned: 1, source_returned: 1, excluded_non_a_share_count: 0,
          has_more: false, quality_status: "valid", source: "browser-fixture", fetched_at: "2026-11-03T03:00:00Z"
        }) });
        return;
      }
      if (url.pathname === "/api/v1/market/quotes") {
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({
          items: [{
            symbol: "000001.SZ",
            quote: { symbol: "000001.SZ", name: "平安银行", current_price: 10.5, change_percent: 1.2, amount: 123456, quality_status: "valid", quote_time: "2026-11-04T01:00:00Z" },
            quality_status: "valid"
          }],
          succeeded: 1, total: 1, failed: 0, quality_status: "valid", fetched_at: "2026-11-04T01:01:00Z"
        }) });
        return;
      }
      if (url.pathname.includes("/api/v1/market/stocks")) {
        await route.fulfill({
          status: 200, contentType: "application/json",
          body: JSON.stringify({
            items: [{
              symbol: "600519.SH", name: "贵州茅台", quality_status: "valid",
              quote: { symbol: "600519.SH", name: "贵州茅台", current_price: 1500, change_percent: 1.2, quality_status: "valid" },
              ma5: 1490, ma20: 1480
            }],
            page: 1, page_size: 50, total: 1, total_is_lower_bound: false,
            coverage_ratio: 1, quote_succeeded: 1, quote_failed: 0, quality_status: "valid",
            universe_source: "browser-fixture", universe_source_version: "test", universe_fetched_at: "2026-11-03T03:00:00Z",
            fetched_at: "2026-11-03T03:00:00Z", ma_adjustment_basis: "forward_adjusted"
          })
        });
        return;
      }
      if (url.pathname.endsWith("/api/v1/stocks/000001.SZ/profile")) {
        crossTabProfileRequestCount += 1;
        if (crossTabProfileRequestCount > 1) {
          await route.fulfill({
            status: 503, contentType: "application/json",
            body: JSON.stringify({ error: { message: "Provider 未启用或未配置" } })
          });
          return;
        }
        markCrossTabResearchRequestStarted?.();
        await new Promise(done => { releaseCrossTabResearchRequest = done; });
        try {
          await route.fulfill({
            status: 200, contentType: "application/json",
            body: JSON.stringify({
              symbol: "000001.SZ", name: "延迟旧连接档案", quality_status: "valid",
              source: "browser-fixture", normalization_version: "stale-connection",
            })
          });
        } catch {
          // 浏览器可能已取消请求；路由 fulfill 的异常行为不作为取消判据。
        } finally {
          crossTabResearchRouteFinished = true;
          markCrossTabResearchRequestSettled?.();
        }
        return;
      }
      if (url.pathname.includes("/api/v1/stocks/000001.SZ/fundamentals")) {
        markPeriodRequestStarted?.();
        await new Promise(done => { releasePeriodRequest = done; });
        try {
          await route.fulfill({
            status: 200, contentType: "application/json",
            body: JSON.stringify({
              symbol: "000001.SZ", year: 2026, quarter: 3, quality_status: "valid",
              source: "browser-fixture", sections: []
            })
          });
        } catch {
          // 财务报告期切换后旧请求应已被取消。
        }
        return;
      }
      if (url.pathname.includes("/api/v1/stocks/600519.SH/fundamentals")) {
        resolve();
        await new Promise(done => { releaseOldRequest = done; });
        try {
          await route.fulfill({
            status: 200, contentType: "application/json",
            body: JSON.stringify({
              symbol: "600519.SH", year: 2025, quarter: 4, quality_status: "valid",
              source: "browser-fixture",
              sections: [{ category: "profitability", report_date: "2025-12-31", publication_date: "2026-03-30",
                quality_status: "valid", has_data: true,
                metrics: [{ name: "延迟旧标的指标", value: 999, unit: "元" }] }]
            })
          });
        } catch {
          // 切换股票后旧请求应已被 AbortController 取消。
        }
        return;
      }
      const json = (status, body) => route.fulfill({
        status, contentType: "application/json", body: JSON.stringify(body)
      });
      if (url.pathname.includes("/api/v1/market/latest-trading-day")) {
        return json(200, { trading_day: "2026-11-03" });
      }
      // 创建走 Owner Session：幂等键在 body，CSRF 由内存 token 通过 header 发送。
      if (url.pathname === "/api/v1/researchflow/runs" && route.request().method() === "POST") {
        const payload = route.request().postDataJSON();
        assert.equal(payload.schema_version, "1.1.0");
        assert.equal(payload.template_ref, "quant.research");
        assert.equal(payload.template_version, "1.4.0");
        assert.deepEqual(payload.input_snapshot_refs, []);
        assert.ok(typeof payload.idempotency_key === "string" && payload.idempotency_key.length > 0, "创建命令必须包含幂等键");
        assert.equal(payload.parameters.stages["quant.sma20"].symbol, "000001.SZ", "研究页创建 Run 必须补交易所后缀");
        assert.equal(route.request().headers()["x-csrf-token"], "browser-research-csrf", "创建 Run 必须带 Owner Session CSRF");
        return json(202, makeRunAggregate({ runRef: "run-research-archive", runStatus: "queued" }));
      }
      // Run/Stage 聚合轮询：无事件分页、无旧 RunResult 完整报告。
      if (url.pathname === "/api/v1/researchflow/runs/run-research-archive") {
        return json(200, makeRunAggregate({ runRef: "run-research-archive", runStatus: "succeeded" }));
      }
      if (url.pathname === "/api/v1/researchflow/runs/run-research-archive/results") {
        return json(200, makeResultsResponse({ runRef: "run-research-archive" }));
      }
      // 市场总览在 Owner Session 恢复成功后才会随视图切换刷新；用同源夹具建立已登录态。
      if (url.pathname === "/api/v1/owner/setup") {
        return json(200, { mode: "login" });
      }
      if (url.pathname === "/api/v1/owner/session") {
        return json(200, { authenticated: true, expires_at: "2026-11-04T04:00:00Z" });
      }
      if (url.pathname === "/api/v1/owner/session/csrf") {
        return json(200, { csrf_token: "browser-research-csrf" });
      }
      if (url.pathname.includes("/api/")) {
        await route.fulfill({
          status: 503, contentType: "application/json",
          body: JSON.stringify({ error: { message: "browser fixture unavailable" } })
        });
        return;
      }
      await route.continue();
    });
  });

  await page.goto(baseUrl, { waitUntil: "load", timeout: 30000 });

  // 市场人气榜、涨跌停池和龙虎榜均应能直达研究工作区。
  await page.locator('.nav-link[data-view="market"]').click();
  // V4.2 人气榜/涨跌停池收进热点雷达，先切到对应面板再操作行内入口。
  await page.locator('[data-radar-dimension="hot"]').click();
  await page.locator('#market-hot-stocks-body button[data-hot-action="research"]').waitFor({ state: "visible" });
  await page.locator('#market-hot-stocks-body button[data-hot-action="research"]').click();
  await page.locator("#stock-view").waitFor({ state: "visible" });
  await page.waitForFunction(() => document.querySelector("#symbol-input")?.value === "600519.SH");
  await page.locator('.nav-link[data-view="market"]').click();
  await page.locator('[data-radar-dimension="pool"]').click();
  await page.locator('#market-pool-body button[data-pool-action="research"]').waitFor({ state: "visible" });
  await page.locator('#market-pool-body button[data-pool-action="research"]').click();
  await page.locator("#stock-view").waitFor({ state: "visible" });
  await page.waitForFunction(() => document.querySelector("#symbol-input")?.value === "000001.SZ");
  await page.locator('.nav-link[data-view="market"]').click();
  await page.locator('#dragon-tiger-body button[data-dragon-action="research"]').waitFor({ state: "visible" });
  await page.locator('#dragon-tiger-body button[data-dragon-action="research"]').click();
  await page.locator("#stock-view").waitFor({ state: "visible" });
  await page.waitForFunction(() => document.querySelector("#symbol-input")?.value === "300750.SZ");

  // 全市场分页结果应能直接进入研究工作区，并同步当前证券代码。
  await openStocksView(page);
  await page.locator("#load-market-stocks").click();
  await page.locator('#market-stocks-body button[data-market-stock-action="research"]').waitFor({ state: "visible" });
  const marketRowText = await page.locator("#market-stocks-body tr").first().textContent();
  assert.match(marketRowText, /1,500/);
  assert.match(marketRowText, /1,490/);
  assert.match(marketRowText, /1,480/);
  assert.doesNotMatch(marketRowText, /function formatPrice/);
  await page.locator('#market-stocks-body button[data-market-stock-action="research"]').click();
  await page.locator("#stock-view").waitFor({ state: "visible" });
  await page.waitForFunction(() =>
    document.querySelector("#symbol-input")?.value === "600519.SH" &&
    document.querySelector("#research-overview-symbol")?.textContent.includes("600519.SH")
  );
  assert.equal(await page.locator("#research-overview-symbol").textContent().then(value => value.includes("600519.SH")), true);

  // 本地自选股应提供独立研究入口，并保留自选名称与代码上下文。
  await page.locator('.nav-link[data-view="watchlist"]').click();
  await page.locator('#watchlist-list button[data-watchlist-action="research"]').click();
  await page.locator("#stock-view").waitFor({ state: "visible" });
  await page.waitForFunction(() =>
    document.querySelector("#symbol-input")?.value === "000001.SZ" &&
    document.querySelector("#research-overview-symbol")?.textContent.includes("000001.SZ")
  );
  assert.equal(await page.locator("#research-overview-symbol").textContent().then(value => value.includes("000001.SZ")), true);

  // 研究列表复用自选股批量行情；Root Server 连接由部署固定，其它标签页写入旧式
  // 连接配置不得伪造连接变更、也不得清除仍有效的批量行情快照。
  await page.locator('.nav-link[data-view="watchlist"]').click();
  await page.locator("#refresh-watchlist-quotes").click();
  await page.waitForFunction(() => document.querySelector("#watchlist-quote-refresh-status")?.textContent.includes("批量行情已返回 1 / 1"));
  await page.locator('.nav-link[data-view="research"]').click();
  await page.waitForFunction(() => document.querySelector("#research-stock-list-body")?.textContent.includes("10.50"));
  const settingsSyncPage = await context.newPage();
  await settingsSyncPage.goto(baseUrl, { waitUntil: "domcontentloaded" });
  await settingsSyncPage.evaluate(() => localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({
    marketBase: "/market-api-v2", analysisBase: "/analysis-api", apiKey: "research-browser-key-v2"
  })));
  const effectiveConnection = await page.evaluate(() => ({
    marketBase: document.querySelector("#market-base-input")?.value || "",
    analysisBase: document.querySelector("#analysis-base-input")?.value || ""
  }));
  assert.deepEqual(effectiveConnection, { marketBase: "/", analysisBase: "/" });
  assert.doesNotMatch(await page.locator("#research-stock-list-body").textContent(), /旧连接/);
  assert.match(await page.locator("#research-stock-list-body").textContent(), /10\.50/);
  assert.match(await page.locator("#research-list-scope").textContent(), /当前浏览器列表/);
  await settingsSyncPage.close();

  await openStocksView(page);
  await page.locator("#symbol-input").fill("600519.SH");
  await page.locator('.nav-link[data-view="research"]').click();
  await page.locator("#research-view").waitFor({ state: "visible" });

  // 当前研究标的切换后，批量行情只能继续用于仍属于当前自选清单的成员。
  const membershipSyncPage = await context.newPage();
  await membershipSyncPage.goto(baseUrl, { waitUntil: "domcontentloaded" });
  await membershipSyncPage.evaluate(() => localStorage.setItem("stock-provider-webui.watchlist.v1", "[]"));
  await page.waitForFunction(() => {
    const text = document.querySelector("#research-stock-list-body")?.textContent || "";
    return !text.includes("10.50") && text.includes("当前没有自选股");
  });
  await membershipSyncPage.close();

  // 个股研究资料在途时，其它标签页写入旧式连接配置不得伪造连接变更：
  // 在途请求不应被取消，延迟响应仍应正常应用到当前标的。
  await openStocksView(page);
  await page.locator("#symbol-input").fill("000001.SZ");
  await page.evaluate(() => { window.location.hash = "#stock/000001.SZ"; });
  await page.locator("#stock-view").waitFor({ state: "visible" });
  // 公司资料、财务与公告位于股票详情的“财务与公告”面板。
  // 进入正确分区后再点击，避免测试在隐藏 DOM 中操作。
  await page.locator('[data-subview-tabs="stock"] [data-subview="financial"]').click();
  await page.locator("#stock-panel-financial").waitFor({ state: "visible" });
  await page.locator("#load-stock-research").click();
  await waitWithTimeout(crossTabResearchRequestStarted, 10000, "等待跨标签页研究档案请求启动超时");
  const researchSettingsSyncPage = await context.newPage();
  await researchSettingsSyncPage.goto(baseUrl, { waitUntil: "domcontentloaded" });
  await researchSettingsSyncPage.evaluate(() => localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({
    marketBase: "/market-api-v3", analysisBase: "/analysis-api", apiKey: "research-browser-key-v3"
  })));
  const researchConnection = await page.evaluate(() => ({
    marketBase: document.querySelector("#market-base-input")?.value || "",
    analysisBase: document.querySelector("#analysis-base-input")?.value || ""
  }));
  assert.deepEqual(researchConnection, { marketBase: "/", analysisBase: "/" });
  assert.doesNotMatch(await page.locator("#stock-research-feedback").textContent(), /行情连接配置已变更/);
  assert.equal(await page.locator("#load-stock-research").isDisabled(), true, "in-flight request must not be cancelled by a legacy settings write");
  // 释放被挂起的响应，确认它按正常请求完成，而不是被当作旧连接响应丢弃。
  releaseCrossTabResearchRequest?.();
  await waitWithTimeout(crossTabResearchRequestSettled, 5000, "等待研究档案路由结束超时");
  assert.equal(crossTabResearchRouteFinished, true);
  await page.waitForFunction(() => {
    const button = document.querySelector("#load-stock-research");
    return button && !button.disabled && button.textContent.includes("重新加载公司资料");
  });
  assert.equal(await page.locator("#load-stock-research").isEnabled(), true);
  assert.equal(await page.locator("#load-fundamentals").isEnabled(), true);
  assert.equal(await page.locator("#load-valuations").isEnabled(), true);
  assert.equal(await page.locator("#stock-profile-symbol").textContent(), "000001.SZ");
  assert.match(await page.locator("#stock-profile-fields").textContent(), /延迟旧连接档案/);
  await researchSettingsSyncPage.close();

  // 跨标签页场景使用 000001.SZ；恢复到旧标的后再执行原有的迟到财务响应测试。
  await openStockFinancialPanel(page, "600519.SH");
  await page.locator("#load-fundamentals").click();
  await waitWithTimeout(oldRequestStarted, 10000, "等待旧标的财务请求启动超时");

  // 切换标的后必须中止旧请求，并恢复所有请求按钮，包括财务指标按钮。
  await openStockFinancialPanel(page, "000001.SZ");
  await page.waitForFunction(() => {
    const button = document.querySelector("#load-fundamentals");
    return button && !button.disabled && button.textContent.includes("读取财务指标");
  });
  releaseOldRequest();
  await page.waitForTimeout(100);
  assert.equal(await page.locator("#fundamentals-symbol").textContent(), "000001.SZ");
  assert.doesNotMatch(await page.locator("#fundamentals-content").textContent(), /延迟旧标的指标|999/);
  assert.equal(await page.locator("#load-fundamentals").isEnabled(), true);

  // 财务报告期切换会取消当前请求，但必须立即恢复读取按钮，允许按新报告期重试。
  await page.locator("#load-fundamentals").click();
  await waitWithTimeout(periodRequestStarted, 10000, "等待财务报告期请求启动超时");
  await page.locator("#fundamentals-quarter").selectOption("2");
  await page.waitForFunction(() => {
    const button = document.querySelector("#load-fundamentals");
    return button && !button.disabled && button.textContent.includes("读取财务指标");
  });
  releasePeriodRequest();
  await page.waitForTimeout(100);
  assert.equal(await page.locator("#load-fundamentals").isEnabled(), true);
  assert.doesNotMatch(await page.locator("#fundamentals-content").textContent(), /2026 Q3/);

  // 其它补充模块的 503 状态应清楚展示，且不锁死主资料按钮。
  await page.locator("#load-stock-research").click();
  await page.waitForFunction(() => document.querySelector("#stock-profile-error")?.textContent.includes("未启用或未配置"));
  assert.equal(await page.locator("#stock-profile-symbol").textContent(), "000001.SZ");
  assert.equal(await page.locator("#load-stock-research").isEnabled(), true);

  // 从股票详情的研究入口创建 Researchflow Run，轮询聚合状态并读取授权领域结果（非完整报告）。
  await openStockOverviewPanel(page, "000001.SZ");
  await page.locator("#research-start-analysis").click();
  await page.locator("#task-detail").waitFor({ state: "visible" });
  await page.waitForFunction(() => !document.querySelector("#task-result-section")?.hidden, null, { timeout: 15000 });
  assert.equal(await page.locator("#task-id-value").textContent(), "run-research-archive", "Run 引用成为页面任务 ID");
  assert.match(await page.locator("#task-result-note").textContent(), /非完整研究报告/);
  assert.equal(await page.locator(".analysis-result-card").count(), 4);
  // 降级结果不是完整报告，不能被当作完整报告归档。
  await page.locator("#archive-run-report").click();
  assert.equal(await page.locator("#archive-run-report").textContent(), "降级结果不可归档为报告", "degraded results must not be archived as a full report");
  const archived = await page.evaluate(() => JSON.parse(localStorage.getItem("stock-provider-webui.research-reports.v1") || "[]"));
  assert.equal(archived.length, 0, "no full report is persisted from authorized domain results");
  // 仍可从当前 Run 上下文创建关联研究记录。
  await page.locator('.nav-link[data-view="research"]').click();
  await page.locator("#research-view").waitFor({ state: "visible" });
  await page.locator('[data-subview-tabs="research"] [data-subview="notes"]').click();
  await page.locator("#research-panel-notes").waitFor({ state: "visible" });
  await page.locator("#research-note-create").click();
  await page.waitForFunction(() =>
    document.querySelector("#research-note-task")?.value === "run-research-archive" &&
    document.querySelector("#research-note-run")?.value === "run-research-archive"
  );
  // 从任务页返回后研究上下文不再携带报价标的，显式填写本 Run 对应的标的。
  await page.locator("#research-note-symbol").fill("000001.SZ");
  assert.equal(await page.locator("#research-note-symbol").inputValue(), "000001.SZ");
  await page.locator("#research-note-title").fill("浏览器专项：Run 关联研究记录");
  await page.locator("#research-note-content").fill("浏览器专项：Run 与研究记录关联一致。");
  await page.locator("#research-note-save").click();
  await page.locator("#research-note-list .research-note-card").filter({ hasText: "run-research-archive" }).waitFor({ state: "visible" });
  const notes = await page.evaluate(() => JSON.parse(localStorage.getItem("stock-provider-webui.research-notes.v1") || "[]"));
  assert.equal(notes.length, 1);
  assert.equal(notes[0].taskId, "run-research-archive");
  assert.equal(notes[0].runId, "run-research-archive");
  assert.equal(notes[0].symbol, "000001.SZ");
  assert.deepEqual(pageErrors, [], pageErrors.join("\n"));
  await page.screenshot({
    path: path.join(screenshotDir, "1280x900-stock-research.png"),
    fullPage: false,
    animations: "disabled"
  });
  await context.close();

  // 不再要求浏览器 API Key；Provider 未配置时由真实 Root Server API 错误返回。
  const noCredentialContext = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
  await noCredentialContext.addInitScript(() => {
    localStorage.setItem("stock-provider-webui.settings.v1", JSON.stringify({
      marketBase: "/market-api", analysisBase: "/analysis-api", apiKey: ""
    }));
  });
  const noCredentialPage = await noCredentialContext.newPage();
  await noCredentialPage.route("**/api/**", async route => {
    const pathname = new URL(route.request().url()).pathname;
    // Owner 会话与业务 Provider 凭据相互独立；本用例只模拟 Owner 已登录。
    if (pathname === "/api/v1/owner/setup") {
      return route.fulfill({
        status: 200, contentType: "application/json",
        body: JSON.stringify({ mode: "login" })
      });
    }
    if (pathname === "/api/v1/owner/session") {
      return route.fulfill({
        status: 200, contentType: "application/json",
        body: JSON.stringify({ authenticated: true, expires_at: "2026-11-04T04:00:00Z" })
      });
    }
    if (pathname === "/api/v1/owner/session/csrf") {
      return route.fulfill({
        status: 200, contentType: "application/json",
        body: JSON.stringify({ csrf_token: "browser-research-csrf" })
      });
    }
    return route.fulfill({
      status: 503, contentType: "application/json",
      body: JSON.stringify({ error: { message: "not configured" } })
    });
  });
  await noCredentialPage.goto(baseUrl, { waitUntil: "load", timeout: 30000 });
  await openStockFinancialPanel(noCredentialPage, "600519.SH");
  await noCredentialPage.locator("#load-valuations").click();
  await noCredentialPage.waitForFunction(() => document.querySelector("#valuations-error")?.textContent.includes("Root Server 的 Provider 配置"));
  for (const selector of [
    "#load-stock-research", "#load-fundamentals", "#load-valuations",
    "#load-chip-distribution", "#load-capital-flow"
  ]) {
    assert.equal(await noCredentialPage.locator(selector).isEnabled(), true, selector + " must remain retryable without API key");
    assert.equal(await noCredentialPage.locator(selector).getAttribute("aria-busy"), null, selector + " must not remain busy without an active request");
  }
  await noCredentialContext.close();
  console.log("PASS stock research request cancellation and button recovery");
} finally {
  if (releaseOldRequest) releaseOldRequest();
  if (releaseCrossTabResearchRequest) releaseCrossTabResearchRequest();
  if (browser) await browser.close();
  await new Promise(resolve => server.close(resolve));
}
