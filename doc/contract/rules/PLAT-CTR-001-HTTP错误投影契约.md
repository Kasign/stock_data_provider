# PLAT-CTR-001：HTTP 错误投影契约

## 1. 目的

将内部 `platform.Fault` 安全、稳定地投影为 Root Server 的公共 HTTP 错误响应。内部 Fault 不得直接 JSON 序列化。

本契约只维护当前结构，不包含 `schema_version`，不提供旧结构兼容层。

## 2. 当前响应结构

```json
{
  "error": {
    "class": "validation",
    "code": "request.invalid",
    "message": "request is invalid",
    "retryable": false,
    "request_id": "req-example"
  }
}
```

字段规则：

- `error`：必需对象。
- `class`：必需的稳定错误分类。
- `code`：必需的机器可读错误码。
- `message`：必需的安全提示，不得泄露 SQL、堆栈、凭据或内部实现细节。
- `retryable`：必需布尔值。
- `request_id`：可选；存在时必须是服务端生成的 Request ID。

不得在响应中增加内部 Schema 版本字段。字段变更直接更新当前 DTO、WebUI 投影、Schema/Golden 和测试。

## 3. 错误分类与 HTTP 状态

| Fault Class | HTTP 状态 |
|---|---:|
| validation | 400 |
| unauthenticated | 401 |
| forbidden | 403 |
| not_found | 404 |
| conflict | 409 |
| unavailable | 503 |
| timeout | 504 |
| internal / 未识别分类 | 500 |

请求体超限使用 413。服务过载使用 503，并返回 `Retry-After: 1`。

## 4. 安全响应头

所有错误响应必须包含：

- `Content-Type: application/json; charset=utf-8`
- `Cache-Control: no-store`
- `X-Content-Type-Options: nosniff`

只有明确可重试的过载错误设置 `Retry-After`。Request ID 从服务端请求上下文读取，不信任客户端自行提交的 ID。

## 5. 消费者规则

WebUI 只依赖 `error.class`、`error.code`、`error.message`、`error.retryable` 和可选的 `error.request_id`。不得按 Schema 版本选择解析器，也不得因未知技术版本回退到旧结构。

所有生产者和消费者在同一仓库同步更新；不维护平行版本、旧字段转换或兼容路径。
