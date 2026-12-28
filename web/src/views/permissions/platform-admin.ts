import { escapeHtml as h } from "../../components/html.ts";

import { auditLocation, auditRecordReference } from "./audit-data.ts";
import { roleReferenceIndex, scopeDifference, type Scope } from "./platform-scopes.ts";
import { bindPermissionCatalog, catalogSource, describePermission, grantKey, loadPermissionCatalog, permissionDescriptors,
  renderPermissionCatalog, selectedPermissions, updateCatalogGrants, type InterfaceGrant, type PermissionCatalog } from "./permission-catalog.ts";
type Role = { id: string; name: string; fixed?: boolean; scopes: Scope[] | null; grants?: InterfaceGrant[] };
type Group = { id: string; name: string; description?: string; roles: string[] | null };
type Account = {
  id: string; username: string; kind: string; disabled: boolean; directoryDisabled: boolean;
  mustChangePassword: boolean; groups: string[] | null; roles: string[] | null;
  administratorSources?: string[];
  lastLoginAt?: number;
  effective: (Scope & { sources: string[] })[] | null;
  effectiveGrants?: (InterfaceGrant & { sources: string[] })[];
};
type Access = { groups: Group[]; roles: Role[] };
type Entry = { id: string; name: string; environment?: string; blocked?: boolean };
type GroupPreview = {
  version: string;
  addsAdministrator: boolean;
  members: { id: string; username: string; eligible: boolean; before: string[] | null; after: string[] | null }[];
};
const systemAdministratorRole = "system-admin";
const environments: Record<string, string> = { development: "研发", testing: "测试", staging: "预发布", production: "生产" };
const kinds: Record<string, string> = { super: "超级管理员", administrator: "系统管理员", guest: "本地访客", ldap: "LDAP 员工" };

async function json<T>(path: string): Promise<T> {
  const response = await fetch(path);
  if (!response.ok) throw new Error("request failed");
  return await response.json() as T;
}
function admin<T>(name: string): Promise<T> {
  return json<T>(`/api/v1/admin/${name}`);
}

function options(entries: Entry[], selected = ""): string {
  return entries.map(({ id, name }) => `<option value="${h(id)}"${id === selected ? " selected" : ""}>${h(name)}</option>`).join("");
}

function submit(label: string, action = "", secondary = false): string {
  return `<button class="button${secondary ? " secondary" : ""}" type="submit" value="${action}">${label}</button>`;
}

function scopeText(scope: Scope): string {
  return [environments[scope.environment] ?? scope.environment, scope.cluster, scope.business, scope.namespace].filter(Boolean).map(h).join(" / ");
}

/** 管理员可来自 LDAP 账号的直接授权或用户组关联。 */
function hasAdministratorRole(user: Account): boolean {
  return user.kind === "administrator" || !!user.administratorSources?.length || user.roles?.includes(systemAdministratorRole) === true;
}

/** 仅超级管理员可以维护其他拥有管理员角色的账号。 */
function canManageAccount(user: Account, superAdmin: boolean): boolean {
  return user.kind !== "super" && (superAdmin || !hasAdministratorRole(user));
}

function effectivePermissions(user: Account, points = permissionDescriptors(null)): string {
  if (user.disabled || user.directoryDisabled || user.mustChangePassword) {
    return '<p class="system-notice">账号当前无法访问诊断数据。启用并完成所需的改密后，按关联角色生效。</p>';
  }
  if (user.kind === "super" || hasAdministratorRole(user)) {
    const sources = user.administratorSources?.length ? user.administratorSources : ["直接授予"];
    return `<div class="system-permission"><strong>全局管理与诊断查看</strong><ul>
      ${sources.map(source => `<li>${h(source)} → 系统管理员</li>`).join("")}</ul></div>`;
  }
  if (!user.effective?.length && !user.effectiveGrants?.length) return "<p>暂无生效权限。</p>";
  const display = (label: string, scope: Scope, sources: string[], location?: string) => `<div class="system-permission">
    <div class="system-card-heading"><strong>${h(label)}</strong><span class="system-badge">${sources.length} 条来源</span></div>
    <p>${location ? `${h(location)} · ` : ""}${scopeText(scope) || "该动作适用范围"}</p><ul>${sources.map(source => `<li>${h(source)}</li>`).join("")}</ul></div>`;
  return `<div class="system-permissions">${(user.effective ?? []).map(scope => display("历史诊断查看", scope, scope.sources)).join("")}
    ${(user.effectiveGrants ?? []).map(item => display(points.get(item.code)?.label ?? item.code, item.scope, item.sources, points.get(item.code)?.feature.location)).join("")}</div>`;
}

function accountAvatar(user: Account): string {
  return `<span class="system-avatar" aria-hidden="true">${h(Array.from(user.username)[0]?.toUpperCase())}</span>`;
}

function statusOf(user: Account): string {
  if (user.disabled) return "平台已停用";
  if (user.directoryDisabled) return "目录已停用";
  return user.mustChangePassword ? "待改密" : "正常";
}

function accountStatus(user: Account): string {
  const status = statusOf(user);
  return `<span class="system-badge account-status" data-account-status="${h(status)}">${h(status)}</span>`;
}

function tempPassword(): string {
  return '<label>临时密码<input name="password" type="password" autocomplete="new-password" minlength="12" maxlength="72" required></label>';
}

function editButton(label: string, target: string, secondary = false): string {
  return `<button type="button" class="button${secondary ? " secondary" : ""}" data-system-open="${h(target)}">${label}</button>`;
}

function editor(key: string, title: string, contents: string): string {
  return `<template data-system-editor="${h(key)}"><header class="system-dialog-header"><h2 id="system-dialog-title">${h(title)}</h2>
    <button type="button" class="button secondary" data-system-close>关闭</button></header>${contents}</template>`;
}

function operationForm(resource: string, id: string, fields: string, label: string, action: string): string {
  return `<form class="system-form" data-platform="${resource}" data-id="${h(id)}"><div class="system-editor-body">${fields}
    <p role="status" aria-live="polite"></p></div><footer class="system-dialog-footer">
    <button type="button" class="button secondary" data-system-close>取消</button>${submit(label, action)}</footer></form>`;
}

function choices(name: string, title: string, items: Entry[], selected: string[] | null = [], assignment = false): string {
  return `<fieldset class="system-choice-group"><legend>${title}</legend>
    ${items.length ? `<div class="system-choice-list">${items.map((item) => `<label${assignment ? ` data-assignment-choice data-associated="${selected?.includes(item.id) === true}"` : ""}><input type="checkbox"
      name="${name}" value="${h(item.id)}"${!assignment && selected?.includes(item.id) ? " checked" : ""}
      ${item.blocked ? ' disabled data-assignment-blocked' : ""}><span>${h(item.name)}</span>
      ${item.blocked ? '<small class="system-badge">仅超级管理员可分配</small>' : ""}
      ${assignment && selected?.includes(item.id) ? '<small class="system-badge">已关联</small>' : ""}</label>`).join("")}</div>` :
      "<p>暂无可选项。</p>"}</fieldset>`;
}

/** 直接角色分配依据操作者权限开放管理员角色。 */
function assignmentEditor(access: Access, superAdmin: boolean, account?: Account): string {
  const roles = superAdmin ? access.roles : access.roles.filter((role) => role.id !== systemAdministratorRole);
  const groups = access.groups.map(group => ({ ...group, blocked: !superAdmin && isAdministratorGroup(group) }));
  return editor(account ? "assign" : "batch", account ? "分配用户组或角色" : "批量授权 / 撤销",
    operationForm("accounts", account?.id ?? "", `
      <p data-assignment-target>${account ? h(account.username) : ""}</p>
      <div class="system-field-grid">
        <label>授权对象<select data-assignment-kind><option value="groups">用户组</option><option value="roles">直接角色</option></select></label>
        <label>操作<select data-assignment-mode><option value="add">授予</option><option value="remove">撤销</option></select></label>
      </div>
      <label>搜索可分配项<input type="search" data-assignment-search autocomplete="off" placeholder="搜索用户组或角色"></label>
      <div data-assignment-options="groups">${choices("groups", "选择用户组", groups, account?.groups, true)}</div>
      <div data-assignment-options="roles" hidden>${choices("roles", "选择直接角色", roles, account?.roles, true)}
        ${superAdmin ? "<p>管理员角色发生变更时，目标账号需重新登录。</p>" : ""}</div>
      <p data-assignment-empty hidden>没有可操作的关联。</p>
    `, "提交", "assignment"));
}

function canDeleteAccount(user: Account, superAdmin: boolean): boolean {
  return canManageAccount(user, superAdmin) && ["guest", "ldap", "administrator"].includes(user.kind);
}

function accountBinding(label: string, ids: string[] | null, items: Entry[], empty: string): string {
  return `<div class="account-binding"><dt>${label}</dt><dd>${ids?.length ?
    ids.map((id) => `<span class="system-badge">${h(items.find((item) => item.id === id)?.name ?? id)}</span>`).join("") :
    `<span class="account-binding-empty">${empty}</span>`}</dd></div>`;
}

