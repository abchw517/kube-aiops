# kube-aiops 模块开发规范

## 模块文档入口

| 模块 | 维护范围 | 设计方案 | 交互原型 |
| --- | --- | --- | --- |
| 前端 UI | 全局外框、导航、视觉、响应式、登录页 | [文档](portal-ui/design.md) | [原型](portal-ui/prototype.html) |
| 诊断控制台 | 诊断总览与分页、故障事件、诊断结果、证据、AI 复核、拓扑和策略 | [文档](diagnosis-console/design.md) | [原型](diagnosis-console/prototype.html) |
| 运维知识库 | 检索、快速预览、全文、治理、版本、问答、反馈、导入与同步 | [文档](operations-knowledge/design.md) | [原型](operations-knowledge/prototype.html) |
| 系统管理 | 用户、角色、LDAP/AD、会话与审计；AI 服务配置、MCP 双端及技能 | [文档](system-management/design.md) | [原型](system-management/prototype.html) |
| 资源管理 | 环境与业务线、Kubernetes 集群与命名空间、监控诊断及资产数据源 | [文档](resource-management/design.md) | [原型](resource-management/prototype.html) |

## 打开与交付原型

浏览仓库目录时，原型入口和场景 HTML 之间使用相对路径。克隆仓库或解压 GitHub 下载的完整仓库后，用浏览器打开各模块的 `prototype.html`。GitHub 源码页面用于查看文件内容。

单独交付或分享原型时，从仓库根目录运行以下命令，生成一份全站原型和五份模块独立 HTML。全站文件 `kube-aiops-full-portal-prototype.html` 从登录进入五个模块。各模块文件包含场景目录及实现依据。

```bash
python3 scripts/package-prototypes.py /tmp/kube-aiops-prototypes
```

下载生成的任意一份 HTML，用启用 JavaScript 的浏览器直接打开。每个 HTML 场景都要有与用途对应的交互。交付前在浏览器中逐个打开独立 HTML 的场景，至少执行一项该场景的实际操作，并确认有可观察的结果，例如筛选后的列表、打开的详情、弹窗、表单反馈或更新的选中状态。仅能切换到场景或看到页面内容不足以通过交互验收。业务行为有歧义时，核对相应应用源码，并在原型中给出代码入口。可用 `--source-ref <已发布的提交 SHA>` 固定原型里的代码依据。原型内的账号、诊断、配置和写入结果均为演示数据。

## 更新规则

产品设计交付维护在以上五个目录。子功能、改版和版本迭代一律原地更新归属模块的现有章节和 HTML。跨模块需求按职责修改涉及模块的对应章节，相互引用。数据源配置归资源管理，诊断侧的查询、统计和展示归诊断控制台。登录页面归前端 UI，认证与会话规则归系统管理。

同一功能有多版时，从目标分支最近确认或交付的文件取现行规则，按功能和交付类型合并。旧文档中仍有效的接口、权限、数据范围和测试边界并入现有章节，旧版本原文由 Git 历史追溯。现行规则、历史验收和待交付设计应当写清适用阶段。

一个模块固定维护以下七份文档和一个交互原型入口。更新原型时直接维护入口所指向的稳定 HTML 页面及必要静态资源，跨模块共用一个原型时从各模块入口链接到相应起始页面。只有新增独立的产品一级模块时，才新增模块目录和相同的交付结构。

| 文件 | 交付要求 |
| --- | --- |
| `design.md` | 设计方案。记录范围、关键决策、数据和权限边界、接口与原型入口。 |
| `00-prd.md` | 产品需求。记录目标、用户、范围、优先级与可观察的验收标准。 |
| `01-pages.md` | 页面拆解。记录入口、布局、操作、权限及加载、空、错误等状态。 |
| `02-features.md` | 功能拆解。记录触发、输入输出、业务规则和相关页面。 |
| `03-user-stories.md` | 用户故事。记录角色、目标、场景及验收条件。 |
| `04-development-tasks.md` | 开发任务。记录依赖、代码落点、完成条件与对应测试。 |
| `05-unit-test-cases.md` | 测试用例。记录夹具、操作、预期，覆盖单元、集成、浏览器和现场验收。 |
| `prototype.html` | 原型入口。链接当前可点击的 HTML，覆盖模块主要路径。 |

部署说明、架构、基线和阶段验收由 `docx/` 根目录继续维护。

## 编号和追踪

使用 `<模块前缀>-Pxx → Fxx → USxx → Txx → UTxx`。允许一对多及多对多关联。编号在模块内保持稳定。工程子任务可加 `-A`、`-B`，细化测试可加 `-01` 等序号。跨文档使用相对链接定位条目。

## Portal AI 与告警接入开发联调

