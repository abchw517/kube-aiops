import type { JavaRuntimeOperation } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaSessionDate } from "./java-runtime-sessions.ts";
import type { JavaRuntimePage } from "./java-runtime.ts";

const actions = ["发起诊断", "选择 JVM", "执行命令", "结束会话", "取消会话", "会话结束", "证据调查", "创建堆快照", "下载堆快照", "修改默认快照路径", "执行控制窗口命令"];
const outcomes = ["成功", "失败", "拒绝", "已受理", "处理中"];
function options(values: string[]): string {
  return values.map((value) => `<option value="${h(value)}">${h(value)}</option>`).join("");
}

export function renderJavaRuntimeOperations(page: JavaRuntimePage): string {
  const global = page.canManageRules && !page.namespace;
  return `<section class="panel java-runtime-table" data-java-operations>
    <div class="java-runtime-filter"><form data-operation-filter>
      <label>集群<select name="cluster"><option value="">${page.canManageRules ? "全部集群" : "请选择集群"}</option>${(page.clusters ?? []).map(({id, name}) =>
        `<option value="${h(id)}" ${id === page.cluster && !global ? "selected" : ""}>${h(name)}</option>`).join("")}</select></label>
      <label>命名空间<select name="namespace" ${global ? "disabled" : ""}><option value="">请选择命名空间</option>${(global ? [] : page.namespaces ?? []).map(name =>
        `<option value="${h(name)}" ${name === page.namespace ? "selected" : ""}>${h(name)}</option>`).join("")}</select></label>
      <label>操作<select name="action"><option value="">全部操作</option>${options(actions)}</select></label>
      <label>结果<select name="result"><option value="">全部结果</option>${options(outcomes)}</select></label>
      <label>操作人 / Pod / 命令<input name="q" type="search" maxlength="80"></label><button class="button">查询记录</button>
    </form></div>
    <p class="muted java-runtime-message" role="status" data-operation-notice></p>
    <div data-operation-table></div>
    <div class="java-runtime-pagination"><button type="button" class="button secondary" data-operation-next hidden>更早记录</button></div>
    <dialog class="java-runtime-dialog java-runtime-drawer" data-operation-detail aria-labelledby="java-operation-title">
      <div class="java-session-heading"><h2 id="java-operation-title">JVM 操作记录</h2><form method="dialog"><button class="button secondary">关闭</button></form></div>
      <dl class="java-runtime-details" data-operation-fields></dl>
      <a class="button secondary" data-operation-session hidden>查看关联会话</a>
    </dialog>
  </section>`;
}

