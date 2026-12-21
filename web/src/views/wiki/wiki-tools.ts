import type { WikiAccess } from "./wiki.ts";
import { ApiError } from "../../api/generated.ts";
import { knowledgeLink, wikiSectionLabel } from "./governance.ts";
import { bindWikiRuns, renderWikiRuns } from "./wiki-runs.ts";

type WikiFormAction = (fields: FormData, status: HTMLElement, event: SubmitEvent) => Promise<void>;

function bindWikiTool(root: HTMLElement, selector: string, action: WikiFormAction): void {
  const form = root.querySelector<HTMLFormElement>(selector);
  const status = form?.querySelector<HTMLElement>("[role=status]");
  if (!form || !status) return;
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (form.inert) return;
    form.inert = true;
    status.textContent = "正在处理…";
    try {
      await action(new FormData(form), status, event);
    } catch (error) {
      if (form.isConnected && !(error instanceof DOMException && error.name === "AbortError")) {
        status.textContent = error instanceof Error ? error.message : "请求失败";
      }
    } finally {
      form.inert = false;
    }
  });
}

async function wikiRequest(url: string, method: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
  const response = await fetch(url, {
    signal, method, body: body instanceof FormData ? body : body === undefined ? undefined : JSON.stringify(body),
    headers: body !== undefined && !(body instanceof FormData) ? {"Content-Type": "application/json"} : undefined,
  });
  if (url === "/api/v1/wiki/ask" && !response.ok) {
    const err = new ApiError(response.status,null);
    err.message = response.status === 401 ? "会话已失效，请重新登录。" : response.status === 403 ? "无权查询当前知识范围。" : "知识问答暂时不可用，请稍后重试。";
    throw err;
  }
  if (!response.ok) throw new Error((await response.text()).trim() || "请求失败");
  return response;
}

export type WikiAnswer = {answer: string; citations: {knowledgeId: string; title: string; revision: number; section?: string}[]};

export async function askKnowledge(question: string, prior: string[], signal: AbortSignal): Promise<WikiAnswer> {
  const hash = window.location.hash;
  const query = new URLSearchParams(hash.startsWith("#/wiki") ? hash.split("?", 2)[1] : "");
  const response = await wikiRequest("/api/v1/wiki/ask", "POST", {
    question, prior:prior.slice(-8), environment:query.get("environment") ?? "",
    business:query.get("business") ?? "", documentType:query.get("documentType") ?? "",
    resourceType:query.get("resourceType") ?? "",
  },signal);
  return response.json();
}

export function renderKnowledgeAsk(): string {
  return `<dialog class="wiki-dialog" data-wiki-dialog aria-labelledby="wiki-ask-title">
    <header class="wiki-toolbar"><h2 id="wiki-ask-title">AI 知识问答</h2><button type="button" data-close-wiki-ask class="button secondary">关闭</button></header>
    <div data-wiki-dialog-log role="log" aria-label="对话记录"></div>
    <form data-wiki-ask class="wiki-import-form">
      <label>问题<textarea name="question" rows="4" required maxlength="2000" placeholder="例如：如何排查镜像拉取失败？"></textarea></label>
      <p role="status"></p><div><button type="submit" class="button">发送</button></div>
    </form></dialog>`;
}

