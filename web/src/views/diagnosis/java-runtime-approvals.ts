import type { JavaRuntimeApprovals, JavaRuntimeInstances } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaSessionDate, javaSessionError } from "./java-runtime-sessions.ts";

const states = { PENDING: "待审批", APPROVED: "已批准", REJECTED: "已驳回", EXPIRED: "已过期", USED: "已使用" } satisfies Record<JavaRuntimeApprovals["items"][number]["status"], string>;

export function renderJavaRuntimeApprovals(result: JavaRuntimeInstances): string {
  if (!result.approvalRequired || (!result.canRequestApproval && !result.canReviewApproval)) return "";
  return `<section class="panel table-panel java-runtime-table java-approval-panel" id="java-approval-panel" role="tabpanel" data-java-approvals aria-labelledby="java-approval-tab" hidden>
    <div class="panel-heading java-session-heading"><div><h2>诊断审批</h2><p class="muted">${h(result.cluster)} / ${h(result.namespace)}</p></div></div><div class="java-runtime-filter">
    <p class="muted">待审批有效期 24 小时。批准后 30 分钟内可启动一次诊断。</p>
    <div class="java-runtime-search"><label>审批状态<select data-approval-filter><option value="">全部状态</option>${Object.entries(states).map(([value, label]) => `<option value="${value}">${label}</option>`).join("")}</select></label>
      <button class="button secondary" type="button" data-approval-refresh>刷新审批</button></div>
    <p role="status" data-approval-notice></p></div><div data-approval-items></div>
  </section>`;
}

export function javaApprovalExecutionReason(result: JavaRuntimeInstances): string {
  switch (result.executionReason) {
    case "EXECUTION_NOT_CONFIGURED": return "当前集群或命名空间未开通 Java 运行时执行。";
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
  if (!panel || !notice || !list || !filter) return;
  const { apiClient } = await import("../../api/client.ts");
  if (!panel.isConnected) return;
  const scope = { cluster: result.cluster, namespace: result.namespace };
  const pendingCount = root.querySelector<HTMLElement>("[data-approval-count]");
  let data: JavaRuntimeApprovals | undefined;
  let busy = false;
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
        <td>${review ? action("批准", "APPROVED", "") + action("驳回", "REJECTED") : approved
          ? result.sessionCreate ? action("启动诊断", "start", "") : action("查看启动条件", "conditions") : "—"}</td></tr>`;
    }).join("")}</tbody></table></div>` : '<p class="muted">当前筛选下暂无审批记录。</p>';
  }
  async function refresh(): Promise<void> {
    if (!panel?.isConnected || !notice || !list || busy) return;
    busy = true;
    notice.textContent = "正在查询审批…";
    try {
      data = await apiClient.listJavaRuntimeApprovals(scope);
      render();
      const count = data.items.filter(({ status }) => status === "PENDING").length;
      if (pendingCount) { pendingCount.textContent = String(count); pendingCount.hidden = count === 0; }
      notice.textContent = "";
    } catch (error) {
      data = undefined;
      list.replaceChildren();
      notice.textContent = javaSessionError(error);
    } finally { busy = false; }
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
      notice.textContent = javaApprovalExecutionReason(result);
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
