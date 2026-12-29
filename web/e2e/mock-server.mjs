import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { extname, posix } from "node:path";

const port = Number(process.env.PORT ?? "4173");
const root = new URL("../dist/", import.meta.url);
const nginxConfig = await readFile(new URL("../../config/web/nginx.conf", import.meta.url), "utf8");
const contentSecurityPolicy = nginxConfig.match(/add_header Content-Security-Policy "([^"]+)"/)?.[1];
if (!contentSecurityPolicy) throw new Error("Missing Portal Content-Security-Policy");

const longRegistryURL = `https://registry.example.com/v2/library/${"registry-path".repeat(28)}/manifests/1.36?ns=docker.io`;

let aiConnection;
const modelRegistry = {version: 0, defaultId: "", items: []};
let aiBinding;
const timeoutDefaults = {syncSeconds:45,rcaModelSeconds:120,rcaTaskSeconds:150,rcaLeaseSeconds:180,slotWaitSeconds:10,concurrency:4};
let timeoutPolicy = {version:0,config:{...timeoutDefaults},defaults:timeoutDefaults};
const mockMCP = { endpoint: "/api/v1/mcp", version: 0, enabled: false, tools: [], catalogue: [{name:"get_incident_summary",description:"查询故障摘要"},{name:"investigate_alert",description:"发起调查"}], grants: [] };
const mockMCPConnections = [];
const fixtureMCPClient = {id:"grafana-mcp",version:1,data:{name:"Grafana MCP",provider:"Grafana",target:"grafana",environmentId:"production",businessId:"ops",runtime:"holmes-pilot",tools:["list_dashboards"]}};

let aiBindingDiscoveryAttempts = 0;
let aiSkills = [];

const _observationRequests = 0;
let knowledgeCandidate;
let savedInterfaceGrants;
let administratorGroupSaved = false;
let sessionLifetimeMinutes = 30;

const findings = [
  {
    id: "finding-critical",
    cluster: "local",
    namespace: "default",
    severity: "critical",
    resource: { apiVersion: "v1", kind: "Pod", namespace: "default", name: "api-0" },
    problem: `CrashLoopBackOff detected
Back-off pulling image "busybox:1.36": 403 Forbidden
镜像请求地址：${longRegistryURL}`,
    details: `Container restart backoff is increasing. <img id="sanitizer-xss-probe" src=x onerror="globalThis.__kubeAiopsXss=1"> javascript:alert(1)\n\n镜像地址：${longRegistryURL}`,
    source: "k8sgpt",
    createdAt: "2026-09-02T03:00:00Z"
  },
  {
    id: "finding-warning",
    cluster: "local",
    namespace: "payments",
    severity: "warning",
    resource: { apiVersion: "apps/v1", kind: "Deployment", namespace: "payments", name: "worker" },
    problem: "Replica availability degraded",
    details: "Available replicas are below desired replicas.",
    source: "k8sgpt",
    createdAt: "2026-09-02T03:05:00Z"
  },
  {
    id: "finding-warning",
    cluster: "test-k8s",
    namespace: "sandbox",
    severity: "info",
    resource: { apiVersion: "v1", kind: "Pod", namespace: "sandbox", name: "fixture" },
    problem: "测试集群容量建议",
    details: "测试环境容器资源建议",
    source: "k8sgpt",
    createdAt: "2026-09-02T03:05:00Z"
  }
];
const clusters = [
  { id: "local", name: "local", status: "ready", environment: "研发", business: "平台", group: "研发集群" },
  { id: "test-k8s", name: "测试实例", status: "ready", environment: "测试", business: "平台", group: "测试集群" },
];

const _warningEvidenceRequests = 0;
let authenticationRequired = false;
let authenticated = false;
const ldapReaderId = "ldap:cn=reader,ou=安全组,ou=公共支撑部,ou=研发管理中心,ou=platform-engineering," + "ou=regional-infrastructure,dc=example,dc=internal";
let adminSession = false;
let incidentMode = false;
let wikiRunsOnly = false;
let incidentPaginationMode = false;
let incidentFixture;
let rcaFixture;
let noticeAcknowledged = false;
let datasourceFixture;
let zabbixSourceFixture, hostRun;
const problemTime = new Date().toISOString();
let observabilityFixture;
let observabilityUnavailable = false;
let policyFixture;
let fixtureSuperAdministrator = true;
let fixtureAccountDeleted = false;
const assignmentRoleIds = ["diagnosis-reader", "namespace-auditor", "system-admin"];
let fixtureReaderRoles = ["guest-readonly"];
let auditRetention = { low: 3, medium: 5, high: 7 };
let auditSaves = 0;
const auditAt = Date.parse("2026-11-18T07:43:19Z") / 1000;
const auditFixture = [
  { id: 76, at: auditAt, actor: "local:admin", action: "创建账号", risk: "高", target: "local:guest", result: "成功", reason: "", batch: "" },
  { id: 75, at: auditAt - 1, actor: "local:admin", action: "批量加入用户组", risk: "中", target: "批量操作", result: "部分成功", reason: "", batch: "batch-fixture" },
  { id: 74, at: auditAt - 2, actor: "local:admin", action: "批量加入用户组", risk: "中", target: "ldap:alice", result: "成功", reason: "", batch: "batch-fixture" },
  ...Array.from({ length: 19 }, (_, index) => ({ id: 73 - index, at: auditAt - 3 - index, actor: "local:admin",
    action: "批量加入用户组", risk: "中", target: `ldap:member-${index}`, result: "成功", reason: "", batch: "batch-fixture" })),
  { id: 54, at: auditAt - 22, actor: "local:admin", action: "批量加入用户组", risk: "中", target: "ldap:bob", result: "失败", reason: "账号已停用", batch: "batch-fixture" },
  ...Array.from({ length: 53 }, (_, index) => ({ id: 53 - index, at: auditAt - 23 - index, actor: "local:admin",
    action: "维护资源目录", risk: "低", target: `environment-${index}`, result: "成功", reason: "", batch: "" })),
];
let role;

let localConnectionDeleted = false;
let localCheckedAt = 0;
let catalogMode = "normal";
const catalogs = {
  environments: [{ id: "development", name: "研发" }],
  "business-lines": [{ id: "yunfan", name: "云帆" }, { id: "platform", name: "平台" }],
};

const policyVersions = [];
let javaConsolePolicy = { blacklist: [], whitelist: [], revision: 0 };
let javaHeapPath = { path: "/tmp/dump.hprof", revision: 0 };
let javaHeap;
let javaRuntimeMode = "";
let javaTTLRevision = 0;
let javaTTLRules = [];
let javaSessionPosts = 0;
let javaEvidenceCollected = false;
const javaImageCatalog = [];
const javaImageHistory = [];
const javaTarget = { cluster: "local", namespace: "default", pod: "orders-java-0", podUid: "java-pod-a",
  container: "app", containerId: "containerd://ordersfixture" };
const javaSessionID = "a".repeat(32);
const mockJavaSession = {
  id: javaSessionID, target: javaTarget, state: "ACTIVE",
  createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(),
  expiresAt: new Date(Date.now() + 900_000).toISOString(),
};
const mockJavaHistory = Array.from({ length: 11 }, (_, index) => ({
  ...mockJavaSession, id: (index + 1).toString(16).padStart(32, "0"),
  target: { ...javaTarget, pod: `previous-java-${index}` }, state: index === 10 ? "FAILED" : "STOPPED",
  errorCode: index === 10 ? "ARTHAS_ATTACH_FAILED" : undefined,
}));

