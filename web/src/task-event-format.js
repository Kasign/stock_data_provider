const TASK_EVENT_STATUS_LABELS = Object.freeze({
  succeeded: "已完成", success: "已完成", completed: "已完成",
  failed: "失败", error: "异常", blocked: "已阻断", rejected: "已拒绝",
  degraded: "已降级", partial: "部分完成", running: "运行中", started: "已启动",
  "in-progress": "运行中", in_progress: "运行中", processing: "处理中",
  queued: "排队中", pending: "等待中", skipped: "已跳过",
  unknown: "状态未报告", other: "其他状态"
});

export function taskEventStatusKey(status) {
  const normalized = String(status || "").trim().toLowerCase().replace(/[^a-z0-9_-]+/g, "-");
  return Object.prototype.hasOwnProperty.call(TASK_EVENT_STATUS_LABELS, normalized)
    ? normalized
    : normalized ? "other" : "unknown";
}

export function taskEventStatusLabel(status, statusKey = taskEventStatusKey(status)) {
  return statusKey === "other" ? String(status) : TASK_EVENT_STATUS_LABELS[statusKey];
}

export function taskEventStatusTone(statusKey) {
  if (["succeeded", "success", "completed"].includes(statusKey)) return "is-local";
  if (["failed", "error", "blocked", "rejected"].includes(statusKey)) return "is-error";
  if (["degraded", "partial"].includes(statusKey)) return "is-warning";
  return "is-readonly";
}


// Stage Code 只是展示映射；未登记的业务码原样回显，避免把未知阶段伪装成已知阶段。
const STAGE_DISPLAY_NAMES = Object.freeze({
  "quant.sma20": "SMA20 均线",
  "quant.factor": "因子计算",
  "quant.trend": "趋势判断",
  "quant.risk": "风险决策",
  "news.collect_feeds": "新闻采集",
  "news.search": "新闻检索"
});

export function taskEventStageLabel(stageCode) {
  const code = String(stageCode ?? "").trim();
  if (!code) return "";
  return STAGE_DISPLAY_NAMES[code] || code;
}

// 研究流的 Stage 投影只给 reason_codes；旧 Analysis 事件给 error_code。
// 两者都按"每个步骤自己的原因"呈现，不在此处做跨步骤聚合。
export function taskEventReasonCodes(event) {
  if (!event || typeof event !== "object") return [];
  const codes = [];
  if (Array.isArray(event.reason_codes)) {
    for (const code of event.reason_codes) {
      const value = String(code ?? "").trim();
      if (value && !codes.includes(value)) codes.push(value);
    }
  }
  if (typeof event.error_code === "string") {
    const value = event.error_code.trim();
    if (value && !codes.includes(value)) codes.push(value);
  }
  return codes;
}

const DIAGNOSTIC_FIELD_LABELS = Object.freeze({
  symbol: "证券",
  start_date: "开始日期",
  end_date: "结束日期",
  trade_date: "交易日期",
  factor_code: "因子",
  limit: "请求样本数",
  system_as_of: "SystemAsOf",
  pit_evidence_available: "PIT 证据",
  snapshot_quality: "快照质量",
  calendar_quality: "交易日历质量",
  coverage_sufficient: "Data 覆盖检查",
  observed_bars: "实际样本数",
  minimum_required_bars: "最低样本数",
  expected_trading_days: "预期交易日数",
  requested_limit: "请求样本上限",
  expected_sample_bars: "预期样本数",
  actual_coverage: "实际覆盖率",
  minimum_coverage: "覆盖率门槛",
  coverage_at_or_above_policy: "Quant 覆盖率策略",
  snapshot_ref: "Snapshot 引用"
});

function diagnosticValue(value) {
  if (typeof value === "boolean") return value ? "是" : "否";
  if (value === null || value === undefined || value === "") return "";
  if (typeof value === "number" || typeof value === "string") return String(value);
  return "";
}

// 只展示诊断契约中对定位问题有用的标量字段；不把 bar_qualities 等大数组铺满页面。
export function taskEventDiagnosticLines(event) {
  const lines = taskEventReasonCodes(event).map((code) => "原因代码：" + code);
  const details = Array.isArray(event?.diagnostic_details)
    ? event.diagnostic_details
    : event?.diagnostic_details && typeof event.diagnostic_details === "object"
      ? [event.diagnostic_details]
      : [];
  details.forEach((detail) => {
    if (!detail || typeof detail !== "object" || Array.isArray(detail)) return;
    if (detail.kind === "execution_fault") {
      const faultClass = diagnosticValue(detail.class);
      const faultCode = diagnosticValue(detail.code);
      const safeMessage = diagnosticValue(detail.safe_message);
      const dependency = diagnosticValue(detail.dependency);
      if (faultClass) lines.push("故障类别：" + faultClass);
      if (faultCode) lines.push("故障代码：" + faultCode);
      if (safeMessage) lines.push("故障摘要：" + safeMessage);
      if (dependency) lines.push("依赖：" + dependency);
      if (typeof detail.retryable_hint === "boolean") {
        lines.push("Fault 重试提示：" + (detail.retryable_hint ? "是" : "否") + "（实际重试仍由模板策略决定）");
      }
    }
    const reason = diagnosticValue(detail.reason_code);
    if (reason && !taskEventReasonCodes(event).includes(reason)) lines.push("诊断原因：" + reason);
    const groups = [
      ["parameters", detail.parameters],
      ["input_quality", detail.input_quality]
    ];
    for (const [group, values] of groups) {
      if (!values || typeof values !== "object" || Array.isArray(values)) continue;
      for (const [key, label] of Object.entries(DIAGNOSTIC_FIELD_LABELS)) {
        if (group === "parameters" && !["symbol", "start_date", "end_date", "trade_date", "factor_code", "limit"].includes(key)) continue;
        if (group === "input_quality" && ["symbol", "start_date", "end_date", "trade_date", "factor_code", "limit"].includes(key)) continue;
        const value = diagnosticValue(values[key]);
        if (value) lines.push(label + "：" + value);
      }
    }
    const systemAsOf = diagnosticValue(detail.system_as_of);
    if (systemAsOf && !detail.input_quality?.system_as_of) lines.push("SystemAsOf：" + systemAsOf);
  });
  return lines;
}

export function taskEventDurationLabel(value) {
  if (value === undefined || value === null || value === "") return "";
  const duration = Number(value);
  if (!Number.isFinite(duration) || duration < 0) return "";
  return duration >= 1000 ? (duration / 1000).toFixed(2) + " 秒" : duration + " 毫秒";
}
