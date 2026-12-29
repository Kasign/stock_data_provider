// WebUI → Researchflow 主流程的纯函数契约层（SRV-CTR-001）。
//
// 边界（与后端冻结契约一致，不在浏览器侧重构任何领域语义）：
// - 创建命令严格为 create-run-request 1.1.0：schema_version / idempotency_key /
//   template_ref / template_version / input_snapshot_refs / parameters。幂等键只在 body，
//   浏览器不持有也不发送 Idempotency-Key header。
// - quant.research@1.4.1 是单标的研究链；quant.backtest@1.0.1 是独立日线回测链；策略评估可作为研究 Stage；日期/窗口与 factor code
//   以保守默认填充，调用方可显式覆盖，但必须经过本层的范围校验。
// - GetRun 聚合投影 Run/Stage 状态和服务端 Stage 诊断；Attempt 历史通过独立的
//   Owner Session `/runs/{run_ref}/attempts` 端点读取，不混入聚合响应；本层不伪造执行事件。
// - results 是 authorized_domain_results 受限投影，不是完整研究报告；risk 项禁止携带
//   payload。任何违背该边界的响应一律 fail-closed 拒绝。

import { shanghaiDate } from "./shanghai-date.js";

export const QUANT_RESEARCH_TEMPLATE = Object.freeze({
  ref: "quant.research",
  version: "1.4.1",
  schemaVersion: "1.1.0"
});

export const QUANT_BACKTEST_TEMPLATE = Object.freeze({
  ref: "quant.backtest",
  version: "1.0.1",
  schemaVersion: "1.1.0"
});

export const REPORT_RESEARCH_TEMPLATE = Object.freeze({
  ref: "report.research",
  version: "1.4.1",
  schemaVersion: "1.2.0"
});

export const FACTOR_RESEARCH_TEMPLATE = Object.freeze({
  ref: "quant.factor.research",
  version: "1.0.0",
  schemaVersion: "1.1.0"
});

export const FACTOR_RESEARCH_SERIES_TEMPLATE = Object.freeze({
  ref: "quant.factor.research.series",
  version: "1.0.0",
  schemaVersion: "1.1.0"
});

export const DEFAULT_FACTOR_CODE = "momentum_5d";

const FACTOR_CODES = new Set(["ma20_distance", "momentum_5d", "momentum_20d"]);
const SYMBOL_PATTERN = /^[0-9]{6}\.(SH|SZ|BJ)$/;
const DATE_PATTERN = /^\d{4}-\d{2}-\d{2}$/;
const RUN_STATUSES = new Set([
  "created", "queued", "running", "cancelling", "succeeded", "partial", "failed", "cancelled"
]);
const TERMINAL_RUN_STATUSES = new Set(["succeeded", "partial", "failed", "cancelled"]);
const STAGE_STATUSES = new Set([
  "pending", "ready", "running", "retry_wait", "succeeded", "degraded",
  "skipped", "failed", "timed_out", "cancelled", "blocked"
]);
const RESULT_TYPES = new Set(["indicator", "factor", "trend", "risk", "factor_research", "factor_research_series"]);
const STRATEGY_RULE_STATUSES = new Set(["matched", "not_matched", "not_evaluable"]);
const PAYLOAD_RESULT_TYPES = new Set(["indicator", "factor", "trend", "factor_research", "factor_research_series"]);
const MIN_IDEMPOTENCY_KEY_LENGTH = 1;
const MAX_IDEMPOTENCY_KEY_LENGTH = 128;

function fail(message) {
  const error = new Error(message);
  error.responseContractError = true;
  return error;
}

function shiftDate(dateStr, days) {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateStr);
  if (!match) throw fail("日期格式无效");
  const utc = Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3]));
  const shifted = new Date(utc + days * 86400000);
  return shifted.toISOString().slice(0, 10);
}

// 从 asOfDate 推导四 Stage 的保守默认窗口。所有日期均为 YYYY-MM-DD，
// 窗口上界不晚于 asOfDate；risk 的 trade_date 取 asOfDate 当日（由 Stage 侧 PIT 门禁裁决可用性）。
function defaultWindow(asOfDate) {
  const end = asOfDate;
  return {
    smaStartDate: shiftDate(end, -59),
    smaEndDate: end,
    smaLimit: 20,
    factorStartDate: shiftDate(end, -59),
    factorEndDate: end,
    factorLimit: 6,
    trendStartDate: shiftDate(end, -119),
    trendEndDate: end,
    trendLimit: 61,
    riskTradeDate: end
  };
}

