import test from "node:test";
import assert from "node:assert/strict";
import {
  QUANT_RESEARCH_TEMPLATE,
  QUANT_BACKTEST_TEMPLATE,
  REPORT_RESEARCH_TEMPLATE,
  FACTOR_RESEARCH_TEMPLATE,
  FACTOR_RESEARCH_SERIES_TEMPLATE,
  DEFAULT_FACTOR_CODE,
  buildQuantResearchCommand,
  buildQuantBacktestCommand,
  buildReportResearchCommand,
  buildFactorResearchCommand,
  buildFactorResearchSeriesCommand,
  projectTemplateCatalog,
  projectRunView,
  projectResultsView,
  projectStrategyEvaluationView,
  projectDailyBacktestView
} from "../src/researchflow-flow.js";


test("buildQuantBacktestCommand 构造固定策略版本和完整成本假设", () => {
  const command = buildQuantBacktestCommand({
    idempotencyKey: "backtest-1", symbol: "600036.SH",
    startDate: "2026-01-01", endDate: "2026-12-20", limit: 500,
    strategyRef: "strategy_0123456789abcdef", strategyVersion: 2,
    config: {
      initialCash: "100000", tradeUnit: 100, buyFeeRate: "0.0003",
      sellFeeRate: "0.0003", sellTaxRate: "0.0005", slippageRate: "0.001",
      minimumFee: "5"
    }
  });
  assert.equal(command.schema_version, "1.1.0");
  assert.equal(QUANT_BACKTEST_TEMPLATE.version, "1.0.2");
  assert.equal(command.template_ref, QUANT_BACKTEST_TEMPLATE.ref);
  assert.equal(command.template_version, QUANT_BACKTEST_TEMPLATE.version);
  assert.equal(command.parameters.strategy_ref, "strategy_0123456789abcdef");
  assert.equal(command.parameters.strategy_version, 2);
  assert.deepEqual(command.parameters.config, {
    initial_cash: "100000", trade_unit: 100, buy_fee_rate: "0.0003",
    sell_fee_rate: "0.0003", sell_tax_rate: "0.0005", slippage_rate: "0.001",
    minimum_fee: "5"
  });
});

test("buildQuantBacktestCommand 拒绝错误日期、策略版本和成本参数", () => {
  const base = {
    idempotencyKey: "backtest-invalid", symbol: "600036.SH",
    startDate: "2026-01-01", endDate: "2026-12-20", limit: 500,
    strategyRef: "strategy_0123456789abcdef", strategyVersion: 2,
    config: {
      initialCash: "100000", tradeUnit: 100, buyFeeRate: "0.0003",
      sellFeeRate: "0.0003", sellTaxRate: "0.0005", slippageRate: "0.001",
      minimumFee: "5"
    }
  };
  assert.throws(() => buildQuantBacktestCommand({ ...base, startDate: "2026-02-30" }), /日期/);
  assert.throws(() => buildQuantBacktestCommand({ ...base, startDate: "2026-12-21" }), /日期/);
  assert.throws(() => buildQuantBacktestCommand({ ...base, strategyVersion: 0 }), /固定策略版本/);
  assert.throws(() => buildQuantBacktestCommand({ ...base, config: { ...base.config, buyFeeRate: "NaN" } }), /配置/ );
});

