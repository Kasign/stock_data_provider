// 行情页的「行业 / 概念」两个分区：复用 market/sectors 排行接口。
// 与市场总览的热点排行不同，这里提供排序维度、方向与条数控制，且明确标注成分股待接入。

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

/**
 * @param {() => object} getSettings 返回当前连接配置，用于行情请求。
 */
export function bindStockSectors(getSettings) {
  const state = {
    industry: { loaded: false, busy: false, generation: 0, controller: null },
    concept: { loaded: false, busy: false, generation: 0, controller: null }
  };

  async function load(kind) {
    const context = state[kind];
    if (context.busy) return;
    const settings = typeof getSettings === "function" ? getSettings() : null;
    const sortBy = $(`#sector-${kind}-sort`)?.value || "change_percent";
    const direction = $(`#sector-${kind}-dir`)?.value || "up";
    const limit = Number($(`#sector-${kind}-limit`)?.value || 10);
    const generation = ++context.generation;
    try { context.controller?.abort(); } catch {}
    const controller = new AbortController();
    context.controller = controller;
    context.busy = true;
    renderPending(kind, sortBy);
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
      }
    }
  }

  function renderPending(kind, sortBy) {
    const status = $(`#sector-${kind}-status`);
    if (status) { status.className = "availability-pill is-readonly"; status.textContent = "读取中"; }
    const metric = $(`#sector-${kind}-metric`);
    if (metric) metric.textContent = SORT_LABELS[sortBy] || "涨跌幅";
    const reload = $(`#sector-${kind}-reload`);
    if (reload) { reload.disabled = true; reload.textContent = "读取中…"; }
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
        empty.colSpan = 6;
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
          small.textContent = item.code || "代码未报告";
          name.append(strong, small);
          row.append(name);
          row.append(cell(metricValue(item, sortBy), directionClass(sortBy === "amount" ? item.amount : sortBy === "change_5d" ? item.change_percent_5d : item.change_percent)));
          row.append(cell(item.leading_stock));
          row.append(cell(formatPercent(item.leader_change_percent), directionClass(item.leader_change_percent)));
          row.append(cell(formatDateTime(data?.fetched_at), "market-touch-time"));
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
    const reload = $(`#sector-${kind}-reload`);
    if (reload) { reload.disabled = false; reload.textContent = "刷新排行"; }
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
    const reload = $(`#sector-${kind}-reload`);
    if (reload) { reload.disabled = false; reload.textContent = "重试"; }
  }

  // 进入分区时懒加载一次，切换排序/方向/条数时重新请求。
  for (const kind of ["industry", "concept"]) {
    const tab = $(`#stocks-view .subview-tab[data-subview="${kind}"]`);
    tab?.addEventListener("click", () => { if (!state[kind].loaded) void load(kind); }, { once: false });
    $(`#sector-${kind}-reload`)?.addEventListener("click", () => { void load(kind); });
    $(`#sector-${kind}-sort`)?.addEventListener("change", () => { void load(kind); });
    $(`#sector-${kind}-dir`)?.addEventListener("change", () => { void load(kind); });
    $(`#sector-${kind}-limit`)?.addEventListener("change", () => { void load(kind); });
  }

  return { load };
}