function validateWindow(window) {
  const dateFields = [
    "smaStartDate", "smaEndDate", "factorStartDate", "factorEndDate",
    "trendStartDate", "trendEndDate", "riskTradeDate"
  ];
  for (const field of dateFields) {
    if (window[field] !== undefined && !DATE_PATTERN.test(window[field])) {
      throw fail("日期格式无效：" + field);
    }
  }
  const numericFields = [
    ["smaLimit", 20, "sma20"],
    ["factorLimit", 6, "factor"],
    ["trendLimit", 61, "trend"]
  ];
  for (const [field, min, label] of numericFields) {
    if (window[field] !== undefined) {
      if (!Number.isInteger(window[field]) || window[field] < min || window[field] > 1000) {
        throw fail(label + " 的 limit 超出允许范围");
      }
    }
  }
}

/**
 * 构造量化四阶段的参数子树。quant.research 与 report.research 共用同一份
 * 约束（report 模板直接 $ref 复用这些 $defs），因此只实现一次。
 */
function buildQuantStageParameters({ symbol, factorCodes = [DEFAULT_FACTOR_CODE], asOfDate, window = {}, strategyRef, strategyVersion }) {
  if (typeof symbol !== "string" || !SYMBOL_PATTERN.test(symbol)) {
    throw fail("标的格式无效，需为六位代码加 .SH/.SZ/.BJ 后缀");
  }
  if (!Array.isArray(factorCodes) || factorCodes.some(code => !FACTOR_CODES.has(code)) ||
      new Set(factorCodes).size !== factorCodes.length) {
    throw fail("factor_codes 不受支持或包含重复指标");
  }
  const normalizedFactorCodes = [...factorCodes].sort();

  let baseDate = asOfDate;
  if (baseDate === undefined) {
    // 无基准日期时取上海日历日（不是 UTC 当天，UTC 会在凌晨差一天）。
    // 调用方（主流程）应传入后端"最近交易日"；此处仅为兜底，非交易日仍可能被 PIT 门禁拒绝。
    baseDate = shanghaiDate();
  }
  if (!DATE_PATTERN.test(baseDate)) throw fail("日期格式无效：asOfDate");

  const w = { ...defaultWindow(baseDate), ...window };
  validateWindow(w);

  const stages = {
    "quant.sma20": {
      symbol,
      start_date: w.smaStartDate,
      end_date: w.smaEndDate,
      limit: w.smaLimit
    },
    "quant.factor": {
      factor_codes: normalizedFactorCodes,
      symbol,
      start_date: w.factorStartDate,
      end_date: w.factorEndDate,
      limit: w.factorLimit
    },
    "quant.trend": {
      symbol,
      start_date: w.trendStartDate,
      end_date: w.trendEndDate,
      limit: w.trendLimit
    },
    "quant.risk": {
      symbol,
      trade_date: w.riskTradeDate
    }
  };
  if (strategyRef !== undefined || strategyVersion !== undefined) {
    const ref = typeof strategyRef === "string" ? strategyRef.trim() : "";
    if (!ref || !Number.isSafeInteger(strategyVersion) || strategyVersion < 1) {
      throw fail("策略引用和正整数版本必须同时提供");
    }
    stages["quant.strategy.evaluate"] = { strategy_ref: ref, strategy_version: strategyVersion };
  }
  return stages;
}

// 两个模板共享同一套 CreateRun 命令外壳，只有模板身份与额外 Stage 不同。
function buildResearchCommand(template, input = {}, extraStages = {}) {
  const { idempotencyKey } = input;
  if (typeof idempotencyKey !== "string") throw fail("幂等键必须是字符串");
  const key = idempotencyKey.trim();
  if (key.length < MIN_IDEMPOTENCY_KEY_LENGTH || key.length > MAX_IDEMPOTENCY_KEY_LENGTH) {
    throw fail("幂等键长度必须为 1–128");
  }
  const quantStages = buildQuantStageParameters(input);
  return {
    schema_version: template.schemaVersion,
    idempotency_key: key,
    template_ref: template.ref,
    template_version: template.version,
    input_snapshot_refs: [],
    parameters: { stages: { ...extraStages, ...quantStages } }
  };
}

