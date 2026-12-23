import {pageRows} from "../ai/list.ts";
import { apiClient } from "../../api/client.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { datasourcesPath } from "../../domain/resource-routes.ts";
import { aiDialog, showResult } from "../ai/services.ts";
import {
	aiDialogMarkup,
	dialogFooter,
	options,
	pill,
	scopeDetails,
	stat,
} from "../ai/workspace.ts";
import {
	bindIntegrationDirectory,
	datasourceHeader,
	datasourceTabs,
	integrationDirectory,
	type IntegrationSourceRow,
} from "../resources/datasource-layout.ts";
import { integrations } from "./catalog.ts";

const api = "/api/v1/diagnostics/webhooks";
const ai = "/api/v1/admin/ai-connectors";
const docs = "https://holmesgpt.dev/0.48.0/data-sources/";
const utc = (value: string) =>
	new Date(value).toLocaleString("zh-CN", {
		timeZone: "Asia/Shanghai",
		hour12: false,
	});
const levels = { critical: "严重", warning: "警告", info: "信息" };
type Scope = {
	environmentId: string;
	businessId: string;
	clusterId: string;
	namespace: string;
};
type Config = {
	name: string;
	scope: Scope;
	mapping: Record<string, string>;
	minSeverity: string;
	service: string;
};
type Source = {
	id: string;
	config: Config;
	revision: number;
	testRevision: number;
	enabled: boolean;
	path: string;
	testPath: string;
	testUntil: string;
};
type Receipt = {
	id: string;
	revision: number;
	token?: string;
	testToken?: string;
	path: string;
	testPath: string;
	testUntil: string;
};
export type WebhookAlert = {
	id: string;
	sourceId: string;
	sourceName: string;
	title: string;
	externalId: string;
	severity: keyof typeof levels;
	state: "firing" | "resolved";
	service: string;
	startedAt: string;
	updatedAt: string;
	scope: Scope;
};
type Delivery = {
	accepted: number;
	filtered: number;
	duplicate: number;
	invalid: boolean;
	items?: WebhookAlert[];
};
type Target = {
	id: string;
	url: string;
	runtime: string;
	environmentId: string;
	businessId: string;
};
type MCPRange = { environmentId: string; businessId: string };
type MCPRuntime = {
	id: string;
	scopes: MCPRange[];
	builtin?: { id: string; name: string }[];
};
function mcpRangeLabel(scope: MCPRange) {
	return `${scope.environmentId} / ${scope.businessId}`;
}
function mcpRanges(data: Connector) {
	return (data.scopes ?? [data]).map(mcpRangeLabel).join("、");
}
type Connector = {
 confirmed?:boolean;
	origin?: "builtin" | "external";
	scopes?: MCPRange[];
	builtin?: string;
	transport?: "streamable-http" | "sse";
	tokenEnv?: string;
	name: string;
	provider: string;
	target?: string;
	endpoint?: string;
	environmentId: string;
	businessId: string;
	credentialRef?: string;
	tools?: string[];
	runtime?: string;
	disabled?: boolean;
};
type Entry = { id: string; version: number; data: Connector };
type Mode = "webhooks" | "holmes" | "mcp" | "statistics";

async function request<T>(
	url: string,
	method = "GET",
	body?: unknown,
	version?: number,
	signal?: AbortSignal,
): Promise<T> {
	const headers = new Headers();
	if (body !== undefined) headers.set("Content-Type", "application/json");
	if (version !== undefined)
		headers.set("If-Match", JSON.stringify(String(version)));
	const res = await fetch(url, {
		method,
		headers,
		body: body === undefined ? undefined : JSON.stringify(body),
		signal,
	});
	if (!res.ok) {
		const fallback = `操作失败（HTTP ${res.status}）。`;
		if (res.headers.get("Content-Type")?.includes("application/json")) {
			const data = await res.json().catch(() => undefined);
			throw new Error(data?.error?.message || fallback);
		}
		throw new Error(
			res.headers.get("Content-Type")?.includes("text/plain")
				? (await res.text()).trim() || fallback
				: fallback,
		);
	}
	return res.json() as Promise<T>;
}

export function readWebhookAlerts(
	query = new URLSearchParams(),
	signal?: AbortSignal,
) {
	return request<{ items: WebhookAlert[]; truncated: boolean }>(
		`/api/v1/diagnostics/webhook-alerts?${query}`,
		"GET",
		undefined,
		undefined,
		signal,
	);
}
const button = (label: string, action: string, kind = "small", id = "") =>
	`<button type="button" class="btn ${kind}" data-int-action="${action}" data-id="${h(id)}">${label}</button>`;
const footer = (label: string) =>
	dialogFooter(`<button type="submit" class="btn primary">${label}</button>`);
const feedback = '<p class="feedback" role="status"></p>';

