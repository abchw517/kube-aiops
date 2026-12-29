import { bindTimeoutPolicy, isTimeoutPolicyResponse, timeoutPolicyMarkup, timeoutPolicyEndpoint, type TimeoutPolicyResponse } from "./timeout-policy.ts";
import {bindGateway,loadGateway,overview,policies,gatewaySettings,tabs,type Gateway} from "./gateway.ts";
import {pageRows} from "./list.ts";
import { apiClient } from "../../api/client.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { required, aiDialogMarkup, aiServicesEndpoint, dialogFooter, icon, options, pill, scopeDetails, searchMatches, stat, updateWorkspaceQuery } from "./workspace.ts";

import { bindModelRegistry, modelRegistryMarkup, registryEndpoint, type ModelRegistry } from "./model-registry.ts";

export const endpoint = aiServicesEndpoint;
export const skillsEndpoint = "/api/v1/admin/ai-skills";
const sources: Record<string, string> = {
  zabbix: "Zabbix 告警", alertmanager: "Alertmanager 告警", webhook: "Webhook 告警", incident: "故障根因分析", wiki: "知识问答", "java-runtime": "Java 证据调查",
};

export type Scope = { source: string; sourceId: string; environmentId: string; businessId: string; clusterId?: string; namespace?: string };
type Model = Scope & { model: string; service?: string; credential?: string; managed?: boolean; bindingVersion?: number };
type Settings = { name: string; provider: string; fast: string; accurate: string; disabled: boolean };
type Connection = { scope: Scope; desired: Settings; effective: Settings; effectiveVersion: number; previous?: Settings; publishedAt?: string };
export type Entry<T> = { id: string; version: number; data: T };
type ServiceStatus = { status: "configured" | "unconfigured" | "invalid"; models: Model[]; connections?: Entry<Connection>[];
  registry?: ModelRegistry; gateway?:Gateway; timeoutPolicy?: TimeoutPolicyResponse;
  wikiMode?: string;
  pilot?: { address?: string; status: "ready" | "unreachable" | "invalid" } };
export type BindingFeedback = { message: string; query: string; focusScope?: Scope; action: "edit" | "more" };
type ReloadServices = (feedback?: BindingFeedback) => void;

function wikiRoute(mode?: string) {
  if (mode === "pilot") return "共享 Holmes（holmes-pilot）";
  if (!mode || mode === "dedicated") return "独立 Wiki Holmes";
  return "知识问答路由未正确配置";
}

const alertSources = ["zabbix", "alertmanager", "webhook"];

async function webhookBindings() {
  const data = await requestAI<{items: {id:string; enabled:boolean; config:{name:string;scope:Omit<Scope,"source"|"sourceId">}}[]}>("/api/v1/diagnostics/webhooks");
  return data.items.map(item => ({id:item.id,enabled:item.enabled,name:item.config.name,scope:item.config.scope}));
}

const providers = ["vLLM", "Ollama", "OpenAI", "DeepSeek", "智谱 AI", "OpenAI 兼容"];

export async function requestAI<T>(path: string, body?: unknown): Promise<T> {
  const response = await fetch(path, body === undefined ? undefined :
    { method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body) });
  if (!response.ok) {
    const message = (await response.text()).trim();
    throw new Error(response.headers.get("content-type")?.includes("text/plain") && message ? message : "请求失败，请重试。");
  }
  return response.json();
}

export function scopeOf({ source, sourceId, environmentId, businessId, clusterId, namespace }: Scope): Scope {
  return { source, sourceId, environmentId, businessId, clusterId: clusterId || undefined, namespace: namespace || undefined };
}

export function scopeText(m: Scope): string {
  return [sources[m.source] ?? m.source, m.environmentId, m.businessId, m.clusterId, m.namespace, m.sourceId].filter(Boolean).join(" / ");
}

function connectionFor(data: ServiceStatus, model: Model) {
  return data.connections?.find(entry => JSON.stringify(scopeOf(entry.data.scope)) === JSON.stringify(scopeOf(model)));
}

export function scopeSummary(m: Scope): string {
  return [m.environmentId, m.businessId, m.clusterId, m.namespace].filter(Boolean).join(" / ") || m.sourceId;
}

function pending(entry?: Entry<Connection>): boolean {
  return Boolean(entry && (entry.data.effectiveVersion === 0 || JSON.stringify(entry.data.effective) !== JSON.stringify(entry.data.desired)));
}

