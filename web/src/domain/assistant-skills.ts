import type { RecentRecord } from "../views/diagnosis/recent-records.ts";

export const modules = [
  "诊断分析",
  "监控告警",
  "Arthas 工作台",
  "资源管理",
  "运维知识库",
  "更多模块",
  "AI 服务",
  "系统管理",
] as const;
export interface AssistantAccess {
  wiki: boolean;
  incidents: boolean;
  java: boolean;
  javaAudit: boolean;
  clusters: boolean;
  datasources: boolean;
  policies: boolean;
  admin: boolean;
  audit: boolean;
  catalog: boolean;
}
export type Target = {
  kind: RecentRecord["source"] | "java";
  id: string;
  cluster: string;
  namespace?: string;
  title: string;
  sourceId?: string;
  podUid?: string;
  container?: string;
};
export interface AgentScope {
  cluster?: string;
  namespace?: string;
}
export interface AgentChoice {
  label: string;
  note?: string;
  href?: string;
  target?: Target;
  skill?: Skill;
}
export function shortTitle(s: string) {
  const first = s.trim().split(/[\r\n]/)[0] ?? "";
  return first.length > 68 ? `${first.slice(0, 67)}…` : first;
}
export interface AgentAnswer {
  original?: string;
  text: string;
  choices?: AgentChoice[];
  evidence?: string;
  follow?: Skill[];
  channel?: "wiki";
  scopeLabel?: string;
}
export interface Turn {
  question: string;
  skill: Skill;
  answer: AgentAnswer;
  target?: Target;
}
export interface Conversation {
  scope: AgentScope;
  target?: Target;
  turns: Turn[];
  mode: "Agent" | "Chat";
}

// Keep the shortcuts distinct from the independently reviewed Holmes AI skill registry.
export const skills = {
  pod: [0, "Pod 异常诊断", "查看 Pod 异常与关联证据"],
  alerts: [0, "严重问题汇总", "汇总近 1 小时的严重问题"],
  gw: [0, "网关异常分析", "排查网关 5xx 错误"],
  rca: [0, "故障根因分析", "查看故障事件及最近的根因分析"],
  image: [0, "镜像拉取诊断", "查看镜像拉取失败的诊断记录"],
  ready: [0, "恢复核验", "查看已恢复的故障事件"],
  topo: [0, "关联拓扑", "查看故障关联拓扑"],
  strategy: [0, "诊断策略", "查看当前范围内的诊断策略"],
  alarm: [1, "告警深度调查", "查看 Alertmanager 告警并选择调查对象"],
  metrics: [1, "指标分析", "查看 Prometheus 指标证据"],
  logs: [1, "日志检索", "查看 VictoriaLogs 日志证据"],
  node: [1, "主机监控", "查看 Zabbix 主机告警"],
  instances: [2, "JVM 实例", "查找当前范围内的 JVM 实例"],
  jvm: [2, "JVM 快照", "查看已有 JVM 基础信息快照"],
  threads: [2, "线程分析", "查看 JVM 线程快照"],
  policy: [2, "运行策略", "检查 Arthas 运行策略"],
  rules: [2, "识别规则", "查看 JVM 实例识别规则"],
  tasks: [2, "诊断任务", "查看 JVM 诊断任务"],
  jlog: [2, "JVM 操作记录", "查看 JVM 操作记录"],
  resources: [3, "集群管理", "查看已授权的集群和状态"],
  owner: [3, "命名空间归属", "查询命名空间的业务归属"],
  data: [3, "数据源管理", "查看诊断数据源及健康状态"],
  kb: [4, "知识检索", "网关 5xx 如何定位？"],
  oom: [4, "内存排障手册", "如何区分容器 OOM 和 JVM 堆溢出？"],
  replica: [4, "副本排查手册", "服务副本不可用先看什么？"],
  holmes: [6, "AI 服务配置", "检查 Holmes 服务与范围绑定"],
  mcp: [6, "MCP 连接", "检查 MCP 客户端与服务端"],
  skills: [6, "AI 技能", "查看平台 AI 技能及状态"],
  audit: [7, "操作审计", "查询最近的平台操作记录"],
  access: [7, "权限管理", "查看当前账号可用的模块权限"],
  identity: [7, "用户与认证", "检查 LDAP 认证配置状态"],
} as const;
export type Skill = keyof typeof skills;
const ids = Object.keys(skills) as Skill[];
export function availableSkills(a: AssistantAccess, mode: Conversation["mode"]): Skill[] {
  return ids.filter((k) => {
    const group = skills[k][0];
    if (group === 4) return a.wiki;
    if (mode === "Chat") return false;
    if (group === 6 || k === "identity") return a.admin;
    if (group === 2) return a.java && (k !== "rules" || a.admin) && (k !== "jlog" || a.javaAudit);
    if (["rca", "ready", "topo", "pod", "image", "gw", "metrics", "logs"].includes(k)) return a.incidents;
    if (k === "alerts") return a.incidents || a.datasources;
    if (k === "owner") return a.clusters;
    if (k === "audit") return a.audit;
    if (k === "access") return a.catalog;
    if (k === "strategy") return a.policies;
    if (k === "data" || k === "alarm" || k === "node") return a.datasources;
    return true;
  });
}
export function matchesIncidentSkill(skill: Skill, kind: string, title: string) {
  if (skill === "pod") return kind.toLowerCase() === "pod" || /\bpod\b|容器|频繁重启|crashloop/i.test(title);
  if (skill === "image") return /imagepull|pull.*image|镜像/i.test(title);
  if (skill === "gw") return /gateway|ingress|httproute/i.test(kind) || /5\d\d|5xx|网关|gateway|envoy|upstream/i.test(title);
  return true;
}