export async function loadIntegration(
	mode: Mode,
	canWrite: boolean,
	canTest: boolean,
	admin: boolean,
) {
	const webhook =
		mode === "webhooks" ? await request<{ items: Source[] }>(api) : undefined;
	const config =
		mode === "holmes" || mode === "mcp"
			? await request<{
					items: Entry[];
					targets: Target[];
					runtimes?: MCPRuntime[];
				}>(ai)
			: undefined;
	const stats = mode === "statistics" ? await readWebhookAlerts() : undefined;
	const titles = {
		webhooks: "告警接入",
		holmes: "Holmes 数据源",
		mcp: "MCP 客户端",
		statistics: "Webhook 告警统计",
	};
	const intro = {
		webhooks: "接入推送通知，管理生产接收地址、测试投递及规则。",
		holmes: "按目标版本浏览官方集成并维护证据连接配置。",
		mcp: "连接外部 MCP 服务，将经授权的只读工具提供给 Holmes Agent。",
		statistics: "按来源、范围和状态核对已归一的告警。",
	};
	const header = `<div class="page-head row between"><div><h1>${titles[mode]}</h1><p class="subtitle">${intro[mode]}</p></div><div class="actions">
    ${mode === "mcp" ? `${button("＋ 新增客户端连接", "mcp", "primary")} <a class="btn" href="#/ai/mcp/server">MCP 服务端</a>` : ""}
  </div></div>`;
	const directoryButton = (label: string, action: string, css: string, id = "") =>
		`<button type="button" class="${css}" data-int-action="${action}" data-id="${h(id)}">${h(label)}</button>`;
	const webhookRows: IntegrationSourceRow[] = (webhook?.items ?? []).map((source) => {
		const { name, scope } = source.config;
		const tested = source.testRevision === source.revision;
		const action = directoryButton(canWrite ? "配置" : "查看", "webhook", "button secondary", source.id);
		return {
			name,
			kind: "Webhook",
			environment: scope.environmentId,
			scope: scopeText(scope),
			state: source.enabled ? "good" : tested ? "paused" : "issue",
			status: source.enabled ? "接收中" : tested ? "未启用" : "待测试投递",
			activity: `配置 v${source.revision}${tested ? " · 测试投递通过" : ""}`,
			titleAction: directoryButton(name, "webhook", "resource-name", source.id),
			actions: action + directoryButton("投递记录", "deliveries", "button secondary", source.id) +
				(admin && source.enabled ? `<a class="button secondary" href="#/ai?bindSource=webhook&amp;sourceId=${encodeURIComponent(source.id)}">绑定 Holmes</a>` : ""),
		};
	});
	const holmesRows: IntegrationSourceRow[] = (config?.items ?? [])
		.filter(({ data }) => !data.target && !data.origin)
		.map(({ id, version, data }) => ({
			name: data.name,
			kind: data.provider,
			environment: data.environmentId,
			scope: [data.environmentId, data.businessId].filter(Boolean).join(" / "),
			state: "issue",
			status: "待部署",
			activity: `草稿 v${version}`,
			titleAction: directoryButton(data.name, "evidence-entry", "resource-name", id),
			actions: directoryButton("编辑草稿", "evidence-entry", "button secondary", id),
		}));
	const directoryRows = mode === "webhooks" ? webhookRows : holmesRows;
	const clients=(config?.items??[]).filter(x=>x.data.target||x.data.origin);
 const builtin=clients.filter(x=>x.data.origin==="builtin").length;
 const pending=clients.filter(x=>x.data.origin!=="builtin"&&!x.data.confirmed);
 const configured = clients
		.map(({ id, version, data }) =>
				`<article class="item mcp-client-row" data-origin="${data.origin==="builtin"?"builtin":"external"}" data-runtime="${h(data.runtime)}" data-tools="${h(data.tools?.join(" "))}" data-pending="${!data.confirmed&&data.origin!=="builtin"}"><span class="icon">M</span><div><h3>${h(data.name)}</h3>
				<small>${h(mcpRanges(data))} · ${h(data.runtime)}</small>
				${
					data.origin === "builtin"
						? `<div class="chips">${pill("Holmes 内置", "good")}</div>`
						: `<code>${h(data.endpoint ?? config?.targets.find((target) => target.id === data.target)?.url ?? "目标已移除")}</code>
				<div class="chips">${pill(data.transport === "sse" ? "Legacy SSE" : "Streamable HTTP")}${pill(data.confirmed ? `已确认 · ${data.disabled?"停用":"启用"}` : data.disabled ? `待部署 · 停用 v${version}` : `待部署 · 启用 v${version}`, data.confirmed?"good":"warn")}</div>`
				}</div>
				<div class="actions">${button(data.origin === "builtin" ? "查看数据源" : `${data.tools?.length ?? 0} 项工具`, "mcp-detail", "small", id)}
				${button("编辑", "mcp-entry", "small", id)}${
					data.origin === "builtin"
						? button("移除引用", "mcp-delete", "small", id)
						: button(
								data.disabled ? "启用" : "停用",
								data.disabled ? "mcp-enable" : "mcp-disable",
								"small",
								id,
							) + button("删除", "mcp-delete", "small", id)
				}</div></article>`,
		)
		.join("");
	const groups = [...new Set(integrations.map(([, , group]) => group))];
	const directoryView = mode === "webhooks" || mode === "holmes";
	const directoryHeader = mode === "webhooks"
		? canWrite ? directoryButton("＋ 新增 Webhook", "new", "button") : ""
		: directoryButton("＋ 新增 Holmes 数据源", "open-catalog", "button");
	const directoryContext = mode === "webhooks"
		? '<a class="button secondary" href="#/diagnostics/webhook-alerts">查看告警统计</a>'
		: directoryButton("浏览接入目录", "open-catalog", "button secondary");
	const body = directoryView
		? `${datasourceHeader(directoryHeader)}<div class="panel resource-list-panel">
      ${datasourceTabs(mode, admin)}
      ${integrationDirectory(directoryRows, mode === "webhooks" ? "暂无 Webhook 来源。Zabbix 和 Alertmanager 可在监控与诊断中管理。" : "暂无 Holmes 数据源草稿。可从接入目录选择集成。", directoryContext)}
    </div>`
		: mode === "statistics"
				? `<section class="panel"><div class="filters int-filters">
       <label>来源<select data-int-filter="sourceId"></select></label><label>范围<select data-int-filter="scope"></select></label>
       <label>等级<select data-int-filter="severity">${options([["", "全部"], ...Object.entries(levels)])}</select></label>
       <label>状态<select data-int-filter="state">${options([
					["", "全部"],
					["firing", "未恢复"],
					["resolved", "已恢复"],
				])}</select></label>
       <label>时间<select data-int-filter="hours">${options([
					["24", "24 小时"],
					["1", "1 小时"],
					["168", "7 天"],
					["720", "30 天"],
				])}</select></label>
       <label>分组<select data-int-filter="group">${options([
					["severity", "等级"],
					["sourceName", "来源"],
					["service", "服务"],
					["state", "状态"],
				])}</select></label>
       <label>搜索<input type="search" data-int-filter="search" placeholder="标题或服务"></label></div>
       ${stats?.truncated ? '<p class="feedback">记录达到查询上限，当前统计仅覆盖返回的数据。</p>' : ""}<div data-int-stats></div></section>`
				: `<section class="hero"><div class="hero-head row"><span class="icon">⇄</span><div><h2>Holmes 工具接入</h2><small>客户端 · 实例级隔离</small></div></div><div class="inline-stats">${stat(builtin,"内置引用")}${stat(clients.length-builtin,"第三方连接")}${stat(pending.length,"待部署")}</div></section>
 <div class="workspace"><section class="panel"><div class="row between panel-head"><h2>客户端连接</h2><div class="tabs">${["全部","内置数据源","第三方 MCP","待部署"].map((t,i)=>`<button type="button" data-client-filter="${i}" aria-pressed="${!i}">${t}</button>`).join("")}</div></div>
 <div class="filters"><input type="search" data-client-search placeholder="搜索连接、范围或工具" aria-label="搜索连接"><select data-client-runtime aria-label="目标实例"><option value="">全部实例</option>${options([...new Set(clients.map(x=>x.data.runtime).filter((x):x is string=>!!x))].map(v=>[v,v]))}</select></div>
      ${configured || '<p class="empty">尚未保存连接。</p>'}
      <p class="empty" data-client-empty hidden>没有符合筛选条件的连接。</p><div data-list-pager="clients"></div></section>
 <aside class="stack"><section class="panel"><h2>待部署配置</h2>${pending.map(x=>`<button class="release" data-int-action="mcp-detail" data-id="${h(x.id)}"><b>${h(x.data.name)}</b><small>${h(x.data.runtime)} · v${x.version} · 查看配置</small></button>`).join("")||'<p class="side-note">没有待部署连接</p>'}</section><section class="panel"><h2>部署边界</h2><p class="side-note">内置数据源复用运行时配置。外部连接需应用到目标实例，并在详情中确认版本。确认仅记录人工操作，不表示运行时探测通过。</p><a href="#/ai">查看范围绑定</a></section></aside></div>`;
	const providerCatalog = mode === "holmes"
		? `<div class="ai-workspace"><details class="panel int-catalog"><summary>接入目录 · HolmesGPT 0.48.0</summary><div class="filters int-filters">
      <label>搜索<input type="search" data-int-query placeholder="产品或能力"></label><label>类别<select data-int-category>${options([["", "全部类别"], ...groups.map((x) => [x, x] as [string, string]), ["扩展", "扩展"]])}</select></label>
      <label>接入方式<select data-int-kind>${options([
				["", "全部"],
				["MCP", "MCP"],
				["取证", "取证"],
				["告警", "告警"],
				["扩展", "扩展"],
			])}</select></label></div>
      <p class="muted" data-int-count></p><div data-int-catalog></div></details></div>`
		: "";
	return {
		html: directoryView
			? `<section class="int-workspace resource-workspace" data-datasource-workspace>${body}${providerCatalog}<div class="ai-workspace">${aiDialogMarkup}</div></section>`
			: `<section class="portal-ai-page ai-workspace int-workspace">${header}${body}${aiDialogMarkup}</section>`,
		directoryRows,
		webhook: webhook?.items ?? [],
		config,
		stats,
		mode,
		canWrite,
		canTest,
	};
}
const scopeText = (s: Scope) =>
	[s.environmentId, s.businessId, s.clusterId, s.namespace]
		.filter(Boolean)
		.join(" / ");
