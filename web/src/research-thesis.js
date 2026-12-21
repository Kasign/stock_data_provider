// 研究观点台账：本地保存的投资判断，每条可证伪。
// 数据边界：仅存用户新建的本地记录，不读取服务端、不生成演示标的、不推算评级或目标价。
export const RESEARCH_THESIS_KEY = "stock-provider-webui.research-thesis.v1";
export const MAX_RESEARCH_THESES = 100;

const MAX_SYMBOL = 32, MAX_TEXT = 2000, MAX_LINES = 20;
const DIRECTIONS = new Set(["long", "short"]);
const ACTIONS = new Set(["观察", "等待验证", "建仓", "加仓", "减仓", "退出"]);

function safeStorage(storage) {
  if (storage) return storage;
  try { return globalThis.localStorage; } catch { return null; }
}

function text(value, max = MAX_TEXT) {
  return typeof value === "string" && value.trim().length <= max ? value.trim() : "";
}

function lines(value) {
  if (!Array.isArray(value)) return [];
  if (value.length > MAX_LINES) return [];
  return value.filter(item => typeof item === "string" && item.trim().length > 0 && item.trim().length <= MAX_TEXT).map(item => item.trim());
}

function dateString(value) {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value) ? value : "";
}

export function normalizeThesis(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const id = text(raw.id, 160);
  const symbol = text(raw.symbol, MAX_SYMBOL);
  if (!id || !symbol) return null;
  const direction = DIRECTIONS.has(raw.direction) ? raw.direction : "long";
  const action = ACTIONS.has(raw.action) ? raw.action : "观察";
  const conviction = Number.isInteger(raw.conviction) && raw.conviction >= 1 && raw.conviction <= 5 ? raw.conviction : 1;
  const thesis = text(raw.thesis);
  if (!thesis) return null;
  return {
    id, symbol, direction, action, conviction, thesis,
    evidence: lines(raw.evidence),
    falsifier: lines(raw.falsifier),
    catalystDate: dateString(raw.catalystDate),
    catalystNote: text(raw.catalystNote),
    changeLog: lines(raw.changeLog),
    rule: text(raw.rule),
    createdAt: text(raw.createdAt, 64),
    updatedAt: text(raw.updatedAt, 64)
  };
}

export function readResearchTheses(storage) {
  try {
    const target = safeStorage(storage);
    if (!target) return { items: [], readable: false, valid: false };
    const raw = target.getItem(RESEARCH_THESIS_KEY);
    if (raw === null) return { items: [], readable: true, valid: true };
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed) || parsed.length > MAX_RESEARCH_THESES) return { items: [], readable: true, valid: false };
    const items = parsed.map(normalizeThesis);
    if (items.some(item => !item) || new Set(items.map(item => item.id)).size !== items.length) {
      return { items: [], readable: true, valid: false };
    }
    return { items, readable: true, valid: true };
  } catch {
    return { items: [], readable: false, valid: false };
  }
}

export function writeResearchTheses(items, storage) {
  if (!Array.isArray(items) || items.length > MAX_RESEARCH_THESES) return { ok: false, reason: "limit" };
  const normalized = items.map(normalizeThesis);
  if (normalized.some(item => !item) || new Set(normalized.map(item => item.id)).size !== normalized.length) {
    return { ok: false, reason: "invalid" };
  }
  try {
    const target = safeStorage(storage);
    if (!target) return { ok: false, reason: "unavailable" };
    const existing = readResearchTheses(target);
    if (!existing.readable || !existing.valid) return { ok: false, reason: "invalid-storage" };
    target.setItem(RESEARCH_THESIS_KEY, JSON.stringify(normalized));
    const check = readResearchTheses(target);
    return check.readable && check.valid && JSON.stringify(check.items) === JSON.stringify(normalized)
      ? { ok: true } : { ok: false, reason: "verify" };
  } catch {
    return { ok: false, reason: "unavailable" };
  }
}

export function sortByUrgency(items) {
  return [...items].sort((a, b) => {
    const ad = a.catalystDate || "9999-12-31";
    const bd = b.catalystDate || "9999-12-31";
    if (ad !== bd) return ad < bd ? -1 : 1;
    return a.symbol.localeCompare(b.symbol);
  });
}

export function thesisMetrics(items, now = new Date()) {
  const active = items.length;
  const awaitingEvidence = items.filter(item => item.action === "等待验证").length;
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const horizon = new Date(today);
  horizon.setDate(horizon.getDate() + 30);
  const nearCatalyst = items.filter(item => {
    if (!item.catalystDate) return false;
    const [y, m, d] = item.catalystDate.split("-").map(Number);
    const target = new Date(y, m - 1, d);
    return target >= today && target <= horizon;
  }).length;
  return { active, awaitingEvidence, nearCatalyst };
}
