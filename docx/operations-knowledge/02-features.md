# 运维知识库 · 功能拆解

[设计方案](design.md) · [PRD](00-prd.md) · [页面拆解](01-pages.md) · [用户故事](03-user-stories.md) · [开发任务](04-development-tasks.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

<a id="zabbix-113"></a>

## OK-F113 · 主机复盘召回边界

GET decision-tree 可返回 hostCases。排除本事件、归并记录、失去引用的证据以及未验证结果。

[OK-D113](design.md#zabbix-113) · [OK-R113](00-prd.md#zabbix-113) · [OK-P113](01-pages.md#zabbix-113) · [OK-US113](03-user-stories.md#zabbix-113) · [OK-T113](04-development-tasks.md#zabbix-113) · [OK-UT113](05-unit-test-cases.md#zabbix-113) · [Zabbix 调查演练](../portal-ui/aiops-workspace.html#zabbix)

<a id="roadmap-112"></a>

## OK-F112 · 事件知识召回与复盘

自动召回按事件与资源类型匹配。手动查询支持标题、信号、正文和适用范围关键词。检索请求按发起顺序丢弃过期响应，关联操作仅展示手册。

[OK-D112](design.md#roadmap-112) · [OK-R112](00-prd.md#roadmap-112) · [OK-P112](01-pages.md#roadmap-112) · [OK-US112](03-user-stories.md#roadmap-112) · [OK-T112](04-development-tasks.md#roadmap-112) · [OK-UT112](05-unit-test-cases.md#roadmap-112) · [迭代路线演练](../portal-ui/aiops-workspace.html#rca)

<a id="six-layers-v3"></a>

**V3.1 · 知识数据的归档边界**　平台库内的知识数据随 SQLite 快照归档，独立文件、外部 Wiki 及密钥需分别保护。知识管理员可用离线副本核对案例，外部调查令牌不能直接发布内容。 [接入与验证](../install-deployment.md#v31)

**V3 迭代实现 · 运维知识治理**　按来源与外部 ID 标识页面。过滤脚本和样式，转换正文后走既有脱敏、预览和审核。 [配置、边界与回退](../install-deployment.md#v3-rollout)

## 已验证案例与 Wiki 同步 · OK-F100 · V3 规划

来源按范围、页面 ID 与版本去重。现有 JSON 目录与产品专用适配器区分展示。同步冲突保留已发布版本，不完整扫描禁止批量删除。

[交互演练](../portal-ui/aiops-workspace.html#wiki) · [总体设计](../diagnosis-console/design.md#six-layers-v3) · [OK-P100](01-pages.md#six-layers-v3) → [OK-F100](02-features.md#six-layers-v3) → [OK-US100](03-user-stories.md#six-layers-v3) → [OK-T100](04-development-tasks.md#six-layers-v3) → [OK-UT100](05-unit-test-cases.md#six-layers-v3)

覆盖知识检索、预览、全文、诊断关联、草稿、审核发布、版本、问答、反馈、导入与同步。当前检索交互以本文件开头的「知识检索与快速预览」为准。

<a id="rca-99"></a>

## 已验证事件复盘 · OK-F99

GET 返回 canDraft 与 canLink。POST draft 再校验权限、摘要与 reviewRevision，未验证或版本冲突返回 409。按来源和版本去重。

[OK-P99](01-pages.md#rca-99) → [OK-F99](02-features.md#rca-99) → [OK-US99](03-user-stories.md#rca-99) → [OK-T99](04-development-tasks.md#rca-99) → [OK-UT99](05-unit-test-cases.md#rca-99)

<a id="current-98"></a>

## 从事件结论沉淀知识（当前版本）

提交时复核当前结论和目标文档版本。冲突时拒绝写入。问答仅使用 Wiki 的 Holmes 配置，保留独立检索。

[OK-P98](01-pages.md#current-98) → [OK-F98](02-features.md#current-98) → [OK-US98](03-user-stories.md#current-98) → [OK-T98](04-development-tasks.md#current-98) → [OK-UT98](05-unit-test-cases.md#current-98) · [交互原型](prototype.html)

> 下文与本节冲突的旧引擎接入、实时诊断结果和在线复核流程已退役。存量升级见[迁移清单](../install-deployment.md#存量实例切换清单)。

## 知识检索与快速预览

| 编号 | 功能 | 规则 |
| --- | --- | --- |
| DWL-F-04 | 知识检索与排序 | search 输入提交时保留其他条件，筛选切换清除旧游标，最近更新使用服务端全量排序 |
| DWL-F-05 | 知识结果摘要 | 文字高亮先转义，状态、团队与版本以实际文档元数据为准 |
| DWL-F-06 | 快速知识预览 | 打开时按所列版本请求；关闭取消请求，迟到的响应无法覆盖其他预览或新页面 |

## 文档治理与诊断联动

[PRD v1.0](00-prd.md#文档治理与诊断联动) · [页面](01-pages.md#文档治理与诊断联动) · [用户故事](03-user-stories.md#文档治理与诊断联动)

### OK-F01

**有权关键词搜索与稳定分页** · [OK-P01](01-pages.md#ok-p01) · [OK-US01](03-user-stories.md#ok-us01)

- 输入关键词、环境 ID、业务线 ID、资源类型、知识类型和游标。服务端先限制可读生效版本，再匹配及计算筛选项、总数与结果。索引覆盖标题、信号和正文，中文输入包含词或字组匹配。支持原始错误中带空格和标点的 Reason。
- 结果按信号精确命中、资源和症状组合、文本相关性、复核状态排序，ID 打破同分。无匹配返回空集合；索引不可用返回可重试错误。页面换筛选、关键词或排序后清游标。

### OK-F02

**结构化知识详情与固定版本** · [OK-P02](01-pages.md#ok-p02) · [OK-US02](03-user-stories.md#ok-us02)

- 缺省返回当前生效版，显式版本返回允许读取的快照。旧版本提示更新。输出模板章节、责任团队、适用条件、可见范围的授权视图和复核日期。渲染富文本时仅使用项目允许的安全格式；链接、代码示例不自动执行。
- 关联案例、引用和来源计数仅包含有权内容。无权和不存在返回同等公开反馈；撤回历史走治理接口。

### OK-F03

**Finding 只读推荐** · [OK-P03](01-pages.md#ok-p03) · [OK-US03](03-user-stories.md#ok-us03)

- 后端根据现有实例和 Finding 身份加载已授权对象，从本次诊断读取信号及资源类型，从资源目录解析范围。
- 先校验用户可见目标及 Finding 适用性，再按已验证和匹配信号排序，返回最多 3 条手册或案例及匹配原因。无有效范围时给出可区分的解析状态；空匹配及加载失败可独立处理，页面其它区域保持可用。

### OK-F04

**将诊断关联到已有知识** · [OK-P02](01-pages.md#ok-p02)、[OK-P03](01-pages.md#ok-p03) · [OK-US04](03-user-stories.md#ok-us04)

- 有权限人员选择已生效手册，在已保存的 Finding 复核上建立关联。记录稳定 Finding 身份、复核版本、手册 ID 和关联时版本。
- 对同一 Finding 和手册只创建一次关系，重复请求保留首次记录。关联不产生知识版本。反向列表按 Finding 的读取权限过滤。撤回手册后历史关联仍存，值班入口停止推送该手册。

### OK-F05

**草稿、修订与脱敏候选** · [OK-P03](01-pages.md#ok-p03)、[OK-P04](01-pages.md#ok-p04) · [OK-US05](03-user-stories.md#ok-us05)

- 手工、Finding、导入和同步统一创建或更新候选。Finding 草稿由服务端固定已保存版本，填入可信范围和脱敏内容，不复制现场原始凭据、完整日志或模型对话。
- 草稿允许未完整字段。送审校验类型必填、目标范围及基线版本。按条目区分生效版本和候选版本。已有候选时提示继续编辑。导入正式进入候选，审核前默认不可检索。

### OK-F06

**审核发布、撤回与复核治理** · [OK-P04](01-pages.md#ok-p04)、[OK-P05](01-pages.md#ok-p05) · [OK-US06](03-user-stories.md#ok-us06)

- 对当前候选预览脱敏差异。审核发布校验目标权限、是否要求双人、候选版本、已生效基线与幂等键。驳回保留原因及草稿，撤回事务更新可见状态和审计。到期行为按 PRD 类型区分。
- 复核队列按日期与状态过滤。确认复核更新下次日期和审计；正文变化走新版本。移交团队记录原团队、新团队与操作时间。

### OK-F07

**统一范围与权限** · 跨页面 · [OK-US07](03-user-stories.md#ok-us07)

- 统一裁决来源 Finding 权限、知识读权限、发布范围和状态。验证具体实例、命名空间和当前资源目录映射。共享目标逐项校验。默认保持现有管理员与已有显式 Wiki 授权，不扩展 LDAP 和访客的现有能力。
- 一组授权结果同时用于搜索、筛选、总数、关联数、直链、推荐、AI 输入和响应前检查。显式撤权或来源停用后，新请求不返回已被撤回的内容。源范围无法确认时保留治理候选。

### OK-F08

**兼容迁移与回退** · [OK-P05](01-pages.md#ok-p05)、后台 · [OK-US08](03-user-stories.md#ok-us08)

- 迁移识别既有知识与版本，解析范围并记录状态。重跑使用稳定键。保留原授权范围、来源和历史快照，汇总有效、待复核、待归类及来源缺失数量。
- 切换时逐一验证现有路由只经统一状态入口写入。回退方案包括备份恢复和切换后写入核对。

### OK-F09

**可核对的 AI 知识问答** · [OK-P01](01-pages.md#ok-p01)、[OK-P02](01-pages.md#ok-p02) · [OK-US09](03-user-stories.md#ok-us09)

- P0 保留既有问答入口，按当前范围和生效状态取候选，最多沿用现有检索预算。无可靠候选时明确证据不足。模型或网络错误可就地重试，直接搜索保持可用。
- P1 以本轮授权的章节为引用集合，回答逐项绑定固定版本与章节；未通过验证的引用不显示为依据。反馈记录条目、版本与章节。同一读者对同一版本章节重复提交时更新现有反馈。治理查看当前及有权历史版本的反馈，现行版「需复核」生成待办。

### OK-F10

**导入和远端来源修订** · [OK-P06](01-pages.md#ok-p06) · [OK-US10](03-user-stories.md#ok-us10)

- P0 保留连接测试、导入、手动及定时同步，将变化写成候选，通过来源 ID、页 ID 和内容哈希防重。超时、部分成功、完整枚举和明确撤权分别处理。
- P1 增加执行记录和逐项重试。失败或中断保留历史，显示可公开的原因。整源重试、失败页重试均生成独立执行记录，重新校验操作者、来源范围及本人凭据。

## AI 知识文档与问答

固定使用 `wiki / published-excerpts`。调用前重查可见范围和当前发布版，只提供相应摘录。共享模式鉴权、探测契约版本与仅文本能力，使用专用路径。配置停用、模型档位和独立模式回滚沿用当前绑定语义。

**OK-F90**

`POST /api/v1/wiki/ask` 使用问题、有限的历史提问及当前检索条件。后端从已发布授权知识检索，核验快照版本及章节后返回 `answer` 和 `citations`。没有相应权限的会话由后端拒绝。

[用户故事](03-user-stories.md#ai-知识文档与问答)

- OK-F90 补充。Wiki Holmes 使用部署侧凭据和固定来源标识。Holmes 不可用则回退既有 Wiki 模型，沿用授权摘录。技能仅限审核通过及精确范围匹配后使用。

## 统一分页接入

文档页码分页和同步明细分页改用共享组件。文档接口固定 20 条，同步明细按服务端 more 字段控制翻页。 组件规范与验收见[前端 UI 统一分页](../portal-ui/02-features.md#统一分页子功能)，[交互原型](../portal-ui/pagination.html)。


## V3.2 原型一致性修复（2026-12-18）

原有批量文件 .md/.markdown/.txt/.docx 与远端 Wiki 同步 API 保持不变。数据写入仍由原有权限授权。

凭据读取和计划读取独立判断。计划只读时禁用编辑，不提供保存按钮。没有候选创建权限时保留文档预览。
