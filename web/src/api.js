import { buildQuantResearchCommand, buildQuantBacktestCommand, buildReportResearchCommand, projectDailyBacktestView, projectResultsView, projectRunView, projectStrategyEvaluationView } from "./researchflow-flow.js";
import { projectReportView } from "./run-report-view.js";
import { mockResponse } from "./mock/index.js";

export const SETTINGS_KEY = "stock-provider-webui.settings.v1";
const DEFAULTS = Object.freeze({ marketBase: "/", analysisBase: "/" });
const PERSISTED_SETTINGS = "{}";

export function loadSettings() {
  try {
    const raw = localStorage.getItem(SETTINGS_KEY);
    const value = { ...DEFAULTS };
    // Connection paths and credentials are deployment-owned; clear the old split-path/API-key payload.
    if (raw !== null && raw !== PERSISTED_SETTINGS) localStorage.setItem(SETTINGS_KEY, PERSISTED_SETTINGS);
    return value;
  } catch {
    return { ...DEFAULTS };
  }
}

export function saveSettings() {
  const value = { ...DEFAULTS };
  localStorage.setItem(SETTINGS_KEY, PERSISTED_SETTINGS);
  if (localStorage.getItem(SETTINGS_KEY) !== PERSISTED_SETTINGS) {
    throw new Error("Root Server API 配置未能保存，请检查浏览器存储权限或可用空间。");
  }
  return value;
}

export function clearSettings() {
  localStorage.removeItem(SETTINGS_KEY);
  if (localStorage.getItem(SETTINGS_KEY) !== null) {
    throw new Error("未能确认本地连接设置已清除，请检查浏览器存储后重试。");
  }
  return { ...DEFAULTS };
}

function isValidISODate(value) {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const [year, month, day] = value.split("-").map(Number);
  const date = new Date(Date.UTC(year, month - 1, day));
  return date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day;
}

async function request(path, { method = "GET", body, signal, timeoutMs = 0, csrf = false, headers: extraHeaders = {} } = {}) {
  // 演示数据：仅在 ?mock=1（或本次标签页已开启）时接管，未命中继续走真实请求。
  const mocked = mockResponse(path, { method, body });
  if (mocked !== undefined) return mocked;

  const headers = { Accept: "application/json", ...extraHeaders };
  if (csrf) {
    if (!ownerCSRFToken) throw new Error("当前页面没有可用的 CSRF Token，请先恢复 Owner Session。");
    headers["X-CSRF-Token"] = ownerCSRFToken;
  }
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const requestPath = path;
  let requestSignal = signal;
  let timeoutController = null;
  let timeoutId = null;
  let timedOut = false;
  let abortListener = null;

  if (Number.isFinite(timeoutMs) && timeoutMs > 0) {
    timeoutController = new AbortController();
    abortListener = () => timeoutController.abort(signal?.reason);
    if (signal?.aborted) abortListener();
    else signal?.addEventListener("abort", abortListener, { once: true });
    timeoutId = globalThis.setTimeout(() => {
      timedOut = true;
      timeoutController.abort();
    }, timeoutMs);
    requestSignal = timeoutController.signal;
  }

  try {
    const response = await fetch(requestPath, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: requestSignal,
      credentials: "same-origin"
    });
    const text = await response.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch { data = { message: text.slice(0, 500) }; }
    }
    if (!response.ok) {
      const error = data && typeof data === "object" ? data.error : undefined;
      const rawMessage = error?.message
        || (typeof error === "string" ? error : "")
        || (typeof data === "string" ? data : "")
        || data?.message
        || `HTTP ${response.status} ${response.statusText}`;
      // Bound diagnostics even when a valid JSON error envelope contains an oversized message.
      const failure = new Error(String(rawMessage).slice(0, 500));
      failure.status = response.status;
      failure.code = String(error?.code || data?.code || "http_error").slice(0, 120);
      failure.requestId = String(error?.request_id || response.headers.get("X-Request-ID") || "").slice(0, 200);
      throw failure;
    }
    return data ?? {};
  } catch (error) {
    if (timedOut) {
      const timeoutError = new Error(`请求超过 ${Math.max(1, Math.ceil(timeoutMs / 1000))} 秒仍未完成。`);
      timeoutError.code = "request_timeout";
      timeoutError.timeout = true;
      throw timeoutError;
    }
    throw error;
  } finally {
    if (timeoutId !== null) globalThis.clearTimeout(timeoutId);
    if (abortListener) signal?.removeEventListener("abort", abortListener);
  }
}

export function analysisLiveness(settings, signal) {
  return request("/healthz", { signal });
}
export function analysisHealth(settings, signal) {
  return request("/api/readyz", { signal });
}
export function getDataSources(settings, signal) {
  return request("/api/v1/data-sources", { signal });
}
export function getMarketQuotes(settings, symbols, signal, { timeoutMs = 30000 } = {}) {
  const values = Array.isArray(symbols) ? symbols.map((value) => String(value ?? "").trim().toUpperCase()) : [];
  if (!values.length || values.length > 50 || values.some((value) => !value)) {
    return Promise.reject(new Error("批量行情查询需要 1–50 个非空 A 股代码。"));
  }
  if (new Set(values).size !== values.length) {
    return Promise.reject(new Error("批量行情查询不允许重复证券代码。"));
  }
  const query = new URLSearchParams({ symbols: values.join(",") });
  return request("/api/v1/market/quotes?" + query.toString(), {
    signal,
    timeoutMs
  });
}
export function getDataSourceDiagnostics(settings, signal) {
  return request("/api/v1/data-sources/diagnostics", { signal });
}

const PROVIDER_PROBE_CHECKS = new Set([
  "connectivity", "contract", "quality", "freshness", "cross_provider", "storage"
]);
const PROVIDER_PROBE_CAPABILITIES = new Set([
  "quote", "daily_bars", "stock_basic", "stock_search", "stock_universe",
  "index_quotes", "index_catalog", "market_breadth", "sector_rankings",
  "market_capital_flow", "limit_pool", "dragon_tiger", "announcements",
  "trading_calendar", "security_trading_status", "price_limit_event", "stock_boards",
  "fundamentals", "valuations", "hot_ranking", "capital_flow", "chip_distribution"
]);
const PROVIDER_PROBE_MARKETS = new Set(["SH_MAIN", "SZ_MAIN", "CHINEXT", "STAR", "BSE"]);

