// StockQA 浏览器界面只管理交互状态；会话和消息的唯一权威数据来自服务端。
import { resolveChatViewState } from "./chat-state.js";
function isStockQADateTime(value) {
  return typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) &&
    Number.isFinite(Date.parse(value));
}

// 按服务端的创建时间和会话 ID 顺序排列，保证新建后与重新加载的列表顺序一致。
export function sortStockQAConversations(values) {
  return [...values].sort((left, right) => {
    // Date.parse 精确到毫秒；补充比较毫秒以下部分，匹配 MariaDB 的微秒时间精度。
    const millisecondDifference = Date.parse(right.created_at) - Date.parse(left.created_at);
    if (millisecondDifference !== 0) return millisecondDifference;
    const fraction = (value) => value.match(/\.(\d+)(?:Z|[+-]\d{2}:\d{2})$/)?.[1] || "";
    const remainder = (value) => Number((fraction(value).slice(3) + "000000").slice(0, 6));
    const subMillisecondDifference = remainder(right.created_at) - remainder(left.created_at);
    if (subMillisecondDifference !== 0) return subMillisecondDifference;
    if (left.conversation_id === right.conversation_id) return 0;
    return left.conversation_id < right.conversation_id ? 1 : -1;
  });
}

// 新建会话也复用历史列表的记录校验，避免异常时间或标题进入前端状态。
export function normalizeStockQACreateConversationResponse(response) {
  if (!response || response.schema_version !== "1.0.0") throw new Error("问股新建会话响应格式不正确。");
  return normalizeStockQAConversationPage({
    schema_version: response.schema_version,
    items: [response.conversation]
  })[0];
}

export function normalizeStockQAConversationPage(response) {
  if (!response || response.schema_version !== "1.0.0" || !Array.isArray(response.items)) throw new Error("问股会话列表响应格式不正确。");
  // 会话列表属于服务端历史入口；遇到异常记录时整体报错，不能静默隐藏一部分会话。
  for (const item of response.items) {
    if (!item || typeof item.conversation_id !== "string" || !item.conversation_id.trim() ||
        typeof item.title !== "string" || !isStockQADateTime(item.created_at) ||
        !isStockQADateTime(item.updated_at) ||
        (item.last_message_at != null && !isStockQADateTime(item.last_message_at))) {
      throw new Error("问股会话列表包含无效记录，未能读取完整会话列表。");
    }
  }
  if (response.next_cursor != null && (typeof response.next_cursor !== "string" || !response.next_cursor.trim())) throw new Error("问股会话列表分页游标无效。");
  return response.items;
}

// 按服务端游标读取全部会话，防止超过单页上限后旧会话被隐藏。
export async function readAllStockQAConversations(api, settings) {
  if (!api || typeof api.listConversations !== "function") throw new Error("问股会话列表接口不可用。");
  let cursor = "";
  const conversations = [];
  const seenIDs = new Set();
  const seenCursors = new Set();
  for (;;) {
    const response = await api.listConversations(settings, { cursor, limit: 100 });
    const page = normalizeStockQAConversationPage(response);
    for (const conversation of page) {
      if (seenIDs.has(conversation.conversation_id)) throw new Error("问股会话分页返回重复记录，未能读取完整会话列表。");
      seenIDs.add(conversation.conversation_id);
      conversations.push(conversation);
    }
    const next = response.next_cursor;
    if (next == null) return conversations;
    if (page.length === 0 || seenCursors.has(next) || next === cursor) throw new Error("问股会话分页游标未能向前推进，未能读取完整会话列表。");
    seenCursors.add(next);
    cursor = next;
  }
}
export function formatStockQAFailureSummary(metadata) {
  if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) return "";
  const phaseLabels = {
    preparation: "问题理解",
    data_read: "项目数据读取",
    answer_generation: "回答生成",
    metadata: "结果记录"
  };
  const phase = phaseLabels[metadata.failure_phase] || "问股处理";
  const detail = typeof metadata.failure_detail === "string" ? metadata.failure_detail.trim() : "";
  return detail ? "失败阶段：" + phase + "；诊断原因：" + detail : "失败阶段：" + phase;
}

