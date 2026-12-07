import type { JavaRuntimeCommand, JavaRuntimeInvestigation, JavaRuntimeEvidence, JavaRuntimeInstance, JavaRuntimeInstances, JavaRuntimeSession, JavaRuntimeSessionStatus, JavaRuntimeTarget } from "../../api/generated.ts";
import { escapeHtml } from "../../components/html.ts";
import { javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";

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

const metricLabels: Record<string, string> = {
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

export function javaEvidenceMarkup(items: JavaRuntimeEvidence[], canInvestigate: boolean): string {
  if (items.length === 0) return "<p>暂无 JVM 基础信息快照。</p>";
  return items.map((item) => `<details>
    <summary>${javaSessionDate(item.collectedAt)} · PID ${escapeHtml(String(item.pid))} · JVM 基础信息</summary>
    ${canInvestigate ? `<label><input type="checkbox" data-evidence-id="${escapeHtml(item.id)}"> 用于本次调查</label>` : ""}
    <dl class="java-runtime-details">
      ${Object.entries(item.metrics).map(([key, value]) => `<dt>${escapeHtml(Object.hasOwn(metricLabels, key) ? (metricLabels[key] ?? key) : key)}</dt><dd>${escapeHtml(String(value))}</dd>`).join("")}
      <dt>Pod UID</dt><dd><code>${escapeHtml(item.source.podUid)}</code></dd>
      <dt>SHA-256</dt><dd><code>${escapeHtml(item.digest)}</code></dd>
    </dl>
  </details>`).join("");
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
  JAVA_APPROVAL_UNAVAILABLE: "审批单不可用。请刷新审批记录，核对状态、有效期和目标。",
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
  DEBUG_CONTAINER_INJECTION_FAILED: "无法注入调试容器，请检查执行凭据、准入策略和镜像。",
  JVM_DISCOVERY_FAILED: "调试容器就绪或 JVM 发现失败。",
  JVM_NOT_FOUND: "目标容器内没有发现身份可验证的 JVM。",
  ARTHAS_ATTACH_FAILED: "Arthas Attach 或就绪探测失败。",
  SESSION_AUTHORIZATION_FAILED: "运行时执行授权校验失败。",
  SESSION_TTL_EXPIRED: "会话已达到有效期。",
  SESSION_INTERRUPTED: "执行进程中断，已回收会话资源。",
  SESSION_CANCELED: "已接受取消请求。",
  SESSION_STOPPED: "已接受停止请求。",
  EVIDENCE_UNAVAILABLE: "选中的证据已到期或不可访问，请刷新后重新选择。",
  HOLMES_SCOPE_UNCONFIGURED: "当前集群和命名空间未绑定 Java 诊断 Holmes 服务。",
  HOLMES_JAVA_SERVICE_UNSAFE_CONFIGURATION: "Java 诊断 Holmes 服务仍有服务端工具启用，请核对部署配置。",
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
  if (result.executionReason === "EXECUTION_POLICY_DISABLED") return false;
  if (!result.approvalRequired) return canStartJavaRuntime(result, item);
  return result.canRequestApproval === true && !item.attachBlocker && Boolean(item.containerId) && item.phase === "Running";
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

export function renderJavaRuntimeSessions(mode: "create" | "workbench", defaultTTLMinutes = 15): string {
  const wizard = `<dialog class="java-runtime-dialog" data-session-confirm aria-labelledby="java-wizard-title">
    <form data-java-wizard>
      <h2 id="java-wizard-title">创建 JVM 诊断任务</h2>
      <p class="muted" data-wizard-progress aria-live="polite"></p>
      <fieldset data-wizard-step="0"><legend>目标确认</legend>
        <label>Pod / 容器<select data-wizard-target required></select></label>
        <p>服务端会重新校验 Pod UID、Container ID 和容器运行状态。</p>
      </fieldset>
      <fieldset data-wizard-step="1" hidden><legend>能力选择</legend>
        <p data-wizard-approval-capability hidden>审批范围为基础只读模板。批准后可在工作台选择具体模板。</p>
        <label data-wizard-template-field>首个诊断模板<select data-wizard-template>${templateOptions(["jvm.info", "jvm.dashboard", "thread.top"])}</select></label>
        <p>会话就绪后，可在工作台执行所选模板。</p>
      </fieldset>
      <fieldset data-wizard-step="2" hidden><legend>安全提示</legend>
        <p>会话会在目标 Pod 追加临时调试容器并向 JVM 加载 Arthas Agent，可能增加运行开销。停止会话将关闭 Arthas 和诊断通道，临时容器记录仍保留在 Pod 中。默认有效期为 ${defaultTTLMinutes} 分钟。</p>
        <label><input type="checkbox" data-wizard-ack> 我已了解临时容器和 JVM Attach 的影响</label>
      </fieldset>
      <fieldset data-wizard-step="3" hidden><legend>确认执行</legend>
        <label data-wizard-ticket-field hidden>工单编号 <input data-wizard-ticket maxlength="80"></label>
        <p data-wizard-summary></p><p>默认有效期 ${defaultTTLMinutes} 分钟。提交时由服务端再次鉴权。</p>
      </fieldset>
      <p data-wizard-error role="alert"></p>
      <div class="java-session-actions">
        <button class="button secondary" type="button" data-wizard-cancel>取消</button>
        <button class="button secondary" type="button" data-wizard-back>上一步</button>
        <button class="button" type="submit" data-wizard-next>下一步</button>
      </div>
    </form>
  </dialog>`;
  return `<section class="${mode === "workbench" ? "panel java-sessions" : ""}" data-java-sessions>
    <p class="muted" role="status" data-session-notice></p>
    ${mode === "create" ? wizard : `
    <div data-session-detail></div>
    <p class="muted java-session-phase" data-session-phase role="status"></p>
    <pre data-session-output hidden></pre>
    <section data-session-evidence hidden aria-label="证据与 AI">
      <div class="java-session-heading"><h3>证据与 AI</h3><div class="java-session-actions">
        <button class="button secondary" type="button" data-session-action="export" hidden>导出证据</button>
        <button class="button secondary" type="button" data-session-action="evidence">刷新证据</button></div></div>
      <div data-session-evidence-list></div>
      <button class="button" type="button" data-session-action="investigate" hidden>调查所选证据</button>
      <div data-session-investigation aria-live="polite"></div>
    </section>`}
  </section>`;
}

function renderCommand(template?: string): string {
  const selected = templateGroups.find(([, keys]) => keys.some((key) => key === template)) ?? templateGroups[0];
  return `<section class="java-runtime-command">
    <div class="java-session-actions" role="group" aria-label="诊断能力">${templateGroups.map(([label], index) =>
      `<button class="button secondary" type="button" data-command-group="${index}" aria-pressed="${label === selected[0]}">${label}</button>`).join("")}</div>
    <form data-command-form>
      <label>诊断模板 <select data-session-template aria-label="诊断模板">${templateOptions(selected[1], template)}</select></label>
      <label hidden>线程 ID <input name="threadId" type="number" min="1" step="1"></label>
      <label hidden>完整类名 <input name="className" maxlength="250"></label>
      <label hidden>方法名 <input name="methodName" maxlength="128"></label>
      <button class="button" type="submit" data-session-action="command">执行模板</button>
    </form>
  </section>`;
}

function detailMarkup(status: JavaRuntimeSessionStatus, template?: string): string {
  const s = status.session;
  const candidates = s.state === "DISCOVERING_PID" && status.canSelect && status.candidates.length > 0
    ? `<label>选择 JVM <select data-session-pid aria-label="选择 JVM">
       <option value="">请选择 PID</option>
       ${status.candidates.map(({ pid }) => Number.isSafeInteger(pid) ? `<option value="${Number(pid)}">PID ${Number(pid)}</option>` : "").join("")}</select></label>
       <button class="button" type="button" data-session-action="select">确认 JVM</button>`
    : "";
  const command = s.state === "ACTIVE" && status.canCommand ? renderCommand(template) : "";
  const end = status.canEnd && !terminal.has(s.state) && s.state !== "STOPPING"
    ? `<button class="button secondary" type="button" data-session-action="end">${s.state === "ACTIVE" ? "停止诊断" : "取消诊断"}</button>`
    : "";
  const cleanup = s.state === "STOPPING" ? "<p>正在确认 Arthas 已退出。清理期间该目标会保留会话占用。</p>" : "";
  const errorHint = s.errorCode ? errorLabels[s.errorCode] ?? "会话状态发生变化。" : "";
  return `<p class="muted">任务 <code>${escapeHtml(s.id)}</code></p><h2>${escapeHtml(s.target.pod)} / ${escapeHtml(s.target.container)}</h2>
    <p><strong>${javaSessionLabels[s.state]}</strong> · ${escapeHtml(s.target.cluster)} / ${escapeHtml(s.target.namespace)} · 到期 ${javaSessionDate(s.expiresAt)}</p>
    ${s.debugImage ? `<p class="java-session-image">调试镜像 ${escapeHtml(s.debugImage.image)} · ${s.debugImage.revision ? `v${s.debugImage.revision}` : "部署默认"}</p>` : ""}
    ${s.approvalId ? `<p>审批单 <code>${escapeHtml(s.approvalId)}</code></p>` : ""}
    ${errorHint ? `<p>${escapeHtml(errorHint)} <code>${escapeHtml(s.errorCode ?? "")}</code></p>` : ""}${cleanup}
    <div class="java-session-actions">${candidates}${end}</div>${command}`;
}

function bindCreation(root: HTMLElement, panel: HTMLElement, discovery: JavaRuntimeInstances): void {
  const dialog = panel.querySelector<HTMLDialogElement>("[data-session-confirm]");
  const form = dialog?.querySelector<HTMLFormElement>("[data-java-wizard]");
  if (!dialog || !form) return;
  const steps = [...form.querySelectorAll<HTMLFieldSetElement>("[data-wizard-step]")];
  const target = form.querySelector<HTMLSelectElement>("[data-wizard-target]");
  const template = form.querySelector<HTMLSelectElement>("[data-wizard-template]");
  const ack = form.querySelector<HTMLInputElement>("[data-wizard-ack]");
  const progress = form.querySelector<HTMLElement>("[data-wizard-progress]");
  const summary = form.querySelector<HTMLElement>("[data-wizard-summary]");
  const errorText = form.querySelector<HTMLElement>("[data-wizard-error]");
  const next = form.querySelector<HTMLButtonElement>("[data-wizard-next]");
  const back = form.querySelector<HTMLButtonElement>("[data-wizard-back]");
  const cancel = form.querySelector<HTMLButtonElement>("[data-wizard-cancel]");
  const ticket = form.querySelector<HTMLInputElement>("[data-wizard-ticket]");
  const ticketField = form.querySelector<HTMLElement>("[data-wizard-ticket-field]");
  if (!ticket || !ticketField) return;
  ticketField.hidden = !discovery.approvalRequired;
  const templateField = form.querySelector<HTMLElement>("[data-wizard-template-field]");
  const approvalCapability = form.querySelector<HTMLElement>("[data-wizard-approval-capability]");
  if (templateField) templateField.hidden = discovery.approvalRequired === true;
  if (approvalCapability) approvalCapability.hidden = !discovery.approvalRequired;
  if (!target || !template || !ack || !progress || !summary || !errorText || !next || !back || !cancel) return;
  const available = discovery.items.flatMap((item, index) => canChooseJavaRuntime(discovery, item) ? [{ item, index }] : []);
  target.innerHTML = available.map(({ item, index }) => `<option value="${index}">${escapeHtml(item.pod)} / ${escapeHtml(item.container)} · ${escapeHtml(discovery.cluster)} / ${escapeHtml(discovery.namespace)}</option>`).join("");
  let step = 0;
  let pending = false;
  let sourceDialog: HTMLDialogElement | null = null;
  const showStep = () => {
    for (const [index, field] of steps.entries()) field.hidden = index !== step;
    errorText.textContent = "";
    progress.textContent = `第 ${step + 1} / ${steps.length} 步`;
    back.hidden = step === 0;
    next.textContent = step === 3 ? (discovery.approvalRequired ? "提交审批" : "确认创建") : "下一步";
    ticket.required = step === 3 && discovery.approvalRequired === true;
    if (step === 3) summary.textContent = `${target.selectedOptions[0]?.textContent} · ${discovery.approvalRequired ? "基础只读模板" : template.selectedOptions[0]?.textContent}`;
  };
  const open = (index?: string, source?: HTMLDialogElement | null) => {
    if (pending || dialog.open || !available.length) return;
    sourceDialog = source ?? null;
    sourceDialog?.close();
    form.reset();
    target.disabled = index !== undefined;
    if (index !== undefined) target.value = index;
    step = 0;
    showStep();
    dialog.showModal();
  };
  root.querySelector("[data-java-start]")?.addEventListener("click", () => open());
  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-java-session-create]")) {
    button.addEventListener("click", () => open(button.dataset.javaSessionCreate, button.closest("dialog")));
  }
  back.addEventListener("click", () => { step -= 1; showStep(); });
  cancel.addEventListener("click", () => dialog.close());
  dialog.addEventListener("cancel", (event) => { if (pending) event.preventDefault(); });
  dialog.addEventListener("close", () => { if (sourceDialog?.isConnected) sourceDialog.showModal(); });
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (pending) return;
    if (step === 2 && !ack.checked) {
      errorText.textContent = "请先确认诊断影响。";
      ack.focus();
      return;
    }
    if (step < 3) { step += 1; showStep(); return; }
    const item = available.find(({ index }) => String(index) === target.value)?.item;
    if (!ack.checked || !item?.containerId) return;
    const request: JavaRuntimeTarget = {
      cluster: discovery.cluster, namespace: discovery.namespace, pod: item.pod,
      podUid: item.podUid, container: item.container, containerId: item.containerId,
    };
    if (discovery.approvalRequired && !ticket.value.trim()) {
      errorText.textContent = "请输入工单编号。";
      ticket.focus();
      return;
    }
    pending = true;
    next.disabled = back.disabled = cancel.disabled = true;
    errorText.textContent = "正在提交诊断任务…";
    try {
      const { apiClient } = await import("../../api/client.ts");
      if (discovery.approvalRequired) {
        await apiClient.requestJavaRuntimeApproval({ body: { target: request, ticket: ticket.value.trim() } });
        sourceDialog = null;
        dialog.close();
        root.querySelector("[data-java-approvals]")?.dispatchEvent(new Event("java-approval-created"));
        return;
      }
      const session = await apiClient.createJavaRuntimeSession({ body: { target: request } });
      sourceDialog = null;
      dialog.close();
      if (panel.isConnected) window.location.hash = javaWorkbenchLink(session.id, template.value);
    } catch (error) {
      errorText.textContent = javaSessionError(error);
    } finally {
      next.disabled = back.disabled = cancel.disabled = false;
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
  const { apiClient } = await import("../../api/client.ts");
  const notice = panel.querySelector<HTMLElement>("[data-session-notice]");
  const phase = panel.querySelector<HTMLElement>("[data-session-phase]");
  const detail = panel.querySelector<HTMLElement>("[data-session-detail]");
  const output = panel.querySelector<HTMLElement>("[data-session-output]");
  const evidencePanel = panel.querySelector<HTMLElement>("[data-session-evidence]");
  const evidenceList = panel.querySelector<HTMLElement>("[data-session-evidence-list]");
  const investigateButton = panel.querySelector<HTMLButtonElement>('[data-session-action="investigate"]');
  const exportButton = panel.querySelector<HTMLButtonElement>('[data-session-action="export"]');
  const investigation = panel.querySelector<HTMLElement>("[data-session-investigation]");
  if (!notice || !phase || !detail || !output || !evidencePanel || !evidenceList || !investigateButton || !exportButton || !investigation) return;

  let latest: JavaRuntimeSessionStatus | undefined;
  let actionPending = false;
  let evidence: JavaRuntimeEvidence[] = [];
  let evidenceRequest = 0;

  async function refreshStatus(): Promise<void> {
    if (!panel?.isConnected || !selectedID || !detail || !phase) return;
    let keepPolling = true;
    try {
      const status = await apiClient.getJavaRuntimeSessionStatus({ id: selectedID });
      if (!panel.isConnected) return;
      if (JSON.stringify(status) !== JSON.stringify(latest)) {
        const firstStatus = latest === undefined;
        const permissionChanged = latest !== undefined && latest.canInvestigate !== status.canInvestigate;
        latest = status;
        if (permissionChanged && investigation) investigation.replaceChildren();
        if (firstStatus || permissionChanged) void refreshEvidence();
        detail.innerHTML = detailMarkup(status, initialTemplate);
        const commandForm = detail.querySelector<HTMLFormElement>("[data-command-form]");
        if (commandForm) updateCommandFields(commandForm);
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
        evidence = [];
        evidenceRequest += 1;
        detail.replaceChildren();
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

  async function refreshEvidence(): Promise<void> {
    if (!evidencePanel || !evidenceList || !exportButton || !panel?.isConnected || !latest) return;
    evidencePanel.hidden = false;
    const request = ++evidenceRequest;
    try {
      const result = await apiClient.listJavaRuntimeEvidence({ id: selectedID });
      if (panel.isConnected && latest && request === evidenceRequest) {
        evidence = result.items;
        exportButton.hidden = evidence.length === 0;
        evidenceList.innerHTML = javaEvidenceMarkup(evidence, latest.canInvestigate);
        if (investigateButton) investigateButton.hidden = !latest.canInvestigate || result.items.length === 0;
      }
    } catch (error) {
      if (panel.isConnected && request === evidenceRequest) {
        evidence = [];
        exportButton.hidden = true;
        evidenceList.textContent = javaSessionError(error);
        if (investigateButton) investigateButton.hidden = true;
      }
    }
  }

  async function investigate(): Promise<void> {
    if (!latest?.canInvestigate || !investigation || !evidenceList || !investigateButton || investigateButton.disabled) return;
    const ids = Array.from(evidenceList.querySelectorAll<HTMLInputElement>("[data-evidence-id]:checked"),
      (input) => input.dataset.evidenceId ?? "");
    if (ids.length < 1 || ids.length > 10) {
      investigation.textContent = "请选择 1 至 10 条 JVM 快照。";
      return;
    }
    investigateButton.disabled = true;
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
      investigateButton.disabled = false;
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
          if (!evidence.length) return;
          const url = URL.createObjectURL(new Blob([JSON.stringify(evidence, null, 2)], { type: "application/json" }));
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
          const form = detail.querySelector<HTMLFormElement>("[data-command-form]");
          const template = form?.querySelector<HTMLSelectElement>("[data-session-template]")?.value;
          if (!form || !template || !Object.hasOwn(templates, template)) return;
          const body: JavaRuntimeCommand = { template: template as JavaRuntimeCommand["template"] };
          const values = new FormData(form);
          if (body.template === "thread.stack") body.threadId = Number(values.get("threadId"));
          if (body.template === "class.search" || body.template === "method.search") body.className = String(values.get("className")).trim();
          if (body.template === "method.search") body.methodName = String(values.get("methodName")).trim();
          output.textContent = "";
          output.hidden = true;
          notice.textContent = "正在执行诊断模板…";
          const result = await apiClient.runJavaRuntimeCommand({ id: selectedID, body });
          if (!panel?.isConnected || !latest?.canCommand) return;
          output.textContent = result.output;
          output.hidden = false;
          switch (result.evidenceStatus) {
            case "saved":
              notice.textContent = "模板执行完成，JVM 快照已保存。";
              await refreshEvidence();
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
    if (button.dataset.commandGroup !== undefined) {
      const group = templateGroups[Number(button.dataset.commandGroup)];
      const form = detail.querySelector<HTMLFormElement>("[data-command-form]");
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
    const field = event.target as HTMLSelectElement;
    if (field.matches("[data-session-template]") && field.form) updateCommandFields(field.form);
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
