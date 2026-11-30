# Phase 2 可观测证据关联

Phase 2 于 2026-11-11 完成。范围包括关联接口、四类只读适配器、证据归一与排序，以及诊断详情中的来源展示。现行页面和客户环境接入分别见[诊断控制台设计](diagnosis-console/design.md#诊断关联与只读证据)及[可观测来源配置](install-deployment.md#配置可观测性来源)。

## 请求与授权

`GET /api/v1/findings/{id}/correlation` 先解析 Finding，再针对实际集群及命名空间校验 `correlations:read`。Finding ID 只用于查找记录。Portal 通过生成客户端获取 `CorrelationBundle`，展示目标、时间窗、来源状态和归一证据。查询表达式、任意上游 URL、原始请求或响应内容以及凭据均留在服务端边界。最新 DTO 以 [OpenAPI](../api/openapi.yaml) 和[关联实现](../api/internal/diagnosis/correlation)为准。

| 预算 | 默认值 | 上限 |
| --- | --- | --- |
| 时间窗 | 30 分钟 | 2 小时 |
| 单来源超时 | 4 秒 | 10 秒 |
| 单来源信号数 | 50 | 100 |
| 总信号数 | 各来源预算合计 | 400 |

## 来源适配

| 来源 | 查询及范围 | 输出 |
| --- | --- | --- |
| Kubernetes Events | 以实际集群、命名空间、类型与名称匹配对象。只读 Event 权限覆盖 `get/list/watch`。 | 原因、类型、资源引用、时间、次数与脱敏摘要。 |
| Prometheus | 由后端版本化目录选择 Pod、Deployment 和 Node 信号。Pod 时间查询采用 60 秒步长，Deployment 与 Node 使用锚点瞬时查询。 | 固定目录的 CPU、内存、重启、网络、副本与节点压力等归一指标，包含有限数值与采样窗口。 |
| VictoriaLogs | Pod 查询按命名空间、Pod 名及配置的集群范围匹配，使用固定 LogsQL 聚合。 | panic/fatal、OOM、连接超时、上游 HTTP 5xx、JVM GC 压力、应用重启六类信号，包含计数、指纹和时间。来源标识为 `victorialogs`。 |
| Alertmanager | 通过 `GET /api/v2/alerts` 获取上游仍返回的告警，校验资源、命名空间及集群标签，并筛选与窗口重叠的记录。 | 告警名、状态、级别、时间和稳定指纹。对完整标签和注解使用投影限制。 |

共享后端要求明确匹配目标集群。TLS、只读凭据和可选来源开关按[部署指南](install-deployment.md#配置可观测性来源)配置。历史阶段的环境变量表、资源标签映射、适配器查询预算及设计草案见[原始关联设计](https://github.com/abchw517/kube-aiops/blob/66fc2d8bce9d446070dde5e8c8e1714fc6a0e7fb/docx/phase-2-correlation-design.md)。

## 归一与降级

- 优先按精确资源、级别和最近出现时间排序。同源同资源的信号按指纹去重，无指纹时使用信号 ID。每源预算作用于去重后的证据。
- 来源分别限制时间与响应。部分来源失败时保留成功来源及其状态；所有已配置来源均失败时返回 `503 CORRELATION_UNAVAILABLE`。
- UI 按来源展示证据、无结果、停用、不可用、部分成功和权限错误。证据加载或重试期间保留已有 Finding。
- 审计记录规范路由、能力、身份、范围、结果与耗时。查询表达式、原始日志和上游载荷不进入审计或浏览器响应。

## 交付与验收

| 阶段 | 交付 | PR |
| --- | --- | --- |
| 2.1 | 关联契约、精确范围授权、每源读取预算与生成客户端 | [#28](https://github.com/abchw517/kube-aiops/pull/28) |
| 2.2 | Kubernetes Events 只读取证 | [#29](https://github.com/abchw517/kube-aiops/pull/29) |
| 2.3 | Prometheus 固定目录和有界指标查询 | [#31](https://github.com/abchw517/kube-aiops/pull/31) |
| 2.4 | VictoriaLogs 与 Alertmanager 适配及可选配置 | [#30](https://github.com/abchw517/kube-aiops/pull/30)、[#32](https://github.com/abchw517/kube-aiops/pull/32) |
| 2.5 | 引擎排序去重、Portal 证据分组及独立重试 | [#33](https://github.com/abchw517/kube-aiops/pull/33) |

PR #33 的提交 `c968f47a92efc2ed97a73d2e80235a7ea98daf17` 通过 [CI #114](https://github.com/abchw517/kube-aiops/actions/runs/42992488828)。合并后主分支 `a5a8843e41c25ff2896095437e0684cf24a5cb4d` 通过 [CI #115](https://github.com/abchw517/kube-aiops/actions/runs/42994549711)。两次均通过当时的 `Preflight / Lint / RBAC`、`Secret Scan` 和 `Kubernetes v1.36 Kind E2E`。

历史验收覆盖契约、权限隔离、单源失败、总失败、受限查询、浏览器空态与重试，以及在 Kubernetes v1.36.4 Kind 下验证 Events 和负向 RBAC。Prometheus、VictoriaLogs 和 Alertmanager 的适配路径使用本地验收环境验证，客户生产后端按部署范围单独验证。

`CorrelationBundle` 继续作为[Phase 3 RCA](phase-3-5-roadmap.md#phase-3--rca-agent--runbook)的证据输入。Webhook 推送和可选 MCP 工具属于后续接入功能，见[接入工作区设计](resource-management/design.md#告警接入和-holmes-数据源)。

[阶段索引与原文追溯](phase-status.md)
