# 诊断控制台 · 设计方案

[PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [开发任务](04-development-tasks.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

<a id="zabbix-113"></a>

## DC-D113 · Zabbix 活动告警调查

**调查策略可配置**　原 45/120/150/180/10 秒及并发 4 均为默认值。管理入口为 [AI 服务 → 调查超时设置](../system-management/ai-service-workspace.html#/ai?tab=timeouts)。新认领任务固定同一策略修订，现有任务不因保存而改变租约或超时。详情不硬编码当前执行时长。

**一键分析模型异常恢复（2026-12-29）**　后台一键分析使用共享 Holmes ChatRCA：连接配额仍为四个，最多等待 10 秒，单次请求（含读取响应）120 秒；外层任务 150 秒、完成持久化 5 秒、租约 180 秒。同步问答仍为 45 秒。精确范围和已发布模型档位共同作为准入条件；模型失败分类持久化，日志仅记录事件/运行/来源 ID、限定错误码、HTTP 状态及耗时。禁止自动切换未知范围、降级模型或盲目重试付费调用。超时后保留现场证据和历史运行，显式重试仍走原权限、幂等和指标时效校验。

使用源 ID、平台告警 ID 和发生时间回查活动快照，校验当前业务、主机集合、同步状态与操作者。主机事件不填写集群或命名空间。保留原始发生时间，最近同步时间表示仍在告警。触发器数值监控项以实际采样时间参与决策。

V3 事件工作区按同一事件和运行版本衔接取证、研判、复核、处置回填与质量统计。首个场景为 Zabbix 主机磁盘写入延迟。主机只显示已知资源归属，不能据此断定下游服务受损。

首屏优先回答当前调查是否完成、有哪些依据、下一步能做什么。保留数据源、事件号、对象、范围和时间，错误信息只显示界面映射的说明和转义后的错误码。

[DC-R113](00-prd.md#zabbix-113) · [DC-P113](01-pages.md#zabbix-113) · [DC-F113](02-features.md#zabbix-113) · [DC-US113](03-user-stories.md#zabbix-113) · [DC-T113](04-development-tasks.md#zabbix-113) · [DC-UT113](05-unit-test-cases.md#zabbix-113) · [Zabbix 调查演练](../portal-ui/aiops-workspace.html#zabbix)

<a id="roadmap-112"></a>

## DC-D112 · 事件 RCA 与可验证决策树

P0 按事件 ID 校验证据归属，严格比对资源类型、名称和命名空间。仅当前、未恢复且观测时间在 30 分钟内的现场证据参与分支验证。指标按名称、单位与数值下限匹配，事件和日志按关键词匹配。Pod CPU 分支使用容器 5 分钟限流周期占比最大值，内置 0.20 仅用于排查。HolmesGPT 提出候选，分支命中不加分。MCP 数值及本人短期 Arthas 快照沿用各自的可见范围。

P1 在事件路径下使用 `GET /decision-tree`、`POST /decision-tree/preview` 和带 If-Match 的 `PATCH /decision-tree`。规则按环境、业务、集群、命名空间及资源类型隔离。发布需要 RCA 和证据读取、策略写权限及完整归属。研发、测试环境可按目录中未分配业务的命名空间单独管理，发布前重新核对归属。SQLite 的 `diagnostic_decision_version` 追加版本，`diagnostic_decision_run` 与比较任务在同一事务入队。v1 是内置规则。编辑器显示最近 20 版和内置版，恢复旧规则会发布新版本。

P2 在当前事件最近 100 个已成功的多候选任务中，剔除证据已移走的任务，每次只统计最新修订。确认数除以全部已评审数得到采纳率，待评审不进入分母。首选指支持度排序后的第一项。拓扑只反映可见关系。

[DC-R112](00-prd.md#roadmap-112) · [DC-P112](01-pages.md#roadmap-112) · [DC-F112](02-features.md#roadmap-112) · [DC-US112](03-user-stories.md#roadmap-112) · [DC-T112](04-development-tasks.md#roadmap-112) · [DC-UT112](05-unit-test-cases.md#roadmap-112) · [迭代路线演练](../portal-ui/aiops-workspace.html#rca)

<a id="six-layers-v3"></a>

**V3.1 · 调查证据与处置**　本人在 Pod 事件 RCA 中读取有时效的 Arthas 快照。MCP 数值只作为辅助线索。企业微信私聊可发起调查、查进度和候选支持度，复核仍在控制台完成。 [接入与验证](../install-deployment.md#v31)

**V3 迭代实现 · 告警调查与复核**　Alertmanager 与 Webhook 一键登记或复用事件，证据不足时停止并保留故障。 发生周期和资源组合去重，后台任务重新校验权限，已有分析使用调查 ID 追踪。 [配置、边界与回退](../install-deployment.md#v3-rollout)

## 告警到事件 RCA · 设计 · V3 规划

统一接收、范围认领、工具快照、评分、审批决定与处置回执。下方为本轮跨模块设计，基线和规划分别标示。

[交互演练](../portal-ui/aiops-workspace.html#alerts) · [总体设计](../diagnosis-console/design.md#six-layers-v3) · [DC-P100](01-pages.md#six-layers-v3) → [DC-F100](02-features.md#six-layers-v3) → [DC-US100](03-user-stories.md#six-layers-v3) → [DC-T100](04-development-tasks.md#six-layers-v3) → [DC-UT100](05-unit-test-cases.md#six-layers-v3)

**架构评审稿 · 2026-12-17 · 设计与离线原型**　｜　产品、平台研发、SRE、前端与测试共用

### 01　这次要解决的三个问题

1. **从任何入口发起，都能找到同一件故障。** 告警行点一次「一键分析」，后台认领或复用事件、补证、调查。浏览器关闭后可从事件 RCA、企业微信、CLI 或 MCP 查询同一个任务。没有告警时保留手工登记与粘贴错误日志。
2. **让值班人员能判断方案是否可信。** 每个假设都要给出可定位的依据、反证、缺口、影响范围、操作步骤、停止条件、验证与回退。合格候选通常 2～3 个，允许只有一个或没有。评分由平台按证据计算，任何分数都不能代替人工决定。
3. **把处理结果带回下一次诊断。** 确认方案后记录实际处置，验证通过才能生成已验证案例草稿。知识负责人发布后，下一次相同范围命中时展示适用版本、来源、失效条件和反馈。禁止模型自行变更生产、关闭故障或发布知识。

**建议的第一版**　保持 Go 模块化单体、现有五个顶栏、共享 Holmes 和单写 SQLite。先做告警与事件桥接、证据契约、可恢复的调查任务和一条企微通知。数据库迁移、更多插件与通道各自可独立灰度。六层按责任划分，无需同时部署六个服务。

#### 评审范围与结论强度

- 远端 [main · 0264200](https://github.com/abchw517/kube-aiops/commit/02642003f9aaae52d9228aef7a7c1b28e154612c) 已含候选评审。另核对本地 `cf59e21` 的 31 个文件变更，含事件 RCA 目录、空态建单、就地采集及 `runAuthorized`。该修复尚未进入本次核对的远端主干。上线需要同时确认 Web 与 API 构建版本。
- 对本地基线全部 **588 个受版本控制文件** 建立索引，按包识别 131 个测试相关文件、298 个 Go 测试函数声明、OpenAPI 3.1 合约的 75 条路径与 95 个操作。重点沿装配、写入、权限、模型、前端入口和部署逐链路复核。文件清点不等同于每行人工审计。原型的「系统管理 → 代码与契约」可搜索文件与操作。
- 本地重新执行 `go test -count=1 -p 4 ./...`，22 个有测试的包通过。`make api-contract-check web-check` 通过，前端 65 项测试通过，仍有 22 条 lint 警告。`make web-e2e` 通过。结果只覆盖当前代码和夹具，未接入实际集群、模型、告警源或第三方服务。以下新增接口、性能目标和演练均待实现或验收。
- 采用三种标记。**已有**表示可在源码定位，实际使用还需部署与授权。**扩展**表示已有相邻功能，端到端仍有缺口。**规划**表示新增契约或连接器，原型只做模拟。所有示例使用合成数据。

### 02　代码与产品能力核对

路径均相对仓库根。下表 `I/` 代表 `api/internal/diagnosis/incident/`，`P/` 代表 `api/internal/portal/`，`W/` 代表 `web/src/views/diagnosis/`。链接指向核对时的 GitHub 主干快照。

| 范围 | 可复核的实现 | 缺口与处置优先级 |
|---|---|---|
| 应用装配 | [P/main.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/portal/main.go)、`P/routes.go`，生产装配受 `AUTH_SQLITE_PATH`、身份库和托管目录影响 | P0 在系统健康页显示代码版本、路由能力、持久化、绑定及缺失原因，避免部署了页面却无法执行 |
| 监控与日志 | `api/internal/{prometheus,victorialogs,alertmanager,observability}`、`I/{observability,zabbix}.go`、`P/correlation.go`，支持范围化查询及 Zabbix 主机问题 | P0 区分拉取告警、接收通知、主动取证和看板链接。兼容接口逐项探测，缺源不显示为零故障 |
| 外部接收 | [I/webhook.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/diagnosis/incident/webhook.go) 有生产与测试入口、版本、投递历史和独立告警表。`diagnostics/ingress/{connectorId}/signals` 是另一条信号入口 | P0 统一信号信封与映射。Webhook 写入告警表不能据此推断已创建 RCA 任务 |
| 快速调查 | [I/health_investigation.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/diagnosis/incident/health_investigation.go) 读授权证据、调用 `holmes.Investigate`、复核范围并返回 analysis 与 appliedSkills | P0 保留只读快查。新增持久调查入口，将告警与事件及 runId 关联，避免复制粘贴 |
| 事件体系 | `I/{http_write,ownership,evidence,topology}.go`、`W/incident-*.ts`，手工建单、采集、归并拆分、时间线与关联拓扑 | P0 合并记录保留原 ID，拆分使旧快照失效。拓扑人工边与 CMDB 实测边分别展示 |
| AI 任务 | [I/rca_worker.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/diagnosis/incident/rca_worker.go)、`I/rca_store.go`，持久队列、租约、执行前复权、取消及故障状态。单 worker 循环同步执行一项 | P0 任务可续查、排队与超时分开呈现。P1 按范围公平调度，先测吞吐再加并发 |
| 自动策略 | `I/policy_worker.go` 每 10 秒评估，复核所有者、范围和冷却，排除已有活跃任务。构造的输入没有设置 compare | P0 保留单结论策略默认值，多候选按策略版本显式启用，缺证不触发昂贵推理 |
| 评分与复核 | [I/rca_comparison.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/diagnosis/incident/rca_comparison.go)、[I/rca_workflow.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/diagnosis/incident/rca_workflow.go)，版本化评审、回执及草稿条件已存在 | P0 补上候选被拒原因和得分明细。现有确认主要确定候选与判断，扩展为冻结完整方案版本 |
| 工具接入 | `P/ai_connectors.go`、`P/ai_connector_runtime.go`、`P/mcp_client_sse.go` 已有发现、运行时配置和连接处理 | P0 区分配置、发现、授权、实测、证据可用。能列出工具并不保证 RCA 能给它的返回结果计分 |
| 证据桥接 | [I/rca_extensions.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/diagnosis/incident/rca_extensions.go) 的数据库、队列、缓存、调用链、拓扑、Java、变更七组均标记 reserved | P1 先接 Trace、CMDB 和只读 Java 快照，再按实际提供方接数据库、中间件、鲲鹏与阿里云。不得将预留项显示成已采集 |
| Arthas | `P/java_*.go`、`api/internal/diagnosis/javaruntime`、`api/internal/kubernetes/java_arthas.go`，已有实例、镜像、命名空间策略、会话和操作记录 | P1 复用现有授权会话的脱敏证据。临时容器、命令与堆文件仍按原权限单独操作，一键 RCA 不隐式启动 |
| Holmes | `api/internal/holmes/{bindings,client,discovery,workspace,wiki}.go`、`P/ai_model_registry.go`，模型别名、范围、快慢档、技能与专用 Wiki 调用 | P0 对账实例路由与工具。后台事件通过 `WithWorkspace(...,nil)` 装配，带手册引用的技能会被过滤。补显式的任务身份与手册版本鉴权 |
| 平台助手 | `web/src/domain/assistant-skills.ts`、`W/agent-{platform,data,drawer}.ts` 已有导航、可见性与平台查询 | P1 将能力执行迁入服务端目录，保留页面快捷入口。补多步任务、跨端恢复、影响预览和审批边界 |
| 对外调用 | [P/mcp_server.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/portal/mcp_server.go) 和 `I/mcp_summary.go` 有三项只读工具。`api/cmd/api` 是服务入口，另有归档维护操作 | P1 增加事件调查、结果和知识检索的最小授权工具，新增用户 CLI 与企业微信交互机器人，外部写入单独开关 |
| 知识 | `api/internal/wiki/{service,wiki_files,wiki_sync,wiki_runs,operations_drafts,operations_publish}.go` 已支持文件、同步、候选、治理、修订和问答 | P0 延用现有导入。P1 增加第三方协议转换、ACL 映射、差异预览、冲突与撤权传播 |
| 存储 | [identitystore/sqlite.go](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/api/internal/identitystore/sqlite.go) 使用 SQLite、单连接、5 秒忙等待。`docx/install-deployment.md` 指定单副本、Recreate 和 PVC | P0 验证实际挂载和恢复。P2 支持对象存储与另一种事务数据库。仅配置连接串无法兼容 SQL 方言和租约 |
| 通知 | 当前可定位到 Webhook 入站、MCP 初始化通知与 Kubernetes 执行 WebSocket | P0～P2 建独立出站投递、签收、止噪与升级机制，复用通道不混用身份。上述已有协议不能充当值班通知服务 |
| 安全与交付 | `api/internal/{permissions,identitystore,audit,sanitizer,security}`、`tests/production-security-gate.py`、`.github/workflows/ci.yml` | P0 保留本地账户、LDAP、用户组、角色、接口权限和原审计。补机器主体、全链路关联 ID、跨租户拒绝用例与发布回退 |

**契约风险**　`api/openapi.yaml` 2.3.0 中有事件、诊断与 Java 主路径，未完整覆盖手动注册的 Wiki、Webhook、MCP 和部分管理接口。CLI 不应直接复制浏览器请求。将可外放的操作纳入生成式契约和兼容性检查，内部管理面继续隔离。

### 03　六层逻辑架构与运行边界

```mermaid
flowchart TD
  A["信息源接收 · 监控 日志 链路"] --> B["范围解析 · 去重 · 事件"]
  B --> C["AI 基座 · 调查任务与平台 Agent"]
  C --> D["工具层 · 只读取证网关"]
  D --> E["数据层 · 证据快照与事件版本"]
  E --> F["HolmesGPT · 假设与方案"]
  F --> G["规则评分 · 人工审核 · 验证"]
  G --> H["知识库 · 草稿与发布"]
  H --> C
  G --> I["信息通知 · Outbox 与签收"]
  J["安全层 · 身份 范围 审计"] -.-> B
  J -.-> C
  J -.-> D
  J -.-> H
  J -.-> I
```

| 逻辑层 | 负责的事实和接口 | 失败时用户看到什么 |
|---|---|---|
| 信息源接收 | 推送、增量拉取和用户输入形成 Signal。原始大日志留在来源，保存脱敏摘要及定位指针 | 认证失败拒收，归属不清进隔离队列，某源超时显示上次成功时间和覆盖缺口 |
| 工具 | 版本化的工具清单、参数约束、凭据引用与 Evidence。分离查询工具和需要人工操作的执行器 | 不支持、未授权、超时、无匹配数据分别记录。未授权不暴露端点及隐藏对象 |
| AI 基座 | 平台 Agent 协调任务、权限和用户确认。Holmes 负责限定范围内的调查与建议。Web、MCP、CLI、企微共用同一事件服务 | 模型不可用仍可看证据、写人工观察、查手册，恢复后显式重试 |
| 数据 | 事务库存事件和状态，对象库存加密大证据，知识库管理可发布内容，全文与向量索引均可重建 | 事务失败不确认接收；对象上传失败保留缺口；向量不可用回退关键词 |
| 信息通知 | 事件变更后异步发送摘要、深链接与升级提醒。WebSocket 只推事件索引和游标 | 重连按游标补拉，外部通道失败不回滚评审，超限入死信 |
| 安全 | 主体、授权、数据范围、敏感字段、凭据、审计与回放规则贯穿所有服务 | 鉴权不可用时拒绝操作，保留审计和可重试的状态 |

**部署分界**　保留 Portal API 与 Web。新增的接收器、任务调度、工具适配、通知投递先作为 Go 包，接口清晰后可按负载拆成 worker。Holmes 实例按信任域隔离，外网仅经已有网关访问 Portal。敏感域工具通过私网出口与独立服务身份访问。MCP Server 对外发布平台能力，MCP Client 对内连工具，拒绝把本平台的调查入口再注册为自己的递归工具。

### 04　告警进入事件的唯一主路径

#### 4.1 接收与聚合

- **来源**　Prometheus 或 VictoriaMetrics 的指标、Alertmanager 和通用 Webhook、Zabbix 问题、VictoriaLogs 日志、Kubernetes Events。规划 OpenTelemetry 采集后由 Tempo、Jaeger 等适配器按 traceId 查询。平台存接收索引和诊断片段，不承担全量遥测仓库。云主机以资产 ID 和所有者为主键，Kubernetes 以集群、命名空间、对象 UID 为主键。缺少资源标识时绝不猜测具体 Pod。
- **统一信封**　`sourceId / nativeId / occurrence / phase / startedAt / observedAt / receivedAt / severity / assetRef / traceRef / scope / redactedSummary / mappingVersion`。服务端根据来源绑定和目录确定组织、环境、业务线及资源，外部标签只用于匹配。机器人粘贴内容标为人工观察，先脱敏，不能伪装成已采集事实。
- **去重**　投递唯一键由组织、来源、外部 ID、开始时间与状态序列构成。相同重投仅计数。故障关联键另按授权范围、规范资源 ID 和症状族确定。建议 5 分钟滑窗内强匹配复用未关闭事件，时间接近、拓扑相邻仅提示关联，允许人工合并或拆分。乱序恢复只更新同一发生周期，晚到的 firing 不得覆盖更新的 resolved。重复周期建新发生记录。
- **一键的语义**　点一次即授权当前范围的读证据和发起分析，后台复用活动调查。需要补充归属或缺少权限时只给出可执行下一步。告警恢复后单独记录环境变化，禁止将来源恢复等同于处置已验证。

#### 4.2 创建与恢复

建议新增 `POST /api/v1/diagnostics/investigations`。同一客户端请求使用 `Idempotency-Key`，凭据由当前通道提供，服务端从凭据推导身份与范围。以下为**拟议**契约。

```json
{
  "input": {"kind":"alert","sourceId":"am-prod","id":"A-241","occurrence":"2026-12-17T01:31:00Z"},
  "mode":"compare",
  "observation":"结算接口开始超时",
  "budget":{"seconds":90,"maxToolCalls":8}
}
```

```json
{
  "investigationId":"INV-241","incidentId":"INC-241","state":"collecting",
  "runId":null,"reused":false,"revision":1,"requestId":"req-241",
  "links":{"status":"/api/v1/diagnostics/investigations/INV-241"}
}
```

| 时机 | 落库和并发约束 | 兼容与恢复 |
|---|---|---|
| 接收 | 校验来源与作用域，事务内写请求摘要、关联 ID 和唯一任务。提交后返回 202 | 同键同载荷返回既有结果，同键异载荷 409。跨通道同事件活动任务由数据库唯一约束兜底 |
| 采集 | 在事务外并行查询，建议并发 3，单工具 8 秒，整体 25 秒。字段白名单、摘要截断、来源签名和时间校验后落库 | 部分成功仍显示证据。无有效证据进入 needs_evidence，不虚构候选。处于队列时可取消 |
| 分析 | 现有 `POST /api/v1/diagnostics/incidents/{id}/rca-runs` 使用 `compare:true` 和 1～12 个 evidenceIds，生成 runId 后关联总任务 | `GET .../investigations/{id}` 只读恢复。租约过期丢弃旧 worker 回包。重跑创建新版本并保留旧结论 |
| 复核 | 沿用 `PATCH .../rca-runs/{runId}/workflow` 和 `If-Match`。确认、修订确认、退回或无法判定均需理由 | 版本不符 412，重新拉取并展示差异。归并、关闭、撤权或证据过期时不得提交旧方案 |
| 回执 | `decision=record`，记录工单、实际动作、起止时间、前后指标、回退及 verified / unknown / failed / rolled_back | unknown 可继续补录；失败或回退保留冲突并另起调查。事件状态、任务状态、审核、回执、发布分别版本化 |
| 沉淀与通知 | 服务端从当前版本组装草稿，和来源建立唯一关联。领域事件写同一事务内的 outbox | 投递失败独立重试。新接口由能力发现开启，旧客户端继续使用原故障详情和单结论协议 |

授权不足返回 403 或按原有隐藏策略返回 404。资源需认领使用 409 加 `SCOPE_UNRESOLVED`。限流 429 附重试时间，依赖不可用 503，返回可追踪 requestId。运行中的详情和通知在每次读取时复核可见范围。**重新进入一个现有任务不会发起第二次推理。**

#### 4.3 具体演练

演示时钟为北京时间 09:36。订单服务 `order-api-7dc` 在 09:29 出现连接池等待，09:30 有发布，09:31 触发 P1 超时。先看应用日志与连接指标，再对照流量和发布顺序。发布发生在等待之后，不能独自解释首个异常。连接池等待也可能来自慢 SQL 或连接未释放，缺少数据库证据时不可确认具体 SQL。选择可验证的假设，先核对连接持有者，按变更单执行已批准措施。对照同等流量下 5 分钟 P99、错误率和等待数，记录回退点；样本不足只能记待验证。

补充演练包括 Zabbix 主机磁盘延迟、网关就绪端点下降、重复告警、未绑定范围、只读、工具超时和回退。原型中的示例回执均为填报数据，实际处置必须由授权人员在既有变更体系完成。

### 05　HolmesGPT 与工具层的责任分配

**复用顺序**　先发现实例的真实能力，再决定调用方式。以仓库 [派生镜像](https://github.com/abchw517/kube-aiops/blob/02642003f9aaae52d9228aef7a7c1b28e154612c/deploy/holmes-pilot/Dockerfile) 的 0.48.0 为兼容基线，升级时对已部署镜像跑能力探针。[上游 HTTP 接口](https://github.com/HolmesGPT/holmesgpt/blob/master/docs/reference/http-api.md) 和 [项目入口](https://github.com/HolmesGPT/holmesgpt) 只作能力参考，主线文档不能证明现场镜像已支持。

| 任务 | 优先复用 | 平台仍需承担 |
|---|---|---|
| 模型选择 | 现有 `/api/model` 发现别名，`/api/chat` 及 response_format，平台快慢档和范围配置 | 按源、环境、业务、集群、命名空间精确匹配。快速档用于摘要，复杂评估按受控策略使用精细档。失败不跨业务借模型 |
| 证据调查 | 已启用且范围安全的原生 toolsets、技能与手册，必要时使用 MCP 或自定义只读工具 | 按实际工具 ID 对账，限制来源、时间、行数和成本。固定快照优先。模型调查新发现先转为授权证据，未持久化的叙述不可计分 |
| 自动调查 | 复用 `I/policy_worker.go`、`I/rca_store.go`、模型工作队列以及现有任务状态 | 每个触发源指定唯一调度者。若启用上游自动调查须用外部执行 ID 回写，同一信号禁用重复平台调度 |
| 多候选 | `IncidentAssessmentFormat` 提供结构约束，模型只提供假设、引用和步骤 | 反证、版本、风险、有效期校验和得分由 Go 生成。结构错误标记不支持，允许用户明确改用单结论，不静默增加第二次费用 |
| 知识与 Java | 共享 holmes-pilot 时 Wiki 使用已有专用问答路由，Java 使用已过滤证据 | 后台按发起人重新读取获授权的手册版本。引用失权或实例能力不满足时拒绝，保留现有 dedicated 配置兼容路径 |

**工具注册与上线**　统一状态为预留 → 已登记 → 协议发现 → 范围核验 → 样例回放 → 启用。任一步过期或失败降为受限，禁用后撤销新调用并保留历史快照。原始工具描述、日志、Wiki 和返回文本都视作不可信输入。服务端限制可调用的方法与参数，避免使用模型拼接 SQL、Shell 或跨环境地址。平台不会把后台凭据发送给模型。

| 适配对象 | 第一批只读操作 | 准入与降级 |
|---|---|---|
| K8s、Prometheus、VictoriaLogs、Alertmanager | 对象状态、事件、窗口指标、聚类日志与告警摘要 | 原生能力可用时复用。按标签映射和 UID 验证，不重复计算同一指标的派生告警 |
| OpenTelemetry、Tempo 或 Jaeger | 按 traceId 取慢 span、错误节点和采样率 | 无采样不能排除故障。仅按时间与服务匹配时降为线索 |
| Arthas | 当前有效 session 的线程热点、GC 和请求等待摘要 | 校验集群、命名空间、Pod UID、容器、会话归属和 TTL。无可用会话给已有工作台链接 |
| MySQL、PG、分布式数据库 MCP | 等待类型、连接、锁摘要、慢查询指纹 | 限定实例和预设模板，禁止原始语句及行数据。先区分业务数据库诊断和平台元数据存储 |
| Kafka、RabbitMQ、Redis、ZooKeeper | 消费延迟、队列、命中率、连接和选举 | 按集群和业务资源授权。不同租户共用实例时仅暴露被授权对象的聚合 |
| 鲲鹏 MCP、阿里云 MCP | 规划读取资源身份、运行健康、变更摘要 | 鲲鹏具体产品、协议与工具名待提供方确认。阿里云按账号和地域限定。未发现的工具不注册为可用 |
| CMDB、发布系统、其他 MCP | 资产、依赖边、所有者、发布批次 | 保存有效区间、来源与可信等级。CMDB 冲突转认领，手工边不可直接升级为实测证据 |

每个插件描述符包含 `provider / capability / transport / schemaVersion / scopes / authRef / readOnly / budget / redact / health / owner`。统一输出 `evidenceId / eventId / subjectUID / sourceGroup / observedAt / collectedAt / kind / digest / excerpt / locator / status / expiresAt`。模型只读 excerpt 与证据 ID，原件访问由服务端二次授权。适配器需具备发现、探测、收集、规范化、超时与取消测试。

#### 评分解释与可证伪性

现行 `snapshot-v1` 的分数是**证据支持分**，理论最高 **80**，手工事件最高 **70**。旧记录按原规则展示，不能把分数写成概率。规则先检查来源、类型、当前资源名称、种类、命名空间、非历史、非 resolved、非未来、30 分钟内且引用互斥。首条仅接受 K8s 事件、VictoriaLogs 日志或 Prometheus 指标的规定类型。超过三个候选的模型输出整批拒绝。下表为演示推导。

| 候选 | 机制 | 独立来源 | 时序 | 资源 | 反证扣分 | 合计 |
|---|---:|---:|---:|---:|---:|---:|
| H1 连接池等待导致请求超时 | 20 | 10 | 20 | 20 | 0 | 70 |
| H2 入口流量突增 | 20 | 0 | 10 | 20 | 10 | 40 |
| H3 发布后探针异常是首因 | 20 | 0 | 10 | 20 | 20 | 30 |

每多一个独立支持组加 10，封顶 20。Prometheus、VM、vmagent 与 Alertmanager 归为同组，未知转发源不赚独立分。自动来源主证据在锚点前 30 分钟内时序为 20，否则为 10。每组反证扣 10，最多 30。当前机制固定 20，不足以证明因果，尤其要检查**反证是否直接否定假设**。建议新规则先影子计算，加入资源 UID、因果方向、同源血缘、强反证否决和缺口标签。未经回放审核不更换旧排序、不重算历史报告。

方案审核增加 `planRevision`。冻结候选 ID、支持与反对证据、变更目标、前置检查、执行人、步骤、预期信号、停止阈值、回退、验证窗口。内容改变必须重新确认。保留现有 `diagnosis.rca.review` 及回执所需 `diagnosis.incident.update`，不新增 Arthas 审批流。

### 06　平台 Agent、MCP、CLI 与企业微信

**统一能力目录**　从五个顶栏的页面注册表、后端接口权限与 OpenAPI 操作建立映射。每项记录 actionId、版本、参数、权限、风险、可用通道、返回类型、是否幂等、预览与详情地址。Agent 做意图解析、范围消歧与计划解释，服务端按注册项执行。没有安全执行器的功能只提供授权页面链接。上下文切换时重新检查范围，不沿用上一个租户的对话证据。

| 能力 | Web / 运维 Agent | MCP 与 CLI | 企业微信 |
|---|---|---|---|
| 告警、事件、知识和资源查询 | 返回可见清单、引用和下一步 | 结构化分页，支持 JSON 输出 | 仅返回对当前会话安全的摘要 |
| 调查 | 内部只读分析可一键发起，实时看阶段、成本和缺失项 | 经专门授权异步提交或跟踪，取消须校验主体 | @机器人加告警 ID 或脱敏错误。范围不唯一时转私聊选择，立即回任务号，完成后更新摘要 |
| 评审、处置、知识发布 | 展示差异、权限、风险与确认界面，记录真实操作者 | 默认读结果，写操作暂不外放 | 签名短链回控制台再认证，群内回复不算审批 |
| 平台配置、Arthas、角色 | 可查询状态、定位页面并预填授权草稿。变更在原页面显式确认 | 初期无任意执行、授权和凭据接口 | 仅指向有权限的页面，不回传密钥、堆文件与详细日志 |

**MCP 服务端**　现有 `/api/v1/mcp` 默认协议常量 `2025-06-18`，授权包含环境、业务、工具、有效期与摘要。`list_incidents` 最多 20 项，`list_alerts` 仅近 90 天已接收的 Webhook 摘要，`get_incident_summary` 按事件 ID 读摘要。保留语义，新增 `search_alerts_v2`、`investigate_alert`、`get_investigation`、`search_knowledge`。前两类必须区分查询与有成本的任务创建，后者不得标为只读。每次 tools/list、tools/call 依照能力与主体取交集，撤销后立即生效。旧密钥不自动获得新增工具。

**CLI 提案**　命令示例用于接口评审，当前没有可安装的对应客户端。采用短期凭据、系统密钥环、具名 context、显式范围和无交互 JSON，输出不包含原始凭据。退出码建议 0 成功、2 参数、3 无权、4 需补证、5 超时、6 依赖不可用。

```text
kube-aiops alerts list --context prod --business orders --severity P1 --output json
kube-aiops investigate --alert A-241 --context prod --compare --request-id req-241
kube-aiops runs get INV-241 --watch
kube-aiops knowledge search "连接池等待" --context prod
```

**企业微信**　区分只发消息的通道和可接收用户输入的应用或机器人。接收器按所选模式完成验签、解密、防重放与消息 ID 去重。将企业、应用、用户映射到有效平台主体，群聊再取会话可见范围交集。未绑定只给绑定入口。收到 @请求后先返回任务号，异步回传候选分、最有效的验证方法、证据缺口与受保护链接。群成员可见范围无法确认时仅回通用提示。机器人类型、回调模式及企业授权是上线依赖，原型只演示交互。

### 07　数据、知识与兼容迁移

| 记录 | 核心约束 | 保留和治理建议 |
|---|---|---|
| signal / delivery | sourceId、nativeId、发生周期、版本和内容摘要唯一 | 原始载荷先脱敏，默认仅存必要字段。按业务配置保留和销毁 |
| incident / signal_link | 一个信号有可追溯的归属版本，合并与拆分保留前后关系 | 建立范围、状态、更新时间复合索引，游标绑定筛选与权限 |
| investigation / run / evidence | 任务有幂等键、预算、租约和代次。证据快照只追加，另记访问策略与过期时间 | 小摘要入库，大证据加密存对象，撤权后禁止从历史引用反查明文 |
| plan / review / receipt | 评审针对不可变方案版本。回执关联真实工单，失败、回退和未知不能转验证通过 | 与操作日志共用 traceId，版本冲突必须重读 |
| document / revision / source_page | 外部来源和外部页 ID 唯一，发布版本含 ACL、内容哈希和出处 | 检索前过滤权限、取章节时复核。未发布候选、过期或撤权页不供模型引用 |
| outbox / delivery_attempt / audit | 业务事件 ID、通道、接收者、模板版本形成去重键，另存每次尝试 | 投递记录和安全审计分权，保留策略可配置。删除对象不得破坏审计摘要 |

**知识入库的三条路径**

1. **事件沉淀**　`SavedConclusion` 读取授权最新版本，多候选必须已确认且 verified。生成现象、影响、证据、排除项、实操、验证、回滚、适用版本、责任人及复查日期。单结论旧记录继续可读，未验证不标最佳实践。
2. **指定文档**　现有 `/api/v1/wiki/imports/files` 解析 Markdown、TXT 和 DOCX，代码常量 2 MiB。保留候选预览、章节、权限及发布流程。规划以隔离解析器支持 PDF/OCR、大文件预检、恶意文件检测及错页重试。HTML 原型仅在浏览器内读取小型 Markdown、TXT，DOCX 使用样例预览。
3. **自建与第三方 Wiki**　当前 `wiki_sync.go` 请求使用 Basic Auth，读取 `pages[{id,url,title,body}],next` 的 JSON 目录，每批不超过 100 条，响应读取限定 2 MiB，支持指定页、定时同步和运行记录。对 Confluence、Wiki.js 等按产品与版本开发适配器，不能直接把任意页面地址当目录。增量按外部 ID、版本、哈希判断，双边修改生成三方差异。仅完整成功扫描可标记远端缺失，ACL 收紧立刻停止召回。回放按失败页继续，不覆盖已发布正文。

**存储演进**　先将现有 SQLite 单写部署的 PVC、备份与恢复演练做实。抽取事务、查询、分页、冲突、租约和迁移接口，针对 `PRAGMA`、`?`、`ON CONFLICT`、`RETURNING`、时间精度与锁语义做自测。建议优先选择 PostgreSQL 作为 HA 首个实现，MySQL 作为第二方言，分布式数据库需逐产品验证事务一致性、唯一键、DDL、主从切换和时钟。兼容协议不足以判定可上线。

对象存储使用可替换的 S3 兼容适配器。先写临时对象并校验 digest，再事务登记引用，后台清孤儿。下载先鉴权再签发短期链接，敏感证据不通过群聊或外部工具直接下发。事件删除、知识引用和保留期由独立策略协调。

切换流程为一致性备份 → 演练恢复 → 停写并排空 worker → 最终导入 → 分范围行数、哈希、附件、权限、任务和知识版本核对 → 只读回放 → 小范围开写。开写前可切回旧库，开写后必须先冻结新写、校验并回放增量再切回。未做反向同步时保持只读恢复，禁止旧库直接接管。多副本还要验证身份会话、幂等键、限流、定时任务互斥和租约续期。

### 08　通知与安全

**通知规则建议**　P1 立即发企微和站内通知，5 分钟无人签收再短信，10 分钟仍未签收升级电话。P2 发企微或钉钉，夜间按业务静默策略合并。P3 邮件摘要。WebSocket 用于站内事件更新，断线按游标补读。真实路由、值班表、号码和费用策略由运维配置，示例阈值不应硬编码。

- 发送前再次检查事件状态、收件人范围和静默窗口。聚合键为事件、事件阶段、通道和收件人。恢复只发一次给此前收到对应告警的人，取消未发送升级。已送达、人工签收、事件恢复是三个不同状态。
- 仅可重试错误使用带抖动退避，建议 30 秒、2 分钟、10 分钟。永久错误和超限转死信，人工重发保留原投递 ID。对供应商接收成功但本地超时的记录先查回执，再决定是否重试电话或短信。
- 账号仍经本地或 LDAP 登录，角色经用户或用户组授予。服务端校验操作权限、资源范围、凭据可用性和通道限制。菜单隐藏只影响体验。最小范围键为组织、环境、业务、集群或主机域、命名空间或资产、资源 UID。已有单组织部署可使用固定组织，不能把空范围当通配。
- 审计记录 requestId、主体与代办关系、通道、事件、工具、策略及模型版本、参数摘要、授权结果、耗时、成本、评审、凭据引用版本。保留精简理由与证据引用，不保存模型内部推理、令牌及原始敏感日志。写操作与审计同事务或可靠落盘。管理员操作也留痕。
- 禁止让服务端使用用户输入的任意地址直接出网。接入地址按提供方、证书、DNS、网络出口与重定向策略核验。连接密钥与模型令牌分开轮换。工具失败和超限应熔断，外部消息、文档和日志不能扩大授权。

### 09　五个现有模块怎样承载六层

| 顶栏 | 页面与主要交互 | 入口与失败设计 |
|---|---|---|
| 诊断控制台 | 诊断总览、告警中心、故障事件、事件 RCA、拓扑、Arthas 六页、诊断策略 | 总览展示待办和来源健康，重点告警一键进入比较。无数据保留创建入口。证据、候选、回执在同一事件内连续操作 |
| 资源管理 | 集群、命名空间归属、环境、业务、数据源、工具接入与存储 | 入站来源与主动取证分组，展示最后成功、作用域和缺口。预留连接器可登记需求，不能伪造健康状态 |
| 运维知识库 | 检索、候选治理、文件导入、Wiki 同步 | 预览与差异优先，发布需说明适用范围。去重、拒绝、撤回和同步冲突可追踪 |
| AI 服务 | 模型及范围、技能、MCP 客户端与服务端、平台 Agent、CLI、企微机器人 | 每项展示当前与规划边界。同一个 ID 可跨入口查看进度。连接测试、发布和模型可用性分别展示 |
| 系统管理 | 账户、认证、角色、接口权限、审计、通知、平台健康和契约 | 预览权限变化，演练签收与失败重投。帮助值班人员区分无数据、无权限、配置缺失和依赖故障 |

延续深色顶栏、白色栏目、浅蓝画布、蓝色主动作和表格，避免再建六个重复顶栏。首屏放告警和待办，图表可切换窗口。详情默认展开优先排查项，反证与缺口保持可见。列表保存搜索上下文。移动端使用收起导航、单列工作区、表格区域滚动和底部可达动作。键盘可聚焦，弹框可 Esc 关闭。颜色之外保留状态文字。

### 10　生产上线、评审意见与迭代顺序

下列为建议验收目标，需按真实负载、预算、厂商和合规要求校准。当前 Go 单循环在模型平均耗时 30 秒情境下每分钟约处理 2 项，不能按 Web 副本数推算吞吐。目标并发可用 `向上取整(每秒到达任务 × 平均服务秒数 ÷ 目标利用率)` 初估。例如每分钟 6 项、30 秒、利用率 70% 需 5 个并发槽，仍需验证模型配额和数据库锁。当前 Chat 45 秒、任务 150 秒、租约 180 秒，变更时联动检查代理、HTTPRoute、客户端和取消传播。

| 阶段 | 交付范围和依赖 | 放行标准及撤回 |
|---|---|---|
| P0-A 可发现 | 先集成 cf59e21，显示部署版本和能力差异。冻结告警映射、事件唯一键、审计契约 | 空列表、筛选链接、只读、无绑定均可解释。Web 与 API 版本错配可降级。可退回原详情 |
| P0-B 最短闭环 | Webhook 或 Alertmanager → 一键调查 → 快照评分 → 复核 → 回执 → 草稿 → 发布 → 企微单向摘要 | 100 次重复请求只有一个有效任务，回执未知不可发布，模型断开后证据可看。按业务关闭新入口和投递开关 |
| P1-A 深度调查 | Trace、CMDB、已有 Arthas 快照，数据库与队列各选一个实际实例先回放，加入外部 Wiki 转换 | 无授权工具调用为零，所有评分引用可追溯。禁用单插件不影响原有调查 |
| P1-B 多入口 | 统一 Agent 能力目录、MCP 扩展、CLI、企微双向及消息签收，钉钉、邮件、站内增量 | 同一主体跨入口同范围同结果，撤权生效、任务去重、机器人群聊无泄漏。可逐通道撤销 |
| P2 规模化 | 事务数据库、对象存储、HA、多地域与供应商接入，电话短信与成本治理 | 备份恢复和反向回放演练通过后才开启多写实例。分布式兼容性按实际产品验收 |

| 评审视角 | 关键决策 | 上线前必须拿到的证据 |
|---|---|---|
| 架构 | 模块内事务与可靠异步，单一事件事实源，先单体再按负载拆分 | 断电恢复、租约竞争、队列积压、重复投递及切库演练记录 |
| 技术 | 平台算分与校验，模型只提供假设。接口兼容、工具版本显式管理 | 固定快照重放得分一致，伪造引用必拒，结构不支持时可退化 |
| 运维 | 值班主路径优先，故障分析平台自身失败时保留原告警链 | 模型、日志、消息供应商分别断开时的降级截图，备份可恢复 |
| 产品 | 一键触发、人工负责、验证后复用 | 统计从告警到首个有效证据、首次确认、恢复、验证到发布的分段耗时。按样本量报告采纳、撤回与误判 |
| 前端 UI | 同一事件、同一范围、明确下一步 | 390、1280、1920 宽度，键盘、空态、长标题、失败、权限撤回、旧书签与刷新恢复 |

**三轮验收建议**　第一轮用固定样本校验签名、作用域、乱序、评分、版本、撤权、文档去重和 ACL。第二轮以浏览器和协议夹具贯通五个模块，覆盖 0/1/3 候选、退回、失败重跑、通知重试及知识复用。第三轮在隔离预生产用脱敏回放验证单业务灰度、限流、模型超时、重启、数据恢复及回退，之后按业务分批放量。本轮没有执行真实环境验收。

**初始监控建议**　按来源记录接收延迟、拒绝与重复率，按工具记录超时与有效证据率，按模型记录首个有效结果耗时、结构失败、用量与预算，按任务记录等待年龄、租约丢失和取消延迟，按通道记录送达、签收与死信。目标可先定为接收持久化 p95 < 1 秒、任务提交 p95 < 2 秒、限定预算内首个结论 p95 < 90 秒、跨域泄漏和重复写入为 0。评估失败率须包含未出结论和超时。灾备建议先验证 RPO ≤ 15 分钟、RTO ≤ 60 分钟是否可达。高基数字段放追踪和日志，不做指标标签。

**投产前待确认**　鲲鹏 MCP 的具体提供方与方法，云账号及地域边界，Trace 与日志关联字段，自建 Wiki 产品与权限模型，企微应用授权与回调方式，电话短信厂商，事务库选型与真实峰值。均设计成可选适配，不阻塞已有功能或离线演示。

---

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

健康告警默认等待 Holmes 45 秒，可配置至 120 秒，Gateway 后端／请求上限为 130／135 秒；Finding 默认模型等待 90 秒，可在 5–120 秒间配置，整次复核上限 180 秒。入口 504、上游 504 与无绑定的用户反馈有各自路径。Finding 失败时保留现场观察；取消健康调查后可直接重试。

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

会话工作台显示顺序为诊断模板、堆快照、Arthas 控制窗口、证据与 AI；显示顺序不作为页签内容标识，默认选中的控制窗口及权限、API 保持不变。

历史沿用会话读取授权。GET `/api/v1/diagnostics/java/sessions/{id}/console-policy` 按修订号倒序分页，每页 20 条，可用 `before` 和 `search` 续查。编辑与回滚共用 POST。回滚仅传当前修订、来源修订 `sourceRevision` 和原因，服务端从同一集群及命名空间取快照。当前策略与不可覆盖的历史记录在同一 SQLite 事务中写入。升级只迁移原有生效版本，未知的修改人和时间留空。

[交互原型](java-runtime-heap.html)覆盖会话采集、路径设置、下载、控制窗口和审计。快照文件写入目标 JVM 容器，平台持久化状态与文件身份，文件字节经活动调试容器流式传输。会话结束后保留历史记录，下载在会话有效期间完成。服务端重新核对 Pod、容器、进程启动时间、文件指纹和 HPROF 文件头。

权限和审计沿用当前业务线及命名空间绑定。快照内容不进入 AI 证据。下载最长 5 分钟，API HTTPRoute 配置 310 秒请求及 305 秒后端时限。

DC-P42 · [控制窗口](java-runtime-heap.html)按会话真实目标的集群与命名空间共享策略，独立于结构化模板、AI 和快照流程。读取会话快照列表时返回 consolePolicy 与 canEditConsolePolicy。POST /api/v1/diagnostics/java/sessions/{id}/console-policy 需要 diagnosis.java-runtime.console.policy.manage，提交 blacklist、whitelist、revision 和 reason。首次修订为 0，冲突返回 409。执行仍需 diagnosis.java-runtime.console.execute。服务端持有会话执行锁后重读策略，读取失败暂停执行。操作记录保存命令名和结果，省略可能含敏感信息的参数。

升级影响：原有执行权限可调用超出原四条范围的命令，包括可能改变目标 JVM 状态的命令。上线前复核授权。需要收紧范围时将黑名单设为 ALL，再按需加入白名单。命令名策略不会限制同一命令的参数或表达式，也不改变原有执行超时及输出上限。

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


## V3.2 原型一致性修复（2026-12-18）

故障与 RCA 选择目录按已授权总数分页，事件详情保留页码；关联拓扑目录额外检查故障和拓扑读取权限。告警中心按已获取条目分页。

页码查询先按环境、业务、集群和命名空间去重并逐范围授权，再用同一 SQLite 读事务计算总数、状态分布和当前页。范围发现后新增的其他范围不进入本次结果。游标查询沿用原实现。

## 一键调查与根因分析复核 · c607537 评审整改

Web、企微、CLI 共用调查服务。请求键按主体隔离，故障按来源、数据源、发生时间、授权范围和资源去重。查看调查默认读取最近创建的 RCA 任务，历史链接保留明确的任务 ID。后台按首次创建渠道划分调查准备和模型执行队列。聊天订阅不改变 Web 已创建调查的队列。

RCA 提交管理、复核草稿、证据时效、进度退避和并发读取分别由 `rca-actions.ts` 提供。用户切换页面后旧响应不得更新新任务。原始回执作为历史保留。早于首次发现超过 5 分钟的结束时间不作为已验证依据，质量统计、复盘召回、知识上下文和机器人均按此处理。人工回执不修改 Zabbix 状态。