const native = new Set([
	"Zabbix",
	"Prometheus",
	"VictoriaLogs",
	"Grafana Dashboards",
]);
const blocked = new Set([
	"Kubernetes Remediation (MCP)",
	"Bash",
	"Internet",
	"Connectivity Check",
]);
const extensions = [
	["自定义 HTTP", "api-toolsets/", "扩展"],
	["自定义数据库", "database-connectors/", "扩展"],
	["自定义工具集", "custom-toolsets/", "扩展"],
] as const;
const catalog = [...integrations, ...extensions];
const capability = (p: string, group: string) =>
	p === "Zabbix"
		? "告警 / 取证"
		: p.endsWith("(MCP)")
			? "MCP"
			: group === "扩展"
				? "扩展"
				: "取证";
const mappings = [
	["array", "事件数组路径"],
	["id", "告警 ID 路径"],
	["title", "标题路径"],
	["severity", "等级路径"],
	["status", "状态路径"],
	["service", "服务标签路径"],
	["startedAt", "首次发生时间路径"],
	["endedAt", "恢复时间路径"],
] as const;
const standard = {
	array: "alerts",
	id: "id",
	title: "title",
	severity: "severity",
	status: "status",
	service: "labels.service",
	startedAt: "startsAt",
	endedAt: "endsAt",
};
const alertmanager = {
	...standard,
	id: "fingerprint",
	title: "labels.alertname",
	severity: "labels.severity",
};

export function bindIntegration(
	root: HTMLElement,
	view: Awaited<ReturnType<typeof loadIntegration>>,
	reload: () => void,
) {
	const shell = root.querySelector<HTMLElement>(".int-workspace");
	const dialog = shell?.querySelector<HTMLDialogElement>("[data-ai-dialog]");
	if (!shell || !dialog) return;
	bindIntegrationDirectory(shell, view.directoryRows);
 if(view.mode==="mcp"){
 const rows=[...shell.querySelectorAll<HTMLElement>(".mcp-client-row")];
 const page=pageRows(shell,"clients",rows);
 const tabs=[...shell.querySelectorAll<HTMLButtonElement>("[data-client-filter]")];
 const query=shell.querySelector<HTMLInputElement>("[data-client-search]");
 const runtime=shell.querySelector<HTMLSelectElement>("[data-client-runtime]");
 let active=0;
 function filter(){
 const matched=rows.filter(r=>(!active||[true,r.dataset.origin==="builtin",r.dataset.origin==="external",r.dataset.pending==="true"][active])&&(!runtime?.value||runtime.value===r.dataset.runtime)&&[r.textContent,r.dataset.tools].join(" ").toLowerCase().includes(query?.value.trim().toLowerCase()||""));
 for(const [i,b] of tabs.entries()) b.ariaPressed=String(i===active);
 page(matched);shell?.querySelector("[data-client-empty]")?.toggleAttribute("hidden",!!matched.length||!rows.length)
 }
 for(const [i,b] of tabs.entries())b.onclick=()=>{active=i;filter()};
 query?.addEventListener("input",filter);runtime?.addEventListener("change",filter);filter();
 }
	const panel = shell.querySelector<HTMLElement>("[data-int-catalog]");
	const drawCatalog = () => {
		if (!panel) return;
		const val = (q: string) =>
			shell.querySelector<HTMLInputElement | HTMLSelectElement>(q)?.value ?? "";
		const query = val("[data-int-query]").toLowerCase().trim(),
			group = val("[data-int-category]"),
			kind = val("[data-int-kind]");
		const rows = catalog.filter(
			([name, , category]) =>
				(!group || group === category) &&
				(!kind || capability(name, category).includes(kind)) &&
				`${name} ${category} ${capability(name, category)}`
					.toLowerCase()
					.includes(query),
		);
		const count = shell.querySelector("[data-int-count]");
		if (count)
			count.textContent = `显示 ${rows.length} 项 · 55 项官方集成 + 3 个扩展入口`;
		panel.innerHTML =
			rows
				.map(
					([
						name,
						path,
						category,
					]) => `<article class="int-card"><div class="row between"><h3>${h(name)}</h3>${pill(capability(name, category))}</div><small>${category}</small>
      <div class="actions">${blocked.has(name) ? pill("部署侧管理", "warn") : button("配置", "provider", "small", name)}
      <a class="btn quiet small" href="${docs}${category === "扩展" ? "" : "builtin-toolsets/"}${path}" target="_blank" rel="noopener">官方文档 ↗</a></div></article>`,
				)
				.join("") || "<p>没有匹配的集成。</p>";
	};
	drawCatalog();
	for (const node of shell.querySelectorAll(
		"[data-int-query],[data-int-category],[data-int-kind]",
	))
		node.addEventListener("input", drawCatalog);
	if (view.stats) bindStatistics(shell, view.stats.items);
	shell.addEventListener("click", (event) => {
		if (!(event.target instanceof Element)) return;
		const el = event.target.closest<HTMLButtonElement>("[data-int-action]");
		if (!el) return;
		const { intAction, id = "" } = el.dataset;
		const source = view.webhook.find((s) => s.id === id);
		const entry = view.config?.items.find((item) => item.id === id);
		switch (intAction) {
			case "open-catalog": {
				const catalog = shell.querySelector<HTMLDetailsElement>(".int-catalog");
				if (catalog) {
					catalog.open = true;
					catalog.querySelector<HTMLInputElement>("[data-int-query]")?.focus();
				}
				break;
			}
			case "new":
				openWebhook(dialog, undefined, view.canWrite, view.canTest, reload);
				break;
			case "webhook":
				if (source)
					openWebhook(dialog, source, view.canWrite, view.canTest, reload);
				break;
			case "deliveries":
				if (source) openDeliveries(dialog, source);
				break;
			case "mcp-detail":
			case "mcp-enable":
			case "mcp-disable":
			case "mcp-delete":
				if (entry) openClientOperation(dialog, entry, intAction, reload);
				break;
			case "mcp":
			case "mcp-entry":
				if (!entry || entry.data.origin) {
					openRuntimeMCP(
						dialog,
						view.config?.runtimes ?? [],
						view.config?.targets ?? [],
						reload,
						entry,
					);
					break;
				}
				openMCP(
					dialog,
					view.config?.targets ?? [],
					reload,
					entry?.data.provider,
					entry,
				);
				break;
			case "provider":
				if (id.endsWith("(MCP)"))
					openMCP(dialog, view.config?.targets ?? [], reload, id);
				else openEvidence(dialog, id, reload);
				break;
			case "evidence-entry":
				if (entry) openEvidence(dialog, entry.data.provider, reload, entry);
				break;
			case "alert": {
				const item = view.stats?.items.find((a) => a.id === id);
				if (item) openWebhookAlert(dialog, item);
				break;
			}
		}
	});
}

function status(dialog: HTMLDialogElement, text: string, bad = false) {
	const el = dialog.querySelector<HTMLElement>("[role=status]");
	if (el) {
		el.textContent = text;
		el.dataset.tone = bad ? "bad" : "";
	}
}

