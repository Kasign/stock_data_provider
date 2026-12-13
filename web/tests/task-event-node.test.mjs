import test from "node:test";
import assert from "node:assert/strict";
import { buildTaskEventNodeModel } from "../src/task-event-node.js";
import { taskEventStatusKey, taskEventStatusLabel } from "../src/task-event-format.js";

const formatDateTime = (value) => "T(" + value + ")";

function model(item) {
  return buildTaskEventNodeModel({
    item,
    formatDateTime,
    taskEventStatusKey,
    taskEventStatusLabel
  });
}

test("研究流 Stage 投影按步骤展示自己的状态与原因", () => {
  const view = model({
    sequence: 3,
    event: "stage_status",
    stage_ref: "stage-3",
    stage_code: "quant.sma20",
    status: "failed",
    reason_codes: ["quant_sma20_input_pit_unavailable"]
  });
  assert.equal(view.title, "SMA20 均线");
  assert.equal(view.statusLabel, "失败");
  assert.equal(view.message, "该步骤状态：失败");
  assert.deepEqual(view.diagnostics, ["原因代码：quant_sma20_input_pit_unavailable"]);
  assert.equal(view.meta, "#3", "没有时间戳与耗时时不补占位值");
});

test("两个步骤的原因不会互相串入对方节点", () => {
  const sma = model({
    sequence: 1,
    event: "stage_status",
    stage_code: "quant.sma20",
    status: "failed",
    reason_codes: ["quant_sma20_input_pit_unavailable"]
  });
  const risk = model({
    sequence: 4,
    event: "stage_status",
    stage_code: "quant.risk",
    status: "blocked",
    reason_codes: ["quant_risk_input_trading_facts_unavailable"]
  });
  assert.deepEqual(sma.diagnostics, ["原因代码：quant_sma20_input_pit_unavailable"]);
  assert.deepEqual(risk.diagnostics, ["原因代码：quant_risk_input_trading_facts_unavailable"]);
  assert.equal(risk.title, "风险决策");
  assert.equal(risk.statusLabel, "已阻断");
});

test("旧 Analysis 事件继续读取 stage/message/error_code，不破坏既有字段", () => {
  const view = model({
    sequence: 7,
    event: {
      stage: "行情快照",
      status: "failed",
      message: "读取行情快照失败",
      error_code: "market_snapshot_failed",
      at: "2026-12-05T14:23:04Z",
      duration_ms: 1500
    }
  });
  assert.equal(view.title, "行情快照");
  assert.equal(view.message, "读取行情快照失败");
  assert.deepEqual(view.diagnostics, ["原因代码：market_snapshot_failed"]);
  assert.equal(view.meta, "#7 · T(2026-12-05T14:23:04Z) · 1.50 秒");
});

test("无原因代码的步骤不生成诊断行", () => {
  const view = model({
    sequence: 2,
    event: "stage_status",
    stage_code: "quant.trend",
    status: "succeeded",
    reason_codes: []
  });
  assert.deepEqual(view.diagnostics, []);
  assert.equal(view.statusLabel, "已完成");
});


test("Stage 节点展示服务端开始结束时间和真实诊断详情", () => {
  const view = model({
    sequence: 1,
    event: "stage_status",
    stage_code: "quant.factor",
    status: "blocked",
    started_at: "2026-12-09T10:14:16.162106Z",
    finished_at: "2026-12-09T10:14:16.188879Z",
    diagnostic_details: [{
      parameters: { symbol: "000158.SZ", limit: 6 },
      input_quality: { observed_bars: 6, minimum_required_bars: 4, coverage_at_or_above_policy: false }
    }]
  });
  assert.match(view.meta, /开始 T\(2026-12-09T10:14:16.162106Z\)/);
  assert.match(view.meta, /结束 T\(2026-12-09T10:14:16.188879Z\)/);
  assert.doesNotMatch(view.meta, /毫秒/, "没有服务端 duration_ms 时不推算耗时");
  assert.ok(view.diagnostics.includes("证券：000158.SZ"));
  assert.ok(view.diagnostics.includes("Quant 覆盖率策略：否"));
});


test("Stage 节点模型展示真实 Attempt 时间和引用，不推算耗时", () => {
  const view = model({
    sequence: 1,
    event: {
      event: "stage_status", stage_code: "quant.sma20", status: "failed",
      attempt_history_loaded: true,
      attempts: [{
        attempt_no: 2, status: "failed",
        started_at: "2026-12-09T08:00:00Z",
        finished_at: "2026-12-09T08:00:02Z",
        fault_ref: "fault-2", output_ref: "output-2",
        reason_codes: ["provider_timeout"],
        diagnostic_refs: [
          `{"reason_code":"provider_timeout","parameters":{"symbol":"600519.SH","start_date":"2026-12-01"},"input_quality":{"observed_bars":12,"minimum_required_bars":20}}`,
          "diagnostic://provider"
        ]
      }]
    }
  });
  assert.equal(view.attemptHistoryLoaded, true);
  assert.deepEqual(view.attemptLines, [
    "尝试 #2 · 失败 · 开始 T(2026-12-09T08:00:00Z) · 结束 T(2026-12-09T08:00:02Z) · Fault fault-2 · Output output-2 · 原因 provider_timeout · 诊断 证券：600519.SH；开始日期：2026-12-01；实际样本数：12；最低样本数：20；诊断引用 diagnostic://provider"
  ]);
});


test("Attempt 将 FaultRef 对应的安全故障详情展示为可读诊断", () => {
  const fault = {
    kind: "execution_fault",
    fault_ref: "fault-9",
    reason_code: "provider_unavailable",
    class: "unavailable",
    code: "news.provider.unavailable",
    safe_message: "新闻服务暂时不可用",
    dependency: "news.provider.tavily",
    retryable_hint: true
  };
  const view = model({
    sequence: 9,
    event: {
      event: "stage_status", stage_code: "news.search", status: "failed",
      attempt_history_loaded: true,
      attempts: [{
        attempt_no: 1, status: "failed", fault_ref: "fault-9",
        reason_codes: ["provider_unavailable"],
        diagnostic_refs: [JSON.stringify(fault)]
      }]
    }
  });
  assert.equal(view.attemptLines.length, 1);
  assert.match(view.attemptLines[0], /Fault fault-9/);
  assert.match(view.attemptLines[0], /故障类别：unavailable/);
  assert.match(view.attemptLines[0], /故障代码：news\.provider\.unavailable/);
  assert.match(view.attemptLines[0], /故障摘要：新闻服务暂时不可用/);
  assert.match(view.attemptLines[0], /依赖：news\.provider\.tavily/);
  assert.match(view.attemptLines[0], /实际重试仍由模板策略决定/);
});
