# 运维知识库 · 开发任务

[设计方案](design.md) · [PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

<a id="zabbix-113"></a>

## OK-T113 · 主机复盘召回边界

复用 KnowledgeSummary 生成复盘摘要。保留原命名空间知识授权和发布规则。

[OK-D113](design.md#zabbix-113) · [OK-R113](00-prd.md#zabbix-113) · [OK-P113](01-pages.md#zabbix-113) · [OK-F113](02-features.md#zabbix-113) · [OK-US113](03-user-stories.md#zabbix-113) · [OK-UT113](05-unit-test-cases.md#zabbix-113) · [Zabbix 调查演练](../portal-ui/aiops-workspace.html#zabbix)

<a id="roadmap-112"></a>

## OK-T112 · 事件知识召回与复盘

operations_finding.go 解除手动查询的单一手册过滤。incident-knowledge.ts 把查询与写入分开，继续使用原有草稿版本校验。

[OK-D112](design.md#roadmap-112) · [OK-R112](00-prd.md#roadmap-112) · [OK-P112](01-pages.md#roadmap-112) · [OK-F112](02-features.md#roadmap-112) · [OK-US112](03-user-stories.md#roadmap-112) · [OK-UT112](05-unit-test-cases.md#roadmap-112) · [迭代路线演练](../portal-ui/aiops-workspace.html#rca)

<a id="six-layers-v3"></a>

**V3.1 · 知识数据的归档边界**　按部署说明复核配置与回退。对比恢复前后知识数据和引用，校验外置文件，拒绝覆盖已有数据库和接受错误摘要。 [接入与验证](../install-deployment.md#v31)

**V3 迭代实现 · 运维知识治理**　storage_directory.go 只做目录转换。同步凭据、授权、同源分页和修订仍由现有 Wiki 流程处理。 [配置、边界与回退](../install-deployment.md#v3-rollout)

## 已验证案例与 Wiki 同步 · OK-T100 · V3 规划

P0 复用 SavedConclusion、KnowledgeSummary、wiki_files 与 wiki_sync。P1 补来源 ACL、差异比较、失败页重试与引用撤回。隔离文档内容和模型指令。

[交互演练](../portal-ui/aiops-workspace.html#wiki) · [总体设计](../diagnosis-console/design.md#six-layers-v3) · [OK-P100](01-pages.md#six-layers-v3) → [OK-F100](02-features.md#six-layers-v3) → [OK-US100](03-user-stories.md#six-layers-v3) → [OK-T100](04-development-tasks.md#six-layers-v3) → [OK-UT100](05-unit-test-cases.md#six-layers-v3)

覆盖知识检索、预览、全文、诊断关联、草稿、审核发布、版本、问答、反馈、导入与同步。当前检索交互以本文件开头的「知识检索与快速预览」为准。

<a id="rca-99"></a>

## 已验证事件复盘 · OK-T99

[DC-T99](../diagnosis-console/04-development-tasks.md#rca-99) 通过 `KnowledgeSummary` 和 `portal/main.go` 向 Wiki 提供摘要。`operations_finding.go` 同时处理读取和提交门槛。保留原审核和撤回路径。

[OK-P99](01-pages.md#rca-99) → [OK-F99](02-features.md#rca-99) → [OK-US99](03-user-stories.md#rca-99) → [OK-T99](04-development-tasks.md#rca-99) → [OK-UT99](05-unit-test-cases.md#rca-99)

<a id="current-98"></a>

## 从事件结论沉淀知识（当前版本）

联查 api/internal/wiki/operations_finding.go、operations_read.go 与事件 RCA 界面。校验草稿、反向链接、知识版本和来源权限。

[OK-P98](01-pages.md#current-98) → [OK-F98](02-features.md#current-98) → [OK-US98](03-user-stories.md#current-98) → [OK-T98](04-development-tasks.md#current-98) → [OK-UT98](05-unit-test-cases.md#current-98) · [交互原型](prototype.html)

> 下文与本节冲突的旧引擎接入、实时诊断结果和在线复核流程已退役。存量升级见[迁移清单](../install-deployment.md#存量实例切换清单)。

## 知识检索与快速预览

| 任务 | 改动 | 验收 |
| --- | --- | --- |
| DWL-DEV-03 | 重组知识检索，增加结果元数据、关键词和可移除条件 | DWL-TC-05、DWL-TC-06 |
| DWL-DEV-04 | 查询接口在分页前处理最近更新，游标绑定查询条件 | DWL-TC-06 |
| DWL-DEV-05 | 接入按版本取数的可关闭预览，并完善正文往返 | DWL-TC-07、DWL-TC-08 |

## 文档治理与诊断联动

[PRD v1.1](00-prd.md#文档治理与诊断联动) · [页面](01-pages.md#文档治理与诊断联动) · [功能](02-features.md#文档治理与诊断联动) · [用户故事](03-user-stories.md#文档治理与诊断联动) · [测试用例](05-unit-test-cases.md#文档治理与诊断联动) · [P0/P1 接口与上线验收](design.md#知识库接口上线与验收)

### 依赖与交付批次

| 批次 | 工程任务 | 可验证交付 |
| --- | --- | --- |
| A 范围与兼容基础 | T07、T08 | 权限矩阵、兼容数据、迁移报告与回退演练。T07 和 T08 先冻结范围及数据契约，再分别编码。 |
| B 值班发现 | T01、T02、T03、T09 的 P0 | 同一已生效集合支持搜索、详情、推荐和 AI。关闭模型可验收。 |
| C 知识产生与治理 | T05、T06、T04、T10 的 P0 | 候选、审核、发布、撤回和关联。所有入口完成适配后切换生产读写。 |
| D 增强 | T09 与 T10 的 P1 | 章节引用、版本反馈、复核提醒、同步任务记录和逐项重试。 |

A 的迁移上线切换依赖 B、C 写入和读取兼容完成，编码期间用测试库和兼容数据验证。合并前统一核对所触达的 Go、API 契约、前端、浏览器和试点用例。

### OK-T01

**搜索 API、索引与首页交互** · P0 · [OK-US01](03-user-stories.md#ok-us01) · [OK-UT01](05-unit-test-cases.md#ok-ut01)

- 依赖 T07 的统一读集合、T08 的版本数据。扩展现有知识列表接口，定义关键词、范围、排序与游标契约，保留旧页码调用。返回条目、匹配原因、计数、筛选项和下一游标。
- 代码落点 `api/internal/wiki/wiki_documents.go`、知识检索包、`web/src/views/wiki/wiki.ts`。确认当前 SQLite 驱动与中文索引可用性，以试点查询集验证精确报错和中文召回。索引重建仍读取受约束的生效集合。
- 前端设置 URL 恢复、空态、重试与防止旧请求覆盖。后端测筛选与分页结果、接口兼容和暖态 p95。

### OK-T02

**条目详情、版本与来源读接口** · P0 · [OK-US02](03-user-stories.md#ok-us02) · [OK-UT02](05-unit-test-cases.md#ok-ut02)

- 依赖 T07、T08。扩展知识详情返回当前版或显式快照、模板字段、适用和可见范围、所有受权来源。沿用现有旧版深链，默认版本改读生效版本。
- 代码落点 `api/internal/wiki/wiki_documents.go`、Wiki 路由和详情视图。验证旧链接、失权、撤回、渲染转义及反向关联过滤。

### OK-T03

**Finding 推荐与独立加载** · P0 · [OK-US03](03-user-stories.md#ok-us03) · [OK-UT03](05-unit-test-cases.md#ok-ut03)

- 依赖 T01、T07、T08。复用 Finding 身份和资源目录解析，返回有效手册、案例、命中信号与版本，最多 3 条。查询结果独立于模型状态，严格区分解析、无匹配和失败。
- 代码落点 `api/internal/diagnosis`、`api/internal/portal`、`api/internal/wiki/wiki_ask.go` 的 Finding lookup、`web/src/views/diagnosis`。测试跨实例、跨目标授权与失败展示。

### OK-T04

**Finding 与知识关联** · P0 · [OK-US04](03-user-stories.md#ok-us04) · [OK-UT04](05-unit-test-cases.md#ok-ut04)

- 依赖 T02、T03、T05、T07。定义关系唯一键、固定复核与手册版本、插入或返回现有关系。写入时复核目标当前状态、真实范围和双方权限；读取按双方权限过滤。
- 代码落点 `api/internal/identitystore`、`api/internal/diagnosis`、`api/internal/wiki`、诊断沉淀入口与知识详情。测试双击、并发、跨实例同 ID 和撤回后访问。

### OK-T05

**统一草稿、脱敏与送审核验** · P0 · [OK-US05](03-user-stories.md#ok-us05) · [OK-UT05](05-unit-test-cases.md#ok-ut05)

- 依赖 T07、T08。实现手工建稿、现有条目修订、从已保存 Finding 复核建稿、模板预览及送审。候选写入校验版本，冲突时保留用户输入。复用既有数据脱敏并补齐模板字段校验。
- 代码落点 `api/internal/diagnosis/wiki_review_publish.go`、`api/internal/wiki/wiki_documents.go`、`api/internal/wiki/wiki_files.go`、Wiki 编辑页。更新 #101 原入口。旧直接发布请求返回 `409 WIKI_DRAFT_REQUIRED`，无写入；新建草稿接口返回候选 ID 和版本。测试旧请求、范围解析和脱敏。

### OK-T06

**审核、撤回、复核与审计** · P0 · [OK-US06](03-user-stories.md#ok-us06) · [OK-UT06](05-unit-test-cases.md#ok-ut06)

- 依赖 T05、T07。定义候选状态和生效版本指针。发布事务检查预览、提交者、审核者、基线及幂等参数，提交新版本与审计；撤回事务使状态与读集合同时生效。确定审计落点及提交一致性。
- 代码落点 `api/internal/wiki`、`api/internal/identitystore`、项目现有操作审计和知识治理视图。实现驳回、放弃、责任团队更新及复核日期，覆盖双人审核、冲突、重试、事务失败及跨入口撤回。

### OK-T07

**知识授权及资源范围解析** · P0 · [OK-US07](03-user-stories.md#ok-us07) · [OK-UT07](05-unit-test-cases.md#ok-ut07)

- 无编码前置。定义可见目标、适用条件、来源锚点、状态过滤及拒绝原因。沿用现有 Wiki 能力，以实例及命名空间接入资源目录，多业务归属作为集合。发布检查全部新旧目标，撤回校验存量目标；过期或丢失目录的条目经管理员治理。
- 代码落点 `api/internal/wiki`、`api/internal/portal/resource_catalog.go`、`api/internal/portal/namespace_business.go`、授权层。禁止通过缓存、筛选聚合、历史版本、关系或问答泄露。复用同一套允许和拒绝夹具。

### OK-T08

**SQLite 迁移、索引重建与回退** · P0 · [OK-US08](03-user-stories.md#ok-us08) · [OK-UT08](05-unit-test-cases.md#ok-ut08)

- 依赖 T07 的范围契约。增量迁移条目元数据、版本快照、有效指针、来源关系、候选及索引。旧文档仅当前表存在时补齐可验证的首个快照。保留旧 ID 和远端页映射，未知归属进入治理。
- 代码落点 `api/internal/identitystore/sqlite.go` 和 Wiki 迁移逻辑。迁移按稳定键可重跑。准备库备份、数量/状态对账报告、旧直链回归、切换和回退演练。适配全部入口后才切换，验证旧服务不会绕过新约束。

### OK-T09

**知识问答的授权检索及引用** · P0/P1 · [OK-US09](03-user-stories.md#ok-us09) · [OK-UT09](05-unit-test-cases.md#ok-ut09)

- P0 依赖 T01、T07、T08。更新 `api/internal/wiki/wiki_ask.go`，问答和 Finding AI 复核共用状态过滤。模型调用前和回答返回前复核引用权限和状态；失效命中时丢弃整段回答并提示重试。
- P1 依赖 T02、T06。添加格式受控的章节引用、固定版本链接和反馈。前端处理范围切换、模型限流和超时，测试非法引用以及生成中途撤权。

### OK-T10

**导入和远端同步候选化** · P0/P1 · [OK-US10](03-user-stories.md#ok-us10) · [OK-UT10](05-unit-test-cases.md#ok-ut10)

- P0 依赖 T05、T06、T07、T08。适配 `api/internal/wiki/wiki_files.go`、`wiki_sync.go`、`web/src/views/wiki/wiki-tools.ts`。来源 ID 加页 ID 定位条目，内容哈希防重；新页、更新、失败、疑似缺失与撤权有不同结果。保持既有连接和凭据约束。
- P1 将执行记录和行级失败保留在数据库，提供按源或单页重试；重新校验身份、来源凭据和目标范围。测试重复触发、半途失败、重启和撤权。

### 追踪索引

页面引用的功能在 [功能拆解](02-features.md#文档治理与诊断联动) 中分别追踪到故事，故事再指向本页任务，任务逐项链接测试。以下是以交付批次核对的简表。

| 范围 | 页面 | 功能、故事、任务、测试的对应尾号 |
| --- | --- | --- |
| 值班阅读 | P01、P02 | 01、02 |
| 推荐和复用 | P02、P03 | 03、04 |
| 知识编辑与审核 | P03、P04、P05 | 05、06 |
| 统一授权与迁移 | 各页、后台 | 07、08 |
| AI 引用与反馈 | P01、P02 | 09 |
| 来源同步 | P06 | 10 |

### Coding 进入条件

1. 评审通过 PRD、页面状态、权限矩阵、存量迁移和 P0 验收条目。
2. 锁定试点授权、共享目标和生产审核人。从脱敏备份提取迁移样本并准备至少 15 条带预期答案的搜索夹具。
3. Coding 按 A → B/C → 验收的顺序执行。每个 PR 标明所覆盖的故事、任务和测试编号；接口变更同步契约。

### P1 任务交付与验证

| 开发任务 | 实现位置 | 验证 |
| --- | --- | --- |
| OK-T09 | `wiki_chapters.go`、`wiki_feedback.go`、`wiki_ask.go`、`governance.ts` | 模型夹杂编造引用、调用期间撤权、切换筛选范围、固定版本章节定位、反馈去重、完成复核。 |
| OK-T10 | `wiki_runs.go`、`wiki_sync.go`、`wiki-runs.ts` | 手动和定时记录、并发冲突、重启可读、过期租约恢复、失权重试拒绝、单页与整源重试、成功候选不重复。 |

## LLM Wiki 知识闭环与演进

这一节保留知识闭环的分期设计与历史验收。生产检索只引用生效的已授权知识。诊断复核先保存，知识发布走候选草稿、审核和独立发布。尚未交付的自动增强、索引与同步规则按规划评审。

运维知识库下一轮迭代以 [v1.0 评审稿及其拆解](04-development-tasks.md#文档治理与诊断联动) 为评审依据。本文件保留 Phase 3 的设计及已交付接口背景。

诊断详情内的复核和发布以 [DC-T04](../diagnosis-console/04-development-tasks.md#dc-t04) 为准。下表的同步队列和索引进度是 Wiki 模块后续任务。

需求编号见 [需求文档](00-prd.md#llm-wiki-知识闭环与演进)，测试编号见 [测试用例](05-unit-test-cases.md#llm-wiki-知识闭环与演进)。P0 为首期闭环开发，P1 为开放生产发布前的验收工作。依赖就绪的任务可并行。表内 R、T 编号省略 WK 前缀。

| 任务 | 优先级 | 依赖 | 工作内容与完成条件 | 需求 |
| --- | --- | --- | --- | --- |
| WK-T01 契约与夹具 | P0 | 无 | 定义进程内 Wiki 查询、写入与索引状态接口，补 Portal OpenAPI 和生成客户端。提供故障、知识、模型和模块故障注入夹具。接口校验通过。 | R01–R21 |
| WK-T02 内嵌 Wiki 初始化与查询 | P0 | T01 | 新增 SQLite 知识条目和索引迁移、检索及版本查询，接入资源授权。验证空库启动、升级重启和迁移失败。 | R02、R03、R08、R09、R10、R12 |
| WK-T03 增强诊断 | P0 | T02 | 复用 Engine 模型及关联证据，按 Finding 指纹生成并缓存增强说明，校验引用和降级状态。详情按字段返回各类说明。 | R01、R02、R03、R09、R10 |
| WK-T04 结构化复核 | P0 | T03 | 复核无需先对话，支持补充观察和可编辑的保存。校验模型输出、证据引用及版本。 | R04、R08、R09 |
| WK-T05 独立发布 | P0 | T01、T04 | 复用 SQLite 历史和内置 Wiki。校验发布权限、预览和已保存版本，发布重复内容时复用条目。 | R05、R07、R08、R11 |
| WK-T06 同步工作进程 | P0 | T02、T05 | 实现任务租约、稳定编号、幂等写入、索引轮询、退避及重试。验证响应丢失、并发领取、版本乱序及重启恢复。 | R06、R07、R10 |
| WK-T07 Portal 展示与操作 | P0 | T03、T04、T05、T06 | 展示初步诊断、增强说明及引用、已确认结论和任务状态。提供确认、重试入口和权限反馈，浏览器覆盖完整路径。 | R01–R08 |
| WK-T08 订正、撤回与部署 | P0 | T06 | 执行订正和受审计撤回，校验索引失效。补 Wiki 初始化、PVC 备份恢复、迁移及回滚文档。 | R07、R08、R10、R11 |
| WK-T09 发布验收 | P1 | T07、T08、T10、T11、T13、T14 | 运行回归和隔离测试，在内嵌 Wiki 与测试集群实测一次完整闭环并记录检索、发布、索引和审计结果。 | R01–R21 |
| WK-T10 文档列表与权限 | P0 | T01、T02 | 新增类型字段和迁移、组合筛选、授权分页和详情引用。在 Portal 增加同级导航入口及列表页，覆盖空库和权限隔离。 | R13、R15 |
| WK-T11 AI 知识问答 | P0 | T02、T10 | 开发问答 API 与按需打开的对话框，复用 Wiki 检索和模型连接，实现追问、引用校验、权限重验和缺证据提示。浏览器验证关闭重开及切换筛选。 | R14、R15 |
| WK-T12 文档解析和转换 | P0 | T01、T02 | 建立 Markdown、纯文本、DOCX 解析和统一转换，校验正文、元数据、内容限制与来源。实现任务状态及哈希防重。 | R16、R17、R19 |
| WK-T13 手工录入和上传 | P0 | T10、T12 | 实现录入页、批量导入、逐文件预览与确认发布。验证权限、失败反馈及索引。 | R16、R17、R19 |
| WK-T14 远端目录同步 | P0 | T06、T12 | 实现自建 Wiki URL 目录连接器，覆盖账号密码登录、目录分页与正文读取。增加密文存储及轮换、Cron 和时区配置、下次运行时间、「立即同步」按钮与同源任务去重。按 Portal 用户和来源持久化凭据，提供状态回填、解绑及计划归属，验证重登、用户隔离和计划权限回收。 | R17–R21 |

阶段验收顺序为只读检索及增强、对话确认与发布、真实集群复用。验收从空持久卷开始，使用项目本身启动 Wiki 功能。

### Holmes 知识问答接入

知识问答先按现有 ACL、发布版本和章节检索，模型只接收已授权的片段。日常配置通过 AI 服务页面完成，下例为兼容模式的旧文件绑定。共享模式复用 pilot 的仅文本入口和服务凭据。API 用 12 秒调用 Holmes，未配置、调用失败或结果并非 JSON 时沿用已有模型。答复继续经过会话、可见版本和章节引用校验。

```json
{"source":"wiki","sourceId":"published-excerpts","endpoint":"https://holmes-wiki.internal"}
```

## AI 知识文档与问答

Portal 页面配置固定的 Wiki 绑定。共享模式由 API Deployment 设置 `HOLMES_WIKI_MODE=pilot`，兼容模式由 `HOLMES_WIKI_ENDPOINT` 提供独立地址。真实服务验收包括已发布版本重检与引用过滤。

**OK-T90**

`web/src/views/wiki/wiki.ts` 负责按钮位置；`web/src/views/wiki/wiki-tools.ts` 负责弹窗、对话、当前过滤条件及引用。服务端沿用 `api/internal/portal/routes.go` 和 `api/internal/wiki/` 的鉴权、Holmes 选择及既有模型回退。

[测试用例](05-unit-test-cases.md#ai-知识文档与问答)

- OK-T90 补充。联调 Portal 固定 Wiki 绑定与 `api/internal/holmes/wiki.go`。在现有 pilot 镜像加入仅文本入口，验证范围绑定、能力、模型别名、引用和回退。部署前核对 Helm 镜像、Secret、调用方鉴权和诊断并发。

## 统一分页接入

文档页码分页和同步明细分页改用共享组件。文档接口固定 20 条，同步明细按服务端 more 字段控制翻页。 组件规范与验收见[前端 UI 统一分页](../portal-ui/04-development-tasks.md#统一分页子功能)，[交互原型](../portal-ui/pagination.html)。


## V3.2 原型一致性修复（2026-12-18）

拆分 renderWikiTools 视图模式，复用 bindWikiTools，新增路由和权限导航。

在 WikiAccess 中传递 wikiToolGrants。表单阻止输入框回车隐式提交，执行记录按明细和重试授权渲染操作。