export function runDataSourceProbe(settings, options = {}, signal) {
  const scope = String(options.scope ?? "all");
  const timeoutSeconds = Number(options.timeoutSeconds ?? 12);
  if (!["all", "core"].includes(scope)) {
    return Promise.reject(new Error("Provider 探测范围只能是 all 或 core。"));
  }
  if (!Number.isInteger(timeoutSeconds) || timeoutSeconds < 1 || timeoutSeconds > 30) {
    return Promise.reject(new Error("Provider 单项探测超时必须为 1–30 秒。"));
  }

  const body = { scope, timeout_seconds: timeoutSeconds };
  if (options.checks !== undefined) {
    if (!Array.isArray(options.checks)) {
      return Promise.reject(new Error("Provider 诊断维度必须是数组。"));
    }
    const checks = options.checks.map((value) => String(value ?? "").trim());
    if (checks.some((value) => !PROVIDER_PROBE_CHECKS.has(value))
      || new Set(checks).size !== checks.length) {
      return Promise.reject(new Error("Provider 诊断维度包含不支持或重复的值。"));
    }
    body.checks = checks;
  }
  if (options.capabilities !== undefined) {
    if (!Array.isArray(options.capabilities)) {
      return Promise.reject(new Error("Provider 探测能力必须是数组。"));
    }
    const capabilities = options.capabilities.map((value) => String(value ?? "").trim());
    if (!capabilities.length || capabilities.some((value) => !PROVIDER_PROBE_CAPABILITIES.has(value))
      || new Set(capabilities).size !== capabilities.length) {
      return Promise.reject(new Error("Provider 探测能力列表为空、重复或包含不支持的能力。"));
    }
    body.capabilities = capabilities;
  }
  if (options.markets !== undefined) {
    if (!Array.isArray(options.markets)) {
      return Promise.reject(new Error("Provider 探测市场必须是数组。"));
    }
    const markets = options.markets.map((value) => String(value ?? "").trim());
    if (markets.length > 1 || markets.some((value) => !PROVIDER_PROBE_MARKETS.has(value))) {
      return Promise.reject(new Error("Provider 探测市场最多选择一个有效市场板块。"));
    }
    if (markets.length) body.markets = markets;
  }
  if (options.symbols !== undefined) {
    if (!Array.isArray(options.symbols)) {
      return Promise.reject(new Error("Provider 探测股票代码必须是数组。"));
    }
    const symbols = options.symbols.map((value) => String(value ?? "").trim().toUpperCase());
    if (symbols.length > 1 || symbols.some((value) => !/^\d{6}\.(SH|SZ|BJ)$/.test(value))) {
      return Promise.reject(new Error("Provider 探测股票代码最多填写一个标准 A 股代码。"));
    }
    if (symbols.length) body.symbols = symbols;
  }
  return request("/api/v1/data-sources/probe", {
    method: "POST", body, signal, csrf: true
  });
}

export function getDataSourceProbeHistory(settings, { limit = 20, signal } = {}) {
  const value = Number(limit);
  if (!Number.isInteger(value) || value < 1 || value > 100) {
    return Promise.reject(new Error("Provider 探测历史条数必须为 1–100。"));
  }
  const query = new URLSearchParams({ limit: String(value) });
  return request("/api/v1/data-sources/probe/history?" + query.toString(), {
    signal
  });
}
export function getMarketValuations(settings, symbols, signal, { timeoutMs = 30000 } = {}) {
  const normalizedSymbols = Array.isArray(symbols) ? symbols.map((item) => String(item ?? "").trim()).filter(Boolean) : [];
  if (!normalizedSymbols.length || normalizedSymbols.length > 100) {
    return Promise.reject(new Error("估值查询需要 1–100 个规范 A 股代码。"));
  }
  const query = new URLSearchParams({ symbols: normalizedSymbols.join(",") });
  return request(`/api/v1/market/valuations?${query}`, {
    signal,
    timeoutMs
  });
}
export function getMarketHotStocks(settings, { type = "popular", limit = 10, signal } = {}) {
  const rankingType = ["popular", "surge"].includes(String(type)) ? String(type) : "popular";
  const boundedLimit = Math.max(1, Math.min(100, Math.trunc(Number(limit) || 10)));
  const query = new URLSearchParams({ type: rankingType, limit: String(boundedLimit) });
  return request("/api/v1/market/hot-stocks?" + query.toString(), { signal });
}
export function getMarketIndices(settings, signal) { return request("/api/v1/market/indices", { signal }); }

