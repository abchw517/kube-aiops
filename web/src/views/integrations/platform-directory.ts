import {
	channels,
	states,
	phases,
	section,
	table,
	deliveryParams,
	deliveryPath,
	renderIntegrationDirectory,
	type IntegrationPath,
} from "./platform-directory-model.ts";
export { deliveryPath, isIntegrationPath } from "./platform-directory-model.ts";
import { apiClient } from "../../api/client.ts";
import type { ListDeliveriesParams } from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";
import {
	bindPagination,
	renderPagination,
} from "../../components/pagination.ts";
import { incidentError } from "../diagnosis/incident-list.ts";

export function bindIntegrationDirectory(root: HTMLElement) {
	root
		.querySelectorAll<HTMLButtonElement>("[data-copy-command]")
		.forEach((button) => {
			button.onclick = async () => {
				const panel = button.closest("section");
				const code =
					button.parentElement?.nextElementSibling?.textContent ?? "";
				const result =
					button.parentElement?.querySelector<HTMLElement>(
						"[data-copy-result]",
					);
				try {
					await navigator.clipboard.writeText(code);
					if (result) result.textContent = "已复制";
				} catch {
					if (result) result.textContent = "复制失败，请手动选择命令。";
					panel?.querySelector<HTMLElement>("pre")?.focus();
				}
			};
		});
	const form = root.querySelector<HTMLFormElement>("[data-cli-builder]");
	form?.addEventListener("submit", (event) => {
		event.preventDefault();
		const data = new FormData(form);
		const args = ["source", "sourceId", "id", "occurrence", "requestId"].map(
			(k) => String(data.get(k) ?? ""),
		);
		const valid =
			args.every((x) => /^[A-Za-z0-9_.:+-]+$/.test(x)) &&
			/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/.test(
				args[3] ?? "",
			) &&
			Number.isFinite(Date.parse(args[3] ?? ""));
		const result = root.querySelector<HTMLElement>("[data-cli-result]");
		const output = root.querySelector<HTMLElement>("[data-cli-output]");
		const code = output?.querySelector("pre");
		if (!valid) {
			if (result)
				result.textContent =
					"输入必须来自活动告警列表，发生时间请使用 RFC3339。";
			if (output) output.hidden = true;
			return;
		}
		if (code)
			code.textContent =
				".build/kube-aiops investigate " +
				args.map((x) => "'" + x + "'").join(" ");
		if (output) output.hidden = false;
		if (result) result.textContent = "命令已生成，请核对原始告警记录后执行。";
	});
}

export async function loadIntegrationDirectory(path: IntegrationPath) {
	return renderIntegrationDirectory(
		path,
		await apiClient.getIntegrationStatus(),
	);
}

const deliveryHref = (p: ListDeliveriesParams, page: number, limit: number) => {
	const q = new URLSearchParams({ page: String(page), limit: String(limit) });
	for (const key of ["channel", "state", "ack"] as const)
		if (p[key]) q.set(key, p[key]);
	return deliveryPath + "?" + q;
};
const select = (
	name: string,
	label: string,
	items: Record<string, string>,
	value?: string,
) =>
	`<label>${label}<select name="${name}"><option value="">全部</option>${Object.entries(
		items,
	)
		.map(
			([k, l]) =>
				`<option value="${h(k)}" ${k === value ? "selected" : ""}>${h(l)}</option>`,
		)
		.join("")}</select></label>`;
export async function loadDeliveryDirectory(hash: string) {
	const params = deliveryParams(hash);
	const result = await apiClient.listDeliveries(params);
	const page = result.pagination.page ?? 1,
		size = result.pagination.limit ?? 10,
		total = result.pagination.total ?? 0;
	const html = `<div class="incident-overview" data-delivery-directory>${section("投递与签收", `<p>仅显示有权查看的故障通知。供应商受理不代表已送达，人员签收不改变故障状态。</p><form data-delivery-filter class="incident-filter-actions">${select("channel", "渠道", channels, params.channel)}${select("state", "投递状态", states, params.state)}${select("ack", "签收状态", { yes: "已签收", no: "待签收" }, params.ack)}<button type="submit" class="button">查询</button><a href="${deliveryPath}">清除</a></form>`)}
  ${table(
		["故障事件", "资源范围", "渠道 / 阶段", "投递", "记录时间", "签收"],
		result.items.map(({ delivery: d, ...entry }, i) => [
			`<a href="#/diagnostics/incidents/${encodeURIComponent(entry.incidentId)}">${h(entry.title)}</a><small>${h(entry.displayKey)}</small>`,
			h(
				[
					entry.scope.environmentId,
					entry.scope.businessId,
					entry.scope.clusterId,
					entry.scope.namespace,
				]
					.filter(Boolean)
					.join(" / "),
			),
			h(
				(channels[d.channel ?? "local"] ?? d.channel) +
					" / " +
					(phases[d.kind] ?? d.kind),
			),
			h((states[d.state] ?? d.state) + " · " + d.attempts + " 次"),
			h(formatTimestamp(d.created)),
			d.ackAt
				? h((d.ackBy ?? "") + " · " + formatTimestamp(d.ackAt))
				: entry.canAcknowledge
					? `<button type="button" class="button secondary" data-delivery-ack="${i}">签收</button>`
					: "待签收",
		]),
	)}
  ${result.items.length ? "" : '<p class="incident-overview-empty">当前筛选下暂无通知记录。</p>'}
  ${renderPagination({ label: "投递分页", page, size, total, previous: { href: deliveryHref(params, Math.max(1, page - 1), size) }, next: { href: deliveryHref(params, page + 1, size) }, limit: { value: size, custom: { id: "delivery-size", name: "limit", max: 100 } } })}<p role="status" data-delivery-feedback></p></div>`;
	return {
		html,
		bind(root: HTMLElement, refresh: () => void) {
			const pager = root.querySelector<HTMLElement>(
				"[data-delivery-directory] [data-pagination]",
			);
			if (pager)
				bindPagination(
					pager,
					() => ({ page, size }),
					(p, l) => {
						window.location.hash = deliveryHref(params, p, l);
					},
				);
			const form = root.querySelector<HTMLFormElement>(
				"[data-delivery-filter]",
			);
			form?.addEventListener("submit", (e) => {
				e.preventDefault();
				const fields = new FormData(form);
				window.location.hash = deliveryHref(
					deliveryParams(
						deliveryPath +
							"?" +
							new URLSearchParams(
								Array.from(fields.entries(), ([k, v]) => [k, String(v)]),
							),
					),
					1,
					size,
				);
			});
			root
				.querySelectorAll<HTMLButtonElement>("[data-delivery-ack]")
				.forEach((button) => {
					button.onclick = async () => {
						const item = result.items[Number(button.dataset.deliveryAck)];
						if (!item || !item.canAcknowledge) return;
						button.disabled = true;
						try {
							await apiClient.acknowledgeDelivery({
								id: item.incidentId,
								deliveryId: item.delivery.id,
							});
							if (button.isConnected) refresh();
						} catch (error) {
							if (!button.isConnected) return;
							const el = root.querySelector<HTMLElement>(
								"[data-delivery-feedback]",
							);
							if (el) el.textContent = incidentError(error);
							button.disabled = false;
						}
					};
				});
		},
	};
}
