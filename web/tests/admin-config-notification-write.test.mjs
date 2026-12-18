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

function channelResponse(version, enabled) {
  return jsonResponse({
    schema_version: "1.0.0",
    configuration: {
      channel_ref: "wecom-primary",
      config_version: version,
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

function subscriptionResponse(version, status) {
  return jsonResponse({
    schema_version: "1.0.0",
    subscription: {
      subscription_id: "sub-1", version, status,
      event_type: "researchflow.run.terminal", channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal", effective_at: "2026-12-05T08:00:00Z"
    }
  });
}

test("发布渠道版本：用当前 config_version 作为 expected_current_version 并回填完整配置", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url === "/api/v1/owner/notification/channels/wecom-primary" && r.method === "GET") {
      return channelResponse(3, true);
    }
    if (r.url === "/api/v1/owner/notification/channels/wecom-primary/versions" && r.method === "POST") {
      return channelResponse(4, false);
    }
    return jsonResponse({ ok: true });
  }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    doc.querySelector("#admin-channel-ref").value = "wecom-primary";
    await doc.querySelector("#admin-channel-query").click();
    doc.querySelector("#admin-channel-enabled").value = "false";
    await doc.querySelector("#admin-channel-publish").click();
  });
  const publish = seen.find((r) => r.url === "/api/v1/owner/notification/channels/wecom-primary/versions" && r.method === "POST");
  assert.ok(publish, "缺少渠道版本发布 POST 请求");
  const body = JSON.parse(publish.body);
  assert.equal(body.schema_version, "1.0.0");
  assert.equal(body.expected_current_version, 3);
  assert.equal(body.configuration.channel_ref, "wecom-primary");
  assert.equal(body.configuration.config_version, 4);
  assert.equal(body.configuration.channel_kind, "wecom_group_bot");
  assert.equal(body.configuration.enabled, false);
  assert.equal(body.configuration.secret_ref, "env://NOTIFICATION_WECOM_PRIMARY");
  assert.deepEqual(body.configuration.retryable_error_codes, ["timeout"]);
  assert.ok(publish.headers["X-CSRF-Token"] === "admin-csrf");
});

test("发布渠道版本：未查询时拒绝，不发出写请求", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => { seen.push(r); return jsonResponse({ ok: true }); }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    await doc.querySelector("#admin-channel-publish").click();
  });
  const publish = seen.find((r) => r.url.includes("/versions"));
  assert.ok(!publish, "未查询渠道时不应发出发布请求");
  assert.match(doc.querySelector("#admin-channel-publish-status").textContent, /请先成功查询/);
});

test("追加订阅版本：用当前 version 作为 expected_current_version 并切换状态", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url === "/api/v1/owner/notification/subscriptions/sub-1" && r.method === "GET") {
      return subscriptionResponse(5, "active");
    }
    if (r.url === "/api/v1/owner/notification/subscriptions/sub-1/versions" && r.method === "PUT") {
      return subscriptionResponse(6, "paused");
    }
    return jsonResponse({ ok: true });
  }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    doc.querySelector("#admin-subscription-id").value = "sub-1";
    await doc.querySelector("#admin-subscription-query").click();
    doc.querySelector("#admin-subscription-next-status").value = "paused";
    await doc.querySelector("#admin-subscription-append").click();
  });
  const append = seen.find((r) => r.url === "/api/v1/owner/notification/subscriptions/sub-1/versions" && r.method === "PUT");
  assert.ok(append, "缺少订阅版本追加 PUT 请求");
  const body = JSON.parse(append.body);
  assert.equal(body.schema_version, "1.0.0");
  assert.equal(body.expected_current_version, 5);
  assert.equal(body.status, "paused");
  assert.equal(body.event_type, "researchflow.run.terminal");
  assert.equal(body.channel_ref, "wecom-primary");
  assert.equal(body.template_id, "researchflow-run-terminal");
  assert.ok(append.headers["X-CSRF-Token"] === "admin-csrf");
});

test("追加订阅版本：未查询时拒绝，不发出写请求", async () => {
  const doc = makeDoc();
  const seen = [];
  await withFetch(async (r) => { seen.push(r); return jsonResponse({ ok: true }); }, async () => {
    const binding = bindAdminConfig({ document: doc, settings: {} });
    await doc.querySelector("#admin-subscription-append").click();
  });
  const append = seen.find((r) => r.url.includes("/versions"));
  assert.ok(!append, "未查询订阅时不应发出追加请求");
  assert.match(doc.querySelector("#admin-subscription-append-status").textContent, /请先成功查询/);
});
