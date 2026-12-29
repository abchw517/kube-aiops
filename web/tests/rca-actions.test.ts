import test from "node:test";
import assert from "node:assert/strict";
import {
	submission,
	fresh,
	singleFlight,
	progressDelay,
} from "../src/views/diagnosis/rca-actions.ts";
test("retry a lost response with the same key, not a subsequent deliberate run", async () => {
	const submit = submission("test");
	let first = "";
	await assert.rejects(
		submit("body", async (key) => {
			first = key;
			throw Error("dropped");
		}),
	);
	assert.equal(await submit("body", async (key) => key), first);
	assert.notEqual(await submit("body", async (key) => key), first);
});
test("tree reads share only pending work in the current instance", async () => {
	let calls = 0;
	const tree = singleFlight(async () => ++calls);
	const a = tree.get(),
		b = tree.get();
	tree.invalidate();
	assert.deepEqual(await Promise.all([a, b, tree.get()]), [1, 1, 2]);
	assert.equal(await tree.get(), 3);
});
test("temporary progress loss is bounded, access changes stop polling", () => {
	assert.equal(progressDelay(3, {}), 0);
	assert.equal(progressDelay(0, { status: 403 }), 0);
	assert.equal(progressDelay(1, { status: 503 }), 3000);
	assert.equal(fresh(new Date(0).toISOString(), 1800000), true);
	assert.equal(fresh(new Date(0).toISOString(), 1800001), false);
});
