import type {
	IncidentDetail,
	IncidentEvidence,
	RCATask,
	DecisionBranch,
	RCACandidate,
} from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";

type Link = (evidence: string) => string;
const phases = ["召回", "取证", "研判", "复核", "处置", "验证", "沉淀"];
export function workflowPhase(task?: RCATask) {
	const x = task?.revisions[0]?.conclusion.comparison;
	if (!task) return { index: 1, label: "待取证" };
	if (!x)
		return {
			index: 2,
			label: {
				queued: "排队中",
				running: "分析中",
				succeeded: "已生成判断",
				failed: "分析失败",
				timed_out: "分析超时",
				canceled: "已取消",
			}[task.state],
		};
	if (!x.review)
		return x.candidates.length
			? { index: 3, label: "待复核" }
			: { index: 1, label: "待补证" };
	if (x.review.decision !== "confirm")
		return {
			index: 1,
			label: x.review.decision === "return" ? "退回补证" : "未确认根因",
		};
	if (!x.receipt) return { index: 4, label: "待回填" };
	const result = x.receipt.outcome;
	return {
		index: result === "verified" ? 6 : 5,
		label: {
			verified: "已验证",
			unknown: "待验证",
			rolled_back: "已回退",
			failed: "验证失败",
		}[result],
	};
}

function refs(ids: string[], ev: IncidentEvidence[], link: Link) {
	return ids
		.map((id) => {
			const n = ev.findIndex((e) => e.id === id),
				e = ev[n];
			return e
				? `<a class="wf-ref" href="${h(link(e.id))}"><b>E${String(n + 1).padStart(2, "0")}</b> ${h(e.source)} · ${formatTimestamp(e.observedAt)}<span>${h(e.summary || e.kind)}</span></a>`
				: "<p>引用不可用</p>";
		})
		.join("");
}

function branchEvidence(
	branch: DecisionBranch,
	ev: IncidentEvidence[],
	link: Link,
) {
	return `<h3>${h(branch.rule.title)}</h3>
    ${refs(branch.matched, ev, link) || "<p>没有命中该分支的主证据。</p>"}
    ${branch.below.length ? `<h4>未达阈值</h4>${refs(branch.below, ev, link)}` : ""}
    <div class="wf-note"><b>下一步核查</b><p>${h(branch.rule.next)}</p></div>`;
}

function candidateEvidence(
	c: RCACandidate,
	ev: IncidentEvidence[],
	link: Link,
) {
	return `<h3>${h(c.title)}</h3><h4>支持证据</h4>${refs(c.support, ev, link)}
   <h4>反证</h4>${refs(c.against, ev, link) || "<p>本次未引用反证。</p>"}
   <div class="wf-note"><b>排查步骤</b><p>${h(c.steps)}</p><b>风险与停止条件</b><p>${h(c.risk)}</p><b>验证标准</b><p>${h(c.verify)}</p><b>回退办法</b><p>${h(c.rollback)}</p></div>`;
}

