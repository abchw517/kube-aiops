import { unchanged, tabs } from "./rca-actions.ts";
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
	detail: string,
) {
	return `<nav class="wf-tabs panel" aria-label="事件调查">
 <button type="button" data-step="3">诊断概览</button>
 <button type="button" data-step="0">证据与决策树</button>
 <button type="button" data-step="1">复核与处置</button>
 <button type="button" data-step="2">影响与质量</button>
 <button type="button" data-step="4">调查记录</button>
 <span class="wf-links"><a href="${h(directory)}">切换事件</a>
 ${host ? '<a href="#/diagnostics/alerts?source=zabbix">告警中心</a>' : ""}
 ${topology ? `<a href="${h(topology)}">关联拓扑</a>` : ""}
 <a data-rca-detail href="${h(detail)}">故障详情 ↗</a></span>
 </nav>`;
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
	load = () => client.getDecisionTree({ id }),
) {
	const nav = root.querySelector<HTMLElement>(".wf-tabs");
	const area = root.querySelector<HTMLElement>("[data-quality]");
	if (!nav || !area) return;
	let ticket = 0;
	async function refresh(el: HTMLElement) {
		const current = ++ticket;
		el.textContent = "正在核对调查记录…";
		try {
			const data = await load();
			if (current === ticket) el.innerHTML = qualityView(data.quality);
		} catch {
			if (current === ticket) el.textContent = "暂时无法读取统计，请重试。";
		}
	}
	const layout = nav.closest<HTMLElement>("[data-rca-page]");
	if (!layout) return;
	const q = (selector: string) => layout.querySelector<HTMLElement>(selector);
	let step: number = tabs.overview;
	function select(n: number, scroll = false) {
		step = n;
		if (!layout || !area) return;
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
		layout
			.querySelector("[data-rca-start] details")
			?.toggleAttribute("open", n === 0);

		if (n === 2) void refresh(area);
		if (scroll && layout.getBoundingClientRect().top < 0)
			layout.scrollIntoView({ block: "start" });
	}
	function reveal(el: HTMLElement | null) {
		if (!el) {
			select(tabs.history, true);
			return;
		}
		const parent = el.closest("details");
		if (parent) parent.open = true;
		const rect = el.getBoundingClientRect();
		if (rect.top < 125 || rect.bottom > window.innerHeight - 12)
			el.scrollIntoView({ block: "center" });
		el.querySelector<HTMLElement>(
			"input:not([type=hidden],[type=radio]),textarea,select:not([hidden])",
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
					const msg = q("[data-rca-review] [data-form-status]");
					const mismatch = field.value !== choice;
					field.setCustomValidity(
						mismatch ? "请在采纳方案中选择当前预览的候选。" : "",
					);
					if (msg)
						msg.textContent = mismatch
							? "仅预览，尚未切换采纳方案。请在下方选择方案，或返回原候选。"
							: "确认只保存判断，不会执行变更。";
				}
			}
			return;
		}
		if (!jump) return;
		if (jump === "compare") {
			select(tabs.review, true);
			return;
		}
		if (jump === "review") {
			select(tabs.review);
			reveal(
				q("[data-rca-review],[data-rca-receipt]") ??
					q("[data-comparison]") ??
					q("[data-pane='1']"),
			);
			return;
		}
		if (jump === "retry") {
			const form = layout.querySelector<HTMLFormElement>(
				"form[data-rca-start]",
			);
			if (
				!form ||
				form.querySelector<HTMLButtonElement>('[type="submit"]')?.disabled
			)
				return;
			select(tabs.evidence);
			reveal(form);
			if (!unchanged(form)) {
				const status = form.querySelector("[data-form-status]");
				if (status)
					status.textContent =
						"参数已修改，尚未发送。请核对后点击发起根因分析，或还原原参数。";
				return;
			}
			form.requestSubmit();
			return;
		}
		if (jump === "history") {
			select(tabs.history);
			reveal(q("[data-history]"));
			return;
		}
		if (jump === "timeline") {
			select(
				Number(
					q("[data-event-timeline]")?.closest<HTMLElement>("[data-pane]")
						?.dataset.pane ?? 4,
				),
			);
			reveal(q("[data-event-timeline]") ?? q("[data-history]"));
			return;
		}
		if (jump === "recall") {
			select(tabs.history);
			reveal(
				q("[data-host-cases],[data-before-run],[data-incident-knowledge]"),
			);
			return;
		}
		select(jump === "rules" ? 4 : 0);
		reveal(
			jump === "rules"
				? q("[data-rule-panel]")
				: (q("[data-rca-start] details") ?? q("[data-rca-collect]")),
		);
	};
	select(tabs.overview);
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
