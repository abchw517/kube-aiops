import type {
	IntegrationStatus,
	ListDeliveriesParams,
} from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
export const deliveryPath = "#/admin/deliveries";
export const integrationPaths = {
	"#/resources/tools": "resource.tools",
	"#/resources/storage": "resource.storage",
	"#/ai/cli": "ai.cli",
	"#/ai/bot": "ai.bot",
	"#/admin/notification-channels": "system.channels",
	"#/admin/health": "system.health",
} as const;
export type IntegrationPath = keyof typeof integrationPaths;
export function isIntegrationPath(path: string): path is IntegrationPath {
	return Object.hasOwn(integrationPaths, path);
}
export const channels: Record<string, string> = {
	local: "站内",
	wecom: "企业微信",
	dingtalk: "钉钉",
	email: "邮件",
	sms: "短信",
	voice: "电话",
};
export const states: Record<string, string> = {
	local: "站内通知",
	pending: "待投递",
	delegated: "等待共享队列",
	sending: "投递中",
	accepted: "供应商已受理",
	failed: "失败或结果未知",
	blocked: "范围或通道失效",
};
export const phases: Record<string, string> = {
	created: "故障已登记",
	rca_completed: "RCA 任务结束",
	rca_reviewed: "RCA 已复核",
	rca_receipt: "处置回执已更新",
};
const tools: Record<string, string> = {
	database: "数据库 MCP",
	queue: "消息队列 MCP",
	cache: "缓存与协调 MCP",
	trace: "链路追踪 MCP",
	topology: "CMDB / 拓扑 MCP",
	change: "变更与巡检 MCP",
	runtime: "Arthas",
};
const btn = (href: string, label: string) =>
	`<a class="button secondary" href="${h(href)}">${h(label)}</a>`;
export const section = (heading: string, body: string) =>
	`<section class="panel incident-header"><h2>${h(heading)}</h2>${body}</section>`;
export const table = (heads: string[], rows: string[][]) =>
	`<section class="panel table-panel"><div class="table-wrap"><table><thead><tr>${heads.map((x) => `<th>${h(x)}</th>`).join("")}</tr></thead><tbody>${rows.map((row) => `<tr>${row.map((x) => `<td>${x}</td>`).join("")}</tr>`).join("")}</tbody></table></div></section>`;
const copyCode = (code: string) =>
	`<div class="incident-filter-actions"><button class="button secondary" data-copy-command type="button">复制命令</button><span role="status" data-copy-result></span></div><pre data-command-code tabindex="0">${h(code)}</pre>`;
const configured = (count: number) =>
	count > 0 ? `配置 ${count} 条范围绑定` : "未配置";
const cliHeader =
	"go build -o .build/kube-aiops ./api/cmd/kube-aiops\nexport KUBE_AIOPS_URL=https://aiops.example.invalid\nexport KUBE_AIOPS_TOKEN_FILE=/run/secrets/aiops/mcp-token";

