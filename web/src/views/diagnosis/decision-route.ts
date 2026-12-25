import type {
	DecisionQuality,
	KubeAIOpsApiClient,
	RCATask,
} from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";

export function routeNav(topology: string) {
	return `<nav class="decision-route panel" aria-label="迭代路线"><h3>迭代路线</h3>
 <button type="button" data-step="0"><b>P0</b> 证据与决策树</button>
 <button type="button" data-step="1"><b>P1</b> 复核与知识</button>
 <button type="button" data-step="2"><b>P2</b> 影响与质量</button>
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
	const controls = nav.querySelectorAll<HTMLButtonElement>("[data-step]");
	for (const b of controls)
		b.onclick = () => {
			for (const c of controls) c.setAttribute("aria-pressed", String(c === b));
			const step = b.dataset.step;
			area.hidden = step !== "2";
			const reviewed =
				root.querySelector("[data-rca-review],[data-rca-receipt]") ??
				root.querySelector("[data-comparison]");
			const tree = root.querySelector("[data-rca-start] details");
			if (step === "0") tree?.setAttribute("open", "");
			const target =
				step === "2"
					? area
					: step === "1"
						? (reviewed ?? root.querySelector("[data-rca-task] [data-incident-knowledge]"))
						: (tree ??
							root.querySelector("[data-rca-collect]") ??
							root.querySelector("[data-rule-panel]"));
			help.textContent =
				step === "2"
					? "核对验证结果与可见依赖。"
					: step === "1"
						? target
							? "对照反证评审，验证通过后可创建案例草稿。"
							: "请先完成一次多候选分析。"
						: "可先验证分支，再发起多候选分析。";
			if (step === "2") void refresh(area);
			target?.scrollIntoView({ block: "center", behavior: "smooth" });
		};
	return () => {
		if (!area.hidden) void refresh(area);
	};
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
	return `<details class="incident-actions"><summary>证据与变更时间线 · ${entries.length} 条</summary><ol class="incident-timeline-list">${entries
		.sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
		.map((e) => `<li>${formatTimestamp(e.at)}　${e.html}</li>`)
		.join("")}</ol></details>`;
}