export function boardView(
	detail: IncidentDetail,
	available: IncidentEvidence[],
	link: Link,
	job?: RCATask,
) {
	const i = detail.incident,
		host = i.resourceId?.startsWith("zbx:");
	const ev = job?.evidence ?? available,
		x = job?.revisions[0]?.conclusion.comparison,
		trace = x?.decision;
	const branches = trace?.branches ?? [],
		candidates = x?.candidates ?? [];
	const hit = branches.filter((b) => b.matched.length).length;
	const phase = workflowPhase(job);
	const sources = [...new Set(ev.map((e) => e.source))];
	const stale = x && x.incidentVersion !== detail.version;
	const current = branches.findIndex((b) => b.matched.length);
	const candidate = candidates.findIndex(
		(c) => c.id === x?.review?.candidateId,
	);
	const active = (idx: number, n: number) => idx === Math.max(0, n);
	const canReview =
		!!x &&
		!stale &&
		i.status !== "closed" &&
		(x.review
			? x.review.decision === "confirm" &&
				(!x.receipt || x.receipt.outcome === "unknown") &&
				detail.actions.rca?.record
			: detail.actions.rca?.review);
	const action = canReview
		? `<button class="button primary" data-jump="review">${x?.review ? "填写处置回执" : "人工复核"}</button>`
		: "";
	const stages = phases
		.map(
			(name, n) =>
				`<span class="${n < phase.index ? "done" : n === phase.index ? "now" : ""}">${n + 1}　${name}</span>`,
		)
		.join("");
	return `<section class="wf-event panel">
  <div class="wf-row"><span class="wf-sev">${h(i.severity)}</span><h2>${h(i.title)}</h2><span class="wf-badge">${stale ? "历史快照 · " : i.status === "closed" ? "已关闭 · " : ""}${h(phase.label)}</span>
  <div class="wf-controls"><button data-jump="recall">召回验证</button>${action}</div></div>
  <p class="${host ? "host-investigation" : ""}">${h(i.displayKey)}　·　${h(host ? i.description : i.source)}　·　${formatTimestamp(i.firstSeen)}　·　${h(i.resource.name)}</p>
  <div class="wf-row wf-scope">${h([i.scope.environmentId, i.scope.businessId, i.scope.clusterId, i.scope.namespace].filter(Boolean).join(" / "))}
   <span>${host ? "主机只读取证" : "按资源范围取证"}</span>
   <button data-jump="history">${job ? `RCA · ${h(job.id.slice(0, 8))} · ` : ""}历史记录</button></div></section>
  <div class="wf-phases" aria-label="调查进度">${stages}</div>
  <div data-pane="0" class="wf-split">
   <section class="panel wf-card"><div class="wf-row"><h3>故障诊断决策树</h3>${trace ? `<span class="wf-badge">v${trace.version}</span>` : ""}<button data-jump="rules">规则与版本</button></div>
   <div class="wf-graph"><button class="wf-node" data-jump="recall"><small>01 · 知识召回</small><b>${h(i.resource.name)}</b><span>${host ? "同主机复盘" : "同范围知识"}</span><em>验证召回 →</em></button>
   <button class="wf-node" data-jump="evidence"><small>02 · 取证</small><b>${ev.length} 条${job ? "快照" : "现场证据"}</b><span>${h(sources.join(" / ") || "未采集")}</span><em>核对证据 →</em></button>
   <div class="wf-options">${
			branches
				.map(
					(
						b,
						n,
					) => `<button class="wf-node" data-branch="${n}" aria-pressed="${active(n, current)}">
   <small>${h(b.rule.source)} · ${b.matched.length ? `命中 ${b.matched.length} 条` : b.below.length ? "未达阈值" : "未命中"}</small>
   <b>${h(b.rule.title)}</b><span>${h(b.rule.match)} ${b.rule.minimum !== undefined ? `≥ ${b.rule.minimum} ${h(b.rule.unit)}` : ""}</span></button>`,
				)
				.join("") ||
			'<button class="wf-node" data-jump="evidence">选择证据并验证分支 →</button>'
		}</div></div>
   <div class="wf-row"><small>${hit} / ${branches.length} 分支命中 · 命中不计入支持度</small><button data-jump="evidence">选择证据与试算</button></div></section>
   <aside class="panel wf-card"><h3>分支证据</h3>${branches.map((b, n) => `<div data-branch-info="${n}" ${active(n, current) ? "" : "hidden"}>${branchEvidence(b, ev, link)}</div>`).join("") || "<p>暂无已保存的分支快照。请核对采集状态或发起多候选分析。</p>"}
    ${job?.revisions[0]?.conclusion.gaps ? `<div class="wf-warning">待验证 · ${h(job.revisions[0].conclusion.gaps)}</div>` : ""}
    ${x ? '<button class="button primary" data-jump="compare">对比根因 →</button>' : ""}</aside>
  </div>
  <div data-pane="1" class="wf-split" hidden>
    <section class="panel wf-card"><h3>候选根因 · ${candidates.length} 项</h3>
    ${candidates.map((c, n) => `<button class="wf-node" data-candidate="${n}" data-choice="${h(c.id)}" aria-pressed="${active(n, candidate)}"><b>${h(c.id)}　${h(c.title)} ${n === candidate ? "· 已采纳" : ""}</b><progress max="80" value="${Number(c.score.total)}"></progress><span>支持度 ${Number(c.score.total)} / 80　支持 ${c.support.length}　反证 ${c.against.length}</span></button>`).join("") || "<p>无可比较候选。请查看任务状态及证据缺口。</p>"}
    <p>支持度仅用于比较本轮候选，不能当作根因概率。</p>
    <button data-jump="evidence">← 返回取证</button></section>
    <aside class="panel wf-card">${candidates.map((c, n) => `<div data-candidate-info="${n}" ${active(n, candidate) ? "" : "hidden"}>${candidateEvidence(c, ev, link)}</div>`).join("") || "<h3>调查结论</h3><p>当前无候选方案。</p>"}${action}</aside>
  </div>
  <section data-pane="2" class="panel wf-card" hidden><h3>影响范围 · 已核实的资源归属</h3>
   <div class="wf-chain"><div>环境<b>${h(i.scope.environmentId || "未绑定")}</b></div><div>业务<b>${h(i.scope.businessId || "未绑定")}</b></div>
   <div>${h(i.resource.kind)}<b>${h(i.resource.name)}</b></div></div>
   <p>${host ? "主机告警尚无下游服务影响证据，请结合业务指标核实。" : "资源归属不能证明故障传播，请结合已授权的关联拓扑核查。"}</p>
   ${x?.receipt ? `<div class="wf-note"><b>${h(phase.label)} · ${h(x.receipt.ticket)}</b><p>${h(x.receipt.before)} → ${h(x.receipt.after)}</p><p>${h(x.receipt.actual)}</p></div>` : "<p>尚未提交处置回执。</p>"}</section>`;
}

export function currentHostEvidence(item: IncidentEvidence, now = Date.now()) {
	const age = now - Date.parse(item.observedAt);
	return (
		item.source === "zabbix" &&
		item.state !== "resolved" &&
		age >= 0 &&
		age <= 30 * 60 * 1000
	);
}
