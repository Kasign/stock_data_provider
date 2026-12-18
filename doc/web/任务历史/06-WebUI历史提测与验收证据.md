# WebUI 功能提测与集中验收清单

历史记录更新时间：2026-11-12  
历史代码核对基线：feat/webui-market-data-console @ 7f1b8510d349b9d166b6efceddee874ddb7703c0  
W1-C 提交 `7f1b8510d349b9d166b6efceddee874ddb7703c0` 的 WebUI Checks（43160148859）和 Chromium Browser Smoke（43160149003）通过；后续 W1-D 提交 `82460cad6668c34ff6fde103efc28815ee21a02d` 的 WebUI Checks（43160974526）和 Chromium Browser Smoke（43160974640，attempt 2）通过。浏览器结果仅证明对应 SHA 的前端行为与指定视口，不代表真实 API/生产部署验收。

> 本文保留历史功能验收证据。历史 CI/Browser Smoke 只对其记录的 SHA 有效，不自动代表当前 HEAD 或 integration 最新提交通过。总体任务顺序、当前状态和下一步统一以《模块总任务规划和进度.md》为准。
>
> 2026-11-12 起的跨模块验收新增强制维度：真实 Root Server 路由、Session/CSRF/资源授权、Evidence 来源与授权、PIT 时间语义、Quant RiskDecision 硬门禁、Researchflow Run/Stage/Attempt 状态所有权、LLM 流式输出与 Run 终态分离、Notification 实际投递状态。没有真实服务端/部署证据时，Mock 仅作为前端行为测试。

## 0. 当前验收基线与证据等级

| 等级 | 验收内容 | 可证明 | 不能证明 |
|---|---|---|---|
| L0 静态 | JS 语法、格式、静态契约、CSS AST | 源码结构和静态约束 | 运行时/API 可用 |
| L1 单元 | 领域纯函数、状态映射、输入校验 | 模块逻辑 | 浏览器完整交互 |
| L2 浏览器 | Chromium Browser Smoke、响应式、跨标签页 | 前端交互和请求编排（通常使用 Mock） | 真实 Provider/服务端数据 |
| L3 契约 | Web 请求与真实 Handler/DTO 对照 | API 形状和路由契约 | 生产环境可达/上游可用 |
| L4 部署/真实数据 | Root Server、认证、真实 Provider、DB 持久化 | 指定环境中的端到端能力 | 未覆盖环境或其他 SHA 的结果 |

本轮只更新文档，不执行代码构建、Browser Smoke 或真实 API 验收。

## 0.1 跨模块研究闭环验收矩阵

| 验收域 | 必须核对 | 阻断条件 |
|---|---|---|
| Server/API | Root 路由注册、方法/路径、DTO、错误映射、分页/取消/幂等 | 仅有 OpenAPI 或 ApplicationPort、无真实 Handler |
| 认证授权 | Session/Cookie、CSRF、登录限流、资源授权、可信代理 | 要求浏览器保存 Owner Token/服务端密钥，或匿名访问受保护资源 |
| News/Research Evidence | 来源、授权、引用定位、事件时间、可用时间、采集时间 | 证据来源/授权/时间不可追溯 |
| PIT | as-of 时间、数据可用时间、数据版本/快照身份 | 将当前可见数据冒充历史时点可用数据 |
| Quant | DTO、数据口径、风险结果、回测/评估版本 | RiskDecision=block 被评分或 LLM 解释覆盖 |
| Researchflow | Run/Stage/Attempt 状态、重试/取消、终态、事件顺序 | Web/LLM 自行推断或覆盖任务终态 |
| LLM | 模型调用、结构化输出校验、错误与流式生命周期 | 将流式结束当作 Run 成功 |
| Notification | 订阅、渠道、发送尝试、重试和最终投递状态 | 仅 UI 显示“已发送”但无服务端投递证据 |
| 本地数据 | localStorage 范围、跨标签冲突、写入回读、失败恢复 | 将本地记录显示为服务端历史或跨设备同步 |

## 0.2 本轮代码验收证据

- [x] W1-D 提交 SHA `82460cad6668c34ff6fde103efc28815ee21a02d` 对应 WebUI Checks（43160974526）通过。
- [x] W1-D 提交 SHA `82460cad6668c34ff6fde103efc28815ee21a02d` 对应 Chromium Browser Smoke（43160974640，attempt 2）通过。
- [ ] 当前部署环境 Root Server 路由、Session/CSRF 与真实行情 API 可达性。
- [ ] Data 主动诊断的真实 Provider 样例、质量/覆盖率证据及历史持久化。
- [ ] Research/News/Quant/Researchflow/LLM/Notification 按各自真实 API 完成后逐模块加入验收矩阵。

> 下文未勾选的历史条目是其所属日期/批次的验收记录或当时遗留项，不自动构成当前待办；当前待办以《模块总任务规划和进度》为准。

## 0.3 W1-C 页面职责与状态边界核对

- [x] 研究中心将行情/公司资料、技术派生指标、本地研究笔记、Run 报告归档分开表达；结构化 Research Context/Evidence/Event/Claim/Hypothesis/Scenario 显示服务端待接入，不生成模拟证据。
- [x] Run 报告归档明确为服务端 Run 结果的浏览器本地副本；任务状态、阶段事件和在线结果以任务页读取的服务端响应为准。
- [x] 最近任务明确为最多 10 条本地引用；清理本地引用不删除服务端任务或报告。
- [x] 跟踪中心区分本地自选、告警草稿、通知偏好与服务端告警/通知待接入能力。
- [x] 数据中心承载服务健康、Provider 能力与诊断；设置中心承载连接及个人偏好，Provider 能力入口跳转数据中心。
- [x] 状态映射分别保留 loading、empty、unknown、degraded、failed、unavailable 等语义；未接入不等于空集合或健康。
- [x] 代码层检查研究表格横向滚动、窄屏研究分区导航、面板标题折行和移动端布局规则。
- [x] 在本轮实际 SHA 的 Chromium 验收中复核研究中心、任务中心、跟踪中心在 320/375/600/768/900/1280/1600 视口下的页面切换、页面横向溢出和主要交互；Browser Smoke 运行 43160149003 通过。
- [x] 浏览器前进/后退：验证 stocks → research → tasks 后退两次、前进两次，视图、hash 和活动导航状态一致。
- [x] Reduced Motion：在 `prefers-reduced-motion: reduce` 上下文下断言主导航和研究分区导航的 `transition-property: none`。
- [x] 当前 SHA 七视口浏览器验收覆盖研究中心、任务中心、跟踪中心页面切换和页面横向溢出。
- [ ] 真实 API/生产部署验收仍待对应服务端路由、认证和部署环境具备后另行执行；当前 Mock 不代表 L3/L4 验收。


## 1. 本批次范围

- 自选股辅助字段显示顺序与显隐。
- 工作区 JSON 页面内导入预览、替换/合并/取消。
- 设置中心 10 个分组整体检查。
- 数据层 API 与页面接入文档更新。
- WebUI 专属文档统一归档至 doc/web/；数据侧及跨模块公共文档保留在 doc/ 根目录或既有子目录。

## 2. 自选股验收

- [x] 5 个辅助字段均可单独显示/隐藏。
- [x] 上移/下移改变字段顺序，桌面与移动端顺序一致。
- [x] 字段顺序和显示状态刷新页面后保留。
- [x] 导出 JSON 后包含 watchlistDisplayOrder。
- [x] 导入旧版 v1/v2 JSON 时兼容，缺失顺序字段回退默认顺序。
- [x] 非法字段、重复字段、缺失字段或未知字段顺序被拒绝。
- [x] 代码/名称和操作按钮始终保留，不受辅助字段配置影响。
- [x] 排序字段、方向与过滤不互相覆盖。
- [x] 选择当前筛选结果、全选/取消全选时，批量操作数量准确。
- [x] 批量移除只删除勾选项，一次性写入并回读确认；存储异常时不发生部分删除。
- [x] 批量调整分组只影响勾选项；支持自定义分组和“未分组”。
- [x] `600519` 与 `600519.SH` 等代码写法映射到同一分组归属。
- [x] 行情字段排序在已加载行情、部分失败和未加载行情三种状态下正常；缺失行情始终排在末尾。

## 2.1 本轮开发进度（2026-11-02）

- [x] 自选股批量管理：勾选、全选当前筛选结果、批量移除、批量调整分组。
- [x] 修复自选股行情排序变量初始化顺序风险；修复批量行情 API 清单过时描述。
- [x] 自选股批量管理 WebUI Checks 与 Browser Smoke 均通过（提交 `eefd18f3`）。
- [x] 选股方案 CRUD、AND/OR 条件组合与本地存储单元测试已加入。
- [x] 提交 `99988bd6` 的 WebUI Checks 成功（语法、单元测试、Compose、Nginx 构建）。
- [x] 提交 `99988bd6` 的 Chromium Browser Smoke 成功；该流程覆盖全站布局与运行流交互，不代表本地方案每种操作均完成浏览器级专项验收。
- [x] 最近分析增加创建日期范围筛选，并保留失败代码/错误摘要；支持按诊断搜索。
- [x] 提交 `9c86769e` 的 WebUI Checks 与 Browser Smoke 均通过。
- [ ] 服务端任务历史分页 API 仍未提供；当前仅有浏览器本地最近 10 条引用。接口建议、筛选字段、游标语义和验收要求已记录在《WebUI功能说明》3.4.2，待数据层实现后联调。
- [x] 研究笔记增加 Task ID / Run ID 关联；真实 Run 结果支持本地报告归档、筛选、详情、Markdown 下载、删除和关联任务跳转。
- [x] 研究笔记与 Run 报告归档拒绝重复 ID，写入后完整回读校验，防止损坏数据被覆盖。
- [x] 本地选股条件校验拒绝空白/非法值及超范围数值；方案拒绝混入无效条件，支持另存为并限制 30 个方案。
- [x] 自选股批量选择状态同步已补充真实浏览器交互验收：逐项勾选、全选、半选、取消、批量分组和批量删除。
- [x] 工作区导入补充旧版 v1/v2 兼容、API Key 保留、合并/替换、损坏数据保护及写入失败回滚的浏览器验收。
- [x] 最近任务记录严格校验标的列表（最多 100 只），去重并规范化标的和 Run ID；日期过滤拒绝不存在的日历日期（提交 `628fcd55`）。
- [x] 工作区备份包含自选股分组和证券归属；合并/替换导入、旧版 v1/v2 兼容、导出回读和失败回滚均通过 Chromium 验收。
- [x] 合并确认前重新校验预览快照；若其他标签页或本地操作在预览后修改自选股、分组或任务引用，则拒绝使用旧快照合并，要求重新预览；Chromium 回归覆盖预览后新增自选股。
- [x] `628fcd55` WebUI Checks 与 Chromium Browser Smoke 均通过。
- [x] 研究笔记与报告归档字段严格校验，拒绝异常/超限标的、关联 ID 和标签；单元测试通过（提交 `fe7830f9`）。
- [x] 工作区替换/合并保留备份范围外的研究笔记；Chromium Browser Smoke 通过（提交 `e23adebb`）。
- [x] 设置中心涨跌颜色、价格/百分比精度、数字单位、自选股排序方向等偏好刷新后恢复；Browser Smoke 通过（提交 `0ef4d88a`）。
- [x] 清除本地连接设置交互已补充浏览器验收，确认 API Key 与自定义路径清除后可重新配置；Browser Smoke 通过（提交 `c085c232`）。
- [x] 设置中心未接入服务端的 Provider、AI、调度、选股和安全控件保持禁用；补充静态契约测试。

## 2.2 选股本地方案验收

- [x] 条件支持涨跌幅、换手率、成交额、MA5、MA20 的有效范围校验。
- [x] 可将条件应用于个股行情最近一次成功加载的当前分页，明确显示页码、页大小和复权口径。
- [x] 当前页筛选不自动翻页，不将单页结果表述为全市场扫描。
- [x] AND/OR 三态判断正确；字段缺失统计为无法判断，不补零、不误判为不符合。
- [x] 切换当前行情页或连接失效后，再次应用筛选只使用最新成功页，不混入旧页数据。
- [x] 命中结果可跳转个股行情详情；空命中与无法判断数量分别展示。
- [x] AND/OR 组合关系正确展示，载入方案后恢复条件和组合关系。
- [x] 方案支持新建、更新、另存为、载入、删除和同名冲突提示。
- [x] 最多 30 个方案；刷新页面后仍可读取。
- [x] 本地存储不可用、数据损坏、写入失败时明确提示，不覆盖损坏数据。
- [x] 页面明确区分本地方案与服务端策略；不生成扫描结果或候选股票。
- [x] 不将 `/api/v1/market/stocks` 的单页结果冒充全市场筛选结果。

## 2.2.2 均线筛选字段能力边界

- [x] 当前全市场分页 `MarketStocksSnapshot` 仅提供 MA5/MA20；MA60、MA120（半年）和 MA250（全年）在筛选字段中明确禁用并标记待数据侧支持。
- [x] 明确不为全市场分页中的每只股票额外发起日 K 请求来拼接均线，避免隐式 N+1 请求及不一致快照。
- [ ] 数据侧补充全市场分页均线字段、复权口径和 OpenAPI Schema 后，再开放对应筛选项并增加真实字段覆盖验收。

## 2.2.1 当前页本地筛选结果交互补充

