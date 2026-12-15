import { bindPagination, renderPagination } from "../../components/pagination.ts";
import { javaSessionTTLLabel, javaSessionTTLMinutes } from "./java-session-ttl.ts";
import type { Cluster, JavaRuntimeInstance, JavaRuntimeInstances, JavaRuntimePolicyStatus, JavaRuntimeSession, JavaRuntimeSessions, ObservabilityAlert } from "../../api/generated.ts";
import { escapeHtml } from "../../components/html.ts";
import { javaRuntimePaths, javaRuntimeView, javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaExecutionReason } from "./java-runtime-capabilities.ts";
import { bindJavaRuntimeOverview, isRecentJavaTask, javaTasksInScope, renderJavaRuntimeOverview } from "./java-runtime-overview.ts";
import { bindJavaRuntimeOperations, renderJavaRuntimeOperations } from "./java-runtime-operations.ts";
import { bindJavaRuntimePolicy, renderJavaRuntimePolicy } from "./java-runtime-policy.ts";
import { bindJavaRuntimeSessions, javaEvidenceMarkup, canChooseJavaRuntime, canStartJavaRuntime, isTerminalSession, javaSessionDate, javaSessionDuration, javaSessionError, javaSessionLabels, renderJavaRuntimeSessions } from "./java-runtime-sessions.ts";

export interface JavaRuntimePage {
  view?: Exclude<keyof typeof javaRuntimePaths, "rules">;
  canManageRules?: boolean;
  canReadOperations?: boolean;
  namespacesError?: string;
  podLabel?: string;
  cluster: string;
  namespace: string;
  limit: number;
  environment?: string;
  cursor?: string;
  clusters?: Cluster[];
  namespaces?: string[];
  result?: JavaRuntimeInstances;
  discoveryError?: string;
  queriedAt?: number;
  cachedResult?: boolean;
  previousCursors?: string[];
  tasks?: JavaRuntimeSession[];
  taskError?: string;
  taskScope?: boolean;
  taskCheckedAt?: number;
  taskFilter?: "active" | "day";
  inventoryQuery?: string;
  inventoryReady?: string;
  inventoryPage?: string;
  inventoryPageSize?: number;
  inventoryFilter?: "all" | "candidate" | "pending";
  overviewPolicy?: JavaRuntimePolicyStatus;
  overviewAlert?: ObservabilityAlert;
  overviewAlertLoaded?: boolean;
  overviewAlertError?: string;
  taskExecutionMode?: JavaRuntimeSessions["executionMode"];
  session?: string;
  template?: string;
}

export function javaRuntimeError(error: unknown): string {
  const status = (error as { status?: number } | null)?.status;
  if (status === 401) return "登录会话已过期，请重新登录。";
  if (status === 403) return "当前账号或集群访问凭据无权读取该命名空间的 Java 实例。";
  if (status === 400) return "发现条件无效。Pod 标签请使用键=值格式，例如 language_type=java。";
  if (status === 404) return "集群或命名空间不存在，或已不可用。";
  if (status === 409) {
    const body = (error as { body?: unknown }).body;
    return typeof body === "string" && (body.includes("规则版本") || body.includes("分页游标"))
      ? "规则、过滤条件或分页游标已变化，请返回第一页重新发现实例。"
      : "该集群暂不支持 Kubernetes Pod 实时发现，请确认集群采用可直连的拉取模式。";
  }
  if (status === 503) return "Kubernetes API 或授权服务暂不可用，请稍后重试。";
  return "Java 实例发现失败，请检查集群连接和 kube-aiops-api 的只读 RBAC。";
}

type QuerySnapshot = Pick<JavaRuntimePage, "cluster" | "namespace" | "environment" | "cursor" | "podLabel" | "limit"> & {
  result: JavaRuntimeInstances;
  queriedAt: number;
  previousCursors?: string[];
};

const cacheKey = "kube-aiops.java-runtime.last-success";
function readQuerySnapshot(viewer: string): QuerySnapshot | undefined {
  if (!viewer) return;
  try {
    const saved = JSON.parse(sessionStorage.getItem(cacheKey) ?? "null");
    if (saved?.viewer === viewer && Number.isFinite(saved.snapshot?.queriedAt) && Array.isArray(saved.snapshot.result?.items)) return saved.snapshot;
  } catch { /* Storage is optional. */ }
}

export function javaRuntimeCachedScopeQuery(): string {
  try {
    const { snapshot } = JSON.parse(sessionStorage.getItem(cacheKey) ?? "{}");
    if (typeof snapshot?.cluster === "string" && typeof snapshot.namespace === "string") {
      return `?${new URLSearchParams({ javaCluster: snapshot.cluster, javaNamespace: snapshot.namespace })}`;
    }
  } catch { /* Storage is optional. */ }
  return "";
}

export function clearJavaRuntimeQuery(): void {
  try { sessionStorage.removeItem(cacheKey); } catch { /* Storage is optional. */ }
}

export function previewJavaRuntimeQuery(hash: string, viewer: string): JavaRuntimePage | undefined {
  const view = javaRuntimeView(hash);
  const cached = readQuerySnapshot(viewer);
  if (!cached || Date.now() - cached.queriedAt > 15 * 60_000 || (view !== "overview" && view !== "instances")) return;
  const query = new URLSearchParams(hash.split("?", 2)[1]);
  if (query.has("cluster") && query.get("cluster") !== cached.cluster) return;
  if (query.has("namespace") && (query.get("namespace") !== cached.namespace || query.get("cluster") !== cached.cluster ||
    (query.get("limit") || "50") !== String(cached.limit) || (query.get("continue") || undefined) !== cached.cursor ||
    (query.get("podLabel") || undefined) !== cached.podLabel)) return;
  if (view === "overview" && (cached.cursor || cached.podLabel || cached.limit !== 50)) return;
  return {
    ...cached, view, cachedResult: true, result: readOnlySnapshot(cached.result),
    ...inventoryPaging(query),
    inventoryFilter: readInventoryFilter(query.get("filter")),
  };
}

const defaultRowPageSize = 10;
const maxRowPageSize = 100;
function positiveInteger(value: string | null | undefined, fallback: number, max = Number.MAX_SAFE_INTEGER): number {
  const number = Number(value);
  return value && /^\d+$/.test(value) && Number.isSafeInteger(number) && number > 0 && number <= max ? number : fallback;
}

function inventoryPaging(query: URLSearchParams) {
  const ready = query.get("ready");
  return {
    inventoryPage: query.get("instancePage") ?? undefined,
    inventoryPageSize: positiveInteger(query.get("instanceSize"), defaultRowPageSize, maxRowPageSize),
    inventoryQuery: (query.get("instanceQuery") ?? "").slice(0, 120),
    inventoryReady: ready === "ready" || ready === "waiting" ? ready : "",
  };
}

