// WebUI 主流程 → Researchflow 契约层的本地适配器。
//
// 职责边界：只做格式/枚举适配，不重构领域语义。
// - researchSymbol：把用户输入的六位 A 股代码补成契约层要求的 .SH/.SZ/.BJ 后缀。
// - mapRunStatusToTaskStatus：把 Researchflow Run 状态映射到页面既有任务状态集，
//   让 state/render/watchlist 骨架无需感知新枚举。
// - runStageToTaskEvent：把 projectRunView 的 Stage 投影成页面事件项；序号由调用方
//   按 Stage 顺序提供，只表达"Stage 状态"，不伪造 attempt/时间戳/执行明细。

const SYMBOL_PATTERN = /^[0-9]{6}\.(SH|SZ|BJ)$/;
const DIGITS_PATTERN = /^[0-9]{6}$/;

const RUN_TO_TASK_STATUS = Object.freeze({
  created: "queued",
  queued: "queued",
  running: "running",
  cancelling: "running",
  succeeded: "succeeded",
  partial: "partial",
  failed: "failed",
  cancelled: "failed"
});

const STAGE_EVENT_LEVEL = Object.freeze({
  degraded: "warning",
  failed: "error",
  timed_out: "error",
  blocked: "error",
  cancelled: "warning",
  skipped: "info"
});

function exchangeSuffix(digits) {
  if (/^6/.test(digits)) return "SH";
  if (/^(0|3)/.test(digits)) return "SZ";
  if (/^(4|8)/.test(digits)) return "BJ";
  return "";
}

export function researchSymbol(input) {
  const value = String(input ?? "").trim().toUpperCase();
  if (SYMBOL_PATTERN.test(value)) return value;
  if (!DIGITS_PATTERN.test(value)) throw new Error("标的代码无效，需为六位 A 股代码");
  const suffix = exchangeSuffix(value);
  if (!suffix) throw new Error("无法识别标的代码的交易所后缀：" + value);
  return value + "." + suffix;
}

export function mapRunStatusToTaskStatus(status) {
  const key = String(status ?? "").toLowerCase();
  return RUN_TO_TASK_STATUS[key] ?? "queued";
}

export function runStageToTaskEvent(stage, sequence) {
  if (!stage || typeof stage !== "object" || typeof stage.stageCode !== "string" || !stage.stageCode) {
    throw new Error("Stage 缺少有效 stage_code");
  }
  const status = String(stage.status ?? "");
  return {
    sequence,
    event: "stage_status",
    stage_ref: stage.stageRef,
    stage_code: stage.stageCode,
    status,
    level: STAGE_EVENT_LEVEL[status] ?? "info",
    reason_codes: Array.isArray(stage.reasonCodes) ? stage.reasonCodes : []
  };
}

// summarizeRunStages 只产出 Run 级汇总，不替代每个 Stage 自己的状态与原因。
// 多个步骤未完成时不给单片 failure_code —— 把所有步骤的原因拼成一行会让人误以为
// 它们共享同一个失败原因；逐项原因保留在各自 Stage 节点上。
export function summarizeRunStages(stages, taskStatus) {
  const list = Array.isArray(stages) ? stages : [];
  const unfinished = list.filter(
    (s) => s && !["succeeded", "degraded", "skipped"].includes(String(s.status ?? ""))
  );
  const terminal = taskStatus === "failed" || taskStatus === "partial";
  const completedStages = list.filter(
    (s) => s && ["succeeded", "degraded", "skipped"].includes(String(s.status ?? ""))
  ).length;
  const running = list.find((s) => s && String(s.status ?? "") === "running");
  return {
    currentStage: running && typeof running.stageCode === "string" ? running.stageCode : "",
    completedStages,
    unfinishedStages: unfinished.length,
    failureCode:
      terminal && unfinished.length === 1 ? (unfinished[0].reasonCodes || []).join(",") : "",
    errorMessage:
      terminal && unfinished.length > 1
        ? unfinished.length + " 个步骤未产出结果，各步骤原因见下方阶段列表"
        : ""
  };
}
