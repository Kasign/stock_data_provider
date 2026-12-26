# SRV-CTR-003：Quant 策略 Owner HTTP API

- 契约版本：2.0.0
- 状态：生效
- OpenAPI：[`../openapi/quant-strategy.openapi.yaml`](../openapi/quant-strategy.openapi.yaml)
- 实现：`internal/server/bootstrap/quant_strategy_http.go`

## 1. 职责边界

该 API 只管理策略定义和不可变版本，不执行策略、不返回策略 Run 结果。策略评估由 Researchflow 的可选 `quant.strategy.evaluate` Stage 执行；当前 Evaluator 分别输出 entry/exit 状态，不从单个 matched 状态推导买卖。结果读取遵循 SRV-CTR-001 的 Run/Stage Output 契约。

策略版本创建后不可修改或删除。修改策略必须追加新版本，并通过 `expected_version` 做并发冲突检查。Server 从固定的 `strategy_ref/strategy_version` 读取规则，不信任浏览器提交的指标集合。

## 2. 认证与响应约束

- 所有路由必须携带 Owner Session Cookie；默认名称为 `owner_session`，可由 `OWNER_SESSION_COOKIE_NAME` 覆盖。Secure 属性由 `OWNER_SESSION_COOKIE_SECURE` 控制；显式使用 `__Secure-` 前缀时必须启用 Secure。不接受 Bearer Token 代替 Owner Session。
- GET 请求要求有效 Owner Session。
- 默认 Cookie 名称为 `owner_session`，不依赖 Secure 开关；若显式使用浏览器要求 Secure 属性的 `__Secure-` 前缀，则必须启用 `OWNER_SESSION_COOKIE_SECURE`。
- POST 写请求还必须携带 CSRF Token；默认请求头为 `X-CSRF-Token`，可由 `OWNER_SESSION_CSRF_HEADER` 覆盖；仓库自带 WebUI 固定使用默认 `X-CSRF-Token`，使用默认 WebUI 时不要修改该配置。`Origin` 必须与配置的 Owner Session 公共来源一致。
- Owner 身份由 Session Principal 注入；请求体和查询参数不得指定 Owner ID、Caller Ref 或其他主体身份。
- 响应使用 `Cache-Control: no-store` 和 `X-Content-Type-Options: nosniff`。
- 策略 API 成功请求和成功响应的 JSON 契约版本固定为 `schema_version: "2.0.0"`；公共 Error Envelope 仍使用 Platform 的 1.0.0。

## 3. 路由

| 方法 | 路径 | 用途 | 成功状态 |
|---|---|---|---:|
| GET | `/api/v1/owner/quant/strategies` | 策略列表与游标分页 | 200 |
| POST | `/api/v1/owner/quant/strategies` | 创建策略及首个不可变版本 | 201 |
| GET | `/api/v1/owner/quant/strategies/{strategy_ref}` | 读取策略当前版本摘要 | 200 |
| GET | `/api/v1/owner/quant/strategies/{strategy_ref}/versions/{version}` | 读取指定不可变版本 | 200 |
| POST | `/api/v1/owner/quant/strategies/{strategy_ref}/versions` | 追加不可变版本 | 201 |

当前没有更新、覆盖或删除策略版本的 HTTP 路由。

## 4. 请求与领域结构

创建请求：

```json
{
  "schema_version": "2.0.0",
  "definition": {
    "name": "动量策略",
    "description": "",
    "rule_set_version": "rules.v2",
    "algorithm_version": "strategy-evaluator.v2",
    "rules": {
      "entry": {
        "combination": "all",
        "rules": [
          {
            "rule_id": "momentum_5d",
            "metric_code": "momentum_5d",
            "schema_version": "1.0.0",
            "algorithm_version": "1.0.0",
            "operator": "gt",
            "threshold": "0.05"
          }
        ]
      },
      "exit": {
        "combination": "any",
        "rules": [
          {
            "rule_id": "momentum_20d_exit",
            "metric_code": "momentum_20d",
            "schema_version": "1.0.0",
            "algorithm_version": "1.0.0",
            "operator": "lt",
            "threshold": "-0.02"
          }
        ]
      }
    },
    "parameter_schema": {},
    "default_parameters": {}
  }
}
```

- `definition.name` 必填，最多 120 字节；`description` 最多 2000 字节。
- `rule_set_version` 当前只支持 `rules.v2`；`algorithm_version` 当前只支持 `strategy-evaluator.v2`。未知版本在保存时拒绝，不能保存后等到运行时才失败。
- `rules` 必须是严格 RuleSet 对象，包含 `entry` 与 `exit` 两个 RuleGroup；每组独立设置 `combination`（`all` 或 `any`）和至少一条规则。每条规则包含 `rule_id`、`metric_code`、`schema_version`、`algorithm_version`、`operator`、`threshold`；两组的 `rule_id` 必须全局唯一。
- `operator` 支持 `gt/gte/lt/lte/eq/neq`；`threshold` 使用十进制字符串，禁止用 JSON 浮点数表达阈值。
- `rules` 的 JSON 内容最大 64 KiB；`parameter_schema` 必须是 JSON 对象且最大 32 KiB；`default_parameters` 必须是 JSON 对象且最大 16 KiB。未知的 RuleSet/Rule 字段拒绝接收。
- 追加版本请求还必须包含正整数 `expected_version`，表示客户端读取到的当前版本。所有写请求使用 `Content-Type: application/json`；请求体受 Root Server 全局 `HTTP_MAX_REQUEST_BYTES` 限制，默认 4 MiB，可配置范围为 1 KiB–64 MiB；超限返回 413 `server.request_too_large`。

## 5. 查询与响应

- 列表 `limit` 默认 20，范围 1–50；`cursor` 是服务端生成的不透明游标，客户端不得解析、拼接或自行构造。
- 列表响应包含 `items` 和 `next_cursor`；没有下一页时 `next_cursor` 为 null。
- 策略摘要响应包含 `current_version`；指定版本响应包含 `version`。二者均返回策略定义、规则、参数对象和创建时间。
- 时间字段使用 RFC3339 时间格式。
- 创建和追加版本返回完整版本响应；读取策略根路径返回当前版本摘要。

## 6. 错误语义

| HTTP | 典型错误码 | 含义 |
|---:|---|---|
| 400 | `quant.strategy_invalid_request`、`quant.strategy_invalid_definition`、`quant.strategy_invalid_reference`、`quant.strategy_invalid_limit`、`quant.strategy_invalid_cursor`、`quant.strategy_invalid_version`、`quant.strategy_invalid_version_request` | 请求、定义、分页参数或游标无效 |
| 401 | Owner Session 未认证 | 缺失、过期或无效的 Session |
| 403 | `server.quant_strategy_owner_session_required` 或 CSRF/Origin 校验失败 | 当前请求不满足 Owner 写入条件 |
| 404 | `quant.strategy_not_found` | 策略或指定版本不存在 |
| 409 | `quant.strategy_version_conflict` | `expected_version` 与当前版本不一致 |
| 413 | `server.request_too_large` | 请求体超过 Root Server 全局大小限制 |
| 500 | `server.quant_strategy_request_failed` | 服务端处理失败 |
| 503 | `server.overloaded` | HTTP 并发请求达到配置上限，响应带 `Retry-After: 1` |
| 504 | Platform Fault 超时错误 | 依赖调用超时 |

错误响应统一使用公共 Error Envelope；不得把内部错误堆栈或数据库细节返回给 WebUI。
