// 路由内核：一级 Tab、页内横向 Tab、股票详情，以及旧 hash 的静默重定向。
// 只负责解析与生成地址，不触碰 DOM，方便单测。

export const PRIMARY_TABS = Object.freeze([
  "market",
  "stocks",
  "watchlist",
  "research",
  "screening",
  "quant",
  "chat",
  "learn",
  "system",
  "settings"
]);

export const TAB_TITLES = Object.freeze({
  market: "市场总览",
  stocks: "行情",
  watchlist: "自选股",
  research: "研究中心",
  screening: "选股",
  quant: "策略与回测",
  chat: "问股",
  learn: "学习中心",
  system: "系统状态",
  settings: "设置"
});

// 页内横向 Tab 的合法取值。未列出的子路径按默认子 Tab 处理。
export const SUBVIEWS = Object.freeze({
  stocks: ["all", "industry", "concept"],
  research: ["thesis", "run", "report", "notes", "tracking"],
  quant: ["factor", "strategy", "backtest", "result"],
  chat: ["session", "evidence"],
  learn: ["catalog", "mine"],
  system: ["health", "tasks", "notifications", "alerts", "data"],
  stock: ["overview", "chart", "technical", "capital", "financial", "research"]
});

export const DEFAULT_SUBVIEW = Object.freeze({
  stocks: "all",
  research: "thesis",
  quant: "strategy",
  chat: "session",
  learn: "catalog",
  system: "health",
  stock: "overview"
});

// 旧书签与旧文档里的 hash，统一重定向，避免失效。
export const LEGACY_HASH = Object.freeze({
  "market-data": "market",
  tasks: "research/run",
  data: "system/data",
  diagnostics: "system/data",
  alerts: "system/alerts",
  notifications: "system/notifications"
});

const STOCK_PREFIX = "stock";

function decode(value) {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

function splitHash(rawHash) {
  const raw = String(rawHash || "").replace(/^#/, "").trim();
  if (!raw) return null;
  return raw.split("/").filter((part) => part.length > 0).map(decode);
}

/**
 * 解析任意 hash 为路由对象。
 * 返回值始终是合法路由：未知值回退到市场总览，不抛错。
 */
export function parseRoute(rawHash) {
  const parts = splitHash(rawHash);
  if (!parts || parts.length === 0) {
    return { kind: "tab", tab: "market", sub: null, symbol: null, hash: "#market" };
  }

  const [head, ...rest] = parts;
  const legacy = LEGACY_HASH[head];
  if (legacy) {
    const [legacyTab, legacySub] = legacy.split("/");
    return buildTabRoute(legacyTab, legacySub ?? rest[0] ?? null);
  }

  if (head === STOCK_PREFIX) {
    const symbol = String(rest[0] || "").toUpperCase();
    if (!symbol) return buildTabRoute("stocks", null);
    return { kind: "stock", tab: null, sub: null, symbol, hash: routeToHash({ kind: "stock", symbol }) };
  }

  if (!PRIMARY_TABS.includes(head)) {
    return buildTabRoute("market", null);
  }

  const allowed = SUBVIEWS[head] || [];
  const requested = rest[0] || null;
  const sub = requested && allowed.includes(requested) ? requested : null;
  return buildTabRoute(head, sub);
}

function buildTabRoute(tab, sub) {
  const normalizedTab = PRIMARY_TABS.includes(tab) ? tab : "market";
  const allowed = SUBVIEWS[normalizedTab] || [];
  const normalizedSub = sub && allowed.includes(sub) ? sub : null;
  return { kind: "tab", tab: normalizedTab, sub: normalizedSub, symbol: null, hash: routeToHash({ kind: "tab", tab: normalizedTab, sub: normalizedSub }) };
}

/** 生成规范化 hash（含 #）。 */
export function routeToHash(route) {
  if (!route) return "#market";
  if (route.kind === "stock") {
    return "#" + STOCK_PREFIX + "/" + String(route.symbol || "").toUpperCase();
  }
  const tab = PRIMARY_TABS.includes(route.tab) ? route.tab : "market";
  const allowed = SUBVIEWS[tab] || [];
  if (route.sub && allowed.includes(route.sub)) return "#" + tab + "/" + route.sub;
  return "#" + tab;
}

/** 取某个 Tab 实际生效的子视图：显式指定优先，否则用默认值。 */
export function resolveSub(route) {
  if (!route || route.kind !== "tab") return null;
  const allowed = SUBVIEWS[route.tab] || [];
  if (allowed.length === 0) return null;
  return route.sub && allowed.includes(route.sub) ? route.sub : DEFAULT_SUBVIEW[route.tab];
}

export function isPrimaryTab(value) {
  return PRIMARY_TABS.includes(value);
}

/** 旧一级视图名到新 Tab / 子 Tab 的映射，供 setView 兼容程序内旧调用。 */
export const LEGACY_VIEW_TARGETS = Object.freeze({
  tasks: { view: "research", sub: "run" },
  data: { view: "system", sub: "data" },
  diagnostics: { view: "system", sub: "data" },
  alerts: { view: "system", sub: "alerts" },
  notifications: { view: "system", sub: "notifications" }
});