export function renderIntegrationDirectory(
	path: IntegrationPath,
	s: IntegrationStatus,
): string {
	let content = "";
	switch (path) {
		case "#/resources/tools":
			content =
				section(
					"工具接入",
					`<p>平台读取已加载的只读证据桥接配置；实际取证结果在事件 RCA 中查看。鲲鹏、阿里云以及其他厂商 MCP 通过通用连接器接入，需配置范围及工具映射，未配置时不执行。</p>${btn("#/ai/mcp/client", "管理 MCP 客户端")} ${btn("#/diagnostics/rca", "进入事件 RCA")}`,
				) +
				table(
					["证据类型", "配置状态", "配置方式"],
					Object.entries(tools).map(([key, label]) => [
						h(label),
						h(
							key === "runtime"
								? s.runtimeEvidence
									? "运行时证据钩子已加载（需匹配本人会话）"
									: "未加载"
								: configured(s.tools[key] ?? 0),
						),
						key === "runtime"
							? btn("#/diagnostics/java-runtime/overview", "Arthas 工作台")
							: "DIAGNOSTIC_BRIDGES_FILE",
					]),
				);
			break;
		case "#/resources/storage":
			content =
				section(
					"存储与迁移",
					`<p>故障主数据：${h(s.incidentStorage)}。通知队列：${h(s.relay === "local" ? "本地" : s.relay)}。共享队列不是平台主数据库，多实例主数据迁移尚未支持。</p><p>加密对象归档由离线 CLI 执行；控制台不读取 S3 密钥，不在浏览器执行恢复或覆盖当前数据库。</p>`,
				) +
				section(
					"归档与隔离恢复命令",
					copyCode(
						"go build -o .build/kube-aiops-db ./api/cmd/kube-aiops-db\nexport KUBE_AIOPS_S3_FILE=/run/secrets/aiops/s3.json\n.build/kube-aiops-db archive /data/portal.db\n.build/kube-aiops-db fetch SHA256_FROM_ARCHIVE /restore/rehearsal.db\n.build/kube-aiops-db status /restore/rehearsal.db",
					),
				);
			break;
		case "#/ai/cli":
			content =
				section(
					"CLI 命令",
					`<p>使用受范围限制的 MCP 令牌文件，先查询活动告警，再用原始告警标识和时间发起调查。以下命令在本地终端执行，不在控制台启动外部进程。</p>${btn("#/ai/mcp/server", "配置 MCP 工具和令牌")}`,
				) +
				section(
					"安装与查询活动告警",
					copyCode(cliHeader + "\n.build/kube-aiops alerts active"),
				) +
				section(
					"生成调查命令",
					`<form data-cli-builder class="incident-form-grid"><label>来源<select name="source"><option>webhook</option><option>alertmanager</option></select></label><label>来源 ID<input name="sourceId" required pattern="[A-Za-z0-9_.:\\-]+" maxlength="253"></label><label>告警 ID<input name="id" required pattern="[A-Za-z0-9_.:\\-]+" maxlength="253"></label><label>原始发生时间<input name="occurrence" placeholder="RFC3339" required maxlength="40"></label><label>请求键<input name="requestId" required pattern="[A-Za-z0-9_.:\\-]+" maxlength="128"></label><button class="button" type="submit">生成命令</button></form><p role="status" data-cli-result></p><div data-cli-output hidden>${copyCode("")}</div>`,
				) +
				section(
					"查询进度",
					copyCode(".build/kube-aiops investigations get INVESTIGATION_ID"),
				);
			break;
		case "#/ai/bot":
			content =
				section(
					"企业微信机器人",
					`<p>${s.botConfigured ? "自建应用回调配置已加载" : "尚未加载自建应用回调配置"}；该状态不代表企业微信连通性。</p><p>通过 DIAGNOSTIC_WECOM_BOT_FILE 配置加密回调、绑定用户、环境和业务。当前仅支持绑定账号私聊；群聊 @、自由文本日志排查和异步推送仍待开发。</p>`,
				) +
				section(
					"回调地址及私聊指令",
					copyCode("/api/v1/webhooks/wecom\n分析 告警ID\n进度 调查ID"),
				) +
				section(
					"通知与签收",
					btn("#/admin/notification-channels", "查看企业微信外发配置") +
						" " +
						btn(deliveryPath, "查看投递记录"),
				);
			break;
		case "#/admin/notification-channels":
			content =
				section(
					"通知渠道",
					`<p>配置来自已加载的 DIAGNOSTIC_CHANNELS_FILE、DIAGNOSTIC_WECOM_FILE；密钥仅在部署 Secret 内管理。配置不等于真实送达，短信和电话仅在 P1 创建时触发一次。</p>${btn(deliveryPath, "投递与签收")}`,
				) +
				table(
					["渠道", "配置状态", "策略"],
					Object.entries(channels).map(([key, label]) => [
						h(label),
						h(
							key === "local"
								? "未配置企微时站内留痕"
								: configured(s.channels[key] ?? 0),
						),
						h(
							key === "sms" || key === "voice"
								? "P1 创建 · 最多一次"
								: key === "local"
									? "站内记录"
									: "故障登记、RCA 任务结束、复核、处置回执",
						),
					]),
				) +
				section(
					"实时通知扩展",
					"<p>WebSocket 尚未接入。供应商受理、人员签收、故障恢复分别记录。</p>",
				);
			break;
		case "#/admin/health":
			content =
				section(
					"平台配置状态",
					`<p>下面是 API 返回的配置清单，不执行外部探测，不代表端到端健康。服务测试请使用现有 AI 服务、MCP 与数据源的测试功能。</p>`,
				) +
				table(
					["模块", "当前配置", "操作入口"],
					[
						[
							"工具桥接",
							h(
								String(Object.values(s.tools).reduce((a, b) => a + b, 0)) +
									" 条范围配置",
							),
							btn("#/resources/tools", "查看"),
						],
						[
							"HolmesGPT / MCP",
							"需执行连接测试",
							btn("#/ai", "AI 服务配置") +
								" " +
								btn("#/ai/mcp/client", "MCP 客户端"),
						],
						[
							"数据源",
							"需执行连接测试",
							btn("#/resources/datasources", "数据源管理"),
						],
						[
							"故障数据库",
							h(s.incidentStorage),
							btn("#/resources/storage", "存储与迁移"),
						],
						["共享通知队列", h(s.relay), btn(deliveryPath, "投递记录")],
						[
							"企业微信机器人",
							s.botConfigured ? "已加载配置" : "未配置",
							btn("#/ai/bot", "查看"),
						],
					],
				);
			break;
	}
	return `<div class="incident-overview" data-integration-directory>${content}</div>`;
}