function accountDetail(user: Account, access: Access, superAdmin: boolean, points: ReturnType<typeof permissionDescriptors>): string {
  const allowed = canManageAccount(user, superAdmin);
  const canAssign = allowed && user.kind === "ldap";
  const bindingAction = user.kind !== "ldap" ? "<small>本地账号通过预置角色获得权限。</small>" :
    canAssign ? "" : "<small>仅超级管理员可维护此账号的关联关系。</small>";
  const action = user.kind === "administrator" ? "delete" : user.disabled ? "enable" : "disable";
  const label = user.kind === "administrator" ? "删除系统管理员" : user.disabled ? "重新启用" : "停用账号";
  return `<section class="system-card system-detail" data-user-detail="${h(user.id)}">
    <header class="account-detail-header">
      <div class="system-user-cell">${accountAvatar(user)}<div class="account-identity"><h3>${h(user.username)}</h3><code>${h(user.id)}</code></div></div>
      <div class="account-detail-actions">${accountStatus(user)}<div class="system-actions">
        ${canAssign ? editButton("分配或撤销", "assign") : ""}
        ${allowed ? `<span data-destructive="${action !== "enable"}">${editButton(label, "account-action", true)}</span>
          ${user.kind !== "ldap" ? editButton("重置密码", "reset", true) : ""}` : ""}
        <a class="button secondary" href="${h(auditLocation({ account: user.id }))}">账号审计</a></div>
      </div>
    </header>
    ${allowed ? `
      ${editor("account-action", label, operationForm("accounts", user.id,
        `<p>确认${label.replace("账号", "")}「${h(user.username)}」？</p>`, "确认", action))}
      ${user.kind !== "ldap" ? editor("reset", "重置密码", operationForm("accounts", user.id, tempPassword(), "重置为临时密码", "reset")) : ""}
    ` : ""}
    <nav class="identity-nav" aria-label="用户详情"><button type="button" data-system-tab="effective" aria-pressed="true">生效权限</button>
      <button type="button" data-system-tab="bindings" aria-pressed="false">关联关系</button></nav>
    <div data-system-pane="effective"><h4>生效权限及来源</h4>${effectivePermissions(user, points)}</div>
    <div data-system-pane="bindings" hidden>
      <dl class="account-bindings">
        ${accountBinding("用户组", user.groups, access.groups, "未加入用户组")}
        ${accountBinding("直接角色", user.roles, access.roles, "未分配直接角色")}
      </dl>
      ${bindingAction ? `<footer class="account-bindings-footer">${bindingAction}</footer>` : ""}
    </div>
    ${canAssign ? assignmentEditor(access, superAdmin, user) : ""}
  </section>`;
}

async function renderAccounts(id: string | undefined, superAdmin: boolean): Promise<string> {
  const [users, access, catalog] = await Promise.all([admin<Account[]>("accounts"), admin<Access>("access"), loadPermissionCatalog().catch(() => null)]);
  const points = permissionDescriptors(catalog);
  const user = id ? users.find((item) => item.id === decodeURIComponent(id)) : users[0];
  const create = (kind: string, title: string) => editor(kind, title, operationForm("accounts", "",
    `<input type="hidden" name="kind" value="${kind}"><label>账号<input name="name" required maxlength="128" autocomplete="off"></label>
    ${tempPassword()}<p>账号使用临时密码登录后需修改密码。</p>`, title, "create"));
  const stats = [["平台账号", users.length], ["LDAP 员工", users.filter((item) => item.kind === "ldap").length],
    ["本地访客", users.filter((item) => item.kind === "guest").length]];
  return `<div class="platform-heading"><div><h2>用户管理</h2><p>管理账号生命周期，并核对每项访问权限的来源。</p></div><div class="system-actions">
    ${editButton("＋ 创建访客", "guest")}${superAdmin ? editButton("创建系统管理员", "administrator", true) : ""}
    </div></div>
    <div class="system-stats">${stats.map(([label, count]) => `<div class="system-card"><span>${label}</span><strong>${count}</strong></div>`).join("")}</div>
    <div class="system-user-layout"><section class="system-card">
    <div class="platform-filters system-field-grid">
      <label>搜索账号<input type="search" name="query" autocomplete="off" data-platform-filter="query" placeholder="输入账号名或身份…"></label>
      <label>账号类型<select data-platform-filter="kind"><option value="">全部类型</option>${options(Object.entries(kinds).map(([id,name]) => ({ id,name })))}</select></label>
      <label>账号状态<select data-platform-filter="status"><option value="">全部状态</option><option>正常</option><option>待改密</option><option>平台已停用</option><option>目录已停用</option></select></label>
    </div>
    <div class="account-selection" role="group" aria-label="选中账号操作">
      <div class="system-actions"><span aria-live="polite" data-platform-selected>已选 0 项</span>
        <button type="button" class="button" data-system-open="batch" data-platform-batch disabled>批量授权 / 撤销</button>
        <button type="button" class="button secondary" data-platform-clear disabled>取消选择</button>
      </div>
      <button type="button" class="button secondary catalog-danger" data-system-open="delete-account" data-platform-delete
        title="选择一个可删除的账号" disabled>删除用户</button>
    </div>
    <div class="catalog-table-wrap" role="region" aria-label="账号列表" tabindex="0"><table class="catalog-table account-table">
      <thead><tr><th scope="col"><input type="checkbox" data-platform-select-all aria-label="选择当前结果"${users.some((item) => canManageAccount(item, superAdmin)) ? "" : " disabled"}></th><th scope="col">账号</th><th scope="col">类型</th><th scope="col">状态</th><th scope="col">最近登录</th></tr></thead>
      <tbody>${users.map((item) => `<tr data-platform-row data-id="${h(item.id)}" data-kind="${h(item.kind)}" data-account-name="${h(item.username)}" data-account-deletable="${canDeleteAccount(item, superAdmin)}" data-status="${h(statusOf(item))}"${item.id === user?.id ? ' class="system-current-row"' : ""}><td><input type="checkbox" name="ids" value="${h(item.id)}" aria-label="选择 ${h(item.username)}"${canManageAccount(item, superAdmin) ? "" : " disabled"}></td>
        <td><div class="system-user-cell">${accountAvatar(item)}<div class="account-identity"><a href="#/admin/users/${encodeURIComponent(item.id)}">${h(item.username)}</a><br><small>${h(item.id)}</small></div></div></td>
        <td>${h(kinds[item.kind])}</td><td>${accountStatus(item)}</td>
        <td>${item.lastLoginAt ? h(new Date(item.lastLoginAt * 1000).toLocaleString("zh-CN")) : "—"}</td></tr>`).join("")}
      <tr data-platform-empty${users.length ? " hidden" : ""}><td colspan="5">暂无符合条件的账号。</td></tr></tbody></table></div><div class="catalog-bottom" data-platform-count>共 ${users.length} 个账号</div></section>
      <div data-account-detail-slot>${user ? accountDetail(user, access, superAdmin, points) : `<section class="system-card system-detail"><p>${id ? "账号不存在。" : "请选择一个账号。"}</p></section>`}</div>
    </div>
    ${users.filter((item) => item !== user).map((item) => `<template data-account-detail="${h(item.id)}">${accountDetail(item, access, superAdmin, points)}</template>`).join("")}
    ${assignmentEditor(access, superAdmin)}
    ${editor("delete-account", "删除用户", operationForm("accounts", "",
      '<p>确定删除<strong data-delete-name></strong>？</p><p class="system-notice" data-delete-impact></p>', "确认删除", "delete"))}
    ${create("guest", "创建访客")}${superAdmin ? create("administrator", "创建系统管理员") : ""}`;
}

function clusterScopeOptions(clusters: Entry[], current: string | undefined): string {
  const aliases: Record<string, string> = { ...Object.fromEntries(Object.keys(environments).map((id) => [id, id])),
    ...Object.fromEntries(Object.entries(environments).map(([id, label]) => [label, id])), dev: "development", test: "testing", prod: "production" };
  return clusters.map((cluster) => `<option value="${h(cluster.id)}" data-scope-env="${h(aliases[cluster.environment ?? ""] ?? "")}"
    ${cluster.id === current ? " selected" : ""}>${h(cluster.name)}</option>`).join("");
}

function scopeInputs(clusters: Entry[], businesses: Entry[]): string {
  return `<fieldset data-scope class="platform-scope" aria-label="选择授权范围">
    <label>环境<select name="environment">${options(Object.entries(environments).map(([id, name]) => ({ id, name })), "development")}</select></label>
    <label>集群<select name="cluster"><option value="">整个环境</option>${clusterScopeOptions(clusters, undefined)}</select></label>
    <label data-scope-business hidden>业务线<select name="business" disabled><option value="">请选择</option>${options(businesses)}</select></label>
    <div class="system-scope-namespaces"><fieldset class="system-choice-group"><legend>命名空间</legend>
      <div class="system-choice-list" data-scope-namespace></div>
      <label data-entire-cluster hidden><input type="checkbox" name="entireCluster" disabled>整个集群</label>
      <button type="button" class="button secondary" data-scope-retry hidden>重试加载</button>
    </fieldset></div>
  </fieldset>`;
}

function scopeRow(scope: Scope): string {
  return `<div class="system-scope-row" data-saved-scope="${h(JSON.stringify(scope))}">
    <span><strong>历史诊断查看</strong><br>${scopeText(scope)}</span><button type="button" class="button secondary" data-scope-remove>移除</button></div>`;
}

function isAdministratorGroup(group?: Group): boolean {
  return group?.roles?.includes(systemAdministratorRole) === true;
}

function editableGroup(group: Group | undefined, roles: Role[], members: Account[], superAdmin: boolean): string {
  const key = `group:${group?.id ?? ""}`;
  const administrator = isAdministratorGroup(group);
  const locked = administrator && !superAdmin;
  const groupRoles = `<fieldset class="system-choice-group"${locked ? " disabled" : ""}><legend>关联角色</legend>
    <div class="system-choice-list">${roles.map(role => {
      const admin = role.id === systemAdministratorRole;
      return `<label><input type="checkbox" name="roles" value="${h(role.id)}"${admin ? " data-group-admin" : ""}
        ${group?.roles?.includes(role.id) ? " checked" : ""}${admin && !superAdmin ? " disabled" : ""}>
        <span>${h(role.name)}</span>${admin ? ' <span class="system-badge" data-risk="高风险">全局管理</span>' : ""}</label>`;
    }).join("")}</div></fieldset>`;
  const fields = `<label>用户组名称<input name="name" required maxlength="128" value="${h(group?.name)}"${locked ? " readonly" : ""}></label>
    <label>用途<input name="description" maxlength="256" value="${h(group?.description)}"${locked ? " readonly" : ""}></label>
    ${groupRoles}${superAdmin ? "" : "<p>仅超级管理员可维护管理员组的角色与成员。</p>"}`;
  if (locked) return editor(key, "查看用户组", `<div class="system-editor-body system-form">${fields}</div>`);
  return editor(key, group ? "编辑用户组" : "新建用户组",
    `<form class="system-form" data-platform="access" data-id="${h(group?.id)}"
      data-group-original-admin="${administrator}" data-group-member-count="${members.length}" data-replace-group-roles>
      <div class="system-editor-body" data-group-draft>${fields}<div class="system-admin-impact" data-group-impact hidden></div></div>
      <div class="system-editor-body" data-group-preview hidden><h3 tabindex="-1">确认管理员角色变更</h3><div data-group-impact-result></div></div>
      <p class="system-editor-status" role="status" aria-live="polite"></p>
      <footer class="system-dialog-footer"><button type="button" class="button secondary" data-system-close>取消</button>
        <button type="button" class="button secondary" data-group-back hidden>返回编辑</button>
        <button type="submit" class="button" value="group-save" data-group-save>保存用户组</button>
        <button type="submit" class="button" value="group-save" data-group-confirm hidden disabled>确认保存</button></footer>
    </form>`);
}

