import test from "node:test";
import assert from "node:assert/strict";
import { shanghaiDate } from "../src/shanghai-date.js";

test("returns the Asia/Shanghai calendar date for a UTC instant", () => {
  // 2026-12-06 03:00 UTC = 2026-12-06 11:00 北京时间，同一天。
  assert.equal(shanghaiDate(new Date("2026-12-06T03:00:00Z")), "2026-12-06");
});

test("does not roll back a day for early-morning UTC instants", () => {
  // 2026-12-06 18:00 UTC = 2026-12-07 02:00 北京时间（已跨天）。
  // 用 toISOString().slice(0,10) 会得 2026-12-06，但上海日历日应为 2026-12-07。
  assert.equal(shanghaiDate(new Date("2026-12-06T18:00:00Z")), "2026-12-07");
  // 对比确认 UTC 当天确实不同，证明不能再用 toISOString 兜底。
  assert.notEqual(new Date("2026-12-06T18:00:00Z").toISOString().slice(0, 10), "2026-12-07");
});

test("defaults to the current instant", () => {
  const value = shanghaiDate();
  assert.match(value, /^\d{4}-\d{2}-\d{2}$/);
});