export function getMarketStocks(settings, { page = 1, pageSize = 50, includeMA = true, adjustment = "forward_adjusted", signal, timeoutMs = 30000 } = {}) {
  const normalizedPage = Math.max(1, Math.min(10000, Math.trunc(Number(page) || 1)));
  const normalizedPageSize = Math.max(1, Math.min(100, Math.trunc(Number(pageSize) || 50)));
  const allowedAdjustments = new Set(["none", "forward_adjusted", "backward_adjusted"]);
  const normalizedAdjustment = allowedAdjustments.has(String(adjustment)) ? String(adjustment) : "forward_adjusted";
  const query = new URLSearchParams({
    page: String(normalizedPage),
    page_size: String(normalizedPageSize),
    include_ma: String(Boolean(includeMA)),
    adjustment: normalizedAdjustment
  });
  return request("/api/v1/market/stocks?" + query.toString(), {
    signal,
    timeoutMs
  });
}
export function getMarketSentiment(settings, { date = "", signal } = {}) {
  if (date && !isValidISODate(date)) return Promise.reject(new Error("市场情绪快照日期必须是有效日期。"));
  const query = new URLSearchParams();
  if (date) query.set("date", date);
  const suffix = query.size ? "?" + query.toString() : "";
  return request("/api/v1/market/sentiment" + suffix, {
    signal
  });
}
export function getMarketSentimentHistory(settings, { start, end, limit = 120, signal } = {}) {
  if (!isValidISODate(start) || !isValidISODate(end)) {
    return Promise.reject(new Error("市场情绪历史查询需要有效的开始和结束日期。"));
  }
  if (start > end) return Promise.reject(new Error("市场情绪历史开始日期不能晚于结束日期。"));
  const normalizedLimit = Math.max(1, Math.min(500, Math.trunc(Number(limit) || 120)));
  const query = new URLSearchParams({ start, end, limit: String(normalizedLimit) });
  return request("/api/v1/market/sentiment/history?" + query.toString(), {
    signal
  });
}
export function getMarketCapitalFlow(settings, { start, end, signal } = {}) {
  if (!isValidISODate(start) || !isValidISODate(end)) return Promise.reject(new Error("市场资金流查询需要有效的开始和结束日期。"));
  if (start > end) return Promise.reject(new Error("市场资金流查询开始日期不能晚于结束日期。"));
  const startTime = Date.parse(start + "T00:00:00Z"), endTime = Date.parse(end + "T00:00:00Z");
  // 闭区间包含首尾日期；差值达到 2000 天即为 2001 个自然日。
  if (endTime - startTime >= 2000 * 86400000) return Promise.reject(new Error("市场资金流查询范围不能超过 2000 个自然日。"));
  const query = new URLSearchParams({ start, end });
  return request("/api/v1/market/capital-flow?" + query.toString(), { signal });
}
export function getMarketSession(settings, at = "", signal) {
  const query = new URLSearchParams();
  if (at) query.set("at", at);
  return request("/api/v1/market/session" + (query.size ? "?" + query.toString() : ""), {
    signal
  });
}

export function getIndexCatalog(settings, { tag = "cn_concept", signal } = {}) {
  const allowedTags = new Set(["cn_concept", "region", "tszs", "industry", "tushare"]);
  const normalizedTag = allowedTags.has(String(tag)) ? String(tag) : "cn_concept";
  const query = new URLSearchParams({ tag: normalizedTag });
  return request("/api/v1/market/index-catalog?" + query.toString(), {
    signal
  });
}

export function getIndexConstituents(settings, symbol, { source = "", asOf = "", signal } = {}) {
  const normalizedSymbol = String(symbol ?? "").trim();
  if (!normalizedSymbol) return Promise.reject(new Error("指数代码不能为空。"));
  const query = new URLSearchParams();
  if (source) query.set("source", source);
  if (asOf) query.set("as_of", asOf);
  const suffix = query.size ? "?" + query.toString() : "";
  return request("/api/v1/market/indices/" + encodeURIComponent(normalizedSymbol) + "/constituents" + suffix, {
    signal
  });
}

export function getIndexDailyBars(settings, symbol, { start, end, source = "", signal } = {}) {
  const normalizedSymbol = String(symbol ?? "").trim();
  if (!normalizedSymbol) return Promise.reject(new Error("指数代码不能为空。"));
  if (!isValidISODate(start) || !isValidISODate(end)) {
    return Promise.reject(new Error("指数日线需要有效的开始和结束日期。"));
  }
  if (String(start) > String(end)) return Promise.reject(new Error("开始日期不能晚于结束日期。"));
  const query = new URLSearchParams({ start: String(start), end: String(end) });
  if (source) query.set("source", source);
  return request("/api/v1/market/indices/" + encodeURIComponent(normalizedSymbol) + "/daily?" + query.toString(), {
    signal
  });
}

export function getStockPriceLimitRule(settings, symbol, date, signal) {
  const normalizedSymbol = String(symbol ?? "").trim();
  if (!normalizedSymbol) return Promise.reject(new Error("股票代码不能为空。"));
  if (!isValidISODate(date)) return Promise.reject(new Error("涨跌幅规则查询需要有效的交易日期。"));
  const query = new URLSearchParams({ date: String(date) });
  return request("/api/v1/stocks/" + encodeURIComponent(normalizedSymbol) + "/price-limit-rule?" + query.toString(), {
    signal
  });
}

export function getStockTradingStatus(settings, symbol, date, { asOf = "", signal, timeoutMs = 30000 } = {}) {
  const normalizedSymbol = String(symbol ?? "").trim();
  if (!normalizedSymbol) return Promise.reject(new Error("股票代码不能为空。"));
  if (!isValidISODate(date)) return Promise.reject(new Error("交易状态查询需要有效的交易日期。"));
  const query = new URLSearchParams({ date: String(date) });
  if (asOf) query.set("as_of", asOf);
  return request("/api/v1/stocks/" + encodeURIComponent(normalizedSymbol) + "/trading-status?" + query.toString(), {
    signal, timeoutMs
  });
}

export function getMarketBreadth(settings, signal) { return request("/api/v1/market/breadth", { signal }); }
export function getMarketSectors(settings, { type = "industry", limit = 10, direction = "up", sortBy = "change_percent", signal } = {}) { const query=new URLSearchParams({type:String(type),limit:String(limit),direction:String(direction),sort_by:String(sortBy)});return request("/api/v1/market/sectors?"+query.toString(),{signal}); }
export function getMarketLimitPool(settings, { type = "up", limit = 30, date = "", signal } = {}) {
  if (date && !isValidISODate(date)) return Promise.reject(new Error("涨跌停池查询日期必须是有效日期。"));
  const query = new URLSearchParams({ type: String(type), limit: String(limit) });
  if (date) query.set("date", date);
  return request("/api/v1/market/limit-pools?" + query.toString(), { signal });
}

