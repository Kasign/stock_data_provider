import test from "node:test";
import assert from "node:assert/strict";
import { buildMarketCapitalFlowChartModel, buildMarketCapitalFlowRowModel, defaultMarketCapitalFlowDateRange, describeBreadthIndexInsight, describeMarketOverviewError, formatMarketSentimentCount, isCurrentSentimentHistoryRequest, marketSnapshotEvidence, summarizeFlowReference, summarizeSentimentReference, validateMarketDateRange } from "../src/market-overview.js";

test("market overview keeps authentication, permission, missing-route and provider errors distinct", () => {
  const cases = [
    { status: 401, code: "auth_required", message: "credentials required", expected: /接口认证失败/ },
    { status: 403, code: "access_denied", message: "permission denied", expected: /当前请求被服务拒绝/ },
    { status: 404, code: "route_not_found", message: "route not found", expected: /接口或资源不存在/ },
    { status: 503, code: "provider_unavailable", message: "upstream unavailable", expected: /upstream unavailable/ }
  ];

  for (const item of cases) {
    const result = describeMarketOverviewError({
      status: item.status,
      code: item.code,
      message: item.message,
      requestId: "req-" + item.status
    });
    assert.match(result, item.expected, "market overview HTTP " + item.status + " should be accurately described");
    assert.match(result, new RegExp("HTTP " + item.status));
    assert.match(result, new RegExp("code=" + item.code));
    assert.match(result, new RegExp("request_id=req-" + item.status));
    if ([401, 403].includes(item.status)) assert.doesNotMatch(result, /Owner Session 未认证或无权访问/);
  }

  const networkMessage = describeMarketOverviewError(new TypeError("Failed to fetch"));
  assert.match(networkMessage, /网络请求失败/);
});

test("market capital-flow defaults to exactly 90 China calendar dates", () => {
  assert.deepEqual(defaultMarketCapitalFlowDateRange(new Date("2026-11-02T15:30:00Z")), {
    start: "2026-08-05", end: "2026-11-02"
  });
  assert.deepEqual(defaultMarketCapitalFlowDateRange(new Date("2026-11-02T16:30:00Z")), {
    start: "2026-08-06", end: "2026-11-03"
  });
});


test("market capital-flow chart sorts dates and preserves positive, negative, zero and missing values", () => {
  const model = buildMarketCapitalFlowChartModel([
    { trade_date: "2026-11-04", net_amount_cny: 0 },
    { trade_date: "2026-11-03", net_amount_cny: -50 },
    { trade_date: "2026-11-02", net_amount_cny: null },
    { trade_date: "2026-11-01", net_amount_cny: 100 }
  ]);
  assert.equal(model.maxAbs, 100);
  assert.equal(model.validCount, 3);
  assert.deepEqual(model.points.map(point => [
    point.tradeDate, point.amount, point.direction, point.heightRatio
  ]), [
    ["2026-11-01", 100, "positive", 1],
    ["2026-11-02", null, "missing", 0],
    ["2026-11-03", -50, "negative", 0.5],
    ["2026-11-04", 0, "flat", 0]
  ]);
});

test("sentiment history requests are rejected after cancellation or supersession", () => {
  const controller = new AbortController();
  assert.equal(isCurrentSentimentHistoryRequest(3, 3, controller.signal), true);
  assert.equal(isCurrentSentimentHistoryRequest(2, 3, controller.signal), false);
  controller.abort();
  assert.equal(isCurrentSentimentHistoryRequest(3, 3, controller.signal), false);
});

test("market observation date ranges validate dates, order, and inclusive natural-day limits", () => {
  const start = "2024-01-01";
  const afterDays = days => new Date(Date.parse(start + "T00:00:00Z") + days * 86400000).toISOString().slice(0, 10);

  assert.equal(validateMarketDateRange("", start, 2000), "请选择开始和结束日期。");
  assert.equal(validateMarketDateRange(start, afterDays(1999), 2000), "");
  assert.equal(validateMarketDateRange(start, afterDays(2000), 2000), "日期范围不能超过 2000 个自然日。");
  assert.equal(validateMarketDateRange("2024-02-30", "2024-03-01"), "请选择有效的开始和结束日期。");
  assert.equal(validateMarketDateRange("2024-03-02", "2024-03-01"), "开始日期不能晚于结束日期。");

  // 情绪历史接口没有 2000 自然日上限，不能把资金流接口限制错误复用到该查询。
  assert.equal(validateMarketDateRange(start, afterDays(2000)), "");
});

test("market sentiment counts retain lower-bound semantics without formatting missing values as zero", () => {
  assert.equal(formatMarketSentimentCount(55, true), "≥55");
  assert.equal(formatMarketSentimentCount(0, true), "≥0");
  assert.equal(formatMarketSentimentCount(12, false), "12");
  assert.equal(formatMarketSentimentCount(null, true), "—");
  assert.equal(formatMarketSentimentCount(undefined, false), "—");
});


