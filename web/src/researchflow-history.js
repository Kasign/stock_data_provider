// Researchflow 历史响应的前端边界：只接受 Server 明确返回的 Run 摘要，不从参数或 Stage 推测证券信息。
const RUN_STATUSES = new Set(["created", "queued", "running", "cancelling", "succeeded", "partial", "failed", "cancelled"]);

function isDateTime(value) {
  return typeof value === "string" && value.trim() !== "" && Number.isFinite(Date.parse(value));
}

function nullableDateTime(value) {
  return value === null || isDateTime(value);
}

export function normalizeResearchflowHistoryResponse(payload) {
  if (!payload || typeof payload !== "object" || Array.isArray(payload) ||
      payload.schema_version !== "1.0.0" || !Array.isArray(payload.items) ||
      !(payload.next_cursor === null || (typeof payload.next_cursor === "string" && payload.next_cursor.trim() && payload.next_cursor.length <= 4096))) {
    throw new Error("服务端 Researchflow 历史响应结构无效。");
  }
  const items = payload.items.map((item) => {
    if (!item || typeof item !== "object" || Array.isArray(item) ||
        typeof item.run_ref !== "string" || !item.run_ref.trim() ||
        !RUN_STATUSES.has(item.status) ||
        typeof item.template_ref !== "string" || !item.template_ref.trim() ||
        typeof item.template_version !== "string" || !item.template_version.trim() ||
        !isDateTime(item.system_as_of) || !isDateTime(item.created_at) ||
        !nullableDateTime(item.started_at) || !nullableDateTime(item.finished_at) ||
        typeof item.result_available !== "boolean" ||
        !(item.termination_reason === null || (typeof item.termination_reason === "string" && item.termination_reason.trim()))) {
      throw new Error("服务端 Researchflow 历史条目结构无效。");
    }
    return {
      run_ref: item.run_ref,
      status: item.status,
      template_ref: item.template_ref,
      template_version: item.template_version,
      system_as_of: item.system_as_of,
      created_at: item.created_at,
      started_at: item.started_at,
      finished_at: item.finished_at,
      result_available: item.result_available,
      termination_reason: item.termination_reason
    };
  });
  return { items, next_cursor: payload.next_cursor };
}

function dateOnly(value) {
  const timestamp = Date.parse(value || "");
  if (!Number.isFinite(timestamp)) return "";
  const date = new Date(timestamp);
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, "0"), String(date.getDate()).padStart(2, "0")].join("-");
}


// 校验 Run 历史游标是否真正前进，避免服务端重复游标让“加载更多”反复返回同一页。
export function validateResearchflowHistoryProgress(currentCursor, nextCursor, items, consumedCursors = new Set()) {
  if (nextCursor === null) return true;
  if (!Array.isArray(items) || items.length === 0 ||
      nextCursor === currentCursor || consumedCursors.has(nextCursor)) {
    throw new Error("Researchflow 历史分页游标没有推进，已停止重复读取。");
  }
  return true;
}

export function filterResearchflowHistory(items = [], filters = {}) {
  if (!Array.isArray(items)) return [];
  const keyword = String(filters.search || "").trim().toLocaleLowerCase();
  const status = String(filters.status || "all");
  const templateRef = String(filters.templateRef || "all");
  const from = String(filters.from || "");
  const to = String(filters.to || "");
  if (from && to && from > to) return [];
  return items.filter((item) => {
    if (status !== "all" && item.status !== status) return false;
    if (templateRef !== "all" && item.template_ref !== templateRef) return false;
    const created = dateOnly(item.created_at);
    if ((from || to) && (!created || (from && created < from) || (to && created > to))) return false;
    if (!keyword) return true;
    return [item.run_ref, item.template_ref, item.template_version, item.status, item.termination_reason]
      .some((value) => String(value || "").toLocaleLowerCase().includes(keyword));
  });
}

export function researchflowTemplateLabel(templateRef) {
  if (templateRef === "quant.research") return "量化 / 策略研究";
  if (templateRef === "quant.backtest") return "量化 / 日线回测";
  if (templateRef === "report.research") return "综合研究";
  return String(templateRef || "未知研究类型");
}

// 页面只保存 RunRef 作为当前选择；详情、Stage、报告均继续从服务端重新读取。
export function researchflowHistoryToTaskReference(item, baseRef) {
  return {
    task_id: item.run_ref,
    run_id: item.run_ref,
    created_at: item.created_at,
    symbols: [],
    task_type: item.template_ref,
    status: item.status,
    failure_code: "",
    // termination_reason 是 Run 终止原因，不等同于可直接展示的错误消息；详情应读取 Run/Stage 真实诊断。
    error_message: "",
    baseRef
  };
}
