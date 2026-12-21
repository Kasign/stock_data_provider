import test from "node:test";
import assert from "node:assert/strict";
import {
  projectNotificationChannel,
  projectNotificationSubscription,
  projectQuantPolicy,
  projectRuntimeConfig,
  projectLLMProbe,
  projectDataPolicy,
  NOTIFICATION_EVENT_TYPES
} from "../src/admin-config-view.js";

test("通知渠道投影只显示真实字段，不伪造凭据或能力", () => {
  const view = projectNotificationChannel({
    schema_version: "1.0.0",
    configuration: {
      channel_ref: "wecom-primary",
      config_version: 3,
      channel_kind: "wecom_group_bot",
      enabled: true,
      secret_ref: "env://NOTIFICATION_WECOM_PRIMARY",
      capabilities: { supports_idempotency: "unsupported" },
      retryable_error_codes: ["timeout"]
    },
    digest: "sha256:abc",
    duplicate: false
  });
  assert.equal(view.channelRef, "wecom-primary");
  assert.equal(view.channelKind, "wecom_group_bot");
  assert.equal(view.configVersion, 3);
  assert.equal(view.enabled, true);
  assert.equal(view.secretRef, "env://NOTIFICATION_WECOM_PRIMARY");
  assert.equal(view.digest, "sha256:abc");
  assert.equal(view.idempotency, "unsupported");
  assert.equal(view.hasSecretValue, false);
  assert.deepEqual(view.retryableErrorCodes, ["timeout"]);
});

test("通知渠道投影拒绝非 1.0.0 包络与结构不符", () => {
  assert.throws(() => projectNotificationChannel({ schema_version: "2.0.0" }), /1\.0\.0/);
  assert.throws(() => projectNotificationChannel({ schema_version: "1.0.0", configuration: null }), /configuration/);
  assert.throws(() => projectNotificationChannel(null), /对象/);
});

test("通知渠道投影拒绝缺失或非正 config_version", () => {
  const base = { schema_version: "1.0.0", configuration: { channel_ref: "c", channel_kind: "k", enabled: true, capabilities: {} } };
  assert.throws(() => projectNotificationChannel(base), /config_version/);
  assert.throws(() => projectNotificationChannel({
    schema_version: "1.0.0",
    configuration: { channel_ref: "c", channel_kind: "k", enabled: true, config_version: 0, capabilities: {} }
  }), /config_version/);
});

test("订阅投影保留版本与状态，filters 只显示是否存在", () => {
  const view = projectNotificationSubscription({
    schema_version: "1.0.0",
    subscription: {
      subscription_id: "sub-1", version: 3, status: "active",
      event_type: "researchflow.run.terminal", channel_ref: "wecom-primary",
      template_id: "researchflow-run-terminal", effective_at: "2026-12-05T08:00:00Z"
    }
  });
  assert.equal(view.subscriptionId, "sub-1");
  assert.equal(view.version, 3);
  assert.equal(view.status, "active");
  assert.equal(view.eventType, "researchflow.run.terminal");
  assert.equal(view.channelRef, "wecom-primary");
  assert.equal(view.effectiveAt, "2026-12-05T08:00:00Z");
  assert.equal(view.hasFilters, false);
});

test("订阅投影接受服务端三态状态 active/paused/disabled", () => {
  for (const status of ["active", "paused", "disabled"]) {
    const view = projectNotificationSubscription({
      schema_version: "1.0.0",
      subscription: {
        subscription_id: "sub-1", version: 1, status,
        event_type: "researchflow.run.terminal", channel_ref: "c", template_id: "t"
      }
    });
    assert.equal(view.status, status);
  }
  assert.throws(() => projectNotificationSubscription({
    schema_version: "1.0.0",
    subscription: {
      subscription_id: "sub-1", version: 1, status: "inactive",
      event_type: "researchflow.run.terminal", channel_ref: "c", template_id: "t"
    }
  }), /status/);
});

test("内置事件类型白名单固定为文档登记的三种", () => {
  assert.deepEqual([...NOTIFICATION_EVENT_TYPES].sort(), [
    "quant.risk_decision.changed",
    "research.event.lifecycle_changed",
    "researchflow.run.terminal"
  ].sort());
  assert.throws(() => projectNotificationSubscription({
    schema_version: "1.0.0",
    subscription: { subscription_id: "s", event_type: "unknown.event" }
  }), /event_type/);
});

test("Quant 策略投影区分 enabled 与 snapshot_ref 缺失", () => {
  const enabled = projectQuantPolicy({ schema_version: "1.0.0", version: 2, enabled: true, snapshot_ref: "snap-1" });
  assert.deepEqual(enabled, { version: 2, enabled: true, snapshotRef: "snap-1" });
  const disabled = projectQuantPolicy({ schema_version: "1.0.0", version: 1, enabled: false });
  assert.deepEqual(disabled, { version: 1, enabled: false, snapshotRef: "—" });
  assert.throws(() => projectQuantPolicy({ schema_version: "1.0.0", version: "1" }), /version/);
});

