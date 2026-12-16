# 项目阶段与验收索引

当前版本以[原生采集和事件 RCA](install-deployment.md#2-新装与旧版本迁移)为准。旧版验收材料仅用于版本追溯。

从这里查询阶段状态、设计要点和历史验收。当前实施规则以[开发规范](development-standard.md)、[架构](architecture.md)、[安装部署](install-deployment.md)和[平台基线](kubernetes-v1.36-baseline.md)为准。

| 阶段 | 状态 | 主要范围与记录 |
| --- | --- | --- |
| Phase 1.1–1.3 | 已完成 | 早期生命周期工具（已退役）与部署加固、只读 API 和 Web Portal。见 [Phase 1 交付记录](phase-1-foundation.md)。 |
| Phase 1.4 | 已完成 | 身份、授权、审计、脱敏及生产启动门禁。见 [Phase 1 安全与验收](phase-1-foundation.md#phase-14-安全加固)。 |
| Phase 2 | 已完成 | Kubernetes Events、Prometheus、VictoriaLogs 和 Alertmanager 证据关联。见 [Phase 2 设计与验收](phase-2-correlation-design.md)。 |
| Phase 3 | 进行中 | Holmes 同步调查、事件 RCA 和 Wiki 问答已实现。Webhook、MCP 双端及第三方模型档位的已合并交付、实际数据源与运行时验收见 [Phase 3–5 路线图](phase-3-5-roadmap.md)。 |
| Phase 4–5 | 已规划 | 人工审批修复及受控自动修复，阶段门禁见 [Phase 3–5 路线图](phase-3-5-roadmap.md)。 |

## 原生采集与事件诊断切换

基于 `ee72dda` 的本地回归记录。使用临时 SQLite 和模拟服务。上线前按[存量实例切换清单](install-deployment.md#存量实例切换清单)独立验收。

| 检查面 | 已执行 | 上线核对 |
| --- | --- | --- |
| 技术 | 校验无旧引擎配置的启动、原生资源上报、旧协议乱序与重复包、旧触发器移除和环境锁保留 | 逐集群核实采集权限、实际资源规模和时钟 |
| 研发 | Go 格式、静态检查、全量测试和构建，OpenAPI 契约和生成客户端一致性，前端类型、单测和构建 | 远端 CI 和容器镜像冒烟另行执行 |
| 运维 | 标准资源和 HTTPRoute 分别通过 Schema 检查。离线导入、重复导入、旧 Push 数据库备份恢复与再导入结果一致 | 观察真实监控链路、模型绑定及共享资源归属，确认后单独退役 |
| 测试 | 校验归档无权、跨集群、重名、无缓存、复核历史，旧角色授权不扩张，知识版本冲突与来源缺失。浏览器和 Demo 分开运行 | 真实 LDAP、告警、Holmes 和集群未接入 |
| 产品 | 诊断总览、助手权限、历史书签、事件抽屉、分页及 Arthas 导航浏览器回归通过。五个模块原型已更新 | 核对历史统计差异和业务关键故障回放覆盖率 |

## 历史完成标记

下表保留旧完成标记所记录的 PR、主分支提交及合并后 CI 状态。主分支提交是该阶段当时的验收快照，当前支持版本见[平台基线](kubernetes-v1.36-baseline.md)。

| 阶段 | PR | 当时的主分支提交 | 合并后 CI | 平台基线 |
| --- | --- | --- | --- | --- |
| Phase 1.3 | #16 | `df8dcee8f84fba72ba4264e0e6cc4e435f5eeebb` | #59，通过 | Kubernetes v1.36.4 |
| Phase 1.4.4 | #24 | `ad1845c97ec783e80763655fd94227e228661871` | #81，通过 | Kubernetes v1.36.4 |
| Phase 1.4 | #26 | `f3e794784fea1986f731191e4be4aa3153fe292d` | #87，通过 | Kubernetes v1.36.4 |
| Phase 2 | #33 | `a5a8843e41c25ff2896095437e0684cf24a5cb4d` | [#115](https://github.com/abchw517/kube-aiops/actions/runs/42994549711)，通过 | Kubernetes v1.36.4 |

## 原文追溯

整合前的 22 份阶段文档和 4 个完成标记均可在[整合前的 GitHub 目录快照](https://github.com/abchw517/kube-aiops/tree/66fc2d8bce9d446070dde5e8c8e1714fc6a0e7fb/docx)中查阅。该快照保留各子阶段的原始需求、设计草案、验收步骤和当时的边界说明。

| 原文件组 | 整合位置 |
| --- | --- |
| `phase-1.1-*`、`phase-1.2*`、`phase-1.3-*` | [Phase 1 基础能力和验收](phase-1-foundation.md) |
| `phase-1.4-*`、`phase-1.4.*` | [Phase 1.4 安全加固](phase-1-foundation.md#phase-14-安全加固) |
| `phase-2-entry.md`、`phase-2-correlation-design.md`、`phase-2-completion.md` | [Phase 2 设计、交付和验收](phase-2-correlation-design.md) |
| `.phase-*-completion-marker`、旧 `phase-status.md` | [历史完成标记](#历史完成标记)及各阶段验收表 |

在本地按原文件路径读取，例如查看 Phase 1.4 完成标记：

```bash
git show 66fc2d8:docx/.phase-1.4-completion-marker
```
