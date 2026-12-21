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
  if (!Number.isInteger(config.config_version) || config.config_version < 1) {
    throw new Error("通知渠道 config_version 必须是正整数。");
  }
  const capabilities = requireObject(config.capabilities, "通知渠道 capabilities");
  const idempotency = optionalString(capabilities.supports_idempotency);
  // retryable_error_codes 仅服务端校验需要，投影层保留原始值供「发布渠道版本」回填；
  // 不在此展开渲染，避免把服务端字段误当作用户可编辑项。
  const retryableErrorCodes = Array.isArray(config.retryable_error_codes)
    ? config.retryable_error_codes.filter((code) => typeof code === "string")
    : [];
  return {
    channelRef,
    channelKind,
    configVersion: config.config_version,
    enabled: config.enabled,
    secretRef: optionalString(config.secret_ref),
    digest: nonEmptyString(envelope.digest, "digest"),
    duplicate: envelope.duplicate === true,
    idempotency,
    // Secret 明文永不由服务端返回；此标志只说明存在引用，不代表可读取凭据。
    hasSecretValue: false,
    // 发布新版本所需的完整配置快照（capabilities + retryable_error_codes 原样保留）。
    capabilities,
    retryableErrorCodes,
    // 原始 secret_ref：发布回填时保留真实值（可能为空），不用展示占位符「—」。
    rawSecretRef: typeof config.secret_ref === "string" ? config.secret_ref : ""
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
  if (!["active", "paused", "disabled"].includes(status)) throw new Error("subscription.status 不受支持。");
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

export function projectRuntimeConfig(response) {
  const envelope = requireEnvelope(response, "运行配置响应");
  const llm = requireObject(envelope.llm, "运行配置 llm");
  const notification = requireObject(envelope.notification, "运行配置 notification");
  if (typeof llm.configured !== "boolean") throw new Error("运行配置 llm.configured 必须是布尔值。");
  if (typeof llm.api_key_configured !== "boolean") throw new Error("运行配置 llm.api_key_configured 必须是布尔值。");
  const channelsRaw = notification.channels;
  if (!Array.isArray(channelsRaw)) throw new Error("运行配置 notification.channels 必须是数组。");
  const channels = channelsRaw.map((channel) => {
    const value = requireObject(channel, "运行配置 channel");
    const configVersion = value.config_version;
    if (!Number.isInteger(configVersion) || configVersion < 1) {
      throw new Error("运行配置 channel.config_version 必须是正整数。");
    }
    if (typeof value.enabled !== "boolean") throw new Error("运行配置 channel.enabled 必须是布尔值。");
    if (typeof value.secret_configured !== "boolean") {
      throw new Error("运行配置 channel.secret_configured 必须是布尔值。");
    }
    return {
      channelRef: nonEmptyString(value.channel_ref, "channel_ref"),
      channelKind: nonEmptyString(value.channel_kind, "channel_kind"),
      configVersion,
      enabled: value.enabled,
      secretRef: optionalString(value.secret_ref),
      secretConfigured: value.secret_configured
    };
  });
  return {
    llm: {
      configured: llm.configured,
      providerId: optionalString(llm.provider_id),
      protocol: optionalString(llm.protocol),
      baseUrlHost: optionalString(llm.base_url_host),
      defaultModel: optionalString(llm.default_model),
      allowedModels: stringList(llm.allowed_models, "运行配置 llm.allowed_models"),
      apiKeyConfigured: llm.api_key_configured,
      streamEnabled: llm.stream_enabled === true,
      capabilityValidUntil: optionalString(llm.capability_valid_until),
      capabilityExpired: llm.capability_expired === true
    },
    notification: {
      configurationAvailable: notification.configuration_available === true,
      workerAssembled: notification.worker_assembled === true,
      channels
    }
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

const LLM_PROBE_REASON_TEXT = Object.freeze({
  llm_gateway_not_configured: "服务端未配置 LLM Gateway",
  llm_probe_request_invalid: "当前配置或能力证据不可用（可能已过期）",
  llm_probe_unavailable: "服务端缺少共享 HTTP 资源，无法发起自检",
  llm_probe_composition_failed: "无法按当前配置装配网关适配器",
  gateway_call_failed: "网关调用失败（网络、认证或超时）",
  response_status_not_completed: "网关返回的响应未完成",
  llm_identity_incomplete: "响应缺少模型、模型版本或响应 ID",
  empty_output: "网关返回内容为空"
});

// 自检投影只表达「本次真实调用是否通过」，不把未配置或失败解释为已连通。
export function projectLLMProbe(response) {
  const envelope = requireEnvelope(response, "LLM 自检响应");
  if (typeof envelope.pass !== "boolean") throw new Error("LLM 自检 pass 必须是布尔值。");
  const reason = optionalString(envelope.reason, "");
  return {
    pass: envelope.pass,
    reason,
    reasonText: envelope.pass ? "网关真实调用通过" : (LLM_PROBE_REASON_TEXT[reason] || reason || "自检未通过"),
    modelRequested: optionalString(envelope.model_requested),
    modelActual: optionalString(envelope.model_actual),
    modelVersion: optionalString(envelope.model_version),
    responseId: optionalString(envelope.response_id),
    checkedAt: optionalString(envelope.checked_at)
  };
}
