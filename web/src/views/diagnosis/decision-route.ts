import type {
	DecisionQuality,
	KubeAIOpsApiClient,
	RCATask,
} from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";

export function routeNav(
	topology: string,
	host: boolean,
	directory: string,
	key: string,
) {
	return `<nav class="decision-route panel" aria-label="迭代路线"><h3>迭代路线</h3>
 <button type="button" data-step="0"><b>P0</b> 证据与决策树</button>
 <button type="button" data-step="1"><b>P1</b> 复核与知识</button>
 <button type="button" data-step="2"><b>P2</b> 影响与质量</button>
 <small>当前事件 · ${h(key)}</small>
 <a href="${h(directory)}">切换事件</a>
 ${host ? '<a href="#/diagnostics/alerts?source=zabbix">切换 Zabbix 告警</a>' : ""}
 <button type="button" data-open-cases data-jump="recall">召回验证</button>
 <button type="button" data-jump="history">调查快照</button>
 <button type="button" data-jump="review">人工复核</button>
 <button type="button" data-jump="rules">${host ? "主机规则" : "知识编排"}</button>
 <button type="button" data-jump="timeline">事件时间线</button>
 <p data-step-help role="status">选择证据验证分支，勾选比较候选后可发起分析。</p>
 ${topology ? `<a href="${h(topology)}">查看影响拓扑 →</a>` : ""}</nav>`;
}
export function qualityView(q: DecisionQuality) {
	const rate = q.reviewed
		? `${((100 * q.accepted) / q.reviewed).toFixed(1)}%`
		: "暂无评审";
	return `<h3>当前事件 · 诊断质量</h3><div class="decision-kpis">
 <div>人工采纳率<strong>${rate}</strong>采纳 ${q.accepted} / 已评审 ${q.reviewed}</div>
 <div>首选采纳<strong>${q.first} / ${q.reviewed}</strong>待评审 ${q.runs - q.reviewed}</div>
 <div>验证恢复<strong>${q.verified} / ${q.accepted}</strong>待验证 ${q.accepted - q.verified - q.failed - q.rolledBack}</div>
 <div>验证失败 / 回退<strong>${q.failed} / ${q.rolledBack}</strong>需补证或重新调查</div></div>
 <p>最近 100 次成功的多候选调查中，证据归属仍有效的 ${q.runs} 次。每次取最新修订，退回和无结论计入已评审。人工采纳率不表示诊断准确率。</p>`;
}
export function bindRoute(
	root: HTMLElement,
	id: string,
	client: KubeAIOpsApiClient,
) {
	const nav = root.querySelector<HTMLElement>(".decision-route");
	const area = root.querySelector<HTMLElement>("[data-quality]");
	const help = nav?.querySelector<HTMLElement>("[data-step-help]");
	if (!nav || !area || !help) return;
	let ticket = 0;
	async function refresh(el: HTMLElement) {
		const current = ++ticket;
		el.textContent = "正在核对调查记录…";
		try {
			const data = await client.getDecisionTree({ id });
			if (current === ticket) el.innerHTML = qualityView(data.quality);
		} catch {
			if (current === ticket) el.textContent = "暂时无法读取统计，请重试。";
		}
	}
	const layout = nav.closest<HTMLElement>("[data-rca-page]");
	if (!layout) return;
	const q = (selector: string) => layout.querySelector<HTMLElement>(selector);
	const labels = [
		"核对现场证据与分支。历史案例仅用于对照。",
		"对比支持与反证，提交判断后按实际结果回填。",
		"核对资源归属、评审采纳和恢复结果。",
	];
	let step = 0;
	function select(n: number, scroll = false) {
		step = n;
		if (!layout || !area || !help) return;
		layout.dataset.phase = String(n);
		for (const control of layout.querySelectorAll<HTMLElement>("[data-step]")) {
			control.setAttribute(
				"aria-pressed",
				String(Number(control.dataset.step) === n),
			);
		}
		for (const pane of layout.querySelectorAll<HTMLElement>("[data-pane]"))
			pane.hidden = Number(pane.dataset.pane) !== n;
		area.hidden = n !== 2;
		help.textContent = labels[n] ?? "";
		if (n === 2) void refresh(area);
		if (scroll) layout.scrollIntoView({ block: "start" });
	}
	function reveal(el: HTMLElement | null) {
		if (!el) {
			if (help) help.textContent = "当前暂无可用记录，请先完成调查或核对权限。";
			return;
		}
		const parent = el.closest("details");
		if (parent) parent.open = true;
		el.scrollIntoView({ block: "center" });
		el.querySelector<HTMLElement>(
			"input:not([type=hidden]),textarea,select",
		)?.focus({ preventScroll: true });
	}
	layout.onclick = (event) => {
		const b =
			event.target instanceof Element
				? event.target.closest<HTMLButtonElement>("button")
				: null;
		if (!b || b.disabled) return;
		const { jump, step: next } = b.dataset;
		if (next !== undefined) {
			select(Number(next), true);
			return;
		}
		for (const kind of ["branch", "candidate"]) {
			const index = b.dataset[kind];
			if (index === undefined) continue;
			for (const el of layout.querySelectorAll<HTMLElement>(`[data-${kind}]`))
				el.setAttribute("aria-pressed", String(el === b));
			for (const el of layout.querySelectorAll<HTMLElement>(
				`[data-${kind}-info]`,
			))
				el.hidden = el.getAttribute(`data-${kind}-info`) !== index;
			if (kind === "candidate") {
				const field = q(
					"[data-rca-review] select[name=candidateId]",
				) as HTMLSelectElement | null;
				const choice = b.dataset.choice;
				if (field && choice) {
					field.value = choice;
					const msg = q("[data-rca-review] [data-form-status]");
					if (msg)
						msg.textContent = field.value
							? "确认只保存判断，不会执行变更。"
							: "该候选证据过期或不可用。请补采或改选有效候选。";
				}
			}
			return;
		}
		if (!jump) return;
		if (jump === "compare") {
			select(1, true);
			return;
		}
		if (jump === "review") {
			select(1);
			reveal(
				q("[data-rca-review],[data-rca-receipt]") ??
					q("[data-comparison]") ??
					q("[data-pane='1']"),
			);
			return;
		}
		if (jump === "history") {
			reveal(q("[data-history]"));
			return;
		}
		if (jump === "timeline") {
			reveal(q("[data-event-timeline]") ?? q("[data-history]"));
			return;
		}
		if (jump === "recall") {
			reveal(
				q("[data-host-cases],[data-before-run],[data-incident-knowledge]"),
			);
			return;
		}
		select(0);
		reveal(
			jump === "rules"
				? q("[data-rule-panel]")
				: (q("[data-rca-start] details") ?? q("[data-rca-collect]")),
		);
	};
	select(0);
	return () => select(step);
}

