// 设置页管理配置绑定：只接入用户可管理的通知渠道/订阅与运行配置。
// 只渲染服务端真实返回的数据；查询失败显示错误，不回退到模拟数据。
import {
  getNotificationChannel,
  publishNotificationChannelVersion,
  createNotificationSubscription,
  getNotificationSubscription,
  appendNotificationSubscriptionVersion,
  getRuntimeConfig,
  probeLLMGateway
} from "./api.js";
import {
  NOTIFICATION_EVENT_TYPES,
  projectNotificationChannel,
  projectNotificationSubscription,
  projectRuntimeConfig,
  projectLLMProbe
} from "./admin-config-view.js";

function text(doc, selector, value) {
  const node = doc.querySelector(selector);
  if (node) node.textContent = String(value ?? "");
}

function status(doc, selector, message, ok) {
  const node = doc.querySelector(selector);
  if (!node) return;
  node.textContent = String(message ?? "");
  node.dataset.adminStatus = ok ? "ok" : "error";
}

function renderChannel(doc, view) {
  text(doc, "#admin-channel-summary",
    `${view.channelRef} · ${view.channelKind} · ${view.enabled ? "已启用" : "已停用"}`);
  text(doc, "#admin-channel-version", `v${view.configVersion}`);
  text(doc, "#admin-channel-secret", view.secretRef);
  text(doc, "#admin-channel-digest", view.digest);
  text(doc, "#admin-channel-idempotency", view.idempotency);
  text(doc, "#admin-channel-note",
    view.hasSecretValue ? "服务端返回了凭据明文（不应发生）" : "凭据只保留引用，明文不回显");
}

function renderSubscription(doc, view) {
  text(doc, "#admin-subscription-summary",
    `${view.subscriptionId} · v${view.version} · ${view.status}`);
  text(doc, "#admin-subscription-event", view.eventType);
  text(doc, "#admin-subscription-channel", view.channelRef);
  text(doc, "#admin-subscription-template", view.templateId);
  text(doc, "#admin-subscription-effective", view.effectiveAt);
  text(doc, "#admin-subscription-filters", view.hasFilters ? "存在过滤器（本页不解析）" : "无过滤器");
}

function fieldValue(doc, selector) {
  return String(doc.querySelector(selector)?.value ?? "").trim();
}