async function run(
	dialog: HTMLDialogElement,
	trigger: HTMLButtonElement,
	task: () => Promise<void>,
) {
	if (trigger.disabled) return;
	trigger.disabled = true;
	status(dialog, "正在处理…");
	const view = dialog.firstElementChild;
	try {
		await task();
	} catch (err) {
		if (dialog.firstElementChild === view)
			status(dialog, err instanceof Error ? err.message : "操作失败。", true);
	} finally {
		trigger.disabled = false;
	}
}

function formOf(dialog: HTMLDialogElement) {
	return dialog.querySelector<HTMLFormElement>("form");
}
function readForm(form: HTMLFormElement) {
	const d = new FormData(form);
	return (key: string) => String(d.get(key) ?? "").trim();
}
function copy(input: HTMLInputElement | null, dialog: HTMLDialogElement) {
	if (!input) return;
	if (navigator.clipboard)
		void navigator.clipboard.writeText(input.value).then(
			() => status(dialog, "已复制。"),
			() => {
				input.select();
				status(dialog, "已选中文本，请手动复制。");
			},
		);
	else {
		input.select();
		status(dialog, "已选中文本，请手动复制。");
	}
}
function scopeFields(source?: Source) {
	const s = source?.config.scope;
	return `<fieldset class="group" ${s ? "disabled" : ""}><legend>告警归属</legend><div class="grid-2">
    <label>环境 ID<input name="environmentId" required value="${h(s?.environmentId)}" placeholder="例如 production"></label>
    <label>业务 ID<input name="businessId" required value="${h(s?.businessId)}"></label>
    <label>集群 ID<input name="clusterId" value="${h(s?.clusterId)}"></label>
    <label>命名空间<input name="namespace" value="${h(s?.namespace)}"></label>
  </div></fieldset>`;
}
function openWebhook(
	dialog: HTMLDialogElement,
	source: Source | undefined,
	write: boolean,
	test: boolean,
	reload: () => void,
	saved?: Pick<Receipt, "token" | "testToken">,
) {
	const d = source?.config;
	const cards = source
		? `<section class="group"><div class="row between"><strong>接收地址</strong><small>测试凭据截至 ${utc(source.testUntil)}</small></div>
    <label>生产地址<input readonly id="int-prod" value="${h(new URL(source.path, location.origin))}"></label>
    <label>测试地址<input readonly id="int-test" value="${h(new URL(source.testPath, location.origin))}"></label>
    <div class="actions">${button("复制生产地址", "copy-prod")}${button("复制测试地址", "copy-test")}</div>
    <div data-int-token>${tokenView(saved)}</div>
    ${
			write
				? `<div class="actions">${button("签发测试凭据", "rotate-test")}${button("轮换生产凭据", "rotate-token")}${button("查询测试结果", "test-status")}
      ${button("启用已测试版本", "enable", "primary small")}${source.enabled ? button("暂停接收", "pause") : ""}</div>`
				: ""
		}</section>`
		: "";
	aiDialog(
		dialog,
		source ? "配置 Webhook" : "新增 Webhook",
		`<form class="ai-form"><div class="dialog-body">
    <label>名称<input name="name" value="${h(d?.name)}" required maxlength="60" ${write ? "" : "disabled"}></label>
    ${scopeFields(source)}
    <fieldset class="group" ${write ? "" : "disabled"}><legend>映射与过滤</legend>
      <label>负载模板<select name="template"><option value="">自定义配置</option><option value="json">通用 JSON</option><option value="am">Alertmanager</option></select></label>
      <div class="grid-2">${mappings.map(([k, label]) => `<label>${label}<input name="map-${k}" value="${h(d?.mapping[k] ?? standard[k])}" maxlength="128"${["array", "service", "endedAt"].includes(k) ? "" : " required"}></label>`).join("")}
      <label>保留等级<select name="minSeverity">${options([
				["", "全部"],
				["critical", "仅严重"],
				["warning", "严重与警告"],
			])}</select></label>
      <label>保留服务<input name="service" value="${h(d?.service)}" maxlength="128"></label></div>
    </fieldset>${cards}
    ${source && test ? `<label>JSON 样本<textarea data-int-payload rows="6"></textarea></label><div class="actions">${button("校验已保存的映射", "preview")}</div><pre data-int-preview class="preview" hidden></pre>` : ""}
    ${feedback}</div>${write ? footer("保存草稿") : ""}</form>`,
	);
	const f = formOf(dialog);
	if (!f) return;
	const severity = f.querySelector<HTMLSelectElement>('[name="minSeverity"]');
	if (severity) severity.value = d?.minSeverity ?? "";
	const template = f.querySelector<HTMLSelectElement>('[name="template"]');
	template?.addEventListener("change", () => {
		if (!template.value) return;
		const values = template.value === "am" ? alertmanager : standard;
		for (const [k, v] of Object.entries(values)) {
			const inp = f.querySelector<HTMLInputElement>(`[name="map-${k}"]`);
			if (inp) inp.value = v;
		}
	});
	if (!source) {
		void apiClient.listZabbixScopes().then(
			({ environments }) => {
				if (!f.isConnected || !dialog.open || !environments.length) return;
				const envInput = f.querySelector<HTMLInputElement>(
					'[name="environmentId"]',
				);
				const businessInput = f.querySelector<HTMLInputElement>(
					'[name="businessId"]',
				);
				if (
					!envInput ||
					!businessInput ||
					envInput.value ||
					businessInput.value
				)
					return;
				const env = document.createElement("select");
				const business = document.createElement("select");
				env.name = "environmentId";
				business.name = "businessId";
				env.required = business.required = true;
				env.append(
					new Option("请选择环境", ""),
					...environments.map((item) => new Option(item.name, item.id)),
				);
				const updateBusinesses = () => {
					const eligible =
						environments.find((item) => item.id === env.value)?.businesses ??
						[];
					business.replaceChildren(
						new Option("请选择业务", ""),
						...eligible.map((item) => new Option(item.name, item.id)),
					);
				};
				updateBusinesses();
				env.addEventListener("change", updateBusinesses);
				envInput.replaceWith(env);
				businessInput.replaceWith(business);
			},
			() => {
				/* The validated ID inputs remain available when the catalogue cannot be read. */
			},
		);
	}
	if (source) {
		dialog.addEventListener(
			"close",
			() => {
				f.querySelector("[data-int-token]")?.replaceChildren();
				saved = undefined;
			},
			{ once: true },
		);
	}
	f.addEventListener("submit", (event) => {
		event.preventDefault();
		const trigger = f.querySelector<HTMLButtonElement>('button[type="submit"]');
		if (!trigger || !f.reportValidity()) return;
		const field = readForm(f);
		const config = {
			name: field("name"),
			scope: d?.scope ?? {
				environmentId: field("environmentId"),
				businessId: field("businessId"),
				clusterId: field("clusterId"),
				namespace: field("namespace"),
			},
			mapping: Object.fromEntries(
				mappings.map(([k]) => [k, field(`map-${k}`)]),
			),
			minSeverity: field("minSeverity"),
			service: field("service"),
		};
		void run(dialog, trigger, async () => {
			if (source) {
				await request(`${api}/${source.id}`, "PUT", config, source.revision);
				dialog.close();
				reload();
				return;
			}
			const receipt = await request<Receipt>(api, "POST", config);
			if (!f.isConnected || !dialog.open) return;
			openWebhook(
				dialog,
				{ ...receipt, config, testRevision: 0, enabled: false },
				write,
				test,
				reload,
				receipt,
			);
			status(dialog, "草稿已保存。请把测试地址和测试凭据配置到发送端。");
			dialog.addEventListener("close", reload, { once: true });
		});
	});
	f.addEventListener("click", (event) => {
		if (!(event.target instanceof Element) || !source) return;
		const trigger =
			event.target.closest<HTMLButtonElement>("[data-int-action]");
		const action = trigger?.dataset.intAction;
		if (!trigger || !action) return;
		if (action.startsWith("copy-")) {
			copy(
				f.querySelector<HTMLInputElement>(`#int-${action.slice(5)}`),
				dialog,
			);
			return;
		}
		void run(dialog, trigger, async () => {
			if (action === "preview") {
				const payload =
					f.querySelector<HTMLTextAreaElement>("[data-int-payload]")?.value ??
					"";
				let parsed: unknown;
				try {
					parsed = JSON.parse(payload);
				} catch {
					throw new Error("请输入有效 JSON 样本。");
				}
				const result = await request<Delivery>(
					`${api}/${source.id}/preview`,
					"POST",
					parsed,
				);
				const pre = f.querySelector<HTMLElement>("[data-int-preview]");
				if (pre) {
					pre.hidden = false;
					pre.textContent = JSON.stringify(result.items ?? [], null, 2);
				}
				status(
					dialog,
					`样本映射通过 · 入选 ${result.accepted} 条 · 过滤 ${result.filtered} 条`,
				);
			} else if (action === "test-status") {
				const result = await request<{ testRevision: number }>(
					`${api}/${source.id}/deliveries`,
				);
				status(
					dialog,
					result.testRevision === source.revision
						? "当前草稿已收到通过校验的真实测试投递。"
						: "尚未收到当前草稿的有效测试投递。",
				);
			} else {
				const result = await request<Receipt>(
					`${api}/${source.id}/${action}`,
					"POST",
					undefined,
					source.revision,
				);
				if (result.token || result.testToken) {
					saved = {
						...saved,
						...(result.token
							? { token: result.token }
							: { testToken: result.testToken }),
					};
					const el = f.querySelector("[data-int-token]");
					if (el) el.innerHTML = tokenView(saved);
					status(dialog, "已签发新凭据，请在发送端更新。");
				} else {
					dialog.close();
					reload();
				}
			}
		});
	});
}

