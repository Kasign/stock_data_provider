import test from "node:test";
import assert from "node:assert/strict";
import { sanitizeFailureCode } from "../src/format.js";
import { readRecentTasks, upsertRecentTask } from "../src/recent-tasks.js";

// 现场问题：一次 Run 的四个 Stage 同时失败时，错误码被截成
// "…,quant_sma20_input_pit_unavailable,quant_tr"，用户无法判断第四个 Stage 缺什么。

const FOUR_CODES = [
  "quant_factor_input_pit_unavailable",
  "quant_risk_input_trading_facts_unavailable",
  "quant_sma20_input_pit_unavailable",
  "quant_trend_input_pit_unavailable"
].join(",");

function makeStorage(seed = {}) {
  const values = new Map(Object.entries(seed));
  return {
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); }
  };
}

test("keeps every stage reason code instead of cutting at 120 characters", () => {
  assert.ok(FOUR_CODES.length > 120, "fixture must be longer than the old truncation limit");
  const sanitized = sanitizeFailureCode(FOUR_CODES);
  assert.equal(sanitized, FOUR_CODES);
  for (const code of FOUR_CODES.split(",")) {
    assert.ok(sanitized.includes(code), "missing reason code " + code);
  }
});

test("strips control characters and trims surrounding whitespace", () => {
  assert.equal(sanitizeFailureCode("  a\u0000b\u001fc\n  "), "abc");
  assert.equal(sanitizeFailureCode(undefined), "");
  assert.equal(sanitizeFailureCode(42), "");
});

test("only marks an explicit truncation beyond the defensive limit", () => {
  const long = "x".repeat(600);
  const sanitized = sanitizeFailureCode(long);
  assert.equal(sanitized.length, 513);
  assert.ok(sanitized.endsWith("…"));
});

test("recent task history round-trips the full multi-stage code list", () => {
  const storage = makeStorage();
  upsertRecentTask({
    task_id: "task-multi-stage",
    status: "failed",
    failure_code: FOUR_CODES,
    error_message: "任务执行失败"
  }, storage);
  const items = readRecentTasks(storage);
  assert.equal(items.length, 1);
  assert.equal(items[0].failure_code, FOUR_CODES);
});