export async function loadAIServices() {
  const [data, registry, gateway, timeoutPolicy] = await Promise.all([
    requestAI<ServiceStatus>(endpoint), requestAI<ModelRegistry>(registryEndpoint).catch(() => undefined),loadGateway(), requestAI<TimeoutPolicyResponse>(timeoutPolicyEndpoint).catch(() => undefined),
  ]);
  if (registry && Array.isArray(registry.items) && Number.isInteger(registry.version)) data.registry = registry;
  if(gateway && registry?.version===gateway.version)data.gateway=gateway;
  if (isTimeoutPolicyResponse(timeoutPolicy)) data.timeoutPolicy = timeoutPolicy;
  const [zabbix, observability, webhooks] = await Promise.all([
    data.models.some(model => model.source === "zabbix") ? apiClient.listZabbixSources().catch(() => undefined) : undefined,
    data.models.some(model => model.source === "alertmanager") ? apiClient.listObservabilitySources().catch(() => undefined) : undefined,
    data.models.some(model => model.source === "webhook") ? webhookBindings().catch(() => undefined) : undefined,
  ]);
  const sourceNames = new Map<string, string | undefined>([
    ...(webhooks ?? []).map(item => [`webhook:${item.id}`,item.name] as const),
    ...(zabbix?.items ?? []).map(item => [`zabbix:${item.id}`,item.name] as const),
    ...(observability?.items ?? []).filter(item => item.kind === "alertmanager").map(item => [`alertmanager:${item.id}`,item.name] as const),
  ]);
  const environments = [...new Set(data.models.map(m => m.environmentId).filter(Boolean))].sort();
  const pilotStatus = data.pilot && { ready: "服务已就绪", unreachable: "服务不可达或未就绪", invalid: "服务地址无效" }[data.pilot.status];
  const rows = data.models.map((model, index) => {
    const entry = connectionFor(data, model);
    const live = entry?.data.effectiveVersion ? entry.data.effective : undefined;
    const name = live?.name || entry?.data.desired.name || sourceNames.get(`${model.source}:${model.sourceId}`) || sources[model.source] || model.source;
    return { model, entry, name, live, index, pending: pending(entry) };
  });
  const waiting = rows.filter(row => row.pending);
  const layout = `<div class="portal-ai-page ai-workspace ai-config">
    <div class="page-head row between"><div><h1>AI 服务配置</h1><p class="subtitle">查看 HolmesGPT 服务状态，管理数据范围和生效模型。</p></div>
      <div class="actions" data-service-panel="bindings"><button class="btn" data-ai-architecture>调用链路</button><button class="btn primary" type="button" data-ai-bind>＋ 新增范围绑定</button></div></div>
    ${tabs()}
    <div data-service-panel="bindings"><section class="hero" aria-label="HolmesGPT 服务状态">
      <div class="row hero-head">${icon("✦")}<div><div class="row"><h2>HolmesGPT 服务</h2>${pill(pilotStatus ?? "待检查", data.pilot?.status === "ready" ? "good" : "bad")}</div>
      <p class="muted"><code>${h(data.pilot?.address ?? "")}</code></p></div></div>
      <div class="end"><div class="inline-stats">${stat(rows.length, "已绑定范围")}${stat(rows.filter(row => row.live && !row.live.disabled).length, "已发布档位")}${stat(waiting.length, "待发布草稿")}</div>
        <div class="actions"><button class="btn small" type="button" data-ai-refresh>检查服务</button><button class="btn quiet small" type="button" data-ai-service-details>服务详情</button></div></div>
    </section>
    ${data.status === "invalid" ? '<p role="alert">部分绑定配置读取失败，请检查 API 日志或部署配置。</p>' : ""}
    <p class="binding-toast" role="status" data-ai-binding-notice hidden></p>

    <div class="workspace binding-workspace">
      <section class="panel" aria-label="范围与模型">
        <div class="row between panel-head"><h2>范围与模型</h2><button class="btn quiet small" data-draft-only aria-pressed="false">仅看待发布</button><small data-ai-count>${rows.length} 个范围</small></div>
        <div class="filters"><input class="search" type="search" data-ai-search aria-label="搜索绑定" placeholder="搜索数据源、集群或业务"><select data-ai-environment aria-label="环境"><option value="">全部环境</option>${options(environments.map(name => [name, name]))}</select><select data-source-filter aria-label="绑定类型"><option value="">全部类型</option>${options(Object.entries(sources))}</select></div>
        ${rows.map(({model, entry, name, live, index, pending: draft}) => `<article class="item" data-draft="${draft}" data-source="${h(model.source)}" data-ai-binding-index="${index}" data-ai-model-row="${h(model.environmentId)}" data-ai-search-text="${h([name, scopeText(model), model.service].join(" "))}">
          ${icon(model.source === "zabbix" ? "Z" : model.source === "alertmanager" ? "A" : "H", model.source === "alertmanager" ? "sand" : "")}
          <div><h3>${h(name)}</h3><small>${h(sources[model.source] ?? model.source)} · ${model.managed ? "Portal 绑定" : "部署绑定"}</small>
          <div class="chips"><span class="scope-chip">${h(scopeSummary(model))}</span>${live?.disabled ? pill("已暂停","warn") : live ? pill("已发布","good") : pill("使用默认模型")}${draft ? pill("有待发布草稿","warn") : ""}</div>
          <div class="models">${live && !live.disabled ? `<span>快速 <b>${h(live.fast)}</b></span><span>深度 <b>${h(live.accurate)}</b></span>` : live?.disabled ? "" : `<span>绑定模型 <b>${h(model.model || "Holmes 默认模型")}</b></span>`}
          ${entry?.data.effectiveVersion ? `<span>生效 v${entry.data.effectiveVersion}</span>` : ""}</div></div>
          <div class="actions binding-actions" role="group" aria-label="${h(name)}的操作"><button class="btn small" type="button" data-ai-probe="${index}">${live ? "测试档位" : "测试"}</button>
          <button class="btn small" type="button" data-ai-edit="${index}">${entry ? "编辑档位" : "配置档位"}</button>
          ${entry?.data.previous ? `<button class="btn small" type="button" data-ai-rollback="${index}">回滚</button>` : ""}
          ${model.source === "finding" ? `<span>历史绑定 · 已停用</span>${model.managed && model.bindingVersion ? `<button class="btn quiet small" data-ai-delete-binding="${index}">删除绑定</button>` : ""}` : model.managed && model.bindingVersion ? `<button class="btn binding-edit small" type="button" data-ai-edit-binding="${index}">修改绑定</button>
            <details class="binding-more"><summary class="btn quiet small" aria-label="${h(name)}的更多操作" title="更多操作"><span aria-hidden="true">•••</span></summary>
              <div class="binding-menu">${draft ? `<button class="btn quiet small" type="button" data-ai-publish="${index}">发布档位</button>` : ""}
                <button class="btn quiet small" type="button" data-ai-delete-binding="${index}">删除绑定</button></div>
            </details>` : draft ? `<button class="btn primary small" type="button" data-ai-publish="${index}">发布</button>` : ""}</div></article>`).join("")}
        <div data-list-pager="bindings"></div><div class="empty" data-ai-empty ${rows.length ? "hidden" : ""}>${rows.length ? '当前筛选下没有范围绑定。<div class="actions"><button class="btn small" type="button" data-ai-clear>清除筛选</button></div>' : "从「新增范围绑定」选择已接入的数据源，或指定集群和命名空间。"}</div>
      </section>
      <aside class="stack" aria-label="配置操作">
        <section class="panel"><div class="side-title">${icon("↑","sand")}<h2>待发布配置</h2></div>
          ${waiting.length ? waiting.map(({index, entry, name}) => `<button class="release" type="button" data-ai-publish="${index}"><b>${h(entry?.data.desired.name || name)}</b><small>草稿 v${entry?.version} · 查看发布差异</small></button>`).join("") : '<p class="side-note">暂无待发布的草稿。</p>'}
        </section>
        <section class="panel service-links"><h2>关联服务</h2><button class="btn quiet" data-service-open="models">第三方模型接入 · ${data.registry?.items.length??"—"}</button><a href="#/ai/mcp/client">MCP 客户端</a><a href="#/ai/mcp/server">MCP 服务端</a><a href="#/ai/skills">AI 技能</a></section>
        <section class="panel"><div class="side-title">${icon("⌁","lilac")}<h2>模型档位</h2></div>
          <p class="side-note"><b>快速模型</b>用于知识问答。<br><b>深度模型</b>用于告警调查和事件 RCA。</p>
          <button class="btn small" type="button" data-service-open="routes">查看路由策略</button></section>
      </aside>
    </div></div>
    <div class="stack" data-service-panel="models gateway" hidden>${overview(data.gateway)}</div>
    <div data-service-panel="models" hidden>${modelRegistryMarkup(data.registry,data.models,data.gateway)}</div>
    <div data-service-panel="models routes" hidden>${policies(data.gateway)}</div>
    <div data-service-panel="gateway" hidden>${gatewaySettings(data.gateway)}</div>
    <div data-service-panel="timeouts" hidden>${timeoutPolicyMarkup(data.timeoutPolicy)}</div>
    ${aiDialogMarkup}
  </div>`;
  return { html: layout, data };
}

