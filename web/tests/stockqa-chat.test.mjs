import test from "node:test";
import assert from "node:assert/strict";
import { normalizeStockQAConversationPage, normalizeStockQAMessagePage, formatStockQAEvidenceSummary, readAllStockQAMessages } from "../src/stockqa-chat.js";
test("StockQA conversation page rejects malformed rows instead of hiding sessions", () => {
  assert.deepEqual(normalizeStockQAConversationPage({ schema_version: "1.0.0", items: [
    { conversation_id: "c1", title: "第一段" }
  ] }), [{ conversation_id: "c1", title: "第一段" }]);
  assert.throws(() => normalizeStockQAConversationPage({ schema_version: "1.0.0", items: [
    { conversation_id: "c1", title: "第一段" }, { conversation_id: 1, title: "无效" }
  ] }), /无效记录/);
  assert.throws(() => normalizeStockQAConversationPage({ schema_version: "2.0.0", items: [] }));
});
test("StockQA messages must be valid and already ordered by persisted sequence", () => {
  const messages = normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题" },
    { message_id: "m2", sequence: 2, role: "assistant", status: "failed", content: "失败" }
  ] }, "c1");
  assert.deepEqual(messages.map((item) => item.message_id), ["m1", "m2"]);
  assert.equal(messages[1].status, "failed");
  assert.throws(() => normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m2", sequence: 2, role: "assistant", status: "complete", content: "回答" },
    { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题" }
  ] }, "c1"), /无效记录或顺序异常/);
  assert.throws(() => normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m1", sequence: 1, role: "system", status: "complete", content: "不允许" }
  ] }, "c1"), /无效记录或顺序异常/);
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

test("StockQA history follows the server cursor until all message pages are read", async () => {
  const cursors = [];
  const api = {
    async listMessages(_settings, conversationID, options) {
      assert.equal(conversationID, "c1");
      cursors.push(options.afterSequence);
      if (options.afterSequence === 0) return {
        schema_version: "1.0.0", conversation_id: "c1",
        items: Array.from({ length: 500 }, (_, index) => ({
          message_id: "m" + (index + 1), sequence: index + 1,
          role: index % 2 ? "assistant" : "user", status: "complete", content: "消息"
        })),
        next_after_sequence: 500
      };
      return {
        schema_version: "1.0.0", conversation_id: "c1",
        items: [{ message_id: "m501", sequence: 501, role: "assistant", status: "complete", content: "最后一条" }]
      };
    }
  };
  const messages = await readAllStockQAMessages(api, {}, "c1");
  assert.deepEqual(cursors, [0, 500]);
  assert.equal(messages.length, 501);
  assert.equal(messages.at(-1).sequence, 501);
});

test("StockQA history rejects a cursor that does not advance to the last message", async () => {
  const api = { async listMessages() {
    return {
      schema_version: "1.0.0", conversation_id: "c1",
      items: [{ message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题" }],
      next_after_sequence: 0
    };
  } };
  await assert.rejects(readAllStockQAMessages(api, {}, "c1"), /分页游标无效/);
});

test("StockQA history rejects missing sequence numbers instead of showing a partial transcript", async () => {
  const api = { async listMessages() {
    return {
      schema_version: "1.0.0", conversation_id: "c1",
      items: [
        { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题" },
        { message_id: "m3", sequence: 3, role: "assistant", status: "complete", content: "回答" }
      ]
    };
  } };
  await assert.rejects(readAllStockQAMessages(api, {}, "c1"), /序号不连续/);
});
