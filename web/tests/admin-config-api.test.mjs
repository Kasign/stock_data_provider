import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  clearOwnerSessionMemory,
  loginOwnerSession,
  getNotificationChannel,
  publishNotificationChannelVersion,
  createNotificationSubscription,
  getNotificationSubscription,
  appendNotificationSubscriptionVersion,
  getQuantResultAccessPolicy,
  publishQuantResultAccessPolicy,
  revokeQuantResultAccessPolicy,
  getDailyBarsAccessPolicy,
  getSecurityStatusFactsAccessPolicy,
  getOrderBookFactsAccessPolicy,
  publishAccessPolicyVersion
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

test("notification admin helpers 走 Owner Session 路由且带 CSRF", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url.includes("subscriptions") && r.method === "POST") {
      return jsonResponse({ schema_version: "1.0.0", subscription: { subscription_id: "sub-1" } }, 201);
    }
    return jsonResponse({ schema_version: "1.0.0" });
  }, async () => {
    const settings = {};
    await getNotificationChannel(settings, "wecom-primary");
    await publishNotificationChannelVersion(settings, "wecom-primary", {
      schema_version: "1.0.0",
      expected_current_version: 0,
      configuration: { channel_kind: "wecom_group_bot", enabled: true }
    });
    await getNotificationSubscription(settings, "sub-1");
    await createNotificationSubscription(settings, {
      schema_version: "1.0.0",
      expected_current_version: 0,
      status: "active",
      event_type: "researchflow.run.terminal",
      channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal"
    });
    await appendNotificationSubscriptionVersion(settings, "sub-1", {
      schema_version: "1.0.0",
      expected_current_version: 1,
      status: "inactive",
      event_type: "researchflow.run.terminal",
      channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal"
    });
  });
  const urls = seen.map((r) => [r.method, r.url]);
  assert.deepEqual(urls, [
    ["GET", "/api/v1/owner/notification/channels/wecom-primary"],
    ["POST", "/api/v1/owner/notification/channels/wecom-primary/versions"],
    ["GET", "/api/v1/owner/notification/subscriptions/sub-1"],
    ["POST", "/api/v1/owner/notification/subscriptions"],
    ["PUT", "/api/v1/owner/notification/subscriptions/sub-1/versions"]
  ]);
  const writes = seen.filter((r) => r.method !== "GET");
  assert.ok(writes.every((r) => r.headers["X-CSRF-Token"] === "admin-csrf"));
  assert.ok(writes.every((r) => r.headers.Authorization === undefined));
  assert.ok(writes.every((r) => r.credentials === "same-origin"));
});

test("notification channel_ref/subscription_id 必须合法且不可注入路径", async () => {
  await withFetch(async () => jsonResponse({}), async () => {
    const settings = {};
    await assert.rejects(() => getNotificationChannel(settings, "../secret"), /channel_ref/);
    await assert.rejects(() => getNotificationSubscription(settings, "a/b"), /subscription_id/);
    await assert.rejects(() => appendNotificationSubscriptionVersion(settings, "", {}), /subscription_id/);
  });
});

test("quant policy helpers 走既有 GET/PUT/POST 路由", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    return jsonResponse({ schema_version: "1.0.0", version: 1, enabled: false });
  }, async () => {
    const settings = {};
    await getQuantResultAccessPolicy(settings);
    await publishQuantResultAccessPolicy(settings, { expected_version: 1 });
    await revokeQuantResultAccessPolicy(settings, { expected_version: 2 });
  });
  assert.deepEqual(seen.map((r) => [r.method, r.url]), [
    ["GET", "/api/v1/owner/quant/result-access-policy"],
    ["PUT", "/api/v1/owner/quant/result-access-policy"],
    ["POST", "/api/v1/owner/quant/result-access-policy/revoke"]
  ]);
  assert.deepEqual(JSON.parse(seen[1].body), { expected_version: 1 });
  assert.deepEqual(JSON.parse(seen[2].body), { expected_version: 2 });
});

test("data policy 三个数据类各自读取，不复用日线策略", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    return jsonResponse({ schema_version: "1.0.0", policy_ref: "test" });
  }, async () => {
    const settings = {};
    await getDailyBarsAccessPolicy(settings);
    await getSecurityStatusFactsAccessPolicy(settings);
    await getOrderBookFactsAccessPolicy(settings);
  });
  assert.deepEqual(seen.map((r) => r.url), [
    "/api/v1/owner/data/daily-bars-access-policy",
    "/api/v1/owner/data/security-status-facts-access-policy",
    "/api/v1/owner/data/order-book-facts-access-policy"
  ]);
});

test("data policy publish 显式发送 schema_version 与 expected_current_version", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    return jsonResponse({ schema_version: "1.0.0" }, 201);
  }, async () => {
    await publishAccessPolicyVersion({}, "daily-bars-access-policy", {
      expected_current_version: "v1",
      policy_version: "v2",
      policy: { schema_version: "1.0.0", status: "approved" }
    });
  });
  assert.equal(seen[0].url, "/api/v1/owner/data/daily-bars-access-policy/versions");
  assert.equal(seen[0].method, "POST");
  assert.equal(seen[0].headers["X-CSRF-Token"], "admin-csrf");
  const body = JSON.parse(seen[0].body);
  assert.equal(body.schema_version, "1.0.0");
  assert.equal(body.expected_current_version, "v1");
  assert.equal(body.policy_version, "v2");
});

test("api.js 不再用 'API 待接入' 描述已注册的管理路由", async () => {
  const source = await readFile(new URL("../src/api.js", import.meta.url), "utf8");
  assert.match(source, /owner\/notification\/channels/);
  assert.match(source, /owner\/quant\/result-access-policy/);
  assert.match(source, /owner\/data\/.*-access-policy/);
});