export function getMarketDragonTiger(settings,{date="",page=1,pageSize=50,signal}={}){const query=new URLSearchParams({page:String(page),page_size:String(pageSize)});if(date)query.set("date",date);return request("/api/v1/market/dragon-tiger?"+query.toString(),{signal});}
export function getTradingCalendar(settings,{start,end,signal}={}){if(!isValidISODate(start)||!isValidISODate(end))return Promise.reject(new Error("交易日历需要有效的开始和结束日期。"));if(start>end)return Promise.reject(new Error("交易日历开始日期不能晚于结束日期。"));const query=new URLSearchParams({start:String(start),end:String(end)});return request("/api/v1/market/trading-calendar?"+query.toString(),{signal});}

export function getLatestTradingDay(settings,{signal,timeoutMs=30000}={}){return request("/api/v1/market/latest-trading-day",{signal,timeoutMs});}

export function getStockProfile(settings, symbol, signal, { timeoutMs = 30000 } = {}) { return request("/api/v1/stocks/" + encodeURIComponent(symbol) + "/profile", { signal, timeoutMs }); }
export function getStockBoards(settings, symbol, signal, { timeoutMs = 30000 } = {}) { return request("/api/v1/stocks/" + encodeURIComponent(symbol) + "/boards", { signal, timeoutMs }); }
export function getStockFundamentals(settings, symbol, { year, quarter, signal, timeoutMs = 30000 } = {}) { const query=new URLSearchParams({year:String(year),quarter:String(quarter)});return request("/api/v1/stocks/" + encodeURIComponent(symbol) + "/fundamentals?" + query.toString(), { signal, timeoutMs }); }
export function getStockAnnouncements(settings, symbol, { startDate="", endDate="", page=1, pageSize=20, signal, timeoutMs = 30000 } = {}) { const query=new URLSearchParams({page:String(page),page_size:String(pageSize)});if(startDate)query.set("start_date",startDate);if(endDate)query.set("end_date",endDate);return request("/api/v1/stocks/" + encodeURIComponent(symbol) + "/announcements?" + query.toString(), { signal, timeoutMs }); }

export function searchStocks(settings, query, { limit = 10, signal, timeoutMs = 15000 } = {}) {
  const params = new URLSearchParams({ q: String(query ?? "").trim(), limit: String(limit) });
  return request(`/api/v1/stocks/search?${params}`, { signal, timeoutMs });
}
export function getMarketBundle(settings, symbol, { lookbackDays = 120, adjustment = "forward_adjusted", asOf = "", timeoutMs = 30000 } = {}, signal) {
  const query = new URLSearchParams({
    lookback_days: String(lookbackDays),
    adjustment
  });
  if (asOf) query.set("as_of", asOf);
  return request(`/api/v1/bundles/${encodeURIComponent(symbol)}?${query}`, {
    signal,
    timeoutMs
  });
}
export function getQuote(settings, symbol, signal, { timeoutMs = 30000 } = {}) {
  return request(`/api/v1/quotes/${encodeURIComponent(symbol)}`, { signal, timeoutMs });
}
export function getDailyBars(settings, symbol, { limit = 120, adjustment = "forward_adjusted", start = "", end = "", timeoutMs = 30000 } = {}, signal) {
  const query = new URLSearchParams({ limit: String(limit), adjustment });
  if (start) query.set("start", start);
  if (end) query.set("end", end);
  return request(`/api/v1/bars/${encodeURIComponent(symbol)}/daily?${query}`, { signal, timeoutMs });
}
export function getChipDistribution(settings, symbol, signal, { timeoutMs = 30000 } = {}) {
  return request(`/api/v1/stocks/${encodeURIComponent(symbol)}/chip-distribution`, {
    signal,
    timeoutMs
  });
}

export function getCapitalFlow(settings, symbol, signal, { timeoutMs = 30000 } = {}) {
  return request(`/api/v1/stocks/${encodeURIComponent(symbol)}/capital-flow`, {
    signal,
    timeoutMs
  });
}


// Owner CSRF state is intentionally memory-only; never persist it in browser storage.
let ownerCSRFToken = "";

function validateOwnerPassword(value, fieldName) {
  if (typeof value !== "string") throw new Error(`${fieldName} 必须是字符串。`);
  const bytes = new TextEncoder().encode(value).byteLength;
  if (bytes < 1 || bytes > 1024) throw new Error(`${fieldName} 的 UTF-8 长度必须为 1–1024 字节。`);
}

function validateNewOwnerPassword(value, fieldName) {
  validateOwnerPassword(value, fieldName);
  if (Array.from(value).length < 8) throw new Error(`${fieldName} 至少需要 8 个字符。`);
}

function ownerRequest(settings, path, { method = "GET", body, signal, csrf = false } = {}) {
  const headers = {};
  if (csrf) {
    if (!ownerCSRFToken) throw new Error("当前页面没有可用的 CSRF Token，请先恢复 Owner Session。");
    headers["X-CSRF-Token"] = ownerCSRFToken;
  }
  return request(path, { method, body, signal, headers }).catch((error) => {
    if (error?.status === 401 && error?.code === "server.session_unauthenticated") ownerCSRFToken = "";
    throw error;
  });
}

export function clearOwnerSessionMemory() {
  ownerCSRFToken = "";
}

export async function loginOwnerSession(settings, password, signal) {
  validateOwnerPassword(password, "管理员密码");
  const result = await ownerRequest(settings, "/api/v1/owner/session", {
    method: "POST", body: { password }, signal
  });
  if (typeof result?.csrf_token !== "string" || !result.csrf_token) {
    ownerCSRFToken = "";
    throw new Error("登录响应缺少 CSRF Token，无法建立安全会话。");
  }
  ownerCSRFToken = result.csrf_token;
  return result;
}

export function getOwnerSetupStatus(settings, signal) {
  return ownerRequest(settings, "/api/v1/owner/setup", { signal });
}

export async function setupOwnerPassword(settings, newPassword, signal) {
  validateNewOwnerPassword(newPassword, "新管理员密码");
  const result = await ownerRequest(settings, "/api/v1/owner/setup", {
    method: "POST", body: { new_password: newPassword }, signal
  });
  if (typeof result?.csrf_token !== "string" || !result.csrf_token) {
    ownerCSRFToken = "";
    throw new Error("密码设置响应缺少 CSRF Token，无法建立安全会话。");
  }
  ownerCSRFToken = result.csrf_token;
  return result;
}