function tokenView(value?: Pick<Receipt, "token" | "testToken">) {
	return (
		[
			["生产凭据", value?.token],
			["测试凭据", value?.testToken],
		]
			.filter(([, v]) => v)
			.map(
				([name, v]) => `<label>${name}<input readonly value="${h(v)}"></label>`,
			)
			.join("") +
		"<small>在发送端使用 Authorization: Bearer 凭据。离开页面前请保存新签发的值。</small>"
	);
}
function openDeliveries(dialog: HTMLDialogElement, source: Source) {
	aiDialog(
		dialog,
		`${source.config.name} · 投递记录`,
		'<div class="dialog-body"><p role="status">正在读取投递…</p><div data-int-deliveries></div></div>',
	);
	const target = dialog.querySelector("[data-int-deliveries]");
	void request<{
		items: { receivedAt: string; test: boolean; result: Delivery }[];
	}>(`${api}/${source.id}/deliveries`).then(
		({ items }) => {
			if (!target?.isConnected || !dialog.open) return;
			status(dialog, items.length ? "" : "暂无投递。");
			target.innerHTML = items
				.map(
					(x) =>
						`<p class="binding-note">${utc(x.receivedAt)} · ${x.test ? "测试" : "生产"} · ${x.result.invalid ? "解析失败" : `入选 ${x.result.accepted} · 过滤 ${x.result.filtered} · 重复 ${x.result.duplicate}`}</p>`,
				)
				.join("");
		},
		(err) => {
			if (target?.isConnected) status(dialog, err.message, true);
		},
	);
}

function openEvidence(
	dialog: HTMLDialogElement,
	provider: string,
	reload: () => void,
	entry?: Entry,
) {
	const info = entry?.data;
	aiDialog(
		dialog,
		`配置 ${provider}`,
		`<form class="ai-form"><div class="dialog-body">
    ${native.has(provider) ? `<p class="binding-note">该产品也可使用现有数据源连接器。<a href="${datasourcesPath}" data-ai-dismiss>打开原有数据源管理</a></p>` : ""}
    <label>连接名称<input name="name" required value="${h(info?.name ?? provider)}"></label>
    <div class="grid-2"><label>环境 ID<input name="environmentId" required value="${h(info?.environmentId)}"></label>
    <label>业务 ID<input name="businessId" required value="${h(info?.businessId)}"></label></div>
    <label>地址或部署连接引用<input name="endpoint" required placeholder="服务端点或部署侧连接引用" value="${h(info?.endpoint)}"></label>
    <label>凭据引用<input name="credentialRef" placeholder="secret://ops/reader" value="${h(info?.credentialRef)}"></label>
    <p class="binding-note">保存后显示为草稿。连接参数按供应商文档校验，部署侧启用后才能用于调查。</p>${feedback}</div>${footer("保存草稿")}</form>`,
	);
	const f = formOf(dialog);
	f?.addEventListener("submit", (event) => {
		event.preventDefault();
		const trigger = f.querySelector<HTMLButtonElement>('button[type="submit"]');
		if (!trigger || !f.reportValidity()) return;
		const data = Object.fromEntries(new FormData(f));
		void run(dialog, trigger, async () => {
			await request(`${ai}?action=save-evidence`, "POST", {
				...data,
				provider,
				id: entry?.id,
				version: entry?.version,
			});
			dialog.close();
			reload();
		});
	});
}

