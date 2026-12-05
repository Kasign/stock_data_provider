// 通用 DOM 读写工具。抽出来给各视图模块复用，避免每个模块各自实现一份。
// 只做最小能力：按选择器取节点、按选择器写文本。

export const $ = (selector) => document.querySelector(selector);

export function setText(selector, value) {
  const target = $(selector);
  if (target) target.textContent = value == null || value === "" ? "—" : String(value);
}

/** 生成一个表格单元格，空值统一显示为破折号。 */
export function makeCell(value, className = "") {
  const cell = document.createElement("td");
  if (className) cell.className = className;
  cell.textContent = value == null || value === "" ? "—" : String(value);
  return cell;
}