export async function createAnonymousOwnerSession(settings, signal) {
  const result = await ownerRequest(settings, "/api/v1/owner/session/anonymous", { method: "POST", signal });
  if (typeof result?.csrf_token !== "string" || !result.csrf_token) {
    ownerCSRFToken = "";
    throw new Error("免密会话响应缺少 CSRF Token，无法建立安全会话。");
  }
  ownerCSRFToken = result.csrf_token;
  return result;
}

export async function setOwnerPasswordLogin(settings, enabled, newPassword = "", signal) {
  if (typeof enabled !== "boolean") throw new Error("密码登录开关状态无效。");
  if (enabled) validateNewOwnerPassword(newPassword, "新管理员密码");
  const result = await ownerRequest(settings, "/api/v1/owner/password-login", {
    method: "PUT", body: enabled ? { enabled: true, new_password: newPassword } : { enabled: false },
    signal, csrf: true
  });
  if (enabled) {
    if (typeof result?.csrf_token !== "string" || !result.csrf_token) {
      ownerCSRFToken = "";
      throw new Error("密码设置响应缺少 CSRF Token，请重新登录。");
    }
    ownerCSRFToken = result.csrf_token;
  }
  return result;
}
export function getOwnerSession(settings, signal) {
  return ownerRequest(settings, "/api/v1/owner/session", { signal });
}

export async function restoreOwnerSession(settings, signal) {
  const session = await getOwnerSession(settings, signal);
  const result = await ownerRequest(settings, "/api/v1/owner/session/csrf", {
    method: "POST", signal
  });
  if (typeof result?.csrf_token !== "string" || !result.csrf_token) {
    ownerCSRFToken = "";
    throw new Error("CSRF 恢复响应无效，请重新登录。");
  }
  ownerCSRFToken = result.csrf_token;
  return { ...session, csrf_token: ownerCSRFToken };
}

export async function logoutOwnerSession(settings, signal) {
  const result = await ownerRequest(settings, "/api/v1/owner/session", {
    method: "DELETE", signal, csrf: true
  });
  ownerCSRFToken = "";
  return result;
}

export async function rotateOwnerSession(settings, signal) {
  const result = await ownerRequest(settings, "/api/v1/owner/session/rotate", {
    method: "POST", signal, csrf: true
  });
  if (typeof result?.csrf_token !== "string" || !result.csrf_token) {
    ownerCSRFToken = "";
    throw new Error("Session 轮换响应缺少 CSRF Token，请重新登录。");
  }
  ownerCSRFToken = result.csrf_token;
  return result;
}

export async function changeOwnerPassword(settings, currentPassword, newPassword, signal) {
  validateOwnerPassword(currentPassword, "当前密码");
  validateNewOwnerPassword(newPassword, "新密码");
  const result = await ownerRequest(settings, "/api/v1/owner/password", {
    method: "PUT",
    body: { current_password: currentPassword, new_password: newPassword },
    signal,
    csrf: true
  });
  ownerCSRFToken = "";
  return result;
}


// Researchflow Run API — SRV-CTR-001. Browser requests use the existing
// HttpOnly Owner Session cookie; mutating calls require the in-memory CSRF token.
function researchflowRequestOptions(signalOrOptions, options = {}) {
  if (signalOrOptions && typeof signalOrOptions === "object" && !("aborted" in signalOrOptions)) {
    return { ...signalOrOptions, ...options };
  }
  return { signal: signalOrOptions, ...options };
}

export function createResearchflowRun(settings, command, signalOrOptions, options = {}) {
  if (!command || typeof command !== "object" || Array.isArray(command)) {
    return Promise.reject(new Error("Researchflow 创建请求必须是对象。"));
  }
  const requestOptions = researchflowRequestOptions(signalOrOptions, options);
  const timeoutMs = requestOptions.timeoutMs ?? 180 * 60 * 1000;
  return request("/api/v1/researchflow/runs", {
    method: "POST", body: command, signal: requestOptions.signal, timeoutMs, csrf: true
  }).catch((error) => {
    if (error?.code === "request_timeout") {
      const seconds = Math.max(1, Math.ceil(timeoutMs / 1000));
      error.creationOutcomeUnknown = true;
      error.message = `创建请求超过 ${seconds} 秒仍未完成，服务端可能已接收 Run。请先核实 Run 记录，不要盲目重复提交。`;
    }
    throw error;
  });
}

// 按当前 Owner Session 查询服务端保存的 Run 历史；游标只用于继续读取下一页。
export function listResearchflowRuns(settings, { limit = 20, cursor = null, signal } = {}) {
  if (!Number.isInteger(limit) || limit < 1 || limit > 50) {
    return Promise.reject(new Error("Researchflow 历史每页数量必须在 1 到 50 之间。"));
  }
  if (cursor !== null && (typeof cursor !== "string" || !cursor.trim() || cursor.length > 4096)) {
    return Promise.reject(new Error("Researchflow 历史分页游标无效。"));
  }
  const query = new URLSearchParams({ limit: String(limit) });
  if (cursor !== null) query.set("cursor", cursor);
  return request("/api/v1/researchflow/runs?" + query.toString(), { signal });
}

export function getResearchflowRun(settings, runRef, signal) {
  const value = String(runRef ?? "").trim();
  if (!value || value !== String(runRef) || value.length > 255) {
    return Promise.reject(new Error("Researchflow Run 引用无效。"));
  }
  return request("/api/v1/researchflow/runs/" + encodeURIComponent(value), { signal });
}

export function getResearchflowRunAttempts(settings, runRef, signal) {
  const value = String(runRef ?? "").trim();
  if (!value || value !== String(runRef) || value.length > 255) {
    return Promise.reject(new Error("Researchflow Run 引用无效。"));
  }
  return request("/api/v1/researchflow/runs/" + encodeURIComponent(value) + "/attempts", {
    signal,
    timeoutMs: 20000
  });
}