async function renderAccess(tab: string | undefined, superAdmin: boolean): Promise<string> {
  const [access, clusters, businesses, users, catalog] = await Promise.all([
    admin<Access>("access"), json<{ items: Entry[] }>("/api/v1/clusters"), admin<Entry[]>("business-lines"), admin<Account[]>("accounts"),
    loadPermissionCatalog().catch(() => null),
  ]);
  const groups = tab === "groups";
  const references = roleReferenceIndex(users, access.groups);
  const points = permissionDescriptors(catalog);
  const membersOf = (group: Group) => users.filter(user => user.groups?.includes(group.id));
  const canEditGroup = (group: Group) => superAdmin || !isAdministratorGroup(group);
  const groupMembers = (group: Group) => editor(`group-members:${group.id}`, "成员生效权限", `<div class="system-editor-body">
    <h3>${h(group.name)}</h3>${membersOf(group).map(user => `<div class="system-permission">
      <a href="#/admin/users/${encodeURIComponent(user.id)}">${h(user.username)}</a>${effectivePermissions(user, points)}</div>`).join("") || "<p>暂无成员。</p>"}</div>`);
  const roleEditor = editor("role:", "新建角色",
      `<form class="system-form" data-platform="access" data-id="" data-role-edit data-role-original="null">
        <p class="system-editor-status" role="status" aria-live="polite"></p>
        <div class="system-editor-body" data-role-draft>
          <div class="role-workspace-actions">
            <label>角色名称<input name="name" required maxlength="128"></label>
            <button type="button" class="pc-link role-jump" data-role-jump=".role-grant-panel">数据范围与清单 ↓</button>
            ${submit("预览并保存", "role-preview")}
          </div>
          <section class="role-operation-panel" aria-label="选择接口权限">
            <h3 class="role-section-title">选择接口权限</h3>
            <div data-role-catalog-host></div>
          </section>
          <section class="role-grant-panel" aria-label="授权清单">
            <div class="role-panel-head"><h3>数据范围</h3>
              <button type="button" class="pc-link role-jump" data-role-jump=".role-operation-panel">返回权限 ↑</button></div>
            <label data-role-scope-kind hidden>本次添加的范围类型
              <select aria-label="本次添加的范围类型" disabled></select>
            </label>
            ${scopeInputs(clusters.items, businesses)}
            <fieldset data-host-scope hidden>
              <legend>Zabbix 主机范围</legend>
              <label>环境<select name="hostEnvironment">${options(Object.entries(environments).map(([id, name]) => ({ id, name })))}</select></label>
              <label>业务线<select name="hostBusiness"><option value="">请选择</option>${options(businesses)}</select></label>
              <button type="button" class="button secondary" data-host-add-grants>添加 Zabbix 主机授权</button>
            </fieldset>
            <div class="role-scope-actions"><button type="button" class="button" data-role-add-grants disabled>添加到授权清单</button>
            <details><summary>历史诊断范围</summary>
            <button type="button" class="button secondary" data-scope-add>添加历史诊断范围</button>
            <button type="button" class="button secondary" data-scope-add="preview">添加历史诊断范围并预览</button></details></div>
            <p data-role-grant-status role="status"></p>
            <div class="role-panel-head"><h3>授权清单 <small data-grant-count></small></h3></div>
            <input type="search" data-grant-query aria-label="搜索授权清单" placeholder="搜索权限、编码或范围">
            <div class="role-grant-list" role="region" aria-label="已加入的授权" tabindex="0">
            <div data-scope-list></div>
            <div data-role-grants></div>
            <p class="system-scope-empty">尚未添加权限范围。</p>
            <p data-grant-empty hidden>没有匹配的授权。</p></div>
          </section>
        </div>
        <div class="system-editor-body" data-role-preview hidden>
          <h3 tabindex="-1">核对角色变更</h3>
          <p class="system-notice" data-role-impact>直接关联 0 人 · 关联用户组 0 个 · 涉及账号 0 人（去重）</p>
          <div data-role-diff></div>
        </div>
        <footer class="system-dialog-footer" data-role-review-actions hidden>
          <button type="button" class="button secondary" data-role-back hidden>返回编辑</button>
          <button class="button" type="submit" value="role-save" hidden disabled>确认保存</button>
        </footer>
      </form>`);
  const remove = (item: Entry, kind: "group" | "role") => editor(`remove:${item.id}`, "确认删除",
    operationForm("access", item.id, `<p>确定删除「${h(item.name)}」？存在引用时会保留该条目。</p>`, "确认删除", `${kind}-delete`));
  const headers = ["用户组", "关联角色", "成员", "操作"];
  const rows = groups ? access.groups.map((group) => `<tr><td><strong>${h(group.name)}</strong><br><small>${h(group.description)}</small></td>
    <td><div class="system-actions">${group.roles?.map((id) => {
      const role = access.roles.find((item) => item.id === id);
      return role ? `<button type="button" class="account-role-link" data-system-open="role:${h(role.id)}">${h(role.name)}</button>` : h(id);
    }).join("") || "—"}</div></td><td>${membersOf(group).length} 人</td>
    <td><div class="system-actions">${editButton(canEditGroup(group) ? "编辑" : "查看", `group:${group.id}`, true)}
    ${editButton("查看成员权限", `group-members:${group.id}`, true)}
    ${canEditGroup(group) ? editButton("删除", `remove:${group.id}`, true) : ""}</div></td></tr>`)
    : [];
  const firstRole = access.roles.find(role => !role.fixed) ?? access.roles[0];
  const chooser = `<aside class="role-picker" data-access-list aria-label="角色列表">
    <div class="role-picker-heading"><h2>角色 <small data-role-count>${access.roles.length}</small></h2>
      <button type="button" class="pc-link" data-role-toggle aria-expanded="false">切换角色</button>${editButton("＋ 新建角色", "role:", true)}</div>
    <input type="search" aria-label="搜索角色" data-role-search placeholder="搜索角色名称">
    <div class="role-types" role="group" aria-label="角色类型">
      <button type="button" data-role-type="" aria-pressed="true">全部</button>
      <button type="button" data-role-type="custom" aria-pressed="false">自定义</button>
      <button type="button" data-role-type="fixed" aria-pressed="false">预置</button>
    </div>
    <ul>${access.roles.map(role => `<li data-role-item="${h(role.name)}" data-role-kind="${role.fixed ? "fixed" : "custom"}">
      <button type="button" class="role-picker-item" data-system-open="role:${h(role.id)}">${h(role.name)}
        <small>${role.fixed ? "预置角色" : `${(role.scopes?.length ?? 0) + (role.grants?.length ?? 0)} 项授权`} · ${references(role.id).direct + references(role.id).groups} 处引用</small></button>
       ${role.fixed ? "" : `<button class="role-remove-link" type="button" aria-label="删除角色 ${h(role.name)}" title="删除角色" data-system-open="remove:${h(role.id)}"><svg aria-hidden="true" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/></svg></button>`}</li>`).join("")}</ul>
    <p data-role-search-empty hidden>没有匹配的角色。</p></aside>`;
  const list = `<div class="catalog-table-wrap" data-access-list role="region" aria-label="用户组列表" tabindex="0"><table class="catalog-table">
    <thead><tr>${headers.map((title) => `<th scope="col">${title}</th>`).join("")}</tr></thead><tbody>
    ${rows.join("") || '<tr><td colspan="4">暂无用户组。</td></tr>'}</tbody></table></div>`;
  return `<nav class="identity-nav access-workspace-tabs" aria-label="权限管理">
      <a href="#/admin/access"${groups ? "" : ' aria-current="page"'}>角色</a>
      <a href="#/admin/access/groups"${groups ? ' aria-current="page"' : ""}>用户组</a>
      <a href="#/admin/access/catalog">权限目录</a>
    </nav>
    ${!groups ? `<section class="role-access-workspace" data-role-picker>${chooser}
      <div data-role-workspace data-role-default="role:${h(firstRole?.id)}"><p class="role-empty">选择角色查看权限，或新建角色。</p></div></section>` : `<section class="system-card">
      <div class="platform-heading"><div class="system-actions">${editButton("＋ 新建用户组", "group:")}</div></div>
      ${list}<div data-role-workspace></div></section>`}
    ${groups ? editableGroup(undefined, access.roles, [], superAdmin) + access.groups.map(group =>
      editableGroup(group, access.roles, membersOf(group), superAdmin) + groupMembers(group) + (canEditGroup(group) ? remove(group, "group") : "")).join("") : ""}
    ${catalogSource(catalog)}${roleEditor}
    ${access.roles.map(role => {
      if (role.fixed) return editor(`role:${role.id}`, role.name,
        `<div class="system-editor-body"><p class="system-notice">预置角色的权限固定，始终禁止删除。</p>${role.scopes?.map((scope) => `<p>历史诊断查看 · ${scopeText(scope)}</p>`).join("") || "<p>管理系统与全局诊断</p>"}</div>`);
      const refs = references(role.id);
      return `<template data-system-editor="role:${h(role.id)}" data-role-record="${h(JSON.stringify(role))}"
        data-role-impact="直接关联 ${refs.direct} 人 · 关联用户组 ${refs.groups} 个 · 涉及账号 ${refs.affected} 人（去重）"></template>` +
        (groups ? "" : remove(role, "role"));
    }).join("")}`;
}

