// 服务端管理配置的只读投影：只展示后端真实返回的字段，缺字段显示占位，
// 不推断权限、不伪造凭据、不补造事件类型。所有投影失败即抛错，由调用方呈现错误态。

export const NOTIFICATION_EVENT_TYPES = Object.freeze([
  "researchflow.run.terminal",
  "research.event.lifecycle_changed",
  "quant.risk_decision.changed"
]);

function requireObject(value, name) {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    throw new Error(`${name} 必须是对象。`);
  }
  return value;
}

function requireEnvelope(response, name) {
  const envelope = requireObject(response, name);
  if (envelope.schema_version !== "1.0.0") throw new Error(`${name} 版本必须是 1.0.0。`);
  return envelope;
}

function nonEmptyString(value, name) {
  if (typeof value !== "string" || !value.trim()) throw new Error(`${name} 必须是非空字符串。`);
  return value;
}

function optionalString(value, fallback = "—") {
  return typeof value === "string" && value ? value : fallback;
}

function stringList(value, name) {
  if (!Array.isArray(value) || value.some((item) => typeof item !== "string")) {
    throw new Error(`${name} 必须是字符串数组。`);
  }
  return [...value];
}

export function projectNotificationChannel(response) {
  const envelope = requireEnvelope(response, "通知渠道响应");
  const config = requireObject(envelope.configuration, "通知渠道 configuration");
  const channelRef = nonEmptyString(config.channel_ref, "channel_ref");
  const channelKind = nonEmptyString(config.channel_kind, "channel_kind");
  if (typeof config.enabled !== "boolean") throw new Error("通知渠道 enabled 必须是布尔值。");
  const capabilities = requireObject(config.capabilities, "通知渠道 capabilities");
  const idempotency = optionalString(capabilities.supports_idempotency);
  return {
    channelRef,
    channelKind,
    enabled: config.enabled,
    secretRef: optionalString(config.secret_ref),
    digest: nonEmptyString(envelope.digest, "digest"),
    duplicate: envelope.duplicate === true,
    idempotency,
    // Secret 明文永不由服务端返回；此标志只说明存在引用，不代表可读取凭据。
    hasSecretValue: false
  };
}

export function projectNotificationSubscription(response) {
  const envelope = requireEnvelope(response, "通知订阅响应");
  const subscription = requireObject(envelope.subscription, "通知订阅 subscription");
  const subscriptionId = nonEmptyString(subscription.subscription_id, "subscription_id");
  const eventType = nonEmptyString(subscription.event_type, "event_type");
  if (!NOTIFICATION_EVENT_TYPES.includes(eventType)) {
    throw new Error("event_type 不在内置事件白名单中。");
  }
  if (!Number.isInteger(subscription.version) || subscription.version < 1) {
    throw new Error("subscription.version 必须是正整数。");
  }
  const status = nonEmptyString(subscription.status, "status");
  if (!["active", "inactive"].includes(status)) throw new Error("subscription.status 不受支持。");
  return {
    subscriptionId,
    version: subscription.version,
    status,
    eventType,
    channelRef: nonEmptyString(subscription.channel_ref, "channel_ref"),
    templateId: nonEmptyString(subscription.template_id, "template_id"),
    effectiveAt: optionalString(subscription.effective_at),
    hasFilters: subscription.filters !== undefined && subscription.filters !== null &&
      !(typeof subscription.filters === "string" && subscription.filters === "")
  };
}

export function projectQuantPolicy(response) {
  const envelope = requireEnvelope(response, "Quant 策略响应");
  if (!Number.isInteger(envelope.version) || envelope.version < 0) {
    throw new Error("Quant 策略 version 必须是非负整数。");
  }
  if (typeof envelope.enabled !== "boolean") throw new Error("Quant 策略 enabled 必须是布尔值。");
  return {
    version: envelope.version,
    enabled: envelope.enabled,
    snapshotRef: optionalString(envelope.snapshot_ref)
  };
}

export function projectDataPolicy(response) {
  const envelope = requireEnvelope(response, "Data 策略响应");
  const policy = requireObject(envelope.policy, "Data 策略 policy");
  if (policy.schema_version !== "1.0.0") throw new Error("Data 策略 policy 版本必须是 1.0.0。");
  if (!["approved", "revoked"].includes(policy.status)) throw new Error("Data 策略 status 不受支持。");
  return {
    policyType: optionalString(envelope.policy_type),
    policyRef: optionalString(envelope.policy_ref),
    policyVersion: optionalString(envelope.policy_version),
    payloadHash: optionalString(envelope.payload_hash),
    createdAt: optionalString(envelope.created_at),
    status: policy.status,
    allowedSubjects: stringList(policy.allowed_subjects, "allowed_subjects"),
    allowedPurposes: stringList(policy.allowed_purposes, "allowed_purposes"),
    requiredScopes: stringList(policy.required_scopes, "required_scopes"),
    effectiveAt: optionalString(policy.effective_at),
    expiresAt: optionalString(policy.expires_at)
  };
}