export function aiDialog(dialog: HTMLDialogElement, title: string, content: string): void {
  dialog.innerHTML = `<header class="dialog-head"><h2 id="ai-dialog-title">${h(title)}</h2>
    <button type="button" class="btn quiet" data-ai-close>关闭</button></header>${content}`;
  for (const button of dialog.querySelectorAll("[data-ai-close], [data-ai-dismiss]")) button.addEventListener("click", () => dialog.close());
  if (!dialog.open) dialog.showModal();
}

export async function showResult(button: HTMLButtonElement, status: Element, run: () => Promise<void>): Promise<void> {
  if (button.disabled) return;
  button.disabled = true;
  status.textContent = "处理中…";
  try { await run(); }
  catch (error) { status.textContent = error instanceof Error ? error.message : "请求失败，请重试。"; }
  finally { button.disabled = false; }
}

function openEditor(dialog: HTMLDialogElement, data: ServiceStatus, reload: () => void, index: number) {
  const selected = data.models[index];
  if (!selected) return;
  const initial = connectionFor(data, selected);
  const settings = initial?.data.desired;
  const alias = selected.model;
  const preferred = data.registry?.items.find(model => model.id === data.registry?.defaultId && JSON.stringify(scopeOf(model.scope))===JSON.stringify(scopeOf(selected)))?.alias;
  aiDialog(dialog, initial ? "编辑模型档位" : "配置模型档位", `<form class="ai-form">
    <div class="dialog-body">${scopeDetails([["绑定范围",scopeSummary(selected)],["生效版本",initial?.data.effectiveVersion ? `v${initial.data.effectiveVersion}` : "绑定默认模型"]])}
    <fieldset class="group"><legend>模型档位</legend>
    <div class="grid-2"><label>连接名称<input name="name" required maxlength="60" value="${h(settings?.name || sources[selected.source] || selected.sourceId)}"></label>
    <label>提供商<select name="provider">${providers.map(name => `<option ${(settings?.provider ?? "OpenAI 兼容") === name ? "selected" : ""}>${h(name)}</option>`).join("")}</select></label></div>
    <div class="grid-2"><label>快速模型<select name="fast">${settings?.fast || alias ? `<option>${h(settings?.fast || alias)}</option>` : ""}</select></label>
    <label>深度模型<select name="accurate">${settings?.accurate || alias ? `<option>${h(settings?.accurate || alias)}</option>` : ""}</select></label></div>
    <label class="check"><input type="checkbox" name="disabled" ${settings?.disabled ? "checked" : ""}>暂停此范围的 Holmes 调用</label>
    <div class="actions"><button class="btn small" type="button" data-ai-discover>发现模型</button>${preferred ? '<button class="btn small" type="button" data-ai-preferred disabled>用默认连接填入快速档位</button>' : ""}</div>
    <small>保存草稿后，可在发布时确认影响范围和模型差异。</small>
    </fieldset><p class="feedback" role="status"></p></div>
    ${dialogFooter('<button class="btn primary" type="submit">保存草稿</button>')}</form>`);
  const form = dialog.querySelector<HTMLFormElement>("form");
  const discover = form?.querySelector<HTMLButtonElement>("[data-ai-discover]");
  const save = form?.querySelector<HTMLButtonElement>("[type=submit]");
  const status = form?.querySelector("[role=status]");
  if (!form || !discover || !save || !status) return;
  const selects = [...form.querySelectorAll<HTMLSelectElement>("[name=fast], [name=accurate]")];
  const prefer = form.querySelector<HTMLButtonElement>("[data-ai-preferred]");
  prefer?.addEventListener("click", () => {
    const fast = selects[0];
    if (fast && preferred && Array.from(fast.options).some(option => option.value === preferred)) fast.value = preferred;
  });
  discover.addEventListener("click", () => void showResult(discover, status, async () => {
    const {models} = await requestAI<{models: string[]}>(`${endpoint}?action=discover`, scopeOf(selected));
    if (!dialog.open || !form.isConnected) return;
    for (const select of selects) {
      const previous = select.value;
      select.replaceChildren(...models.map(m => new Option(m, m)));
      if (models.includes(previous)) select.value = previous;
    }
    if (prefer) prefer.disabled = !preferred || !models.includes(preferred);
    status.textContent = models.length ? `已发现 ${models.length} 个可用模型别名` : "Holmes 未返回模型别名";
  }));
  form.addEventListener("submit", event => {
    event.preventDefault();
    void showResult(save, status, async () => {
      const fields = new FormData(form);
      const config = {name: fields.get("name"), provider: fields.get("provider"), fast: fields.get("fast") ?? "",
        accurate: fields.get("accurate") ?? "", disabled: fields.has("disabled")};
      await requestAI(`${endpoint}?action=save`, {...scopeOf(selected),version: initial?.version ?? 0,bindingVersion: selected.bindingVersion, config});
      dialog.close();
      reload();
    });
  });
}

