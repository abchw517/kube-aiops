# 诊断控制台 · 设计方案

[PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [开发任务](04-development-tasks.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

覆盖诊断总览、故障事件、原有诊断结果、证据与复核、拓扑、AI 分析和诊断策略。总览采用聚合后的全量统计与最近诊断分页，数据源配置归[资源管理](../resource-management/design.md)。

<a id="rca-99"></a>

## 事件 RCA 多候选评审与验证 · 设计

诊断工作区提供常驻的[事件 RCA 入口](../portal-ui/01-pages.md#current-98)。目录只调用已有故障列表与集群接口，不逐行请求模型。选定事件后，按范围校验证据、读取和运行权限。仅对有运行权限的账号检查 Holmes 可用性。

沿用[故障工作台](incident-workflow.html)与最近诊断抽屉，复用现有 Holmes 范围绑定、异步队列和证据快照。普通分析、自动策略、追问继续用单结论格式。多候选任务通过 `IncidentAssessmentFormat` 请求严格 JSON，模型只提供假设、引用和排查建议。候选分数、决定及回执均由服务端生成。未适配结构的响应提示改用普通分析，不做第二次隐式调用。

| 阶段 | 可验证的事实 | 不满足条件时 |
| --- | --- | --- |
| 建立快照 | 原 RCA 请求加 `compare: true`，选择 1 至 12 条证据。在队列事务内记录事件版本 | 不接受空选，沿用原幂等键、范围和单活限制 |
| 候选 | `snapshot-v1` 按机制、独立佐证、时序、资源和反证排序，最多三项。模型序号作为本次稳定 ID | 过期、历史、已恢复、未来、越界、重复或正反冲突的引用使对应候选无效。无有效项时保留证据不足 |
| 评审 | `PATCH /api/v1/diagnostics/incidents/{id}/rca-runs/{runId}/workflow` 携带任务版本 `If-Match`。确认、修订确认、退回、无结论均要求依据 | 版本竞争返回 412，事件改变、关闭、确认引用超过 30 分钟需补采重查 |
| 处置 | 外部变更后记录单号、起止、实际操作、偏差、指标及回退。系统记录填报人和版本 | 待验证允许追加。失败或回退标记冲突，保留原记录，人工重新发起调查 |
| 复盘 | 仅已确认且验证通过的多候选版本可[创建草稿](../operations-knowledge/design.md#rca-99) | 不自动关闭事件或发布手册 |

现阶段机制只给间接依据 20 分，首条限 Kubernetes 事件、Prometheus 指标或 VictoriaLogs 日志。资源按事件范围和种类、命名空间、名称匹配得 20 分，未验证资源 UID。时序同窗 10 分，非手工事件在锚点前 30 分钟内观测到主证据给 20 分。额外独立采集组每组 10 分，上限 20。Prometheus、Alertmanager 与 VM 计一组，未知转发不加分。每组反证扣 10 分，上限 30。当前最高 80/100，分数只作排序，未经概率校准。证据关联语义仍需人工复核。

`Detail.extensions` 只向可见证据和 RCA 的账号返回数据库、消息队列、缓存与协调、调用链、业务拓扑、Java 会话桥接、变更与巡检。`reserved` 不注册工具，不产生证据。后续桥接需单独实现按范围授权、只读查询、脱敏、来源标识与时效核验。现有 Arthas、拓扑和 MCP 功能继续独立使用。

[DC-P99](01-pages.md#rca-99) → [DC-F99](02-features.md#rca-99) → [DC-US99](03-user-stories.md#rca-99) → [DC-T99](04-development-tasks.md#rca-99) → [DC-UT99](05-unit-test-cases.md#rca-99)

<a id="current-98"></a>

## 事件诊断与历史回溯（当前版本）

总览只汇总故障事件、Zabbix、Alertmanager 和 Webhook。历史原文与复核单独授权，按集群和唯一记录读取。采集、策略与 Arthas 独立于历史服务。

[DC-P98](01-pages.md#current-98) → [DC-F98](02-features.md#current-98) → [DC-US98](03-user-stories.md#current-98) → [DC-T98](04-development-tasks.md#current-98) → [DC-UT98](05-unit-test-cases.md#current-98) · [交互原型](prototype.html)

> 下文与本节冲突的旧引擎接入、实时诊断结果和在线复核流程已退役。存量升级见[迁移清单](../install-deployment.md#存量实例切换清单)。

## 最近诊断分页

[详情与 AI 调查交互原型](recent-diagnosis-investigation.html)

最近诊断使用同一组紧凑记录布局，窄屏自动换行。问题标题、查看详情与调查操作一致地打开右侧工作台。原始详情、完整页面链接及真实权限继续使用原有接口和路由。

[分页可点击原型](recent-diagnostics.html#/diagnostics)

保持默认 5 条，以授权范围内已获取、合并去重和排序后的完整记录为分页输入。桌面记录和窄屏堆叠布局共用同一数据切片。底栏沿用页码、前后翻页和自定义每页条数能力，使用该工作区的圆角控件样式。切换页码更新地址并局部刷新记录，趋势与严重度统计继续使用完整数据。筛选和页容量变化回第一页，趋势窗口变化保留当前记录页。关闭侧边工作台时保留筛选、页码和触发按钮焦点，打开完整详情的链接携带返回查询。

排序以首次发现时间倒序，时间相同依次按来源、集群和记录 ID 排序。源端覆盖受限时说明「已获取」，并沿用现有覆盖与重试提示。分页范围为该次总览已获取的记录，来源端的拉取边界由现有诊断服务管理。

## 统一记录集与统计口径

实施版 · 2026-11-24

### 1. 页面与导航

| 入口 | 设计 | 兼容 |
| --- | --- | --- |
| 诊断控制台 → 诊断总览 | 故障事件、K8sGPT Finding、Zabbix 问题与 Alertmanager 告警共同进入总览的指标、趋势、级别分布和最近记录。一套筛选控制整页。 | 沿用 `#/diagnostics`。 |
| 诊断控制台 → 原有诊断结果 | 保留完整列表、统计、筛选、分页和详情。总览中的 K8sGPT 记录先打开工作台，工作台提供完整诊断结果入口。 | 沿用 `#/findings`、`#/findings/:id`。故障事件工作台提供现有故障详情入口。 |
| 资源管理 → 平台目录 → 数据源管理 | 顶栏、侧栏和面包屑归属资源管理。复用配置、编辑与启停、测试同步、可见资产、分页和资产转故障。 | 新地址 `#/resources/datasources`，旧地址 `#/diagnostics/datasources` 以替换导航跳转，保留查询参数和分页游标。 |
| 诊断控制台 → 诊断策略 | 仍在诊断配置分组。 | 沿用 `#/diagnostics/policies`。 |

### 2. 诊断总览页面与统计口径

[总览 UI 重构设计](design.md#诊断趋势与级别分布)定义现行布局。分析卡在指标下方并先于最近诊断。切换 7、14、30 天时，仅趋势从同一数据快照中选取日桶。

| 原有区域 | 集成方式 |
| --- | --- |
| 顶部范围 | 统一提供来源、环境、业务线、集群实例、诊断级别及适用的来源状态筛选。默认用各来源当前授权范围。指定实例时，故障查询对应 `clusterId`，Finding 查询对应 `cluster`。错误或未授权实例按受限处理。故障状态等专属筛选仍在故障事件页。 |
| 指标 | 一组「诊断记录总数、严重、警告、信息」卡片。故障 P1/P2/P3 分别归入严重/警告/信息，Finding 使用原级别。已关联记录采用故障级别。原故障业务状态计数可保留在故障事件页，并在总览以简洁计数辅助阅读。 |
| 趋势与分布 | 诊断趋势按首次发现时间合桶，每日柱体用颜色显示故障记录、K8sGPT、Zabbix 与 Alertmanager 的贡献，柱体高度代表合计。级别分布与指标采用同一记录集合；统计以查询时可见数据为准。趋势缺少历史覆盖时明确标注，缺失时间的记录可进入总数并单独提示未计入趋势。 |
| 最近诊断 | 故障、K8sGPT、Zabbix 和 Alertmanager 使用同一记录列表，按首次发现倒序分页，默认每页 5 条。来源列标明每条记录的来源，保留实例和状态。独立 Finding 显示「—」作为处置状态；故障继续使用真实状态。链接用记录自身的实例 ID 打开对应详情，返回总览恢复筛选。 |
| 空态与失败 | 有成功来源时指标、趋势与最近记录呈现可用结果，并说明覆盖范围。所有已授权来源都成功且没有记录时显示 0。全部请求失败时显示错误和重试。仅有单一来源权限时按授权范围展示；401 走统一登录流程。 |

#### 归并规则

1. 各来源沿用服务端授权。故障事件与 Finding 先按集群实例核对显式关联。Zabbix 问题和 Alertmanager 告警保留各自的来源身份。故障使用 `scope.clusterId + findingId` 匹配 Finding 的 `cluster + id`。同名问题、同名资源、跨实例同 ID 均保留独立记录。
2. 有明确关联且故障代表记录可见时，关联 Finding 并入故障。最近列表只呈现故障行；故障级别、状态及首次发现时间作为其统一统计值。已合并的故障指向当前可见的归并目标。多个仍独立的故障共用 Finding 时，各故障按自身计数，Finding 只被扣除一次。关联对象不可见时只计当前已授权记录。
3. 按选定实例完成归并后再应用统一级别过滤。指标、级别分布、趋势和最近列表引用归并后的同一集合。最近列表按首次发现时间倒序，时间相同依次按来源、集群和稳定 ID 排序。指标统计当前可见的全部符合记录，趋势是所选 7、14 或 30 天的子集。日桶统一使用 UTC+8，包含当天且排除快照时刻之后的记录。缺失时间的记录保留在范围总数中。

同一实例有 1 条警告级故障和 3 条独立的 K8sGPT 警告时，总览显示 4 条诊断记录。新版原型默认用研发实例的 3 条历史 Finding 验证时间窗空态；测试实例可以体验两种来源混合。

### 3. API、权限与失败处理

- 数据源只迁移 Web 入口。沿用 `/api/v1/diagnostics/datasources` 及 `diagnosis.connector.read/write/test`、服务端范围约束和现有审计。资源模块可见条件包含数据源读取权。只有该权限时，资源菜单默认打开数据源管理。
- 本次使用现有受权分页接口 `GET /api/v1/diagnostics/incidents` 与 `GET /api/v1/findings`。现有 `GET /api/v1/diagnostics/overview` 服务于故障统计，契约保持兼容。故障和 Finding 分页各最多 20 页、每页 100 条，达到上限或超时时明确显示覆盖不完整。Zabbix 和 Alertmanager 走各自的受权快照查询并显示来源状态。接口已有的权限与脱敏处理继续生效。
- 只有摘要权限时，无法取得用于归并的记录，本次将其标为不可访问来源。详情继续由相应详情接口单独鉴权。现有汇总、列表和详情页面保持兼容。
- 第一版趋势定义为「当前仍可查询的诊断记录按首次发现时间分布」。若来源只提供当前快照，已消失的历史 Finding 不在该数据集内，页面说明该口径。完整历史趋势需要另行确认快照留存。接口超时、分页截断或授权不足时避免把缺失数据画成零。
- 查询变化时清除旧结果，丢弃已过期响应。总览详情返回地址只接受应用内受控路由；各详情页继续独立执行原有鉴权。首版可复用已有数据模型，无需迁移存量数据。

### 4. 开发与验收

| 场景 | 验收 |
| --- | --- |
| 总览正常 | 一组指标、一个趋势、一个级别分布和一张最近记录表。测试实例 1 条故障与 3 条 Finding 共同显示 4 条警告。 |
| 显式归并 | 同实例的关联 Finding 不重复计数，跨实例同 ID 或同名资源不误合并；排序和级别过滤基于归并结果。 |
| 分页与时间 | 大于 5 条时汇总维持全量，最近诊断默认每页 5 条；覆盖不足或无发现时间时口径说明准确。 |
| 筛选与下钻 | 切换实例与级别时各区同步；分别进入故障和 Finding 详情后恢复筛选；保留原有诊断结果页入口。 |
| 授权与故障 | 验证仅一来源可读、汇总与明细权限不一致、单来源失败、全部失败和重试，确保不泄露数据。 |
| 数据源迁移 | 新旧路由指向同一资源页，参数保留，权限、表单和测试同步交互可用。 |

HTML 使用示例数据，可验证融合、过滤、关联去重、详情返回及数据源迁移交互。原型使用示例。实际页面按本模块当前规则验收。

## 诊断趋势与级别分布

趋势默认展示总数、警告和严重三条折线，支持切换来源堆叠。环图可在级别和来源之间切换。指标卡按当前范围展示占比。任务在宽屏展示可横向对照的时长与到期时间，在窄屏改用带标签的记录卡。 [交互原型](../portal-ui/layout.html#tasks)

设计对应当前诊断总览路由。原型使用 2026-11-24 的脱敏样例。

[诊断趋势交互原型](trend.html)

### 现状与设计决策

| 视角 | 截图和现有实现暴露的问题 | 本次设计 |
| --- | --- | --- |
| 产品 | 最近诊断的五行记录压在趋势上方。趋势位于首屏下缘，阅读总数后很难立即判断何时开始增加。趋势与严重度分布的统计范围也容易混淆。 | 按「全局筛选 → 四项指标 → 趋势与严重度分布 → 最近诊断」排列。筛选卡右下保留跳到最近诊断的快捷入口，完整列表入口留在最近诊断区。趋势标注窗口内条数，严重度分布标注当前筛选范围和分母。 |
| 前端 | 当前趋势日项用重复的小网格承载柱体和日期，横线随日期项重复。截图中日期与横线松散，图与右侧分布视觉上像两个高度无关的区域。分布条在截图里几乎等长，无法直观比较。 | 将趋势和分布放进同一张分析卡。趋势共享数量轴、日期轴和网格，堆叠段按固定来源着色。分布区域按真实百分比绘制环图，同时写明数量和占比。检查实际页面的日项定位、通用样式覆盖和百分比渲染，以生产构建做浏览器验收。 |
| 运维 | 最近诊断显示 UTC+8，趋势按 UTC 日历日分桶。夜间跨日问题可能落在不同日期。缺数、真零和窗口外的存量记录也需要不同提示。 | 趋势分桶和最近诊断统一为 UTC+8，标注今日数据截至当前时刻。按首次发现日统计新增，显示来源覆盖状态，并单独处理零新增、权限或来源不可用以及缺少时间戳。 |

### 页面布局

| 区域 | 内容与布局 |
| --- | --- |
| 标题与全局筛选 | 保留原导航与「诊断总览」位置。六项筛选为来源、环境、业务、集群实例、诊断级别和 Zabbix 状态。筛选工具栏用紧凑网格，窄屏自然换行。 |
| 指标区 | 桌面并排显示诊断总数、严重、警告、信息。窄屏改为两列。级别卡和分布条使用同一个全局级别筛选。 |
| 分析卡 | 桌面趋势约占 75%，右侧分布约占 25%，分布最小宽度 238 px。两区顶部对齐，共用外框，中间用分隔线。主要绘图区在宽屏约 164 px 高，在中等桌面内容宽度约 144 px 高。日期刻度与图例均处于卡片内。 |
| 分析卡的窄屏布局 | 可用内容宽度约 760 px 以下改为上下排列。小屏的绘图区约 130 px 高。14 天和 30 天按空间减少日期标签，始末日期保留。密集模式只允许绘图区内部横滑，页面整体保持在视窗宽度内。 |
| 最近诊断 | 分析卡下方默认每页五条，支持调整页容量。桌面将级别与状态并入问题列，主机或实例并入来源列。窄屏换行展示同一记录。问题和 AI 入口打开侧边工作台，证据按来源折叠。保留故障事件及原有诊断结果入口。 |

### 交互与统计口径

| 操作或状态 | 结果 |
| --- | --- |
| 切换 7、14、30 天 | 使用同次查询的 30 天日桶切片，仅重绘趋势区域。全局指标、分布和最近诊断仍显示当前筛选范围。默认近 7 天，延用 `trendDays` 参数支持刷新和分享。 |
| 点击柱体、点击零值日或用方向键移动 | 高亮该日，在固定信息栏展示日期、当日合计和来源明细。最近诊断继续按全局筛选与首次发现时间展示。悬浮提示为补充，键盘和触屏均能读取明细。 |
| 选定某天后更换窗口或全局筛选 | 刷新图内的选中日期，优先定位到新窗口内最新有新增的日期。 |
| 点击严重度明细或指标卡 | 应用全局级别筛选，同步刷新指标、趋势、分布和最近诊断。被选中的级别再次点击可清除级别筛选，其他筛选项保留。 |
| 近 7 天为零，但当前范围有早期记录 | 图内显示「近 7 天无新增」。最近 30 天内有更早记录时，提供扩大到 14 天的入口。当前范围总数保留。 |
| 全范围零记录 | 确认数据可用时显示 0。严重度图为空环，占比显示「—」。 |
| 部分来源不可用或结果截断 | 展示来源级提示，有可用记录时以「已获取」标记统计；零结果的时间窗显示「未取得记录」。全不可用时指标使用「—」，趋势和最近诊断使用不可用态。 |
| 个别记录缺少首次发现时间 | 继续计入范围指标与严重度分布，在图下显示未计入趋势的条数。手工重试和权限提示沿用现有来源状态。 |

趋势按首次发现时间计数，沿用现有来源映射、去重和归并。故障事件使用 `firstSeen`，K8sGPT 使用 `createdAt`，Zabbix 使用 `startedAt`。UTC+8 计算按本地日历从 00:00 分桶，包含今天，排除晚于当前时刻的记录。归并后有效时间位于时间窗外的记录仍可计入范围总数。若用户开启「含最近恢复」，问题仍按首次发现日归属，恢复时间保留在详情。趋势基于当前可查询记录，时间窗扩大只调整日期范围。

严重度环图占比按该级别数量除以当前筛选范围内的已获取记录总数计算。原型默认总数为 112，严重 24（21.4%）、警告 76（67.9%）、信息 12（10.7%），近 7 天首次发现 51 条。柱体颜色编码来源，分布颜色编码级别，各自有可读文本。

### 实现与验收

页面编排位于 `web/src/views/diagnosis/unified-overview.ts`，图表渲染和键盘选择位于同目录 `unified-trend.ts`，样式位于 `unified-overview.css`。分桶由 `web/src/domain/unified-diagnostics.ts` 完成。扩大时间窗复用当前查询数据，更新 URL、筛选表单和详情返回链接。两类列表入口沿用现有路由和权限。

| 验收项 | 通过条件 |
| --- | --- |
| 桌面 1920 × 900 与 1280 × 800 | 先看到完整分析卡，再看到最近诊断标题和表格入口。柱体、数量轴和日期对齐，严重度环图和数值使用相同比例。 |
| 手机宽度 390 px | 分布位于趋势下方。切换 30 天后图表可在卡内滑动，页面无横向溢出，首尾日期均可定位。 |
| 时间窗与级别交互 | 切换窗口，范围总数和最近诊断保持；点击级别，所有区块使用同一筛选；点击日期或按方向键，单日明细准确。 |
| UTC+8 日界线 | `2026-11-23T15:59:59Z` 计入 11/23，`2026-11-23T16:00:00Z` 计入 11/24。当天晚于查询时刻的记录不计入趋势。 |
| 来源异常与真零 | 检查近 7 天无新增、部分来源不可用、全部不可用，以及原型中的筛选无匹配场景。全不可用不显示 0。 |
| 可访问性 | Tab 可定位窗口切换、严重度明细和日期控件。日期控件支持方向键，数值更新由屏幕阅读器可识别的状态区域读取。 |

验收使用同一 UTC+8 分桶函数的单元测试与通过 Portal 构建运行的 Chromium 端到端测试。企业现场数据采用发布后的环境验收。

## API 与数据模型

[PRD](00-prd.md#故障事件拓扑ai-分析与策略) · [任务](04-development-tasks.md#故障事件拓扑ai-分析与策略)

### P0 复用契约

| HTTP | 用途 | 行为 |
| --- | --- | --- |
| GET `/api/v1/clusters`、`/api/v1/clusters/{cluster}/namespaces` | 授权范围与筛选项 | 沿用现有发现接口和权限。 |
| GET `/api/v1/findings`、`/api/v1/findings/summary` | 总览、列表 | `cluster=*` 表示授权范围聚合。复用 `environment/business/group/namespace/kind/severity/problem`，列表额外接受 `limit/continue`。 |
| GET `/api/v1/findings/{id}`、`/api/v1/findings/{id}/correlation` | 详情与关联证据 | 必须携带选中实例 `cluster`；旧直链保留本地实例默认项。 |
| 现有 Finding 复核及 Wiki 接口 | 结论生成、保存与发布 | 继续使用原授权和持久化。后续 RCA 任务与旧复核版本通过来源引用互通。 |

### P1–P3 目标契约

以下路径均以 `/api/v1/diagnostics` 为前缀。P1 可用契约以 [OpenAPI](../../api/openapi.yaml) 为准。采集端推送和云资产映射随相关连接器交付。

| 批次 | HTTP | 请求及响应 | 目录动作建议 |
| --- | --- | --- | --- |
| P1 | GET `/overview`、`/incidents` | `environmentId,businessId,clusterId,platform,namespace,severity,status,source,q,from,to,limit,continue`。汇总返回 `counts,trend,byPlatform,coverage`，列表返回 `items,pagination,coverage`。 | `diagnosis.incident.list` |
| P1 | POST `/incidents` | `title,scope,resourceId,severity,description`，`Idempotency-Key`，返回 201 和 `Location`。 | `diagnosis.incident.create` |
| P1 | GET `/incidents/{id}`、`/{id}/timeline`、`/{id}/evidence` | 稳定故障 ID。详情返回 `incident,counts,coverage,version`。时间线及证据返回游标分页；证据列表含摘要及状态。 | `diagnosis.incident.read`、`diagnosis.evidence.read` |
| P1 | GET `/incidents/{id}/evidence/{evidenceId}` | 校验故障范围与证据自身范围后返回已脱敏明细、来源、时间。 | `diagnosis.evidence.read` |
| P1 | PATCH `/incidents/{id}` | `If-Match`，`status,ownerGroupId,severity,reason`。成功返回版本递增后的故障。 | `diagnosis.incident.update` |
| P1 | POST `/incidents/{id}/collect` | 使用 `If-Match`。按故障资源锚点调用现有四类证据连接器，返回采集后的故障版本。 | `diagnosis.incident.correlate`、`diagnosis.evidence.read` |
| P1 | POST `/incidents/{id}/merge`、`/{id}/split` | 提交源/目标版本或成员 ID 与原因，事务内调整归属并审计。 | `diagnosis.incident.correlate` |
| P3 | POST `/ingress/{connectorId}/signals` | 采集端身份绑定至数据源。返回 202，重复和乱序可安全重放。 | 采集端专用接口权限 |
| P2 | POST/GET `/incidents/{id}/rca-runs`、GET `/incidents/{id}/rca-runs/{runId}` | 发起传 `observation,evidenceIds` 及幂等键，返回 202 和任务位置。轮询进度、正文和引用。 | `diagnosis.rca.run`、`diagnosis.rca.read` |
| P2 | POST `/incidents/{id}/rca-runs/{runId}/cancel`、PATCH `/incidents/{id}/rca-runs/{runId}/conclusion` | 取消排队或运行任务。已完成结论以 `If-Match` 编修并版本化。 | `diagnosis.rca.cancel`、`diagnosis.rca.save` |
| P2 | GET `/incidents/{id}/topology` | `depth` 默认 2，最大 4；`nodes,edges,coverage,truncated`。 | `diagnosis.topology.read` |
| P3 | GET/POST `/datasources`、PATCH `/datasources/{id}`、POST `/datasources/{id}/test` | 列表、创建、配置/启停和连接验证。读响应返回脱敏配置、健康和更新时间。更新使用 `If-Match`。 | `diagnosis.connector.read`、`diagnosis.connector.write`、`diagnosis.connector.test` |
| P3 | GET/POST `/policies`、PATCH `/policies/{id}` | 维护版本化条件、作用域、模板和启用状态。更新使用 `If-Match`。 | `diagnosis.policy.read`、`diagnosis.policy.write` |

表内简写的 `/{id}` 继承同一行的 `/incidents`。查询时间使用 RFC 3339，存 UTC，展示按用户时区。故障列表以 `lastSeen DESC, id DESC` 排序，游标与查询条件绑定，默认 50、最大 100。集合在授权后分页和统计。覆盖状态用 `complete,partial,unavailable`，受限范围的分母仅含当前用户可见来源。

错误继续使用 `{error:{code,message}}`。参数错误 400，缺少会话 401，无业务功能或目标范围权限 403，不可见的子资源统一返回 404，资源版本不匹配 412，业务状态冲突或幂等键冲突 409，缺少必要版本 428，限流 429，上游不可用或超时 502/504。响应错误不包含凭据与上游原文。

### 故障契约示例

```http
POST /api/v1/diagnostics/incidents
Content-Type: application/json
Idempotency-Key: example-1

{
  "title": "订单服务延迟升高",
  "scope": {"environmentId": "prod", "businessId": "orders", "clusterId": "ack-orders-01", "namespace": "prod-order"},
  "resource": {"kind": "Deployment", "name": "order-api"},
  "severity": "P1",
  "description": "网关及应用接口 P99 持续升高"
}
```

```http
HTTP/1.1 201 Created
Location: /api/v1/diagnostics/incidents/01INCDEMO01
ETag: "1"
Content-Type: application/json

{
  "id": "01INCDEMO01",
  "displayKey": "INC-2026-00128",
  "status": "pending",
  "severity": "P1",
  "source": "manual",
  "version": 1
}
```

更新时携带 `If-Match: "1"` 和 `{"status":"investigating","reason":"值班人员已确认告警"}`。响应返回 `ETag: "2"`。故障详情中的证据摘要用 `id,source,kind,observedAt,collectedAt,summary,state` 表示；客户端通过明细端点延迟读取正文。RCA 任务状态为 `queued,running,succeeded,failed,timed_out,canceled`，终态保存模型、完成时间和证据快照编号。

### 存储与索引

| 实体 | 主键及关键字段 | 约束 / 索引 |
| --- | --- | --- |
| `diagnostic_resource` | `id, environment_id,business_id,platform,provider_account,region,cluster_id,namespace,kind,external_id` | 平台、账号、区域和外部 ID 组成云资产自然键；K8s 使用实例 ID 和资源 UID。 |
| `diagnostic_connector` | `id, kind, name, scope_ref, config_json, secret_ref, enabled, version, health, last_sync_at` | 范围内连接器名字唯一。存 Secret 引用。 |
| `diagnostic_signal` | `id,connector_id,external_event_id,scope_ref,resource_id,event_type,state,severity,first_seen,last_seen,ingested_at,fingerprint` | 源事件 ID 存在时用 `(connector_id,external_event_id)` 防重；否则用源实例、资源身份、规则及原始时间组合的稳定指纹。按资源和时间建索引。 |
| `diagnostic_incident` | `id,display_key,scope_ref,primary_resource_id,title,severity,status,owner_group_id,first_seen,last_seen,version` | `display_key` 唯一，`(scope_ref,status,last_seen,id)` 建索引。手工故障允许零条信号。 |
| `diagnostic_incident_signal` | `incident_id,signal_id,linked_at,relation,confidence` | 活跃成员关系保证信号最多归属一个故障。合并、拆分及历史轨迹一起提交。 |
| `diagnostic_evidence` | `id,incident_id,signal_id,scope_ref,source,kind,observed_at,collected_at,digest,sanitized_content,expires_at` | 证据引用指向不可变快照。按故障和观测时间索引。明细过期后保留引用元数据。 |
| `diagnostic_timeline` | `id,incident_id,occurred_at,actor_ref,kind,payload` | 记录状态、归并、诊断和观察变化。按故障和时间分页，并对关联内容做同等授权。 |
| `diagnostic_rca_run` | `id,incident_id,run_no,requested_by,state,observation,evidence_set_ref,policy_version,started_at,ended_at,error_code` | `(incident_id,run_no)` 唯一，同一故障每次仅一项活动任务。队列按租约和 fencing token 提交。 |
| `diagnostic_rca_revision` | `id,run_id,revision,judgment,confidence,references,gaps,next_steps,created_by,created_at` | `(run_id,revision)` 唯一。保存结论时确认调用者仍可读引用。 |
| `diagnostic_dependency` | `src_id,dst_id,relation,source_ref,confidence,last_seen,expires_at` | `(src_id,dst_id,relation,source_ref)` 唯一，按两端资源键查询。 |
| `diagnostic_policy` | `id,scope_ref,version,match_json,template_ref,enabled,cooldown_seconds,max_concurrency` | 每轮执行引用当时策略版本。触发以策略 ID、资源 ID 与故障条件去重。 |

`scope_ref` 引用服务端资源目录解析出的环境、业务、集群或主机数据范围。P1 以不可变 ID 建关系。名称用于展示或兼容既有查询。跨平台依赖经过授权后单独记录，缺省禁止跨环境自动合并。

创建状态为 `pending`。允许 `pending → investigating → recovered → closed`，已恢复可以转回处理中并记录原因。已关闭为终态，复发创建新故障并引用前序记录。状态更新、时间线、成员变更与审计投递记录在同一事务提交。审计使用已有身份和事件格式，失败可重放。幂等键按调用方、动作、目标与输入摘要管理。模型任务完成写入时再次确认租约、当前任务状态和引用可见性。首轮上线只启用现有来源；策略上限和保留期由生产试点数据确定。

## 诊断关联与只读证据

现有 Kubernetes 事件、时序、日志与告警通过固定查询模板提供关联证据。按 Finding 的实际范围先授权，再以独立时间窗与请求预算读取。单源超时保留其他来源及明确状态。部署兼容与早期交付记录见[Phase 2 关联设计](../phase-2-correlation-design.md)。

## 诊断助手与 AI 深度调查

[诊断助手交互原型](diagnostic-agent.html) 与 [技能目录](../../web/src/domain/assistant-skills.ts) 对应。原型使用本地演示数据。Portal 的 Agent 按用户选择或问题关键词分派到平台接口，支持 7 组、31 个快捷技能。它们和需要审核的 Holmes AI 技能独立管理。未指定工具时，已授权 Finding 可走版本化追问，其余问题走已发布知识问答。

| 能力 | 结果和边界 |
| --- | --- |
| 诊断分析、监控告警 | 从最近诊断带入对象或选择候选记录。按来源、集群、命名空间和 ID 区分记录，保留原有详情、AI 复核、RCA 和调查操作。严重问题使用近一小时已取得的记录，来源不完整时标明。 |
| 关联证据 | 复用 Finding 的事件、指标、日志、告警数据。可筛选已返回的指标和日志。没有时间序列时不绘制趋势，不将来源不可用表述为正常。 |
| Arthas 工作台 | 先校验可见命名空间，再读取实例、任务、策略、规则、操作记录和已保存的 JVM 快照。快照按会话、Pod UID、容器及过期时间核对。采集新证据须进入工作台。 |
| 资源管理 | 显示可见集群、命名空间归属及诊断数据源状态。 |
| 运维知识库 | Chat 只使用已授权知识和本对话最近 8 个知识问题。引用可以进入对应版本和章节。 |
| AI 服务、系统管理 | 依据现有管理员、权限目录和审计权限，显示 Holmes、MCP、AI 技能、认证与操作概况，平台级查询单独标明。 |

诊断总览继续聚合 Finding、故障事件及监控告警。健康告警调用受范围限制的 Holmes 调查，Finding 沿用诊断复核，故障事件进入已有 RCA 工作区。助手优先使用当前已授权 Finding 的追问能力，清除上下文后可使用[授权知识问答](../operations-knowledge/design.md#ai-知识文档与问答)。

[需求](00-prd.md#诊断助手与-ai-深度调查) · [页面](01-pages.md#诊断助手与-ai-深度调查) · [验收](05-unit-test-cases.md#诊断助手与-ai-深度调查)

### Webhook 告警与超时恢复

Webhook 作为独立来源计入现有最近记录、趋势及等级分布，保留原有 Finding、故障事件、Zabbix 和 Alertmanager。源配置与接收规则由[资源管理](../resource-management/design.md#告警接入和-holmes-数据源)维护。详情使用服务器已归一的告警；AI 调查要求来源读取、调查权限及精确范围的 Holmes 绑定。Webhook 与 Alertmanager 轮询分别计数。截断视图明确显示结果覆盖状态。

健康告警最多等待 Holmes 45 秒，Gateway 后端／请求时限为 50／55 秒；Finding 默认模型等待 90 秒，可在 5–120 秒间配置，整次复核上限 180 秒。入口 504、上游 504 与无绑定的用户反馈有各自路径。Finding 失败时保留现场观察；取消健康调查后可直接重试。

错误排查时先区分 `HOLMES_SCOPE_UNCONFIGURED` 与 `HOLMES_UNAVAILABLE`，再核对 `HOLMES_CHAT_TIMEOUT`、模型返回的上游状态及入口代理 504。三条工作流的原始告警、诊断或事件证据仍可查询。

[最近诊断交互](recent-diagnosis-investigation.html) · [Webhook 筛选统计原型](../resource-management/integration-workspace.html#diagnosis) · [部署时限](../install-deployment.md)


## Java 运行时诊断（Arthas）· P1–P4 增量设计

**状态说明（2026-12-03）：** 本分支提交安全策略与状态机领域契约及测试。真实 Kubernetes Pod/Container 发现、Ephemeral Container 注入、Attach、port-forward、MCP 和 HolmesGPT 证据调用仍需完成运行时适配器与集群验收，不得将原型或领域测试描述为生产能力已上线。

### 架构边界

- 复用诊断控制台、集群目录、现有认证/授权、审计、SQLite 和 HolmesGPT；不建立第二套身份、集群或 MCP 全局配置。
- Java 候选发现是只读操作；发现阶段不得注入容器或执行 Attach。
- 每个会话绑定 cluster ID、namespace、Pod name、Pod UID、container name、container ID。执行前重新读取并比对 Pod UID 与 Container ID，变化即标记 STALE。
- Attach 执行器必须是显式注入的 RuntimeAdapter。未配置适配器时必须 fail closed，不得伪造 ACTIVE。
- Arthas 命令仅接受命名模板和结构化参数。任意命令、OGNL、Shell、heapdump、redefine 默认拒绝。
- 动态增强命令（trace/watch/monitor/profiler）需单独权限、最大持续时间、并发限制及审计。终端权限不得由创建诊断任务隐式继承。

### P1–P4 交付边界

| 阶段 | 范围 | 验收门槛 |
| --- | --- | --- |
| P1 | 实例发现、目标身份校验、实例详情、诊断入口 | 真实 API 返回授权范围内 Pod；不触发 Attach；跨集群/namespace 越权测试通过 |
| P2 | Session 状态机、临时容器、PID 发现、Attach、只读模板、停止与 TTL | Java 8/21、containerd、目标容器多实例、Pod 重建及 API 重启测试通过 |
| P3 | 证据标准化、脱敏、MCP 任务级代理、Holmes 调查引用 | Holmes 不直接持有集群凭据；证据有来源、时间、会话和摘要哈希 |
| P4 | 告警建议联动、运营指标、容量和清理治理 | 只建议不自动 Attach；显式确认、限流、审计和故障降级完整 |

### Session 状态机

REQUESTED → AUTHORIZING → INJECTING → DISCOVERING_PID → ATTACHING → ARTHAS_READY → PORT_FORWARDING → ACTIVE → STOPPING → STOPPED。各中间态允许按策略进入 FAILED、TIMED_OUT、CANCELED 或 STALE；终态不可重新激活。领域状态转换见 api/internal/diagnosis/javaruntime。

### 生产安全约束

Ephemeral Container 只能追加，不能从既有 Pod 删除；停止诊断意味着停止 Arthas 进程、撤销隧道和令牌并关闭会话，不意味着删除 Ephemeral Container。调试镜像必须固定 digest、来源受控、非 root 优先、只挂载必要路径。不得把 8563/3658 暴露到 Service、Ingress 或公网。Pod Security、准入策略、SELinux、seccomp、AppArmor 和目标 JVM UID/GID 必须现场验证。

### P2 会话元数据实现补充（2026-12-03）

- SQLite 新增 `java_runtime_sessions`，会话文档与可检索字段同事务持久化；索引按操作者/创建时间、状态/过期时间组织。
- 同一 cluster + namespace + Pod UID + container 的活动会话由部分唯一索引保证单会话，终态释放目标锁。使用 Pod UID 而不是 Pod name 作为稳定身份，避免 Pod 重建后错误复用会话。
- Repository 的 Get/List/Transition 均按创建者隔离；Transition 在事务中读取当前状态并以旧状态作为 UPDATE 条件，阻止重放和并发覆盖。
- Session Manager 生成随机会话 ID，默认 TTL 15 分钟、可配置 1–30 分钟；过期会话不能继续进入普通状态流转。运行时执行适配器未配置时仍必须拒绝执行。
- 目前只完成会话元数据持久化与管理，不代表过期清理 worker、Evidence/Audit 关联、Ephemeral Container、PID 发现、Attach 或 PortForward 已实现。

### 当前实现状态

领域层已定义目标校验、TTL 上限、命令模板白名单和状态转换测试。它不是 Kubernetes 执行器，不会创建临时容器或连接 JVM。P1–P4 的真实执行链路必须在适配器实现和集群测试通过后才可标记完成。


### P1 已落地实现补充（当前分支）

- 新增 `GET /api/v1/diagnostics/java/instances`，必须提供集群和 Namespace，支持 1–200 条分页及 Kubernetes continue token。
- 通过 `diagnosis.java-runtime.read` 权限点执行集群/Namespace 资源范围授权；Portal 页面能力可见性与 API 实际授权分离，API 每次请求仍重新鉴权。
- 后端只读取 namespaced Pod 列表的 metadata/spec/status。Java 候选先检查 Pod 的 `metadata.labels.language_type=java`。有多个普通容器时，从 Pod 注解 `kube-aiops.io/java-containers`（逗号分隔）或 `kubectl.kubernetes.io/default-container`（单个）定位业务容器。只在 `spec.containers` 中匹配，显式容器名单优先。这样可以排除初始化、原生 Sidecar 及临时容器，并避免将标签传播给以普通容器方式部署的 Sidecar。没有 Java 标签的 Pod 继续使用镜像、`command/args` 和 JVM 环境变量名规则。列表和定向目标校验共享此逻辑，发现阶段仅发起只读 Pod 查询。
- 为候选实例返回 Pod UID、Container ID、容器镜像、Node、Phase、Ready、重启次数、Owner 和识别依据。P2 执行前仍必须重新 GET Pod 并验证 UID/Container ID。
- `deploy/api/clusterrole.yaml` 为 Pods 增加 list（保留 get）；应用层仍按用户授权的 Namespace 过滤请求。
- 当前 Portal 页面已接入筛选、分页、实例详情和 P2 阶段禁用的诊断入口。推送模式或不具备 Kubernetes API 读取能力的集群不提供实时 Pod 发现。


候选识别会在 Pod Spec 中检查 `command/args` 是否含有 `java` 或 `javaw` 可执行项，但不会把完整启动参数回显给用户，也不会读取 JVM 运行时进程参数。环境变量只检查名称，不读取值。


P2 状态机安全补充：过期会话回收仅自动处理 REQUESTED/AUTHORIZING；运行时副作用可能已经开始的状态保留唯一目标锁，必须显式 STOPPING 并完成清理后才释放。


### P2 Streaming Transport 与 JVM 用户身份（2026-12-03 增量）

固定 JVM 发现命令经 Kubernetes WebSocket remotecommand `v5.channel.k8s.io` 执行，不经过 Shell。传输层只开放 `discover-jvm.sh`，强制 HTTPS 和 Kubernetes CA 校验，使用集群服务身份认证，限制单帧大小并支持请求取消。stdout、stderr、远端执行错误和关闭信号分通道处理。Discovery Executor 另设整体输出上限与最长 15 秒预算。

执行前，适配器必须用 Pod UID、Container ID、Namespace、容器名重新验证当前目标，并确认会话专属 Ephemeral Container 名称。Pod 重建或容器重启时禁止继续执行。调试容器需要与 JVM 运行用户一致：Container SecurityContext 的 runAsUser/runAsGroup 分别覆盖 Pod SecurityContext；没有明确 runAsUser 时拒绝注入，避免以固定 UID 或 root 猜测。注入继续采用 digest 固定镜像、非 privileged、drop ALL capabilities 和 RuntimeDefault seccomp。

调试镜像固定 Arthas 4.3.4 官方发布包及 SHA256，基础 JDK 21 镜像由构建流程以 digest 提供。Arthas 4.3.4 的发布说明包含跨 mount namespace Attach 能力，但项目仍必须验证目标容器 PID/Mount Namespace、目标 UID、containerd、Java 8/21 和生产安全策略，不能仅凭版本说明宣称 Attach 已通过。

当前完成：固定只读 PID 发现 WebSocket Transport、目标身份验证适配、调试镜像下载完整性固定及对应单元/HTTPS 模拟测试。当前未完成：真实集群注入验收、Arthas Attach/Ready、Terminal/PortForward、命令执行 API、Evidence、停止与异常清理。

### Java Runtime 工作区与统计口径

[交互原型](java-runtime.html)包含运行总览、JVM 实例、诊断任务、识别规则、运行策略及 JVM 操作记录。会话诊断可从总览、实例、任务、告警或操作记录进入。页面复用现有按范围鉴权的实例、会话和证据 API，导航以实例读取权限显示，创建和工作台操作分别使用接口返回的范围许可。会话任务可在 Kubernetes 发现失败时独立查询。

| 指标 | 口径 |
| --- | --- |
| Java 候选实例 | 当前授权命名空间与 Pod 分页的候选容器数。 |
| 当前页已就绪 | 当前授权命名空间与 Pod 分页内，容器就绪的候选数。 |
| 活动诊断会话 | 本人近期授权记录中的 ACTIVE 状态。 |
| 可选命名空间 | 当前集群已配置归属且账号可查看的命名空间数量。 |

实例识别来自 Pod 元信息，Attach 在服务端执行阶段验证。工作台上限由现行命令与数据契约决定，方法分析使用已加载方法查询，类加载使用精确类名查询。证据 JSON 来自现行授权快照接口。

### P2 Arthas Attach 与批量命令执行增量（2026-12-03）

Arthas Agent 通过调试容器内的 `arthas-boot.jar --attach-only` 注入目标 JVM，Telnet 端口按 Session 独立分配（30000–39999），HTTP 端口关闭（-1）。所有 Arthas 命令由同 Pod 的 `arthas-client.jar` 连接 loopback 执行，避免为诊断而将 3658/8563 暴露给 Service、Ingress 或外部网络。

Attach 前重新发现并比较 PID、PID Namespace、Mount Namespace、进程 start-time ticks；发现脚本同时核对目标 Container ID 的 cgroup 路径及有效 UID。Ready Check 通过 `session` 命令返回的 `JAVA_PID` 与所选 PID 一致性确认。失败时尝试停止当前 Session 的 Arthas Agent。活动端口由 SQLite 部分唯一索引按 Pod UID 约束，终态释放。

结构化命令模板编译成固定 Arthas CLI 命令；动态 monitor/trace 必须有独立授权和时长上限。命令结果先限长再做凭据脱敏。当前仅实现后端执行原语与模拟测试，尚未完成 Session API、权限点、审计、前端工作台、生产集群验证和三轮回归。


### P2 Arthas 运行时隔离补充（2026-12-03）

运行时调试容器必须是 Session 独占资源。服务端每次 Attach、Execute、Stop 前都校验 `session.Target.Cluster == clusterID`，并要求调试容器名称精确匹配 `arthas-<session.ID>`。仅校验固定前缀无法隔离不同会话，禁止作为授权依据。Session 目标、操作者和容器名任何一项不匹配时必须 fail closed，且不得发起 Kubernetes exec。

执行流的取消状态必须从 Kubernetes WebSocket 传输层向上保留：握手或流读取期间 Context 被取消，返回 `context.Canceled` 或 `context.DeadlineExceeded`，不应被包装成不可区分的普通连接错误。测试夹具使用动态 UTC 时间，避免历史时间导致 CI 随日期变化而失败。

当前自动化回归已覆盖跨 Session、跨 Cluster、过期会话、取消语义；GitHub Actions #573 全绿。真实集群验证仍须确认 WebSocket remotecommand 行为、Ephemeral Container 注入权限、Java 8/21 Attach、containerd PID/Mount Namespace 及异常清理。当前实现尚未提供完整 Session HTTP 生命周期接口和端到端工作台操作，不得将传输层能力视为可供生产用户直接使用的功能。

### P2 会话编排与访问边界

Portal 在绑定本人及资源范围后，将会话写入 SQLite，再启动编排。工作流按 REQUESTED → AUTHORIZING → INJECTING → DISCOVERING_PID → ATTACHING → ARTHAS_READY → ACTIVE 推进。等待用户选择本次发现返回的 PID。开始 Attach 前持久化 PID、命名空间与进程启动时间，Attach 和就绪检查共享最长两分钟的预算，并受会话剩余有效期约束。执行命令前再次校验 Pod、容器及 JVM 身份。命令通过本 Pod 内的回环地址执行白名单模板。

| 会话操作 | 方法与路径后缀 |
| --- | --- |
| 创建、列表 | POST、GET `/sessions` |
| 详情、状态与候选 PID | GET `/sessions/{id}`、`/sessions/{id}/status` |
| 选择本次发现的 PID | POST `/sessions/{id}/select` |
| 运行模板 | POST `/sessions/{id}/commands` |
| 取消、停止 | POST `/sessions/{id}/cancel`、`/sessions/{id}/stop` |

路径前缀为 `/api/v1/diagnostics/java`。写操作校验 Origin。Portal 权限点分为实例读取、会话读取、创建与选 PID、取消与停止、模板执行。读取及变更均按本人和当前授权范围复核。运行时通过服务端显式配置的 HTTPS 本地集群连接、专用凭据与命名空间授权运行。

停止、取消、超时和中断均由编排器处理。已经尝试 Attach 时先确认 Agent 监听归属和退出，并持久化清理检查点，再结束调试容器进程。清理结果不明确时保持 STOPPING 并重试，期间保留目标及端口占用。进程重启后从 SQLite 恢复清理。Pod 仍保留已退出的临时容器记录。部署默认关闭执行入口，试点参见[安装部署指南](../install-deployment.md#启用-java-运行时会话试点)。

### P3-01 JVM 会话证据

成功的 `jvm.info` 在会话执行锁内采集数值证据。解析按 Arthas 表格的分组及指标名匹配，只保存类加载、线程、可用处理器及待终结对象的整数指标。只把即时输出回送当前请求，持久化使用字段白名单。证据附会话 ID、集群、命名空间、Pod UID、容器 ID、PID、采集时刻和 SHA-256 摘要。摘要覆盖证据 ID、来源、指标和采集及失效时间，以摘要值为空的 Go JSON 序列化为输入。

`GET /api/v1/diagnostics/java/sessions/{id}/evidence` 沿用会话读取权限、当前资源范围和创建者校验。证据保留 7 天，每会话最多保留最近 100 条。读取过滤到期记录，Portal 每小时清理 SQLite 中的到期证据。Holmes 调查和任务级 MCP 接入跟踪 DC-JR-T09。

### Java 证据调查的访问边界

Session API 对每次请求创建独立的只读 MCP 工具。工具注册表仅包含 `read_java_session_evidence`，调用参数必须为空。Portal 在内存中执行 MCP 调用，Holmes 通过 SSE 暂停和继续协议接收结果。范围由会话所属集群和命名空间确定，使用现有共享 Holmes 及对应的范围模型绑定。模型发现只读取模型别名。Portal 在新增或修改绑定及发起调查前检查服务端工具、MCP 和 Runbook 状态。绑定校验失败时返回状态计数或接口兼容性信息。

Portal 分别在调查前、读取证据时和返回结论前复核当前登录、权限、会话归属及快照有效期。只传入用户选中的结构化 JVM 快照。响应包含判断、引用快照、证据缺口和人工复核建议。Portal 校验引用范围后才显示结果。

### P4 Alertmanager 建议与运行指标

告警源通过已授权的 Alertmanager 轮询写入快照。发起建议端点按告警的来源 ID 和记录 ID 读取当前活跃快照，校验连接器、业务、命名空间和 Java 读取权限，再用定向 Kubernetes 只读请求匹配 Pod UID、容器 ID 与 Java 候选。源配置决定集群。客户端确认后，Portal 重新核对该目标与创建权限。普通 Session Orchestrator 在注入和 Attach 前再次核对告警、目标与权限。建议阶段没有集群副作用。

单 API 实例上限为 4 个并发建议或确认核对，60 秒滚动窗口允许 6 个确认尝试进入会话编排。既有会话并发限制及同目标唯一占用继续生效。确认成功后记录告警来源、记录 ID 及会话 ID。采集端点以独立 Bearer Token 授权，按 SQLite 会话状态及证据保留数据输出固定标签的聚合值。


### JVM 命名空间权限与操作审计

JVM 实例页从 Kubernetes 集群管理的命名空间归属取得候选，取集群库存和账号查看权限的交集。同名命名空间以集群 ID 区分。接口重新校验当前归属和业务线。读取与写入授权必须命中同一业务线。撤销归属与撤销相关 JVM 角色授权在同一事务内完成，保留该命名空间的其他业务线权限。重新关联后需重新授权。

新会话不使用审批单。JVM 查看、读取本人会话、发起与选择进程、执行命令、结束本人会话、证据调查及操作审计分别授权。授权通过后仍校验执行器、部署安全门禁、容器身份、范围策略、TTL 及容量。会话创建固定允许的业务线与镜像版本，注入和 Attach 阶段再次核对身份及权限。原审批记录留在数据库。已运行会话的访问受当前权限约束，由执行器继续处理到期和清理。

JVM 操作记录按操作人、集群、命名空间、业务线、Pod UID、容器、PID、会话、命令和结果持久化。执行前先写入记录。实际命令由后端模板生成，审计不保存命令输出或凭据。管理员可审计历史记录，委派审计只能查询当前授权且匹配记录中业务线的范围。

[命名空间权限与审计原型](jvm-namespace-permissions.html)

### Java 发现规则与运行策略

管理员可发布全局或命名空间规则集。已发布配置与恢复继承记录保存在 SQLite，发布时同时检查作用域与生效版本。实例列表和告警目标核对共享求值规则。运行策略页读取实际能力与审批状态。


### Pod 标签过滤与候选识别

JVM 实例的 Pod 标签过滤使用单条 key=value 等值条件，在 Kubernetes 分页前应用。识别规则仍按首条命中，负责判定候选。已指定的业务容器和排除名单优先。多容器 Pod 可用与容器名完全一致的 app.kubernetes.io/name 或 app 定位；目标仍有歧义时，预览显示命中规则及待定位状态。

### 诊断任务独立读取

诊断任务列表、状态和证据通过 SQLite 读取，按当前账号和授权范围过滤。执行器未配置或处于仅恢复模式时，历史仍可读。工作台只开放当前运行时和权限允许的操作。

### Arthas 调试镜像平台配置

镜像发布记录决定新会话可使用的 digest。发布、继承和回滚均改变范围内生效版本。

#### 当前实现

`deploy/arthas-debug/Dockerfile` 从官方 Release 下载固定版本 Arthas 4.3.4，解包后检查会话依赖的四个 JAR。OCI 版本标签与官方包版本一致。构建方通过 `DEBUG_BASE_IMAGE` 指定 JDK 21 基础镜像，可使用仓库标签。部署侧通过 `JAVA_RUNTIME_DEBUG_IMAGE` 选择包含 JAR 和诊断脚本的调试镜像，使用 `registry/repository@sha256:<digest>`，运行时没有在线下载 JAR 的步骤。

#### 页面和配置

「Arthas 工作台 → 运行策略 → Arthas 调试镜像」提供镜像清单、发布配置、版本历史，显示生效镜像、来源和版本。共享清单记录 digest、Arthas/JDK 版本、架构和登记信息。具备目标范围权限的账号直接发布。回滚和恢复继承追加新版本，历史记录目标镜像、回滚来源、操作者、时间及说明。范围解析依次取命名空间、集群、全局和部署默认。

#### 权限与持久化

- 镜像登记使用全局权限 `diagnosis.java-runtime.image.register`。命名空间发布和回滚分别使用 `diagnosis.java-runtime.image.publish`、`diagnosis.java-runtime.image.rollback`，同时检查目标命名空间的 Java Runtime 读取权限。集群和全局使用 `diagnosis.java-runtime.image.cluster.{publish,rollback}` 与 `diagnosis.java-runtime.image.global.{publish,rollback}`。Java Runtime 导航入口使用 Java Runtime 读取权限。
- 服务端从 SQLite 清单校验镜像并原子写入版本，基于当前版本拒绝并发覆盖。清单登记仅检验格式和元数据。实际制品验证在 CI 或隔离验证环境完成。
- 升级时保留已有有效版本及版本号，并将已配置的遗留镜像清单导入 SQLite。旧待审和驳回记录保留在数据库中。
- 新会话按服务端生效配置固定镜像 digest 和配置版本。执行连接、会话门禁及命名空间权限继续独立校验。运行中的会话按快照完成和清理。

[Arthas 镜像交互原型](arthas-image-policy.html)

版本历史按范围展示版本来源、镜像、操作人和时间，支持查询、详情和回滚对比。历史版本删除使用全局、集群、命名空间各自的独立权限，并在同一写入校验当前版本与目标归属。删除留痕独立返回，原版本与回滚引用持续可追溯，仓库制品和生效版本继续可用。

### 运行时总览与查询恢复

以[确认的完整交互原型](java-runtime.html)为准。运行总览展示默认扫描页的候选与待定位数量、当前范围本人进行中和近 24 小时任务、近期任务、当前 Java 告警及范围能力。任务统计沿用最多 100 条本人可见记录。JVM 实例页负责候选和待定位明细；Pod 标签、页大小与游标在实例页使用。告警沿用 Alertmanager 目标核对与确认接口。

总览和 JVM 实例共享当前标签页按账号隔离的查询快照。快照须匹配当前授权范围、过滤条件和游标，限 15 分钟内只读回显。发现失败时总览显示统计缺失，任务仍可访问。分页游标过期时返回第一页。无权限及退出登录时清除缓存。

### Arthas 工作台运行策略与工作区校准

范围策略按集群和命名空间持久化，会话执行仍依赖部署安全门禁、执行器和用户权限。管理员可调整新会话 TTL（1–30 分钟）和活动会话上限（1–16），全局执行器上限仍独立校验。已开始的会话不受策略变更影响。配置查询不扫描 Pod；发现和 Holmes 状态表示适配器或绑定已配置，不代表实时健康检查通过。

### Java 运行策略控制台配置

控制台配置在线生效。创建会话时固定已核验的执行身份、目标连接指纹及修订版本。执行器停用、归属撤销或连接变更后阻止新操作。进程重启后的清理仅使用与原目标及身份一致的凭据。旧部署配置作为存量兼容路径，已存在的范围配置优先。

运行策略以服务端返回的会话执行状态为首屏结论。能力与策略、镜像和变更记录共用诊断范围，镜像发布范围单独选择。执行器默认引用当前集群连接凭据，逐项核验目标命名空间权限。自定义模式复用已有的范围级加密凭据存储。继承引用发生连接变更时待重新核验，命名空间解除归属后作废。会话实际启动继续受运行时准入策略控制。

范围能力沿用集群与命名空间选择器。管理端使用已接入的 Kubernetes API 地址和 CA，通过独立诊断 ServiceAccount 的身份核验与权限复查校验所选命名空间。凭据按范围及连接指纹加密保存，密钥沿用与 SQLite 同目录的集群凭据密钥。保存和停用使用版本条件更新，配置与审计历史在同一事务中写入。移除最后一项命名空间归属时清除该范围的凭据，并记录停用修订。

受管新会话使用控制台已发布的镜像。调试容器生成一次性会话凭据，执行器按固定协议启动 Arthas，目标 JVM 内按绝对期限关闭 Arthas。旧部署通道可用于历史会话清理。

证据调查复用现有 Holmes Pilot。发现模型、更新或发布范围绑定、发起调查之前核对共享服务的工具状态。服务端工具、MCP 或 Runbook 无法确认均关闭 Java 调查入口。Portal 仅通过现有暂停与继续协议提供当前任务所选的 JVM 证据。

### Arthas 控制台统一配置

平台发布记录决定新会话使用的镜像。控制台按命名空间、集群、全局依次解析，已有有效版本直接复用。标准运行器完成会话认证和到期清理。镜像拉取和运行器启动失败进入任务详情。[交互原型](arthas-console-managed.html)

### Arthas 工作台布局迭代

新版[完整交互原型](java-runtime.html)按诊断与配置审计两组组织六个菜单。真实 Portal 复用现有路由、实例目标身份校验、策略和证据 API。实例续接严格匹配集群、命名空间、Pod UID、容器名与 Container ID。命令原始输出仅在当前视图内保留，结果摘要只展示现有接口提供的结构化快照字段。镜像历史保留操作人、版本和完整 digest；收起后仅显示短摘要。审计跳转到会话时由服务端再次授权。

## JVM 堆快照与 Arthas 控制窗口

[交互原型](java-runtime-heap.html)覆盖会话采集、路径设置、下载、控制窗口和审计。快照文件写入目标 JVM 容器，平台持久化状态与文件身份，文件字节经活动调试容器流式传输。会话结束后保留历史记录，下载在会话有效期间完成。服务端重新核对 Pod、容器、进程启动时间、文件指纹和 HPROF 文件头。

控制窗口仅接受 `jvm`、`memory`、`dashboard -n 1` 和 `thread -n 3`。权限和审计沿用当前业务线及命名空间绑定。快照内容不进入 AI 证据。下载最长 5 分钟，API HTTPRoute 配置 310 秒请求及 305 秒后端时限。

## Arthas 会话有效期

运行策略新增「会话有效期」。管理员按应用、集群、环境或全局设置 1–30 分钟的整数。预览和创建会话共用解析顺序。未匹配新规则时，已有命名空间设置作为兼容回退，最后使用平台默认 15 分钟。应用规则以集群、命名空间和应用名称定位，环境通过集群登记解析。应用身份由服务端从实时 Pod 的 `app.kubernetes.io/name` 或可识别的控制器解析。管理规则使用修订号，新增、修改和恢复继承写操作审计。创建会话时事务再次核对命中修订并记录策略快照，到期清理由现有生命周期处理。

## 统一分页接入

最近诊断、诊断任务及各列表统一调用共享分页。Arthas 任务支持条数设置，筛选后回到第一页。实例扫描的 limit 仍由发现查询设置管理。 组件规范与验收见[前端 UI 统一分页](../portal-ui/design.md#统一分页子功能)，[交互原型](../portal-ui/pagination.html)。

## JVM 操作记录分页

JVM 操作记录改为服务端页码分页，调用统一分页组件。列表和总数复用包含集群、命名空间、历史业务授权、操作、结果、关键词的同一 SQL 条件，并在一个只读快照中查询。按操作 ID 倒序展示。旧 before 游标请求保留兼容。

[共享分页交互原型](../portal-ui/pagination.html#jvm-operations)

## 诊断任务与 JVM 实例分页

两页复用统一分页组件，默认显示 10 条。诊断任务基于现有 API 返回的任务窗口做列表分页，搜索覆盖这批已读取的任务。JVM 实例在 Kubernetes 游标扫描结果内对候选与待定位容器分页，展示批内页数和匹配数，翻完一批继续下一批。页码、条数及筛选随地址保存。

[统一分页交互原型](../portal-ui/pagination.html#jvm-instances)
