import assert from "node:assert/strict";
import test from "node:test";
import type {
	IncidentDetail,
	IncidentEvidence,
	RCATask,
} from "../src/api/generated.ts";
import {
	boardView,
	currentHostEvidence,
	workflowPhase,
} from "../src/views/diagnosis/workflow-board.ts";

function run(decision?: string, outcome?: string) {
	const comparison = {
		incidentVersion: 2,
		candidates: [],
		review: decision ? { decision } : undefined,
		receipt: outcome ? { outcome } : undefined,
	};
	return {
		state: "succeeded",
		id: "run",
		evidence: [],
		revisions: [{ conclusion: { comparison } }],
	} as unknown as RCATask;
}
test("主机流程区分退回、确认、待验证、验证失败、回退及验证通过", () => {
	assert.equal(workflowPhase().label, "待取证");
	assert.equal(
		workflowPhase({ state: "queued", revisions: [] } as unknown as RCATask)
			.label,
		"排队中",
	);
	assert.equal(workflowPhase(run()).label, "待补证");
	assert.equal(workflowPhase(run("return")).label, "退回补证");
	assert.equal(workflowPhase(run("inconclusive")).label, "未确认根因");
	assert.equal(workflowPhase(run("confirm")).label, "待回填");
	for (const [outcome, label] of Object.entries({
		unknown: "待验证",
		failed: "验证失败",
		rolled_back: "已回退",
		verified: "已验证",
	}))
		assert.equal(workflowPhase(run("confirm", outcome)).label, label);
});
test("主机看板转义标题，过期快照、关闭和只读账号不提供复核操作", () => {
	const detail = {
		incident: {
			title: "<img>",
			resourceId: "zbx:src",
			resource: { kind: "Host", name: "db" },
			scope: {},
			firstSeen: "2026-01-01T00:00:00Z",
		},
		version: 2,
		actions: { rca: { review: true } },
	} as unknown as IncidentDetail;
	const render = () => boardView(detail, [], (id) => id, run());
	assert.match(render(), /data-jump="review"/);
	assert.match(render(), /尚无下游服务影响证据/);
	assert.match(render(), /&lt;img&gt;/);
	assert.doesNotMatch(render(), /<img>/);
	detail.version = 3;
	assert.doesNotMatch(render(), /data-jump="review"/);
	detail.version = 2;
	detail.incident.status = "closed";
	assert.doesNotMatch(render(), /data-jump="review"/);
	detail.incident.status = "pending";
	detail.actions.rca = {};
	assert.doesNotMatch(render(), /data-jump="review"/);
});
test("主机补采默认选中近 30 分钟的未恢复证据，排除跨来源、过期和未来读数", () => {
	const now = Date.now();
	const evidence = (age: number, state = "observed", source = "zabbix") =>
		({
			state,
			source,
			observedAt: new Date(now - age).toISOString(),
		}) as IncidentEvidence;
	for (const age of [0, 1800000])
		assert.equal(currentHostEvidence(evidence(age), now), true);
	for (const item of [
		evidence(-1),
		evidence(1800001),
		evidence(0, "resolved"),
		evidence(0, "observed", "prometheus"),
	])
		assert.equal(currentHostEvidence(item, now), false);
});

test("失败时显示原因、可用证据及重试入口，权限不足或过期指标禁止快捷重试", () => {
	const ev = {
		id: "m",
		source: "zabbix",
		kind: "metric",
		observedAt: new Date().toISOString(),
		state: "observed",
		summary: "进程端口探测",
	} as IncidentEvidence;
	const incident = {
		status: "pending",
		resourceId: "zbx:src",
		resource: { kind: "Host", name: "worker" },
		scope: {},
	};
	const detail = {
		incident,
		actions: { rca: { read: true, run: true } },
	} as unknown as IncidentDetail;
	const failed = {
		state: "failed",
		id: "run",
		compare: false,
		errorCode: "model_timeout",
		evidence: [ev],
		revisions: [],
	} as unknown as RCATask;
	const render = () => boardView(detail, [ev], String, failed);
	assert.match(render(), /模型请求超时/);
	assert.match(render(), /进程端口探测/);
	assert.match(render(), /data-jump="retry"/);
	assert.doesNotMatch(render(), /0 \/ 0 分支|暂无已保存的分支快照/);
	for (const [code, message] of Object.entries({
		model_auth_failed: "接口鉴权失败",
		model_connect_failed: "无法连接 Holmes",
		model_rate_limited: "触发限流",
		model_request_rejected: "拒绝本次请求",
		model_unconfigured: "未配置有效",
		model_busy: "并发已满",
		model_upstream_error: "服务返回异常",
		model_interrupted: "任务被中断",
	})) {
		failed.errorCode = code;
		assert.ok(render().includes(message));
		assert.match(render(), /data-jump="retry"/);
	}
	failed.state = "timed_out";
	failed.errorCode = "model_timeout";
	assert.match(render(), /分析超时/);
	failed.errorCode = "comparison_unsupported";
	assert.doesNotMatch(render(), /data-jump="retry"/);
	failed.errorCode = "model_timeout";
	detail.actions.rca = { read: true };
	assert.doesNotMatch(render(), /data-jump="retry"/);
	detail.actions.rca = { read: true, run: true };
	ev.observedAt = new Date(Date.now() - 31 * 60000).toISOString();
	assert.doesNotMatch(render(), /data-jump="retry"/);
	assert.match(render(), /核对与补采/);
});