function openClientOperation(
	dialog: HTMLDialogElement,
	entry: Entry,
	mode: string,
	reload: () => void,
) {
	const input = { id: entry.id, version: entry.version };
	const data = entry.data;
	if (data.origin === "builtin") {
		const details = scopeDetails([
			["数据源", data.name],
			["运行时", data.runtime],
			["范围", mcpRanges(data)],
		]);
		if (mode === "mcp-detail") {
			aiDialog(
				dialog,
				"Holmes 内置数据源",
				`<div class="dialog-body">${details}<p>引用目标实例现有的数据源配置。</p></div>`,
			);
			return;
		}
		if (mode === "mcp-delete") {
			aiDialog(
				dialog,
				"移除数据源引用",
				`<div class="dialog-body">${details}${feedback}</div>
				${dialogFooter('<button type="button" class="btn primary" data-client-remove>确认移除</button>')}`,
			);
			const confirm = dialog.querySelector<HTMLButtonElement>(
				"[data-client-remove]",
			);
			const result = dialog.querySelector('[role="status"]');
			if (confirm && result)
				confirm.onclick = () =>
					void showResult(confirm, result, async () => {
						await request(`${ai}?action=remove-builtin`, "POST", input);
						dialog.close();
						reload();
					});
		}
		return;
	}
	const operation =
		mode === "mcp-enable"
			? "enable-mcp"
			: mode === "mcp-disable"
				? "disable-mcp"
				: "delete-mcp";
	const write = (action: string, applied = false) =>
		request<{ config: unknown; tools?: string[] }>(
			`${ai}?action=${action}`,
			"POST",
			{ ...input, applied },
		);
	const scope = scopeDetails([
		["连接", data.name],
		["运行时", data.runtime ?? ""],
		["范围", mcpRanges(data)],
	]);
	if (mode === "mcp-detail") {
		aiDialog(
			dialog,
			"客户端连接详情",
			`<div class="dialog-body">${scope}
			<p>授权工具：${h(data.tools?.join("、") || "无")}</p>
			<div class="actions"><button type="button" class="btn" data-client-test>测试工具发现</button><button type="button" class="btn" data-client-export>查看部署配置</button></div>
			<label data-client-config hidden>Holmes 配置<textarea rows="10" readonly></textarea></label>
 <div data-deployed hidden><label class="check"><input type="checkbox" data-ack>已在目标 Holmes 应用此版本配置</label><button type="button" class="btn primary" data-confirm-deployment>确认已部署</button></div><p role="status" class="feedback"></p></div>`,
		);
		const status = dialog.querySelector('[role="status"]');
		const test = dialog.querySelector<HTMLButtonElement>("[data-client-test]");
		const exportButton = dialog.querySelector<HTMLButtonElement>(
			"[data-client-export]",
		);
		const label = dialog.querySelector<HTMLElement>("[data-client-config]");
 const ack=dialog.querySelector<HTMLButtonElement>("[data-confirm-deployment]");
 if(ack&&status)ack.onclick=()=>void showResult(ack,status,async()=>{
 if(!dialog.querySelector<HTMLInputElement>("[data-ack]")?.checked)throw new Error("请先确认目标已应用配置");
 await write("confirm-mcp",true);dialog.close();reload();
 });
		const textarea = label?.querySelector("textarea");
		if (test && status)
			test.onclick = () =>
				void showResult(test, status, async () => {
					const result = await write("test-mcp");
					status.textContent = `握手通过 · ${result.tools?.length ?? 0} 项授权工具可用。`;
				});
		if (exportButton && status && label && textarea)
			exportButton.onclick = () =>
				void showResult(exportButton, status, async () => {
					const result = await write("read-mcp");
					textarea.value = JSON.stringify(result.config, null, 2);
					label.hidden = false;
					status.textContent = "部署配置已生成。";if(!data.confirmed)dialog.querySelector("[data-deployed]")?.removeAttribute("hidden");
				});
		return;
	}
	const deleting = operation === "delete-mcp";
	const title = deleting
		? "删除客户端连接"
		: operation === "enable-mcp"
			? "启用客户端连接"
			: "停用客户端连接";
	const instructions = deleting
		? data.disabled
			? '<label class="check"><input type="checkbox" data-client-applied>已在目标 Holmes 应用停用配置</label>'
			: "<p>请先生成并部署停用配置，再删除记录。</p>"
		: "<p>系统将生成新的部署配置。目标 Holmes 应用后，工具调用状态才会改变。</p>";
	aiDialog(
		dialog,
		title,
		`<div class="dialog-body">${scope}${instructions}<p role="status" class="feedback"></p></div>${dialogFooter(deleting && !data.disabled ? "" : `<button type="button" class="btn primary" data-client-confirm>确认${title.slice(0, 2)}</button>`)}`,
	);
	const button = dialog.querySelector<HTMLButtonElement>(
		"[data-client-confirm]",
	);
	const status = dialog.querySelector('[role="status"]');
	const applied = dialog.querySelector<HTMLInputElement>(
		"[data-client-applied]",
	);
	if (!button || !status) return;
	if (applied) {
		button.disabled = true;
		applied.onchange = () => {
			button.disabled = !applied.checked;
		};
	}
	button.onclick = () =>
		void showResult(button, status, async () => {
			const result = await write(operation, applied?.checked);
			if (deleting) {
				dialog.close();
				reload();
				return;
			}
			aiDialog(
				dialog,
				"待部署 · MCP 配置",
				`<div class="dialog-body"><p>应用到 ${h(data.runtime)} 实例。</p>
			<label>配置文档<textarea rows="12" readonly>${h(JSON.stringify(result.config, null, 2))}</textarea></label></div>`,
			);
			dialog.addEventListener("close", reload, { once: true });
		});
}