export function renderWikiTools(admin: boolean, mode?: "import"|"sync", access?: WikiAccess): string {
  const can = (key: string) => admin || (access ? access.toolGrants?.[`knowledge.${key}`] === true : !["source.register","source.disable"].includes(key));
  const readBinding = can("credential.status");
  const saveBinding = can("credential.bind") || can("credential.rotate");
  const readSchedule = can("schedule.read");
  return `${mode ? "" : renderKnowledgeAsk()}
  ${mode !== "sync" && (admin || !access || access.canImport) ? `<details class="panel wiki-tool"${mode ? " open" : ""}><summary>批量导入</summary><form data-wiki-batch data-can-draft="${admin || !access || access.draft}" class="wiki-import-form">
    <label>集群实例<input name="cluster" required value="local"></label><label>命名空间<input name="namespace" required></label>

    <label>类型<select name="documentType"><option>排障手册</option><option>故障复盘</option><option>操作规程</option><option>常见问题</option></select></label>
    <label>文档<input name="files" type="file" accept=".md,.markdown,.txt,.docx" multiple required></label>
    <p role="status"></p><button class="button" type="submit">生成逐文件预览</button></form><div data-wiki-batch-list></div></details>` : ""}
  ${mode !== "import" && (admin || !access || access.canSync) ? `<details class="panel wiki-tool"${mode ? " open" : ""}><summary>远端 Wiki 同步</summary><p>目录支持 pages JSON 和 storage-v1 富文本导出。每批最多 100 页、2 MiB，转换为纯文本后进入候选审核。</p><form data-wiki-sync class="wiki-import-form">
    <label>来源编号<input name="id" pattern="[a-z0-9][a-z0-9\\-]{0,62}" required></label>
    ${can("source.register") ? '<label>目录 URL<input type="url" name="url"></label><label>集群实例<input name="cluster" value="local"></label><label>命名空间<input name="namespace"></label><button type="submit" value="source" class="button secondary">注册来源</button>' : ""}
    ${readBinding || saveBinding || can("source.check") ? '<label for="wiki-sync-username">Wiki 账号</label><input id="wiki-sync-username" name="username" autocomplete="off">' : ""}
    ${saveBinding || can("source.check") ? '<label>Wiki 密码<input type="password" name="password" autocomplete="new-password"></label>' : ""}
    ${readBinding || readSchedule ? `<button type="submit" value="load" data-read-binding="${readBinding}" data-read-schedule="${readSchedule}" class="button secondary">${readBinding ? "读取本人绑定" : "读取计划"}</button>` : ""}
    ${can("source.check") ? '<button type="submit" value="check" class="button secondary">测试连接</button>' : ""}
    ${saveBinding ? '<button type="submit" value="credential" class="button secondary">保存绑定</button>' : ""}
    ${can("sync.run") ? '<button type="submit" value="sync" class="button">立即同步</button>' : ""}
    ${can("source.disable") ? '<button type="submit" value="disable" class="button secondary catalog-danger">停用来源</button>' : ""}
    ${readSchedule || can("schedule.save") ? `<fieldset class="incident-form-wide" ${can("schedule.save") ? "" : "disabled"}><legend>同步计划</legend><label>定时间隔（分钟，0 为关闭）<input type="number" name="interval" min="0" max="10080" value="0"></label>
    <label>Cron（可选）<input name="cron" placeholder="0 2 * * *"></label>
    <label>时区<input name="zone" value="Asia/Shanghai"></label>
    ${can("schedule.save") ? '<button type="submit" value="schedule" class="button secondary">保存定时计划</button>' : ""}</fieldset>` : ""}<p role="status"></p>
  </form>${can("sync.runs") ? renderWikiRuns(can("sync.run-read"),can("sync.retry")) : ""}</details>` : ""}`;
}