test("projectDailyBacktestView 只接受与Run和Stage身份一致的持久化结果", () => {
  const payload = {
    schema_version: "1.1.0", run_ref: "run-backtest-1",
    strategy_ref: "strategy_0123456789abcdef", strategy_version: 2,
    symbol: "600036.SH", start_date: "2026-01-01", end_date: "2026-12-20",
    system_as_of: "2026-12-21T00:00:00Z", adjustment_basis: "none",
    snapshot_ref: "snapshot-1", manifest_fingerprint: "manifest-1",
    payload_fingerprint: "payload-1", quality_status: "valid",
    sources: [{ source_ref: "eastmoney", provider_interface_version: "1.0.0" }],
    coverage_evidence: { calendar_quality_status: "valid", expected_trading_days: 240, requested_limit: 500, minimum_required_bars: 1, coverage_basis: "calendar", coverage_sufficient: true, warnings: [] },
    excluded_bars: [], config: {},
    warnings: [],
    warmup: {
      status: "available", start_date: "2026-11-20", end_date: "2026-12-19",
      trading_calendar_ref: "calendar-warmup", coverage_trading_calendar_ref: "calendar-coverage",
      calendar_quality_status: "valid", trading_day_count: 20, usable_bar_count: 20,
      excluded_bar_count: 0,
      coverage_evidence: {
        calendar_quality_status: "valid", expected_trading_days: 20, requested_limit: 20,
        minimum_required_bars: 16, coverage_basis: "exchange_calendar",
        coverage_sufficient: true, warnings: []
      },
      warnings: []
    },
    result: {
      daily: [{ trade_date: "2026-12-20", cash: "100000.00", position: 0, close: "10.00", market_value: "0.00", equity: "100000.00" }],
      trades: [], decision_outcomes: [], limitations: [],
      final_equity: "101000.00", realized_net_pnl: "1000.00", final_position: 0
    }
  };
  const view = projectDailyBacktestView({
    schema_version: "1.1.0", stage_code: "quant.backtest", output_type: "quant.daily_backtest",
    run_ref: "run-backtest-1", output_schema_version: "1.1.0", payload
  });
  assert.equal(view.runRef, "run-backtest-1");
  assert.equal(view.result.final_equity, "101000.00");
  assert.equal(view.warmup.status, "available");
  assert.throws(() => projectDailyBacktestView({
    schema_version: "1.1.0", stage_code: "quant.backtest", output_type: "quant.daily_backtest",
    run_ref: "run-backtest-1", output_schema_version: "1.0.0",
    payload: { ...payload, schema_version: "1.0.0" }
  }), /身份/);
  assert.throws(() => projectDailyBacktestView({
    stage_code: "quant.strategy.evaluate", output_type: "quant.daily_backtest",
    run_ref: "run-backtest-1", output_schema_version: "1.0.0", payload
  }), /身份/);
});

// ---- buildQuantResearchCommand ----

test("buildQuantResearchCommand 构造 1.1.0 CreateRun 命令：四 Stage 同一标的、幂等键只在 body", () => {
  const command = buildQuantResearchCommand({
    symbol: "600519.SH",
    idempotencyKey: "research-abc-1",
    window: { smaStartDate: "2026-10-01", smaEndDate: "2026-10-30", smaLimit: 20,
              factorStartDate: "2026-10-01", factorEndDate: "2026-10-30", factorLimit: 6,
              trendStartDate: "2026-09-01", trendEndDate: "2026-10-30", trendLimit: 61,
              riskTradeDate: "2026-11-25" }
  });
  assert.equal(command.schema_version, "1.1.0");
  assert.equal(command.idempotency_key, "research-abc-1");
  assert.equal(command.template_ref, QUANT_RESEARCH_TEMPLATE.ref);
  assert.equal(command.template_version, QUANT_RESEARCH_TEMPLATE.version);
  assert.ok(Array.isArray(command.input_snapshot_refs));
  assert.equal(command.input_snapshot_refs.length, 0);

  const params = JSON.parse(JSON.stringify(command.parameters));
  assert.deepEqual(Object.keys(params), ["stages"]);
  const stages = params.stages;
  assert.deepEqual(Object.keys(stages).sort(),
    ["quant.factor", "quant.risk", "quant.sma20", "quant.trend"]);
  const factor = stages["quant.factor"];
  assert.deepEqual(factor.factor_codes, [DEFAULT_FACTOR_CODE]);
  assert.equal(factor.symbol, "600519.SH");
  assert.equal(factor.limit, 6);
  assert.equal(stages["quant.sma20"].symbol, "600519.SH");
  assert.equal(stages["quant.sma20"].limit, 20);
  assert.equal(stages["quant.trend"].symbol, "600519.SH");
  assert.equal(stages["quant.trend"].limit, 61);
  assert.equal(stages["quant.risk"].symbol, "600519.SH");
  assert.equal(stages["quant.risk"].trade_date, "2026-11-25");
  assert.equal(stages["quant.risk"].start_date, undefined);
  // 无 HTTP header 概念：命令对象里不得出现 idempotency-key header 字段。
  assert.equal(command.headers, undefined);
  assert.equal(command["Idempotency-Key"], undefined);
});

