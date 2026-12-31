# Notification 配置管理 HTTP 接口

状态：已实现；需要 Root Server 启用 Owner Session。

## 认证与通用约束

- 所有接口都要求 Owner Session Cookie；沿用 Server 的 Host/Origin 与 CSRF 校验。
- 不接受 Bearer Authorization 与 Owner Session Cookie 混用。
- 写请求使用 Server 配置的 CSRF Header。
- 请求体只包含当前配置字段，不携带内部 `schema_version`。
- 模板、订阅和渠道配置都只保存一份当前定义；再次保存直接覆盖。
- 领域字段无效返回 HTTP 400；资源不存在返回 HTTP 404。

## 渠道配置

### 查询当前配置

`GET /api/owner/notification/channels/{channel_ref}`

返回当前配置快照及 Digest。

### 保存当前配置

`PUT /api/owner/notification/channels/{channel_ref}`

示例（保存企业微信群机器人配置）：

```json
{
  "configuration": {
    "channel_kind": "wecom_group_bot",
    "enabled": true,
    "secret_ref": "env://NOTIFICATION_WECOM_PRIMARY",
    "capabilities": {
      "supports_idempotency": "unsupported",
      "supports_delivery_lookup": "unsupported",
      "supports_retry_after": "unsupported",
      "max_payload_bytes": 4096
    },
    "retryable_error_codes": []
  }
}
```

- `channel_ref` 来自 URL 路径。
- `SecretRef` 只保存引用，不保存 Webhook 明文。Worker 运行环境必须注入对应环境变量。
- 企业微信群机器人不具备可靠送达查询或幂等能力；不要把这些能力声明为 supported。
- 需要停用渠道时直接覆盖当前配置并设置 `enabled: false`。
- 保存后 Worker 按当前 `channel_ref` 读取配置，不需要重启 Worker。

## Subscription 配置

当前内置事件类型与模板：

| Event Type | Template ID |
|---|---|
| `researchflow.run.terminal` | `researchflow-run-terminal` |
| `research.event.lifecycle_changed` | `research-event-lifecycle` |
| `quant.risk_decision.changed` | `quant-risk-decision-changed` |

### 创建

`POST /api/owner/notification/subscriptions`

示例：

```json
{
  "status": "active",
  "event_type": "researchflow.run.terminal",
  "channel_ref": "wecom-primary",
  "template_id": "researchflow-run-terminal"
}
```

- `subscription_id` 可省略；省略时由 Notification 生成不透明 ID。
- `owner_ref` 由 Server 固定为当前 Owner，不接受客户端指定。
- `created_at`、`updated_at`、`effective_at` 由服务端生成；可选传入的 `effective_at` 必须为 UTC。
- 当前没有正式的事件过滤匹配器。非空 `filters` 会被拒绝，不会默认放行。

### 查询当前订阅

`GET /api/owner/notification/subscriptions/{subscription_id}`

### 覆盖当前订阅

`PUT /api/owner/notification/subscriptions/{subscription_id}`

请求体需要包含：

- 当前定义的 `status`、`event_type`、`channel_ref`、`template_id`
- 如无过滤器，省略 `filters`

服务端保留原始 `owner_ref` 与 `created_at`，直接覆盖当前行。

## 当前限制

- 暂无 Subscription 列表查询接口；目前按创建响应中的 ID 或已知 ID 查询单条记录。
- 暂无通用模板管理 HTTP 接口；当前由 Bootstrap 用代码中的定义覆盖三个内置模板。
- 当前只有 WeCom Group Bot Adapter；启用其他渠道类型会在 Worker 解析时 fail closed。
- 这些管理接口的自动化测试通过不等于生产 WeCom Delivery 全链路已验收。生产验收仍需使用实际 Owner Session、MariaDB、Worker 环境和受控企业微信群完成。
