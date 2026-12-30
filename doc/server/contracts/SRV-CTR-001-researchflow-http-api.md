# SRV-CTR-001：Researchflow Owner HTTP API

## 1. 范围与原则

本契约描述 Root Server 对浏览器开放的 Researchflow 当前 HTTP 接口。服务端是 Run、Stage、Attempt、Result 和报告的唯一权威来源。

- 仅使用 Root Server 同源路径，不使用 `/api/v1` 等版本前缀。
- 所有 DTO、请求、响应、模板和 Stage Output 只维护当前结构，不携带 `schema_version`、`template_version`、`output_schema_version` 等技术版本字段。
- `Run.version` 与 `Stage.version` 是并发状态版本，用于持久化状态更新，不是 DTO Schema 版本，继续保留。
- 模板通过稳定的 `template_ref` 唯一识别；策略通过稳定的 `strategy_ref` 唯一识别。策略定义只保留当前内容。
- 不提供旧路径、旧 DTO、旧模板版本的兼容层。

## 2. 认证与安全

所有接口使用 Root Owner Session Cookie。浏览器不得使用 Owner Bearer、Service Token 或 API Key 调用这些接口。

- GET 请求要求有效 Owner Session。
- POST、PUT、DELETE 等状态变更请求要求有效 Owner Session、CSRF Token，并严格校验 Origin/Host。
- Run 资源读取必须按当前 Owner 做资源级授权；不得仅凭 RunRef 暴露其他主体的数据。
- Stage Output 读取只允许明确登记的 Stage，不提供任意 Output 查询。
- 响应不得暴露数据库错误、内部凭据或未授权的原始结果载荷。

## 3. 路由

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/api/researchflow/runs` | 创建 Run，支持幂等重放 |
| GET | `/api/researchflow/runs` | 分页读取当前 Owner 的 Run 历史 |
| GET | `/api/researchflow/runs/{run_ref}` | 读取 Run 与 Stage 聚合状态 |
| GET | `/api/researchflow/runs/{run_ref}/attempts` | 分页读取 Attempt 历史 |
| GET | `/api/researchflow/runs/{run_ref}/results` | 读取已授权领域结果投影 |
| GET | `/api/researchflow/runs/{run_ref}/result` | 读取完整持久化报告 |
| GET | `/api/researchflow/runs/{run_ref}/stages/{stage_code}/output` | 读取允许展示的 Stage Output |
| POST | `/api/researchflow/runs/{run_ref}/cancel` | 提交取消意图 |
| GET | `/api/owner/researchflow/templates` | 读取当前已注册模板清单 |

## 4. 创建 Run

请求体只接受当前命令结构：

```json
{
  "idempotency_key": "client-generated-key",
  "template_ref": "quant.research",
  "input_snapshot_refs": [],
  "parameters": {
    "stages": {}
  }
}
```

规则：

- `idempotency_key` 必须是非空、长度不超过 128 的字符串，只放在请求体，不使用 Idempotency-Key Header。
- `template_ref` 必须指向当前已注册模板；不提交模板版本。
- `input_snapshot_refs` 是明确引用的输入快照集合；没有额外输入时使用空数组。
- `parameters` 必须是 JSON 对象，具体结构由当前模板绑定的参数结构校验。
- Run 的 SystemAsOf 由服务端冻结，浏览器不得自行指定或覆盖。
- 同一 Owner、同一幂等键重复提交时返回既有 Run，不重复创建。

## 5. Run 与 Stage 聚合

聚合响应包含当前 Run、Stage 列表和可用的 ResultSummary。Run 与 Stage 的 `version` 字段仅用于并发状态控制。

- Stage 状态、原因码、诊断引用和时间字段来自持久化记录。
- 不从浏览器推导执行事件，不伪造 Attempt 或 Stage 状态。
- 历史列表只返回摘要和不透明分页游标；详情通过 RunRef 单独读取。
- 取消请求只提交取消意图，最终状态以服务端持久化聚合结果为准。

## 6. 结果读取

### 6.1 已授权领域结果

`/results` 返回 `authorized_domain_results` 受限投影。每项包含结果身份、类型、范围、系统时点、质量状态、结果状态和授权引用。

- 只有通过资源级授权的结果才能返回。
- Risk 结果不返回原始 RiskDecision Payload。
- 缺失或被拒绝的结果应保留明确状态，不得伪造成功结果。
- 该接口不是完整研究报告。

### 6.2 完整报告

`/result` 返回 Run 持久化的完整报告。报告读取必须先完成 Run 资源级授权，再读取对应持久化载荷。报告不存在时返回 404；浏览器可将其解释为当前没有完整报告，但不能把其他读取错误当成无报告。

报告载荷由服务端按当前报告结构写入和读取，不通过旧版 Schema 转换或兼容分支处理。

### 6.3 Stage Output

Stage Output 读取只允许当前明确登记的类型，例如策略评估和日线回测。输出由对应领域模块校验，Root Server 只做资源授权和受限投影，不复制领域计算逻辑。

## 7. 模板清单

模板清单只返回当前已注册模板：

- `template_ref`：稳定模板引用。
- `output_kind`：当前输出类型。
- `complete_report_available`：完整报告能力是否可用。
- `blocker`：不可用时的稳定原因。

模板是否可用按各自的 `template_ref` 独立判断。单个模板缺失不得阻断其他已注册模板。

## 8. 错误处理

- 400：请求结构或业务输入无效。
- 401：Owner Session 缺失或无效。
- 403：CSRF、Origin/Host 或资源授权失败。
- 404：Run、Stage Output 或完整报告不存在。
- 409：幂等冲突、状态冲突或当前状态不允许该操作。
- 5xx：服务端或依赖不可用。浏览器应保留已验证结果，不得将失败读取伪装为空结果。

## 9. 当前结构维护

本契约与服务端 DTO、WebUI 调用和 OpenAPI 文档同步维护。字段发生变化时直接更新唯一当前结构及对应测试；不增加带版本号的平行 Schema，不保留旧请求/响应兼容代码。