let javaRuleVersion = 0;
let javaRuleConfig = { rules: [
  { name: "应用语言标签", enabled: true, any: false, conditions: [{ field: "label", operator: "equals", key: "language_type", values: ["java"] }] },
  { name: "Java 镜像特征", enabled: true, any: false, conditions: [{ field: "image", operator: "contains", values: ["openjdk"] }] },
] };
const javaPolicy = { revision: 0, enabled: true, defaultTTLMinutes: 15, maxActive: 16 };
const executorConfig = { revision: 0, enabled: false, mode: "inherit" };
const executorChanges = [];
async function javaRuntime(request, response, url) {
  const path = url.pathname.slice("/api/v1/diagnostics/java/".length);
  if (path === "alerts/runtime-fixture/orders-alert/suggestion" && request.method === "GET") {
    return json(response, 200, { target: javaTarget, canCreate: javaRuntimeMode === "write" });
  }
  if (path.startsWith("discovery-rules")) {
    if (request.method === "GET") return json(response, 200, { version: javaRuleVersion, scopeVersion: javaRuleVersion, inherited: false, config: javaRuleConfig });
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    if (path.endsWith("/preview")) return json(response,200,{scannedPods:1,truncated:false,items:[{
      pod: "java-pod-a", container: "orders", current: { status:"candidate", rule:javaRuleConfig.rules[0].name },
      draft:{status:"candidate",rule:input.config.rules[0].name},
    }]});
    if (input.version !== javaRuleVersion) return json(response,409,{});
    javaRuleConfig = input.config;
    javaRuleVersion += 1;
    return json(response,200,{version:javaRuleVersion});
  }
  if (path === "executor") {
    if (javaRuntimeMode === "readonly") return json(response, 403, {});
    if (request.method === "GET") return json(response, 200, { config: executorConfig, history: executorChanges,
      state: executorConfig.enabled ? "verified" : executorConfig.revision ? "disabled" : "unconfigured" });
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const { revision, action, token, mode } = JSON.parse(Buffer.concat(chunks).toString());
    if (revision !== executorConfig.revision || (action !== "disable" && mode !== "inherit" && token !== "fixture-executor")) return json(response, 409, {});
    const subject = "system:serviceaccount:diagnostics:runtime";
    if (action !== "test") {
      const at = Math.floor(Date.now() / 1000);
      Object.assign(executorConfig, { revision: revision + 1, enabled: action === "enable", verifiedAt: at, subject, mode: mode ?? executorConfig.mode });
      executorChanges.unshift({ revision: revision + 1, action, at, actor: "local:admin" });
    }
    return json(response, 200, { subject });
  }
  if (path === "session-ttl") {
    if (javaRuntimeMode === "readonly") return json(response, 403, {});
    if (request.method === "POST") {
      const { rule, remove } = await readIncidentBody(request);
      const key = ({ level, cluster, environment, namespace, application }) => [level, cluster, environment, namespace, application].join("/");
      const existing = javaTTLRules.find(item => key(item) === key(rule));
      if ((existing?.revision ?? 0) !== rule.revision) return json(response, 409, {});
      javaTTLRules = javaTTLRules.filter(item => key(item) !== key(rule));
      if (!remove) javaTTLRules.push({ ...rule, revision: ++javaTTLRevision });
    }
    return json(response, 200, { items: javaTTLRules, environments: [{ id: "development", name: "研发" }] });
  }
  if (path === "session-ttl/preview") {
    const fallback = { level: "default", minutes: 15, revision: 0 };
    const cluster = javaTTLRules.find(rule => rule.level === "cluster" && rule.cluster === url.searchParams.get("cluster"));
    const app = javaTTLRules.find(rule => rule.level === "application" &&
      rule.cluster === url.searchParams.get("cluster") && rule.namespace === url.searchParams.get("namespace") &&
      rule.application === url.searchParams.get("application"));
    const environment = javaTTLRules.find(rule => rule.level === "environment" && rule.environment === "development");
    const global = javaTTLRules.find(rule => rule.level === "global");
    const matches = [app, cluster, environment, global, fallback].filter(Boolean);
    return json(response, 200, { environment: "development", effective: matches[0], matches });
  }
  if (path === "runtime-policy") {
    if (request.method === "POST") {
      if (javaRuntimeMode === "readonly") return json(response, 403, {});
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const policy = JSON.parse(Buffer.concat(chunks).toString());
      if (policy.revision !== javaPolicy.revision) return json(response, 409, {});
      Object.assign(javaPolicy, policy, { revision: javaPolicy.revision + 1 });
      return response.writeHead(204).end();
    }
    return json(response, 200, { policy: javaPolicy, canEdit: javaRuntimeMode !== "readonly",
      discoveryConfigured: true, executorConfigured: true, canConfigureExecutor: javaRuntimeMode !== "readonly",
      executorState: executorConfig.enabled ? "verified" : "unconfigured", executor: executorConfig,
      changes: executorChanges.map(change => ({ ...change, action: `executor:${change.action}`, scope: "local/default" })),
      executionReason: !javaPolicy.enabled ? "EXECUTION_POLICY_DISABLED" : javaRuntimeMode === "blocked" ? "EXECUTION_CLUSTER_UNBOUND" : "AVAILABLE", investigationBound: false });
  }
  if (path === "runtime-images") {
    const reject = (status, code) => json(response, status, { error: { code } });
    if (javaRuntimeMode === "old-api") return reject(404, "NOT_FOUND");
    const scope = [url.searchParams.get("cluster") ?? "", url.searchParams.get("namespace") ?? ""].join("/");
    const readOnly = javaRuntimeMode === "readonly";
    const publisher = javaRuntimeMode === "image-publisher";
    const registrar = javaRuntimeMode === "image-registrar";
    const canRegister = !readOnly && !publisher;
    const canPublish = !readOnly && !registrar && (!publisher || scope === "local/default");
    const canDelete = canPublish && !publisher;
    const scopedHistory = javaImageHistory.filter((row) => row.scope === scope);
    const history = scopedHistory.filter((row) => !row.deletedAt);
    const deletedHistory = scopedHistory.filter((row) => row.deletedAt);
    const current = history[0];
    if (request.method === "GET") {
      if ((readOnly || publisher || registrar) && scope !== "local/default" && !(registrar && scope === "/")) return reject(403, "FORBIDDEN");
      return json(response, 200, {
        effective: registrar && scope === "/" ? undefined : {
          image: current?.image ?? "", revision: current?.id ?? 0, source: current ? "namespace" : "deployment",
        },
        version: current?.id ?? 0, canRegister, canPublish, canRollback: canPublish, canDelete, history, deletedHistory, catalog: javaImageCatalog,
      });
    }
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const { action, image, version, target, note, name, arthasVersion, jdk, architectures } = JSON.parse(Buffer.concat(chunks).toString());
    const registering = action === "register" || action === "register-publish";
    const publishing = action !== "register";
    if ((registering && (!canRegister || (!publishing && scope !== "/"))) || (publishing && !canPublish)) return reject(403, "FORBIDDEN");
    if (publishing && version !== (current?.id ?? 0)) return reject(409, "IMAGE_CHANGE_UNAVAILABLE");
    if (action === "delete") {
      if (!canDelete) return reject(403, "FORBIDDEN");
      const entry = history.find((revision) => revision.id === target && revision.id !== current?.id);
      if (!entry) return reject(409, "IMAGE_DELETE_UNAVAILABLE");
      entry.deletedAt = Date.now();
      entry.deletedBy = "local:fixture";
      return response.writeHead(204).end();
    }
    if (registering) {
      if (!/@sha256:[0-9a-f]{64}$/.test(image)) return reject(422, "INVALID_IMAGE_DIGEST");
      if (javaImageCatalog.some((entry) => entry.image === image)) return reject(409, "IMAGE_ALREADY_REGISTERED");
      javaImageCatalog.unshift({ image, name, arthasVersion, jdk, architectures, note, author: "local:fixture", createdAt: Date.now() });
    }
    if (publishing) {
      if (action === "publish" && !javaImageCatalog.some((entry) => entry.image === image)) return reject(422, "IMAGE_NOT_REGISTERED");
      const previous = history.find((entry) => entry.id === target);
      if (action === "rollback" && !previous) return reject(409, "IMAGE_CHANGE_UNAVAILABLE");
      javaImageHistory.unshift({ id: javaImageHistory.length + 1, scope, image: previous?.image ?? image ?? "", baseVersion: version,
        note, operation: action, rollbackFrom: previous?.id ?? 0, author: "local:fixture", createdAt: Date.now() });
    }
    return response.writeHead(204).end();
  }
  if (path === "clusters") return json(response, 200, { items: [
    { id: "local", name: "研发集群", environment: "研发", status: "ready" },
    { id: "test-k8s", name: "测试实例", environment: "测试", status: "ready" },
  ] });
  if (path === "namespaces") {
    const cluster = url.searchParams.get("cluster");
    const names = javaRuntimeMode === "scope-denied" ? [] : cluster === "local" ? ["default", "offline"] : [];
    return json(response, 200, { items: names.map(name => ({ name })) });
  }
  if (path === "operations") {
    if (javaRuntimeMode === "readonly") return json(response, 403, {});
    let records = Array.from({ length: 61 }, (_, index) => ({ id: 61 - index, actor: "local:admin", action: "执行命令", at: Date.now() - index * 1000,
      cluster: "local", namespace: "default", pod: javaTarget.pod, podUid: javaTarget.podUid, container: javaTarget.container,
      pid: 123, sessionId: javaSessionID, command: index ? `jvm #record-${index}` : "thread 42", result: index % 2 ? "失败" : "成功" }));
    const query = url.searchParams;
    records = records.filter(item => (!query.get("cluster") || item.cluster === query.get("cluster")) &&
      (!query.get("namespace") || item.namespace === query.get("namespace")) &&
      (!query.get("action") || item.action === query.get("action")) && (!query.get("result") || item.result === query.get("result")) &&
      [item.actor, item.pod, item.command, item.sessionId].join(" ").includes(query.get("q") || ""));
    const limit = Number(query.get("limit") || 10);
    const page = Math.min(Number(query.get("page") || 1), Math.max(1, Math.ceil(records.length / limit)));
    return json(response, 200, { items: records.slice((page - 1) * limit, page * limit), next: 0, total: records.length, page, limit });
  }
  if (path === "instances") {
    if (javaRuntimeMode === "scope-denied") return json(response, 403, {});
    const namespace = url.searchParams.get("namespace");
    if (namespace !== "default") return json(response, 503, {});
    const paged = javaRuntimeMode === "inventory-pagination";
    const laterBatch = url.searchParams.has("continue");
    const candidate = { ...javaTarget, ownerName: "orders-java", phase: "Running",
      ready: true, restartCount: 0, detection: "label", image: "registry.example/orders:1" };
    const items = paged
      ? Array.from({ length: laterBatch ? 2 : 12 }, (_, index) => ({ ...candidate, pod: `orders-${(laterBatch ? 12 : 0) + index}` }))
      : laterBatch ? [] : [candidate];
    const hasNext = paged ? !laterBatch : items.length > 0;
    return json(response, 200, { cluster: "local", namespace, limit: 50, items,
      continueToken: hasNext ? "java-fixture-next" : undefined, ruleVersion: javaRuleVersion, scannedPods: 1,
      unresolved: items.length ? 1 : 0, unresolvedItems: items.length ? [{ pod: "pending-worker", container: "worker", node: "dev-node" }] : [],
      sessionRead: true, sessionCreate: javaRuntimeMode === "write",
      executionReason: javaRuntimeMode === "blocked" ? "EXECUTION_CLUSTER_UNBOUND" : undefined });
  }
  if (path === "sessions" && request.method === "POST") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const { target } = JSON.parse(Buffer.concat(chunks).toString());
    if (javaRuntimeMode !== "write" || Object.keys(javaTarget).some((key) => target[key] !== javaTarget[key])) {
      return json(response, 403, { error: { code: "FORBIDDEN" } });
    }
    javaSessionPosts += 1;
    return json(response, 202, mockJavaSession);
  }
  if (path === "sessions") {
    if (javaRuntimeMode === "readonly") return json(response, 403, { error: { code: "FORBIDDEN" } });
    return json(response, 200, { items: javaSessionPosts ? [mockJavaSession, ...mockJavaHistory] : mockJavaHistory });
  }
  if (path === `sessions/${javaSessionID}/status`) {
    return json(response, 200, { session: mockJavaSession, candidates: [], canCommand: true, canEnd: false, canInvestigate: javaRuntimeMode === "write" });
  }
  if (path === "heap-path") {
    if (request.method === "POST") {
      if (javaRuntimeMode !== "write") return json(response, 403, {});
      const input = await readIncidentBody(request);
      if (input.revision !== javaHeapPath.revision) return json(response, 409, {});
      javaHeapPath = { path: input.path, revision: input.revision + 1 };
    }
    return json(response, 200, { ...javaHeapPath, canEdit: javaRuntimeMode === "write" });
  }
  if (path === `sessions/${javaSessionID}/heap-snapshots`) {
    const allowed = javaRuntimeMode === "write";
    if (request.method === "POST") {
      const body = await readIncidentBody(request);
      if (!allowed || body.path !== "/tmp/browser.hprof" || !body.confirmed || !body.live) return json(response, 400, {});
      javaHeap = { id: "e".repeat(32), path: body.path, live: true, createdAt: new Date().toISOString(), state: "collecting" };
      setTimeout(() => { javaHeap.state = "ready"; javaHeap.size = 26; }, 175);
      return json(response, 202, javaHeap);
    }
    return json(response, 200, {
      items: javaHeap ? [javaHeap] : [], defaultPath: javaHeapPath.path, canCreate: allowed, canDownload: allowed, canConsole: allowed,
      consolePolicy: javaConsolePolicy, canEditConsolePolicy: allowed,
    });
  }
  if (path === `sessions/${javaSessionID}/console-policy` && request.method === "GET") return json(response, 200, {items:policyVersions});
  if (path === `sessions/${javaSessionID}/console-policy` && request.method === "POST") {
    if (javaRuntimeMode !== "write") return json(response, 403, {});
    const body = await readIncidentBody(request);
    if (body.revision !== javaConsolePolicy.revision) return json(response, 409, {error:{code:"JAVA_RUNTIME_POLICY_CHANGED"}});
    if (!body.reason?.trim()) return json(response,400,{});
    javaConsolePolicy = { blacklist: body.blacklist, whitelist: body.whitelist, revision: body.revision + 1 };
    policyVersions.unshift({...javaConsolePolicy,actor:"local:admin",reason:body.reason,changedAt:new Date().toISOString()});
    return json(response, 200, javaConsolePolicy);
  }
  if (path === `sessions/${javaSessionID}/console` && request.method === "POST") {
    const body = await readIncidentBody(request);
    if (javaRuntimeMode !== "write") return json(response, 403, {});
    const name = body.command.trim().split(/\s+/)[0].toLowerCase();
    const white = javaConsolePolicy.whitelist.includes(name);
    if (!white && (javaConsolePolicy.blacklist.includes("ALL") || javaConsolePolicy.blacklist.includes(name))) {
      return json(response, 403, {error:{code:"CONSOLE_COMMAND_DENIED"}});
    }
    return json(response, 200, { output: `Arthas ${body.command} fixture`, decision: white ? "whitelist" : "default" });
  }
  if (/^sessions\/[0-9a-f]{32}\/evidence$/.test(path)) {
    const items = path === `sessions/${javaSessionID}/evidence` && javaEvidenceCollected
      ? [2, 1].map(id => ({ id: `snapshot-${id}`, sessionId: javaSessionID, template: "jvm.info", source: javaTarget,
        pid: 123, metrics: { threads: id === 2 ? 42 : 40 }, collectedAt: new Date(Date.now() - (2 - id) * 60_000).toISOString(),
        expiresAt: new Date(Date.now() + 60_000).toISOString(), digest: "a".repeat(64) })) : [];
    return json(response, 200, { items });
  }
  if (path === `sessions/${javaSessionID}/investigate` && request.method === "POST") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const { evidenceIds } = JSON.parse(Buffer.concat(chunks).toString());
    if (javaRuntimeMode !== "write" || JSON.stringify(evidenceIds) !== '["snapshot-2"]') return json(response, 400, {});
    return json(response, 200, { state: "supported", judgment: "所选快照包含 42 个线程", references: evidenceIds });
  }
  if (path === `sessions/${javaSessionID}/commands` && request.method === "POST") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const command = JSON.parse(Buffer.concat(chunks).toString());
    if (command.template === "jvm.info") {
      javaEvidenceCollected = true;
      return json(response, 200, { output: "JVM fixture · 42 threads", evidenceStatus: "saved", evidenceId: "snapshot-2" });
    }
    if (command.template !== "thread.stack" || command.threadId !== 42) return json(response, 400, {});
    return json(response, 200, { output: "线程夹具 · PID 42" });
  }
  return json(response, 404, {});
}

