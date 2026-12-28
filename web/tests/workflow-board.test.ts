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
