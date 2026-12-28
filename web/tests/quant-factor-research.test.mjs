import test from "node:test";
import assert from "node:assert/strict";
import { factorResearchTemplateAvailability } from "../src/quant-factor-research.js";

const single = { templateRef: "quant.factor.research", templateVersion: "1.0.0" };
const series = { templateRef: "quant.factor.research.series", templateVersion: "1.0.0" };

test("单日模板可用时不要求多日期模板同时注册", () => {
  assert.deepEqual(factorResearchTemplateAvailability({ templates: [single] }), {
    single: true, series: false
  });
});

test("多日期模板可用时不要求单日模板同时注册", () => {
  assert.deepEqual(factorResearchTemplateAvailability({ templates: [series] }), {
    single: false, series: true
  });
});

test("两种模板均注册时分别报告可用", () => {
  assert.deepEqual(factorResearchTemplateAvailability({ templates: [single, series] }), {
    single: true, series: true
  });
});

test("模板清单缺失或为空时两种能力均不可用", () => {
  assert.deepEqual(factorResearchTemplateAvailability(null), {
    single: false, series: false
  });
  assert.deepEqual(factorResearchTemplateAvailability({ templates: [] }), {
    single: false, series: false
  });
});