createServer(async (request, response) => {
  const url = new URL(request.url ?? "/", `http://127.0.0.1:${port}`);
  if (url.pathname === "/test/observability-unavailable") {
    observabilityUnavailable = url.searchParams.get("enabled") === "1";
    return response.writeHead(204).end();
  }
  if (url.pathname === "/test/catalog-mode") {
    catalogMode = url.searchParams.get("mode") || "normal";
    return response.writeHead(204).end();
  }
  if (url.pathname === "/test/admin-session") {
    adminSession = true;
    fixtureSuperAdministrator = url.searchParams.get("super") !== "false";
    authenticated = true;
    response.writeHead(204).end();
    return;
  }
  if (url.pathname === "/test/require-auth") {
    authenticationRequired = true;
    authenticated = false;
    response.writeHead(204).end();
    return;
  }
  if (url.pathname === "/test/wiki-runs-only") {
    wikiRunsOnly = url.searchParams.get("enabled") === "1";
    response.writeHead(204).end();
    return;
  }
  if (url.pathname === "/api/v1/admin/status" && adminSession && wikiRunsOnly) {
    return json(response, 200, {admin:false,interfaceRoleAccount:true,wikiSync:true,wikiToolGrants:{"knowledge.sync.runs":true}});
  }
  if (url.pathname === "/test/incident-pagination") {
    incidentPaginationMode=url.searchParams.get("enabled")==="1";response.writeHead(204).end();return;
  }
  if (url.pathname === "/test/incident-mode") {
    incidentMode = true;
    adminSession = authenticated = true;
    response.writeHead(204).end();
    return;
  }
  if (url.pathname === "/test/java-runtime") {
    javaRuntimeMode = url.searchParams.get("mode") || "write";
    adminSession = authenticated = true;
    return json(response, 200, { posts: javaSessionPosts });
  }
  if (javaRuntimeMode && url.pathname.startsWith("/api/v1/diagnostics/java/")) return javaRuntime(request, response, url);
  if (javaRuntimeMode && url.pathname === "/api/v1/diagnostics/observability/alerts" && url.searchParams.get("clusterId") === "local") {
    const scope = { clusterId: "local", environmentId: "development", businessId: "orders" };
    const alert = { id: "orders-alert", sourceId: "runtime-fixture", namespace: "default", scope, title: "订单服务 JVM 线程数异常",
      javaSuggestion: true, severity: "warning", startedAt: new Date().toISOString(), state: "active" };
    return json(response, 200, { items: [alert, { ...alert, namespace: "offline", title: "其他范围告警" }], sources: [], truncated: false });
  }
  if (incidentMode && url.pathname.startsWith("/api/v1/diagnostics/")) {
    return incidents(request, response, url);
  }
  if (url.pathname === "/test/audit-saves") return json(response, 200, auditSaves);
  if (request.method === "POST" && url.pathname === "/api/v1/auth/login") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const credentials = JSON.parse(Buffer.concat(chunks).toString());
    const expectedProvider = credentials.username === "ldap-test" ? "ldap" : "local";
    if (credentials.provider !== expectedProvider || !["ldap-test", "portal-test"].includes(credentials.username) ||
        credentials.password !== "fixture-password") {
      return json(response, 401, { error: { code: "UNAUTHORIZED" } });
    }
    authenticated = true;
    response.writeHead(204).end();
    return;
  }
  if (request.method === "POST" && url.pathname === "/api/v1/auth/logout") {
    authenticated = false;
    response.writeHead(204).end();
    return;
  }
  if (authenticationRequired && !authenticated && url.pathname.startsWith("/api/v1/")) {
    return json(response, 401, { error: { code: "UNAUTHORIZED" } });
  }
  const wikiID = "a".repeat(64);
  const wikiDoc = {knowledgeId: wikiID, title: "镜像拉取排障", environment: "测试", business: "运维", documentType: "排障手册",
    revision: 1, matchReason: "命中 ImagePullBackOff", metadata: { applicability: "适用于 ImagePullBackOff", team: "平台运维" }};
  const candidateID = "b".repeat(64);
  const syncRun = {id: "fixture-run", status: "partial", trigger: "manual", started: 1795150900,
    saved: 1, skipped: 0, failed: 1, missing: 0};

  if (url.pathname === "/api/v1/wiki/candidates") return json(response, 200, knowledgeCandidate ? [knowledgeCandidate] : []);
  if (url.pathname === "/api/v1/wiki/governance") return json(response, 200, [{...wikiDoc, pendingFeedback: 1}]);
  if (url.pathname === `/api/v1/wiki/candidates/${candidateID}` && knowledgeCandidate) {
    if (request.method === "GET") return json(response, 200, knowledgeCandidate);
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    if (input.action === "submit" && input.version === 1 && input.document.metadata.sections.recovery) {
      knowledgeCandidate = {...knowledgeCandidate, status: "review", version: 2, document: {...input.document, environment: "testing"}};
      return json(response, 200, knowledgeCandidate);
    }
    return json(response, 409, {});
  }
  if (url.pathname === "/api/v1/wiki/knowledge") {
    return json(response, 200, {items: [wikiDoc], filters: {environment: ["测试"], business: ["运维"], documentType: ["排障手册"]}, page: 1, total: 1, pageSize: 20});
  }
  if (url.pathname === "/api/v1/wiki/ask" && request.method === "POST") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    if (input.question === "镜像拉取怎么排查？") {
      return json(response, 200, {answer: "请验证仓库权限。", citations: [{...wikiDoc, revision: 1, section: "checks"}]});
    }
    if (input.question === "旧范围提问") {
      await new Promise((resolve) => setTimeout(resolve, 350));
      return json(response, 200, {answer: "这个旧范围回答不应显示", citations: []});
    }
    return json(response, 400, {error: "invalid fixture question"});
  }
  if ([`/api/v1/wiki/knowledge/${wikiID}/revisions/1`, `/api/v1/wiki/knowledge/${wikiID}`].includes(url.pathname)) {
    return json(response, 200, {...wikiDoc, revision: 1, metadata: {sections: {checks: "验证仓库权限", recovery: "确认 Pod Ready"}}});
  }
  if (url.pathname === `/api/v1/wiki/knowledge/${wikiID}/feedback` && request.method === "POST") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    if (input.revision !== 1 || input.section !== "checks" || input.kind !== "outdated") return json(response, 400, {});
    response.writeHead(204).end();
    return;
  }
  if (url.pathname === "/api/v1/wiki/sources/ops/runs") return json(response, 200, { items: [syncRun], lastSucceeded: syncRun.started - 3600 });
  if (url.pathname === "/api/v1/wiki/sources/ops/runs/fixture-run") {
    return json(response, 200, {run: syncRun, items: [{pageId: "page-2", status: "failed", reason: "文档格式无效"}], more: false});
  }
  if (url.pathname === "/api/v1/wiki/sources/ops/runs/fixture-run/retry" && request.method === "POST") {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    return json(response, input.pageId === "page-2" ? 200 : 400, {saved: 1, skipped: 0, failed: 0, missing: 0});
  }
  if (url.pathname === "/api/v1/admin/status" && adminSession) return json(response, 200, {
    admin: catalogMode !== "readonly" && !["readonly", "image-publisher", "image-registrar"].includes(javaRuntimeMode), superAdministrator: fixtureSuperAdministrator, canChangePassword: fixtureSuperAdministrator,
    alertInvestigations: incidentMode, incidents: incidentMode, incidentCreate: incidentMode, javaRuntimeRead: Boolean(javaRuntimeMode) && javaRuntimeMode !== "denied",
    javaRuntimeAudit: Boolean(javaRuntimeMode) && javaRuntimeMode !== "readonly",
    javaRuntimeViewer: javaRuntimeMode === "reviewer" ? "fixture-reviewer" : "fixture-admin",
    javaRuntimeCachedScopeRead: url.searchParams.get("javaNamespace") === "default" && !["scope-denied", "denied"].includes(javaRuntimeMode),
    diagnosticDatasources: incidentMode, diagnosticDatasourceWrite: incidentMode, diagnosticDatasourceDelete: incidentMode, diagnosticDatasourceTest: incidentMode,
    diagnosticPolicies: incidentMode, diagnosticPolicyWrite: incidentMode,
    wikiAsk: true, manageEnvironments: true, manageBusinessLines: true,
  });
  if (url.pathname === "/api/v1/admin/ai-connectors" && adminSession) {
    if (request.method === "GET") return json(response, 200, {
      items: [fixtureMCPClient, ...mockMCPConnections, {id: "prometheus-draft", version: 2, data: {name: "集群指标草稿", provider: "Prometheus", endpoint: "https://metrics.example", environmentId: "prod", businessId: "ops"}}, {id: "mcp-demo", version: 1, data: {name: "外部 MCP 工具", provider: "Grafana (MCP)", target: "demo", environmentId: "prod", businessId: "ops"}}],
      targets: [{id:"grafana",url:"https://grafana.example.test/mcp",runtime:"holmes-pilot",environmentId:"production",businessId:"ops"}],
      runtimes: [{id:"holmes-pilot", scopes:[{environmentId:"production",businessId:"ops"},{environmentId:"staging",businessId:"ops"}],
        builtin:[{id:"prometheus",name:"Prometheus"}]}],
    });
    const bytes = [];
    for await (const chunk of request) bytes.push(chunk);
    const input = JSON.parse(Buffer.concat(bytes).toString());
    const action = url.searchParams.get("action");
    if (action === "read-mcp" || action === "confirm-mcp") {
      const entry = mockMCPConnections.find(c=>c.id===input.id);
      if (!entry || input.version!==entry.version) return json(response,409,{});
      if (action==="confirm-mcp") {
        if (!input.applied) return json(response,400,{});
        entry.version++;
        entry.data.confirmed=true;
      }
      return json(response,200,{config:{mcp_servers:{custom:{allowed_tools:entry.data.tools}}}});
    }
    if (action === "discover-custom") return json(response, 200, {tools:["read_status"]});
    if (!Array.isArray(input.scopes) || input.scopes.length !== 2) return json(response, 409, {});
    if (action === "save-builtin" || action === "stage-custom") {
      const entry = {id:action,version:1,data:{...input,name:action==="save-builtin"?"Prometheus":input.name}};
      mockMCPConnections.push(entry);
      return json(response, 200, action==="stage-custom"?{entry,config:{mcp_servers:{custom:{config:{url:input.endpoint,mode:input.transport},allowed_tools:input.tools}}}}:{entry});
    }
    return json(response, 400, {});
  }
  if (url.pathname === "/api/v1/admin/mcp-server" && adminSession) {
    if (request.method === "GET") return json(response, 200, mockMCP);
    const bytes = [];
    for await (const chunk of request) bytes.push(chunk);
    const input = JSON.parse(Buffer.concat(bytes).toString());
    if (input.version !== mockMCP.version) return json(response, 409, {});
    if (input.action === "toggle") mockMCP.enabled = input.enabled;
    else if (input.action === "publish") mockMCP.tools = input.tools;
    else if (input.action === "issue" && input.actor === "operator" && input.tools?.join() === "investigate_alert") {
      mockMCP.grants.push({...input,id:"new-grant",expiresAt:new Date(Date.now()+60000).toISOString()});
      mockMCP.version++;
      return json(response, 200, {token:"test-only-operator-token"});
    }
    else return json(response, 400, {});
    mockMCP.version++;
    return json(response, 200, {saved:true});
  }
  if (url.pathname === "/api/v1/admin/ai-services" && adminSession) {
    const model = {source: "incident", sourceId: "local", environmentId: "", businessId: "", clusterId: "local", namespace: "default", model: "accurate-model", service: "https://holmes.example"};
    const {model: _model, service: _service, ...scope} = model;
    if (url.searchParams.get("action") === "timeout-policy") {
      if (request.method === "GET") return json(response,200,timeoutPolicy);
      const chunks=[];
      for await (const chunk of request) chunks.push(chunk);
      const input=JSON.parse(Buffer.concat(chunks).toString());
      if (input.version !== timeoutPolicy.version) return json(response,409,{});
      timeoutPolicy={...timeoutPolicy,version:timeoutPolicy.version+1,config:input.config};
      return json(response,200,timeoutPolicy);
    }
    if (url.searchParams.get("action") === "gateway") {
      if (request.method === "GET") return json(response,200,{
        version:modelRegistry.version, items:modelRegistry.items.map(m=>({...m,keys:[{name:"初始密钥",id:"primary",weight:1,disabled:false}]})),
        internal:[],authorized:[],base:"",config:{enabled:false,weighted:true,cooldown:60,threshold:.95,private:[],rules:[]},
        stats:{requests:0,blocked:0,sensitive:0,saved:0,hits:0,ttft:{},fallback:0,failed:0}
      });
      const chunks=[];
      for await (const chunk of request)chunks.push(chunk);
      const input=JSON.parse(Buffer.concat(chunks).toString());
      if(input.action==="simulate"&&input.version===modelRegistry.version&&input.sensitive&&modelRegistry.items.some(m=>m.id===input.id))
        return json(response,200,{rule:"P1",result:"拦截"});
      return json(response,400,{});
    }
    if (url.searchParams.get("action") === "models") {
      if (request.method === "GET") return json(response, 200, modelRegistry);
      const bytes = [];
      for await (const chunk of request) bytes.push(chunk);
      const input = JSON.parse(Buffer.concat(bytes).toString());
      if (input.version !== modelRegistry.version) return json(response, 409, {});
      if (input.action === "save" && input.apiKey === "fixture-model-key") {
        modelRegistry.items.push({...input.model, id: "test-model", alias: "portal-model-fixture"});
      } else if (input.action === "verify" && input.id === "test-model") {
        modelRegistry.items[0].checkedAt = "2026-11-30T00:00:00Z";
      } else if (input.action === "export" && input.id === "test-model") {
        return json(response, 200, {modelList: { "portal-model-fixture": { api_key: "envRef:PORTAL_MODEL_FIXTURE" } }});
      } else {
        return json(response, 400, {});
      }
      modelRegistry.version++;
      return json(response, 200, {saved: true});
    }
    if (request.method === "GET") return json(response, 200, {
      status: "configured", wikiMode: "pilot", pilot: { status: "ready", address: "http://holmes-pilot-holmes.holmes-pilot.svc" },
      models: aiBinding ? [model, aiBinding] : [model], connections: aiConnection ? [aiConnection] : [],
    });
    const action = url.searchParams.get("action");
    if (action === "discover-binding" && ++aiBindingDiscoveryAttempts === 1) {
      response.writeHead(503, {"Content-Type": "text/plain; charset=utf-8"});
      return response.end("Holmes 模型接口鉴权失败（HTTP 401）。");
    }
    if (action === "discover" || action === "discover-binding") return json(response, 200, {models: ["fast-model", "accurate-model"]});
    if (action === "recheck") return json(response, 200, {ready: true});
    const bytes = [];
    for await (const chunk of request) bytes.push(chunk);
    const input = JSON.parse(Buffer.concat(bytes).toString());
    if (action === "bind") {
      if (!zabbixSourceFixture || input.source !== "zabbix" || input.sourceId !== zabbixSourceFixture.id ||
          input.environmentId !== "production" || input.businessId !== "ops" || input.model !== "accurate-model") {
        return json(response, 409, {});
      }
      aiBinding = {...input, managed: true, bindingVersion: 1, service: "http://holmes-pilot-holmes.holmes-pilot.svc"};
      return json(response, 200, {bound: true});
    }
    if (action === "update-binding" || action === "delete-binding") {
      if (!aiBinding || aiBinding.sourceId !== input.sourceId || aiBinding.bindingVersion !== input.version) {
        return json(response, 409, {});
      }
      if (action === "update-binding") {
        if (input.model !== "fast-model") return json(response, 409, {});
        aiBinding.model = input.model;
        aiBinding.bindingVersion++;
        return json(response, 200, {bound: true});
      }
      aiBinding = undefined;
      return json(response, 200, {deleted: true});
    }
    if (action === "save") {
      aiConnection = {id: "model-conf", version: 1, data:{scope, desired: input.config, effective: {}, effectiveVersion: 0}};
    } else if (action === "publish") {
      aiConnection.version = 2;
      aiConnection.data.effectiveVersion = 1;
      aiConnection.data.effective = aiConnection.data.desired;
    }
    return json(response, 200, aiConnection);
  }
  if (url.pathname === "/api/v1/admin/ai-skills" && adminSession) {
    if (request.method === "GET") return json(response, 200, {skills: aiSkills, actor: "fixture-author"});
    const bytes = [];
    for await (const chunk of request) bytes.push(chunk);
    const input = JSON.parse(Buffer.concat(bytes).toString());
    const entry = {id:"skill", version:1, data:{...input,status:"review",author:"fixture-author"}};
    aiSkills = [entry];
    return json(response, 200, entry);
  }

  const catalogKind = url.pathname.split("/").at(-1);
  if (catalogKind in catalogs && adminSession) {
    const items = catalogs[catalogKind];
    if (request.method === "GET") {
      if (catalogMode === "load-error") return response.writeHead(503).end();
      return json(response, 200, items);
    }
    if (catalogMode === "readonly") return response.writeHead(403).end();
    if (catalogMode === "save-error") return response.writeHead(503).end();
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    const entry = items.find((item) => item.id === (input.originalId ?? input.id));
    if (request.method === "DELETE") {
      if (input.id === "new-dev") return json(response, 409, { message: "仍有集群引用", references: ["dev-k8s"] });
      if (input.id === "yunfan-app") return json(response, 409, { message: "仍有集群引用", references: ["dev-k8s/apps", "角色 平台值班"] });
      catalogs[catalogKind] = items.filter((item) => item.id !== input.id);
      response.writeHead(204).end();
      return;
    }
    if (input.id === "retired-id") return response.writeHead(409, { "Content-Type": "text/plain" }).end("ID 已被使用或属于其他目录条目的历史 ID");
    if (request.method === "PUT" && entry && !items.some((item) => item !== entry && item.id === input.id)) Object.assign(entry, { id: input.id, name: input.name });
    else if (request.method === "POST" && !entry) items.push(input);
    else return json(response, 409, { message: "ID 已存在" });
    return json(response, 200, input);
  }
  if (url.pathname === "/api/v1/admin/cluster-onboarding" && adminSession) {
    if (!localConnectionDeleted && request.method === "POST" && url.searchParams.get("action") === "recheck" &&
      url.searchParams.get("id") === "local") {
      localCheckedAt = 1700000000;
      response.writeHead(204).end();
      return;
    }
    if (url.searchParams.get("id") === "local" &&
      (request.method === "DELETE" || url.searchParams.get("action") === "reconnect")) {
      localConnectionDeleted = request.method === "DELETE";
      response.writeHead(204).end();
      return;
    }
    if (request.method === "GET") {
      return json(response, 200, [{
        id: "dev-k8s", name: "研发集群", group: "应用集群", mode: "pull", enabled: true, credentialKind: "kubeconfig",
        environment: "研发", business: "云帆", firstCollectedAt: 1700000000,
        collection: { nodes: [{ name: "test-worker", ready: "False" }], namespaces: [{ name: "dev-app" }] },
      }, {
        id: "local", name: "本地可恢复集群", mode: "local", enabled: !localConnectionDeleted,
        deleted: localConnectionDeleted, checkedAt: localCheckedAt, environment: "测试", business: "云帆",
      }]);
    }
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    if (input.id === "dev-yunfan-01" && input.environment === "研发环境" && input.business === "云帆" &&
        input.group === "应用集群" && input.mode === "push" && input.enabled) {
      return json(response, 200, { token: "fixture-report-token" });
    }
    return json(response, 400, { error: "invalid onboarding fixture" });
  }
  if (url.pathname === "/api/v1/admin/session-policy" && adminSession) {
    if (request.method === "GET") return json(response, 200, { sessionLifetimeMinutes });
    if (request.method === "PUT") {
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const input = JSON.parse(Buffer.concat(chunks).toString());
      if (input.sessionLifetimeMinutes === 90) return json(response, 503, { error: "fixture unavailable" });
      sessionLifetimeMinutes = input.sessionLifetimeMinutes;
      return json(response, 200, { sessionLifetimeMinutes });
    }
  }
  if (url.pathname === "/api/v1/admin/ldap" && adminSession && request.method === "GET") {
    return json(response, 200, { url: "ldaps://example.test", baseDN: "dc=example,dc=test" });
  }
  if (adminSession && (url.pathname === "/api/v1/admin/ldap-test" && request.method === "POST" ||
      url.pathname === "/api/v1/admin/ldap" && request.method === "PUT")) {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const input = JSON.parse(Buffer.concat(chunks).toString());
    if (request.method === "POST" && input.testUsername === "fixture-employee" && input.testPassword === "fixture-password") {
      if (input.baseDN === "dc=example,dc=test") return json(response, 200, { stage: "connection_tcp" });
      if (input.url !== "ldap://example.test" || input.allowPlainLDAP !== true) {
        return json(response, 400, { error: "missing plain LDAP opt-in" });
      }
      return json(response, 200, { stage: "success", verification: "fixture-verification" });
    }
    if (request.method === "PUT" && input.verification === "fixture-verification" && input.allowPlainLDAP === true &&
        !Object.hasOwn(input, "testPassword") && !Object.hasOwn(input, "testUsername")) {
      response.writeHead(204).end();
      return;
    }
    return json(response, 400, { error: "unexpected LDAP request" });
  }
  if (url.pathname === "/api/v1/admin/namespace-business" && adminSession) {
    if (request.method === "PUT") {
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const delta = Buffer.concat(chunks).toString();
      if (url.searchParams.get("cluster") === "dev-k8s" &&
        (delta === '{"businessId":"yunfan","add":["payments"],"remove":["monitoring"]}' ||
          delta === '{"businessId":"platform","add":[],"remove":["payments"]}')) {
        response.writeHead(204).end();
        return;
      }
      return json(response, 400, { error: "unexpected namespace assignments" });
    }
    return json(response, 200, {
      namespaces: ["payments", "monitoring", ...Array.from({ length: 30 }, (_, index) => `team-${index}`)].map((name) => ({ name })),
      assigned: { payments: ["platform"], monitoring: ["yunfan"], "retired-ns": ["yunfan"] },
    });
  }
  if (url.pathname === "/api/v1/admin/accounts" && adminSession) {
    if (request.method === "POST") {
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const change = JSON.parse(Buffer.concat(chunks).toString());
      if (change.action === "delete" && change.id === ldapReaderId && !fixtureAccountDeleted) {
        fixtureAccountDeleted = true;
        return json(response, 200, [{ id: ldapReaderId }]);
      }
      const targetsReader = change.id === ldapReaderId || (change.ids?.length === 1 && change.ids[0] === ldapReaderId);
      const hasExpectedRoles = change.values?.length === assignmentRoleIds.length &&
        assignmentRoleIds.every((id) => change.values.includes(id));
      if (fixtureSuperAdministrator && targetsReader && hasExpectedRoles && ["grant", "revoke"].includes(change.action)) {
        fixtureReaderRoles = change.action === "grant" ? [...new Set([...fixtureReaderRoles, ...change.values])] :
          fixtureReaderRoles.filter((roleId) => !change.values.includes(roleId));
        response.setHeader("X-Operation-Audit-Ref", "ABCDEFGHIJKLMNOPQRSTUVWXY2");
        return json(response, 200, [{ id: ldapReaderId }]);
      }
      return json(response, 400, { error: "unexpected account assignment" });
    }
    return json(response, 200, fixtureAccountDeleted ? [] : [{
      id: ldapReaderId, username: "reader", kind: "ldap", groups: ["ops"], roles: fixtureReaderRoles,
      effective: [{ environment: "development", sources: ["直接授予 → 访客只读", "用户组 运维 → 观察员"] }],
    }]);
  }
  if (url.pathname === "/api/v1/admin/permission-catalog" && adminSession) {
    const catalog = await readFile(new URL("../../api/internal/permissions/catalog/catalog.json", import.meta.url), "utf8");
    return json(response, 200, JSON.parse(catalog));
  }
  if (url.pathname === "/api/v1/admin/access" && adminSession) {
    if (request.method === "POST") {
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const change = JSON.parse(Buffer.concat(chunks).toString());
      if (fixtureSuperAdministrator && !change.id && change.name === "管理员演练组" && change.roleIds?.includes("system-admin")) {
        if (change.action === "group-preview") {
          return json(response, 200, { version: "new-admin-group-version", addsAdministrator: true, members: [] });
        }
        if (change.action === "group-save" && change.groupPreview === "new-admin-group-version") {
          administratorGroupSaved = true;
          response.setHeader("X-Operation-Audit-Ref", "ABCDEFGHIJKLMNOPQRSTUVWXY2");
          return json(response, 200, [{ id: "administrator-exercise" }]);
        }
      }
      if (change.action === "group-save" && change.id === "ops" && change.roleIds?.[0] === "guest-readonly") {
        return json(response, 200, [{ id: "ops" }]);
      }
      if (change.action === "role-save" && change.name === "接口授权检查" && change.grants?.length === 3 &&
          change.grants.some(({ code, scope }) => code === "system.audit.list" && !scope.environment && !scope.cluster && !scope.business && !scope.namespace) &&
          ["diagnosis.discovery.clusters", "diagnosis.discovery.namespaces"].every(expected =>
            change.grants.some(({ code, scope }) => code === expected && scope.environment === "testing" && !scope.cluster && !scope.business && !scope.namespace))) {
        savedInterfaceGrants = change.grants;
        response.setHeader("X-Operation-Audit-Ref", "ABCDEFGHIJKLMNOPQRSTUVWXY2");
        return json(response, 200, [{ id: "interface-audit" }]);
      }
      if (change.action === "role-save" && change.name === "浏览器检查" &&
          change.scopes?.length === 2 && change.scopes.every(({ environment, cluster }) => environment === "development" && cluster === "local") &&
          change.scopes.map(({ namespace }) => namespace).join(",") === "payments,monitoring") {
        response.writeHead(409, { "Content-Type": "text/plain" }).end("角色名称已使用");
        return;
      }
      return json(response, 400, { error: "unexpected system editor change" });
    }
    return json(response, 200, { groups: [{ id: "ops", name: "运维", roles: ["guest-readonly"] },
      ...(administratorGroupSaved ? [{ id: "administrator-exercise", name: "管理员演练组", roles: ["system-admin"] }] : [])], roles: [
      { id: "guest-readonly", name: "访客只读", fixed: true, scopes: [{ environment: "development" }] },
      { id: "diagnosis-reader", name: "诊断观察员", scopes: [{ environment: "development" }] },
      { id: "namespace-auditor", name: "命名空间审计员", scopes: [{ environment: "testing" }] },
      ...(savedInterfaceGrants ? [{ id: "interface-audit", name: "接口授权检查", scopes: [], grants: savedInterfaceGrants }] : []),
      { id: "system-admin", name: "系统管理员", fixed: true, scopes: [] },
    ] });
  }
  if (url.pathname === "/api/v1/admin/operations" && adminSession) {
    if (request.method === "PUT") {
      if (!fixtureSuperAdministrator) return json(response, 403, { error: "audit retention is read-only" });
      const chunks = [];
      for await (const chunk of request) chunks.push(chunk);
      const { low, medium, high } = JSON.parse(Buffer.concat(chunks).toString());
      if ([low, medium, high].every((days) => Number.isInteger(days) && days >= 0)) {
        auditRetention = { low, medium, high };
        auditSaves++;
        response.writeHead(204).end();
        return;
      }
      return json(response, 400, { error: "unexpected audit retention configuration" });
    }
    const active = auditFixture.filter(({ risk }) => auditRetention[{ 低: "low", 中: "medium", 高: "high" }[risk]] !== 0);
    const { account, action, risk, batch, before, record } = Object.fromEntries(url.searchParams);
    if (record === "ABCDEFGHIJKLMNOPQRSTUVWXY2") return json(response, 200, { items: [{
      id: 9001, actor: "local:admin", at: Math.floor(Date.now() / 1000),
      action: "授予角色", risk: "高", target: ldapReaderId, result: "成功", reason: "", batch: "",
    }], total: 1, page: 1, limit: 10, before: 0 });
    const items = active.filter((item) => !record && (!account || `${item.actor}${item.target}`.includes(account)) &&
      (!action || item.action === action) && (!risk || item.risk === risk) && (!batch || item.batch === batch) && (!before || item.id < Number(before)));
    const metadata = { retention: auditRetention, actions: [...new Set(active.map((item) => item.action))] };
    if (url.searchParams.has("page")) {
      const limit = Number(url.searchParams.get("limit"));
      if (!Number.isInteger(limit) || limit < 1 || limit > 100) return json(response, 400, { error: "invalid audit page size" });
      const page = Math.min(Number(url.searchParams.get("page")), Math.max(1, Math.ceil(items.length / limit)));
      const start = (page - 1) * limit;
      return json(response, 200, { items: items.slice(start, start + limit), total: items.length, page, limit, before: 0,
        ...(!account && !action && !risk && !batch && page === 1 ? metadata : {}) });
    }
    return json(response, 200, { items: items.slice(0, 100), before: items.length > 100 ? items[99].id : 0,
      ...(!url.search ? metadata : {}) });
  }
  if (url.pathname === "/api/v1/admin/roles" && adminSession) {
    if (request.method === "GET") return json(response, 200, { roles: role ? [role] : [], legacyRules: [] });
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const spec = JSON.parse(Buffer.concat(chunks).toString());
    if (request.method === "POST" && spec.name === "开发环境观察员" && spec.cluster === "local" &&
        JSON.stringify(spec.namespaces) === '["default","payments"]' &&
        JSON.stringify(spec.groups) === '["local:operators","ldap:CN=Readers,DC=example,DC=com"]' &&
        JSON.stringify(spec.modules) === '["findings:read","correlations:read"]') {
      role = { ...spec, id: "observer-role", revision: 1 };
      response.writeHead(204).end();
      return;
    }
    return json(response, 400, { error: "unexpected role configuration" });
  }
  if (url.pathname === "/api/v1/clusters") return json(response, 200, { items: clusters });
  if (url.pathname === "/api/v1/clusters/local/namespaces") return json(response, 200, { items: [{ name: "default" }, { name: "payments" }] });
  if (url.pathname === "/api/v1/clusters/test-k8s/namespaces") return json(response, 200, { items: [{ name: "sandbox" }] });
  if (url.pathname === "/api/v1/clusters/restricted/namespaces" ||
      (url.pathname.startsWith("/api/v1/findings") && url.searchParams.get("cluster") === "restricted")) {
    return json(response, 403, { error: { code: "FORBIDDEN" } });
  }
  if (url.pathname === "/api/v1/history/diagnoses") {
    const item = findings.find(r=>r.id===url.searchParams.get("id") && r.cluster===url.searchParams.get("cluster"));
    return json(response,item?200:404,{item,history:[]});
  }
  if (url.pathname.startsWith("/api/v1/findings")) return json(response,410,{});

  try {
    // HTTP 路径始终使用斜线，避免在 Windows 上把资源请求解析成文件系统根路径。
    const requested = url.pathname === "/" ? "index.html" : posix.normalize(url.pathname).replace(/^\/+/, "");
    const fileUrl = new URL(requested, root);
    const body = await readFile(fileUrl);
    response.writeHead(200, { "Content-Type": contentType(extname(requested)), "Content-Security-Policy": contentSecurityPolicy });
    response.end(body);
  } catch {
    const body = await readFile(new URL("index.html", root));
    response.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": contentSecurityPolicy });
    response.end(body);
  }
}).listen(port, "127.0.0.1", () => console.log(`mock server listening on ${port}`));