test("buildQuantResearchCommand 只接受明确策略引用和不可变版本，并写入可选 Stage", () => {
  const command = buildQuantResearchCommand({
    symbol: "600519.SH",
    idempotencyKey: "strategy-run",
    asOfDate: "2026-11-27",
    strategyRef: "strategy_0123456789abcdef",
    strategyVersion: 3
  });
  const stages = command.parameters.stages;
  assert.deepEqual(stages["quant.strategy.evaluate"], {
    strategy_ref: "strategy_0123456789abcdef",
    strategy_version: 3
  });
  assert.throws(() => buildQuantResearchCommand({
    symbol: "600519.SH", idempotencyKey: "bad-strategy",
    strategyRef: "strategy_1"
  }), /策略引用和正整数版本/);
  assert.throws(() => buildQuantResearchCommand({
    symbol: "600519.SH", idempotencyKey: "bad-version",
    strategyRef: "strategy_1", strategyVersion: 0
  }), /策略引用和正整数版本/);
});

test("buildQuantResearchCommand 拒绝非法标的格式（fail-closed，不发请求）", () => {
  for (const bad of ["", "600519", "600519.SH ", "abcdef", "600519.XY", "600519.SZ/../x", 123]) {
    assert.throws(() => buildQuantResearchCommand({ symbol: bad, idempotencyKey: "k" }),
      /标的格式/);
  }
});

test("buildQuantResearchCommand 拒绝空幂等键与超长键（body 幂等键契约）", () => {
  assert.throws(() => buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "" }), /幂等键/);
  assert.throws(() => buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "   " }), /幂等键/);
  assert.throws(() => buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "x".repeat(129) }), /幂等键/);
});

test("buildQuantResearchCommand 拒绝非法 factor_codes（封闭分派）", () => {
  assert.throws(() => buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "k", factorCodes: ["bogus"] }), /factor/);
  const ok = buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "k", factorCodes: ["ma20_distance"] });
  assert.deepEqual(JSON.parse(JSON.stringify(ok.parameters)).stages["quant.factor"].factor_codes, ["ma20_distance"]);
});

test("buildQuantResearchCommand 日期窗口缺省时提供保守默认，且不早于起始约束", () => {
  const command = buildQuantResearchCommand({ symbol: "000001.SZ", idempotencyKey: "k", asOfDate: "2026-11-27" });
  const stages = JSON.parse(JSON.stringify(command.parameters)).stages;
  assert.match(stages["quant.sma20"].start_date, /^\d{4}-\d{2}-\d{2}$/);
  assert.match(stages["quant.sma20"].end_date, /^\d{4}-\d{2}-\d{2}$/);
  assert.ok(stages["quant.sma20"].limit >= 20);
  assert.ok(stages["quant.trend"].limit >= 61);
  assert.ok(stages["quant.factor"].limit >= 6);
  assert.match(stages["quant.risk"].trade_date, /^\d{4}-\d{2}-\d{2}$/);
});

test("buildQuantResearchCommand 对显式窗口做范围校验（limit 下界 / 日期格式）", () => {
  assert.throws(() => buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "k",
    window: { smaLimit: 3 } }), /sma20/);
  assert.throws(() => buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "k",
    window: { trendStartDate: "2026/10/01" } }), /日期/);
});

// ---- projectRunView ----

const aggregate = (overrides = {}) => ({
  schema_version: "1.0.0",
  run: {
    run_ref: "run-1", status: "running", version: 3,
    system_as_of: "2026-11-27T08:00:00Z", deadline_at: "2026-11-27T08:05:00Z",
    template_ref: "quant.research", template_version: "1.0.0",
    template_fingerprint: "sha256:abc", input_snapshot_refs: [],
    result_summary_ref: null, correlation_id: "c-1", termination_reason: null,
    created_at: "2026-11-27T08:00:00Z", started_at: "2026-11-27T08:00:01Z", finished_at: null
  },
  stages: [
    { stage_ref: "s1", run_ref: "run-1", stage_code: "quant.sma20", status: "succeeded", version: 2,
      required: true, dependency_stage_refs: [], retry_policy_ref: "rp", retry_at: null,
      output_ref: "out-1", reason_codes: [], created_at: "2026-11-27T08:00:00Z",
      started_at: "2026-11-27T08:00:01Z", finished_at: "2026-11-27T08:00:03Z",
      quality_summary_ref: null, diagnostic_refs: [] },
    { stage_ref: "s2", run_ref: "run-1", stage_code: "quant.risk", status: "failed", version: 1,
      required: true, dependency_stage_refs: [], retry_policy_ref: "rp", retry_at: null,
      output_ref: null, reason_codes: ["risk_reject"], created_at: "2026-11-27T08:00:00Z",
      started_at: "2026-11-27T08:00:01Z", finished_at: "2026-11-27T08:00:04Z",
      quality_summary_ref: null, diagnostic_refs: [] }
  ],
  result_summary: null,
  ...overrides
});