function replaceJavaListAddress(path: string, params: URLSearchParams): void {
  const next = params.size ? `${path}?${params}` : path;
  if (location.hash !== next) history.replaceState(history.state, "", next);
}

function readInventoryFilter(value: string | null): JavaRuntimePage["inventoryFilter"] {
  return value === "all" || value === "candidate" || value === "pending" ? value : undefined;
}

function readOnlySnapshot(result: JavaRuntimeInstances): JavaRuntimeInstances {
  return { ...result, sessionCreate: false };
}

export async function loadJavaRuntimePage(hash: string, viewer = "", canRemember = () => true, cacheAuthorized = false): Promise<JavaRuntimePage> {
  const query = new URLSearchParams(hash.split("?", 2)[1]);
  const requested = javaRuntimeView(hash);
  const view = requested === "rules" ? "overview" : requested ?? "overview";
  const cached = cacheAuthorized && (view === "overview" || view === "instances" || view === "policy") ? readQuerySnapshot(viewer) : undefined;
  const restoring = Boolean(cached && query.size === 0);
  if (cached && restoring) {
    const restored = new URLSearchParams({ cluster: cached.cluster, namespace: cached.namespace });
    if (view === "instances") {
      restored.set("limit", String(cached.limit));
      if (cached.podLabel) restored.set("podLabel", cached.podLabel);
      if (cached.cursor) restored.set("continue", cached.cursor);
    }
    if (cached.environment) restored.set("environment", cached.environment);
    for (const [key, value] of restored) query.set(key, value);
  }
  const rawLimit = Number(query.get("limit") || 50);
  const id = query.get("session") ?? "";
  const filter = query.get("filter");
  const page: JavaRuntimePage = {
    view,
    cluster: query.get("cluster")?.trim() || "local",
    namespace: query.get("namespace")?.trim() || "",
    environment: query.get("environment") ?? "",
    cursor: view === "instances" ? query.get("continue") || undefined : undefined,
    podLabel: view === "instances" ? query.get("podLabel") || undefined : undefined,
    limit: view === "instances" && Number.isInteger(rawLimit) && rawLimit >= 1 && rawLimit <= 200 ? rawLimit : 50,
    ...inventoryPaging(query),
    inventoryFilter: readInventoryFilter(filter),
    taskScope: query.has("cluster") && query.has("namespace"),
    taskFilter: filter === "active" || filter === "day" ? filter : undefined,
    session: /^[a-f0-9]{32}$/.test(id) ? id : undefined,
    template: query.get("template") ?? undefined,
  };
  if (view === "workbench") return page;

  const { apiClient } = await import("../../api/client.ts");
  const loadClusters = () => (view === "policy" ? apiClient.listClusters() : apiClient.listJavaRuntimeClusters())
    .then((result) => { page.clusters = result.items; }).catch(() => { page.clusters = []; });
  const loadNamespaces = () => apiClient.listJavaRuntimeNamespaces({ cluster: page.cluster, purpose: view === "operations" ? "audit" : undefined }).then((result) => {
    page.namespaces = result.items.map(({ name }) => name);
    if (page.namespace && !page.namespaces.includes(page.namespace)) {
      page.discoveryError = "当前账号无权读取该命名空间，或该命名空间尚未配置归属。";
      page.namespace = "";
      page.cursor = undefined;
      if (canRemember() && (view === "overview" || view === "instances")) clearJavaRuntimeQuery();
    }
  }, () => {
    page.namespaces = [];
    page.namespacesError = "暂时无法读取命名空间归属，请刷新重试。";
    page.namespace = "";
  });
  if (view === "policy" || view === "operations") {
    await Promise.all([loadClusters(), loadNamespaces()]);
    return page;
  }
  const tasks = apiClient.listJavaRuntimeSessions({ limit: 100 }).then(
    (result) => { page.tasks = result.items; page.taskExecutionMode = result.executionMode; page.taskCheckedAt = Date.now(); },
    (error: unknown) => {
      const status = (error as { status?: number } | null)?.status;
      page.taskError = status === 401 || status === 403 ? javaSessionError(error) : "暂时无法读取诊断任务，请刷新列表重试。";
    },
  );
  if (view === "history") {
    await tasks;
    return page;
  }

  const clusters = loadClusters();
  await loadNamespaces();
  if (view === "overview" && !query.has("namespace") && !page.discoveryError) page.namespace = page.namespaces?.[0] ?? "";
  const scope = { cluster: page.cluster, namespace: page.namespace };
  const overview = view === "overview" && page.namespace ? Promise.allSettled([
    apiClient.getJavaRuntimePolicy(scope).then(result => { page.overviewPolicy = result; }),
    apiClient.listObservabilityAlerts({ clusterId: scope.cluster }).then(result => {
      page.overviewAlertLoaded = true;
      page.overviewAlert = result.items
        .filter(alert => alert.state === "active" && alert.javaSuggestion && alert.sourceId &&
          alert.namespace === scope.namespace && alert.scope.clusterId === scope.cluster)
        .sort((a, b) => b.startedAt.localeCompare(a.startedAt))[0];
    }, (error: unknown) => {
      page.overviewAlertError = (error as { status?: number })?.status === 403
        ? "当前账号无权查看告警。" : "暂时无法读取告警，可刷新范围状态后重试。";
    }),
  ]) : undefined;
  await Promise.all([
    overview,
    tasks,
    clusters,
    page.namespace ? apiClient.listJavaRuntimeInstances({
      cluster: page.cluster, namespace: page.namespace, limit: page.limit, podLabel: page.podLabel, continue: page.cursor,
    }).catch((error: unknown) => {
      if (!restoring || !page.cursor || (error as { status?: number } | null)?.status !== 409) throw error;
      page.cursor = undefined;
      return apiClient.listJavaRuntimeInstances({ cluster: page.cluster, namespace: page.namespace, limit: page.limit, podLabel: page.podLabel });
    }).then((result) => {
      page.result = result;
      page.queriedAt = Date.now();
      if (cached && page.cursor && cached.cluster === page.cluster && cached.namespace === page.namespace &&
        cached.limit === page.limit && cached.podLabel === page.podLabel) {
        const previous = cached.previousCursors ?? [];
        const priorIndex = previous.indexOf(page.cursor);
        page.previousCursors = priorIndex >= 0 ? previous.slice(0, priorIndex) : page.cursor === cached.cursor ? previous :
          page.cursor === cached.result.continueToken ? [...previous, cached.cursor ?? ""].slice(-32) : undefined;
      }
      const preserveInstanceQuery = view === "overview" && cached?.cluster === page.cluster && cached.namespace === page.namespace &&
        Boolean(cached.podLabel || cached.cursor || cached.limit !== page.limit);
      if (viewer && canRemember() && !preserveInstanceQuery && (view === "overview" || view === "instances")) {
        const { cluster, namespace, environment, cursor, podLabel, limit, queriedAt, previousCursors } = page;
        try { sessionStorage.setItem(cacheKey, JSON.stringify({ viewer, snapshot: { cluster, namespace, environment, cursor, podLabel, limit, queriedAt, previousCursors, result } })); }
        catch { /* Storage is optional. */ }
      }
    }, (error: unknown) => {
      page.discoveryError = javaRuntimeError(error);
      const status = (error as { status?: number } | null)?.status;
      if (canRemember() && (status === 401 || status === 403)) clearJavaRuntimeQuery();
      if (cached && cached.cluster === page.cluster && cached.namespace === page.namespace &&
        cached.limit === page.limit && cached.podLabel === page.podLabel && cached.cursor === page.cursor &&
        Date.now() - cached.queriedAt <= 15 * 60_000 && (!status || status >= 500)) {
        page.result = readOnlySnapshot(cached.result);
        page.queriedAt = cached.queriedAt;
        page.cachedResult = true;
      }
    }) : undefined,
  ]);
  return page;
}

