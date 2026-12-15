import { ApiError, type KubeAIOpsApiClient } from "../../api/generated.ts";
import {
  sameScope,
  type AgentAnswer,
  type AgentChoice,
  type AgentScope,
  type AssistantAccess,
  type Conversation,
  type Skill,
} from "../../domain/assistant-skills.ts";
import { javaRuntimePaths, javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { aiServicesEndpoint } from "../ai/workspace.ts";
import { auditQuery, type AuditPage } from "../permissions/audit-data.ts";
import { metricLabels, javaSessionLabels } from "./java-runtime-sessions.ts";
import { requestJSON } from "./agent-request.ts";

function panel(title: string, lines: string[], href: string, scopeLabel?: string): AgentAnswer {
  return {
    text: [
      title,
      ...lines.slice(0, 10),
      lines.length > 10 ? "仅展示前 10 条" : lines.length ? "" : "当前可见结果为空。",
    ]
      .filter(Boolean)
      .join("\n"),
    choices: [{ label: "打开对应页面", href }],
    scopeLabel,
  };
}
const state = (v: boolean) => (v ? "已启用" : "未启用");
export async function platformAnswer(
  client: KubeAIOpsApiClient,
  scope: AgentScope,
  key: Skill,
  access: AssistantAccess,
  signal: AbortSignal,
): Promise<AgentAnswer> {
  const { cluster, namespace } = scope;
  const global = "平台级查询 · 按账号权限";
  const get = <T>(path: string) => requestJSON<T>(`/api/v1/admin/${path}`, signal);
  switch (key) {
    case "resources": {
      const { items } = await client.listClusters();
      const rows = items.filter((c) => !cluster || c.id === cluster);
      return {
        text: `可见集群 · ${rows.length} 个`,
        choices: rows.slice(0, 12).map((c) => ({
          label: c.name,
          note: [c.id, c.environment, c.business, c.status].filter(Boolean).join(" · "),
          href: `#/diagnostics?clusterId=${encodeURIComponent(c.id)}`,
        })),
        scopeLabel: "集群级查询",
      };
    }
    case "owner": {
      if (!cluster) return { text: "请先选择集群。" };
      const [owners, biz] = await Promise.all([
        get<{ assigned: Record<string, string[]>; namespaces: { name: string }[]; dedicatedBusinessId?: string }>(
          `namespace-business?cluster=${encodeURIComponent(cluster)}`,
        ),
        get<{ id: string; name: string }[]>("business-lines"),
      ]);
      return panel(
        "命名空间归属",
        owners.namespaces
          .filter((n) => !namespace || n.name === namespace)
          .map(({ name }) => {
            const ids = owners.dedicatedBusinessId ? [owners.dedicatedBusinessId] : (owners.assigned[name] ?? []);
            return `${name} · ${ids.map((id) => biz.find((b) => b.id === id)?.name ?? id).join("、") || "未绑定"}`;
          }),
        "#/resources/clusters",
      );
    }
    case "strategy":
    case "data": {
      const policy = key === "strategy";
      const page = policy
        ? await client.listDiagnosticPolicies({ limit: 100 })
        : await client.listDiagnosticDatasources({ limit: 100 });
      const lines = page.items
        .filter((x) => sameScope(scope, x.scope.clusterId, x.scope.namespace))
        .map((x) => [x.name, state(x.enabled), "health" in x ? x.health : x.source].join(" · "));
      return panel(
        policy ? "诊断策略（按首批记录筛选）" : "诊断数据源（按首批记录筛选）",
        lines,
        policy ? "#/diagnostics/policies" : "#/resources/datasources",
      );
    }
    case "holmes": {
      const result = await requestJSON<{
        status: string;
        pilot?: { status: string };
        models: { source: string; clusterId?: string; namespace?: string }[];
      }>(aiServicesEndpoint, signal);
      const rows = result.models.filter(
        (m) =>
          (!cluster || !m.clusterId || m.clusterId === cluster) &&
          (!namespace || !m.namespace || m.namespace === namespace),
      );
      return panel(
        "Holmes 服务与可见绑定",
        [
          `配置 · ${result.status}　服务 · ${result.pilot?.status ?? "未探测"}`,
          ...rows.map((m) => [m.source, m.clusterId || "跨集群", m.namespace].filter(Boolean).join(" / ")),
        ],
        "#/ai",
      );
    }
    case "mcp": {
      const [c, s] = await Promise.all([
        get<{ items: { data: { name: string; provider: string } }[] }>("ai-connectors"),
        get<{ enabled: boolean; tools: unknown[] }>("mcp-server"),
      ]);
      return {
        text: [
          `服务端 · ${state(s.enabled)} · ${s.tools?.length ?? 0} 个工具`,
          `客户端连接 · ${c.items.length} 条配置`,
          ...c.items.slice(0, 8).map((x) => `${x.data.name} · ${x.data.provider}`),
        ].join("\n"),
        choices: [
          { label: "MCP 客户端", href: "#/ai/mcp/client" },
          { label: "MCP 服务端", href: "#/ai/mcp/server" },
        ],
        scopeLabel: global,
      };
    }
    case "skills": {
      const { skills } = await get<{ skills: { data: { name: string; status: string } }[] }>("ai-skills");
      return panel(
        "AI 技能",
        skills.map((x) => `${x.data.name} · ${x.data.status}`),
        "#/ai/skills",
        global,
      );
    }
    case "audit": {
      const page = await get<AuditPage>(`operations${auditQuery({ page: 1, limit: 10 })}`);
      return panel(
        "最近操作记录",
        page.items.map((r) =>
          [
            new Date(r.at < 1e12 ? r.at * 1000 : r.at).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }),
            r.actor,
            r.action,
            r.result,
          ].join(" · "),
        ),
        "#/admin/operations",
        global,
      );
    }
    case "access": {
      const pairs: [boolean, string][] = [
        [access.wiki, "知识问答"],
        [access.incidents, "故障事件"],
        [access.java, "JVM 实例"],
        [access.javaAudit, "JVM 操作记录"],
        [access.audit, "操作审计"],
        [access.admin, "系统管理"],
        [access.catalog, "权限目录"],
      ];
      return panel(
        "当前账号已开放的模块（具体对象以授权范围为准）",
        pairs.filter((x) => x[0]).map((x) => x[1]),
        "#/admin/access/catalog",
        global,
      );
    }
    case "identity": {
      const config = await get<{ url?: string; issue?: string }>("ldap");
      return panel(
        "LDAP 认证",
        [config.issue ? "当前配置不可用" : config.url ? "已配置" : "尚未配置"],
        "#/admin/ldap",
        global,
      );
    }
    default:
      throw new ApiError(403, null);
  }
}