test("projectRunView 投影 Run/Stage 聚合，标识终态与失败原因，不伪造事件", () => {
  const view = projectRunView(aggregate());
  assert.equal(view.runRef, "run-1");
  assert.equal(view.status, "running");
  assert.equal(view.terminal, false);
  assert.equal(view.stages.length, 2);
  assert.deepEqual(view.stages[0], {
    stageRef: "s1", stageCode: "quant.sma20", status: "succeeded",
    outputRef: "out-1", reasonCodes: [], required: true,
    diagnosticRefs: [], createdAt: "2026-11-27T08:00:00Z",
    startedAt: "2026-11-27T08:00:01Z", finishedAt: "2026-11-27T08:00:03Z"
  });
  assert.deepEqual(view.stages[1].reasonCodes, ["risk_reject"]);
  // 视图不含事件/Attempt 字段。
  assert.equal(view.events, undefined);
  assert.equal(view.taskEventCursor, undefined);
});

test("projectRunView 保留服务端 Run 质量、覆盖和风险门禁摘要", () => {
  const view = projectRunView(aggregate({
    result_summary: {
      stage_outcomes: { "quant.sma20": "succeeded", "quant.risk": "blocked" },
      excluded_stages: [{ stage_code: "optional.metrics", rule_version: "1.0.0", reason_code: "not_enabled" }],
      missing_stage_codes: ["quant.factor"],
      degraded_stage_codes: [],
      blocked_stage_codes: ["quant.risk"],
      reason_codes: ["quant_factor_missing"],
      coverage: 0.75,
      quality_status: "degraded",
      risk_gate_decisions: { "quant.risk": "unknown" },
      actionability_status: "blocked"
    }
  }));
  assert.equal(view.resultSummary.coverage, 0.75);
  assert.equal(view.resultSummary.qualityStatus, "degraded");
  assert.deepEqual(view.resultSummary.missingStageCodes, ["quant.factor"]);
  assert.deepEqual(view.resultSummary.blockedStageCodes, ["quant.risk"]);
  assert.deepEqual(view.resultSummary.riskGateDecisions, { "quant.risk": "unknown" });
  assert.equal(view.resultSummary.excludedStages[0].reasonCode, "not_enabled");
});

test("projectRunView 识别 succeeded/partial/failed/cancelled 为终态", () => {
  for (const status of ["succeeded", "partial", "failed", "cancelled"]) {
    const view = projectRunView(aggregate({ run: { ...aggregate().run, status } }));
    assert.equal(view.terminal, true, status);
  }
  for (const status of ["created", "queued", "running", "cancelling"]) {
    const view = projectRunView(aggregate({ run: { ...aggregate().run, status } }));
    assert.equal(view.terminal, false, status);
  }
});

test("projectRunView 拒绝无 run_ref / 未知状态的响应（契约违规 fail-closed）", () => {
  assert.throws(() => projectRunView({ run: { ...aggregate().run, run_ref: "" }, stages: [] }), /run_ref/);
  assert.throws(() => projectRunView({ run: { ...aggregate().run, status: "banana" }, stages: [] }), /状态/);
  assert.throws(() => projectRunView(null), /响应/);
});

test("projectRunView 拒绝跨 Run 的 Stage（身份隔离）", () => {
  const bad = aggregate();
  bad.stages = [{ ...bad.stages[0], run_ref: "another-run" }];
  assert.throws(() => projectRunView(bad), /run_ref/);
});

// ---- projectResultsView ----

const resultsResponse = (results = []) => ({
  schema_version: "1.1.0",
  run_ref: "run-1",
  resource_kind: "authorized_domain_results",
  results
});

