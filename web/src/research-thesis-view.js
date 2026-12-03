// 研究观点台账 DOM 绑定：渲染本地记录、新建/编辑、选中详情。
// 与 research-thesis.js 的存储逻辑分离，便于单测与复用。
import { normalizeThesis, readResearchTheses, writeResearchTheses, sortByUrgency, thesisMetrics, RESEARCH_THESIS_KEY } from "./research-thesis.js";

const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));

function nowStamp() {
  return new Date().toISOString().slice(0, 19) + "Z";
}

function makeId() {
  const c = globalThis.crypto;
  if (c && typeof c.randomUUID === "function") return c.randomUUID();
  return "th-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 9);
}

function splitLines(value) {
  return String(value || "").split(/\r?\n/).map(line => line.trim()).filter(Boolean);
}

function escapeHtml(value) {
  return String(value == null ? "" : value).replace(/[&<>"']/g, ch => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"
  })[ch]);
}

export function bindResearchThesis({ root }) {
  const panel = root && root.querySelector("#research-panel-thesis") ? root.querySelector("#research-panel-thesis") : null;
  const scope = panel || root || document;
  const listNode = $("#research-thesis-list", scope);
  if (!listNode) return null;

  const form = $("#research-thesis-form", scope);
  const editor = $("#research-thesis-editor", scope);
  const listWrap = $("#research-thesis-list-wrap", scope);
  const feedback = $("#research-thesis-feedback", scope);
  const countNode = $("#research-thesis-count", scope);
  const searchNode = $("#research-thesis-search", scope);
  const actionNode = $("#research-thesis-action-filter", scope);
  const detailNode = $("#research-thesis-detail", scope);
  const createBtn = $("#research-thesis-create", scope);
  const cancelBtn = $("#research-thesis-cancel", scope);
  const backBtn = $("#research-thesis-editor-back", scope);

  let items = [];
  let storageIssue = false;
  let selectedId = null;
  let editingId = null;

  function setFeedback(message) {
    if (feedback) feedback.textContent = message || "";
  }

  function load() {
    const result = readResearchTheses();
    storageIssue = !result.readable || !result.valid;
    items = result.items;
    if (selectedId && !items.some(item => item.id === selectedId)) selectedId = null;
    if (!selectedId && items.length) selectedId = sortByUrgency(items)[0].id;
  }

  function persist(next, successMessage) {
    const result = writeResearchTheses(next);
    if (!result.ok) {
      const reason = { limit: "超过本地保存上限", invalid: "数据校验未通过", unavailable: "当前浏览器不可用本地存储", "invalid-storage": "本地存储数据异常", verify: "写入校验失败" }[result.reason] || "保存失败";
      setFeedback(reason + "，本次修改未保存。");
      return false;
    }
    items = next;
    setFeedback(successMessage || "已保存到当前浏览器。");
    return true;
  }

  function visibleItems() {
    const query = String(searchNode ? searchNode.value : "").trim().toLowerCase();
    const action = actionNode ? actionNode.value : "";
    return sortByUrgency(items).filter(item => {
      if (action && item.action !== action) return false;
      if (!query) return true;
      return [item.symbol, item.thesis, item.catalystNote, ...item.evidence, ...item.falsifier]
        .some(value => String(value).toLowerCase().includes(query));
    });
  }

  function renderMetrics() {
    const metrics = thesisMetrics(items);
    const set = (id, value) => { const node = $("#" + id, scope); if (node) node.textContent = String(value); };
    set("research-thesis-metric-active", metrics.active);
    set("research-thesis-metric-evidence", metrics.awaitingEvidence);
    set("research-thesis-metric-catalyst", metrics.nearCatalyst);
  }

  function renderDetail() {
    if (!detailNode) return;
    const item = items.find(entry => entry.id === selectedId);
    if (!item) {
      detailNode.innerHTML = '<div class="thesis-empty"><strong>尚未选择判断</strong><span>新建或选择一条本地判断后，这里显示证据链、反证条件、验证点与行动规则。</span></div>';
      return;
    }
    const rows = (values, empty) => values.length
      ? values.map(value => '<div class="research-thesis-kv"><span>' + escapeHtml(value) + "</span></div>").join("")
      : '<div class="research-thesis-kv is-empty">' + escapeHtml(empty) + "</div>";
    const dirLabel = item.direction === "short" ? "空头观察" : "多头逻辑";
    detailNode.innerHTML = [
      '<div class="research-thesis-detail-head"><div><h3>' + escapeHtml(item.symbol) + "</h3><small>" + dirLabel + " · 信心 " + item.conviction + "/5 · 行动 " + escapeHtml(item.action) + '</small></div><span class="research-thesis-action">' + escapeHtml(item.action) + "</span></div>",
      '<section class="research-thesis-block"><h4>变异认知 · 我和市场差在哪</h4><p>' + escapeHtml(item.thesis) + "</p></section>",
      '<section class="research-thesis-block"><h4>支持证据 · 每条可回溯</h4>' + rows(item.evidence, "尚未登记证据；没有证据时不应提高信心。") + "</section>",
      '<section class="research-thesis-block"><h4>反证条件 · 触发即降级</h4>' + rows(item.falsifier, "尚未登记反证条件；每条判断必须可证伪。") + "</section>",
      '<section class="research-thesis-block"><h4>验证点 · 什么时候看</h4>' + rows(item.catalystDate ? [item.catalystDate + (item.catalystNote ? " · " + item.catalystNote : "")] : [], "尚未登记催化或复核日期。") + "</section>",
      '<section class="research-thesis-block"><h4>结论变化 · 为什么改</h4>' + rows(item.changeLog, "尚无结论变化记录。") + "</section>",
      '<section class="research-thesis-block"><h4>行动规则 · 到点怎么做</h4><p>' + escapeHtml(item.rule || "尚未登记行动规则。") + "</p></section>",
      '<div class="research-thesis-detail-actions"><button type="button" class="button button-secondary" data-thesis-edit="' + escapeHtml(item.id) + '">编辑判断</button><button type="button" class="button button-secondary" data-thesis-delete="' + escapeHtml(item.id) + '">删除判断</button></div>'
    ].join("");
  }

  function renderList() {
    renderMetrics();
    if (countNode) countNode.textContent = "显示 " + visibleItems().length + " / " + items.length + " 条判断";
    if (!items.length) {
      listNode.innerHTML = storageIssue
        ? '<p class="table-empty">本地存储不可用或数据异常；请检查浏览器设置。不会用演示数据替代。</p>'
        : '<p class="table-empty">尚无本地判断。点击「新建判断」记录一条可证伪的投资逻辑；不会预置演示标的。</p>';
    } else {
      const visible = visibleItems();
      listNode.innerHTML = visible.length
        ? visible.map(item => {
          const dir = item.direction === "short" ? "空" : "多";
          const stars = "●".repeat(item.conviction) + "○".repeat(5 - item.conviction);
          return '<article class="research-thesis-card' + (item.id === selectedId ? " is-selected" : "") + '" data-thesis-id="' + escapeHtml(item.id) + '" tabindex="0" role="button">' +
            '<div class="research-thesis-card-top"><div><strong><span class="research-thesis-dir ' + dir + '">' + dir + '</span>' + escapeHtml(item.symbol) + "</strong>" +
            (item.catalystDate ? '<small>催化 ' + escapeHtml(item.catalystDate) + "</small>" : "<small>未设催化日期</small>") + "</div>" +
            '<span class="research-thesis-badge">' + escapeHtml(item.action) + "</span></div>" +
            "<p>" + escapeHtml(item.thesis) + "</p>" +
            '<div class="research-thesis-card-foot"><span>信心 ' + stars + "</span><span>证据 " + item.evidence.length + " / 反证 " + item.falsifier.length + "</span></div></article>";
        }).join("")
        : '<p class="table-empty">当前筛选条件下没有判断。</p>';
    }
    renderDetail();
  }

  function showEditor(item) {
    editingId = item ? item.id : null;
    if (!form || !editor || !listWrap) return;
    form.reset();
    $("#research-thesis-id", form).value = item ? item.id : "";
    $("#research-thesis-symbol", form).value = item ? item.symbol : "";
    $("#research-thesis-direction", form).value = item ? item.direction : "long";
    $("#research-thesis-conviction", form).value = item ? String(item.conviction) : "1";
    $("#research-thesis-action", form).value = item ? item.action : "观察";
    $("#research-thesis-thesis", form).value = item ? item.thesis : "";
    $("#research-thesis-evidence", form).value = item ? item.evidence.join("\n") : "";
    $("#research-thesis-falsifier", form).value = item ? item.falsifier.join("\n") : "";
    $("#research-thesis-catalyst-date", form).value = item ? item.catalystDate : "";
    $("#research-thesis-catalyst-note", form).value = item ? item.catalystNote : "";
    $("#research-thesis-change-log", form).value = item ? item.changeLog.join("\n") : "";
    $("#research-thesis-rule", form).value = item ? item.rule : "";
    const title = $("#research-thesis-editor-title", scope);
    if (title) title.textContent = item ? "编辑判断" : "新建判断";
    editor.hidden = false;
    listWrap.hidden = true;
    setFeedback("");
    $("#research-thesis-symbol", form).focus();
  }

  function hideEditor() {
    editingId = null;
    if (editor) editor.hidden = true;
    if (listWrap) listWrap.hidden = false;
  }

  if (createBtn) createBtn.addEventListener("click", () => showEditor(null));
  if (cancelBtn) cancelBtn.addEventListener("click", hideEditor);
  if (backBtn) backBtn.addEventListener("click", hideEditor);

  if (form) form.addEventListener("submit", (event) => {
    event.preventDefault();
    const raw = {
      id: $("#research-thesis-id", form).value.trim() || makeId(),
      symbol: $("#research-thesis-symbol", form).value,
      direction: $("#research-thesis-direction", form).value,
      conviction: Number($("#research-thesis-conviction", form).value),
      action: $("#research-thesis-action", form).value,
      thesis: $("#research-thesis-thesis", form).value,
      evidence: splitLines($("#research-thesis-evidence", form).value),
      falsifier: splitLines($("#research-thesis-falsifier", form).value),
      catalystDate: $("#research-thesis-catalyst-date", form).value,
      catalystNote: $("#research-thesis-catalyst-note", form).value,
      changeLog: splitLines($("#research-thesis-change-log", form).value),
      rule: $("#research-thesis-rule", form).value,
      createdAt: "",
      updatedAt: nowStamp()
    };
    const normalized = normalizeThesis(raw);
    if (!normalized) {
      setFeedback("标的与变异认知为必填，且长度超出上限；未保存。");
      return;
    }
    const existing = items.find(item => item.id === normalized.id);
    if (existing) normalized.createdAt = existing.createdAt;
    else normalized.createdAt = nowStamp();
    const next = existing
      ? items.map(item => item.id === normalized.id ? normalized : item)
      : [...items, normalized];
    if (!persist(next, existing ? "判断已更新。" : "判断已保存到当前浏览器。")) return;
    selectedId = normalized.id;
    hideEditor();
    renderList();
  });

  listNode.addEventListener("click", (event) => {
    const card = event.target.closest("[data-thesis-id]");
    if (!card) return;
    selectedId = card.dataset.thesisId;
    renderList();
  });
  listNode.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" && event.key !== " ") return;
    const card = event.target.closest("[data-thesis-id]");
    if (!card) return;
    event.preventDefault();
    selectedId = card.dataset.thesisId;
    renderList();
  });

  if (detailNode) detailNode.addEventListener("click", (event) => {
    const edit = event.target.closest("[data-thesis-edit]");
    if (edit) {
      const item = items.find(entry => entry.id === edit.dataset.thesisEdit);
      if (item) showEditor(item);
      return;
    }
    const del = event.target.closest("[data-thesis-delete]");
    if (del) {
      const item = items.find(entry => entry.id === del.dataset.thesisDelete);
      if (!item || !globalThis.confirm("删除判断「" + item.symbol + "」？此操作不可撤销。")) return;
      if (!persist(items.filter(entry => entry.id !== item.id), "判断已删除。")) return;
      selectedId = null;
      renderList();
    }
  });

  if (searchNode) searchNode.addEventListener("input", renderList);
  if (actionNode) actionNode.addEventListener("change", renderList);
  window.addEventListener("storage", (event) => {
    if (event.key !== RESEARCH_THESIS_KEY) return;
    load();
    renderList();
  });

  load();
  renderList();

  return {
    render: renderList,
    get items() { return items; }
  };
}