export async function javaAnswer(client: KubeAIOpsApiClient, thread: Conversation, key: Skill): Promise<AgentAnswer> {
  const { cluster, namespace } = thread.scope;
  if (!cluster || !namespace) return { text: "请先选择已授权的集群与命名空间。" };
  const scope = { cluster, namespace };
  const suffix = `?${new URLSearchParams(scope)}`;
  const allowed = await client.listJavaRuntimeNamespaces({ cluster, purpose: key === "jlog" ? "audit" : undefined });
  if (!allowed.items.some((n) => n.name === namespace)) throw new ApiError(403, null);
  if (key === "policy") {
    const { policy, executorState, investigationBound } = await client.getJavaRuntimePolicy(scope);
    return panel(
      "运行策略",
      [
        state(policy.enabled),
        `执行器 · ${executorState ?? "未配置"}`,
        `默认时长 · ${policy.defaultTTLMinutes} 分钟`,
        `证据调查 · ${investigationBound ? "已绑定" : "未绑定"}`,
      ],
      javaRuntimePaths.policy + suffix,
    );
  }
  if (key === "rules") {
    const result = await client.getJavaDiscoveryRules(scope);
    return panel(
      `识别规则 · v${result.version}`,
      result.config.rules.map((r) => `${r.name} · ${state(r.enabled)}`),
      javaRuntimePaths.rules + suffix,
    );
  }
  if (key === "jlog") {
    const { items } = await client.listJavaRuntimeOperations(scope);
    return panel(
      "JVM 操作记录",
      items
        .filter((r) => sameScope(scope, r.cluster, r.namespace))
        .map((r) => [r.actor, r.action, r.pod, r.result].join(" · ")),
      javaRuntimePaths.operations + suffix,
    );
  }
  const t = thread.target;
  if (t?.kind === "java" && ["jvm", "threads"].includes(key)) {
    const { items } = await client.listJavaRuntimeEvidence({ id: t.id });
    const rows = items.filter(
      (x) =>
        x.sessionId === t.id &&
        sameScope(scope, x.source.cluster, x.source.namespace) &&
        x.source.podUid === t.podUid &&
        x.source.container === t.container &&
        Date.parse(x.expiresAt) > Date.now(),
    );
    const lines = rows.map((x) => {
      const metrics = Object.entries(x.metrics).filter(([k]) => key !== "threads" || /thread/i.test(k));
      return [
        new Date(x.collectedAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }),
        ...metrics.map(([k, v]) => `${Object.hasOwn(metricLabels, k) ? metricLabels[k] : k} · ${v}`),
      ].join("\n");
    });
    return {
      text: [
        t.title,
        rows.length ? "已保存的 JVM 快照" : "当前任务暂无有效快照。",
        ...lines.slice(0, 3),
        key === "threads" ? "线程栈需在工作台按权限采集。" : "",
      ]
        .filter(Boolean)
        .join("\n"),
      choices: [
        { label: "进入会话工作台", href: javaWorkbenchLink(t.id, key === "threads" ? "thread.top" : "jvm.info") },
      ],
      follow: ["jvm", "threads", "tasks"],
    };
  }
  const sessions = async () =>
    (await client.listJavaRuntimeSessions({ limit: 100 })).items.filter((x) =>
      sameScope(scope, x.target.cluster, x.target.namespace),
    );
  const choice = (task: Awaited<ReturnType<typeof sessions>>[number]): AgentChoice => {
    const { id, target, state, createdAt } = task;
    const title = `${target.pod} / ${target.container}`;
    return {
      label: title,
      note: `${javaSessionLabels[state]} · ${createdAt} · 查看快照`,
      target: { kind: "java", id, ...scope, title, podUid: target.podUid, container: target.container },
      skill: key === "threads" ? "threads" : "jvm",
    };
  };
  if (key === "instances") {
    const data = await client.listJavaRuntimeInstances({ ...scope, limit: 50 });
    const tasks = data.sessionRead ? await sessions() : [];
    const choices = data.items
      .filter((x) => sameScope(scope, x.cluster, x.namespace))
      .slice(0, 12)
      .map((x) => {
        const task = tasks.find(
          (s) =>
            s.target.podUid === x.podUid &&
            s.target.container === x.container &&
            s.target.containerId === x.containerId,
        );
        if (task) return choice(task);
        return {
          label: `${x.pod} / ${x.container}`,
          note: `${x.ready ? "就绪" : "未就绪"} · 重启 ${x.restartCount} 次 · 打开实例列表`,
          href: javaRuntimePaths.instances + suffix,
        };
      });
    return { text: `当前范围的 JVM 实例 · 展示 ${choices.length} 条`, choices, follow: ["tasks", "policy"] };
  }
  const tasks = await sessions();
  return {
    text: tasks.length ? "从最近任务中选择会话查看已有快照。" : "最近 100 个可见任务中暂无此范围的会话。",
    choices: tasks.slice(0, 10).map(choice),
    follow: ["instances", "policy"],
  };
}
