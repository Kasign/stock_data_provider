import test from "node:test";
import assert from "node:assert/strict";
import { bindAdminConfig } from "../src/admin-config-bindings.js";
import { clearOwnerSessionMemory, loginOwnerSession } from "../src/api.js";

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

// 增强版 mock DOM：支持 value/textContent/dataset/listeners，以及 disabled 与 setAttribute，
// 以覆盖接线中「查询成功后启用写控件」的逻辑。
function makeDoc() {
  const nodes = new Map();
  function node(id) {
    if (!nodes.has(id)) {
      nodes.set(id, {
        id, value: "", textContent: "", dataset: {}, listeners: {},
        disabled: false, attributes: {},
        addEventListener(type, fn) { this.listeners[type] = fn; },
        setAttribute(name, value) { this.attributes[name] = String(value); },
        getAttribute(name) { return this.attributes[name]; },
        async click() { const fn = this.listeners.click; if (!fn) throw new Error("按钮未绑定 click：" + id); await fn(); }
      });
    }
    return nodes.get(id);
  }
  return {
    querySelector(selector) {
      const match = /^#(.+)$/.exec(selector);
      return match ? node(match[1]) : null;
    },
    querySelectorAll() { return []; }
  };
}

async function withFetch(handler, fn) {
  const originalFetch = globalThis.fetch;
  clearOwnerSessionMemory();
  globalThis.fetch = async (url, init) => {
    const record = { url: String(url), ...init };
    if (record.url === "/api/owner/session" && record.method === "POST") {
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

function channelResponse(enabled) {
  return jsonResponse({
    configuration: {
      channel_ref: "wecom-primary",
      channel_kind: "wecom_group_bot",
      enabled,
      secret_ref: "env://NOTIFICATION_WECOM_PRIMARY",
      capabilities: { supports_idempotency: "unsupported" },
      retryable_error_codes: ["timeout"]
    },
    digest: "sha256:abc",
    duplicate: false
  });
}

function subscriptionResponse(status) {
  return jsonResponse({
    subscription: {
      subscription_id: "sub-1", status,
      event_type: "researchflow.run.terminal", channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal", effective_at: "2026-12-05T08:00:00Z"
    }
  });
}

test("保存当前渠道配置：覆盖当前定义并回填完整配置", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url === "/api/owner/notification/channels/wecom-primary" && r.method === "GET") {
      return channelResponse(true);
    }
    if (r.url === "/api/owner/notification/channels/wecom-primary" && r.method === "PUT") {
      return channelResponse(false);
    }
    return jsonResponse({ ok: true });
  }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    doc.querySelector("#admin-channel-ref").value = "wecom-primary";
    await doc.querySelector("#admin-channel-query").click();
    doc.querySelector("#admin-channel-enabled").value = "false";
    await doc.querySelector("#admin-channel-publish").click();
  });
  const save = seen.find((r) => r.url === "/api/owner/notification/channels/wecom-primary" && r.method === "PUT");
  assert.ok(save, "缺少渠道保存 PUT 请求");
  const body = JSON.parse(save.body);
  assert.equal(body.configuration.channel_ref, "wecom-primary");
  assert.equal(body.configuration.channel_kind, "wecom_group_bot");
  assert.equal(body.configuration.enabled, false);
  assert.equal(body.configuration.secret_ref, "env://NOTIFICATION_WECOM_PRIMARY");
  assert.deepEqual(body.configuration.retryable_error_codes, ["timeout"]);
  assert.equal("config_version" in body.configuration, false);
  assert.equal("expected_current_version" in body, false);
  assert.ok(save.headers["X-CSRF-Token"] === "admin-csrf");
});

test("保存当前渠道配置：未查询时拒绝，不发出写请求", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => { seen.push(r); return jsonResponse({ ok: true }); }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    await doc.querySelector("#admin-channel-publish").click();
  });
  const save = seen.find((r) => r.method === "PUT");
  assert.ok(!save, "未查询渠道时不应发出保存请求");
  assert.match(doc.querySelector("#admin-channel-publish-status").textContent, /请先成功查询/);
});

test("保存当前订阅：覆盖当前定义并切换状态", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url === "/api/owner/notification/subscriptions/sub-1" && r.method === "GET") {
      return subscriptionResponse("active");
    }
    if (r.url === "/api/owner/notification/subscriptions/sub-1" && r.method === "PUT") {
      return subscriptionResponse("paused");
    }
    return jsonResponse({ ok: true });
  }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    doc.querySelector("#admin-subscription-id").value = "sub-1";
    await doc.querySelector("#admin-subscription-query").click();
    doc.querySelector("#admin-subscription-next-status").value = "paused";
    await doc.querySelector("#admin-subscription-append").click();
  });
  const save = seen.find((r) => r.url === "/api/owner/notification/subscriptions/sub-1" && r.method === "PUT");
  assert.ok(save, "缺少订阅保存 PUT 请求");
  const body = JSON.parse(save.body);
  assert.equal(body.status, "paused");
  assert.equal(body.event_type, "researchflow.run.terminal");
  assert.equal(body.channel_ref, "wecom-primary");
  assert.equal(body.template_id, "researchflow-run-terminal");
  assert.equal("expected_current_version" in body, false);
  assert.ok(save.headers["X-CSRF-Token"] === "admin-csrf");
});

test("保存当前订阅：未查询时拒绝，不发出写请求", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => { seen.push(r); return jsonResponse({ ok: true }); }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    await doc.querySelector("#admin-subscription-append").click();
  });
  const save = seen.find((r) => r.method === "PUT");
  assert.ok(!save, "未查询订阅时不应发出保存请求");
  assert.match(doc.querySelector("#admin-subscription-append-status").textContent, /请先成功查询/);
});