const copy = {
  overview: ["", "运行总览", "查看 Java 发现结果、诊断进度和当前范围的阻塞。"],
  instances: ["", "JVM 实例", "按 Pod 和容器定位应用，在授权命名空间内发起诊断。浏览列表时只执行只读查询。"],
  history: ["", "诊断任务", "查看既有诊断任务、失败原因和已保存的证据。"],
  policy: ["", "运行策略", "查看当前范围的发现、执行和调查能力。策略设置影响新会话。"],
  operations: ["", "JVM 操作记录", "按范围查看操作人、目标 JVM、执行命令和结果。"],
  workbench: ["", "会话诊断", "跟踪会话状态，执行诊断模板并查看证据。"],
};

function scopedLink(page: JavaRuntimePage, view: "overview" | "instances" | "history" | "policy" | "rules" | "operations", cursor?: string, filter?: string): string {
  const query = new URLSearchParams({ cluster: page.cluster });
  if (view === "instances") {
    query.set("limit", String(page.limit));
    if (page.inventoryPageSize && page.inventoryPageSize !== defaultRowPageSize) query.set("instanceSize", String(page.inventoryPageSize));
    if (page.inventoryQuery) query.set("instanceQuery", page.inventoryQuery);
    if (page.inventoryReady && filter !== "pending") query.set("ready", page.inventoryReady);
    if (page.inventoryPage && page.inventoryPage !== "1") query.set("instancePage", page.inventoryPage);
  }
  if (page.environment) query.set("environment", page.environment);
  if (page.namespace) query.set("namespace", page.namespace);
  if (page.podLabel && (view === "instances" || view === "overview")) query.set("podLabel", page.podLabel);
  if (cursor) query.set("continue", cursor);
  if (filter) query.set("filter", filter);
  return `${javaRuntimePaths[view]}?${query}`;
}

function options(items: string[], selected = "", first = ""): string {
  return [first ? `<option value="">${escapeHtml(first)}</option>` : "", ...items.map((item) =>
    `<option value="${escapeHtml(item)}"${item === selected ? " selected" : ""}>${escapeHtml(item)}</option>`)].join("");
}

function renderFilters(page: JavaRuntimePage): string {
  const environments = [...new Set((page.clusters ?? []).flatMap((cluster) => cluster.environment ? [cluster.environment] : []))].sort();
  const limits = [...new Set([25, 50, 100, page.limit])].sort((a, b) => a - b).map(String);
  const overview = page.view === "overview";
  return `<div class="java-runtime-filter${overview ? " java-overview-scope" : ""}">
    <form data-java-runtime-filter aria-label="JVM 查询范围">
      <label>环境<select name="environment"${environments.length ? "" : " disabled"}>${options(environments, page.environment, "全部环境")}</select></label>
      <label>集群${overview ? `<select name="cluster" required>${options((page.clusters ?? []).filter(item => !page.environment || item.environment === page.environment).map(item => item.id), page.cluster, "请选择集群")}</select>` :
        `<input name="cluster" required maxlength="128" value="${escapeHtml(page.cluster)}" list="java-clusters">`}</label>
      <datalist id="java-clusters"></datalist>
      <label>命名空间<select name="namespace" id="java-namespaces" required${page.namespaces?.length ? "" : " disabled"}>${options(page.namespaces ?? [], page.namespace, "请选择命名空间")}</select></label>
      ${page.view === "policy" || overview ? "" : `<label>Pod 标签过滤<input name="podLabel" maxlength="382" placeholder="language_type=java" value="${escapeHtml(page.podLabel ?? "")}" pattern="[^=,]+=[^=,]*"></label>`}
      ${page.view === "policy" || overview ? "" : `<label>每批扫描 Pod 数<select name="limit">${options(limits, String(page.limit))}</select></label>`}
      <button class="button" type="submit" ${page.namespaces?.length ? "" : "disabled"}>${page.view === "policy" ? "刷新状态" : overview ? "刷新范围状态" : "查询实例"}</button>
    </form>
    <div class="java-runtime-scope-meta">
      <p class="muted" role="status" data-java-scope-notice>${page.namespacesError ?? (page.namespaces?.length === 0 ? "该集群暂无已归属且获授权的命名空间。" : "仅显示已归属且获授权的命名空间。")}</p>
      ${overview && page.queriedAt && page.result ? `<p class="muted" role="status">${page.cachedResult ? "上次成功查询" : "最近刷新"} · ${escapeHtml(page.result.cluster)} / ${escapeHtml(page.result.namespace)} · ${escapeHtml(javaSessionDate(new Date(page.queriedAt).toISOString()))}${page.cachedResult && !page.discoveryError ? " · 正在后台刷新" : ""}</p>` : ""}
    </div>
  </div>`;
}

function renderInventorySearch(page: JavaRuntimePage, pending: boolean): string {
  return `<div class="java-runtime-filter java-runtime-search">
    <label>搜索<input type="search" data-java-search maxlength="120" value="${escapeHtml(page.inventoryQuery ?? "")}" placeholder="${pending ? "搜索本批 Pod 或容器" : "搜索本批服务或 Pod"}"></label>
    ${pending ? "" : `<label>容器就绪状态<select data-java-ready><option value="">全部状态</option><option value="ready"${page.inventoryReady === "ready" ? " selected" : ""}>已就绪</option><option value="waiting"${page.inventoryReady === "waiting" ? " selected" : ""}>未就绪</option></select></label>`}
  </div>`;
}

function taskForInstance(tasks: JavaRuntimeSession[], item: JavaRuntimeInstance, result: JavaRuntimeInstances): JavaRuntimeSession | undefined {
  const matches = tasks.filter(({ target }) => target.cluster === result.cluster && target.namespace === result.namespace &&
    target.pod === item.pod && target.podUid === item.podUid && target.container === item.container && target.containerId === item.containerId);
  return matches.find((task) => !isTerminalSession(task.state)) ?? matches[0];
}

