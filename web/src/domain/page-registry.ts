import { incidentRcaPath, javaRuntimePaths } from "./diagnostic-routes.ts";

/** Portal presentation metadata. Capability and route enforcement do not consume this registry. */
export type PortalPage = {
  id: string;
  label: string;
  order: number;
  parentId: string | null;
  route: string | null;
};
export type PageRegistry = Readonly<Record<string, PortalPage>>;

export const portalPages: PageRegistry = {
  "diagnosis": {"id": "diagnosis", "label": "诊断控制台", "order": 1, "parentId": null, "route": null},
  "resources": {"id": "resources", "label": "资源管理", "order": 2, "parentId": null, "route": null},
  "knowledge": {"id": "knowledge", "label": "运维知识库", "order": 3, "parentId": null, "route": null},
  "ai": {"id": "ai", "label": "AI 服务", "order": 4, "parentId": null, "route": null},
  "system": {"id": "system", "label": "系统管理", "order": 5, "parentId": null, "route": null},
  "group.diagnosis.workspace": {"id": "group.diagnosis.workspace", "label": "诊断工作区", "order": 1, "parentId": "diagnosis", "route": null},
  "group.diagnosis.java-runtime": {"id": "group.diagnosis.java-runtime", "label": "Arthas 工作台", "order": 2, "parentId": "diagnosis", "route": null},
  "group.diagnosis.settings": {"id": "group.diagnosis.settings", "label": "诊断配置", "order": 3, "parentId": "diagnosis", "route": null},
  "group.resources.cluster": {"id": "group.resources.cluster", "label": "集群资源", "order": 1, "parentId": "resources", "route": null},
  "group.resources.catalog": {"id": "group.resources.catalog", "label": "平台目录", "order": 2, "parentId": "resources", "route": null},
  "group.knowledge.workspace": {"id": "group.knowledge.workspace", "label": "知识工作区", "order": 1, "parentId": "knowledge", "route": null},
  "group.ai.services": {"id": "group.ai.services", "label": "服务配置", "order": 1, "parentId": "ai", "route": null},
  "group.ai.capabilities": {"id": "group.ai.capabilities", "label": "能力管理", "order": 2, "parentId": "ai", "route": null},
  "ai.configuration": {"id": "ai.configuration", "label": "AI 服务配置", "order": 1, "parentId": "group.ai.services", "route": "#/ai"},
  "ai.mcp-client": {"id": "ai.mcp-client", "label": "MCP 客户端", "order": 2, "parentId": "group.ai.services", "route": "#/ai/mcp/client"},
  "ai.mcp-server": {"id": "ai.mcp-server", "label": "MCP 服务端", "order": 3, "parentId": "group.ai.services", "route": "#/ai/mcp/server"},
  "ai.skills": {"id": "ai.skills", "label": "AI 技能", "order": 1, "parentId": "group.ai.capabilities", "route": "#/ai/skills"},
  "group.system.identity": {"id": "group.system.identity", "label": "身份与访问", "order": 1, "parentId": "system", "route": null},
  "group.system.audit": {"id": "group.system.audit", "label": "通知与审计", "order": 2, "parentId": "system", "route": null},
  "resource.tools": {"id":"resource.tools","label":"工具接入","order":4,"parentId":"group.resources.catalog","route":"#/resources/tools"},
  "resource.storage": {"id":"resource.storage","label":"存储与迁移","order":5,"parentId":"group.resources.catalog","route":"#/resources/storage"},
  "knowledge.import": {"id":"knowledge.import","label":"文档导入","order":3,"parentId":"group.knowledge.workspace","route":"#/wiki/import"},
  "knowledge.sync": {"id":"knowledge.sync","label":"Wiki 同步","order":4,"parentId":"group.knowledge.workspace","route":"#/wiki/sync"},
  "ai.agent": {"id":"ai.agent","label":"运维 Agent","order":2,"parentId":"group.ai.capabilities","route":"#/ai/agent"},
  "ai.cli": {"id":"ai.cli","label":"CLI 命令","order":3,"parentId":"group.ai.capabilities","route":"#/ai/cli"},
  "ai.bot": {"id":"ai.bot","label":"企微机器人","order":4,"parentId":"group.ai.capabilities","route":"#/ai/bot"},
  "group.system.platform": {"id":"group.system.platform","label":"平台治理","order":3,"parentId":"system","route":null},
  "system.channels": {"id":"system.channels","label":"通知渠道","order":1,"parentId":"group.system.audit","route":"#/admin/notification-channels"},
  "system.deliveries": {"id":"system.deliveries","label":"投递与签收","order":2,"parentId":"group.system.audit","route":"#/admin/deliveries"},
  "system.health": {"id":"system.health","label":"平台健康","order":1,"parentId":"group.system.platform","route":"#/admin/health"},
  "diagnosis.alerts": {"id":"diagnosis.alerts","label":"告警中心","order":2,"parentId":"group.diagnosis.workspace","route":"#/diagnostics/alerts"},
  "diagnosis.incidents": {"id": "diagnosis.incidents", "label": "故障事件", "order": 3, "parentId": "group.diagnosis.workspace", "route": "#/diagnostics/events"},
  "diagnosis.policy": {"id": "diagnosis.policy", "label": "诊断策略", "order": 1, "parentId": "group.diagnosis.settings", "route": "#/diagnostics/policies"},
  "resource.clusters": {"id": "resource.clusters", "label": "Kubernetes 集群管理", "order": 1, "parentId": "group.resources.cluster", "route": "#/resources/clusters"},
  "resource.environments": {"id": "resource.environments", "label": "环境管理", "order": 1, "parentId": "group.resources.catalog", "route": "#/resources/environments"},
  "resource.business": {"id": "resource.business", "label": "业务线管理", "order": 2, "parentId": "group.resources.catalog", "route": "#/resources/business-lines"},
  "resource.datasources": {"id": "resource.datasources", "label": "数据源管理", "order": 3, "parentId": "group.resources.catalog", "route": "#/resources/datasources"},
  "system.users": {"id": "system.users", "label": "用户管理", "order": 2, "parentId": "group.system.identity", "route": "#/admin/users"},
  "system.access": {"id": "system.access", "label": "权限管理", "order": 3, "parentId": "group.system.identity", "route": "#/admin/access"},
  "system.ldap": {"id": "system.ldap", "label": "认证配置", "order": 1, "parentId": "group.system.identity", "route": "#/admin/ldap"},
  "system.audit": {"id": "system.audit", "label": "操作审计", "order": 3, "parentId": "group.system.audit", "route": "#/admin/operations"},
  "knowledge.search": {"id": "knowledge.search", "label": "知识检索", "order": 1, "parentId": "group.knowledge.workspace", "route": "#/wiki"},
  "knowledge.detail": {"id":"knowledge.detail","label":"知识详情","order":1,"parentId":"knowledge.search","route":null},
  "knowledge.manage": {"id": "knowledge.manage", "label": "知识治理", "order": 2, "parentId": "group.knowledge.workspace", "route": "#/wiki/governance"},
  "diagnosis.incidents.rca": {"id": "diagnosis.incidents.rca", "label": "事件 RCA", "order": 4, "parentId": "group.diagnosis.workspace", "route": incidentRcaPath},
  "diagnosis.incidents.topology": {"id": "diagnosis.incidents.topology", "label": "关联拓扑", "order": 5, "parentId": "group.diagnosis.workspace", "route": "#/diagnostics/topology"},
  "diagnosis.incidents.evidence": {"id": "diagnosis.incidents.evidence", "label": "关联证据", "order": 3, "parentId": "diagnosis.incidents", "route": null},
  "diagnosis.overview": {"id": "diagnosis.overview", "label": "诊断总览", "order": 1, "parentId": "group.diagnosis.workspace", "route": "#/diagnostics"},
  "diagnosis.java-runtime": {"id": "diagnosis.java-runtime", "label": "运行总览", "order": 1, "parentId": "group.diagnosis.java-runtime", "route": javaRuntimePaths.overview},
  "diagnosis.java-instances": {"id": "diagnosis.java-instances", "label": "JVM 实例", "order": 2, "parentId": "group.diagnosis.java-runtime", "route": javaRuntimePaths.instances},
  "diagnosis.java-tasks": {"id": "diagnosis.java-tasks", "label": "诊断任务", "order": 3, "parentId": "group.diagnosis.java-runtime", "route": javaRuntimePaths.history},
  "diagnosis.java-rules": {"id": "diagnosis.java-rules", "label": "识别规则", "order": 4, "parentId": "group.diagnosis.java-runtime", "route": javaRuntimePaths.rules},
  "diagnosis.java-operations": {"id": "diagnosis.java-operations", "label": "JVM 操作记录", "order": 6, "parentId": "group.diagnosis.java-runtime", "route": javaRuntimePaths.operations},
  "diagnosis.java-policy": {"id": "diagnosis.java-policy", "label": "运行策略", "order": 5, "parentId": "group.diagnosis.java-runtime", "route": javaRuntimePaths.policy},
  "diagnosis.java-workbench": {"id": "diagnosis.java-workbench", "label": "诊断工作台", "order": 1, "parentId": "diagnosis.java-tasks", "route": null},
  "diagnosis.incident-detail": {"id": "diagnosis.incident-detail", "label": "故障详情", "order": 4, "parentId": "diagnosis.incidents", "route": null},
  "diagnosis.java-image-catalog": {"id": "diagnosis.java-image-catalog", "label": "Arthas 镜像清单", "order": 1, "parentId": "diagnosis.java-policy", "route": null},
  "diagnosis.java-image-namespace": {"id": "diagnosis.java-image-namespace", "label": "Arthas 镜像 · 命名空间", "order": 2, "parentId": "diagnosis.java-policy", "route": null},
  "diagnosis.java-image-cluster": {"id": "diagnosis.java-image-cluster", "label": "Arthas 镜像 · 集群默认", "order": 3, "parentId": "diagnosis.java-policy", "route": null},
  "diagnosis.java-image-global": {"id": "diagnosis.java-image-global", "label": "Arthas 镜像 · 全局默认", "order": 4, "parentId": "diagnosis.java-policy", "route": null},
  "diagnosis.finding-detail": {"id": "diagnosis.finding-detail", "label": "历史诊断", "order": 1, "parentId": "diagnosis.overview", "route": null},
  "resource.ownership": {"id": "resource.ownership", "label": "命名空间归属", "order": 1, "parentId": "resource.clusters", "route": null},
  "system.apidox": {"id": "system.apidox", "label": "API 接口文档", "order": 5, "parentId": "group.system.identity", "route": null},
  "system.catalog": {"id": "system.catalog", "label": "权限目录", "order": 1, "parentId": "system.access", "route": "#/admin/access/catalog"},
  "system.password": {"id": "system.password", "label": "修改密码", "order": 4, "parentId": "group.system.identity", "route": "#/admin/password"}
};

