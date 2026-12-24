import test from "node:test";
import assert from "node:assert/strict";
import { normalizeStockQAConversationPage, normalizeStockQAMessagePage, normalizeStockQACreateConversationResponse, normalizeStockQAQuestionTurnResponse, formatStockQAEvidenceSummary, formatStockQAFailureSummary, readAllStockQAMessages, readAllStockQAConversations, sortStockQAConversations, bindStockQAChat } from "../src/stockqa-chat.js";
test("StockQA conversation page rejects malformed rows instead of hiding sessions", () => {
  assert.deepEqual(normalizeStockQAConversationPage({ schema_version: "1.0.0", items: [
    { conversation_id: "c1", title: "第一段", created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }
  ] }), [{ conversation_id: "c1", title: "第一段", created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }]);
  assert.throws(() => normalizeStockQAConversationPage({ schema_version: "1.0.0", items: [
    { conversation_id: "c1", title: "第一段", created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }, { conversation_id: 1, title: "无效", created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }
  ] }), /无效记录/);
  assert.throws(() => normalizeStockQAConversationPage({ schema_version: "2.0.0", items: [] }));
});
test("StockQA messages must be valid and already ordered by persisted sequence", () => {
  const messages = normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题", created_at: "2026-12-24T00:00:00Z" },
    { message_id: "m2", sequence: 2, role: "assistant", status: "failed", content: "失败", created_at: "2026-12-24T00:00:01Z" }
  ] }, "c1");
  assert.deepEqual(messages.map((item) => item.message_id), ["m1", "m2"]);
  assert.equal(messages[1].status, "failed");
  assert.throws(() => normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m2", sequence: 2, role: "assistant", status: "complete", content: "回答", created_at: "2026-12-24T00:00:01Z" },
    { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题", created_at: "2026-12-24T00:00:00Z" }
  ] }, "c1"), /无效记录或顺序异常/);
  assert.throws(() => normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m1", sequence: 1, role: "system", status: "complete", content: "不允许", created_at: "2026-12-24T00:00:00Z" }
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


test("StockQA failed answers display the persisted failure phase and diagnostic detail", () => {
  assert.equal(formatStockQAFailureSummary({
    failure_phase: "answer_generation",
    failure_detail: "调用问股回答模型失败: gateway timeout"
  }), "失败阶段：回答生成；诊断原因：调用问股回答模型失败: gateway timeout");
  assert.equal(formatStockQAFailureSummary({ failure_phase: "data_read" }), "失败阶段：项目数据读取");
  assert.equal(formatStockQAFailureSummary(null), "");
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
          role: index % 2 ? "assistant" : "user", status: "complete", content: "消息", created_at: "2026-12-24T00:00:00Z"
        })),
        next_after_sequence: 500
      };
      return {
        schema_version: "1.0.0", conversation_id: "c1",
        items: [{ message_id: "m501", sequence: 501, role: "assistant", status: "complete", content: "最后一条", created_at: "2026-12-24T00:00:01Z" }]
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
      items: [{ message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题", created_at: "2026-12-24T00:00:00Z" }],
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
        { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题", created_at: "2026-12-24T00:00:00Z" },
        { message_id: "m3", sequence: 3, role: "assistant", status: "complete", content: "回答", created_at: "2026-12-24T00:00:02Z" }
      ]
    };
  } };
  await assert.rejects(readAllStockQAMessages(api, {}, "c1"), /序号不连续/);
});

test("StockQA history rejects missing or invalid server timestamps", () => {
  assert.throws(() => normalizeStockQAConversationPage({ schema_version: "1.0.0", items: [
    { conversation_id: "c1", title: "无时间", created_at: "not-a-time", updated_at: "2026-12-24T00:00:00Z" }
  ] }), /无效记录/);
  assert.throws(() => normalizeStockQAMessagePage({ schema_version: "1.0.0", conversation_id: "c1", items: [
    { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "问题", created_at: "not-a-time" }
  ] }, "c1"), /无效记录或顺序异常/);
});


