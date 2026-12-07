import type { JavaRuntimeApprovals, JavaRuntimeInstances } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaRuntimePaths, javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaSessionDate, javaSessionError } from "./java-runtime-sessions.ts";

const states = { PENDING: "待审批", APPROVED: "已批准", REJECTED: "已驳回", EXPIRED: "已过期", USED: "已使用" } satisfies Record<JavaRuntimeApprovals["items"][number]["status"], string>;

export function renderJavaRuntimeApprovals(result: JavaRuntimeInstances): string {
  if (!result.approvalRequired || (!result.canRequestApproval && !result.canReviewApproval)) return "";
  return `<section class="table-panel java-runtime-table java-approval-panel" id="java-approval-panel" role="tabpanel" data-java-approvals aria-labelledby="java-approval-tab" hidden>
    <div class="java-approval-toolbar">
      <div><h2>诊断审批</h2><p class="muted java-approval-scope">${h(result.cluster)} / ${h(result.namespace)}</p></div>
      <div class="java-approval-controls">
        <label>审批状态<select data-approval-filter><option value="">全部状态</option>${Object.entries(states).map(([value, label]) => `<option value="${value}">${label}</option>`).join("")}</select></label>
        <button class="button secondary" type="button" data-approval-refresh>刷新审批</button>
      </div>
      <p class="muted java-approval-limits">待审批有效期 24 小时。批准后 30 分钟内可启动一次诊断。</p>
    </div>
    <p role="status" class="java-approval-feedback" data-approval-notice></p>
    <aside class="java-approval-conditions" data-approval-conditions tabindex="-1" hidden>
      <strong>启动条件</strong><p data-approval-reason></p>
      <a href="${javaRuntimePaths.policy}?${h(new URLSearchParams({ cluster: result.cluster, namespace: result.namespace }).toString())}">查看当前范围的运行策略</a>
    </aside>
    <div data-approval-items></div>
  </section>`;
}

export function javaApprovalExecutionReason(result: Pick<JavaRuntimeInstances, "executionReason">): string {
  switch (result.executionReason) {
    case "EXECUTION_NOT_CONFIGURED": return "Java 运行时执行器尚未配置，请在运行策略核对执行器状态。";
    case "EXECUTION_CLUSTER_UNBOUND": return "所选集群未绑定 Java 运行时执行器，请核对 API 部署中的集群 ID。";
    case "EXECUTION_NAMESPACE_NOT_ALLOWED": return "此命名空间未加入执行器允许范围，请核对 API 部署中的命名空间列表。";
    case "EXECUTION_CLUSTER_ENDPOINT_MISMATCH": return "执行器地址与集群目录中的直连地址不匹配，请核对集群接入和执行器配置。";
    case "EXECUTION_POLICY_DISABLED": return "当前命名空间的会话策略已关闭新诊断。";
    case "EXECUTION_IMAGE_UNAVAILABLE": return "此范围没有可用的 Arthas 调试镜像，请在运行策略中核对。";
    case "EXECUTION_SAFETY_GATE": return "当前范围处于仅恢复模式，暂时无法启动新诊断。";
    case "SESSION_PERMISSION_REQUIRED": return "当前账号缺少该范围的会话读取或创建权限。";
    default: return "请刷新实例，重新核对运行时执行条件。";
  }
}

