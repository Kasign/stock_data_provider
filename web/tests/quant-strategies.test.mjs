import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { DEFAULT_SUBVIEW } from "../src/shell/router.js";
import { buildQuantStrategyDefinition, readAllQuantStrategies } from "../src/quant-strategies.js";

const rule = (ruleId, metricCode, operator, threshold) => ({ ruleId, metricCode, operator, threshold });

test("策略定义分别保存入场和退出规则组", () => {
  const definition = buildQuantStrategyDefinition({
    name: "趋势策略",
    description: "入场与退出独立判断",
    entryCombination: "all",
    entryRules: [
      rule("entry_ma", "ma20_distance", "gte", "0.02"),
      rule("entry_mom", "momentum_5d", "gt", "0")
    ],
    exitCombination: "any",
    exitRules: [rule("exit_mom", "momentum_20d", "lt", "-0.02")]
  });
  assert.equal(definition.rule_set_version, "rules.v2");
  assert.equal(definition.algorithm_version, "strategy-evaluator.v2");
  assert.equal(definition.rules.entry.combination, "all");
  assert.equal(definition.rules.exit.combination, "any");
  assert.deepEqual(definition.rules.entry.rules.map(value => value.rule_id), ["entry_ma", "entry_mom"]);
  assert.deepEqual(definition.rules.exit.rules.map(value => value.rule_id), ["exit_mom"]);
});

test("入场和退出规则编号必须全局唯一", () => {
  assert.throws(() => buildQuantStrategyDefinition({
    name: "重复规则",
    entryRules: [rule("same", "momentum_5d", "gt", "0")],
    exitRules: [rule("same", "momentum_20d", "lt", "0")]
  }), /规则编号重复/);
});

test("两组规则都必须存在，阈值精度不能自动舍入", () => {
  assert.throws(() => buildQuantStrategyDefinition({
    name: "缺少退出规则",
    entryRules: [rule("entry", "momentum_5d", "gt", "0")],
    exitRules: []
  }), /退出规则至少需要一条/);
  assert.throws(() => buildQuantStrategyDefinition({
    name: "精度检查",
    entryRules: [rule("entry", "momentum_5d", "gt", "0.1234567890123")],
    exitRules: [rule("exit", "momentum_20d", "lt", "0")]
  }), /精度/);
});

test("策略名称和说明按服务端 UTF-8 字节上限提前校验", () => {
  assert.throws(() => buildQuantStrategyDefinition({
    name: "策".repeat(41),
    entryRules: [rule("entry", "momentum_5d", "gt", "0")],
    exitRules: [rule("exit", "momentum_20d", "lt", "0")]
  }), /120 个 UTF-8 字节/);
  assert.throws(() => buildQuantStrategyDefinition({
    name: "正常名称",
    description: "描".repeat(667),
    entryRules: [rule("entry", "momentum_5d", "gt", "0")],
    exitRules: [rule("exit", "momentum_20d", "lt", "0")]
  }), /2000 个 UTF-8 字节/);
});

test("策略页面读取全部游标分页，不会只显示前 50 个", async () => {
  const calls = [];
  const items = await readAllQuantStrategies(async (_settings, options) => {
    calls.push(options);
    if (!options.cursor) return {
      schema_version: "2.0.0",
      items: Array.from({ length: 50 }, (_, index) => ({
        strategy_ref: "strategy_" + index, current_version: 1, name: "策略" + index,
        rules: { entry: { combination: "all", rules: [] }, exit: { combination: "all", rules: [] } }
      })),
      next_cursor: "next-page"
    };
    return {
      schema_version: "2.0.0",
      items: [{ strategy_ref: "strategy_50", current_version: 1, name: "策略50", rules: {} }],
      next_cursor: null
    };
  }, {});
  assert.equal(items.length, 51);
  assert.equal(calls.length, 2);
  assert.equal(calls[1].cursor, "next-page");
});

test("策略分页游标不推进时明确失败，不无限循环", async () => {
  await assert.rejects(readAllQuantStrategies(async () => ({
    schema_version: "2.0.0",
    items: [{ strategy_ref: "strategy_1", current_version: 1, name: "策略", rules: {} }],
    next_cursor: "same-cursor"
  }), {}), /分页游标没有推进/);
});

test("策略与回测默认打开策略管理", () => {
  assert.equal(DEFAULT_SUBVIEW.quant, "strategy");
});

test("策略页面使用入场和退出两个独立编辑器", async () => {
  const source = await readFile(new URL("../src/quant-strategies.js", import.meta.url), "utf8");
  const html = await readFile(new URL("../index.html", import.meta.url), "utf8");
  assert.match(source, /quant-strategy-entry-rules/);
  assert.match(source, /quant-strategy-exit-rules/);
  assert.match(source, /rule_set_version: "rules.v2"/);
  assert.match(html, /id="quant-strategy-entry-combination"/);
  assert.match(html, /id="quant-strategy-exit-combination"/);
});

test("策略列表等待 Owner Session 并提供退出登录清理入口", async () => {
  const source = await readFile(new URL("../src/quant-strategies.js", import.meta.url), "utf8");
  assert.doesNotMatch(source, /^\s*void refresh\(\);\s*$/m);
  assert.match(source, /return \{ refresh, clear \};/);
  assert.match(source, /requestGeneration !== generation/);
  assert.match(source, /generation \+= 1/);
});

test("主入口在 Owner Session 恢复、登录及进入策略页时刷新策略列表", async () => {
  const source = await readFile(new URL("../src/app.js", import.meta.url), "utf8");
  assert.match(source, /const quantStrategies = bindQuantStrategies\(/);
  assert.match(source, /if \(state\.view === "quant"\) void quantStrategies\.refresh\(\);/);
  assert.match(source, /else if \(nextView === "quant"\) void quantStrategies\.refresh\(\);/);
  assert.match(source, /refreshAuthenticatedWorkspace\(\);\s*return true;/);
  assert.match(source, /quantStrategies\.clear\(\);/);
});


test("策略读取错误不会把所有服务端异常误报为 Owner Session 未登录", async () => {
  const source = await readFile(new URL("../src/quant-strategies.js", import.meta.url), "utf8");
  assert.doesNotMatch(source, /请确认 Owner Session 已登录后重试/);
  assert.match(source, /error\?\.status === 401/);
  assert.match(source, /error\?\.status === 403/);
  assert.match(source, /error\?\.status === 404/);
  assert.match(source, /quant\.strategy_stored_definition_corrupt/);
});


test("回测最近交易日响应使用正确的 YYYY-MM-DD 匹配规则", async () => {
  const source = await readFile(new URL("../src/quant-strategies.js", import.meta.url), "utf8");
  assert.ok(source.includes(String.raw`if (/^\d{4}-\d{2}-\d{2}$/.test(date)) {`));
});


test("策略列表契约错误提示使用当前 2.0.0 Schema 版本", async () => {
  const source = await readFile(new URL("../src/quant-strategies.js", import.meta.url), "utf8");
  assert.match(source, /schema_version !== "2\.0\.0"/);
  assert.match(source, /策略列表响应结构与 2\.0\.0 契约不一致/);
  assert.doesNotMatch(source, /策略列表响应结构与 1\.0\.0 契约不一致/);
});