function bindingContext(model: Model, name: string) {
  return `<div class="binding-context"><h3>${h(name)}</h3>${scopeDetails([
    ["绑定类型", sources[model.source]], ["数据范围", scopeSummary(model)], ["数据源 ID", model.sourceId],
    ["默认模型", model.model || "Holmes 默认模型"],
  ])}</div>`;
}

function openBindingChange(dialog: HTMLDialogElement, model: Model, name: string, wikiMode: string | undefined, entry: Entry<Connection> | undefined,
  remove: boolean, done: () => void) {
  const live = entry?.data.effectiveVersion ? entry.data.effective : undefined;
  const note = live?.disabled ? "此范围已暂停 Holmes 调用。保存默认模型后，暂停状态仍然生效。"
    : live ? `已发布的 v${entry?.data.effectiveVersion} 继续使用各档位指定的模型。要调整当前生效模型，请使用「编辑档位」。`
    : "保存后，此范围的后续默认调用将使用所选模型。";
  const content = remove ? `<div class="binding-impact"><b>删除后的影响</b><ul>
      <li>此范围的${h(sources[model.source] ?? "诊断")}将失去这条 Holmes 绑定。</li>
      ${live ? `<li>此范围的已发布档位 v${entry?.data.effectiveVersion} 将停止生效。</li>` : ""}
      ${pending(entry) ? "<li>此范围的待发布草稿也会从配置列表移除。</li>" : ""}
      <li>数据源和已有诊断记录会保留。</li></ul></div>`
    : `<label>默认模型<select name="model" required disabled>
      <option value="${h(model.model)}">${h(model.model || "Holmes 默认模型")}</option></select></label>
      <p class="binding-note">${note}${model.source === "wiki" ? ` 此范围使用${h(wikiRoute(wikiMode))}。` : ""}</p>`;
  aiDialog(dialog, remove ? "删除范围绑定？" : "修改范围绑定", `<form class="ai-form">
    <div class="dialog-body">${bindingContext(model,name)}${content}
      <p class="feedback" role="status"></p>
      ${remove ? "" : '<div class="actions"><button class="btn small" type="button" data-ai-retry-models hidden>重试发现模型</button></div>'}
    </div>${dialogFooter(`<button class="btn ${remove ? "danger" : "primary"}" type="submit" ${remove ? "" : "disabled"}>${remove ? "删除绑定" : "保存修改"}</button>`)}
  </form>`);
  const form = dialog.querySelector<HTMLFormElement>("form");
  const submit = form?.querySelector<HTMLButtonElement>("[type=submit]");
  const status = form?.querySelector<HTMLElement>("[role=status]");
  if (!form || !submit || !status) return;
  const select = form.querySelector<HTMLSelectElement>("[name=model]");
  const retry = form.querySelector<HTMLButtonElement>("[data-ai-retry-models]");
  const open = () => dialog.open && form.isConnected;
  const showStatus = (message: string, bad = false) => {
    status.textContent = message;
    status.dataset.tone = bad ? "bad" : "";
  };
  if (select && retry) {
    const discover = async () => {
      retry.hidden = true;
      showStatus("正在发现 Holmes 模型…");
      try {
        const {models} = await requestAI<{models: string[]}>(`${endpoint}?action=discover`, scopeOf(model));
        if (!open()) return;
        if (!models.length) {
          retry.hidden = false;
          showStatus("Holmes 未返回模型别名，请检查模型配置后重试。", true);
          return;
        }
        select.replaceChildren(new Option(model.model || "Holmes 默认模型", model.model),
          ...models.filter(alias => alias !== model.model).map(alias => new Option(alias, alias)));
        select.disabled = false;
        showStatus("");
        // Leave the current alias selected until the operator chooses a replacement.
      } catch (error) {
        if (!open()) return;
        retry.hidden = false;
        showStatus(error instanceof Error ? error.message : "无法读取模型，请重试。", true);
      }
    };
    select.addEventListener("change", () => { submit.disabled = !select.value || select.value === model.model; });
    retry.addEventListener("click", () => void discover());
    void discover();
  }
  form.querySelector<HTMLButtonElement>("[data-ai-dismiss]")?.focus();
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (submit.disabled) return;
    submit.disabled = true;
    const controls = [...dialog.querySelectorAll<HTMLButtonElement>("[data-ai-dismiss], [data-ai-close]")];
    for (const control of controls) control.disabled = true;
    if (select) select.disabled = true;
    const preventCancel = (event: Event) => event.preventDefault();
    dialog.addEventListener("cancel", preventCancel);
    showStatus(remove ? "正在删除绑定…" : "正在保存修改…");
    try {
      await requestAI(`${endpoint}?action=${remove ? "delete-binding" : "update-binding"}`, {
        ...scopeOf(model), version: model.bindingVersion,
        ...(remove ? {connectionVersion: entry?.version ?? 0} : {model: select?.value}),
      });
      if (!open()) return;
      dialog.close();
      done();
    } catch (error) {
      showStatus(error instanceof Error ? error.message : "请求失败，请重试。", true);
    } finally {
      dialog.removeEventListener("cancel", preventCancel);
      for (const control of controls) control.disabled = false;
      if (select) select.disabled = false;
      submit.disabled = false;
    }
  });
}

function bindRangeMenu(menu: HTMLDetailsElement) {
  const summary = menu.querySelector("summary");
  const close = () => { menu.open = false; };
  const closeOutside = (event: MouseEvent) => {
    if (event.target instanceof Node && !menu.contains(event.target)) close();
  };
  menu.addEventListener("toggle", () => {
    if (menu.open) document.addEventListener("click", closeOutside);
    else document.removeEventListener("click", closeOutside);
  });
  menu.addEventListener("keydown", event => {
    if (event.key !== "Escape" || !menu.open) return;
    event.preventDefault();
    close();
    summary?.focus();
  });
  menu.addEventListener("click", event => {
    if (!(event.target instanceof Element) || !event.target.closest(".binding-menu button")) return;
    close();
    // Move focus before the dialog opens so dismissal restores focus to the row menu.
    summary?.focus();
  }, true);
}