export function renderPlatform(resource: string, id: string | undefined, superAdmin: boolean): Promise<string> {
  if (resource === "users") return renderAccounts(id, superAdmin);
  return renderAccess(id, superAdmin);
}

function platformStatus(form: HTMLFormElement): HTMLElement | null {
  return form.querySelector<HTMLElement>(".system-editor-status") ?? form.querySelector<HTMLElement>('[role="status"]');
}

export async function submitPlatform(form: HTMLFormElement, action: string, reload: () => void): Promise<void> {
  const status = platformStatus(form);
  const dialog = form.closest<HTMLDialogElement>("dialog");
  if (!status || dialog?.hasAttribute("aria-busy")) return;
  const buttons = [...form.querySelectorAll<HTMLButtonElement>('button[type="submit"]:not(:disabled)')];
  if (action === "role-preview") {
    previewRole(form);
    return;
  }
  if (action === "role-save" && form.querySelector<HTMLElement>("[data-role-preview]")?.hidden !== false) return;
  const data = new FormData(form);
  const groupEditor = form.hasAttribute("data-replace-group-roles");
  if (groupEditor && groupAdministratorChanged(form) && !form.dataset.groupPreviewVersion) {
    await previewGroup(form, data);
    return;
  }
  if (action === "assignment") {
    const group = form.querySelector<HTMLSelectElement>("[data-assignment-kind]")?.value === "groups";
    const remove = form.querySelector<HTMLSelectElement>("[data-assignment-mode]")?.value === "remove";
    action = group ? (remove ? "leave" : "join") : (remove ? "revoke" : "grant");
  }
  const values = data.getAll(action === "join" || action === "leave" ? "groups" : "roles");
  const ids = data.getAll("ids");
  if ((!form.dataset.id && ["join", "leave", "grant", "revoke"].includes(action) && !ids.length) ||
      (["join", "leave", "grant", "revoke", "group-roles-add", "group-roles-remove"].includes(action) && !values.length)) {
    status.textContent = "请选择目标及授权项。";
    return;
  }
  const scopes = savedScopes(form);
  const grants = savedGrants(form);
  if (action === "role-save" && scopes.length === 0 && grants.length === 0) {
    status.textContent = "请添加至少一项授权范围。";
    return;
  }
  for (const button of buttons) button.disabled = true;
  dialog?.setAttribute("aria-busy", "true");
  status.textContent = "正在保存…";
  try {
    const response = await fetch(`/api/v1/admin/${form.dataset.platform}`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action, id: form.dataset.id, ids, values, scopes,
        previousRole: action === "role-save" ? originalRole(form) : undefined,
        grants: action === "role-save" && form.querySelector("[data-pc-root]") ? grants : undefined,
        roleIds: groupEditor ? data.getAll("roles") : undefined,
        groupPreview: groupEditor ? form.dataset.groupPreviewVersion : undefined,
        name: data.get("name") ?? "", description: data.get("description") ?? "", kind: data.get("kind") ?? "", password: data.get("password") ?? "" }),
    });
    if (!response.ok) {
      if (response.status === 409 && groupEditor && form.dataset.groupPreviewVersion) showGroupPreview(form, false);
      status.textContent = (await response.text()).trim() || "操作失败。";
      return;
    }
    const results = await response.json() as { id: string; reason?: string }[];
    if (action === "role-save" && results.some(result => result.reason)) {
      status.textContent = results.map(result => result.reason).filter(Boolean).join("；");
      return;
    }
    if (dialog && (["join", "leave", "grant", "revoke", "role-save", "group-save"].includes(action) || action.startsWith("group-roles"))) {
      if (action === "role-save") dialog.dataset.savedRole = "true";
      const auditReference = auditRecordReference(response.headers.get("X-Operation-Audit-Ref"));
      const title = dialog.querySelector("#system-dialog-title");
      if (title) title.textContent = action === "role-save" ? "角色保存结果" : action === "group-save" ? "用户组保存结果" : "授权操作结果";
      const savedName = action === "group-save" || action === "role-save" ? String(data.get("name") ?? "") : "";
      const roleAccounts = action === "role-save" ? `<p>权限按角色关联生效。可在用户管理中为 LDAP 员工分配角色，或通过用户组授予。</p>` : "";
      form.outerHTML = `<div class="system-editor-body"><div class="catalog-table-wrap"><table class="catalog-table">
        <thead><tr><th>${groupEditor ? "用户组" : "账号或角色"}</th><th>结果</th><th>说明</th></tr></thead>
        <tbody>${results.map(({ id, reason }) => `<tr><td>${h(savedName || id)}</td><td><span class="system-badge" data-audit-result="${reason ? "失败" : "成功"}">
          ${reason ? "失败" : "成功"}</span></td><td>${h(reason || (action === "role-save" ? "已保存角色与授权范围" : "已更新关联关系"))}</td></tr>`).join("")}</tbody>
        </table></div>${roleAccounts}</div><footer class="system-dialog-footer">
        <button class="button${auditReference ? " secondary" : ""}" type="button" data-system-close>完成并刷新</button>
        ${action === "role-save" ? '<a class="button secondary" href="#/admin/users">前往用户管理</a>' : ""}
        ${auditReference ? `<a class="button" href="${h(auditLocation({ record: auditReference }))}">查看本次审计</a>` : ""}</footer>`;
      const hash = window.location.hash;
      const savedRole = action === "role-save" && dialog.closest("[data-role-picker]") ? results[0]?.id : undefined;
      const afterClose = () => {
        // A close event queued by a previous editor can arrive after this result opens.
        if (dialog.open) return;
        dialog.removeEventListener("close", afterClose);
        if (!dialog.isConnected || window.location.hash !== hash) return;
        if (savedRole) {
          const params = new URLSearchParams(hash.split("?")[1]);
          params.set("role", savedRole);
          const target = `#/admin/access?${params}`;
          if (target !== hash) {
            window.location.hash = target;
            return;
          }
        }
        if (form.dataset.id && hash.startsWith("#/admin/users")) {
          const detail = `#/admin/users/${encodeURIComponent(form.dataset.id)}`;
          if (detail !== hash) {
            window.location.hash = detail;
            return;
          }
        }
        reload();
      };
      dialog.addEventListener("close", afterClose);
      dialog.querySelector<HTMLButtonElement>("footer [data-system-close]")?.focus();
    } else if (action === "role-delete") {
      dialog?.close("deleted");
      if (new URLSearchParams(window.location.hash.split("?")[1]).get("role") === form.dataset.id) {
        updateRoleLocation("");
      }
      reload();
    } else if (action === "delete" && window.location.hash !== "#/admin/users") {
      dialog?.close();
      window.location.hash = "#/admin/users";
    } else { dialog?.close(); reload(); }
  } catch {
    status.textContent = "请求失败，请重试。";
  } finally {
    const password = form.querySelector<HTMLInputElement>('[name="password"]');
    if (password) password.value = "";
    dialog?.removeAttribute("aria-busy");
    for (const button of buttons) button.disabled = button.hidden;
  }
}

function groupAdministratorChanged(form: HTMLFormElement): boolean {
  const selected = form.querySelector<HTMLInputElement>("[data-group-admin]");
  return !!selected && !selected.disabled && selected.checked !== (form.dataset.groupOriginalAdmin === "true");
}

function updateGroupNotice(form: HTMLFormElement, adding: boolean): void {
  const notice = form.querySelector<HTMLElement>("[data-group-impact]");
  if (!notice) return;
  notice.hidden = !groupAdministratorChanged(form);
  const members = Number(form.dataset.groupMemberCount ?? 0);
  notice.textContent = `${adding ? "将关联全局管理角色" : "将撤销组的全局管理角色"}。当前成员 ${members} 人。${
    adding && members === 0 ? "后续加入的符合条件的 LDAP 员工将继承系统管理员。" : "保存前将显示受影响成员及其他授权来源。"}`;
}

function showGroupPreview(form: HTMLFormElement, showing: boolean): void {
  const draft = form.querySelector<HTMLElement>("[data-group-draft]");
  const preview = form.querySelector<HTMLElement>("[data-group-preview]");
  const save = form.querySelector<HTMLButtonElement>("[data-group-save]");
  const confirm = form.querySelector<HTMLButtonElement>("[data-group-confirm]");
  const back = form.querySelector<HTMLButtonElement>("[data-group-back]");
  if (!draft || !preview || !save || !confirm || !back) return;
  draft.hidden = showing;
  preview.hidden = confirm.hidden = confirm.disabled = back.hidden = !showing;
  save.hidden = save.disabled = showing;
  if (showing) preview.querySelector("h3")?.focus();
  else {
    delete form.dataset.groupPreviewVersion;
    platformStatus(form)?.replaceChildren();
    save.focus();
  }
}

async function previewGroup(form: HTMLFormElement, data: FormData): Promise<void> {
  const dialog = form.closest("dialog");
  const status = platformStatus(form);
  const result = form.querySelector("[data-group-impact-result]");
  if (!dialog || !status || !result || !form.reportValidity()) return;
  dialog.setAttribute("aria-busy", "true");
  status.textContent = "正在获取成员影响…";
  try {
    const response = await fetch("/api/v1/admin/access", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action: "group-preview", id: form.dataset.id, name: data.get("name"),
        description: data.get("description"), roleIds: data.getAll("roles") }),
    });
    if (!response.ok) {
      status.textContent = (await response.text()).trim() || "暂时无法核对成员。";
      return;
    }
    const preview = await response.json() as GroupPreview;
    const eligible = preview.members.filter(member => member.eligible);
    const changed = eligible.filter(member => !!member.before?.length !== !!member.after?.length);
    const retained = eligible.filter(member => member.before?.length && member.after?.length);
    result.innerHTML = `<div class="system-admin-impact">
      <p><strong>${preview.addsAdministrator ? "将关联系统管理员" : "将取消关联系统管理员"}</strong></p>
      <p>当前成员 ${preview.members.length} 人 · ${preview.addsAdministrator ? "新增管理员" : "失去管理员"} ${changed.length} 人 · 另有 ${retained.length} 人保留管理员来源。</p>
      ${preview.members.length < 1 && preview.addsAdministrator ? "<p>后续加入的符合条件的 LDAP 员工将继承系统管理员。</p>" : ""}
      ${preview.members.length > eligible.length ? `<p>另有 ${preview.members.length - eligible.length} 人当前处于停用或待改密状态。</p>` : ""}
      ${changed.length ? `<p>受影响成员需重新登录 · ${changed.map(member => h(member.username)).join("、")}</p>` : ""}
      ${retained.length ? `<ul>${retained.map(member => `<li>${h(member.username)} · 保存后来源 ${h(member.after?.join("、"))}</li>`).join("")}</ul>` : ""}
      </div>`;
    form.dataset.groupPreviewVersion = preview.version;
    status.textContent = "";
    showGroupPreview(form, true);
  } catch {
    status.textContent = "获取成员影响失败，请重试。";
  } finally {
    dialog.removeAttribute("aria-busy");
  }
}

