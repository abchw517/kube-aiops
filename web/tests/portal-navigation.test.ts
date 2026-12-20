import assert from "node:assert/strict";
import test from "node:test";
import { resolvePortalNavigation, type PortalNavigationState } from "../src/domain/portal-navigation.ts";

const state: PortalNavigationState = {
  hash: "#/diagnostics",
  demoMode: false,
  identityAdmin: false,
  permissionCatalog: false,
  auditRead: false,
  resourceAccess: { clusters: false, environments: true, "business-lines": false },
  wikiGovernance: false,
  mustChangePassword: false,
  canChangePassword: false,
  signedOut: false,
};

test("the resource landing page uses the first allowed page and leaves denied deep links unselected", () => {
  const landing = resolvePortalNavigation({ ...state, hash: "#/resources?x=1" });
  assert.equal(landing.title, "环境管理");
  assert.equal(landing.modules.find(({ active }) => active)?.href, "#/resources");
  assert.deepEqual(landing.groups.flatMap(({ links }) => links), [
    { href: "#/resources/environments", label: "环境管理", active: true },
  ]);
  const direct = resolvePortalNavigation({ ...state, hash: "#/resources/clusters" });
  assert.ok(direct.groups.every(({ links }) => links.every(({ active }) => !active)));
});

test("audit-only accounts can open audit, while a required password change hides workspaces", () => {
  const audit = resolvePortalNavigation({ ...state, hash: "#/admin/operations", auditRead: true });
  assert.equal(audit.modules.find(({ active }) => active)?.href, "#/admin/operations");
  assert.equal(audit.groups[0]?.links[0]?.label, "操作审计");
  const password = resolvePortalNavigation({ ...state, auditRead: true, mustChangePassword: true });
  assert.equal(password.title, "修改密码");
  assert.deepEqual(password.modules, []);
  assert.deepEqual(password.groups, []);
});

test("datasource access alone enables the resource landing page and keeps diagnostics free of datasource links", () => {
  const user = { ...state, resourceAccess: { clusters: false, environments: false, "business-lines": false, datasources: true } };
  const landing = resolvePortalNavigation({ ...user, hash: "#/resources?continue=opaque" });
  assert.equal(landing.title, "数据源管理");
  assert.deepEqual(landing.groups[0]?.links, [
    { href: "#/resources/datasources", label: "数据源管理", active: true },
  ]);
  const diagnostics = resolvePortalNavigation(user);
  assert.ok(diagnostics.modules.some(({ href }) => href === "#/resources"));
  assert.ok(diagnostics.groups.flatMap(({ links }) => links).every(({ label }) => label !== "数据源管理"));
});

test("Arthas 工作台 groups scoped destinations and highlights task detail", () => {
  const workbench = { ...state, hash: "#/diagnostics/java-runtime/workbench?session=123" };
  const allowed = resolvePortalNavigation({ ...workbench, javaRuntimeRead: true });
  const group = allowed.groups.find(({ label }) => label === "Arthas 工作台");
  assert.deepEqual(group?.links.map(({ label, active }) => [label, active]), [
    ["运行总览", false], ["JVM 实例", false], ["诊断任务", true], ["运行策略", false],
  ]);
  assert.equal(allowed.title, "诊断工作台");
  const admin = resolvePortalNavigation({ ...workbench, identityAdmin: true, javaRuntimeRead: true });
  assert.ok(admin.groups.flatMap(({ links }) => links).some(({ label }) => label === "识别规则"));
  assert.ok(resolvePortalNavigation(workbench).groups.every(({ label }) => label !== "Arthas 工作台"));
});

test("search and embedded navigation share the allowed pages across modules", () => {
  const nav = resolvePortalNavigation({ ...state, javaRuntimeRead: true, canChangePassword: true });
  const links = nav.allGroups.flatMap(group => group.links.map(link => link.href));
  assert.ok(links.includes("#/resources/environments"));
  assert.ok(links.includes("#/diagnostics/java-runtime/tasks"));
  assert.ok(links.includes("#/admin/password"));
  assert.ok(!links.includes("#/resources/clusters"));
  assert.ok(!links.includes("#/admin/users"));
  assert.ok(!links.includes("#/diagnostics/java-runtime/rules"));
  assert.ok(nav.groups.every(group => nav.allGroups.includes(group)));
  assert.deepEqual(resolvePortalNavigation({ ...state, signedOut: true }).allGroups, []);
  assert.deepEqual(resolvePortalNavigation({ ...state, mustChangePassword: true }).allGroups, []);
});

test("RCA selection and event investigation share a visible active navigation item", () => {
  for (const hash of ["#/diagnostics/rca?severity=P1", "#/diagnostics/incidents/abc/rca?run=123"]) {
    const menu = resolvePortalNavigation({...state,hash,incidentsAvailable:true});
    assert.deepEqual(menu.groups.flatMap(g=>g.links).filter(l=>l.active),
      [{href:"#/diagnostics/rca",label:"事件 RCA",active:true}]);
    const hidden = resolvePortalNavigation({...state,hash,incidentsAvailable:false});
    assert.ok(!hidden.groups.flatMap(g=>g.links).some(l=>l.href==="#/diagnostics/rca"));
  }
});

test("prototype configuration workspaces are only exposed to permitted accounts", () => {
  const admin=resolvePortalNavigation({...state,identityAdmin:true,incidentsAvailable:true,wikiGovernance:true,hash:"#/resources/tools"});
  const links=admin.allGroups.flatMap(group=>group.links);
  for(const href of ["#/resources/tools","#/resources/storage","#/ai/agent","#/ai/cli","#/ai/bot","#/admin/notification-channels","#/admin/deliveries","#/admin/health","#/wiki/import","#/wiki/sync"]) assert.ok(links.some(l=>l.href===href),href);
  assert.equal(admin.title,"工具接入");
  const reader=resolvePortalNavigation({...state,identityAdmin:false,incidentsAvailable:true,incidentRead:true,hash:"#/admin/deliveries"});
  assert.ok(reader.allGroups.flatMap(g=>g.links).some(l=>l.href==="#/admin/deliveries"&&l.active));
  assert.ok(!reader.allGroups.flatMap(g=>g.links).some(l=>l.href==="#/admin/notification-channels"));
});

test("governance and list access do not imply import, sync or detail rights", () => {
  const nav = resolvePortalNavigation({...state, identityAdmin:false, incidentsAvailable:true, wikiGovernance:true, hash:"#/wiki"});
  const links = nav.allGroups.flatMap(g => g.links.map(link => link.href));
  for (const path of ["#/wiki/import", "#/wiki/sync", "#/admin/deliveries", "#/diagnostics/topology"]) assert.ok(!links.includes(path), path);
  const sync = resolvePortalNavigation({...state, identityAdmin:false, wikiSync:true, hash:"#/wiki/sync"});
  assert.ok(sync.allGroups.flatMap(g => g.links).some(link => link.href === "#/wiki/sync" && link.active));
});
