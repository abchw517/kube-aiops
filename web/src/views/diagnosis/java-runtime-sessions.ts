import { renderJavaConsole } from "./java-console.ts";
import { javaSessionTTLLabel } from "./java-session-ttl.ts";
import { bindHeapWorkspace, renderHeapWorkspace } from "./java-heap-workbench.ts";
import type { JavaRuntimeCommand, JavaRuntimeInvestigation, JavaRuntimeEvidence, JavaRuntimeInstance, JavaRuntimeInstances, JavaRuntimeSession, JavaRuntimeSessionStatus, JavaRuntimeTarget } from "../../api/generated.ts";
import { escapeHtml } from "../../components/html.ts";
import { javaRuntimePaths, javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";

export const javaSessionLabels: Record<JavaRuntimeSession["state"], string> = {
  REQUESTED: "等待处理",
  AUTHORIZING: "校验权限和目标",
  INJECTING: "注入调试容器",
  DISCOVERING_PID: "发现 JVM",
  ATTACHING: "连接 Arthas",
  ARTHAS_READY: "Arthas 已就绪",
  PORT_FORWARDING: "准备连接",
  ACTIVE: "诊断进行中",
  STOPPING: "正在清理",
  STOPPED: "已停止",
  FAILED: "诊断失败",
  TIMED_OUT: "已过期",
  CANCELED: "已取消",
  STALE: "已回收中断的会话",
};

export const metricLabels: Record<string, string> = {
  loadedClasses: "已加载类数",
  totalLoadedClasses: "累计加载类数",
  unloadedClasses: "已卸载类数",
  threads: "当前线程数",
  daemonThreads: "守护线程数",
  peakThreads: "峰值线程数",
  startedThreads: "累计启动线程数",
  deadlockedThreads: "死锁线程数",
  pendingFinalizers: "待终结对象数",
  processors: "可用处理器数",
};

export function javaEvidenceMarkup(items: JavaRuntimeEvidence[], selectable: boolean, selected = new Set<string>()): string {
  if (items.length === 0) return "<p>暂无 JVM 基础信息快照。</p>";
  return items.map((item) => `<article class="java-evidence-row">
    ${selectable ? `<input type="checkbox" aria-label="选择 ${javaSessionDate(item.collectedAt)} 的 PID ${escapeHtml(String(item.pid))} JVM 基础信息" data-evidence-id="${escapeHtml(item.id)}"${selected.has(item.id) ? " checked" : ""}>` : ""}
    <details><summary>JVM 基础信息 <small class="muted">${javaSessionDate(item.collectedAt)} · PID ${escapeHtml(String(item.pid))}</small></summary>
    <dl class="java-runtime-details">
      ${Object.entries(item.metrics).map(([key, value]) => `<dt>${escapeHtml(Object.hasOwn(metricLabels, key) ? (metricLabels[key] ?? key) : key)}</dt><dd>${escapeHtml(String(value))}</dd>`).join("")}
      <dt>Pod UID</dt><dd><code>${escapeHtml(item.source.podUid)}</code></dd>
      <dt>SHA-256</dt><dd><code>${escapeHtml(item.digest)}</code></dd>
    </dl></details></article>`).join("");
}

function investigationMarkup(result: JavaRuntimeInvestigation): string {
  const states = { supported: "证据支持", insufficient: "证据不足", conflicting: "证据冲突" };
  return `<section aria-label="JVM 调查结果">
    <h4>HolmesGPT 调查结果</h4>
    <p><strong>${escapeHtml(states[result.state])}</strong></p>
    <p>${escapeHtml(result.judgment)}</p>
    ${result.gaps ? `<p>待补证据 · ${escapeHtml(result.gaps)}</p>` : ""}
    ${result.next ? `<p>人工验证 · ${escapeHtml(result.next)}</p>` : ""}
    <details><summary>引用的证据</summary><ul>${result.references.map((id) => `<li><code>${escapeHtml(id)}</code></li>`).join("")}</ul></details>
  </section>`;
}

const terminal = new Set(["STOPPED", "FAILED", "TIMED_OUT", "CANCELED", "STALE"]);
export const isTerminalSession = (state: string): boolean => terminal.has(state);

const timeFormatter = new Intl.DateTimeFormat("zh-CN", {
  timeZone: "Asia/Shanghai", dateStyle: "short", timeStyle: "medium",
});
export function javaSessionDate(value: string): string {
  const time = Date.parse(value);
  return Number.isFinite(time) ? escapeHtml(timeFormatter.format(time)) : "—";
}
export function javaSessionDuration(task: JavaRuntimeSession): string {
  if (!isTerminalSession(task.state)) return "进行中";
  const seconds = Math.max(0, Math.floor((Date.parse(task.updatedAt) - Date.parse(task.createdAt)) / 1000));
  return Number.isFinite(seconds) ? `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒` : "—";
}
export function canStartJavaRuntime(result: JavaRuntimeInstances, item: JavaRuntimeInstance): boolean {
  return result.sessionCreate === true && !item.attachBlocker && Boolean(item.containerId) && item.phase === "Running";
}
const errorLabels: Record<string, string> = {
  INVALID_APPROVAL_REQUEST: "请输入有效的工单编号和诊断目标。",
  INVALID_COMMAND: "模板参数无效，请检查线程 ID、类名和方法名。",
  FORBIDDEN: "当前账号没有这项会话操作权限。",
  RUNTIME_UNAVAILABLE: "诊断执行服务暂不可用，请检查集群连接和运行时配置。",
  EXECUTION_CLUSTER_UNBOUND: "所选集群未绑定 Java 运行时执行器。",
  EXECUTION_NAMESPACE_NOT_ALLOWED: "此命名空间未加入执行器允许范围。",
  EXECUTION_CLUSTER_ENDPOINT_MISMATCH: "执行器地址与集群目录中的直连地址不匹配。",
  JAVA_RUNTIME_POLICY_CHANGED: "运行策略已更新，请返回实例重新核对。",
  JAVA_RUNTIME_POLICY_DISABLED: "当前命名空间的会话策略已关闭新诊断。",
  JAVA_RUNTIME_SCOPE_CAPACITY: "当前命名空间的活动会话已达到上限。",
  SESSION_BUSY: "该目标已有会话，或当前会话已有请求在处理。",
  SESSION_STATE_CONFLICT: "会话状态已变化，已重新查询最新状态。",
  JVM_CANDIDATE_UNAVAILABLE: "该 PID 已不可选择，请按当前发现结果重试。",
  JVM_CANDIDATE_CHANGED: "JVM 进程身份已变化，请停止会话后重新发现。",
  TARGET_VERIFICATION_FAILED: "Pod、容器身份或运行用户校验失败，请重新发现实例。",
  DEBUG_CONTAINER_INJECTION_DENIED: "准备阶段：Kubernetes 拒绝注入临时容器，请核对执行器身份的范围权限和集群准入策略。",
  DEBUG_CONTAINER_INJECTION_FAILED: "无法注入调试容器，请检查执行凭据、准入策略和镜像。",
  DEBUG_IMAGE_PULL_FAILED: "准备阶段：调试镜像拉取失败，请检查当前 digest 和节点访问镜像仓库的权限。",
  JVM_DISCOVERY_FAILED: "调试容器就绪或 JVM 发现失败。",
  JVM_NOT_FOUND: "目标容器内没有发现身份可验证的 JVM。",
  ARTHAS_SECURE_IMAGE_REQUIRED: "历史任务使用的镜像无法运行 Arthas。",
  ARTHAS_RUNNER_MISSING: "启动阶段：镜像缺少标准 Arthas 运行器。请在运行策略发布标准构建产物。",
  ARTHAS_ATTACH_FAILED: "Arthas Attach 或就绪探测失败。",
  SESSION_AUTHORIZATION_FAILED: "运行时执行授权校验失败。",
  SESSION_TTL_EXPIRED: "会话已达到有效期。",
  SESSION_INTERRUPTED: "执行进程中断，已回收会话资源。",
  SESSION_CANCELED: "已接受取消请求。",
  SESSION_STOPPED: "已接受停止请求。",
  EVIDENCE_UNAVAILABLE: "选中的证据已到期或不可访问，请刷新后重新选择。",
  HOLMES_SCOPE_UNCONFIGURED: "当前集群和命名空间未绑定 Java 诊断 Holmes 服务。",
  HOLMES_JAVA_SERVICE_UNSAFE_CONFIGURATION: "共享 Holmes 尚未通过 Java 证据隔离核验。请在 AI 服务配置中检查。",
  HOLMES_CHAT_TIMEOUT: "Holmes 调查超时，可重新发起调查。",
  HOLMES_EVIDENCE_RESPONSE_INVALID: "Holmes 未返回有效的调查结论或证据引用。",
  HOLMES_UNAVAILABLE: "Holmes 调查暂不可用，请稍后重试。",
};

export function javaSessionError(error: unknown): string {
  const response = error as { status?: number; body?: { error?: { code?: string } } } | null;
  const code = response?.body?.error?.code;
  if (code && errorLabels[code]) return errorLabels[code];
  if (response?.status === 401) return "登录已过期，请重新登录。";
  if (response?.status === 404) return "找不到该会话。";
  return "诊断会话请求失败，请重试。";
}

export function canChooseJavaRuntime(result: JavaRuntimeInstances, item: JavaRuntimeInstance): boolean {
  return canStartJavaRuntime(result, item);
}

const templates = {
  "jvm.info": "JVM 基础信息",
  "jvm.dashboard": "JVM Dashboard",
  "thread.top": "繁忙线程",
  "thread.stack": "线程堆栈",
  "class.search": "类加载查询",
  "method.search": "已加载方法查询",
} as const satisfies Record<JavaRuntimeCommand["template"], string>;
const templateGroups = [
  ["JVM 概览", ["jvm.info", "jvm.dashboard"]],
  ["线程分析", ["thread.top", "thread.stack"]],
  ["方法分析", ["method.search"]],
  ["类加载", ["class.search"]],
] as const;

function templateOptions(keys: readonly JavaRuntimeCommand["template"][], selected?: string): string {
  return keys.map((key) => `<option value="${key}"${key === selected ? " selected" : ""}>${templates[key]}</option>`).join("");
}

export function renderJavaRuntimeSessions(mode: "create" | "workbench"): string {
  const wizard = `<dialog class="java-runtime-dialog" data-session-confirm aria-labelledby="java-wizard-title">
    <form data-java-wizard class="java-create-form">
      <h2 id="java-wizard-title">创建 JVM 诊断任务</h2>
      <label>目标 Pod / 容器<select data-wizard-target required></select></label>
      <label>首个诊断模板<select data-wizard-template>${templateOptions(["jvm.info", "jvm.dashboard", "thread.top"])}</select></label>
      <p class="java-impact-note">会话将在目标 Pod 追加临时调试容器并向 JVM 加载 Arthas Agent，可能增加运行开销。停止后临时容器记录仍保留。提交时服务端重新校验目标与权限。</p>
      <p class="muted" data-wizard-ttl aria-live="polite"></p>
      <label class="java-create-ack"><input type="checkbox" data-wizard-ack> 我已了解临时容器和 JVM Attach 的影响</label>
      <p data-wizard-error role="alert"></p>
      <div class="java-session-actions">
        <button class="button secondary" type="button" data-wizard-cancel>取消</button>
        <button class="button" type="submit" data-wizard-next>确认创建</button>
      </div>
    </form>
  </dialog>`;
  return mode === "create" ? `<div data-java-sessions>${wizard}</div>` : `
  <section class="java-sessions java-session-workspace" data-java-sessions>
    <section class="panel java-session-target" data-session-detail aria-label="会话目标"></section>
    <p class="muted java-session-phase" data-session-phase role="status"></p>
    <p class="muted java-session-notice" role="status" data-session-notice></p>
    <nav class="java-pane-tabs" aria-label="会话诊断功能">
      ${[[1, "诊断模板"], [2, "堆快照"], [0, "Arthas 控制窗口"], [3, "证据与 AI"]].map(([id, name]) => `<button type="button" data-pane="${id}" aria-pressed="${id === 0}">${name}</button>`).join("")}
    </nav>
    <div data-pane-content="1" hidden>
      <p class="muted" data-no-template>当前会话或账号不可执行诊断模板。</p>
        <section class="panel java-session-card" data-session-tools hidden></section>
        <section class="panel java-session-card" data-session-result hidden>
          <h3>执行结果</h3>
          <div class="java-runtime-tabs" role="group" aria-label="结果视图">
            <button type="button" data-result-tab="summary" aria-pressed="true">结果摘要</button>
            <button type="button" data-result-tab="output" aria-pressed="false">原始输出</button>
          </div>
          <div data-session-summary></div>
          <pre data-session-output tabindex="0" hidden></pre>
        </section>
    </div>
    <div data-pane-content="2" hidden>${renderHeapWorkspace()}<p class="muted" data-heap-empty>暂时无法读取堆快照。</p></div>
    <div data-pane-content="0">${renderJavaConsole()}</div>
    <div data-pane-content="3" hidden>
      <section class="panel java-session-card" data-session-evidence hidden aria-label="证据与 AI">
        <div class="java-session-heading"><div><h3>证据与 AI</h3><p class="muted" data-evidence-count aria-live="polite"></p></div><div class="java-row-actions">
          <button class="button secondary" type="button" data-session-action="evidence">刷新</button>
          <button class="button secondary" type="button" data-session-action="export" disabled>导出所选</button>
        </div></div>
        <label class="java-evidence-all"><input type="checkbox" data-evidence-all disabled> 全选证据</label>
        <div class="java-evidence-list" data-session-evidence-list></div>
        <div class="java-evidence-actions"><button class="button" type="button" data-session-action="investigate" hidden>调查所选证据</button>
        <p class="muted" data-evidence-limit hidden>调查支持选择 1 至 10 条快照。</p></div>
        <div data-session-investigation aria-live="polite"></div>
      </section>
    </div>
  </section>`;
}

function renderCommand(template?: string): string {
  const selected = templateGroups.find(([, keys]) => keys.some((key) => key === template)) ?? templateGroups[0];
  return `<div class="java-runtime-command"><h3>诊断模板</h3>
    <div class="java-session-actions" role="group" aria-label="诊断能力">${templateGroups.map(([label], index) =>
      `<button class="button secondary" type="button" data-command-group="${index}" aria-pressed="${label === selected[0]}">${label}</button>`).join("")}</div>
    <form data-command-form>
      <label>诊断模板 <select data-session-template aria-label="诊断模板">${templateOptions(selected[1], template)}</select></label>
      <label hidden>线程 ID <input name="threadId" type="number" min="1" step="1"></label>
      <label hidden>完整类名 <input name="className" maxlength="250"></label>
      <label hidden>方法名 <input name="methodName" maxlength="128"></label>
      <button class="button" type="submit" data-session-action="command">执行模板</button>
    </form>
  </div>`;
}

function detailMarkup(status: JavaRuntimeSessionStatus): string {
  const s = status.session;
  const pids = status.candidates.flatMap(({ pid }) => typeof pid === "number" && Number.isSafeInteger(pid) && pid > 0 ? [pid] : []);
  const candidates = s.state === "DISCOVERING_PID" && status.canSelect && pids.length
    ? `<label>选择 JVM <select data-session-pid aria-label="选择 JVM">
       ${pids.length > 1 ? '<option value="">请选择 PID</option>' : ""}
       ${pids.map((pid) => `<option value="${pid}">PID ${pid}</option>`).join("")}</select></label>
       <button class="button" type="button" data-session-action="select">确认 JVM</button>`
    : "";
  const end = status.canEnd && !terminal.has(s.state) && s.state !== "STOPPING"
    ? `<button class="button secondary" type="button" data-session-action="end">${s.state === "ACTIVE" ? "停止诊断" : "取消诊断"}</button>`
    : "";
  const cleanup = s.state === "STOPPING" ? "<p>正在确认 Arthas 已退出。清理期间该目标会保留会话占用。</p>" : "";
  const errorHint = s.errorCode ? errorLabels[s.errorCode] ?? "会话状态发生变化。" : "";
  return `<div class="java-session-heading"><div><span class="status-pill ${s.state === "ACTIVE" ? "success" : s.state === "FAILED" ? "danger" : ""}"><strong>${javaSessionLabels[s.state]}</strong></span>
    <span class="java-target-meta">集群 <b>${escapeHtml(s.target.cluster)}</b>　命名空间 <b>${escapeHtml(s.target.namespace)}</b>　Pod <b>${escapeHtml(s.target.pod)}</b>　容器 <b>${escapeHtml(s.target.container)}</b></span></div><div class="java-session-actions">${candidates}<time data-remaining></time>${end}</div></div>
    <p class="muted">任务 <code>${escapeHtml(s.id)}</code> · 到期 ${javaSessionDate(s.expiresAt)}${s.ttlPolicy ? ` · ${s.ttlPolicy.minutes} 分钟 · ${escapeHtml(javaSessionTTLLabel(s.ttlPolicy))}` : ""}</p>
    ${s.debugImage ? `<details class="java-session-image"><summary>启动镜像 · ${s.debugImage.revision ? `v${s.debugImage.revision}` : "部署默认"}</summary><code>${escapeHtml(s.debugImage.image)}</code></details>` : ""}
    ${s.approvalId ? `<p>审批单 <code>${escapeHtml(s.approvalId)}</code></p>` : ""}
    ${errorHint ? `<p>${escapeHtml(errorHint)} <code>${escapeHtml(s.errorCode ?? "")}</code></p>` : ""}${cleanup}`;
}

function bindCreation(root: HTMLElement, panel: HTMLElement, discovery: JavaRuntimeInstances): void {
  const dialog = panel.querySelector<HTMLDialogElement>("[data-session-confirm]");
  const form = dialog?.querySelector<HTMLFormElement>("[data-java-wizard]");
  if (!dialog || !form) return;
  const target = form.querySelector<HTMLSelectElement>("[data-wizard-target]");
  const template = form.querySelector<HTMLSelectElement>("[data-wizard-template]");
  const ack = form.querySelector<HTMLInputElement>("[data-wizard-ack]");
  const errorText = form.querySelector<HTMLElement>("[data-wizard-error]");
  const next = form.querySelector<HTMLButtonElement>("[data-wizard-next]");
  const cancel = form.querySelector<HTMLButtonElement>("[data-wizard-cancel]");
  if (!target || !template || !ack || !errorText || !next || !cancel) return;
  const available = discovery.items.flatMap((item, index) => canChooseJavaRuntime(discovery, item) ? [{ item, index }] : []);
  target.innerHTML = available.map(({ item, index }) => `<option value="${index}">${escapeHtml(item.pod)} / ${escapeHtml(item.container)} · ${escapeHtml(discovery.cluster)} / ${escapeHtml(discovery.namespace)}</option>`).join("");
  const ttl = form.querySelector<HTMLElement>("[data-wizard-ttl]");
  let ttlRequest = 0;
  const updateTTL = async () => {
    if (!ttl) return;
    const candidate = available.find(({ index }) => String(index) === target.value)?.item;
    if (!candidate) return;
    const request = ++ttlRequest;
    ttl.textContent = "正在读取会话有效期…";
    try {
      const { apiClient } = await import("../../api/client.ts");
      const { effective } = await apiClient.previewJavaSessionTTL({
        cluster: discovery.cluster, namespace: discovery.namespace, application: candidate.application,
      });
      if (request === ttlRequest && dialog.open) ttl.textContent = `会话有效期 ${effective.minutes} 分钟 · ${javaSessionTTLLabel(effective)}`;
    } catch {
      if (request === ttlRequest && dialog.open) ttl.textContent = "有效期以创建时的生效策略为准。";
    }
  };
  target.addEventListener("change", () => { void updateTTL(); });
  let pending = false;
  let sourceDialog: HTMLDialogElement | null = null;
  const open = (index?: string, source?: HTMLDialogElement | null) => {
    if (pending || dialog.open || !available.length) return;
    sourceDialog = source ?? null;
    sourceDialog?.close();
    form.reset();
    target.disabled = index !== undefined;
    if (index !== undefined) target.value = index;
    errorText.textContent = "";
    dialog.showModal();
    void updateTTL();
  };
  root.querySelector("[data-java-start]")?.addEventListener("click", () => open());
  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-java-session-create]")) {
    button.addEventListener("click", () => open(button.dataset.javaSessionCreate, button.closest("dialog")));
  }
  cancel.addEventListener("click", () => dialog.close());
  dialog.addEventListener("cancel", (event) => { if (pending) event.preventDefault(); });
  dialog.addEventListener("close", () => { if (sourceDialog?.isConnected) sourceDialog.showModal(); });
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (pending) return;
    if (!ack.checked) {
      errorText.textContent = "请先确认诊断影响。";
      ack.focus();
      return;
    }
    const item = available.find(({ index }) => String(index) === target.value)?.item;
    if (!ack.checked || !item?.containerId) return;
    const request: JavaRuntimeTarget = {
      cluster: discovery.cluster, namespace: discovery.namespace, pod: item.pod,
      podUid: item.podUid, container: item.container, containerId: item.containerId,
    };
    pending = true;
    next.disabled = cancel.disabled = true;
    errorText.textContent = "正在提交诊断任务…";
    try {
      const { apiClient } = await import("../../api/client.ts");
      const session = await apiClient.createJavaRuntimeSession({ body: { target: request } });
      sourceDialog = null;
      dialog.close();
      if (panel.isConnected) window.location.hash = javaWorkbenchLink(session.id, template.value);
    } catch (error) {
      errorText.textContent = javaSessionError(error);
    } finally {
      next.disabled = cancel.disabled = false;
      pending = false;
    }
  });
}