export function formatStockQAEvidenceSummary(metadata) {
  const summary = metadata?.evidence_summary;
  if (!summary || typeof summary !== "object") return "";
  if (summary.domain === "general") return "一般知识解释：未使用项目行情证据。";
  const quality = summary.quality_status ? "数据质量：" + summary.quality_status : "数据质量：未提供";
  if (summary.domain === "quote") {
    const source = summary.source ? "；来源：" + summary.source : "";
    const symbol = summary.symbol ? "；证券：" + summary.symbol : "";
    const reasons = Array.isArray(summary.quality_reasons) && summary.quality_reasons.length
      ? "；说明：" + summary.quality_reasons.filter((item) => typeof item === "string").join("、") : "";
    return "行情证据" + symbol + source + "；" + quality + reasons;
  }
  if (summary.domain === "daily_bars") {
    const parts = ["日线证据"];
    if (summary.symbol) parts.push("证券：" + summary.symbol);
    if (summary.interval) parts.push("周期：" + summary.interval);
    if (summary.adjustment_basis) parts.push("复权：" + summary.adjustment_basis);
    if (Number.isSafeInteger(summary.bar_count)) parts.push("K线：" + summary.bar_count + " 根");
    parts.push(quality);
    if (Array.isArray(summary.warnings) && summary.warnings.length) parts.push("说明：" + summary.warnings.filter((item) => typeof item === "string").join("、"));
    return parts.join("；");
  }
  return "";
}
export function normalizeStockQAMessagePage(response, conversationID) {
  if (!response || response.schema_version !== "1.0.0" || response.conversation_id !== conversationID || !Array.isArray(response.items)) throw new Error("问股消息历史响应格式不正确。");
  let previousSequence = 0;
  for (const item of response.items) {
    if (!item || typeof item.message_id !== "string" || !item.message_id.trim() ||
        !Number.isSafeInteger(item.sequence) || item.sequence <= previousSequence ||
        (item.role !== "user" && item.role !== "assistant") ||
        (item.status !== "complete" && item.status !== "failed") ||
        typeof item.content !== "string" || !item.content.trim() ||
        !isStockQADateTime(item.created_at)) {
      throw new Error("问股消息历史包含无效记录或顺序异常，未能读取完整历史。");
    }
    // 服务端按数据库消息序号返回；只验证顺序，不替服务端重新排序掩盖异常。
    previousSequence = item.sequence;
  }
  return response.items;
}

// 按服务端游标逐页读取完整历史，避免超过单页上限后旧消息或新消息被静默截断。
export async function readAllStockQAMessages(api, settings, conversationID) {
  if (!api || typeof api.listMessages !== "function") throw new Error("问股消息读取接口不可用。");
  let afterSequence = 0;
  const messages = [];
  for (;;) {
    const response = await api.listMessages(settings, conversationID, { afterSequence, limit: 500 });
    const page = normalizeStockQAMessagePage(response, conversationID);
    // 消息只能追加、不能单条删除，因此持久化序号应从上一页末尾连续递增。
    let expectedSequence = afterSequence + 1;
    for (const message of page) {
      if (message.sequence !== expectedSequence) {
        throw new Error("问股历史消息序号不连续，未能读取完整消息记录。");
      }
      expectedSequence += 1;
    }
    messages.push(...page);
    const next = response.next_after_sequence;
    if (next === undefined || next === null) return messages;
    // 服务端游标必须指向本页最后一条消息，并且持续向前推进，防止漏读或无限循环。
    if (!Number.isSafeInteger(next) || next <= afterSequence || page.length === 0 ||
        next !== page[page.length - 1].sequence) {
      throw new Error("问股历史分页游标无效，未能读取完整消息记录。");
    }
    afterSequence = next;
  }
}
// 校验问股提交响应中的两条消息，确保属于当前会话且序号紧接已有历史。
export function normalizeStockQAQuestionTurnResponse(response, conversationID, afterSequence = 0) {
  if (!response || response.schema_version !== "1.0.0" || response.conversation_id !== conversationID ||
      !Number.isSafeInteger(afterSequence) || afterSequence < 0) {
    throw new Error("问股提交响应格式不正确。");
  }
  const messages = normalizeStockQAMessagePage({
    schema_version: response.schema_version,
    conversation_id: response.conversation_id,
    items: [response.user_message, response.assistant_message]
  }, conversationID);
  if (messages.length !== 2 || messages[0].role !== "user" || messages[1].role !== "assistant" ||
      messages[0].sequence !== afterSequence + 1 || messages[1].sequence !== afterSequence + 2) {
    throw new Error("问股提交响应中的消息顺序或序号不正确。");
  }
  return messages;
}

