# 诊断控制台 · 开发任务

[设计方案](design.md) · [PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

<a id="zabbix-113"></a>

## DC-T113 · Zabbix 活动告警调查

**调查策略可配置**　原 45/120/150/180/10 秒及并发 4 均为默认值。管理入口为 [AI 服务 → 调查超时设置](../system-management/ai-service-workspace.html#/ai?tab=timeouts)。新认领任务固定同一策略修订，现有任务不因保存而改变租约或超时。详情不硬编码当前执行时长。

**一键分析模型异常恢复（2026-12-29）**　抽取 Holmes 有效模型解析与共享后台 ChatRCA 调用；RCA worker 将安全错误分类写入运行历史并输出脱敏结构化日志。UI 复用错误文案与现有重试权限、证据门禁。对 45 秒同步、120 秒后台调用、150 秒任务和 180 秒租约进行联动约束。

由 zabbix_investigation.go 解析主机身份和证据，复用调查队列、证据表、Holmes、决策快照和评审版本。工作线程在采集和模型调用前后再次校验权限和来源。

复用调查任务、取证、RCA 运行与工作流修订接口。选择历史运行保留原始证据。主机补采成功后用 prepare=1 打开本轮证据，防止误用旧运行的选择。

沿用调查请求、RCA 轮询、证据列表和修订接口。任务变化时刷新当前视图；轮询读取出错时在概览提供手动刷新。保留触发器归属和 30 分钟时效校验。

[DC-D113](design.md#zabbix-113) · [DC-R113](00-prd.md#zabbix-113) · [DC-P113](01-pages.md#zabbix-113) · [DC-F113](02-features.md#zabbix-113) · [DC-US113](03-user-stories.md#zabbix-113) · [DC-UT113](05-unit-test-cases.md#zabbix-113) · [Zabbix 调查演练](../portal-ui/aiops-workspace.html#zabbix)

<a id="roadmap-112"></a>

## DC-T112 · 事件 RCA 与可验证决策树

由 decision.go、decision_versions.go 和 decision_quality.go 完成验证、版本与汇总。通过 OpenAPI 生成前端调用，再由 incident-rca.ts 绑定页面。

[DC-D112](design.md#roadmap-112) · [DC-R112](00-prd.md#roadmap-112) · [DC-P112](01-pages.md#roadmap-112) · [DC-F112](02-features.md#roadmap-112) · [DC-US112](03-user-stories.md#roadmap-112) · [DC-UT112](05-unit-test-cases.md#roadmap-112) · [迭代路线演练](../portal-ui/aiops-workspace.html#rca)

<a id="six-layers-v3"></a>

**V3.1 · 调查证据与处置**　按部署说明复核配置与回退。拒绝过期会话、替换容器、错误业务和旧证据。模拟缺失时仍应显示原有 RCA。 [接入与验证](../install-deployment.md#v31)

**V3 迭代实现 · 告警调查与复核**　incident/investigation.go 负责认领，bridge.go 固化线索，delivery.go 处理通知。沿用原评分、审核与发布。 [配置、边界与回退](../install-deployment.md#v3-rollout)

## 告警到事件 RCA · DC-T100 · V3 规划

P0 在 incident 域增加调查关联与查询，复用 rca_store、rca_workflow 和现有队列。接通 Webhook 与告警读模型，补来源去重、版本冲突和超时恢复测试。P1 接入受控工具证据。

[交互演练](../portal-ui/aiops-workspace.html#alerts) · [总体设计](../diagnosis-console/design.md#six-layers-v3) · [DC-P100](01-pages.md#six-layers-v3) → [DC-F100](02-features.md#six-layers-v3) → [DC-US100](03-user-stories.md#six-layers-v3) → [DC-T100](04-development-tasks.md#six-layers-v3) → [DC-UT100](05-unit-test-cases.md#six-layers-v3)

覆盖诊断总览、故障事件、原有诊断结果、证据与复核、拓扑、AI 分析和诊断策略。总览采用聚合后的全量统计与最近诊断分页，数据源配置归[资源管理](../resource-management/design.md)。

<a id="rca-99"></a>

## 事件 RCA 多候选评审与验证 · DC-T99

复用 `loadIncidentWorkspace` 和 `loadRcaPage`。创建成功后按返回的事件 ID 跳转。采集携带故障版本并重读证据。`RCAAccess` 独立返回授权状态，继续由后端校验每次写入。

在 `api/internal/diagnosis/incident` 的 queueRun、worker、rankOptions、workflowRCA 和 amendRun 串联快照、模型、评分、审计与事务。复用 `diagnostic_rca_revision`，增量表 `diagnostic_rca_comparison` 保存 run_id 和事件版本。上线前备份 SQLite，先升级全部 API/worker 再开放 Web 入口，避免旧 worker 消费比较任务。撤回入口前排空比较队列，保留新数据和服务端写保护。前端入口 `incident-rca.ts`、`incident-review.ts`、`release-check.ts` 共用生成的客户端。依赖 [SM-T99](../system-management/04-development-tasks.md#rca-99) 与 [OK-T99](../operations-knowledge/04-development-tasks.md#rca-99)。

[DC-P99](01-pages.md#rca-99) → [DC-F99](02-features.md#rca-99) → [DC-US99](03-user-stories.md#rca-99) → [DC-T99](04-development-tasks.md#rca-99) → [DC-UT99](05-unit-test-cases.md#rca-99)

<a id="current-98"></a>

## 事件诊断与历史回溯（当前版本）

联查 api/internal/diagnosis/incident、portal/archive.go 与 web/src/views/diagnosis。核对归档冲突、证据引用、策略去重及无模型分支。

[DC-P98](01-pages.md#current-98) → [DC-F98](02-features.md#current-98) → [DC-US98](03-user-stories.md#current-98) → [DC-T98](04-development-tasks.md#current-98) → [DC-UT98](05-unit-test-cases.md#current-98) · [交互原型](prototype.html)

> 下文与本节冲突的旧引擎接入、实时诊断结果和在线复核流程已退役。存量升级见[迁移清单](../install-deployment.md#存量实例切换清单)。

## 最近诊断分页

将最近诊断列表与侧边工作台接入现有诊断总览，复用 Finding 证据与复核、事件 RCA 等功能。保留完整详情链接、权限、取消和返回状态。

| 任务 | 改动 | 验收 |
| --- | --- | --- |
| DWL-DEV-01 | 诊断聚合暴露完整有序记录，解析页和页容量 | DWL-TC-01、DWL-TC-02 |
| DWL-DEV-02 | 总览接入审计式页脚，局部翻页、URL 与详情返回同步 | DWL-TC-03、DWL-TC-04 |

## 统一诊断总览

| 任务 | 实施位置 | 依赖 |
| --- | --- | --- |
| D1 数据源路由迁移 | resource-routes、portal-navigation、app、diagnostic-settings | 复用管理组件与能力信号 |
| D2 统一记录集和有界分页 | domain/unified-diagnostics、views/diagnosis/unified-overview | 四类诊断来源的受权列表或快照 |
| D3 渲染与导航恢复 | unified-overview、app、诊断样式 | D2 |
| D4 回归 | web/tests、web/e2e 与可点击原型 | D1–D3 |
| D5 页面重构 | 总览模板与独立样式 | 分析卡前置，校对桌面、窄屏、空态和失败态 |
| D6 视图参数与回链 | unified-diagnostics、详情回链 | 校验趋势日数，集群、级别及趋势窗均可恢复 |
| D7 布局和交互回归 | 单元测试、Portal E2E、HTML 原型 | 验证历史记录可见、图表时间窗、日期读数与窄屏记录卡 |
| D8 UTC+8 聚合 | `domain/unified-diagnostics.ts` | 调整日界线，验证首日、下一日、无时间戳和未来时间 |
| D9 趋势局部更新 | `unified-trend.ts`、`unified-overview.ts` | 共享轴、比例堆叠、日期键盘、范围切片和回链同步 |
| D10 分布与响应式 | `unified-overview.css`、Portal E2E | 以真实像素校验柱体基线、环图分段比例和移动端图内滚动 |

## 诊断结果与详情

[PRD v1.2](00-prd.md#诊断结果与详情) · [用户故事](03-user-stories.md#诊断结果与详情) · [测试用例](05-unit-test-cases.md#诊断结果与详情) · [HTML 原型](finding-review.html)

DC-T01 至 DC-T04 保留最初设计与验收记录。DC-T05 基于已具备跨实例范围查询、资源范围权限和详情内复核的现行实现。

### DC-T01

**环境默认范围与筛选联动** · [DC-US01](03-user-stories.md#dc-us01) · 页面 [DC-P01](01-pages.md#dc-p01)

- 前端在 `web/src/domain/filters.ts` 维护 URL 与查询参数的映射，在诊断列表入口和现有筛选组件接入环境、业务、集群名称、实例。无参数显示「全部环境（ALL）」。仅某个具体实例被显式选中时，列表限定到它。变更上游后保留仍有效的筛选，并将已经无效的下游范围和分页游标清除。「清除筛选」清除结果条件，保留集群范围。
- API 对列表和汇总新增 `cluster=*` 聚合范围，可同时传入 `environment`、`business`、`group`。维护 API 契约和生成的客户端类型。省略 `cluster` 的原 API 请求仍进入 `local`，显式实例继续按原方式授权。后端以已有集群与命名空间读取权限约束选项和结果，不能通过传入非法条件扩大范围。
- 完成条件：默认、具体环境与具体实例三种范围均能刷新复现，空条件回到首页，显式未知实例或无权范围沿用错误反馈。[DC-UT01](05-unit-test-cases.md#dc-ut01)

### DC-T02

**范围内的列表、汇总、分页和详情** · [DC-US02](03-user-stories.md#dc-us02) · 页面 [DC-P01](01-pages.md#dc-p01)、[DC-P02](01-pages.md#dc-p02)

- 依赖 DC-T01 的范围契约。复用现有诊断数据及权限检查，给列表与汇总应用相同的范围、命名空间、资源类型和严重级别条件；汇总统计全部匹配记录。保留现有时间与 ID 排序规则，跨实例增加稳定的实例比较条件，避免相同 ID、相同时间跨页遗漏或重复。
- 表格显示记录所属实例。按实例和 ID 生成详情链接，继续使用既有详情权限和后续操作。命名空间选项合并当前范围可读名称，资源类型选项保持与范围一致。
- 查询范围内无符合项时显示空状态；来源失败时沿用可重试错误，不显示看似完整的部分汇总。保留现有单实例采集状态表述和登录入口。前端忽略过期请求响应。
- 完成条件：两实例同名记录可分别进入详情，流程通过筛选、聚合、跨页和授权回归。[DC-UT02](05-unit-test-cases.md#dc-ut02)

### DC-T03

**三级说明交互** · [DC-US03](03-user-stories.md#dc-us03) · 页面 [DC-P01](01-pages.md#dc-p01)

- 在现有诊断汇总条中保留总数及颜色编码，将严重、警告、信息的标签设为可聚焦的说明入口，使用 PRD 文案和现有级别键。保持读数、标签和表格范围的关系。
- 悬停和聚焦显示说明，点按可展开或关闭，Escape 关闭后焦点留在当前入口。提供语义按钮、可辨认焦点及屏幕阅读器可读的说明；在窄屏上保持文字可完整阅读。
- 完成条件：三个标签的说明及示例和 PRD 一致，鼠标、键盘、触屏操作均可验证，操作不触发诊断筛选。[DC-UT03](05-unit-test-cases.md#dc-ut03)

### 开发检查点

先确认本页与 [PRD](00-prd.md#诊断结果与详情)、[页面](01-pages.md#诊断结果与详情)、[功能](02-features.md#诊断结果与详情)、[用户故事](03-user-stories.md#诊断结果与详情) 和 [原型](finding-review.html) 一致。编码结束后执行 Go 相关授权和诊断 API 测试、前端单元测试、类型检查、构建与浏览器回归。

### DC-T04

**详情内证据复核与独立发布** · [DC-US04](03-user-stories.md#dc-us04) · [DC-UT04](05-unit-test-cases.md#dc-ut04)

1. 更新详情原型，覆盖未启动、生成中、结构化结果、补充后重试、保存和发布预览。原始说明与证据区可同时阅读。
2. 复用当前诊断的关联证据采集和脱敏。后端为模型证据分配引用编号，验证返回结构和引用；只允许引用本次提供的证据。区分历史窗口、来源状态、人工输入及 Wiki 经验。模型异常独立返回。
3. 新增无写入的复核操作和带版本的保存操作；同一诊断跨实例隔离。详情以独立字段返回已保存的复核文本，保留原始说明及旧 API 的说明语义。
4. 将知识预览和发布接入现有 Wiki 权限、脱敏、版本及稳定编号。发布读取服务端已保存版本，页面与 API 分别校验权限，不修改诊断版本。
5. 替换弹窗为详情内复核面板。实现引用定位、原地重试、补充观察、可编辑保存和独立发布反馈。补充区从请求开始即可编辑。为同一复核面板保留一个有效请求，显式提交新的观察时取消旧请求，延迟到达的旧响应不更新页面。沿用现有复核接口。验证 API 测试、前端检查、浏览器端到端测试和文档契约。

### DC-T05

**统一证据折叠并完善复核超时恢复** · [DC-US05](03-user-stories.md#dc-us05) · [DC-UT05](05-unit-test-cases.md#dc-ut05)

1. 更新独立 HTML 原型，覆盖混合状态来源、四个折叠标题、引用定位和模拟超时后的重试。
2. 在 `web/src/views/diagnosis/correlation.ts` 为所有来源渲染原生折叠项和零结果说明。在 `finding-review.ts` 保留已有的信号定位，并处理信号缺失时的来源标题回退。
3. 复用现有 API 的配置及错误契约。模型等待默认 90 秒，允许设置 `FINDING_AI_PROVIDER_TIMEOUT=5s…120s`。复核总时限 180 秒，包含 Holmes 45 秒与 Engine 回退模型最多 120 秒。API 响应写入时限 185 秒。专用 HTTPRoute 请求时限 195 秒，后端请求时限 190 秒。
4. 浏览器覆盖四个来源及空态、精确和回退引用定位、三类超时反馈、观察保留及重试。Go 测试覆盖配置上下限、上游超时状态与同一观察重试。部署环境用真实上游模型验收。

## 故障事件、拓扑、AI 分析与策略

这里保留 V2 的分期范围、故障处置和相关验收。总览口径与入口以本文件上方的统一诊断总览为准。

[故事](03-user-stories.md#故障事件拓扑ai-分析与策略) · [测试](05-unit-test-cases.md#故障事件拓扑ai-分析与策略) · [契约](design.md#api-与数据模型)

| 编号 | 批次 | 实施与依赖 | 完成条件 |
| --- | --- | --- | --- |
| DC-T01 | P0 | 在 `web/src/views/diagnosis` 与 Portal 壳层增加总览、故障事件及详情路由。复用 Finding API、权限、聚合筛选和详情组件。 | 注册入口可访问。查询与返回链接保留范围。确认无模拟故障或状态冒充真实数据。 |
| DC-T02 | P0 依赖 | 核验已有 PR #108。关联证据统一默认折叠、AI 引用定位以及模型请求超时并入部署验收。 | 在最终集成分支回归全部工具、无证据、权限和部分可用场景。 |
| DC-T03 | P1 | 新建 `api/internal/diagnosis/incident`，SQLite 加法迁移、领域状态机及审计，目录注册权限。依赖 T01。 | 人工创建、读取、流转及事务用例通过，既有 Finding API 兼容。 |
| DC-T04 | P1 | 抽出来源适配器接入现有 correlation/采集，定义资源映射和重放机制，开发归并队列与人工拆分。依赖 T03。 | 重复/乱序、跨环境、活跃故障关联及部分失败用例通过。 |
| DC-T05 | P2 | 在 incident 下编排只读 RCA 任务，复用现有 Provider 和审查器，保存证据快照与版本。依赖 T02/T04。 | 取消、超时、并发和引用校验通过，旧版复核兼容。 |
| DC-T06 | P2 | 增加资源关系查询和图形工作区。依赖已授权的资源映射和 T04。 | 关系来源及置信度可追溯，可用/未知/部分覆盖清楚。 |
| DC-T07 | P3 | 接入 Zabbix 与云元数据，开发数据源状态和配置。依赖 T04 和资源映射。 | 使用测试环境真实账号验证只读查询、按范围接入和凭据轮换。 |
| DC-T08 | P3 | 策略配置、运行记录、冷却去重及自动触发。依赖 T05/T07。 | 并发更新冲突、禁用、冷却及审计通过。分环境启用试点。 |

T01、T03 与 T04 在 `feat/diagnostic-center-v2` 分支交付。T02 已随 [PR #108](https://github.com/abchw517/kube-aiops/pull/108) 合入开发基线。P1 的模块入口、数据源范围和试点验收见 [P1 交付说明](04-development-tasks.md#故障事件-p1-交付)。T05–T08 的代码与自动化验收见 [P2–P3 交付说明](04-development-tasks.md#诊断中心-p2p3-交付)。

## 故障事件 P1 交付

### 运维人员操作

1. 在「故障事件」打开「人工创建故障」，选择已授权的集群实例和命名空间，填写标题、级别和描述。可选填 Pod 或 Deployment。也可从现有 Finding 详情创建故障并保留来源链接。
2. 共享命名空间需要指定一个已登记且获授权的业务 ID。单一业务归属由服务端解析。生产和预发命名空间须完成业务归属。
3. 在详情展开「更新故障」，填写变更说明并提交。状态从待确认进入处理中、已恢复和已关闭。已恢复可转回处理中。详情时间线记录操作者、状态和原因。
4. 点击「采集证据」，系统按现有连接配置调用 Kubernetes 事件、Prometheus、Alertmanager 和 VictoriaLogs。资源一致且处在采集窗口内的信号由当前故障接收。已有归属的信号保留原关联。每类来源显示可用、部分可用、不可用或未启用。
5. 在详情选择同资源故障并归并，或选中证据快照拆分出新故障。拆分会移动该信号及其已有版本。归并后的来源故障可跳转至目标。归并要求来源与目标的资源身份和授权范围一致。

### 部署与授权

- 部署沿用持久化的 `AUTH_SQLITE_PATH`。启动时事务性创建 P1 的表与索引。数据库目录与 SQLite 写入权限按现有 Portal 部署管理。
- 按需设置 API 进程的 `DIAGNOSTIC_INCIDENT_ENVIRONMENTS`，值为以逗号分隔的稳定环境 ID，例如 `development,testing`。空值允许所有已登记环境。移出环境后，相关故障保留在数据库中，可在重新启用后读取。
- 平台管理员使用现有权限目录授予 `diagnosis.incident.list`、`diagnosis.incident.read`、`diagnosis.incident.create`、`diagnosis.incident.update` 和 `diagnosis.incident.correlate`。证据查询和采集另需 `diagnosis.evidence.read`。角色范围与故障实际的实例、命名空间、环境和业务归属匹配。
- 采集使用既有只读连接器。P1 适用已有登记的 Kubernetes 资源，资产型数据源和独立连接器推送认证仍按后续批次安排。真实来源的连通性与字段映射在试点环境验收。

### 写入与追溯

| 路径 | 约束 |
| --- | --- |
| POST `/api/v1/diagnostics/incidents` | 首次创建返回 201。同一调用方、相同键和请求体重试返回 200 及原故障 ID。键相同且输入变化返回 409。 |
| PATCH `/api/v1/diagnostics/incidents/{id}` | 使用当前版本的 `If-Match`。过期返回 412，非法流转返回 409。 |
| POST `/api/v1/diagnostics/incidents/{id}/collect` | 使用 `If-Match`。服务端按资源锚点调用原有相关性服务，经脱敏和权限复查后持久化。 |
| POST `/api/v1/diagnostics/incidents/{id}/merge` 与 `/split` | 使用目标故障版本，归并另传源版本。移动信号、快照与记录变更在一个 SQLite 事务中提交。 |

故障更新、时间线与操作审计同提交。操作审计遵循平台现有保留配置。相同来源记录重放按提供方标识及资源范围去重。Prometheus 采样按观测时间区分，Alertmanager 按指纹与本轮告警开始时间区分。较旧观测保留已写入的较新信号状态。

### 验收范围

契约、行为与权限由 Go 测试覆盖。浏览器使用测试数据验证人工创建、版本提交、状态更新、时间线和证据折叠。生产试点仍需验证四个连接器的真实端点、凭据权限及命名空间映射。

[PRD](00-prd.md#故障事件拓扑ai-分析与策略) · [开发任务](04-development-tasks.md#故障事件拓扑ai-分析与策略) · [测试用例](05-unit-test-cases.md#故障事件拓扑ai-分析与策略) · [OpenAPI](../../api/openapi.yaml)

## 诊断中心 P2–P3 交付

### 实现范围

| 任务 | 实现 |
| --- | --- |
| DC-T05 根因分析 | 可从故障详情发起独立 RCA，选择证据、补充人工观察、查看任务状态、取消或重试、跳转引用及保存修订版本。SQLite 保存输入、脱敏快照、租约和版本，复用集群已配置的模型。 |
| DC-T06 关联拓扑 | 展示上游、下游与主机监控映射。可登记或解除故障间关系及云资产关系。推断关系必须选择证据。跨实例查询检查两个节点的当前权限及证据所有权。 |
| DC-T07 数据源 | 配置、启停、服务端连接测试和资产同步。支持 Zabbix Host、阿里云 ECS、腾讯云 CVM。可从同步资产创建故障，或将资产关联到既有故障。 |
| DC-T08 策略 | 支持范围、故障级别、信号来源、冷却、并发和启停。策略模板为基于证据的只读 RCA。任务历史记录策略版本，经启用的环境才会触发。 |

### 部署配置

诊断中心沿用生产模式、SQLite、现有资源目录与身份体系。RCA 使用故障所属集群的模型配置。数据源密钥通过 API 容器内的只读 Secret 挂载提供，浏览器传递文件引用。

| API 环境变量 | 用途 |
| --- | --- |
| `DIAGNOSTIC_INCIDENT_ENVIRONMENTS` | P1–P3 的环境范围，沿用 P1 配置规则。 |
| `DIAGNOSTIC_POLICY_ENVIRONMENTS` | 逗号分隔的自动运行环境 ID。空值时策略可保存，调度保持停用。 |
| `DIAGNOSTIC_CREDENTIALS_DIR` | 已挂载的凭据目录绝对路径。文件引用使用该目录下的文件名。 |
| `DIAGNOSTIC_ZABBIX_ENDPOINTS` | 逗号分隔、精确匹配的 HTTPS JSON-RPC 地址。云厂商端点由适配器按地域生成。 |

凭据文件的 `scope` 使用 `environmentId/businessId/clusterId/namespace`，空业务保留分隔符。凭据中的 `kind`、`endpoint`、`region` 和 `assetIds` 约束可使用的数据源配置。`purpose` 为 `inventory` 或 `ingress`。Zabbix 使用 `token`，云资产盘点使用 `accessKeyId`、`accessKeySecret` 和可选的 `sessionToken`。连接器推送使用单独的 `token`。凭据自动重读，可在挂载内轮换同名文件。

```json
{
  "scope": "production/orders/ack-prod-01/prod-order",
  "kind": "zabbix",
  "endpoint": "https://monitor.example.test/api_jsonrpc.php",
  "region": "",
  "assetIds": ["10010"],
  "purpose": "inventory",
  "token": "<只读 Zabbix API Token>"
}
```

配置资产白名单后，数据源测试保存脱敏资产投影，并更新检查和同步时间。已登记资产可在拓扑中作为 `runs_on`、`depends_on` 等关系目标。资产推送使用 `POST /api/v1/diagnostics/ingress/{connectorId}/signals`，以连接器 Bearer 凭据和实例范围验证请求。调用方提交 `incidentId`、原生 `assetId`、每次告警生命周期稳定的 `externalId`、`state`、`observedAt` 和 `summary`。资产和故障必须已映射。重放及乱序输入沿用 P1 去重规则。

### 权限与故障恢复

- 权限目录中可分别授予 `diagnosis.rca.read/run/cancel/save`、`diagnosis.topology.read/write`、`diagnosis.connector.read/write/test` 及 `diagnosis.policy.read/write`。RCA 任务还需要原故障与证据可读。
- 模型输出的引用限于本次快照。只引用历史证据时结论降为证据不足。证据被移出原故障后不再向原故障公开旧分析内容。
- 服务重启后继续处理排队任务。已领取任务在租约过期后显示超时。取消、重放或策略版本变化后的迟到结果不能写入已完成结论。
- 策略只接受启用版本生效后新收集的活跃信号。变更或停用时取消旧版本的待运行任务，保留运行历史。自动诊断范围仅为模型分析。
- 拓扑的覆盖状态表示当前可访问的已登记关系，支持环路，并限制查询深度和节点数量。缺失的拓扑关系显示未知或覆盖不完整。

### 验收口径

自动化验证覆盖 RCA 去重、取消、超时、证据引用和历史版本，拓扑循环和权限裁剪，三种供应商的只读请求与凭据绑定，数据源权限错误和回放隔离，以及策略并发、版本和停用。浏览器回归覆盖七个诊断页面。

真实模型、生产数据源和凭据轮换仍通过对应环境试点验收。接口与前端类型以 [OpenAPI](../../api/openapi.yaml) 为准。

- [Zabbix Host API](https://www.zabbix.com/documentation/current/en/manual/api/reference/host/get)
- [阿里云 ECS DescribeInstances](https://www.alibabacloud.com/help/en/ecs/developer-reference/api-ecs-2014-05-26-describeinstances)
- [腾讯云 CVM 接口参考](https://main.qcloudimg.com/raw/document/intl/product/pdf/tencent-cloud_213_7217_en.pdf)

## Zabbix 问题与来源覆盖

数据源配置、连接校验和采集管理见[资源管理](../resource-management/design.md#zabbix-接入与同步)。

| 任务 | 代码位置 | 对应需求 |
| --- | --- | --- |
| DEV-04 API 契约与受权查询 | `api/internal/diagnosis/incident/zabbix.go`、`api/openapi.yaml` | PRD-01 至 06 |
| DEV-06 汇总、详情和状态口径 | `web/src/views/diagnosis/unified-overview.ts` | PRD-05、06 |

### Holmes 健康告警调查接入

从「AI 服务配置 → 新增范围绑定」选择已经接入的数据源。下文的文件方式适用于部署侧维护的绑定或兼容验证，日常新增 Portal 绑定在页面完成。

总览保留原始统计和数据源链接。Zabbix 与 Alertmanager 记录可在详情内发起一次同步调查。API 根据数据源 ID 和记录 ID 重新读取授权快照。Zabbix 以环境和业务授权，Alertmanager 还验证集群和命名空间。角色需要数据源读取和 `diagnosis.health.investigate`。关闭弹窗会终止浏览器请求。

在 Portal API 容器中通过 Secret 只读挂载 JSON 文件，将 `HOLMES_BINDINGS_FILE` 设为其绝对路径。每行绑定的 Holmes 服务应部署在客户环境中，工具凭据的读取权限须与该行范围一致。下例使用虚构的实例 ID，接入时取自对应告警的 sourceId。可选 apiKey 通过 X-API-Key 传给内部网关。可选 model 使用 Holmes 的模型配置名。

```json
[
  {"source":"zabbix","sourceId":"zbx-prod","environmentId":"prod","businessId":"orders","endpoint":"https://holmes-orders.internal"},
  {"source":"alertmanager","sourceId":"am-prod","environmentId":"prod","businessId":"orders","clusterId":"prod-sh-01","namespace":"orders","endpoint":"https://holmes-orders-ns.internal"}
]
```

Go 客户端调用 POST /api/chat，读取 analysis，同步超时默认 45 秒（全局配置）。缺少精确匹配时返回 HOLMES_SCOPE_UNCONFIGURED。移除绑定可关闭对应范围的新调查。首轮交付采用同步文本结果，调查历史、SSE 工具轨迹、人工保存和知识草稿见后续任务。

现有 Finding 的 assess 和 enhance 共用同一适配器。Finding 绑定使用 source=finding、sourceId=clusterId 和实际 namespace，environmentId/businessId 取空字符串。assess 使用结构化输出及已有引用检查。现有事件 RCA 使用 source=incident、sourceId=clusterId 及事件的环境、业务、集群、命名空间。已有模型配置仍作为复核和 RCA 的可用性前提，未绑定或上游请求失败时调用既有模型。

在已有内部 Holmes 服务及测试绑定文件就绪后，可在试点环境挂载绑定。保留目录挂载可接收 Secret 更新。更新绑定与 API 部署可独立回滚。

```bash
kubectl -n kube-aiops-system create secret generic kube-aiops-holmes-bindings --from-file=bindings.json=./bindings.json --dry-run=client -o yaml | kubectl apply -f -
kubectl -n kube-aiops-system patch deployment kube-aiops-api --type=strategic --patch-file deploy/examples/holmes/api-bindings.patch
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api
```

## 诊断助手与 AI 深度调查

**DC-T90-E**　维护 web/src/domain/assistant-skills.ts 的权限投影和分派，agent-data.ts 的证据及问答查询，agent-platform.ts 的资源、系统和 JVM 只读查询。unified-overview.ts 使用记录在完整集合中的索引，分页后仍带入原始对象。与 Portal 共用 API 客户端及知识请求，保持现有 API 契约。

排查故障时先读取业务响应的错误码，再按路径比对 API、Holmes 和网关日志。同步升级 API、Web 和 HTTPRoute；健康告警调用默认 45 秒（可配置），HTTPRoute 后端/请求上限为 130／135 秒，Finding 走独立的 180／190／195 秒窗口。

**DC-T90**

告警组件 `web/src/views/diagnosis/health-investigation.ts` 调用 `POST /api/v1/diagnostics/health/{source}/{sourceId}/{id}/investigate`。Finding 继续使用 `/api/v1/admin/finding-analysis` 的 `assess` 和 `chat`。故障事件走既有 RCA 路由。联调重点为受控绑定、真实告警和模型回退，见[部署指南](../install-deployment.md#部署-holmesgpt)。

[测试用例](05-unit-test-cases.md#诊断助手与-ai-深度调查)

- DC-T90-A 汇总使用 `web/src/domain/unified-diagnostics.ts`，再由 `unified-overview.ts` 与 `recent-records.ts` 展示；专用统计和详情复用接入工作区的数据。
- DC-T90-B 服务端以 `webhook.go` 获取告警，`health_investigation.go` 校验来源权限与绑定。保持 `finding_review.go`、Holmes 错误码和 `deploy/api/httproute.yaml` 的等待时限契约。


## Java 运行时诊断开发任务（P1–P4）

| ID | 阶段 | 任务 | 完成条件 |
| --- | --- | --- | --- |
| DC-JR-T01 | P1 | Kubernetes Pod/Container Java 候选发现 | 真实集群只读发现、授权范围过滤、分页及 UID 稳定性测试 |
| DC-JR-T02 | P1 | JVM 实例列表/详情和诊断入口 | 页面接入真实 API，发现不注入 |
| DC-JR-T03 | P2 | SQLite Session/Evidence/Audit schema 与迁移 | 幂等迁移、并发更新、TTL 清理、备份恢复测试 |
| DC-JR-T04 | P2 | Ephemeral Container Manager | 追加前重新 GET Pod；冲突重试；镜像 digest 校验；RBAC/PSA/SELinux 现场测试 |
| DC-JR-T05 | P2 | JVM PID 发现与 Arthas Attach Adapter | Java 8/21、containerd、UID/GID、Mount/PID namespace 测试 |
| DC-JR-T06 | P2 | PortForward/Terminal 生命周期 | WebSocket 鉴权、连接上限、断线清理、后端重启恢复 |
| DC-JR-T07 | P2 | Arthas 命令模板执行 | allowlist、时长/字节/并发限制和停止测试 |
| DC-JR-T08 | P3 | Evidence sanitizer 和存储 | 敏感字段脱敏、哈希、来源关联、保留期测试 |
| DC-JR-T09 | P3 | HolmesGPT 任务级 MCP 代理 | 任务范围工具 allowlist、会话失效撤权、Holmes 不持有 K8s 凭据 |
| DC-JR-T10 | P4 | 告警联动与运行指标 | 仅生成建议，人工确认后执行；限流、审计和告警测试 |
| DC-JR-T11 | P1–P4 | UI、OpenAPI、RBAC catalog、浏览器 E2E | 导航、权限点、契约生成、全流程 E2E 通过 |

当前分支的领域安全契约覆盖目标格式、命令 allowlist、TTL 和状态转换；以上运行时任务不得仅凭领域测试标记完成。需要先实现并在支持的 Kubernetes 测试集群完成现场验收。


### P1 实现进展（2026-12-03）

- DC-JR-T01：已提交 Kubernetes namespaced Pod 只读发现、Java 候选识别、分页、Container ID/Pod UID 输出及测试。实例列表与告警目标匹配共用 `language_type=java` 规则。OpenAPI 和 Portal 实例详情同步展示标签来源。真实集群的 Java 8/21 镜像和自定义镜像留待现场验收。
- DC-JR-T02：已提交 Portal API、权限目录项、OpenAPI/TypeScript Client、导航和实例列表页面；实例详情当前是列表内折叠信息，正式独立详情 API/诊断入口仍待后续迭代。
- P2–P4 任务尚未完成，不得将本轮 P1 交付描述为 Arthas 已可执行。


### P2-01 / P2-02 实现进展（2026-12-03）

- 已新增 SQLite `java_runtime_sessions` 表，保存会话目标身份、操作者、状态、创建/更新时间、过期时间及结构化会话文档；索引覆盖操作者时间线和 TTL 查询。
- 活跃会话通过部分唯一索引限制同一 cluster/namespace/Pod UID/container 只能有一个活动会话；Pod UID 是身份键，Pod 名称复用不会错误继承旧会话。
- 新增 actor-scoped Repository：创建、读取、列表和状态转换。读取与转换均要求 actor 匹配；状态转换使用事务与 compare-and-swap 条件，旧状态重放返回冲突。
- 新增 Session Manager：默认 TTL 15 分钟，允许 1–30 分钟；目标身份和操作者校验；过期会话不能继续进入执行流程；命令执行仍未连接 RuntimeAdapter。
- 新增 SQLite 持久化、跨操作者访问、活动目标并发锁、终态释放锁、状态转换冲突、TTL 和原始命令拒绝测试。
- 当前完成的是 P2 会话元数据基础，不代表 Evidence/Audit、过期回收 worker、Ephemeral Container、PID/Attach 或 PortForward 已完成。


### P2 会话生命周期安全补充

- SQLite Repository 创建时再次校验目标身份、操作者、状态和 1–30 分钟 TTL，避免绕过 Manager 直接写入不完整会话。
- Manager 在创建、读取和列表操作前触发按请求回收，仅将尚未进入运行时副作用阶段的 `REQUESTED/AUTHORIZING` 过期会话标记为 `TIMED_OUT` 并释放唯一锁；`INJECTING/ATTACHING/ACTIVE` 等状态不会被自动改成终态，必须先执行显式资源清理，再转为终态。这是按请求触发的回收，不是后台定时 worker。
- 失败详情使用统一诊断文本脱敏器处理，限制 256 字节并规整控制字符，避免将 token、password 或 Bearer 凭据写入会话记录。
- 后台周期回收、证据表、操作审计联动和执行器资源清理仍未完成。


### P2 Ephemeral Container 注入基础进展

- 已新增 Kubernetes `VerifyJavaTarget`：重新读取 Pod，核对 Pod UID、Namespace、Pod 名、容器名、Container ID、Running 状态及 ResourceVersion。
- 已新增 `InjectJavaDebugContainer`：调试镜像必须由服务端配置且固定 `sha256` digest；追加前检查现有 Ephemeral Container 名称和 ResourceVersion；通过 `ephemeralcontainers` 子资源 Strategic Merge Patch 追加，携带 UID/ResourceVersion 前置条件。
- 调试容器采用非 privileged、禁止 privilege escalation、drop ALL capabilities、RuntimeDefault seccomp；不自动重试不确定的写入结果，避免重复注入。
- 当前只完成注入请求构造和拒绝路径测试；尚未接入 Session Manager API，也未完成调试容器 PID 发现、Arthas Attach、停止清理、端口转发及真实集群 PodSecurity/SELinux 验收。


### P2-06 调试镜像与进程发现实现记录

- 新增 deploy/arthas-debug/Dockerfile：离线 Arthas 4.3.4 安装包 SHA256 校验、JDK 21 基础镜像构建参数、非 root 默认用户。基础镜像 digest 由构建流程提供，目前 Dockerfile 不强制校验该参数；尚未构建或发布镜像。
- 新增 discover-jvm.sh：只读扫描 /proc，输出可见 Java 进程 PID、PID namespace、mount namespace；不输出环境变量或命令行；最多 100 条候选，达到上限退出 3。权限不足可能漏报，候选不代表目标容器归属已确认。
- 不自动选择 PID，不执行 Attach，不开放 Shell。后续必须校验容器归属、进程启动时间、UID/GID、namespace 和会话目标，且对不可见 JVM 明确报错。
- 实际 Attach、镜像构建验证、集群联调及三轮全量回归均未完成。


### P2-07 Kubernetes WebSocket Streaming 与目标运行身份（2026-12-03）

- 新增 `api/internal/kubernetes/java_exec_stream.go`：使用 Kubernetes WebSocket remotecommand `v5.channel.k8s.io`，仅允许 HTTPS；通过 CA 与 Bearer Token/客户端证书认证；连接建立有超时，支持 Context 取消，帧大小限制为 1 MiB，stdout/stderr/error/close 通道分离。
- 当前开放的远程命令只有固定的 `/opt/kube-aiops/discover-jvm.sh`，参数由服务端构造，不接受 Shell 字符串或用户任意命令。发现输出仍受 Discovery Executor 的总字节数、执行时限和 PID 解析约束。
- 新增 `KubernetesDiscoveryTransport`：检查目标 cluster 与配置集群一致，执行前重新验证 Pod UID、Container ID、容器运行状态，再进入会话专属的 `arthas-<session-id>` Ephemeral Container。目标验证失败时不执行远程命令。
- Attach 必须以目标 JVM 的有效 UID/GID 运行。验证逻辑按 Kubernetes 语义分别解析 Pod 与 Container SecurityContext：容器级 runAsUser/runAsGroup 分别覆盖 Pod 默认值；没有显式有效 runAsUser 时 fail closed，不以固定 65532 或 root 猜测目标身份。Ephemeral Container 注入时复制有效 UID/GID，并保留非特权、drop ALL capabilities、RuntimeDefault seccomp。
- 构建时从官方 Release 下载并解包 Arthas 4.3.4，检查会话依赖的四个 JAR。构建方通过 `DEBUG_BASE_IMAGE` 指定 JDK 21 基础镜像，部署引用构建产物的 digest。
- 新增 HTTPS WebSocket 测试服务器、通道转发、目标拒绝、取消、Pod/Container 身份校验、UID/GID 优先级和会话绑定测试。

**当前边界：** 以上完成的是固定 JVM 发现命令的 Kubernetes Streaming Transport 与安全身份适配，不等于 Arthas Attach、Terminal、PortForward、命令工作台或停止清理已完成。仍需在 Kubernetes v1.36.4 + containerd 的真实集群验证 Ephemeral Container targetContainerName、跨 PID/Mount Namespace、Java 8/21 Attach、网络策略和 PSA/SELinux；随后才能继续实现 Attach/Ready/PortForward。

### DC-JR-T12 Arthas 工作台原型对齐

- 在 `page-registry.ts` 注册 Arthas 工作台分组，在 `diagnostic-routes.ts` 解析六个入口、会话诊断和旧链接。
- 在 `java-runtime.ts` 拆分范围发现、总览统计、实例详情、分组筛选与任务历史。在 `java-runtime-sessions.ts` 实现创建向导、会话状态、只读模板及证据操作。
- 验收使用前端测试、浏览器 API 夹具，以及真实 Go Portal API 配合本地运行时、Alertmanager 与 Holmes 夹具。对应 DC-JR-UT12。

### P2-08 Arthas Attach、Ready Check 与模板执行（2026-12-03）

- 调试容器内通过 `java -jar /opt/arthas/arthas-boot.jar --attach-only` 启动 Agent；固定 `--target-ip 127.0.0.1`、`--http-port -1`，关闭 HTTP 管理端口，只在 Pod 网络命名空间内启用 Telnet。Attach 命令不经 Shell。
- 每个 Session 分配 30000–39999 范围内的独立 Telnet 端口；SQLite 按 cluster/namespace/Pod UID/port 建立活动端口唯一索引，避免同一 Pod 不同容器的诊断会话端口冲突。过期/终态释放端口锁。
- Attach 前再次运行固定发现命令，要求 PID、PID Namespace、Mount Namespace、`/proc/<pid>/stat` start-time ticks 全部匹配；发现脚本同时以目标 Container ID 的 cgroup 路径及目标有效 UID 过滤进程。PID 重用、容器重启、cgroup namespace 隐藏或 UID 不符时 fail closed。
- Attach 成功后使用 `arthas-client.jar -c session` 检查 Ready，并要求返回的 `JAVA_PID` 与用户选中的 PID 完全一致；Attach 或 Ready 失败时由编排器验证 Agent 归属并处理停止。
- 命令执行由 `BuildArthasCommand` 将结构化模板编译为 Arthas CLI 命令；不接受 Shell、OGNL/raw、heapdump、redefine。动态 monitor/trace 必须显式授权、限制时长和次数。结果经过诊断文本脱敏并限制大小。
- 批处理客户端在同一 Pod 内连接 `127.0.0.1:<session-port>`，当前 P2 命令链路不需要把 Telnet/HTTP 端口暴露到 Service/Ingress，也不需要对外 PortForward。

**当前边界：** Attach、Ready、命令和 Stop 的 Kubernetes 执行原语及模拟测试已新增；尚未接入 Session HTTP API/权限点/审计工作台，也未在真实 Kubernetes/containerd 集群验证跨 PID/Mount Namespace、Java 8/21、网络策略、PSA/SELinux 和异常清理。不能据此标记 P2 完成。


### P2-09 Arthas Session 运行时隔离与 CI 回归（2026-12-03）

- 对 Attach、Execute、Stop 统一执行 cluster ID 与 Session ID 校验；调试容器名必须精确等于 `arthas-<session-id>`，仅匹配 `arthas-` 前缀不再被接受。
- Execute/Stop 对无效集群或调试容器返回目标校验错误，不将其误报为 Session 过期；未配置 Runtime Client 返回 RuntimeUnavailable。
- 修复 Arthas 测试使用历史固定时间导致会话在 CI 中过期的问题；测试夹具使用当前 UTC 时间，并以当前时间验证过期 Session。
- Kubernetes WebSocket 握手阶段发生 Context Cancel 时，优先返回 `context.Canceled`，保持调用方取消语义。
- GitHub Actions #573：Go Backend（格式、vet、单测、build）、Web checks、Docker backend/web smoke、Browser E2E、Portal demo smoke、Project preflight、RBAC 与 Secret Scan 全部通过。
- 本项仅代表执行传输层隔离和当前仓库回归通过；不替代真实 Kubernetes/containerd 的 Attach 联调，也不代表完整 Session API、Evidence/Audit、PortForward UI 和资源回收已经交付。

### P2-10 Session Orchestrator 与正式 Session API

- 生命周期、取消、过期和恢复由 `api/internal/diagnosis/javaruntime/orchestrator.go` 编排。SQLite 保存状态和 JVM 身份。带副作用的会话完成清理后才释放目标唯一锁。
- HTTP 路由、范围权限及审计位于 `api/internal/portal/java_sessions.go`。OpenAPI 和生成的 TypeScript 客户端使用相同契约。
- Portal 页面在 `web/src/views/diagnosis/java-runtime-sessions.ts`，试点使用当前集群、专用执行 ServiceAccount 与命名空间 RoleBinding。Arthas 通信走 Pod 内回环批处理。
- 浏览器、正式 Portal API、SQLite 和 Kubernetes HTTPS/WebSocket 协议测试见 DC-JR-UT-P2-10。真实 JVM、容器运行时和准入策略另有现场验收项。

### P3-01 JVM 会话证据（DC-JR-T08）

- Java Runtime 编排器在执行锁内投影 JVM 数值。SQLite 将证据保存和数量裁剪放在同一事务。保留策略由 Portal 启动时和每小时执行。
- Portal 会话详情显示证据，正式 API 和生成的客户端支持按本人会话读取。检查命令输出与证据保存状态独立反馈。
- 当期交付覆盖 JVM 基础信息模板的证据。DC-JR-T09 包含下一节的只读 MCP 和 Holmes 调查。

### P3 任务级 MCP 与 Holmes 调查

DC-JR-T09 实现共享 Holmes 范围绑定、调查权限点、Session 调查 API 和证据页交互。每次请求在 Portal 内建立独立 MCP 工具通道，Holmes 暂停后由 Portal 重查授权并转交所选证据。共享 Holmes 兼容性核验和生产环境模型验收见[部署指南](../install-deployment.md)。

### P4 告警建议和指标交付

DC-JR-T10 使用授权 Alertmanager 快照、单 Pod 只读匹配、人工确认和现有会话编排。增加确认限流、审计及内部指标与规则样例。DC-JR-T11 同步告警详情交互、会话深链接、OpenAPI、生成客户端及浏览器闭环。具体环境验证记录见[验收用例](05-unit-test-cases.md#dc-jr-t10--dc-jr-t11-告警联动与指标)。


### JVM 命名空间权限与操作审计

- 在 `api/internal/permissions/java_runtime_scopes.go` 验证归属与精确角色授权。归属更新和集群下架的事务同步撤销相关授权。
- Portal JVM 范围接口、实例查询、会话和告警入口统一校验权限。保留旧记录与运行时安全门禁。操作审计落点为 `api/internal/portal/java_operations.go`。
- Web 复用系统角色编辑器及命名空间归属选择，实例改用服务端授权列表，接入独立 JVM 操作记录页，并移除审批操作入口。

### Java Runtime 工作区迭代

配置规则、版本存储、Pod 预览和能力只读页按合并版原型开发。生产审批、执行许可和运行时安全边界沿用现有门禁。


### Java Runtime 原型校准

复用合并版 HTML 的四个配置分区和继承草稿流程，保留真实接口与权限检查。

### 诊断任务独立读取

将历史及证据读取切换到持久化存储，诊断任务列表返回执行模式，工作台在没有执行适配器时隐藏执行操作。参见 Java Runtime Portal 路由回归。

### Arthas 调试镜像平台配置

在镜像解析和运行策略中区分能力未登记与其他不可用原因。同步 OpenAPI 和 JVM、运行策略视图，回归无镜像、发布及回滚状态。

- 在 `api/internal/portal/java_runtime_images.go` 与 SQLite 持久化实现清单登记、发布、回滚、恢复继承及遗留配置导入。在权限目录为登记和各范围的发布、回滚接入独立权限点。
- 在 `web/src/views/diagnosis/java-runtime-images.ts` 对齐运行策略三页签，在 OpenAPI 和客户端同步请求响应。将旧版已发布记录保留在版本历史，保留现有会话镜像快照。
- 按 [测试用例](05-unit-test-cases.md#arthas-调试镜像平台配置) 验证权限隔离、并发版本保护和回滚。

- 版本历史使用 `web/src/views/diagnosis/java-runtime-image-history.ts` 渲染。接口返回删除权限、已删除历史和继承预览，沿用 SQLite 版本检查及操作审计。自动回归覆盖越权、旧版本冲突、当前版本保护、删除留痕和浏览器操作。

### Arthas 工作台运行策略与工作区校准

Portal 增加独立的范围会话策略接口，使用 SQLite 保持修订号与并发写一致性，普通和告警入口共用范围策略。页面通过独立请求挂载策略卡片和镜像卡片，并通过任务证据接口渲染侧滑详情。

### Java 运行策略控制台配置

从 Java 执行器 API 的已保存配置解析会话运行时。验证控制台独立配置、失权后的执行阻断、镜像固定及原连接的清理重试。

运行策略以服务端判定驱动首屏就绪状态。执行器配置增加身份模式兼容迁移，旧记录继续使用自定义凭据。前端复用现有镜像发布接口与 Holmes 绑定页。

范围执行器读取、验证、启停和审计已接入运行策略；共享 Holmes 的模型发现读取别名。新增和修改绑定在写入前统一执行隔离核验。鉴权会话使用目标 JVM 的到期清理，现场单独验收跨 mount namespace 的 HotSpot Attach、初次就绪和 Agent 清理。

### 运行时总览迭代

按确认的 HTML 实现总览、范围联动与卡片筛选。复用会话策略、告警核对与会话确认接口，并在已有实例发现接口补充待定位容器的只读明细。

### Arthas 控制台统一配置

更新镜像管理路由、运行资格解析、执行器和前端。保留旧请求字段的解码兼容与历史会话回收路径。

### Arthas 工作台布局迭代

**DC-JR-T20**。在页面注册表统一名称，改造 JVM 发现、诊断会话、运行策略镜像和审计视图，复用现有 API、权限和运行状态。同步归属模块原型及文档。完成条件见 [DC-JR-UT20](05-unit-test-cases.md#dc-jr-ut20-arthas-工作台布局迭代)。

## JVM 堆快照与 Arthas 控制窗口

会话诊断按诊断模板、堆快照、Arthas 控制窗口、证据与 AI 排序，保留原有页签内容标识与初始激活状态，同步更新交互原型和 DC-UT42 回归断言。

`java-runtime-sessions.ts` 组织页签，`java-console.ts` 分离生效名单、草稿和历史。`java_heap.go` 从登录身份取修改人，`java_console_policy.go` 校验并保存修订。接口修改后更新 OpenAPI 和生成客户端。

接入会话执行锁和认证代理，加入 HPROF 读取助手、SQLite 元数据、授权与审计、生成与流式下载 API。更新 OpenAPI 客户端、会话和运行策略页面。上线前构建并发布新 Arthas 调试镜像。

DC-T42 · 在 javaruntime/console_policy.go 定义名称解析与优先级，在 identitystore 保存范围和修订号，portal 负责授权及操作记录。同步 OpenAPI、权限目录、java-console.ts、java-console-rules.ts 和会话布局。以 DC-UT42 验证直接请求、前端一致性及版本冲突。

## Arthas 会话有效期

实现规则存储、优先级解析、真实目标身份确认、会话创建事务校验、审计、OpenAPI 契约和工作台交互。保留旧命名空间策略回退及历史会话时限。

## 浅蓝工作区

在 `unified-overview.ts` 和 `unified-trend.ts` 复用筛选与日聚合，在 `java-runtime.ts` 保留原任务分页、详情及会话操作。图表不增加数据请求。 [交互原型](../portal-ui/layout.html#tasks)

## 统一分页接入

最近诊断、诊断任务及各游标列表统一调用共享分页。Arthas 任务支持条数设置，筛选后回到第一页。实例扫描的 limit 仍由发现查询设置管理。 组件规范与验收见[前端 UI 统一分页](../portal-ui/04-development-tasks.md#统一分页子功能)，[交互原型](../portal-ui/pagination.html)。

## JVM 操作记录分页

java_operations.go 提供授权范围内的页码查询和快照总数，OpenAPI 与生成客户端同步。java-runtime-operations.ts 接入 renderPagination / bindPagination，保留最后成功页面并隔离过期请求。浏览器与后端测试覆盖页码、条数、筛选、刷新、边界及历史业务授权。

[共享分页交互原型](../portal-ui/pagination.html#jvm-operations)

扩展联调同步修正已有浏览器脚本与现行页面的差异，包括自动选中的证据、按需初始化的镜像页签、镜像登记必填名称及与已登记样例冲突的镜像摘要。修正只涉及测试脚本，业务流程保持现行实现。

## 诊断任务与 JVM 实例分页

java-runtime.ts 在统一分页组件上实现任务和实例行分页，保留现有权限、扫描游标、实例目标标识与详情绑定。任务及实例列表分页参数独立于 Pod 扫描上限。

[统一分页交互原型](../portal-ui/pagination.html#jvm-instances)


## V3.2 原型一致性修复（2026-12-18）

复用 renderPagination 和 bindPagination。页码模式由 Store.numberedIncidents 计算授权总数并处理空值和越界页。

更新 OpenAPI 并重新生成客户端。列表优先使用页码响应的 counts，旧响应缺少该字段时再请求总览。按时间和 ID 倒序稳定排序。

## 一键调查与根因分析复核 · c607537 评审整改

| 顺序 | 代码归属 | 验收重点 |
| --- | --- | --- |
| R1–R2 | decision-route、rca-actions、incident-rca | 脏草稿拦截，响应丢失复用键 |
| R3 | 复核表单及候选预览 | 采纳对象显式选择，草稿隔离 |
| R4–R5 | rca_workflow、decision_quality、investigation | 事件时间、最新任务、保留历史 |
| R6–R8 | rca_store、rca_http、workflow-board | 超时审计、进度恢复、现场权限 |
| R9–R10 | rca-actions、RCA 历史查询 | 并发请求合并、轻量历史、共享策略 |
| B03–B06 | alert_resolver、investigation_result | 多入口共用调查和复核口径 |
