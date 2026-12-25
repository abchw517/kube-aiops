import type {
	DecisionTrace,
	IncidentEvidence,
	KubeAIOpsApiClient,
} from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";

export function decisionView(
	trace: DecisionTrace,
	ev: IncidentEvidence[],
	link: (id: string) => string,
	embedded = false,
): string {
	const refs = (ids: string[]) =>
		ids
			.map((id) => {
				const item = ev.find((e) => e.id === id);
				return item
					? `<a ${embedded ? "data-embedded-rca-link" : ""} href="${h(link(id))}">${h(item.source)} · ${formatTimestamp(item.observedAt)} · ${h(item.summary || item.kind)}</a>`
					: "引用不可用";
			})
			.join("、");
	return `<section class="decision-tree"><h3>故障诊断决策树 · ${trace.version ? `v${trace.version}` : "草稿试算"}</h3>
 <p>${formatTimestamp(trace.at)} · 同资源、近 30 分钟的现场证据。命中只提供排查线索，不增加候选得分。</p>
 <div class="decision-fork"><strong>证据快照<br>${ev.length} 条</strong><div>${trace.branches
		.map(
			({
				rule: r,
				matched,
				below,
			}) => `<details data-hit="${!!matched.length}" ${matched.length ? "open" : ""}>
 <summary><b>${h(r.title)}</b>　${matched.length ? `命中 ${matched.length} 条` : below.length ? "未达阈值" : "缺少匹配证据"}</summary>
 <p>${h(r.source)} · ${h(r.match)} ${r.minimum === undefined ? "" : `≥ ${r.minimum} ${h(r.unit)}`}</p>
 ${matched.length ? `<p>命中　${refs(matched)}</p>` : ""}${below.length ? `<p>低于阈值　${refs(below)}</p>` : ""}
 <p>下一步　${h(r.next)}</p></details>`,
		)
		.join("")}</div></div>
 ${trace.excluded.length ? `<details><summary>排除 ${trace.excluded.length} 条 · 时效、状态、资源或来源不符合主证据条件</summary>${refs(trace.excluded)}</details>` : ""}</section>`;
}

export function previewButton(): string {
	return '<button class="button secondary" type="button" data-preview-tree>验证分支</button><div data-tree-output aria-live="polite"></div>';
}
export function bindPreview(
	root: HTMLElement,
	id: string,
	client: KubeAIOpsApiClient,
	ev: IncidentEvidence[],
	link: (id: string) => string,
	embedded: boolean,
) {
	const button = root.querySelector<HTMLButtonElement>("[data-preview-tree]");
	const output = root.querySelector<HTMLElement>("[data-tree-output]");
	if (!button || !output) return;
	let epoch = 0;
	const clear = () => {
		epoch++;
		output.textContent = "";
		button.disabled = false;
	};
	root.querySelector("[data-rca-start]")?.addEventListener("change", clear);
	button.onclick = async () => {
		const evidenceIds = Array.from(
			root.querySelectorAll<HTMLInputElement>(
				"[data-rca-start] input[name=evidenceIds]:checked",
			),
			(e) => e.value,
		);
		if (!evidenceIds.length || evidenceIds.length > 12) {
			output.textContent = "请先选择 1 至 12 条证据。";
			return;
		}
		const seq = ++epoch;
		button.disabled = true;
		output.textContent = "正在核对所选证据…";
		try {
			const trace = await client.previewDecision({ id, body: { evidenceIds } });
			if (seq === epoch && output.isConnected)
				output.innerHTML = decisionView(
					trace,
					ev.filter((e) => evidenceIds.includes(e.id)),
					link,
					embedded,
				);
		} catch {
			if (seq === epoch)
				output.textContent = "无法验证。请刷新事件并核对读取权限与证据归属。";
		} finally {
			if (seq === epoch) button.disabled = false;
		}
	};
}
