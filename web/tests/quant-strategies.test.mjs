import test from "node:test";
import assert from "node:assert/strict";
import { buildQuantStrategyDefinition } from "../src/quant-strategies.js";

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