export function recentTarget(row: RecentRecord): Target {
  return {
    kind: row.source,
    id: row.id,
    cluster: row.cluster,
    title: shortTitle(row.title),
    namespace: row.namespace ?? row.alert?.namespace ?? row.webhook?.scope.namespace,
    sourceId: row.problem?.sourceId ?? row.alert?.sourceId ?? row.webhook?.sourceId,
  };
}
export function targetSkill(target: Target): Skill {
  switch (target.kind) {
    case "incident":
      return "rca";
    case "java":
      return "jvm";
    case "zabbix":
      return "node";
    default:
      return "alarm";
  }
}
export function sameScope(scope: AgentScope, cluster: string, namespace?: string) {
  return (!scope.cluster || scope.cluster === cluster) && (!scope.namespace || scope.namespace === namespace);
}
export function routeQuestion(q: string, thread: Conversation, selected?: Skill): Skill | "ask" | "unsupported" {
  if (thread.mode === "Chat") return "ask";
  if (/删除|修改|重启一下|执行命令|帮我重启|扩容到|清空|授权给|回滚|启动会话/.test(q)) return "unsupported";
  if (selected) return selected;
  const exact = ids.find((id) => skills[id][2] === q || skills[id][1] === q);
  if (exact) return exact;
  if (/知识库|手册|如何|怎么|怎样/.test(q) && !thread.target) return "ask";
  const patterns: [RegExp, Skill][] = [
    [/日志|victorialogs/i, "logs"],
    [/指标|prometheus|CPU/i, "metrics"],
    [/拓扑/, "topo"],
    [/审计/, "audit"],
    [/运行策略/, "policy"],
    [/识别规则/, "rules"],
    [/线程/, "threads"],
    [/JVM.*实例/i, "instances"],
    [/JVM|GC|堆内存/i, "jvm"],
    [/arthas/i, "instances"],
    [/zabbix|主机告警/i, "node"],
    [/告警|alertmanager/i, "alarm"],
    [/严重问题/, "alerts"],
    [/故障事件|根因分析/, "rca"],
    [/数据源/, "data"],
    [/命名空间归属/, "owner"],
    [/集群状态/, "resources"],
    [/MCP/i, "mcp"],
    [/holmes/i, "holmes"],
  ];
  const match = patterns.find(([re]) => re.test(q));
  if (match) return match[1];
  if (/5xx|网关错误/i.test(q)) return "gw";
  if (/镜像拉取|ImagePullBackOff/i.test(q)) return "image";
  if (/Pod|频繁重启/i.test(q)) return "pod";
  if (thread.target) return targetSkill(thread.target);
  return "ask";
}