function openRuntimeMCP(
	dialog: HTMLDialogElement,
	runtimes: MCPRuntime[],
	targets: Target[],
	reload: () => void,
	entry?: Entry,
) {
	const existing = entry?.data;
	aiDialog(
		dialog,
		entry ? "编辑客户端连接" : "新增客户端连接",
		`<form class="ai-form"><div class="dialog-body">
		<fieldset class="group"><legend>数据源类型</legend>
			<label class="check"><input type="radio" name="origin" value="builtin" ${existing?.origin !== "external" ? "checked" : "disabled"}>Holmes 内置数据源</label>
			<label class="check"><input type="radio" name="origin" value="external" ${existing?.origin === "external" ? "checked" : existing ? "disabled" : ""}>第三方 MCP Server</label>
		</fieldset>
		<label>目标 Holmes<select name="runtime" required ${existing ? "disabled" : ""}>${options([["", "选择目标 Holmes"], ...runtimes.map((item) => [item.id, item.id] as [string, string])])}</select></label>
		<fieldset class="group"><legend>适用范围</legend><div data-mcp-ranges class="stack"></div><small data-mcp-range-count></small></fieldset>
		<fieldset class="group" data-mcp-builtin><legend>Holmes 内置数据源</legend>
			<label>已就绪的数据源<select name="builtin" required ${existing?.origin === "builtin" ? "disabled" : ""}></select></label>
			<small>使用目标实例已登记的数据源和现有配置。</small>
		</fieldset>
		<fieldset class="group" data-mcp-external hidden><legend>第三方连接参数</legend>
			<label>连接名称<input name="name" required maxlength="160" value="${h(existing?.name)}"></label>
			<label>MCP 服务地址<input name="endpoint" type="url" required maxlength="512" placeholder="https://mcp.example.com/mcp" value="${h(existing?.endpoint)}"></label>
			<div class="grid-2">
				<label>传输方式<select name="transport">${options(
					[
						["streamable-http", "Streamable HTTP"],
						["sse", "Legacy SSE"],
					],
					existing?.transport ?? "streamable-http",
				)}</select></label>
				<label>认证方式<select name="auth">${options(
					[
						["none", "无需认证"],
						["bearer", "Bearer · 凭据引用"],
					],
					existing?.tokenEnv ? "bearer" : "none",
				)}</select></label>
			</div>
			<label data-client-token hidden>凭据环境变量<input name="tokenEnv" placeholder="HOLMES_MCP_TOKEN_OPS" value="${h(existing?.tokenEnv)}" pattern="HOLMES_MCP_TOKEN_[A-Z0-9_]{1,64}"></label>
			<p class="binding-note">出站来源和工具须经部署批准。生成配置时，所选范围须与实例隔离范围一致。</p>
			<div class="actions">${button("测试并发现工具", "runtime-discover")}</div>
			<fieldset data-mcp-tools class="group" hidden><legend>授权只读工具</legend><div data-mcp-tool-list class="stack"></div></fieldset>
		</fieldset>
		${!entry && targets.length ? `<details><summary>从已登记目标连接</summary><div class="actions">${button("使用部署侧目标", "runtime-preset", "small")}</div></details>` : ""}
		${feedback}</div>${footer("选用数据源")}</form>`,
	);
	const form = formOf(dialog);
	if (!form) return;
	const runtimeField =
		form.querySelector<HTMLSelectElement>('[name="runtime"]');
	const sourceField = form.querySelector<HTMLSelectElement>('[name="builtin"]');
	const authField = form.querySelector<HTMLSelectElement>('[name="auth"]');
	const ranges = form.querySelector<HTMLElement>("[data-mcp-ranges]");
	const count = form.querySelector<HTMLElement>("[data-mcp-range-count]");
	const native = form.querySelector<HTMLFieldSetElement>("[data-mcp-builtin]");
	const external = form.querySelector<HTMLFieldSetElement>(
		"[data-mcp-external]",
	);
	const tokenLabel = form.querySelector<HTMLElement>("[data-client-token]");
	const tokenField = tokenLabel?.querySelector("input");
	const discover = form.querySelector<HTMLButtonElement>(
		'[data-int-action="runtime-discover"]',
	);
	const tools = form.querySelector<HTMLFieldSetElement>("[data-mcp-tools]");
	const toolList = form.querySelector<HTMLElement>("[data-mcp-tool-list]");
	const submit = form.querySelector<HTMLButtonElement>('[type="submit"]');
	if (
		!runtimeField ||
		!sourceField ||
		!authField ||
		!ranges ||
		!count ||
		!native ||
		!external ||
		!tokenLabel ||
		!tokenField ||
		!discover ||
		!tools ||
		!toolList ||
		!submit
	)
		return;

	runtimeField.value =
		existing?.runtime ?? (runtimes.length === 1 ? (runtimes[0]?.id ?? "") : "");
	const selectedRuntime = () =>
		runtimes.find((item) => item.id === runtimeField.value);
	const origin = () =>
		form.querySelector<HTMLInputElement>('[name="origin"]:checked')?.value;
	const scopeIndexes = () => new FormData(form).getAll("scopes").map(Number);
	const scopes = () => {
		const selected = scopeIndexes();
		return (selectedRuntime()?.scopes ?? []).filter((_, index) =>
			selected.includes(index),
		);
	};
	let revision = 0;
	let discovered = false;

	const refreshDirectory = (retain: MCPRange[] = []) => {
		const runtime = selectedRuntime();
		ranges.innerHTML = !runtime
			? '<p class="muted">请先选择已登记的 Holmes 实例。</p>'
			: runtime.scopes
					.map(
						(scope, index) =>
							`<label class="check"><input type="checkbox" name="scopes" value="${index}" ${retain.some((item) => mcpRangeLabel(item) === mcpRangeLabel(scope)) ? "checked" : ""}>${h(mcpRangeLabel(scope))}</label>`,
					)
					.join("");
		sourceField.innerHTML = options([
			["", "选择已就绪的数据源"],
			...(runtime?.builtin ?? []).map(
				(item) => [item.id, item.name] as [string, string],
			),
		]);
		sourceField.value = existing?.builtin ?? "";
	};

	const update = () => {
		const builtIn = origin() !== "external";
		native.hidden = native.disabled = !builtIn;
		external.hidden = external.disabled = builtIn;
		const bearer = !builtIn && authField.value === "bearer";
		tokenLabel.hidden = !bearer;
		tokenField.required = bearer;
		tokenField.disabled = !bearer;
		const total = scopes().length;
		const runtime = selectedRuntime();
		count.textContent = total ? `已选 ${total} 个范围` : "至少选择一个范围";
		discover.disabled = total === 0;
		submit.textContent = builtIn ? "选用数据源" : "生成待部署配置";
		submit.disabled =
			total === 0 ||
			(builtIn
				? !sourceField.value
				: !discovered ||
					!toolList.querySelector(":checked") ||
					total !== runtime?.scopes.length);
	};

	const reset = () => {
		revision++;
		discovered = false;
		tools.hidden = true;
		toolList.replaceChildren();
		status(dialog, "");
		update();
	};

	const fields = () => {
		const data = new FormData(form);
		return {
			origin: origin(),
			runtime: runtimeField.value,
			scopes: scopes(),
			builtin: sourceField.value,
			name: data.get("name") ?? "",
			endpoint: data.get("endpoint") ?? "",
			transport: data.get("transport") ?? "",
			tokenEnv: data.get("tokenEnv") ?? "",
			tools: data.getAll("tools"),
			id: entry?.id,
			version: entry?.version,
		};
	};

	refreshDirectory(existing?.scopes ?? []);
	update();
	form.addEventListener("input", (event) => {
		if (
			!(
				event.target instanceof HTMLInputElement ||
				event.target instanceof HTMLSelectElement
			)
		)
			return;
		const name = event.target.name;
		if (name === "runtime") refreshDirectory();
		if (
			[
				"origin",
				"runtime",
				"scopes",
				"endpoint",
				"transport",
				"auth",
				"tokenEnv",
			].includes(name)
		)
			reset();
		else update();
	});
	form
		.querySelector<HTMLButtonElement>('[data-int-action="runtime-preset"]')
		?.addEventListener("click", () => openMCP(dialog, targets, reload));
	discover.onclick = () => {
		if (!form.reportValidity()) return;
		const current = ++revision;
		const data = fields();
		void run(dialog, discover, async () => {
			const response = await request<{ tools: string[] }>(
				`${ai}?action=discover-custom`,
				"POST",
				data,
			).catch((error) => {
				if (form.isConnected && dialog.open && revision === current)
					throw error;
				return undefined;
			});
			if (
				!response ||
				!form.isConnected ||
				!dialog.open ||
				revision !== current
			)
				return;
			discovered = true;
			toolList.innerHTML = response.tools
				.map(
					(tool) =>
						`<label class="check"><input type="checkbox" name="tools" value="${h(tool)}" ${existing?.tools?.includes(tool) ? "checked" : ""}>${h(tool)}</label>`,
				)
				.join("");
			tools.hidden = !response.tools.length;
			update();
			status(
				dialog,
				data.scopes.length !== selectedRuntime()?.scopes.length
					? "发现完成。生成配置前请选择实例登记的全部范围。"
					: `发现 ${response.tools.length} 项经部署批准的只读工具。`,
			);
		});
	};
	form.onsubmit = (event) => {
		event.preventDefault();
		if (submit.disabled || !form.reportValidity()) return;
		const data = fields();
		void run(dialog, submit, async () => {
			const result = await request<{ config?: unknown }>(
				`${ai}?action=${data.origin === "builtin" ? "save-builtin" : "stage-custom"}`,
				"POST",
				data,
			);
			if (!form.isConnected || !dialog.open) {
				reload();
				return;
			}
			if (!result.config) {
				dialog.close();
				reload();
				return;
			}
			aiDialog(
				dialog,
				"待部署 · MCP 配置",
				`<div class="dialog-body">${scopeDetails([
					["目标实例", data.runtime],
					["适用范围", data.scopes.map(mcpRangeLabel).join("、")],
				])}
				<label>配置文档<textarea rows="12" readonly>${h(JSON.stringify(result.config, null, 2))}</textarea></label></div>`,
			);
			dialog.addEventListener("close", reload, { once: true });
		});
	};
}