const positive = (value: string | null, max: number, fallback: number) => {
	const n = Number(value);
	return /^\d+$/.test(value ?? "") && Number.isSafeInteger(n) && n >= 1 && n <= max ? n : fallback;
};
export function deliveryParams(hash: string): ListDeliveriesParams {
	const query = new URLSearchParams(hash.split("?")[1]);
	const pick = <K extends keyof ListDeliveriesParams>(key: K, values: Record<string, string>) => {
		const v = query.get(key) ?? "";
		return Object.hasOwn(values, v) ? v as ListDeliveriesParams[K] : undefined;
	};
	return {
		page: positive(query.get("page"), 2147483647, 1),
		limit: positive(query.get("limit"), 100, 10),
		channel: pick("channel", channels),
		state: pick("state", states),
		ack: pick("ack", { yes: "已签收", no: "待签收" }),
	};
}

export const deliveryHref = (p: ListDeliveriesParams, page: number, limit: number) => {
	const q = new URLSearchParams({ page: String(page), limit: String(limit) });
	for (const key of ["channel", "state", "ack"] as const)
		if (p[key]) q.set(key, p[key]);
	return deliveryPath + "?" + q;
};

export function deliveryReturn(query: string): string {
    const p = deliveryParams(`${deliveryPath}?${query}`);
    return deliveryHref(p, p.page ?? 1, p.limit ?? 10);
}

export function investigationCommand(args: string[]): string | undefined {
    const [source, sourceId, id, time, request] = args;
    const safe = (value: string | undefined, max: number) => value && value.length <= max && value !== "." && value !== ".." && /^[A-Za-z0-9_.:-]+$/.test(value);
    if (args.length !== 5 || (source !== "webhook" && source !== "alertmanager") ||
        !safe(sourceId,253) || !safe(id,253) || !safe(request,128) || !time) return;
    const match = /^(\d{4}-\d\d-\d\d)T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.exec(time);
    if (!match || !Number.isFinite(Date.parse(time)) ||
        new Date(`${match[1]}T00:00:00Z`).toISOString().slice(0,10) !== match[1]) return;
    return ".build/kube-aiops investigate " + args.map(value => `'${value}'`).join(" ");
}