test("market snapshot evidence separates provider report/preparation time from server fetch time", () => {
  const data = {
    source: "eastmoney",
    source_version: "v2026-11",
    provider_report_date: "2026-11-03",
    provider_time: "2026-11-03T15:00:00+08:00",
    fetched_at: "2026-11-04T01:00:00Z"
  };
  const evidence = marketSnapshotEvidence(data, { reportDate: true, providerTime: true });
  assert.ok(evidence.includes("源端报告日期 2026-11-03"));
  assert.ok(evidence.includes("来源版本 v2026-11"));
  assert.ok(evidence.some(value => value.startsWith("源端准备时间 ")));
  assert.ok(evidence.some(value => value.startsWith("服务端采集时间 ")));
  assert.equal(marketSnapshotEvidence({ source: "provider" }).some(value => value.includes("源端报告日期")), false);
});

test("index and breadth insight compares states without turning divergence into causality", () => {
  const indices = { items: [
    { name: "上证指数", change_percent: 0.62 },
    { name: "深证成指", change_percent: 1.04 },
    { name: "创业板指", change_percent: -0.38 },
    { name: "沪深 300", change_percent: 0.45 }
  ] };
  const breadth = { advancing_count: 1500, declining_count: 2800 };
  const insight = describeBreadthIndexInsight(indices, breadth);
  assert.equal(insight.ready, true);
  assert.match(insight.text, /创业板指/);
  assert.match(insight.text, /背离/);
  assert.doesNotMatch(insight.text, /导致|因为|推动/);

  assert.equal(describeBreadthIndexInsight({}, breadth).ready, false);
  assert.equal(describeBreadthIndexInsight(indices, { advancing_count: null, declining_count: 1 }).ready, false);
});

test("sentiment reference derives change and five-day mean only from persisted snapshots", () => {
  const rows = [
    { trade_date: "2026-11-27", advancing_count: 2800, declining_count: 2100 },
    { trade_date: "2026-11-28", advancing_count: 2600, declining_count: 2300 },
    { trade_date: "2026-12-01", advancing_count: 3000, declining_count: 1900 },
    { trade_date: "2026-12-02", advancing_count: 2896, declining_count: 2190 },
    { trade_date: "2026-12-03", advancing_count: 3182, declining_count: 1904 }
  ];
  const summary = summarizeSentimentReference(rows);
  assert.equal(summary.ratio, "1.67");
  assert.match(summary.ratioNote, /上涨 3,182 \/ 下跌 1,904/);
  assert.equal(summary.change, "上涨 +286");
  assert.match(summary.changeNote, /2026-12-03 较 2026-12-02/);
  assert.equal(summary.fiveDay, "1.39");
  assert.match(summary.fiveDayNote, /5 日样本/);

  const empty = summarizeSentimentReference([{ trade_date: "bad-date", advancing_count: 1, declining_count: 1 }]);
  assert.equal(empty.ratio, "—");
  assert.equal(empty.fiveDay, "—");
});

test("market flow reference uses the latest real record and keeps missing comparison explicit", () => {
  const rows = [
    { trade_date: "2026-12-02", net_amount_cny: 6000000000 },
    { trade_date: "2026-12-03", net_amount_cny: 8240000000 }
  ];
  const summary = summarizeFlowReference(rows);
  assert.match(summary.value, /^\+/);
  assert.match(summary.value, /元$/);
  assert.match(summary.note, /2026-12-03/);
  assert.match(summary.note, /较前一日/);
  assert.deepEqual(summarizeFlowReference([{ trade_date: "2026-12-03", net_amount_cny: null }]), { value: "—", note: "读取资金流历史后显示" });
});


test("market capital-flow table exposes order-tier amounts and preserves missing values", () => {
  const row = buildMarketCapitalFlowRowModel({
    net_amount_cny: 123456,
    extra_large_net_inflow_cny: -25000,
    extra_large_net_inflow_rate_percent: -0.5,
    large_net_inflow_cny: null,
    large_net_inflow_rate_percent: null,
    medium_net_inflow_cny: 0,
    medium_net_inflow_rate_percent: 0,
    small_net_inflow_cny: 1500,
    small_net_inflow_rate_percent: 0.03,
    net_amount_rate_percent: 2.5
  });
  assert.match(row.netAmount, /^\+/);
  assert.match(row.extraLargeNetAmount, /^-/);
  assert.equal(row.extraLargeNetRate, "-0.50%");
  assert.equal(row.largeNetAmount, "—");
  assert.equal(row.largeNetRate, "—");
  assert.match(row.mediumNetAmount, / 元$/);
  assert.equal(row.mediumNetRate, "0.00%");
  assert.match(row.smallNetAmount, /^\+/);
  assert.equal(row.smallNetRate, "+0.03%");
  assert.notEqual(row.netAmountRate, "—");
});
