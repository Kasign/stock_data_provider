import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  clearOwnerSessionMemory,
  loginOwnerSession,
  getNotificationChannel,
  saveNotificationChannel,
  createNotificationSubscription,
  getNotificationSubscription,
  updateNotificationSubscription,
  getDailyBarsAccessPolicy,
  getSecurityStatusFactsAccessPolicy,
  getOrderBookFactsAccessPolicy,
  getCrossSectionalResearchAccessPolicy,
  saveAccessPolicy
} from "../src/api.js";

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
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

test("notification admin helpers 走 Owner Session 路由且带 CSRF", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    if (r.url.includes("subscriptions") && r.method === "POST") {
      return jsonResponse({ subscription: { subscription_id: "sub-1" } }, 201);
    }
    return jsonResponse({});
  }, async () => {
    const settings = {};
    await getNotificationChannel(settings, "wecom-primary");
    await saveNotificationChannel(settings, "wecom-primary", {
      configuration: { channel_kind: "wecom_group_bot", enabled: true }
    });
    await getNotificationSubscription(settings, "sub-1");
    await createNotificationSubscription(settings, {
      status: "active",
      event_type: "researchflow.run.terminal",
      channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal"
    });
    await updateNotificationSubscription(settings, "sub-1", {
      status: "paused",
      event_type: "researchflow.run.terminal",
      channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal"
    });
  });
  const urls = seen.map((r) => [r.method, r.url]);
  assert.deepEqual(urls, [
    ["GET", "/api/owner/notification/channels/wecom-primary"],
    ["PUT", "/api/owner/notification/channels/wecom-primary"],
    ["GET", "/api/owner/notification/subscriptions/sub-1"],
    ["POST", "/api/owner/notification/subscriptions"],
    ["PUT", "/api/owner/notification/subscriptions/sub-1"]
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
    await assert.rejects(() => updateNotificationSubscription(settings, "", {}), /subscription_id/);
  });
});

test("data policy 各数据类独立读取，不复用日线策略", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    return jsonResponse({ policy_ref: "test" });
  }, async () => {
    const settings = {};
    await getDailyBarsAccessPolicy(settings);
    await getSecurityStatusFactsAccessPolicy(settings);
    await getOrderBookFactsAccessPolicy(settings);
    await getCrossSectionalResearchAccessPolicy(settings);
  });
  assert.deepEqual(seen.map((r) => r.url), [
    "/api/owner/data/daily-bars-access-policy",
    "/api/owner/data/security-status-facts-access-policy",
    "/api/owner/data/order-book-facts-access-policy",
    "/api/owner/data/cross-sectional-research-access-policy"
  ]);
});

test("data policy save 覆盖当前资源且不发送版本字段", async () => {
  const seen = [];
  await withFetch(async (r) => {
    seen.push(r);
    return jsonResponse({});
  }, async () => {
    await saveAccessPolicy({}, "daily-bars-access-policy", {
      policy: { status: "approved" }
    });
    await saveAccessPolicy({}, "cross-sectional-research-access-policy", {
      policy: { status: "approved" }
    });
  });
  assert.equal(seen[0].url, "/api/owner/data/daily-bars-access-policy");
  assert.equal(seen[0].method, "PUT");
  assert.equal(seen[0].headers["X-CSRF-Token"], "admin-csrf");
  assert.equal(seen[1].url, "/api/owner/data/cross-sectional-research-access-policy");
  assert.equal(seen[1].method, "PUT");
  assert.equal(seen[1].headers["X-CSRF-Token"], "admin-csrf");
  const body = JSON.parse(seen[0].body);
  assert.equal("schema_version" in body, false);
  assert.equal("expected_current_version" in body, false);
  assert.equal("policy_version" in body, false);
});

test("api.js 不再用 'API 待接入' 描述已注册的管理路由", async () => {
  const source = await readFile(new URL("../src/api.js", import.meta.url), "utf8");
  assert.match(source, /owner\/notification\/channels/);
  assert.doesNotMatch(source, /owner\/quant\/result-access-policy/);
  assert.match(source, /owner\/data\/.*-access-policy/);
});