export function cancelResearchflowRun(settings, runRef, signal) {
  const value = String(runRef ?? "").trim();
  if (!value || value !== String(runRef) || value.length > 255) {
    return Promise.reject(new Error("Researchflow Run 引用无效。"));
  }
  return request("/api/v1/researchflow/runs/" + encodeURIComponent(value) + "/cancel", {
    method: "POST", signal, csrf: true
  });
}

// Authorized domain results only (SRV-CTR-001 1.3.0). This is not the full
// research report projection and must not be rendered as one.
export function getResearchflowRunResults(settings, runRef, signalOrOptions, options = {}) {
  const value = String(runRef ?? "").trim();
  if (!value || value !== String(runRef) || value.length > 255) {
    return Promise.reject(new Error("Researchflow Run 引用无效。"));
  }
  const requestOptions = researchflowRequestOptions(signalOrOptions, options);
  return request("/api/v1/researchflow/runs/" + encodeURIComponent(value) + "/results", {
    signal: requestOptions.signal,
    timeoutMs: requestOptions.timeoutMs ?? 20000
  });
}

// 读取显式登记的 Quant Stage Output；只允许策略评估与日线回测两个 Stage Code。
// 404 表示该 Run 未执行对应 Stage 或 Stage 尚无可读输出。
export function getResearchflowRunStageOutput(settings, runRef, stageCode, signal) {
  const value = String(runRef ?? "").trim();
  if (!value || value !== String(runRef) || value.length > 255) {
    return Promise.reject(new Error("Researchflow Run 引用无效。"));
  }
  if (!["quant.strategy.evaluate", "quant.backtest"].includes(stageCode)) {
    return Promise.reject(new Error("Researchflow Stage Code 无效。"));
  }
  return request(
    "/api/v1/researchflow/runs/" + encodeURIComponent(value) +
      "/stages/" + encodeURIComponent(stageCode) + "/output",
    { signal, timeoutMs: 20000 }
  );
}

export function getQuantDailyBacktestView(settings, runRef, signal) {
  return getResearchflowRunStageOutput(settings, runRef, "quant.backtest", signal)
    .then((response) => projectDailyBacktestView(response))
    .catch((error) => {
      if (error && error.status === 404) return null;
      throw error;
    });
}

export function getQuantResearchStrategyEvaluationView(settings, runRef, signal) {
  return getResearchflowRunStageOutput(settings, runRef, "quant.strategy.evaluate", signal)
    .then((response) => projectStrategyEvaluationView(response))
    .catch((error) => {
      if (error && error.status === 404) return null;
      throw error;
    });
}

// 读取完整报告：/result 返回持久化 RunResult 原样正文。无报告（404）视为
// "本次任务未产出完整报告"，由调用方回退到降级结果视图，不当作读取故障。
export function getResearchflowRunReport(settings, runRef, signalOrOptions, options = {}) {
  const value = String(runRef ?? "").trim();
  if (!value || value !== String(runRef) || value.length > 255) {
    return Promise.reject(new Error("Researchflow Run 引用无效。"));
  }
  const requestOptions = researchflowRequestOptions(signalOrOptions, options);
  return request("/api/v1/researchflow/runs/" + encodeURIComponent(value) + "/result", {
    signal: requestOptions.signal,
    timeoutMs: requestOptions.timeoutMs ?? 20000
  });
}

export function getQuantResearchReportView(settings, runRef, signalOrOptions, options = {}) {
  return getResearchflowRunReport(settings, runRef, signalOrOptions, options)
    .then((response) => projectReportView(response))
    .catch((error) => {
      if (error && error.status === 404) return null;
      throw error;
    });
}

// ---- WebUI 主流程高阶 helper（契约层入口）----
// 这三个函数把 researchflow-flow.js 的契约构造/投影与上面的 HTTP helper 组合，
// 供 app.js 主流程直接使用。它们不引入新协议：命令仍走 createResearchflowRun，
// 投影规则与契约层单元测试共享同一份纯函数实现。

// 创建单标的 quant.research Run。示例输入：
//   { symbol: "600519.SH", idempotencyKey: "k", factorCode: "momentum_5d", asOfDate: "2026-11-27", window: {...} }
// 非法标的/幂等键/factor_code 在发请求前由契约层拒绝（同步抛错在函数内转为 rejected Promise）。
export function createQuantResearchRun(settings, input, signalOrOptions, options = {}) {
  let command;
  try {
    command = buildQuantResearchCommand(input || {});
  } catch (error) {
    return Promise.reject(error);
  }
  return createResearchflowRun(settings, command, signalOrOptions, options);
}

// 创建单证券日线回测 Run；策略版本和成本假设由调用方明确提交。
export function createQuantBacktestRun(settings, input, signalOrOptions, options = {}) {
  let command;
  try {
    command = buildQuantBacktestCommand(input || {});
  } catch (error) {
    return Promise.reject(error);
  }
  return createResearchflowRun(settings, command, signalOrOptions, options);
}

// 创建单标的 report.research Run：量化四阶段 + News 采集，终态产出完整报告。
// News 阶段参数是空对象（契约 schema 已固定），因此只需复用同一份量化参数。
export function createReportResearchRun(settings, input, signalOrOptions, options = {}) {
  let command;
  try {
    command = buildReportResearchCommand(input || {});
  } catch (error) {
    return Promise.reject(error);
  }
  return createResearchflowRun(settings, command, signalOrOptions, options);
}

// 查询 Run 并返回投影后的 Run/Stage 状态视图（无事件/Attempt 伪造字段）。
export function getQuantResearchRunView(settings, runRef, signal) {
  return getResearchflowRun(settings, runRef, signal).then((aggregate) => projectRunView(aggregate));
}