export function bindKnowledgeAsk(root: HTMLElement): void {
  const dialog = root.querySelector<HTMLDialogElement>("[data-wiki-dialog]");
  const log = root.querySelector<HTMLElement>("[data-wiki-dialog-log]");
  const field = dialog?.querySelector<HTMLTextAreaElement>("textarea");
  const prior: string[] = [];
  let pending: AbortController | undefined;
  dialog?.addEventListener("close", () => pending?.abort());
  const open = () => {
    if (!dialog || dialog.open) return;
    const search = root.querySelector<HTMLInputElement>("#wiki-search-term");
    if (field && !field.value && search?.value) field.value = search.value;
    dialog.showModal();
    field?.focus();
  };
  root.querySelector("[data-open-wiki-ask]")?.addEventListener("click", open);
  root.querySelector("[data-close-wiki-ask]")?.addEventListener("click", () => dialog?.close());
  bindWikiTool(root, "[data-wiki-ask]", async (fields, status) => {
    const location = window.location.hash;
    const question = String(fields.get("question"));
    const controller = new AbortController();
    pending = controller;
    const cancel = () => controller.abort();
    window.addEventListener("hashchange", cancel, { once: true });
    let data: WikiAnswer;
    try {
      data = await askKnowledge(question,prior,controller.signal);
    } finally {
      window.removeEventListener("hashchange", cancel);
      pending = undefined;
      if (controller.signal.aborted) status.textContent = "";
    }
    if (controller.signal.aborted || !dialog?.open || !status.isConnected || window.location.hash !== location) return;
    prior.push(question);
    const item = document.createElement("section");
    const prompt = document.createElement("p");
    prompt.className = "assistant-question";
    prompt.textContent = question;
    const reply = document.createElement("div");
    reply.className = "assistant-reply";
    const answer = document.createElement("p");
    answer.className = "wiki-document-body";
    answer.textContent = data.answer;
    reply.append(answer);
    item.append(prompt, reply);
    for (const citation of data.citations) {
      const link = document.createElement("a");
      link.href = knowledgeLink(citation.knowledgeId, citation.revision, citation.section);
      link.textContent = `${citation.title} · v${citation.revision}${citation.section ? ` · ${wikiSectionLabel(citation.section)}` : ""}`;
      reply.append(link, document.createTextNode(" "));
    }
    log?.append(item);
    const scrollArea = log?.closest<HTMLElement>(".assistant-scroll") ?? log;
    if (scrollArea) scrollArea.scrollTop = scrollArea.scrollHeight;
    if (field) field.value = "";
    status.textContent = "";
  });
}