// Keep an existing saved-role link accurate without navigating away from in-memory drafts.
function updateRoleLocation(id: string): void {
  const [path, query] = window.location.hash.split("?");
  const params = new URLSearchParams(query);
  if (!params.has("role")) return;
  if (id) params.set("role", id);
  else params.delete("role");
  window.history.replaceState(window.history.state, "", params.size ? `${path}?${params}` : path);
}

export function bindDefaultRoleWorkspace(root: HTMLElement): void {
  const panel = root.querySelector<HTMLElement>(".identity-panel:has([data-role-default])");
  const key = panel?.querySelector<HTMLElement>("[data-role-default]")?.dataset.roleDefault;
  if (!panel) return;
  const requested = new URLSearchParams(window.location.hash.split("?")[1]).get("role");
  const selected = requested ? `role:${requested}` : key ?? "role:";
  const picker = panel.querySelector<HTMLElement>(".role-picker");
  const active = picker?.querySelector<HTMLElement>(`.role-picker-item[data-system-open="${CSS.escape(selected)}"]`);
  if (requested && !active) {
    const empty = panel.querySelector(".role-empty");
    if (empty) empty.textContent = "角色不存在或已不可见，请重新选择。";
  } else {
    openPlatformEditor(panel, selected);
    active?.scrollIntoView({ block: "nearest" });
  }
  const search = panel.querySelector<HTMLInputElement>("[data-role-search]");
  const toggle = panel.querySelector<HTMLButtonElement>("[data-role-toggle]");
  const types = panel.querySelectorAll<HTMLButtonElement>("[data-role-type]");
  const filter = () => {
    const query = search?.value.trim().toLowerCase();
    const type = panel.querySelector<HTMLElement>("[data-role-type][aria-pressed=true]")?.dataset.roleType;
    let visible = 0;
    for (const row of panel.querySelectorAll<HTMLElement>("[data-role-item]")) {
      row.hidden = Boolean((type && type !== row.dataset.roleKind) || (query && !row.dataset.roleItem?.toLowerCase().includes(query)));
      if (!row.hidden) visible++;
    }
    const total = panel.querySelector("[data-role-count]");
    if (total) total.textContent = String(visible);
    const empty = panel.querySelector<HTMLElement>("[data-role-search-empty]");
    if (empty) empty.hidden = visible > 0;
  };
  search?.addEventListener("input", filter);
  for (const type of types) type.addEventListener("click", () => {
    for (const item of types) item.setAttribute("aria-pressed", String(item === type));
    filter();
  });
  toggle?.addEventListener("click", () => {
    const expanded = toggle.getAttribute("aria-expanded") !== "true";
    toggle.setAttribute("aria-expanded", String(expanded));
    toggle.textContent = expanded ? "收起列表" : "切换角色";
    if (expanded) search?.focus();
  });
}

const roleDrafts = new WeakMap<HTMLElement, Map<string, DocumentFragment>>();
const nextRoleOpen = new WeakMap<HTMLElement, { key: string; opener: HTMLButtonElement }>();

function openPlatformEditor(panel: HTMLElement, key: string, opener?: HTMLButtonElement): void {
  const dialog = panel.querySelector<HTMLDialogElement>("[data-system-dialog]");
  if (!dialog || dialog.open) return;
  const record = panel.querySelector<HTMLTemplateElement>(`template[data-system-editor="${CSS.escape(key)}"]`);
  const template = record?.hasAttribute("data-role-record")
    ? panel.querySelector<HTMLTemplateElement>('template[data-system-editor="role:"]') : record;
  if (template) {
    dialog.classList.toggle("system-role-dialog", key.startsWith("role:"));
    delete dialog.dataset.savedRole;
    const picker = panel.querySelector("[data-role-picker]");
    const cached = roleDrafts.get(panel)?.get(key);
    roleDrafts.get(panel)?.delete(key);
    dialog.replaceChildren(cached ?? template.content.cloneNode(true));
    if (key === "batch") {
      const form = dialog.querySelector("form");
      const selected = [...panel.querySelectorAll<HTMLInputElement>('[data-platform-row]:not([hidden]) input[name="ids"]:checked:not(:disabled)')];
      if (!form || !selected.length) return;
      for (const account of selected) {
        const hidden = document.createElement("input");
        hidden.type = "hidden";
        hidden.name = "ids";
        hidden.value = account.value;
        form.append(hidden);
      }
      const status = form.querySelector("[data-assignment-target]");
      if (status) status.textContent = `已选 ${selected.length} 个账号`;
    }
    if (key === "delete-account") {
      const row = selectedAccountForDeletion(panel);
      const form = dialog.querySelector("form");
      const label = form?.querySelector("[data-delete-name]");
      const impact = form?.querySelector("[data-delete-impact]");
      const box = row?.querySelector<HTMLInputElement>('input[name="ids"]');
      if (!row || !form || !label || !impact || !box) return;
      form.dataset.id = box.value;
      label.textContent = `「${row.dataset.accountName}」`;
      impact.textContent = row.dataset.kind === "ldap" ?
        "删除后会立即结束已有会话并收回平台权限。该员工将无法通过原 LDAP 身份再次登录本系统，公司目录账号不受影响。" :
        "删除后会立即结束已有会话并移除该账号及其权限关联。此操作不可撤销。";
      form.querySelector('button[type="submit"]')?.classList.add("catalog-danger-fill");
    }
    const assignment = dialog.querySelector<HTMLFormElement>("form:has([data-assignment-kind])");
    if (assignment) updateAssignmentOptions(assignment);
    const roleForm = dialog.querySelector<HTMLFormElement>("[data-role-edit]");
    const source = panel.querySelector<HTMLElement>("[data-pc-source]")?.dataset.catalog;
    dialog.oncancel = (event) => {
      if (dialog.hasAttribute("aria-busy")) event.preventDefault();
      else if (roleForm?.isConnected && dialog.matches(":modal")) {
        event.preventDefault();
        showRolePreview(roleForm, false);
      }
    };
    if (roleForm && !cached) {
      const search = roleForm.querySelector<HTMLInputElement>("[data-grant-query]");
      search?.addEventListener("input", () => filterGrantList(roleForm));
      search?.addEventListener("keydown", event => {
        if (event.key === "Enter") event.preventDefault();
      });
      const role = record?.dataset.roleRecord ? JSON.parse(record.dataset.roleRecord) as Role : undefined;
      if (role) {
        const title = dialog.querySelector("#system-dialog-title");
        const name = roleForm.querySelector<HTMLInputElement>('[name="name"]');
        const impact = roleForm.querySelector("[data-role-impact]");
        const scopes = roleForm.querySelector("[data-scope-list]");
        if (title) title.textContent = `编辑角色 · ${role.name}`;
        if (name) name.defaultValue = role.name;
        if (impact) impact.textContent = record?.dataset.roleImpact ?? "";
        if (scopes) scopes.innerHTML = (role.scopes ?? []).map(scopeRow).join("");
        roleForm.dataset.id = role.id;
        roleForm.dataset.roleOriginal = JSON.stringify(role);
      }
      const grants = role?.grants ?? [];
      if (source) mountRoleCatalog(roleForm, JSON.parse(source) as PermissionCatalog, grants);
      else {
        const list = roleForm.querySelector("[data-role-grants]");
        if (list) list.innerHTML = grants.map(grant => grantRow(grant, undefined, true, false)).join("");
        filterGrantList(roleForm);
        showRoleCatalogRetry(roleForm);
      }
    }
    if (roleForm && cached && source && roleForm.querySelector("[data-role-catalog-retry]")) {
      mountRoleCatalog(roleForm, JSON.parse(source) as PermissionCatalog);
    }
    if (roleForm || (picker && key.startsWith("role:"))) {
      const workspace = panel.querySelector<HTMLElement>("[data-role-workspace]");
      const list = panel.querySelector<HTMLElement>("[data-access-list]");
      if (workspace && list) {
        workspace.append(dialog);
        if (picker && opener) updateRoleLocation(key.slice("role:".length));
        list.hidden = !picker;
        for (const button of picker?.querySelectorAll<HTMLElement>(".role-picker-item") ?? []) {
          if (button.dataset.systemOpen === key) button.setAttribute("aria-current", "true");
          else button.removeAttribute("aria-current");
        }
        dialog.show();
        const toggle = picker?.querySelector<HTMLButtonElement>("[data-role-toggle]");
        if (toggle?.getAttribute("aria-expanded") === "true") toggle.click();
        dialog.addEventListener("close", function restoreWorkspace() {
          if (dialog.open) return;
          dialog.removeEventListener("close", restoreWorkspace);
          const next = nextRoleOpen.get(panel);
          nextRoleOpen.delete(panel);
          if (next && roleForm?.isConnected) {
            const drafts = roleDrafts.get(panel) ?? new Map<string, DocumentFragment>();
            roleDrafts.set(panel, drafts);
            const fragment = document.createDocumentFragment();
            fragment.append(...dialog.childNodes);
            drafts.set(key, fragment);
          }
          picker?.querySelector(".role-picker-item[aria-current]")?.removeAttribute("aria-current");
          panel.append(dialog);
          list.hidden = false;
          if (next) {
            if (next.key.startsWith("remove:")) {
              dialog.returnValue = "";
              dialog.addEventListener("close", () => {
                if (panel.isConnected && !dialog.open && dialog.returnValue !== "deleted") openPlatformEditor(panel, key, opener);
              }, { once: true });
            }
            openPlatformEditor(panel, next.key, next.opener);
            return;
          }
          (opener ?? panel.querySelector<HTMLButtonElement>('[data-system-open="role:"]'))?.focus({ preventScroll: true });
        });
        if (opener) roleForm?.querySelector<HTMLInputElement>('[name="name"]')?.focus();
      } else dialog.showModal();
    } else {
      dialog.showModal();
    }
    if (key === "delete-account") dialog.querySelector<HTMLButtonElement>("footer [data-system-close]")?.focus();
    if (!cached) for (const scope of dialog.querySelectorAll<HTMLElement>("[data-scope]")) void refreshScope(scope);
  }
}

