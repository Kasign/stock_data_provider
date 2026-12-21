# Context 与 Evidence 字段语义及当前授权

## 1. 职责

- Research 保存跨模块可复用的事实、来源身份、版本和 PIT 时间，不保存来源模块签发的授权快照。
- News 负责 News 内容读取授权。Research 每次读取 News Evidence 时，重新调用 News 查询入口；Research 不自行解读 News 策略。
- News 的授权事实来自 Observation 记录的策略版本。当前策略发生变化、撤销、过期或不允许本次用途/内容级别时，News 拒绝读取。
- 授权检查与正文读取在同一 MariaDB 事务中完成：锁定当前策略指针、重读 Observation 和版本、确认策略版本一致、检查当前策略，最后读取正文并提交事务。
- News 不再维护 `news_authorization_snapshots`；Research Evidence 不再保存 `authorization_ref` 或 `authorization_status`。

## 2. Evidence 核心字段

| 字段 | 含义 |
|---|---|
| `evidence_id` | Research 内部不可变身份 |
| `evidence_type` | fact、reported_fact、inference、hypothesis 或 unknown |
| `source_owner` | 来源模块：data、news、quant 或 research |
| `source_ref` | News Observation 来源身份；搜索记录中表示发现渠道，不代表文章发布者 |
| `discovery_provider` | News ProviderCode | 可选，表示由哪个搜索 Provider 发现新闻 |
| `publisher_name` / `publisher_domain` | News Item Version | 可选，表示实际文章发布者名称和域名；不能用搜索 Provider 替代 |
| `source_version` | 上游资源版本；来源可版本化时必须提供 |
| `source_locator` | 来源内定位信息 |
| `derived_from_refs` | 直接上游 Evidence 引用 |
| `published_at` | 来源声明的发布时间 |
| `available_at` | 有来源证据支持的可用时间；未知时保持 null |
| `system_observed_at` | 来源模块实际观察到该事实的时间 |
| `system_as_of` | 本条 Evidence 使用的系统知识截止点 |
| `quality_status` | valid、degraded、invalid 或 unknown |
| `content_level` | metadata、summary、snippet 或 full |
| `content_fingerprint` | Evidence 语义内容的规范化 SHA-256 |

`available_at` 不得用 `published_at`、抓取时间或首次观察时间推导。严格 PIT 要求可用时间已知且不晚于 Evidence 的系统截止点；显式 degraded 模式可以保留未知值，但必须通过 limitation 标记。

## 3. 内容指纹与幂等

`content_fingerprint` 对 Evidence 的语义字段执行 RFC 8785 JCS + SHA-256，排除 `evidence_id` 和 `content_fingerprint` 本身。

Research 存储层另对完整序列化 payload 计算 `payload_sha256`，用于检测持久化内容损坏。相同 `evidence_id` 只有在完整 Evidence 内容一致时才允许幂等重放；语义不同则冲突，不覆盖旧记录。

## 4. News 当前授权读取流程

1. Research Adapter 使用可信调用主体、用途、内容级别、PIT 截止点和 News 版本身份请求 News Evidence。
2. News 先查询 PIT 可见的 Observation 和版本元数据，不向调用方返回正文。
3. News 在同一事务中按 Observation 的 Source、Endpoint、Provider 策略版本锁定当前策略指针。
4. 事务内重新读取 Observation 和版本，确认身份、版本、观察时间审计值及可用时间没有变化；不将观察时间与历史截止点比较。
5. 根据本次用途和请求内容级别计算当前策略是否允许；任一策略版本不匹配、被撤销、未生效、过期或不允许时拒绝。
6. 只有授权通过后才读取正文、裁剪到请求内容级别并提交事务。
7. Research 只保存返回的来源、版本、PIT 时间、质量和内容级别。之后每次读取仍通过 News 当前授权入口复核。

`news_evidence_snapshots` 是分页查询的证据结果快照，与授权快照无关，继续保留。

## 5. PIT 与保留期

- Observation 和 News Item Version 必须保留合法的观察时间并与版本正确绑定；观察时间晚于 `system_as_of` 本身不拒绝事后采集的历史数据。严格 PIT 准入只依据绑定该版本的来源 `available_at`。
- News 版本必须关联其所属 Observation，且两者的身份与观察时间一致。
- `available_at` 缺失时，默认严格模式拒绝；只有显式 degraded 模式可返回，并标记 `availability_status=unverified`。
- Observation 保留期过期但载荷尚未清理时，仍可按已验证的来源业务时间读取；只有载荷实际清理并写入 `PayloadPurgedAt` 后，才不再披露候选元数据。独立保留的 News 版本正文仍须通过当前策略授权。
- 原子读取事务内再次读取 Observation、Version 和可用时间，防止预检与正文读取之间发生并发变化。

## 6. 当前边界

- Research 不保存来源模块的授权凭据，也不把历史授权结果当作持续读取许可。
- News 的策略版本与当前策略记录由 News 自己管理；Research 不复制策略表或实现第二套授权判定。
- Risk 门禁与 Evidence 质量判断独立存在；授权通过不代表证据质量有效，也不代表策略结论可执行。
