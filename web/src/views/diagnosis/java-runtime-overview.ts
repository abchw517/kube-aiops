import type { JavaRuntimeAlertSuggestion, JavaRuntimeSession } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaExecutionReason } from "./java-runtime-capabilities.ts";
import { isTerminalSession, javaSessionDate, javaSessionError, javaSessionLabels } from "./java-runtime-sessions.ts";
import type { JavaRuntimePage } from "./java-runtime.ts";

const oneDay = 86_400_000;

export function isRecentJavaTask(task: JavaRuntimeSession, now: number): boolean {
  const created = Date.parse(task.createdAt);
  return created <= now && created >= now - oneDay;
}

export function javaTasksInScope(page: JavaRuntimePage): JavaRuntimeSession[] {
  return (page.tasks ?? []).filter(({ target }) =>
    !page.taskScope || (target.namespace === page.namespace && target.cluster === page.cluster));
}

type OverviewLink = (view: "instances" | "history" | "policy", filter?: string) => string;

export function renderJavaRuntimeOverview(page: JavaRuntimePage, link: OverviewLink): string {
  const tasks = page.namespace ? javaTasksInScope({ ...page, taskScope: true }) : [];
  const countsAvailable = Boolean(page.namespace && page.tasks && !page.taskError);
  const discovery = page.discoveryError ? undefined : page.result;
  const taskHint = "当前范围 · 本人最近 100 条记录内";
  const cards = [
    ["Java 候选", discovery?.items.length, "当前范围 · 已扫描 Pod 页", "查看候选", "instances", "candidate"],
    ["业务容器待定位", discovery?.unresolved, "当前 Pod 页 · 容器角色待定位", "查看待定位", "instances", "pending"],
    ["进行中的任务", countsAvailable ? tasks.filter(({ state }) => !isTerminalSession(state)).length : undefined, `含等待、执行与清理 · ${taskHint}`, "查看进行中", "history", "active"],
    ["近 24 小时任务", countsAvailable ? tasks.filter(task => isRecentJavaTask(task, page.taskCheckedAt ?? Date.now())).length : undefined, taskHint, "查看近 24 小时", "history", "day"],
  ] as const;
  const currentTask = tasks.find(({ state }) => !isTerminalSession(state));
  const alert = page.overviewAlert;
  const policy = page.overviewPolicy;
  const execution = policy?.executionReason ?? discovery?.executionReason;
  const podStatus = page.discoveryError ? "查询失败" : page.cachedResult ? "核对中" : discovery ? "可用" : "待核对";
  const executionStatus = page.cachedResult ? "待核对" : execution === "AVAILABLE" ? "已启用" : execution ? "暂不可用" : "待核对";
  const capabilities = [
    ["Pod 发现", podStatus, podStatus === "可用", ""],
    ["会话执行", executionStatus, executionStatus === "已启用", executionStatus === "暂不可用" ? javaExecutionReason({ executionReason: execution }) : ""],
    ["证据调查", policy ? policy.investigationBound ? "已绑定" : "未绑定" : "待核对", policy?.investigationBound, ""],
  ] as const;
  const policyHref = h(link("policy"));
  return `<div class="java-overview-content" data-java-overview-content>
    <section class="panel java-workspace-hero">
      <div><h2>Arthas 工作台</h2><p class="muted">从 JVM 实例发起诊断，或继续当前范围内的任务。</p>
        <div class="java-row-actions"><a class="button" data-java-overview-primary href="${h(link("instances", "all"))}">查看 JVM 实例</a>
          <a class="button secondary" href="${h(link("history"))}">查看诊断任务</a></div></div>
      <div class="java-workspace-next">
        ${currentTask ? `<h3>继续诊断</h3><p>${h(currentTask.target.pod)} / ${h(currentTask.target.container)}</p>
          <a class="button secondary" href="${h(javaWorkbenchLink(currentTask.id))}">进入会话</a>`
          : `<h3>当前范围</h3><p>${h(page.namespace ? `${page.cluster} / ${page.namespace}` : "请选择命名空间")}</p>
             <a class="button secondary" href="${policyHref}">查看运行策略</a>`}
      </div>
    </section>
    <section class="summary-grid java-runtime-metrics" aria-label="范围统计">${cards.map(([title, value, hint, label, view, filter]) =>
      `<article class="metric-card"><span>${title}</span><strong>${value ?? "—"}</strong><small>${hint}</small>
        <a class="java-overview-link" href="${h(link(view, filter))}">${label}</a></article>`).join("")}</section>
    <div class="java-overview-panels">
      <section class="panel java-overview-panel">
        <div class="java-session-heading"><div><h2>近期诊断任务</h2><p class="muted">按创建时间排序，最多显示 4 条。</p></div><a class="button secondary" href="${h(link("history"))}">全部任务</a></div>
        ${page.taskError ? `<p role="status">${h(page.taskError)}</p>` : !page.namespace ? '<p class="muted">选择命名空间后查看范围任务。</p>' : !page.tasks ? '<p class="muted">正在读取诊断任务…</p>' : tasks.length
          ? `<ul class="java-overview-list">${tasks.slice(0, 4).map(task => `<li>
              <div><strong>${h(task.target.pod)}</strong><small class="muted">${h(task.id.slice(0, 12))} · ${h(javaSessionDate(task.createdAt))}</small></div>
              <div class="java-overview-task-action"><span class="status-pill ${task.state === "FAILED" || task.state === "STALE" ? "danger" : isTerminalSession(task.state) ? "" : "warning"}">${javaSessionLabels[task.state]}</span>
                <a class="button secondary" href="${h(javaWorkbenchLink(task.id))}">${isTerminalSession(task.state) ? "查看结果" : "继续诊断"}</a></div>
            </li>`).join("")}</ul>`
          : '<p class="muted">当前范围暂无诊断任务。</p>'}
      </section>
      <section class="panel java-overview-panel">
        <div class="java-session-heading"><h2>告警与范围能力</h2><a class="button secondary" href="${policyHref}">运行策略</a></div>
        ${alert ? `<div class="notice warn java-overview-alert"><strong>${h(alert.title)}</strong><p>Alertmanager · 当前告警</p><button class="button secondary" type="button" data-java-overview-alert>核对告警目标</button></div>`
          : `<p class="muted">${!page.namespace ? "选择命名空间后核对告警。" : page.overviewAlertError || (page.overviewAlertLoaded ? "当前范围没有待核对的 JVM 告警。" : "正在核对当前范围告警…")}</p>`}
        <ul class="java-overview-list">${capabilities.map(([name, label, ok, detail]) => `<li><div><strong>${name}</strong>${detail ? `<small class="muted">${h(detail)}</small>` : ""}</div>
          <span class="status-pill ${ok ? "success" : "warning"}">${label}</span></li>`).join("")}</ul>
      </section>
    </div>
  </div>
  ${alert ? `<dialog class="java-runtime-dialog" data-java-overview-alert-dialog aria-labelledby="java-overview-alert-title">
    <div class="java-session-heading"><h2 id="java-overview-alert-title">核对告警目标</h2><form method="dialog"><button class="button secondary">关闭</button></form></div>
    <p>${h(alert.title)}</p><div data-java-overview-alert-result aria-live="polite"></div>
    <div class="java-session-actions"><a class="button secondary" href="${policyHref}">查看运行策略</a>
      <button class="button" type="button" data-java-overview-alert-check>核对当前目标</button>
      <button class="button" type="button" data-java-overview-alert-confirm hidden>确认发起诊断</button>
    </div></dialog>` : ""}`;
}