export function bindWikiTools(root: HTMLElement): void {
  bindKnowledgeAsk(root);
  bindWikiTool(root, "[data-wiki-batch]", async (fields, status) => {
    const response = await wikiRequest("/api/v1/wiki/imports/files", "POST", fields);
    const rows = await response.json() as {filename: string; error?: string; document?: {title: string; body: string}}[];
    const list = root.querySelector<HTMLElement>("[data-wiki-batch-list]");
    list?.replaceChildren();
    for (const row of rows) {
      const entry = document.createElement("details");
      const name = document.createElement("summary");
      name.textContent = row.filename;
      entry.append(name);
      if (row.document) {
        const preview = document.createElement("pre");
        preview.className = "wiki-document-body";
        preview.textContent = row.document.body;
        const button = document.createElement("button");
        button.type = "button";
        button.className = "button";
        button.textContent = "创建草稿";
        button.addEventListener("click", async () => {
          button.disabled = true;
          try {
            const imported = await wikiRequest("/api/v1/wiki/candidates", "POST", {document: row.document});
            const candidate = await imported.json() as {id: string};
            window.location.hash = `#/wiki/draft/${candidate.id}`;
          } catch (error) {
            status.textContent = error instanceof Error ? error.message : "发布失败";
            button.disabled = false;
          }
        });
        entry.append(preview);
        if (root.querySelector('[data-wiki-batch][data-can-draft="true"]')) entry.append(button);
        else entry.append("当前账号可预览文件，创建草稿需要候选创建权限。");
      } else {
        const detail = document.createElement("p");
        detail.textContent = row.error ?? "转换失败";
        entry.append(detail);
      }
      list?.append(entry);
    }
    status.textContent = "转换完成，请逐项确认。";
  });
  const reloadRuns = bindWikiRuns(root, wikiRequest);
  const sourceInput = root.querySelector<HTMLInputElement>("[data-wiki-sync] [name=id]");
  sourceInput?.form?.addEventListener("keydown", event => {
    if (event.key === "Enter" && event.target instanceof HTMLInputElement) event.preventDefault();
  });
  sourceInput?.addEventListener("change", () => {
    const load = root.querySelector<HTMLButtonElement>('[data-wiki-sync] [value="load"]');
    for (const [name, value] of Object.entries({ username: "", password: "", interval: "0", cron: "", zone: "Asia/Shanghai" })) {
      const field = sourceInput.form?.elements.namedItem(name);
      if (field instanceof HTMLInputElement) field.value = value;
    }
    if (sourceInput.checkValidity()) load?.click();
  });
  bindWikiTool(root, "[data-wiki-sync]", async (fields, status, event) => {
    const base = `/api/v1/wiki/sources/${encodeURIComponent(String(fields.get("id")))}`;
    const action = event.submitter?.getAttribute("value") ?? "load";
    if (action === "source") {
      await wikiRequest(base, "PUT", {url: fields.get("url"), cluster: fields.get("cluster"), namespace: fields.get("namespace")});
      status.textContent = "来源已注册。";
    } else if (action === "check") {
      const response = await wikiRequest(`${base}/check`, "POST", {username: fields.get("password") ? fields.get("username") : "", password: fields.get("password")});
      const result = await response.json() as {firstPageCount: number};
      status.textContent = `连接成功，首页可读文档 ${result.firstPageCount} 条。`;
    } else if (action === "credential") {
      await wikiRequest(`${base}/credential`, "PUT", {username: fields.get("username"), password: fields.get("password")});
      const password = root.querySelector<HTMLInputElement>("[data-wiki-sync] [name=password]");
      if (password) password.value = "";
      status.textContent = "已保存本人绑定。";
    } else if (action === "load") {
      const load = event.submitter;
      if (!(load instanceof HTMLButtonElement)) return;
      if (load.dataset.readBinding === "true") {
        const response = await wikiRequest(`${base}/credential`, "GET");
        const data = await response.json() as {username?: string; configured: boolean};
        const username = root.querySelector<HTMLInputElement>("[data-wiki-sync] [name=username]");
        if (username) username.value = data.username ?? "";
        status.textContent = data.configured ? "密码已配置。" : "请绑定本人 Wiki 账号。";
      }
      if (load.dataset.readSchedule !== "true") return;
      const plan = await (await wikiRequest(`${base}/schedule`, "GET")).json() as {intervalMinutes: number; cron?: string; timeZone?: string; nextRun?: number};
      if (load.dataset.readBinding !== "true") status.textContent = "同步计划已读取。";
      const planFields = {interval: plan.intervalMinutes, cron: plan.cron ?? "", zone: plan.timeZone || "Asia/Shanghai"};
      for (const [name, value] of Object.entries(planFields)) {
        const field = sourceInput?.form?.elements.namedItem(name);
        if (field instanceof HTMLInputElement) field.value = String(value);
      }
      if (plan.nextRun) status.textContent += ` 下次运行：${new Date(plan.nextRun * 1000).toLocaleString("zh-CN")}`;
    } else if (action === "sync") {
      try {
        const response = await wikiRequest(`${base}/sync`, "POST");
        const result = await response.json() as {saved: number; skipped: number; failed: number; missing: number};
        status.textContent = `已生成候选 ${result.saved}，已跳过 ${result.skipped}，失败 ${result.failed}，新增来源缺失 ${result.missing}。`;
      } finally { await reloadRuns?.(); }
    } else if (action === "disable") {
      if (!window.confirm("停用后该来源的内容将退出普通阅读与推荐，确认继续？")) return;
      await wikiRequest(base, "DELETE");
      status.textContent = "来源已停用。";
      await reloadRuns?.();
    } else if (action === "schedule") {
      await wikiRequest(`${base}/schedule`, "PUT", {intervalMinutes: Number(fields.get("interval")), cron: fields.get("cron"), timeZone: fields.get("zone")});
      status.textContent = "定时计划已保存。";
    }
  });
}
