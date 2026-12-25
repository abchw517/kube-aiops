import { escapeHtml as h } from "../../components/html.ts";
import { knowledgeLink, type WikiDocument, wikiJSON } from "../wiki/governance.ts";

interface Link { knowledgeId: string; title: string; wikiRevision: number }
interface Knowledge { items: WikiDocument[]; links: Link[]; status: string; canDraft: boolean; canLink?: boolean }

export function incidentKnowledgePanel(): string {
  return '<section class="panel correlation-panel" data-incident-knowledge aria-label="相关知识"><h2>相关知识</h2><div data-knowledge-content aria-live="polite">正在查找相关知识…</div></section>';
}

export function bindIncidentKnowledge(root: HTMLElement, id: string, runId: string, savedRevision = 0): void {
  const panel = root.querySelector<HTMLElement>("[data-incident-knowledge]");
  const area = panel?.querySelector<HTMLElement>("[data-knowledge-content]");
  if (!area) return;
  const content = area;
  const endpoint = `/api/v1/wiki/incident?${new URLSearchParams(runId ? { id, runId } : { id, preview: "1" })}`;
  const revision = savedRevision;
  let current: Knowledge | undefined;
  let pending = false;
  let query = "";
  let epoch = 0;
  const render = () => {
    if (!current) return;
    const docs = current.items;
    const handbooks = docs.filter((doc) => doc.documentType === "排障手册");
    const links = current.links;
    content.innerHTML = docs.length ? `<ul class="wiki-governance-list">${docs.map((doc) =>
      `<li><a href="${knowledgeLink(doc.knowledgeId ?? "", doc.revision)}">${h(doc.title)}</a> v${doc.revision} · ${h(doc.documentType)} · ${h(doc.matchReason ?? "")}
        <small>${h(doc.metadata?.applicability ?? "")}</small></li>`).join("")}</ul>` :
      `<p>${current.status === "unresolved" ? "诊断范围待确认。" : "当前无匹配知识。"} <a href="#/wiki">搜索知识库</a></p>`;
    if (links.length) content.insertAdjacentHTML("beforeend", `<p>已关联 ${links.map((link) =>
      `<a href="${knowledgeLink(link.knowledgeId, link.wikiRevision)}">${h(link.title)} v${link.wikiRevision}</a>`).join("、")}</p>`);
    const canLink = current.canLink ?? current.canDraft;
    content.insertAdjacentHTML("afterbegin", `<form data-link-search class="wiki-filters"><label>知识召回验证<input name="q" type="search" maxlength="512" placeholder="留空按当前事件匹配" value="${h(query)}"></label>
      <button class="button secondary">验证召回</button></form><p>当前可见范围内的已发布知识 · 前 3 条 · 本次显示 ${docs.length} 条</p>`);
    if (!current.canDraft && !canLink) return;
    content.insertAdjacentHTML("beforeend", revision < 1 ? "<p>保存事件结论后可沉淀知识。</p>" :
      `<details><summary>沉淀知识</summary><div class="system-actions">
       ${current.canDraft ? '<button type="button" class="button" data-knowledge-action="draft">创建故障案例草稿</button>' : ""}
       ${canLink ? handbooks.map((doc) => `<button type="button" class="button secondary" data-knowledge-action="link" data-id="${h(doc.knowledgeId)}">关联 ${h(doc.title)}</button>`).join("") : ""}</div>
</details>`);
    content.insertAdjacentHTML("beforeend", '<p data-knowledge-status role="status"></p>');
  };
  const load = async () => {
    const seq=++epoch;
    try {
      const data = await wikiJSON<Knowledge>(query ? `${endpoint}&q=${encodeURIComponent(query)}` : endpoint);
      if (!content.isConnected || seq!==epoch) return;
      current = data;
      render();
    } catch {
      if (seq===epoch && content.isConnected) content.innerHTML = '<p>暂时无法获取相关知识。 <button class="button secondary" type="button" data-knowledge-action="retry">重试</button></p>';
    }
  };
  content.addEventListener("submit", async (event) => {
    if (!(event.target instanceof HTMLFormElement) || !event.target.hasAttribute("data-link-search")) return;
    event.preventDefault();
    query = String(new FormData(event.target).get("q") ?? "").trim();
    await load();

  });
  content.addEventListener("click", async (event) => {
    if (!(event.target instanceof HTMLButtonElement) || pending) return;
    const button = event.target;
    const action = button.dataset.knowledgeAction;
    if (action === "retry") { await load(); return; }
    if (action !== "draft" && action !== "link") return;
    const doc = current?.items.find((item) => item.knowledgeId === button.dataset.id);
    const status = content.querySelector("[data-knowledge-status]");
    pending = true;
    button.disabled = true;
    try {
      const result = await wikiJSON<{ id: string }>(endpoint, {action, reviewRevision: revision, knowledgeId: doc?.knowledgeId, wikiRevision: doc?.revision});
      if (!content.isConnected) return;
      if (action === "draft") window.location.hash = `#/wiki/draft/${encodeURIComponent(result.id)}`;
      else await load();
    } catch (error) {
      if (status) status.textContent = error instanceof Error ? error.message : "操作失败，请重试。";
    } finally { button.disabled = false; pending = false; }
  });
  void load();
}
