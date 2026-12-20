import assert from "node:assert/strict";
import test from "node:test";
import {
	deliveryParams,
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
