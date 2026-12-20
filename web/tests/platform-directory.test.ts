import assert from "node:assert/strict";
import test from "node:test";
import {
	deliveryParams, deliveryReturn, investigationCommand,
	renderIntegrationDirectory,
} from "../src/views/integrations/platform-directory-model.ts";
const status = {
	tools: { database: 2 },
	channels: { wecom: 1 },
	runtimeEvidence: true,
	botConfigured: false,
	relay: "postgres" as const,
	incidentStorage: "sqlite",
};
test("configuration inventory never promotes configuration to verified live readiness", () => {
	const tool = renderIntegrationDirectory("#/resources/tools", status);
	assert.match(tool, /配置 2 条范围绑定/);
	assert.match(tool, /未配置/);
	assert.match(
		renderIntegrationDirectory("#/ai/bot", status),
		/尚未加载自建应用回调配置/,
	);
	assert.match(
		renderIntegrationDirectory("#/resources/storage", status),
		/通知队列：postgres/,
	);
	assert.match(
		renderIntegrationDirectory("#/resources/storage", status),
		/多实例主数据迁移尚未支持/,
	);
});
test("delivery filters only accept supported values", () => {
	assert.deepEqual(
		deliveryParams("#/admin/deliveries?page=2&limit=7&channel=wecom&ack=no"),
		{ page: 2, limit: 7, channel: "wecom", state: undefined, ack: "no" },
	);
	assert.deepEqual(
		deliveryParams("#/admin/deliveries?page=-2&limit=101&channel=invalid"),
		{
			page: 1,
			limit: 10,
			channel: undefined,
			state: undefined,
			ack: undefined,
		},
	);
});

test("delivery return only preserves supported directory fields", () => {
  assert.equal(deliveryReturn("page=2&limit=7&channel=local&ack=no&from=evil&return=https://evil.invalid"), "#/admin/deliveries?page=2&limit=7&channel=local&ack=no");
  assert.equal(deliveryReturn("limit=1e1&page=0xff"), "#/admin/deliveries?page=1&limit=10");
});
test("CLI builder keeps the original timestamp and rejects invalid arguments", () => {
  const args = ["webhook","source","id","2024-02-29T12:22:11.123456789+08:00","request"];
  assert.ok(investigationCommand(args)?.includes(args[3] ?? ""));
  for (const value of ["2025-02-29T12:22:11Z","2026-01-01T12:22:11+24:00","2025-02-20T12:22:11.1234567890Z"]) {
    assert.equal(investigationCommand(args.with(3,value)), undefined);
  }
  for (const bad of ["..","a'b","$(id)","a".repeat(254)]) assert.equal(investigationCommand(args.with(1,bad)), undefined);
  assert.equal(investigationCommand(args.with(0,"other")),undefined);
});