test("Data 策略投影保留三类字段且不推断权限", () => {
  const view = projectDataPolicy({
    schema_version: "1.0.0",
    policy_type: "market-data.authorization-policy",
    policy_ref: "dailybars-v2-access",
    policy_version: "v3",
    payload_hash: "hash-1",
    created_at: "2026-12-05T08:00:00Z",
    policy: {
      schema_version: "1.0.0", status: "approved",
      allowed_subjects: ["owner"], allowed_purposes: ["internal_personal_research"],
      required_scopes: ["daily-bars.read"], effective_at: "2026-12-05T00:00:00Z"
    }
  });
  assert.equal(view.policyRef, "dailybars-v2-access");
  assert.equal(view.policyVersion, "v3");
  assert.equal(view.status, "approved");
  assert.deepEqual(view.allowedSubjects, ["owner"]);
  assert.deepEqual(view.allowedPurposes, ["internal_personal_research"]);
  assert.deepEqual(view.requiredScopes, ["daily-bars.read"]);
  assert.equal(view.expiresAt, "—");
  assert.equal(view.payloadHash, "hash-1");
});

test("Data 策略投影拒绝非 approved/revoked 状态", () => {
  assert.throws(() => projectDataPolicy({
    schema_version: "1.0.0", policy: { schema_version: "1.0.0", status: "unknown" }
  }), /status/);
});

test("运行配置投影回显 LLM 与渠道生效事实", () => {
  const view = projectRuntimeConfig({
    schema_version: "1.0.0",
    llm: {
      configured: true,
      provider_id: "gateway-local",
      protocol: "openai_responses",
      base_url_host: "llm.internal.example",
      default_model: "model-local",
      allowed_models: ["model-local"],
      api_key_configured: true,
      stream_enabled: false,
      capability_valid_until: "2026-12-05T20:00:00Z",
      capability_expired: false
    },
    notification: {
      configuration_available: true,
      worker_assembled: true,
      channels: [{
        channel_ref: "wecom-primary",
        channel_kind: "wecom_group_bot",
        config_version: 2,
        enabled: true,
        secret_ref: "env://NOTIFICATION_WECOM_PRIMARY",
        secret_configured: true
      }]
    }
  });
  assert.equal(view.llm.configured, true);
  assert.equal(view.llm.providerId, "gateway-local");
  assert.equal(view.llm.baseUrlHost, "llm.internal.example");
  assert.equal(view.llm.apiKeyConfigured, true);
  assert.equal(view.llm.capabilityExpired, false);
  assert.equal(view.notification.configurationAvailable, true);
  assert.equal(view.notification.workerAssembled, true);
  assert.equal(view.notification.channels.length, 1);
  assert.equal(view.notification.channels[0].secretConfigured, true);
});

test("运行配置投影对未配置 LLM 与空渠道保持空数组", () => {
  const view = projectRuntimeConfig({
    schema_version: "1.0.0",
    llm: { configured: false, allowed_models: [], api_key_configured: false },
    notification: { configuration_available: false, worker_assembled: false, channels: [] }
  });
  assert.equal(view.llm.configured, false);
  assert.deepEqual(view.llm.allowedModels, []);
  assert.equal(view.llm.providerId, "—");
  assert.equal(view.notification.configurationAvailable, false);
  assert.equal(view.notification.workerAssembled, false);
  assert.deepEqual(view.notification.channels, []);
});

test("运行配置投影拒绝结构不符的响应", () => {
  assert.throws(() => projectRuntimeConfig({ schema_version: "1.0.0", llm: null }), /llm/);
  assert.throws(() => projectRuntimeConfig({
    schema_version: "1.0.0",
    llm: { configured: true, api_key_configured: true, allowed_models: [] },
    notification: { channels: "none" }
  }), /channels/);
  assert.throws(() => projectRuntimeConfig({
    schema_version: "1.0.0",
    llm: { configured: true, api_key_configured: true, allowed_models: [] },
    notification: { channels: [{ channel_ref: "c", channel_kind: "k", config_version: 0, enabled: true, secret_configured: true }] }
  }), /config_version/);
});

test("LLM 自检投影保留通过事实与脱敏身份字段", () => {
  const view = projectLLMProbe({
    schema_version: "1.0.0",
    pass: true,
    status: "completed",
    provider_id: "gateway-local",
    model_requested: "model-local",
    model_actual: "model-local-v2",
    model_version: "2026-12",
    response_id: "resp-1",
    output_chars: 2,
    checked_at: "2026-12-05T12:00:00Z"
  });
  assert.equal(view.pass, true);
  assert.equal(view.reasonText, "网关真实调用通过");
  assert.equal(view.modelActual, "model-local-v2");
  assert.equal(view.responseId, "resp-1");
  assert.equal(view.checkedAt, "2026-12-05T12:00:00Z");
});

test("LLM 自检投影把未通过原因映射为稳定文案，不把未配置写成已连通", () => {
  const notConfigured = projectLLMProbe({ schema_version: "1.0.0", pass: false, reason: "llm_gateway_not_configured" });
  assert.equal(notConfigured.pass, false);
  assert.match(notConfigured.reasonText, /未配置/);
  const callFailed = projectLLMProbe({ schema_version: "1.0.0", pass: false, reason: "gateway_call_failed" });
  assert.match(callFailed.reasonText, /调用失败/);
  const unknown = projectLLMProbe({ schema_version: "1.0.0", pass: false, reason: "custom_reason" });
  assert.equal(unknown.reasonText, "custom_reason");
  const noReason = projectLLMProbe({ schema_version: "1.0.0", pass: false });
  assert.equal(noReason.reasonText, "自检未通过");
});

test("LLM 自检投影拒绝版本不符或缺 pass 的响应", () => {
  assert.throws(() => projectLLMProbe({ schema_version: "2.0.0", pass: true }), /版本/);
  assert.throws(() => projectLLMProbe({ schema_version: "1.0.0" }), /pass/);
  assert.throws(() => projectLLMProbe(null), /响应/);
});