export function evidenceTimeline(job: RCATask, link: (id: string) => string) {
	const x = job.revisions[0]?.conclusion.comparison;
	const entries = job.evidence.map((e) => ({
		at: e.observedAt,
		html: `<a href="${h(link(e.id))}">${h(e.source)} · ${h(e.summary || e.kind)}</a>`,
	}));
	for (const f of job.contextFacts ?? [])
		if (f.metric === "recentReleases" && f.state === "observed" && f.observedAt)
			entries.push({
				at: f.observedAt,
				html: `近期发布观测值 ${Number(f.value)} 次 · 辅助线索`,
			});
	if (x?.review)
		entries.push({ at: x.review.at, html: `人工评审 · ${h(x.review.actor)}` });
	if (x?.receipt)
		entries.push(
			{ at: x.receipt.startedAt, html: `处置开始 · ${h(x.receipt.ticket)}` },
			{ at: x.receipt.endedAt, html: `处置结束 · ${h(x.receipt.after)}` },
		);
	return `<details class="incident-actions" data-event-timeline><summary>证据与变更时间线 · ${entries.length} 条</summary><ol class="incident-timeline-list">${entries
		.sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
		.map((e) => `<li>${formatTimestamp(e.at)}　${e.html}</li>`)
		.join("")}</ol></details>`;
}