- [x] 命中、未命中、待判断、全部结果范围可切换；切换只改变本地展示，不重新请求行情。
- [x] 结果行展示判断状态及质量原因；字段缺失仍进入待判断，不补零。
- [x] 条件变化或载入方案后清除旧结果，必须重新应用当前页筛选。
- [x] 清空条件只清理当前草稿，不删除本地已保存方案。
- [x] WebUI Checks：359/359 单元测试、JavaScript 语法、Compose 校验和 Nginx 镜像构建通过（[运行记录 #41597685605](https://github.com/Kasign/stock_data_provider/actions/runs/41597685605)）。
- [x] Chromium Browser Smoke：本地筛选专项及全站既有专项通过（[运行记录 #41597685636](https://github.com/Kasign/stock_data_provider/actions/runs/41597685636)）。

## 2.3 研究记录与报告归档验收

- [x] 笔记可选关联股票、Task ID、Run ID；从当前研究上下文进入时自动填充可用标识。
- [x] 笔记搜索覆盖标题、正文、股票代码、标签、Task ID、Run ID。
- [x] 笔记与报告归档拒绝重复 ID；写入后完整回读比对，异常时不覆盖旧数据。
- [x] 报告标的列表最多 50 项、笔记标签最多 12 项且单项不超过 40 字符；关联 ID 与证券代码超长或格式异常时拒绝写入，不静默截断。
- [x] 只有实际从分析服务读取并校验身份的 Run 结果才可归档。
- [x] 报告保留完整 Run JSON、Task ID、Run ID、分析 API 地址、标的、状态、分析时点和质量门禁。
- [x] 报告支持关键词/日期筛选、详情查看、Markdown 下载、删除及关联任务跳转。
- [x] 同一分析 API 地址下的同一 Run 重复归档幂等；不同 API 地址下的同名 Run 不冲突。
- [x] 最多 30 份报告；单份与总容量超限、存储损坏、写入异常时明确拒绝，不覆盖损坏数据。
- [x] 明确标记报告归档为当前浏览器本地数据，不显示为服务端报告历史。

## 2.3.1 P0-D 研究笔记与报告归档跨标签页一致性

- [x] 另一标签页新增、编辑或删除研究笔记后，本页列表通过 storage 事件刷新。
- [x] 另一标签页新增或删除报告归档后，本页归档列表刷新；重复 Run 归档仍按 API 地址 + Run ID 幂等。
- [x] 当前标签页自己的写入操作即时刷新，不依赖 storage 事件。
- [x] 编辑期间外部更新只刷新列表，不重置当前表单草稿。
- [x] 编辑提交时检测原记录快照；远端修改后拒绝旧草稿覆盖，并提供重新载入最新版本/另存为新笔记。
- [x] 远端删除后拒绝使用旧 ID 重新创建；另存为新笔记使用新 ID，不复活已删除记录。
- [x] localStorage.clear() 后笔记与报告列表均重新读取；已有损坏存储校验继续保护原始内容。
- [x] 删除操作基于最新读取结果确认目标仍存在，成功后刷新当前标签页。
- [x] 工作区 JSON 导入/导出继续排除研究笔记和完整报告；导入不清除两者（既有回归覆盖）。
- [x] Chromium 双标签页自动化覆盖笔记/报告同步、编辑冲突、删除复活保护及 320/768/1280/1600 视口。
- [x] 明确 localStorage 不提供事务级并发保证；近同时并发读—改—写仍可能最后写入覆盖。

自动化证据：
- WebUI Checks：[运行记录 #41768771676](https://github.com/Kasign/stock_data_provider/actions/runs/41768771676)。
- Chromium Browser Smoke：[运行记录 #41768771780](https://github.com/Kasign/stock_data_provider/actions/runs/41768771780)，含新增研究记录跨标签页同步验收步骤。

## 2.4 市场级资金流历史验收

- [x] 日期范围默认最近 90 个自然日至中国市场当前日期，可手动修改。
- [x] 开始/结束日期缺失、非法或倒序时不发起请求；超过 2000 个自然日由前端拦截。
- [x] 请求使用 `GET /api/v1/market/capital-flow`，携带行情服务 API Key 和 AbortSignal。
- [x] 展示交易日、上证/深证指数及涨幅、主力净流入金额与比例；null 显示“—”，不补零。
- [x] 展示服务端来源、版本、采集时间、质量状态和质量原因；不把 degraded 改成 valid。
- [x] Provider 未启用/不可用、鉴权失败、参数错误和网络失败均显示为错误，不保留旧结果冒充新数据。
- [x] 明确该接口为 Tushare `moneyflow_mkt_dc` 市场级统计，不将个股资金流求和或市场成交额当作净流入。

## 3. 工作区导入验收

- [x] 选择文件后先展示页面内预览，不立即写入。
- [x] 展示文件自选股/任务数量、与当前清单的冲突数量、当前本地清单数量。
- [x] 明确说明主题、偏好、API 路径将导入，当前行情 API Key 保留。
- [x] 替换导入完整替换两组清单。
- [x] 合并导入按证券代码和任务标识去重，导入项覆盖冲突项。
- [x] 本地清单不可读取/格式异常时禁用合并。
- [x] 合并超过自选股 50 条或最近任务 10 条上限时拒绝写入。
- [x] 取消、Esc、关闭按钮均不修改现有数据。
- [x] 存储写入后逐项回读确认；失败时验证回滚结果。
- [x] 导入后主题、设置控件、自选股和最近任务列表刷新一致；工作区范围外的研究笔记保持不变。
- [x] 导入不覆盖当前 API Key，不导入完整分析报告。
- [x] 工作区替换/合并均保留不属于备份格式的既有研究笔记；报告归档同样不参与导入写入。

## 4. 设置中心整体验收

- [x] 10 个分组导航可定位，折叠/展开、搜索和滚动高亮正常。
- [x] 显示偏好：主题、涨跌颜色、价格/百分比精度、数字单位、自选字段顺序/显隐均可保存并在刷新后恢复（Chromium 验收）。
- [x] 连接与服务：路径校验、已保存配置检查、草稿检查、保存和清除本地连接设置均通过浏览器验收。
- [x] 行情 API Key 明文显示/隐藏正常；默认不回显已保存值，显示操作不读取或回显已保存密钥。
- [x] 行情 API Key 仅随行情请求发送，不随分析任务、Run 或分析健康请求发送；分析服务路径独立配置。
- [x] 浏览器本地数据：导入/导出、容量限制、冲突处理、错误提示和存储边界说明通过浏览器验收。
- [x] 基础设置：默认日 K 条数与复权方式可保存、刷新恢复，并同步到新查询控件；只影响下一次新查询。
- [x] 数据源管理：Provider 注册/能力声明与实时健康明确区分；启停、优先级、回退和凭据控件保持禁用，不假保存服务端配置。
- [x] AI、通知渠道、调度、服务端选股和安全配置对未接入服务端能力明确标注；未接入控件保持禁用，本地通知偏好单独标注。
- [x] 所有设置明确标注浏览器本地、只读或服务端待接入范围；不以 localStorage 假装服务器配置已保存。
- [x] 桌面双列和窄屏单列布局无溢出、遮挡或不可达控件。
- [x] 键盘可操作，焦点可见，弹窗可通过 Esc/关闭按钮取消。

## 4.1 分析任务历史边界验收

- [x] 本地最近任务最多 10 条，明确标注浏览器本地引用，不显示为服务端历史总数。
- [x] 搜索支持股票代码、Task ID、Run ID、状态、失败代码和错误摘要。
- [x] 状态、任务类型、创建日期范围组合过滤正确；开始日期晚于结束日期时无结果。
- [x] 失败任务显示服务端返回的失败代码和限长错误摘要；未知原因不推断。
- [x] 任务详情仍通过原分析 API 地址读取，不跨 API 地址错误查询。
- [x] 终态任务超过 100 条阶段事件时，按 `next_after_sequence` 续读完整分页；全部事件排空前不读取 Run 报告。
- [x] 阶段事件分页校验独立为纯函数：校验 Task ID、游标单调性、事件结构和重复序号；事件内部若提供 Run ID 则校验一致性，未提供时依赖 Task ID 作用域，不因可选字段缺失丢弃合法事件。坏事件被计数并忽略，不阻断合法游标续读。单元测试覆盖异常响应、可选 Run ID、跨 Run 事件、重复序号和满页续读。 Run Flow 浏览器专项测试同时模拟首条事件缺少嵌套 Run ID，并断言该节点仍可见。
- [x] 服务端历史分页 API 未提供时，页面明确提示本地最近任务不是完整历史。
- [x] 最近任务卡片展示任务类型；历史数据中的持仓复核可筛选，未知任务类型保留原始类型信息。
- [x] 最近任务标的列表格式异常或超过 100 只时，拒绝静默修剪和覆盖；日期筛选拒绝不存在的日历日期。

## 4.2 告警草稿验收
- [x] 单只股票范围显示股票代码输入框，必填；自选股范围隐藏该输入框。
- [x] 切换规则类型时更新阈值范围与单位提示；价格阈值大于 0，涨跌幅阈值限定 -100% 至 100%。
- [x] 编辑已有规则时恢复范围、代码、规则类型、阈值、级别和启停状态。
- [x] 本地存储损坏、重复 ID、写入失败时拒绝覆盖原数据并显示明确错误。
- [x] 页面始终区分本地草稿与服务端规则；启用草稿不表示后台监控运行。
- [x] 通知免打扰时间按设备本地时钟解释；跨午夜区间有效；开始与结束相同被拒绝；允许取消全部关注事件。

## 5. 全站集中浏览器验收矩阵

| 场景 | 视口 | 验收重点 |
|---|---|---|
| 首次打开/无配置 | 桌面宽屏、笔记本 | 空态、导航、主题、服务状态 |
| 市场总览 | 桌面、平板、手机 | 卡片排版、数据质量、加载/错误/空态 |
| 个股行情 | 桌面、手机 | 搜索、行情、日 K、图表、复权/条数 |
| 自选股 | 桌面、手机 | 排序、字段显隐/顺序、别名、操作 |
| 个股研究 | 桌面、手机 | 按需加载、表格横向滚动、质量提示 |
| 分析任务 | 桌面、手机 | 创建、轮询、事件续读、结果、本地最近任务日期/状态/类型筛选、失败原因展示 |
| 数据中心 | 桌面、手机 | 健康检查、依赖状态、Provider 能力 |
| 设置中心 | 桌面、平板、手机 | 10 组导航、控件联动、导入预览 |
| 异常场景 | 所有视口 | API 401/4xx/5xx、超时、断网、存储拒绝、迟到响应 |

## 6. 自动化/静态检查建议（集中执行）

1. npm test：模块单测与静态回归。
2. npm run check：格式/静态检查。
3. HTML ID 唯一性、JS 模块语法、无外部非预期请求。
4. 运行 WebUI 本地服务，使用真实测试 API 或明确的失败响应验证，不注入假行情。
5. Playwright/浏览器检查桌面、平板、手机视口；检查 Console、Network、无障碍焦点和截图。
6. 对工作区导入进行 v1/v2/v3 兼容、替换、合并、冲突、超限、损坏文件和 localStorage quota 测试。
7. 集中检查通过后形成一次提测结论；任何失败按功能批次修复，不拆成反复的小型验收轮次。

## 7. 本次集中验收结果（2026-10-30）

本次验收对应提交：`4bd26a802378a16d88b38063e8af81c4a6065ae1`

### CI 检查

- WebUI checks：成功。
- JavaScript 模块语法检查：成功。
- Compose 配置校验：成功。
- 单元测试：249 / 249 通过，0 失败。
- Nginx 镜像构建：成功。
- Chromium 浏览器 Smoke：成功。
- 浏览器截图：已上传为 GitHub Actions Artifact，保留至 2026-11-06。

### 浏览器验收覆盖

- 视口：320×800、375×812、600×900、768×1024、900×900、1280×900、1600×1000。
- 一级页面：11 个导航页面均完成页面切换与单页可见性检查。
- 设置中心：10 个分组入口及对应 section 目标均存在。
- 布局：各页面均执行横向溢出检查。
- 键盘：跳转主内容的键盘焦点、焦点可见性及对话框 Esc 关闭已检查。
- Console：未发现未预期的浏览器 Console error 或页面运行时异常。
- Network：未发现非 API 静态资源请求失败；API 失败场景由隔离测试用例验证。

### 自选股与工作区导入

- 5 个辅助字段控件均存在；浏览器测试实际执行了字段顺序调整、显隐切换及刷新后的状态持久化检查。
- 导入预览、冲突数量、当前清单数量、API Key 保留提示已验证。
- 取消/Esc 不写入、合并、替换、证券代码冲突、任务 ID 冲突已验证。
- 超过 50 条自选股上限时拒绝合并。
- 损坏 JSON、超过 1 MiB 文件、损坏的本地自选存储均已验证；损坏存储会禁用合并。
- 模拟 localStorage 写入配额异常，验证导入回滚及原数据回读确认。
- 导入后最近任务列表刷新曾发现未定义变量，已修复并通过浏览器验收。

### 异常场景

- API 401、403、404、503、网络中断：浏览器场景已覆盖。
- 健康检查超时、迟到响应：模块单测覆盖。
- localStorage 被浏览器拒绝：已验证页面可启动并给出不可用状态。
- localStorage 写入配额异常：已验证自选股、最近任务及导入回滚行为。

## 8. 提测边界与剩余人工确认

本次 Chromium 验收使用隔离的模拟 API 响应，目的是稳定复现成功、错误、超时和断网场景；没有使用真实 Provider Token，也没有对线上或实际部署的数据服务发起行情请求。因此：

1. 真实部署环境的行情/分析 API 地址、API Key、反向代理和跨服务连通性，仍需在提测环境做一次联调。
2. v1/v2 工作区兼容、当前可编辑设置项持久化和本地连接配置清除已纳入自动化验收；服务端待接入控件保持禁用，不执行虚假保存。真实部署环境仍需人工核对配置与代理。
3. 当前浏览器自动化验证的是 5 个字段控件存在，并抽样验证排序、显隐及刷新持久化；并非对每个字段组合进行穷举。
4. GitHub Actions 截图 Artifact：运行记录 [WebUI browser smoke #41000226990](https://github.com/Kasign/stock_data_provider/actions/runs/41000226990)。 本轮最新截图 Artifact： [WebUI browser smoke #41387574966](https://github.com/Kasign/stock_data_provider/actions/runs/41387574966)。

本次自动化验收结论：**WebUI 浏览器与构建检查通过，可以进入部署提测环境联调；不等同于真实后端联调完成。**


## 9. 2026-11-02 本轮增量验收

### 本轮完成

- 最近任务引用增加严格字段校验：标的列表格式、数量上限、空白值、重复证券和日期合法性；损坏数据不会被静默修剪后覆盖。
- 研究笔记与 Run 报告归档增加字段长度/数量/类型校验；不再静默截断标的、关联 ID 和标签。
- 工作区替换/合并验证分组与证券归属恢复，并确认工作区外的研究笔记不会被覆盖。
- 设置中心验证涨跌颜色、价格/百分比精度、数字单位、自选股排序方向、日 K 默认条数和复权方式保存及刷新恢复。
- 设置中心验证 API Key 默认掩码、仅显示当前输入值、连接配置清除和重新保存。
- 未接入服务端的 Provider 管理、AI、调度、服务端选股和安全配置保持禁用；新增静态契约检查，防止浏览器端假保存。
- 工作区导入取消、关闭、Esc、合并、替换、v1/v2 兼容、容量限制、损坏数据和写入失败回滚均有自动化覆盖。

### CI 结果

- WebUI Checks：成功，运行记录 [#41387574993](https://github.com/Kasign/stock_data_provider/actions/runs/41387574993)。
- Chromium Browser Smoke：成功，运行记录 [#41387574966](https://github.com/Kasign/stock_data_provider/actions/runs/41387574966)。
- Browser Smoke 覆盖 320、375、600、768、900、1280、1600 宽度视口；响应式布局与 Run Flow 交互验收步骤均通过。
- 自动化使用隔离模拟 API 验证交互与异常状态，不代表真实 Provider Token、线上数据质量或部署环境联调通过。

### 当前前端剩余边界

- 服务端任务历史分页 API 尚未提供；WebUI 当前仅保留浏览器本地最近 10 条任务引用。该项需要数据层/服务端提供分页接口，不能在本分支用本地数据伪造完整历史。
- 真实部署环境 API 地址、API Key、反向代理及 Provider 数据质量仍需部署联调。


## 10. 2026-11-03 分析任务工作流闭环增量

### 本轮完成

- [x] 阶段事件内部 `run_id` 为可选字段；仅在服务端提供该字段时校验其与当前 Run 一致。对应忽略提示已修正，不再把字段缺失描述为异常。
- [x] 任务切换时递增轮询代际并清理旧任务的事件、游标、筛选、展开项、选中事件和 Run 结果；旧轮询响应在写入状态前校验任务 ID、轮询代际及分析 API 连接代际。
- [x] 任务恢复和新建任务均重置阶段事件分页游标及事件视图状态；清空最近任务历史时使旧任务创建上下文失效。
- [x] 终态任务只有在阶段事件分页成功排空后才读取 Run 报告；事件接口发生错误或此前被暂停时，明确阻止 Run 报告提前加载，允许用户通过“立即刷新状态”重新尝试事件读取。
- [x] 事件分页按 `next_after_sequence` 推进，事件序号单独用于展示和去重；非法响应、重复/旧序号及跨 Run 事件不覆盖已有事件。
- [x] Chromium Run Flow 专项验收通过：320、768、900、1280、1600 宽度；101 条事件按 0、100 游标分页读取；首条事件缺少嵌套 `run_id` 仍显示；任务切换后旧结果、旧事件和旧事件详情清理；事件节点展开/折叠和详情联动正常。
- [x] WebUI Checks 通过：JavaScript 语法检查、335/335 单元测试、Nginx 镜像构建均成功。
- [x] Chromium Browser Smoke 成功：[运行记录 #41562073761](https://github.com/Kasign/stock_data_provider/actions/runs/41562073761)。
- [x] WebUI Checks 成功：[运行记录 #41562073799](https://github.com/Kasign/stock_data_provider/actions/runs/41562073799)。

### 当前边界与后续

- [ ] 当前浏览器最近任务仍是本地最多 10 条引用；服务端任务历史分页 API 未提供，不能作为完整任务历史使用。
- [ ] 真实部署环境的分析 API、反向代理、鉴权和真实任务事件数据仍需部署联调；本轮浏览器验收使用隔离模拟 API。
- [x] 分析任务工作流的失败/部分成功/事件接口不可用专项浏览器验收已完成，进入个股研究工作区剩余 P0 闭环。

## 11. 2026-11-03 分析任务结果与异常恢复专项

### 本轮自动化新增

- [x] 部分完成任务：Task 状态、Run 状态、降级事件和部分结果保持一致。
- [x] 失败任务：Task 失败代码/错误摘要、Run 失败状态及诊断结果可见。
- [x] 阶段事件接口返回 404：终态任务不提前读取 Run 报告；手动刷新重新读取事件，事件恢复后才加载报告。
- [x] 任务切换竞态：任务 A 的状态请求延迟返回，期间切换到任务 B；A 的迟到响应不得覆盖 B 的状态，也不得触发 A 的 Run 结果读取。
- [x] 新增独立 Chromium 脚本 `web/tests/run-flow-outcomes-browser.mjs`，并接入 WebUI Browser Smoke 工作流。

### 验收边界

- 浏览器测试使用 `web/tests/fixtures/run-results.mjs` 合成数据，只验证页面状态与交互，不代表真实分析服务数据。
- 事件接口 404 用于验证永久性错误后的人工恢复；5xx 自动重试另有轮询逻辑与单元测试覆盖。真实部署仍需联调。
- WebUI Checks 成功：[运行记录 #41563759227](https://github.com/Kasign/stock_data_provider/actions/runs/41563759227)。
- Chromium Browser Smoke 成功：[运行记录 #41563759314](https://github.com/Kasign/stock_data_provider/actions/runs/41563759314)，响应式布局、Run Flow 交互及本节四类结果/恢复场景均通过。


## 12. 2026-11-03 个股研究请求生命周期回归

### 本轮修复与验收

- [x] 切换研究标的时，中止旧标的补充资料请求，并清理旧标的内容。
- [x] 财务指标请求被取消后，恢复财务指标按钮，避免因请求代际变化而永久禁用。
- [x] 缺少行情 API Key 时，统一显示配置提示，资料/财务/估值/筹码/资金流按钮保持可重试；空闲按钮清除 aria-busy 状态。
- [x] 补充资料接口返回 503 时显示 Provider 未启用/未配置错误，不把失败显示为空数据。
- [x] 新增 `web/tests/stock-research-browser.mjs` 并接入 Chromium Browser Smoke。

### 验收边界

- 浏览器使用隔离模拟 API 和延迟响应，仅验证请求取消、状态清理及按钮恢复，不代表真实 Provider 数据质量。
- WebUI Checks 成功：[运行记录 #41565853021](https://github.com/Kasign/stock_data_provider/actions/runs/41565853021)。
- Chromium Browser Smoke 成功：[运行记录 #41565852967](https://github.com/Kasign/stock_data_provider/actions/runs/41565852967)，7 个响应式视口、Run Flow 两组专项及个股研究请求生命周期验收全部通过；截图 Artifact [#13199150984](https://github.com/Kasign/stock_data_provider/actions/runs/41565852967/artifacts/13199150984)。
- 个股研究真实 API 联调、报告期数据完整性、估值/筹码/资金流口径仍需在部署环境核验。


## 13. 2026-11-03 个股研究数据质量与分页验收

### 本轮自动化覆盖

- [x] 上市档案展示 stale 状态、源端质量原因和更新时间。
- [x] 板块接口成功但无数据时明确显示“未确认”，不把空列表解释为没有所属板块。
- [x] 公告分页按服务端 has_more 读取；公告链接仅允许 HTTPS Eastmoney 域名，非白名单链接只展示标题。
- [x] 财务指标保留报告期、披露日期、分类质量和单位；null 不补零。
- [x] 估值指标保留 stale 状态、供应商时间，缺失指标不补零，负值不改写。
- [x] 筹码分布展示成本区间、获利比例和集中度；比例按分数转百分比，数据日期和质量原因可见。
- [x] 个股资金流展示人民币金额、观测数量和质量原因；缺失的 5/10 日汇总不补零。
- [x] 资金流重试返回 503 时清除上一轮成功快照，显示 Provider 错误并恢复按钮；空闲/无更多公告的按钮不保留 aria-busy。
- [x] 新增 `web/tests/stock-research-data-browser.mjs` 并接入 Chromium Browser Smoke。

### 验收边界

- 本轮使用隔离模拟 API 验证页面字段、质量状态、空数据、分页和错误恢复，不代表真实 Provider 返回值。
- 最新 WebUI Checks 成功：[运行记录 #41566856911](https://github.com/Kasign/stock_data_provider/actions/runs/41566856911)，335 项单元测试全部通过，JS 语法检查、Compose 校验和 Nginx 镜像构建通过。
- 最新 Chromium Browser Smoke 成功：[运行记录 #41566856933](https://github.com/Kasign/stock_data_provider/actions/runs/41566856933)，7 个响应式视口、两组 Run Flow 专项、个股研究请求生命周期及数据质量/公告分页验收全部通过；截图 Artifact [#13199821933](https://github.com/Kasign/stock_data_provider/actions/runs/41566856933/artifacts/13199821933)。
- 真实估值、财务、资金流和筹码口径仍需与部署环境数据源进行黄金样例对账。


## 14. 2026-11-03 Provider 主动探测与历史记录

### 本轮实现范围

- [x] 数据中心接入 POST /api/v1/data-sources/probe，支持全部/核心能力范围、六类诊断维度、单项超时、可选市场板块和标准股票样本。
- [x] 分别展示批次统计、Provider 能力状态、数据质量原因、可验证总体覆盖率、源端时间和错误阶段。
- [x] 展示连通性、契约、质量、新鲜度、跨 Provider 对账和存储诊断；字段比较保留不可比较语义。
- [x] 接入 GET /api/v1/data-sources/probe/history，支持读取最近 20 批、展开查看历史批次。
- [x] 无行情服务 API Key 时不发起探测/历史请求；未配置、不支持、跳过不误报为失败。
- [x] 历史存储 503 与本次探测结果分开处理；连接配置变更时取消旧请求并清空过期结果。
- [x] API 参数校验单测和 Chromium 专项浏览器验收通过。

### 验收边界

- 浏览器专项使用隔离模拟 API，只验证请求契约、页面呈现、错误隔离和按钮恢复，不代表真实 Provider 质量已验收。
- 真实 Provider 权限、跨源黄金样例、覆盖分母证据、MariaDB 历史写入/读取仍需部署环境验证。

- WebUI Checks 成功（338/338 单元测试、JS 语法检查、Compose 校验、Nginx 镜像构建）：[运行记录 #41571522418](https://github.com/Kasign/stock_data_provider/actions/runs/41571522418)。
- Chromium Browser Smoke 成功（响应式布局、Run Flow 两组专项、个股研究两组专项、Provider 主动探测专项）：[运行记录 #41571522336](https://github.com/Kasign/stock_data_provider/actions/runs/41571522336)，截图 Artifact [#13200999451](https://github.com/Kasign/stock_data_provider/actions/runs/41571522336/artifacts/13200999451)。


## 15. 2026-11-03 分析任务工作流请求生命周期复核

### 本轮复核结论与修复

- [x] 任务状态与阶段事件读取增加 15 秒请求超时；Run 结果读取增加 20 秒请求超时；创建任务 POST 增加 30 秒等待上限。超时会中止底层 fetch，并返回明确的 `request_timeout` 错误，不会被转换成空数据。
- [x] 轮询周期使用同一个 AbortController 并行读取 Task 状态与阶段事件；停止轮询、切换任务和切换分析 API 地址时取消在途请求。
- [x] Run 结果读取使用独立 AbortController；开始新的结果读取、创建/恢复其他任务或切换分析 API 地址时取消旧结果请求。
- [x] 保留任务轮询代际、分析 API 连接代际、Task ID、Run ID 与标的集合校验；取消机制不替代响应身份校验。
- [x] 创建任务 POST 不因页面切换而盲目中止；超时明确提示“创建结果未知”，避免用户把网络超时当作服务端未创建并重复提交。
- [x] API 单测补充 AbortSignal 透传、底层 fetch 超时中止和创建结果未知场景。
- [x] 既有 Chromium Run Flow 专项继续覆盖任务切换迟到响应隔离、终态事件排空、失败/部分成功与事件接口恢复；本轮 API 生命周期断言由 WebUI Checks 执行。
- [x] WebUI Checks 成功：341/341 单元测试、JavaScript 语法检查及容器镜像构建通过：[运行记录 #41573346832](https://github.com/Kasign/stock_data_provider/actions/runs/41573346832)。
- [x] Chromium Browser Smoke 成功：响应式布局、Run Flow 交互/结果恢复、个股研究与 Provider 探测专项通过：[运行记录 #41573346824](https://github.com/Kasign/stock_data_provider/actions/runs/41573346824)，截图 Artifact [#13202720793](https://github.com/Kasign/stock_data_provider/actions/runs/41573346824/artifacts/13202720793)。

### 明确边界

- 请求超时是前端等待上限，不代表服务端任务被取消；任务本身仍由分析服务持久化并继续执行。
- 服务端任务历史分页 API 仍未提供；最近 10 条仅为当前浏览器任务引用。
- 真实部署环境的反向代理超时、分析 API 鉴权及真实任务事件数据仍需部署联调。


## 16. 2026-11-03 个股研究工作区 P0：全市场发现股票直达研究

### 本批次实现
- [x] 全市场分页行情每条记录提供“查看行情”和“深度研究”两个独立入口。
- [x] “查看行情”保持原有行为；“深度研究”直接切换研究工作区。
- [x] 两种入口都复用当前股票输入、标的同步和统一行情查询流程，不新增重复行情请求。
- [x] 研究工作区切换后继续使用现有研究摘要、按需补充资料、研究笔记与报告归档能力。
- [x] 新增导航契约单测及 Chromium 专项，验证入口、目标视图分发、研究摘要标的同步和统一行情查询链路。
- [x] WebUI Checks：344/344 单元测试通过，JavaScript 语法检查、Compose 校验和 Nginx 镜像构建通过（[运行记录 #41575035935](https://github.com/Kasign/stock_data_provider/actions/runs/41575035935)）。
- [x] Chromium Browser Smoke：响应式布局、Run Flow、个股研究请求生命周期/数据质量、Provider 探测及全市场直达研究场景通过（[运行记录 #41575035614](https://github.com/Kasign/stock_data_provider/actions/runs/41575035614)；截图 Artifact [#13202867723](https://github.com/Kasign/stock_data_provider/actions/runs/41575035614/artifacts/13202867723)）。

### 验收边界
- 全市场直达研究专项使用隔离模拟 API，验证导航、证券代码同步和研究摘要上下文；不代表真实 Provider 数据质量已验收。
- 真实行情、财务、估值、资金流和筹码口径仍需部署环境与黄金样例联调。

### 后续任务
- [x] 市场总览人气/飙升榜、涨跌停池和龙虎榜已补充直达深度研究入口，并统一目标标的上下文；见第 18 节及研究计划批次 B。
- [x] 研究页分析任务创建、报告归档、笔记关联已完成端到端身份校验与异常恢复复核；见第 21 节。
- [x] 研究模块来源、源端日期、获取时间、质量状态和降级原因已整理为统一展示契约；见研究计划批次 C。
- [x] 研究闭环核心任务已完成，后续已推进市场观察、当前页筛选和 CSV 导出；真实部署联调仍单独保留为人工验收项。


## 17. 2026-11-03 个股研究工作区 P0：自选股直达研究

### 本批次实现
- [x] 自选股列表增加“研究”操作，直接进入个股研究工作区。
- [x] 研究入口同步当前股票代码和自定义名称，再复用统一行情查询与研究模块同步流程。
- [x] 原有“查行情”“分析”“移除”操作不互相替代，保留原有行为。
- [x] 新增静态契约测试及 Chromium 浏览器专项，验证自选股研究入口与研究摘要证券代码同步。
- [x] WebUI Checks：345/345 单元测试通过，JavaScript 语法检查、Compose 校验和 Nginx 镜像构建通过（[运行记录 #41575579946](https://github.com/Kasign/stock_data_provider/actions/runs/41575579946)）。
- [x] Chromium Browser Smoke：响应式布局、Run Flow、个股研究入口/请求生命周期/数据质量、Provider 探测全部通过（[运行记录 #41575580035](https://github.com/Kasign/stock_data_provider/actions/runs/41575580035)）。

### 后续任务
- [x] 市场总览人气/飙升榜和涨跌停池已增加直达研究入口；见第 18 节。
- [x] 龙虎榜已增加直达研究入口；见第 18 节。
- [ ] 仅在板块数据明确返回证券代码时，开放领涨股研究入口；代码缺失时保持不可点击。
- [x] 入口证券代码、名称、来源上下文与标的切换行为已统一；见第 19 节及研究计划批次 B 补充。


## 18. 2026-11-03 个股研究工作区 P0：市场榜单直达研究

### 本批次实现
- [x] 人气榜/飙升榜股票名称保留原行情查看行为，新增独立“深度研究”入口。
- [x] 涨停池、跌停池、炸板池增加“查看行情”和“深度研究”入口。
- [x] 龙虎榜增加“查看行情”和“深度研究”入口。
- [x] 仅在数据明确提供证券代码时渲染入口；无代码时不生成可点击按钮。
- [x] 各入口统一复用证券代码、名称和目标视图分发，进入研究页后使用统一行情查询流程。
- [x] 更新 UI 契约测试；WebUI Checks 346/346 通过（[运行记录 #41576187117](https://github.com/Kasign/stock_data_provider/actions/runs/41576187117)）。
- [x] Chromium 专项验证人气榜、涨跌停池、龙虎榜、自选股和全市场分页入口（[运行记录 #41576187185](https://github.com/Kasign/stock_data_provider/actions/runs/41576187185)）。

### 未完成
- [ ] 板块排行的领涨股目前主要返回展示名称；只有服务端明确提供证券代码时，才增加研究跳转，不能尝试将名称解析为代码。

### 验收边界
- 以上浏览器入口测试使用隔离模拟 API，验证前端路由和标的上下文，不代表真实 Provider 数据质量已通过部署验收。


## 19. 2026-11-03 市场研究入口证券代码校验

### 本轮实现与契约边界

- [x] 市场榜单统一入口在切换视图前调用 `normalizeSymbol`；空代码、非法格式不触发页面切换或行情请求。
- [x] 股票名称和入口来源先行规范化；来源只作为导航提示，服务端行情回包仍是证券名称与行情信息的最终依据。
- [x] 标的切换继续复用既有研究模块同步、旧搜索请求取消和行情查询流程。
- [x] 板块领涨股对照 `services/market-data/openapi.yaml`：`SectorRanking` 目前只有 `leading_stock` 名称，没有证券代码字段；WebUI 保持文本展示，不通过名称反查代码，不伪造研究入口。
- [ ] 数据层补充可校验的标准证券代码字段后，再开放板块领涨股研究入口。
- [ ] WebUI Checks 与集中 Chromium Browser Smoke 在本批次完成后统一执行；未执行前不标记自动化验收通过。


## 20. 2026-11-03 个股研究元信息统一化

- [x] 新增统一元信息构建函数，供档案、所属板块、公告、估值、筹码、资金流和财务模块复用。
- [x] 统一来源、源端版本、供应商时间、源端报告日期、供应商日期、数据日期、交易日期和获取时间的标签；不混淆不同时间语义。
- [x] 来源、获取时间及明确要求展示的供应商时间/数据日期缺失时显示“未报告”，不将 null 转换为零。
- [x] 模块特有查询范围、返回数量、报告期和未返回标的作为附加元信息保留。
- [x] 元信息纯函数 4 项专项单测通过；WebUI Checks：352/352 单测、JS 语法检查、Compose 校验和 Nginx 镜像构建通过（[运行记录 #41583715560](https://github.com/Kasign/stock_data_provider/actions/runs/41583715560)）。
- [x] Chromium Browser Smoke：响应式布局、Run Flow、个股研究交互/数据质量、Provider 探测通过（[运行记录 #41583715571](https://github.com/Kasign/stock_data_provider/actions/runs/41583715571)）。


### 20.1 市场研究入口证券代码校验验收补充

- [x] WebUI Checks：348/348 单测通过，语法检查、Compose 校验和 Nginx 构建通过（[运行记录 #41583208934](https://github.com/Kasign/stock_data_provider/actions/runs/41583208934)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41583208949](https://github.com/Kasign/stock_data_provider/actions/runs/41583208949)）。
- [x] 板块领涨股代码缺失契约检查通过；当前不生成研究按钮，等待数据层明确提供证券代码字段。


## 21. 2026-11-03 研究—分析—归档端到端验收

### 本轮覆盖
- [x] 从个股研究页直接发起分析任务，验证当前证券代码规范化后进入任务请求。
- [x] 验证创建任务返回 Task ID / Run ID，状态与阶段事件按任务身份读取。
- [x] 验证 Run 结果按 Run ID 读取，并与当前任务标的集合匹配。
- [x] 归档报告保留 Task ID、Run ID、分析 API 地址和标的集合。
- [x] 从报告创建研究笔记，自动继承股票代码、Task ID、Run ID；保存后回读本地存储断言关联一致。
- [x] WebUI Checks：352/352 单元测试通过，JS 语法、Compose 配置及 Nginx 构建通过（[运行记录 #41584511577](https://github.com/Kasign/stock_data_provider/actions/runs/41584511577)）。
- [x] Chromium Browser Smoke：全部步骤通过，包括 7 个响应式视口、Run Flow 交互/异常恢复、个股研究交互/数据质量、报告归档与笔记关联及 Provider 探测（[运行记录 #41584511616](https://github.com/Kasign/stock_data_provider/actions/runs/41584511616)；截图 Artifact [#13207001371](https://github.com/Kasign/stock_data_provider/actions/runs/41584511616/artifacts/13207001371)）。

### 验收边界
- 使用隔离模拟 API 验证页面工作流与身份关联，不代表真实分析服务部署联调或 Provider 数据质量验收。
- 报告与研究笔记保存在当前浏览器，不是服务端报告/笔记历史。


## 22. 2026-11-03 市场板块排行增强验收

- [x] 行业/概念排行请求传递 `sort_by` 和 `direction`。
- [x] 今日涨幅、成交额、近 5 日涨幅三种维度可切换；服务端响应的排序维度同步到表头。
- [x] 成交额仅在 `amount_unit=CNY` 时显示人民币单位；未知单位明确显示“单位未确认”。
- [x] 从高到低、从低到高均通过浏览器交互验收。
- [x] 资金净流入仍显示真实能力缺口，不发送虚假请求，不使用成交额替代。
- [x] WebUI Checks：356/356 单测、JS 语法、Compose 配置和 Nginx 构建通过（[运行记录 #41585701328](https://github.com/Kasign/stock_data_provider/actions/runs/41585701328)）。
- [x] Chromium Browser Smoke：7 个响应式视口及板块排行交互通过，其他既有浏览器专项通过（[运行记录 #41585701271](https://github.com/Kasign/stock_data_provider/actions/runs/41585701271)）。

### API 契约说明
- `change_percent_5d` 已由当前 Go 模型提供，但正式 OpenAPI 尚未声明；WebUI 测试对 Go JSON tag 做了契约断言。后续数据层应补齐 OpenAPI 字段定义。

## 2026-11-03 P1 市场观察日期联动验收

- [x] 已保存的市场情绪历史按真实 `trade_date` 展示联动入口。
- [x] 历史日期可联动查询同日涨停池、跌停池、炸板池；请求同时携带选定池类型与日期。
- [x] 历史日期可联动龙虎榜，日期控件、请求参数和返回元信息保持一致。
- [x] 日期缺失或格式异常时不展示联动按钮。
- [ ] 板块成分股联动等待数据层提供标准证券代码/成分股 API。

### P1 市场观察日期联动自动化结果（2026-11-03）

- [x] WebUI Checks：356/356 单元测试通过；语法、Compose 和 Nginx 镜像构建通过（[运行记录 #41588477842](https://github.com/Kasign/stock_data_provider/actions/runs/41588477842)）。
- [x] Chromium Browser Smoke：七种视口全部通过；验证情绪历史日期分别传递到涨跌停池类型/日期及龙虎榜日期（[运行记录 #41588477806](https://github.com/Kasign/stock_data_provider/actions/runs/41588477806)）。


## 2026-11-03 数据中心统一诊断展示增强

### 本批次实现

- [x] 主动探测 Provider 能力卡片展示字段校验总数及 error / warning / info 计数。
- [x] 展开字段级问题，展示标准字段、Provider 原始字段、阶段、规则编码、严重级别、期望值、实际类型、脱敏实际值摘要及可用的证券/日期上下文。
- [x] 字段问题页面展示限制为最多 30 条；服务端截断标记和总问题数单独提示。
- [x] 市场宽度按服务端 ratio 展示行情响应、价格分类、行情时间、成交额四类覆盖率；未知 ratio 不前端推算。
- [x] 分开显示源端时间、服务端采集时间、检查时间；不使用 fetched_at 替代 provider_time。
- [x] 保持 Quality 与 Freshness 独立；跳过、未配置、不支持均不显示为成功。
- [x] WebUI Checks：356/356 单元测试通过，JS 语法检查及 Nginx 镜像构建通过（[运行记录 #41592118649](https://github.com/Kasign/stock_data_provider/actions/runs/41592118649)）。
- [x] Chromium Browser Smoke：七视口响应式布局、Run Flow、个股研究及 Provider 诊断专项通过（[运行记录 #41592118635](https://github.com/Kasign/stock_data_provider/actions/runs/41592118635)）。
- [ ] 真实部署验收：核对市场宽度四类覆盖率、字段问题计数与服务端原始探测响应一致；验证未配置/跳过状态和 MariaDB 历史持久化降级。

### 验收边界

- 浏览器专项使用隔离模拟 API，只验证字段消费、状态表达和页面交互，不代表真实 Provider 数据质量通过。
- `ProviderProbeItem` 的 validation 与 coverage_dimensions 字段尚未进入当前 OpenAPI Schema，数据侧后续需补齐；本批不修改服务端契约。


## 10. 2026-11-03 后续开发顺序调整

- [ ] **暂缓：数据中心统一诊断深化与真实接口验收**。等待数据侧完成接口开发、OpenAPI 契约同步、真实 Provider 验证及诊断历史持久化验证。当前已实现的诊断展示保留，不继续扩展；不以模拟 API 测试代替数据侧验收。
- [x] **板块排行结果数量控制已完成**。10/20/50/100 档位使用现有 `GET /api/v1/market/sectors?limit=`；切换只触发板块请求，并保留类别、排序指标、排序方向。WebUI Checks 与 Chromium Browser Smoke 通过（[Checks #41595037137](https://github.com/Kasign/stock_data_provider/actions/runs/41595037137)、[Browser #41595037090](https://github.com/Kasign/stock_data_provider/actions/runs/41595037090)）。
- [ ] 后续依赖数据侧的板块领涨股代码、板块成分股、板块资金流和服务端任务历史继续列为接口依赖，不在 WebUI 侧反向猜测或模拟。


## 11. 2026-11-03 板块排行数量控制验收

- [x] 数量档位为 10 / 20 / 50 / 100，均处于服务端契约允许的 1–100 范围。
- [x] 切换数量后请求携带对应 `limit`，且类别、排序指标、排序方向保持不变。
- [x] 数量切换只触发板块排行请求，不刷新涨跌停池、人气榜或其他市场模块。
- [x] 页面分别展示请求上限、实际返回数量和服务端总数；少返回时不补齐、不伪造分页。
- [x] WebUI Checks 与 Chromium Browser Smoke 已通过；板块数量控制后续 CI 记录见运行记录 #41593958052、#41593958074。


## 12. 2026-11-03 人气榜 / 飙升榜数量控制

- [x] 人气榜与飙升榜支持 10 / 20 / 50 / 100 条档位，参数范围符合接口契约 1–100。
- [x] 切换数量只触发当前热榜接口请求，不刷新其他市场模块。
- [x] 切换人气榜/飙升榜后保留数量档位。
- [x] 页面分别展示请求上限、实际返回条数；不将有界响应 `total` 解释为全市场总数。
- [x] WebUI Checks：语法、单元测试、Compose 校验和 Nginx 镜像构建通过（[运行记录 #41595037137](https://github.com/Kasign/stock_data_provider/actions/runs/41595037137)）。
- [x] Chromium Browser Smoke：7 种视口及热榜数量切换/榜单类型联动、Run Flow、个股研究、Provider 探测专项通过（[运行记录 #41595037090](https://github.com/Kasign/stock_data_provider/actions/runs/41595037090)）。


## 13. 2026-11-03 涨跌停池数量控制

- [x] 涨停、跌停和炸板池支持 10 / 20 / 30 / 50 / 100 条档位，符合接口契约 1–100。
- [x] 切换数量只请求当前池；切换池类型时保留日期与数量。
- [x] 历史情绪日期联动继续传递相同交易日期，且使用当前数量档位。
- [x] 页面展示请求上限与实际返回条数；不将未知池状态解释为零条。
- [x] WebUI Checks：语法、单元测试、Compose 校验和 Nginx 镜像构建通过（[运行记录 #41595646243](https://github.com/Kasign/stock_data_provider/actions/runs/41595646243)）。
- [x] Chromium Browser Smoke：7 种视口及池类型/日期/数量联动、Run Flow、个股研究和 Provider 探测专项通过（[运行记录 #41595646395](https://github.com/Kasign/stock_data_provider/actions/runs/41595646395)）。


## 选股结果批量加入自选验收（已完成）

- [x] 仅当前可见筛选结果可勾选；无效证券代码不可选。
- [x] 全选仅选择当前结果视图，不跨未命中/待判断隐藏结果。
- [x] 切换结果范围、重新筛选、条件变化和行情分页变化后清空旧选择。
- [x] 已存在股票不重复插入，保留原名称/别名和原分组。
- [x] 默认新股进入未分组；明确选择目标分组时才调整已有股票分组。
- [x] 50 条容量上限、无效代码、重复项及容量不足均有准确数量反馈。
- [x] 自选股与分组写入失败时执行回滚；回滚失败明确提示，不显示成功。
- [x] 成功后自选股列表同步刷新，不额外请求行情。
- [x] 单元测试 365/365 通过；JavaScript 语法、Compose 校验及 Nginx 镜像构建通过（[WebUI Checks #41601074600](https://github.com/Kasign/stock_data_provider/actions/runs/41601074600)）。
- [x] Chromium Browser Smoke 通过，覆盖 7 种视口及批量操作闭环（[Browser Smoke #41601074463](https://github.com/Kasign/stock_data_provider/actions/runs/41601074463)）。


## 当前页筛选结果 CSV 导出（2026-11-03）
- [x] 命中、未命中、待判断、全部四种范围均由当前视图决定导出集合。
- [x] 导出真实行情字段、质量状态/原因、筛选判断、页码、页大小和复权口径。
- [x] 缺失值为空、数值零保留为 0；CSV 引号/逗号转义及公式注入防护。
- [x] UTF-8 BOM、CRLF、带结果范围和本地时间的文件名。
- [x] 导出前校验行情快照，分页失效后不可导出旧结果。
- [x] WebUI Checks：368/368 单元测试、JavaScript 语法、Compose 校验及 Nginx 镜像构建通过（[运行记录 #41603864213](https://github.com/Kasign/stock_data_provider/actions/runs/41603864213)）。
- [x] Chromium Browser Smoke：筛选结果 CSV 实际下载、UTF-8 BOM、命中/未命中/待判断记录及质量原因断言通过；全站既有浏览器专项通过（[运行记录 #41603864255](https://github.com/Kasign/stock_data_provider/actions/runs/41603864255)）。


## 2026-11-03 全站代码审查补充

- [x] 浏览器数据导入的最近任务冲突判断与合并统一按 `task_id + analysis_base` 识别，避免不同分析服务的同 ID 任务相互覆盖。
- [x] 增加跨分析服务同 ID 保留、同服务同 ID 覆盖的回归测试。
- [x] WebUI Checks 通过（[运行记录 #41607602502](https://github.com/Kasign/stock_data_provider/actions/runs/41607602502)）。
- [x] Chromium Browser Smoke 通过（[运行记录 #41607602571](https://github.com/Kasign/stock_data_provider/actions/runs/41607602571)）。


## 2026-11-03 历史情绪请求生命周期回归

- [x] 历史情绪查询支持请求取消与代际隔离，连接配置和日期变化不再允许旧结果覆盖页面。
- [x] 增加取消、请求代际变化回归测试。
- [x] WebUI Checks 成功（[运行记录 #41608192143](https://github.com/Kasign/stock_data_provider/actions/runs/41608192143)）。
- [x] Chromium Browser Smoke 成功（[运行记录 #41608192251](https://github.com/Kasign/stock_data_provider/actions/runs/41608192251)）。


## 2026-11-03 全站代码审查：本地告警草稿校验

- [x] 未知规则范围、未知告警级别和超长股票代码不再被静默规范化。
- [x] 对已存储的异常记录标记为无效，写入操作拒绝覆盖原始内容。
- [x] 缺失的历史可选字段仍按兼容默认值读取。
- [x] WebUI Checks 成功（[运行记录 #41610312628](https://github.com/Kasign/stock_data_provider/actions/runs/41610312628)）。
- [x] Chromium Browser Smoke 成功（[运行记录 #41610312394](https://github.com/Kasign/stock_data_provider/actions/runs/41610312394)）。


## 2026-11-03 全站代码审查：批量自选股分组一致性

- [x] 仅对最终自选股列表中存在的选中股票执行分组调整。
- [x] 已存在股票仍可在显式选择目标分组时移动归属。
- [x] 因容量不足未加入的股票不再产生孤立分组记录。
- [x] 新增容量边界回归测试。
- [x] WebUI Checks 成功（[运行记录 #41611121300](https://github.com/Kasign/stock_data_provider/actions/runs/41611121300)）。
- [x] Chromium Browser Smoke 成功（[运行记录 #41611121355](https://github.com/Kasign/stock_data_provider/actions/runs/41611121355)）。


## 2026-11-03 全站代码审查：研究报告归档容量保护

- [x] 读取归档时执行与写入一致的 4 MB 总容量校验。
- [x] 超限数据拒绝后续写入，保留原始存储。
- [x] 新增超限容量回归测试。
- [x] WebUI Checks 成功（[运行记录 #41611950327](https://github.com/Kasign/stock_data_provider/actions/runs/41611950327)）。
- [x] Chromium Browser Smoke 成功（[运行记录 #41611950291](https://github.com/Kasign/stock_data_provider/actions/runs/41611950291)）。


## 2026-11-03 全站代码审查：最近任务身份一致性

- [x] 新增/更新使用 `task_id + analysis_base` 作为唯一身份。
- [x] 指定服务删除时不会误删空服务地址或其他服务的同 ID 任务。
- [x] 保留未指定服务时按 task_id 清理的原有行为。
- [x] 增加任务身份回归测试。
- [x] WebUI Checks 成功（[运行记录 #41613627437](https://github.com/Kasign/stock_data_provider/actions/runs/41613627437)）。
- [x] Chromium Browser Smoke 成功（[运行记录 #41613627591](https://github.com/Kasign/stock_data_provider/actions/runs/41613627591)）。


## 2026-11-04 设置中心跨标签页同步专项（P0-B1 / P0-B2）

- [x] 复核涨跌颜色方案：`syncWatchlistPreferenceControls()` 已同步 `data-market-color-scheme` 根节点属性；不重复修改已有逻辑。
- [x] 新增跨标签页主题同步：主题值变化后同步根节点主题、顶部切换按钮和设置页主题按钮状态。
- [x] 新增跨标签页展示偏好同步：更新设置控件、涨跌颜色方案、自选股展示和当前已加载个股/研究视图。
- [x] 新增跨标签页连接配置同步：外部已保存配置应用到当前运行状态，触发旧连接请求失效和新连接刷新。
- [x] 连接配置同步保留本标签页未保存草稿，不将外部 API Key 回显到输入框或页面文本。
- [x] 外部连接配置 JSON 损坏时保留当前运行配置并提示；删除连接配置时恢复默认路径。
- [x] 新增独立 Chromium 双标签页专项：`web/tests/settings-storage-browser.mjs`。
- [x] 将该专项加入 `.github/workflows/webui-browser-smoke.yml`。
- [x] WebUI Checks：通过，语法检查、单元测试、Compose 校验及 Nginx 镜像构建成功（[运行记录 #41755149937](https://github.com/Kasign/stock_data_provider/actions/runs/41755149937)）。
- [x] Chromium Browser Smoke：双标签页专项及全量浏览器回归通过（[运行记录 #41755149979](https://github.com/Kasign/stock_data_provider/actions/runs/41755149979)）。
- [x] 验收代码提交 SHA：`313a2b5d085bd3b15c8df355e85cc3f2291c0463`。
- [x] 首次浏览器用例因测试未切换到设置页而尝试操作隐藏表单，属于测试准备问题；调整为先进入设置页后，最终整套浏览器流程通过。

验收边界：双标签页测试使用同源独立页面和隔离 API 响应，验证浏览器存储事件、设置同步和草稿保护；不代表真实数据 Provider 或服务端连接验收。


## 2026-11-04 设置交互与持久化回归（P0-B3）

- [x] 连接配置表单新增“放弃更改”，恢复当前已保存的 API 路径并清空未保存 Key；已保存 Key 不回显。
- [x] 无未保存更改时，“保存连接配置”和“放弃更改”均不可操作；输入发生变化后两者状态同步。
- [x] 保存成功后应用新连接配置、清空 Key 输入框并保持已保存 Key 不回显。
- [x] 偏好存储写入失败时，设置控件恢复为当前可读取的已保存值，不继续显示未持久化的新值。
- [x] 增加偏好存储配额异常与静默忽略写入的单元测试。
- [x] Chromium 双标签页专项增加连接配置保存/取消、Key 不回显及偏好写入失败回滚验证。
- [x] WebUI Checks：通过，语法检查、单元测试、Compose 校验和 Nginx 镜像构建成功（[运行记录 #41755762016](https://github.com/Kasign/stock_data_provider/actions/runs/41755762016)）。
- [x] Chromium Browser Smoke：设置中心专项与全量浏览器回归通过（[运行记录 #41755762063](https://github.com/Kasign/stock_data_provider/actions/runs/41755762063)）。
- [x] 验收代码提交 SHA：`ab8629452049174e58a27510c3721dd70363a7ba`。
- [ ] 后续补充刷新恢复、重置边界和主题写入失败提示的专项验收。

验收边界：当前测试验证浏览器本地存储交互与连接请求切换，不代表真实 Provider 数据能力或服务端配置持久化。


### P0-B3 补充：主题状态与存储失败一致性

- [x] 页面初始化时，设置页深/浅色主题按钮与已保存主题保持一致。
- [x] 顶部主题切换后，同步设置页主题按钮的选中状态。
- [x] 主题持久化失败时，当前页面仍可切换主题；设置页选中状态跟随当前会话主题，顶部按钮明确显示未保存警告。
- [ ] 本补充用例的 WebUI Checks 与 Chromium Browser Smoke 等待本次提交 SHA 验收。


### P0-B3 最终补充验收结果

- [x] 主题初始化、顶部主题切换、设置页主题选中状态一致；主题写入失败时仍保持会话切换并明确提示未持久化。
- [x] WebUI Checks：通过（[运行记录 #41756141508](https://github.com/Kasign/stock_data_provider/actions/runs/41756141508)）。
- [x] Chromium Browser Smoke：通过，包含新增设置中心主题/存储失败专项和全量既有浏览器回归（[运行记录 #41756321232](https://github.com/Kasign/stock_data_provider/actions/runs/41756321232)）。
- [x] P0-B3 最终验收代码 SHA：`f86170981421ad1408d80c666f06c428ad8f7421`。


## 2026-11-04 格式偏好影响范围审查（P0-B4）

- [x] 审查 `formatCompact`：调用范围为成交额、成交量、市场净流入/净买入等金额数据；与“成交额/成交量单位”设置语义一致。
- [x] 审查 `formatPrice`：用于最新价、涨跌额、开高低收、均线价格；未用于百分比、排名或时间字段。
- [x] 审查 `formatPercent`：用于涨跌幅、换手率、覆盖率和资金比例等百分比字段。
- [x] 修复自选股列表和全市场列表显式传入固定 2 位小数，导致“价格小数位”偏好失效的问题；统一改为读取已保存价格精度。
- [x] 新增格式偏好单元测试，覆盖价格精度、百分比精度、成交额/成交量紧凑与完整数字两种模式。
- [x] WebUI Checks：通过（[运行记录 #41757033765](https://github.com/Kasign/stock_data_provider/actions/runs/41757033765)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41757033471](https://github.com/Kasign/stock_data_provider/actions/runs/41757033471)）。
- [x] P0-B 完成，下一阶段切换为 P0-C 请求生命周期统一审查。

代码提交 SHA：`8822ab29a3ea21e1516e6097c515ff3600e59c6b`。

验收边界：本轮验证的是 WebUI 本地格式偏好与展示调用边界，不改变服务端数值、单位、行情精度或 API 契约。


## 2026-11-04 P0-C 首批：全市场筛选与自选股行情快照

实现提交：`cf6c0b6d0b9631456b32f4617da1a33e0c3879b5`；最终验收代码提交：`f05c962a5a932278f47bf717e1d3f49c25d4c301`。

- [x] 全市场分页快照暴露 `busy` 与 `generation`，筛选侧拒绝加载中或代际已变化的快照。
- [x] 全市场刷新期间，已有筛选结果立即失效；禁止导出和批量加入，刷新完成后要求重新应用筛选。
- [x] 筛选结果失效或当前结果为空时禁用导出按钮。
- [x] 自选股批量行情记录请求时的成员集合；请求期间股票增删导致集合变化时丢弃响应。
- [x] 已有批量行情快照在股票增删后立即失效；只调整分组不影响行情成员集合。
- [x] 请求失败保留上次成功行情时，行内继续明确标记“上次成功快照”。
- [x] 全市场分页和自选股批量行情设置 30 秒请求超时，超时中止底层 fetch。
- [x] 新增筛选刷新竞态、自选股成员变化浏览器专项及 API 超时单元测试。
- [x] WebUI Checks：通过（[运行记录 #41759135829](https://github.com/Kasign/stock_data_provider/actions/runs/41759135829)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41759135864](https://github.com/Kasign/stock_data_provider/actions/runs/41759135864)）。
- [x] 修正单元测试对浏览器测试文件的错误引用，并在后续提交完成整套 CI 验收。
- [x] 最终验收代码提交 SHA：`f05c962a5a932278f47bf717e1d3f49c25d4c301`。

本批次不修改服务端 API、Provider 或数据质量口径。

## 2026-11-04 P0-C 第二批：单股行情与股票搜索超时

代码提交：`8978c7047d09cc69e4a67aabf8e32d3b64a2da49`；测试修正提交：`30a9f10327cafed1eef81d10e92a234668bd14e1`。

- [x] 统一行情 Bundle 请求默认 30 秒超时。
- [x] 兼容模式实时行情 Quote 请求默认 30 秒超时。
- [x] 日 K 请求默认 30 秒超时。
- [x] 股票搜索请求默认 15 秒超时。
- [x] 超时仍使用统一 request 层错误语义：`code=request_timeout`、`timeout=true`，并终止底层 fetch。
- [x] 增加四类接口的超时单测。
- [x] WebUI Checks：通过（[运行记录 #41759661837](https://github.com/Kasign/stock_data_provider/actions/runs/41759661837)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41759661836](https://github.com/Kasign/stock_data_provider/actions/runs/41759661836)）。

说明：首次单测失败是因为测试要求调用方 AbortSignal 与内部超时组合信号为同一对象；修正为显式关闭测试超时后，单独验证调用方取消信号透传。生产默认超时保持启用。


## 2026-11-04 P0-C 第三批：个股研究接口超时保护

实现提交：`6d365607d55361435ff61b6d0dedc94407d5d211`；测试导入修正提交：`1e93c69ff50723065e5611f4f94baeaf6cfde160`。

- [x] 公司档案与所属板块接口默认 30 秒超时。
- [x] 财务指标与估值接口默认 30 秒超时。
- [x] 公告分页接口默认 30 秒超时。
- [x] 筹码分布与个股资金流接口默认 30 秒超时。
- [x] 超时会终止底层 fetch，返回统一 `request_timeout` 错误；原有 AbortController 取消与标的代际校验保持不变。
- [x] 新增 7 类个股研究接口超时单元测试。
- [x] WebUI Checks：通过（[运行记录 #41760297299](https://github.com/Kasign/stock_data_provider/actions/runs/41760297299)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41760297284](https://github.com/Kasign/stock_data_provider/actions/runs/41760297284)）。

本批次仅增加客户端超时保护，不改变服务端接口、请求参数和数据语义。


## 2026-11-04 P0-C 第四批：研究页行情缓存与连接切换

用户提交：`a15845e8f5358086e98586903b4acb9a9d5a4d0d`；本轮修复提交：`fd4556937df7cd047081dab237bc3dc16a27c398`。

- [x] 研究列表复用自选股批量行情快照时，行情连接配置从其它标签页变更会立即清除旧批量行情缓存。
- [x] 修复连接变化后研究页列表 DOM 未即时刷新的问题；旧 API 地址的行情不再残留显示，列表回到未加载状态。
- [x] 新增 Chromium 双标签页回归：先加载批量行情，再从另一标签页修改行情 API 地址和 Key，验证当前研究页立即清除旧价格。
- [x] 保留用户新增的财务报告期切换修复：取消在途财务请求后立即恢复“读取财务指标”按钮，允许按新报告期重试。
- [x] 财务报告期切换浏览器回归通过（[Checks #41760787560](https://github.com/Kasign/stock_data_provider/actions/runs/41760787560)，[Browser Smoke #41760787564](https://github.com/Kasign/stock_data_provider/actions/runs/41760787564)）。
- [x] 本轮连接切换与研究列表缓存回归通过（[Checks #41760974466](https://github.com/Kasign/stock_data_provider/actions/runs/41760974466)，[Browser Smoke #41760974521](https://github.com/Kasign/stock_data_provider/actions/runs/41760974521)）。

验收边界：仅验证 WebUI 浏览器本地快照、请求取消和连接切换，不代表 Provider 实际数据可用性。


## 2026-11-04 P0-C 价格格式化与自选股跨标签页成员同步

- [x] 全市场当前价、MA5、MA20 均通过 `formatPrice` 格式化；Chromium 用例断言展示 1,500、1,490、1,480，且不出现函数源码。
- [x] 自选股成员变化通过 `WATCHLIST_KEY` 的跨标签页 storage 事件同步到当前页面。
- [x] 批量行情请求期间记录请求成员集合；外部标签页增删成员后立即中止请求、使 generation 失效、清理旧快照并恢复按钮。
- [x] Chromium 双标签页专项覆盖在途请求取消、成员列表刷新、旧行情不回填及按钮状态恢复。
- [x] 全市场分页、页大小/复权切换、页面离开/返回及双标签页连接切换专项验收通过（Browser Smoke #41764061807）。



## 2026-11-04 全市场分页生命周期专项（P0-C）

- [x] 新增 `web/tests/market-stocks-lifecycle-browser.mjs`，覆盖第一页/下一页、页大小变化回到第一页、复权变化回到第一页。
- [x] 覆盖请求期间刷新/页大小/复权控件禁用，以及离开全市场页面后请求完成、返回页面仍显示最新快照。
- [x] 覆盖刷新只发起一次请求，避免重复点击造成重复请求。
- [x] Chromium Browser Smoke 通过（[运行记录 #41764061807](https://github.com/Kasign/stock_data_provider/actions/runs/41764061807)）；WebUI Checks 通过（[运行记录 #41764061839](https://github.com/Kasign/stock_data_provider/actions/runs/41764061839)）。


## 2026-11-04 P0-C 自选股部分成功与空响应验收

- [x] 对批量行情返回项按请求成员过滤，忽略请求范围外标的。
- [x] 对服务端未返回的成员补充 `missing_response_item`，对显式无行情成员保留其服务端错误码。
- [x] 浏览器专项覆盖部分成功 1/2、空 items 0/2，并断言每个成员都显示明确行情失败状态。
- [x] WebUI Checks 与 Chromium Browser Smoke 均通过（[Checks #41764061839](https://github.com/Kasign/stock_data_provider/actions/runs/41764061839)，[Browser Smoke #41764061807](https://github.com/Kasign/stock_data_provider/actions/runs/41764061807)）。


## 2026-11-04 全市场连接切换在途请求验收补充

- [x] 双标签页模拟连接配置变化发生在全市场分页请求期间。
- [x] 验证旧请求取消、快照清空、按钮恢复、迟到响应隔离及无隐式重试。
- [x] WebUI Checks 与 Chromium Browser Smoke 均通过（[Checks #41764061839](https://github.com/Kasign/stock_data_provider/actions/runs/41764061839)，[Browser Smoke #41764061807](https://github.com/Kasign/stock_data_provider/actions/runs/41764061807)）。


## 2026-11-04 P0-C 最终验收结论

- [x] 全市场价格格式化修复、自选股跨标签页同步和在途请求失效。
- [x] 自选股部分成功、空 items、缺失成员及失败旧快照状态边界。
- [x] 全市场分页、页大小/复权切换、页面离开/返回、连接变化和晚到响应隔离。
- [x] WebUI Checks：通过（[运行记录 #41764061839](https://github.com/Kasign/stock_data_provider/actions/runs/41764061839)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41764061807](https://github.com/Kasign/stock_data_provider/actions/runs/41764061807)）。
- [x] 最终验收代码 SHA：`dc1f59876d3abe2631d97e1ef198cfc7d967214f`。

验收边界：以上为 WebUI 本地状态、请求生命周期及模拟 API 响应验证；不代表真实 Provider 可用性或数据准确性。


## 16. 2026-11-04 自选股与全市场行情生命周期增量验收

### 本轮覆盖与结果

- [x] 自选股请求期间新增成员：旧成员集合响应被丢弃，不局部写入；提示按当前清单重新刷新。
- [x] 自选股仅调整分组：不改变行情请求范围，当前请求可正常应用。
- [x] 跨标签页增删自选股成员：当前标签页列表同步，在途批量行情失效，按钮与 aria-busy 恢复；旧响应不回填。
- [x] 自选股刷新失败：保留的上次成功行情明确标记为旧快照及采集时间。
- [x] 批量行情部分成功：成功标的正常显示行情，失败标的展示 quote_unavailable；汇总成功/失败数量一致。
- [x] 批量行情返回空 items：全部请求标的明确展示 missing_response_item，不再落入“未加载”状态。
- [x] 全市场分页、页大小变化、复权方式变化、刷新期间控件锁定及请求数量符合预期。
- [x] 全市场请求期间离开页面再返回：请求完成后快照可见，控件恢复，不重复发起请求。
- [x] 另一标签页切换行情 API 地址：当前页取消旧分页请求、清空旧快照及元数据；释放旧响应后不回填、不隐式重试。

### 对应代码与 CI 证据

- 当前分支 HEAD：8078bff08349f9a75a2c78670dd9465fe9bbf780。
- WebUI Checks 成功：[运行记录 #41765917094](https://github.com/Kasign/stock_data_provider/actions/runs/41765917094)。
- Chromium Browser Smoke 成功：[运行记录 #41765917072](https://github.com/Kasign/stock_data_provider/actions/runs/41765917072)，16 个步骤全部成功；包含自选股行情快照、全市场分页生命周期、设置跨标签页同步、Run Flow、个股研究和数据中心专项。
- 自动化使用隔离模拟 API，只证明前端状态机、请求取消和页面呈现行为；不代表真实 Provider 数据准确性或部署环境联调通过。

### P0-C 阶段结论

- [x] 研究列表跨标签页自选成员变化、研究标的切换及行情连接切换后旧批量行情快照失效。
- [x] 公告分页在途时触发整组刷新，旧分页响应不能污染新列表；刷新后可继续分页。
- [x] 财务报告期切换、请求超时/取消、按钮恢复及研究资料错误恢复均通过自动化验收。
- [x] 当前 HEAD 对应 WebUI Checks 与 Chromium Browser Smoke 通过，证据见第 17、18 节。

本轮结论：P0-C 请求生命周期与研究缓存边界已完成。自动化使用隔离模拟 API，不代表真实 Provider 数据准确性或生产环境联调通过。


## 17. 研究列表批量行情快照成员失效专项

- [x] 在研究页已有自选股批量行情快照时，从另一标签页清空自选股，研究列表立即清除不再属于当前清单的旧批量行情。
- [x] 先切换研究标的，再发生自选股成员变更；旧批量行情不会继续显示为有效行情。
- [x] 当前标的独立实时行情与自选股批量行情来源边界保持独立。
- 测试脚本：`web/tests/stock-research-browser.mjs`。
- Chromium Browser Smoke：通过（[运行记录 #41767109690](https://github.com/Kasign/stock_data_provider/actions/runs/41767109690)，Stock Research interaction acceptance 成功）。
- WebUI Checks：通过（[运行记录 #41767109808](https://github.com/Kasign/stock_data_provider/actions/runs/41767109808)）。


## 18. 公告分页与整组刷新竞态专项

- [x] 公告第 2 页请求在途时触发整组刷新，新第 1 页结果替换旧列表。
- [x] 释放已取消的旧第 2 页响应后，旧公告不会追加到新列表，也不会覆盖新分页状态。
- [x] 新第 1 页仍允许继续加载第 2 页，刷新后分页状态正常。
- 测试脚本：`web/tests/stock-research-data-browser.mjs`。
- Chromium Browser Smoke：通过（[运行记录 #41767674229](https://github.com/Kasign/stock_data_provider/actions/runs/41767674229)，Stock Research data quality acceptance 成功）。
- WebUI Checks：通过（[运行记录 #41767674232](https://github.com/Kasign/stock_data_provider/actions/runs/41767674232)，语法检查、单元测试及 Nginx 镜像构建成功）。

## P0-C 最终验收结论（2026-11-04，最新代码基线）

- [x] 自选股/研究列表跨标签页成员变化后，旧批量行情快照失效。
- [x] 全市场分页、页大小/复权切换、连接变化、请求取消和旧响应隔离。
- [x] 个股研究标的切换、财务报告期切换、接口超时和按钮恢复。
- [x] 公告分页与整组刷新竞态：旧分页晚到响应不能污染新列表。
- [x] WebUI Checks：[运行记录 #41767674232](https://github.com/Kasign/stock_data_provider/actions/runs/41767674232)。
- [x] Chromium Browser Smoke：[运行记录 #41767674229](https://github.com/Kasign/stock_data_provider/actions/runs/41767674229)，全部 16 个步骤成功。
- [x] 最新验收代码 SHA：`037dfc2455659a369647fc6f5b6db1fd8e09a865`。

验收边界：自动化测试使用隔离模拟 API，证明前端行为和状态隔离，不代表真实 Provider 数据准确性或生产环境联调通过。

## P1 告警与通知现状核验（2026-11-04）

- [x] 本地告警规则草稿：新增、编辑、启停、删除、参数校验与 100 条上限；明确仅为浏览器草稿，不执行监控或通知。
- [x] 本地通知偏好：关注事件与免打扰时段可保存并回读校验；明确不代表服务端订阅或真实投递。
- [x] 告警服务端能力：规则 CRUD、后台评估、触发历史和投递尝试 API 均未接入；UI 保持不可用状态。
- [x] 通知服务端能力：通知收件箱、未读/已读、渠道 CRUD、订阅管理、单渠道测试和投递记录 API 均未接入；UI 不显示虚假记录或未读数量。
- [x] 状态模型覆盖 unavailable、loading、error、empty、loaded；告警评估状态另区分 triggered、not-triggered、evaluation-error、degraded、skipped。
- [x] 告警草稿和通知偏好的跨标签页同步及编辑冲突保护已实现；自动化覆盖外部修改、编辑中保留表单、保存前快照比较和删除冲突。

验收边界：本节为代码与接口契约静态核验，不代表服务端告警执行、通知投递或真实渠道联调完成。


## P1 告警与通知跨标签页同步验收（2026-11-04）

- [x] 告警草稿外部新增、修改/启停、删除后刷新当前标签页列表。
- [x] 告警规则编辑期间外部修改：当前表单保留，提示冲突，保存阻止旧数据覆盖。
- [x] 告警规则编辑期间外部删除：当前表单保留，保存阻止旧草稿复活。
- [x] 通知偏好外部保存后同步事件勾选与免打扰时间。
- [x] 通知偏好编辑期间外部修改：保留未保存表单，提示冲突，保存前快照比较阻止覆盖。
- [x] localStorage.clear() 后告警草稿列表和通知偏好恢复默认状态。
- [x] 通知偏好损坏数据进入禁用/错误状态，不覆盖原始存储。
- [x] WebUI Checks：通过（[运行记录 #41776710579](https://github.com/Kasign/stock_data_provider/actions/runs/41776710579)）。
- [x] Chromium Browser Smoke：通过，告警与通知专项以及全量既有浏览器步骤均成功（[运行记录 #41776710548](https://github.com/Kasign/stock_data_provider/actions/runs/41776710548)）。
- [x] 验收代码提交：`14f8a47005b9e7b7bed8884f0ccea89bfdc41ca5`；当前分支 HEAD `b32e10c3c8074153bd010cc803716d8c0e814e74` 与验收提交 Tree SHA 一致。

验收边界：仅验证同源浏览器本地存储同步与冲突保护，不代表服务端告警执行、通知订阅或真实消息投递。


## P1 告警与通知跨标签页同步最终验收（2026-11-04）

- [x] 告警草稿跨标签页新增、修改、启停、删除同步。
- [x] 告警规则编辑期间远端修改/删除冲突保护，保存时再次比较快照。
- [x] 通知偏好跨标签页同步；编辑期间保留本地未保存内容并阻止覆盖。
- [x] `localStorage.clear()` 后告警草稿空状态与通知偏好默认值恢复。
- [x] 损坏通知偏好数据进入禁用/错误状态，清空后恢复。
- [x] Chromium Browser Smoke 全量步骤通过：[运行记录 #41776710548](https://github.com/Kasign/stock_data_provider/actions/runs/41776710548)。
- [x] WebUI Checks 通过：[运行记录 #41776710579](https://github.com/Kasign/stock_data_provider/actions/runs/41776710579)。
- [x] 验收代码提交：`14f8a47005b9e7b7bed8884f0ccea89bfdc41ca5`。

验收边界：本批仅验证同源浏览器 localStorage 同步与前端冲突保护，不代表服务端告警执行、通知订阅、真实渠道投递或生产环境联调。localStorage 不具备原子 CAS/事务能力，快照比较无法消除最后比较与写入之间的并发窗口。


## P1 市场观察第一批：历史查询日期范围校验（2026-11-04）

- [x] 市场级资金流历史校验合法日期、日期顺序和最多 2000 个自然日（含首尾）。
- [x] 超过 2000 个自然日、非法日期或开始日期晚于结束日期时，在页面明确反馈并阻止请求。
- [x] 情绪历史校验合法日期和日期顺序；不套用市场级资金流的 2000 自然日上限。
- [x] 空日期仍保留“请选择开始和结束日期”的既有提示。
- [x] 单元测试覆盖有效/无效日期、日期倒置、2000 与 2001 个自然日边界。
- [x] WebUI Checks：[运行记录 #41777489950](https://github.com/Kasign/stock_data_provider/actions/runs/41777489950)。
- [x] Chromium Browser Smoke：[运行记录 #41777489886](https://github.com/Kasign/stock_data_provider/actions/runs/41777489886)，全部步骤通过。
- [x] 验收代码提交：`d83ccab5a38cf3ba7294e178f174db737aab4420`。

验收边界：本批只验证 WebUI 日期条件和请求前校验；不代表市场资金流 Provider 当前可用，也不代表历史数据完整或准确。


## P1 市场观察第二批：行情连接切换请求生命周期（2026-11-04）

- [x] 同时启动市场级资金流、情绪历史、龙虎榜、交易日历四类延迟请求。
- [x] 切换行情 API 地址后，四类旧请求均收到浏览器取消结果。
- [x] 连接变更后清空四类模块旧结果并展示连接变更状态。
- [x] 等待旧请求延迟响应时间结束，确认旧资金流/情绪/龙虎榜/日历数据均未回填。
- [x] 资金流和情绪历史读取按钮恢复可用，龙虎榜分页复位。
- [x] 四类旧请求均未被自动重试。
- [x] WebUI Checks：[运行记录 #41779283326](https://github.com/Kasign/stock_data_provider/actions/runs/41779283326)。
- [x] Chromium Browser Smoke：[运行记录 #41779283315](https://github.com/Kasign/stock_data_provider/actions/runs/41779283315)，全量步骤通过。
- [x] 验收代码提交：`d506e075a68421a8bfd647a60b68d0625fbfee6e`。

验收边界：仅验证隔离浏览器环境下 WebUI 请求生命周期与状态隔离；不代表真实 Provider 接口可用、市场数据完整准确或生产环境已联调。


## P1 市场观察第三批：资金流日期条件变化请求失效（2026-11-04）

- [x] 在市场级资金流请求延迟期间修改开始日期，旧请求立即取消。
- [x] 日期条件变化后旧资金流表格内容清空并展示“日期范围已变更”状态。
- [x] 延迟返回的旧范围数据不能回填。
- [x] 日期修改不隐式触发新请求。
- [x] 读取历史资金流按钮恢复可用。
- [x] WebUI Checks：[运行记录 #41780042162](https://github.com/Kasign/stock_data_provider/actions/runs/41780042162)。
- [x] Chromium Browser Smoke：[运行记录 #41780042124](https://github.com/Kasign/stock_data_provider/actions/runs/41780042124)，全量步骤通过。
- [x] 业务代码提交：`0bdc218d160eadac9308520b33237c45e502468d`。
- [x] 测试导航修正提交：`f61b3cabd605b03e0b98d4fe2fd1faf37262db01`。

验收边界：本批只验证 WebUI 日期条件变化时的请求取消与状态隔离，不代表市场级资金流真实 Provider 可用或数据准确。


## P1 市场观察第四批：情绪历史质量与覆盖证据展示（2026-11-04）

- [x] 情绪历史表格新增炸板数量。
- [x] 按服务端 lower-bound 标记显示涨停/跌停/炸板数量；下限值增加 `≥`，精确值不加标记，缺失值显示 `—`。
- [x] 展示覆盖样本数与总样本数。
- [x] 展示源端报告日期、来源、来源版本、服务端采集时间。
- [x] 每条快照展示质量等级和质量原因。
- [x] 初始表格与所有空/错误状态统一为 9 列跨度。
- [x] 单元测试覆盖下限、精确、零值和缺失计数。
- [x] 浏览器测试覆盖质量证据、覆盖率与下限值语义。
- [x] WebUI Checks：[运行记录 #41780961560](https://github.com/Kasign/stock_data_provider/actions/runs/41780961560)。
- [x] Chromium Browser Smoke：[运行记录 #41780961378](https://github.com/Kasign/stock_data_provider/actions/runs/41780961378)，全量步骤通过。
- [x] 实现提交：`948f2e3fd408d36a63e080fa98b8dc58b27df401`。
- [x] 验收修正提交：`18c8692d3f77aec695708a78c5f6f454d87839f1`。

验收边界：展示服务端回包中的质量证据；不将服务端 fetched_at 伪装为源端发布时间，不补造缺失交易日或数据。


## P1 市场观察第五批：市场广度缺失字段质量原因（2026-11-04）

- [x] 市场广度回包缺少所有可展示涨跌计数字段时，显示字段不完整状态。
- [x] 服务端质量原因在字段不完整状态下仍然可见。
- [x] 成功响应恢复后，旧质量原因清空。
- [x] 浏览器测试覆盖不完整数据与成功恢复两种状态。
- [x] WebUI Checks：[运行记录 #41781695049](https://github.com/Kasign/stock_data_provider/actions/runs/41781695049)。
- [x] Chromium Browser Smoke：[运行记录 #41781695047](https://github.com/Kasign/stock_data_provider/actions/runs/41781695047)，全量通过。
- [x] 实现提交：`830cf28404e1bb9fba9e914ae3b198483ce040ab`。
- [x] 测试夹具兼容性修正：`5d157275a7eeb9c0d52f10d2ffd574365105526d`。

验收边界：仅展示服务端回包中的质量原因，不填补缺失字段、不生成估算值、不替代数据侧验收。


## 2026-11-04 P1 市场观察第六批：数据质量证据展示审计（已验收）

- [x] 核对数据侧模型结构，确认指数、涨跌分布、板块排行、涨跌停池、人气榜、龙虎榜和交易日历的质量/来源字段。
- [x] 指数空结果展示质量等级、质量原因、来源版本和服务端采集时间。
- [x] 市场广度展示来源版本与源端报告日期。
- [x] 板块排行、涨跌停池展示源端报告日期、来源版本和服务端采集时间；空列表保留质量等级。
- [x] 人气榜展示来源版本、可选 Provider 准备时间及服务端采集时间；空列表保留质量等级。
- [x] 龙虎榜展示源端报告日期、来源版本与服务端采集时间。
- [x] 交易日历展示来源版本与服务端采集时间。
- [x] 新增来源时间语义单元测试。
- [x] WebUI Checks：[运行记录 #41784367353](https://github.com/Kasign/stock_data_provider/actions/runs/41784367353)，通过。
- [x] Chromium Browser Smoke：[运行记录 #41784367330](https://github.com/Kasign/stock_data_provider/actions/runs/41784367330)，全量通过。
- [x] 最终修正提交：`450cda52654aac8283caa453834a59ca7d4e444e`。

验收边界：本批验证前端字段映射与时间语义，不代表真实 Provider 数据准确性或生产环境联调。


## 2026-11-04 P1 个股研究第一批：公告记录级质量原因展示（已验收）

- [x] 确认公告记录模型包含 `quality_status` 与 `quality_reasons`。
- [x] 公告卡片展示记录级质量等级与质量原因，原因使用折叠说明，不增加无意义空状态。
- [x] Chromium 浏览器测试增加单条公告质量降级和原因可见断言。
- [x] WebUI Checks：通过（[运行记录 #41785858249](https://github.com/Kasign/stock_data_provider/actions/runs/41785858249)）。
- [x] Chromium Browser Smoke：通过（[运行记录 #41788358455](https://github.com/Kasign/stock_data_provider/actions/runs/41788358455)）。

验收边界：仅验证前端消费已有字段，不代表公告源端内容完整、真实 Provider 可用或生产环境联调。


## 2026-11-04 P1 个股研究第二批：财务可用时间与所属板块记录质量（已验收）

- [x] 财务分区卡片展示首次可用时间 `available_at`，与报告期和披露日期并列区分；快照元数据单独展示 `system_observed_at`，不与服务端 `fetched_at` 混淆。
- [x] 所属板块卡片展示逐条质量等级和质量原因，并展示模型已有的来源、来源版本、记录采集时间；不展示模型未提供的源端报告日期。
- [x] 浏览器测试覆盖上述两个字段边界。
- [ ] WebUI Checks：待运行。
- [ ] Chromium Browser Smoke：待运行。

验收边界：仅验证 WebUI 消费已有字段，不代表 Provider 时间准确性或真实生产联调。


CI 复核记录：本批首次 Chromium Browser Smoke 在个股研究数据质量脚本等待旧的“无板块”空状态文案时超时；原因是测试夹具已调整为包含真实板块记录，但等待条件未同步。已将等待条件改为等待板块名称，随后重新执行完整浏览器验收。该失败属于测试条件不一致，不是页面运行时异常。


## 2026-11-04 P1 本地选股方案跨标签页同步与冲突保护（已验收）

- [x] 监听筛选方案存储键；外部新增、修改、删除和 `localStorage.clear()` 后刷新方案列表。
- [x] 载入方案时记录规范化快照；保存更新前比较远端当前版本。
- [x] 远端修改时保留当前未保存草稿并阻止旧版本覆盖。
- [x] 远端删除时保留当前未保存草稿并阻止原 ID 复活；允许另存为新方案。
- [x] 删除操作比较目标快照，避免基于旧列表删除远端更新版本。
- [x] 单元测试覆盖远端修改冲突、删除冲突和另存为恢复。
- [x] Chromium 浏览器专项增加双标签页修改/删除冲突场景。
- [x] WebUI Checks：[运行记录 #41790542072](https://github.com/Kasign/stock_data_provider/actions/runs/41790542072)。
- [x] Chromium Browser Smoke：[运行记录 #41790541954](https://github.com/Kasign/stock_data_provider/actions/runs/41790541954)，全量步骤通过。
- [x] 代码提交：`3738f33b4cf49e022806362bb8a7f5f86b36276f`；ID 冲突修正：`4833120e64053f2eccf67695387aa010cfb02648`。

验收边界：仅验证同源 localStorage 跨标签页通知与尽力冲突保护。localStorage 不具备原子 CAS/事务，最后比较与写入之间仍存在竞态窗口；不代表跨设备同步或服务端一致性。


## 2026-11-04 P1 本地选股字段口径保护（已验收）

- [x] 成交额条件只对 `amount_unit=CNY` 的数值进行比较。
- [x] 成交额单位缺失或 `unknown` 时归入“待判断”，不按人民币元误判。
- [x] MA5/MA20 条件核对逐条 `ma_adjustment_basis` 与当前分页请求复权口径。
- [x] 均线复权口径缺失或不一致时归入“待判断”。
- [x] 筛选结果成交额显示遵循单位字段；未知单位不添加“元”。
- [x] 单元测试覆盖成交额单位与均线复权口径边界。
- [x] Chromium 浏览器 fixture 使用 CNY 与实际请求复权口径字段。
- [x] WebUI Checks：[运行记录 #41791316665](https://github.com/Kasign/stock_data_provider/actions/runs/41791316665)。
- [x] Chromium Browser Smoke：[运行记录 #41791316641](https://github.com/Kasign/stock_data_provider/actions/runs/41791316641)，全量步骤通过。
- [x] 代码提交：`bd694979e1987f3fa43aeab2adde2fc6caaaee22`；静态契约断言修正：`85dca9f359b16e7330734c568b2768afdc38dc71`。

验收边界：仅验证 WebUI 消费数据侧明确返回的字段，不代表 Provider 源数据单位或均线计算结果准确性。


## 2026-11-04 P1 本地选股异常数值类型保护（已验收）

- [x] 筛选条件不把布尔值和空白字符串强制转换成数值 0/1。
- [x] CSV 数值列不把布尔值和空白字符串导出成 0/1。
- [x] 保留真正数值 0 与合法数字字符串。
- [x] 单元测试覆盖上述类型边界。
- [x] WebUI Checks：[运行记录 #41791879636](https://github.com/Kasign/stock_data_provider/actions/runs/41791879636)。
- [x] Chromium Browser Smoke：[运行记录 #41791879634](https://github.com/Kasign/stock_data_provider/actions/runs/41791879634)，全量步骤通过。
- [x] 实现提交：`9078c82b945db88d2deeecb6c7dbe7f071180542`；测试断言修正：`7f1255b384aac4d629451c6c39dd72382d9a76ea`。

验收边界：仅验证 WebUI 对异常数值类型的处理，不代表数据侧 Provider 输入校验完成。


## 2026-11-04 P1 设置中心本地偏好损坏数据保护（已验收）

- [x] 识别本地偏好 JSON 损坏或根结构异常。
- [x] 普通偏好保存不覆盖损坏的原始数据。
- [x] 跨标签页同步不把损坏数据静默解释为默认偏好。
- [x] 显式恢复默认值可以修复损坏偏好。
- [x] 单元测试和双标签页浏览器测试覆盖上述边界。
- [x] WebUI Checks：[运行记录 #41792467744](https://github.com/Kasign/stock_data_provider/actions/runs/41792467744)。
- [x] Chromium Browser Smoke：[运行记录 #41792467673](https://github.com/Kasign/stock_data_provider/actions/runs/41792467673)，全量步骤通过。
- [x] 实现提交：`5be5a0d8a55594a4bcf783498b1758f4a9bab1b7`。

验收边界：只涉及浏览器本地展示偏好，不修改连接密钥、API 或服务端设置。


## 2026-11-04 P1 本地选股整体验收复核（已验收）

- [x] 条件阈值边界、AND/OR、三态缺失字段判断。
- [x] 当前分页限制、旧快照失效、复权口径核对。
- [x] 成交额 CNY 单位校验与异常数值类型处理。
- [x] CSV：UTF-8 BOM、质量原因、判断状态、分页/复权元数据、公式注入防护和异常数值留空。
- [x] 批量加入自选股：重复项、无效代码、容量上限、分组调整和失败回滚。
- [x] WebUI Checks：[运行记录 #41791879636](https://github.com/Kasign/stock_data_provider/actions/runs/41791879636)。
- [x] Chromium Browser Smoke：[运行记录 #41791879634](https://github.com/Kasign/stock_data_provider/actions/runs/41791879634)，本地选股和分页生命周期步骤通过。

验收边界：仅当前已加载分页的本地筛选，不代表全市场扫描；浏览器测试不代表真实 Provider 联调或源数据准确性。


## 2026-11-04 P1 个股研究剩余字段与交互复核（代码审查完成）

- [x] 核对公司档案、所属板块、公告、财务、估值、筹码分布和资金流字段映射。
- [x] 核对缺失值、零值、比例/金额单位、质量状态、质量原因和时间语义。
- [x] 核对标的切换、请求取消、公告分页、财务报告期变化和按钮恢复。
- [x] 本轮未发现需要追加修复的 WebUI 缺陷，无代码变更。

审查不代表真实 Provider 联调或源数据准确性。


## 2026-11-04 跨模块请求生命周期回归复核（代码审查记录）

- [x] 跨标签页有效连接配置变更统一进入 `applySettings()`；损坏配置不应用；未保存设置草稿保留已有浏览器覆盖。
- [x] 行情连接变更会失效自选股行情、市场总览/活动、全市场分页、Quote、股票搜索及个股研究请求，并重新渲染研究列表。
- [x] 分析连接变更会清理当前任务上下文并使轮询/Run 结果请求失效。
- [x] 页面切换、成员变化、标的切换、财务报告期切换及本地数据清空已有对应专项测试。
- [x] 未发现确定性业务缺陷，本轮无业务代码变更。
- [x] 组合场景已在后续专项完成：个股研究资料请求在途时，另一标签页切换行情 API 地址；验证加载按钮恢复、连接变更反馈和旧响应不回填。实现提交 `60a23f76f71cee8e84fbf4f0c6fd6cdd5b544193`，最终测试修正提交 `3d84e3a18ee615c1888aa26dca50fcac9921499e`，Chromium Browser Smoke #41799063112 通过。

验收边界：本轮为 GitHub 当前分支源码与测试审查，不等同于新增浏览器用例已执行；所有既有浏览器 fixture 均不代表真实 Provider 或生产环境验收。


## 2026-11-04 跨标签页个股研究请求组合回归（待验收）

- [x] 个股研究公司资料请求在途时，第二标签页更新行情 API 连接配置。
- [x] 验证当前页面加载按钮恢复、连接变更反馈出现。
- [x] 释放被 Playwright 路由挂起的旧连接响应后，验证旧资料内容未覆盖当前页面。
- [x] WebUI Checks：[运行记录 #41799063511](https://github.com/Kasign/stock_data_provider/actions/runs/41799063511) 通过。
- [x] Chromium Browser Smoke：[最终修正运行 #41799063112](https://github.com/Kasign/stock_data_provider/actions/runs/41799063112) 通过。
- [x] 组合场景实现提交：`60a23f76f71cee8e84fbf4f0c6fd6cdd5b544193`。
- [x] 请求启动/路由结束等待超时保护已加入；发现并修正跨标签页场景后未恢复 `600519.SH`、导致旧测试等待错误请求的问题。
- [x] 最终测试修正提交：`3d84e3a18ee615c1888aa26dca50fcac9921499e`；WebUI Checks 待回填。
- [x] 旧 Browser Smoke #41797557059、#41798082682、#41798354435、#41798494008 均不作为通过证据；最终修正版本 Browser Smoke #41799063112 已通过。

说明：此前版本使用 `page.waitForEvent("requestfailed")` 作为唯一取消证据，导致测试步骤可能无限等待并使 15 分钟工作流被取消。修正版改为验证 UI 恢复与延迟旧响应不回填，并为路由处理结束增加 5 秒上限。此测试不声称 Playwright 路由结束时序等同于真实网络取消。后续复核修正了跨标签页场景后恢复原标的、延迟档案路由只延迟首次请求的问题；最终完整通过 #41799063112。

## 2026-11-04 全站 UI 样式一致性 Review（UIR-1 已完成，UIR-2 规范制定中）

### 当前审查依据

- [x] 已确认样式主文件为 `web/styles.css`，约 5,118 行。
- [x] 静态扫描记录约 103 个媒体查询，断点分布在 17 个宽度值（380～1500px）。
- [x] 静态扫描发现大量重复选择器定义；需要逐项判断是合理覆盖还是级联债务，不能直接批量删除。
- [x] 11 个一级页面 × 4 个视口生成 44 张截图；7 个视口完成横向溢出检查。中文排版因 Runner 缺少 CJK 字体仍待具备中文字体的环境验收。

### Review 与修复验收清单

- [ ] 文字边界：中文换行、长文本、标题/副标题、按钮、标签、表格内容、错误提示。
- [ ] 模块间距：页面区块、卡片、面板、表单、表格工具栏、弹窗。
- [ ] 容器边界：主内容宽度、侧栏、卡片内边距、嵌套面板、边框与圆角。
- [ ] 对齐密度：标题与操作区、指标卡、表单控件、表格行高和按钮高度。
- [ ] 响应式视口：320、375、600、768、900、1280、1600px。
- [ ] 滚动行为：页面、内部面板、横向表格、对话框窄屏滚动。
- [ ] 浅色/深色主题下文字对比、边框和状态提示。
- [ ] 先建立截图基线与问题清单，再按共用组件和页面分批修复。
- [ ] CSS 收敛放在视觉修复稳定后进行，不进行无证据的大规模重写。
- [ ] 每批修复执行截图前后对比、横向溢出检查和相关浏览器回归。

执行顺序：UIR-1 页面盘点与截图基线 → UIR-2 统一布局基础 → UIR-3 高频共用组件 → UIR-4 页面专项修复 → UIR-5 CSS 收敛 → UIR-6 全站验收。


### UI 样式 Review 页面盘点（UIR-1 进行中）

已确认当前一级页面共 11 个：

| 页面 | 主要视觉检查对象 |
|---|---|
| 市场总览 | 指数/市场宽度指标卡、图表、板块排行、资金流和活动表格 |
| 个股行情 | 搜索条件、行情摘要、全市场分页表格、K 线区域 |
| 自选与观察 | 分组工具栏、股票列表、批量操作、字段配置 |
| 个股深度研究 | 研究摘要、图表、技术指标、公司资料/财务/估值/筹码/资金流/公告 |
| 分析任务 | 创建表单、任务状态、阶段事件、结果和详情弹窗 |
| 选股与筛选 | 条件编辑器、方案列表、结果表格、批量操作 |
| 告警 | 规则草稿、评估状态、触发记录和投递尝试 |
| 问股 | 会话/侧栏、输入区、回答内容、策略问股结果 |
| 通知中心 | 筛选器、收件箱、通知详情和未接入空态 |
| 数据中心 | 检查摘要、服务状态、Provider 能力和探测历史 |
| 设置中心 | 10 个分组导航、分组表单、连接配置和本地数据工具 |

共享样式优先检查：
- 主内容区与侧栏：`.main-area`、`.sidebar`。
- 页面标题与说明：`.page-heading`、`.page-subtitle`、`.last-updated`。
- 面板标题和操作区：`.panel-heading`、`.section-heading`。
- 指标卡网格：`.metric-grid`、`.metric-card`、`.metric-value`。
- 表格容器：全局表格 `white-space: nowrap`、`.table-scroll`、`.table-footer`。
- 文案约束：`.button` 单行规则、多个 `text-overflow: ellipsis` 和 `overflow: hidden` 使用点。

上述项目为 Review 热点，不代表已确认缺陷。需要结合实际截图、DOM 尺寸与不同视口行为逐项判定。


### UI 样式 Review 截图基线与 CSS 静态审查（UIR-1 已完成）

- [x] 11 个一级页面均纳入页面截图：市场总览、个股行情、自选与观察、个股研究、分析任务、选股、告警、问股、通知中心、数据中心、设置中心。
- [x] 生成 44 张截图：320、768、1280、1600px × 11 页面；截图 Artifact：[Browser Smoke #41799607178](https://github.com/Kasign/stock_data_provider/actions/runs/41799607178/artifacts/13307246730)。
- [x] 同一运行的全站横向溢出检查覆盖 320、375、600、768、900、1280、1600px；WebUI Checks #41799607060、Browser Smoke #41799607178 均通过。
- [x] 静态记录 CSS 结构：约 5,118 行、103 个媒体查询、17 个断点宽度值。
- [x] 记录全局字号/控件尺寸冲突：body 13/15/14px 多次覆盖；按钮 min-height 37/40px、字号 11/12/13px 多套规则并存；部分旧规则使用 `!important`。
- [x] 记录共享布局覆盖热点：`.main-area`、`.view`、`.page-heading`、`.panel-heading`、`.sidebar` 多处重复定义；全局 table nowrap 依赖 `.table-scroll`；多个字段存在 nowrap/ellipsis/overflow hidden。

限制：GitHub Linux Runner 未安装 CJK 字体，截图中的中文字符显示为方框；该 Artifact 可用于观察容器和间距，但不作为中文字宽/换行/截断的最终验收。中文排版需在 macOS 或具备 CJK 字体的环境复核。当前没有修改 `web/styles.css`，避免在没有有效中文视觉证据前盲目调整。

下一阶段 UIR-2：先制定统一 typography、spacing、容器宽度和断点规则，再分批调整共享组件；不得通过新增全局 `!important` 覆盖来掩盖问题。


### UIR-2 统一布局基础规范（制定中，尚未修改 CSS）

本轮先形成可执行的统一规范，暂不批量改写样式。当前 CSS 已存在全局字号可读性补丁（body 15px、多个 12/13px 文案规则使用 !important），与前段 13px 基础字号、37px 控件高度等旧规则并存；需要在视觉对照后分批收敛，不能直接删除覆盖规则。

| 语义 | 建议统一值 | 应用范围/说明 |
|---|---:|---|
| 间距基础单位 | 4px | 采用 4/8/12/16/20/24/32px 阶梯，避免零散的 5/7/9/11px 无语义间距继续扩散 |
| 页面内容区水平留白 | 桌面 30px；中等视口 20px；窄屏 12–13px | 保留现有响应式意图，后续收敛重复覆盖 |
| 页面顶部间距 | 桌面 28–30px；窄屏 20px | 统一 view 顶部节奏 |
| 页面区块间距 | 24px | 页面级 section 之间 |
| 面板/卡片网格间距 | 16px | 同层面板、卡片网格；紧凑型数据表工具栏另设 8/12px |
| 面板内边距 | 桌面 20px；窄屏 16px | 同类 panel 统一，特殊图表按内容保留例外 |
| 正文 | 14–15px，行高 1.55–1.7 | 不以全局放大覆盖所有密集数据字段 |
| 次级说明 | 12–13px，行高至少 1.45 | 必须保证中文可读，不把关键状态压到 10px |
| 页面标题 | 24–31px | 保留响应式 clamp；避免标题与操作区互相挤压 |
| 面板标题 | 14–16px | 同级标题统一字重和行高 |
| 表单/按钮高度 | 基础 40px；窄屏关键操作目标不低于 44px | 统一基线；紧凑型图标按钮单独定义，不强行套用 |
| 文本溢出 | 默认允许换行 | 证券代码、时间、数字等不可拆字段采用局部 nowrap；省略必须提供完整可访问文本 |

断点收敛目标（不是本轮立即替换）：600、800、900、1200、1500px。先核对每个现有断点的实际布局职责，再合并等价规则；不得只为减少数字而改变布局行为。

实施顺序：先统一 token 名称和共享容器，再处理 page-heading/panel-heading/section-heading；随后处理表单、按钮、徽标、表格；最后逐页面修复。每次仅改一个共享组件族，使用相同 320/375/600/768/900/1280/1600px 视口对比。

视觉验收要求：GitHub Runner 截图仅用于容器/间距/滚动结构；中文换行、字宽、按钮文字裁切必须在 macOS 或有 CJK 字体环境复核。当前不将“全站横向无溢出”误认为“所有文字均未裁切”。


### UIR-2 第一批样式基础 token（已提交，待 CI）

- [x] 在 `web/styles.css` 增加 4px 间距阶梯和页面/容器/控件/正文基础 token。
- [x] 将侧栏宽度、主内容区桌面留白、页面顶部/标题间距、区块/面板间距、基础输入/按钮高度和正文可读性字号迁移到 token。
- [x] 本批只抽取既有值，不主动改变 CSS 计算尺寸；不删除旧媒体查询、不批量清理 `!important`。
- [x] WebUI Checks 与 Browser Smoke 待本提交 CI。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 中文文字边界仍需 macOS/CJK 字体环境人工复核。



### UIR-2 截图驱动面板留白修复（待 CI 与实机复核）

- [x] 根据用户提供的个股行情截图，修复全市场分页行情面板内容贴边问题。
- [x] 根据用户提供的个股深度研究截图，修复研究记录、研究报告归档面板内容贴边问题。
- [x] 桌面面板内边距 18px/20px；≤900px 为 16px；≤640px 为 13px。
- [x] 统一三个目标面板的标题下方间距，未全局修改所有 .panel，避免破坏已有布局。
- [x] WebUI Checks 通过；Browser Smoke 前 13 个步骤通过，Probe 步骤曾因测试正则转义失败。
- [x] 修正断言后的完整 Browser Smoke 复测。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 用户本地环境复核中文换行、真实字体下字段边界和不同窗口宽度；表单列数调整暂不凭单张桌面截图决定。


### UIR-2 第二批：研究表单与行情工具栏响应式细化（待 CI）

- [x] 641–900px 报告归档筛选改为两列，检索字段占满首行。
- [x] 641–900px 行情分页工具栏字段允许弹性换行，避免固定最小宽度挤压。
- [x] 研究记录操作区说明文字允许断行；≤640px 保存/取消按钮按整行排列。
- [x] 桌面报告筛选三列、研究记录表单两列保持不变。
- [x] WebUI Checks 与 Browser Smoke 待本次提交 CI。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 中文字体下实机复核仍需用户本地截图。


### 数据中心诊断展示与数据校验职责边界（2026-11-04）

- [x] 核对 Web 已展示六个 Probe 维度、Provider 能力结果、字段级 validation_issues、覆盖率维度、跨 Provider 字段对账和历史记录。
- [x] 明确 Web 仅做输入校验、结果展示和格式安全；行情/日 K/财务/估值/资金流质量规则由 API/数据侧产生。
- [x] 修复 null 耗时被强制显示为 0 ms、非法覆盖率显示 NaN% 的展示边界；新增浏览器回归夹具。
- [x] 定位并修正 Browser Smoke 中跨行断言的正则转义错误；等待复测。
- [x] WebUI Checks 与 Browser Smoke 待本次提交 CI。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）


### 共享文字边界与表单节奏（2026-11-04）

- [x] 检查基础 CSS 与末尾覆盖区，确认重复选择器不能直接机械合并。
- [x] 增加表单标签、辅助说明、面板标题的收缩和换行保护。
- [x] 窄屏页面标题与更新时间改为纵向布局，避免文字边界挤压。
- [x] 本次 CSS 调整等待 WebUI Checks 与 Browser Smoke。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）


## JavaScript 模块化专项验收（2026-11-04）

- [x] 盘点当前 ES Module 文件和 app.js / api.js / data-center.js 主要职责。
- [x] 确认现有领域模块可复用，避免推倒重来。
- [x] 形成 JSR-0 至 JSR-8 渐进拆分顺序和行为保持验收标准。
- [ ] 建立 app.js 依赖图、全局 state 读写表和候选函数迁移清单。
- [ ] 执行 JSR-1 共享纯工具抽离。
- [ ] 后续按业务域逐批拆分并通过浏览器回归。


### JavaScript 模块化 JSR-1 首批迁移（待 CI）

- [x] 抽离任务事件状态 key/中文标签/展示色调纯函数至 `web/src/task-event-format.js`。
- [x] 新增 `web/tests/task-event-format.test.mjs`，覆盖已知、未知及空状态。
- [ ] WebUI Checks 与 Chromium Browser Smoke 通过。
- [ ] 确认任务详情、事件列表、筛选统计显示与迁移前一致。


### Web 代码架构文档

- [x] 新增 `doc/web/架构/01-Web代码架构.md`，记录当前模块职责、依赖方向、状态所有权、异步生命周期约束和目标分层。
- [x] 更新 `doc/web/README.md` 文档索引，明确架构文档与总体规划/验收清单的职责边界。
- [ ] 补齐全量模块依赖图、循环依赖扫描及 app.js 业务函数调用/state 读写清单。


### JavaScript 模块化 JSR-1 CI 问题与修正（2026-11-04）

- [x] 查明 WebUI Checks 失败原因：`ui-contract.test.mjs` 仍从 app.js 查找已迁出的三个任务事件状态函数。
- [x] 将测试改为读取 `task-event-format.js` 实际源码，并继续检查 app.js 调用点和状态展示 CSS class。
- [ ] 修正后的 WebUI Checks 通过。
- [x] Browser Smoke #41807213922 已通过；修正后仍需复核。

### JSR-2 拆分前安全审查

- [x] 统计 app.js 当前规模：6,391 行、167 个具名函数、69 个顶层 state 字段。
- [x] 将任务函数初步分为最近任务历史、展示簇、Run 结果请求、轮询分页、创建/恢复/连接失效。
- [x] 记录任务状态和 generation/AbortController 保护边界，详见 [Web代码架构.md](../架构/01-Web代码架构.md)。
- [ ] 补充任务各子批次迁移前后行为基线与专项浏览器断言。
- [ ] 在 JSR-1 CI 全部通过前，不开始 JSR-2 业务代码迁移。


### JSR-2B 最近任务列表展示迁移（待 CI）

- [x] 新增 `recent-task-view.js`，仅负责最近任务列表 DOM 构建。
- [x] `app.js` 保留协调包装，不改变任务历史存储和操作流程。
- [x] 更新 UI 契约测试，断言迁移后真实模块职责。
- [ ] WebUI Checks 与 Chromium Browser Smoke 通过。
- [ ] 浏览器核对最近任务空态、异常存储、筛选、旧 API 地址、打开/移除入口。


### JSR-2B 首轮 CI 失败与修复

- [x] Browser Smoke 定位视图模块未定义 `filterRecentTasks`；已改为由 app 协调层筛选后传入展示数据，避免视图模块反向依赖数据层。
- [x] WebUI Checks 定位 UI 契约测试断言换行转义导致测试文件语法错误；已修复断言结构。
- [ ] 修复后 WebUI Checks 通过。
- [ ] 修复后 Chromium Browser Smoke 通过。


### JSR-2B 最近任务列表展示迁移（已验收）

- [x] 新增 `recent-task-view.js`，仅负责最近任务列表 DOM 构建。
- [x] `app.js` 保留协调包装；筛选仍由入口调用既有 `filterRecentTasks` 完成。
- [x] 更新 UI 契约测试，断言迁移后真实模块职责。
- [x] WebUI Checks：运行 `41809117356` 通过（提交 `72cff581`）。
- [x] Chromium Browser Smoke：运行 `41809117453` 通过（提交 `72cff581`）。
- [x] 保持本地历史存储、活动任务引用、移除/清空操作和 generation 保护不变。

### JSR-2C1 任务事件低风险展示 helper（规划）

- [ ] 新增 `task-event-view.js`，迁移 `renderRunStatus` 与 `renderSelectedTaskEvent`。
- [ ] 采用显式 DOM 节点/数据/格式化函数参数，不访问全局 state、全局 document 或 localStorage。
- [ ] 保持 DOM ID、CSS class、data 属性、ARIA 属性和 textContent 写入方式。
- [ ] 补齐无选中事件、未知状态、缺失字段、非法耗时和 Run 状态 tone 的契约测试。
- [ ] WebUI Checks 与 Chromium Browser Smoke 通过。
- [ ] 通过后才评估 JSR-2C2 事件节点列表是否可安全拆分。


### JSR-2C1 任务事件低风险展示 helper（待 CI）

- [x] 新增 `task-event-view.js`，迁移 `renderRunStatus` 与 `renderSelectedTaskEvent`。
- [x] 通过显式 DOM 节点/数据/格式化函数参数，不访问全局 state、全局 document 或 localStorage。
- [x] 保持 DOM ID、CSS class、data 属性、ARIA 属性和 textContent 写入方式。
- [x] 更新 UI 契约测试，断言 app 协调入口和视图模块实际职责。
- [ ] WebUI Checks 与 Chromium Browser Smoke 通过。
- [ ] 通过后才评估 JSR-2C2 事件节点列表是否可安全拆分。


### JSR-2C2 单个任务事件节点构建（已验收）

- [x] 新增 `task-event-node.js`，仅构建单个事件节点 DOM。
- [x] 显式传入事件、选中/展开状态、document 和格式化/状态映射函数。
- [x] toggle 监听、点击委托、状态集合和列表筛选仍由 app.js 管理。
- [x] 增加契约测试，验证模块无全局 state/storage/API/事件监听依赖。
- [ ] WebUI Checks 与 Chromium Browser Smoke 通过。
- [ ] 验收后再评估列表协调器拆分。


### 2026-11-04 最新 UI 样式复核与 JSR-2C2 验收

- [x] 当前 HEAD `b6781f2cae649390f658d43de74e74307fd40710` 的 WebUI Checks #41810819659 通过。
- [x] 当前 HEAD 的 Chromium Browser Smoke #41810819828 通过；截图 Artifact `webui-browser-screenshots`（Artifact ID `13312606496`）已复核。
- [x] 复核 11 个一级页面 × 320/768/1280/1600px 共 44 张页面截图；Browser Smoke 另覆盖 375/600/900px 的横向溢出检查。
- [x] 当前截图未确认新的横向溢出或明显容器破版问题；不因留白观感单独推断固定高度缺陷，本轮无 CSS 代码修改。
- [x] 确认 CI 缺少 CJK 字体，截图中文为方框；中文字宽、换行和截断必须在 macOS/带 CJK 字体环境验收。
- [x] 更新 CSS 静态基线：5,252 行、115 个媒体查询、18 个不同断点值、约 101 个重复选择器组；发现 1 个空的 max-width:900px 媒体规则。重复规则先保留，避免无证据批量合并。
- [x] JSR-2C2 WebUI Checks #41810819659、Chromium Browser Smoke #41810819828 均通过。
- [ ] UIR-3/4 后续如出现明确组件或页面缺陷，再按截图证据分批修复。
- [ ] UIR-5 CSS 级联收敛需在页面样式稳定后单独执行，不与 JS 模块化混合。
- [ ] 中文排版仍需本地 CJK 字体环境实机复核。


### JSR-3A 自选股单项视图迁移（已验收）

- [x] 新增 `web/src/watchlist-item-view.js`，只构建单条自选 DOM 节点。
- [x] 显式传入 document、股票记录、辅助字段展示模型、分组列表和当前分组。
- [x] 新模块不访问全局 state/localStorage、不发请求、不绑定事件。
- [x] 自定义名称输入改用 data 属性，由 `#watchlist-list` 根节点统一委托 change 事件；原有名称持久化确认与错误反馈保持不变。
- [x] 保留原有 `.watchlist-item`、子节点 class、action data 属性、checkbox、ARIA label 和分组 select 语义。
- [x] package check 加入新模块语法检查；更新 UI 契约和市场入口契约，断言真实模块边界。
- [x] WebUI Checks #41813659508（提交 `6570f798`）通过。
- [x] Chromium Browser Smoke #41813659580（提交 `6570f798`）通过。
- [x] 自选页 320/768/1280/1600px 截图已复核；CI 缺少 CJK 字体，中文排版仍需实机复核。
- [ ] JSR-3B：继续评估导入预览/辅助字段格式化的纯函数或 DOM 边界，不迁移整个页面控制器。
- [ ] 自选批量行情 generation、AbortController、成员变化和连接变更失效机制不得拆散。


### JSR-3B 自选股导入预览解析模块（已验收）

- [x] 新增 `watchlist-import-preview.js`，拆出 CSV/Tab/分号解析与预览数据计算。
- [x] 通过显式传入原始文本和当前自选状态，模块不直接访问 localStorage、DOM、全局 state、事件或 API。
- [x] 保持 app.js 管理 storage 读取、预览状态、DOM 表格展示和最终导入写入；预览不等同于持久化成功。
- [x] 新增单元测试覆盖引号字段、BOM、空行、表头、代码规范化、重复/无效/超限和异常存储。
- [x] WebUI Checks #41814352763 通过。
- [x] Chromium Browser Smoke #41814352767 通过，自选导入预览/确认交互通过。
- [ ] JSR-3C：评估预览表格 DOM 构建或 tracking 字段 view model 的进一步拆分。
- [ ] 继续保留批量行情 generation/AbortController、跨页联动和最终存储事务在 app/领域模块的明确所有权内。


### JSR-3C 自选股导入预览 DOM 构建（已验收）

- [x] 新增 `watchlist-import-preview-view.js`，只根据显式传入的 document 和 preview 构建预览节点。
- [x] 保留原 table/thead/tbody/tr/th/td 结构、列顺序、摘要文案和确认按钮禁用规则。
- [x] 单元测试覆盖正常表格、异常存储文本节点、无可导入行，以及单元格按 textContent 写入。
- [x] app.js 继续持有预览 state、根节点挂载、摘要和确认按钮协调；导入解析及最终存储确认事务不变。
- [x] UI 契约测试检查模块依赖边界，不允许视图模块访问 localStorage、全局 DOM 查询、事件或 API。
- [x] WebUI Checks #41816369613 通过。
- [x] Chromium Browser Smoke #41816369953 通过，全部 17 个执行步骤成功。
- [ ] 下一步 JSR-3D 先审查 tracking 字段 ViewModel 的数据来源和格式化依赖，不直接迁移整个 renderWatchlist。


### JSR-3D 自选股 tracking ViewModel（已验收）

- [x] 新增 `web/src/watchlist-tracking-view-model.js`，纯函数输出原 trackingFields 数据结构。
- [x] `app.js` 负责状态组装和 formatter 注入，不再内嵌单条自选 tracking 文案计算。
- [x] 新增单测覆盖批量行情错误/旧快照/缺项/未加载、今日任务/旧任务时间缺失、旧 API、当前任务状态读取中/失败、Run 结果重读/失败及任务/Run/连接/证券不匹配。
- [x] UI 契约测试检查 app 协调边界及 ViewModel 无 DOM/storage/API/事件依赖。
- [x] `web/package.json` check 纳入新模块语法检查。
- [x] WebUI Checks #41821760275 通过。
- [x] Chromium Browser Smoke #41821760065 通过；完整浏览器回归成功。


### JSR-3E 自选股页面协调边界复审（盘点完成）

- [x] 复核 `renderWatchlist` 全部职责及事件入口。
- [x] 核对自选 CRUD、分组、排序、批量事务、导入预览、tracking ViewModel 和 DOM view 的现有模块边界。
- [x] 明确行情 generation、AbortController、请求标的集合、快照成员集合和迟到响应保护必须留在 app 协调层。
- [x] 明确不迁移整段 `renderWatchlist`，不新增页面 Controller。
- [x] 确定唯一值得继续评估的纯函数边界：关键字/分组过滤与排序列表投影；排序算法复用 `watchlist-sort.js`。
- [x] 列表投影特征测试及最小纯函数迁移完成；最终提交 `5438e37` 的 WebUI Checks #41823853071、Chromium Browser Smoke #41823852998 均通过。


### JSR-3E 列表投影 ViewModel（已验收）

- [x] 新增 `watchlist-list-view-model.js`，抽离关键字/分组过滤、排序投影、计数和空态文案。
- [x] 排序复用 `watchlist-sort.js`，不复制排序规则。
- [x] app.js 保留 DOM、state、storage、行情请求生命周期、tracking、事件和跨页联动所有权。
- [x] 新增单测覆盖关键字匹配、分组默认归属/后缀匹配、分组计数、行情缺失排序和空态。
- [x] UI 契约检查新模块纯函数边界。
- [x] WebUI Checks #41823493089 通过。
- [x] Chromium Browser Smoke #41823492859 通过；自选行情快照、Run Flow、研究、数据中心、选股和行情分页生命周期专项均通过。


### JSR-4 设置中心模块边界审查（盘点完成）

- [x] 核对现有 preferences、settings-draft、api settings storage、notification preferences 和告警草稿模块。
- [x] 明确连接配置应用、storage 总路由、工作区导入/导出继续由 app.js 协调。
- [x] 确认首个低风险拆分点为闭合的设置导航增强函数 `setupSettingsNavigation`。
- [x] 确认导入偏好规范化属于纯逻辑，后续优先并入现有 preferences 模块，不新建第二套仓储。
- [ ] JSR-4A：设置导航 DOM 模块拆分及测试。
- [ ] JSR-4B：导入偏好纯校验迁移及测试。
- [ ] JSR-4C：偏好控件 adapter 边界评估；收益不足则保持现状。


### JSR-4A / JSR-4B 设置中心模块拆分（已验收）

- [x] 新增 `settings-navigation.js`，app.js 保留初始化入口；搜索、折叠/展开交互及 DOM 事件委托独立管理。
- [x] 设置导航缺少节点安全退出、重复初始化幂等测试通过。
- [x] Browser Smoke 覆盖十个设置分组、搜索过滤/清空和全部折叠/展开。
- [x] 将 `normalizeImportedPreferences` 迁入现有 `preferences.js`，未新增重复偏好仓储。
- [x] 导入偏好 schema 校验测试覆盖未知字段、非法枚举、展示字段/顺序、精度、单位、日 K 条数和复权方式。
- [x] JSR-4A WebUI Checks #41824691276、Chromium Browser Smoke #41824691228 通过。
- [x] JSR-4B WebUI Checks #41825039555、Chromium Browser Smoke #41825039554 通过。
- [x] JSR-4C：新增 `settings-preferences-view.js`，隔离偏好控件回填/同步；保存、异常恢复和页面刷新仍由 app.js 负责。
- [x] JSR-4C WebUI Checks #41825675059、Chromium Browser Smoke #41825675232 通过。


### JSR-5A 任务事件列表投影 ViewModel（验收中）

- [x] 新增 `task-event-list-view-model.js`，抽离排序、筛选、计数和默认选中项计算。
- [x] 复用既有状态归一化与筛选规则，不复制分类表。
- [x] app.js 保留事件状态、DOM 渲染、toggle 展开集合和跨模块详情刷新。
- [x] 单测覆盖嵌套/平铺事件、排序、计数、筛选、选择优先级、非法筛选和空列表。
- [x] UI contract 验证模块纯计算边界。
- [x] WebUI Checks #41826860829 通过。
- [x] Chromium Browser Smoke #41826860631 通过。


### JSR-5B 任务流程摘要 ViewModel（验收中）

- [x] 新增 `task-flow-summary-view-model.js`，抽离事件数量/最新时间、Run 质量与 Warning 数量计算。
- [x] 保留未加载、无任务、无事件、事件读取异常和旧事件保留语义。
- [x] app.js 保留 DOM 查询和更新，ViewModel 不访问全局 state/DOM/storage/API。
- [x] 新增单测覆盖事件排序、嵌套事件、读取失败、Run 质量和 Warning 数量。
- [x] UI contract 验证模块纯计算边界。
- [x] WebUI Checks #41828190023 通过（最终验收提交 `7faa82c`）。
- [x] Chromium Browser Smoke #41828189983 通过（最终验收提交 `7faa82c`）。


## 2026-11-04 JSR-6A：Run 结果展示 adapter

- [x] 新增 `task-result-view.js`，app.js 仅协调 Run 状态、任务引用和跨页刷新。
- [x] 结构化报告所有章节、质量门禁折叠、缺失值、warnings 与 JSON 展示保持原语义。
- [x] 单元测试：WebUI Checks #41831466097，447/447 通过。
- [x] Chromium Browser Smoke #41831466212 通过，Run Flow 交互与结果恢复专项通过。
- [x] 不修改 API、Go、Provider、数据库、报告归档和 CSS。


### JSR-6B 当前页选股结果 DOM adapter（待 CI）

- [x] 结果表格 DOM 构建迁入 `screening-result-view.js`，筛选/快照/选择/导出/批量事务仍由 app.js 管理。
- [x] 新增 `screening-result-view.test.mjs`，覆盖结果行、非法证券代码、质量原因缺失和空态。
- [x] UI contract 检查 DOM adapter 不访问状态、存储、API 或事件监听。
- [ ] WebUI Checks 全量单测、语法检查、Compose 校验及镜像构建通过。
- [ ] Chromium Browser Smoke 选股交互与全市场分页生命周期通过。


## 2026-11-05 JSR-6B：当前页选股结果 DOM adapter（已验收）

- [x] 结果表格 DOM 构建迁入 `screening-result-view.js`，筛选/快照/选择/导出/批量事务仍由 app.js 管理。
- [x] 新增 `screening-result-view.test.mjs`，覆盖结果行、非法证券代码、质量原因缺失和空态。
- [x] UI contract 检查 DOM adapter 不访问状态、存储、API 或事件监听。
- [x] WebUI Checks #41834018795：451/451 tests、语法检查、Compose 校验和 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #41834018922：响应式布局、跨标签页、自选行情、Run Flow、个股研究、数据中心、选股交互及全市场分页生命周期全部通过。
- [x] 最终修复提交：`98ad08b4bedd53294c7923a4752b38509d86d423`；代码实施提交：`ddf48fde8f314ecc82b1d0bcea2f53d5697b0492`。

## 2026-11-05 JSR-6C：市场行情与个股研究展示层边界复核（无代码迁移）

- [x] 复核 `market-overview.js` 的市场总览展示、接口字段、质量语义和请求生命周期；不拆通用 ViewModel。
- [x] 复核 `market-stocks.js` 的分页、旧快照、请求代际和行 DOM；分页生命周期保留在领域模块。
- [x] 复核 `market-activity.js` 的日期筛选、分页和跨模块日期联动；不迁移闭合业务流程。
- [x] 复核 `stock-research.js` 多面板的标的身份校验、generation、AbortController、格式化与展示边界；不创建 Controller。
- [x] 确认 `chart.js` 已独立负责指标计算与 SVG 构建。
- [x] 本轮无运行时代码变更；未发现收益足以抵消参数耦合与回归风险的拆分点。


## 2026-11-05 JSR-6D：通用区块导航 DOM 交互模块（已验收）

- [x] 设置页和个股研究页共用的区块导航交互迁入 `section-navigation.js`。
- [x] app.js 仅保留模块装配；页面路由、hashchange、全局键盘与移动端导航仍由 app.js 管理。
- [x] 单测覆盖滚动定位、键盘焦点、aria-current、高亮、减少动态效果、目标缺失和 IntersectionObserver。
- [x] UI contract 改为验证新模块行为边界；不再锁定 app.js 内联函数。
- [x] WebUI Checks #41949111706：455/455 tests、语法检查、Compose 校验和 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #41949111694：所有浏览器步骤通过。
- [x] 实施提交 `c6f3ef778aa9e76a01da6dfa1f7da9143a9bb631`；最终契约修正提交 `581f4bddc1d8eaa3eaa2241b4eb571502c1f9ff2`。
- [x] 首轮静态契约失败已修正；最终提交的全量测试和浏览器回归均通过。


## 2026-11-05 JSR-6F：证券搜索结果展示 adapter（已验收）

- [x] 证券搜索结果记录规范化迁入 `stock-search-view.js`。
- [x] 候选项 DOM 构建迁入 adapter，保留名称、代码、交易所、role 和 generation-scoped ID。
- [x] 活动项 aria 状态、activedescendant 和最近项滚动同步迁入 adapter。
- [x] 输入防抖、AbortController、generation、错误处理、键盘索引和最终选股仍由 app.js 管理。
- [x] 新增视图单测与 UI contract；adapter 不访问状态、存储、API、请求或定时器。
- [x] WebUI Checks #41950184865：458/458 tests、语法检查、Compose 校验和 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #41950184912：全部浏览器步骤通过。
- [x] 实施提交 `84d057b5a7e89756baa14098c1d3b1a9ee9efc06`；最终修正提交 `e9829c9157131d7b7318d2c952588f0122a9f063`。
- [x] 首轮测试替身缺少 `removeAttribute` 的问题已修正，最终提交全量通过。


## 2026-11-05 JSR-6G：前端状态所有权与模块边界总盘点（只读审查）

- [x] 盘点 50 个 JS 源文件、app.js 约 5.4k 行和 46 组 import。
- [x] 盘点 app.js 顶层 69 个 state 字段并按应用壳层、行情查询、Task/Run、证券搜索和跨域数据归类。
- [x] 核对现有领域模块的状态闭包、请求生命周期和展示 adapter 边界。
- [x] 确认不整体迁移 app state，不创建 AppStateStore、全局 EventBus 或第二套 Router。
- [x] 本轮无运行时代码变更；后续 review 转向连接代际、请求失效和旧响应回写风险。


## 2026-11-05 JSR-6H：连接配置切换与请求失效一致性审查（只读审查）

- [x] 核对行情连接变更对行情查询、证券搜索、自选行情、市场总览、全市场分页、市场活动、个股研究和数据中心请求的失效覆盖。
- [x] 核对分析连接变更对 Task/Run 上下文、轮询、Run 结果读取和数据中心请求的失效覆盖。
- [x] 核对 API client 调用方 AbortSignal 与请求超时 controller 的合并传递。
- [x] 核对异步响应的 generation、signal、Task/Run 身份与当前输入校验。
- [x] 未发现明确旧连接响应回写问题；本轮无运行时代码变更。


## 2026-11-05 JSR-6I：页面刷新触发与重复请求审查（已验收）

- [x] 核对应用初始化只启动一次首页刷新链路。
- [x] 核对 setView/hashchange 仅在实际页面变化时触发页面进入刷新。
- [x] 核对市场总览、市场活动、全市场分页、个股研究和数据中心的并发/取消策略。
- [x] 修复数据源能力列表缺少 AbortController 的问题；重复刷新会取消旧请求。
- [x] 行情连接变化时主动失效数据源能力请求，清理旧连接结果并恢复按钮。
- [x] 请求 signal、generation、controller 所有权与 finally 收尾契约通过测试。
- [x] WebUI Checks #41951798439：458/458 tests、语法检查和镜像构建通过。
- [x] Chromium Browser Smoke #41951798471：所有浏览器验收步骤通过。
- [x] 代码提交 `b399077ad6d85cdb84981e40b4c44dd5d6797916`；最终测试提交 `e360ed1c3feda57425e74183218731d1f7415e53`。


## 2026-11-05 JSR-6J：页面隐藏与 BFCache 恢复（已验收）

- [x] SPA 页面切换不停止 Task 自动跟踪。
- [x] 浏览器标签页 hidden 时，取消在途 Task/阶段事件请求并清除轮询 timer，保留任务上下文和事件游标。
- [x] visible 恢复时，仅恢复此前因页面生命周期暂停的任务轮询。
- [x] pollTaskSafely 增加 hidden 兜底，防止隐藏状态继续发起请求。
- [x] BFCache persisted pagehide/pageshow 与 visibilitychange 事件去重。
- [x] 生命周期 adapter 测试覆盖事件去重、BFCache 和 listener cleanup。
- [x] 已发起的一次性市场/研究/数据中心请求在 hidden 时完成，仍允许提交有效结果；不做全局 abort 或丢弃。
- [x] WebUI Checks #41952755042：462/462 tests、语法检查和容器构建通过。
- [x] Chromium Browser Smoke #41952755015：所有验收步骤通过。
- [x] 代码提交 `df4f0ebf5ba3b680c6902d01987b98411d9bb189`。


## 2026-11-05 JSR-6K：请求生命周期综合 Review

- [x] 复核页面切换、连接配置变更、hidden/BFCache 三种生命周期的请求失效边界。
- [x] 复核市场总览、全市场分页、市场活动、个股研究、数据中心的 controller/generation owner 与 finally 清理保护。
- [x] 复核 Task 状态与阶段事件共享轮询 controller；旧代际不能推进事件 cursor，恢复后从最后确认游标续读。
- [x] 复核跨标签页连接配置 storage event 进入 applySettings，旧请求失效且未保存草稿保留。
- [x] 修复数据中心主检查缺少主动取消的问题；主检查新增独立 AbortController，连接变更时 abort。
- [x] runHealthCheck 支持外部 AbortSignal，同时保留单项 6 秒超时和 timeout/listener 清理。
- [x] 新增健康检查外部取消及启动前已取消测试；更新 UI contract。
- [x] WebUI Checks #41954110738：464/464 tests、语法检查和 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #41954110757：响应式、跨标签页、Run Flow、个股研究、数据中心、选股和全市场分页等全部步骤通过。
- [x] 代码提交 `385b73364287217f847c7290645326ab3bb94af0`；契约修订提交 `bfe4495f630f36fb6276e5bb4f640359291b65a9`。

验收边界：本轮验证前端请求取消、代际隔离和页面交互，不代表真实 Provider 数据准确性或生产环境联调通过。

## 2026-11-05 UIR-2 第二十九批：交易日历月份导航与星期标题基线归并

- [x] 月份导航按钮最终 38×38px、字号 13px 前移至基础规则，保留 4px 8px 内边距。
- [x] 星期标题最终 11px 字号、650 字重、5px 0 内边距前移至基础规则。
- [x] 删除两组后置重复声明；保留交易日格子在 600px/1100px 断点下的独立布局差异。
- [x] UI contract 改为精确检查基础声明块属性与唯一规则数量。
- [x] WebUI Checks、语法检查、容器构建及 Chromium Browser Smoke 需在该提交 SHA 上验收。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 人工核验交易日历桌面与窄屏实际触控、星期标题对齐和日期格子换行。

## 2026-11-05 UIR-2 第三十批：交易日历日期格子桌面基线与窄屏覆盖归并

- [x] 日期格子桌面基线统一为最小高度 56px、内边距 6px 2px、间距 5px。
- [x] 状态辅助文字桌面基线统一为 11px、1.25 行高、居中及长文本换行。
- [x] 删除被覆盖的早期 600px 规则（42px/8px）和后置桌面重复声明。
- [x] 保留 600px 以下 50px 日期格子、10px 辅助文字的窄屏覆盖。
- [x] UI contract 锁定基础规则属性、规则数量和窄屏最终值。
- [x] WebUI Checks、语法检查、容器构建及 Chromium Browser Smoke 需在该提交 SHA 上验收。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 人工核验 320/375/600/768/1280px 下日期格子可读性、月份行数变化和状态说明换行。


## 2026-11-05 UIR-2 第三十一批：交易日历布局复核与减少动态效果规则去重

- [x] 复核交易日历 DOM 结构、月份导航、日期范围控件、星期标题和七列日期网格。
- [x] 确认 1200px 以下市场活动面板改为单列；600px 以下日期控件两列排列、查询按钮独占一行。
- [x] 确认日期状态说明允许长文本换行，窄屏日期格子保留 50px 最小高度；本轮无证据支持进一步调整尺寸。
- [x] 盘点全站 147 处 !important，区分可访问性/隐藏状态/语义颜色与历史可读性覆盖；不进行机械批量删除。
- [x] 删除两份重复的全局 prefers-reduced-motion 通用规则，保留唯一权威规则和导航专用规则。
- [x] UI contract 增加全局减少动态效果规则唯一性断言。
- [x] WebUI Checks、语法检查、容器构建及 Chromium Browser Smoke 需在本批最终提交 SHA 上验收。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 人工核验 320/375/600/768/900/1280/1600px 交易日历与全站中文排版；CI 缺少 CJK 字体不能替代实机验收。
- [x] 历史可读性字号覆盖已由第三十三至第五十九批按组件逐步迁移；最终剩余 6 处 `!important` 仅承担全局隐藏与 reduced-motion 无障碍职责，WebUI Checks #42207380891、Chromium Browser Smoke #42207380849 通过。


## 2026-11-05 UIR-2 第三十二批：设置中心状态提示级联修复

- [x] 复核设置中心状态提示在本地偏好、连接检查、浏览器数据导入导出等位置的使用。
- [x] 移除 .settings-inline-status 基础规则及 success/warning 修饰规则中不必要的 !important。
- [x] 恢复浏览器数据面板状态提示 margin: 0 的组件覆盖能力。
- [x] 恢复浏览器数据面板错误状态使用 danger 语义色的覆盖能力。
- [x] UI contract 锁定基础状态提示声明无 !important，以及面板 margin/错误颜色覆盖声明。
- [x] WebUI Checks、语法检查、容器构建及 Chromium Browser Smoke 需在本批最终提交 SHA 上验收。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [ ] 人工核验设置中心连接检查、导入导出反馈在深色/浅色主题及窄屏下的间距和状态颜色。



## 2026-11-05 UIR-2 第三十三批：Run Flow 事件字号级联收敛

- [x] 将事件标题、时间、状态图标、正文和辅助信息的通用可读字号归并到组件基础规则。
- [x] 删除全局可读性区段中对应的 6 条 `!important` 字号覆盖。
- [x] Run Flow 标题 14px、时间/消息 12px、辅助信息 11px 由组件级联覆盖，不再依赖局部 `!important`。
- [x] 保留 600px 以下辅助信息 11px 的布局与字号行为。
- [x] UI contract 增加通用基础字号、Run Flow 桌面/窄屏覆盖及无 `!important` 断言。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：Run Flow 事件节点在 320/375/600/768/900/1280/1600px 下的标题层级、辅助信息换行与节点布局。



## 2026-11-05 UIR-2 第三十四批：分析结果与诊断文字字号级联收敛

- [x] 将任务结果说明、指标说明、信号卡片、警告、原始 JSON 和结构化结果文字字号迁移到组件基础规则。
- [x] 消除 `analysis-result-fields dt` 两条全局强制字号声明的冲突，统一为 12px。
- [x] 保留结果操作按钮 11px 紧凑字号，删除全局及浅色主题 13px 强制覆盖。
- [x] 保留浅色主题字段标签颜色、原始 JSON 配色和行高。
- [x] UI contract 锁定组件基础字号、无 `!important` 及操作按钮紧凑字号。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：结果卡片、警告、JSON 与操作按钮在 320/375/600/768/900/1280/1600px 下的层级和换行。


## 2026-11-05 UIR-2 第三十五批：最近分析与自选股字号级联收敛

- [x] 最近分析标题、辅助信息和状态字号统一为 12px，迁移至组件基础规则。
- [x] 自选股面板说明、别名标签、操作按钮和反馈文字统一为 13px；行情辅助信息为 12px。
- [x] 删除全局可读性区段对应的 8 条 `!important` 字号覆盖。
- [x] 保留最近分析 800px 单列布局、自选股卡片布局、操作按钮触控高度及深浅主题颜色/反馈语义。
- [x] UI contract 锁定 8 组组件基础字号及无 `!important`。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：最近分析、自选股卡片及操作区在 320/375/600/768/900/1280/1600px 下的字号、换行、点击区域和深浅主题表现。


## 2026-11-05 UIR-2 第三十六批：个股补充资料字号级联收敛

- [x] 个股补充资料说明、按钮、反馈、错误详情及字段标签/字段值迁移为组件基础字号 13px。
- [x] 上下文、卡片来源信息、质量标识和原因说明迁移为组件基础字号 12px。
- [x] 删除全局可读性区段对应的 10 条 `!important` 字号覆盖。
- [x] 保留反馈警告/错误颜色、质量状态语义、800px 单列断点和 600px 字段网格规则。
- [x] UI contract 锁定 10 组组件基础字号及响应式布局规则。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：个股补充资料卡片在 320/375/600/768/900/1280/1600px 下的字号、字段换行、反馈状态及深浅主题表现。

- [x] 回读修正 `.supplemental-feedback` 基础字号为 13px，避免删除全局覆盖后回退至 11px。


## 2026-11-05 UIR-2 第三十七批：图表 HTML / SVG 文字字号级联收敛

- [x] 确认图例、摘要、空态、底部说明和视图切换按钮为 HTML 内容；轴标签、成交量缺失提示由 chart.js 创建为 SVG 文本节点，均通过 CSS class 控制字号。
- [x] 7 组图表字号迁移到组件基础规则：图例/摘要辅助文字/轴标签/底部说明/成交量缺失提示 12px，空态/视图切换按钮 13px。
- [x] 删除全局可读性区段对应的 7 条 !important 字号覆盖。
- [x] 保留浅色主题 SVG 填充色、视图按钮交互态、800px 操作区排列和 600px 双按钮等宽布局。
- [x] UI contract 锁定 7 组基础字号、无 !important 及主题/响应式规则。
- [x] 最终修正提交 `a373fe1eea4af5446655c347acbc48cfccdcabc8` 的 WebUI Checks #41985693033：UI contract、JS 语法检查、Compose 校验和 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #41985692894 全部步骤通过，包含响应式布局、跨标签页、Run Flow、个股研究、数据中心探测、选股和全市场分页。
- [ ] 人工核验 macOS 中文字体环境下 320/375/600/768/900/1280/1600px 的折线图、日 K、RSI、成交量提示、空态和深浅主题 SVG 文字实际渲染。


## 2026-11-05 UIR-2 CI 契约校正

- [x] 删除被后续组件规则完全覆盖的 Run Flow 旧 small 声明，保留当前 11px 组件字号及移动端规则。
- [x] 日历移动端尺寸断言精确匹配 700px 响应式声明，修正子选择器前缀误匹配。
- [x] 设置浏览器数据面板状态断言匹配真实的组合选择器声明，不再要求其作为独立选择器存在。
- [x] 修正提交 `a373fe1eea4af5446655c347acbc48cfccdcabc8` 的 WebUI Checks #41985693033、Chromium Browser Smoke #41985692894 均通过。

## 2026-11-05 UIR-2 第三十八批：侧栏品牌与辅助文字字号级联收敛

- [x] 品牌说明、导航分组标签、服务状态主/次文字和侧栏底部说明迁移至组件基础字号。
- [x] 删除 5 条全局 `!important` 字号覆盖及浅色主题 1 条重复字号覆盖。
- [x] 保留字距、字重、主题颜色及 900px/600px 侧栏显隐行为。
- [x] UI contract 锁定五组组件基础字号、浅色主题颜色与响应式显隐。
- [x] 定位首次 WebUI Checks 唯一失败：485 项中 484 项通过，错误断言将保留的组合选择器误判为独立覆盖；已修正契约断言。
- [x] 在修正后的最终提交 SHA 上重新运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：侧栏在 320/375/600/768/900/1280/1600px 下的品牌说明、分组标签、服务状态文字与底部说明。

## 2026-11-05 UIR-2 第三十九批：表格与页面辅助信息字号级联收敛

- [x] 表格元信息、质量状态标记、表格底部说明、页面底部说明和柔和徽标迁移至组件基础字号。
- [x] 删除对应 5 条全局 `!important` 字号覆盖，保留状态颜色、浅色主题语义色和移动端排列。
- [x] UI contract 锁定五组组件字号及移动端/浅色主题规则。
- [x] 定位并修正两项历史 UI contract：旧断言仍要求 `.panel-muted` 与 `.settings-feedback` 保留 `!important`，现已改为验证组件基础字号。
- [x] 在修正后的最终提交 SHA 上重新运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：表格横向滚动、质量标记和底部辅助信息在多分辨率下的实际可读性。

## 2026-11-05 UIR-2 第四十批：任务空态、标识与边界说明字号收敛

- [x] 任务空态、任务标识、任务错误、操作辅助文字、服务边界、空态行和提示文字迁移至组件基础字号。
- [x] 删除 11 条重复 `!important` 字号覆盖；保留主题语义色、ID 溢出省略和布局。
- [x] 保留 Run Flow `.task-facts` 的紧凑标签和值字号，不将其强行统一。
- [x] UI contract 锁定基础字号、错误/警示颜色及 Run Flow 紧凑字号边界。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：任务空态、任务详情、服务边界说明和表单提示在多分辨率下的实际可读性。

## 2026-11-05 UIR-2 第四十一批：最近分析与结果操作字号收敛

- [x] 最近分析搜索标签、反馈、移除操作和分析结果标题操作按钮迁移至组件基础字号。
- [x] 删除 4 条全局 `!important` 字号覆盖；保留输入继承、错误语义色和键盘焦点。
- [x] 保留 600px 下工具区纵向排列及操作按钮紧凑内边距。
- [x] UI contract 锁定基础字号、语义反馈、焦点和移动端布局。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：最近分析搜索/反馈、移除操作和分析结果标题按钮在多分辨率下的实际可读性。

## 2026-11-05 UIR-2 第四十二批：Run Flow 事件字号优先级收敛

- [x] Run Flow 事件标题、事件区标题与辅助文字移除 3 处冗余 `!important`，字号保持 13px/14px/11px。
- [x] 保留成功、失败、运行中、等待等状态语义色。
- [x] 保留窄屏事件标题布局和事件区滚动行为。
- [x] UI contract 锁定字号、优先级和状态颜色。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：Run Flow 事件列表、状态标签和窄屏布局。


## 2026-11-05 UIR-2 第四十三批：Provider 数据源卡片字号收敛

- [x] 数据源摘要、版本、名称、辅助说明和启停状态字号迁回组件基础规则。
- [x] 删除 5 处重复字号 `!important`，保留省略和单行布局。
- [x] 保留浅色主题启用/停用语义颜色。
- [x] 新增 UI contract 锁定字号和状态颜色。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：Provider 卡片及窄屏布局。


## 2026-11-05 UIR-2 第四十四批：行情质量标记与指标辅助文字字号收敛

- [x] 质量标记、指标标签和指标辅助文字字号迁回组件基础规则，统一为 12px。
- [x] 删除三条重复字号 `!important`，移除一条重复的面板标题字号覆盖。
- [x] 保留正常/降级/过期/无效质量状态语义颜色及指标卡片窄屏布局。
- [x] 新增 UI contract 锁定基础字号、无强制优先级及状态颜色。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：行情质量标记和指标卡片在多分辨率下的可读性。


## 2026-11-05 UIR-2 第四十五批：页面眉题与辅助提示字号收敛

- [x] 页面眉题、面板辅助文字、查询提示、安全提示和设置反馈字号统一迁回组件基础规则（12px）。
- [x] 删除 5 条重复字号 `!important`。
- [x] 保留设置错误反馈及安全提示语义颜色、浅色主题错误色和查询提示响应式缩进。
- [x] 新增 UI contract 锁定字号、状态颜色和响应式行为。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：设置、安全提示及页面辅助信息在多分辨率下的可读性。


## 2026-11-05 UIR-2 第四十六批：页面更新时间与面板眉题字号收敛

- [x] 页面更新时间及其强调值从 10px 提升并固定为 12px，迁回组件基础规则。
- [x] 面板眉题字号迁回组件基础规则，沿用 13px 次级文字 token。
- [x] 删除 3 条全局字号 `!important` 覆盖；保留浅色主题文字颜色及 640px 以下更新时间换行行为。
- [x] UI contract 锁定组件基础字号、无强制优先级、主题颜色和窄屏换行。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JS 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：更新时间及面板眉题在深浅主题和多分辨率下的可读性。


第四十六批 contract 正则转义校正：首次提交中的新增断言多转义了一层反斜杠，已修正为正常 JavaScript 正则表达式；不涉及样式或运行时代码变化，需以修正提交 SHA 重新执行 CI。


## 2026-11-05 UIR-2 第四十七批：表单字段标签字号收敛

- [x] 将基础 `.field` 标签字号从 10px 调整为 12px，保持输入控件自身字号 token 不变。
- [x] 删除全局可读性规则中 `.field` 的重复字号 `!important`，保留字段子标签行高和浅色主题文字颜色。
- [x] 新增 UI contract 锁定字段基础字号、子标签行高及浅色主题颜色。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JavaScript 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] 执行 Chromium Browser Smoke，并检查设置表单、筛选表单在 320/375/600/768/900/1280/1600px 下的标签换行与输入布局。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）


## 2026-11-05 UIR-2 第四十八批：表格字号级联收敛

- [x] 将基础表头字号调整为 11px、表格单元格字号调整为 12px，并将表头纵向内边距与单元格行高归并至基础规则。
- [x] 删除全局 th / td 字号 !important 覆盖，避免所有表格被无差别强制放大。
- [x] 保留主数据表格 .table-scroll 表头 12px、单元格 13px 的可读性层级，改为组件范围内普通级联规则。
- [x] 保留自选股导入预览 12px 字号、窄屏表格内边距、横向滚动及深浅主题颜色。
- [x] 新增 UI contract 锁定基础字号、主表格字号、导入预览覆盖与窄屏行为。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JavaScript 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：行情表格、分析结果表格、数据中心表格和自选股导入预览在 320/375/600/768/900/1280/1600px 下的可读性与横向滚动。


## 2026-11-05 UIR-2 第四十九批：表格 nowrap 规则去重

- [x] 确认共享 `table` 基础规则已设置 `white-space: nowrap`，该属性由表格单元格继承。
- [x] 删除行情总览表格与研究列表表格中重复的 `th` / `td` nowrap 声明。
- [x] 保留行情总览与市场活动表格的单元格垂直对齐规则，不影响滚动容器和窄屏内边距。
- [x] 新增 UI contract 锁定共享 nowrap 基线及组件垂直对齐规则。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JavaScript 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] 执行 Chromium Browser Smoke，重点核验行情总览、研究列表及市场活动表格在 320/375/600/768/900/1280/1600px 下的横向滚动、长文本和列对齐。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）


## 2026-11-05 UIR-2 第五十批：表格横向滚动体验统一

- [x] 在共享 `.table-scroll` 增加 `overscroll-behavior-x: contain`，避免横向滚动链传递到页面或外层容器。
- [x] 在共享 `.table-scroll` 启用 `-webkit-overflow-scrolling: touch`，统一移动端惯性滚动体验。
- [x] 删除市场活动表格重复的触控惯性滚动声明；保留其 `overscroll-behavior: contain`，继续隔离横纵向滚动链。
- [x] 新增 UI contract 锁定共享滚动行为及市场活动容器的额外隔离规则。
- [x] 在本批最终提交 SHA 上运行 WebUI Checks、JavaScript 语法检查、Compose 校验和 Nginx 镜像构建。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）
- [x] Chromium Browser Smoke #41996193945：320/375/600/768/900/1280/1600px 七个视口均通过页面 overflow 检查；全市场分页生命周期及其他交互专项通过。
- [ ] 在真实 iOS Safari / 触屏设备检查行情总览、全市场列表、研究列表、数据中心结果表格的横向滚动与页面纵向滚动是否互不干扰。


## 2026-11-05 UIR-2 第五十批 CI 断言修正

- [x] 根据 WebUI Checks 首轮结果定位 2 处 UI contract 失败：旧市场活动断言仍要求组件独立声明触控滚动；新断言错误地读取 `.market-activity-table` 的首个规则块。
- [x] 将旧断言改为验证共享 `.table-scroll` 触控滚动基线；将市场活动附加隔离规则改为精确 CSS 规则匹配。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [x] 复核 Chromium Browser Smoke 结果；当前提交的首轮浏览器验收仍在运行。 （最终累计验收：WebUI Checks #42207380891、Chromium Browser Smoke #42207380849，代码验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）


## 2026-11-05 UIR-2 第五十一批：表格父级宽度约束审查

- [x] 复核 `.main-area`、`.view`、`.panel` 的 `min-width: 0` 约束，页面内容宽度按可用空间收缩。
- [x] 确认全市场行情表格 `980px` 与行情总览表格 `500px` 的最小宽度均由局部滚动容器承载，不向页面根节点扩张。
- [x] 确认研究列表沿用共享 `.table-scroll`，数据中心结果卡片设置 `min-width: 0`，900px 以下结果区切换单列。
- [x] 没有发现需要追加父级 `min-width: 0` 或全局 `overflow-x: hidden` 的证据；避免用裁切掩盖真实溢出。
- [x] 新增 UI contract 锁定页面收缩约束、宽表格局部滚动及数据中心窄屏单列规则。
- [x] Chromium Browser Smoke #41996193945 的 320/375/600/768/900/1280/1600px 七个视口均通过页面 overflow、导航、焦点、控制台、网络及 Run Flow 布局检查。
- [ ] 仍需在真实 iOS Safari / 触屏设备确认横向滚动手势与页面纵向滚动体验；CI Chromium 不替代设备验收。


## 2026-11-05 UIR-2 第五十二批：全市场分页操作窄屏换行

- [x] 审查页面级固定宽度、表格外滚动区域及窄屏工具栏；确认最近分析工具栏在 600px 以下已纵向堆叠，自选分组、数据探测、筛选工具均采用可换行布局。
- [x] 发现全市场行情分页栏及其按钮组缺少 `flex-wrap`，在窄面板或浏览器放大时可能挤压页码状态或导致局部横向溢出。
- [x] 为分页栏与按钮组增加独立换行能力，不改变桌面端对齐方式、按钮顺序和分页交互。
- [x] 新增 UI contract 锁定分页容器和按钮组换行规则。
- [x] 上一批 Chromium Browser Smoke #41996731043 已通过；本批修改已由最终累计 WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在 HEAD `b6da380e` 覆盖验收。


## 2026-11-05 UIR-2 第五十三批：本地告警草稿长文本边界

- [x] 复核市场总览排行按钮组、自选股工具栏、研究记录/报告操作区；现有 `flex-wrap` 与窄屏单列规则已覆盖，无需重复添加样式。
- [x] 修复本地告警草稿卡片的 Flex 内容子项最小宽度约束，并允许草稿名称、股票标识和时间等文本在任意字符边界换行；避免最长 80 字符的草稿名称撑开卡片。
- [x] 保留桌面端卡片与操作按钮布局，以及 640px 以下卡片纵向布局。
- [x] 新增 UI contract，覆盖 CSS 文本边界、动态渲染结构和名称长度上限。


## 2026-11-05 UIR-2 第五十四批：弹窗、Run Flow 与长内容滚动边界

- [x] 复核设置弹窗在视口高度受限时的最大高度与内部纵向滚动，保留窄屏操作区换行。
- [x] 复核 Run Flow 对话框视口内固定定位、外层溢出裁切与内容面板独立纵向滚动，避免滚动链传递到页面。
- [x] 复核事件正文、诊断信息和原始结果对长文本的换行约束；原始结果保留 320px 最大高度和局部滚动。
- [x] 复核折线图 SVG 按容器宽度缩放；图表不额外增加横向滚动，避免破坏图表交互。
- [x] 未发现需要新增 CSS 修复的确定性缺陷；新增 UI contract 锁定弹窗、Run Flow、原始结果和图表边界。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：真实 iOS Safari / 触屏设备验收。


## 2026-11-05 UIR-2 第五十五批：窄屏 Run Flow 工作区高度分配

- [x] 复核最终级联规则，而非只检查早期 `.run-flow-dialog` 基础规则；确认 900px 以下原有事件栏 `max-height:42dvh/46dvh` 与结果栏 `min-height:38dvh` 会叠加占用有限视口高度。
- [x] 在 900px 以下将 Run Flow 工作区改为两行弹性网格，按 1:1.2 分配剩余高度；事件栏和结果栏各自滚动，取消互相冲突的固定视口高度上下限。
- [x] 为浏览器数据导入预览弹窗增加视口高度上限和内部纵向滚动，避免较长导入摘要在矮屏设备上超出可视区域。
- [x] 保留桌面双栏布局、600px 以下任务信息布局及独立滚动行为。
- [x] 新增 UI contract，锁定最终级联中的窄屏网格行分配和导入弹窗滚动约束。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：真实 iOS Safari / 触屏设备验收。

## 2026-11-05 UIR-2 第五十六批：设置中心窄屏分组导航布局

- [x] 复核设置中心 10 个分组导航的基础布局与窄屏最终级联。
- [x] 确认 600px 以下已有双列 `grid-template-columns`，但导航容器仍继承基础 `display:flex`，该网格声明实际不生效，导致分组导航仍纵向占用整列高度。
- [x] 在 600px 以下明确切换为 CSS Grid 双列布局；桌面端和 900px 以下平板端仍保留纵向导航。
- [x] 新增 UI contract，锁定移动端导航布局模式及 10 个设置分组的导航入口。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：真实 iOS Safari / 触屏设备验收。

## 2026-11-05 UIR-2 第五十七批：技术指标图例窄屏换行

- [x] 复核日 K 主图收盘线/K 线切换、均线叠加控件及技术指标 SVG 的最终响应式规则；主图控制区已有容器换行与 600px 以下全宽布局，SVG 按容器宽度缩放。
- [x] 确认技术指标图例 `.technical-chart-legend` 虽采用 Flex 布局，但缺少 `flex-wrap`；当前 DIF、DEA、柱体三项可容纳，后续增加图例时可能挤压 320px 窄屏图表面板。
- [x] 为技术指标图例增加换行能力，保持桌面端右对齐、项目顺序和颜色语义不变。
- [x] 新增 UI contract，锁定图例换行、图表面板 `min-width: 0` 及 SVG 自适应宽度。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：图表触控、缩放及真实 iOS Safari 手势仍需设备验收。

## 2026-11-05 UIR-2 第五十八批：个股研究图表锚点回归保护

- [x] 扩大复核图表键盘焦点、SVG 原生标题提示、移动均线控件、K 线切换和研究分区导航。
- [x] 确认研究分区导航采用 sticky 定位；日 K、技术指标、历史日 K 已被既有统一规则覆盖，三个目标均使用 `scroll-margin-top: 82px`，与研究详情锚点保持一致。
- [x] 本批不重复增加 CSS，避免重复规则；新增 UI contract 锁定三个图表目标、研究详情目标的统一偏移以及对应导航入口。
- [x] 复核图表交互现状：收盘线命中点和 K 线节点已有键盘焦点与原生 SVG title；暂未发现可证明需要替换现有交互实现的缺陷。
- [x] 修正首轮 contract 测试的模板字符串语法问题；最终累计 WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在 HEAD `b6da380e` 通过。
- [ ] 实际吸顶遮挡、触屏手势和 iOS Safari 仍需设备验收。

## 2026-11-05 UIR-2 第五十九批：自选股导入 CSV 引号校验

- [x] 审查自选股 CSV / Tab / 分号导入解析和逐行预览。
- [x] 发现可复现问题：CSV 名称字段存在未闭合双引号时，解析器仍会接受被截断的名称，预览误标为可导入。
- [x] 解析器现在显式返回行格式有效性；未闭合引号的行标记为无效，不进入 accepted 列表，其他合法行仍可继续预览。
- [x] 新增回归测试覆盖未闭合名称引号和同文件后续合法行；原有带引号分隔符、Tab、分号、重复、无效代码和容量上限测试保留。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 在累计验收 HEAD `b6da380eb29955c321b1d42b4e7dfb843f162fe9` 通过。
- [ ] 人工验收仍待完成：真实文件编码与 Excel 导出/导入仍需桌面浏览器人工验收。


## 2026-11-05 P0 跨模块本地状态一致性审查

- [x] 设置/主题/连接配置、通知偏好、告警草稿、研究笔记和报告归档的跨标签页同步与冲突保护已检查；现有浏览器专项覆盖远端更新、删除、清空、未保存草稿保留和过期快照拒绝。
- [x] 修复告警草稿底层归一化漏检：单股规则缺少股票代码、价格阈值小于等于 0 时，底层写入和读取此前可能接受无效规则；现在统一执行表单领域校验。
- [x] 新增回归测试：无效规则不能写入，也不能从旧存储读取为有效；自选股范围空代码与负涨跌幅阈值保持合法。
- [x] 上一提交 `ad1e4c54f8f3fc379314893aed085368a9d727c8` 的 WebUI Checks #42005694513、Chromium Browser Smoke #42005694544 均成功。
- [x] 首轮提交 `615a2d36565dda7329c4033585d5607947645ed9` 的 Chromium Browser Smoke 成功；WebUI Checks 因新增测试循环复用存储实例而失败（502 项中 501 项通过），已定位并修正测试隔离，等待新提交 CI；真实跨设备同步仍不属于浏览器本地存储能力。


## 2026-11-06 W1 报告与笔记关联验收

- [x] 报告归档允许 1～100 只标的，101 只拒绝；原有单份/总容量和报告数量限制保持不变。
- [x] 多标的报告创建研究笔记时保留全部证券代码；笔记卡片、编辑回填、全文检索和股票筛选覆盖所有关联标的。
- [x] 旧版仅含 `symbol` 的研究笔记可读取并归一化为单元素 `symbols`，不丢失主标的。
- [x] 报告打开任务使用报告保存的分析服务地址和 Task ID，不依赖本地最近任务列表是否保留该记录。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；单测覆盖 100/101 标的边界、旧笔记兼容；Browser Smoke 覆盖报告/任务关联操作。

## 2026-11-05 P0 研究报告归档边界审查

- [x] 检查报告数量与容量上限、Run 结构、重复归档、过滤、Markdown 下载及删除。
- [x] 归档 ID、Run ID、分析服务地址增加长度约束；异常数据在写入和读取时均拒绝，原始存储不被覆盖。
- [x] 新增超长字段回归测试。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；报告归档边界由 `research-reports.test.mjs` 覆盖。


## 2026-11-05 P0 研究报告与笔记跨模块状态切换

- [x] 复核报告归档创建笔记、笔记编辑冲突、报告删除和跨标签页刷新之间的状态边界。
- [x] 发现从报告创建笔记时只清空了编辑 ID，没有清空编辑快照与冲突操作区；冲突中的旧笔记草稿会把旧操作按钮带入新笔记表单。
- [x] 创建报告关联笔记时同步清空编辑快照并隐藏冲突操作区；不改变报告与笔记的独立存储模型。
- [x] 扩展 Chromium 跨标签页专项：覆盖冲突状态切换到报告建笔记、股票/Task/Run 关联继承，以及删除报告后独立笔记仍保留。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；`research-records-cross-tab-browser.mjs` 覆盖跨标签页状态切换；真实多设备同步仍不属于浏览器本地存储能力。


## 2026-11-05 P0 本地告警草稿字段边界

- [x] 本地告警草稿的启用状态必须为布尔值；不再把字符串、null 等异常值静默转换为停用状态。
- [x] 为草稿 ID 设置 160 字符上限，为创建/更新时间设置 64 字符上限；读取和写入共用同一归一化边界。
- [x] 增加异常字段写入拒绝、历史异常数据读取拒绝、原始存储不被覆盖的回归测试。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；`local-alert-drafts.test.mjs` 覆盖本地草稿边界。服务端告警规则和投递能力仍未接入，本地草稿不代表已启用监控。


## 2026-11-05 P0 通知偏好事件集合完整性

- [x] 通知事件只接受当前定义的四类事件；事件列表不得包含重复项，也不得超过支持集合大小。
- [x] 不再在读取时静默去重异常历史偏好；异常存储标记为无效并保留原始内容，阻止覆盖。
- [x] 增加重复事件、超长事件列表的写入拒绝与历史存储保护测试。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；通知偏好单测及跨标签页专项均通过。
- [x] 通知偏好保存文案明确限定为本地草稿；通知中心仍将接口未接入与服务端空结果分开，告警规则草稿仍明确不执行监控或真实发送。


## 2026-11-05 P0 本地告警编辑器未保存状态保护

- [x] 复核告警草稿编辑、启停、删除、跨标签页更新与编辑对象切换。
- [x] 发现编辑规则 A 后直接点击规则 B 的“编辑”，会静默覆盖 A 的未保存表单；编辑中点击“新建规则”也会静默退出当前编辑。
- [x] 增加编辑器字段快照；切换编辑对象或从编辑模式进入新建模式前，先确认是否放弃未保存修改。取消确认时保留原表单。
- [x] 扩展 Chromium 双标签页专项，覆盖切换编辑对象与进入新建模式的确认接受/取消路径。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；告警编辑器接受/取消路径由 `alerts-notifications-cross-tab-browser.mjs` 覆盖。
- [x] 启停和删除仍以操作时重新读取的最新本地列表为基础；跨标签页编辑冲突仍由规则快照阻止过期覆盖。

## 2026-11-05 P0 本地告警草稿存储故障边界

- [x] 补齐浏览器存储 API 异常测试：读取抛出 SecurityError 时标记为不可读取；写入抛出 QuotaExceededError 时明确返回失败，不报告保存成功。
- [x] 验证存储故障与数据格式损坏保持不同结果语义；不尝试清空或覆盖用户原始数据。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；存储 API 异常边界由单测覆盖，相关跨标签页专项通过。

## 2026-11-05 P0 研究记录存储 API 故障验证

- [x] 复核笔记/报告模块的跨标签页事件路由、列表重绘、编辑快照冲突保护、远端删除防复活与报告删除不级联笔记；现有代码和 Chromium 专项已覆盖这些行为。
- [x] 补齐研究笔记与报告归档的存储 API 故障单测：读取抛出 SecurityError 时标记不可读取；写入抛出 QuotaExceededError 时返回 unavailable，不报告保存成功。
- [x] 明确历史“实施前现状核验”仅描述开发前基线；当前实现已接入 storage 事件和 render 刷新，避免规划文档被误读为未完成。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；研究笔记/报告存储 API 故障由对应单测覆盖，跨标签页专项通过。
- [ ] localStorage 读—改—写仍非事务；快照比较不能消除最后比较与写入之间的并发竞态。


## 2026-11-05 P0 研究记录字段长度与静默截断边界

- [x] 笔记 ID 增加 160 字符上限；创建/更新时间增加 64 字符上限；报告归档创建时间增加 64 字符上限，读写共用相同校验。
- [x] 从报告创建笔记时不再静默截断股票代码和 Task ID；超长关联字段交由笔记归一化统一拒绝，避免研究关联被悄悄改写。
- [x] 保留历史时间字符串兼容，不强制 ISO 日期格式；新增超长字段拒绝和历史格式保留测试。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；研究记录字段长度和静默截断边界由 `research-notes.test.mjs`、`research-reports.test.mjs` 覆盖。


## 2026-11-05 P0 研究报告 JSON 深层序列化完整性

- [x] 报告结果仅接受 JSON 原生数据结构：有限数字、字符串、布尔、null、稠密数组和普通对象；拒绝 undefined、函数、Symbol、BigInt、非有限数字、Date/类实例、访问器、toJSON 改写、稀疏数组及循环引用。
- [x] 允许对象图中重复引用同一普通对象；重复引用经 JSON 编码后会成为独立副本，不视为循环引用。
- [x] 保存入口在克隆前验证，避免 JSON.stringify 静默丢字段或改写值；本地归档读写入口复用相同校验。
- [x] 保持结果深层业务字段可选：报告渲染器已有“未报告/格式无效”处理，不以臆测的完整 schema 拒绝服务端新增字段。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；深层 JSON 序列化约束由 `research-reports.test.mjs` 覆盖。

## 2026-11-05 Web 静态结构拆分评估

- [x] JavaScript JSR-6 结构性拆分完成；app.js 保留 Composition Root 与跨域状态/请求协调职责，不以行数为目标继续拆分。
- [x] HTML 入口审查：web/index.html 约 149 KB、1188 行，包含约 40 个页面/面板 section，无 HTML template、无内嵌业务脚本，使用两个外部 ES Module。当前主要是静态页面骨架，拆分会引入模板装配/构建机制，暂不拆分。
- [x] CSS web/styles.css 当前约 5,110 行；移除全局可读性覆盖区 10 处无必要的 !important，依赖后置同级规则自然覆盖；剩余 22 处 !important 保留给隐藏状态、语义颜色、减少动态效果等确有优先级需求的场景。


## 2026-11-05 CSS 全局可读性覆盖优先级清理

- [x] 审查全局可读性覆盖区的 10 处 `!important`：对应选择器均为后置同级规则，或已有同级后置字号声明，不需要强制优先级。
- [x] 移除上述 10 处无必要的 `!important`，保留既有字号值和规则顺序；未触碰隐藏状态、语义涨跌颜色、减少动态效果和局部组件状态规则。
- [x] 当前样式表剩余 22 处 `!important`，后续继续按具体级联冲突逐项审查，不以归零为目标。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；浏览器工作流执行 PostCSS CSS 结构审查、CSSOM 基线及完整 Browser Smoke。


## 2026-11-05 CSS 清理后的契约测试同步

- [x] WebUI Checks 发现 2 条 UI 契约测试仍要求全局字号覆盖必须带 `!important`；这与本轮移除冗余优先级后的实际级联规则不一致。
- [x] 更新契约断言：继续验证字号语义 token 与目标值，但不再把 `!important` 当作实现要求。
- [x] 本次 Actions 的 511 项测试中 509 项通过、2 项为上述过时断言；修正测试后重新运行完整 CI。
- [x] WebUI Checks #42207380891 与 Chromium Browser Smoke #42207380849 均通过（验收代码基线 `b6da380eb29955c321b1d42b4e7dfb843f162fe9`）；UI 契约单测、PostCSS CSS 结构审查与完整 Browser Smoke 均通过。


## 2026-11-05 CSS 拆分可行性与优先级复核

- [x] 当前 `web/styles.css` 为 5,110 行，扫描到 113 个媒体查询块；断点覆盖 380/420/480/600/640/700/720/760/800/850/900/1000/1050/1100/1200/1500px 等多个范围，且部分页面断点规则分散在页面样式后段。
- [x] 静态文本扫描显示大量选择器在多处重复出现（初步统计 252 个重复选择器键）；这主要包含响应式覆写、主题覆写和组件状态增强，不能直接视为重复代码或合并目标。
- [x] 复核剩余 22 个 `!important`：全局 `[hidden]` 与业务局部 hidden 规则用于抵抗组件 display 声明；涨跌/市场语义颜色用于抵抗组件文字色；reduced-motion 规则用于系统无障碍偏好；市场理由、龙虎榜理由的局部文本规则用于明确语义呈现。暂不做机械删除。
- [x] CSS 当前仍建议暂不拆文件：先建立样式层级清单和视觉回归基线。若后续拆分，优先按 tokens/base、layout、shared-components、feature-pages 分层，并在 `index.html` 中显式按固定顺序加载；各模块的主题与媒体查询规则暂时跟随所属模块，禁止先把所有媒体查询集中到文件末尾。
- [ ] 拆分前需要补齐页面覆盖矩阵与关键状态截图/浏览器回归，验证 320/600/768/900/1280/1600 宽度、暗/亮主题、隐藏/展开/禁用/错误状态；没有这些基线不启动物理拆分。
- [ ] 本次提交为文档评估；不改 CSS、HTML 或运行逻辑。

## 2026-11-05 CSS 样式区域盘点

- [x] 按现有注释与规则位置完成样式区域盘点：1-484 行以全局基础/通用组件为主；485-952 行为分析结果、浏览器本地能力、可读性与主题规则；953-1555 行为共享工作台、任务抽屉、设置、通知、聊天、筛选、告警和 Run Flow；1556-2332 行为行情总览、个股研究和市场活动；2333-3728 行为 Provider/Run Flow/页面框架与工作区扩展；3729-5110 行包含多个后续追加的工作区、数据中心、自选、设置和研究记录补充规则。
- [x] 当前文件存在“基础样式 + 页面样式 + 后续补丁”交错，不能仅按注释标题直接切割；例如共享页面框架规则、主题覆盖、响应式修正会影响多个业务区。
- [x] 推荐拆分前先做低风险的规则归属映射：为每个 selector 标注基础/组件/页面/主题/响应式/状态类别，识别跨模块 selector；先消除确认的重复声明，再按依赖图拆分。
- [ ] 下一阶段建立 selector 归属与跨模块引用清单，重点检查 `.main-area`、`.view`、`.button`、`.panel-heading`、`.chat-conversation-panel` 等高重复共享选择器；暂不移动 CSS 规则。


## 2026-11-05 CSS 高复用选择器归属与级联依赖盘点

- [x] `.main-area` 归属全局页面框架（layout）：基础规则位于样式表前段；后续规则分别承担断点适配、移动导航切换和页面框架宽度约束，属于跨页面共享选择器，不应按出现位置拆散。
- [x] `.view` 归属页面内容容器（layout）：基础宽度/居中/纵向间距与后段的最小宽度、断点间距规则共同构成页面框架；`.workspace-tabs ~ .view` 是工作区上下文下的局部修饰。
- [x] `.button` 归属共享控件（shared component）：基础交互、主次按钮变体、全局字号/高度、主题状态及各业务工具栏的局部尺寸均依赖该基类；拆分时必须保持基础样式先于主题/状态和页面局部覆盖。
- [x] `.panel-heading` 归属共享面板头部组件：基础 Flex 排布、标题/说明文字、亮色主题、窄屏换行、子项宽度约束及行情/研究页面局部间距均存在依赖；不能只按面板业务归属移动。
- [x] `.chat-conversation-panel` 归属聊天功能页（feature page）：基础列布局和面板内 Flex 结构属于聊天模块；900/1100px 断点的列顺序、600px 以下内边距与共享面板头部规则构成响应式依赖。
- [x] 确认 `.main-area` 后段存在三组会改变最终计算值的重复断点声明：1500px 以上由前段 38px 改为后段 34px；900px 以下由 18px 改为 20px；600px 以下由 12px 改为 13px。它们不是可直接删除的文本重复，需结合设计意图和视觉基线确认最终值。
- [x] `.view` 在 600px 以下后段重复设置 20px 顶部间距，与前段规则相同；`.button` 的字号依次经过基础规则、全局可读性规则和后段通用控件规则，最终值受源代码顺序影响。暂不为“减少重复”而合并这些声明。
- [x] `.panel-heading` 的说明文字字号在基础规则、全局可读性覆盖和后段易用性规则中多次出现；聊天面板还通过子选择器修正头部对齐，属于共享组件与功能模块之间的明确依赖。
- [ ] 下一步核实 `.main-area` 三组间距最终值的设计意图，并为 320/600/768/900/1280/1600px 建立页面框架截图基线；在此之前不删除后段覆盖、不移动 CSS 规则。
- [ ] 下一轮扩展到 `.panel`、`.section-heading`、`.field`、表格滚动容器及主题选择器，完成共享组件与页面样式的依赖矩阵后再评估物理拆分。
- [x] 本轮仅更新规划与验收文档，不修改 CSS、HTML、JavaScript 或运行逻辑。


## 2026-11-05 共享组件与主题级联依赖矩阵（续）

本轮继续检查 `.panel`、`.section-heading`、`.field`、`.table-scroll` 和主题变量。结论基于当前单一 `web/styles.css` 的源码顺序，不代表已完成浏览器视觉回归。

| 选择器/区域 | 归属 | 基础定义 | 后续覆盖/依赖 | 拆分约束 |
|---|---|---|---|---|
| `.panel` | 共享容器组件 | 约 L170：边框、圆角、背景、阴影、过渡 | 亮色主题约 L848；后段亮色主题阴影精调约 L4497；页面面板继续叠加 padding/布局 | 基础容器与主题覆盖分层；页面局部尺寸留在功能模块 |
| `.section-heading` | 共享区块标题 | 约 L234：Flex 排布、间距、下边距 | 字号/说明文字全局可读性覆盖约 L712；窄屏 gap 约 L730；行情页局部标题字号约 L441 | 共享排布与业务局部排版分开，保留断点顺序 |
| `.field` | 共享表单控件 | 约 L183-L199：标签、输入框、焦点、占位符 | 亮色主题约 L850-L860；字号约 L719；控制高度约 L3273-L3276；大量业务容器只调整 field 的 flex/margin | 表单基础和主题样式集中；业务工具栏的宽度、排列、间距归功能模块 |
| `.table-scroll` | 共享表格滚动容器 | 约 L315：横向滚动、触控滚动 | 移动端负边距约 L448；表格字号约 L722-L723；现有 API 结果区约 L4441 增加 max-height/纵向滚动 | 滚动基础留在共享组件；结果区 max-height 留在业务模块 |
| `:root` / 主题 | 设计 Token 与主题 | 文件开头定义暗色 token；亮色 token 约 L811 | 后段约 L4453 再次声明 `:root`，将 `--radius` 从 14px 调整为 12px，并新增 `--space-page`、`--focus-ring` | Token 定义必须集中或明确分层；迁移时保留后置变量覆盖的最终值 |
| `:root[data-theme="light"]` | 全局主题层 | 约 L811-L880 起覆盖 token、页面表面、表单、文本等 | 后段约 L4494-L4502 对 topbar/panel/nav-link 再做精调 | 主题层应独立于功能模块，但主题规则必须保持在基础样式之后；不要将主题选择器分散复制到各页面文件 |

### 本轮确认的级联事实

1. `.panel` 的亮色主题阴影不是完全重复：L848 的基础亮色阴影为 `0 7px 22px`，L4497 后续精调为 `0 6px 22px`。后者是当前最终值，应先确认设计意图，不做机械去重。
2. `:root` 在 L1 与 L4453 各有一处声明。L4453 将 `--radius` 从 14px 改为 12px，并增加两个 token；这是实际 token 变更，不是同值重复。后续若集中 token，需要明确以 12px 为当前最终值。
3. `.field` 的重复出现多数是子元素状态、主题和业务容器布局，并非重复定义基础表单组件；应以完整选择器和媒体查询上下文识别，不能仅按类名字符串计数。
4. `.table-scroll` 基础滚动规则仅一处；后续两处分别是窄屏边距和某结果容器的高度约束，不应合并到全局基础规则。
5. `web/index.html` 当前只引入一份 `/styles.css`。未来拆分必须显式维护 CSS 加载顺序；在没有视觉回归基线前，不开始物理拆分。
6. 当前可形成四层 CSS 所有权：tokens/base、layout、shared-components、feature-pages；主题和媒体查询暂按规则所属层跟随，不集中挪到文件末尾。

### 后续工作

- [ ] 先核对 `.main-area` 的 1500/900/600px 最终间距，以及 `.panel` 亮色阴影和 `--radius` 的最终值是否符合设计意图。
- [ ] 建立页面截图基线：320/600/768/900/1280/1600px，暗色/亮色主题，并覆盖侧栏展开、面板展开、表单错误、禁用控件和表格横向滚动。
- [ ] 对全局 token、主题覆盖、共享组件和业务局部规则形成 selector ownership 清单；完成后再做 CSS 物理拆分方案评审。
- [x] 本轮仅更新 `doc/web/` 规划和验收文档；没有修改 CSS、HTML、JavaScript 或其他目录。


## 2026-11-05 页面框架断点级联复核（源码顺序核验）

本轮按完整媒体查询上下文重新核对 .main-area，补充之前只按单条声明对比时容易遗漏的中间断点和移动导航覆盖。结论仅表示 CSS 源码的最终级联结果，不代表视觉设计验收。

| 条件 | 较早声明 | 后段声明 | 当前最终值/效果 | 说明 |
|---|---|---|---|---|
| 默认桌面 | L132：左右 padding 使用 --space-page | — | 由 token 决定 | 根 token 需一并追踪，不能将该声明等同固定像素 |
| ≤1200px | L421：侧栏宽 205px，主区左边距 205px，左右 padding 22px | ≤900px、≤600px 和后段覆盖继续生效 | 在 901–1200px 区间为 22px | 该断点同时调整侧栏宽度和内容列布局 |
| ≤900px | L430：侧栏缩至 67px，主区左边距 67px，左右 padding 18px | L4506：左右 padding 20px | 普通 ≤900px 页面最终为 20px；移动导航打开规则还会进一步覆盖 | 不能把 L430 的 18px 当最终值 |
| ≤760px（移动导航规则） | L790：主区左边距归零，左右 padding 12px | L4506 / L4510 的后置规则 | 关闭移动导航时继续由后置断点决定；打开导航时另有侧栏/遮罩状态 | 需同时检查 body 状态与侧栏状态，单看媒体查询不足以确定最终布局 |
| ≤600px | L434：左右 padding 12px；L726 再次声明左右 12px | L4510：左右 padding 13px | 13px | 两处早期 12px 是同值重复，但被后置 13px 覆盖；不能仅删后置规则而声称无视觉变化 |
| ≥1500px | 默认 token padding | L4503：左右 padding 34px | 34px | 当前源码未提供设计稿或视觉基线，无法判定 34px 是否为目标设计值 |

### 结论与处理

1. 已确认源码最终值：1500px 及以上 34px；1201–1499px 沿用默认 token；901–1200px 为 22px；601–900px 为 20px；600px 及以下为 13px。≤1200px 的 22px、≤900px 的 18px、≤600px 的 12px 都不是最终值。
2. ≤760px 的移动导航状态还会改变主区左边距与侧栏呈现。后续视觉基线必须分别覆盖移动导航关闭/打开，不能只按 viewport 宽度截图。
3. .view 在 600px 以下最终顶部间距为 20px（L4517）；早期 L436 的 22px 被后置规则覆盖。这个值也应纳入视觉基线，不做源码层面的主观修正。
4. .panel 亮色阴影最终值仍为 L4498 的 0 6px 22px rgba(34, 57, 74, .045)；:root 后段的 --radius: 12px 仍是当前最终值。二者都是有效的后置设计参数，缺少设计稿/基线时保留。
5. 本轮只确认级联事实，不调整任何样式。下一步应先产出可复用的浏览器截图基线（宽度 + 主题 + 移动导航状态），再决定是否存在视觉偏差；在此之前不启动 CSS 物理拆分。

- [x] 已复核 .main-area 1200/900/760/600/1500px 断点及源码顺序。
- [x] 已确认移动导航状态是额外布局变量，纳入截图验收维度。
- [ ] 仍需有设计稿或截图基线才能判断 34/20/13px 与 6px 阴影是否符合设计意图。
- [x] 本轮仅更新 doc/web/ 文档，不改 CSS、HTML、JavaScript 或其他目录。

## 2026-11-05 Chromium 视觉基线采集补齐

复核现有 .github/workflows/webui-browser-smoke.yml 与 web/tests/browser-smoke.mjs：现有 Playwright 已覆盖 320/375/600/768/900/1280/1600px、主题切换、页面导航和横向溢出检查；截图上传为 7 天保留的 workflow artifact，无需另建浏览器测试框架。

本轮补齐视觉基线采集维度：
- [x] 专项 UI Review 截图宽度扩展到 320/600/768/900/1280/1600px，与框架验收目标一致。
- [x] 对上述六种宽度增加首页亮色主题截图；截图前后断言主题状态，并恢复暗色主题，避免影响后续导航交互测试。
- [x] 对 320/600px 增加移动导航展开状态截图，截图后关闭导航并断言状态复位。
- [x] 保留原有首页、各业务视图及 Run Flow 截图和所有既有行为断言；不引入截图像素阈值或脆弱的全图 diff。
- [ ] 新提交的 Chromium Browser Smoke 需在 CI 中执行成功，并检查 artifact 内新增的 light/mobile-nav 截图是否齐全；CI 结果未返回前不标记验收完成。

截图目录仍为 workflow artifact 的 webui-browser-screenshots/ui-review；当前只建立可人工对照的基线，不自动判定视觉像素差异。

## 2026-11-05 CI 旧字号断言修正

新增截图基线提交触发 WebUI Checks 与 Chromium Browser Smoke。WebUI Checks 在 513 项单元测试中 511 项通过、2 项失败；失败原因是 ui-contract.test.mjs 仍要求 .page-subtitle、.button、.section-heading p/.panel-heading p 的字号声明必须带 !important，与当前 CSS 的语义 token 声明不一致。

- [x] 将三处断言改为验证对应语义 token 与字号声明，不再将 !important 当成实现契约。
- [x] 不修改 CSS 运行样式，不扩大本轮样式优先级清理范围。
- [ ] 修正后的 WebUI Checks 和当前 Browser Smoke 仍需 CI 结果确认。

## 2026-11-05 移动导航截图测试交互修正

首次运行新增移动导航展开截图时，Chromium Browser Smoke 在截图后尝试再次点击菜单按钮关闭导航，因菜单展开后遮罩层覆盖按钮而超时。实际交互设计是点击遮罩关闭导航。

- [x] 将测试关闭动作改为点击 #mobile-nav-overlay，与产品实际交互一致。
- [x] 保留 aria-expanded=true/false 状态等待，验证打开与关闭均完成。
- [ ] 修正后的 Browser Smoke 及 WebUI Checks 需等待新提交 CI 结果。

## 2026-11-05 移动导航遮罩点击命中区域修正

最新 Browser Smoke 已确认移动导航截图关闭仍失败，失败原因不是遮罩未响应，而是 Playwright 默认点击遮罩中心点时，该位置仍被 z-index 更高的侧栏覆盖，导致侧栏内的“问股”导航项拦截指针事件。

- [x] 保留真实用户交互路径，继续通过遮罩按钮关闭移动导航，不使用 DOM 强制派发事件。
- [x] 将自动化点击点移动到视口最右侧、侧栏覆盖区域之外，并保留 aria-expanded 状态复位断言。
- [ ] 新提交 Browser Smoke 需确认 320px 和 600px 两种宽度均通过；若仍失败，再根据截图与命中测试定位，不调整产品 CSS 规避测试。


## 2026-11-05 Chromium 截图 Artifact 人工核验

提交 02b07ba8454e55565c9de452f3c08e1db8137e14 的 WebUI Checks 与 Browser Smoke 均已成功。Browser Smoke job 的全部步骤通过，截图 Artifact `webui-browser-screenshots` 已上传（约 37.4 MB，保留 7 天）。

Artifact 核验结果：
- [x] 首页与 Run Flow 截图覆盖 320/375/600/768/900/1280/1600px。
- [x] UI Review 截图覆盖 320/600/768/900/1280/1600px；首页亮色主题截图六种宽度齐全。
- [x] 320px、375px、600px 移动导航展开截图齐全；遮罩关闭交互及状态复位已由 Browser Smoke 通过。
- [x] 各业务视图、Run Flow 交互/结果、研究数据、Provider 探测和本地选股截图均存在。
- [ ] 当前 GitHub Actions Ubuntu Chromium 截图环境未提供可用的中文字体，截图中的中文字符呈方框/缺字。当前 Artifact 可用于检查布局、间距、主题表面、导航遮罩和组件位置，但不能作为中文字体、字重、文案换行的视觉验收依据。

处理原则：不将字体缺失误判为产品 CSS 问题，不通过调整字号/宽度掩盖 CI 字体环境缺陷。若要建立完整视觉回归基线，后续需在受控浏览器环境提供 Noto CJK 等中文字体，并重新采集截图；在此之前仅将现有截图作为布局结构参考，不执行全图像素 diff，也不据此启动 CSS 物理拆分。


## 2026-11-05 CSS 物理拆分前静态 Review（第一轮）

本轮只读检查 `web/styles.css`（约 5,110 行、200 KB），未修改样式。结合现有 CSS 结构、页面注释、媒体查询和前几轮级联记录，确认当前文件并不是简单的“全局样式在前、页面样式在后”：基础壳层规则、页面样式、主题覆盖、断点规则和后置修正交错存在。直接按行号切文件或按类名归属搬运，会改变级联顺序。

### 初步风险盘点

- 文件开头包含 design tokens、全局基础元素、导航/页面壳层、共享控件；后续有亮色主题、可访问性、断点和多轮 UIR 修正。
- 页面/功能区域已有注释锚点，例如 Run Flow、Market、Stock Research、Settings、Notifications、Chat、Screening、Alerts；这些可作为未来迁移边界的候选，不代表可以直接整段移动。
- 高耦合共享选择器包括 `.main-area`、`.view`、`.sidebar`、`.topbar`、`.nav-link`、`.button`、`.page-heading`、`.panel-heading`、`.field`；它们同时受到主题和多个 viewport 规则影响，应留在共享层或通过明确的分层覆盖机制管理。
- Chat、Run Flow、Settings 等局部组件存在跨区域重复声明。重复声明可能是媒体查询/状态覆盖，不等于重复代码；相同 selector 的相同声明也不能脱离媒体条件和源码顺序直接删除。
- 文件尾部仍有近期研究表单、行情面板和窄屏布局补丁，表明当前末尾包含有效的后置覆盖，不可简单移到 feature 文件中间。
- 仓库没有自带 woff/woff2/ttf/otf 字体资产。当前 CI 中文缺字属于浏览器运行环境字体缺失，不应通过 CSS 字体栈调整或远程字体依赖掩盖。

### 迁移原则与候选层次

1. `tokens-base`：:root tokens、reset、body、通用元素基础；保持在最前。
2. `shared-shell`：sidebar、topbar、main-area、view、通用页面标题/面板/表单/按钮；作为稳定共享层。
3. `theme-accessibility`：主题语义覆盖、focus-visible、reduced-motion、[hidden] 等全局状态规则；必须明确放在基础层之后、页面局部覆盖之前或通过受控层级定义。
4. `feature-<page>`：按现有页面注释锚点迁移页面专属组件，禁止携带共享壳层 selector。
5. `responsive-overrides` 不应成为所有断点规则的垃圾桶。断点规则优先跟随所属组件；只有真正全局的壳层断点才进入共享响应式层。

### 拆分前必须完成的门槛

- [ ] 使用真正的 CSS parser（而不是正则）产出 selector、声明、媒体条件和源码顺序索引；区分重复声明、同值重复和条件覆盖。
- [ ] 建立共享 selector 的唯一 owner 与允许覆盖点清单，至少覆盖 main-area/view/sidebar/topbar/nav-link/button/panel/field/page-heading。
- [ ] 明确主题规则、媒体查询、prefers-reduced-motion、打印规则（如有）及状态选择器的层级顺序。
- [ ] 每次只迁移一个低耦合 feature 区域；迁移前后比较 CSSOM 计算样式和截图，不改变选择器优先级及资源加载顺序。
- [ ] 在完整中文字体的受控浏览器环境重新采集截图；当前 CI artifact 只能用于布局结构参考。
- [ ] 保留单入口加载顺序和无 FOUC；验证所有页面、主题、断点、移动导航与 Run Flow。

**本轮结论：暂不物理拆分 CSS。** 当前可以进入 parser 级依赖清单和 owner map 阶段；未完成上述门槛前，任何按注释块搬迁都属于高风险改动。


## 2026-11-05 CSS AST 依赖分析工具接入

在 Browser Smoke workflow 中增加 PostCSS + postcss-selector-parser 静态分析步骤，解析 `web/styles.css` 的真实规则树、嵌套 at-rule 条件、selector list、声明和源码行号。分析结果会区分：

- 同一 selector、相同 at-rule 上下文、相同声明块的精确重复候选；
- 同一 selector 在不同规则/条件下出现的声明值变体（仅作为覆盖线索，不直接判定冲突）；
- 共享壳层关键 selector 的出现次数与源码行号，作为 Owner Map 的输入。

脚本仅输出分析报告并校验 CSS 解析结果和共享 selector 存在性，不自动改写 CSS、不删除规则、不以静态统计结果直接判定冗余。依赖仅在 CI 临时安装，不增加 WebUI 运行时依赖或生产包体积。

- [ ] 首次 CI 运行确认 PostCSS 解析与统计阈值正常。
- [ ] 结合 AST 结果复核媒体条件、主题上下文和级联顺序，完成共享 selector Owner Map。
- [ ] 完成中文字体环境修复后，再决定是否启动单页面 CSS 迁移。

当前仍不执行 CSS 物理拆分。


## 2026-11-05 CSS AST 首轮结果与共享 Selector Owner Map

### AST 运行结果

提交 `9cb8cded61a328bb3c3e7c95240247a4baa30444` 的 Browser Smoke 与 WebUI Checks 均成功。PostCSS 分析脚本实际解析得到：

- `web/styles.css`：200,620 bytes、5,110 行。
- 1,857 条 CSS Rule、5,511 条声明、113 个 At-rule。
- 1,739 个唯一 selector、353 个重复 selector。
- 18 组“相同 selector + 相同 At-rule 上下文 + 相同声明块”的精确重复候选。
- 259 个 selector 出现声明值变体；这只代表同一 selector 的声明不完全相同，不代表最终样式冲突。必须结合 selector specificity、at-rule 条件、主题状态、源码顺序和 DOM 命中范围判断。

### 统计修正

首轮运行发现 selector parser 返回的 selector 字符串可能保留逗号列表分隔处的空白。分析脚本现将每个 selector 节点统一 trim() 后再归并，避免把带前导空白的 selector 误认为独立选择器。修正后的 CI 结果需以新一轮运行数据为准；首轮 1,739/353/259 作为修正前基线，不作为最终去重指标。

### 共享 Selector Owner Map（逻辑归属，不等于所有覆盖规则都迁移到同一文件）

| Selector | 唯一基础 Owner | 基础定义 | 已确认的覆盖/参与区域 | 处理原则 |
|---|---|---:|---|---|
| `.main-area` | shared-shell | 132 | 421、434、726、1066–1068、2574–2664、4503–4512 | 基础框架归 shared-shell；断点覆盖跟随共享壳层，保留现有源码顺序；feature 不得重定义宽度/侧栏偏移 |
| `.view` | shared-shell | 163 | 436、2574–2664、4517 | 页面容器宽度、最大宽度、内边距由 shared-shell 管理；页面只管理自身内容布局 |
| `.sidebar` | shared-shell/navigation | 59 | 421、425–429、759–805、832 | 桌面/平板/移动抽屉与亮色主题均属于导航壳层覆盖；feature 不得接管 sidebar 宽度、定位、z-index |
| `.topbar` | shared-shell | 133 | 434、759–805、4452–4520 | 基础顶栏与窄屏尺寸由 shared-shell 管理；页面不得覆盖全局顶栏高度和布局 |
| `.nav-link` | navigation | 88 | 428、763–805、834–835、956、1088、4475 | 导航状态、可访问性、亮色主题、折叠/抽屉适配归 navigation |
| `.button` | shared-controls | 202 | 711、720、3262–3325、4487 及主题覆盖 | 基础尺寸、排版、通用状态归 shared-controls；业务专属按钮只允许添加局部布局，不重复定义通用基线 |
| `.field` | shared-controls | 183 | 850–860 及各 feature 的 field 后代/容器规则 | 字段基础排版与表单控件基线归 shared-controls；业务表单布局由对应 feature 管理 |
| `.panel` | shared-components | 170 | 848–849 及各 feature panel 容器规则 | 面板表面、边框、阴影归 shared-components；业务面板内边距/网格由 feature 管理 |
| `.page-heading` | shared-shell | 164 | 436、2574–2664、4518、5098–5109 | 页面标题区域结构与全局响应式归 shared-shell；标题内容及按钮由页面负责 |
| `.panel-heading` | shared-components | 268 | 2627、2646、5015–5019、5087–5094 | 面板标题公共结构归 shared-components；末尾 UIR 指定面板修正暂保留原位置 |

### 层级和迁移边界

1. tokens/base：`:root`（1–51）、reset/通用元素（52–57）及 body 基础定义。body 可读性修正（706、3257）仍影响全局，不应误判为 feature 样式。
2. shared-shell/navigation：侧栏、顶栏、主内容区、视图容器、导航项、页面标题及全局断点覆盖。逻辑归属同一 Owner，不代表迁移时可以改变其相对主题和 feature 规则的级联位置。
3. shared-controls/components：按钮、字段、面板、面板标题。业务后代选择器（如 `.settings-connection-form .field`）仍由对应 feature 管理，不因包含 `.field` 就整体划给 shared-controls。
4. theme/accessibility：亮色主题从 810 开始；移动导航状态及 reduced-motion 位于 759–808；`:focus-visible` 与 `[hidden]` 基础状态在 56–57。主题覆盖必须在基础样式之后生效。
5. feature owners：Run Flow、Settings、Chat、Screening、Alerts、Research、Market、Watchlist 等以现有注释锚点作为候选 owner。若 selector 同时命中共享壳层和页面节点，必须拆分责任，不能整段迁移。
6. late overrides：2574 之后的布局统一、4452 之后的工作台基线、5008–5109 的 UIR 修正包含跨页面或特定组件的后置规则。当前不移动、不删除。

### 首轮风险判断

- 18 组精确重复候选包含响应式上下文内重复（例如 `.main-area` 在 max-width 600/900 条件下）；即使声明相同也不能直接删除，必须结合源码顺序判断。
- 259 个声明变体中，`:root`、`body`、`.sidebar`、`.main-area`、`.view`、`.topbar`、`.nav-link` 等共享选择器受主题、断点和后置基线影响。该集合不是冲突清单。
- 低耦合候选优先从 Research 本地研究记录/报告组件、Screening 本地批量工具等页面专属规则中筛选，但必须将完整断点规则一起纳入迁移单元。
- `.run-flow-dialog` 是非模态工作区，且通过共享 sidebar 宽度（238/67px）计算布局，属于高耦合区域，不作为首批迁移对象。

### 下一步门槛

- [x] PostCSS + selector parser 已接入 CI，首轮运行通过。
- [x] 已建立共享 selector 的基础 Owner 和覆盖边界初稿。
- [ ] selector trim 修正后的 CI 结果确认唯一/重复 selector 统计。
- [ ] 补齐逐规则 at-rule / specificity / source-order 审查；当前声明值差异不能代替 CSS cascade 计算。
- [ ] 选定一个低耦合 feature，使用浏览器 CSSOM 在迁移前后比对 computed styles；中文字体基线问题解决前，不做视觉像素验收或 CSS 物理迁移。

**结论：Owner Map 初稿已建立，CSS 物理拆分仍未启动。**


## 2026-11-05 CSS AST Selector 空白归一化复核

在 `web/tests/css-structure-review.mjs` 中将 selector-parser 节点统一 trim 后，提交 `890ca59662c9e70c0f39bb2ce8ae6a7c61b63601` 的 Browser Smoke 已通过，复核统计为：

- 1,857 条 CSS Rule、5,511 条声明、113 个 At-rule（与首轮一致）。
- 1,648 个唯一 selector、386 个重复 selector。
- 25 组精确重复候选。
- 284 个 selector 存在声明值变体。

本结果取代前一节中的修正前 selector 统计（1,739/353/18/259）。唯一 selector 数下降，是因为逗号列表分隔空白被正确归一化；重复 selector、精确重复组及声明变体数量变化，则来自 selector 节点被正确拆分后重新归并。不能据此推断 CSS 冲突增加或减少。

复核后的精确重复候选仍必须逐项结合上下文判断：例如 `.main-area` 在 max-width 600px（726、2634）和 max-width 900px（1068、4507）存在相同声明块，但各自处于不同的源码区段，当前不删除。首批迁移仍以 Owner Map 的共享边界为约束。

- [x] Selector 空白归一化已由 CI 实际执行。
- [x] Browser Smoke 全部步骤通过，包含 CSS AST 分析。
- [x] WebUI Checks 全部通过。
- [x] 当前 HEAD CSS AST 分析通过：1,857 rules、5,511 declarations、113 at-rules、1,648 unique selectors、386 repeated selectors、25 exact duplicate groups。
- [x] 同 selector + 完全相同 at-rule 条件的声明覆盖候选为 144 项（最多展示前 100 项）；已校正 !important 优先级标签及 ::slotted() specificity。
- [ ] 跨 selector DOM 重叠、@layer、主题和响应式关系仍需人工审查；下一步先做低耦合组件 CSSOM computed-style 基线，不直接拆分或删除 CSS。


## 2026-11-05 Selector Specificity 与同条件覆盖候选分析

CSS AST 检查器进一步扩展：

- 为每个规范化 selector 计算 specificity 三元组（ID、class/attribute/pseudo-class、type/pseudo-element）。
- 处理 `:where()` 的零权重，以及 `:is()`、`:not()`、`:has()` 的参数最大 specificity；`nth-child` / `nth-last-child` 计入伪类本身及参数选择器权重。
- 对同一规范化 selector、完全相同 at-rule 条件上下文内的规则，按源码顺序比较同名属性的不同值，记录行号、值、`!important` 和预期优先规则。
- 该候选分析只覆盖同一 selector + 完全相同条件的规则；不声称解决跨 selector 的 DOM 重叠、层叠层（@layer）、作用域、继承、动画/过渡或浏览器支持差异。它是定位线索，不是完整 CSS cascade 引擎。
- 同一规则内重复属性按最后一次声明参与候选比较，避免把 fallback 声明误当成多个独立规则。

下一步根据 CI 输出筛选共享壳层的同条件覆盖候选，再对跨 selector 重叠规则做人工审查。任何清理仍需确认 DOM 命中关系和 computed style，不以 specificity 数值单独决定删除。

- [x] Selector specificity 计算已加入 AST 检查器。
- [x] 同 selector、同 at-rule 上下文的属性覆盖候选已加入报告。
- [ ] 等待新 CI 实际结果，检查伪类 specificity 解析与候选数量。
- [ ] 人工审查跨 selector 重叠和 @layer / 主题 / 响应式关系。

## 2026-11-05 CSSOM 基线采集（Screening 批量工具栏）

- [x] Browser Smoke 全部检查通过后，新增独立 CSSOM 采集脚本，不与现有响应式截图或业务交互脚本混用断言。
- [x] 覆盖暗/亮主题及 320/768/1280/1600px 四种视口；采集工具栏容器、全选、已选数量、分组字段、分组选择器和批量加入自选按钮的计算样式与布局矩形。
- [x] CI 输出上传为 `webui-cssom-baseline` artifact，保留 30 天，供后续人工检查和迁移前后比较。
- [ ] 验收新 CI 成功且 artifact 包含 8 个场景、每场景 6 个节点；确认移动断点布局与主题颜色差异均按场景记录。
- [ ] 当前 artifact 仅是观测快照，不等于视觉设计验收，也不是自动比较的 golden baseline；中文字体、截图像素差异继续排除在本轮范围之外。
- [ ] CSS 仍不物理拆分；待快照复核后再建立稳定 fixture 和单组件迁移评审。

## 2026-11-05 Screening CSSOM 回归基线复核

- [x] CSSOM Artifact 成功生成并复核：8 组主题/视口场景，每组 6 个节点。
- [x] 暗/亮主题颜色差异已确认；主题不会改变该组件的布局尺寸。
- [x] 320px 移动布局与 768px 以上横向布局差异已确认；元素宽高符合当前响应式规则。
- [x] 受控 fixture 已加入 `web/tests/fixtures/screening-local-batch.cssom.json.gz`，回归测试比较计算样式及宽高，不比较 x/y、font-size、font-weight、line-height。
- [x] `e3bc7594` 对应 Chromium Browser Smoke 全部通过，CSSOM fixture 解压及 8 场景比较通过；后续 CSS 迁移前后必须通过同一 fixture。
- [ ] 迁移前复核候选 CSS 规则与 shared-controls 的边界；未完成评审前不拆分。

说明：fixture 是当前实现的回归基线，不代表产品视觉设计稿或设计正确性。


### CSSOM fixture 格式修复

- [x] 已定位首次回归失败为 gzip fixture 字节损坏（`Z_DATA_ERROR`），不是页面样式变化。
- [x] 使用已成功采集的 CSSOM Artifact 重建 gzip fixture。
- [x] `e3bc7594` 对应 CI 中 fixture 解压、8 场景比较及 Artifact 上传均通过。

### 字体度量排除项校正

- [x] 对照 CI Artifact 校正采集属性与 fixture，移除 `font-size`、`font-weight`、`line-height`，避免环境字体度量差异造成回归误报；调整后需由下一次 CI 验证。

### CSSOM fixture 比较结构修正

- [x] 定位 `876deb65` 比较失败原因：旧 fixture 包含 `selector` 与 `rect.x/y`，而比较器只比较节点名称、计算样式和宽高。
- [x] 已按比较器实际结构重建 fixture，保留 8 场景 × 6 节点及 37 项样式属性，并排除字体度量和绝对位置。
- [x] `ad32b90d` 对应 Chromium Browser Smoke 全部通过，规范化 fixture 解压、8 场景比较和 Artifact 上传均成功。

### Screening 批量工具栏 CSS 拆分

- [x] 新增 `web/screening-local-batch.css`，仅承载批量工具栏、全选、已选数量及移动端规则。
- [x] `index.html` 在 `styles.css` 后加载组件样式；共享控件、反馈提示和结果 checkbox 规则仍留在公共样式表。
- [ ] Chromium CSSOM 回归确认迁移前后计算样式一致。


### W1 Browser Smoke 复核补充

- [ ] 对 `GET /` 的 `ERR_ABORTED` 导航取消单独记录；真实静态资源失败仍阻断验收。
- [ ] 重新运行完整 Browser Smoke，确认 Run Flow、研究记录、选股等后续专项均执行并通过。


### W1 Browser Smoke 导航取消二次修正

- [ ] 仅将 `GET /` 根文档的 `ERR_ABORTED` 作为被替代导航记录；其他文档与静态资源请求失败仍阻断。
- [ ] 完整 Browser Smoke 及全部后续专项通过。


### W1 Browser Smoke 根请求诊断补充

- [x] `8cd13620` 的单 Job 重跑确认 320px 下仍有 12 次 `GET /: net::ERR_ABORTED`，根文档豁免条件没有命中。
- [ ] 在失败断言中输出根请求的资源类型、导航标记、frame URL 和重定向来源，保持网络失败断言严格，不把诊断调整视为验收通过。
- [ ] 等待完整 Browser Smoke 及后续专项全部通过。


### W1 根路径 Fetch 请求来源追踪

- [x] 已确认 `GET /` 失败属于 Fetch，不是文档导航；不能作为导航取消豁免。
- [x] `2bed6a91` Browser Smoke 输出 Chromium CDP 请求 initiator 类型与调用栈，定位真实发起方。
- [ ] 根路径请求问题修复后，完整 Browser Smoke 和全部专项通过再验收 W1。


### W1 根路径 Fetch 来源修复

- [x] CDP 日志定位到 `web/src/data-center.js` 的 `checkWebUI()`；原实现每次数据中心刷新都请求 `/`，造成 320px 场景下重复 Fetch 被取消。
- [x] 自检改为检查当前文档已初始化状态，避免重复下载 HTML；市场服务与分析服务的健康/就绪接口检查保持不变。
- [x] Browser Smoke 删除临时 CDP 诊断代码，保留所有非 API 网络失败的严格断言。
- [x] Browser Smoke #42160395337 与 WebUI Checks #42160395370 均通过，W1 验收完成。

### W2 Run Flow 交互优化

- [x] `5af6e6a1` 选中阶段事件时自动展开节点详情诊断区；WebUI Checks #42160890946、Browser Smoke #42160890992 通过。
- [x] `0e41ef96` Task 失败信息按标题/消息/错误代码分层；Run 失败卡片固定标题，避免重复显示 message。阶段事件错误和 Run warnings 保留各自来源；WebUI Checks #42161650796、Browser Smoke #42161650800 通过。
- [x] `21979b06` 验证摘要卡片在 800px 断点前后为 2/4 列、任务元信息默认折叠但可展开；Browser Smoke #42162847323、WebUI Checks #42162847337 均通过。
- [x] `af6f4436` 报告列表筛选结果计数、无匹配空态和清除筛选操作均有双标签页浏览器断言；WebUI Checks #42167768683、Browser Smoke #42167768777 通过。


### 2026-11-06 W3 研究报告列表筛选反馈（已完成）

- [x] 报告列表增加筛选命中数/总数，区分无归档与无匹配结果。
- [x] 增加一键清除搜索、起止日期筛选；无活动筛选时按钮禁用。
- [x] WebUI Checks #42167768683、Chromium Browser Smoke #42167768777 和双标签页研究记录专项通过。


### 2026-11-06 W3 研究报告列表筛选反馈验收

- [x] WebUI Checks #42167768683 成功。
- [x] Chromium Browser Smoke #42167768777 成功，包含双标签页研究记录同步专项与全站响应式回归。
- [x] 报告列表筛选计数、无匹配空态、清除筛选行为通过浏览器断言。

## 2026-11-06 W3-A 研究报告详情工作区（已完成）

- [x] 报告列表可进入独立详情视图，详情不与列表卡片内嵌展开。
- [x] 报告标题、Run/Task/标的/状态/分析时点/质量门禁信息准确。
- [x] Markdown 标题生成章节导航；目录链接能定位对应章节。
- [x] 段落、列表、引用和代码内容以安全 DOM 方式渲染，不执行报告内容中的 HTML。
- [x] 下载 Markdown、基于报告写笔记、打开关联任务、删除归档行为保持可用。
- [x] 返回列表后原筛选条件、搜索词和日期范围保留。
- [x] 其他标签页删除当前查看报告时，详情安全退出，不显示陈旧内容。
- [x] 320 / 768 / 1280 / 1600px 无横向溢出；窄屏目录与正文正常排列。
- [x] 长报告目录定位、正文滚动、双标签页同步专项通过。
- [x] WebUI Checks 与 Chromium Browser Smoke 均在本批功能 HEAD 通过。


### W3-A 章节导航问题修正
- [x] 首轮 Browser Smoke #42168856963 定位章节目录 hash 与全站路由冲突；已改为局部按钮滚动，不修改 URL hash。
- [x] 增加报告正文 HTML 注入样例，浏览器断言不生成 img 节点。
- [x] 修正后的研究记录双标签页专项和完整 Browser Smoke #42169571212 通过。


### W3-A 列表与详情动作隔离
- [x] 第二轮 Browser Smoke #42169275883 定位详情打开后隐藏列表仍保留同名动作节点；已在详情渲染时清空隐藏列表 DOM。
- [x] 研究记录专项对列表操作增加容器作用域，避免匹配详情中的同名隐藏动作。
- [x] 最终功能 HEAD `d1f51c98` 的 WebUI Checks #42169906948、Chromium Browser Smoke #42169907114 均通过。


### W3-A 详情视图专项响应式验收补充
- [x] 详情打开状态分别检查 320 / 768 / 1280 / 1600px，不仅检查列表态。
- [x] 使用长报告 fixture 验证正文滚动、目录可见和正文不超出视口。
- [x] 返回列表后搜索条件保持不变。


### W3-A 最终验收记录（2026-11-06）
- [x] 功能 HEAD：`d1f51c98270eada2af6e857ac398ce92b16bde94`。
- [x] WebUI Checks #42169906948：JavaScript 语法、单元测试、Compose 校验和 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #42169907114：完整响应式主流程、CSS AST、CSSOM、设置/研究记录/告警/自选股跨标签页专项、Run Flow、个股研究、数据中心、选股及市场分页专项全部通过。
- [x] 研究报告详情专项覆盖 320 / 768 / 1280 / 1600px、长报告滚动、章节目录定位、HTML 注入防护、返回后筛选条件保留和跨标签页删除。
- [x] 本批次未修改数据层接口契约、报告归档 Schema、容量限制及导出 Markdown 内容。


## 2026-11-06 W3-B1 研究记录列表与编辑工作区（已完成）

- [x] 初始列表态不常驻显示编辑表单；新建、编辑、报告创建笔记可打开独立编辑区。
- [x] 编辑区打开时列表仍可见；跨标签页列表刷新不重置当前编辑草稿。
- [x] 未保存修改离开编辑区时要求明确确认；保存成功后编辑区关闭。
- [x] 标签筛选按完整标签匹配；股票筛选支持多标的；关键词检索保持原有范围。
- [x] 显示筛选命中数/总数，清除筛选可恢复完整列表。
- [x] 多标的摘要、标签和正文三行预览在窄屏下不溢出。
- [x] 旧版单标的记录兼容，存储 key、Schema、上限不变。
- [x] 跨标签页修改/删除冲突、报告创建笔记和草稿保护专项通过。
- [x] 320 / 768 / 1280 / 1600px 列表与编辑区响应式验收通过。
- [x] WebUI Checks 与 Chromium Browser Smoke 均在本批功能 HEAD 通过。


### W3-B1 编辑区关闭断言修正
- [x] Browser Smoke #42170830350 定位测试断言默认等待 visible 与预期 hidden 不一致；已明确等待 hidden 状态。
- [x] 修正后研究记录专项及完整 Browser Smoke #42171720084 通过。


### W3-B1 列表可见性断言时序修正
- [x] Browser Smoke #42171110916 定位测试断言早于远端数据写入；已分别断言初始列表和跨标签页更新后的列表可见。
- [ ] 修正后研究记录专项及完整 Browser Smoke 通过。


### W3-B1 编辑区响应式专项
- [x] 编辑区打开状态检查 320 / 768 / 1280 / 1600px 页面与编辑面板边界。
- [x] 编辑区与列表态均通过四档视口验收。


### W3-B1 最终验收记录（2026-11-06）
- [x] 功能与验收 HEAD：`49aa0eb8f9a2ce49b99c6c53f659208fff77b841`。
- [x] WebUI Checks #42171720219 成功。
- [x] Chromium Browser Smoke #42171720084 成功，研究记录双标签页专项通过。
- [x] 编辑区和列表态均通过 320 / 768 / 1280 / 1600px 响应式检查。
- [x] 本批没有新增服务端 API，也没有改变研究记录本地存储契约。


## 2026-11-06 UIR-2 CSS 结构清理验收
- [x] 删除重复的 `.run-flow-dialog .task-event-detail[hidden]` 规则，保留唯一有效规则。
- [x] CSS AST 检查新增唯一性断言。
- [x] `!important` 声明数由 25 降至 24；其余声明均保留，未进行批量清理。
- [x] WebUI Checks #42172661741、Chromium Browser Smoke #42172661924 通过。


## 2026-11-06 UIR-2 CSS Token / Screening CSSOM 最终验收
- [x] 验收 HEAD：`3eded6114182d16b4a0639aa4bbe5f0d76531320`。
- [x] WebUI Checks #42174320979 成功，CSS Token 未定义引用单测门禁通过。
- [x] Chromium Browser Smoke #42174321184 成功，CSS AST、CSSOM、响应式主流程及所有跨标签页/业务专项通过。
- [x] CSSOM fixture 覆盖 dark/light × 320/768/1280/1600px，共 8 场景 × 6 节点；新旧基线差异已归因并通过新基线回归。
- [x] 仅恢复此前失效的边框样式；没有发现其他计算样式或尺寸变化。
- [ ] 跨 selector DOM 命中、主题、@layer 和响应式级联关系仍需单独人工审查；未完成前不扩大 CSS 物理拆分。


## 2026-11-06 W3-B2 研究记录独立 JSON 导出（已完成）
- [x] 增加独立导出按钮，导出全部本地研究记录，不受当前筛选结果影响。
- [x] JSON 包含格式标识、版本、导出时间及完整规范化记录；兼容旧版单标的记录。
- [x] 存储损坏、不可读、无效/重复记录和数量超限均拒绝导出；空列表禁用按钮。
- [x] 浏览器专项检查下载文件名、JSON 内容及筛选条件下仍导出全部记录。
- [x] WebUI Checks #42176652310、双标签页专项及 Chromium Browser Smoke #42176652421 通过。


## 2026-11-06 W3-B2 研究记录独立 JSON 导出最终验收

- [x] 验收 HEAD：`70fbdf17c5c19abcca51a1818c729a7074020409`。
- [x] WebUI Checks #42176652310 成功：语法、单元测试、Compose 校验及 Nginx 镜像构建通过。
- [x] Chromium Browser Smoke #42176652421 成功：完整响应式主流程、CSS AST/CSSOM、研究记录跨标签页专项及全部既有业务专项通过。
- [x] 研究记录导出验证 JSON 格式/版本、下载文件名、导出全部记录（不受当前筛选影响）；独立性专项验证删除报告不会级联删除笔记。
- [x] 导出不修改 localStorage、不上传服务端、不混入工作区 JSON 备份。

## 2026-11-06 W3-B3 研究记录 JSON 导入与恢复最终验收

- [x] 仅接受 `stock-provider-webui.research-notes`、version=1；2 MB 文件体积、200 条记录上限、字段规范化及重复 ID 校验。
- [x] 预览新增、完全相同、同 ID 内容冲突及无效记录；预览阶段不写入 localStorage。
- [x] 默认不覆盖；完全相同记录跳过；冲突可跳过或另存为新 ID。
- [x] 提交前检查预览快照；跨标签页/外部存储变化时拒绝过期提交并要求重新预览。
- [x] 合并后检查 200 条上限；写入前保存快照、写入后回读校验；失败恢复具备并发写保护。
- [x] 验收 HEAD：`ea2d17304e0086b2a028f1eff38267beacf69470`。
- [x] WebUI Checks #42180417828 成功。
- [x] Chromium Browser Smoke #42180417905 成功，全部 21 个步骤通过，包含研究记录跨标签页、导入恢复、导出全量和完整响应式/业务专项。
- [x] 导入仅修改当前浏览器 localStorage，不上传服务端、不修改工作区备份 Schema。


## 2026-11-06 UIR-2 隐藏状态与龙虎榜理由优先级验收

- [x] 全局 `[hidden]` 保留唯一的 `display:none !important`；删除 10 组组件级重复隐藏覆盖。
- [x] PostCSS 检查验证全局隐藏规则唯一、有效，并拒绝组件级重复隐藏重要声明。
- [x] 龙虎榜理由单元格使用普通 `white-space:normal`；类选择器直接命中元素，可覆盖 table 的继承值，无需 `!important`。
- [x] CSS `!important` 数量从 24 降至 13；保留 7 处语义颜色及 5 处 reduced-motion/无障碍规则。
- [x] WebUI Checks #42199770455 通过。
- [x] Chromium Browser Smoke #42199770387 通过，全部浏览器专项通过。
- [x] 验收代码 HEAD：`0bca45c54b772856a90a713d44663b44941761bb`。


## 2026-11-06 UIR-2 剩余优先级跨 selector 复核记录

- [x] 剩余 13 处已按实际 DOM class、命中选择器、specificity 和源码顺序完成首轮分类。
- [x] 涨跌语义色与组件强调色、市场理由 warning 色与 footer small、市场状态色与指数变化 span/strong 的覆盖关系已记录。
- [x] reduced-motion 通用规则及导航/通知专用规则已核对后置 transition 覆盖；保留系统无障碍行为。
- [x] 语义颜色作用域化：组件规则统一使用语义 token，覆盖默认/反向涨跌方案、dark/light 主题、市场指数/广度/活动表格及个股研究。
- [x] 作用域化改动完成；CSSOM 8 场景、4 组语义颜色主题/配色场景、响应式 Browser Smoke 与相关业务专项通过。


## 2026-11-06 UIR-2 语义颜色作用域化（第一批，已完成）

- [x] 市场指数、市场广度、市场榜单和龙虎榜状态色改为组件作用域选择器，不再依赖 4 处 `!important`。
- [x] 指数质量理由 warning 色改为 footer 子元素作用域，不再依赖 1 处 `!important`。
- [x] 个股研究正负值统一引用 `--positive` / `--negative`，覆盖 A 股默认/反向配色和浅色/深色主题。
- [x] CSS 结构测试新增作用域与 token 断言；通用 `.positive` / `.negative` 两处重要声明仍保留。
- [x] CSSOM 8 场景、Browser Smoke #42205877304 与 WebUI Checks #42205877204 通过，第一批验收关闭。

## 2026-11-06 UIR-2：语义颜色组件作用域化验收

- [x] 第一批：市场指数、市场广度、市场榜单、市场活动状态色改为组件作用域普通声明；指数质量理由使用更具体 warning 规则；个股研究概览正负色使用主题语义 token。
- [x] 第一批测试补强：市场状态四类 × 四个作用域均有 CSS 结构断言；反向配色偏好正确同步到根节点；WebUI Checks #42205877204、Chromium Browser Smoke #42205877304 通过。
- [x] 第二批：通用 `.positive` / `.negative` 移除 `!important`；报价摘要、技术指标、研究概览、表格节点使用明确作用域。
- [x] 深色/浅色主题、默认 A 股红涨绿跌/反向配色的 CSSOM 计算颜色专项通过，4 组场景 × 25 个断言；浅色主题报价和表格覆盖冲突已修复。
- [x] WebUI Checks #42207380891 成功。
- [x] Chromium Browser Smoke #42207380849 成功。
- [x] `!important` 声明数从本批开始前的 8 处降至 6 处；保留全局隐藏和 reduced-motion 无障碍规则。
- [x] 最终验收 HEAD：`b6da380eb29955c321b1d42b4e7dfb843f162fe9`。

## 2026-11-09 JSR-7 当前模块静态依赖图审计

- [x] 审计基线：`54d80936f04497cee0e9416265be58c451f8689e`。
- [x] 51 个 `web/src/*.js` 文件、`app.js` 47 个直接静态依赖、领域模块传递依赖已记录在《Web代码架构》。
- [x] 静态相对 import 图未发现循环；没有领域模块反向 import `app.js`。
- [x] 当前 app.js 5,547 行、70 个 state 对象字段；未以行数/字段数为理由启动迁移。
- [x] 本轮只更新架构事实和验收文档，不修改运行时代码。


## 2026-11-17 Owner Session WebUI 接入验收补记

- [x] 精确 SHA `446cc1a65c307726a1171e1341d529452ea09f55` 的 Integration CI Run [43999751873](https://github.com/Kasign/stock_data_provider/actions/runs/43999751873) 通过。
- [x] WebUI API 封装覆盖登录、当前 Session、刷新后 CSRF 恢复、Session 轮换、登出和密码修改。
- [x] 同源 Cookie 凭据、CSRF Header、Token 仅存 JS 运行时内存，不写 localStorage/sessionStorage。
- [x] 设置中心登录、退出、密码修改入口及状态反馈通过 UI 契约检查。
- [x] 旧 Owner Bearer 路由与 Owner Session 隔离；行情 API Key 不附加到 Owner Session 请求。
- [ ] 目标服务器外部 Nginx / Compose / HTTPS 真实部署验收。
- [ ] 目标域名真实浏览器 Cookie Path/Secure/SameSite/Origin/Host 与刷新恢复全生命周期验证。

本节的自动化通过仅属于所列精确 SHA；未勾选部署项必须在真实目标环境验证，不得用 Mock 或 CI 代替。

## 2026-12-03 CSS 物理拆分约定变更（覆盖此前"暂不拆分"结论）

- 历史章节中的"暂不物理拆分 CSS"是当时门槛下的结论，仅作为过程记录保留；**新的项目约定以 `WebUI-V3产品规划与实施基线.md` 16.4 与 `架构/01-Web代码架构.md` 第 7 节为准**。
- 当前约定：CSS 必须按模块与级联顺序拆分为 `styles-NN-*.css`，编号即 `index.html` 加载顺序；新增模块样式独立成文件，禁止继续向汇总文件追加。
- 首次迁移只做物理拆分，不重排规则：16 个文件按原源码连续区间切分，切割瞬间按序拼接与拆分前 `styles.css` 逐字节一致；之后仅清理行尾空白/多余空行并更新一处文件说明注释，选择器与声明未变。测试与 CSSOM 均按 `index.html` 加载顺序读取。
