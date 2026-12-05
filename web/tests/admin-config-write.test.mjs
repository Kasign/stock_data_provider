import test from "node:test";
import assert from "node:assert/strict";
import { bindAdminConfig } from "../src/admin-config-bindings.js";
import { clearOwnerSessionMemory, loginOwnerSession } from "../src/api.js";

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function makeDoc() {
  const nodes = new Map();
  function node(id) {
    if (!nodes.has(id)) {
      nodes.set(id, {
        id, value: "", textContent: "", dataset: {}, listeners: {},
        addEventListener(type, fn) { this.listeners[type] = fn; },
        async click() { const fn = this.listeners.click; if (!fn) throw new Error("按钮未绑定 click：" + id); await fn(); }
      });
    }
    return nodes.get(id);
  }
  return {
    querySelector(selector) {
      const match = /^#(.+)$/.exec(selector);
      return match ? node(match[1]) : null;
    }
  };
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

function quantState(version, enabled) {
  return jsonResponse({ schema_version: "1.0.0", version, enabled, snapshot_ref: "snap-1" });
}

test("Quant 策略发布按钮带当前 version 作为 expected_version 发出 PUT", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url === "/api/v1/owner/quant/result-access-policy" && (!r.method || r.method === "GET")) {
      return quantState(7, false);
    }
    if (String(r.url).includes("/owner/data/")) {
      return jsonResponse({ schema_version: "1.0.0", policy: { schema_version: "1.0.0", status: "approved", allowed_subjects: [], allowed_purposes: [], required_scopes: [] } });
    }
    return jsonResponse({ ok: true });
  }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    await binding.refreshPolicies();
    await doc.querySelector("#admin-policy-quant-publish").click();
  });
  const put = seen.find((r) => r.url === "/api/v1/owner/quant/result-access-policy" && r.method === "PUT");
  assert.ok(put, "缺少 Quant 策略发布 PUT 请求");
  assert.deepEqual(JSON.parse(put.body), { expected_version: 7 });
});

test("Quant 策略撤销按钮带当前 version 发出 POST /revoke", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url === "/api/v1/owner/quant/result-access-policy" && (!r.method || r.method === "GET")) {
      return quantState(9, true);
    }
    if (String(r.url).includes("access-policy") && String(r.url).includes("/daily-bars")) {
      return jsonResponse({ schema_version: "1.0.0", policy: { schema_version: "1.0.0", status: "approved", allowed_subjects: [], allowed_purposes: [], required_scopes: [] } });
    }
    if (String(r.url).includes("security-status-facts") || String(r.url).includes("order-book-facts")) {
      return jsonResponse({ schema_version: "1.0.0", policy: { schema_version: "1.0.0", status: "approved", allowed_subjects: [], allowed_purposes: [], required_scopes: [] } });
    }
    return jsonResponse({ ok: true });
  }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    await binding.refreshPolicies();
    await doc.querySelector("#admin-policy-quant-revoke").click();
  });
  const revoke = seen.find((r) => r.url === "/api/v1/owner/quant/result-access-policy/revoke" && r.method === "POST");
  assert.ok(revoke, "缺少 Quant 策略撤销 POST 请求");
  assert.deepEqual(JSON.parse(revoke.body), { expected_version: 9 });
});
