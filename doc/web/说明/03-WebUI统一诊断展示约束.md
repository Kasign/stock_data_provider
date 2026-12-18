# WebUI 统一诊断展示约束

更新时间：2026-11-30

本文定义 WebUI 如何消费并展示服务端诊断，不维护模块任务排期。总体任务状态以 Web 模块当前状态文档为准。

## 1. 职责边界

- Platform 提供 Request ID、Fault、Observation 等公共诊断原语。
- 各领域模块负责本领域诊断事实、质量规则、业务状态和证据。
- Server 负责将模块诊断能力装配到 Root HTTP API。
- WebUI 负责展示请求状态、诊断证据和可诊断错误。

WebUI 不实现探测器，不复制 Provider/业务质量规则，不推算覆盖率分母，不把领域状态压成单一平台状态，也不访问模块内部存储。

## 2. 当前已接入能力

当前 WebUI 已接入 Root Server 同源入口、Owner Session、Data Provider 注册清单、只读运行诊断、用户显式触发的主动探测及探测历史。健康与就绪入口属于 Root Server，不再区分独立“行情服务/分析服务”。

其他模块的诊断只有在领域 DTO、Server 路由、认证和真实消费者均已接入后才能展示；页面占位不代表 API 已注册。

## 3. 诊断责任映射

| 诊断域 | 责任方 | 可展示内容 | Web 不得推断 |
|---|---|---|---|
| Platform/Server | Platform + Server | HTTP/依赖故障、Request ID、Fault、服务就绪 | 业务质量是否合格 |
| Data | Data | Provider 能力、请求观测、字段校验、覆盖率、Freshness | Provider 质量规则、覆盖率分母、字段对账结论 |
| News | News | 抓取/解析状态、来源、授权、采集时间和失败原因 | 新闻真实性、来源授权、事件归并 |
| Research | Research | Evidence 查询状态、来源授权、引用完整性和对象关联 | Claim/Hypothesis 正确性或证据充分性 |
| Quant | Quant | 计算状态、数据版本、PIT 时点和风险决策 | 因子质量、回测结果或风险门禁 |
| Researchflow | Researchflow | Run/Stage/Attempt、耗时、重试、取消和失败原因 | Run 终态和阶段状态机 |
| LLM | LLM | 模型调用状态、耗时、结构化输出校验和错误 | 模型结论真实性 |
| Notification | Notification | 订阅、渠道、发送尝试、重试和最终投递状态 | UI 展示成功等于消息送达 |

此表是职责边界，不表示所有模块诊断 API 已经存在或注册。

## 4. 统一展示约束

1. Platform Observation 是公共载体，不替代领域诊断字段；质量、Freshness、授权和风险门禁保留领域语义。
2. 有数据时尽可能展示模块/依赖、状态、reason_code、Request ID、发生时间、证据引用和可重试性；缺失字段显示未知。
3. `pass`、`degraded`、`fail`、`not_comparable`、`skipped`、`not_configured`、`not_supported` 按契约区分。
4. skipped/not_configured/not_supported 不得映射为 pass。
5. Quality 与 Freshness 分开展示；provider/source time、fetched/observed time、checked time 不互相替代。
6. 覆盖率只展示服务端 ratio、分子/分母和维度；缺失分母时显示不可比较/未知。
7. 诊断明细遵循服务端脱敏约束，使用安全文本节点。
8. 历史读取失败不得清空当前结果；取消、超时和旧请求响应按请求 generation/AbortController 规则处理。
9. LLM 输出不得覆盖 Researchflow 终态或 Quant 风险阻断状态。

## 5. Data 主动探测

- 主动探测必须由用户显式触发，不在普通页面加载或健康检查时隐式访问 Provider。
- 逐项计数和明细使用服务端返回值；前端列表截断必须明确提示。
- 实际值只展示服务端脱敏摘要；覆盖率不从前端记录数推导。
- 源端时间、fetched_at、checked_at 分别展示；缺失不互相替代。
- Quality 与 Freshness 不合并。
- Provider 凭据由服务端管理，Web 不读取、保存或回显。

## 6. 验收边界

Mock API 自动化只证明前端展示行为；Browser Smoke 只证明指定浏览器交互；Root Server 真实请求证明路由和认证边界；Provider 真实响应、MariaDB 持久化和生产部署需分别验收。任何一层均不得替代另一层。