function alertTargetError(error: unknown): string {
  switch ((error as { status?: number } | null)?.status) {
    case 403: return "当前账号无权核对该告警目标。";
    case 404: return "告警已恢复或无法匹配 Java 容器，请刷新告警。";
    case 409: return "告警或目标身份已变化，请重新核对。";
    case 429: return "请求过于频繁，请稍后再核对。";
    default: return javaSessionError(error);
  }
}

export function bindJavaRuntimeOverview(root: HTMLElement, page: JavaRuntimePage): void {
  const alert = page.overviewAlert;
  const open = root.querySelector<HTMLButtonElement>("[data-java-overview-alert]");
  const dialog = root.querySelector<HTMLDialogElement>("[data-java-overview-alert-dialog]");
  const result = dialog?.querySelector<HTMLElement>("[data-java-overview-alert-result]");
  const check = dialog?.querySelector<HTMLButtonElement>("[data-java-overview-alert-check]");
  const confirm = dialog?.querySelector<HTMLButtonElement>("[data-java-overview-alert-confirm]");
  if (!alert?.sourceId || !open || !dialog || !result || !check || !confirm) return;
  const path = { sourceId: alert.sourceId, alertId: alert.id };
  let suggestion: JavaRuntimeAlertSuggestion | undefined;
  let pending = false;
  const isCurrent = () => dialog.isConnected && dialog.open;
  const setBusy = (busy: boolean) => { pending = check.disabled = confirm.disabled = busy; };
  open.addEventListener("click", () => {
    suggestion = undefined;
    confirm.hidden = true;
    result.textContent = `${page.cluster} / ${page.namespace} · 待核对当前 Pod 身份`;
    dialog.showModal();
  });
  check.addEventListener("click", async () => {
    if (pending) return;
    setBusy(true);
    suggestion = undefined;
    confirm.hidden = true;
    result.textContent = "正在核对当前 Pod 和容器身份…";
    try {
      const { apiClient } = await import("../../api/client.ts");
      const value = await apiClient.getJavaRuntimeAlertSuggestion(path);
      if (!isCurrent()) return;
      if (value.target.cluster !== page.cluster || value.target.namespace !== page.namespace) {
        result.textContent = "告警目标与当前范围不匹配，请刷新后重新核对。";
        return;
      }
      suggestion = value;
      const blocker = page.overviewPolicy?.executionReason ?? page.result?.executionReason;
      const canConfirm = value.canCreate && !page.discoveryError && blocker === "AVAILABLE";
      result.innerHTML = `<p>${h(value.target.pod)} / ${h(value.target.container)} · 已匹配当前范围</p>
        <p>${h(canConfirm ? "确认后将创建会话并进入诊断工作台选择 JVM。" :
          blocker && blocker !== "AVAILABLE" ? javaExecutionReason({ executionReason: blocker }) : "当前无法启动诊断，请核对运行策略。")}</p>`;
      confirm.hidden = !canConfirm;
    } catch (error) {
      if (isCurrent()) result.textContent = alertTargetError(error);
    } finally { setBusy(false); }
  });
  confirm.addEventListener("click", async () => {
    if (pending || confirm.hidden || !suggestion?.canCreate) return;
    setBusy(true);
    const { target } = suggestion;
    try {
      const { apiClient } = await import("../../api/client.ts");
      const session = await apiClient.confirmJavaRuntimeAlertSuggestion({ ...path, body: { target, confirmed: true } });
      if (isCurrent()) window.location.hash = javaWorkbenchLink(session.id);
    } catch (error) {
      if (isCurrent()) {
        confirm.hidden = true;
        suggestion = undefined;
        result.textContent = alertTargetError(error);
      }
    } finally { setBusy(false); }
  });
  dialog.addEventListener("close", () => { suggestion = undefined; confirm.hidden = true; });
}