/** 绑定设置页管理配置查询。settings 与 api.js 使用同一份 Root Server 设置。 */
export function bindAdminConfig({ document: doc = globalThis.document, settings = {} } = {}) {
  if (!doc?.querySelector) {
    return { refreshPolicies: async () => {}, refreshRuntimeConfig: async () => {}, runLLMProbe: async () => {} };
  }
  // 渠道/订阅写操作仅允许在最近一次成功查询后进行；缓存投影结果用于回填与乐观锁。
  let currentChannel = null;
  let currentSubscription = null;

  doc.querySelector("#admin-channel-query")?.addEventListener("click", async () => {
    const channelRef = fieldValue(doc, "#admin-channel-ref");
    if (!channelRef) return status(doc, "#admin-channel-status", "请输入渠道引用。", false);
    status(doc, "#admin-channel-status", "正在查询…", false);
    try {
      const response = await getNotificationChannel(getSettings(), channelRef);
      const view = projectNotificationChannel(response);
      currentChannel = view;
      renderChannel(doc, view);
      // 查询成功后启用「发布渠道版本」控件，并回填当前启用状态。
      const enabledSelect = doc.querySelector("#admin-channel-enabled");
      if (enabledSelect) {
        enabledSelect.value = String(view.enabled);
        enabledSelect.disabled = false;
        enabledSelect.setAttribute("aria-disabled", "false");
      }
      const publishButton = doc.querySelector("#admin-channel-publish");
      if (publishButton) {
        publishButton.disabled = false;
        publishButton.setAttribute("aria-disabled", "false");
      }
      status(doc, "#admin-channel-status", "已读取服务端配置。", true);
    } catch (error) {
      currentChannel = null;
      disableChannelWrites(doc);
      status(doc, "#admin-channel-status", "查询失败：" + (error?.message || "未知错误"), false);
    }
  });

  doc.querySelector("#admin-subscription-query")?.addEventListener("click", async () => {
    const subscriptionId = fieldValue(doc, "#admin-subscription-id");
    if (!subscriptionId) return status(doc, "#admin-subscription-status", "请输入订阅 ID。", false);
    status(doc, "#admin-subscription-status", "正在查询…", false);
    try {
      const response = await getNotificationSubscription(getSettings(), subscriptionId);
      const view = projectNotificationSubscription(response);
      currentSubscription = view;
      renderSubscription(doc, view);
      const statusSelect = doc.querySelector("#admin-subscription-next-status");
      if (statusSelect) {
        statusSelect.value = view.status;
        statusSelect.disabled = false;
        statusSelect.setAttribute("aria-disabled", "false");
      }
      const appendButton = doc.querySelector("#admin-subscription-append");
      if (appendButton) {
        appendButton.disabled = false;
        appendButton.setAttribute("aria-disabled", "false");
      }
      status(doc, "#admin-subscription-status", "已读取服务端订阅。", true);
    } catch (error) {
      currentSubscription = null;
      disableSubscriptionWrites(doc);
      status(doc, "#admin-subscription-status", "查询失败：" + (error?.message || "未知错误"), false);
    }
  });

  doc.querySelector("#admin-subscription-create")?.addEventListener("click", async () => {
    const eventType = fieldValue(doc, "#admin-subscription-event-type");
    const channelRef = fieldValue(doc, "#admin-subscription-channel-ref");
    const templateId = fieldValue(doc, "#admin-subscription-template-id");
    if (!NOTIFICATION_EVENT_TYPES.includes(eventType)) {
      return status(doc, "#admin-subscription-create-status", "事件类型不在内置白名单。", false);
    }
    if (!channelRef || !templateId) {
      return status(doc, "#admin-subscription-create-status", "请填写渠道引用与模板 ID。", false);
    }
    status(doc, "#admin-subscription-create-status", "正在创建…", false);
    try {
      const response = await createNotificationSubscription(getSettings(), {
        schema_version: "1.0.0",
        expected_current_version: 0,
        status: "active",
        event_type: eventType,
        channel_ref: channelRef,
        template_id: templateId
      });
      const view = projectNotificationSubscription(response);
      renderSubscription(doc, view);
      text(doc, "#admin-subscription-id", view.subscriptionId);
      status(doc, "#admin-subscription-create-status", "已创建订阅 v" + view.version + "。", true);
    } catch (error) {
      status(doc, "#admin-subscription-create-status", "创建失败：" + (error?.message || "未知错误"), false);
    }
  });

  doc.querySelector("#admin-channel-publish")?.addEventListener("click", async () => {
    if (!currentChannel) {
      return status(doc, "#admin-channel-publish-status", "请先成功查询渠道后再发布。", false);
    }
    const enabledSelect = doc.querySelector("#admin-channel-enabled");
    const enabled = enabledSelect ? enabledSelect.value === "true" : currentChannel.enabled;
    const expected = currentChannel.configVersion;
    status(doc, "#admin-channel-publish-status", "正在发布…", false);
    try {
      const response = await publishNotificationChannelVersion(getSettings(), currentChannel.channelRef, {
        schema_version: "1.0.0",
        expected_current_version: expected,
        configuration: {
          channel_ref: currentChannel.channelRef,
          config_version: expected + 1,
          channel_kind: currentChannel.channelKind,
          enabled,
          secret_ref: currentChannel.rawSecretRef,
          capabilities: currentChannel.capabilities,
          retryable_error_codes: currentChannel.retryableErrorCodes
        }
      });
      const view = projectNotificationChannel(response);
      currentChannel = view;
      renderChannel(doc, view);
      if (enabledSelect) enabledSelect.value = String(view.enabled);
      status(doc, "#admin-channel-publish-status", "已发布渠道 v" + view.configVersion + "。", true);
    } catch (error) {
      status(doc, "#admin-channel-publish-status", "发布失败：" + (error?.message || "未知错误"), false);
    }
  });

  doc.querySelector("#admin-subscription-append")?.addEventListener("click", async () => {
    if (!currentSubscription) {
      return status(doc, "#admin-subscription-append-status", "请先成功查询订阅后再追加。", false);
    }
    const statusSelect = doc.querySelector("#admin-subscription-next-status");
    const nextStatus = statusSelect ? statusSelect.value : currentSubscription.status;
    const expected = currentSubscription.version;
    status(doc, "#admin-subscription-append-status", "正在追加…", false);
    try {
      const response = await appendNotificationSubscriptionVersion(getSettings(), currentSubscription.subscriptionId, {
        schema_version: "1.0.0",
        expected_current_version: expected,
        status: nextStatus,
        event_type: currentSubscription.eventType,
        channel_ref: currentSubscription.channelRef,
        template_id: currentSubscription.templateId
      });
      const view = projectNotificationSubscription(response);
      currentSubscription = view;
      renderSubscription(doc, view);
      if (statusSelect) statusSelect.value = view.status;
      status(doc, "#admin-subscription-append-status", "已追加订阅 v" + view.version + "。", true);
    } catch (error) {
      status(doc, "#admin-subscription-append-status", "追加失败：" + (error?.message || "未知错误"), false);
    }
  });

  // 运行配置状态只读：把服务端真实装配事实投影到设置页，不推断连通性、不补造渠道。
  function renderRuntimeLLM(view) {
    const llm = view.llm;
    if (!llm.configured) {
      text(doc, "#runtime-llm-summary", "未配置：LLM Provider 保持禁用");
      for (const selector of ["#runtime-llm-provider", "#runtime-llm-model", "#runtime-llm-models",
        "#runtime-llm-host", "#runtime-llm-credential", "#runtime-llm-capability"]) {
        text(doc, selector, "—");
      }
      return;
    }
    text(doc, "#runtime-llm-summary", "已配置并装配");
    text(doc, "#runtime-llm-provider", `${llm.providerId} · ${llm.protocol}`);
    text(doc, "#runtime-llm-model", llm.defaultModel);
    text(doc, "#runtime-llm-models", llm.allowedModels.length ? llm.allowedModels.join("、") : "—");
    text(doc, "#runtime-llm-host", llm.baseUrlHost);
    text(doc, "#runtime-llm-credential", llm.apiKeyConfigured ? "环境变量已解析" : "环境变量未解析");
    text(doc, "#runtime-llm-capability", llm.capabilityValidUntil === "—"
      ? "未提供能力证据"
      : `有效至 ${llm.capabilityValidUntil}${llm.capabilityExpired ? "（已过期）" : ""}`);
  }

  function renderRuntimeNotification(view) {
    const notification = view.notification;
    const container = doc.querySelector("#runtime-notification-channels");
    if (container) container.textContent = "";
    if (!notification.configurationAvailable) {
      text(doc, "#runtime-notification-summary", "渠道配置读取失败：服务端未返回可用配置。");
      return;
    }
    const channels = notification.channels;
    const enabledCount = channels.filter((channel) => channel.enabled).length;
    const summary = channels.length
      ? `${channels.length} 个渠道 · ${enabledCount} 个已启用`
      : "数据库中没有渠道配置；.env 凭据不会自动创建渠道。";
    text(doc, "#runtime-notification-summary", notification.workerAssembled
      ? summary
      : summary + " · 当前进程角色未装配投递 Worker");
    if (!container) return;
    for (const channel of channels) {
      const row = doc.createElement("p");
      const label = doc.createElement("span");
      label.className = "settings-status-label";
      label.textContent = channel.channelRef;
      const value = doc.createElement("span");
      value.className = "settings-inline-status";
      const parts = [
        channel.channelKind,
        "v" + channel.configVersion,
        channel.enabled ? "已启用" : "已停用",
        channel.secretConfigured ? "凭据已就绪" : "凭据未就绪"
      ];
      if (channel.secretRef !== "—") parts.push(channel.secretRef);
      value.textContent = parts.join(" · ");
      row.append(label, value);
      container.append(row);
    }
  }

  // 网关自检：只有真实调用通过才显示「已连通」；未通过时展示稳定原因码文案。
  async function runLLMProbe() {
    const button = doc.querySelector("#runtime-llm-probe");
    if (button) button.disabled = true;
    status(doc, "#runtime-llm-probe-status", "正在调用网关…", false);
    try {
      const view = projectLLMProbe(await probeLLMGateway(getSettings()));
      const result = doc.querySelector("#runtime-llm-probe-result");
      if (result) result.hidden = false;
      text(doc, "#runtime-llm-probe-summary", (view.pass ? "通过 · " : "未通过 · ") + view.reasonText);
      text(doc, "#runtime-llm-probe-model", view.modelActual === "—"
        ? "—"
        : `${view.modelActual}（请求 ${view.modelRequested} · 版本 ${view.modelVersion}）`);
      text(doc, "#runtime-llm-probe-response", view.responseId);
      text(doc, "#runtime-llm-probe-time", view.checkedAt);
      status(doc, "#runtime-llm-probe-status", view.pass ? "网关真实调用通过。" : "网关自检未通过。", view.pass);
    } catch (error) {
      status(doc, "#runtime-llm-probe-status", "自检失败：" + (error?.message || "未知错误"), false);
    } finally {
      if (button) button.disabled = false;
    }
  }

  async function refreshRuntimeConfig() {
    status(doc, "#runtime-config-status", "正在读取…", false);
    try {
      const view = projectRuntimeConfig(await getRuntimeConfig(getSettings()));
      renderRuntimeLLM(view);
      renderRuntimeNotification(view);
      status(doc, "#runtime-config-status", "已读取服务端运行配置。", true);
    } catch (error) {
      status(doc, "#runtime-config-status", "读取失败：" + (error?.message || "未知错误"), false);
      text(doc, "#runtime-llm-summary", "读取失败");
      text(doc, "#runtime-notification-summary", "读取失败");
    }
  }

  function disableChannelWrites(targetDoc) {
    const enabledSelect = targetDoc.querySelector("#admin-channel-enabled");
    if (enabledSelect) { enabledSelect.disabled = true; enabledSelect.setAttribute("aria-disabled", "true"); }
    const publishButton = targetDoc.querySelector("#admin-channel-publish");
    if (publishButton) { publishButton.disabled = true; publishButton.setAttribute("aria-disabled", "true"); }
  }

  function disableSubscriptionWrites(targetDoc) {
    const statusSelect = targetDoc.querySelector("#admin-subscription-next-status");
    if (statusSelect) { statusSelect.disabled = true; statusSelect.setAttribute("aria-disabled", "true"); }
    const appendButton = targetDoc.querySelector("#admin-subscription-append");
    if (appendButton) { appendButton.disabled = true; appendButton.setAttribute("aria-disabled", "true"); }
  }

  function getSettings() {
    try {
      return typeof settings === "function" ? settings() : settings;
    } catch {
      return {};
    }
  }

  // 内部数据授权策略由服务端维护，不作为普通用户设置项暴露。
  const refreshPolicies = async () => {};

  doc.querySelector("#runtime-config-refresh")?.addEventListener("click", () => { void refreshRuntimeConfig(); });
  doc.querySelector("#runtime-llm-probe")?.addEventListener("click", () => { void runLLMProbe(); });
  doc.querySelector("#runtime-notification-refresh")?.addEventListener("click", () => { void refreshRuntimeConfig(); });
  return { refreshPolicies, refreshRuntimeConfig, runLLMProbe };
}
