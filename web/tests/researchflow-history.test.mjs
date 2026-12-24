import test from "node:test";
import assert from "node:assert/strict";
import {
  filterResearchflowHistory,
  normalizeResearchflowHistoryResponse,
  validateResearchflowHistoryProgress,
  researchflowHistoryToTaskReference,
  researchflowTemplateLabel
} from "../src/researchflow-history.js";

const item = {
  run_ref: "run-1", status: "partial", template_ref: "quant.research", template_version: "1.4.0",
  system_as_of: "2026-12-21T15:59:59Z", created_at: "2026-12-22T01:00:00Z",
  started_at: "2026-12-22T01:00:01Z", finished_at: "2026-12-22T01:01:00Z",
  result_available: true, termination_reason: null
};

test("validates and normalizes the server Run history contract without inventing fields", () => {
  const page = normalizeResearchflowHistoryResponse({ schema_version: "1.0.0", items: [item], next_cursor: "next" });
  assert.deepEqual(page.items[0], item);
  assert.equal(page.next_cursor, "next");
  assert.throws(() => normalizeResearchflowHistoryResponse({
    schema_version: "1.0.0", items: [{ ...item, status: "unknown" }], next_cursor: null
  }), /条目结构无效/);
});

test("filters Run history by status, template, date and searchable references", () => {
  const second = { ...item, run_ref: "run-2", status: "failed", template_ref: "report.research", created_at: "2026-12-20T01:00:00Z" };
  assert.deepEqual(filterResearchflowHistory([item, second], { status: "partial" }).map((x) => x.run_ref), ["run-1"]);
  assert.deepEqual(filterResearchflowHistory([item, second], { templateRef: "report.research" }).map((x) => x.run_ref), ["run-2"]);
  assert.deepEqual(filterResearchflowHistory([item, second], { from: "2026-12-21" }).map((x) => x.run_ref), ["run-1"]);
  assert.deepEqual(filterResearchflowHistory([item, second], { search: "run-2" }).map((x) => x.run_ref), ["run-2"]);
});

test("converts a history row into the existing Run detail selector without symbol guesses", () => {
  const reference = researchflowHistoryToTaskReference(item, "/");
  assert.equal(reference.task_id, "run-1");
  assert.equal(reference.run_id, "run-1");
  assert.deepEqual(reference.symbols, []);
  assert.equal(reference.task_type, "quant.research");
  assert.equal(reference.baseRef, "/");
  assert.equal(reference.error_message, "", "Run 终止原因不伪装成用户可读错误消息");
  assert.equal(researchflowTemplateLabel("report.research"), "综合研究");
});

test("Researchflow 历史分页游标必须前进且不能重复", () => {
  assert.equal(validateResearchflowHistoryProgress(null, "cursor-1", [item], new Set()), true);
  assert.throws(() => validateResearchflowHistoryProgress("cursor-1", "cursor-1", [item], new Set()), /游标没有推进/);
  assert.throws(() => validateResearchflowHistoryProgress("cursor-2", "cursor-1", [item], new Set(["cursor-1"])), /游标没有推进/);
  assert.throws(() => validateResearchflowHistoryProgress("cursor-1", "cursor-2", [], new Set()), /游标没有推进/);
  assert.equal(validateResearchflowHistoryProgress("cursor-1", null, [], new Set(["cursor-1"])), true);
});
