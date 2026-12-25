import { createOverviewClient } from "../../api/client.ts";
import { ApiError, type Incident, type IncidentEvidence, type KubeAIOpsApiClient } from "../../api/generated.ts";
import {
  availableSkills,
  matchesIncidentSkill,
  recentTarget,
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
import { incidentSubview } from "./incident-rca.ts";
import { recentSources, recordDate, type RecentRecord } from "./recent-records.ts";
import { readPages } from "./unified-overview.ts";
import { javaAnswer, platformAnswer } from "./agent-platform.ts";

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
  _wikiOnly: boolean,
): Promise<AgentAnswer> {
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
  const incidents = access.incidents && (summary || ["pod","image","gw","metrics","logs","rca","topo","ready"].includes(skill));
  const query = new URLSearchParams();
  if (cluster) query.set("clusterId", cluster);
  let partial = false;
  const optional = (error: unknown) => {
    if (skill === "node" || signal.aborted || (error instanceof ApiError && error.status === 401)) throw error;
    partial = true;
    return undefined;
  };
  if (skill === "node" && namespace) return { text: "Zabbix 主机告警不属于命名空间。请在范围中仅选择集群。" };
  const [i, z, a, w] = await Promise.all([
    incidents
      ? readPages<Incident>((cursor) =>
          client.listIncidents({ clusterId: cluster, namespace, limit: 100, continue: cursor }),
        )
      : undefined,
    hosts ? client.listZabbixProblems().catch(optional) : undefined,
    alerts ? client.listObservabilityAlerts({ clusterId: cluster }).catch(optional) : undefined,
    alerts ? readWebhookAlerts(query, signal).catch(optional) : undefined,
  ]);
  if (!summary && (i?.coverage === "restricted")) throw new ApiError(403, null);
  if (!summary && (i?.coverage === "unavailable")) throw new ApiError(503, null);
  if (
    z?.truncated ||
    a?.truncated ||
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
    summary ? "critical" : undefined,
    now,
    7,
    scopedProblems,
    a?.items.filter((x) => sameScope(scope, x.scope.clusterId, x.namespace)),
    w?.items.filter((x) => sameScope(scope, x.scope.clusterId, x.scope.namespace)),
  );
  const kinds = new Map(i?.items.map((item) => [item.id, item.resource?.kind ?? ""]));
  const match = (r: RecentRecord) => {
    if (summary) return r.time !== undefined && r.time >= now - 3600000 && r.time <= now;
    if (skill === "ready") return r.status === "recovered" || r.status === "closed";
    return matchesIncidentSkill(skill, kinds.get(r.id) ?? "", r.title);
  };
  const choices = result.records.filter(match).map((row) => {
    const target = recentTarget(row);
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
  // The list is intentionally redacted. Detail revalidates evidence membership.
  const task = run?.state === "succeeded" ? await client.getRcaRun({id:t.id,runId:run.id}) : undefined;
  const conclusion = task?.revisions[0]?.conclusion;
  const comparison = conclusion?.comparison;
  return {
    text: [
      incident.title,
      incident.description,
      conclusion?.judgment || (run ? `最近分析状态 · ${run.state}` : "暂无可读取的根因分析结论。"),
      ...(comparison?.decision?.branches.map(b=>`${b.rule.title} · ${b.matched.length?`命中 ${b.matched.length} 条，${b.rule.next}`:b.below.length?"未达阈值":"缺少匹配证据"}`)??[]),
      ...(comparison?.candidates.map(c => `${c.id} · ${c.title} · 证据支持度 ${c.score.total}/80${comparison.review?.candidateId === c.id ? " · 已采纳" : ""}`) ?? []),
      comparison?.receipt ? ({verified:"人工验证通过",unknown:"待验证",failed:"验证失败，需重新调查",rolled_back:"已回退，需重新调查"})[comparison.receipt.outcome] :
        comparison?.review ? ({confirm:"已确认，待回填",return:"已退回补证",inconclusive:"未确认根因"})[comparison.review.decision] :
        comparison ? "候选待人工评审" : undefined,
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
  if (t?.kind === "incident" && ["pod", "metrics", "logs", "gw", "image"].includes(skill)) {
    const { incident } = await client.getIncident({ id: t.id });
    if (incident.id !== t.id || !sameScope(t, incident.scope.clusterId, incident.scope.namespace)) throw new ApiError(409, null);
    const page = await readPages<IncidentEvidence>((cursor) =>
      client.listIncidentEvidence({ id: t.id, limit: 50, continue: cursor }),
    );
    if (page.coverage === "restricted") throw new ApiError(403, null);
    if (page.coverage === "unavailable") throw new ApiError(503, null);
    const source = skill === "metrics" ? "prometheus" : skill === "logs" ? "victorialogs" : undefined;
    const items = page.items.filter((item) => !source || item.source === source);
    const lines = items.slice(0, 50).map((item) => [item.source, item.kind, item.state, item.summary].filter(Boolean).join(" · "));
    if (page.coverage !== "complete" || items.length > lines.length) lines.push("证据未完整展示，请在故障事件中核对。");
    return { text: lines.join("\n") || "当前事件未采集对应证据，请先在故障事件中采集。", follow: ["rca", "topo"] };
  }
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
      choices: t.kind === "zabbix" ? [] : [{label:"在告警中心核对并发起事件 RCA",href:`#/diagnostics/alerts?${new URLSearchParams({alertId:t.id,sourceId:t.sourceId,source:t.kind})}`}],
    };
  }
  return records(client, thread.scope, access, skill, signal);
}