function renderRows(page: JavaRuntimePage, result: JavaRuntimeInstances): string {
  const filter = page.inventoryFilter;
  const pending = filter === "pending";
  const candidates = pending ? [] : result.items;
  const unresolved = filter === "all" || pending ? result.unresolvedItems ?? [] : [];
  if (!candidates.length && !unresolved.length) {
    if (pending) return `<p class="muted java-runtime-message">${result.unresolved ? "当前 API 未提供待定位容器明细。" : "当前扫描批次没有待定位容器。"}${result.continueToken ? "可查看下一页。" : ""}</p>`;
    const hint = result.continueToken ? "可查看下一页。" : "请核对命名空间及 Pod 的 Java 标签。多容器 Pod 需明确指定 Java 业务容器。";
    return `<p class="muted java-runtime-message">当前扫描批次没有发现 Java 容器。${hint}</p>`;
  }
  return `<div class="table-wrap"><table aria-label="Java JVM 候选实例">
    <thead><tr><th>服务 / Pod</th><th>容器 / 节点</th><th>容器状态</th><th>操作</th></tr></thead>
    <tbody>${candidates.map((item, index) => {
      const workload = item.ownerName || item.pod;
      const identity = [workload, item.pod, item.container, result.cluster, result.namespace].join(" ").toLowerCase();
      const active = page.cachedResult ? undefined : taskForInstance(page.tasks ?? [], item, result);
      const action = active && !isTerminalSession(active.state)
        ? `<a class="button" href="${escapeHtml(javaWorkbenchLink(active.id))}">继续诊断</a>`
        : canChooseJavaRuntime(result, item)
          ? `<button class="button" type="button" data-java-session-create="${index}">发起诊断</button>` : "";
      return `<tr data-java-instance data-search="${escapeHtml(identity)}" data-ready="${item.ready ? "ready" : "waiting"}">
        <td><strong>${escapeHtml(workload)}</strong><br><span class="muted">${escapeHtml(item.pod)}</span></td>
        <td>${escapeHtml(item.container)}<br><span class="muted">${escapeHtml(item.node || "未知")}</span></td>
        <td><span class="status-pill ${item.ready ? "success" : "warning"}">${item.ready ? "已就绪" : "未就绪"}</span></td>
        <td><div class="java-row-actions"><button type="button" class="button secondary" data-java-instance-open="${index}">详情</button>${action}</div></td>
      </tr>`;
    }).join("")}${unresolved.map((item, index) => `<tr data-java-instance data-search="${escapeHtml([item.pod, item.container].join(" ").toLowerCase())}">
      <td><strong>${escapeHtml(item.pod)}</strong></td><td>${escapeHtml(item.container)}<br><span class="muted">${escapeHtml(item.node || "未知")}</span></td>
      <td><span class="status-pill warning">待定位</span></td>
      <td><button type="button" class="button secondary" data-java-instance-open="${candidates.length + index}">查看详情</button></td>
    </tr>`).join("")}</tbody>
  </table></div><p class="muted java-runtime-message" data-java-no-matches hidden>本批没有匹配项。可清除筛选或继续扫描下一批。</p>`;
}

function executionMessage(result: JavaRuntimeInstances, item: JavaRuntimeInstance): string {
  if (canStartJavaRuntime(result, item)) return "当前范围允许发起诊断，实际 Attach 条件由服务端在执行时验证。";
  const targetReasons = {
    HOST_NETWORK: "此 Pod 使用主机网络，无法发起诊断。",
    CONTAINER_NOT_RUNNING: "目标容器尚未运行或正在退出。",
    RUN_AS_USER_REQUIRED: "请在 Pod 或容器的安全上下文中显式配置 runAsUser。",
    NON_ROOT_REQUIRED: "常规诊断需要非 root 的 JVM 运行身份。",
  };
  if (item.attachBlocker) return targetReasons[item.attachBlocker];
  if (result.executionReason && result.executionReason !== "AVAILABLE") return javaExecutionReason(result);
  return "当前目标不可发起诊断，请核对容器运行状态和会话权限。";
}

function instanceDetails(page: JavaRuntimePage, result: JavaRuntimeInstances): string {
  return result.items.map((item, index) => {
    const task = taskForInstance(page.tasks ?? [], item, result);
    const fields = [
      ["集群 / Namespace", `${result.cluster} / ${result.namespace}`],
      ["Workload", [item.ownerKind, item.ownerName].filter(Boolean).join(" / ") || "—"],
      ["Pod UID", item.podUid], ["容器", item.container], ["Container ID", item.containerId || "尚无运行时 ID"],
      ["节点", item.node || "—"], ["镜像", item.image || "—"],
      ["Pod 状态", `${item.phase || "Unknown"} · ${item.ready ? "Ready" : "Not Ready"}`],
      ["重启次数", String(item.restartCount)], ["容器启动时间", item.startedAt ? javaSessionDate(item.startedAt) : "—"],
      ["识别依据", item.ruleName ?? { annotation: "Java 应用注解", custom: "自定义规则", image: "Java 镜像特征", command: "Java 启动命令", "environment-name": "JVM 环境变量名称", label: "Pod 标签 language_type=java" }[item.detection]],
    ];
    return `<dialog class="java-runtime-dialog java-runtime-drawer" data-java-instance-detail="${index}" aria-labelledby="java-instance-title-${index}">
      <div class="java-session-heading"><h2 id="java-instance-title-${index}">${escapeHtml(item.pod)}</h2><form method="dialog"><button class="button secondary">关闭</button></form></div>
      <h3>实例身份</h3><dl class="java-runtime-details">${fields.map(([key, value]) => `<dt>${key}</dt><dd>${escapeHtml(value ?? "—")}</dd>`).join("")}</dl>
      <h3>诊断能力</h3><p>${escapeHtml(executionMessage(result, item))}</p>
      <div class="java-session-actions">
        ${task && !isTerminalSession(task.state)
          ? `<a class="button" href="${escapeHtml(javaWorkbenchLink(task.id))}">继续诊断</a>`
          : `${canChooseJavaRuntime(result, item) ? `<button class="button" type="button" data-java-session-create="${index}">发起 JVM 诊断</button>` : ""}
            ${task ? `<a class="button secondary" href="${escapeHtml(javaWorkbenchLink(task.id))}">查看关联任务</a>` : ""}`}
      </div>
    </dialog>`;
  }).join("");
}

function hTTLPolicy(page: JavaRuntimePage): string {
  const params = new URLSearchParams({ tab: "ttl" });
  if (page.taskScope && page.namespace) {
    params.set("cluster", page.cluster);
    params.set("namespace", page.namespace);
  }
  return escapeHtml(`${javaRuntimePaths.policy}?${params}`);
}

