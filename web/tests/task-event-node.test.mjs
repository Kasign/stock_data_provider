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