export function handlePlatformClick(event: MouseEvent): void {
  if (!(event.target instanceof Element)) return;
  const target = event.target;
  const panel = target.closest<HTMLElement>(".identity-panel");
  const dialog = panel?.querySelector<HTMLDialogElement>("[data-system-dialog]");
  const opener = target.closest<HTMLButtonElement>("[data-system-open]");
  if (opener && panel && dialog) {
    const key = opener.dataset.systemOpen ?? "";
    if (!dialog.open) openPlatformEditor(panel, key, opener);
    else if (opener.closest("[data-role-picker]") && dialog.closest("[data-role-workspace]") &&
        !dialog.matches(":modal, [aria-busy]") && opener.getAttribute("aria-current") !== "true" &&
        dialog.dataset.savedRole !== "true") {
      nextRoleOpen.set(panel, { key, opener });
      dialog.close();
    }
    return;
  }
  if (target.closest("[data-system-close]") && dialog?.open && !dialog.hasAttribute("aria-busy")) {
    const roleForm = dialog.querySelector<HTMLFormElement>("[data-role-edit]");
    if (roleForm && dialog.matches(":modal")) showRolePreview(roleForm, false);
    else dialog.close();
  }
  const tab = target.closest<HTMLButtonElement>("[data-system-tab]");
  const detail = tab?.closest(".system-detail");
  if (tab && detail) {
    for (const item of detail.querySelectorAll("[data-system-tab]")) item.setAttribute("aria-pressed", String(item === tab));
    for (const pane of detail.querySelectorAll<HTMLElement>("[data-system-pane]")) pane.hidden = pane.dataset.systemPane !== tab.dataset.systemTab;
  }
  if (target.closest("[data-platform-clear]") && panel) {
    for (const box of panel.querySelectorAll<HTMLInputElement>('[data-platform-row] input[name="ids"]:checked')) box.checked = false;
    const master = panel.querySelector<HTMLInputElement>("[data-platform-select-all]");
    if (master) {
      master.checked = false;
      master.dispatchEvent(new Event("change", { bubbles: true }));
    }
  }
  const scopeButton = target.closest<HTMLElement>("[data-scope-add]");
  const form = target.closest("form");
  if (form && !dialog?.hasAttribute("aria-busy")) {
    const jump = target.closest<HTMLElement>("[data-role-jump]")?.dataset.roleJump;
    if (jump) {
      const section = form.querySelector<HTMLElement>(jump);
      section?.scrollIntoView({ block: "start" });
      section?.querySelector<HTMLElement>("input:not(:disabled),select:not(:disabled)")?.focus({ preventScroll: true });
    }
    if (scopeButton && addScopes(form) && scopeButton.dataset.scopeAdd === "preview") previewRole(form);
    if (target.closest("[data-role-back]")) showRolePreview(form, false);
    if (target.closest("[data-group-back]")) showGroupPreview(form, false);
    const addGrant = target.closest<HTMLButtonElement>("[data-role-add-grants], [data-host-add-grants]");
    if (addGrant) addInterfaceGrants(form, addGrant.hasAttribute("data-host-add-grants"));
    if (target.closest("[data-role-catalog-retry]")) void retryRoleCatalog(form);
    const retry = target.closest<HTMLElement>("[data-scope-retry]")?.closest<HTMLElement>("[data-scope]");
    if (retry) void refreshScope(retry);
  }
  const remove = target.closest("[data-role-grant-remove], [data-scope-remove]");
  if (form && remove && !dialog?.hasAttribute("aria-busy")) {
    const row = remove.closest("[data-role-grant], [data-saved-scope]");
    row?.remove();
    if (row?.hasAttribute("data-role-grant")) updateCatalogGrants(form, savedGrants(form));
    filterGrantList(form);
    form.querySelector<HTMLElement>("[data-grant-query]")?.focus({ preventScroll: true });
  }
}

function selectedAccountForDeletion(panel: Element): HTMLElement | undefined {
  const selected = [...panel.querySelectorAll<HTMLInputElement>('[data-platform-row]:not([hidden]) input[name="ids"]:checked:not(:disabled)')];
  const row = selected[0]?.closest<HTMLElement>('[data-account-deletable="true"]');
  if (selected.length === 1 && row) return row;
}

const accountDetails = new WeakMap<Element, Map<string, HTMLElement>>();

function showAccountDetail(panel: Element, id: string): void {
  const slot = panel.querySelector("[data-account-detail-slot]");
  if (!slot) return;
  const active = slot.querySelector<HTMLElement>("[data-user-detail]");
  if (active?.dataset.userDetail === id) return;
  const saved = accountDetails.get(panel) ?? new Map<string, HTMLElement>();
  accountDetails.set(panel, saved);
  if (active?.dataset.userDetail) saved.set(active.dataset.userDetail, active);
  const template = [...panel.querySelectorAll<HTMLTemplateElement>("[data-account-detail]")]
    .find((candidate) => candidate.dataset.accountDetail === id);
  const node = saved.get(id) ?? template?.content.cloneNode(true);
  if (node) slot.replaceChildren(node);
  else slot.innerHTML = '<section class="system-card system-detail"><p>请选择一个账号。</p></section>';
  for (const row of panel.querySelectorAll<HTMLElement>("[data-platform-row]")) {
    row.classList.toggle("system-current-row", row.dataset.id === id);
  }
}

export function filterAccounts(event: Event): void {
  const target = event.target;
  if (target instanceof HTMLInputElement && target.hasAttribute("data-assignment-search")) {
    if (target.form) updateAssignmentOptions(target.form);
    return;
  }
  if (!(target instanceof HTMLInputElement || target instanceof HTMLSelectElement) ||
      !target.matches('[data-platform-filter], [data-platform-select-all], input[name="ids"]')) return;
  const panel = target.closest(".identity-panel");
  if (!panel) return;
  const field = (key: string) => panel.querySelector<HTMLInputElement | HTMLSelectElement>(`[data-platform-filter="${key}"]`)?.value ?? "";
  const search = field("query").trim().toLowerCase();
  const kind = field("kind");
  const status = field("status");
  const visible: HTMLInputElement[] = [];
  const matching: HTMLElement[] = [];
  for (const row of panel.querySelectorAll<HTMLElement>("[data-platform-row]")) {
    row.hidden = Boolean((kind && row.dataset.kind !== kind) || (status && row.dataset.status !== status) ||
      !row.textContent?.toLowerCase().includes(search));
    if (!row.hidden) matching.push(row);
    const box = row.querySelector<HTMLInputElement>('input[name="ids"]');
    if (box?.checked && row.hidden) box.checked = false;
    if (box && !box.disabled && !row.hidden) visible.push(box);
  }
  if (target.hasAttribute("data-platform-filter")) {
    if (matching.length === 1) showAccountDetail(panel, matching[0]?.dataset.id ?? "");
    else if (!matching.some((row) => row.classList.contains("system-current-row"))) showAccountDetail(panel, "");
  }
  const all = panel.querySelector<HTMLInputElement>("[data-platform-select-all]");
  if (all && target === all) for (const item of visible) item.checked = all.checked;
  const selected = visible.filter((item) => item.checked).length;
  if (all) {
    all.disabled = visible.length === 0;
    all.checked = visible.length > 0 && selected === visible.length;
    all.indeterminate = selected > 0 && selected < visible.length;
  }
  for (const button of panel.querySelectorAll<HTMLButtonElement>("[data-platform-batch], [data-platform-clear]")) button.disabled = selected === 0;
  const remove = panel.querySelector<HTMLButtonElement>("[data-platform-delete]");
  if (remove) remove.disabled = !selectedAccountForDeletion(panel);
  const count = panel.querySelector("[data-platform-selected]");
  if (count) count.textContent = `已选 ${selected} 项`;
  const empty = panel.querySelector<HTMLElement>("[data-platform-empty]");
  if (empty) empty.hidden = matching.length > 0;
  const total = panel.querySelector("[data-platform-count]");
  if (total) total.textContent = `共 ${matching.length} 个账号`;
}

function updateAssignmentOptions(form: HTMLFormElement): void {
  const kind = form.querySelector<HTMLSelectElement>("[data-assignment-kind]")?.value;
  const remove = form.querySelector<HTMLSelectElement>("[data-assignment-mode]")?.value === "remove";
  const search = form.querySelector<HTMLInputElement>("[data-assignment-search]")?.value.trim().toLowerCase() ?? "";
  let matches = 0;
  for (const pane of form.querySelectorAll<HTMLElement>("[data-assignment-options]")) {
    pane.hidden = pane.dataset.assignmentOptions !== kind;
    for (const option of pane.querySelectorAll<HTMLElement>("[data-assignment-choice]")) {
      const box = option.querySelector("input");
      if (!box) continue;
      const associated = option.dataset.associated === "true";
      option.hidden = (remove && !!form.dataset.id && !associated) || !option.textContent?.toLowerCase().includes(search);
      box.disabled = box.hasAttribute("data-assignment-blocked") || pane.hidden || (remove ? !!form.dataset.id && !associated : associated);
      if (box.disabled) box.checked = false;
      if (!pane.hidden && !option.hidden) matches++;
    }
  }
  const empty = form.querySelector<HTMLElement>("[data-assignment-empty]");
  if (empty) empty.hidden = matches > 0;
}

