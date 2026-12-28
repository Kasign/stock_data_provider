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
    "runtime-llm-summary", "runtime-llm-provider", "runtime-llm-model",
    "runtime-llm-models", "runtime-llm-host", "runtime-llm-credential",
    "runtime-llm-capability", "runtime-notification-summary",
    "runtime-notification-channels", "runtime-config-refresh",
    "runtime-notification-refresh",
    "runtime-llm-probe", "runtime-llm-probe-status", "runtime-llm-probe-result",
    "runtime-llm-probe-summary", "runtime-llm-probe-model",
    "runtime-llm-probe-response", "runtime-llm-probe-time"
  ]) {
    assert.match(index, new RegExp('id="' + id + '"'), "index.html 缺少容器：" + id);
  }
});

test("app.js 接入管理配置绑定并保留兼容的设置页刷新入口", () => {
  assert.match(app, /admin-config-bindings\.js/);
  assert.match(app, /bindAdminConfig\(/);
  assert.match(app, /nextView === "settings" && previousView !== nextView[\s\S]*?adminConfig\.refreshPolicies\(\)/);
  // 认证后才读取：单行或块结构都接受，但必须落在 ownerSessionAuthenticated 分支内。
  assert.match(app, /if \(state\.ownerSessionAuthenticated\) \{[\s\S]{0,200}adminConfig\.refreshPolicies\(\)/);
});

test("管理配置分区文案不再声称 API 待接入", () => {
  const section = index.slice(
    index.indexOf('id="settings-notification-section"'),
    index.indexOf('id="settings-scheduler-section"')
  );
  assert.doesNotMatch(section, /服务端尚未提供通知渠道管理/);
  assert.doesNotMatch(section, /服务端渠道 CRUD 与凭据加密托管尚未实现/);
});

test("运行配置绑定只消费真实 API，并在进入设置页时读取", () => {
  assert.match(binding, /getRuntimeConfig/);
  assert.match(binding, /projectRuntimeConfig/);
  assert.match(binding, /refreshRuntimeConfig/);
  assert.match(binding, /runtime-notification-channels/);
  assert.match(app, /adminConfig\.refreshRuntimeConfig\(\)/);
  // 不得把未配置写成已启用，也不得在凭据缺失时声称已就绪。
  assert.doesNotMatch(binding, /secret_configured:\s*true/);
});

test("网关自检绑定只在 Owner 点击时发起，且不伪造通过", () => {
  assert.match(binding, /probeLLMGateway/);
  assert.match(binding, /projectLLMProbe/);
  assert.match(binding, /runLLMProbe/);
  assert.match(binding, /runtime-llm-probe/);
  // 自检结果必须来自服务端 pass 字段，不得在绑定层写死通过。
  assert.doesNotMatch(binding, /pass:\s*true/);
});


test("内部数据授权策略不作为普通用户设置项暴露", () => {
  for (const id of ["admin-policy-refresh", "admin-policy-result", "admin-policy-quant-publish", "admin-policy-quant-revoke"]) {
    assert.doesNotMatch(index, new RegExp('id="' + id + '"'));
  }
  assert.doesNotMatch(binding, /getQuantResultAccessPolicy|publishQuantResultAccessPolicy|revokeQuantResultAccessPolicy/);
});