const factorItem = {
  schema_version: "1.0.0",
  result_id: "res-1", result_type: "factor", scope: "600519.SH",
  system_as_of: "2026-11-27T08:00:00Z", quality_status: "valid",
  result_status: "available", authorization_ref: "auth-1", payload_schema_version: "1.0.0",
  payload: { indicator_code: "return", metrics: [{ metric_code: "return", value: 0.02, unit: "ratio",
    period: "5d", system_as_of: "2026-11-27T08:00:00Z", quality_status: "valid",
    metric_status: "available", calculation_version: "1.0.0", lower_bound: null, upper_bound: null }] }
};
const riskItem = {
  schema_version: "1.0.0",
  result_id: "res-2", result_type: "risk", scope: "600519.SH",
  system_as_of: "2026-11-27T08:00:00Z", quality_status: "unknown",
  result_status: "rejected", authorization_ref: "auth-2", payload_schema_version: "1.0.0"
};
const strategyOutputResponse = (payload = {}) => ({
  schema_version: "1.1.0", run_ref: "run-1", stage_code: "quant.strategy.evaluate",
  output_type: "quant.strategy_evaluation", output_schema_version: "2.0.0",
  payload: {
    schema_version: "2.0.0", run_ref: "run-1", strategy_ref: "strategy-1", strategy_version: 2,
    security_id: "600519.SH", trade_date: "2026-11-27", system_as_of: "2026-11-27T15:00:00Z",
    status: "matched", rule_results: [{ rule_id: "rule-1", status: "matched", actual: "0.05" }],
    ...payload
  }
});

test("projectResultsView 投影授权领域结果并明确标注非完整报告", () => {
  const view = projectResultsView(resultsResponse([factorItem, riskItem]));
  assert.equal(view.isFullReport, false);
  assert.equal(view.resourceKind, "authorized_domain_results");
  assert.equal(view.runRef, "run-1");
  assert.equal(view.items.length, 2);
  assert.equal(view.items[0].resultType, "factor");
  assert.equal(view.items[0].resultStatus, "available");
  assert.ok(view.items[0].payload);
  assert.equal(view.items[1].resultType, "risk");
  assert.equal(view.items[1].hasPayload, false);
  assert.equal(view.items[1].payload, undefined);
});

test("projectResultsView 拒绝非授权领域结果（resource_kind fail-closed）", () => {
  assert.throws(() => projectResultsView({ ...resultsResponse([]), resource_kind: "full_report" }), /resource_kind/);
  assert.equal(projectResultsView({ ...resultsResponse([]), schema_version: "9.8.7" }).items.length, 0);
  const withoutVersion = resultsResponse([]);
  delete withoutVersion.schema_version;
  assert.equal(projectResultsView(withoutVersion).items.length, 0);
  assert.throws(() => projectResultsView(null), /响应/);
});

test("projectResultsView 拒绝 risk 项携带 payload 与非四种 result_type", () => {
  assert.throws(() => projectResultsView(resultsResponse([{ ...riskItem, payload: {} }])), /risk/);
  assert.throws(() => projectResultsView(resultsResponse([{ ...factorItem, result_type: "news" }])), /result_type/);
});

test("projectResultsView 拒绝 indicator/factor/trend 缺 payload（fail-closed）", () => {
  const { payload, ...withoutPayload } = factorItem;
  assert.throws(() => projectResultsView(resultsResponse([withoutPayload])), /payload/);
});

test("projectResultsView 拒绝 result 身份字段缺失", () => {
  assert.throws(() => projectResultsView(resultsResponse([{ ...factorItem, result_id: "" }])), /result_id/);
  assert.throws(() => projectResultsView(resultsResponse([{ ...factorItem, authorization_ref: "" }])), /authorization_ref/);
});

// ---- buildReportResearchCommand ----

test("buildReportResearchCommand 只提交量化参数，News 由服务端在 Run 创建前准备", () => {
  const command = buildReportResearchCommand({
    symbol: "600519.SH",
    idempotencyKey: "report-abc-1",
    asOfDate: "2026-11-27"
  });
  assert.equal(command.template_ref, "report.research");
  assert.equal(command.template_version, "1.4.1");
  assert.equal(command.schema_version, "1.2.0");
  const stageCodes = Object.keys(command.parameters.stages).sort();
  assert.deepEqual(stageCodes, ["quant.factor", "quant.risk", "quant.sma20", "quant.trend"]);
  assert.equal(command.parameters.stages["news.collect_feeds"], undefined);
  assert.equal(command.parameters.stages["news.prepare_evidence"], undefined);
  assert.equal(command.parameters.stages["quant.sma20"].symbol, "600519.SH");
});

