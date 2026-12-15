import { createOverviewClient } from "../../api/client.ts";
import { ApiError, type Finding, type Incident, type KubeAIOpsApiClient } from "../../api/generated.ts";
import {
  availableSkills,
  recentTarget,
  shortTitle,
  sameScope,
  skills,
  targetSkill,
  type AgentAnswer,
  type AgentChoice,
  type AgentScope,
  type AssistantAccess,
  type Conversation,
  type Skill,
  type Target,
} from "../../domain/assistant-skills.ts";
import { aggregateDiagnostics } from "../../domain/unified-diagnostics.ts";
import { readWebhookAlerts } from "../integrations/workspace.ts";
import { askKnowledge } from "../wiki/wiki-tools.ts";
import { knowledgeLink, wikiSectionLabel } from "../wiki/governance.ts";
import { renderCorrelationEvidence } from "./correlation.ts";
import { incidentSubview } from "./incident-rca.ts";
import { recentSources, recordDate, type RecentRecord } from "./recent-records.ts";
import { readPages } from "./unified-overview.ts";
import { javaAnswer, platformAnswer } from "./agent-platform.ts";

import { requestJSON } from "./agent-request.ts";
export function failure(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) return "会话已失效，请重新登录。";
    if (error.status === 403) return "当前账号无权使用这一功能或访问所选范围。";
    if (error.status === 404) return "未找到该对象，请重新选择记录。";
    if (error.status === 409) return "诊断记录已更新，请重新查询。";
    if (error.status === 504) return "服务响应超时，请稍后重试。";
  }
  if (error instanceof DOMException && error.name === "TimeoutError") return "查询超时，请稍后重试。";
  return "暂时无法获取结果，请核对服务可用性和授权范围后重试。";
}

async function ask(
  thread: Conversation,
  question: string,
  access: AssistantAccess,
  signal: AbortSignal,
  wikiOnly: boolean,
): Promise<AgentAnswer> {
  const t = thread.target;
  if (!wikiOnly && t?.kind === "finding") {
    if (!access.chat || !t.chat)
      return {
        text: "此记录未开通诊断追问，可查看关联证据或切换到 Chat 查询知识。",
        follow: ["pod", "metrics", "logs"],
      };
    const endpoint = `/api/v1/admin/finding-analysis?${new URLSearchParams({ id: t.id, cluster: t.cluster })}`;
    const { history } = await requestJSON<{ history: { revision: number }[] }>(endpoint, signal);
    const messages = thread.turns
      .filter(
        (prev) => prev.answer.channel === "finding" && prev.target?.id === t.id && prev.target.cluster === t.cluster,
      )
      .slice(-9)
      .flatMap((turn) => [
        { role: "user", text: turn.question },
        { role: "assistant", text: turn.answer.text.slice(0, 2000) },
      ]);
    messages.push({ role: "user", text: question });
    const { reply } = await requestJSON<{ reply: string }>(endpoint, signal, {
      action: "chat",
      revision: history[0]?.revision ?? 0,
      messages,
    });
    return { text: reply, channel: "finding", follow: ["metrics", "logs"] };
  }
  if (!access.wiki) throw new ApiError(403, null);
  const prior = thread.turns.filter((prev) => prev.answer.channel === "wiki").map((turn) => turn.question);
  const data = await askKnowledge(question, prior, signal);
  return {
    text: data.answer,
    channel: "wiki",
    scopeLabel: "已发布的运维知识",
    choices: (data.citations ?? []).map((c) => ({
      label: `${c.title} · v${c.revision}${c.section ? ` · ${wikiSectionLabel(c.section)}` : ""}`,
      href: knowledgeLink(c.knowledgeId, c.revision, c.section),
    })),
  };
}

