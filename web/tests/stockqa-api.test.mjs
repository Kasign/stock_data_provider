import test from "node:test";
import assert from "node:assert/strict";
import { loginOwnerSession, listStockQAConversations, createStockQAConversation, getStockQAConversation, listStockQAMessages, askStockQAQuestion, deleteStockQAConversation } from "../src/api.js";
test("StockQA API uses Owner Session and the fixed server contracts", async () => {
  const originalFetch = globalThis.fetch, calls = [];
  globalThis.fetch = async (path, options = {}) => {
    calls.push({ path: String(path), ...options });
    const responseBody = String(path).endsWith("/api/v1/owner/session")
      ? { csrf_token: "test-csrf", expires_at: "2026-12-23T10:00:00Z" }
      : String(path).includes("/messages") && options.method === "POST"
        ? { schema_version: "1.0.0", user_message: { sequence: 1 }, assistant_message: { sequence: 2 } }
        : { schema_version: "1.0.0", items: [], conversation: { conversation_id: "conv_0123456789abcdef0123456789abcdef" } };
    return new Response(JSON.stringify(responseBody), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    await loginOwnerSession({}, "test-password");
    await listStockQAConversations({}, { limit: 50 });
    await listStockQAConversations({}, { limit: 50, cursor: "next-page" });
    await createStockQAConversation({}, "测试会话");
    await getStockQAConversation({}, "conv_0123456789abcdef0123456789abcdef");
    await listStockQAMessages({}, "conv_0123456789abcdef0123456789abcdef", { afterSequence: 4, limit: 200 });
    await askStockQAQuestion({}, "conv_0123456789abcdef0123456789abcdef", "分析一下 600519 最近走势");
    await deleteStockQAConversation({}, "conv_0123456789abcdef0123456789abcdef");
    assert.equal(calls[1].path, "/api/v1/stockqa/conversations?limit=50");
    assert.equal(calls[2].path, "/api/v1/stockqa/conversations?limit=50&cursor=next-page");
    assert.deepEqual(JSON.parse(calls[3].body), { schema_version: "1.0.0", title: "测试会话" });
    assert.equal(calls[3].headers["X-CSRF-Token"], "test-csrf");
    assert.match(calls[5].path, /after_sequence=4&limit=200/);
    assert.deepEqual(JSON.parse(calls[6].body), { schema_version: "1.0.0", question: "分析一下 600519 最近走势" });
    assert.equal(calls[6].headers["X-CSRF-Token"], "test-csrf");
    assert.equal(calls[7].method, "DELETE");
    assert.equal(calls[7].headers["X-CSRF-Token"], "test-csrf");
    assert.ok(calls.every((call) => call.credentials === "same-origin"));
  } finally { globalThis.fetch = originalFetch; }
});
test("StockQA API rejects invalid IDs, cursors and questions before sending", async () => {
  assert.throws(() => getStockQAConversation({}, "../bad"), /会话 ID/);
  await assert.rejects(() => listStockQAMessages({}, "conv_0123456789abcdef0123456789abcdef", { afterSequence: -1 }), /游标/);
  await assert.rejects(() => askStockQAQuestion({}, "conv_0123456789abcdef0123456789abcdef", "   "), /问题不能为空/);
  await assert.rejects(() => askStockQAQuestion({}, "conv_0123456789abcdef0123456789abcdef", "问".repeat(4001)), /4000/);
});
