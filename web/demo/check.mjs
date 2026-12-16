import assert from "node:assert/strict";

const [origin] = process.argv.slice(2);
async function get(path) {
	const response = await fetch(`${origin}${path}`, {
		signal: AbortSignal.timeout(8_000),
	});
	assert.equal(response.status, 200, path);
	return response;
}

const html = await (await get("/")).text();
assert.match(html, /<html lang="zh-CN">/);
assert.match(html, /name="kube-aiops-demo" content="true"/);
for (const extension of ["js", "css"]) {
	const path = [...html.matchAll(/\/assets\/portal-[A-Z0-9]+\.(?:js|css)/g)]
		.map(([match]) => match)
		.find((asset) => asset.endsWith(`.${extension}`));
	assert.ok(path, `missing hashed ${extension} asset`);
	await get(path);
}
await get("/readyz");

await get("/api/v1/clusters/local/namespaces");
const base = "/api/v1/diagnostics/incidents";
const data = await (await get(base)).json();
assert.equal(data.items.length, 2);
for (const item of data.items) {
	const detail = await (await get(`${base}/${item.id}`)).json();
	assert.equal(detail.incident.scope.namespace, item.scope.namespace);
}
assert.equal((await fetch(`${origin}/api/v1/findings`)).status, 410);
assert.equal((await fetch(origin + base, { method: "POST" })).status, 405);
console.log("Portal demo: native resources and incident fixtures passed");