function originalRole(form: HTMLFormElement): Role | null {
  return JSON.parse(form.dataset.roleOriginal ?? "null") as Role | null;
}

function savedScopes(form: HTMLFormElement): Scope[] {
  return [...form.querySelectorAll<HTMLElement>("[data-saved-scope]")]
    .map((row) => JSON.parse(row.dataset.savedScope ?? "{}") as Scope);
}

function grantRow(grant: InterfaceGrant, point?: { label: string; risk: string; feature: { scope: string; location?: string } }, saved = false, editable = true): string {
  return `<div class="system-scope-row" data-role-grant="${h(JSON.stringify(grant))}">
    <span><strong>${h(point?.label ?? grant.code)}</strong> <span class="system-badge">${saved ? "已保存" : "待保存"}</span>
    ${point && ["高风险", "敏感"].includes(point.risk) ? ` <span class="system-badge" data-risk="${h(point.risk)}">${h(point.risk)}</span>` : ""}
    <br>${point?.feature.location ? `<small>${h(point.feature.location)}</small><br>` : ""}${scopeText(grant.scope) || h(point?.feature.scope ?? "平台全局或本人范围")}</span>
    <button type="button" class="button secondary" data-role-grant-remove${editable ? "" : " disabled"}>移除</button></div>`;
}

/** Filtering is visual only. Save and preview always read the entire role draft. */
function filterGrantList(form: HTMLFormElement, reset = false): void {
  const input = form.querySelector<HTMLInputElement>("[data-grant-query]");
  if (!input) return;
  if (reset) input.value = "";
  const query = input.value.trim().toLowerCase();
  const rows = form.querySelectorAll<HTMLElement>("[data-role-grant], [data-saved-scope]");
  let shown = 0;
  for (const row of rows) {
    const grant = row.dataset.roleGrant ? JSON.parse(row.dataset.roleGrant) as InterfaceGrant : undefined;
    const scope = grant?.scope ?? JSON.parse(row.dataset.savedScope ?? "{}") as Scope;
    row.hidden = ![row.textContent, grant?.code, ...Object.values(scope)].join(" ").toLowerCase().includes(query);
    if (!row.hidden) shown++;
  }
  const count = form.querySelector("[data-grant-count]");
  if (count) count.textContent = query ? `${shown} / ${rows.length}` : String(rows.length);
  const empty = form.querySelector<HTMLElement>("[data-grant-empty]");
  if (empty) empty.hidden = !rows.length || shown > 0;
}

function savedGrants(form: HTMLFormElement): InterfaceGrant[] {
  return [...form.querySelectorAll<HTMLElement>("[data-role-grant]")].map(row => JSON.parse(row.dataset.roleGrant ?? "{}") as InterfaceGrant);
}

function mountRoleCatalog(form: HTMLFormElement, catalog: PermissionCatalog, grants = savedGrants(form)): void {
  const host = form.querySelector<HTMLElement>("[data-role-catalog-host]");
  const list = form.querySelector("[data-role-grants]");
  if (!host || !list) return;
  host.innerHTML = renderPermissionCatalog(true);
  const original = originalRole(form)?.grants ?? [];
  const initialQuery = new URLSearchParams(window.location.hash.split("?")[1]).get("permission") ?? undefined;
  bindPermissionCatalog(host, catalog, { configured: grants, original, initialQuery, onSelectionChange: () => updateRoleScopeKinds(form) });
  const saved = new Set(original.map(grantKey));
  list.innerHTML = grants.map(grant => grantRow(grant, describePermission(form, grant.code), saved.has(grantKey(grant)))).join("");
  filterGrantList(form);
}

function showRoleCatalogRetry(form: HTMLFormElement): void {
  const host = form.querySelector("[data-role-catalog-host]");
  if (host) host.innerHTML = `<div class="system-notice">
    <p role="status">接口权限目录暂不可用。可以重试加载并继续勾选。</p>
    <button type="button" class="button secondary" data-role-catalog-retry>重试加载接口权限</button></div>`;
}

async function retryRoleCatalog(form: HTMLFormElement): Promise<void> {
  const button = form.querySelector<HTMLButtonElement>("[data-role-catalog-retry]");
  const feedback = form.querySelector("[data-role-catalog-host] [role=status]");
  const panel = form.closest(".identity-panel");
  if (!panel || !button || button.disabled || !feedback) return;
  button.disabled = true;
  feedback.textContent = "正在加载接口权限目录。";
  try {
    const catalog = await loadPermissionCatalog();
    if (!panel.isConnected) return;
    if (!panel.querySelector("[data-pc-source]")) panel.insertAdjacentHTML("beforeend", catalogSource(catalog));
    // A role switch can detach this form before the response arrives.
    const current = panel.querySelector<HTMLFormElement>("[data-system-dialog][open] [data-role-edit]:has([data-role-catalog-retry])");
    if (current) {
      mountRoleCatalog(current, catalog);
      if (current === form) form.querySelector<HTMLElement>("[data-pc-query]")?.focus();
    }
  } catch {
    feedback.textContent = "接口权限目录加载失败，请重试。";
    button.disabled = false;
  }
}

function updateRoleScopeKinds(form: HTMLFormElement): void {
  const field = form.querySelector<HTMLElement>("[data-role-scope-kind]");
  const select = field?.querySelector("select");
  const add = form.querySelector<HTMLButtonElement>("[data-role-add-grants]");
  if (!field || !select || !add) return;
  const points = selectedPermissions(form);
  const host = form.querySelector<HTMLElement>("[data-host-scope]");
  if (host) host.hidden = !points.some(point => hostDatasourcePoint(point.code));
  const kinds = [...new Set(points.map(point => point.feature.scope))];
  const previous = select.value;
  field.hidden = select.disabled = kinds.length < 2;
  select.innerHTML = `<option value="">请选择</option>${options(kinds.map(id => ({ id, name: id })), previous)}`;
  add.disabled = !points.length;
  const scope = form.querySelector<HTMLElement>("[data-scope]");
  const javaScoped = (kinds.length === 1 ? kinds[0] : select.value) === "JVM 命名空间";
  if (scope && (scope.dataset.javaScoped === "true") !== javaScoped) {
    scope.dataset.javaScoped = String(javaScoped);
    void refreshScope(scope);
  }
}

function hostDatasourcePoint(code: string): boolean {
  return ["diagnosis.connector.read", "diagnosis.connector.write", "diagnosis.connector.test", "diagnosis.connector.delete", "diagnosis.health.investigate",
    "diagnosis.incident.list", "diagnosis.incident.create", "diagnosis.incident.read", "diagnosis.incident.correlate", "diagnosis.incident.update", "diagnosis.evidence.read", "diagnosis.rca.read", "diagnosis.rca.run", "diagnosis.rca.cancel", "diagnosis.rca.review", "diagnosis.rca.chat"].includes(code);
}

function addInterfaceGrants(form: HTMLFormElement, hostScope = false): void {
  const status = form.querySelector("[data-role-grant-status]");
  const list = form.querySelector("[data-role-grants]");
  if (!status || !list) return;
  const selected = selectedPermissions(form);
  if (!selected.length) return;
  const scopeKinds = new Set(selected.map(point => point.feature.scope));
  const selector = form.querySelector<HTMLSelectElement>("[data-role-scope-kind] select");
  const kind = hostScope ? "主机业务" : scopeKinds.size === 1 ? selected[0]?.feature.scope : selector?.value;
  if (!kind || (!hostScope && !scopeKinds.has(kind))) {
    status.textContent = "请选择本次添加的范围类型。";
    selector?.focus();
    return;
  }
  const points = selected.filter(point => hostScope ? hostDatasourcePoint(point.code) : point.feature.scope === kind);
  const data = new FormData(form);
  const environment = String(data.get("environment") ?? "");
  const cluster = String(data.get("cluster") ?? "");
  const business = String(data.get("business") ?? "");
  const namespaces = data.getAll("namespace").map(String);
  let scopes: Scope[];
  if (hostScope) {
    const environment = String(data.get("hostEnvironment") ?? "");
    const business = String(data.get("hostBusiness") ?? "");
    if (!environment || !business || !points.length) {
      status.textContent = "请选择数据源权限、环境和业务线。";
      return;
    }
    scopes = [{ environment, business }];
  } else if (kind === "平台全局" || kind === "仅本人") {
    scopes = [{ environment: "" }];
  } else if (kind === "集群实例") {
    if (!cluster) {
      status.textContent = "请选择一个集群实例。";
      return;
    }
    scopes = [{ environment, cluster }];
  } else {
    const field = form.querySelector<HTMLElement>("[data-scope]");
    if (field?.hasAttribute("aria-busy") || field?.dataset.scopeUnavailable === "true") {
      status.textContent = "请先完成命名空间加载。";
      return;
    }
    if (((restrictedScope(environment) || kind === "JVM 命名空间") && (!cluster || !business || !namespaces.length)) ||
        (cluster && !namespaces.length && !data.has("entireCluster"))) {
      status.textContent = kind === "JVM 命名空间" ? "请选择集群、业务线和已归属的命名空间。" : "请明确选择授权范围。预发布与生产需要集群、业务线和命名空间。";
      return;
    }
    scopes = (namespaces.length ? namespaces : [""]).map(namespace => ({ environment, cluster, business, namespace }));
  }
  const previous = new Set(savedGrants(form).map(grantKey));
  const original = new Set((originalRole(form)?.grants ?? []).map(grantKey));
  const additions = points.flatMap(point => scopes.flatMap(scope => {
    const grant = { code: point.code, scope };
    return previous.has(grantKey(grant)) ? [] : [grantRow(grant, point, original.has(grantKey(grant)))];
  }));
  list.insertAdjacentHTML("beforeend", additions.join(""));
  updateCatalogGrants(form, savedGrants(form), points.map(point => point.code));
  filterGrantList(form, true);
  if (kind !== "平台全局" && kind !== "仅本人" && kind !== "集群实例") {
    for (const box of form.querySelectorAll<HTMLInputElement>('[data-scope] input[type="checkbox"]')) box.checked = false;
  }
  const result = additions.length ? `已添加 ${additions.length} 项接口授权，保存角色后生效。` : "所选接口授权已在清单中。";
  const remaining = selected.length - points.length;
  status.textContent = remaining ? `${result}还有 ${remaining} 项待添加。` : result;
}