function showFlow(dialog:HTMLDialogElement, data:ServiceStatus) {
  if(!data.models.length) {
    aiDialog(dialog,"模型调用链路",'<div class="dialog-body">请先新增范围绑定。</div>');
    return;
  }
  aiDialog(dialog,"模型调用链路",`<div class="dialog-body ai-form"><label>绑定范围<select data-flow-scope>${options(data.models.map((m,i)=>[String(i),scopeText(m)]))}</select></label>
    <div data-flow-summary></div><p class="binding-note">按配置展示候选路径。实际调用还会检查身份、工具授权、手册权限和 Holmes 部署。网关策略仅约束已切换到网关的流量。</p>
    <div class="actions"><a class="btn" href="#/ai/mcp/client" data-ai-dismiss>MCP 客户端</a><a class="btn" href="#/ai/skills" data-ai-dismiss>AI 技能</a><button class="btn" data-flow-rules>智能路由</button></div></div>`);
  const select=required<HTMLSelectElement>(dialog,"[data-flow-scope]");
  const summary=required(dialog,"[data-flow-summary]");
  required(dialog,"[data-flow-rules]").onclick=()=>{dialog.close();document.querySelector<HTMLButtonElement>('[data-service-tab="routes"]')?.click()};
  let skills:string[]|undefined,clients:string[]|undefined;
  let skillEntries:Entry<{name:string;status:string;scope:Scope}>[]|undefined;
  type Range=Pick<Scope,"environmentId"|"businessId">;
  type Client=Range & {scopes?:Range[];name:string;target?:string;origin?:string;disabled?:boolean;confirmed?:boolean};
  let connectors:Entry<Client>[]|undefined;
  let loading=true;
  const draw=()=>{
    const m=data.models[Number(select.value)];
    if(!m)return;
    const entry=connectionFor(data,m)?.data;
    const live=entry?.effectiveVersion?entry.effective:undefined;
    const isolated=m.source==="java-runtime";
    const alias=live?.disabled?"已暂停":live?`快速 · ${live.fast} / 深度 · ${live.accurate}`:`绑定默认 · ${m.model}`;
    skills=skillEntries?.filter(({data:x})=>x.status==="enabled"&&JSON.stringify(scopeOf(x.scope))===JSON.stringify(scopeOf(m))).map(x=>x.data.name);
    clients=connectors?.filter(({data:x})=>!x.disabled&&(x.origin||x.target)&&(x.scopes??[x]).some(s=>s.environmentId===m.environmentId&&s.businessId===m.businessId)).map(({data:x})=>`${x.name}（${x.origin==="builtin"?"内置":x.confirmed?"已人工确认":"待部署"}）`);
    const list=(items?:string[])=>loading?"读取中…":items?items.join("、")||"无匹配项":"读取失败";
    summary.innerHTML=scopeDetails([["请求来源",scopeText(m)],["HolmesGPT",m.service||"由部署指定"],["生效模型",alias],
    ["同范围技能",isolated||m.source==="wiki"?"此类型不注入技能":list(skills)],
    ["环境与业务匹配的 MCP",isolated?"Java 证据隔离":list(clients)],
    ["网关配置",!data.gateway?"无法读取":data.gateway.config.enabled?"已开启，敏感请求执行 P1":"未开启"]]);
  };
  select.onchange=draw;draw();
  void Promise.all([
    requestAI<{skills:typeof skillEntries}>(skillsEndpoint).catch(()=>undefined),
    requestAI<{items:typeof connectors}>("/api/v1/admin/ai-connectors").catch(()=>undefined),
  ]).then(([s,c])=>{skillEntries=s?.skills;connectors=c?.items;loading=false;draw()});
}


