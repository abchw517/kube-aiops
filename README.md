# kube-aiops

面向 Kubernetes 和主机的 AIOps 平台。值班人员可从故障事件、Zabbix、Alertmanager 和 Webhook 告警开始调查，按权限查看证据、使用 Holmes 进行根因分析并沉淀知识。

[功能架构](#功能架构) · [生产部署拓扑](#生产部署拓扑) · [诊断数据流](#集群接入与诊断数据流) · [HolmesGPT 调用与回退](#ai-请求与权限边界)

## 当前功能与文档入口

| 模块 | 当前功能 | 文档与原型 |
| --- | --- | --- |
| 前端 UI | 简体中文 Portal、响应式导航、本地账号和 LDAP 登录 | [设计](docx/portal-ui/design.md) · [原型](docx/portal-ui/prototype.html) |
| 诊断控制台 | 诊断总览汇总故障事件、Zabbix、Alertmanager 和 Webhook 告警。最近诊断分页默认 5 条，支持 10、15 条或自定义。支持调查、事件取证、RCA 追问与历史只读追溯。 | [设计](docx/diagnosis-console/design.md) · [原型](docx/diagnosis-console/prototype.html) |
| 运维知识库 | 文档检索与预览、全文与版本治理、AI 问答、导入和同步 | [设计](docx/operations-knowledge/design.md) · [原型](docx/operations-knowledge/prototype.html) |
| 资源管理 | 环境与业务线、Kubernetes 集群、命名空间归属、监控诊断及资产数据源。数据源管理包含监控与诊断、资产数据源、告警接入与 Holmes 数据源。 | [设计](docx/resource-management/design.md) · [原型](docx/resource-management/prototype.html) |
| AI 服务 | 按范围管理 Holmes 绑定、第三方模型和可回滚档位。提供 MCP 客户端、MCP 服务端及独立审核的 AI 技能。 | [AI 服务设计](docx/system-management/design.md#ai-服务管理) · [部署与配置](docx/install-deployment.md#部署-holmesgpt) |
| 系统管理 | 用户、用户组与角色、可批量勾选的接口权限和数据范围、LDAP/AD 配置、会话与审计 | [设计](docx/system-management/design.md) · [原型](docx/system-management/prototype.html) |

原型可从完整仓库中打开各模块的 `prototype.html`。需要分享单文件时，可在仓库根目录运行以下命令，导出一份全站原型和五份可离线打开的模块原型。[原型打开方式和验收要求](docx/development-standard.md#打开与交付原型) · [版本与验收追溯](docx/development-standard.md#版本与验收追溯)

```bash
python3 scripts/package-prototypes.py /tmp/kube-aiops-prototypes
```

## 当前阶段

| 阶段 | 进展 | 能力 |
| --- | --- | --- |
| 原生采集 | 已实现 | 直连与上报提供节点、命名空间快照，历史诊断可离线归档 |
| Phase 1.2–1.3 | 已完成 | Go 只读 API、OpenAPI 契约、简体中文 Web Portal 和本地 Demo |
| Phase 1.4 | 已完成 | 身份认证与授权、结构化审计、响应脱敏和生产启动门禁 |
| Phase 2 | 已完成 | Kubernetes Events、Prometheus、VictoriaLogs、Alertmanager 四类证据关联 |
| Platform Portal | 已实现 | 多集群资源管理、运维知识库、LDAP 与接口权限配置、管理员组继承及操作审计 |
| Phase 3 | Holmes 首轮已实现，待客户环境联调 | 告警调查、事件 RCA 和知识问答，持续完善证据轨迹与 Runbook |
| Phase 4–5 | 已规划 | 人工审批修复与受控自动修复 |

详细状态、交付记录和历史验收见[项目阶段与验收索引](docx/phase-status.md)。集群验证基线为 [Kubernetes v1.36.4](docx/kubernetes-v1.36-baseline.md)。

系统管理支持按诊断控制台、运维知识库、资源管理和系统管理浏览权限点。接口权限可逐项或按当前结果批量勾选，并绑定数据范围后保存。超级管理员可让 LDAP 员工通过用户组继承系统管理员。相关需求、原型及验收用例见 [权限目录](docx/system-management/00-prd.md#角色工作区与权限目录)。

## Web Portal Demo

```bash
make portal-demo
```

打开 <http://127.0.0.1:4173/#/diagnostics> 查看两条只读示例事件。Demo 的事件由本地服务模拟，Go API 提供就绪检查和资源发现。

## 安装与部署

新装直接部署 API 和 Web。可按需配置采集器、观测数据源和 Holmes。升级前先参阅[安装部署指南](docx/install-deployment.md)中的归档、告警覆盖与回滚步骤。

管理多个集群时，从 **资源管理 → Kubernetes 集群管理 → 接入集群** 添加实例。[控制台接入步骤](docx/install-deployment.md#在控制台接入-kubernetes-集群)

### HolmesGPT 从哪里开始

1. 部署 Portal API 和 Web，并配置至少一个可用的告警数据源。
2. 按[部署 HolmesGPT](docx/install-deployment.md#部署-holmesgpt)创建模型 Secret、安装独立服务并检查模型响应。指南以 Chart `0.24.3` 为示例，命令直接使用示例名称。
3. 先绑定一条 Zabbix 告警的真实数据源 ID、环境和业务范围。为试点账号配置读取权限与 `diagnosis.health.investigate`，再从 **诊断控制台 → 诊断总览 → 告警详情 → AI 深度调查** 验收。
4. 按需追加 Alertmanager、Webhook、事件 RCA 和知识问答绑定。绑定按来源与实际数据范围匹配。

## 当前支持基线

```text
Kubernetes:       v1.36.4
kubectl:          v1.36.4
Go language:      1.26.0
Go toolchain:     1.26.5
```

统一版本源：

```text
config/platform-versions.env
```

GitHub Actions 使用完整提交 SHA 固定。平台基线由 `tests/platform-baseline-test.py` 校验。

## 安全边界

Portal API 根据当前身份、数据范围和操作权限返回脱敏结果。默认 API 角色不授予读取 Secret 的权限。Push 采集器只列出节点和命名空间。Java 执行权限独立授予。

历史诊断只读，旧入口不参与总览统计。复核记录读取另行授权，用户没有当前范围权限或同名对象无法唯一确定时不返回原文。

Holmes 使用独立的工具配置与凭据。Portal API 先校验当前记录权限，再按绑定范围调用内部服务。Wiki 知识问答只传入已授权的发布章节。

## 架构拓扑

### 功能架构

Portal 首页导航由页面注册表维护，按账号权限展示五个业务入口。技术文档中的「前端 UI」对应各模块共用的登录页、导航和页面布局。[页面注册表](web/src/domain/page-registry.ts) · [模块文档入口](docx/development-standard.md#模块文档入口)

| 业务入口 | 页面和职责 |
| --- | --- |
| 诊断控制台 | 诊断总览统一展示故障事件、Zabbix 和 Alertmanager，并提供筛选、趋势和分页。故障详情包含 AI 根因分析、关联证据和拓扑。健康告警详情提供 AI 深度调查。 |
| 资源管理 | Kubernetes 集群管理、命名空间归属、环境与业务线目录、数据源管理。远端集群从控制台选择外部直连或采集上报。 |
| 运维知识库 | 知识检索、详情、AI 问答与知识治理，覆盖文档版本、发布及远端同步。 |
| AI 服务 | 范围绑定、第三方模型、快速和深度档位、MCP 双端及 AI 技能管理。 |
| 系统管理 | 本地账号和 LDAP/AD 认证配置、用户与用户组、角色和接口权限、密码及操作审计。 |

### 生产部署拓扑

生产示例使用同一 HTTPS 域名，Gateway 将 `/api/v1` 前缀请求转给 `kube-aiops-api:8080`，页面和静态资源由 `/` 路由转给 `kube-aiops-web:8080`。Web 容器中的 Nginx 提供静态页面和前端路由，Go API 负责业务接口、鉴权和数据访问。[Web HTTPRoute](deploy/web/httproute.yaml) · [API HTTPRoute](deploy/api/httproute.yaml) · [生产部署](docx/install-deployment.md#生产部署)

```mermaid
flowchart TD
    Browser["运维人员浏览器"] --> Gateway["HTTPS Gateway"]
    subgraph Platform["kube-aiops-system"]
        Web["Web Service / Nginx"]
        API["API Service / Go Portal"]
        Store["SQLite / PVC"]
        API <-->|读写业务数据| Store
    end
    Gateway -->|"/ 页面与静态资源"| Web
    Gateway -->|"/api/v1 接口"| API
    API -->|按需启用目录认证| LDAP["LDAP / Active Directory"]
```

SQLite 保存平台身份与审计、受管集群配置和上报数据、诊断事件与复核、数据源配置及 Wiki 文档与版本。中心 API 的业务服务与路由在同一应用中装配。[服务装配](api/internal/portal/main.go) · [存储结构](api/internal/identitystore/sqlite.go)

### 集群接入与诊断数据流

```mermaid
flowchart TD
    Native["节点和命名空间"] -->|本地或远端直连| API["Go Portal API"]
    Native -->|隔离网络| Collector["采集 CronJob"]
    Collector -->|HTTPS 上报快照| API
    Sources["监控与日志来源"] -->|来源快照或按需读取| API
    API -->|过滤授权范围并汇总| Overview["诊断总览和详情"]
```

- 外部直连通过 Kubernetes API 读取资源。Push 实例通过 HTTPS 上报节点状态和命名空间。两者均不需要诊断 CRD。
- Zabbix 和 Alertmanager 提供总览中的告警，Kubernetes Events、Prometheus、VictoriaLogs 和 Alertmanager 可提供关联证据，Grafana 提供关联仪表盘入口。[数据源配置](docx/install-deployment.md#配置可观测性来源)

### AI 请求与权限边界

Holmes 独立部署。API 在精确匹配范围后发起请求，调用失败不会转发给其他模型。

| 入口 | 发给模型的数据 | Holmes 不可用时 |
| --- | --- | --- |
| Zabbix、Alertmanager 告警深度调查 | 校验数据源权限后读取对应告警快照，通过精确绑定发起同步调查 | 告警和统计可继续查看，调查显示未配置或调用失败 |
| 事件 RCA 与追问 | 当前范围的事件、已保存的结论和可核验证据 | 保留证据与历史版本，提示检查绑定或重试 |
| Wiki 问答 | 调用者有权查看的已发布章节，返回前校验引用 | 保留检索与阅读，问答明确提示失败 |

## 目录结构

目录与文件的组织要求见[代码规范](docx/coding-standards.md)。产品设计、PRD、开发任务、测试与交互原型从[五个模块文档入口](docx/development-standard.md#模块文档入口)查阅和更新。

```text
.
├── api/
│   ├── cmd/api/          # Go 入口
│   ├── internal/
│   │   ├── portal/       # 依赖装配与 HTTP 路由
│   │   ├── permissions/  # 身份、角色、权限和 LDAP 凭据
│   │   ├── diagnosis/    # 事件取证、根因分析、历史诊断归档
│   │   ├── holmes/       # Holmes API 和精确范围绑定
│   │   ├── wiki/         # 文档、问答、附件、同步与计划
│   │   └── …            # API 领域、数据源和共享组件
│   └── openapi.yaml
├── web/
│   └── src/              # Portal、功能页面和生成的 API 客户端
├── config/               # 版本基线和 Web 运行配置
├── deploy/               # 按组件分组的 Kubernetes YAML
│   ├── api/
│   ├── web/
│   ├── collector/
│   └── examples/         # 可选部署清单
├── docx/                 # 架构、部署、产品设计与验收
│   ├── portal-ui/
│   ├── diagnosis-console/
│   ├── operations-knowledge/
│   ├── resource-management/
│   └── system-management/
├── scripts/
├── tests/
├── Dockerfile            # API 镜像的根目录构建入口
└── Makefile
```

从仓库根目录运行 `make api-build` 或 `make web-build`。直接构建容器镜像时，API 使用根目录的 `Dockerfile`，Web 使用 `web/Dockerfile`，两者都以根目录为构建上下文。

## 开发与验证

从仓库根目录执行。生产安装、私有镜像、身份与入口配置集中维护在[安装部署指南](docx/install-deployment.md)。

```bash
make platform-check
make preflight
make api-contract-check
make api-test
make web-check
make web-e2e
make portal-demo-check
```

GitHub Actions 验证平台版本、OpenAPI 和生成客户端、Go 与 Web 测试、容器和浏览器冒烟、RBAC 与 Secret 扫描。[CI 工作流](.github/workflows/ci.yml) · [安全设计](docx/security.md)

[AI、诊断和告警接入开发联调](docx/development-standard.md#portal-ai-与告警接入开发联调)汇总改动入口、检查命令和生产验收边界。

## 路线图

- Phase 3 · 已交付首轮同步调查和既有 AI 入口集成。接下来验证客户环境的模型、权限和真实数据源，并实施 SSE 工具轨迹、调查历史、健康告警结论留存、告警知识草稿及版本化 Runbook。
- Phase 4 · 人工审批修复
- Phase 5 · 受控自动修复

阶段目标、进入条件和验收标准见 [Phase 3–5 路线图](docx/phase-3-5-roadmap.md)。 Phase 3 的知识回写与诊断检索见 [LLM Wiki 集成设计](docx/operations-knowledge/design.md#llm-wiki-知识闭环与演进)。