function find(root, selector) { return root?.querySelector(selector) || null; }
function disable(node, value) {
  if (!node) return;
  node.disabled = Boolean(value);
  node.setAttribute?.("aria-disabled", String(Boolean(value)));
}
export function bindStockQAChat({ root, getSettings, api }) {
  const ui = {
    capability: find(root, "#chat-capability-status"), sessionStatus: find(root, "#chat-session-status"),
    sessionState: find(root, "#chat-session-list-state"), sessionList: find(root, "#chat-session-list"),
    newSession: find(root, "#chat-new-session"), transcript: find(root, "#chat-message-list"),
    error: find(root, "#chat-error-message"), retry: find(root, "#chat-retry"),
    form: find(root, "#chat-composer-form"), input: find(root, "#chat-composer-input"),
    send: find(root, "#chat-send"), deleteSession: find(root, "#chat-delete-session")
  };
  const state = { authenticated: false, conversations: [], selected: null, messages: [], loading: false, sending: false, error: "", generation: 0 };
  const settings = () => typeof getSettings === "function" ? getSettings() : {};
  function status(node, label, tone) {
    if (!node) return;
    node.textContent = label;
    node.className = "availability-pill " + tone;
  }
  function renderSessions() {
    if (!ui.sessionList || !ui.sessionState) return;
    ui.sessionList.replaceChildren();
    const hasSessions = state.conversations.length > 0;
    ui.sessionList.hidden = !hasSessions;
    ui.sessionState.hidden = hasSessions;
    if (!hasSessions) {
      const heading = ui.sessionState.querySelector("strong");
      if (heading) heading.textContent = state.authenticated ? "还没有问股会话" : "请先登录 Owner Session";
      const description = ui.sessionState.querySelector("p");
      if (description) description.textContent = state.authenticated ? "新建会话后即可开始提问；历史会话会保存在服务端。" : "登录后会自动读取服务端保存的会话，换浏览器登录也能恢复。";
      return;
    }
    for (const conversation of state.conversations) {
      const button = document.createElement("button");
      button.type = "button"; button.className = "chat-session-item";
      const active = conversation.conversation_id === state.selected?.conversation_id;
      button.classList.toggle("is-active", active);
      button.setAttribute("aria-pressed", String(active));
      // 正在加载、创建或删除会话时禁止切换，避免新操作让当前请求结果失效。
      button.disabled = state.sending || state.loading;
      const title = document.createElement("strong");
      title.textContent = conversation.title || "新建问股";
      const updated = document.createElement("small");
      updated.textContent = conversation.last_message_at ? new Date(conversation.last_message_at).toLocaleString() :
        new Date(conversation.updated_at || conversation.created_at).toLocaleString();
      button.append(title, updated);
      button.addEventListener("click", () => { void selectConversation(conversation.conversation_id); });
      ui.sessionList.append(button);
    }
  }
  function renderMessages() {
    if (!ui.transcript) return;
    ui.transcript.replaceChildren();
    for (const message of state.messages) {
      const article = document.createElement("article");
      article.className = "chat-message " + (message.role === "user" ? "is-user" : "is-assistant");
      const header = document.createElement("div"); header.className = "chat-message-header";
      const author = document.createElement("strong"); author.textContent = message.role === "user" ? "我" : "问股助手";
      header.append(author);
      if (message.status === "failed") {
        const failed = document.createElement("span"); failed.className = "chat-message-failed";
        failed.textContent = "回答失败"; header.append(failed);
      }
      const content = document.createElement("p"); content.className = "chat-message-content";
      // 模型输出按纯文本展示，不能把模型返回内容当成 HTML 执行。
      content.textContent = message.content;
      const time = document.createElement("small"); time.className = "chat-message-time";
      time.textContent = message.created_at ? new Date(message.created_at).toLocaleString() : "";
      article.append(header, content);
      // 证据摘要来自服务端元数据；这里只展示来源和质量，不复制原始行情载荷。
      if (message.role === "assistant") {
        const evidenceText = formatStockQAEvidenceSummary(message.metadata);
        if (evidenceText) {
          const evidence = document.createElement("small");
          evidence.className = "chat-message-evidence";
          evidence.textContent = evidenceText;
          article.append(evidence);
        }
        if (message.status === "failed") {
          const failureText = formatStockQAFailureSummary(message.metadata);
          if (failureText) {
            const failure = document.createElement("small");
            failure.className = "chat-message-evidence";
            failure.textContent = failureText;
            article.append(failure);
          }
        }
      }
      article.append(time); ui.transcript.append(article);
    }
  }
  function render() {
    const viewState = resolveChatViewState({ supported: state.authenticated, loading: state.loading, error: state.error, session: state.selected, messages: state.messages });
    root?.querySelectorAll("[data-chat-state]").forEach((node) => { node.hidden = node.dataset.chatState !== viewState; });
    if (ui.transcript) ui.transcript.hidden = viewState !== "loaded";
    if (ui.error && state.error) ui.error.textContent = state.error;
    const hasSession = Boolean(state.selected);
    disable(ui.newSession, !state.authenticated || state.loading || state.sending);
    disable(ui.input, !state.authenticated || !hasSession || state.loading || state.sending || Boolean(state.error));
    disable(ui.send, !state.authenticated || !hasSession || state.loading || state.sending || Boolean(state.error));
    disable(ui.retry, !state.authenticated || state.loading || state.sending);
    disable(ui.deleteSession, !state.authenticated || !hasSession || state.loading || state.sending);
    if (ui.form) ui.form.setAttribute("aria-label", state.authenticated ? "问股输入" : "请先登录后使用问股");
    if (ui.input) ui.input.placeholder = hasSession ? "例如：分析一下贵州茅台最近的日线走势" : "请先新建或选择一个会话";
    status(ui.capability, state.authenticated ? "问股服务已连接" : "请先登录", state.authenticated ? "is-local" : "is-warning");
    status(ui.sessionStatus, state.loading ? "正在读取" : state.error ? "读取异常" : state.conversations.length ? (state.conversations.length + " 个会话") : state.authenticated ? "暂无会话" : "未登录",
      state.error ? "is-warning" : state.authenticated ? "is-readonly" : "is-unavailable");
    renderSessions();
  }
  async function loadMessages(conversation) {
    const generation = ++state.generation;
    state.loading = true; state.error = ""; state.selected = conversation; render();
    try {
      const messages = await readAllStockQAMessages(api, settings(), conversation.conversation_id);
      if (generation !== state.generation) return false;
      state.messages = messages;
      state.loading = false; renderMessages(); render(); return true;
    } catch (error) {
      if (generation !== state.generation) return false;
      state.loading = false; state.error = error?.message || "读取问股历史失败。";
      state.messages = []; renderMessages(); render(); return false;
    }
  }
  async function selectConversation(id) {
    const conversation = state.conversations.find((item) => item.conversation_id === id);
    if (!conversation || state.sending) return false;
    return loadMessages(conversation);
  }
  async function refresh() {
    // 提交中的问题不能被手动刷新抢占；否则旧请求返回时可能留下 sending=true。
    if (!state.authenticated || state.sending) return false;
    const generation = ++state.generation;
    state.loading = true; state.error = ""; render();
    try {
      const conversations = await readAllStockQAConversations(api, settings());
      if (generation !== state.generation) return false;
      state.conversations = conversations;
      const selectedID = state.selected?.conversation_id;
      state.selected = state.conversations.find((item) => item.conversation_id === selectedID) || state.conversations[0] || null;
      state.messages = []; state.loading = false; render();
      if (state.selected) return loadMessages(state.selected);
      renderMessages(); render(); return true;
    } catch (error) {
      if (generation !== state.generation) return false;
      state.loading = false; state.error = error?.message || "读取问股会话失败。";
      state.conversations = []; state.selected = null; state.messages = [];
      renderMessages(); render(); return false;
    }
  }
  async function createConversation() {
    if (!state.authenticated || state.loading || state.sending) return false;
    const generation = ++state.generation;
    state.loading = true; render();
    try {
      const response = await api.createConversation(settings(), "新建问股");
      if (generation !== state.generation) return false;
      // 新建响应与历史列表使用同一套字段校验，避免异常时间进入排序状态。
      const conversation = normalizeStockQACreateConversationResponse(response);
      state.conversations = sortStockQAConversations([
        ...state.conversations.filter((item) => item.conversation_id !== conversation.conversation_id), conversation
      ]);
      state.selected = conversation; state.messages = []; state.loading = false;
      renderMessages(); render(); ui.input?.focus(); return true;
    } catch (error) {
      if (generation !== state.generation) return false;
      state.loading = false; state.error = error?.message || "创建问股会话失败。"; render(); return false;
    }
  }
  async function sendQuestion() {
    const question = String(ui.input?.value || "");
    if (!state.authenticated || !state.selected || state.sending || !question.trim()) return false;
    if (Array.from(question).length > 4000) { state.error = "问题不能超过 4000 个字符。"; render(); return false; }
    const generation = state.generation, conversationID = state.selected.conversation_id;
    state.sending = true; state.error = ""; render();
    try {
      const response = await api.askQuestion(settings(), conversationID, question);
      if (generation !== state.generation) return false;
      const afterSequence = state.messages.at(-1)?.sequence || 0;
      const turnMessages = normalizeStockQAQuestionTurnResponse(response, conversationID, afterSequence);
      state.messages = [...state.messages, ...turnMessages];
      if (ui.input) ui.input.value = "";
      const updated = { ...state.selected, updated_at: response.assistant_message.created_at || new Date().toISOString(),
        last_message_at: response.assistant_message.created_at || new Date().toISOString() };
      state.selected = updated;
      // 会话列表按不可变创建时间排序；新消息只更新摘要，不改变列表位置。
      state.conversations = state.conversations.map((item) =>
        item.conversation_id === updated.conversation_id ? updated : item);
      state.sending = false; renderMessages(); render(); ui.input?.focus(); return true;
    } catch (error) {
      if (generation !== state.generation) return false;
      // 超时不代表服务端没有处理；重新读取历史对账，绝不自动重复发送。
      try {
        const messages = await readAllStockQAMessages(api, settings(), conversationID);
        if (generation === state.generation) { state.messages = messages; renderMessages(); }
      } catch { /* 保留原始提交错误，等待用户决定是否重试。 */ }
      if (generation !== state.generation) return false;
      state.sending = false;
      state.error = (error?.message || "问股提交失败。") + " 已尝试重新读取服务端历史；如未出现本次问题，请确认后再手动发送。";
      render(); return false;
    }
  }
  async function deleteConversation() {
    if (!state.authenticated || !state.selected || state.loading || state.sending) return false;
    if (typeof globalThis.confirm === "function" &&
        !globalThis.confirm("确定删除当前问股会话及其全部消息？此操作不可撤销。")) return false;
    const conversationID = state.selected.conversation_id;
    const generation = ++state.generation;
    state.loading = true; state.error = ""; render();
    try {
      await api.deleteConversation(settings(), conversationID);
      if (generation !== state.generation) return false;
      state.conversations = state.conversations.filter((item) => item.conversation_id !== conversationID);
      state.selected = null; state.messages = []; state.loading = false;
      renderMessages(); render();
      if (state.conversations.length) return loadMessages(state.conversations[0]);
      return true;
    } catch (error) {
      if (generation !== state.generation) return false;
      state.loading = false; state.error = error?.message || "删除问股会话失败。";
      render(); return false;
    }
  }
  function setAuthenticated(authenticated) {
    state.generation += 1; state.authenticated = Boolean(authenticated);
    state.loading = false; state.sending = false; state.error = "";
    state.conversations = []; state.selected = null; state.messages = [];
    renderMessages(); render();
    if (state.authenticated) void refresh();
  }
  ui.newSession?.addEventListener("click", () => { void createConversation(); });
  ui.retry?.addEventListener("click", () => { void refresh(); });
  ui.deleteSession?.addEventListener("click", () => { void deleteConversation(); });
  ui.form?.addEventListener("submit", (event) => { event.preventDefault(); void sendQuestion(); });
  render();
  return { refresh, setAuthenticated, getState: () => ({ ...state, conversations: [...state.conversations], messages: [...state.messages] }) };
}
