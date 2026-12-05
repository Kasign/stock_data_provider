import assert from "node:assert/strict";
import test from "node:test";
import { readinessDependencyValue } from "../src/data-center.js";

test("就绪依赖按 Root Server 注册的 Check ID 读取", () => {
  const dependencies = {
    "server.storage.mariadb": "ok",
    "server.storage.redis": "ok",
    // 历史短名不得覆盖服务端正式 Check ID。
    mariadb: "unavailable",
    redis: "unavailable"
  };

  assert.equal(readinessDependencyValue(dependencies, "mariadb"), "ok");
  assert.equal(readinessDependencyValue(dependencies, "redis"), "ok");
});

test("就绪响应缺少依赖时返回空值", () => {
  assert.equal(readinessDependencyValue({ "server.storage.mariadb": "ok" }, "redis"), "");
  assert.equal(readinessDependencyValue(null, "mariadb"), "");
});
