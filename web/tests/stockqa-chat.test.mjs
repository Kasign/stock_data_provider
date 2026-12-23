import test from "node:test";
import assert from "node:assert/strict";
import { normalizeStockQAConversationPage, normalizeStockQAMessagePage, formatStockQAEvidenceSummary } from "../src/stockqa-chat.js";
test("StockQA conversation page validates schema and filters malformed rows", () => {
  assert.deepEqual(normalizeStockQAConversationPage({ schema_version: "1.0.0", items: [
    { conversation_id: "c1", title: "第一段" }, { conversation_id: 1, title: "无效" }, null
  ] }), [{ conversation_id: "c1", title: "第一段" }]);
  assert.throws(() => normalizeStockQAConversationPage({ schema_version: "2.0.0", items: [] }));
});
test("StockQA messages are validated and sorted by persisted sequence", () => {
  const messages = normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m2", sequence: 2, role: "assistant", status: "failed", content: "失败" },
    { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题" },
    { message_id: "m3", sequence: 3, role: "system", status: "complete", content: "不允许" }
  ] }, "c1");
  assert.deepEqual(messages.map((item) => item.message_id), ["m1", "m2"]);
  assert.equal(messages[1].status, "failed");
  assert.throws(() => normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "other", items: [] }, "c1"));
});

test("StockQA assistant messages expose only persisted evidence summaries", () => {
  assert.equal(formatStockQAEvidenceSummary({ evidence_summary: { domain: "general", project_evidence: false } }),
    "一般知识解释：未使用项目行情证据。");
  assert.match(formatStockQAEvidenceSummary({ evidence_summary: {
    domain: "quote", symbol: "600519.SH", source: "eastmoney", quality_status: "valid"
  } }), /600519\.SH.*eastmoney.*valid/);
  assert.match(formatStockQAEvidenceSummary({ evidence_summary: {
    domain: "daily_bars", symbol: "600519.SH", interval: "1d",
    adjustment_basis: "qfq", quality_status: "degraded", bar_count: 2, warnings: ["部分数据缺失"]
  } }), /1d.*qfq.*2 根.*degraded.*部分数据缺失/);
  assert.equal(formatStockQAEvidenceSummary({ evidence_summary: { domain: "unsupported" } }), "");
});
