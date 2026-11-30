# Phase 1 基础能力与安全验收

状态：Phase 1.1–1.4 已完成。本文归纳各阶段已交付能力及当时的验收证据。现行版本、资源配置和生产操作分别见[平台基线](kubernetes-v1.36-baseline.md)、[安全设计](security.md)和[安装部署指南](install-deployment.md)。

## Phase 1.1 K8sGPT 生命周期

交付 Operator、Engine、K8sGPT CR 和 Result 验收，覆盖安装、升级、回滚、卸载与只读状态查询。安装器通过 Chart 校验与资源所有权核对识别部署，通过 Lease、续租和版本检查协调变更。回滚失败时保留受保护的状态目录及对象级恢复记录。部署验收要求 Operator 和 Engine 的期望副本数至少为 1，并校验 Ready、版本和实际服务账号。Result 查询使用当前实例的选择器。

| 加固项 | 阶段验收要点 |
| --- | --- |
| Helm 与镜像 | 固定 Chart 版本并校验摘要；运行时镜像绑定 digest；同名外部 Release 不纳入管理。 |
| 身份与权限 | 限定具名 ServiceAccount 和已审查的 RBAC；验证时同时检查运行时语义，覆盖权限漂移。 |
| 生命周期 | 验证并发互斥、升级到失败版本时的回滚、受信任卸载，以及不能可靠确认状态时返回错误。 |
| 容器与网络 | 部署采用相应的 Pod 安全上下文和 NetworkPolicy；凭据通过受保护的输入传递。 |
| 兼容性 | 在持续验证基线上检查 manifest、稳定 API 及 Result CR 的读取。历史版本保留在验收证据中。 |

操作步骤和持续回归命令见[部署验证](install-deployment.md#验证部署)。对 v1.36.4 的兼容验收独立于早期阶段完成记录。

## Phase 1.2 Portal Backend API

| 子阶段 | 交付 |
| --- | --- |
| 1.2.1–1.2.2 | Go 服务骨架、健康与就绪、集群和命名空间发现及受支持资源的只读投影。 |
| 1.2.3 | 将当前 K8sGPT 实例的 Result 规范化为 Finding，提供列表、详情、汇总和稳定错误模型。 |
| 1.2.4 | OpenAPI 3.1、TypeScript 客户端生成和契约门禁，检查服务端路由、DTO、Severity 及生成产物漂移，以及敏感字段泄漏。 |

当时的公开只读工作流涵盖 `GET /healthz`、`GET /readyz`、集群、命名空间、资源详情，以及 Finding 列表、汇总和详情。现行字段与路由以 [OpenAPI](../api/openapi.yaml) 为准。

完成 PR #12，主分支为 `de79b5536ee2a1e5bca7206d8b1268faab3fdc06`。[合并后 CI #45](https://github.com/abchw517/kube-aiops/actions/runs/33520705138)通过，包括 `Preflight / Lint / RBAC`、`Secret Scan` 和当时的 `Kubernetes v1.34 Kind E2E`。后续独立升级平台基线至 v1.36.4，并以 `Kubernetes v1.36 Kind E2E` 验证已交付能力。

## Phase 1.3 Web Portal

交付首个简体中文 Finding 列表、详情和汇总，支持集群、命名空间、级别及资源类型筛选。加载、无结果、错误、重试均提供可观察反馈。前端使用生成客户端并对后端提供的文本安全渲染，Web 容器使用受限的静态服务配置。模块能力后续迭代见[前端设计](portal-ui/design.md)和[诊断控制台设计](diagnosis-console/design.md)。

PR #16 在 `df8dcee8f84fba72ba4264e0e6cc4e435f5eeebb` 合入，验收记录见[阶段索引](phase-status.md#历史完成标记)。本地操作见 [Portal Demo](portal-demo.md)。

## Phase 1.4 安全加固

| 子阶段 | 已交付 | 合并后证据 |
| --- | --- | --- |
| 1.4.1 身份契约 | 可信认证适配、Principal 与关联请求标识，统一 401 边界。 | #18 / `7b13b250f035657a1edf24e9590a6560488186bf` / CI #63 |
| 1.4.2 授权 | 服务端按能力和实际对象范围默认拒绝，Finding 详情按解析后的归属复核。 | #20 / `8186bfeff2682677b468ebc397cf248afd2f3213` / CI #70 |
| 1.4.3 审计 | 有界结构化事件记录规范路由、身份、结果、范围与耗时，隔离 Sink 失败，排除凭据及原始载荷。 | #22 / `10e152dd54b0f98d77bd0595e54c4b021d7679f8` / CI #76 |
| 1.4.4 脱敏 | 在类型化安全投影后增加 Sanitizer，覆盖结构化字段、诊断文本和浏览器泄漏回归。 | #24 / `ad1845c97ec783e80763655fd94227e228661871` / CI #81 |
| 1.4.5 生产门禁 | `SECURITY_MODE=production` 需要可用的认证、授权、审计与脱敏组件。验证启动失败分支、受保护路由、集成链路与浏览器安全。 | #26 / `f3e794784fea1986f731191e4be4aa3153fe292d` / CI #87 |

当时的生产链路依次完成请求关联、结构化审计录入、可信身份验证、范围授权、只读查询、安全投影、脱敏与响应。Kubernetes 证据查询继续禁止读取 Secret、`pods/log` 和写入资源；API 也不暴露原始 Kubernetes 对象或 Result CR。当前生产身份配置按[安装部署指南](install-deployment.md#生产身份接入)执行。

阶段验收覆盖 Required Checks、生产启动门禁、401／403 和 XSS、OpenAPI 及客户端生成漂移、负向 RBAC、Kind 生命周期及只读 API。进入 Phase 2 后继续沿用这些边界。

[阶段索引与原始文档快照](phase-status.md#原文追溯) · [证据关联设计](phase-2-correlation-design.md)
