import test from "node:test";
import assert from "node:assert/strict";
import {
  researchSymbol,
  mapRunStatusToTaskStatus,
  runStageToTaskEvent,
  summarizeRunStages
} from "../src/researchflow-flow-adapters.js";

test("researchSymbol 把六位 A 股代码映射为带交易所后缀的契约格式", () => {
  assert.equal(researchSymbol("600519"), "600519.SH");
  assert.equal(researchSymbol("601398"), "601398.SH");
  assert.equal(researchSymbol("000001"), "000001.SZ");
  assert.equal(researchSymbol("300750"), "300750.SZ");
  assert.equal(researchSymbol("830001"), "830001.BJ");
  assert.equal(researchSymbol("600519.SH"), "600519.SH", "幂等：已带后缀原样返回");
});

test("researchSymbol 对非法代码 fail-closed", () => {
  for (const input of ["", "abc", "60051", "600519 XS", "1234567"]) {
    assert.throws(() => researchSymbol(input), /标的|代码/);
  }
});

test("mapRunStatusToTaskStatus 把 Researchflow Run 状态映射到页面任务状态", () => {
  assert.equal(mapRunStatusToTaskStatus("created"), "queued");
  assert.equal(mapRunStatusToTaskStatus("queued"), "queued");
  assert.equal(mapRunStatusToTaskStatus("running"), "running");
  assert.equal(mapRunStatusToTaskStatus("cancelling"), "running");
  assert.equal(mapRunStatusToTaskStatus("succeeded"), "succeeded");
  assert.equal(mapRunStatusToTaskStatus("partial"), "partial");
  assert.equal(mapRunStatusToTaskStatus("failed"), "failed");
  assert.equal(mapRunStatusToTaskStatus("cancelled"), "failed");
});

test("mapRunStatusToTaskStatus 对未知状态 fail-closed 返回 queued 并标记未知", () => {
  assert.equal(mapRunStatusToTaskStatus("unexpected"), "queued");
});

test("runStageToTaskEvent 把 Stage 投影为页面事件项，不伪造序号以外的执行明细", () => {
  const stage = {
    stageRef: "stage-1",
    stageCode: "quant.sma20",
    status: "succeeded",
    outputRef: "out-1",
    reasonCodes: ["DATA_DEGRADED"],
    required: true
  };
  const event = runStageToTaskEvent(stage, 1);
  assert.equal(event.sequence, 1);
  assert.equal(event.event, "stage_status");
  assert.equal(event.stage_ref, "stage-1");
  assert.equal(event.stage_code, "quant.sma20");
  assert.equal(event.status, "succeeded");
  assert.equal(event.level, "info");
  assert.deepEqual(event.reason_codes, ["DATA_DEGRADED"]);
});

test("runStageToTaskEvent 对 degraded/failed  Stage 标记警示级别", () => {
  assert.equal(runStageToTaskEvent({ stageCode: "quant.risk", status: "degraded", reasonCodes: [] }, 2).level, "warning");
  assert.equal(runStageToTaskEvent({ stageCode: "quant.risk", status: "failed", reasonCodes: [] }, 3).level, "error");
  assert.equal(runStageToTaskEvent({ stageCode: "quant.risk", status: "skipped", reasonCodes: [] }, 4).level, "info");
});

test("runStageToTaskEvent 拒绝无 stage_code 的非法 Stage", () => {
  assert.throws(() => runStageToTaskEvent({ status: "succeeded" }, 1), /stage/);
});

test("多个步骤未完成时不把各步原因拼成单片 failure_code", () => {
  const stages = [
    { stageCode: "quant.sma20", status: "failed", reasonCodes: ["quant_sma20_input_pit_unavailable"] },
    { stageCode: "quant.factor", status: "failed", reasonCodes: ["quant_factor_input_pit_unavailable"] },
    { stageCode: "quant.trend", status: "failed", reasonCodes: ["quant_trend_input_pit_unavailable"] },
    { stageCode: "quant.risk", status: "failed", reasonCodes: ["quant_risk_input_trading_facts_unavailable"] }
  ];
  const summary = summarizeRunStages(stages, "failed");
  assert.equal(summary.failureCode, "", "多步失败不应合并成一个错误码串");
  assert.equal(summary.unfinishedStages, 4);
  assert.equal(summary.errorMessage, "", "Run 聚合没有通用错误消息，不得从未完成 Stage 数量合成详情");
  assert.equal(summary.completedStages, 0);
});

test("只有一个步骤未完成时保留该步骤自己的原因码", () => {
  const summary = summarizeRunStages(
    [
      { stageCode: "quant.sma20", status: "succeeded", reasonCodes: [] },
      { stageCode: "quant.risk", status: "blocked", reasonCodes: ["quant_risk_input_trading_facts_unavailable"] }
    ],
    "failed"
  );
  assert.equal(summary.failureCode, "quant_risk_input_trading_facts_unavailable");
  assert.equal(summary.errorMessage, "");
  assert.equal(summary.completedStages, 1);
});

test("运行中的 Run 不提前给出失败汇总", () => {
  const summary = summarizeRunStages(
    [
      { stageCode: "quant.sma20", status: "running", reasonCodes: [] },
      { stageCode: "quant.risk", status: "pending", reasonCodes: [] }
    ],
    "running"
  );
  assert.equal(summary.failureCode, "");
  assert.equal(summary.errorMessage, "");
  assert.equal(summary.currentStage, "quant.sma20");
});

test("completed 统计只认可产出被跳过的步骤，不把 skipped 当失败", () => {
  const summary = summarizeRunStages(
    [
      { stageCode: "quant.sma20", status: "degraded", reasonCodes: [] },
      { stageCode: "quant.factor", status: "skipped", reasonCodes: [] }
    ],
    "partial"
  );
  assert.equal(summary.completedStages, 2);
  assert.equal(summary.unfinishedStages, 0);
  assert.equal(summary.errorMessage, "");
});


test("runStageToTaskEvent 只挂载与当前 Stage 关联的真实 Attempt 历史", () => {
  const attempt = {
    attempt_ref: "attempt-1", run_ref: "run-1", stage_ref: "stage-1",
    attempt_no: 2, status: "failed", started_at: "2026-12-09T08:00:00Z"
  };
  const event = runStageToTaskEvent({
    stageRef: "stage-1", stageCode: "quant.sma20", status: "failed", reasonCodes: []
  }, 1, { attempts: [attempt], loaded: true });
  assert.deepEqual(event.attempts, [attempt]);
  assert.equal(event.attempt_history_loaded, true);
  assert.equal(event.attempt_history_error, "");
});