function openMCP(
	dialog: HTMLDialogElement,
	targets: Target[],
	reload: () => void,
	provider = "自定义 MCP",
	entry?: Entry,
) {
	aiDialog(
		dialog,
		`配置 ${provider}`,
		`<form class="ai-form"><div class="dialog-body">
    <label>连接名称<input name="name" required value="${h(entry?.data.name ?? (provider === "自定义 MCP" ? "" : provider))}"></label>
    <label>部署侧目标<select name="target" required>${options([["", "选择已登记目标"], ...targets.map((t) => [t.id, `${t.id} · ${t.runtime}`] as [string, string])])}</select></label>
    <div data-int-target></div><div class="actions">${button("测试并发现工具", "discover")}</div><fieldset data-int-tools class="group" hidden><legend>授权只读工具</legend></fieldset>
    <p class="binding-note">传输使用 Streamable HTTP。工具名单由部署侧控制，连接凭据由平台管理。</p>${feedback}</div>${footer("生成待部署配置")}</form>`,
	);
	const f = formOf(dialog);
	const target = f?.querySelector<HTMLSelectElement>('[name="target"]');
	const tools = f?.querySelector<HTMLFieldSetElement>("[data-int-tools]");
	const submit = f?.querySelector<HTMLButtonElement>('button[type="submit"]');
	const discover = f?.querySelector<HTMLButtonElement>(
		'[data-int-action="discover"]',
	);
	const summary = f?.querySelector("[data-int-target]");
	if (!f || !target || !tools || !submit || !discover || !summary) return;
	target.value = entry?.data.target ?? "";
	let discoveryVersion = 0;
	const reset = () => {
		discoveryVersion++;
		submit.disabled = true;
		tools.hidden = true;
		tools.querySelectorAll("label").forEach((el) => {
			el.remove();
		});
		const t = targets.find((x) => x.id === target.value);
		summary.innerHTML = t
			? scopeDetails([
					["端点", t.url],
					["适用范围", `${t.environmentId} / ${t.businessId}`],
				])
			: "";
		discover.disabled = !target.value;
	};
	reset();
	if (!targets.length) status(dialog, "尚未登记可测试的 MCP 目标。");
	target.addEventListener("change", () => {
		reset();
		status(dialog, "");
	});
	tools.addEventListener("change", () => {
		submit.disabled = !tools.querySelector(":checked");
	});
	discover.addEventListener("click", () => {
		const revision = discoveryVersion;
		void run(dialog, discover, async () => {
			const result = await request<{ tools: string[] }>(
				`${ai}?action=discover`,
				"POST",
				{ target: target.value },
			);
			if (!f.isConnected || !dialog.open || revision !== discoveryVersion)
				return;
			tools.querySelectorAll("label").forEach((el) => {
				el.remove();
			});
			tools.insertAdjacentHTML(
				"beforeend",
				result.tools
					.map(
						(name) =>
							`<label class="check"><input type="checkbox" name="tools" value="${h(name)}" ${entry?.data.tools?.includes(name) ? "checked" : ""}>${h(name)} ${pill("只读")}</label>`,
					)
					.join(""),
			);
			tools.hidden = !result.tools.length;
			submit.disabled = !tools.querySelector(":checked");
			status(
				dialog,
				result.tools.length
					? `发现 ${result.tools.length} 项部署侧批准的只读工具。`
					: "未发现可授权的只读工具。",
			);
		});
	});
	f.addEventListener("submit", (event) => {
		event.preventDefault();
		if (!f.reportValidity() || submit.disabled) return;
		const data = new FormData(f);
		void run(dialog, submit, async () => {
			const result = await request<{ entry: Entry; config: unknown }>(
				`${ai}?action=stage-mcp`,
				"POST",
				{
					name: data.get("name"),
					target: data.get("target"),
					tools: data.getAll("tools"),
					provider,
					id: entry?.id,
					version: entry?.version,
				},
			);
			if (!f.isConnected || !dialog.open) return;
			aiDialog(
				dialog,
				"待部署 · MCP 配置",
				`<div class="dialog-body"><p class="binding-note">将此配置应用至 ${h(result.entry.data.runtime)} 对应的隔离 Holmes 实例，再验证工具是否已加载。</p>
      <label>配置文档<textarea rows="12" readonly>${h(JSON.stringify(result.config, null, 2))}</textarea></label></div>`,
			);
			dialog.addEventListener("close", reload, { once: true });
		});
	});
}

export function openWebhookAlert(
	dialog: HTMLDialogElement,
	item: WebhookAlert,
) {
	aiDialog(
		dialog,
		item.title,
		`<div class="dialog-body"><div class="chips">${pill(levels[item.severity])}${pill(item.state === "firing" ? "未恢复" : "已恢复")}</div>
  ${scopeDetails([
		["来源", item.sourceName],
		["范围", scopeText(item.scope)],
		["服务", item.service],
		["告警 ID", item.externalId],
		["首次发生 · UTC+8", utc(item.startedAt)],
		["状态时间 · UTC+8", utc(item.updatedAt)],
	])}</div>`,
	);
}
function bindStatistics(root: HTMLElement, items: WebhookAlert[]) {
	const host = root.querySelector<HTMLElement>("[data-int-stats]");
	if (!host) return;
	const fields = [
		...root.querySelectorAll<HTMLInputElement | HTMLSelectElement>(
			"[data-int-filter]",
		),
	];
	const source = fields.find((x) => x.dataset.intFilter === "sourceId");
	const scope = fields.find((x) => x.dataset.intFilter === "scope");
	if (source)
		source.innerHTML = options([
			["", "全部来源"],
			...new Map(items.map((x) => [x.sourceId, x.sourceName])),
		]);
	if (scope)
		scope.innerHTML = options([
			["", "全部范围"],
			...[...new Set(items.map((a) => scopeText(a.scope)))].map(
				(x) => [x, x] as [string, string],
			),
		]);
	const draw = () => {
		const values = Object.fromEntries(
			fields.map((k) => [k.dataset.intFilter, k.value]),
		);
		const rows = items.filter(
			(a) =>
				(!values.sourceId || values.sourceId === a.sourceId) &&
				(!values.scope || values.scope === scopeText(a.scope)) &&
				(!values.state || values.state === a.state) &&
				(!values.severity || values.severity === a.severity) &&
				Date.parse(a.startedAt) >=
					Date.now() - Number(values.hours) * 3600000 &&
				`${a.title} ${a.service}`
					.toLowerCase()
					.includes((values.search ?? "").trim().toLowerCase()),
		);
		const counts = new Map<string, number>();
		for (const row of rows) {
			const key =
				values.group === "state"
					? row.state === "firing"
						? "未恢复"
						: "已恢复"
					: values.group === "service"
						? row.service || "未标记"
						: values.group === "sourceName"
							? row.sourceName
							: levels[row.severity];
			counts.set(key, (counts.get(key) ?? 0) + 1);
		}
		host.innerHTML =
			`<div class="inline-stats">${stat(rows.length, "窗口内告警")}${stat(rows.filter((a) => a.state === "firing").length, "未恢复")}${stat(rows.filter((a) => a.state === "resolved").length, "已恢复")}</div>
      <div class="chips">${[...counts]
				.sort((a, b) => b[1] - a[1])
				.map(([key, value]) => pill(`${key} · ${value}`))
				.join("")}</div>` +
			rows
				.slice(0, 100)
				.map(
					(a) =>
						`<article class="item"><span class="icon">!</span><div><h3>${h(a.title)}</h3><small>${h(a.sourceName)} · ${h(a.service)} · ${utc(a.startedAt)}</small><div class="chips">${pill(levels[a.severity])}${pill(a.state === "firing" ? "未恢复" : "已恢复")}</div></div><div class="actions">${button("查看详情", "alert", "small", a.id)}</div></article>`,
				)
				.join("") +
			(rows.length > 100
				? '<p class="muted">显示前 100 条，请用筛选缩小范围。</p>'
				: !rows.length
					? '<p class="empty">当前筛选条件下没有告警。</p>'
					: "");
	};
	for (const field of fields) field.addEventListener("input", draw);
	draw();
}