function list(text: string, choices: AgentChoice[], partial = false): AgentAnswer {
  return {
    text: `${text} · 已获取 ${choices.length} 条${partial ? "（部分来源不可用或结果不完整）" : ""}${choices.length > 10 ? "，显示前 10 条" : ""}`,
    choices: choices.slice(0, 10),
  };
}
async function records(
  client: KubeAIOpsApiClient,
  scope: AgentScope,
  access: AssistantAccess,
  skill: Skill,
  signal: AbortSignal,
): Promise<AgentAnswer> {
  const { cluster, namespace } = scope;
  const summary = skill === "alerts";
  const hosts = access.datasources && !namespace && (summary || skill === "node");
  const alerts = access.datasources && (summary || skill === "alarm");
  const incidents = access.incidents && (summary || ["rca", "topo", "ready"].includes(skill));
  const findings = summary || ["pod", "image", "gw", "metrics", "logs"].includes(skill);
  const query = new URLSearchParams();
  if (cluster) query.set("clusterId", cluster);
  let partial = false;
  const optional = (error: unknown) => {
    if (skill === "node" || signal.aborted || (error instanceof ApiError && error.status === 401)) throw error;
    partial = true;
    return undefined;
  };
  if (skill === "node" && namespace) return { text: "Zabbix 主机告警不属于命名空间。请在范围中仅选择集群。" };
  const [f, i, z, a, w, c] = await Promise.all([
    findings
      ? readPages<Finding>((cursor) =>
          client.listFindings({
            cluster: cluster || "*",
            namespace,
            kind: skill === "pod" ? "Pod" : undefined,
            limit: 100,
            continue: cursor,
          }),
        )
      : undefined,
    incidents
      ? readPages<Incident>((cursor) =>
          client.listIncidents({ clusterId: cluster, namespace, limit: 100, continue: cursor }),
        )
      : undefined,
    hosts ? client.listZabbixProblems().catch(optional) : undefined,
    alerts ? client.listObservabilityAlerts({ clusterId: cluster }).catch(optional) : undefined,
    alerts ? readWebhookAlerts(query, signal).catch(optional) : undefined,
    findings && access.review ? client.listClusters().catch(optional) : undefined,
  ]);
  if (!summary && (i?.coverage === "restricted" || f?.coverage === "restricted")) throw new ApiError(403, null);
  if (!summary && (i?.coverage === "unavailable" || f?.coverage === "unavailable")) throw new ApiError(503, null);
  if (
    z?.truncated ||
    a?.truncated ||
    (f && f.coverage !== "complete") ||
    (i && i.coverage !== "complete") ||
    w?.truncated
  )
    partial = true;
  const scopedProblems = z?.items.flatMap((x) => {
    const selected = x.hosts.filter((h) => !cluster || h.clusterId === cluster);
    return cluster && !selected.length ? [] : [{ ...x, hosts: selected }];
  });
  const now = Date.now();
  const result = aggregateDiagnostics(
    i?.items.filter((x) => sameScope(scope, x.scope.clusterId, x.scope.namespace)) ?? [],
    f?.items.filter((x) => sameScope(scope, x.cluster, x.namespace)) ?? [],
    summary ? "critical" : undefined,
    now,
    7,
    scopedProblems,
    a?.items.filter((x) => sameScope(scope, x.scope.clusterId, x.namespace)),
    w?.items.filter((x) => sameScope(scope, x.scope.clusterId, x.scope.namespace)),
  );
  const match = (r: RecentRecord) => {
    if (summary) return r.time !== undefined && r.time >= now - 3600000 && r.time <= now;
    if (skill === "ready") return r.status === "recovered" || r.status === "closed";
    if (skill === "image") return /imagepull|pull.*image|镜像/i.test(r.title);
    if (skill === "gw") return /5\d\d|5xx|网关|gateway|envoy|upstream/i.test(r.title);
    return true;
  };
  const choices = result.records.filter(match).map((row) => {
    const review =
      row.cluster === "local" ? access.localReview : !!c?.items.some((x) => x.id === row.cluster && x.reviewEnabled);
    const target = recentTarget(row, review);
    if (row.problem && cluster) target.cluster = cluster;
    return {
      label: target.title,
      note: [recentSources[row.source], target.cluster, target.namespace, recordDate(row)].filter(Boolean).join(" · "),
      target,
      skill: summary || skill === "ready" ? targetSkill(target) : skill,
    };
  });
  return list(
    summary
      ? "近 1 小时严重记录"
      : alerts || hosts
        ? "选择告警发起 AI 调查"
        : incidents
          ? "选择故障事件"
          : "选择诊断记录查看证据",
    choices,
    partial,
  );
}

async function findingAnswer(client: KubeAIOpsApiClient, t: Target, skill: Skill): Promise<AgentAnswer> {
  const params = { id: t.id, cluster: t.cluster };
  const item = await client.getFinding(params);
  if (item.cluster !== t.cluster || item.id !== t.id || (t.namespace && item.namespace !== t.namespace))
    throw new ApiError(409, null);
  const bundle = await client.getFindingCorrelation(params).catch((error: unknown) => {
    if (error instanceof ApiError && (error.status === 401 || error.status === 403)) throw error;
    return undefined;
  });
  if (!bundle)
    return {
      text: `${shortTitle(item.problem)}\n关联证据暂不可用，请重试或进入诊断详情。`,
      original: [item.problem, item.details || item.originalDetails].filter(Boolean).join("\n"),
      choices: [
        {
          label: "完整诊断详情",
          href: `#/findings/${encodeURIComponent(t.id)}?${new URLSearchParams({ cluster: t.cluster })}`,
        },
      ],
      follow: ["logs", "metrics"],
    };
  if (
    bundle.findingId !== t.id ||
    bundle.scope.cluster !== t.cluster ||
    (item.namespace && bundle.scope.namespace !== item.namespace)
  )
    throw new ApiError(409, null);
  const source = skill === "metrics" ? "prometheus" : skill === "logs" ? "victorialogs" : undefined;
  const evidence = renderCorrelationEvidence(bundle);
  return {
    original: [item.problem, item.details || item.originalDetails].filter(Boolean).join("\n"),
    text: [
      shortTitle(item.problem),
      [item.resource.kind, item.resource.name].filter(Boolean).join(" / "),
      source
        ? `${source === "prometheus" ? "指标" : "日志"}证据 ${bundle.signals.filter((x) => x.source === source).length} 条`
        : "",
    ]
      .filter(Boolean)
      .join("\n"),
    evidence,
    follow: ["metrics", "logs", "jvm"].filter((k): k is Skill => k !== skill),
    choices: [
      {
        label: "完整诊断详情",
        href: `#/findings/${encodeURIComponent(t.id)}?${new URLSearchParams({ cluster: t.cluster })}`,
      },
    ],
  };
}