test("buildReportResearchCommand 与量化命令共用校验：非法标的/幂等键/因子都被拒绝", () => {
  assert.throws(() => buildReportResearchCommand({ symbol: "600519", idempotencyKey: "k1" }), /标的格式/);
  assert.throws(() => buildReportResearchCommand({ symbol: "600519.SH", idempotencyKey: "" }), /幂等键/);
  assert.throws(() => buildReportResearchCommand({
    symbol: "600519.SH", idempotencyKey: "k1", factorCodes: ["unsupported"]
  }), /factor_codes/);
});

test("报告模板身份与量化模板身份互不影响", () => {
  assert.notEqual(REPORT_RESEARCH_TEMPLATE.ref, QUANT_RESEARCH_TEMPLATE.ref);
  const quant = buildQuantResearchCommand({ symbol: "600519.SH", idempotencyKey: "k2", asOfDate: "2026-11-27" });
  assert.equal(Object.keys(quant.parameters.stages).length, 4);
  assert.equal(QUANT_RESEARCH_TEMPLATE.version, "1.4.1");
  assert.equal(quant.template_ref, "quant.research");
  assert.equal(quant.template_version, QUANT_RESEARCH_TEMPLATE.version);
});

test("projectStrategyEvaluationView 校验策略 Stage Output 身份和规则明细", () => {
  const view = projectStrategyEvaluationView(strategyOutputResponse());
  assert.equal(view.runRef, "run-1");
  assert.equal(view.strategyRef, "strategy-1");
  assert.equal(view.strategyVersion, 2);
  assert.equal(view.ruleResults[0].actual, "0.05");
});

test("projectStrategyEvaluationView 拒绝损坏的规则明细和未知输出 Schema", () => {
  for (const rule of [null, {}, { rule_id: "rule-1", status: "unknown" },
    { rule_id: "rule-1", status: "matched", actual: 0.05 },
    { rule_id: "rule-1", status: "matched", reason: 7 }]) {
    assert.throws(() => projectStrategyEvaluationView(strategyOutputResponse({ rule_results: [rule] })), /规则结果结构/);
  }
  assert.throws(() => projectStrategyEvaluationView({ ...strategyOutputResponse(), output_schema_version: "1.0.0" }), /结果结构/);
});

// ---- projectTemplateCatalog ----

test("projectTemplateCatalog 回显已注册模板与完整报告可用性", () => {
  const view = projectTemplateCatalog({
    schema_version: "1.0.0",
    templates: [
      { template_ref: "quant.research", template_version: "1.4.1", output_kind: "summary_only" },
      { template_ref: "report.research", template_version: "1.4.1", output_kind: "complete_report" }
    ],
    complete_report_available: true
  });
  assert.equal(view.completeReportAvailable, true);
  assert.equal(view.blocker, "");
  assert.equal(view.templates.length, 2);
  assert.equal(view.templates[1].outputKind, "complete_report");
});

test("projectTemplateCatalog 保留 blocker 供页面解释不可用原因", () => {
  const view = projectTemplateCatalog({
    schema_version: "1.0.0",
    templates: [{ template_ref: "quant.research", template_version: "1.0.0", output_kind: "summary_only" }],
    complete_report_available: false,
    blocker: "complete_report_projector_unavailable"
  });
  assert.equal(view.completeReportAvailable, false);
  assert.equal(view.blocker, "complete_report_projector_unavailable");
});

test("projectTemplateCatalog 不按 schema_version 拒绝有效清单，但继续校验结构", () => {
  assert.equal(projectTemplateCatalog({ schema_version: "2.0.0", templates: [] }).templates.length, 0);
  assert.equal(projectTemplateCatalog({ templates: [] }).templates.length, 0);
  assert.throws(() => projectTemplateCatalog({ schema_version: "1.0.0" }), /templates/);
  assert.throws(() => projectTemplateCatalog({
    schema_version: "1.0.0", templates: [{ template_ref: "", template_version: "1.0.0" }]
  }), /template_ref/);
  assert.throws(() => projectTemplateCatalog(null), /响应/);
});


