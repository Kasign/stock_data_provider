# Notification 配置管理 HTTP 接口

状态：已实现；需要 Root Server 启用 Owner Session。

## 认证与通用约束

- 所有接口都要求 Owner Session Cookie；沿用 Server 的 Host/Origin 与 CSRF 校验。
- 不接受 Bearer Authorization 与 Owner Session Cookie 混用。
- 写请求使用 Server 配置的 CSRF Header。
- 请求体使用 `schema_version: "1.0.0"`。
- 所有配置均为追加版本，不覆盖历史版本。
- `expected_current_version` 必须显式传入：首次创建为 0，后续为当前最新版本号。
- 版本冲突返回 HTTP 409；领域字段无效返回 HTTP 400。

## 渠道配置

### 查询当前版本

`GET /api/v1/owner/notification/channels/{channel_ref}`

返回当前最高版本的配置快照及 Digest。

### 发布新版本

`POST /api/v1/owner/notification/channels/{channel_ref}/versions`

示例（首次创建企业微信群机器人配置）：

```json
{
  "schema_version": "1.0.0",
  "expected_current_version": 0,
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

- `channel_ref` 来自 URL 路径；`config_version` 由服务端根据 expected version 分配。
- `SecretRef` 只保存引用，不保存 Webhook 明文。Worker 运行环境必须注入对应环境变量。
- 企业微信群机器人不具备可靠送达查询或幂等能力；不要把这些能力声明为 supported。
- 需要停用渠道时发布新版本并设置 `enabled: false`，不要删除历史版本。
- 新版本会被 Worker 按精确版本惰性加载，不需要重启 Worker。

## Subscription 配置

当前内置事件类型与模板：

| Event Type | Template ID | Version |
|---|---|---:|
| `researchflow.run.terminal` | `researchflow-run-terminal` | 1 |
| `research.event.lifecycle_changed` | `research-event-lifecycle` | 1 |
| `quant.risk_decision.changed` | `quant-risk-decision-changed` | 1 |

### 创建

`POST /api/v1/owner/notification/subscriptions`

示例：

```json
{
  "schema_version": "1.0.0",
  "expected_current_version": 0,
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

### 查询最新版本

`GET /api/v1/owner/notification/subscriptions/{subscription_id}`

### 追加版本

`PUT /api/v1/owner/notification/subscriptions/{subscription_id}/versions`

请求体需要包含：

- `schema_version`
- `expected_current_version`：必须等于当前最新版本
- 新版本的 `status`、`event_type`、`channel_ref`、`template_id`
- 如无过滤器，省略 `filters` 和 `filter_schema_version`

服务端保留原始 `owner_ref` 与 `created_at`，递增版本号并写入新的不可变版本。陈旧 expected version 返回 409。

## 当前限制

- 暂无 Subscription 列表查询接口；目前按创建响应中的 ID 或已知 ID 查询单条记录。
- 暂无通用模板管理 HTTP 接口；当前由 Bootstrap 幂等发布三个内置 version-1 模板。
- 当前只有 WeCom Group Bot Adapter；启用其他渠道类型会在 Worker 解析时 fail closed。
- 这些管理接口的自动化 CI 通过不等于生产 WeCom Delivery 全链路已验收。生产验收仍需使用实际 Owner Session、MariaDB、Worker 环境和受控企业微信群完成。