export function bindAIServices(root: HTMLElement, data: ServiceStatus, reload: ReloadServices, hash = "", notice?: BindingFeedback): void {
  const dialog = root.querySelector<HTMLDialogElement>("[data-ai-dialog]");
  if (!dialog) return;
  bindModelRegistry(root, dialog, data.registry, data.models, reload);
  root.querySelector("[data-ai-refresh]")?.addEventListener("click", () => reload());
  root.querySelector("[data-ai-architecture]")?.addEventListener("click", () => showFlow(dialog,data));
  root.querySelector("[data-ai-bind]")?.addEventListener("click", () => void openBinding(dialog, reload, data.wikiMode));
  const params = new URLSearchParams(hash.split("?")[1]);
  bindGateway(root,dialog,data.gateway,reload,params);
  bindTimeoutPolicy(root,data.timeoutPolicy,requestAI<TimeoutPolicyResponse>,()=>reload());
  const source = params.get("bindSource");
  const sourceId = params.get("sourceId");
  if (source && alertSources.includes(source) && sourceId) {
    history.replaceState(null, "", "#/ai");
    void openBinding(dialog, reload, data.wikiMode, source, sourceId);
  }
  const javaNamespace = params.get("namespace");
  if (source === "java-runtime" && sourceId && javaNamespace) {
    history.replaceState(null, "", "#/ai");
    const current = data.models.findIndex(model => model.source === source && model.clusterId === sourceId &&
      model.namespace === javaNamespace && model.managed && model.bindingVersion);
    if (current >= 0) {
      queueMicrotask(() => root.querySelector<HTMLButtonElement>(`[data-ai-edit-binding="${current}"]`)?.click());
    } else {
      void openBinding(dialog, reload, data.wikiMode, source, sourceId, javaNamespace);
    }
  }
  root.querySelector("[data-ai-service-details]")?.addEventListener("click", () => aiDialog(dialog, "HolmesGPT 服务详情",
    `<div class="dialog-body">${scopeDetails([["服务地址", data.pilot?.address],["状态",data.pilot ? {ready:"已就绪",unreachable:"不可达或未就绪",invalid:"服务地址无效"}[data.pilot.status] : "待检查"], ["就绪探测","/readyz"],["模型接口","/api/model"],["推理接口","/api/chat"],["凭据来源","部署配置"]])}<a href="#/resources/datasources" data-ai-dismiss>打开数据源管理</a></div>`));
  const filter = root.querySelector<HTMLSelectElement>("[data-ai-environment]");
  const search = root.querySelector<HTMLInputElement>("[data-ai-search]");
  const rows = [...root.querySelectorAll<HTMLElement>("[data-ai-model-row]")];
  const pager=pageRows(root,"bindings",rows);
  const sourceFilter=root.querySelector<HTMLSelectElement>("[data-source-filter]");
  const drafts=root.querySelector<HTMLButtonElement>("[data-draft-only]");
  const focusScope=notice?.focusScope;
  let focusRow=focusScope?rows[data.models.findIndex(m=>JSON.stringify(scopeOf(m))===JSON.stringify(scopeOf(focusScope)))]:undefined;
  const update = () => {
    for (const row of rows) row.hidden = !!(sourceFilter?.value && row.dataset.source!==sourceFilter.value) || (drafts?.ariaPressed==="true"&&row.dataset.draft!=="true") || Boolean(filter?.value && row.dataset.aiModelRow !== filter.value) ||
      !searchMatches(search?.value ?? "", row.dataset.aiSearchText);
    const matched=rows.filter(row=>!row.hidden);
    const count=matched.length;
    pager(matched,focusRow);focusRow=undefined;
    const label = root.querySelector("[data-ai-count]");
    const empty = root.querySelector<HTMLElement>("[data-ai-empty]");
    if (label) label.textContent = `${count} 个范围`;
    if (empty) empty.hidden = count > 0;
  };
  sourceFilter?.addEventListener("change",update);
  if(drafts) drafts.onclick=()=>{drafts.ariaPressed=String(drafts.ariaPressed!=="true");drafts.textContent=drafts.ariaPressed==="true"?"查看全部":"仅看待发布";update()};
  if (filter) {
    const initial = params.get("environment") ?? "";
    if (initial && !Array.from(filter.options).some(option => option.value === initial)) {
      filter.add(new Option(initial, initial));
    }
    filter.value = initial;
    filter.addEventListener("change", () => {
      updateWorkspaceQuery("environment", filter.value);
      update();
    });
  }
  search?.addEventListener("input", update);
  root.querySelector("[data-ai-clear]")?.addEventListener("click", () => {
    if (filter) filter.value = ""; if(sourceFilter)sourceFilter.value="";if(drafts){drafts.ariaPressed="false";drafts.textContent="仅看待发布"}
    updateWorkspaceQuery("environment", "");
    if (search) { search.value = ""; search.focus(); }
    update();
  });
  if (notice && search) search.value = notice.query;
  update();
  if (notice) {
    const status = root.querySelector<HTMLElement>("[data-ai-binding-notice]");
    if (status) {
      status.hidden = false;
      status.textContent = notice.message;
      window.setTimeout(() => { status.hidden = true; }, 4000);
    }
    const target = notice.focusScope && JSON.stringify(scopeOf(notice.focusScope));
    const selected = rows[data.models.findIndex(model => JSON.stringify(scopeOf(model)) === target)];
    const focus = selected && !selected.hidden && selected.querySelector<HTMLElement>(
      notice.action === "edit" ? "[data-ai-edit-binding]" : ".binding-more summary");
    (focus || search)?.focus();
  }
  for (const menu of root.querySelectorAll<HTMLDetailsElement>(".binding-more")) bindRangeMenu(menu);
  for (const trigger of root.querySelectorAll<HTMLButtonElement>("[data-ai-edit-binding], [data-ai-delete-binding]")) {
    trigger.addEventListener("click", () => {
      const remove = trigger.dataset.aiDeleteBinding !== undefined;
      const index = Number(trigger.dataset.aiEditBinding ?? trigger.dataset.aiDeleteBinding);
      const model = data.models[index];
      if (!model?.bindingVersion) return;
      const name = rows[index]?.querySelector("h3")?.textContent || scopeSummary(model);
      const next = rows.slice(index + 1).find(row => !row.hidden) ?? rows.slice(0, index).reverse().find(row => !row.hidden);
      openBindingChange(dialog, model, name, data.wikiMode, connectionFor(data, model), remove, () => reload({
        message: remove ? `已删除「${name}」的范围绑定` : `已更新「${name}」的默认模型`,
        query: search?.value ?? "", action: remove ? "more" : "edit",
        focusScope: remove ? data.models[Number(next?.dataset.aiBindingIndex)] : model,
      }));
    });
  }
  for (const trigger of root.querySelectorAll<HTMLButtonElement>("[data-ai-probe], [data-ai-edit], [data-ai-publish], [data-ai-rollback]")) {
    trigger.addEventListener("click", () => {
      if (trigger.dataset.aiEdit !== undefined) { openEditor(dialog, data, reload, Number(trigger.dataset.aiEdit)); return; }
      const model = data.models[Number(trigger.dataset.aiProbe ?? trigger.dataset.aiPublish ?? trigger.dataset.aiRollback)];
      if (!model) return;
      const entry = connectionFor(data, model);
      if (trigger.dataset.aiProbe !== undefined) {
        aiDialog(dialog, "测试范围连接", `<div class="dialog-body">${scopeDetails([["范围", scopeSummary(model)],["服务地址",model.service],["当前绑定模型",model.model]])}
          <p role="status" class="feedback"></p></div>`);
        const status = dialog.querySelector("[role=status]");
        if (status) void showResult(trigger, status, async () => {
          if (entry?.data.effectiveVersion) {
            const result = await requestAI<{fast: string; accurate: string}>(`${endpoint}?action=probe-tier`, {
              ...scopeOf(model), version: entry.version, bindingVersion: model.bindingVersion,
            });
            status.textContent = `Holmes 已加载当前档位 · 快速 ${result.fast} · 深度 ${result.accurate}`;
            return;
          }
          await requestAI(`${endpoint}?action=recheck`, scopeOf(model));
          const {models} = await requestAI<{models: string[]}>(`${endpoint}?action=discover`, scopeOf(model));
          status.textContent = `服务已就绪 · ${models.length} 个模型`;
        });
        return;
      }
      if (!entry) return;
      const rollback = trigger.dataset.aiRollback !== undefined;
      const desired = rollback ? entry.data.previous : entry.data.desired;
      if (!desired) return;
      const { effective, effectiveVersion } = entry.data;
      const before = effectiveVersion ? effective : { fast: model.model, accurate: model.model, disabled: false };
      aiDialog(dialog, rollback ? "确认回滚档位" : "确认发布配置", `<div class="dialog-body">${scopeDetails([["影响范围",scopeSummary(model)],
        ["当前生效", effectiveVersion ? `v${effectiveVersion}` : "绑定默认模型"],["待发布", rollback ? "上次生效档位" : `草稿 v${entry.version}`]])}
        <fieldset class="group"><legend>生效值 → 草稿值</legend>${scopeDetails([
          ["快速模型", `${before.fast || "Holmes 默认模型"} → ${desired.fast || "—"}`],
          ["深度模型", `${before.accurate || "Holmes 默认模型"} → ${desired.accurate || "—"}`],
          ["调用状态", `${before.disabled ? "暂停" : "启用"} → ${desired.disabled ? "暂停" : "启用"}`],
        ])}</fieldset><p role="status" class="feedback"></p></div>
        ${dialogFooter(`<button class="btn primary" type="button" data-ai-confirm>${rollback ? "确认回滚" : "确认发布"}</button>`)}`);
      const confirm = dialog.querySelector<HTMLButtonElement>("[data-ai-confirm]");
      const feedback = dialog.querySelector("[role=status]");
      if (confirm && feedback) confirm.addEventListener("click", () => void showResult(confirm, feedback, async () => {
        await requestAI(`${endpoint}?action=${rollback ? "rollback" : "publish"}`, {...scopeOf(model),version: entry.version,bindingVersion: model.bindingVersion});
        dialog.close();
        reload();
      }));
    });
  }

}

