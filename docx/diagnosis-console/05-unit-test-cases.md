# 诊断控制台 · 测试用例

[设计方案](design.md) · [PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [开发任务](04-development-tasks.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

<a id="zabbix-113"></a>

## DC-UT113 · Zabbix 活动告警调查

**调查策略可配置**　原 45/120/150/180/10 秒及并发 4 均为默认值。管理入口为 [AI 服务 → 调查超时设置](../system-management/ai-service-workspace.html#/ai?tab=timeouts)。新认领任务固定同一策略修订，现有任务不因保存而改变租约或超时。详情不硬编码当前执行时长。

**一键分析模型异常恢复（2026-12-29）**　TestZabbixHolmesTimeoutThenExplicitRetry 使用模拟 Zabbix 指标及 HTTP 504 Holmes，验证 timed_out/model_timeout、保留两条证据、重复幂等键不新增运行、手动重试成功和旧运行不可变；TestRCAChatTimeBudgetAndCancellation 验证缩短模拟时限、后台成功与外层取消；TestBackgroundChatSlotBounded 验证并发等待/限流；TestRCABindingUsesPublishedModel 验证已停用及空别名拒绝；TestClassifyModelError 覆盖安全错误码，前端覆盖各提示及权限/过期重试门禁。真实模型、Zabbix 和生产环境未验收。

执行 go test ./api/internal/diagnosis/incident -run Zabbix 和 make web-e2e。覆盖重复请求、错误发生时间、跨范围、超时补采、已恢复、单一来源不重复计分、验证后召回。

本地 Go HTTP 与 SQLite 联调采用模拟 Zabbix 和 Holmes 输出。验证正常取证、needs_evidence 后补采、人工确认、回填、P2 指标和证据详情。前端回归另测重复打开同一告警。现场验收独立进行。

验收包含证据有效时模拟超时重试、过期时仅引导补证、正常复核回填、缺指标补采、只读限制和已恢复告警。浏览器验证 Zabbix 和通用事件两条路径，离线演练不代表生产验证。

[DC-D113](design.md#zabbix-113) · [DC-R113](00-prd.md#zabbix-113) · [DC-P113](01-pages.md#zabbix-113) · [DC-F113](02-features.md#zabbix-113) · [DC-US113](03-user-stories.md#zabbix-113) · [DC-T113](04-development-tasks.md#zabbix-113) · [Zabbix 调查演练](../portal-ui/aiops-workspace.html#zabbix)

<a id="roadmap-112"></a>

## DC-UT112 · 事件 RCA 与可验证决策树

模拟同 Pod、跨 Pod、错误单位、过期、阈值相等与低于阈值。重复发布旧 ETag 应返回 412。一次评审加两次回填仍只统计一次，证据迁移后计数归零。

[DC-D112](design.md#roadmap-112) · [DC-R112](00-prd.md#roadmap-112) · [DC-P112](01-pages.md#roadmap-112) · [DC-F112](02-features.md#roadmap-112) · [DC-US112](03-user-stories.md#roadmap-112) · [DC-T112](04-development-tasks.md#roadmap-112) · [迭代路线演练](../portal-ui/aiops-workspace.html#rca)

<a id="six-layers-v3"></a>

**V3.1 · 调查证据与处置**　拒绝过期会话、替换容器、错误业务和旧证据。模拟缺失时仍应显示原有 RCA。 [接入与验证](../install-deployment.md#v31)

**V3 迭代实现 · 告警调查与复核**　TestInvestigationConcurrent 验证百次并发去重。TestInvestigationNoEvidence 验证证据为空停止。TestDelivery 验证签收与受理独立。 [配置、边界与回退](../install-deployment.md#v3-rollout)

## 告警到事件 RCA · DC-UT100 · V3 规划

离线重投演示信号两次，只有一条事件。撤掉 E1 后核对剩余合格候选。模拟模型不可用、412 与退回。unknown 不得生成草稿，verified 后可生成。现场另测真实数据、权限和并发。

[交互演练](../portal-ui/aiops-workspace.html#alerts) · [总体设计](../diagnosis-console/design.md#six-layers-v3) · [DC-P100](01-pages.md#six-layers-v3) → [DC-F100](02-features.md#six-layers-v3) → [DC-US100](03-user-stories.md#six-layers-v3) → [DC-T100](04-development-tasks.md#six-layers-v3) → [DC-UT100](05-unit-test-cases.md#six-layers-v3)

覆盖诊断总览、故障事件、原有诊断结果、证据与复核、拓扑、AI 分析和诊断策略。总览采用聚合后的全量统计与最近诊断分页，数据源配置归[资源管理](../resource-management/design.md)。

<a id="rca-99"></a>

## 事件 RCA 多候选评审与验证 · DC-UT99

从零条故障点击侧栏，创建并进入分析，采集后断言证据已勾选且观察与比较选项保留。再从筛选列表进入已有事件完成评审。分别模拟缺权限和无模型，校验提示及运行按钮。

用隔离 SQLite 和假 Holmes 运行 `go test ./api/internal/diagnosis/incident -run Comparison -count=3`。伪造分、外部 ID、同源转发、错类型和过期引用不能增分。两个评审并发只产生一条新版本。旧接口、退回、待验证、失败、已回退均不能直接生成已验证知识。执行 `make web-check`、`make web-e2e`，核对原生表单、低流量、阈值相等、只读、回填及嵌入证据跳转。实际集群与模型需另行验证结构化输出和作用域。

2026-12-16 本地验收使用 SQLite、模拟模型和 Chromium。全量 Go 测试、比较流程三轮竞态检测、OpenAPI 契约、前端 64 项测试及 Portal E2E 通过。离线预览在 1440 与 390 像素验证评审、证据跳转、退回、待接入模块与回填失败。未访问生产服务。

[DC-P99](01-pages.md#rca-99) → [DC-F99](02-features.md#rca-99) → [DC-US99](03-user-stories.md#rca-99) → [DC-T99](04-development-tasks.md#rca-99) → [DC-UT99](05-unit-test-cases.md#rca-99)

<a id="current-98"></a>

## 事件诊断与历史回溯（当前版本）

模拟无模型、过期版本和非法证据引用。确认无跨范围请求、无错误保存。回放同集群同名对象，归档必须拒绝歧义结果。

[DC-P98](01-pages.md#current-98) → [DC-F98](02-features.md#current-98) → [DC-US98](03-user-stories.md#current-98) → [DC-T98](04-development-tasks.md#current-98) → [DC-UT98](05-unit-test-cases.md#current-98) · [交互原型](prototype.html)

> 下文与本节冲突的旧引擎接入、实时诊断结果和在线复核流程已退役。存量升级见[迁移清单](../install-deployment.md#存量实例切换清单)。

## 最近诊断分页

浏览器验证三个来源类型的查看入口、列表筛选不改变汇总、关闭后恢复页码与焦点、失败重试及证据引用定位。窄屏下验证列表和抽屉无横向溢出。

| 编号 | 场景 | 预期 |
| --- | --- | --- |
| DWL-TC-01 | 打开含 23 条记录的总览，翻到末页 | 首屏 1–5，末页 21–23，前后按钮按边界禁用 |
| DWL-TC-02 | 切换 10、15 和自定义 7；输入 0、101 或非整数 | 合法值生效并回第 1 页，无效值提示，取消保留原配置 |
| DWL-TC-03 | 过滤来源／级别、切换趋势窗口、打开详情再返回 | 改筛选回首页；趋势不改当前记录页；返回恢复页和大小 |
| DWL-TC-04 | 模拟覆盖不完整、空结果或页码过大 | 仅报告已获取总数；空结果提示；越界回到可用页 |

## 统一诊断总览

| 用例 | 操作与预期 |
| --- | --- |
| T01 计数与排序 | 混合故障、Finding，所有指标与分布共用记录集，最近按首次发现倒序分页，首屏默认五条。Zabbix 问题纳入相同口径。 |
| T02 关联 | 同实例 ID 归并，跨实例保留；级别过滤在归并之后；已归并故障按可见代表记录处理。 |
| T03 时间 | UTC+8 日边界正确；无有效首次发现时间不进入趋势。 |
| T04 覆盖 | 权限不足、请求失败、分页上限和空结果区分。401 恢复登录。 |
| T05 筛选与回链 | 查看故障或 Finding 详情，返回时集群、级别恢复。 |
| T06 数据源 | 旧地址跳转时保留游标，资源导航高亮，配置测试同步与资产查看可用。 |
| T07 窄屏与键盘 | 320px、390px、1440px、1920px 检查，窄屏展示记录卡且整页无横向溢出。 |
| T08 总数与趋势 | 3 条首次发现于第 8 天之前的警告仍显示于指标和列表。切换 14 天后趋势显示 3 条，总数和列表保持。 |
| T09 日期范围 | 日桶为 UTC+8。7、14、30 可用，非法参数恢复为 7 天；核对窗口首日与未来记录过滤。 |
| T10 详情回链 | 在 14 或 30 天视图进入故障及 Finding 详情。两条回链分别恢复实例、级别和时间窗。 |
| T11 覆盖与空态 | 模拟单源失败、全部失败及完整覆盖无新增，确认覆盖状态、结果区域与重试操作。 |
| T12 首屏和捷径 | 1920×900、1440×900、1280×800 验证分析卡先于最近诊断，关注最近诊断标题和链接是否可见。点击捷径后焦点落在最近诊断标题。 |
| T13 柱体与日选择 | 柱体从零轴起，分段高度等于来源数量在公共量程的比例。点击、方向键、Home、End 可选零值日并保留可见焦点。 |
| T14 时间窗局部更新 | 由 7 切至 14／30 天，最近诊断 DOM 和范围指标保持，URL、筛选及详情回链同步。 |
| T15 严重度联动 | 计数为 1／1／1 时验证分布为 33.3%／33.3%／33.3%，在筛选至单级后验证 100.0% 对应环图分段及零级别对应数值，点击严重后近况清单联动，再点严重清除。 |
| T16 本地日界线 | `15:59:59Z` 和 `16:00:00Z` 分属 UTC+8 相邻日期。推迟一秒的未来记录只保留在当前范围计数中。 |

### 验证记录

本地 Web 类型检查、生产构建、37 项单元测试及 Chromium 端到端测试均通过。浏览器验证覆盖 1920 × 900、1440 × 900、1280 × 800、390 px 和 320 px，数据来自测试夹具。

## 诊断结果与详情

[PRD v1.2](00-prd.md#诊断结果与详情) · [开发任务](04-development-tasks.md#诊断结果与详情) · [HTML 原型](finding-review.html)

测试夹具包含生产实例 `prod-east`、测试实例 `test-k8s`、无权实例 `prod-internal`。前两者可读，并各自包含 namespace 权限边界。另准备相同诊断 ID 和发现时间、实例不同的两条记录，以及可注入读取错误的诊断源。浏览器使用同样语义的模拟数据。

### DC-UT01

**默认范围与筛选联动** · [DC-T01](04-development-tasks.md#dc-t01)

| 用例 | 操作 | 断言 |
| --- | --- | --- |
| DC-UT01-01 | 无筛选 URL 打开诊断列表 | 环境为「全部环境（ALL）」，API 请求聚合，显示生产和测试的有权实例。 |
| DC-UT01-02 | 选生产，选业务、集群名称或实例后切回测试 | 候选按可见范围缩小，失效子级和旧游标清除，查询从第一页开始。 |
| DC-UT01-03 | 直接打开环境 URL、旧 `cluster=local` 实例 URL，刷新并后退 | 范围可复现，具体实例不被扩为 ALL，旧实例请求和详情链接可用。 |
| DC-UT01-04 | 直接以不带实例的请求调用现有 API | 保持既有 `local` 行为。 |
| DC-UT01-05 | 聚合请求含无权实例、无权环境和无权命名空间 | 选项、列表与汇总没有无权数据。显式未知或被拒绝范围不会返回其它范围结果。 |
| DC-UT01-06 | 快速切换环境并让旧响应最后返回 | 可见范围、结果和总数维持当前选择。 |

### DC-UT02

**一致统计、跨实例分页和详情** · [DC-T02](04-development-tasks.md#dc-t02)

| 用例 | 操作 | 断言 |
| --- | --- | --- |
| DC-UT02-01 | 查询 ALL，随后限定环境、严重级别、命名空间及类型 | 列表、总数、级别统计和资源分布均反映相同条件。清除结果筛选保留环境范围。 |
| DC-UT02-02 | 让两条同时间同 ID、实例不同的记录位于分页边界 | 翻页完整遍历两条记录且各出现一次，计数总量跨页稳定，游标与筛选结果一致。 |
| DC-UT02-03 | 点击分别属于两个实例的同 ID 问题链接 | 打开对应实例详情，返回列表可恢复范围。原详情 URL 仍可打开。 |
| DC-UT02-04 | 授权范围存在但无符合项 | 显示零计数和空态；切换到有数据的范围后正常显示。 |
| DC-UT02-05 | 让一个授权来源返回读取错误 | 页面显示可重试错误，缺失数据未伪装成完整汇总；恢复后可正常查询。 |

### DC-UT03

**级别说明与可访问性** · [DC-T03](04-development-tasks.md#dc-t03)

| 用例 | 操作 | 断言 |
| --- | --- | --- |
| DC-UT03-01 | 分别悬停严重、警告、信息 | 各自显示 PRD 对应的影响范围和示例，鼠标可移入说明阅读。 |
| DC-UT03-02 | Tab 移到术语，按 Escape | 同一术语的说明可见，Escape 关闭且焦点保留，继续 Tab 能移到下个控件。 |
| DC-UT03-03 | 在移动视口中点按标签，再次点按 | 可展开或关闭，说明不溢出视口，能在下一操作前读完。 |
| DC-UT03-04 | 查看三个说明后对照级别筛选值和计数 | 原 `critical`、`warning`、`info` 映射及列表结果、URL 保持不变。 |

### DC-UT04

**证据复核与发布** · [DC-T04](04-development-tasks.md#dc-t04)

| 用例 | 操作 | 断言 |
| --- | --- | --- |
| DC-UT04-01 | 打开详情后点击「AI 复核」 | 打开详情无模型请求；点击一次无需输入即可在卡片内启动，原始说明及关联证据仍可读。 |
| DC-UT04-02 | 注入 PVC 事件、历史 Wiki 和未接入来源 | 结构化结果显示四项；事件引用可定位且有采集时间，Wiki 单独展示；不可用来源可辨认。 |
| DC-UT04-03 | 模型返回不存在的引用，或只有 K8sGPT 说明却声称证据支持 | 丢弃无效引用，缺乏现场依据的判断降级；无效结构返回错误，不保存。 |
| DC-UT04-04 | 模拟 Engine 本地等待超时、Engine 上游 HTTP 504、整次复核超时及 Holmes 超时回退 | 区分不同超时来源，保留原诊断、已有复核和观察。Holmes 超时后仍可由 Engine 完成。 |
| DC-UT04-05 | 编辑后保存；重复用旧版本保存 | 创建一个新复核版本且保留原始说明；旧版本保存冲突，Wiki 无写入。 |
| DC-UT04-06 | 预览并确认发布；重复提交；尝试无权限或用旧复核版本发布 | 预览无写入，确认后同范围内只有一条知识且诊断版本不变；无权限或过期版本拒绝。 |
| DC-UT04-07 | 首次加载和模型请求仍在等待时输入观察；再补充新内容并点击「重新复核」 | 可立即输入。已提交文本出现在新的请求中，反馈「复核中…」。旧响应不覆盖新结果，未提交的文字保留。 |
| DC-UT04-08 | 打开详情后展开、收起一个证据来源，再点击 AI 引用 | 所有来源默认折叠并可独立展开。零条证据、不可用及已禁用来源展开后显示状态说明。点击引用会展开对应来源并聚焦原证据。 |

### DC-UT05

**证据折叠与重新复核** · [DC-T05](04-development-tasks.md#dc-t05)

| 用例 | 操作 | 断言 | 验证方式 |
| --- | --- | --- | --- |
| DC-UT05-01 | 打开混合状态的详情，逐一点按四种工具标题 | 四个工具均默认折叠。名称、条数和状态可读。各来源独立展开、收起，空态显示来源状态说明。 | 浏览器回归、HTML 原型 |
| DC-UT05-02 | 加载成功且无证据，重新展开 | 标题显示 0 条证据，展开后显示当前窗口无证据。 | 浏览器回归 |
| DC-UT05-03 | 点击存在与不存在的信号引用 | 目标存在时打开对应卡片并聚焦记录。目标已失效而来源存在时聚焦来源标题。其他已展开来源的状态不变。 | 浏览器回归 |
| DC-UT05-04 | 使用键盘打开不同来源，切换窄屏 | 焦点和展开状态可辨认，无横向溢出。 | HTML 原型、浏览器回归 |
| DC-UT05-05 | 补充同一观察，依次模拟本地等待超时、模型上游 504 和入口 504，再成功返回 | 逐次显示对应提示，保留补充观察、上一轮结果和原始说明。再次提交后收到新判断。 | 浏览器回归、Go 测试 |
| DC-UT05-06 | 验证默认值、自定义值及非法值 | 默认 90 秒，接受 5–120 秒及此前的有效设定，拒绝越界或无效格式。 | Go 测试 |
| DC-UT05-07 | 在已发布环境用实际模型重复复核 | 记录模型耗时、HTTP 状态和入口时限，核对新一轮使用同一观察且结果可用。 | 部署验收 |

## 故障事件、拓扑、AI 分析与策略

这里保留 V2 的分期范围、故障处置和相关验收。总览口径与入口以本文件上方的统一诊断总览为准。

[开发任务](04-development-tasks.md#故障事件拓扑ai-分析与策略) · [API 与数据模型](design.md#api-与数据模型)

生产验收按自建 Kubernetes、ACK、TKE 以及测试 ECS/CVM 检查真实接入。自动化使用脱敏夹具，以两个环境、两个同名资源、授权范围交叉的两类账号作为基础数据。

| 用例 | 级别 | 任务 | 操作与预期 |
| --- | --- | --- | --- |
| DC-UT01 | 浏览器 | T01 | 从原诊断控制台进入总览。核对汇总与最近结果。点击事件入口并搜索问题文本，总数和行一致。筛选无匹配时显示空态。 |
| DC-UT02 | 浏览器 | T01 | 从跨集群过滤后的事件表进入远程详情。返回并刷新，筛选、实例和页位置一致。既有 Finding 深链、旧导航和复核入口继续可用。 |
| DC-UT03 | 接口/浏览器 | T01/T03 | 未登录得到 401。只读者在其范围内可读，显式访问未授权范围返回 403；未授权实例的事件、计数与拓扑均不可见。失败且无法保证完整结果时显示可重试错误。 |
| DC-UT04 | 浏览器 | T02 | K8s 事件、Prometheus、VictoriaLogs 和 Alertmanager 四类均折叠。Enter 展开，AI 引用定位，复制文本脱敏。一个来源失败不清空其他来源。 |
| DC-UT05 | 单元/事务 | T03 | 幂等键与请求体一致重试复用 ID，内容不同返回 409。两端使用同一版本提交状态，只有一个写入成功。非法状态流转拒绝并保留记录。 |
| DC-UT06 | 单元/集成 | T04 | 重放同源事件仅保留一份。恢复先于告警到达时，旧 firing 不回退更新较新的状态。跨环境同名不归并。拆分后成员、时间线和计数同步更新。 |
| DC-UT07 | 集成/浏览器 | T05 | 启动任务后失败或超时。保存原输入与已有成功版。重试生成新任务，旧任务结束不能覆盖新任务。取消后验证无迟到提交。 |
| DC-UT08 | 单元/接口 | T05 | 模型返回伪造引用、只含历史线索、读取时范围变化。分别剔除无效引用、标记证据不足、阻止结论持久化且保留授权审计。 |
| DC-UT09 | 集成/浏览器 | T06 | 图中一个节点不可见，并存在环和缺失节点。返回结果有界，剔除越权边端点与衍生统计，显示覆盖范围。 |
| DC-UT10 | 接口/真实环境 | T07 | 禁用连接器、凭据失效、超时、恢复。各状态独立展示。列表、审计及错误响应不出现密钥或未过滤上游响应。 |
| DC-UT11 | 事务/集成 | T08 | 两人编辑同一策略产生版本冲突。重复触发进入冷却，禁用后保留历史但停止新任务。策略只能影响授权范围。 |
| DC-UT12 | 发布 | T01–T08 | 用旧代码读取加法迁移后的环境，复测 Findings、LDAP、用户组继承、审计、Wiki。新版本按环境启用和撤回。 |

## Zabbix 问题与来源覆盖

数据源配置、连接校验和采集管理见[资源管理](../resource-management/design.md#zabbix-接入与同步)。

| 编号 | 操作／条件 | 预期 | 方式 |
| --- | --- | --- | --- |
| TC-04 | 验证成功后预览并保存 | 数据源等待首次正式同步，总览未出现预览记录 | Go 自动 |
| TC-07 | 上游撤销主机组读取权限 | 标记权限不可用，不展示该组旧数据 | Go 自动 |
| TC-08 | 回填同一问题的恢复事件 | 默认当前列表去除该事件，含最近恢复后带恢复时间出现 | Go 自动 |
| TC-09 | 越权用户查询列表、保存或改范围 | 数据库的快照、计数及元数据不会在响应显示 | Go 自动 |

### Holmes 首轮集成回归

| 场景 | 输入与可观察结果 | 自动化位置 |
| --- | --- | --- |
| 主机告警调查 | 同一条快照分别以授权账号、其他业务账号访问。已绑定服务时发送服务端快照并显示结果，缺少绑定时返回 503，其他业务返回 404。 | incident/zabbix_test.go |
| 命名空间隔离 | 同一 Alertmanager 数据源中有 allowed 和 private 两条告警。对已授权记录进入引擎匹配，对不可见命名空间返回 404。 | incident/observability_test.go |
| 来源绑定 | 只改变 sourceId 发起同一请求。模拟服务收到一次调用，另一范围报告未配置。 | holmes/client_test.go |
| 长告警与键盘操作 | 在最近诊断发起调查，校验模型结果；向弹窗填入连续长单词，滚动至底部后检查宽度和关闭按钮，再打开用 Esc 关闭。 | web/e2e/browser-test.mjs |
| 原有统计 | 切换趋势窗口、级别和来源，检查统计、分页、最近记录、返回导航。 | web/tests/unified-diagnostics.test.ts、web/e2e/browser-test.mjs |

## 诊断助手与 AI 深度调查

**DC-UT90-E**　运行 web/tests/assistant-skills.test.ts，验证权限收缩、全部快捷问题、同名对象的范围和 Chat 隔离。在浏览器夹具验证章节引用、技能筛选及历史恢复。补充检查切换集群、停止等待、长地址、部分来源不可用和失效快照。真实模型、目标集群与真实告警另行验收。

**DC-UT90-D**。在最近诊断选择 Finding 并打开详情，确认 Kubernetes 事件、Prometheus、VictoriaLogs 和 Alertmanager 分别呈现来源状态并默认折叠。展开一项后其他来源保持折叠。

**DC-UT90-C**。用原型在健康告警中分别模拟无绑定、服务不可用和首轮超时，检查反馈、重试和原记录保留；用 Finding 场景输入观察后触发超时，重试应沿用原观察。现场区分 Portal JSON 超时与入口直接返回的 504。

**DC-UT90**

浏览器夹具覆盖 Finding 助手真实请求形状、回复显示、清除上下文，以及健康告警详情的结果和关闭。后端测试覆盖精确绑定与告警权限。现场另验收取消后重试、无绑定提示、跨业务和命名空间拒绝，及同一筛选下的总览数据一致性。

[需求](00-prd.md#诊断助手与-ai-深度调查)

| 用例 | 预期与证据 |
| --- | --- |
| DC-UT90-A 生产、测试与恢复 | Webhook 测试投递只出现在投递记录。重复生产投递只计一次，已恢复记录保留；见 `TestWebhookDraftTestDeliveryAndAlertLifecycle`。 |
| DC-UT90-B 诊断超时与重试 | `TestFindingReviewTimeoutReturnsGatewayTimeout` 及 `TestHealthInvestigationFailureKeepsSafeCodeAndTimeoutStatus` 验证响应分类。浏览器以模拟 API 验证状态显示。前置代理和真实模型另做现场验收。 |
| DC-UT90-C 统计和详情 | 测试桌面与窄屏的来源筛选、等比分组、详情打开及关闭。核对现有趋势不丢失。完整浏览器套件曾在基线复现 1280px 诊断总览高度断言，保留该限制与本次定向验证区分。 |


## Java 运行时诊断测试用例

| ID | 场景 | 预期 |
| --- | --- | --- |
| DC-JR-UT01 | 非 DNS 格式 cluster/namespace/pod/container | 拒绝目标 |
| DC-JR-UT02 | Pod UID 注入换行或控制字符 | 拒绝目标 |
| DC-JR-UT03 | dashboard/jvm/thread.top 模板 | allowlist 接受 |
| DC-JR-UT04 | OGNL/Shell/raw/heapdump/redefine | 拒绝 |
| DC-JR-UT05 | trace/monitor 无动态权限 | 拒绝 |
| DC-JR-UT06 | trace 时长大于 30 秒或类/方法格式异常 | 拒绝 |
| DC-JR-UT07 | Session 状态跳跃或终态重新激活 | 拒绝 |
| DC-JR-UT08 | TTL 小于 1 分钟或超过 30 分钟 | 拒绝 |
| DC-JR-UT09 | Pod UID/Container ID 变化 | 会话 STALE，不继续执行 |
| DC-JR-UT10 | 用户跨 cluster/namespace 发起任务 | 403，且无 Kubernetes 写操作 |
| DC-JR-UT11 | Attach/port-forward 失败 | 保存阶段和错误码，不显示 ACTIVE |
| DC-JR-UT12 | 用户停止或 TTL 到期 | 关闭 Agent/隧道，审计留存 |
| DC-JR-UT13 | Holmes MCP 调用会话过期 | 拒绝工具调用 |
| DC-JR-UT14 | 原始证据包含 token/password/authorization | 脱敏后保存 |

### 当前测试执行记录

领域包的独立单元测试覆盖目标校验、命令白名单、状态转换和 TTL 边界；测试在独立 Go 1.23 临时模块中执行通过。该结果不等同于仓库 Go 1.26.5 全量测试、前端 E2E、三轮回归或真实 Kubernetes/Arthas 集成验收。后续 CI 与现场验证必须补齐 UT09–UT14。


### P1 新增测试覆盖

- Java 镜像、java/javaw command、JVM 环境变量名称识别；普通 Nginx 容器不识别。
- `language_type=java` 能发现由脚本启动的私有镜像业务容器。覆盖单容器、默认业务容器、显式多选优先级、缺失或错误容器名。标签不会将普通 Sidecar、原生 Sidecar、初始化容器或临时容器加入列表。验证定向目标匹配复用相同规则，前端详情展示标签来源。
- namespaced Pod API 路径、Bearer 认证、Pod UID/Container ID/分页 token 映射。
- 环境变量值不进入候选对象和页面输出。
- 非法 Namespace、超出 200 的 page size、含控制字符的 continue token 拒绝。
- Portal `directoryBackend` 正确转发发现请求及后端错误。
- 页面对 Pod/容器数据进行 HTML escape；未完成 P2 前不暴露活动 Attach 动作。

以上是 P1 单元/UI 测试覆盖；跨 Namespace 越权、集群 RBAC、真实 containerd 和 Java 8/21 集成仍需测试集群验收。


### P2 会话持久化新增自动化覆盖（2026-12-03）

- SQLite Repository：创建后重读及列表查询；跨操作者读取/状态转换返回 not found；状态 compare-and-swap 阻止旧状态重放。
- 并发目标约束：同一 Pod UID/container 的第二个活动会话创建失败；首会话进入终态后允许新会话创建。
- Manager：默认 15 分钟 TTL、31 分钟 TTL 拒绝、过期会话拒绝进入普通执行状态；任意 raw 命令模板仍拒绝。
- 以上为自动化单元/SQLite 集成覆盖。TTL worker 清理、API 授权链路、真实多实例并发、进程重启后的执行器恢复以及 Kubernetes/Arthas Attach 尚未验收。


### P2 会话元数据新增测试

- SQLite 会话创建、读取、列表按 actor 隔离；其他 actor 读取或状态转换返回 not found。
- 状态转换采用 compare-and-swap；旧状态重放返回 conflict，不能跨越状态图。
- 同一 cluster/namespace/Pod UID/container 同时只能有一个活动会话；终态释放唯一锁。
- 过期会话在 Manager 的创建/读取/列表路径触发回收，状态转为 `TIMED_OUT`，并允许目标创建新会话。
- Repository 直接创建时再次拒绝缺失 Container ID、非法目标和超出 TTL 上限的会话。
- Session 失败信息脱敏 token、password、Bearer 凭据，规整控制字符并限制长度。

这些测试仅覆盖会话元数据与状态管理；Ephemeral Container、JVM Attach、PortForward、Evidence/MCP 及真实集群故障恢复仍待验证。


### P2 Ephemeral Container 新增测试

- 成功路径验证固定 digest 镜像、目标容器、UID/ResourceVersion 前置条件和非特权安全上下文。
- 已存在同名 Ephemeral Container 时拒绝追加。
- Pod ResourceVersion 变化、Pod UID 变化时拒绝写入。
- 非 digest 固定镜像拒绝写入。
- 所有拒绝路径断言 PATCH 写操作次数为 0；注入写入结果不明确时不自动重试。

这些测试使用 HTTPS 测试服务器模拟 Kubernetes API；不替代真实 kubelet/containerd 对 targetContainerName、PID namespace、PodSecurity 和 Arthas Attach 的兼容性验收。


### P2 Kubernetes Streaming / 目标用户身份新增测试

- WebSocket Exec 使用 HTTPS、CA、Bearer Token，路径、container、command 和 stdin/tty 禁用参数正确；仅转发 stdout/stderr 指定通道。
- 远端 Error 通道、未知通道、无效目标、HTTP API 地址和 Context 取消必须安全失败；超时或取消后不能继续保持活动连接。
- Discovery Transport 必须先校验 cluster 和 Pod/Container 当前身份；Pod UID/Container ID 不匹配时断言 Exec 未发生。
- 目标容器 runAsUser/runAsGroup 优先于 Pod 默认值；两者分别覆盖；没有显式 runAsUser 时拒绝注入。
- 调试镜像安装包必须使用官方版本资产和固定 SHA256；构建参数必须提供 digest 固定的 JDK 21 基础镜像。
- 当前自动化使用 HTTPS 测试服务器和 fake transport，不代表真实 kubelet/containerd/Java Attach 验收。真实集群还需验证 PID/Mount Namespace、UID/GID、Java 8/21、PSA、SELinux、网络策略和异常清理。

### DC-JR-UT12 Arthas 工作台原型对齐回归

| 层次 | 用例与预期 |
| --- | --- |
| 前端单测 | 三个入口及工作台激活正确，未授权用户无导航组。旧查询与会话链接继续路由；HTML 对实例字段做转义。 |
| 浏览器 API 夹具 | 从总览直达历史，验证任务筛选与每页 10 条。发现实例后翻页、搜索并打开目标身份。向导缺少风险确认时创建请求数保持为零；提交后在工作台预选首个模板，发送线程 ID 参数。覆盖只读账号、无许可直链、发现失败与 390 px 窄屏。 |
| Go Portal API 与浏览器 | 通过本地 SQLite 与运行时、告警、模型夹具，验证告警核对、PID 选择、模板输出、停止、历史回看与证据调查。 |
| 可交互原型 | 打开 Java Runtime 场景，验证范围筛选、实例详情、跳过风险确认被阻止、模拟创建和 PID 选择。 |

本地验收结果（2026-12-05）：`make web-check` 通过，47 条前端测试全部通过。`make web-e2e` 通过，含 958 px 总览卡片重排及 390 px 工作台检查。Java 发现与会话 Go Portal 测试、带浏览器的本地联调、三个相关 Go 包测试和打包原型交互均通过。真实集群、真实 Alertmanager 和实际模型的现场验收跳过。

### P2 Arthas Attach 与命令执行新增测试

- 调试容器 Exec 参数必须是固定的 arthas-boot/arthas-client 命令及结构化参数，不接受 Shell；Attach 关闭 HTTP 端口并使用 Session 独立 Telnet 端口。
- SQLite 对同一 Pod 网络命名空间内的活动 Session 端口建立唯一约束；终态释放端口，同 Pod 不同容器不得重复占用。
- Attach 前重查 Pod UID/Container ID、目标有效 UID、cgroup 归属、PID/PID Namespace/Mount Namespace/start-time ticks；PID 重用或进程身份变化时不得 Attach。
- Attach 成功后 `session` 返回的 JAVA_PID 必须与选中 PID 相同；Attach 或 Ready 失败由编排器验证 Agent 归属后清理。
- 命令模板编译覆盖 dashboard、jvm、thread、sc、sm、monitor、trace；raw/OGNL/shell/heapdump/redefine 和未授权动态命令拒绝。
- 命令输出限长、凭据脱敏；Stop 只能由 STOPPING 状态及会话独占端口触发。
- 当前为模拟 Kubernetes/WebSocket 与 fake Arthas 客户端测试；真实 Java 8/21、containerd、PSA、SELinux、NetworkPolicy、故障注入和清理恢复仍是集群验收项。


### P2 Arthas Runtime Session 隔离回归（2026-12-03）

| 用例 | 输入/操作 | 预期结果 |
| --- | --- | --- |
| JR-P2-SEC-001 | 使用 Session A 的目标和 Session B 的 Ephemeral Container 名称执行 Attach | 拒绝；不得调用 Kubernetes Attach |
| JR-P2-SEC-002 | Execute 时 clusterID 与 Session.Target.Cluster 不一致 | 返回目标无效；不得执行 JVM 发现或 Arthas 命令 |
| JR-P2-SEC-003 | Execute 使用其他 Session 的调试容器名 | 返回目标无效；不得访问 Kubernetes exec |
| JR-P2-SEC-004 | Stop 使用其他 Session 的调试容器名 | 返回目标无效；不得停止 Agent |
| JR-P2-SEC-005 | Stop 使用不匹配的 clusterID | 返回目标无效；不得访问 Kubernetes exec |
| JR-P2-SEC-006 | Session 已过期后执行 Attach | 返回 SessionExpired；不得执行 Attach |
| JR-P2-SEC-007 | Attach/Execute/Stop 传入空 Runtime Client | 返回 RuntimeUnavailable，不 panic |
| JR-P2-SEC-008 | WebSocket 握手期间取消 Context | 返回 context.Canceled，调用方可识别取消而非普通连接失败 |
| JR-P2-SEC-009 | CI 在任意 UTC 执行时刻运行 Session 测试 | 测试不依赖固定历史时间，结果稳定 |

以上自动化用例已纳入 GitHub Actions #573。真实集群 Attach/Stop、Java 8/21 和 PodSecurity/SELinux 测试仍需独立试点验收。

### DC-JR-UT-P2-10 会话联调及回归

| 轮次 | 链路与输入 | 验收结果应观察到 |
| --- | --- | --- |
| 第一轮 | 发现 → 创建 → PID 选择 → ACTIVE → JVM 模板 → 停止 | Portal 实际请求正式 API，返回真实状态和模板输出，手工停止清理成功 |
| 第二轮 | 跨 Origin、非法 PID、重复会话、未授权模板、取消 | 请求被拒绝或正确取消，运行时无额外 Attach |
| 第三轮 | 已存在会话的目标身份变化、清理重试与进程恢复 | 旧会话不能执行，只有确认清理后才释放目标占用 |
| 真实集群 | Java 8/21、containerd、专用执行身份、Pod Security、目标重建 | 记录 Pod UID、容器身份、状态、Agent 监听与临时容器退出证据 |

`TestJavaRuntimeSessionPortal` 启动正式 Portal、SQLite 和 Kubernetes TLS/WebSocket 协议夹具。设置 `JAVA_RUNTIME_BROWSER_BIN` 并预先运行 `npm --prefix web run build` 时加入 Chromium 端到端步骤。集群现场验收单独记录。

#### P2-10 执行记录（2026-12-04）

Chromium → 正式 Portal API → SQLite → Kubernetes HTTPS/WebSocket 夹具的会话专项连续执行三轮。每轮覆盖登录、创建、重复占用、PID 选择、模板输出、停止、取消、历史、跨 Origin 和跨用户访问、Pod UID 变化。每轮同时验证 WebSocket 退出状态，以及服务重启后 Agent 清理检查点和调试容器退出门槛。Go 全量、构建、竞态检测、OpenAPI 契约、Web 全量与三个受影响原型的浏览器交互检查均已执行。

现场验收使用隔离的 K3s `v1.37.3+k3s1`、containerd `2.3.7-k3s1` 和 Debian 13。工作负载位于启用 Restricted 标签的试点命名空间，Portal 使用独立的只读与执行凭据。

| 实际操作 | 观察结果 |
| --- | --- |
| Java 21 跨 Mount Namespace Attach | 正式 API 读到 PID 1 并进入 ACTIVE，JVM 模板返回内容，随后会话进入 STOPPED |
| Java 8 跨 Mount Namespace Attach | 正式 API 读到 PID 1 并进入 ACTIVE，JVM 模板返回内容，随后会话进入 STOPPED |
| 取消和目标锁释放 | Java 21 停止后，同一目标可再次创建会话。选择前取消进入 CANCELED |
| 权限和请求边界 | 两套 JVM 均拒绝未经发现的 PID 与 raw 模板 |
| 集群清理核对 | 两个应用容器持续 Running，重启次数均为 0。三个会话调试容器均进入 Terminated，退出码为 0 |

初次现场验证遇到 Attach 超时。进一步复现看到 Java 8 的启动器可在 Agent 已加载时返回加载错误，因此最终实现根据回环端口的 `session` 返回值验证实际 JVM PID，同时保留时间预算和目标身份验收。以上结果针对该隔离集群，Rocky Linux/SELinux 与托管集群的验证仍属于对应环境的试点。

### DC-JR-UT-P3-01 会话证据

- Chromium 经正式 Portal API 执行 JVM 基础信息，展开证据，检查数值展示和任意 JVM 参数未进入证据。
- HTTP 集成测试检查命令保存反馈、会话结束后的读取、目标及摘要和跨账号拒绝。
- SQLite 集成测试检查重启回读、最近 100 条保留、到期即不可见及实际清理。

2026-12-04 本地验收通过 Go 全量测试、证据域与 SQLite 竞态检测、OpenAPI、Web 检查和交互原型。Chromium 经正式 Portal HTTP API、SQLite 和 Kubernetes HTTPS/WebSocket 夹具连续通过三轮浏览器验证，确认停止后重新打开会话可回读快照。白名单解析边界新增参数续行与数值范围检查，最终复验通过。真实 Kubernetes 现场记录见 P2-10。

### DC-JR-T09 Java 快照调查

| 验收场景 | 预期行为 |
| --- | --- |
| 同一会话采集两份快照，只选一份后调查 | Portal 只向 Holmes 发送所选快照，通过 MCP 返回数值及来源。 |
| 浏览器重新打开已停止会话 | 可以勾选证据、发起调查并看到结论与引用，同时保留快照详情。 |
| 无效快照、重复 ID、其他用户会话、跨源请求 | 请求被拒绝，Holmes 无法收到快照。 |
| 实例启用服务端工具，或模型请求其他工具 | Portal 拒绝调用或继续流程。 |
| 模型引用未选快照 | Portal 拒绝返回结果。 |
| Holmes 暂停等待工具结果时，所选证据已过期 | Portal 在工具调用前复核快照，拒绝发回证据。 |
| 只发布了其他命名空间的绑定 | Portal 提示当前范围未配置。 |

浏览器集成使用真实 Portal API 与 SQLite，Kubernetes 和 Holmes 由协议测试服务提供响应。三轮回归覆盖快照采集、会话停止后查看历史证据、调查及越权拒绝。另用官方 Holmes 0.48.0 镜像与本地模型协议测试服务跑通三次暂停、MCP 读取和恢复，核对了 Helm 渲染结果。正式环境验收还需连接真实集群的共享 Holmes 和获准使用的模型，用真实 Pod 快照复测。

### DC-JR-T10 / DC-JR-T11 告警联动与指标

| 视角 | 回归场景及验收结果 |
| --- | --- |
| 产品 | 从告警详情核对目标、看清影响、确认发起、打开会话并选择 PID。取消或未确认时无运行时副作用。 |
| 架构 | 源范围校验先于目标探查。GET 只读，POST 需要显式确认及 Origin。目标 UID 和容器 ID 都须匹配，注入和 Attach 前复核。 |
| 研发 | 类型客户端与契约一致。确认关联告警与会话审计，停留和证据计数使用 SQLite 记录。 |
| 运维 | 不带采集凭据返回 401。授权采集只返回聚合值。清理长时间停留、已过期未结束及容量接近上限有规则样例。 |
| 测试 | 验证未确认、错误 Origin、目标变化和同步失败；检查限流窗口。浏览器闭环串联告警、会话、证据与 Holmes 调查。 |

三轮 Chromium 与真实 Portal、SQLite 联调均通过。浏览器回归走 Kubernetes 和 Holmes 协议测试服务，覆盖建议确认、会话、快照及调查。接口测试覆盖告警在等待选 PID 时失效，阻止 Attach 并确认清理。Prometheus `promtool` 校验三条规则以及清理、过期、容量告警触发场景均通过。隔离 K3s 首轮发现 Arthas 4.3.4 在 JVM 指标分组标题后的分隔线使证据为空，已修复并在证据解析用例覆盖真实表格分隔线。

早期隔离 K3s 实验以测试告警快照和模型协议夹具验证 Java 8、Java 21 的底层 Attach、证据保存及清理。该记录属于实验室验证。

### PR #141 发布前复核（2026-12-04）

按本轮要求跳过真实环境验收。未访问目标 Kubernetes 集群、真实 Alertmanager 或实际模型。下表使用 Chromium、Portal API、临时 SQLite 与本地协议夹具。仓库级检查见 [PR #141 Checks](https://github.com/abchw517/kube-aiops/pull/141/checks)。

| 轮次 | 独立执行结果 | 覆盖 |
| --- | --- | --- |
| 1 | PASS，7.32 秒 | 告警核对与确认、打开会话、选择 PID、执行 JVM 模板、停止、从历史证据发起调查 |
| 2 | PASS，5.85 秒 | 从独立数据库和浏览器配置重复上述链路，并验证跨源和越权请求被拒绝 |
| 3 | PASS，5.88 秒 | 再次独立执行完整链路，含移动视口、原始输出的 HTML 转义、停机后证据引用 |

三轮分别执行 `JAVA_RUNTIME_BROWSER_BIN=/path/to/chromium go test -count=1 -v -run '^TestJavaRuntimeSessionPortal$' ./api/internal/portal`，前置运行 `make web-check` 构建前端。每轮还执行同一组后端断言，包括告警在等待 PID 时失效、容器身份变化、其他用户会话不可见、未配置或不安全的 Holmes 连接拒绝调用、证据在工具暂停期间过期。完整 Portal 浏览器 E2E、Go 全量测试、Go vet、OpenAPI 契约、Java Portal 竞态测试及三条 Prometheus 规则语法检查独立执行。

| 评审视角 | 核对项 | 可复查证据 |
| --- | --- | --- |
| 技术 | 核对不可变目标身份、注入与 Attach 前的当前授权复核、未清理前保留唯一目标锁、调查工具只读取本次选中证据。 | `TestJavaRuntimeSessionPortal` 的目标变化、失效告警、证据引用和过期断言，以及 `TestOrchestratorRecoveryRetainsLockUntilCleanupSucceeds`。 |
| 研发 | 核对 Session API 与生成客户端契约、SQLite 状态转换与证据隔离、执行与清理并发。 | `make api-contract-check`、`go vet ./...`、`go test -count=1 ./...` 及 Java Portal 的 `go test -race`。 |
| 运维 | 原生 Prometheus 规则从 Kubernetes 清单目录迁出。试点调试写权限仅匹配精确的命名空间 Role 和专用 ServiceAccount，通用读取账号维持只读。指标接口需要独立鉴权。 | `config/prometheus/java-runtime-rules.yaml`、`test_rbac_lint_requires_exact_java_runtime_role_and_service_account`、`TestJavaMetricsReportsStuckCleanup` 与采集端点 401 / 200 断言。 |
| 测试 | 三次独立运行同一前后端链路，同时核对未确认、跨源、限流、第三方会话访问及非法证据引用等拒绝行为。 | `TestJavaRuntimeSessionPortal`、`TestJavaAlertConfirmationBudget`、`web/e2e/java-runtime-session.mjs` 以及上方回归表。 |
| 产品 | 从告警到会话的目标核对、人工确认、选择 JVM、停止后查看历史证据与结果引用均可操作。 | Chromium E2E 检查确认入口、自动定位新会话、窄屏证据详情和停止后重开调查。 |

CI #577 在 Kubernetes Schema 检查中报 `missing 'kind' key`。规则继续使用 Prometheus 原生格式，部署文档的路径同步更新。完整预检另发现试点 Role 与通用只读基线冲突，修复限定为该示例角色及专用主体，同时增加正反例。调试容器等待脚本使用 POSIX 计数循环，并验证 960 次两秒等待及退出标记行为。


### JVM 命名空间权限与操作审计

| 场景 | 验证 |
| --- | --- |
| 归属与权限 | 未归属、已从库存移除、未授权和不同集群的同名命名空间均不可见。不同业务线的读写权限不可拼合。 |
| 归属撤销 | 撤销对应角色授权，不影响其他业务线。恢复归属后需重新授权。角色保存时重新核对归属。 |
| 诊断与命令 | 实例及告警直接创建会话。核对命令、执行门禁、本人会话、目标身份和新旧镜像快照。 |
| 审计 | 验证操作者、Pod UID、容器、PID、命令及结果，按操作类型和范围查询。普通用户无法读取其他业务线的历史记录。 |
| 集群验收 | Go 和浏览器夹具覆盖工作流。现场镜像拉取、临时容器和 JVM Attach 单独验收。 |

### Java 规则迭代验收

覆盖默认注解、业务容器定位、排除优先、规则首命中、独立规则、恢复继承和过期版本发布。交互覆盖拖动、预览、发布与实例版本刷新。


### 标签与界面回归

验证标签键值格式、分页请求携带 selector、多容器定位、sidecar 排除、预览命中依据、规则页分区和发布后发现版本。

### 诊断任务独立读取

在未配置执行器的 Portal 夹具中，验证空历史、已有任务、状态和保存的证据均返回 200，匿名访问返回 401，读取他人任务返回 404，无效的创建请求返回 400，缺少执行通道的有效申请不会启动会话。

### Arthas 调试镜像平台配置

受管范围无已发布镜像时返回 `EXECUTION_IMAGE_UNAVAILABLE`。其他条件满足时，旧镜像发布或回滚后返回 `AVAILABLE`，不受旧能力字段影响。JVM 页面在受阻时显示原因并隐藏启动入口。

| 场景 | 验证 |
| --- | --- |
| 登记与发布 | 拒绝标签、重复登记和未登记镜像。登记员可添加清单，发布者提交后直接生效且历史记录说明、时间和操作者。 |
| 登记弹窗交互 | 使用鼠标和键盘填写 digest、镜像名称、Arthas/JDK 版本、架构和备注。校验失败保留输入。点击取消或按 Esc 关闭，取消后焦点返回登记入口，重新打开可填写新的登记信息。用有效 digest 回归登记及登记并发布。 |
| 权限与版本 | 只读账号只能查看授权范围。登记、发布、回滚分别校验。命名空间权限不得更改其他命名空间、集群或全局默认。过期版本、重复发布和跨范围回滚被拒绝。 |
| 回滚与恢复继承 | 回滚恢复旧镜像并新建版本；恢复继承按命名空间、集群、全局及部署配置解析。旧已发布历史保留，旧待审不生效。 |
| 会话兼容 | 发布前的会话保留原镜像，发布后的新会话固定新 digest。新会话受目标范围权限和执行门禁控制。 |
| 历史版本维护 | 验证按版本或说明检索、当前版本保护、取消、删除留痕、跨范围拒绝、过期版本冲突、已删除目标不可回滚和上级镜像预览。用 Chromium 覆盖桌面与 390px 窄屏。 |
| 环境验证 | 浏览器和本地 API 夹具验证权限、发布和回滚。真实镜像拉取、节点兼容性和 Attach 归目标环境现场验收。 |

### Arthas 工作台运行策略与工作区校准

覆盖未选范围的只读镜像入口、旧 API 的 404 提示、双卡布局、保存后的准入变化、读取和保存权限、修订冲突、存量会话保留、TTL 和按命名空间的并发限制及任务证据侧滑。

- 验证命名集群只能通过与目录直连地址匹配的独立执行器启动新会话。覆盖集群未绑定、未允许的命名空间、地址变更及仅上报模式。浏览器检查归属筛选、诊断入口、操作审计和移动端布局。

### Java 运行策略控制台配置

覆盖无 Java 目标环境变量时，使用 API 保存执行身份、发布镜像并创建、执行和清理会话。分别验证未配置、历史恢复通道、旧镜像阻断、显式停用及凭据隔离。真实镜像冒烟覆盖动态 Attach、匿名回环拒绝和 JVM 内独立到期。

| 场景 | 预期结果 |
| --- | --- |
| 管理员管理当前归属范围 | 执行器核验和启停成功，记录时间、操作人和版本 |
| 访问未归属范围或提交过期版本 | 拒绝配置写入 |
| 移除命名空间的最后一项归属 | 清除该范围凭据，保留修订记录 |
| 使用发现凭据或权限不足的凭据 | 拒绝核验 |
| GET 执行器配置与历史 | 仅返回状态、身份及审计元数据 |
| 共享 Holmes 启用服务端工具 | 发现模型仍返回别名；新增、修改绑定及发起调查均被拦截 |
| 页面完成执行器核验、保存和记录查询 | 能力与配置记录展示当前结果 |
| 继承身份配置 | 用集群连接身份核验允许范围，无需提交 Token。权限不足时保存失败。 |
| 变更记录 | 读取本命名空间的配置变更与相关上级镜像修订。只读用户不返回管理审计数据。 |
| Java 执行器核验失败 | API 返回具体错误码。命名空间 RBAC 不足时显示缺少的动词和资源；部署配置登记的直连客户端可用于核验。 |
| Holmes 启用了两个工具集 | 模型发现可用。保存绑定仍被阻止，并显示可识别的启用工具集名称。 |

### 运行时总览迭代

验证四张卡片及范围跳转、任务筛选、待定位明细、告警目标核对、执行阻塞、发现失败与越权旧缓存隔离。浏览器以模拟 API 覆盖流程。

### Arthas 控制台统一配置

覆盖未标记镜像发布即生效、登记并发布权限、冲突时事务回滚、范围继承及已运行会话固定镜像、失败定位与到期清理。

### DC-JR-UT20 Arthas 工作台布局迭代

验证已有会话续接、单页确认与未确认零提交、首个模板预选、结果分区、证据选择与刷新、规则发布后实例版本、策略与镜像回滚、审计会话链接、只读权限及 390 px 布局。使用库内单测和模拟 API 浏览器回归，检查证据刷新、仅导出所选结构化快照及调查请求仅包含所选快照 ID。现场验收另行覆盖 Kubernetes Attach、实际 Holmes 和镜像仓库。

## JVM 堆快照与 Arthas 控制窗口

DC-UT42 · 验证四个页签在桌面与窄屏的显示顺序为诊断模板、堆快照、Arthas 控制窗口、证据与 AI，第三项默认选中，切换后显示对应内容且不会串页。

使用两名操作者及两个命名空间。验证仅执行权限不可保存、白名单优先于 ALL、并发写入返回 409、回滚追加修订、搜索与作用域隔离。故意拒绝历史表写入时，生效版本保持不变。升级旧库后保留原名单及修订号。

覆盖路径穿越、非法或未确认输入、配置版本并发冲突、后台状态、字节完整性、已停止会话拒绝下载和命令策略。浏览器验证路径默认值、快照生成、下载入口、命令输出、配置保存与移动布局。

DC-UT42 · Go 和 Web 分别覆盖空策略、仅白名单、参数、大小写、同名冲突、全禁与白名单例外。SQLite 验证重启、跨集群和命名空间隔离、损坏记录拒绝读取与旧修订冲突。会话测试使用本地 JVM 替身，验证普通命令返回、直接提交被拦截、重置后恢复。浏览器验证草稿、历史回填、窄屏及只读状态。现场需用已授权测试 JVM 验证客户端实际输出和超时，模拟测试不代表现场验收。

## Arthas 会话有效期

验证四级覆盖、不同命名空间应用同名隔离、删除后继承、旧策略回退、过期修订冲突、告警发起命中、历史记录不变及运行策略浏览器交互。

## 浅蓝工作区

核对折线和堆叠图同日总量一致。切换环图后检查数量、过滤和恢复。390 px 下查看任务到期时间及详情，翻页和状态过滤不得显示隐藏行。 [交互原型](../portal-ui/layout.html#tasks)

## 统一分页接入

最近诊断、诊断任务及各游标列表统一调用共享分页。Arthas 任务支持条数设置，筛选后回到第一页。实例扫描的 limit 仍由发现查询设置管理。 组件规范与验收见[前端 UI 统一分页](../portal-ui/05-unit-test-cases.md#统一分页子功能)，[交互原型](../portal-ui/pagination.html)。

## JVM 操作记录分页

61 条样例以 10 条分页共 7 页，切换自定义 13 条共 5 页，刷新保持有效条数。后端验证末页、越界回到末页、空结果、非法参数及旧游标兼容。历史业务绑定只能统计并读取有权记录。浏览器验证筛选后回第一页，查询失败保留当前有效记录，403 清空列表及分页。

[共享分页交互原型](../portal-ui/pagination.html#jvm-operations)

本次验证记录如下。

- 53 项前端单元测试、TypeScript 类型检查、生产构建及完整浏览器 E2E 通过。
- `TestJavaOperationsNumberedPagination` 验证真实 SQLite 上的分页、筛选总数、越界页、非法参数和旧游标兼容。
- `TestJavaAuditRestrictsHistoricalBusinessRecords` 验证历史业务授权约束同时用于页码模式的列表与总数。
- 启用本地 Chromium 的 `TestJavaRuntimeSessionPortal` 通过浏览器 → Portal API → SQLite 联调，验证每页条数及筛选，同时回归会话、证据调查和镜像发布回滚。
- 本地模拟服务验证 1440、390、320 px 无整页横向溢出，失败翻页可重试，筛选更新后的过期响应被忽略，403 后清空记录和分页。
- OpenAPI 契约检查、Go vet 通过。lint 维持已有 23 项警告。未访问真实集群、告警服务或模型。

## 诊断任务与 JVM 实例分页

验证诊断任务第 2 页刷新恢复及筛选复位。验证 12 个候选默认显示 10 条、批内第二页、继续扫描、上一批末页、刷新恢复、自定义 3 条和关键词匹配后回到第一页。

[统一分页交互原型](../portal-ui/pagination.html#jvm-instances)

本次验证通过 TypeScript 类型检查、53 项前端单元测试、生产构建和完整浏览器端到端回归。两页在 1440、390、320 px 下无整页横向溢出。使用模拟接口验证跨批翻页和原型交互。


## V3.2 原型一致性修复（2026-12-18）

分页覆盖 0 条、5 条、越界、前后页、非法参数、不同授权范围、旧游标、RCA 和拓扑目录、公用组件自定义 7 条。

在同集群、同命名空间的两个业务下验证隔离。覆盖无证据的告警、人工事件关联指标、无证据读取权限、重复参数以及授权过程中新增范围。

## 一键调查与根因分析复核 · c607537 评审整改

| 场景 | 操作及期望 |
| --- | --- |
| R1–R2 | 改观察后点概览重试，网络无 POST。明确提交后丢弃首次 202 响应，重放返回同一任务 |
| R3 | H1 填依据后预览 H2，显式切换时草稿为空，返回 H1 恢复原文 |
| R4 | 构造起止顺序正确但早于事件一年的回执，返回 400。未来和逆序同样拒绝 |
| R5–R7 | A 超时后 B 成功，默认进入 B。模拟历史页断网后恢复，确认只有读请求。租约超时后迟到结果无效 |
| R8–R10 | 撤销权限、过期证据禁用快捷入口。并发读共享单次请求，失效后重新加载 |

代码用例见 `rca_recovery_test.go`、`rca_workflow_test.go`、`rca-actions.test.ts` 和 `web/e2e/browser-test.mjs`。断网、丢失响应及原告警重入另使用本地 Go 夹具与浏览器演练。
