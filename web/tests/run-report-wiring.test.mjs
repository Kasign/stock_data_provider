import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const api = await readFile(new URL("../src/api.js", import.meta.url), "utf8");
const runView = await readFile(new URL("../src/views/research/run.js", import.meta.url), "utf8");
const app = await readFile(new URL("../src/app.js", import.meta.url), "utf8");

test("切换 Run、切换服务地址和创建新 Run 时清空旧完整报告", () => {
  assert.equal([...app.matchAll(/state\\.runResult = null;\\s*\\/\\/ 切换 Run 或服务地址时，必须同步清空完整报告，避免旧 Run 内容残留。\\s*state\\.runReport = null;/g)].length, 2);
  assert.match(runView, /state\.runResult = null;\s*\/\/ 新 Run 创建前清空上一个 Run 的完整报告，防止结果跨 Run 串用。\s*state\.runReport = null;/);
});

test("完整报告读取走 /result 且 404 视为无报告", () => {
  assert.match(api, /\/api\/v1\/researchflow\/runs\/" \+ encodeURIComponent\(value\) \+ "\/result"/);
  assert.match(api, /\.then\(\(response\) => projectReportView\(response\)\)/);
  assert.match(api, /if \(error && error\.status === 404\) return null;/);
  assert.match(api, /import \{ projectReportView \} from "\.\/run-report-view\.js";/);
});

test("Run 视图在完整报告可用时优先渲染报告并在失败时回退降级视图", () => {
  assert.match(runView, /import \{ renderRunReportView \} from "\.\.\/\.\.\/run-report-view\.js";/);
  assert.match(runView, /Promise\.allSettled\(\[[\s\S]*getQuantResearchResultsView\(requestSettings, runId[\s\S]*getQuantResearchReportView\(requestSettings, runId/);
  // 完整报告读取或契约异常不得让已授权的降级结果失效。
  assert.match(runView, /if \(reportOutcome\.status === "fulfilled"\)[\s\S]*?else \{[\s\S]*?reportReadError = errorMessage\(reportOutcome\.reason\);/);
  assert.match(runView, /renderTaskResult\(result, report\);/);
  assert.match(runView, /renderTaskResult\(result, null\);/);
  // 报告与降级结果分开保存，避免既有摘要/诊断读到报告视图模型。
  assert.match(runView, /state\.runReport = report \|\| null;/);
  // 完整报告可以独立于授权领域结果读取成功。
  assert.match(runView, /if \(report\) \{[\s\S]*?renderTaskResult\(result, report\);/);
});

test("归档与复制不得把完整报告伪装成旧版研究记录", () => {
  assert.match(app, /runReport: null,/);
  assert.match(app, /if \(state\.runReport\) \{\s*\$\("#archive-run-report"\)\.textContent = "完整报告暂不支持归档";/);
  assert.match(app, /JSON\.stringify\(state\.runReport\?\.rawReport \|\| state\.runResult, null, 2\)/);
  assert.match(app, /"researchflow-report-" \+ state\.runReport\.runRef \+ "\.json"/);
});

test("Markdown export prefers the persisted full report over the legacy RunResult DTO", () => {
  assert.match(app, /const markdownSource = state\.runReport\?\.rawReport \|\| state\.runResult;/);
  assert.match(app, /buildRunResultMarkdown\(markdownSource\)/);
});
