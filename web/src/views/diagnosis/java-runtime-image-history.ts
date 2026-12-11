import type { JavaRuntimeImageRevision, JavaRuntimeImages } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaSessionDate } from "./java-runtime-sessions.ts";

export const imageSources = { deployment: "部署环境变量", global: "全局默认", cluster: "集群默认", namespace: "命名空间覆盖" };
export type HistoryView = "available" | "deleted";

export function imageDate(timestamp: number): string {
  return timestamp > 0 ? javaSessionDate(new Date(timestamp).toISOString()) : "—";
}

export function shortImage(image: string): string {
  const digest = image.split("@sha256:")[1];
  return digest?.length === 64 ? `sha256:${digest.slice(0, 12)}…${digest.slice(-6)}` : image;
}

export function rollbackAvailable(data: JavaRuntimeImages, row: JavaRuntimeImageRevision): boolean {
  return data.canRollback && !row.deletedAt && row.id !== data.version && row.image !== data.history[0]?.image;
}

function changeLabel(row: JavaRuntimeImageRevision): string {
  if (row.rollbackFrom) return `回滚到 v${row.rollbackFrom}`;
  if (row.operation === "register-publish") return "登记并发布";
  return row.image ? "发布" : "恢复继承";
}

export function renderHistory(data: JavaRuntimeImages, view: HistoryView, query: string): string {
  const deleted = data.deletedHistory ?? [];
  return `<section class="java-image-history" aria-label="版本历史">
    <div class="java-session-heading"><h3>版本历史</h3><small class="muted">时间为 UTC+8</small></div>
    <div class="java-image-history-toolbar">
      <div class="java-runtime-tabs" role="group" aria-label="版本状态">
        <button type="button" data-image-history-view="available" aria-pressed="${view === "available"}">版本记录 <small>${data.history.length}</small></button>
        <button type="button" data-image-history-view="deleted" aria-pressed="${view === "deleted"}">已删除 <small>${deleted.length}</small></button>
      </div>
      <input type="search" data-image-history-search value="${h(query)}" aria-label="搜索版本、摘要或说明" placeholder="搜索版本、摘要或说明">
    </div>
    <div data-image-history-results>${renderHistoryResults(data, view, query)}</div>
  </section>`;
}

export function renderHistoryResults(data: JavaRuntimeImages, view: HistoryView, query: string): string {
  const search = query.trim().toLowerCase();
  const rows = (view === "deleted" ? data.deletedHistory ?? [] : data.history).filter(row =>
    [`v${row.id}`, String(row.id), row.image, row.note, changeLabel(row)].some(value => value.toLowerCase().includes(search)));
  if (!rows.length) return `<p class="muted java-image-history-empty" role="status">${search ? "未找到匹配的版本" : view === "deleted" ? "当前范围暂无已删除版本" : "当前范围暂无版本记录"}</p>`;

  return `<table class="java-image-history-table" role="table" aria-label="镜像配置版本">
    <thead role="rowgroup"><tr role="row"><th scope="col" role="columnheader">版本 / 变更来源</th><th scope="col" role="columnheader">镜像 / 说明</th><th scope="col" role="columnheader">操作人 / 时间</th><th scope="col" role="columnheader">操作</th></tr></thead>
    <tbody role="rowgroup">${rows.map(row => {
      const current = row.id === data.version;
      const entry = data.catalog.find(item => item.image === row.image);
      const details = `data-image-action="details" data-image-id="${row.id}"`;
      const status = current ? `<span class="status-pill success">${row.image ? "当前生效" : "当前配置"}</span>` :
        row.deletedAt ? '<span class="status-pill">已删除</span>' : "";
      const canDelete = data.canDelete && !current && !row.deletedAt;
      return `<tr role="row"${current ? ' class="java-image-current"' : ""}>
        <td role="cell"><div class="java-image-version"><button type="button" class="java-image-version-link" ${details} aria-label="查看 v${row.id} 详情">v${row.id}</button>${status}</div>
        <small class="muted">${changeLabel(row)}</small></td>
        <td role="cell"><div class="java-image-history-ref"><strong>${h(row.image ? entry?.name || "Arthas 调试镜像" : "继承上级镜像")}</strong>
        ${row.image ? `<code>${h(shortImage(row.image))}</code>` : ""}</div><small class="muted">${h(row.note || "—")}</small></td>
        <td role="cell">${h(row.deletedBy ?? row.author)}<small class="muted">${imageDate(row.deletedAt ?? row.createdAt)}${row.deletedAt ? " 删除" : ""}</small></td>
        <td role="cell"><div class="java-image-history-actions">
          ${rollbackAvailable(data, row) ? `<button type="button" class="button secondary" data-image-action="rollback" data-image-id="${row.id}" aria-label="回滚到 v${row.id}">回滚</button>` : ""}
          ${canDelete ? `<details class="java-image-more" data-image-more><summary aria-label="v${row.id} 更多操作">⋯</summary>
            <div><button type="button" ${details}>查看详情</button>
            <button type="button" class="java-image-danger-text" data-image-action="delete" data-image-id="${row.id}">删除版本</button></div></details>` :
            current || row.deletedAt ? `<button type="button" class="button secondary" ${details} aria-label="查看 v${row.id} 详情">详情</button>` : ""}
        </div></td></tr>`;
    }).join("")}</tbody></table>`;
}

export function renderVersionDetails(row: JavaRuntimeImageRevision): string {
  return `<dl class="java-image-facts">
    <dt>变更来源</dt><dd>${changeLabel(row)}</dd>
    <dt>操作人</dt><dd>${h(row.author)}</dd>
    <dt>操作时间</dt><dd>${imageDate(row.createdAt)}</dd>
    <dt>变更说明</dt><dd>${h(row.note || "—")}</dd>
    ${row.deletedAt ? `<dt>删除人</dt><dd>${h(row.deletedBy ?? "—")}</dd><dt>删除时间</dt><dd>${imageDate(row.deletedAt)}</dd>` : ""}
    </dl>`;
}

export function renderRollbackComparison(data: JavaRuntimeImages, row: JavaRuntimeImageRevision): string {
  const active = data.effective;
  const inherited = row.image ? undefined : data.inherited;
  const effectiveSource = (image: typeof active) => image ? `${imageSources[image.source]}${image.revision ? ` · v${image.revision}` : ""}` : "";
  return `<div class="java-image-compare">
    <section><strong>当前配置${data.version ? ` · v${data.version}` : ""}</strong>
      <small>${effectiveSource(active)}</small><code>${h(active?.image ? shortImage(active.image) : "暂无生效镜像")}</code></section>
    <section><strong>回滚目标 · v${row.id}</strong>
      <small>${row.image ? "固定镜像" : `继承上级${inherited ? ` · ${effectiveSource(inherited)}` : ""}`}</small>
      <code>${h(row.image ? shortImage(row.image) : inherited?.image ? shortImage(inherited.image) : inherited ? "上级暂无生效镜像" : "以操作时生效的上级镜像为准")}</code></section>
    </div>`;
}