function renderTasks(page: JavaRuntimePage): string {
  const scoped = page.taskScope && Boolean(page.namespace);
  const tasks = javaTasksInScope(page);
  const clusters = [...new Set(tasks?.map(({ target }) => target.cluster))].sort();
  const executionNotice = page.taskExecutionMode === "UNCONFIGURED"
    ? "当前未配置 Java 诊断执行服务。可以查看已有任务及证据。"
    : page.taskExecutionMode === "RECOVERY_ONLY"
      ? "当前运行时处于仅恢复模式。可以查阅已有任务及证据，暂时无法启动新诊断。"
      : "";
  return `<section class="panel table-panel java-runtime-table java-task-table">
    <div class="panel-heading java-session-heading"><h2>我的诊断任务</h2>
      <div class="java-row-actions"><a class="button secondary" href="${hTTLPolicy(page)}">会话有效期</a><a class="button secondary" href="${escapeHtml(scoped ? scopedLink(page, "history", undefined, page.taskFilter) : javaRuntimePaths.history)}" data-java-refresh>刷新列表</a></div></div>
    ${scoped ? `<p class="muted java-runtime-message">当前范围 · ${escapeHtml(page.cluster)} / ${escapeHtml(page.namespace)} · <a href="${javaRuntimePaths.history}">查看全部范围</a></p>` : ""}
    ${executionNotice ? `<p class="muted java-runtime-message">${executionNotice}</p>` : ""}
    ${page.tasks?.length === 100 ? '<p class="muted java-runtime-message">分页与筛选覆盖最近读取的 100 条任务。</p>' : ""}
    ${page.taskError ? `<p role="status" class="java-runtime-message">${escapeHtml(page.taskError)}</p>` : `<div class="java-runtime-filter java-runtime-search">
        <label>状态<select data-task-state><option value="">全部状态</option><option value="ongoing"${page.taskFilter === "active" ? " selected" : ""}>进行中</option><option value="day"${page.taskFilter === "day" ? " selected" : ""}>近 24 小时</option>${Object.entries(javaSessionLabels).filter(([state]) => isTerminalSession(state)).map(([state, label]) => `<option value="${state}">${label}</option>`).join("")}</select></label>
        <label>集群<select data-task-cluster>${options(clusters, "", "全部集群")}</select></label>
        <label>搜索<input type="search" data-task-search maxlength="120" placeholder="任务 ID / Pod / 容器"></label></div>
        ${tasks.length ? `<div class="table-wrap"><table aria-label="Java 诊断任务">
          <thead><tr><th>任务 ID</th><th>目标 JVM</th><th>开始时间</th><th>实际耗时</th><th>会话有效期</th><th>到期时间</th><th>状态</th><th>操作</th></tr></thead>
          <tbody>${tasks.map((task) => `<tr data-java-task data-recent="${isRecentJavaTask(task, page.taskCheckedAt ?? Date.now())}" data-state="${task.state}" data-cluster="${escapeHtml(task.target.cluster)}" data-search="${escapeHtml(`${task.id} ${task.target.pod} ${task.target.container} ${task.target.cluster} ${task.target.namespace}`.toLowerCase())}">
            <td data-label="任务 ID"><code title="${escapeHtml(task.id)}">${escapeHtml(task.id.slice(0, 12))}</code></td>
            <td data-label="目标 JVM"><strong>${escapeHtml(task.target.pod)} / ${escapeHtml(task.target.container)}</strong><br><span class="muted">${escapeHtml(task.target.cluster)} / ${escapeHtml(task.target.namespace)}</span></td>
            <td data-label="开始时间">${javaSessionDate(task.createdAt)}</td>
            <td data-label="实际耗时">${javaSessionDuration(task)}</td>
            <td data-label="会话有效期" title="配置来源 · ${escapeHtml(javaSessionTTLLabel(task.ttlPolicy))}">${javaSessionTTLMinutes(task)}</td>
            <td data-label="到期时间">${javaSessionDate(task.expiresAt)}</td>
            <td data-label="状态"><span class="status-pill ${task.state === "FAILED" ? "danger" : isTerminalSession(task.state) ? "" : "warning"}">${javaSessionLabels[task.state]}</span></td>
            <td data-label="操作"><div class="java-row-actions"><a class="button ${isTerminalSession(task.state) ? "secondary" : ""}" href="${escapeHtml(javaWorkbenchLink(task.id))}">${isTerminalSession(task.state) ? "查看结果" : "继续诊断"}</a>
              <button class="button secondary" type="button" data-java-task-detail="${escapeHtml(task.id)}">${task.state === "FAILED" ? "错误详情" : "详情"}</button></div></td>
          </tr>`).join("")}</tbody>
        </table></div>` : '<p class="muted java-runtime-message">暂无诊断任务。</p>'}
        <div class="java-task-pagination" data-task-pagination></div>`
    }</section>`;
}

function unresolvedDetails(page: JavaRuntimePage, result: JavaRuntimeInstances, offset: number): string {
  return (result.unresolvedItems ?? []).map((item, index) => `<dialog class="java-runtime-dialog java-runtime-drawer" data-java-instance-detail="${offset + index}" aria-labelledby="java-pending-title-${index}">
    <div class="java-session-heading"><h2 id="java-pending-title-${index}">待定位容器</h2><form method="dialog"><button class="button secondary">关闭</button></form></div>
    <dl class="java-runtime-details"><dt>范围</dt><dd>${escapeHtml(result.cluster)} / ${escapeHtml(result.namespace)}</dd><dt>Pod</dt><dd>${escapeHtml(item.pod)}</dd>
      <dt>容器 / 节点</dt><dd>${escapeHtml(item.container)} / ${escapeHtml(item.node || "未知")}</dd></dl>
    <p>缺少明确的 Java 业务容器识别依据。请核对容器角色和识别规则，再刷新发现。</p>
    ${page.canManageRules ? `<a class="button secondary" href="${escapeHtml(scopedLink(page, "rules"))}">查看识别规则</a>` : ""}
  </dialog>`).join("");
}