test("策略评估参数可选；选择时固定提交 strategy_ref 和 strategy_version", () => {
  const command = buildQuantResearchCommand({
    symbol: "600519.SH", idempotencyKey: "strategy-run-1",
    strategyRef: "strategy_demo", strategyVersion: 2
  });
  assert.deepEqual(command.parameters.stages["quant.strategy.evaluate"], {
    strategy_ref: "strategy_demo", strategy_version: 2
  });
  assert.throws(() => buildQuantResearchCommand({
    symbol: "600519.SH", idempotencyKey: "strategy-run-bad", strategyRef: "strategy_demo"
  }), /策略引用和正整数版本/);
});

test("策略评估结果投影保持 Run 身份和 Stage Output 类型", () => {
  const view = projectStrategyEvaluationView({
    schema_version: "1.1.0", run_ref: "run-strategy-1",
    stage_code: "quant.strategy.evaluate", output_type: "quant.strategy_evaluation",
    output_schema_version: "2.0.0",
    payload: {
      schema_version: "2.0.0", run_ref: "run-strategy-1", strategy_ref: "strategy_demo", strategy_version: 2,
      security_id: "600519.SH", trade_date: "2026-12-22",
      system_as_of: "2026-12-22T15:00:00Z", status: "not_evaluable",
      rule_results: [{ rule_id: "r1", status: "not_evaluable", reason: "metric_missing" }]
    }
  });
  assert.equal(view.runRef, "run-strategy-1");
  assert.equal(view.status, "not_evaluable");
  assert.equal(view.ruleResults.length, 1);
});


test("buildFactorResearchCommand 构造单日显式证券池并绑定 15:00 上海决策时点", () => {
  const command = buildFactorResearchCommand({
    idempotencyKey: "factor-single-1",
    factorCode: "momentum_5d",
    groupCount: 3,
    symbols: ["600519.SH", "000001.SZ", "600000.SH"],
    decisionDate: "2026-10-30",
    historyStartDate: "2026-09-01",
    forwardReturnTradingDays: 5,
    adjustmentBasis: "backward_adjusted"
  });
  assert.equal(command.schema_version, "1.1.0");
  assert.equal(command.template_ref, FACTOR_RESEARCH_TEMPLATE.ref);
  assert.equal(command.template_version, FACTOR_RESEARCH_TEMPLATE.version);
  assert.deepEqual(command.input_snapshot_refs, []);
  assert.equal(command.parameters.factor_code, "momentum_5d");
  assert.equal(command.parameters.group_count, 3);
  assert.deepEqual(command.parameters.snapshot_request.universe, {
    kind: "explicit_symbols", symbols: ["000001.SZ", "600000.SH", "600519.SH"]
  });
  assert.equal(command.parameters.snapshot_request.decision_as_of, "2026-10-30T07:00:00Z");
  assert.equal(command.parameters.snapshot_request.research_system_as_of, undefined);
  assert.equal(command.parameters.snapshot_request.required_fields[0], "close");
});

test("buildFactorResearchSeriesCommand 构造有序批量快照并拒绝重复日期", () => {
  const command = buildFactorResearchSeriesCommand({
    idempotencyKey: "factor-series-1",
    factorCode: "momentum_20d",
    groupCount: 5,
    symbols: ["600519.SH", "000001.SZ"],
    decisionDates: ["2026-10-30", "2026-10-29"],
    historyStartDate: "2026-09-01",
    forwardReturnTradingDays: 5,
    adjustmentBasis: "none"
  });
  assert.equal(command.template_ref, FACTOR_RESEARCH_SERIES_TEMPLATE.ref);
  assert.equal(command.template_version, FACTOR_RESEARCH_SERIES_TEMPLATE.version);
  const requests = command.parameters.snapshot_batch_request.requests;
  assert.deepEqual(requests.map(item => item.decision_date), ["2026-10-29", "2026-10-30"]);
  assert.ok(requests.every(item => item.research_system_as_of === undefined));
  assert.throws(() => buildFactorResearchSeriesCommand({
    idempotencyKey: "factor-series-duplicate",
    factorCode: "momentum_20d",
    groupCount: 5,
    symbols: ["600519.SH"],
    decisionDates: ["2026-10-29", "2026-10-29"],
    historyStartDate: "2026-09-01"
  }), /重复/);
});