function matchingIncidentFixture(query) {
  if (!incidentFixture) return undefined;
  const { scope, status, severity, title } = incidentFixture;
  const fields = { clusterId: scope.clusterId, environmentId: scope.environmentId, namespace: scope.namespace,
    businessId: scope.businessId, origin: incidentFixture.source, status, severity, platform: "kubernetes" };
  const keyword = query.get("q");
  if (keyword && !title.includes(keyword)) return undefined;
  return Object.entries(fields).some(([key, value]) => query.has(key) && query.get(key) !== value) ? undefined : incidentFixture;
}

async function incidents(request, response, url) {
  const path = url.pathname.slice("/api/v1/diagnostics".length);
  const method = request.method;
  if(path==="/integration-status"&&method==="GET")return json(response,200,{tools:{database:1},channels:{wecom:1},runtimeEvidence:true,botConfigured:false,relay:"local",incidentStorage:"sqlite"});
  if(path==="/deliveries"&&method==="GET"){
    const items=incidentFixture?[{delivery:{id:"fixture-notice",kind:"created",state:"local",channel:"local",attempts:0,created:incidentFixture.firstSeen,ackAt:incidentFixture.ackAt,ackBy:incidentFixture.ackAt?"local:admin":undefined},incidentId:incidentFixture.id,title:incidentFixture.title,displayKey:incidentFixture.displayKey,scope:incidentFixture.scope,canAcknowledge:!incidentFixture.ackAt}]:[];
    return json(response,200,{items,pagination:{page:1,limit:Number(url.searchParams.get("limit")??10),total:items.length}});
  }
  if(path==="/incidents/fixture-p1/deliveries/fixture-notice/ack"&&method==="POST"){
    incidentFixture.ackAt=incidentFixture.firstSeen;return json(response,200,{acknowledged:true});
  }
  if (path === "/webhooks" && method === "GET") {
    const scope = { environmentId: "prod", businessId: "ops", clusterId: "", namespace: "" };
    const webhook = (id, name, enabled) => ({
      id, config: { name, scope, mapping: {}, minSeverity: "warning", service: "" },
      revision: 1, testRevision: enabled ? 1 : 0, enabled, path: `/receive/${id}`,
      testPath: `/test/${id}`, testUntil: "2026-11-30T09:00:00Z",
    });
    return json(response, 200, {items: [webhook("live", "生产支付告警", true), webhook("draft", "网关告警草稿", false)]});
  }
  if (path === "/overview") {
    if (url.searchParams.get("q") === "订单" && url.searchParams.get("severity") === "P1") {
      return json(response, 503, { error: { message: "fixture severity unavailable" } });
    }
    const matches = matchingIncidentFixture(url.searchParams);
    return json(response, 200, { counts: { total: matches ? 1 : 0, active: matches ? 1 : 0,
      pending: matches?.status === "pending" ? 1 : 0, investigating: matches?.status === "investigating" ? 1 : 0, recovered: 0 },
      trend: { "2026-11-20": matches ? 1 : 0 }, byPlatform: {}, coverage: "complete" });
  }
  if (path === "/incidents" && method === "GET") {
    const item = matchingIncidentFixture(url.searchParams);
    const items = item ? incidentPaginationMode ? Array.from({length:12},(_,i)=>({...item,title:`分页故障 ${i+1}`})) : [item] : [];
    if (url.searchParams.has("page")) {
      const limit = Number(url.searchParams.get("limit") ?? 10);
      const page = Math.max(1,Math.min(Number(url.searchParams.get("page")),Math.ceil(items.length/limit)));
      const counts = incidentPaginationMode ? {total: items.length, active: items.length, pending: items.length, investigating: 0, recovered: 0, closed: 0} : undefined;
      return json(response, 200, {items:items.slice((page-1)*limit,page*limit),pagination:{page,limit,total:items.length},counts,coverage:"complete"});
    }
    return json(response, 200, { items, pagination: {}, coverage: "complete" });
  }
  if (path === "/incidents" && method === "POST") {
    const body = await readIncidentBody(request);
    if (!request.headers["idempotency-key"] || body.scope.clusterId !== "local" || body.scope.namespace !== "default") {
      return json(response, 400, { error: { message: "invalid create payload" } });
    }
    incidentFixture = {
      id: "fixture-p1", displayKey: "INC-2026-00001", title: body.title, description: body.description,
      scope: { environmentId: "development", ...body.scope }, status: "pending", severity: body.severity, version: 1,
      source: "manual", findingId: "finding-critical", resourceId: "fixture-resource", resource: { kind: "Pod", name: "api-0" },
      firstSeen: "2026-11-20T00:00:00Z", lastSeen: "2026-11-20T00:00:00Z",
    };
    return json(response, 201, incidentFixture);
  }
  if (!incidentFixture) return json(response, 404, { error: { message: "missing fixture" } });
  if (path.startsWith("/incidents/z-host") && hostRun) {
    const hostPath=path.slice("/incidents/z-host".length);
    if(!hostPath) return json(response,200,{version:2,investigationId:"z-job",incident:{
      id:"z-host",title:"Windows 内存使用率高",description:"Zabbix 事件 #511",displayKey:"INC-511",status:"pending",
      severity:"P1",version:2,source:"zabbix",resourceId:"zbx:zabbix-fixture:hosts:abc",resource:{kind:"Host",name:"WIN-01"},
      scope:{environmentId:"production",businessId:"ops",clusterId:"",namespace:""},firstSeen:problemTime,lastSeen:problemTime},
      actions:{evidence:true,correlate:true,rca:{read:true,review:true,record:true,compare:true,run:true}}});
    if(hostPath==="/evidence")return json(response,200,{items:hostRun.evidence,pagination:{}});
    if(hostPath==="/rca-runs")return json(response,200,{items:[hostRun],pagination:{}});
    if(hostPath==="/rca-runs/z-run")return json(response,200,hostRun);
    const comparison=hostRun.revisions[0].conclusion.comparison;
    if(hostPath==="/decision-tree/preview")return json(response,200,comparison.decision);
    if(hostPath==="/decision-tree"){
      const verified=Number(comparison.receipt?.outcome==="verified");
      return json(response,200,{canWrite:false,history:[{version:1,rules:[comparison.decision.branches[0].rule],actor:"system",reason:"内置规则"}],
        quality:{runs:1,reviewed:verified,accepted:verified,verified,first:verified,failed:0,rolledBack:0}});
    }
    if(hostPath==="/rca-runs/z-run/workflow" && method==="PATCH"){
      const input=await readIncidentBody(request);
      if(request.headers["if-match"]!==JSON.stringify(String(hostRun.version)))return json(response,412,{});
      const conclusion=structuredClone(hostRun.revisions[0].conclusion),actor="admin",at=new Date().toISOString();
      if(input.decision==="confirm" && input.candidateId==="H1")conclusion.comparison.review={...input,actor,at};
      else if(input.decision==="record" && comparison.review)conclusion.comparison.receipt=input.receipt;
      else return json(response,400,{});
      const revision={version:++hostRun.version,conclusion,actor,at};
      hostRun.revisions.unshift(revision);
      return json(response,200,revision);
    }
  }
  const pathToIncident = "/incidents/fixture-p1";
  if (path === `${pathToIncident}/deliveries/test-notice/ack` && method === "POST") {
    if (noticeAcknowledged) return json(response,409,{});
    noticeAcknowledged = true;
    return json(response,200,{acknowledged:true});
  }
  if (path === pathToIncident && method === "GET") {
    return json(response, 200, {
      incident: incidentFixture, version: incidentFixture.version,
      investigationId:"job1",
      deliveries:[{id:"test-notice",kind:"created",created:incidentFixture.firstSeen,state:"accepted",attempts:1,
        ...(noticeAcknowledged ? {ackBy:"local:admin",ackAt:incidentFixture.firstSeen}:{})}],
      extensions: [{id:"queue",name:"消息队列",provider:"Kafka",purpose:"堆积",state:"reserved"}],
      actions: { update: true, evidence: true, correlate: true, split: true,
        topology: true, topologyWrite: true, rca: { read: true, run: true, cancel: true, save: true, compare: true, review: true, record: true } },
      counts: { evidence: incidentFixture.sources?.length ? 1 : 0 },
      coverage: incidentFixture.sources?.length ? "partial" : "unavailable",
    });
  }
  if (path === pathToIncident && method === "PATCH") {
    const body = await readIncidentBody(request);
    if (request.headers["if-match"] !== '"1"' || body.status !== "investigating") {
      return json(response, 412, { error: { message: "invalid update" } });
    }
    incidentFixture.status = body.status;
    incidentFixture.version = 2;
    return json(response, 200, incidentFixture);
  }
  if (path.endsWith("/collect") && method === "POST") {
    if (request.headers["if-match"] !== JSON.stringify(String(incidentFixture.version))) return json(response, 412, { error: { message: "stale version" } });
    incidentFixture.version++;
    incidentFixture.sources = [
      { source: "kubernetes-events", state: "available" },
      { source: "prometheus", state: "available" },
      { source: "alertmanager", state: "unavailable" },
      { source: "victorialogs", state: "disabled" },
    ];
    return json(response, 200, incidentFixture);
  }
  if (path.endsWith("/timeline")) {
    const items = [{ id: 1, at: incidentFixture.firstSeen, actor: "local:admin", kind: "created", after: "pending" }];
    if (incidentFixture.version >= 2) items.unshift({ id: 2, at: incidentFixture.firstSeen, actor: "local:admin",
      kind: "updated", before: "pending", after: "investigating", reason: "确认受影响" });
    return json(response, 200, { items, pagination: {} });
  }
  const evidence = { id: "fixture-event", source: "kubernetes-events", kind: "event",
    state: "observed", observedAt: new Date().toISOString(), collectedAt: new Date().toISOString(), summary: "探针连续失败" };
  const probeRule={title:"就绪检查",source:"kubernetes-events",match:"探针",next:"检查路径"};
  const trace={version:1,at:evidence.observedAt,excluded:[],branches:[{rule:probeRule,matched:[evidence.id],below:[]}]};
  if(path===`${pathToIncident}/decision-tree/preview` && method==="POST"){
    const input=await readIncidentBody(request);
    if(!input.evidenceIds.includes(evidence.id))return json(response,400,{});
    return json(response,200,{...trace,version:input.rules?0:1});
  }
  if(path===`${pathToIncident}/decision-tree` && method==="GET"){
    const verified=Number(rcaFixture?.revisions[0]?.conclusion.comparison?.receipt?.outcome==="verified");
    return json(response,200,{canWrite:true,history:[{version:1,rules:[probeRule],actor:"system",reason:"内置规则"}],
    quality:{runs:Number(!!rcaFixture),reviewed:verified,first:verified,accepted:verified,verified,failed:0,rolledBack:0}});
  }
  if (path === `${pathToIncident}/rca-runs`) {
    if (method === "GET") return json(response, 200, { items: rcaFixture ? [rcaFixture] : [], pagination: {} });
    const body = await readIncidentBody(request);
    if (!request.headers["idempotency-key"] || !body.evidenceIds.includes(evidence.id)) return json(response, 400, {});
    rcaFixture = {
      id: "fixture-rca", incidentId: incidentFixture.id, state: "succeeded",
      contextFacts:[{kind:"queue",metric:"consumerLag",state:"observed",value:16,observedAt:incidentFixture.firstSeen}], version: 3, actor: "local:admin",
      createdAt: incidentFixture.firstSeen, observation: body.observation, evidence: [evidence],
      revisions: [{ version: 3, actor: "模型", at: incidentFixture.firstSeen,
        conclusion: { state: "supported", judgment: "探针失败需要核查容器状态", references: [evidence.id], gaps: "确认重启次数", next: "查看容器状态" } }],
    };
    if (body.compare) {
      rcaFixture.revisions[0].conclusion.comparison = {
        rule:"snapshot-v1", incidentVersion:incidentFixture.version, rejected:0,decision:trace,
        candidates:[{id:"H1",title:"探针路径不匹配",support:[evidence.id],against:[],steps:"核查实际路径",risk:"误判健康",
          verify:"核对就绪端点",rollback:"还原探针",score:{mechanism:20,independent:0,timing:10,resource:20,penalty:0,total:50}}],
      };
    }
    return json(response, 202, rcaFixture);
  }
  if (path === `${pathToIncident}/rca-runs/fixture-rca/workflow` && method === "PATCH") {
    const input = await readIncidentBody(request);
    if (request.headers["if-match"] !== JSON.stringify(String(rcaFixture.version))) return json(response, 412, {});
    const conclusion = structuredClone(rcaFixture.revisions[0].conclusion);
    const actor = "local:admin", at = new Date().toISOString();
    if (input.decision === "record" && conclusion.comparison.review) conclusion.comparison.receipt = input.receipt;
    else if (input.decision === "confirm" && input.candidateId === "H1" && input.reason) {
      conclusion.comparison.review = {...input,actor,at};
      conclusion.judgment = input.judgment || conclusion.comparison.candidates[0].title;
    } else return json(response, 400, {});
    const revision = {version:++rcaFixture.version,actor,at,conclusion};
    rcaFixture.revisions.unshift(revision);
    return json(response, 200, revision);
  }
  if (path === `${pathToIncident}/rca-runs/fixture-rca`) return json(response, 200, rcaFixture);
  if (path === `${pathToIncident}/topology`) {
    const rootID = "incident:fixture-p1";
    const mine = { id: rootID, name: "api-0", kind: "Pod", platform: "kubernetes",
      incidentId: incidentFixture.id, state: incidentFixture.status, scope: incidentFixture.scope };
    const asset = { id: "asset:host-fixture", name: "业务主机 fixture", kind: "Host", platform: "zabbix",
      scope: incidentFixture.scope };
    return json(response, 200, { root: rootID, nodes: [mine, asset], coverage: "partial", truncated: false,
      edges: [{ source: rootID, target: asset.id, relation: "runs_on", confidence: "confirmed",
        reason: "部署记录核对", actor: "local:admin", recordedAt: incidentFixture.firstSeen }] });
  }
  if (method === "POST" && path === "/health/zabbix/zabbix-fixture/zabbix-fixture-problem/investigate") {
    return json(response, 200, {analysis: "已核对测试证据，需要验证主机内存。", appliedSkills: ["内存排查"]});
  }
  if (path.startsWith("/zabbix/")) {
    const groups = [{ groupid: "200", name: "Windows 应用主机" }];
    const scope = { environmentId: "production", businessId: "ops" };
    const problem = {
      id: "zabbix-fixture-problem", eventId: "511", title: "Windows 内存使用率高", severity: "critical",
      rawSeverity: 4, scope, hosts: [{hostid: "4", name: "WIN-01"}], acknowledged: true, recovered: false,
      startedAt: problemTime, sourceId: "zabbix-fixture",
      originalURL: "https://zabbix.example/tr_events.php?eventid=511&triggerid=40",
    };
    if (path === "/zabbix/scopes" && method === "GET") {
      return json(response, 200, { environments: [
        { id: "production", name: "生产", businesses: [{ id: "ops", name: "运维" }] },
        { id: "testing", name: "测试", businesses: [{ id: "test", name: "测试业务" }] },
      ] });
    }
    if (path === "/zabbix/test" && method === "POST") {
      const input = await readIncidentBody(request);
      if (input.endpoint === "https://blocked.example") {
        return json(response, 403, { error: { code: "ZABBIX_ENDPOINT_NOT_ALLOWED", message: "此 Zabbix 地址未在平台允许列表中。" } });
      }
      if (input.credential?.secret !== "fixture-zabbix-token") {
        return json(response, 422, { error: { message: "Zabbix 认证失败。" } });
      }
      return json(response, 200, { endpoint: "https://zabbix.example/api_jsonrpc.php", version: "6.0.36", groups, draft: "e2e-draft" });
    }
    if (path === "/zabbix/preview" && method === "POST") {
      const input = await readIncidentBody(request);
      if (input.draft !== "e2e-draft" || input.groupIds?.[0] !== "200") return json(response, 400, {});
      return json(response, 200, { hostCount: 1, problemCount: 1, problems: [problem] });
    }
    if (path === "/zabbix/sources") {
      if (method === "GET") return json(response, 200, { items: zabbixSourceFixture ? [zabbixSourceFixture] : [] });
      const input = await readIncidentBody(request);
      if (input.draft !== "e2e-draft" || input.scope?.environmentId !== "production" ||
        input.scope?.businessId !== "ops" || input.name !== "生产运维 Zabbix") return json(response, 400, {});
      zabbixSourceFixture = { id: "zabbix-fixture", name: input.name, endpoint: "https://zabbix.example/api_jsonrpc.php", scope, groups,
        authMethod: "token", upstreamVersion: "6.0.36", enabled: true, version: 1, health: "available",
        environmentName: "生产", businessName: "运维", hostCount: 1, problemCount: 1, syncedAt: new Date().toISOString() };
      return json(response, 201, zabbixSourceFixture);
    }
    if (path === "/zabbix/sources/zabbix-fixture" && zabbixSourceFixture) {
      if (request.headers["if-match"] !== `"${zabbixSourceFixture.version}"`) return json(response, 412, {});
      if (method === "PATCH") {
        const input = await readIncidentBody(request);
        zabbixSourceFixture = { ...zabbixSourceFixture, name: input.name, version: zabbixSourceFixture.version + 1 };
        return json(response, 200, zabbixSourceFixture);
      }
      if (method === "DELETE") {
        zabbixSourceFixture = undefined;
        response.writeHead(204).end();
        return;
      }
    }
    if (path === "/zabbix/problems" && method === "GET") {
      return json(response, 200, { items: zabbixSourceFixture && url.searchParams.get("metadataOnly") !== "true" ? [problem] : [],
        sources: zabbixSourceFixture ? [{ id: "zabbix-fixture", scope, health: "available", hasSnapshot: true,
          environmentName: "生产", businessName: "运维" }] : [], truncated: false });
    }
  }
  if (path === "/observability/sources" && method === "GET") {
    if (observabilityUnavailable) return json(response, 503, { error: { message: "观测数据源暂时无法读取。" } });
    return json(response, 200, { items: observabilityFixture ? [observabilityFixture] : [], legacy: [] });
  }
  if (["/observability/probe", "/observability/sources"].includes(path) && method === "POST") {
    const body = await readIncidentBody(request);
    if (body.kind !== "alertmanager" || body.scope?.environmentId !== "testing" || body.scope?.businessId !== "test" ||
        body.scope?.clusterId !== "test-k8s" || body.label !== "cluster" || body.value !== "test-a" ||
        body.credential?.secret !== "fixture-alertmanager-token") return json(response, 422, {});
    if (path === "/observability/probe") return json(response, 200, {count: 1});
    observabilityFixture = {id:"alertmanager-fixture",kind:body.kind,name:body.name,endpoint:body.endpoint,scope:body.scope,
      auth:body.credential.method,shared:true,enabled:true,version:1,syncedAt:Math.floor(Date.now()/1000)};
    return json(response, 200, observabilityFixture);
  }
  if (path === "/investigations/z-job") return json(response,200,{investigationId:"z-job",incidentId:"z-host",runId:"z-run",state:"succeeded",reused:false});
  if (path === "/investigations" && method === "POST") {
    const ref = await readIncidentBody(request);
    if (ref.source==="zabbix") {
      if (!request.headers["idempotency-key"] || ref.id!=="zabbix-fixture-problem" || ref.sourceId!==zabbixSourceFixture?.id ||
        ref.occurrence!==problemTime || Object.keys(ref).length!==4) return json(response,400,{});
      const metric={...evidence,id:"mem",source:"zabbix",kind:"metric",summary:"Memory utilization = 92 %"};
      const rule={title:"内存压力",source:"zabbix",match:"memory",next:"核对可用内存"};
      const comparison={rule:"snapshot-v1",incidentVersion:2,rejected:0,decision:{...trace,branches:[{rule,matched:["mem"],below:[]}]},
        candidates:[{id:"H1",title:"主机内存压力",support:["mem"],against:[],steps:"核查进程",risk:"业务中断",verify:"占用回落",rollback:"恢复配置",
          score:{mechanism:20,independent:0,timing:10,resource:20,penalty:0,total:50}}]};
      hostRun ??= {id:"z-run",incidentId:"z-host",state:"succeeded",version:3,createdAt:problemTime,actor:"admin",evidence:[metric],
        revisions:[{version:3,at:problemTime,actor:"模型",conclusion:{state:"supported",judgment:"核查内存",references:["mem"],gaps:"进程",next:"查看趋势",comparison}}]};
      return json(response,202,{investigationId:"z-job",incidentId:"z-host",state:"pending",reused:false});
    }
    if (!request.headers["idempotency-key"] || ref.id !== "am-alert" || ref.source !== "alertmanager" ||
      ref.sourceId !== observabilityFixture.id || !ref.occurrence || ref.scope) return json(response,400,{});
    return json(response,202,{investigationId:"job1",incidentId:"fixture-p1",state:"pending",reused:false});
  }
  if (path === "/investigations/job1") return json(response,200,{investigationId:"job1",incidentId:"fixture-p1",runId:"fixture-rca",state:"succeeded",reused:false});
  if (path === "/observability/alerts" && method === "GET") {
    const source = observabilityFixture;
    const included = source && [["environmentId",source.scope.environmentId],["businessId",source.scope.businessId],
      ["clusterId",source.scope.clusterId]].every(([key,value])=>!url.searchParams.has(key)||url.searchParams.get(key)===value);
    const items = included ? [{id:"am-alert",sourceId:source.id,namespace:"orders",title:"GatewayErrors",severity:"warning",rawSeverity:"warning",
      startedAt:new Date().toISOString(),state:"active",scope:source.scope}] : [];
    return json(response, 200, {items, sources: included ? [source] : [], truncated: false});
  }
  if (path === "/observability/dashboards" && method === "GET") return json(response, 200, {items: []});
  if (path === "/datasources") {
    if (method === "GET") return json(response, 200, { items: datasourceFixture ? [datasourceFixture] : [], pagination: {} });
    const body = await readIncidentBody(request);
    if (!body.credentialRef || !body.config.assetIds.includes("10010") ||
        body.config.kind !== "tencent-cvm" || body.config.region !== "ap-guangzhou" || body.config.endpoint) {
      return json(response, 400, {});
    }
    datasourceFixture = { id: "fixture-ds", name: body.name, scope: incidentFixture.scope, config: body.config,
      version: 1, enabled: true, health: "untested", credentialConfigured: true, ingressConfigured: false };
    return json(response, 201, datasourceFixture);
  }
  if (path === "/datasources/fixture-ds/test") {
    if (request.headers["if-match"] !== '"1"') return json(response, 412, {});
    datasourceFixture = { ...datasourceFixture, version: 2, health: "available", message: "已读取配置资产。",
      checkedAt: incidentFixture.firstSeen, syncedAt: incidentFixture.firstSeen };
    return json(response, 200, datasourceFixture);
  }
  if (path === "/datasources/fixture-ds/assets") {
    return json(response, 200, { items: [{ id: "fixture-asset", name: "已同步主机", kind: "Host", state: "monitored",
      observedAt: incidentFixture.firstSeen, externalId: "10010", datasourceId: "fixture-ds" }] });
  }
  if (path === "/policies") {
    if (method === "GET") return json(response, 200, { items: policyFixture ? [policyFixture] : [], pagination: {} });
    const body = await readIncidentBody(request);
    if (!body.enabled || body.template !== "evidence_rca") return json(response, 400, {});
    policyFixture = { ...body, id: "fixture-policy", scope: incidentFixture.scope, version: 1, automationAllowed: true,
      effectiveAt: incidentFixture.firstSeen };
    return json(response, 201, policyFixture);
  }
  if (path === "/policies/fixture-policy/runs") {
    return json(response, 200, { items: [{ incidentId: incidentFixture.id, runId: "fixture-rca",
      version: 1, state: "succeeded", queuedAt: incidentFixture.firstSeen }] });
  }
  if (path.endsWith("/evidence")) {
    return json(response, 200, { items: incidentFixture.sources?.length ? [evidence] : [], pagination: {} });
  }
  if (path.endsWith("/evidence/fixture-event")) {
    return json(response, 200, { ...evidence, signal: { id: "fixture-event", name: "Unhealthy" } });
  }
  return json(response, 404, { error: { message: "unknown fixture route" } });
}

async function readIncidentBody(request) {
  const chunks = [];
  for await (const chunk of request) chunks.push(chunk);
  return JSON.parse(Buffer.concat(chunks).toString("utf8"));
}

function json(response, status, body) {
  response.writeHead(status, { "Content-Type": "application/json" });
  response.end(JSON.stringify(body));
}

function contentType(extension) {
  if (extension === ".html") return "text/html; charset=utf-8";
  if (extension === ".js") return "text/javascript; charset=utf-8";
  if (extension === ".css") return "text/css; charset=utf-8";
  return "application/octet-stream";
}