/**
 * 构造 quant.research 单标的 CreateRun 命令（create-run-request 1.1.0）；可选传入精确策略版本。
 * @param {object} input
 * @param {string} input.symbol 六位代码.交易所后缀，如 600519.SH
 * @param {string} input.idempotencyKey 幂等键（只进 body）
 * @param {string[]} [input.factorCodes] 因子指标集合，默认 [momentum_5d]
 * @param {string} [input.asOfDate] 推导默认窗口的基准交易日 YYYY-MM-DD
 * @param {object} [input.window] 显式窗口（各字段经过范围校验）
 * @returns {object} CreateRun 命令对象
 */
export function buildQuantResearchCommand(input = {}) {
  return buildResearchCommand(QUANT_RESEARCH_TEMPLATE, input);
}

/**
 * 构造单日横截面因子研究命令。只接受 Data 当前支持的 explicit_symbols，
 * Run.SystemAsOf 由服务端冻结，不从浏览器参数提交。
 */
export function buildFactorResearchCommand(input = {}) {
  return buildFactorResearchRunCommand(FACTOR_RESEARCH_TEMPLATE, input, false);
}

/** 构造多日期横截面因子研究命令，批量决策日共享同一证券池和 Run PIT 截止点。 */
export function buildFactorResearchSeriesCommand(input = {}) {
  return buildFactorResearchRunCommand(FACTOR_RESEARCH_SERIES_TEMPLATE, input, true);
}

function buildFactorResearchRunCommand(template, input, series) {
  const key = typeof input.idempotencyKey === "string" ? input.idempotencyKey.trim() : "";
  if (!key || key.length > MAX_IDEMPOTENCY_KEY_LENGTH) throw fail("幂等键长度必须为 1–128");
  const factorCode = typeof input.factorCode === "string" ? input.factorCode.trim() : "";
  if (!FACTOR_CODES.has(factorCode)) throw fail("factor_code 不受支持");
  const groupCount = input.groupCount;
  if (!Number.isInteger(groupCount) || groupCount < 2 || groupCount > 20) {
    throw fail("分组数必须在 2–20 之间");
  }
  if (!Array.isArray(input.symbols) || input.symbols.length === 0) {
    throw fail("至少需要一个显式证券代码");
  }
  const symbols = input.symbols.map(value => String(value || "").trim().toUpperCase());
  if (symbols.some(symbol => !SYMBOL_PATTERN.test(symbol))) throw fail("证券代码格式无效");
  symbols.sort();
  if (new Set(symbols).size !== symbols.length) throw fail("证券池包含重复代码");
  const historyStartDate = String(input.historyStartDate || "");
  const validDate = value => {
    if (!DATE_PATTERN.test(value)) return false;
    const date = new Date(value + "T00:00:00Z");
    return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
  };
  if (!validDate(historyStartDate)) throw fail("历史起始日期无效");
  const forwardReturnTradingDays = input.forwardReturnTradingDays ?? 5;
  if (!Number.isInteger(forwardReturnTradingDays) || forwardReturnTradingDays < 1) {
    throw fail("未来收益交易日数必须为正整数");
  }
  const adjustmentBasis = String(input.adjustmentBasis || "backward_adjusted");
  if (!["none", "forward_adjusted", "backward_adjusted", "total_return_adjusted"].includes(adjustmentBasis)) {
    throw fail("复权口径不受支持");
  }
  const dates = series
    ? (Array.isArray(input.decisionDates) ? input.decisionDates : [])
    : [input.decisionDate];
  if (series && dates.length < 2) throw fail("多日期研究至少需要两个决策日");
  const normalizedDates = dates.map(value => String(value || "").trim());
  if (normalizedDates.some(value => !validDate(value))) throw fail("决策日期格式无效");
  normalizedDates.sort();
  if (new Set(normalizedDates).size !== normalizedDates.length) throw fail("决策日期包含重复值");
  if (normalizedDates.some(value => value <= historyStartDate)) throw fail("历史起始日期必须早于所有决策日期");

  const snapshotRequest = decisionDate => ({
    universe: { kind: "explicit_symbols", symbols },
    decision_date: decisionDate,
    // 15:00 Asia/Shanghai，换算为 07:00 UTC；研究截止点由 Run.SystemAsOf 注入。
    decision_as_of: decisionDate + "T07:00:00Z",
    history_start_date: historyStartDate,
    forward_return_trading_days: forwardReturnTradingDays,
    feature_adjustment_basis: adjustmentBasis,
    outcome_adjustment_basis: adjustmentBasis,
    required_fields: ["close"]
  });
  return {
    schema_version: template.schemaVersion,
    idempotency_key: key,
    template_ref: template.ref,
    template_version: template.version,
    input_snapshot_refs: [],
    parameters: {
      factor_code: factorCode,
      group_count: groupCount,
      ...(series
        ? { snapshot_batch_request: { requests: normalizedDates.map(snapshotRequest) } }
        : { snapshot_request: snapshotRequest(normalizedDates[0]) })
    }
  };
}

