// Offline example. The permission picker, role editor, preview and validation are the Portal components.
import { renderPortalShell } from "../src/components/portal-shell.ts";
import { portalPages } from "../src/domain/page-registry.ts";
import { renderIdentityAdmin } from "../src/views/permissions/identity-admin.ts";
import { bindDefaultRoleWorkspace, handlePlatformClick, submitPlatform, updateScopeOptions } from "../src/views/permissions/platform-admin.ts";
import { bindPermissionCatalog, renderPermissionCatalog, projectPermissionCatalog } from "../src/views/permissions/permission-catalog.ts";
import catalog from "../../api/internal/permissions/catalog/catalog.json";

const root = document.getElementById("demo");
const originalPage = { ...portalPages["resource.datasources"] };
const roles = [
  { id: "platform", name: "平台管理", scopes: [{ environment: "development" }], grants: [
    { code: "diagnosis.discovery.clusters", scope: { environment: "testing" } },
    { code: "diagnosis.discovery.namespaces", scope: { environment: "testing" } },
  ] },
  { id: "system-admin", fixed: true, name: "系统管理员", scopes: [] },
  { id: "guest-readonly", fixed: true, name: "访客只读", scopes: [{ environment: "development" }] },
  ...["诊断观察员", "数据源维护员", "应用运维", "审计专员", "知识库编辑", "测试负责人", "集群管理员", "故障值班员", "业务线负责人", "容器平台研发", "监控值班员", "JVM 诊断员", "发布管理员", "生产巡检员", "研发只读"].map((name, i) => ({
    id: `role-${i}`, name, scopes: [{ environment: i % 2 ? "testing" : "development" }],
  })),
];
const groups = [{ id: "ops", name: "平台值班组", roles: ["platform", "role-0"], description: "日常故障排查" }];
const users = [{ id: "demo", username: "值班工程师", kind: "ldap", groups: ["ops"], roles: ["platform"], effective: [] }];
const clusters = ["development", "testing", "staging", "production"].map((environment, i) => ({
  environment, name: ["dev-k8s", "test-k8s", "stage-k8s", "prod-k8s"][i], id: `${environment}-01`,
}));
const data = {
  access: { groups, roles }, accounts: users, clusters: { items: clusters }, "permission-catalog": catalog,
  "business-lines": [{ id: "ops", name: "运维平台" }, { id: "shop", name: "交易平台" }],
  "namespace-business": { namespaces: ["monitoring","base","orders"].map(name => ({ name })), assigned: { monitoring: ["ops"], base: ["ops"], orders: ["shop"] } },
};
function simulateChange(change) {
  const { action, name, description, scopes, grants, roleIds } = change;
  const id = change.id || `demo-${Date.now()}`;
  const isRole = action.startsWith("role-");
  const list = isRole ? roles : groups;
  const item = list.find(row => row.id === id);
  const reject = message => new Response(message, { status: 409 });
  if (item?.fixed) return reject("预置角色不可修改。");
  if (action === "group-preview") return Response.json({ version: "demo", members: [], addsAdministrator: roleIds.includes("system-admin") });
  if (action === "role-save" || action === "group-save") {
    if (list.some(row => row.id !== id && row.name === name)) return reject("名称已使用。");
    const fields = isRole ? { id, name, scopes, grants } : { id, name, roles: roleIds, description };
    if (item) Object.assign(item, fields);
    else list.unshift(fields);
  } else if (item && action.endsWith("-delete")) {
    if (isRole ? groups.some(group => group.roles.includes(id)) || users.some(user => user.roles.includes(id)) :
      users.some(user => user.groups.includes(id))) return reject("仍有关联的账号或用户组，请先解除关联。");
    list.splice(list.indexOf(item), 1);
  } else return reject("此操作超出演示范围。");
  return Response.json([{ id }]);
}
window.fetch = async (path, options) => {
  if (options?.method === "POST") return simulateChange(JSON.parse(options.body));
  const name = path.split("?")[0].split("/").at(-1);
  return Object.hasOwn(data, name) ? Response.json(data[name]) : new Response("", { status: 404 });
};

let compact = false;
async function render() {
  const hash = ({ "#roles": "#/admin/access", "#groups": "#/admin/access/groups", "#catalog": "#/admin/access/catalog" })[location.hash] || location.hash || "#/admin/access";
  const directory = hash === "#/admin/access/catalog";
  const navigation = '<nav class="identity-nav access-workspace-tabs"><a href="#/admin/access">角色</a><a href="#/admin/access/groups">用户组</a><a href="#/admin/access/catalog" aria-current="page">权限目录</a></nav>';
  const content = await renderIdentityAdmin("access", {
    roleID: hash.endsWith("/groups") ? "groups" : undefined,
    superAdmin: true, administrator: true, auditContent: directory ? navigation + renderPermissionCatalog() : undefined,
  });
  root.innerHTML = renderPortalShell(content, {
    hash, identityAdmin: true, permissionCatalog: true, canChangePassword: true, auditRead: true, resourceAccess: { clusters: true },
  });
  root.querySelector(".portal-console").classList.toggle("sidebar-compact", compact);
  root.querySelector(".portal-actions").innerHTML = '<span>交互演示 · 仅本页有效</span><button class="button secondary" data-help>演示说明</button>';
  for (const link of root.querySelectorAll('a:not([href^="#/admin/access"])')) link.removeAttribute("href");
  if (directory) bindPermissionCatalog(root, projectPermissionCatalog(catalog), { roleLink: true });
  else bindDefaultRoleWorkspace(root);
}
root.addEventListener("change", updateScopeOptions);
root.addEventListener("submit", event => {
  event.preventDefault();
  if (event.target.matches("[data-platform]")) submitPlatform(event.target, event.submitter?.value, render);
});
root.addEventListener("click", event => {
  handlePlatformClick(event);
  if (event.target.closest("[data-help]")) document.querySelector("#help").showModal();
  if (event.target.closest("[data-sidebar-fold]")) {
    compact = !compact;
    root.querySelector(".portal-console").classList.toggle("sidebar-compact", compact);
  }
  if (event.target.closest(".portal-menu-toggle")) root.querySelector(".portal-layout").classList.toggle("menu-open");
  if (event.target.closest('a[href="#/admin/users"]')) {
    event.preventDefault();
    document.querySelector("#help").showModal();
  }
});
document.querySelector("#help").addEventListener("click", event => {
  const action = event.target.dataset.lab;
  if (!action) return;
  Object.assign(portalPages["resource.datasources"], action === "rename" ? { label: "采集数据源" } :
    action === "move" ? { parentId: "group.diagnosis.settings" } : originalPage);
  document.querySelector("#help").close();
  if (location.hash === "#/admin/access/catalog") render();
  else location.hash = "#/admin/access/catalog";
});
window.addEventListener("hashchange", render);
render();