export function renderJavaRuntimePage(page: JavaRuntimePage): string {
  const view = page.view ?? "instances";
  const [eyebrow, title, description] = copy[view];
  const pending = page.inventoryFilter === "pending";
  const mixed = page.inventoryFilter === "all";
  const inventoryLabel = pending ? "待定位" : mixed ? "结果" : "候选";
  const inventoryCount = (pending ? 0 : page.result?.items.length ?? 0) +
    (pending || mixed ? page.result?.unresolvedItems?.length ?? 0 : 0);
  const canChoose = view === "instances" && !pending && page.result?.items.some((item) => page.result && canChooseJavaRuntime(page.result, item));
  const start = canChoose
    ? `<button class="button" type="button" data-java-start>发起诊断</button>`
    : `<a class="button" href="${escapeHtml(scopedLink(page, "instances"))}">选择诊断目标</a>`;
  const operations = page.canReadOperations
    ? `<a class="button secondary" href="${escapeHtml(scopedLink(page, "operations"))}">JVM 操作记录</a>` : "";
  const actions = {
    overview: "",
    instances: `<a class="button secondary" href="${escapeHtml(scopedLink(page, "overview"))}">返回总览</a>${page.canManageRules ? `<a class="button secondary" href="${escapeHtml(scopedLink(page,"rules"))}">识别规则</a>` : ""}<button class="button secondary" type="button" data-java-refresh>刷新实例</button>${operations}${canChoose ? start : ""}`,
    history: start + operations,
    operations: `<a class="button secondary" href="${javaRuntimePaths.instances}">返回 JVM 实例</a>`,
    policy: `<a class="button secondary" href="${escapeHtml(scopedLink(page, "instances"))}">返回 JVM 实例</a>`,
    workbench: `<a class="button secondary" href="${javaRuntimePaths.history}" data-session-back>返回诊断任务</a>`,
  };
  return `<div class="java-runtime-page">
    <header class="java-runtime-head"><div>${eyebrow ? `<p class="java-runtime-eyebrow">${eyebrow}</p>` : ""}<h1>${title}</h1><p>${description}</p></div>
      ${actions[view] ? `<div class="java-session-actions">${actions[view]}</div>` : ""}</header>
    ${view === "workbench" ? (page.session ? renderJavaRuntimeSessions("workbench") : '<div class="state-card">会话链接格式无效，请从诊断任务打开。</div>')
      : view === "policy" ? `<section class="panel java-runtime-query">${renderFilters(page)}</section>
        ${renderJavaRuntimePolicy(page)}`
      : view === "history" ? renderTasks(page)
      : view === "operations" ? renderJavaRuntimeOperations(page)
      : `<section class="panel java-runtime-query">${renderFilters(page)}
          ${view !== "overview" && page.queriedAt && page.result ? `<p class="muted java-runtime-message" role="status">${page.cachedResult ? "上次成功查询" : "查询时间"} · ${escapeHtml(page.result.cluster)} / ${escapeHtml(page.result.namespace)} · ${escapeHtml(javaSessionDate(new Date(page.queriedAt).toISOString()))}${page.cachedResult && !page.discoveryError ? " · 正在后台刷新" : ""}</p>` : ""}
          ${page.discoveryError ? `<p role="status" class="java-runtime-message">${escapeHtml(page.discoveryError)}${page.cachedResult ? " 正在显示上次成功结果。" : ""} <button type="button" class="button secondary" data-java-refresh>重试查询</button></p>` : ""}
        </section>
        ${view === "overview" ? renderJavaRuntimeOverview(page, (target, filter) => scopedLink(page, target, undefined, filter)) :
        `<section class="panel java-runtime-workspace" aria-label="JVM 工作区">
        <section class="table-panel java-runtime-table" id="java-inventory-panel"><div class="panel-heading java-inventory-heading"><div><h2>${pending ? "业务容器待定位" : mixed ? "JVM 候选与待定位容器" : "JVM 候选实例"}</h2>${page.result ? `<p class="muted" data-java-inventory-count>本批 ${inventoryCount} 个${inventoryLabel}</p>` : ""}</div>
          <div class="java-runtime-filter java-runtime-search"><label>发现结果<select data-java-inventory-filter>
            ${Object.entries({ all: "全部", candidate: "Java 候选", pending: "业务容器待定位" }).map(([value, label]) =>
              `<option value="${value}"${value === (page.inventoryFilter ?? "candidate") ? " selected" : ""}>${label}</option>`).join("")}
          </select></label></div>
          ${page.result ? renderInventorySearch(page, pending) : ""}</div>
          ${page.result ? renderRows(page, page.result) : page.discoveryError ? "" :
            '<p class="muted java-runtime-message">选择诊断范围后查询当前命名空间中的 Java 候选容器。</p>'}
          ${page.result?.scannedPods !== undefined ? `<p class="muted java-runtime-message">本批扫描 ${page.result.scannedPods} 个 Pod · ${page.result.items.length} 个候选 · ${page.result.unresolved ?? 0} 个容器待定位 · ${page.result.ruleVersion ? `规则 v${page.result.ruleVersion}` : "内置规则"}</p>` : ""}
          ${page.result ? '<div class="java-instance-pagination" data-java-instance-pagination></div>' : ""}
        </section>
        </section>
        ${page.result && !pending ? instanceDetails(page, page.result) : ""}
        ${page.result && (pending || mixed) ? unresolvedDetails(page, page.result, pending ? 0 : page.result.items.length) : ""}
        ${canChoose ? renderJavaRuntimeSessions("create") : ""}`}`}
    ${page.tasks?.length ? `<dialog class="java-runtime-dialog java-runtime-drawer" data-java-task-drawer aria-labelledby="java-task-title">
      <div class="java-session-heading"><h2 id="java-task-title">诊断任务详情</h2><form method="dialog"><button class="button secondary">关闭</button></form></div>
      <div data-java-task-info></div><h3>已有证据</h3><div data-java-task-evidence role="status"></div></dialog>` : ""}
  </div>`;
}

function bindTaskDetails(root: HTMLElement, tasks: JavaRuntimeSession[]): void {
  const dialog = root.querySelector<HTMLDialogElement>("[data-java-task-drawer]");
  const info = dialog?.querySelector<HTMLElement>("[data-java-task-info]");
  const evidence = dialog?.querySelector<HTMLElement>("[data-java-task-evidence]");
  if (!dialog || !info || !evidence) return;
  let generation = 0;
  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-java-task-detail]")) {
    button.addEventListener("click", async () => {
      const task = tasks.find(({ id }) => id === button.dataset.javaTaskDetail);
      if (!task) return;
      const selected = ++generation;
      info.innerHTML = `<dl class="java-runtime-details"><dt>目标</dt><dd>${escapeHtml(task.target.pod)} / ${escapeHtml(task.target.container)}</dd>
        <dt>范围</dt><dd>${escapeHtml(task.target.cluster)} / ${escapeHtml(task.target.namespace)}</dd>
        <dt>状态</dt><dd>${javaSessionLabels[task.state]}</dd>
        <dt>实际耗时</dt><dd>${javaSessionDuration(task)}</dd><dt>会话有效期</dt><dd>${javaSessionTTLMinutes(task)}</dd>
        <dt>配置来源</dt><dd>${escapeHtml(javaSessionTTLLabel(task.ttlPolicy))}</dd><dt>到期时间</dt><dd>${javaSessionDate(task.expiresAt)}</dd>
        ${task.debugImage ? `<dt>固定镜像</dt><dd>v${task.debugImage.revision} · ${escapeHtml(task.debugImage.image)}</dd>` : ""}
        ${task.errorCode ? `<dt>失败原因</dt><dd>${escapeHtml(javaSessionError({ body: { error: { code: task.errorCode } } }))}</dd>` : ""}</dl>
        <a class="button secondary" href="${escapeHtml(javaWorkbenchLink(task.id))}">打开工作台</a>`;
      evidence.textContent = "正在读取已有证据…";
      dialog.showModal();
      try {
        const { apiClient } = await import("../../api/client.ts");
        const result = await apiClient.listJavaRuntimeEvidence({ id: task.id });
        if (selected === generation && dialog.open && dialog.isConnected) evidence.innerHTML = javaEvidenceMarkup(result.items, false);
      } catch (error) {
        if (selected === generation && dialog.open && dialog.isConnected) evidence.textContent = javaSessionError(error);
      }
    });
  }
  dialog.addEventListener("close", () => { generation++; evidence.replaceChildren(); });
}

