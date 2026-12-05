import type { JavaRuntimeApproval, JavaRuntimeInstances } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaSessionDate, javaSessionError } from "./java-runtime-sessions.ts";

const states = { PENDING: "待审批", APPROVED: "已批准", REJECTED: "已驳回", EXPIRED: "已过期", USED: "已使用" } satisfies Record<JavaRuntimeApproval["status"], string>;

export function renderJavaRuntimeApprovals(result: JavaRuntimeInstances): string {
  if (!result.approvalRequired || (!result.canRequestApproval && !result.canReviewApproval)) return "";
  return `<section class="panel table-panel" data-java-approvals>
    <div class="panel-heading"><h2>诊断审批</h2><button class="button secondary" type="button" data-approval-refresh>刷新审批</button></div>
    <p class="muted">批准后 30 分钟内可使用一次。提交申请和审批都只记录状态。</p>
    <p role="status" data-approval-notice></p><div data-approval-items></div>
  </section>`;
}

export async function bindJavaRuntimeApprovals(root: HTMLElement, result: JavaRuntimeInstances): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-approvals]");
  const notice = panel?.querySelector<HTMLElement>("[data-approval-notice]");
  const list = panel?.querySelector<HTMLElement>("[data-approval-items]");
  if (!panel || !notice || !list) return;
  const { apiClient } = await import("../../api/client.ts");
  if (!panel.isConnected) return;
  const scope = { cluster: result.cluster, namespace: result.namespace };
  let items: JavaRuntimeApproval[] = [];
  let busy = false;
  async function refresh() {
    if (!panel?.isConnected || !notice || !list || busy) return;
    busy = true;
    notice.textContent = "正在查询审批…";
    try {
      const data = await apiClient.listJavaRuntimeApprovals(scope);
      items = data.items;
      list.innerHTML = items.length ? `<div class="table-wrap"><table><thead><tr><th>目标</th><th>工单 / 申请人</th><th>状态 / 审批人</th><th>到期</th><th>操作</th></tr></thead><tbody>${items.map((item, index) => {
        const own = item.requester === data.viewer;
        const review = !own && data.canReview && item.status === "PENDING";
        const start = own && result.sessionCreate && item.status === "APPROVED";
        return `<tr><td>${h(item.target.pod)} / ${h(item.target.container)}</td><td>${h(item.ticket)} / ${h(item.requester)}</td>
          <td>${states[item.status]} ${item.reviewer ? `/ ${h(item.reviewer)}` : ""}</td><td>${h(javaSessionDate(item.expiresAt))}</td>
          <td>${review ? `<button class="button" data-approval-index="${index}" data-approval-action="APPROVED">批准</button>
            <button class="button secondary" data-approval-index="${index}" data-approval-action="REJECTED">驳回</button>` :
            start ? `<button class="button" data-approval-index="${index}" data-approval-action="start">启动诊断</button>` : "—"}</td></tr>`;
      }).join("")}</tbody></table></div>` : "<p>当前范围暂无审批记录。</p>";
      notice.textContent = "";
    } catch (error) {
      items = [];
      list.replaceChildren();
      notice.textContent = javaSessionError(error);
    } finally { busy = false; }
  }
  panel.querySelector("[data-approval-refresh]")?.addEventListener("click", () => { void refresh(); });
  root.addEventListener("java-approval-created", () => { void refresh(); });
  list.addEventListener("click", async (event) => {
    const button = (event.target as Element).closest<HTMLButtonElement>("[data-approval-index]");
    if (!button || busy) return;
    const item = items[Number(button.dataset.approvalIndex)];
    if (!item) return;
    const action = button.dataset.approvalAction;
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