/**
 * 构造 report.research 单标的 CreateRun 命令：只提交量化四阶段参数。
 * News Feed 查询和主动 Search 由 Server 在 CreateRun 前准备并冻结，浏览器不构造 News Stage 输入。
 * @param {object} input 与 buildQuantResearchCommand 相同
 * @returns {object} CreateRun 命令对象
 */
export function buildReportResearchCommand(input = {}) {
  return buildResearchCommand(REPORT_RESEARCH_TEMPLATE, input);
}

/**
 * 把 GetRun 聚合响应投影为页面状态视图。只含 Run/Stage 状态，
 * 不含事件/Attempt 字段，也不伪造任何执行明细。
 */

/** 构造单证券日线回测 CreateRun 命令；成本假设必须显式提交，不在浏览器补默认值。 */
export function buildQuantBacktestCommand(input = {}) {
  const key = typeof input.idempotencyKey === "string" ? input.idempotencyKey.trim() : "";
  if (!key || key.length > MAX_IDEMPOTENCY_KEY_LENGTH) throw fail("幂等键长度必须为 1–128");
  const symbol = typeof input.symbol === "string" ? input.symbol.trim().toUpperCase() : "";
  if (!SYMBOL_PATTERN.test(symbol)) throw fail("标的格式无效，需为六位代码加 .SH/.SZ/.BJ 后缀");
  const startDate = String(input.startDate || "");
  const endDate = String(input.endDate || "");
  const validDate = value => {
    if (!DATE_PATTERN.test(value)) return false;
    const date = new Date(value + "T00:00:00Z");
    return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
  };
  if (!validDate(startDate) || !validDate(endDate) || startDate > endDate) {
    throw fail("回测开始和结束日期无效");
  }
  if (!Number.isInteger(input.limit) || input.limit < 1 || input.limit > 1000) {
    throw fail("回测日线数量必须在 1–1000 之间");
  }
  const strategyRef = typeof input.strategyRef === "string" ? input.strategyRef.trim() : "";
  const strategyVersion = input.strategyVersion;
  if (!strategyRef || !Number.isSafeInteger(strategyVersion) || strategyVersion < 1) {
    throw fail("必须选择一个固定策略版本");
  }
  const config = input.config;
  const decimal = /^(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$/;
  const money = /^(?:0|[1-9][0-9]*)(?:\.[0-9]{1,2})?$/;
  if (!config || typeof config !== "object" || Array.isArray(config) ||
      typeof config.initialCash !== "string" || !/^[1-9][0-9]*(?:\.[0-9]{1,2})?$/.test(config.initialCash) ||
      !Number.isSafeInteger(config.tradeUnit) || config.tradeUnit < 1 || config.tradeUnit > 1000000 ||
      !["buyFeeRate", "sellFeeRate", "sellTaxRate", "slippageRate"].every(key =>
        typeof config[key] === "string" && decimal.test(config[key])) ||
      typeof config.minimumFee !== "string" || !money.test(config.minimumFee)) {
    throw fail("资金、交易单位、手续费、税费和滑点配置无效");
  }
  return {
    schema_version: QUANT_BACKTEST_TEMPLATE.schemaVersion,
    idempotency_key: key,
    template_ref: QUANT_BACKTEST_TEMPLATE.ref,
    template_version: QUANT_BACKTEST_TEMPLATE.version,
    input_snapshot_refs: [],
    parameters: {
      symbol, start_date: startDate, end_date: endDate, limit: input.limit,
      strategy_ref: strategyRef, strategy_version: strategyVersion,
      config: {
        initial_cash: config.initialCash, trade_unit: config.tradeUnit,
        buy_fee_rate: config.buyFeeRate, sell_fee_rate: config.sellFeeRate,
        sell_tax_rate: config.sellTaxRate, slippage_rate: config.slippageRate,
        minimum_fee: config.minimumFee
      }
    }
  };
}

export function projectDailyBacktestView(response) {
  if (!response || typeof response !== "object" || Array.isArray(response) ||
      response.schema_version !== "1.1.0" || response.stage_code !== "quant.backtest" ||
      response.output_type !== "quant.daily_backtest" ||
      typeof response.run_ref !== "string" || !response.run_ref.trim() ||
      !["1.0.0", "1.1.0"].includes(response.output_schema_version)) {
    throw fail("日线回测 Stage Output 响应身份无效");
  }
  const payload = response.payload;
  if (!payload || typeof payload !== "object" || Array.isArray(payload) ||
      payload.schema_version !== response.output_schema_version || payload.run_ref !== response.run_ref ||
      typeof payload.strategy_ref !== "string" || !payload.strategy_ref ||
      !Number.isSafeInteger(payload.strategy_version) || payload.strategy_version < 1 ||
      typeof payload.symbol !== "string" || !SYMBOL_PATTERN.test(payload.symbol) ||
      typeof payload.start_date !== "string" || !DATE_PATTERN.test(payload.start_date) ||
      typeof payload.end_date !== "string" || !DATE_PATTERN.test(payload.end_date) ||
      typeof payload.system_as_of !== "string" || !Number.isFinite(Date.parse(payload.system_as_of)) ||
      payload.adjustment_basis !== "none" ||
      typeof payload.snapshot_ref !== "string" || !payload.snapshot_ref ||
      typeof payload.manifest_fingerprint !== "string" || !payload.manifest_fingerprint ||
      typeof payload.payload_fingerprint !== "string" || !payload.payload_fingerprint ||
      !["valid", "degraded"].includes(payload.quality_status) ||
      !Array.isArray(payload.warnings) || !Array.isArray(payload.sources) || payload.sources.length < 1 ||
      !payload.sources.every(source => source && typeof source.source_ref === "string" && source.source_ref &&
        (source.provider_interface_version === undefined || typeof source.provider_interface_version === "string")) ||
      !payload.coverage_evidence || typeof payload.coverage_evidence !== "object" || Array.isArray(payload.coverage_evidence) ||
      typeof payload.coverage_evidence.coverage_basis !== "string" ||
      !Number.isSafeInteger(payload.coverage_evidence.expected_trading_days) ||
      !Number.isSafeInteger(payload.coverage_evidence.requested_limit) ||
      !Number.isSafeInteger(payload.coverage_evidence.minimum_required_bars) ||
      typeof payload.coverage_evidence.coverage_sufficient !== "boolean" ||
      !Array.isArray(payload.coverage_evidence.warnings) || !Array.isArray(payload.excluded_bars) ||
      !payload.config || typeof payload.config !== "object" || Array.isArray(payload.config) ||
      !payload.result || !Array.isArray(payload.result.daily) || payload.result.daily.length < 1 ||
      !payload.result.daily[0] || typeof payload.result.daily[0].trade_date !== "string" ||
      !DATE_PATTERN.test(payload.result.daily[0].trade_date) ||
      !Array.isArray(payload.result.trades) || !Array.isArray(payload.result.decision_outcomes) ||
      !Array.isArray(payload.result.limitations) ||
      typeof payload.result.final_equity !== "string" ||
      typeof payload.result.realized_net_pnl !== "string" ||
      !Number.isSafeInteger(payload.result.final_position) ||
      payload.start_date > payload.end_date) {
    throw fail("日线回测结果结构无效");
  }

  let warmup = null;
  if (response.output_schema_version === "1.1.0") {
    const value = payload.warmup;
    const qualityStates = new Set(["valid", "degraded", "stale", "invalid", "unknown"]);
    const validCount = count => Number.isSafeInteger(count) && count >= 0 && count <= 20;
    const coverage = value?.coverage_evidence;
    if (!value || typeof value !== "object" || Array.isArray(value) ||
        !["unavailable", "insufficient", "degraded", "available"].includes(value.status) ||
        !qualityStates.has(value.calendar_quality_status) ||
        !validCount(value.trading_day_count) || !validCount(value.usable_bar_count) ||
        !validCount(value.excluded_bar_count) ||
        value.usable_bar_count > value.trading_day_count ||
        value.excluded_bar_count > value.trading_day_count ||
        !Array.isArray(value.warnings) ||
        !coverage || typeof coverage !== "object" || Array.isArray(coverage) ||
        !qualityStates.has(coverage.calendar_quality_status) ||
        !Number.isSafeInteger(coverage.expected_trading_days) || coverage.expected_trading_days < 0 ||
        !Number.isSafeInteger(coverage.requested_limit) || coverage.requested_limit < 0 ||
        !Number.isSafeInteger(coverage.minimum_required_bars) || coverage.minimum_required_bars < 0 ||
        typeof coverage.coverage_basis !== "string" ||
        typeof coverage.coverage_sufficient !== "boolean" ||
        !Array.isArray(coverage.warnings)) {
      throw fail("日线回测预热摘要结构无效");
    }
    if (value.status === "unavailable") {
      if (value.trading_day_count !== 0 || value.usable_bar_count !== 0 ||
          value.excluded_bar_count !== 0 || value.start_date || value.end_date ||
          value.trading_calendar_ref || value.coverage_trading_calendar_ref) {
        throw fail("不可用预热摘要不应包含日期或行情引用");
      }
    } else if (typeof value.start_date !== "string" || !DATE_PATTERN.test(value.start_date) ||
        typeof value.end_date !== "string" || !DATE_PATTERN.test(value.end_date) ||
        value.start_date > value.end_date ||
        value.end_date >= payload.result.daily[0].trade_date ||
        typeof value.trading_calendar_ref !== "string" || !value.trading_calendar_ref ||
        (value.usable_bar_count > 0 &&
          (typeof value.coverage_trading_calendar_ref !== "string" || !value.coverage_trading_calendar_ref))) {
      throw fail("日线回测预热日期或日历引用无效");
    }
    if (value.status === "available" &&
        (value.trading_day_count !== 20 || value.usable_bar_count !== 20 ||
          value.excluded_bar_count !== 0 || !coverage.coverage_sufficient ||
          coverage.calendar_quality_status !== "valid" ||
          coverage.expected_trading_days !== 20 || coverage.requested_limit !== 20 ||
          coverage.minimum_required_bars < 1 || coverage.minimum_required_bars > 20 || !coverage.coverage_basis ||
          value.calendar_quality_status !== "valid" ||
          typeof value.coverage_trading_calendar_ref !== "string" || !value.coverage_trading_calendar_ref)) {
      throw fail("完整预热摘要的覆盖证据不完整");
    }
    if (payload.quality_status === "valid" && value.status !== "available") {
      throw fail("有效回测结果必须具有完整预热证据");
    }
    warmup = value;
  }

  return {
    runRef: payload.run_ref, strategyRef: payload.strategy_ref, strategyVersion: payload.strategy_version,
    symbol: payload.symbol, startDate: payload.start_date, endDate: payload.end_date,
    qualityStatus: payload.quality_status, snapshotRef: payload.snapshot_ref,
    manifestFingerprint: payload.manifest_fingerprint, payloadFingerprint: payload.payload_fingerprint,
    sources: payload.sources, coverageEvidence: payload.coverage_evidence,
    excludedBars: payload.excluded_bars, result: payload.result, warnings: payload.warnings, warmup
  };
}

export function projectRunView(aggregate) {
  if (!aggregate || typeof aggregate !== "object" || Array.isArray(aggregate)) {
    throw fail("Run 聚合响应无效");
  }
  const run = aggregate.run;
  if (!run || typeof run !== "object" || typeof run.run_ref !== "string" || !run.run_ref.trim()) {
    throw fail("Run 聚合响应缺少有效 run_ref");
  }
  if (!RUN_STATUSES.has(run.status)) throw fail("Run 状态不受支持");
  if (!Array.isArray(aggregate.stages)) throw fail("Run 聚合响应缺少 stages");

  const stages = aggregate.stages.map((stage) => {
    if (!stage || typeof stage !== "object") throw fail("Stage 结构无效");
    if (stage.run_ref !== run.run_ref) throw fail("Stage 的 run_ref 与 Run 不一致");
    if (!STAGE_STATUSES.has(stage.status)) throw fail("Stage 状态不受支持");
    const reasonCodes = Array.isArray(stage.reason_codes) ? stage.reason_codes : [];
    const diagnosticRefs = Array.isArray(stage.diagnostic_refs) ? stage.diagnostic_refs : [];
    return {
      stageRef: stage.stage_ref,
      stageCode: stage.stage_code,
      status: stage.status,
      outputRef: typeof stage.output_ref === "string" ? stage.output_ref : null,
      reasonCodes,
      required: stage.required === true,
      diagnosticRefs,
      createdAt: typeof stage.created_at === "string" ? stage.created_at : null,
      startedAt: typeof stage.started_at === "string" ? stage.started_at : null,
      finishedAt: typeof stage.finished_at === "string" ? stage.finished_at : null
    };
  });

  const summary = aggregate.result_summary;
  let resultSummary = null;
  if (summary !== null && summary !== undefined) {
    if (typeof summary !== "object" || Array.isArray(summary) ||
        !Number.isFinite(summary.coverage) || summary.coverage < 0 || summary.coverage > 1 ||
        typeof summary.quality_status !== "string" ||
        typeof summary.actionability_status !== "string" ||
        !summary.stage_outcomes || typeof summary.stage_outcomes !== "object" || Array.isArray(summary.stage_outcomes)) {
      throw fail("Run result_summary 结构无效");
    }
    const stringArray = (value, label) => {
      if (!Array.isArray(value) || value.some(item => typeof item !== "string" || !item.trim())) {
        throw fail("Run result_summary." + label + " 必须是字符串数组");
      }
      return value.slice();
    };
    if (!["not_evaluated", "blocked", "actionable"].includes(summary.actionability_status)) {
      throw fail("Run result_summary.actionability_status 不受支持");
    }
    const excludedStages = summary.excluded_stages;
    if (!Array.isArray(excludedStages) || excludedStages.some(item =>
      !item || typeof item !== "object" || !item.stage_code || !item.rule_version || !item.reason_code)) {
      throw fail("Run result_summary.excluded_stages 结构无效");
    }
    const stageOutcomes = { ...summary.stage_outcomes };
    for (const status of Object.values(stageOutcomes)) {
      if (!STAGE_STATUSES.has(status)) throw fail("Run result_summary.stage_outcomes 含未知状态");
    }
    const riskGateDecisions = summary.risk_gate_decisions;
    if (!riskGateDecisions || typeof riskGateDecisions !== "object" || Array.isArray(riskGateDecisions) ||
        Object.values(riskGateDecisions).some(value => !["pass", "reject", "unknown"].includes(value))) {
      throw fail("Run result_summary.risk_gate_decisions 结构无效");
    }
    resultSummary = {
      stageOutcomes,
      excludedStages: excludedStages.map(item => ({
        stageCode: item.stage_code, ruleVersion: item.rule_version, reasonCode: item.reason_code
      })),
      missingStageCodes: stringArray(summary.missing_stage_codes, "missing_stage_codes"),
      degradedStageCodes: stringArray(summary.degraded_stage_codes, "degraded_stage_codes"),
      blockedStageCodes: stringArray(summary.blocked_stage_codes, "blocked_stage_codes"),
      reasonCodes: stringArray(summary.reason_codes, "reason_codes"),
      coverage: summary.coverage,
      qualityStatus: summary.quality_status,
      riskGateDecisions: { ...riskGateDecisions },
      actionabilityStatus: summary.actionability_status
    };
  }

  return {
    runRef: run.run_ref,
    status: run.status,
    terminal: TERMINAL_RUN_STATUSES.has(run.status),
    templateRef: run.template_ref,
    templateVersion: run.template_version,
    systemAsOf: typeof run.system_as_of === "string" ? run.system_as_of : null,
    createdAt: typeof run.created_at === "string" ? run.created_at : null,
    startedAt: typeof run.started_at === "string" ? run.started_at : null,
    finishedAt: typeof run.finished_at === "string" ? run.finished_at : null,
    inputSnapshotRefs: Array.isArray(run.input_snapshot_refs) ? run.input_snapshot_refs : [],
    resultSummaryRef: typeof run.result_summary_ref === "string" ? run.result_summary_ref : null,
    resultSummary,
    stages
  };
}

/**
 * 把 results 响应投影为降级结果视图。校验 resource_kind 与实际数据结构，
 * schema_version 仅作服务端元数据，不作为 WebUI 接收门槛。
 * risk 项禁止携带 payload，indicator/factor/trend 必须有 payload。
 */
export function projectResultsView(response) {
  if (!response || typeof response !== "object" || Array.isArray(response)) {
    throw fail("结果读取响应无效");
  }
  if (response.resource_kind !== "authorized_domain_results") {
    throw fail("结果读取响应 resource_kind 必须是 authorized_domain_results");
  }
  if (typeof response.run_ref !== "string" || !response.run_ref.trim()) throw fail("结果读取响应缺少 run_ref");
  if (!Array.isArray(response.results)) throw fail("结果读取响应缺少 results");

  const items = response.results.map((item) => {
    if (!item || typeof item !== "object") throw fail("结果项结构无效");
    if (!RESULT_TYPES.has(item.result_type)) throw fail("result_type 不受支持");
    if (typeof item.result_id !== "string" || !item.result_id) throw fail("结果项缺少 result_id");
    if (typeof item.authorization_ref !== "string" || !item.authorization_ref) {
      throw fail("结果项缺少 authorization_ref");
    }
    const hasPayload = Object.prototype.hasOwnProperty.call(item, "payload") && item.payload != null;
    if (item.result_type === "risk") {
      if (hasPayload) throw fail("risk 结果项禁止携带 payload");
      return {
        resultType: item.result_type,
        resultId: item.result_id,
        resultStatus: item.result_status,
        qualityStatus: item.quality_status,
        scope: item.scope,
        systemAsOf: item.system_as_of,
        authorizationRef: item.authorization_ref,
        hasPayload: false,
        payload: undefined
      };
    }
    if (!hasPayload) throw fail("因子研究结果项缺少 payload");
    return {
      resultType: item.result_type,
      resultId: item.result_id,
      resultStatus: item.result_status,
      qualityStatus: item.quality_status,
      scope: item.scope,
      systemAsOf: item.system_as_of,
      authorizationRef: item.authorization_ref,
      hasPayload: true,
      payload: item.payload
    };
  });

  return {
    isFullReport: false,
    resourceKind: response.resource_kind,
    runRef: response.run_ref,
    items
  };
}

/**
 * 投影服务端模板清单：只回显本进程真实注册的模板与完整报告可用性。
 * 校验清单结构和模板身份；不依赖 schema_version 判断服务端是否可用。
 */
export function projectTemplateCatalog(response) {
  if (!response || typeof response !== "object" || Array.isArray(response)) {
    throw fail("模板清单响应无效");
  }
  if (!Array.isArray(response.templates)) throw fail("模板清单缺少 templates");
  const templates = response.templates.map((item) => {
    if (!item || typeof item !== "object") throw fail("模板条目无效");
    if (typeof item.template_ref !== "string" || !item.template_ref.trim()) {
      throw fail("模板条目缺少 template_ref");
    }
    if (typeof item.template_version !== "string" || !item.template_version.trim()) {
      throw fail("模板条目缺少 template_version");
    }
    return {
      templateRef: item.template_ref,
      templateVersion: item.template_version,
      outputKind: typeof item.output_kind === "string" ? item.output_kind : ""
    };
  });
  return {
    templates,
    completeReportAvailable: response.complete_report_available === true,
    blocker: typeof response.blocker === "string" ? response.blocker : ""
  };
}


// 读取策略 Stage Output 后的最小页面投影。结果正文来自 Researchflow 持久化 Output，
// 不把策略评估包装成 Quant Result，也不从浏览器重新计算规则。
export function projectStrategyEvaluationView(response) {
  if (!response || typeof response !== "object" || Array.isArray(response) ||
      response.schema_version !== "1.1.0" || response.stage_code !== "quant.strategy.evaluate" ||
      response.output_type !== "quant.strategy_evaluation" ||
      typeof response.run_ref !== "string" || !response.run_ref.trim()) {
    throw fail("策略评估 Stage Output 响应身份无效");
  }
  const payload = response.payload;
  if (!payload || typeof payload !== "object" || Array.isArray(payload) ||
      response.output_schema_version !== "2.0.0" ||
      payload.schema_version !== "2.0.0" || payload.run_ref !== response.run_ref ||
      !["matched", "not_matched", "not_evaluable"].includes(payload.status) ||
      typeof payload.strategy_ref !== "string" || !payload.strategy_ref ||
      !Number.isSafeInteger(payload.strategy_version) || payload.strategy_version < 1 ||
      typeof payload.security_id !== "string" || typeof payload.trade_date !== "string" ||
      typeof payload.system_as_of !== "string" || !Array.isArray(payload.rule_results)) {
    throw fail("策略评估结果结构无效");
  }
  // 逐条校验规则结果，防止 null 或字段类型错误在页面渲染时触发异常。
  const validRuleResults = payload.rule_results.every((rule) =>
    rule && typeof rule === "object" && !Array.isArray(rule) &&
    typeof rule.rule_id === "string" && rule.rule_id.length > 0 &&
    STRATEGY_RULE_STATUSES.has(rule.status) &&
    (rule.reason === undefined || typeof rule.reason === "string") &&
    (rule.actual === undefined || typeof rule.actual === "string") &&
    (rule.result_id === undefined || typeof rule.result_id === "string") &&
    (rule.result_type === undefined || typeof rule.result_type === "string")
  );
  if (!validRuleResults) throw fail("策略评估规则结果结构无效");
  return {
    runRef: response.run_ref,
    strategyRef: payload.strategy_ref,
    strategyVersion: payload.strategy_version,
    securityId: payload.security_id || "",
    tradeDate: payload.trade_date || "",
    systemAsOf: payload.system_as_of || "",
    status: payload.status,
    ruleResults: payload.rule_results
  };
}
