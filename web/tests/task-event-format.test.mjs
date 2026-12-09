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


test("结构化 Stage 诊断展示参数、PIT 质量与覆盖率策略，不展开大数组", () => {
  const lines = taskEventDiagnosticLines({
    reason_codes: ["quant_factor_input_coverage_below_policy"],
    diagnostic_details: [{
      reason_code: "quant_factor_input_coverage_below_policy",
      system_as_of: "2026-12-09T10:14:15.607633Z",
      parameters: { symbol: "000158.SZ", start_date: "2026-10-10", end_date: "2026-12-08", limit: 6, factor_code: "momentum_5d" },
      input_quality: {
        pit_evidence_available: true,
        snapshot_quality: "valid",
        calendar_quality: "valid",
        coverage_sufficient: true,
        observed_bars: 6,
        minimum_required_bars: 4,
        coverage_at_or_above_policy: false,
        bar_qualities: ["valid", "valid", "valid"]
      }
    }]
  });
  assert.ok(lines.includes("证券：000158.SZ"));
  assert.ok(lines.includes("实际样本数：6"));
  assert.ok(lines.includes("最低样本数：4"));
  assert.ok(lines.includes("Data 覆盖检查：是"));
  assert.ok(lines.includes("Quant 覆盖率策略：否"));
  assert.ok(lines.includes("SystemAsOf：2026-12-09T10:14:15.607633Z"));
  assert.equal(lines.some((line) => line.includes("bar_qualities")), false);
});

test("结构化诊断展示请求样本上限和Quant覆盖率实际分母", () => {
  const lines = taskEventDiagnosticLines({
    diagnostic_details: [{
      input_quality: {
        expected_trading_days: 42,
        requested_limit: 20,
        expected_sample_bars: 20,
        observed_bars: 20,
        actual_coverage: 1,
        minimum_coverage: 1,
        coverage_at_or_above_policy: true
      }
    }]
  });
  assert.ok(lines.includes("预期交易日数：42"));
  assert.ok(lines.includes("请求样本上限：20"));
  assert.ok(lines.includes("预期样本数：20"));
  assert.ok(lines.includes("实际覆盖率：1"));
});
