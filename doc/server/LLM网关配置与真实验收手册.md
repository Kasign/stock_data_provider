# LLM 网关配置与真实验收手册

## 1. 目的与边界

本手册说明如何为本服务配置生产 LLM 网关，并由项目负责人执行一次**真实验收**。它覆盖：

- `SERVER_LLM_PROVIDER_JSON` / `SERVER_LLM_CAPABILITY_JSON` / 凭据环境变量的正确填写方式；
- 独立验收命令 `cmd/llm-gateway-check` 的使用方法与通过标准；
- 网关必须满足的协议、TLS、出口策略要求。

它不覆盖、也不得被误读为：

- **完整报告与 LLM 的验收边界**。Researchflow ReportProjector 已由 Server 组合根生产装配，并在 Run Finalizer 汇总终态后执行；它读取 Run 绑定的 Quant 结果和已授权、通过 PIT 复核的 News Evidence，生成 Research Context、Claim、确定性 Report Conclusion 和可持久化 RunResult。LLM 只负责非权威文字解释，不是 Stage，也不决定 Risk/PIT。当前代码已有 `Generate` 调用点，但目标环境的真实 Gateway 请求和部署后完整 Run 尚未验收。
- 任何凭据明文、网关内网地址或原始响应体的记录。本手册所有示例地址与 ID 均为占位示例，严禁提交真实值。

## 2. 架构约束（不可协商）

1. **协议**：仅 `openai_responses`，对应 `POST {base_url}/responses`。`base_url` 必须是 HTTPS、以 `/v1` 结尾、无 query/fragment、无 userinfo。
2. **TLS**：生产由 OpenResty 终止证书。本服务使用系统根证书校验 HTTPS，**禁止 HTTP、禁止自签证书、禁止重定向**。若 OpenResty 使用私有 CA，须将 CA 装入运行环境信任库，不得关闭校验。
3. **出口绑定**：Server 从 `base_url` 派生固定 DestinationPolicy（单一 host、非 443 端口须显式允许、禁 HTTP、禁重定向、禁 transport 重试）。请求只能发往该绑定目标，运行期不可替换。
4. **能力证据**：Provider 与 Capability 必须成对配置。`responses_json` 必须为 `supported`；只有开启 `stream_enabled` 才要求 `responses_stream` 为 `supported`。证据不做时间有效期判定，`verified_at`/`valid_until` 仅作审计元数据。
5. **凭据**：Provider 只保存 `api_key_secret_ref`（环境变量名），明文由独立环境变量提供；Secret 在所有日志、错误、JSON 输出中被强制脱敏。

## 3. 配置步骤

在 `.env`（或部署环境变量）中填写，模板见仓库根 `.env.example` 的 “LLM Gateway 配置” 段：

1. `SERVER_LLM_PROVIDER_JSON`：单行严格 JSON，字段含义见模板注释。`base_url`、`default_model`、`allowed_models`、`api_key_secret_ref` 必须按真实网关填写。
2. `SERVER_LLM_CAPABILITY_JSON`：单行严格 JSON。`provider_id`/`model_id`/`protocol` 必须与 Provider 一致；`verified_at`/`valid_until` 仅作审计元数据（RFC3339，Z 结尾，不参与可用性判定）；`evidence_ref` 填可审计证据引用。
3. `<api_key_secret_ref>` 指向的环境变量（示例为 `SERVER_LLM_API_KEY`）：填真实网关调用凭据，不提交。

配置校验发生在 Server 启动阶段（`config.LoadLLM`）：只配一个 JSON、JSON 非法、字段越界、能力与 Provider 不匹配、凭据缺失，均导致启动失败，不会静默降级。能力证据不做时间有效期校验。

## 4. 真实验收

验收命令**不连接 MariaDB / Redis，也不启动 Root Server/Researchflow Runtime**；它加载 `.env` 与上述配置，复用 `llmtransport.NewResponsesAdapter` 和受控 DestinationPolicy 构造逻辑，直接调用一次 `adapter.Generate` 发送最小合规探测请求。它只证明 Provider/Gateway 的独立 Generate 探测可调用，不证明目标 Server 部署中的 report.research Finalizer 已成功调用 Gateway 并把解释写入持久化 RunResult。LLM 调用发生在 Run 终态报告投影阶段，不属于普通 Quant/News Stage Executor。

```bash
# 在仓库根目录执行
make llm-gateway-check
# 或
go run ./cmd/llm-gateway-check
```

### 4.1 通过标准

