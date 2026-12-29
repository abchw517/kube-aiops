import { fresh } from "./rca-actions.ts";
import type {
	IncidentDetail,
	IncidentEvidence,
	RCATask,
	DecisionBranch,
	RCACandidate,
} from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";

type Link = (evidence: string) => string;
export const failures: Record<string, string> = {
	comparison_unsupported: "当前模型未返回候选结构。可取消多候选选项后重试。",
	task_timeout: "后台诊断任务超过配置的时限。已保留证据，可核对调查策略后重试。",
	model_timeout: "Holmes 或上游模型请求超时。已保留现场证据；核对服务及网关超时后，可按原参数重试。",
	model_unavailable: "模型调查未完成（旧版或未分类错误）。请核对当前告警范围的 Holmes 绑定及服务日志。",
	model_unconfigured: "当前告警范围未配置有效的分析模型，或已停用。请在 AI 服务中核对已发布的范围绑定。",
	model_busy: "Holmes 调查并发已满，请稍后按原参数重试。",
	model_connect_failed: "无法连接 Holmes 服务，请核对服务地址、DNS、TLS 和网络策略。",
	model_endpoint_invalid: "Holmes 服务地址无效，请核对范围绑定中的服务根地址。",
	model_auth_failed: "Holmes 接口鉴权失败，请管理员核对 Portal 到 Holmes 的鉴权配置。",
	model_route_not_found: "Holmes 调查接口不可用，请核对服务根地址和 /api/chat 路由。",
	model_request_rejected: "Holmes 拒绝本次请求，请核对已发布模型别名、请求参数和结构化输出能力。",
	model_rate_limited: "Holmes 或上游模型触发限流，请稍后重试。",
	model_upstream_error: "Holmes 服务返回异常，请管理员核对服务日志和上游模型状态。",
	model_interrupted: "后台分析任务被中断。已保留证据，可按原参数重试。",
	lease_expired: "任务执行超时。可沿用原观察再次发起。",
	evidence_changed: "证据归属已经变化，请重新选择证据。",
	invalid_model_response: "模型未返回可验证的结构化分析结论，请核对模型输出能力。",
	access_changed: "任务权限或策略版本已经变化。",
	policy_changed: "策略已更新或停用。",
	incident_unavailable: "关联故障暂不可用。",
	input_limit: "请求超出模型输入限制。",
};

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
	return `<h3>${h(c.title)}</h3><p>机制 ${c.score.mechanism} ＋ 独立佐证 ${c.score.independent} ＋ 时序 ${c.score.timing} ＋ 资源 ${c.score.resource} − 反证 ${c.score.penalty}</p><h4>支持证据</h4>${refs(c.support, ev, link)}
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
	const sources = [...new Set(ev.map((e) => e.source))];
	const hit = branches.filter((b) => b.matched.length).length;
	const phase = workflowPhase(job);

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
		!i.mergedInto &&
		(x.review
			? x.review.decision === "confirm" &&
				(!x.receipt || x.receipt.outcome === "unknown") &&
				detail.actions.rca?.record
			: detail.actions.rca?.review);
	const action = canReview
		? `<button class="button primary" data-jump="review">${x?.review ? "填写处置回执" : detail.actions.rca?.confirm === false ? "退回或记录无结论" : "人工复核"}</button>`
		: "";
	const failed = job?.state === "failed" || job?.state === "timed_out";
	const busy = job?.state === "queued" || job?.state === "running";
	const conclusion = job?.revisions[0]?.conclusion;
	const missing =
		host &&
		!available.some((e) => e.kind === "metric" && currentHostEvidence(e));
	const needsProof = missing || !ev.length || x?.review?.decision === "return";
	const tone =
		failed || x?.receipt?.outcome === "failed"
			? "error"
			: needsProof && !job
				? "warn"
				: x?.receipt?.outcome === "verified"
					? "good"
					: "info";
	const scope = [
		i.scope.environmentId,
		i.scope.businessId,
		i.scope.clusterId,
		i.scope.namespace,
	]
		.filter(Boolean)
		.join(" / ");
	const message = failed
		? failures[job?.errorCode ?? ""] ||
			(job?.state === "timed_out"
				? "分析已超时，请核对模型服务状态后重试。"
				: "未能生成诊断结论。请核对现场证据、模型服务及范围绑定。")
		: busy
			? "后台正在分析本次证据，按已生效的调查超时策略执行。可离开页面，结果会自动更新。"
			: conclusion?.judgment ||
				(missing
					? "未获得近 30 分钟的 Zabbix 数值指标，请核对触发器关联项和采集权限。"
					: !ev.length
						? "尚未采集现场证据。"
						: "已采集现场证据，请核对后发起分析。");
	const canStart =
		i.status !== "closed" && !i.mergedInto && detail.actions.rca?.run && !busy;
	const canRetry =
		canStart &&
		failed &&
		job?.compare !== undefined &&
		(!job.compare || detail.actions.rca?.compare) &&
		!needsProof &&
		[
			"model_timeout",
			"task_timeout",
			"lease_expired",
			"invalid_model_response",
			"model_unavailable",
			"model_unconfigured",
			"model_busy",
			"model_connect_failed",
			"model_endpoint_invalid",
			"model_auth_failed",
			"model_route_not_found",
			"model_request_rejected",
			"model_rate_limited",
			"model_upstream_error",
			"model_interrupted",
			"",
		].includes(job?.errorCode ?? "") &&
		ev.every((e) => available.some((a) => a.id === e.id)) &&
		(!host ||
			ev.some(
				(e) =>
					e.kind === "metric" &&
					currentHostEvidence(e) &&
					available.some((a) => a.id === e.id),
			));
	const next = busy
		? ""
		: (x?.receipt?.outcome === "verified"
				? '<button class="button primary" data-step="2">查看验证结果</button>'
				: action) ||
			(canStart ||
			(!job &&
				detail.actions.correlate &&
				!i.mergedInto &&
				i.status !== "closed")
				? `<button class="button primary" data-jump="${canRetry ? "retry" : "evidence"}">${canRetry ? "按原参数重试" : needsProof ? "核对与补采" : failed ? "调整分析参数" : job ? "再次分析" : "发起分析"}</button>`
				: "");
	const evidence = ev
		.map(
			(e) =>
				`<a class="wf-sample" href="${h(link(e.id))}"><span class="wf-type">${h(({ alert: "告警", metric: "指标", log: "日志", event: "事件" } as Record<string, string>)[e.kind] || e.source)}</span><span><strong>${h(e.summary || e.kind)}</strong><small>${h(e.source)}　·　${formatTimestamp(e.observedAt)}</small></span><span aria-hidden="true">›</span></a>`,
		)
		.join("");
	const checkpoints = [
		[
			"现场取证",
			ev.length ? `已记录 ${ev.length} 条证据` : "等待采集",
			ev.length ? "done" : "now",
		],
		[
			"根因分析",
			failed
				? phase.label
				: conclusion
					? "已生成结论"
					: busy
						? phase.label
						: "等待分析",
			failed ? "error" : conclusion ? "done" : busy ? "now" : "",
		],
		[
			"人工复核",
			x?.review
				? x.review.decision === "confirm"
					? "已确认"
					: phase.label
				: candidates.length
					? "待复核"
					: "等待候选根因",
			x?.review?.decision === "confirm"
				? "done"
				: candidates.length
					? "now"
					: "",
		],
		[
			"处置验证",
			x?.receipt
				? phase.label
				: x?.review?.decision === "confirm"
					? "待回填"
					: "等待确认",
			x?.receipt?.outcome === "verified"
				? "done"
				: x?.receipt?.outcome === "failed"
					? "error"
					: x?.review?.decision === "confirm"
						? "now"
						: "",
		],
	];
	return `<section class="wf-event panel"><div class="wf-row"><span class="wf-sev">${h(i.severity)}</span><h2>${h(i.title)}</h2><span class="wf-badge" data-tone="${tone}">${stale ? "历史快照 · " : i.status === "closed" ? "已关闭 · " : ""}${h(!job && !missing && ev.length ? "待分析" : phase.label)}</span></div>
 <div class="wf-meta"><span>${h(i.displayKey)}</span><span class="${host ? "host-investigation" : ""}">${h(host ? i.description : i.source)}</span><span>${h(i.resource.name)}</span><span>${h(scope)}</span><span>首次发现　${formatTimestamp(i.firstSeen)}</span></div></section>
 <div role="status" data-wf-feedback></div>
 <div data-pane="3" class="wf-overview">
 <div class="wf-stack">
 <section class="panel wf-card wf-result" data-tone="${tone}">
 <div class="wf-row"><span class="wf-symbol" aria-hidden="true">${failed ? "!" : tone === "good" ? "✓" : busy ? "…" : "✦"}</span><h3>${failed ? "分析未完成" : busy ? "正在分析" : conclusion ? "诊断结论" : "准备调查"}</h3>
 ${job ? `<small>${formatTimestamp(job.createdAt)} · ${h(job.actor)}</small>` : ""}</div>
 <p class="wf-answer">${h(message)}</p>
 ${job?.observation ? `<p><b>人工观察　</b>${h(job.observation)}</p>` : ""}
 ${failed ? `<p>${job?.errorCode ? `错误码　<code>${h(job.errorCode)}</code>　` : ""}${ev.length ? "已保留本次证据和人工观察。" : ""}</p>` : ""}
 ${conclusion?.gaps ? `<p><b>待核实　</b>${h(conclusion.gaps)}</p>` : ""}
 ${conclusion?.next ? `<p><b>下一步　</b>${h(conclusion.next)}</p>` : ""}
 ${x?.receipt ? `<p>${h(x.receipt.ticket)}　${h(x.receipt.before)} → ${h(x.receipt.after)}</p>` : ""}
 <div class="wf-row wf-cta">${next}${canRetry ? '<button class="button secondary" data-jump="evidence">调整证据与参数</button>' : ""}<button class="button secondary" data-jump="history">运行记录</button></div>
 </section>
 <section class="panel wf-card"><div class="wf-row"><h3>${job ? "本次证据" : "现场证据"} <small>${ev.length} 条</small></h3><button class="wf-link" data-step="0">核对证据与分支 →</button></div>
 <div class="wf-samples">${evidence || "<p>暂无证据，请先检查数据源和采集权限。</p>"}</div>
 </section>
 </div>
 <aside class="wf-stack">
 <section class="panel wf-card"><h3>调查进度</h3><ol class="wf-flow">${checkpoints.map(([label, value, state]) => `<li class="${state}"><strong>${label}</strong><span>${h(value)}</span></li>`).join("")}</ol>
 <p class="wf-caption">${host ? "主机只读取证" : "按资源范围取证"} · 需人工确认处置结果</p></section>
 <section class="panel wf-card wf-shortcuts"><h3>关联调查</h3>
 <button data-open-cases data-jump="recall">${host ? "同主机历史复盘" : "知识召回验证"}<span>›</span></button>
 <button data-jump="rules">规则与版本<span>›</span></button>
 <button data-jump="timeline">证据时间线<span>›</span></button></section></aside>
 </div>
  ${
		branches.length
			? `<div data-pane="0" class="wf-split">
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
  </div>`
			: ""
	}
  ${
		candidates.length
			? `<div data-pane="1" class="wf-split" hidden>
    <section class="panel wf-card"><h3>候选根因 · ${candidates.length} 项</h3>
    ${candidates.map((c, n) => `<button class="wf-node" data-candidate="${n}" data-choice="${h(c.id)}" aria-pressed="${active(n, candidate)}"><b>${h(c.id)}　${h(c.title)} ${n === candidate ? "· 已采纳" : ""}</b><progress max="80" value="${Number(c.score.total)}"></progress><span>支持度 ${Number(c.score.total)} / 80　支持 ${c.support.length}　反证 ${c.against.length}</span></button>`).join("") || "<p>无可比较候选。请查看任务状态及证据缺口。</p>"}
    <p>${h(x?.rule)} · 支持度仅用于比较本轮候选，不能当作根因概率。${x?.rejected ? `已排除 ${x.rejected} 项不合格候选。` : ""}</p>
    <button class="wf-link" data-jump="evidence">← 返回取证</button></section>
    <aside class="panel wf-card">${candidates.map((c, n) => `<div data-candidate-info="${n}" ${active(n, candidate) ? "" : "hidden"}>${candidateEvidence(c, ev, link)}</div>`).join("") || "<h3>调查结论</h3><p>当前无候选方案。</p>"}</aside>
  </div>`
			: !x
				? '<section data-pane="1" class="panel wf-card"><h3>暂无候选根因</h3><p>完成多候选分析后可核对证据并复核。</p><button class="button secondary" data-jump="evidence">核对证据</button></section>'
				: ""
	}
  <section data-pane="2" class="panel wf-card" hidden><h3>影响范围 · 已核实的资源归属</h3>
   <div class="wf-chain"><div>环境<b>${h(i.scope.environmentId || "未绑定")}</b></div><div>业务<b>${h(i.scope.businessId || "未绑定")}</b></div>
   <div>${h(i.resource.kind)}<b>${h(i.resource.name)}</b></div></div>
   <p>${host ? "主机告警尚无下游服务影响证据，请结合业务指标核实。" : "资源归属不能证明故障传播，请结合已授权的关联拓扑核查。"}</p>
   ${x?.receipt ? `<div class="wf-note"><b>${h(phase.label)} · ${h(x.receipt.ticket)}</b><p>${h(x.receipt.before)} → ${h(x.receipt.after)}</p><p>${h(x.receipt.actual)}</p></div>` : "<p>尚未提交处置回执。</p>"}</section>`;
}

export function currentHostEvidence(item: IncidentEvidence, now = Date.now()) {
	return (
		item.source === "zabbix" &&
		item.state !== "resolved" &&
		fresh(item.observedAt, now)
	);
}
