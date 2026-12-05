import { test } from "node:test";
import assert from "node:assert/strict";
import {
  RESEARCH_THESIS_KEY, MAX_RESEARCH_THESES,
  normalizeThesis, readResearchTheses, writeResearchTheses, sortByUrgency, thesisMetrics
} from "../src/research-thesis.js";

function fakeStorage(seed = {}) {
  const data = new Map(Object.entries(seed));
  return {
    getItem: key => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => data.set(key, String(value)),
    removeItem: key => data.delete(key)
  };
}

function validThesis(overrides = {}) {
  return {
    id: "th-1", symbol: "600519.SH", direction: "long", action: "观察", conviction: 3,
    thesis: "市场按周期品定价，但业务结构变化可能带来估值框架切换",
    evidence: ["Run 20261201-001 授权领域结果"], falsifier: ["毛利率同比继续下行"],
    catalystDate: "2026-12-18", catalystNote: "季报披露", changeLog: ["12-01 证据 1 → 2"],
    rule: "证据 ≥ 4/5 加仓；反证触发减仓", createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-01T00:00:00Z",
    ...overrides
  };
}

test("normalizeThesis 拒绝缺字段与空变异认知，不生成演示数据", () => {
  assert.equal(normalizeThesis(null), null);
  assert.equal(normalizeThesis({}), null);
  assert.equal(normalizeThesis({ id: "x", symbol: "600519.SH" }), null);
  assert.equal(normalizeThesis(validThesis({ thesis: "   " })), null);
  assert.equal(normalizeThesis(validThesis({ symbol: "x".repeat(33) })), null);
});

test("normalizeThesis 收敛非法枚举并在上限内保留行数组", () => {
  const item = normalizeThesis(validThesis({ direction: "sideways", action: "梭哈", conviction: 9, evidence: ["", " 证据 "] }));
  assert.equal(item.direction, "long");
  assert.equal(item.action, "观察");
  assert.equal(item.conviction, 1);
  assert.deepEqual(item.evidence, ["证据"]);
  assert.equal(normalizeThesis(validThesis({ evidence: Array(21).fill("x") })).evidence.length, 0);
});

test("readResearchTheses 空存储返回空数组且标明可读", () => {
  const result = readResearchTheses(fakeStorage());
  assert.deepEqual(result, { items: [], readable: true, valid: true });
});

test("readResearchTheses 对损坏或超限数据 fail-closed", () => {
  const broken = fakeStorage({ [RESEARCH_THESIS_KEY]: "{not json" });
  assert.deepEqual(readResearchTheses(broken), { items: [], readable: false, valid: false });
  const tooMany = Array.from({ length: MAX_RESEARCH_THESES + 1 }, (_, i) => validThesis({ id: "th-" + i }));
  const over = fakeStorage({ [RESEARCH_THESIS_KEY]: JSON.stringify(tooMany) });
  assert.equal(readResearchTheses(over).valid, false);
  const dup = fakeStorage({ [RESEARCH_THESIS_KEY]: JSON.stringify([validThesis(), validThesis()]) });
  assert.equal(readResearchTheses(dup).valid, false);
});

test("writeResearchTheses 写后读回校验，拒绝非法数据", () => {
  const storage = fakeStorage();
  assert.deepEqual(writeResearchTheses([validThesis()], storage), { ok: true });
  assert.equal(readResearchTheses(storage).items.length, 1);
  assert.equal(writeResearchTheses([{ id: "x" }], storage).ok, false);
  const unavailable = { getItem() { throw new Error("blocked"); }, setItem() { throw new Error("blocked"); } };
  assert.equal(writeResearchTheses([validThesis()], unavailable).ok, false);
});

test("sortByUrgency 按催化日期升序，无日期排最后", () => {
  const items = [
    validThesis({ id: "none", catalystDate: "" }),
    validThesis({ id: "late", catalystDate: "2027-01-15" }),
    validThesis({ id: "soon", catalystDate: "2026-12-10" })
  ];
  assert.deepEqual(sortByUrgency(items).map(item => item.id), ["soon", "late", "none"]);
});

test("DOM 绑定层空状态显式提示且不填演示数据", async () => {
  const source = await (await import("node:fs/promises")).readFile(
    new URL("../src/research-thesis-view.js", import.meta.url), "utf8");
  assert.match(source, /尚无本地判断/, "无记录时必须提示用户新建，而不是填充假数据");
  assert.match(source, /不会预置演示标的/, "空态文案应声明不预置演示标的");
  assert.match(source, /尚未登记证据/, "详情空段应显式提示未登记，不能编造证据");
  assert.doesNotMatch(source, /DEMO|600519/, "源码中不得出现演示标的");
});

test("thesisMetrics 统计判断数、等待证据数与 30 天内验证点", () => {
  const now = new Date(2026, 11, 3);
  const items = [
    validThesis({ id: "a", action: "等待验证", catalystDate: "2026-12-18" }),
    validThesis({ id: "b", action: "观察", catalystDate: "2026-12-20" }),
    validThesis({ id: "c", action: "等待验证", catalystDate: "2027-03-01" }),
    validThesis({ id: "d", action: "建仓", catalystDate: "" })
  ];
  assert.deepEqual(thesisMetrics(items, now), { active: 4, awaitingEvidence: 2, nearCatalyst: 2 });
});
