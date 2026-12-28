import test from "node:test";
import assert from "node:assert/strict";
import { bindAdminConfig } from "../src/admin-config-bindings.js";

test("普通设置页不再读取或修改服务端内部 Quant 授权策略", async () => {
  let requests = 0;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => {
    requests += 1;
    throw new Error("不应请求内部授权策略 API");
  };
  try {
    const binding = bindAdminConfig({
      document: { querySelector: () => null },
      settings: {}
    });
    assert.equal(binding.refreshPolicies, undefined);
    assert.equal(requests, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});
