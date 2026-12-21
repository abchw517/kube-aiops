import test from "node:test";
import assert from "node:assert/strict";
import { consoleDecision, describePolicy, parseConsoleNames } from "../src/views/diagnosis/java-console-rules.ts";

test("Arthas policy: exact command, ALL and priority", () => {
  const p = { blacklist: [], whitelist: [], revision: 0 };
  assert.equal(consoleDecision("sysprop", p).ok, true);
  const white = { ...p, whitelist: ["thread"] };
  assert.equal(consoleDecision("help", white).ok, true);
  const selective = { ...p, blacklist: ["thread"] };
  assert.equal(consoleDecision("THREAD -n 12", selective).ok, false);
  assert.equal(consoleDecision("threadpool", selective).ok, true);
  const mixed = { ...white, blacklist: ["thread", "ALL"] };
  assert.equal(consoleDecision("thread -n 12", mixed).why, "白名单放行");
  assert.equal(consoleDecision("jvm", mixed).ok, false);
  assert.equal(describePolicy(mixed).name, "仅放行白名单");
  assert.equal(describePolicy({ ...p, blacklist: ["ALL"] }).name, "全部禁止");
});
test("Console grammar preserves expressions and rejects invalid rules", () => {
  const p = { blacklist: [], whitelist: [], revision: 0 };
  assert.equal(consoleDecision("watch demo.Service submit '{params,  returnObj}' '#cost > 50' -n 1", p).ok, true);
  for (const command of ["jvm;stop", "thread | stop", "jvm\nstop", "jvm '", "ALL", "a".repeat(2049)])
    assert.equal(consoleDecision(command, p).ok, false);
  assert.deepEqual(parseConsoleNames("TRACE，thread、all", false).items, ["trace", "thread", "ALL"]);
  for (const s of ["ALL", "thread -n 3", "*"]) assert.ok(parseConsoleNames(s, true).error);
});

test("Memory table uses real output and escapes arbitrary text", async () => {
  const { renderConsoleOutput } = await import("../src/views/diagnosis/java-console.ts");
  const table = renderConsoleOutput("memory", "Memory used total max usage\nheap 32M 64M 128M 25.00%\nother 0K 0K - -");
  assert.match(table, /<progress max="100" value="25"/);
  assert.match(table, /32M/);
  assert.equal(renderConsoleOutput("memory", "<script>"), "<pre>&lt;script&gt;</pre>");
});