function bindHistory(root: HTMLElement, pageData: JavaRuntimePage): void {
  const rows = [...root.querySelectorAll<HTMLTableRowElement>("[data-java-task]")];
  const state = root.querySelector<HTMLSelectElement>("[data-task-state]");
  const cluster = root.querySelector<HTMLSelectElement>("[data-task-cluster]");
  const search = root.querySelector<HTMLInputElement>("[data-task-search]");
  const pager = root.querySelector<HTMLElement>("[data-task-pagination]");
  if (!state || !cluster || !search || !pager) return;
  const [path = javaRuntimePaths.history, queryString] = location.hash.split("?", 2);
  const params = new URLSearchParams(queryString);
  const taskState = params.get("taskState");
  const taskCluster = params.get("taskCluster");
  if (taskState === "all") state.value = "";
  else if (taskState && [...state.options].some(option => option.value === taskState)) state.value = taskState;
  if (taskCluster && [...cluster.options].some(option => option.value === taskCluster)) cluster.value = taskCluster;
  search.value = (params.get("taskSearch") ?? "").slice(0, 120);
  let pageSize = positiveInteger(params.get("taskSize"), defaultRowPageSize, maxRowPageSize);
  let page = positiveInteger(params.get("taskPage"), 1);
  function render(save = false): void {
    if (!state || !cluster || !search || !pager) return;
    const query = search.value.trim().toLowerCase();
    const matches = rows.filter(({ dataset }) =>
      (!state.value || (state.value === "ongoing" ? !isTerminalSession(dataset.state ?? "") : state.value === "day" ? dataset.recent === "true" : dataset.state === state.value)) &&
      (!cluster.value || dataset.cluster === cluster.value) && dataset.search?.includes(query));
    page = Math.min(page, Math.max(1, Math.ceil(matches.length / pageSize)));
    const shown = new Set(matches.slice((page - 1) * pageSize, page * pageSize));
    for (const row of rows) row.hidden = !shown.has(row);
    pager.innerHTML = renderPagination({ label: "诊断任务分页", page, total: matches.length, size: pageSize,
      previous: { attributes: { "data-task-prev": true } }, next: { attributes: { "data-task-next": true } },
      partial: (pageData.tasks?.length ?? 0) >= 100,
      summaryAttributes: { "data-task-count": true },
      limit: { value: pageSize, custom: { id: "task-page-limit", name: "limit", max: maxRowPageSize } } });
    if (save) {
      const filters = {
        taskState: state.value || (params.has("filter") ? "all" : ""),
        taskCluster: cluster.value,
        taskSearch: search.value.trim(),
        taskSize: pageSize === defaultRowPageSize ? "" : String(pageSize),
        taskPage: page === 1 ? "" : String(page),
      };
      for (const [key, value] of Object.entries(filters)) {
        if (value) params.set(key, value);
        else params.delete(key);
      }
      replaceJavaListAddress(path, params);
    }
  }
  for (const field of [state, cluster, search]) field.addEventListener("input", () => { page = 1; render(true); });
  bindPagination(pager, () => ({ page, size: pageSize }), (next, size) => { page = next; pageSize = size; render(true); });
  render();
}

function bindInventoryPagination(root: HTMLElement, page: JavaRuntimePage): void {
  const pager = root.querySelector<HTMLElement>("[data-java-instance-pagination]");
  if (!pager || !page.result) return;
  const search = root.querySelector<HTMLInputElement>("[data-java-search]");
  const ready = root.querySelector<HTMLSelectElement>("[data-java-ready]");
  const rows = [...root.querySelectorAll<HTMLTableRowElement>("[data-java-instance]")];
  const noMatches = root.querySelector<HTMLElement>("[data-java-no-matches]");
  const count = root.querySelector<HTMLElement>("[data-java-inventory-count]");
  const result = page.result;
  let rowPage = positiveInteger(page.inventoryPage, 1);
  let pageSize = page.inventoryPageSize ?? defaultRowPageSize;

  function render(last = false, save = false): void {
    if (!pager) return;
    const query = search?.value.trim().toLowerCase() ?? "";
    const matches = rows.filter(row => row.dataset.search?.includes(query) && (!ready?.value || row.dataset.ready === ready.value));
    const pages = Math.max(1, Math.ceil(matches.length / pageSize));
    rowPage = last ? pages : Math.min(rowPage, pages);
    const start = (rowPage - 1) * pageSize;
    const end = Math.min(start + pageSize, matches.length);
    const visible = new Set(matches.slice(start, end));
    for (const row of rows) row.hidden = !visible.has(row);
    if (noMatches) noMatches.hidden = matches.length > 0;
    const noun = page.inventoryFilter === "pending" ? "待定位" : page.inventoryFilter === "all" ? "结果" : "候选";
    if (count) count.textContent = `本批 ${rows.length} 个${noun}${matches.length === rows.length ? "" : ` · 筛选后 ${matches.length} 个`}`;
    page.inventoryPage = String(rowPage);
    page.inventoryPageSize = pageSize;
    page.inventoryQuery = search?.value.trim() ?? "";
    page.inventoryReady = ready?.value ?? "";
    const batchLink = (cursor?: string, targetRowPage?: string) =>
      scopedLink({ ...page, inventoryPage: targetRowPage }, "instances", cursor, page.inventoryFilter);
    const previous = page.previousCursors?.at(-1);
    pager.innerHTML = renderPagination({
      label: "JVM 实例分页", pageLabel: `批内 ${rowPage} / ${pages} 页`,
      summary: `显示本批第 ${matches.length ? start + 1 : 0}–${end} 条 · 本批匹配 ${matches.length} 条`,
      previous: rowPage > 1 ? { attributes: { "data-instance-row-previous": true } } :
        !page.cachedResult && page.cursor && previous !== undefined
          ? { href: batchLink(previous, "last"), attributes: { "data-java-runtime-prev": true, "aria-label": "上一页 · 上一批 Pod" } } : undefined,
      next: rowPage < pages ? { attributes: { "data-instance-row-next": true } } :
        !page.cachedResult && result.continueToken
          ? { href: batchLink(result.continueToken), attributes: { "data-java-runtime-next": true, "aria-label": "下一页 · 下一批 Pod" } } : undefined,
      first: !page.cachedResult && page.cursor ? { href: batchLink(), attributes: { "aria-label": "返回首页 · 首批 Pod" } } : undefined,
      limit: { value: pageSize, attributes: { "data-instance-limit": true },
        custom: { id: "instance-page-limit", name: "limit", max: maxRowPageSize } },
    });
    if (save && !page.cachedResult) {
      const [path = javaRuntimePaths.instances, queryString] = batchLink(page.cursor, String(rowPage)).split("?", 2);
      replaceJavaListAddress(path, new URLSearchParams(queryString));
    }
  }
  const reset = () => { rowPage = 1; render(false, true); };
  search?.addEventListener("input", reset);
  ready?.addEventListener("change", reset);
  bindPagination(pager, () => ({ page: rowPage, size: pageSize }), (next, size) => {
    rowPage = next;
    pageSize = size;
    render(false, true);
  });
  const last = page.inventoryPage === "last";
  render(last, last);
}

