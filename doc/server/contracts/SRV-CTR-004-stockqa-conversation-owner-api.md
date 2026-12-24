# SRV-CTR-004：StockQA 会话与问股 Owner HTTP API

- 契约版本：1.0.0
- 状态：生效
- OpenAPI：[`../openapi/stockqa.openapi.yaml`](../openapi/stockqa.openapi.yaml)
- 实现：`internal/server/bootstrap/stockqa_conversation_http.go`

## 1. 职责边界

该 API 提供 Owner 的问股会话、消息历史和提问入口。会话与消息由 StockQA Repository 持久化；浏览器切换或刷新后，必须从服务端恢复历史，不以浏览器本地存储作为权威。

会话数据按当前 Owner Session 主体隔离。客户端不得提交 Owner ID、Caller Ref 或其他主体标识。该 API 不负责策略定义、Researchflow Run 编排或 Quant 结果写入。

## 2. 认证与响应约束

- 所有路由必须携带 Owner Session Cookie；默认名称为 `owner_session`，可由 `OWNER_SESSION_COOKIE_NAME` 覆盖。Secure 属性由 `OWNER_SESSION_COOKIE_SECURE` 控制；显式使用 `__Secure-` 前缀时必须启用 Secure。不接受 Bearer Token 代替 Owner Session。
- GET 请求要求有效 Owner Session。
- 默认 Cookie 名称为 `owner_session`，不依赖 Secure 开关；若显式使用浏览器要求 Secure 属性的 `__Secure-` 前缀，则必须启用 `OWNER_SESSION_COOKIE_SECURE`。
- POST 和 DELETE 请求还必须携带 CSRF Token；默认请求头为 `X-CSRF-Token`，可由 `OWNER_SESSION_CSRF_HEADER` 覆盖；仓库自带 WebUI 固定使用默认 `X-CSRF-Token`，使用默认 WebUI 时不要修改该配置。`Origin` 必须与配置的 Owner Session 公共来源一致。
- Owner 身份从 Session Principal 注入；Repository 按该主体查询、创建和删除会话。
- 响应使用 `Cache-Control: no-store` 和 `X-Content-Type-Options: nosniff`。
- JSON 契约版本固定为 `schema_version: "1.0.0"`。

## 3. 路由

| 方法 | 路径 | 用途 | 成功状态 |
|---|---|---|---:|
| GET | `/api/v1/stockqa/conversations` | 会话列表 | 200 |
| POST | `/api/v1/stockqa/conversations` | 创建会话 | 201 |
| GET | `/api/v1/stockqa/conversations/{conversation_id}` | 读取会话 | 200 |
| DELETE | `/api/v1/stockqa/conversations/{conversation_id}` | 删除会话及其消息 | 204 |
| GET | `/api/v1/stockqa/conversations/{conversation_id}/messages` | 按消息序号读取历史 | 200 |
| POST | `/api/v1/stockqa/conversations/{conversation_id}/messages` | 在会话中提问 | 200 |

当前没有单独的会话重命名接口；创建请求未提供标题或标题为空时，服务端使用默认标题“新建问股”。

## 4. 请求与响应语义

创建会话请求：

```json
{ "schema_version": "1.0.0", "title": "贵州茅台走势分析" }
```

提问请求：

```json
{ "schema_version": "1.0.0", "question": "分析这只股票近期走势和主要风险" }
```

- `title` 最多 255 个字符；空标题使用默认值。创建会话请求体另有 8 KiB 上限。
- `question` 必填，最多 4000 个字符；请求必须使用 `Content-Type: application/json`。问股提交请求体另有 16 KiB 上限；所有请求同时受 Root Server 全局 `HTTP_MAX_REQUEST_BYTES` 限制（默认 4 MiB，可配置范围为 1 KiB–64 MiB），实际生效上限取两者较小值。超限返回 413 `server.request_too_large`。
- 会话列表 `limit` 默认 50，范围 1–100；可选 `cursor` 接收上一页的 `next_cursor`。响应存在 `next_cursor` 时继续请求，缺失时表示列表结束。游标按不可变创建时间和会话 ID 排序，不受后续消息更新影响。
- 消息列表 `after_sequence` 默认 0，读取序号大于该值的消息；`limit` 默认 100，范围 1–500。
- 消息按 `sequence` 递增；返回 `next_after_sequence` 时，客户端用该值作为下一页的 `after_sequence`。
- 消息 `role` 为 `user` 或 `assistant`；已持久化消息的 `status` 为 `complete` 或 `failed`。Assistant 失败消息也作为历史记录保留。空状态只在 Repository 写入前被归一化为 `complete`，不会作为 API 响应返回。
- `metadata` 是 JSON 元数据，不应由 WebUI 当作可执行指令或权威身份信息。

## 5. 错误语义

| HTTP | 典型错误码 | 含义 |
|---:|---|---|
| 400 | `stockqa.invalid_conversation_request`、`stockqa.invalid_conversation_limit`、`stockqa.invalid_conversation_title`、`stockqa.invalid_conversation_id`、`stockqa.invalid_question_request`、`stockqa.invalid_question`、`stockqa.invalid_message_cursor`、`stockqa.invalid_message_limit`、`stockqa.invalid_conversation` | 请求、会话标识、问题或分页参数无效 |
| 413 | `server.request_too_large` | 请求体超过 Root Server 全局大小限制 |
| 503 | `server.overloaded` | HTTP 并发请求达到配置上限，响应带 `Retry-After: 1` |
| 401 | Owner Session 未认证 | 缺失、过期或无效的 Session |
| 403 | `server.stockqa_owner_session_required` 或 CSRF/Origin 校验失败 | 当前请求不满足 Owner 写入条件 |
| 404 | `stockqa.conversation_not_found` | 当前 Owner 下不存在该会话 |
| 500 | `server.stockqa_conversation_request_failed` | 服务端处理失败 |

错误响应统一使用公共 Error Envelope。删除会话只删除当前 Owner 有权访问的会话及其消息；不得通过路径参数读取或删除其他主体的数据。