export async function bindJavaRuntimeOperations(root: HTMLElement, page: JavaRuntimePage): Promise<void> {
  const form = root.querySelector<HTMLFormElement>("[data-operation-filter]");
  const cluster = form?.querySelector<HTMLSelectElement>('[name="cluster"]');
  const namespace = form?.querySelector<HTMLSelectElement>('[name="namespace"]');
  const table = root.querySelector<HTMLElement>("[data-operation-table]");
  const notice = root.querySelector<HTMLElement>("[data-operation-notice]");
  const next = root.querySelector<HTMLButtonElement>("[data-operation-next]");
  const dialog = root.querySelector<HTMLDialogElement>("[data-operation-detail]");
  const fields = dialog?.querySelector<HTMLElement>("[data-operation-fields]");
  const sessionLink = dialog?.querySelector<HTMLAnchorElement>("[data-operation-session]");
  if (!form || !cluster || !namespace || !table || !notice || !next || !dialog || !fields || !sessionLink) return;
  const { apiClient } = await import("../../api/client.ts");
  let sequence = 0;
  let nextID = 0;
  let items: JavaRuntimeOperation[] = [];
  const load = async (before?: number) => {
    const request = ++sequence;
    const scope = cluster.value ? { cluster: cluster.value, namespace: namespace.value } : {};
    table.replaceChildren();
    items = [];
    next.hidden = true;
    if ((cluster.value && !namespace.value) || (!cluster.value && !page.canManageRules)) {
      notice.textContent = "请选择有操作记录权限的集群和命名空间。";
      return;
    }
    const values = new FormData(form);
    notice.textContent = "正在查询 JVM 操作记录…";
    try {
      const result = await apiClient.listJavaRuntimeOperations({ ...scope, before,
        q: String(values.get("q") ?? "").trim(), action: String(values.get("action") ?? ""), result: String(values.get("result") ?? "") });
      if (request !== sequence || !form.isConnected) return;
      items = result.items;
      nextID = result.next;
      next.hidden = nextID === 0;
      notice.textContent = items.length ? "时间 · UTC+8" : "当前筛选暂无操作记录。";
      if (!items.length) return;
      table.innerHTML = `<div class="table-wrap"><table aria-label="JVM 操作审计"><thead><tr><th>时间 / 操作人</th><th>目标范围 / Pod</th><th>操作 / 命令</th><th>结果</th><th>详情</th></tr></thead><tbody>
        ${items.map(item => `<tr><td>${javaSessionDate(new Date(item.at).toISOString())}<br><small>${h(item.actor)}</small></td>
        <td>${h(item.cluster)} / ${h(item.namespace)}<br><small>${h(item.pod)}</small></td>
        <td>${h(item.action)}<br><code>${h(item.command || "—")}</code></td><td>${h(item.result)}</td>
        <td><button type="button" class="button secondary" data-operation-id="${item.id}">查看记录</button></td></tr>`).join("")}</tbody></table></div>`;
    } catch (error) {
      if (request !== sequence) return;
      notice.textContent = (error as { status?: number }).status === 403 ? "当前账号没有此范围的操作记录权限。" : "操作记录暂不可用，请重试。";
    }
  };
  cluster.addEventListener("change", async () => {
    const request = ++sequence;
    table.replaceChildren();
    next.hidden = true;
    namespace.innerHTML = '<option value="">请选择命名空间</option>';
    namespace.disabled = !cluster.value;
    if (!cluster.value) { void load(); return; }
    notice.textContent = "正在读取授权命名空间…";
    try {
      const { items } = await apiClient.listJavaRuntimeNamespaces({ cluster: cluster.value, purpose: "audit" });
      if (sequence !== request || !form.isConnected) return;
      namespace.insertAdjacentHTML("beforeend", options(items.map(({ name }) => name)));
      notice.textContent = items.length ? "请选择命名空间。" : "该集群无可查看的 JVM 操作记录范围。";
    } catch {
      if (sequence === request) notice.textContent = "暂时无法读取授权命名空间。";
    }
  });
  namespace.addEventListener("change", () => { void load(); });
  form.addEventListener("submit", event => { event.preventDefault(); void load(); });
  next.addEventListener("click", () => { if (nextID) void load(nextID); });
  table.addEventListener("click", event => {
    const id = Number((event.target as Element).closest<HTMLElement>("[data-operation-id]")?.dataset.operationId);
    const item = items.find(row => row.id === id);
    if (!item) return;
    const list = [
      ["操作人", item.actor], ["目标范围", `${item.cluster} / ${item.namespace}`], ["Pod", item.pod], ["Pod UID", item.podUid],
      ["容器", item.container], ["JVM", item.pid ? `PID ${item.pid}` : "—"], ["会话", item.sessionId || "—"],
      ["操作", item.action], ["命令", item.command || "—"], ["结果", item.result],
    ];
    fields.innerHTML = `<dt>时间</dt><dd>${javaSessionDate(new Date(item.at).toISOString())}</dd>` + list.map(([key, value]) =>
      `<dt>${h(key)}</dt><dd>${h(value)}</dd>`).join("");
    sessionLink.hidden = !/^[a-f0-9]{32}$/.test(item.sessionId);
    if (sessionLink.hidden) sessionLink.removeAttribute("href");
    else sessionLink.href = javaWorkbenchLink(item.sessionId);
    dialog.showModal();
  });
  await load();
}
