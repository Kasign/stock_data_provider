// 行情页的「行业 / 概念」两个并列分区：共享一组筛选，复用 market/sectors 排行接口。
// 不在前端合并排行或推算缺失字段；上涨/下跌家数与成交额只在服务端回包提供时展示。

import { getMarketSectors } from "../../api.js";
import { describeApiError, finiteNumberOrNull, formatCompact, formatDateTime, formatPercent, qualityLabel } from "../../format.js";

const $ = (selector) => document.querySelector(selector);

const SORT_LABELS = Object.freeze({
  change_percent: "涨跌幅",
  change_5d: "5 日涨跌",
  amount: "成交额"
});

function cell(value, className = "") {
  const node = document.createElement("td");
  if (className) node.className = className;
  node.textContent = value === null || value === undefined || value === "" ? "—" : String(value);
  return node;
}

function directionClass(value) {
  const number = finiteNumberOrNull(value);
  if (number === null) return "";
  return number > 0 ? "positive" : number < 0 ? "negative" : "";
}

function metricValue(item, sortBy) {
  const raw = sortBy === "amount" ? item.amount : sortBy === "change_5d" ? item.change_percent_5d : item.change_percent;
  const number = finiteNumberOrNull(raw);
  if (number === null) return "—";
  return sortBy === "amount" ? formatCompact(number) + " 元" : formatPercent(number);
}

function sectorSecondaryNodes(item) {
  const parts = [document.createTextNode(item?.code || "代码未报告")];
  const advancing = finiteNumberOrNull(item?.advancing_count);
  const declining = finiteNumberOrNull(item?.declining_count);
  if (advancing !== null || declining !== null) {
    parts.push(document.createTextNode("上涨 " + (advancing === null ? "—" : advancing) + " / 下跌 " + (declining === null ? "—" : declining)));
  }
  const amount = finiteNumberOrNull(item?.amount);
  if (amount !== null) {
    const amountNode = document.createElement("span");
    amountNode.className = "market-board-amount";
    amountNode.textContent = "成交 " + formatCompact(amount) + " 元";
    parts.push(amountNode);
  }
  return parts;
}

/**
 * @param {() => object} getSettings 返回当前连接配置，用于行情请求。
 */
export function bindStockSectors(getSettings) {
  const state = {
    industry: { loaded: false, busy: false, generation: 0, controller: null },
    concept: { loaded: false, busy: false, generation: 0, controller: null }
  };

  function syncReload() {
    const reload = $("#sector-shared-reload");
    if (!reload) return;
    const busy = state.industry.busy || state.concept.busy;
    reload.disabled = busy;
    reload.textContent = busy ? "读取中…" : "刷新排行";
  }

  function sharedCriteria() {
    return {
      sortBy: $("#sector-shared-sort")?.value || "change_percent",
      direction: $("#sector-shared-dir")?.value || "up",
      limit: Number($("#sector-shared-limit")?.value || 10)
    };
  }

  async function load(kind) {
    const context = state[kind];
    if (context.busy) return;
    const settings = typeof getSettings === "function" ? getSettings() : null;
    const { sortBy, direction, limit } = sharedCriteria();
    const generation = ++context.generation;
    try { context.controller?.abort(); } catch {}
    const controller = new AbortController();
    context.controller = controller;
    context.busy = true;
    renderPending(kind, sortBy);
    syncReload();
    try {
      const data = await getMarketSectors(settings, { type: kind, limit, direction, sortBy, signal: controller.signal });
      if (generation !== context.generation || controller.signal.aborted) return;
      render(kind, data, sortBy, direction);
    } catch (error) {
      if (generation !== context.generation || controller.signal.aborted) return;
      renderError(kind, describeApiError(error, "板块排行读取失败。"));
    } finally {
      if (generation === context.generation && state[kind].controller === controller) {
        state[kind].controller = null;
        state[kind].busy = false;
        syncReload();
      }
    }
  }

  function loadAll() {
    void load("industry");
    void load("concept");
  }

  function renderPending(kind, sortBy) {
    const status = $(`#sector-${kind}-status`);
    if (status) { status.className = "availability-pill is-readonly"; status.textContent = "读取中"; }
    const metric = $(`#sector-${kind}-metric`);
    if (metric) metric.textContent = SORT_LABELS[sortBy] || "涨跌幅";
  }

  function render(kind, data, sortBy, direction) {
    state[kind].loaded = true;
    const body = $(`#sector-${kind}-body`);
    const items = Array.isArray(data?.items) ? data.items.filter((item) => item && typeof item === "object") : [];
    if (body) {
      body.replaceChildren();
      if (!items.length) {
        const row = document.createElement("tr");
        const empty = document.createElement("td");
        empty.colSpan = 5;
        empty.className = "table-empty";
        empty.textContent = "接口已响应，但该维度没有返回板块记录。";
        row.append(empty);
        body.append(row);
      } else {
        items.forEach((item) => {
          const row = document.createElement("tr");
          row.append(cell(item.rank ?? "—", "market-rank-cell"));
          const name = document.createElement("td");
          const strong = document.createElement("strong");
          strong.className = "market-table-primary";
          strong.textContent = item.name || "名称未报告";
          const small = document.createElement("small");
          small.className = "market-table-secondary";
          sectorSecondaryNodes(item).forEach((part, index) => {
            if (index) small.append(document.createTextNode(" · "));
            small.append(part);
          });
          name.append(strong, small);
          row.append(name);
          row.append(cell(metricValue(item, sortBy), directionClass(sortBy === "amount" ? item.amount : sortBy === "change_5d" ? item.change_percent_5d : item.change_percent)));
          row.append(cell(item.leading_stock));
          row.append(cell(formatPercent(item.leader_change_percent), directionClass(item.leader_change_percent)));
          body.append(row);
        });
      }
    }
    const status = $(`#sector-${kind}-status`);
    if (status) {
      status.className = "quality-pill quality-" + (["valid", "degraded", "stale", "invalid", "unknown"].includes(String(data?.quality_status).toLowerCase()) ? String(data.quality_status).toLowerCase() : "unknown");
      status.textContent = qualityLabel(data?.quality_status);
    }
    const meta = $(`#sector-${kind}-meta`);
    if (meta) {
      const sortLabel = SORT_LABELS[data?.sort_by] || SORT_LABELS[sortBy] || "涨跌幅";
      const directionLabel = (data?.direction || direction) === "down" ? "从低到高" : "从高到低";
      meta.textContent = [
        "类型：" + (data?.category || kind),
        "排序：" + sortLabel + " " + directionLabel,
        "返回 " + items.length + " / " + (data?.total ?? "未报告") + " 条",
        "来源 " + (data?.source || "未报告") + " · 版本 " + (data?.source_version || "未报告"),
        "采集 " + (formatDateTime(data?.fetched_at) || "未报告")
      ].filter(Boolean).join(" · ");
    }
  }

  function renderError(kind, message) {
    const body = $(`#sector-${kind}-body`);
    if (body) {
      body.replaceChildren();
      const row = document.createElement("tr");
      const empty = document.createElement("td");
      empty.colSpan = 6;
      empty.className = "table-empty";
      empty.textContent = message;
      row.append(empty);
      body.append(row);
    }
    const status = $(`#sector-${kind}-status`);
    if (status) { status.className = "availability-pill is-error"; status.textContent = "读取失败"; }
  }

  $("#sector-shared-reload")?.addEventListener("click", loadAll);
  ["sector-shared-sort", "sector-shared-dir", "sector-shared-limit"].forEach((id) => {
    $("#" + id)?.addEventListener("change", loadAll);
  });

  return { load, loadAll };
}