function addScopes(form: HTMLFormElement): boolean {
  const list = form.querySelector("[data-scope-list]");
  const status = form.querySelector("[data-role-grant-status]");
  const field = form.querySelector<HTMLElement>("[data-scope]");
  if (!list || !status || !field) return false;
  if (field.hasAttribute("aria-busy") || field.dataset.scopeUnavailable === "true") {
    status.textContent = field.hasAttribute("aria-busy") ? "正在加载命名空间，请稍候。" : "请重试加载命名空间。";
    return false;
  }
  const data = new FormData(form);
  const environment = String(data.get("environment") ?? "");
  const cluster = String(data.get("cluster") ?? "");
  const business = String(data.get("business") ?? "");
  const namespaces = data.getAll("namespace").map(String);
  if (restrictedScope(environment) && (!cluster || !business || !namespaces.length)) {
    status.textContent = "请选择集群、业务线和至少一个命名空间。";
    return false;
  }
  if (cluster && !namespaces.length && !data.has("entireCluster")) {
    status.textContent = "请勾选命名空间或明确选择整个集群。";
    return false;
  }
  const candidates = (namespaces.length ? namespaces : [""]).map((namespace) => ({ environment, cluster, business, namespace }));
  const { added } = scopeDifference(savedScopes(form), candidates);
  list.insertAdjacentHTML("beforeend", added.map(scopeRow).join(""));
  filterGrantList(form, true);
  for (const box of field.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')) box.checked = false;
  status.textContent = added.length ? `已添加 ${added.length} 项权限。` : "所选范围已在清单中。";
  return true;
}

function showRolePreview(form: HTMLFormElement, showing: boolean): void {
  const dialog = form.closest("dialog");
  const draft = form.querySelector<HTMLElement>("[data-role-draft]");
  const preview = form.querySelector<HTMLElement>("[data-role-preview]");
  const reviewActions = form.querySelector<HTMLElement>("[data-role-review-actions]");
  const previewButton = form.querySelector<HTMLButtonElement>('[value="role-preview"]');
  const confirm = form.querySelector<HTMLButtonElement>('[value="role-save"]');
  const back = form.querySelector<HTMLButtonElement>("[data-role-back]");
  if (!dialog || !draft || !preview || !reviewActions || !previewButton || !confirm || !back) return;
  draft.hidden = showing;
  preview.hidden = reviewActions.hidden = !showing;
  previewButton.hidden = previewButton.disabled = showing;
  confirm.hidden = confirm.disabled = !showing;
  back.hidden = !showing;
  platformStatus(form)?.replaceChildren();
  if (dialog.parentElement?.hasAttribute("data-role-workspace") && dialog.matches(":modal") !== showing) {
    dialog.close();
    if (showing) dialog.showModal();
    else dialog.show();
  }
  if (showing) preview.querySelector("h3")?.focus();
  else previewButton.focus();
}

function previewRole(form: HTMLFormElement): void {
  const diff = form.querySelector("[data-role-diff]");
  const status = platformStatus(form);
  if (!diff || !status || !form.reportValidity()) return;
  const scopes = savedScopes(form);
  const grants = savedGrants(form);
  if (selectedPermissions(form).length) {
    status.textContent = "请先将已勾选的接口动作加入授权清单。";
    return;
  }
  const name = String(new FormData(form).get("name") ?? "").trim();
  if (!name || !(scopes.length || grants.length) || form.querySelector('[name="namespace"]:checked, [name="entireCluster"]:checked')) {
    const message = !name ? "请输入角色名称。" : "请先把已选范围加入清单。";
    status.textContent = !scopes.length && !grants.length && name ? "请添加至少一项授权范围。" : message;
    return;
  }
  const original = originalRole(form);
  const { added, removed } = scopeDifference(original?.scopes ?? [], scopes);
  const section = (title: string, entries: Scope[]) => entries.length ? `<h4>${title} · ${entries.length} 项</h4>
    <ul>${entries.map((item) => `<li>历史诊断查看 · ${scopeText(item)}</li>`).join("")}</ul>` : "";
  const previous = new Set((original?.grants ?? []).map(grantKey));
  const next = new Set(grants.map(grantKey));
  const grantSection = (title: string, items: InterfaceGrant[]) => items.length ? `<h4>${title} · ${items.length} 项</h4><ul>${items.map(item => {
    const point = describePermission(form, item.code);
    return `<li>${h(point?.label ?? item.code)}${point?.feature.location ? ` · ${h(point.feature.location)}` : ""} · ${scopeText(item.scope) || h(point?.feature.scope ?? "该动作适用范围")}
      ${point && ["高风险", "敏感"].includes(point.risk) ? ` <span class="system-badge" data-risk="${h(point.risk)}">${h(point.risk)}</span>` : ""}</li>`;
  }).join("")}</ul>` : "";
  diff.innerHTML = `<p>角色名称 ${h(name)}${original && original.name !== name ? `（原名称 ${h(original.name)}）` : ""}</p>${
    section("新增权限", added)}${section("移除权限", removed)}
    ${grantSection("新增接口授权", grants.filter(grant => !previous.has(grantKey(grant))))}
    ${grantSection("移除接口授权", (original?.grants ?? []).filter(grant => !next.has(grantKey(grant))))}`;
  if (!diff.querySelector("h4")) diff.insertAdjacentHTML("beforeend", "<p>授权范围无变化。</p>");
  showRolePreview(form, true);
}

const scopeRequests = new WeakMap<HTMLElement, AbortController>();
const restrictedScope = (environment: string): boolean => environment === "production" || environment === "staging";

export async function updateScopeOptions(event: Event): Promise<void> {
  const target = event.target;
  if (target instanceof HTMLInputElement && target.hasAttribute("data-group-admin") && target.form) {
    updateGroupNotice(target.form, target.checked);
  }
  if (target instanceof HTMLInputElement && target.type === "checkbox" &&
      (target.name === "namespace" || target.name === "entireCluster") && target.checked) {
    const alternative = target.name === "namespace" ? "entireCluster" : "namespace";
    for (const box of target.closest("[data-scope]")?.querySelectorAll<HTMLInputElement>(`input[name="${alternative}"]`) ?? []) box.checked = false;
  }
  if (!(target instanceof HTMLSelectElement)) return;
  if (target.matches("[data-role-scope-kind] select") && target.form) {
    updateRoleScopeKinds(target.form);
    return;
  }
  if (target.matches("[data-assignment-kind], [data-assignment-mode]") && target.form) {
    updateAssignmentOptions(target.form);
  }
  const field = target.closest<HTMLElement>("[data-scope]");
  if (!field || !["cluster", "business", "environment"].includes(target.name)) return;
  if (target.name === "environment") {
    const cluster = field.querySelector<HTMLSelectElement>('[name="cluster"]');
    if (cluster) cluster.value = "";
  }
  if (target.name !== "business") {
    const business = field.querySelector<HTMLSelectElement>('[name="business"]');
    if (business) business.value = "";
  }
  await refreshScope(field);
}

async function refreshScope(field: HTMLElement): Promise<void> {
  const cluster = field.querySelector<HTMLSelectElement>('[name="cluster"]');
  const business = field.querySelector<HTMLSelectElement>('[name="business"]');
  const namespace = field.querySelector<HTMLElement>("[data-scope-namespace]");
  const env = field.querySelector<HTMLSelectElement>('[name="environment"]');
  const whole = field.querySelector<HTMLInputElement>('[name="entireCluster"]');
  const retry = field.querySelector<HTMLButtonElement>("[data-scope-retry]");
  if (!cluster || !business || !namespace || !env || !whole || !retry) return;
  scopeRequests.get(field)?.abort();
  const controller = new AbortController();
  scopeRequests.set(field, controller);
  const restricted = restrictedScope(env.value) || field.dataset.javaScoped === "true";
  if (cluster.options[0]) cluster.options[0].text = restricted ? "请选择集群" : "整个环境";
  for (const option of cluster.options) {
    option.hidden = Boolean(option.dataset.scopeEnv && option.dataset.scopeEnv !== env.value);
    option.disabled = option.hidden;
  }
  const businessField = business.closest<HTMLElement>("[data-scope-business]");
  if (businessField) businessField.hidden = !restricted;
  business.disabled = !restricted || !cluster.value;
  if (!restricted) business.value = "";
  field.dataset.scopeUnavailable = "false";
  retry.hidden = true;
  whole.disabled = true;
  whole.checked = false;
  whole.closest("label")?.setAttribute("hidden", "");
  if (!cluster.value || (restricted && !business.value)) {
    namespace.textContent = restricted ? "请先选择集群和业务线。" : "当前范围为整个环境。";
    field.removeAttribute("aria-busy");
    return;
  }
  namespace.textContent = "正在加载命名空间…";
  field.setAttribute("aria-busy", "true");
  try {
    const response = await fetch(`/api/v1/admin/namespace-business?cluster=${encodeURIComponent(cluster.value)}`, { signal: controller.signal });
    if (!response.ok) throw new Error("namespaces unavailable");
    const data = await response.json() as { namespaces: { name: string }[]; assigned: Record<string, string[]> };
    if (scopeRequests.get(field) !== controller) return;
    const names = [...new Set((data.namespaces ?? []).filter(({ name }) =>
      !restricted || data.assigned?.[name]?.includes(business.value)).map(({ name }) => name))];
    namespace.innerHTML = names.length ? names.map((name) =>
      `<label><input type="checkbox" name="namespace" value="${h(name)}"><span>${h(name)}</span></label>`).join("") :
      "<p>暂无可选命名空间。</p>";
    if (!restricted) {
      whole.disabled = false;
      whole.closest("label")?.removeAttribute("hidden");
    }
  } catch {
    if (controller.signal.aborted) return;
    namespace.textContent = "命名空间暂不可用。";
    field.dataset.scopeUnavailable = "true";
    retry.hidden = false;
  } finally {
    if (scopeRequests.get(field) === controller) field.removeAttribute("aria-busy");
  }
}