export async function bindJavaRuntimeApprovals(root: HTMLElement, result: JavaRuntimeInstances): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-approvals]");
  const notice = panel?.querySelector<HTMLElement>("[data-approval-notice]");
  const list = panel?.querySelector<HTMLElement>("[data-approval-items]");
  const filter = panel?.querySelector<HTMLSelectElement>("[data-approval-filter]");
  const conditions = panel?.querySelector<HTMLElement>("[data-approval-conditions]");
  const reason = conditions?.querySelector<HTMLElement>("[data-approval-reason]");
  if (!panel || !notice || !list || !filter || !conditions || !reason) return;
  const { apiClient } = await import("../../api/client.ts");
  if (!panel.isConnected) return;
  const scope = { cluster: result.cluster, namespace: result.namespace };
  const pendingCounts = root.querySelectorAll<HTMLElement>("[data-approval-count]");
  let data: JavaRuntimeApprovals | undefined;
  let busy = false;
  let currentReason = result.executionReason;
  let canStart = result.sessionCreate;
  function render(): void {
    if (!data || !list || !filter) return;
    const { viewer, canReview } = data;
    const items = data.items.filter((item) => !filter.value || item.status === filter.value);
    list.innerHTML = items.length ? `<div class="table-wrap"><table aria-label="诊断审批记录"><thead><tr><th>目标 Pod / 容器</th><th>工单 / 申请人</th><th>状态 / 审批人</th><th>有效截止</th><th>操作</th></tr></thead><tbody>${items.map((item) => {
      const own = item.requester === viewer;
      const review = !own && canReview && item.status === "PENDING";
      const approved = own && item.status === "APPROVED";
      const reviewer = item.reviewer?.match(/^ldap:cn=([^,]+)/i)?.[1] ?? item.reviewer?.replace(/^(ldap|local):/, "");
      const action = (label: string, name: string, style = "secondary") => `<button class="button ${style}" type="button" data-approval-index="${h(item.id)}" data-approval-action="${name}">${label}</button>`;
      return `<tr><td><strong>${h(item.target.pod)}</strong><br>${h(item.target.container)}</td><td>${h(item.ticket)}<br><span class="muted">${h(item.requester)}</span></td>
        <td><span class="status-pill ${item.status === "PENDING" ? "warning" : ""}">${states[item.status]}</span>${reviewer ? `<details class="java-approval-reviewer"><summary>${h(reviewer)}</summary><span>${h(item.reviewer ?? "")}</span></details>` : ""}</td>
        <td>${["PENDING", "APPROVED", "EXPIRED"].includes(item.status) ? h(javaSessionDate(item.expiresAt)) : "—"}</td>
        <td><div class="java-approval-actions">${review ? action("批准", "APPROVED", "") + action("驳回", "REJECTED") : approved
          ? canStart ? action("启动诊断", "start", "") : action("查看启动条件", "conditions") : "—"}</div></td></tr>`;
    }).join("")}</tbody></table></div>` : '<p class="muted">当前筛选下暂无审批记录。</p>';
  }
  async function refresh(): Promise<void> {
    if (!panel?.isConnected || !notice || !list || busy) return;
    busy = true;
    const refreshButton = panel.querySelector<HTMLButtonElement>("[data-approval-refresh]");
    if (refreshButton) refreshButton.disabled = true;
    notice.textContent = "正在查询审批…";
    try {
      const [approvals, capability] = await Promise.allSettled([
        apiClient.listJavaRuntimeApprovals(scope), apiClient.getJavaRuntimePolicy(scope),
      ]);
      if (approvals.status === "rejected") throw approvals.reason;
      data = approvals.value;
      if (capability.status === "fulfilled") {
        currentReason = capability.value.executionReason;
        canStart = currentReason === "AVAILABLE";
      } else {
        currentReason = result.executionReason;
        canStart = result.sessionCreate;
      }
      if (conditions && reason && !conditions.hidden) {
        conditions.hidden = canStart === true;
        reason.textContent = javaApprovalExecutionReason({ executionReason: currentReason });
      }
      render();
      const count = data.items.filter(({ status }) => status === "PENDING").length;
      for (const badge of pendingCounts) { badge.textContent = String(count); if (badge.dataset.approvalCount === "tab") badge.hidden = count === 0; }
      notice.textContent = "";
    } catch (error) {
      data = undefined;
      list.replaceChildren();
      notice.textContent = javaSessionError(error);
    } finally {
      busy = false;
      if (refreshButton) refreshButton.disabled = false;
    }
  }
  filter.addEventListener("change", render);
  panel.querySelector("[data-approval-refresh]")?.addEventListener("click", () => { void refresh(); });
  panel.addEventListener("java-approval-created", () => { void refresh(); });
  list.addEventListener("click", async (event) => {
    const button = (event.target as Element).closest<HTMLButtonElement>("[data-approval-index]");
    if (!button || busy) return;
    const item = data?.items.find(({ id }) => id === button.dataset.approvalIndex);
    if (!item) return;
    const action = button.dataset.approvalAction;
    if (action === "conditions") {
      reason.textContent = javaApprovalExecutionReason({ executionReason: currentReason });
      conditions.hidden = false;
      conditions.focus();
      return;
    }
    busy = true;
    button.disabled = true;
    try {
      if (action === "start") {
        const session = await apiClient.createJavaRuntimeSession({ body: { target: item.target, approvalId: item.id } });
        if (panel.isConnected) window.location.hash = javaWorkbenchLink(session.id);
      } else if (action === "APPROVED" || action === "REJECTED") {
        await apiClient.reviewJavaRuntimeApproval({ id: item.id, body: { ...scope, decision: action } });
        busy = false;
        await refresh();
      }
    } catch (error) {
      notice.textContent = javaSessionError(error);
    } finally {
      button.disabled = false;
      busy = false;
    }
  });
  await refresh();
}
