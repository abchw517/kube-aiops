import test from "node:test";
import assert from "node:assert/strict";
import { renderIntegrationDirectory } from "../src/views/integrations/platform-directory-model.ts";

test("Bot manual resend is limited to recent unconfirmed final replies", () => {
	const current = Math.floor(Date.now() / 1000);
	const render = (
		state: string,
		kind = "final",
		attempts = 1,
		age = 0,
		send = 1,
	) =>
		renderIntegrationDirectory("#/ai/bot", {
			tools: {},
			channels: {},
			runtimeEvidence: false,
			botConfigured: false,
			relay: "local",
			incidentStorage: "sqlite",
			smartBot: { connected: 1, send },
			botDeliveries: [
				{
					id: "test",
					trace: "<name>",
					state,
					kind,
					attempts,
					received: current - age,
				},
			],
		});
	assert.match(render("unknown"), /data-bot-retry/);
	assert.match(render("failed"), /data-bot-retry/);
	for (const page of [
		render("pending"),
		render("accepted"),
		render("unknown", "accepted"),
		render("failed", "final", 5),
		render("unknown", "final", 2, 1801),
		render("failed", "final", 2, 0, 0),
	]) {
		assert.doesNotMatch(page, /data-bot-retry|<name>/);
	}
});