test("因子研究命令拒绝不支持的证券池、日期、因子和参数范围", () => {
  const base = {
    idempotencyKey: "factor-invalid",
    factorCode: "momentum_5d",
    groupCount: 3,
    symbols: ["600519.SH"],
    decisionDate: "2026-10-30",
    historyStartDate: "2026-09-01"
  };
  assert.throws(() => buildFactorResearchCommand({ ...base, factorCode: "unknown" }), /factor_code/);
  assert.throws(() => buildFactorResearchCommand({ ...base, symbols: ["bad-symbol"] }), /证券代码/);
  assert.throws(() => buildFactorResearchCommand({ ...base, groupCount: 1 }), /分组数/);
  assert.throws(() => buildFactorResearchCommand({ ...base, decisionDate: "2026-02-30" }), /决策日期/);
  assert.throws(() => buildFactorResearchCommand({ ...base, historyStartDate: "2026-11-01" }), /历史起始日期/);
});


test("projectResultsView accepts authorized single-date and series factor research results", () => {
  const view = projectResultsView({
    resource_kind: "authorized_domain_results",
    run_ref: "run-factor-1",
    results: [
      { result_type: "factor_research", result_id: "r-fr", result_status: "completed",
        quality_status: "valid", scope: {}, system_as_of: "2026-12-01",
        authorization_ref: "auth-fr", payload: { factor_code: "momentum_5d" } },
      { result_type: "factor_research_series", result_id: "r-frs", result_status: "completed",
        quality_status: "degraded", scope: {}, system_as_of: "2026-12-01",
        authorization_ref: "auth-frs", payload: { factor_code: "momentum_5d" } }
    ]
  });
  assert.deepEqual(view.items.map(item => item.resultType), ["factor_research", "factor_research_series"]);
  assert.ok(view.items.every(item => item.hasPayload));
});


test("projectDailyBacktestView 接受 1.1.0 预热摘要并校验覆盖证据", () => {
  const payload = {
    schema_version: "1.1.0", run_ref: "run-backtest-warmup",
    strategy_ref: "strategy_0123456789abcdef", strategy_version: 2,
    symbol: "600036.SH", start_date: "2025-01-01", end_date: "2026-12-20",
    system_as_of: "2026-12-21T00:00:00Z", adjustment_basis: "none",
    snapshot_ref: "snapshot-warmup", manifest_fingerprint: "manifest-warmup",
    payload_fingerprint: "payload-warmup", quality_status: "valid",
    sources: [{ source_ref: "eastmoney", provider_interface_version: "1.0.0" }],
    coverage_evidence: {
      calendar_quality_status: "valid", expected_trading_days: 240, requested_limit: 500,
      minimum_required_bars: 1, coverage_basis: "calendar", coverage_sufficient: true, warnings: []
    },
    excluded_bars: [], config: {}, warnings: [],
    warmup: {
      status: "available", start_date: "2025-12-01", end_date: "2025-12-31",
      trading_calendar_ref: "calendar-selection", coverage_trading_calendar_ref: "calendar-coverage",
      calendar_quality_status: "valid", trading_day_count: 20, usable_bar_count: 20,
      excluded_bar_count: 0,
      coverage_evidence: {
        calendar_quality_status: "valid", expected_trading_days: 20, requested_limit: 20,
        minimum_required_bars: 16, coverage_basis: "exchange_calendar",
        coverage_sufficient: true, warnings: []
      },
      warnings: []
    },
    result: {
      daily: [{ trade_date: "2026-01-01", cash: "100000.00", position: 0, close: "10.00", market_value: "0.00", equity: "100000.00" }],
      trades: [], decision_outcomes: [], limitations: [],
      final_equity: "101000.00", realized_net_pnl: "1000.00", final_position: 0
    }
  };
  const response = {
    schema_version: "1.1.0", stage_code: "quant.backtest", output_type: "quant.daily_backtest",
    run_ref: "run-backtest-warmup", output_schema_version: "1.1.0", payload
  };
  const view = projectDailyBacktestView(response);
  assert.equal(view.warmup.status, "available");
  assert.equal(view.warmup.usable_bar_count, 20);
  assert.throws(() => projectDailyBacktestView({
    ...response,
    payload: { ...payload, warmup: { ...payload.warmup, coverage_trading_calendar_ref: "" } }
  }), /预热/);
  assert.throws(() => projectDailyBacktestView({
    ...response,
    payload: { ...payload, schema_version: "1.0.0" }
  }), /结构/);
});
