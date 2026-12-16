import assert from "node:assert/strict";
import test from "node:test";
import { roleReferenceIndex, scopeDifference } from "../src/views/permissions/platform-scopes.ts";
import { renderPlatform } from "../src/views/permissions/platform-admin.ts";

test("super administrators can assign all direct roles while other administrators only read privileged LDAP accounts", async (t) => {
  t.mock.method(globalThis, "fetch", async (path: string) => Response.json(path.endsWith("/accounts") ? [{
    id: "ldap:reader", username: "reader", kind: "ldap", groups: [], roles: ["system-admin", "diagnosis-reader"],
    disabled: false, directoryDisabled: false, mustChangePassword: false, effective: null,
  }] : { groups: [], roles: [
    { id: "diagnosis-reader", name: "诊断观察员", scopes: [] },
    { id: "namespace-auditor", name: "命名空间审计员", scopes: [] },
    { id: "system-admin", name: "系统管理员", fixed: true, scopes: [] },
  ] }));

  const superView = await renderPlatform("users", undefined, true);
  assert.match(superView, /data-kind="ldap" data-account-name="reader" data-account-deletable="true"/);
  assert.match(superView, /全局管理与诊断查看/);
  assert.match(superView, /data-system-open="assign"/);
  assert.equal([...superView.matchAll(/name="roles" value="system-admin"/g)].length, 2);
  assert.match(superView, /管理员角色发生变更时，目标账号需重新登录/);
  assert.doesNotMatch(superView, /data-system-open="reset"/);

  const adminView = await renderPlatform("users", undefined, false);
  assert.match(adminView, /data-kind="ldap" data-account-name="reader" data-account-deletable="false"/);
  assert.match(adminView, /name="ids" value="ldap:reader" aria-label="选择 reader" disabled/);
  assert.match(adminView, /全局管理与诊断查看/);
  assert.match(adminView, /name="roles" value="diagnosis-reader"/);
  assert.match(adminView, /name="roles" value="namespace-auditor"/);
  assert.doesNotMatch(adminView, /name="roles" value="system-admin"|data-system-open="(?:assign|account-action|reset)"/);
});

test("role preview treats omitted and empty scope parts equally and counts each affected account once", () => {
  const dev = { environment: "development" };
  const a = { environment: "production", cluster: "shared", business: "cloud", namespace: "one" };
  const b = { ...a, namespace: "two" };
  assert.deepEqual(scopeDifference([dev, a], [{ ...dev, cluster: "" }, b, b]), { added: [b], removed: [a] });
  const references = roleReferenceIndex([
    { roles: ["reader"], groups: ["one", "two"] }, { roles: null, groups: ["two"] }, { roles: ["other"], groups: null },
  ], [{ id: "one", roles: ["reader"] }, { id: "two", roles: ["reader"] }]);
  assert.deepEqual(references("reader"), { direct: 1, groups: 2, affected: 2 });
  assert.deepEqual(references("other"), { direct: 1, groups: 0, affected: 1 });
  assert.deepEqual(references("missing"), { direct: 0, groups: 0, affected: 0 });
});

test("both role entry points share a single editor even with hundreds of roles", async (t) => {
  const roles = Array.from({ length: 500 }, (_, i) => ({
    id: `custom-${i}`, name: `角色 <${i}>`, scopes: [{ environment: "development" }],
    grants: [{ code: "system.audit.list", scope: {} }],
  }));
  const responses = new Map<string, unknown>([
    ["access", { roles, groups: [{ id: "ops", roles: ["custom-0"] }] }],
    ["accounts", [{ roles: ["custom-0"], groups: ["ops"] }]],
    ["clusters", { items: [{ id: "dev", name: "dev" }] }],
    ["business-lines", []],
    ["permission-catalog", { rows: [], modules: {} }],
  ]);
  t.mock.method(globalThis, "fetch", async (path: string) => Response.json(responses.get(path.split("/").at(-1) ?? "")));
  const html = await renderPlatform("access", undefined, true);
  assert.equal(html, await renderPlatform("access", "roles", true));
  assert.equal(html.match(/data-role-item=/g)?.length, 500);
  assert.equal(html.match(/data-role-record=/g)?.length, 500);
  assert.equal(html.match(/data-role-edit/g)?.length, 1);
  assert.equal(html.match(/data-role-catalog-host/g)?.length, 1);
  assert.match(html, /data-role-default="role:custom-0"/);
  assert.match(html, /直接关联 1 人 · 关联用户组 1 个 · 涉及账号 1 人/);
  assert.match(html, /角色 &lt;499&gt;/);
  assert.doesNotMatch(html, /角色 <499>|data-role-grant=/);
});
