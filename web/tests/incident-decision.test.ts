import assert from "node:assert/strict";
import test from "node:test";
import { decisionView } from "../src/views/diagnosis/incident-decision.ts";
import { qualityView } from "../src/views/diagnosis/decision-route.ts";

test("branch preview separates missing metrics and negative results, escapes custom rules", () => {
	const rule = {
		title: "<img>",
		source: "prometheus",
		match: "x",
		unit: "ratio",
		minimum: 0.2,
		next: "<script>test</script>",
	};
	const at = new Date().toISOString();
	const html = decisionView(
		{
			at,
			version: 0,
			excluded: [],
			branches: [
				{ rule, matched: [], below: [] },
				{ rule, matched: [], below: ["test"] },
			],
		},
		[
			{
				id: "test",
				kind: "metric",
				source: "prometheus",
				observedAt: at,
				collectedAt: at,
				state: "observed",
				summary: "0.1",
			},
		],
		(id) => `#/ref/${id}`,
	);
	assert.match(html, /草稿试算/);
	assert.match(html, /未达阈值/);
	assert.match(html, /缺少匹配证据/);
	assert.match(html, /#\/ref\/test/);
	assert.doesNotMatch(html, /<img>|<script>/);
});

test("acceptance uses all reviewed decisions, excludes pending and does not invent an empty rate", () => {
	const q = {
		runs: 5,
		reviewed: 0,
		accepted: 0,
		first: 0,
		verified: 0,
		failed: 0,
		rolledBack: 0,
	};
	assert.match(qualityView(q), /暂无评审/);
	const html = qualityView({
		...q,
		reviewed: 3,
		accepted: 2,
		first: 1,
		verified: 1,
	});
	assert.match(html, /66.7%/);
	assert.match(html, /待评审 2/);
	assert.match(html, /待验证 1/);
});