test("StockQA conversation history follows server cursors until every page is read", async () => {
  const cursors = [];
  const makeConversation = (id) => ({ conversation_id: id, title: id, created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" });
  const api = { async listConversations(_settings, options) {
    cursors.push(options.cursor);
    if (!options.cursor) return { schema_version: "1.0.0", items: Array.from({ length: 100 }, (_, i) => makeConversation("c" + i)), next_cursor: "page-2" };
    return { schema_version: "1.0.0", items: [makeConversation("c100")] };
  } };
  const values = await readAllStockQAConversations(api, {});
  assert.deepEqual(cursors, ["", "page-2"]);
  assert.equal(values.length, 101);
  assert.equal(values.at(-1).conversation_id, "c100");
});

test("StockQA conversation history rejects a cursor that repeats on the next page", async () => {
  let calls = 0;
  const api = { async listConversations() {
    calls += 1;
    const id = calls === 1 ? "c1" : "c2";
    return { schema_version: "1.0.0", items: [{ conversation_id: id, title: id, created_at: "2026-12-24T00:00:00Z", updated_at: "2026-12-24T00:00:00Z" }], next_cursor: "same" };
  } };
  await assert.rejects(readAllStockQAConversations(api, {}), /分页游标未能向前推进/);
});

test("StockQA newly created conversations keep the server's exact creation order", () => {
  const values = sortStockQAConversations([
    { conversation_id: "conv_z", created_at: "2026-12-24T00:00:00.123456Z" },
    { conversation_id: "conv_a", created_at: "2026-12-24T00:00:00.123456Z" },
    { conversation_id: "conv_b", created_at: "2026-12-24T00:00:00.123457Z" }
  ]);
  assert.deepEqual(values.map((item) => item.conversation_id), ["conv_b", "conv_z", "conv_a"]);
});

test("StockQA create response validates the same required fields as history rows", () => {
  const valid = {
    schema_version: "1.0.0",
    conversation: {
      conversation_id: "conv_0123456789abcdef0123456789abcdef",
      title: "新建问股",
      created_at: "2026-12-24T00:00:00.123456Z",
      updated_at: "2026-12-24T00:00:00.123456Z"
    }
  };
  assert.deepEqual(normalizeStockQACreateConversationResponse(valid), valid.conversation);
  assert.throws(() => normalizeStockQACreateConversationResponse({ ...valid, schema_version: "2.0.0" }), /响应格式/);
  assert.throws(() => normalizeStockQACreateConversationResponse({
    ...valid, conversation: { ...valid.conversation, created_at: "invalid-time" }
  }), /无效记录/);
  assert.throws(() => normalizeStockQACreateConversationResponse({
    ...valid, conversation: { ...valid.conversation, updated_at: undefined }
  }), /无效记录/);
  assert.throws(() => normalizeStockQACreateConversationResponse({
    ...valid, conversation: { ...valid.conversation, title: undefined }
  }), /无效记录/);
});

test("StockQA question response validates conversation, roles and continuous sequence", () => {
  const response = {
    schema_version: "1.0.0",
    conversation_id: "c1",
    user_message: { message_id: "m1", sequence: 4, role: "user", status: "complete", content: "问题", created_at: "2026-12-24T00:00:00Z" },
    assistant_message: { message_id: "m2", sequence: 5, role: "assistant", status: "complete", content: "回答", created_at: "2026-12-24T00:00:01Z" }
  };
  assert.deepEqual(normalizeStockQAQuestionTurnResponse(response, "c1", 3), [response.user_message, response.assistant_message]);
  assert.throws(() => normalizeStockQAQuestionTurnResponse({ ...response, conversation_id: "c2" }, "c1", 3), /响应格式/);
  assert.throws(() => normalizeStockQAQuestionTurnResponse({
    ...response, assistant_message: { ...response.assistant_message, sequence: 7 }
  }, "c1", 3), /顺序或序号/);
  assert.throws(() => normalizeStockQAQuestionTurnResponse({
    ...response, user_message: { ...response.user_message, role: "assistant" }
  }, "c1", 3), /顺序或序号/);
  assert.throws(() => normalizeStockQAQuestionTurnResponse({
    ...response, assistant_message: { ...response.assistant_message, content: "" }
  }, "c1", 3), /无效记录/);
});


test("StockQA refresh does not invalidate an in-flight question", async () => {
  const nodes = {};
  const makeNode = () => ({
    value: "", disabled: false, hidden: false, dataset: {},
    addEventListener(name, callback) { this.listeners ||= {}; this.listeners[name] = callback; },
    setAttribute() {}, focus() {}, replaceChildren() {}, append() {},
    querySelector() { return null; }
  });
  nodes["#chat-composer-form"] = makeNode();
  nodes["#chat-composer-input"] = makeNode();
  const root = {
    querySelector(selector) { return nodes[selector] || null; },
    querySelectorAll() { return []; }
  };
  let finishQuestion;
  const api = {
    async listConversations() {
      return { schema_version: "1.0.0", items: [{
        conversation_id: "c1", title: "会话", created_at: "2026-12-24T00:00:00Z",
        updated_at: "2026-12-24T00:00:00Z"
      }] };
    },
    async listMessages(_settings, conversationID) {
      return { schema_version: "1.0.0", conversation_id: conversationID, items: [] };
    },
    askQuestion() {
      return new Promise((resolve) => { finishQuestion = resolve; });
    }
  };
  const chat = bindStockQAChat({ root, api });
  chat.setAuthenticated(true);
  // 等待登录后的会话列表和空消息历史加载完成。
  for (let i = 0; i < 10 && (!chat.getState().selected || chat.getState().loading); i++) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  assert.equal(chat.getState().selected.conversation_id, "c1");
  nodes["#chat-composer-input"].value = "测试问题";
  nodes["#chat-composer-form"].listeners.submit({ preventDefault() {} });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(chat.getState().sending, true);

  // 提交期间的刷新必须被忽略，不能让提交响应变成过期响应。
  assert.equal(await chat.refresh(), false);
  finishQuestion({
    schema_version: "1.0.0", conversation_id: "c1",
    user_message: { message_id: "m1", sequence: 1, role: "user", status: "complete", content: "测试问题", created_at: "2026-12-24T00:00:01Z" },
    assistant_message: { message_id: "m2", sequence: 2, role: "assistant", status: "complete", content: "测试回答", created_at: "2026-12-24T00:00:02Z" }
  });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(chat.getState().sending, false);
  assert.deepEqual(chat.getState().messages.map((item) => item.sequence), [1, 2]);
});