async function incidentAnswer(client: KubeAIOpsApiClient, t: Target, skill: Skill): Promise<AgentAnswer> {
  const { incident, actions } = await client.getIncident({ id: t.id });
  if (incident.id !== t.id || !sameScope(t, incident.scope.clusterId, incident.scope.namespace))
    throw new ApiError(409, null);
  const href = incidentSubview(t.id, skill === "topo" ? "topology" : "rca", window.location.hash);
  if (skill === "topo") {
    if (!actions.topology) throw new ApiError(403, null);
    const data = await client.getIncidentTopology({ id: t.id, depth: 1 });
    const names = new Map(data.nodes.map((n) => [n.id, n.name]));
    return {
      text: [
        `${data.nodes.length} 个节点 · ${data.edges.length} 条关联${data.truncated ? "（已截断）" : ""}`,
        ...data.edges
          .slice(0, 10)
          .map((e) => `${names.get(e.source) ?? "节点"} → ${names.get(e.target) ?? "节点"} · ${e.relation}`),
      ].join("\n"),
      choices: [{ label: "打开关联拓扑", href }],
      follow: ["rca"],
    };
  }
  const run = actions.rca?.read ? (await client.listRcaRuns({ id: t.id, limit: 10 })).items[0] : undefined;
  const conclusion = run?.revisions?.at(-1)?.conclusion;
  return {
    text: [
      incident.title,
      incident.description,
      conclusion?.judgment || (run ? `最近分析状态 · ${run.state}` : "暂无可读取的根因分析结论。"),
      conclusion?.gaps,
      conclusion?.next,
    ]
      .filter(Boolean)
      .join("\n"),
    choices: [{ label: "打开事件 RCA 工作区", href }],
    follow: actions.topology ? ["topo"] : [],
  };
}

export async function queryAgent(
  thread: Conversation,
  question: string,
  skill: Skill | "ask" | "unsupported",
  access: AssistantAccess,
  signal: AbortSignal,
): Promise<AgentAnswer> {
  if (skill === "unsupported") return { text: "助手不会执行资源变更。请选择查询技能，或前往对应工作台操作。" };
  const allowed = availableSkills(access, thread.mode);
  const t = thread.target;
  if (t && !sameScope(thread.scope, t.cluster, t.namespace)) throw new ApiError(409, null);
  if (skill === "ask") return ask(thread, question, access, signal, thread.mode === "Chat");
  if (!allowed.includes(skill)) throw new ApiError(403, null);
  const group = skills[skill][0];
  const client = createOverviewClient(signal);
  if (group === 4) return ask(thread, question, access, signal, true);
  if (group === 2) return javaAnswer(client, thread, skill);
  if (group >= 3 || skill === "strategy") return platformAnswer(client, thread.scope, skill, access, signal);
  if (t?.kind === "finding" && ["pod", "metrics", "logs", "gw", "image"].includes(skill))
    return findingAnswer(client, t, skill);
  if (t?.kind === "incident" && (skill === "rca" || skill === "topo")) return incidentAnswer(client, t, skill);
  if (
    t &&
    ((skill === "alarm" && (t.kind === "alertmanager" || t.kind === "webhook")) ||
      (skill === "node" && t.kind === "zabbix"))
  ) {
    if (!t.sourceId) return { text: "该记录缺少来源标识，无法发起调查。请在最近诊断核对原始记录。" };
    const result = await client.investigateHealthAlert({ source: t.kind, sourceId: t.sourceId, id: t.id });
    return {
      text: [
        t.title,
        result.analysis,
        result.appliedSkills?.length ? `已应用技能 · ${result.appliedSkills.join("、")}` : "",
      ]
        .filter(Boolean)
        .join("\n"),
    };
  }
  return records(client, thread.scope, access, skill, signal);
}
