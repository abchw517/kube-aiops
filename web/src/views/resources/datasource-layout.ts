import { escapeHtml as h } from "../../components/html.ts";
import { datasourcesPath } from "../../domain/resource-routes.ts";
import { resourceCell, resourceMetric, resourceOptions, resourceState } from "./resource-workspace.ts";

type DatasourceTab = "monitor" | "assets" | "webhooks" | "holmes";
const tabs: ReadonlyArray<readonly [DatasourceTab, string]> = [
  ["monitor", "监控与诊断"], ["assets", "资产数据源"], ["webhooks", "告警接入"], ["holmes", "Holmes 数据源"],
];

export function datasourceHeader(actions: string): string {
  return `<header class="resource-page-head"><div><h1>数据源管理</h1>
    <p>管理诊断、资产、告警及 Holmes 取证数据源。</p></div><div class="catalog-actions">${actions}</div></header>`;
}

export function datasourceTabs(active: DatasourceTab, admin: boolean): string {
  const local = active === "monitor" || active === "assets";
  return `<nav class="resource-view-tabs" aria-label="数据源分类">${tabs
    .filter(([key]) => key !== "holmes" || admin)
    .map(([key, label]) => local && (key === "monitor" || key === "assets")
      ? `<button type="button" data-source-tab="${key}" aria-pressed="${key === active}">${label}</button>`
      : `<a href="${datasourcesPath}${key === "monitor" ? "" : `?view=${key}`}"${key === active ? ' aria-current="page"' : ""}>${label}</a>`)
    .join("")}</nav>`;
}

type DirectoryState = "good" | "issue" | "paused";
export type IntegrationSourceRow = {
  name: string;
  kind: string;
  environment: string;
  scope: string;
  state: DirectoryState;
  status: string;
  activity: string;
  titleAction: string;
  actions: string;
};

const statuses = [["good", "已启用"], ["issue", "需处理"], ["paused", "暂停或停用"]] as const;

export function integrationDirectory(rows: IntegrationSourceRow[], emptyMessage: string, context: string): string {
  const choices = (values: string[], label: string) => resourceOptions([
    ["", label], ...Array.from(new Set(values.filter(Boolean))).sort().map((value): [string, string] => [value, value]),
  ]);
  return `<div class="resource-list-body" data-integration-directory>
    <div class="resource-summary">${resourceMetric("all", "已接入")}${resourceMetric("issue", "需处理")}${resourceMetric("paused", "暂停或停用")}</div>
    <form class="resource-filters">
      <label>搜索<input type="search" name="query" placeholder="搜索数据源名称"></label>
      <label>环境<select name="environment">${choices(rows.map(row => row.environment), "全部环境")}</select></label>
      <label>类型<select name="kind">${choices(rows.map(row => row.kind), "全部类型")}</select></label>
      <label>状态<select name="state">${resourceOptions([["", "全部状态"], ...statuses.map(([key, label]): [string, string] => [key, label])])}</select></label>
      <button type="reset" class="button secondary">清空筛选</button>
      <span class="catalog-actions">${context}</span>
      <div class="resource-result"><span data-int-directory-count aria-live="polite"></span>
        <label><input type="checkbox" name="grouped"> 按类型分组</label></div>
    </form>
    <div class="resource-table-wrap"><table class="resource-table datasource-directory" aria-label="数据源列表">
      <thead><tr><th scope="col">名称 / 类型</th><th scope="col">所属范围</th><th scope="col">状态</th><th scope="col">最近活动 · UTC+8</th><th scope="col">操作</th></tr></thead>
      <tbody></tbody>
    </table></div>
    <div class="resource-empty" data-int-directory-empty hidden><p>${h(emptyMessage)}</p></div>
  </div>`;
}