export async function bindJavaRuntimeSessions(root: HTMLElement, discovery?: JavaRuntimeInstances, initialSessionID?: string, initialTemplate?: string): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-sessions]");
  if (!panel) return;
  if (discovery) { bindCreation(root, panel, discovery); return; }
  if (!initialSessionID) return;
  const selectedID = initialSessionID;
  for (const button of panel.querySelectorAll<HTMLButtonElement>("[data-pane]")) {
    button.onclick = () => {
      for (const tab of panel.querySelectorAll("[data-pane]")) tab.setAttribute("aria-pressed", String(tab === button));
      for (const pane of panel.querySelectorAll<HTMLElement>("[data-pane-content]")) pane.hidden = pane.dataset.paneContent !== button.dataset.pane;
    };
  }
  void bindHeapWorkspace(panel, selectedID);
  const { apiClient } = await import("../../api/client.ts");
  const notice = panel.querySelector<HTMLElement>("[data-session-notice]");
  const phase = panel.querySelector<HTMLElement>("[data-session-phase]");
  const detail = panel.querySelector<HTMLElement>("[data-session-detail]");
  const tools = panel.querySelector<HTMLElement>("[data-session-tools]");
  const resultPanel = panel.querySelector<HTMLElement>("[data-session-result]");
  const summary = panel.querySelector<HTMLElement>("[data-session-summary]");
  const output = panel.querySelector<HTMLElement>("[data-session-output]");
  const count = panel.querySelector<HTMLElement>("[data-evidence-count]");
  const selectAll = panel.querySelector<HTMLInputElement>("[data-evidence-all]");
  const limitHint = panel.querySelector<HTMLElement>("[data-evidence-limit]");
  const evidencePanel = panel.querySelector<HTMLElement>("[data-session-evidence]");
  const evidenceList = panel.querySelector<HTMLElement>("[data-session-evidence-list]");
  const investigateButton = panel.querySelector<HTMLButtonElement>('[data-session-action="investigate"]');
  const exportButton = panel.querySelector<HTMLButtonElement>('[data-session-action="export"]');
  const investigation = panel.querySelector<HTMLElement>("[data-session-investigation]");
  if (!notice || !phase || !detail || !tools || !resultPanel || !summary || !output || !count || !selectAll || !limitHint || !evidencePanel || !evidenceList || !investigateButton || !exportButton || !investigation) return;

  let latest: JavaRuntimeSessionStatus | undefined;
  const clock = () => {
    const time = detail.querySelector("time[data-remaining]");
    if (!time || !latest || terminal.has(latest.session.state)) return;
    const seconds = Math.max(0, Math.ceil((Date.parse(latest.session.expiresAt) - Date.now()) / 1000));
    if (Number.isFinite(seconds)) time.textContent = seconds ? `剩余 ${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,"0")}` : "已到期";
  };
  const tick = window.setInterval(() => {
    if (!panel.isConnected || (latest && terminal.has(latest.session.state))) window.clearInterval(tick);
    else clock();
  }, 1000);
  let actionPending = false;
  let evidence: JavaRuntimeEvidence[] = [];
  let evidenceRequest = 0;
  let evidenceLoading = false;
  let firstEvidence = true;
  let investigating = false;
  const selected = new Set<string>();

  function syncEvidence(): void {
    const size = selected.size;
    if (!count || !selectAll || !exportButton || !investigateButton || !limitHint) return;
    count.textContent = `共 ${evidence.length} 条 · 已选 ${size} 条`;
    selectAll.disabled = evidenceLoading || evidence.length === 0;
    selectAll.checked = evidence.length > 0 && size === evidence.length;
    selectAll.indeterminate = size > 0 && size < evidence.length;
    exportButton.disabled = evidenceLoading || size === 0;
    investigateButton.hidden = !latest?.canInvestigate;
    investigateButton.disabled = evidenceLoading || investigating || size < 1 || size > 10;
    limitHint.hidden = !latest?.canInvestigate || size <= 10;
  }

  function showResult(mode: "summary" | "output"): void {
    if (!summary || !output) return;
    summary.hidden = mode !== "summary";
    output.hidden = mode !== "output";
    for (const tab of panel?.querySelectorAll<HTMLButtonElement>("[data-result-tab]") ?? []) {
      tab.setAttribute("aria-pressed", String(tab.dataset.resultTab === mode));
    }
  }

  async function refreshStatus(): Promise<void> {
    if (!panel?.isConnected || !selectedID || !detail || !phase) return;
    let keepPolling = true;
    try {
      const status = await apiClient.getJavaRuntimeSessionStatus({ id: selectedID });
      if (!panel.isConnected) return;
      if (JSON.stringify(status) !== JSON.stringify(latest)) {
        const firstStatus = latest === undefined;
        const canUseTemplates = status.session.state === "ACTIVE" && status.canCommand;
        const priorPID = detail.querySelector<HTMLSelectElement>("[data-session-pid]")?.value;
        const permissionChanged = latest !== undefined && latest.canInvestigate !== status.canInvestigate;
        latest = status;
        const back = root.querySelector<HTMLAnchorElement>("[data-session-back]");
        if (back) {
          const { cluster, namespace } = status.session.target;
          back.href = `${javaRuntimePaths.history}?${new URLSearchParams({ cluster, namespace })}`;
        }
        if (permissionChanged && investigation) investigation.replaceChildren();
        if (firstStatus || permissionChanged) void refreshEvidence();
        detail.innerHTML = detailMarkup(status);
        clock();
        const pid = detail.querySelector<HTMLSelectElement>("[data-session-pid]");
        if (priorPID && pid && [...pid.options].some(option => option.value === priorPID)) pid.value = priorPID;
        if (tools) {
          tools.hidden = !canUseTemplates;
          if (!canUseTemplates) tools.replaceChildren();
          else if (!tools.firstChild) {
            tools.innerHTML = renderCommand(initialTemplate);
            const commandForm = tools.querySelector<HTMLFormElement>("[data-command-form]");
            if (commandForm) updateCommandFields(commandForm);
          }
        }
      }
      phase.dataset.reported = "true";
      phase.textContent = javaSessionLabels[status.session.state];
      keepPolling = !terminal.has(status.session.state);
    } catch (error) {
      if (!panel.isConnected) return;
      delete phase.dataset.reported;
      phase.textContent = javaSessionError(error);
      const httpStatus = (error as { status?: number } | null)?.status;
      keepPolling = httpStatus !== 401 && httpStatus !== 403 && httpStatus !== 404;
      if (!keepPolling) {
        latest = undefined;
        root.querySelector<HTMLAnchorElement>("[data-session-back]")?.setAttribute("href", javaRuntimePaths.history);
        evidence = [];
        evidenceRequest += 1;
        evidenceLoading = false;
        detail.replaceChildren();
        for (const dialog of panel.querySelectorAll<HTMLDialogElement>("dialog[open]")) dialog.close();
        for (const pane of panel.querySelectorAll("[data-pane-content], .java-pane-tabs")) pane.remove();
        tools?.replaceChildren();
        if (tools) tools.hidden = true;
        if (resultPanel) resultPanel.hidden = true;
        summary?.replaceChildren();
        selected.clear();
        syncEvidence();
        if (evidencePanel && evidenceList) {
          evidencePanel.hidden = true;
          evidenceList.replaceChildren();
        }
        investigation?.replaceChildren();
        if (output) {
          output.textContent = "";
          output.hidden = true;
        }
      }
    }
    if (keepPolling && panel.isConnected) {
      window.setTimeout(() => { void refreshStatus(); }, 1500);
    }
  }

  async function refreshEvidence(preselect?: string): Promise<void> {
    if (!evidencePanel || !evidenceList || !exportButton || !panel?.isConnected || !latest) return;
    evidencePanel.hidden = false;
    const request = ++evidenceRequest;
    evidenceLoading = true;
    syncEvidence();
    try {
      const result = await apiClient.listJavaRuntimeEvidence({ id: selectedID });
      if (panel.isConnected && latest && request === evidenceRequest) {
        const expanded = new Set([...evidenceList.querySelectorAll<HTMLDetailsElement>("details[open]")]
          .map(item => item.parentElement?.querySelector<HTMLInputElement>("[data-evidence-id]")?.dataset.evidenceId));
        evidence = result.items;
        for (const id of selected) if (!evidence.some(item => item.id === id)) selected.delete(id);
        const wanted = preselect ?? (firstEvidence ? evidence[0]?.id : undefined);
        if (wanted && evidence.some(item => item.id === wanted)) selected.add(wanted);
        firstEvidence = false;
        evidenceList.innerHTML = javaEvidenceMarkup(evidence, true, selected);
        for (const input of evidenceList.querySelectorAll<HTMLInputElement>("[data-evidence-id]")) {
          const details = input.parentElement?.querySelector("details");
          if (details && expanded.has(input.dataset.evidenceId)) details.open = true;
        }
      }
    } catch (error) {
      if (panel.isConnected && request === evidenceRequest) {
        evidence = [];
        selected.clear();
        evidenceList.textContent = javaSessionError(error);
      }
    } finally {
      if (panel.isConnected && request === evidenceRequest) {
        evidenceLoading = false;
        syncEvidence();
      }
    }
  }

  async function investigate(): Promise<void> {
    if (!latest?.canInvestigate || !investigation || !evidenceList || !investigateButton || investigateButton.disabled) return;
    const ids = [...selected];
    if (ids.length < 1 || ids.length > 10) {
      investigation.textContent = "请选择 1 至 10 条 JVM 快照。";
      return;
    }
    investigating = true;
    syncEvidence();
    investigation.textContent = "正在调查所选证据…";
    try {
      const result = await apiClient.investigateJavaRuntimeEvidence({ id: selectedID, body: { evidenceIds: ids } });
      if (panel?.isConnected && latest?.canInvestigate) {
        investigation.innerHTML = investigationMarkup(result);
      }
    } catch (error) {
      if (panel?.isConnected && latest?.canInvestigate) {
        investigation.textContent = javaSessionError(error);
      }
    } finally {
      investigating = false;
      syncEvidence();
    }
  }

  async function action(button: HTMLButtonElement): Promise<void> {
    if (!notice || !detail || !output || actionPending) return;
    actionPending = true;
    button.disabled = true;
    notice.textContent = "";
    try {
      switch (button.dataset.sessionAction) {
        case "evidence": await refreshEvidence(); break;
        case "export": {
          const chosen = evidence.filter(item => selected.has(item.id));
          if (!chosen.length) return;
          const url = URL.createObjectURL(new Blob([JSON.stringify(chosen, null, 2)], { type: "application/json" }));
          const link = document.createElement("a");
          link.href = url;
          link.download = `java-evidence-${selectedID}.json`;
          link.click();
          window.setTimeout(() => URL.revokeObjectURL(url), 1000);
          break;
        }
        case "select": {
          const pid = Number(detail.querySelector<HTMLSelectElement>("[data-session-pid]")?.value);
          if (!Number.isInteger(pid) || pid < 1) {
            notice.textContent = "请先选择 JVM PID。";
            return;
          }
          await apiClient.selectJavaRuntimeJVM({ id: selectedID, body: { pid } });
          notice.textContent = "已提交 JVM 选择。";
          break;
        }
        case "command": {
          const form = tools?.querySelector<HTMLFormElement>("[data-command-form]");
          const template = form?.querySelector<HTMLSelectElement>("[data-session-template]")?.value;
          if (!form || !template || !Object.hasOwn(templates, template)) return;
          const body: JavaRuntimeCommand = { template: template as JavaRuntimeCommand["template"] };
          const values = new FormData(form);
          if (body.template === "thread.stack") body.threadId = Number(values.get("threadId"));
          if (body.template === "class.search" || body.template === "method.search") body.className = String(values.get("className")).trim();
          if (body.template === "method.search") body.methodName = String(values.get("methodName")).trim();
          notice.textContent = "正在执行诊断模板…";
          const result = await apiClient.runJavaRuntimeCommand({ id: selectedID, body });
          if (!panel?.isConnected || !latest?.canCommand) return;
          output.textContent = result.output;
          if (resultPanel) resultPanel.hidden = false;
          if (summary) summary.textContent = `${templates[body.template]} · 执行成功`;
          showResult(result.evidenceStatus === "saved" ? "summary" : "output");
          switch (result.evidenceStatus) {
            case "saved":
              notice.textContent = "模板执行完成，JVM 快照已保存。";
              await refreshEvidence(result.evidenceId);
              if (panel?.isConnected && latest?.canCommand && summary) {
                const metrics = evidence.find(item => item.id === result.evidenceId)?.metrics;
                if (metrics) summary.insertAdjacentHTML("beforeend", `<dl class="java-runtime-details">${Object.entries(metrics).slice(0, 4).map(([key, value]) =>
                  `<dt>${escapeHtml(Object.hasOwn(metricLabels, key) ? metricLabels[key] : key)}</dt><dd>${escapeHtml(String(value))}</dd>`).join("")}</dl>`);
              }
              break;
            case "no_observations":
              notice.textContent = "模板执行完成，本次输出中没有可保存的数值指标。";
              break;
            case "unavailable":
              notice.textContent = "模板执行完成，证据保存暂不可用。";
              break;
            default: notice.textContent = "模板执行完成。";
          }
          break;
        }
        case "end":
          if (!window.confirm("结束本次诊断？已保存的证据可以继续查看。")) return;
          if (latest?.session.state === "ACTIVE") await apiClient.stopJavaRuntimeSession({ id: selectedID });
          else await apiClient.cancelJavaRuntimeSession({ id: selectedID });
          notice.textContent = "请求已接受，正在确认清理结果。";
          return;
      }
    } catch (error) {
      notice.textContent = javaSessionError(error);
    } finally {
      button.disabled = false;
      actionPending = false;
    }
  }

  panel.addEventListener("click", (event) => {
    const button = (event.target as Element | null)?.closest<HTMLButtonElement>("button");
    if (!button) return;
    if (button.dataset.resultTab === "summary" || button.dataset.resultTab === "output") {
      showResult(button.dataset.resultTab);
    } else if (button.dataset.commandGroup !== undefined) {
      const group = templateGroups[Number(button.dataset.commandGroup)];
      const form = tools?.querySelector<HTMLFormElement>("[data-command-form]");
      const select = form?.querySelector<HTMLSelectElement>("[data-session-template]");
      if (!group || !form || !select) return;
      for (const tab of panel.querySelectorAll("[data-command-group]")) tab.setAttribute("aria-pressed", String(tab === button));
      select.innerHTML = templateOptions(group[1]);
      updateCommandFields(form);
    } else if (button.dataset.sessionAction === "investigate") {
      void investigate();
    } else if (button.dataset.sessionAction && button.dataset.sessionAction !== "command") {
      void action(button);
    }
  });
  panel.addEventListener("change", (event) => {
    const field = event.target as HTMLInputElement;
    if (field.matches("[data-session-template]") && field.form) updateCommandFields(field.form);
    else if (field === selectAll) {
      selected.clear();
      for (const input of evidenceList.querySelectorAll<HTMLInputElement>("[data-evidence-id]")) {
        input.checked = field.checked;
        if (field.checked && input.dataset.evidenceId) selected.add(input.dataset.evidenceId);
      }
      syncEvidence();
    } else if (field.dataset.evidenceId) {
      if (field.checked) selected.add(field.dataset.evidenceId);
      else selected.delete(field.dataset.evidenceId);
      syncEvidence();
    }
  });
  panel.addEventListener("submit", (event) => {
    const form = event.target as HTMLFormElement;
    if (!form.matches("[data-command-form]")) return;
    event.preventDefault();
    const button = form.querySelector<HTMLButtonElement>('[data-session-action="command"]');
    if (button) void action(button);
  });
  phase.textContent = "正在读取会话状态…";
  await refreshStatus();
}

function updateCommandFields(form: HTMLFormElement): void {
  const template = form.querySelector<HTMLSelectElement>("[data-session-template]")?.value;
  const visible: Record<string, boolean> = {
    threadId: template === "thread.stack",
    className: template === "class.search" || template === "method.search",
    methodName: template === "method.search",
  };
  for (const field of form.querySelectorAll<HTMLInputElement>("input")) {
    field.disabled = !visible[field.name];
    field.required = !field.disabled;
    const label = field.closest("label");
    if (label) label.hidden = field.disabled;
  }
}
