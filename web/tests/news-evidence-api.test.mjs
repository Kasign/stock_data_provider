import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  clearOwnerSessionMemory,
  loginOwnerSession,
  getNewsEvidence,
  listNewsEvidence,
  getServerDiagnostics
} from "../src/api.js";

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

async function withFetch(handler, fn) {
  const originalFetch = globalThis.fetch;
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    if (record.url === "/api/v1/owner/session" && record.method === "POST") {
      return jsonResponse({ csrf_token: "admin-csrf" });
    }
    return handler(record);
  };
  try {
    await loginOwnerSession({}, "admin-password");
    return await fn();
  } finally {
    clearOwnerSessionMemory();
    globalThis.fetch = originalFetch;
  }
}

test("news evidence 单条读取走 GET 且不传 CSRF，列表走 POST 且带 CSRF", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url.includes("/evidence/") && r.method === "GET") {
      return jsonResponse({ schema_version: "1.0.0", resource_kind: "news_evidence", item: { news_id: "news-1" } });
    }
    return jsonResponse({ schema_version: "1.0.0", resource_kind: "news_evidence_page", items: [] });
  }, async () => {
    const settings = {};
    await getNewsEvidence(settings, "news-1");
    await listNewsEvidence(settings, { page_size: 20, filters: {} });
  });
  assert.deepEqual(seen.map((r) => [r.method, r.url]), [
    ["GET", "/api/v1/owner/news/evidence/news-1"],
    ["POST", "/api/v1/owner/news/evidence"]
  ]);
  // 单条读取是 GET，不携带 CSRF；列表是 POST，携带 CSRF 且不携带 Authorization。
  const get = seen[0];
  assert.equal(get.headers["X-CSRF-Token"], undefined);
  const list = seen[1];
  assert.equal(list.headers["X-CSRF-Token"], "admin-csrf");
  assert.equal(list.headers.Authorization, undefined);
  assert.equal(list.credentials, "same-origin");
  const body = JSON.parse(list.body);
  assert.equal(body.page_size, 20);
  assert.deepEqual(body.filters, {});
});

test("news evidence news_id 必须合法且不可注入路径", async () => {
  await withFetch(async () => jsonResponse({}), async () => {
    const settings = {};
    await assert.rejects(() => getNewsEvidence(settings, ""), /News 证据引用无效/);
    await assert.rejects(() => getNewsEvidence(settings, "a".repeat(257)), /News 证据引用无效/);
    await assert.rejects(() => listNewsEvidence(settings, null), /News 证据列表请求必须是对象/);
    await assert.rejects(() => listNewsEvidence(settings, "not-an-object"), /News 证据列表请求必须是对象/);
  });
});

test("api.js 已接入 News 证据只读查询路由", async () => {
  const source = await readFile(new URL("../src/api.js", import.meta.url), "utf8");
  assert.match(source, /owner\/news\/evidence/);
  assert.match(source, /export function getNewsEvidence/);
  assert.match(source, /export function listNewsEvidence/);
});

test("getServerDiagnostics 走统一诊断别名 /api/diagnostics（GET，无 CSRF）", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    return jsonResponse({ schema_version: "1.0.0", diagnostics: { results: [] } });
  }, async () => {
    await getServerDiagnostics({});
  });
  assert.deepEqual(seen.map((r) => [r.method, r.url]), [
    ["GET", "/api/diagnostics"]
  ]);
  assert.equal(seen[0].headers["X-CSRF-Token"], undefined);
  assert.equal(seen[0].credentials, "same-origin");
});
