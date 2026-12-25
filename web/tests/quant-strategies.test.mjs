import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { DEFAULT_SUBVIEW } from "../src/shell/router.js";
import { buildQuantStrategyDefinition, readAllQuantStrategies } from "../src/quant-strategies.js";

test("策略定义构造器保留多条规则、规则编号和 all/any 组合", () => {
  const definition = buildQuantStrategyDefinition({
    name: "多指标观察",
    description: "均线与动量共同确认",
    combination: "all",
    rules: [
      { ruleId: "rule_ma", metricCode: "ma20_distance", operator: "gte", threshold: "0.02" },
      { ruleId: "rule_mom", metricCode: "momentum_5d", operator: "gt", threshold: "0" },
      { ruleId: "rule_sma", metricCode: "sma", operator: "lt", threshold: "100" }
    ]
  });
  assert.equal(definition.rules.combination, "all");
  assert.deepEqual(definition.rules.rules.map(rule => rule.rule_id), ["rule_ma", "rule_mom", "rule_sma"]);
  assert.deepEqual(definition.rules.rules.map(rule => rule.metric_code), ["ma20_distance", "momentum_5d", "sma"]);
});

test("策略定义构造器拒绝超出指标精度的阈值且不自动舍入", () => {
  assert.throws(() => buildQuantStrategyDefinition({
    name: "精度检查",
    combination: "any",
    rules: [{ metricCode: "momentum_5d", operator: "gt", threshold: "0.1234567890123" }]
  }), /精度/);
});

test("策略名称和说明按服务端 UTF-8 字节上限提前校验", () => {
  assert.throws(() => buildQuantStrategyDefinition({
    name: "策".repeat(41),
    rules: [{ metricCode: "momentum_5d", operator: "gt", threshold: "0" }]
  }), /120 个 UTF-8 字节/);
  assert.throws(() => buildQuantStrategyDefinition({
    name: "正常名称",
    description: "描".repeat(667),
    rules: [{ metricCode: "momentum_5d", operator: "gt", threshold: "0" }]
  }), /2000 个 UTF-8 字节/);
});

test("策略页面读取全部游标分页，不会只显示前 50 个", async () => {
  const calls = [];
  const items = await readAllQuantStrategies(async (_settings, options) => {
    calls.push(options);
    if (!options.cursor) {
      return {
        schema_version: "1.0.0",
        items: Array.from({ length: 50 }, (_, index) => ({
          strategy_ref: "strategy_" + index, current_version: 1, name: "策略" + index, rules: { rules: [] }
        })),
        next_cursor: "next-page"
      };
    }
    return {
      schema_version: "1.0.0",
      items: [{ strategy_ref: "strategy_50", current_version: 1, name: "策略50", rules: { rules: [] } }],
      next_cursor: null
    };
  }, {});
  assert.equal(items.length, 51);
  assert.equal(calls.length, 2);
  assert.equal(calls[1].cursor, "next-page");
});
test("策略分页游标不推进时明确失败，不无限循环", async () => {
  await assert.rejects(readAllQuantStrategies(async () => ({
    schema_version: "1.0.0",
    items: [{ strategy_ref: "strategy_1", current_version: 1, name: "策略", rules: { rules: [] } }],
    next_cursor: "same-cursor"
  }), {}), /分页游标没有推进/);
});

test("策略与回测默认打开已接入的策略管理，而不是待接入的因子研究", () => {
  assert.equal(DEFAULT_SUBVIEW.quant, "strategy");
});

test("策略列表不在 Owner Session 恢复前自动请求，并提供退出登录清理入口", async () => {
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