// 读取已授权领域结果并返回降级结果视图（非完整报告，risk 无 payload）。
export function getQuantResearchResultsView(settings, runRef, signalOrOptions, options = {}) {
  return getResearchflowRunResults(settings, runRef, signalOrOptions, options)
    .then((response) => projectResultsView(response));
}

// ---- 服务端已注册的管理 API（Owner Session）----
// 这些路由后端已存在但前端此前未消费。写请求必须带 CSRF；身份只来自 HttpOnly Cookie，
// 不发送 Authorization / API Key。路径参数做严格白名单校验，避免越权或路径注入。

function adminPathSegment(value, fieldName) {
  const text = String(value ?? "").trim();
  if (!text || text !== String(value) || text.length > 255 ||
      !/^[A-Za-z0-9._:-]+$/.test(text) || text.includes("..")) {
    throw new Error(`${fieldName} 无效。`);
  }
  return text;
}

function adminWriteBody(body, fieldName) {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    throw new Error(`${fieldName} 必须是对象。`);
  }
  return body;
}

export function getNotificationChannel(settings, channelRef, signal) {
  let ref;
  try { ref = adminPathSegment(channelRef, "channel_ref"); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/notification/channels/" + encodeURIComponent(ref), { signal });
}

export function publishNotificationChannelVersion(settings, channelRef, body, signal) {
  let ref, payload;
  try {
    ref = adminPathSegment(channelRef, "channel_ref");
    payload = adminWriteBody(body, "通知渠道配置请求");
  } catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/notification/channels/" + encodeURIComponent(ref) + "/versions", {
    method: "POST", body: payload, signal, csrf: true
  });
}

export function getNotificationSubscription(settings, subscriptionId, signal) {
  let id;
  try { id = adminPathSegment(subscriptionId, "subscription_id"); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/notification/subscriptions/" + encodeURIComponent(id), { signal });
}

export function createNotificationSubscription(settings, body, signal) {
  let payload;
  try { payload = adminWriteBody(body, "通知订阅请求"); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/notification/subscriptions", {
    method: "POST", body: payload, signal, csrf: true
  });
}

export function appendNotificationSubscriptionVersion(settings, subscriptionId, body, signal) {
  let id, payload;
  try {
    id = adminPathSegment(subscriptionId, "subscription_id");
    payload = adminWriteBody(body, "通知订阅版本请求");
  } catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/notification/subscriptions/" + encodeURIComponent(id) + "/versions", {
    method: "PUT", body: payload, signal, csrf: true
  });
}

// Quant 策略定义 API：数据始终来自服务端，浏览器只提交规则配置，不提交指标结果。
export function getQuantStrategies(settings, { limit = 50, cursor, signal } = {}) {
  const value = Number(limit);
  if (!Number.isInteger(value) || value < 1 || value > 50) {
    return Promise.reject(new Error("策略列表条数必须为 1–50。"));
  }
  if (cursor !== undefined && (typeof cursor !== "string" || !cursor.trim() || cursor.length > 1024)) {
    return Promise.reject(new Error("策略列表游标无效。"));
  }
  const query = new URLSearchParams({ limit: String(value) });
  if (cursor !== undefined) query.set("cursor", cursor);
  return ownerRequest(settings, "/api/v1/owner/quant/strategies?" + query.toString(), { signal });
}

export function createQuantStrategy(settings, definition, signal) {
  let payload;
  try { payload = adminWriteBody(definition, "Quant 策略定义"); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/quant/strategies", {
    method: "POST",
    body: { schema_version: "2.0.0", definition: payload },
    signal,
    csrf: true
  });
}

export function appendQuantStrategyVersion(settings, strategyRef, expectedVersion, definition, signal) {
  let ref, payload;
  try {
    ref = adminPathSegment(strategyRef, "strategy_ref");
    payload = adminWriteBody(definition, "Quant 策略定义");
  } catch (error) { return Promise.reject(error); }
  if (!Number.isSafeInteger(expectedVersion) || expectedVersion < 1) {
    return Promise.reject(new Error("策略当前版本必须是正整数。"));
  }
  return ownerRequest(settings, "/api/v1/owner/quant/strategies/" + encodeURIComponent(ref) + "/versions", {
    method: "POST",
    body: { schema_version: "2.0.0", expected_version: expectedVersion, definition: payload },
    signal,
    csrf: true
  });
}

export function getQuantResultAccessPolicy(settings, signal) {
  return ownerRequest(settings, "/api/v1/owner/quant/result-access-policy", { signal });
}

// 运行配置状态只读：回显服务端进程真实装配的 LLM 与通知渠道事实。
export function getRuntimeConfig(settings, signal) {
  return ownerRequest(settings, "/api/v1/owner/runtime-config", { signal });
}

// LLM 网关自检：真实调用一次网关，返回脱敏身份字段。会消耗额度，因此只在
// Owner 明确点击时发起，不做自动轮询。
export function probeLLMGateway(settings, signal) {
  return ownerRequest(settings, "/api/v1/owner/runtime-config/llm-probe", {
    method: "POST", signal, csrf: true
  });
}

// 模板清单只读：本进程真实注册的 Workflow Template 与完整报告可用性。
export function getResearchflowTemplates(settings, signal) {
  return ownerRequest(settings, "/api/v1/owner/researchflow/templates", { signal });
}

export function publishQuantResultAccessPolicy(settings, body, signal) {
  let payload;
  try { payload = adminWriteBody(body, "Quant 策略发布请求"); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/quant/result-access-policy", {
    method: "PUT", body: payload, signal, csrf: true
  });
}

export function revokeQuantResultAccessPolicy(settings, body, signal) {
  let payload;
  try { payload = adminWriteBody(body, "Quant 策略撤销请求"); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/quant/result-access-policy/revoke", {
    method: "POST", body: payload, signal, csrf: true
  });
}

const DATA_POLICY_PATHS = Object.freeze({
  "daily-bars-access-policy": "/api/v1/owner/data/daily-bars-access-policy",
  "security-status-facts-access-policy": "/api/v1/owner/data/security-status-facts-access-policy",
  "order-book-facts-access-policy": "/api/v1/owner/data/order-book-facts-access-policy"
});

