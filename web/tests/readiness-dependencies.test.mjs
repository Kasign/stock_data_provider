import assert from "node:assert/strict";
import test from "node:test";
import { diagnosticDependencyValues, readinessDependencyValue } from "../src/data-center.js";

test("就绪依赖按 Root Server 注册的 Check ID 读取", () => {
  const dependencies = {
    "server.storage.mariadb": "healthy",
    "server.storage.redis": "healthy",
    // 历史短名不得覆盖服务端正式 Check ID。
    mariadb: "unavailable",
    redis: "unavailable"
  };

  assert.equal(readinessDependencyValue(dependencies, "mariadb"), "healthy");
  assert.equal(readinessDependencyValue(dependencies, "redis"), "healthy");
});

test("就绪响应缺少依赖时返回空值", () => {
  assert.equal(readinessDependencyValue({ "server.storage.mariadb": "healthy" }, "redis"), "");
  assert.equal(readinessDependencyValue(null, "mariadb"), "");
});

test("Readiness 为 503 时仍从独立诊断报告读取 MariaDB 和 Redis 状态", () => {
  const dependencies = diagnosticDependencyValues({
    diagnostics: {
      results: [
        { check_id: "server.storage.mariadb", observation: { status: "healthy" } },
        { check_id: "server.storage.redis", observation: { status: "unavailable" } },
        { check_id: "server.storage.schema", observation: { status: "healthy" } }
      ]
    }
  });

  assert.equal(readinessDependencyValue(dependencies, "mariadb"), "healthy");
  assert.equal(readinessDependencyValue(dependencies, "redis"), "unavailable");
});

test("独立诊断缺少存储检查时不伪造依赖状态", () => {
  assert.deepEqual(diagnosticDependencyValues({ diagnostics: { results: [] } }), {});
  assert.deepEqual(diagnosticDependencyValues(null), {});
});