type SourceChoice = { scope: Scope; name: string };

async function openBinding(dialog: HTMLDialogElement, reload: () => void, wikiMode: string | undefined, initialSource = "zabbix", initialID = "", initialNamespace = "") {
  aiDialog(dialog, "新增范围绑定", `<form class="ai-form ai-binding-form">
    <div class="dialog-body"><fieldset class="group">
      <legend>数据范围</legend>
      <label>绑定类型<select name="source">${Object.entries(sources).map(([code, name]) =>
        `<option value="${h(code)}" ${code === initialSource ? "selected" : ""}>${h(name)}</option>`).join("")}</select></label>
      <div data-binding-fields></div>
    </fieldset>
    <fieldset class="group">
      <legend>Holmes 模型</legend>
      <div class="grid-2 discovery">
        <label>模型别名<select name="model" required disabled><option value="">请先发现模型</option></select></label>
        <button class="btn" type="button" data-binding-discover>发现模型</button>
      </div>
      <p class="ai-binding-feedback feedback" role="status"></p>
    </fieldset></div>
    <footer class="dialog-foot"><button class="btn" type="button" data-binding-cancel>取消</button>
      <button class="btn primary" type="submit" disabled>保存并启用绑定</button></footer>
  </form>`);
  const form = dialog.querySelector<HTMLFormElement>(".ai-binding-form");
  const fields = form?.querySelector<HTMLElement>("[data-binding-fields]");
  const source = form?.querySelector<HTMLSelectElement>("[name=source]");
  const model = form?.querySelector<HTMLSelectElement>("[name=model]");
  const discover = form?.querySelector<HTMLButtonElement>("[data-binding-discover]");
  const save = form?.querySelector<HTMLButtonElement>("[type=submit]");
  const status = form?.querySelector<HTMLElement>("[role=status]");
  if (!form || !fields || !source || !model || !discover || !save || !status) return;
  form.querySelector("[data-binding-cancel]")?.addEventListener("click", () => dialog.close());
  let choices: SourceChoice[] = [];
  let selectionVersion = 0;
  let saving = false;
  const feedback = (message: string, state = "") => {
    status.textContent = message;
    status.dataset.state = state;
    status.dataset.tone = state === "error" ? "bad" : "";
  };
  const updateSave = () => {
    const needsSource = alertSources.includes(source.value);
    const picker = fields.querySelector<HTMLSelectElement>("[name=sourceId]");
    save.disabled = saving || !model.value || (needsSource && !picker?.value) || !form.checkValidity();
  };
  const resetModel = (placeholder: string) => {
    model.replaceChildren(new Option(placeholder, ""));
    model.disabled = true;
    updateSave();
  };
  const changeSource = async (selectedID = "") => {
    const version = ++selectionVersion;
    const kind = source.value;
    choices = [];
    resetModel("请先发现模型");
    feedback("");
    if (alertSources.includes(kind)) {
      fields.textContent = "正在读取已接入的数据源…";
      try {
        const records = kind === "webhook" ? await webhookBindings() : kind === "zabbix" ? (await apiClient.listZabbixSources()).items :
          (await apiClient.listObservabilitySources()).items.filter(item => item.kind === "alertmanager");
        if (version !== selectionVersion || !form.isConnected) return;
        choices = records.filter(item => item.enabled).map(item => ({
          scope: {source: kind, sourceId: item.id, ...item.scope}, name: item.name || "未命名数据源",
        }));
        if (!choices.length) {
          fields.innerHTML = '<p>当前没有已启用的数据源。<a href="#/resources/datasources">打开数据源管理</a></p>';
          return;
        }
        fields.innerHTML = `<label>数据源<select name="sourceId" required><option value="">请选择数据源</option>
          ${choices.map(({scope, name}) => `<option value="${h(scope.sourceId)}">${h(name)}${scope.environmentId ? ` · ${h(scope.environmentId)}` : ""}</option>`).join("")}</select></label>
          <dl class="scope" data-binding-scope hidden></dl>
          ${kind === "alertmanager" ? '<label>告警命名空间<input name="namespace" maxlength="128" placeholder="告警没有 namespace 时留空"></label>' : ""}`;
        const picker = fields.querySelector<HTMLSelectElement>("[name=sourceId]");
        const summary = fields.querySelector<HTMLElement>("[data-binding-scope]");
        if (picker && summary) {
          const renderScope = () => {
            const scope = choices.find(choice => choice.scope.sourceId === picker.value)?.scope;
            summary.hidden = !scope;
            summary.innerHTML = scope ? [
              ["环境", scope.environmentId], ["业务", scope.businessId],
              ["集群", scope.clusterId], ["数据源 ID", scope.sourceId],
            ].filter(([, value]) => value).map(([name, value]) => `<dt>${h(name)}</dt><dd>${h(value)}</dd>`).join("") : "";
            updateSave();
          };
          if (choices.some(choice => choice.scope.sourceId === selectedID)) picker.value = selectedID;
          picker.addEventListener("change", renderScope);
          renderScope();
        }
      } catch {
        if (version === selectionVersion) fields.textContent = "无法读取数据源。请检查数据源管理的权限与接入状态。";
      }
      return;
    }
    if (kind === "java-runtime") {
      fields.innerHTML = `<p class="muted">使用现有 Holmes Agent。可以先发现模型，保存绑定时核验 Java 证据隔离。</p>
        <label>集群<select name="clusterId" required><option value="">正在读取集群…</option></select></label>
        <label>命名空间<select name="namespace" required><option value="">请选择集群</option></select></label>`;
      const clusters = fields.querySelector<HTMLSelectElement>("[name=clusterId]");
      const namespaces = fields.querySelector<HTMLSelectElement>("[name=namespace]");
      if (!clusters || !namespaces) return;
      const loadNamespaces = async (preferred = "") => {
        const cluster = clusters.value;
        namespaces.replaceChildren(new Option(cluster ? "正在读取归属…" : "请选择集群", ""));
        updateSave();
        if (!cluster) return;
        try {
          const { items } = await apiClient.listJavaRuntimeNamespaces({ cluster });
          if (version !== selectionVersion || cluster !== clusters.value || !form.isConnected) return;
          namespaces.replaceChildren(new Option(items.length ? "请选择命名空间" : "没有已归属的命名空间", ""),
            ...items.map(item => new Option(item.name, item.name)));
          if (items.some(item => item.name === preferred)) namespaces.value = preferred;
        } catch {
          if (version === selectionVersion && cluster === clusters.value) {
            namespaces.replaceChildren(new Option("无法读取命名空间归属", ""));
          }
        }
        updateSave();
      };
      try {
        const { items } = await apiClient.listJavaRuntimeClusters();
        if (version !== selectionVersion || !form.isConnected) return;
        clusters.replaceChildren(new Option(items.length ? "请选择集群" : "没有可用集群", ""),
          ...items.map(item => new Option(`${item.name} · ${item.id}`, item.id)));
        if (items.some(item => item.id === selectedID)) clusters.value = selectedID;
        clusters.addEventListener("change", () => void loadNamespaces());
        await loadNamespaces(initialNamespace);
      } catch {
        if (version === selectionVersion) clusters.replaceChildren(new Option("无法读取可用集群", ""));
      }
      return;
    }
    fields.innerHTML = kind === "wiki" ? `<p>知识问答使用${h(wikiRoute(wikiMode))}，请发现并选择模型别名。</p>` :
      `<label>集群 ID<input name="clusterId" required maxlength="128"></label>
       <label>命名空间<input name="namespace" maxlength="128" placeholder="记录没有命名空间时留空"></label>
       ${kind === "incident" ? '<label>环境 ID<input name="environmentId" maxlength="128"></label><label>业务 ID<input name="businessId" maxlength="128"></label>' : ""}`;
  };
  form.addEventListener("input", updateSave);
  form.addEventListener("change", updateSave);
  source.addEventListener("change", () => void changeSource());
  discover.addEventListener("click", async () => {
    const version = selectionVersion;
    discover.disabled = true;
    resetModel("正在读取模型…");
    feedback("正在连接 Holmes…");
    try {
      const { models } = await requestAI<{models: string[]}>(`${endpoint}?action=discover-binding`, {source: source.value});
      if (version !== selectionVersion || !form.isConnected) return;
      if (!models.length) {
        resetModel("暂无模型别名");
        feedback("Holmes 返回的模型列表为空。请检查其 modelList 配置后重新发现。", "error");
        return;
      }
      model.replaceChildren(...models.map(alias => new Option(alias, alias)));
      model.value = models.includes("accurate-model") ? "accurate-model" : models[0] ?? "";
      model.disabled = false;
      feedback(`已发现 ${models.length} 个模型别名`, "success");
      updateSave();
    } catch (error) {
      if (version !== selectionVersion || !form.isConnected) return;
      resetModel("模型发现失败");
      feedback(error instanceof Error ? error.message : "无法读取模型，请重试。", "error");
    } finally {
      discover.disabled = false;
    }
  });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (save.disabled) return;
    const kind = source.value;
    const values = new FormData(form);
    const field = (name: string) => String(values.get(name) ?? "").trim();
    const picked = choices.find(choice => choice.scope.sourceId === field("sourceId"));
    if (alertSources.includes(kind) && !picked) {
      feedback("请选择已接入并启用的数据源。", "error");
      return;
    }
    const scope: Scope = picked ? {...picked.scope} : {
      source: kind, sourceId: kind === "wiki" ? "published-excerpts" : field("clusterId"),
      environmentId: field("environmentId"), businessId: field("businessId"), clusterId: field("clusterId"),
    };
    if (kind !== "webhook") scope.namespace = field("namespace");
    saving = true;
    updateSave();
    const groups = form.querySelectorAll("fieldset");
    for (const group of groups) group.disabled = true;
    feedback("正在保存绑定…");
    try {
      await requestAI(`${endpoint}?action=bind`, {...scope, model: model.value});
      if (!form.isConnected) return;
      updateWorkspaceQuery("environment", scope.environmentId);
      dialog.close();
      reload();
    } catch (error) {
      feedback(error instanceof Error ? error.message : "保存失败，请重试。", "error");
    } finally {
      saving = false;
      for (const group of groups) group.disabled = false;
      updateSave();
    }
  });
  await changeSource(initialID);
}
