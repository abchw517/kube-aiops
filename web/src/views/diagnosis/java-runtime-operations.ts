import { bindPagination, renderPagination } from "../../components/pagination.ts";
import type { JavaRuntimeOperation } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaWorkbenchLink } from "../../domain/diagnostic-routes.ts";
import { javaSessionDate } from "./java-runtime-sessions.ts";
import type { JavaRuntimePage } from "./java-runtime.ts";

const actions = ["发起诊断", "选择 JVM", "执行命令", "结束会话", "取消会话", "会话结束", "证据调查", "创建堆快照", "下载堆快照", "修改默认快照路径", "执行控制窗口命令", "修改控制窗口命令策略"];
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
    <div class="java-operation-pagination" data-operation-pagination hidden></div>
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
  const pager = root.querySelector<HTMLElement>("[data-operation-pagination]");
  const dialog = root.querySelector<HTMLDialogElement>("[data-operation-detail]");
  const fields = dialog?.querySelector<HTMLElement>("[data-operation-fields]");
  const sessionLink = dialog?.querySelector<HTMLAnchorElement>("[data-operation-session]");
  if (!pager || !form || !cluster || !namespace || !table || !notice || !dialog || !fields || !sessionLink) return;
  const { apiClient } = await import("../../api/client.ts");
  const routePath = location.hash.split("?")[0];
  const isCurrent = () => form.isConnected && location.hash.split("?")[0] === routePath;
  const initial = new URLSearchParams(location.hash.split("?")[1]);
  const number = (value: string | null, fallback: number, max: number) => {
    const parsed = Number(value);
    return value && /^\d+$/.test(value) && Number.isSafeInteger(parsed) && parsed >= 1 && parsed <= max ? parsed : fallback;
  };
  let pageNumber = number(initial.get("page"), 1, 1_000_000);
  let pageSize = number(initial.get("limit"), 10, 100);
  for (const name of ["action", "result", "q"]) {
    const field = form.elements.namedItem(name);
    if (field instanceof HTMLInputElement || field instanceof HTMLSelectElement) field.value = initial.get(name) ?? "";
  }
  const readFilters = () => {
    const values = new FormData(form);
    return { cluster: cluster.value, namespace: cluster.value ? namespace.value : "",
      q: String(values.get("q") ?? "").trim(), action: String(values.get("action") ?? ""), result: String(values.get("result") ?? "") };
  };
  let applied = readFilters();
  let sequence = 0;
  let busy = false;
  let total = 0;
  let items: JavaRuntimeOperation[] = [];
  const paintPager = () => {
    pager.innerHTML = renderPagination({ label: "JVM 操作记录分页", page: pageNumber, total, size: pageSize,
      previous: { attributes: { "data-operation-previous": true } }, next: { attributes: { "data-operation-next": true } },
      summaryAttributes: { "data-operation-count": true },
      limit: { value: pageSize, attributes: { "data-operation-limit": true },
        custom: { id: "operation-page-size", name: "limit", max: 100 } } });
  };
  const address = () => {
    const url = new URLSearchParams();
    for (const [key, value] of Object.entries(applied)) if (value) url.set(key, value);
    if (pageNumber > 1) url.set("page", String(pageNumber));
    if (pageSize !== 10) url.set("limit", String(pageSize));
    history.replaceState(history.state, "", `${location.hash.split("?")[0]}${url.size ? `?${url}` : ""}`);
  };
  const load = async (requestedPage = 1, requestedSize = pageSize) => {
    const request = ++sequence;
    const scope = { ...applied };
    if ((scope.cluster && !scope.namespace) || (!scope.cluster && !page.canManageRules)) {
      busy = false; table.removeAttribute("aria-busy");
      const submit = form.querySelector<HTMLButtonElement>("button");
      if (submit) submit.disabled = false;
      table.replaceChildren(); items = []; pager.hidden = true;
      notice.textContent = "请选择有操作记录权限的集群和命名空间。";
      return;
    }
    busy = true;
    const submit = form.querySelector<HTMLButtonElement>('button[type="submit"], button:not([type])');
    if (submit) submit.disabled = true;
    for (const control of pager.querySelectorAll<HTMLButtonElement | HTMLSelectElement>("button, select")) control.disabled = true;
    table.setAttribute("aria-busy", "true");
    notice.textContent = "正在查询 JVM 操作记录…";
    try {
      const result = await apiClient.listJavaRuntimeOperations({ ...scope, page: requestedPage, limit: requestedSize });
      if (request !== sequence || !isCurrent()) return;
      if (typeof result.total !== "number" || typeof result.page !== "number" || !Number.isSafeInteger(result.total) || (result.total ?? -1) < 0 || !Number.isSafeInteger(result.page) ||
          (result.page ?? 0) < 1 || result.limit !== requestedSize || result.items.length > requestedSize) throw new Error("Invalid operation pagination");
      items = result.items;
      pageNumber = result.page;
      pageSize = result.limit;
      total = result.total;
      paintPager(); pager.hidden = false;
      address();
      notice.textContent = items.length ? "时间 · UTC+8" : "当前筛选暂无操作记录。";
      table.innerHTML = items.length ? `<div class="table-wrap"><table aria-label="JVM 操作审计"><thead><tr><th>时间 / 操作人</th><th>目标范围 / Pod</th><th>操作 / 命令</th><th>结果</th><th>详情</th></tr></thead><tbody>
        ${items.map(item => `<tr><td>${javaSessionDate(new Date(item.at).toISOString())}<br><small>${h(item.actor)}</small></td>
        <td>${h(item.cluster)} / ${h(item.namespace)}<br><small>${h(item.pod)}</small></td>
        <td>${h(item.action)}<br><code>${h(item.command || "—")}</code></td><td>${h(item.result)}</td>
        <td><button type="button" class="button secondary" data-operation-id="${item.id}">查看记录</button></td></tr>`).join("")}</tbody></table></div>` : "";
    } catch (error) {
      if (request !== sequence || !isCurrent()) return;
      const denied = [401, 403].includes((error as { status?: number }).status ?? 0);
      if (denied) { table.replaceChildren(); items = []; pager.hidden = true; }
      else if (!pager.hidden) paintPager();
      notice.textContent = denied ? "当前账号没有此范围的操作记录权限或会话已失效。" :
        `操作记录查询失败，请重试。${items.length ? "仍显示上次成功查询的记录。" : ""}`;
    } finally {
      if (request === sequence && isCurrent()) {
        busy = false;
        table.removeAttribute("aria-busy");
        if (submit) submit.disabled = false;
      }
    }
  };
  const reset = () => {
    applied = readFilters();
    table.replaceChildren(); items = []; pager.hidden = true;
    void load(1);
  };
  cluster.addEventListener("change", async () => {
    const request = ++sequence;
    busy = false;
    const submit = form.querySelector<HTMLButtonElement>("button");
    if (submit) submit.disabled = false;
    table.replaceChildren(); table.removeAttribute("aria-busy"); items = []; pager.hidden = true;
    namespace.innerHTML = '<option value="">请选择命名空间</option>';
    namespace.disabled = !cluster.value;
    if (!cluster.value) { reset(); return; }
    notice.textContent = "正在读取授权命名空间…";
    try {
      const { items } = await apiClient.listJavaRuntimeNamespaces({ cluster: cluster.value, purpose: "audit" });
      if (sequence !== request || !isCurrent()) return;
      namespace.insertAdjacentHTML("beforeend", options(items.map(({ name }) => name)));
      notice.textContent = items.length ? "请选择命名空间。" : "该集群无可查看的 JVM 操作记录范围。";
    } catch {
      if (sequence === request && isCurrent()) notice.textContent = "暂时无法读取授权命名空间。";
    }
  });
  namespace.addEventListener("change", reset);
  form.addEventListener("submit", event => { event.preventDefault(); reset(); });
  bindPagination(pager, () => ({ page: pageNumber, size: pageSize }), (next, size) => { if (!busy) void load(next, size); });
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
  await load(pageNumber, pageSize);
}
