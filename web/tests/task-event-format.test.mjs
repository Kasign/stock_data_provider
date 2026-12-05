import test from "node:test";
import assert from "node:assert/strict";
import { taskEventDurationLabel, taskEventStatusKey, taskEventStatusLabel, taskEventStatusTone, taskEventStageLabel, taskEventReasonCodes, taskEventDiagnosticLines } from "../src/task-event-format.js";

test("任务事件状态映射保持已知状态语义", () => {
  assert.equal(taskEventStatusKey(" SUCCEEDED "), "succeeded");
  assert.equal(taskEventStatusLabel("succeeded"), "已完成");
  assert.equal(taskEventStatusTone("succeeded"), "is-local");
  assert.equal(taskEventStatusTone("failed"), "is-error");
  assert.equal(taskEventStatusTone("partial"), "is-warning");
});

test("任务事件未知状态保留原始文案并安全归类", () => {
  assert.equal(taskEventStatusKey("provider-paused"), "other");
  assert.equal(taskEventStatusLabel("provider-paused"), "provider-paused");
  assert.equal(taskEventStatusKey(""), "unknown");
  assert.equal(taskEventStatusLabel(""), "状态未报告");
  assert.equal(taskEventStatusTone("unknown"), "is-readonly");
});


test("任务事件耗时格式在节点与详情展示中保持一致", () => {
  assert.equal(taskEventDurationLabel(0), "0 毫秒");
  assert.equal(taskEventDurationLabel(999), "999 毫秒");
  assert.equal(taskEventDurationLabel(1000), "1.00 秒");
  assert.equal(taskEventDurationLabel(1234.56), "1.23 秒");
  assert.equal(taskEventDurationLabel("2500"), "2.50 秒");
});

test("任务事件无效耗时不生成展示文案", () => {
  for (const value of [undefined, null, "", "invalid", NaN, -1, -0.1]) {
    assert.equal(taskEventDurationLabel(value), "");
  }
});

test("Stage Code 展示名只映射已登记业务码，未知码原样回显", () => {
  assert.equal(taskEventStageLabel("quant.sma20"), "SMA20 均线");
  assert.equal(taskEventStageLabel("quant.risk"), "风险决策");
  assert.equal(taskEventStageLabel("news.collect_feeds"), "新闻采集");
  assert.equal(taskEventStageLabel("quant.unknown"), "quant.unknown");
  assert.equal(taskEventStageLabel(""), "");
  assert.equal(taskEventStageLabel(undefined), "");
});

test("每个步骤的原因代码只来自它自己的事件，且去重保序", () => {
  assert.deepEqual(
    taskEventReasonCodes({ reason_codes: ["quant_sma20_input_pit_unavailable", "quant_sma20_input_pit_unavailable"] }),
    ["quant_sma20_input_pit_unavailable"]
  );
  assert.deepEqual(taskEventReasonCodes({ error_code: "market_snapshot_failed" }), ["market_snapshot_failed"]);
  assert.deepEqual(taskEventReasonCodes({}), []);
  assert.deepEqual(taskEventReasonCodes(null), []);
});

test("原因代码不会与 error_code 重复，也不会被拼成跨步骤行", () => {
  const lines = taskEventDiagnosticLines({
    stage_code: "quant.risk",
    reason_codes: ["quant_risk_input_trading_facts_unavailable"],
    error_code: "quant_risk_input_trading_facts_unavailable"
  });
  assert.deepEqual(lines, ["原因代码：quant_risk_input_trading_facts_unavailable"]);
});