| 变更线 | 开发入口 | 当前交付或联调边界 |
| --- | --- | --- |
| AI 服务、Holmes 0.48.0、绑定与技能 | [系统管理开发任务](system-management/04-development-tasks.md#ai-服务管理) | 模型发现、绑定维护、第三方连接及档位发布回滚、MCP 双端和技能审核已实现。真实端点、模型凭据及 Holmes 部署由运维维护。 |
| 诊断总览、助手与调查超时 | [诊断控制台开发任务](diagnosis-console/04-development-tasks.md#诊断助手与-ai-深度调查) | 保留既有统计和回退；同时改动 API、Web 或超时值时联动检查 HTTPRoute。 |
| 资源编辑删除、Webhook、连接器与工具 | [资源管理开发任务](resource-management/04-development-tasks.md#告警接入和-holmes-数据源) | 四类数据源共享目录。Webhook 的生产接收按测试及启用修订确定，Holmes 证据连接保存草稿。 |
| 全站外框与日志 | [前端开发任务](portal-ui/04-development-tasks.md#ai-服务导航与诊断助手外框) | 页面、应用日志与 NGINX 访问日志采用 UTC+8；镜像上集群后分别核对。 |
| Wiki 证据隔离 | [运维知识库开发任务](operations-knowledge/04-development-tasks.md#ai-知识文档与问答) | Wiki 使用独立 Holmes，继续校验已发布章节、范围及引用。 |

### 版本与验收追溯

| 代码或文档基线 | 交付范围 | 对应文档 |
| --- | --- | --- |
| #130–#132、`8fd73ab` | AI 服务和技能、智谱试点、Portal 页面绑定、Holmes 0.48.0 模型发现兼容和弹窗修复 | [系统管理](system-management/design.md#ai-服务管理) · [部署](install-deployment.md#部署-holmesgpt) |
| #133 | 暖白柔绿全站外框及登录、AI 工作区、最近诊断、诊断助手 | [前端 UI](portal-ui/design.md) · [诊断控制台](diagnosis-console/design.md#诊断助手与-ai-深度调查) |
| #134–#135 | 健康调查不可用反馈、Finding 超时恢复、API 和 Web 日志时区、数据源编辑删除、Wiki 独立服务配置 | [诊断验收](diagnosis-console/05-unit-test-cases.md#诊断助手与-ai-深度调查) · [部署指南](install-deployment.md) |
| #136、`e0cae7c`、`67cee35`、`70e6d22`、`f2ed657` | 范围绑定修改删除，Webhook 投递与统计、Holmes 目录；文档、架构及 Phase 归档 | [资源管理](resource-management/design.md#告警接入和-holmes-数据源) · [阶段状态](phase-status.md) |
| [#137](https://github.com/abchw517/kube-aiops/pull/137) · `bf9e5ff` | 数据源管理四页签统一与窄屏回归 | [资源原型](resource-management/data-sources.html) · [测试用例](resource-management/05-unit-test-cases.md#告警接入和-holmes-数据源) |
| [#138](https://github.com/abchw517/kube-aiops/pull/138) · `9c5ace5` | MCP 客户端内置／第三方、Streamable HTTP／Legacy SSE、多范围；服务端配置折叠、令牌和只读工具发布差异 | [MCP 双端设计](system-management/design.md#mcp-客户端与服务端) |
| [#139](https://github.com/abchw517/kube-aiops/pull/139) · `60bc554` | 第三方模型连接、部署配置、别名回读、快速／深度档位及回滚 | [AI 服务原型](system-management/ai-service-workspace.html) · [测试用例](system-management/05-unit-test-cases.md#ai-服务管理) |

#137–#139 已合并且 GitHub CI 已通过。以上 SHA 是仓库代码基线，现场镜像、实际提供商和 Holmes/Egress、Webhook 发送端及 MCP 外部客户端的验收按部署环境记录。

从仓库根目录可先执行定向联调，再运行全量开发检查。浏览器场景使用模拟 API，生产部署的凭据、数据源及模型验收独立记录。

```bash
go test ./api/internal/diagnosis/... ./api/internal/holmes ./api/internal/portal
make api-contract-check
make web-check
make web-e2e
python3 scripts/package-prototypes.py /tmp/kube-aiops-prototypes
```

调试 Webhook 时先用测试路径验证当前草稿，再检查诊断查询只包含生产投递。调试 MCP 客户端时先分清本地已就绪目录与第三方协议握手，再核对范围和部署允许名单；服务端用限范围令牌核对已发布工具，并复验撤销后的请求。使用 [安装部署指南](install-deployment.md#配置-webhook-告警源和-mcp)配置实际入口，检查日志时不记录凭据或原始告警载荷。

六份独立 HTML 由同一打包入口生成。全站继续使用演示登录，并复用资源四页签、AI 服务和调查原型；各业务场景的测试条件见对应模块。原型使用模拟数据。

文档回归覆盖全站 1440 px 与 390 px 的演示登录、助手、数据源四页签、Webhook 统计、MCP 双端、模型登记与档位发布回滚。五份模块包各已执行受影响场景的交互检查，另验证健康调查不可用后重试、Webhook 测试投递后启用及独立 Wiki Holmes 回退反馈。Portal 浏览器 E2E 通过。

### 原型与源码对照

| 校验场景 | 源码入口及规则 | 交互原型定位 |
| --- | --- | --- |
| 导航、登录与诊断助手 | [页面注册表](../web/src/domain/page-registry.ts)、[导航投影](../web/src/domain/portal-navigation.ts)、[Portal 入口](../web/src/app.ts)。按会话和权限显示导航，诊断助手位于诊断控制台。 | [全站](portal-ui/full-portal.html) · [登录专题](portal-ui/login.html) |
| 最近诊断、证据与失败分支 | [诊断抽屉](../web/src/views/diagnosis/health-investigation.ts)、[健康调查 API](../api/internal/diagnosis/incident/health_investigation.go)。按来源区分健康调查、Finding 复核和事件 RCA，Finding 的事件、指标、日志、告警各自展示证据及来源状态。 | [最近诊断](diagnosis-console/recent-diagnosis-investigation.html) · [Finding 复核](diagnosis-console/finding-review.html) |
| 资源目录与 Webhook | [四页签](../web/src/views/resources/datasource-layout.ts)、[接入工作区](../web/src/views/integrations/workspace.ts)、[Webhook API](../api/internal/diagnosis/incident/webhook.go)。对照供数来源、生产与测试凭据、映射与过滤、草稿修订和投递记录。 | [数据源目录](resource-management/data-sources.html#alerts) · [完整 Webhook 演示](resource-management/integration-workspace.html#alerts) |
| 模型连接、范围档位 | [模型列表与表单](../web/src/views/ai/model-registry.ts)、[绑定与档位](../web/src/views/ai/services.ts)、[模型注册 API](../api/internal/portal/ai_model_registry.go)。对照高级参数、测试、增改删、Secret 引用、别名回读及默认／草稿／生效值。 | [AI 服务配置](system-management/ai-service-workspace.html#configuration) |
| MCP 双端 | [客户端工作区](../web/src/views/integrations/workspace.ts)、[服务端工作区](../web/src/views/ai/mcp-server.ts)、[客户端配置生成](../api/internal/portal/ai_connectors.go)、[服务端令牌与发布](../api/internal/portal/mcp_server.go)。对照外部工具测试、停用后删除、发布差异、限范围签发和撤销。 | [MCP 客户端](system-management/ai-service-workspace.html#mcp-client) · [MCP 服务端](system-management/ai-service-workspace.html#mcp-server) |
| Wiki 共享服务与问答回退 | [绑定入口](../web/src/views/ai/services.ts)、[Wiki 对话](../web/src/views/wiki/wiki-tools.ts)、[Wiki 源码与部署边界](operations-knowledge/04-development-tasks.md#holmes-知识问答接入)。验证共享 Wiki 入口缺失的配置反馈及模型回退后仍使用可见的已发布摘录。 | [AI 服务绑定](system-management/ai-service-workspace.html#configuration) · [Wiki 问答](operations-knowledge/governance.html) |

原型中的部署、模型调用、凭据、Webhook 发送端和 MCP 握手使用模拟数据。Webhook 完整演示拥有单独的演示数据，四页签中的简要操作与完整演示各自保存本次页面状态。

## Coding 执行顺序

1. 页面拆解以当前 PRD 为输入，梳理导航、数据范围和状态。功能拆解补齐各页动作及跨页业务规则。
2. 每个功能写出用户故事和可观察的验收标准。每个故事对应开发任务，列清依赖和编码前需要确认的边界。
3. 开发前识别要覆盖的单测并记录预期。新增或变更 API 时同步契约及使用方。开发时优先沿用目标分支的服务、授权、持久化及前端入口。
4. 完成任务后运行其单测和受影响回归。外部系统的真实调用、存储事务和浏览器链路另做对应的集成或端到端验证。记录执行结果，并在 PR 描述中列出覆盖的故事和任务编号。
5. 需求变更时追踪下游受影响页面、功能、故事、任务及用例。评审项写明具体影响和当前约定，明确未决分支后推进可独立交付的任务。

## 提交前检查

- 需求有对应页面或后台能力，页面有对应功能，功能的故事有任务和测试。
- 每个测试能追到可观察的验收标准。成功、无权限、无数据、失败恢复和已知边界按实际功能覆盖。
- 测试结果与试点验收状态如实记录。文档和实现使用相同术语及状态含义。
