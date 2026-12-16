# kube-aiops Architecture

## Project Phases

The [project phase index](phase-status.md) tracks delivery status and acceptance evidence. The [Phase 2 correlation design](phase-2-correlation-design.md) describes the verified observability baseline.

## 数据来源与诊断流程

- 集群目录使用 Kubernetes 原生节点和命名空间。直连按目标访问，Push 采集器通过 HTTPS 提交版本化快照。上报认证、时间顺序、首次采集锁和两类资源在同一写事务中核对。
- 总览合并有权读取的事件与 Zabbix、Alertmanager、Webhook 告警。近期记录按首次观察时间排序，来源不可用时显示覆盖状态。事件采集可关联 Kubernetes Events、指标、日志和告警。
- 事件 RCA 通过精确范围的 Holmes 绑定执行。分析版本与证据快照关联。追问校验权限和版本后才返回，知识创建或关联再次检查修订号。Wiki 问答只发送授权章节，不回退旧引擎。Java 工作台沿用独立执行和授权边界。
- 历史诊断与实时数据隔离。只允许离线导入，按集群、对象和原复核键匹配。仅在当前授权和唯一匹配时返回脱敏内容。部署和回滚见[迁移说明](install-deployment.md#2-新装与旧版本迁移)。

## Security Composition

Phase 1.4 completed the Portal security boundary:

```text
Request / Correlation Metadata
        ↓
Structured Audit
        ↓
Trusted Authentication contract
        ↓
Deny-by-default Authorization
        ↓
Read-only handler
        ↓
Typed safe projection
        ↓
Typed Sanitizer
        ↓
OpenAPI response
```

Production startup fails closed when mandatory security components are missing. Development compatibility is explicit and cannot silently become the production path.

## Contract Boundary

OpenAPI remains the single external contract source:

```text
api/openapi.yaml
      ↓
tools/openapi/contract.py
      ↓
web/src/api/generated.ts
      ↓
web/src/api/client.ts
      ↓
Portal views
```

Portal code must not define a second copy of Finding, Summary, CorrelationBundle, Cluster, Namespace or error DTOs and must not issue direct handwritten API requests.
