import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const binding = await readFile(new URL("../src/admin-config-bindings.js", import.meta.url), "utf8");
const index = await readFile(new URL("../index.html", import.meta.url), "utf8");
const app = await readFile(new URL("../src/app.js", import.meta.url), "utf8");

test("管理配置绑定只消费真实 API helper，不写死 supported", () => {
  for (const name of [
    "getNotificationChannel",
    "publishNotificationChannelVersion",
    "createNotificationSubscription", "getNotificationSubscription",
    "appendNotificationSubscriptionVersion",
    "getQuantResultAccessPolicy", "getDailyBarsAccessPolicy",
    "getSecurityStatusFactsAccessPolicy", "getOrderBookFactsAccessPolicy"
  ]) {
    assert.match(binding, new RegExp(name), "缺少 helper 消费：" + name);
  }
  assert.doesNotMatch(binding, /supported:\s*true/);
});

test("通知渠道/订阅写操作仅在查询成功后启用，且用乐观锁版本回填", () => {
  assert.match(binding, /currentChannel/);
  assert.match(binding, /currentSubscription/);
  assert.match(binding, /expected_current_version:\s*expected/);
  assert.match(binding, /config_version:\s*expected \+ 1/);
  // 追加订阅版本必须用查询到的 version 作为乐观锁，而非写死 0。
  assert.match(binding, /expected_current_version:\s*expected,\s*\n\s*status:\s*nextStatus/);
});

test("管理配置不伪造列表、不显示凭据明文", () => {
  assert.doesNotMatch(binding, /mock|示例数据|fake/i);
  assert.match(binding, /hasSecretValue/);
});

test("设置页提供管理配置查询容器", () => {
  for (const id of [
    "admin-channel-ref", "admin-channel-query", "admin-channel-result",
    "admin-channel-version", "admin-channel-enabled", "admin-channel-publish",
    "admin-subscription-id", "admin-subscription-query", "admin-subscription-result",
    "admin-subscription-next-status", "admin-subscription-append",
    "admin-policy-result"
  ]) {
    assert.match(index, new RegExp('id="' + id + '"'), "index.html 缺少容器：" + id);
  }
});

test("app.js 接入管理配置绑定并在进入设置页时读取真实策略", () => {
  assert.match(app, /admin-config-bindings\.js/);
  assert.match(app, /bindAdminConfig\(/);
  assert.match(app, /nextView === "settings" && previousView !== nextView[\s\S]*?adminConfig\.refreshPolicies\(\)/);
  assert.match(app, /state\.ownerSessionAuthenticated\) void adminConfig\.refreshPolicies\(\)/);
});

test("管理配置分区文案不再声称 API 待接入", () => {
  const section = index.slice(
    index.indexOf('id="settings-notification-section"'),
    index.indexOf('id="settings-scheduler-section"')
  );
  assert.doesNotMatch(section, /服务端尚未提供通知渠道管理/);
  assert.doesNotMatch(section, /服务端渠道 CRUD 与凭据加密托管尚未实现/);
});
