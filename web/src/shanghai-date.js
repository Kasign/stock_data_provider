// 上海（Asia/Shanghai）日历日的统一取值工具。
//
// 后端持久化一律 UTC，本地时间永远是显式的业务日历选择（见 internal/platform/time）。
// 前端所有需要"今天/某天的 A 股日历日"（纯 YYYY-MM-DD 日期，不含时刻）的地方，
// 都必须走这里，而不是 new Date().toISOString().slice(0, 10)：
// 后者按 UTC 取日期，在中国（UTC+8）凌晨 0:00–7:59 之间会差一天。

const SHANGHAI_FORMATTER = new Intl.DateTimeFormat("en-CA", {
  timeZone: "Asia/Shanghai",
  year: "numeric",
  month: "2-digit",
  day: "2-digit"
});

/**
 * 返回给定时刻对应的上海日历日（YYYY-MM-DD）。
 * @param {Date|number|string} [value] 可被 Date 构造器接受的时刻，缺省为当前时刻。
 * @returns {string} 例如 "2026-12-06"。
 */
export function shanghaiDate(value = new Date()) {
  const parts = SHANGHAI_FORMATTER.formatToParts(new Date(value));
  const fields = Object.fromEntries(parts.map((part) => [part.type, part.value]));
  return fields.year + "-" + fields.month + "-" + fields.day;
}