function dataPolicyPath(policyRef) {
  const path = DATA_POLICY_PATHS[String(policyRef ?? "")];
  if (!path) throw new Error("数据类策略引用无效。");
  return path;
}

export function getDailyBarsAccessPolicy(settings, signal) {
  return ownerRequest(settings, DATA_POLICY_PATHS["daily-bars-access-policy"], { signal });
}

export function getSecurityStatusFactsAccessPolicy(settings, signal) {
  return ownerRequest(settings, DATA_POLICY_PATHS["security-status-facts-access-policy"], { signal });
}

export function getOrderBookFactsAccessPolicy(settings, signal) {
  return ownerRequest(settings, DATA_POLICY_PATHS["order-book-facts-access-policy"], { signal });
}

export function publishAccessPolicyVersion(settings, policyRef, body, signal) {
  let base, payload;
  try {
    base = dataPolicyPath(policyRef);
    payload = adminWriteBody(body, "数据类策略发布请求");
  } catch (error) { return Promise.reject(error); }
  // 后端 dataPolicyPublishRequest 要求 schema_version=1.0.0；统一在此补齐，
  // 不让调用方遗漏必填字段导致无意义的 400。
  const requestBody = { schema_version: "1.0.0", ...payload };
  return ownerRequest(settings, base + "/versions", {
    method: "POST", body: requestBody, signal, csrf: true
  });
}

// ---- News Evidence 只读查询 API（DEC-PLAT-002-082，Owner Session）----
// 单条按 NewsID 读取；列表走 POST + 封闭过滤器分页。CallerRef/PurposeCode/
// ContentLevel/SystemAsOf 由服务端注入，前端不传、也不可覆盖。

function newsEvidenceID(value) {
  const text = String(value ?? "").trim();
  if (!text || text !== String(value) || text.length > 256) {
    throw new Error("News 证据引用无效。");
  }
  return text;
}

function newsEvidenceListBody(body) {
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    throw new Error("News 证据列表请求必须是对象。");
  }
  return body;
}

export function getNewsEvidence(settings, newsId, signal) {
  let id;
  try { id = newsEvidenceID(newsId); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/news/evidence/" + encodeURIComponent(id), { signal });
}

export function listNewsEvidence(settings, body, signal) {
  let payload;
  try { payload = newsEvidenceListBody(body); }
  catch (error) { return Promise.reject(error); }
  return ownerRequest(settings, "/api/v1/owner/news/evidence", {
    method: "POST", body: payload, signal, csrf: true
  });
}

// ---- Platform 统一诊断（Owner 可读）----
// /api/diagnostics 是顶层 /diagnostics 的浏览器可见别名（Owner Session Cookie
// Path 限定在 /api）。返回各模块就绪性 Check，前端按 check_id 前缀过滤展示。

export function getServerDiagnostics(settings, signal) {
  return ownerRequest(settings, "/api/diagnostics", { signal });
}


// StockQA 会话与问答 API。所有请求复用 Owner Session Cookie，写操作使用内存中的 CSRF Token。
function stockQAConversationID(value) {
  const id = String(value ?? "").trim();
  if (!/^conv_[0-9a-f]{32}$/.test(id)) throw new Error("问股会话 ID 无效。");
  return id;
}
export function listStockQAConversations(settings, { cursor = "", limit = 100, signal } = {}) {
  if (!Number.isInteger(limit) || limit < 1 || limit > 100) return Promise.reject(new Error("问股会话列表数量必须在 1 到 100 之间。"));
  if (typeof cursor !== "string" || cursor.length > 2048) return Promise.reject(new Error("问股会话列表游标无效。"));
  const query = new URLSearchParams({ limit: String(limit) });
  if (cursor) query.set("cursor", cursor);
  return ownerRequest(settings, "/api/v1/stockqa/conversations?" + query.toString(), { signal });
}
export function createStockQAConversation(settings, title = "新建问股", signal) {
  const value = String(title ?? "").trim() || "新建问股";
  if (Array.from(value).length > 255) return Promise.reject(new Error("问股会话标题不能超过 255 个字符。"));
  return ownerRequest(settings, "/api/v1/stockqa/conversations", {
    method: "POST", body: { schema_version: "1.0.0", title: value }, signal, csrf: true
  });
}
export function getStockQAConversation(settings, conversationID, signal) {
  const id = stockQAConversationID(conversationID);
  return ownerRequest(settings, "/api/v1/stockqa/conversations/" + encodeURIComponent(id), { signal });
}
export function listStockQAMessages(settings, conversationID, { afterSequence = 0, limit = 500, signal } = {}) {
  const id = stockQAConversationID(conversationID);
  if (!Number.isSafeInteger(afterSequence) || afterSequence < 0) return Promise.reject(new Error("问股消息游标无效。"));
  if (!Number.isInteger(limit) || limit < 1 || limit > 500) return Promise.reject(new Error("问股消息读取数量必须在 1 到 500 之间。"));
  const query = new URLSearchParams({ after_sequence: String(afterSequence), limit: String(limit) });
  return ownerRequest(settings, "/api/v1/stockqa/conversations/" + encodeURIComponent(id) + "/messages?" + query.toString(), { signal });
}
export function askStockQAQuestion(settings, conversationID, question, signal) {
  const id = stockQAConversationID(conversationID), value = String(question ?? "");
  if (!value.trim() || Array.from(value).length > 4000) return Promise.reject(new Error("问题不能为空，且不能超过 4000 个字符。"));
  return ownerRequest(settings, "/api/v1/stockqa/conversations/" + encodeURIComponent(id) + "/messages", {
    method: "POST", body: { schema_version: "1.0.0", question: value }, signal, csrf: true
  });
}
export function deleteStockQAConversation(settings, conversationID, signal) {
  const id = stockQAConversationID(conversationID);
  return ownerRequest(settings, "/api/v1/stockqa/conversations/" + encodeURIComponent(id), {
    method: "DELETE", signal, csrf: true
  });
}
