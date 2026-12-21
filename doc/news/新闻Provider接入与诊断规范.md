# News Provider 接入与诊断规范

更新时间：2026-12-15
适用分支：`repair_all`

## 1. Provider 边界

当前 Search Provider Adapter：

- Bocha
- Tavily
- Brave
- SearXNG（显式配置时启用）

Provider 负责按查询返回搜索候选、Provider 摘要和发现来源元数据。Provider 不是文章 Publisher，也不直接创建 News 主体。

Feed Source（RSS/Atom、Licensed Feed、Official API）是另一类来源配置，由 Feed Worker 独立刷新。

## 2. 当前 Search 调用链

1. 用户创建 `report.research` Run。
2. CreateRun 输入准备器从 Quant 参数读取唯一目标证券和用户选择的 `TradeDate`。
3. Data Quote 提供证券名称；查询词包含证券代码、名称和动态日期窗口。
4. 所有已配置 Search Provider 并发执行，保留各自独立 Outcome；单个 Provider 有独立 20 秒超时，不因前一个 Provider 慢而挤占后续 Provider 的执行机会。
5. 本地按 `TradeDate` 窗口过滤候选；发布时间缺失或非法的候选排除并记录数据质量诊断，不以采集时间补齐。
6. 允许持久化的候选进入 Search 专用入库适配器，使用现有 News 全局 URL 身份和来源原生身份。
7. Feed 与 Search 结果合并为 NewsID 列表，冻结进 Run 参数。候选入库幂等键复用 CreateRun 请求幂等键，同一请求重试不会因准备时间变化而重复创建 Observation。
8. `news.prepare_evidence` 只输出准备结果；不在 Run 内重复调用 Search Provider。

## 3. 搜索 Provider 与文章 Publisher 必须区分

- `ProviderCode`：Brave/Tavily/Bocha/SearXNG，表示谁发现候选。
- `SourceID`：内部发现渠道身份，例如 `search-brave`，不代表文章发布者。
- `PublisherName` / `PublisherDomain`：候选实际文章发布者；未知时保持空，不根据 Provider 名称伪造。
- `ProviderSummary`：Provider 返回的搜索摘要，只保留在 Observation Candidate 元数据。
- `SourceSummary` / 正文：只能来自可信 Publisher/Feed 内容，不得把 ProviderSummary 提升为发布者内容。

Provider 候选命中已有 Feed News 时，必须保留原有发布者正文、摘要和元数据；搜索结果不能用空内容覆盖已有内容。

## 4. 策略与 URL

- Provider Output Policy 控制是否允许请求处理、允许用途、内容类型、持久化方式和最大保留期限。
- Provider Output Policy 由 News 代码按实际启用的 Provider 自动生成并发布；部署者不再配置 `NEWS_PROVIDER_OUTPUT_POLICIES_JSON`。
- Bocha、Tavily、Brave、SearXNG 使用相同的个人研究输出边界：允许必要摘要和元数据处理，不允许跨请求缓存，持久化摘录保留期限为 24 小时。
- CNINFO 的公告披露时间元数据保留单独字段授权；它不继承搜索 Provider 的摘要规则。
- 搜索发现渠道的内部 Source Policy 由 Provider Output Policy 派生；不要求每个 Publisher Host 单独登记 Source/Endpoint。
- Feed Source 仍按 Feed 配置和对应授权策略执行。
- Search 候选 URL 只允许 HTTP(S)，进行基础校验和规范化。
- Search 入库不会主动请求候选 URL，也不会为了读取文章内容而访问任意发布者网站。
- 搜索 URL 的宽 Host 接受仅用于保存用户可追溯的文章地址，不是任意外部请求许可。
- 不允许把 Provider 的搜索摘要伪装成授权全文，也不扩大 Provider Policy 允许的内容范围。

## 5. 统一结果与错误语义

每个 Provider Outcome 至少区分：

- `success`：成功返回候选。
- `empty`：请求成功但没有候选。
- `partial`：有可用候选，同时存在部分失败。
- `skipped`：未配置、未启用或缺少凭证。
- `failed`：请求或响应处理失败。

入库 Outcome 另行记录 `not_run`、`success`、`partial`、`failed`，不能把搜索成功等同于入库成功。

稳定错误分类应能区分认证失败、限流、超时、上游不可用、响应结构无效、策略不允许持久化和候选身份冲突。错误不得包含 API Key、Authorization Header、Cookie、DSN、原始响应正文或带凭证 URL。

## 6. 诊断要求

- 每个 Provider 保留 ProviderCode、搜索状态、候选数、耗时、观察时间和错误码。
- 每个 Provider 保留入库状态、成功/失败数量、首个失败原因，以及所有失败原因的分类计数；整体也保留失败原因计数。
- 未知发布时间、窗口外候选、无结果、策略不允许持久化和主体关联不足均需显式诊断。
- 搜索失败不能导致 Feed 结果丢弃；没有新闻不能伪装成成功证据。
- 诊断只记录定位所需信息，不记录 Secret、完整请求头、原始响应正文或模型上下文。

## 7. Provider 启用配置

每个 Provider 使用独立的 `NEWS_PROVIDER_<NAME>_ENABLED` 开关。开关默认关闭；关闭时即使配置了凭证也不会装配或调用。启用后缺少必需凭证/Endpoint 时，News 配置加载失败。Brave 与其他 Provider 采用完全相同的规则，不因当前是否配置 Key 而在代码中写死启用状态。

## 7. 部署配置

| Provider | 启用开关 | 凭证/地址 |
|---|---|---|
| Bocha | `NEWS_PROVIDER_BOCHA_ENABLED` | `NEWS_PROVIDER_BOCHA_API_KEY`；Endpoint 可覆盖 |
| Tavily | `NEWS_PROVIDER_TAVILY_ENABLED` | `NEWS_PROVIDER_TAVILY_API_KEY`；Endpoint 可覆盖 |
| SearXNG | `NEWS_PROVIDER_SEARXNG_ENABLED` | 必须配置 `NEWS_PROVIDER_SEARXNG_ENDPOINT` |
| Brave | `NEWS_PROVIDER_BRAVE_ENABLED` | `NEWS_PROVIDER_BRAVE_API_KEY`；Endpoint 可覆盖 |

所有开关默认关闭。开关为 false 时不装配、不调用；开关为 true 但缺少必需凭证/地址时，配置加载失败。Bocha/Tavily/Brave 有代码默认 Endpoint。Brave 与其他 Provider 完全相同，未来配置 Key 并启用开关即可使用。

Provider Output Policy 由代码按启用的 Provider 自动生成，不再配置 JSON。策略允许个人研究所需的摘要摘录，禁止跨请求缓存，持久化期限最长 24 小时。新增 Provider 时必须明确其 ProviderCode 和默认 Endpoint/凭证要求，并复用同一策略生成逻辑。

## 8. Platform 复用与测试

- Provider Adapter 只依赖注入的 Platform HTTPDoer，不创建裸 HTTP Client、连接池或通用重试器。
- TLS、DNS/IP 校验、拨号、总 Deadline、响应体大小和通用传输 Fault 由 Platform 提供。
- Provider 自身的 API Key、请求参数、响应解析、分页和业务错误映射由 Provider Adapter 负责。
- 单测使用 Fake HTTPDoer，覆盖请求构造、响应解析、错误映射、分页和部分失败。
- 真实在线探测必须显式启用并使用真实凭证；默认 CI 不依赖外部 Provider 在线可用性。
- Live Probe 与离线测试分开报告；skipped 不等于通过。
