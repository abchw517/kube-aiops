import type { JavaRuntimeInvestigation, JavaRuntimeEvidence, JavaRuntimeInstances, JavaRuntimeSession, JavaRuntimeSessionStatus, JavaRuntimeTarget } from "../../api/generated.ts";
import { escapeHtml } from "../../components/html.ts";

const stateLabels: Record<JavaRuntimeSession["state"], string> = {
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

function evidenceMarkup(items: JavaRuntimeEvidence[], canInvestigate: boolean): string {
  if (items.length === 0) return "<p>暂无 JVM 基础信息快照。</p>";
  return items.map((item) => `<details>
    <summary>${escapeHtml(new Date(item.collectedAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }))} · PID ${escapeHtml(String(item.pid))} · JVM 基础信息</summary>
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
const errorLabels: Record<string, string> = {
  FORBIDDEN: "当前账号没有这项会话操作权限。",
  RUNTIME_UNAVAILABLE: "诊断执行服务暂不可用，请检查集群连接和运行时配置。",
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

function errorMessage(error: unknown): string {
  const response = error as { status?: number; body?: { error?: { code?: string } } } | null;
  const code = response?.body?.error?.code;
  if (code && errorLabels[code]) return errorLabels[code];
  if (response?.status === 401) return "登录已过期，请重新登录。";
  if (response?.status === 404) return "找不到该会话。";
  return "诊断会话请求失败，请重试。";
}

export function renderJavaRuntimeSessions(): string {
  return `<section class="panel java-sessions" data-java-sessions>
    <div class="java-session-heading"><h2>我的诊断会话</h2><button type="button" class="button secondary" data-session-action="list">刷新列表</button></div>
    <p class="muted" role="status" data-session-notice></p>
    <div data-session-list></div><div data-session-detail></div>
    <p class="muted java-session-phase" data-session-phase role="status"></p>
    <pre data-session-output hidden></pre>
    <section data-session-evidence hidden aria-label="会话证据">
      <div class="java-session-heading"><h3>会话证据</h3><button class="button secondary" type="button" data-session-action="evidence">刷新证据</button></div>
      <div data-session-evidence-list></div>
      <button class="button" type="button" data-session-action="investigate" hidden>调查所选证据</button>
      <div data-session-investigation aria-live="polite"></div>
    </section>
    <dialog data-session-confirm><form method="dialog">
      <h2>发起 Java 诊断</h2><p data-session-target></p>
      <p>将在目标 Pod 注入临时调试容器。确认 JVM 后才会连接 Arthas。默认会话有效期为 15 分钟。</p>
      <button class="button secondary" value="cancel">取消</button>
      <button class="button" value="create">确认发起</button>
    </form></dialog>
  </section>`;
}

function detailMarkup(status: JavaRuntimeSessionStatus): string {
  const s = status.session;
  const candidates = s.state === "DISCOVERING_PID" && status.canSelect && status.candidates.length > 0
    ? `<label>选择 JVM <select data-session-pid aria-label="选择 JVM">
       <option value="">请选择 PID</option>
       ${status.candidates.map(({ pid }) => `<option value="${pid}">PID ${pid}</option>`).join("")}</select></label>
       <button class="button" type="button" data-session-action="select">确认 JVM</button>`
    : "";
  const command = s.state === "ACTIVE" && status.canCommand
    ? `<label>诊断模板 <select data-session-template aria-label="诊断模板">
       <option value="jvm.info">JVM 基础信息</option><option value="jvm.dashboard">JVM Dashboard</option>
       <option value="thread.top">繁忙线程</option></select></label>
       <button class="button" type="button" data-session-action="command">执行模板</button>`
    : "";
  const end = status.canEnd && !terminal.has(s.state) && s.state !== "STOPPING"
    ? `<button class="button secondary" type="button" data-session-action="end">${s.state === "ACTIVE" ? "停止诊断" : "取消诊断"}</button>`
    : "";
  const cleanup = s.state === "STOPPING" ? "<p>正在确认 Arthas 已退出。清理期间该目标会保留会话占用。</p>" : "";
  const errorHint = s.errorCode ? errorLabels[s.errorCode] ?? "会话状态发生变化。" : "";
  return `<h3>${escapeHtml(s.target.pod)} / ${escapeHtml(s.target.container)}</h3>
    <p><strong>${stateLabels[s.state]}</strong> · ${escapeHtml(s.target.cluster)} / ${escapeHtml(s.target.namespace)} · 到期 ${escapeHtml(new Date(s.expiresAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }))}</p>
    ${errorHint ? `<p>${escapeHtml(errorHint)}</p>` : ""}${cleanup}
    <div class="java-session-actions">${candidates}${command}${end}</div>`;
}

export async function bindJavaRuntimeSessions(root: HTMLElement, discovery?: JavaRuntimeInstances, initialSessionID?: string): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-sessions]");
  if (!panel) return;
  const { apiClient } = await import("../../api/client.ts");
  const notice = panel.querySelector<HTMLElement>("[data-session-notice]");
  const phase = panel.querySelector<HTMLElement>("[data-session-phase]");
  const list = panel.querySelector<HTMLElement>("[data-session-list]");
  const detail = panel.querySelector<HTMLElement>("[data-session-detail]");
  const output = panel.querySelector<HTMLElement>("[data-session-output]");
  const evidencePanel = panel.querySelector<HTMLElement>("[data-session-evidence]");
  const evidenceList = panel.querySelector<HTMLElement>("[data-session-evidence-list]");
  const investigateButton = panel.querySelector<HTMLButtonElement>('[data-session-action="investigate"]');
  const investigation = panel.querySelector<HTMLElement>("[data-session-investigation]");
  const dialog = panel.querySelector<HTMLDialogElement>("[data-session-confirm]");
  const targetLabel = panel.querySelector<HTMLElement>("[data-session-target]");
  if (!notice || !phase || !list || !detail || !output || !dialog || !targetLabel || !evidencePanel || !evidenceList || !investigateButton || !investigation) return;

  let selectedID = "";
  let latest: JavaRuntimeSessionStatus | undefined;
  let pendingTarget: JavaRuntimeTarget | undefined;
  let actionPending = false;
  let selectedGeneration = 0;
  let timer = 0;

  async function refreshList(): Promise<void> {
    const result = await apiClient.listJavaRuntimeSessions({});
    if (!panel?.isConnected || !list) return;
    list.innerHTML = result.items.length === 0 ? "<p>暂无诊断会话。</p>" : `<ul>${result.items.map((s) =>
      `<li><button class="button secondary" type="button" data-session-action="open" data-session-id="${escapeHtml(s.id)}">
      ${escapeHtml(s.target.pod)} / ${escapeHtml(s.target.container)} · ${stateLabels[s.state]}</button></li>`
    ).join("")}</ul>`;
  }

  async function refreshStatus(generation: number): Promise<void> {
    if (!panel?.isConnected || !selectedID || !detail || !phase || generation !== selectedGeneration) return;
    let keepPolling = true;
    try {
      const status = await apiClient.getJavaRuntimeSessionStatus({ id: selectedID });
      if (!panel.isConnected || generation !== selectedGeneration) return;
      if (JSON.stringify(status) !== JSON.stringify(latest)) {
        const permissionChanged = latest !== undefined && latest.canInvestigate !== status.canInvestigate;
        latest = status;
        if (permissionChanged && investigation) investigation.replaceChildren();
        if (permissionChanged && evidencePanel && !evidencePanel.hidden) void refreshEvidence(generation);
        detail.innerHTML = detailMarkup(status);
      }
      phase.dataset.reported = "true";
      phase.textContent = stateLabels[status.session.state];
      keepPolling = !terminal.has(status.session.state);
      if (!keepPolling) await refreshList();
    } catch (error) {
      if (generation !== selectedGeneration) return;
      delete phase.dataset.reported;
      phase.textContent = errorMessage(error);
      const httpStatus = (error as { status?: number } | null)?.status;
      keepPolling = httpStatus !== 401 && httpStatus !== 403 && httpStatus !== 404;
      if (!keepPolling) {
        latest = undefined;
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
    if (keepPolling && generation === selectedGeneration && panel.isConnected) {
      timer = window.setTimeout(() => { void refreshStatus(generation); }, 1500);
    }
  }

  async function refreshEvidence(generation: number): Promise<void> {
    if (!evidencePanel || !evidenceList || !panel?.isConnected || !latest || generation !== selectedGeneration) return;
    evidencePanel.hidden = false;
    try {
      const result = await apiClient.listJavaRuntimeEvidence({ id: selectedID });
      if (generation === selectedGeneration && panel.isConnected && latest) {
        evidenceList.innerHTML = evidenceMarkup(result.items, latest.canInvestigate);
        if (investigateButton) investigateButton.hidden = !latest.canInvestigate || result.items.length === 0;
      }
    } catch (error) {
      if (generation === selectedGeneration) {
        evidenceList.textContent = errorMessage(error);
        if (investigateButton) investigateButton.hidden = true;
      }
    }
  }

  async function openSession(id: string): Promise<void> {
    window.clearTimeout(timer);
    selectedID = id;
    latest = undefined;
    if (output && detail && phase) {
      output.textContent = "";
      output.hidden = true;
      detail.replaceChildren();
      delete phase.dataset.reported;
      phase.textContent = "正在读取会话状态…";
    }
    if (evidencePanel && evidenceList) {
      evidencePanel.hidden = true;
      evidenceList.replaceChildren();
    }
    investigation?.replaceChildren();
    if (investigateButton) investigateButton.hidden = true;
    selectedGeneration += 1;
    const generation = selectedGeneration;
    await refreshStatus(generation);
    await refreshEvidence(generation);
  }

  async function investigate(): Promise<void> {
    if (!latest?.canInvestigate || !investigation || !evidenceList || !investigateButton || investigateButton.disabled) return;
    const ids = Array.from(evidenceList.querySelectorAll<HTMLInputElement>("[data-evidence-id]:checked"),
      (input) => input.dataset.evidenceId ?? "");
    if (ids.length < 1 || ids.length > 10) {
      investigation.textContent = "请选择 1 至 10 条 JVM 快照。";
      return;
    }
    const generation = selectedGeneration;
    investigateButton.disabled = true;
    investigation.textContent = "正在调查所选证据…";
    try {
      const result = await apiClient.investigateJavaRuntimeEvidence({ id: selectedID, body: { evidenceIds: ids } });
      if (panel?.isConnected && generation === selectedGeneration && latest?.canInvestigate) {
        investigation.innerHTML = investigationMarkup(result);
      }
    } catch (error) {
      if (panel?.isConnected && generation === selectedGeneration && latest?.canInvestigate) {
        investigation.textContent = errorMessage(error);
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
        case "list": await refreshList(); break;
        case "evidence": await refreshEvidence(selectedGeneration); break;
        case "open": if (button.dataset.sessionId) await openSession(button.dataset.sessionId); break;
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
          const template = detail.querySelector<HTMLSelectElement>("[data-session-template]")?.value;
          if (template !== "jvm.info" && template !== "jvm.dashboard" && template !== "thread.top") return;
          output.textContent = "";
          output.hidden = true;
          notice.textContent = "正在执行诊断模板…";
          const result = await apiClient.runJavaRuntimeCommand({ id: selectedID, body: { template } });
          output.textContent = result.output;
          output.hidden = false;
          switch (result.evidenceStatus) {
            case "saved":
              notice.textContent = "模板执行完成，JVM 快照已保存。";
              await refreshEvidence(selectedGeneration);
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
          if (latest?.session.state === "ACTIVE") await apiClient.stopJavaRuntimeSession({ id: selectedID });
          else await apiClient.cancelJavaRuntimeSession({ id: selectedID });
          notice.textContent = "请求已接受，正在确认清理结果。";
          return;
      }
    } catch (error) {
      notice.textContent = errorMessage(error);
    } finally {
      button.disabled = false;
      actionPending = false;
    }
  }

  panel.addEventListener("click", (event) => {
    const button = (event.target as Element | null)?.closest<HTMLButtonElement>("[data-session-action]");
    if (button?.dataset.sessionAction === "investigate") void investigate();
    else if (button) void action(button);
  });
  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-java-session-create]")) {
    button.addEventListener("click", () => {
      if (actionPending || !discovery?.sessionCreate) return;
      const item = discovery.items[Number(button.dataset.javaSessionCreate)];
      if (!item?.containerId) return;
      pendingTarget = {
        cluster: discovery.cluster, namespace: discovery.namespace, pod: item.pod,
        podUid: item.podUid, container: item.container, containerId: item.containerId,
      };
      targetLabel.textContent = `${item.pod} / ${item.container} · ${discovery.cluster} / ${discovery.namespace}`;
      dialog.returnValue = "";
      dialog.showModal();
    });
  }
  dialog.addEventListener("close", async () => {
    const target = pendingTarget;
    pendingTarget = undefined;
    if (dialog.returnValue !== "create" || !target || actionPending) return;
    actionPending = true;
    notice.textContent = "正在提交会话…";
    try {
      const session = await apiClient.createJavaRuntimeSession({ body: { target } });
      notice.textContent = "会话已提交。";
      await openSession(session.id);
      await refreshList();
    } catch (error) {
      notice.textContent = errorMessage(error);
    } finally {
      actionPending = false;
    }
  });
  if (initialSessionID) void openSession(initialSessionID);
  void refreshList().catch((error) => { notice.textContent = errorMessage(error); });
}