function integrationRow(row: IntegrationSourceRow): string {
  const tone = row.state === "paused" ? "neutral" : row.state;
  return `<tr><td>${row.titleAction}<small>${h(row.kind)}</small></td>
    ${resourceCell("所属范围", h(row.scope || "—"))}
    ${resourceCell("状态", resourceState(row.status, tone))}
    ${resourceCell("最近活动", `—<small>${h(row.activity)}</small>`)}
    <td><div class="catalog-actions">${row.actions}</div></td></tr>`;
}

export function bindIntegrationDirectory(shell: HTMLElement, rows: IntegrationSourceRow[]): void {
  const directory = shell.querySelector("[data-integration-directory]");
  const form = directory?.querySelector("form");
  const body = directory?.querySelector("tbody");
  const table = directory?.querySelector<HTMLElement>(".resource-table-wrap");
  const count = directory?.querySelector("[data-int-directory-count]");
  const empty = directory?.querySelector<HTMLElement>("[data-int-directory-empty]");
  if (!directory || !form || !body || !table || !count || !empty) return;

  const emptyMessage = empty.textContent;
  const metrics = Array.from(directory.querySelectorAll<HTMLButtonElement>("[data-resource-metric]"));
  const stateControl = form.querySelector<HTMLSelectElement>('select[name="state"]');
  const collapsed = new Set<string>();

  const paint = () => {
    const filters = new FormData(form);
    const state = filters.get("state");
    const query = String(filters.get("query") ?? "").trim().toLocaleLowerCase();
    const environment = filters.get("environment");
    const kind = filters.get("kind");
    const visible = rows.filter(row => (!query || `${row.name} ${row.kind}`.toLocaleLowerCase().includes(query))
      && (!environment || row.environment === environment)
      && (!kind || row.kind === kind) && (!state || row.state === state));
    for (const metric of metrics) {
      const key = metric.dataset.resourceMetric;
      metric.setAttribute("aria-pressed", String(key === (state || "all")));
      const value = metric.querySelector("strong");
      if (value) value.textContent = String(key === "all" ? rows.length : rows.filter(row => row.state === key).length);
    }
    count.textContent = `显示 ${visible.length} / ${rows.length} 个数据源`;
    table.hidden = visible.length === 0;
    empty.hidden = visible.length !== 0;
    empty.textContent = query || environment || kind || state ? "没有匹配的数据源。调整搜索或筛选条件后再试。" : emptyMessage;
    if (!filters.has("grouped")) {
      body.innerHTML = visible.map(integrationRow).join("");
      return;
    }
    const groups = new Map<string, IntegrationSourceRow[]>();
    for (const row of visible) {
      const group = groups.get(row.kind) ?? [];
      group.push(row);
      groups.set(row.kind, group);
    }
    body.innerHTML = Array.from(groups, ([label, group]) => {
      const open = !collapsed.has(label);
      return `<tr class="resource-group"><td colspan="5"><button type="button" data-int-directory-group="${h(label)}" aria-expanded="${open}">${h(label)}<small>${group.length} 个</small></button></td></tr>
        ${open ? group.map(integrationRow).join("") : ""}`;
    }).join("");
  };

  form.addEventListener("submit", event => event.preventDefault());
  form.addEventListener("input", paint);
  form.addEventListener("reset", () => {
    const grouped = form.querySelector<HTMLInputElement>('input[name="grouped"]')?.checked;
    queueMicrotask(() => {
      const control = form.querySelector<HTMLInputElement>('input[name="grouped"]');
      if (control) control.checked = Boolean(grouped);
      paint();
    });
  });
  for (const metric of metrics) metric.addEventListener("click", () => {
    if (stateControl) stateControl.value = metric.dataset.resourceMetric === "all" ? "" : metric.dataset.resourceMetric ?? "";
    paint();
  });
  body.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    const button = event.target.closest<HTMLButtonElement>("[data-int-directory-group]");
    const kind = button?.dataset.intDirectoryGroup;
    if (!kind) return;
    if (collapsed.has(kind)) collapsed.delete(kind); else collapsed.add(kind);
    paint();
    body.querySelector<HTMLElement>(`[data-int-directory-group="${CSS.escape(kind)}"]`)?.focus();
  });
  paint();
}