命令输出一行脱敏报告，字段含义：

| 字段 | 含义 |
|---|---|
| `pass` | 是否通过；只有 `true` 才算验收通过 |
| `status` | 响应状态，须为 `completed` |
| `model_requested` | 请求模型 |
| `model_actual` | 网关实际返回模型，**不得为空** |
| `model_version` | 实际模型版本，**不得为空** |
| `response_id` | 网关响应 ID，**不得为空** |
| `gateway_request_id` | 网关请求 ID（可能与上游 ID 分开） |
| `output_chars` | 输出文本字符数 |
| `reason` | 未通过原因（已脱敏） |

通过条件：`pass=true`，等价于 `status=completed` 且 `model_actual`/`model_version`/`response_id` 三项齐全且输出非空。**任一身份字段缺失即 fail-closed**——这与完整报告投影 `ComposeResult` 对 LLM 解释的校验完全一致，因此若网关无法返回这些字段，即使放行也无法进入完整报告。

### 4.2 未通过时

- `llm_gateway_not_configured`：未配置两个 JSON，按第 3 节补齐。
- `gateway_call_failed` 或网关安全消息：检查 TLS 信任、OpenResty 路由、`api_key_secret_ref` 指向的凭据、出口 host/端口白名单。
- `response_status_not_completed` / `llm_identity_incomplete` / `empty_output`：网关返回不符合 `openai_responses` 约定，需在网关侧修正以回传 `model`、`model_version`、响应 `id` 与输出文本。

命令退出码：通过为 0，未通过或配置错误为 1，可用于 CI/脚本门禁。

## 5. 与完整报告成功路径的关系

当前代码已经具备完整报告的生产接线，不再把 Projector 或 LLM Generate 消费者列为待实现项：

1. Server 组合根在 Quant 结果读取能力装配完成后创建唯一 ReportProjector，并将其注入 Researchflow Runtime。凡是发布了 `output_kind=complete_report` 的模板，Runtime 启动校验都要求 Projector 非空。
2. `report.research` Finalizer 在 Run 的 Stage/Attempt 全部进入终态后调用 Projector。Projector 只读取当前 Run 关联的 Quant 结果和 News Evidence；News 摘录在读取时重新校验精确 VersionID、来源、内容指纹、授权和 PIT。
3. Projector 使用 Research Application 创建 Context、Claim 和确定性 Report Conclusion。Research 不复制新闻正文；通过授权复核的摘录只在报告投影内存中作为输入。
4. LLM Provider 是可选依赖。未配置时，确定性报告仍可生成，解释状态为 `unconfigured`；已配置时，Projector 在报告投影阶段调用 `Generate`。模型失败只影响解释状态和诊断，不得改变确定性结论或 Quant Risk Decision。
5. 自动化 Integration CI 已通过无新闻报告和正向历史 Feed News Evidence 报告 L3；正向子用例验证 Evidence/Claim/News Conclusion 引用进入持久化报告并经授权接口读回。测试使用合成来源与显式版本绑定假设，不证明真实 CNINFO 的版本绑定资格。

**仍待真实验收：**

- 在目标部署环境执行 `make llm-gateway-check`，确认真实网关返回 completed、model、model_version、response_id 和非空输出。
- 配置目标 Server 后执行一笔真实 `report.research` Run，确认 Finalizer 的真实 `Generate` 请求成功，并从持久化 RunResult 检查 explanation status、模型身份、响应身份和 Markdown 内容。
- 通过 Server 授权报告接口和 WebUI 重新读取同一 Run，确认刷新或更换浏览器后报告仍来自数据库。
- 即使真实 LLM 失败或未配置，也必须保留确定性报告和 Risk/PIT 结论；不得用 LLM 文本覆盖它们。

独立 Gateway Probe 成功、自动化 L3 成功和目标环境真实报告验收是三种不同证据，不能相互替代。

## 6. 变更记录

- 2026-11-27：新增本手册与 `cmd/llm-gateway-check`、`.env.example` LLM 配置模板；对应 R4-R5-T1 配置装载与独立 Gateway Probe。
- 2026-11-30：明确 Server Provider Adapter 已完成组合构造；本命令只验证独立 Gateway Generate，不代表目标环境完整报告已验收。
- 2026-12-19：更新完整报告生产链状态。ReportProjector 和 Finalizer 的 Generate 调用已接入；剩余项是目标环境真实 Gateway 与 report.research Run 验收，不再是 Projector/Generate 代码接线。