export function bindJavaRuntimePage(root: HTMLElement, page: JavaRuntimePage, refresh: () => void): void {
  void bindJavaRuntimeSessions(root, page.result, page.session, page.template);
  if (page.view === "operations") { void bindJavaRuntimeOperations(root, page); return; }
  if (page.view === "policy") {
    const scope = { cluster: page.cluster, namespace: page.namespace };
    void bindJavaRuntimePolicy(root, scope);
  }
  if (page.view === "overview") bindJavaRuntimeOverview(root, page);
  bindTaskDetails(root, page.tasks ?? []);
  for (const button of root.querySelectorAll("[data-java-refresh]")) button.addEventListener("click", (event) => {
    event.preventDefault();
    refresh();
  });
  if (page.view === "history") bindHistory(root, page);

  const form = root.querySelector<HTMLFormElement>("[data-java-runtime-filter]");
  const cluster = form?.querySelector<HTMLInputElement | HTMLSelectElement>('[name="cluster"]');
  const namespace = form?.querySelector<HTMLSelectElement>('[name="namespace"]');
  const environment = form?.querySelector<HTMLSelectElement>('[name="environment"]');
  const clusterOptions = root.querySelector<HTMLDataListElement>("#java-clusters");
  const scopeNotice = root.querySelector<HTMLElement>("[data-java-scope-notice]");
  const submit = form?.querySelector<HTMLButtonElement>('button[type="submit"]');
  if (form && cluster && namespace && environment && clusterOptions && scopeNotice && submit) {
    const updateClusters = () => {
      const compatible = (page.clusters ?? []).filter((item) => !environment.value || item.environment === environment.value);
      if (cluster instanceof HTMLSelectElement) cluster.innerHTML = options(compatible.map(({ id }) => id), cluster.value, "请选择集群");
      else clusterOptions.innerHTML = compatible.map(({ id, name }) => `<option value="${escapeHtml(id)}">${escapeHtml(name)}</option>`).join("");
      return compatible;
    };
    let version = 0;
    const inventory = root.querySelector<HTMLElement>(".java-runtime-workspace, [data-java-overview-content], [data-java-policy]");
    const start = root.querySelector<HTMLElement>("[data-java-start], [data-java-overview-primary]");
    const syncInventory = () => {
      const stale = cluster.value !== page.cluster || namespace.value !== page.namespace;
      if (inventory) inventory.hidden = stale;
      if (start) start.hidden = stale;
    };
    namespace.addEventListener("change", () => {
      syncInventory();
      if ((page.view === "overview" || page.view === "policy") && namespace.value) form.requestSubmit();
    });
    const setNamespaces = (names: string[], message: string) => {
      namespace.innerHTML = options(names, "", "请选择命名空间");
      namespace.disabled = submit.disabled = names.length === 0;
      scopeNotice.textContent = message;
      syncInventory();
    };
    updateClusters();
    environment.addEventListener("change", () => {
      const compatible = updateClusters();
      if (page.view === "overview" || !compatible.some(({ id }) => id === cluster.value)) {
        cluster.value = page.view === "overview" ? compatible[0]?.id ?? "" : "";
        version++;
        setNamespaces([], "请选择集群后查看授权命名空间。");
        if (cluster.value) cluster.dispatchEvent(new Event("change"));
      }
    });
    cluster.addEventListener("input", () => {
      version++;
      setNamespaces([], "请选择集群后查看授权命名空间。");
    });
    cluster.addEventListener("change", async () => {
      const id = cluster.value.trim();
      const request = ++version;
      if (!id) return;
      setNamespaces([], "正在读取命名空间归属…");
      try {
        const { apiClient } = await import("../../api/client.ts");
        const result = await apiClient.listJavaRuntimeNamespaces({ cluster: id });
        if (!form.isConnected || version !== request) return;
        const names = result.items.map(({ name }) => name);
        setNamespaces(names, names.length ? "仅显示已归属且获授权的命名空间。" : "该集群暂无已归属且获授权的命名空间。");
        if (page.view === "overview" && names.length) {
          namespace.value = names[0] ?? "";
          form.requestSubmit();
        }
      } catch {
        if (form.isConnected && version === request) setNamespaces([], "暂时无法读取命名空间归属，请刷新重试。");
      }
    });
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const data = new FormData(form);
      const selected = { ...page, cluster: String(data.get("cluster")).trim(), namespace: String(data.get("namespace")).trim(),
        inventoryPage: undefined, environment: environment.value, podLabel: String(data.get("podLabel") ?? "").trim() || undefined, limit: Number(data.get("limit") ?? page.limit) };
      if (!selected.cluster || !selected.namespace) return;
      const catalogCluster = page.clusters?.find(({ id }) => id === selected.cluster);
      if (catalogCluster && catalogCluster.environment !== selected.environment) selected.environment = "";
      const href = scopedLink(selected, page.view === "overview" ? "overview" : page.view === "policy" ? "policy" : "instances", undefined, page.inventoryFilter);
      if (window.location.hash === href) refresh();
      else window.location.hash = href;
    });
  }

  const inventoryFilter = root.querySelector<HTMLSelectElement>("[data-java-inventory-filter]");
  inventoryFilter?.addEventListener("change", () => {
    window.location.hash = scopedLink({ ...page, inventoryPage: undefined }, "instances", page.cursor, inventoryFilter.value);
  });
  bindInventoryPagination(root, page);
  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-java-instance-open]")) {
    button.addEventListener("click", () => {
      root.querySelector<HTMLDialogElement>(`[data-java-instance-detail="${button.dataset.javaInstanceOpen}"]`)?.showModal();
    });
  }
}