/** Stable catalog feature keys point to stable page IDs, independently of navigation placement. */
export const permissionPages: Readonly<Record<string, string>> = {
  "rca": "diagnosis.incidents.rca",
  "topology": "diagnosis.incidents.topology",
  "connector": "resource.datasources",
  "policy": "diagnosis.policy",
  "incident": "diagnosis.incidents",
  "finding": "diagnosis.overview",
  "java-runtime": "diagnosis.java-runtime",
  "java-runtime-image-catalog": "diagnosis.java-image-catalog",
  "java-runtime-image-namespace": "diagnosis.java-image-namespace",
  "java-runtime-image-cluster": "diagnosis.java-image-cluster",
  "java-runtime-image-global": "diagnosis.java-image-global",
  "discovery": "diagnosis.overview",
  "evidence": "diagnosis.incidents.evidence",
  "review": "diagnosis.overview",
  "related": "diagnosis.overview",
  "document": "knowledge.search",
  "qa": "knowledge.search",
  "feedback": "knowledge.search",
  "candidate": "knowledge.manage",
  "workflow": "knowledge.manage",
  "governance": "knowledge.manage",
  "source": "knowledge.manage",
  "credential": "knowledge.manage",
  "sync": "knowledge.manage",
  "schedule": "knowledge.manage",
  "environment": "resource.environments",
  "business": "resource.business",
  "cluster": "resource.clusters",
  "ownership": "resource.clusters",
  "account": "system.users",
  "role": "system.access",
  "group": "system.access",
  "binding": "system.access",
  "ldap": "system.ldap",
  "catalog": "system.access",
  "apidox": "system.apidox",
  "audit": "system.audit",
  "retention": "system.audit"
};

export function pageTrail(id: string, registry: PageRegistry = portalPages): PortalPage[] {
  const trail: PortalPage[] = [];
  const seen = new Set<string>();
  let page: PortalPage | undefined = Object.hasOwn(registry, id) ? registry[id] : undefined;
  while (page) {
    if (seen.has(page.id)) return [];
    seen.add(page.id);
    trail.unshift(page);
    if (!page.parentId) return trail;
    page = Object.hasOwn(registry, page.parentId) ? registry[page.parentId] : undefined;
  }
  return [];
}

export function comparePageTrails(a: PortalPage[], b: PortalPage[]): number {
  for (const [index, left] of a.entries()) {
    const right = b[index];
    if (!right) break;
    const difference = left.order - right.order || left.id.localeCompare(right.id);
    if (difference) return difference;
  }
  return a.length - b.length;
}

export function permissionTrail(key: string | undefined, registry: PageRegistry = portalPages): PortalPage[] {
  const id = key && Object.hasOwn(permissionPages, key) ? permissionPages[key] : undefined;
  return id ? pageTrail(id, registry) : [];
}
