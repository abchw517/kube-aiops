"use strict";

const byId = id => document.getElementById(id);
const methods = new Set(["get", "post", "put", "patch", "delete", "head", "options", "trace"]);
const create = (tag, text = "", className = "") => {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
};
const origin = window.location.origin;
byId("origin").textContent = origin;
let spec;
let entries = [];
let selected;
let mode = "all";
let toastTimer;

const fetchDocument = async path => {
  const response = await fetch(path, {cache: "no-store", credentials: "same-origin"});
  if (!response.ok) throw new Error("HTTP " + response.status);
  return response.json();
};
const deref = node => {
  const visited = new Set();
  while (node && typeof node.$ref === "string" && node.$ref.startsWith("#/")) {
    if (visited.has(node.$ref)) break;
    visited.add(node.$ref);
    const next = node.$ref.slice(2).split("/").reduce((o, key) => o?.[key.replace(/~1/g, "/").replace(/~0/g, "~")], spec);
    if (!next) break;
    node = next;
  }
  return node || {};
};

function category(path, module) {
  if (path === "/apidox") return "系统管理";
  if (path.startsWith("/api/v1/diagnostics/java")) return "Arthas 工作台";
  if (path.startsWith("/api/v1/diagnostics/incidents")) return "故障事件与 RCA";
  if (path.startsWith("/api/v1/diagnostics/")) return "诊断与可观测性";
  if (path.startsWith("/api/v1/wiki/") || module === "knowledge") return "运维知识库";
  if (path.startsWith("/api/v1/admin/")) {
    if (module === "resources") return "资源管理";
    if (module === "diagnosis") return "诊断控制台";
    return "系统管理";
  }
  if (path.startsWith("/api/v1/clusters") || module === "resources") return "集群与资源";
  if (path.startsWith("/api/v1/findings") || path.startsWith("/api/v1/history")) return "诊断历史与 Finding";
  if (!path.startsWith("/api/")) return "健康检查";
  return "其他 API";
}

function assemble(openapi, catalog) {
  const map = new Map();
  for (const [path, item] of Object.entries(openapi.paths || {})) {
    for (const [method, op] of Object.entries(item)) {
      if (!methods.has(method)) continue;
      const upper = method.toUpperCase();
      const id = upper + " " + path;
      map.set(id, {id, path, method: upper, op, item, group: category(path), grants: [], source: "spec"});
    }
  }
  for (const row of catalog?.rows || []) {
    for (const point of row.points || []) {
      const id = point.method + " " + point.path;
      if (!map.has(id)) map.set(id, {id, path: point.path, method: point.method, group: category(point.path, row.module), grants: [], source: "catalog"});
      const entry = map.get(id);
      entry.grants.push({...point, scope: row.scope, module: catalog.modules?.[row.module] || row.module});
    }
  }
  return [...map.values()].sort((a, b) => a.group.localeCompare(b.group, "zh-CN") || a.path.localeCompare(b.path) || a.method.localeCompare(b.method));
}

const label = entry => entry.op?.summary || entry.grants[0]?.label || entry.path;
function matches(entry) {
  const query = byId("query").value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const method = byId("method").value;
  if (method && method !== entry.method) return false;
  if (mode !== "all" && mode !== entry.source) return false;
  const haystack = [entry.id, label(entry), entry.group, entry.op?.operationId, ...entry.grants.flatMap(g => [g.label, g.code, g.module])].join(" ").toLowerCase();
  return query.every(word => haystack.includes(word));
}

function renderList() {
  const routes = byId("routes");
  routes.replaceChildren();
  const filtered = entries.filter(matches);
  byId("count").textContent = filtered.length + " / " + entries.length;
  if (!filtered.length) {
    routes.append(create("p", "没有匹配的接口，请调整筛选条件。", "muted"));
    renderDetail(undefined);
    return;
  }
  if (!filtered.some(entry => entry.id === selected)) selected = filtered[0].id;
  const groups = Map.groupBy ? Map.groupBy(filtered, entry => entry.group) : filtered.reduce((map, entry) => {
    if (!map.has(entry.group)) map.set(entry.group, []);
    map.get(entry.group).push(entry);
    return map;
  }, new Map());
  for (const [group, items] of groups) {
    const block = create("details", "", "group");
    block.open = Boolean(byId("query").value.trim()) || items.some(entry => entry.id === selected);
    block.append(create("summary", group + " · " + items.length));
    for (const entry of items) {
      const button = create("button", "", "route");
      button.type = "button";
      button.dataset.id = entry.id;
      button.setAttribute("aria-current", String(selected === entry.id));
      const row = create("span", "", "route-line");
      row.append(create("span", entry.method, "method " + entry.method), create("code", entry.path));
      button.append(row, create("span", label(entry), "summary"));
      button.onclick = () => {
        selected = entry.id;
        for (const item of routes.querySelectorAll(".route")) item.setAttribute("aria-current", String(item.dataset.id === selected));
        renderDetail(entry);
        if (window.innerWidth <= 680) byId("detail").scrollIntoView({block: "start"});
      };
      block.append(button);
    }
    routes.append(block);
  }
  renderDetail(filtered.find(entry => entry.id === selected));
}

function makeSection(parent, title) {
  const section = create("section", "", "section");
  section.append(create("h3", title));
  parent.append(section);
  return section;
}
function renderTable(parent, headers, rows) {
  const wrapper = create("div", "", "table-scroll");
  const table = create("table", "", "table");
  const head = create("thead");
  const tr = create("tr");
  for (const header of headers) tr.append(create("th", header));
  head.append(tr);
  const tbody = create("tbody");
  for (const row of rows) {
    const tr = create("tr");
    for (const text of row) tr.append(create("td", String(text ?? "—")));
    tbody.append(tr);
  }
  table.append(head, tbody);
  wrapper.append(table);
  parent.append(wrapper);
}
const pretty = value => JSON.stringify(value, null, 2);
const codeBlock = (parent, value) => parent.append(create("pre", typeof value === "string" ? value : pretty(value)));

function references(node, refs = new Set()) {
  if (!node || typeof node !== "object") return refs;
  if (typeof node.$ref === "string" && node.$ref.startsWith("#/") && !refs.has(node.$ref)) {
    refs.add(node.$ref);
    references(deref(node), refs);
  }
  for (const [key, value] of Object.entries(node)) if (key !== "$ref") references(value, refs);
  return refs;
}
function schemaType(schema) {
  schema = deref(schema);
  return Array.isArray(schema.type) ? schema.type.join(" | ") : schema.type === "array" ? "array<" + (deref(schema.items).type || "object") + ">" : schema.type || (schema.properties ? "object" : "见 Schema");
}
function example(node, depth = 0) {
  const schema = deref(node);
  if (depth > 5) return null;
  for (const key of ["example", "default", "const"]) if (schema[key] !== undefined) return schema[key];
  if (Array.isArray(schema.enum) && schema.enum.length) return schema.enum[0];
  if (schema.oneOf || schema.anyOf) return example((schema.oneOf || schema.anyOf)[0], depth + 1);
  if (schema.properties) {
    return Object.fromEntries((schema.required || []).filter(k => schema.properties[k] && !schema.properties[k].readOnly).map(k => [k, example(schema.properties[k], depth + 1)]));
  }
  if (schema.type === "array") return [example(schema.items, depth + 1)];
  if (schema.type === "integer" || schema.type === "number") return schema.minimum ?? 0;
  if (schema.type === "boolean") return false;
  if (schema.type === "object") return {};
  if (Array.isArray(schema.type) && schema.type.includes("null")) return null;
  return "<value>";
}
function shellQuote(s) { return "'" + String(s).replaceAll("'", "'\"'\"'") + "'"; }
const hasAuth = (operation, name) => (operation.security ?? spec.security ?? []).some(requirement => Object.hasOwn(requirement, name));
function curl(entry, params, body) {
  const query = new URLSearchParams();
  for (const p of params.filter(p => p.in === "query" && p.required)) query.set(p.name, "REPLACE_" + p.name.toUpperCase());
  const path = entry.path.replace(/\{([^}]+)\}/g, (_, name) => "REPLACE_" + name.toUpperCase());
  const target = (path === "/healthz" || path === "/readyz" ? "http://127.0.0.1:8080" : origin) + path + (query.size ? "?" + query : "");
  const lines = ["curl --request " + entry.method + " " + shellQuote(target)];
  if (hasAuth(entry.op, "PortalSession")) lines.push("--cookie " + shellQuote("__Host-kube-aiops-session=<SESSION_COOKIE>"));
  if (hasAuth(entry.op, "DiagnosticIngress")) lines.push("--header " + shellQuote("Authorization: Bearer <INGRESS_TOKEN>"));
  if (!["GET", "HEAD", "OPTIONS"].includes(entry.method) && hasAuth(entry.op, "PortalSession")) lines.push("--header " + shellQuote("Origin: " + origin));
  for (const p of params.filter(p => p.in === "header" && p.required && !["authorization", "origin", "cookie", "content-type"].includes(p.name.toLowerCase()))) lines.push("--header " + shellQuote(p.name + ": <VALUE>"));
  if (body) {
    lines.push("--header " + shellQuote("Content-Type: application/json"), "--data " + shellQuote(pretty(example(body))));
  }
  return lines.join(" \\\n  ");
}

function notify(text) {
  clearTimeout(toastTimer);
  const feedback = byId("feedback");
  feedback.textContent = text;
  feedback.hidden = false;
  toastTimer = setTimeout(() => { feedback.hidden = true; }, 2300);
}
function addCopy(parent, command) {
  const button = create("button", "复制 cURL", "secondary");
  button.type = "button";
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(command);
      notify("已复制 cURL 示例");
    } catch {
      notify("浏览器未授予剪贴板权限，请选择并手动复制示例。");
    }
  };
  parent.append(button);
}

function renderDetail(entry) {
  const detail = byId("detail");
  detail.replaceChildren();
  if (!entry) {
    detail.append(create("p", "暂无符合条件的接口。", "muted"));
    return;
  }
  const tags = create("div", "", "endpoint-tags");
  tags.append(create("span", entry.method, "method " + entry.method), create("span", entry.source === "spec" ? "OpenAPI 契约" : "权限目录 · 仅接口索引", "badge"));
  if (entry.op?.operationId) tags.append(create("span", entry.op.operationId, "muted"));
  const title = create("h2", label(entry), "endpoint-title");
  detail.append(tags, title, create("code", entry.path, "path-code"));
  if (entry.op?.description) detail.append(create("p", entry.op.description, "muted"));
  const access = makeSection(detail, "认证与权限");
  if (entry.op) {
    const security = entry.op.security ?? spec.security ?? [];
    access.append(create("p", security.length ? security.map(s => Object.keys(s).join(" + ") || "无").join(" 或 ") : "当前契约未声明认证方式，请以部署的实际鉴权为准。", "muted"));
  }
  if (entry.grants.length) renderTable(access, ["权限点", "范围", "风险"], entry.grants.map(g => [g.code + " · " + g.label, g.scope, g.risk]));
  else access.append(create("p", "权限目录没有该路径的单独条目。", "muted"));

  if (!entry.op) {
    detail.append(create("p", "该接口来自权限目录，尚未纳入 OpenAPI。请求体、响应和状态码需按对应源码及后续正式契约确认，本页不生成猜测的结构。", "muted"));
    return;
  }
  const op = entry.op;
  const paramMap = new Map();
  for (const value of [...(entry.item.parameters || []), ...(op.parameters || [])]) {
    const p = deref(value);
    paramMap.set(p.in + ":" + p.name, p);
  }
  const params = [...paramMap.values()];
  const paramSection = makeSection(detail, "请求参数");
  if (params.length) renderTable(paramSection, ["名称", "位置", "类型", "必填", "说明"], params.map(p => [p.name, p.in, schemaType(p.schema), p.required ? "是" : "否", p.description || "—"]));
  else paramSection.append(create("p", "此契约没有单独的路径、查询或请求头参数。", "muted"));

  const requestBody = deref(op.requestBody);
  const contents = Object.entries(requestBody.content || {});
  const bodySection = makeSection(detail, "请求体");
  if (!contents.length) bodySection.append(create("p", "未声明请求体。", "muted"));
  for (const [media, content] of contents) {
    bodySection.append(create("p", media + (requestBody.required ? " · 必填" : " · 可选"), "schema-label"));
    if (content.schema) codeBlock(bodySection, deref(content.schema));
    if (content.example !== undefined) codeBlock(bodySection, content.example);
  }
  const responseSection = makeSection(detail, "响应状态与结构");
  for (const [status, value] of Object.entries(op.responses || {})) {
    const response = deref(value);
    const box = create("details", "", "result");
    box.open = status.startsWith("2");
    const summary = create("summary");
    summary.append(create("span", status, "status" + (status.startsWith("2") ? "" : " error")), create("span", response.description || ""));
    box.append(summary);
    for (const [media, content] of Object.entries(response.content || {})) {
      box.append(create("p", media, "schema-label"));
      if (content.schema) codeBlock(box, deref(content.schema));
      if (content.example !== undefined) codeBlock(box, content.example);
    }
    if (response.headers) {
      box.append(create("p", "响应头", "schema-label"));
      codeBlock(box, response.headers);
    }
    responseSection.append(box);
  }
  const linked = [...references({parameters: params, requestBody: op.requestBody, responses: op.responses})];
  if (linked.length) {
    const models = makeSection(detail, "关联 Schema");
    for (const ref of linked.sort()) {
      const box = create("details", "", "result");
      box.append(create("summary", ref.split("/").at(-1)));
      codeBlock(box, deref({$ref: ref}));
      models.append(box);
    }
  }
  const call = create("section", "", "section");
  const header = create("div", "", "code-head");
  const command = curl(entry, params, requestBody.content?.["application/json"]?.schema);
  header.append(create("h3", "调用示例"));
  addCopy(header, command);
  call.append(header, create("p", "将 REPLACE_*、凭据及请求体示例替换为实际参数。页面不会运行此命令。", "muted"));
  codeBlock(call, command);
  detail.append(call);
}

byId("query").addEventListener("input", renderList);
byId("method").addEventListener("change", renderList);
for (const button of document.querySelectorAll("[data-mode]")) {
  button.onclick = () => {
    mode = button.dataset.mode;
    for (const b of document.querySelectorAll("[data-mode]")) b.setAttribute("aria-pressed", String(b === button));
    renderList();
  };
}

(async () => {
  try {
    spec = await fetchDocument("/apidox/openapi.json");
    let catalog;
    let catalogError = false;
    try { catalog = await fetchDocument("/apidox/catalog.json"); } catch { catalogError = true; }
    entries = assemble(spec, catalog);
    const contractCount = entries.filter(e => e.source === "spec").length;
    byId("version").textContent = "OpenAPI " + spec.openapi + " / 契约 v" + spec.info.version;
    byId("description").textContent = contractCount + " 个 OpenAPI 操作 · " + (catalogError ? "权限目录加载失败，请刷新重试" : (entries.length - contractCount) + " 个权限目录补充操作") + " · 与当前 API 镜像同步";
    renderList();
  } catch {
    byId("description").textContent = "接口契约加载失败。请检查 API_DOCS_ENABLED 及 Gateway 路由后刷新。";
    byId("routes").replaceChildren(create("p", "无法读取 OpenAPI。", "muted"));
    byId("detail").replaceChildren(create("p", "文档不可用。", "muted"));
  }
})();

// A separate documentation tab must not keep displaying a revoked session.
if (!byId("offline-data") && (location.protocol === "https:" || location.protocol === "http:")) {
  if (typeof BroadcastChannel !== "undefined") {
    const channel = new BroadcastChannel("portal-session");
    channel.onmessage = event => {
      if (event.data === "logout") {
        document.body.replaceChildren();
        location.replace("/");
      }
    };
  }
  const checkAccess = async () => {
    if (document.hidden) return;
    try {
      const response = await fetch("/apidox/catalog.json", {method: "HEAD", cache: "no-store", credentials: "same-origin"});
      if (response.ok) return;
    } catch {
      // Do not keep the explorer visible when authentication cannot be verified.
    }
    document.body.replaceChildren();
    location.replace("/apidox");
  };
  window.addEventListener("pageshow", event => { if (event.persisted) void checkAccess(); });
  document.addEventListener("visibilitychange", checkAccess);
  window.setInterval(checkAccess, 60000);
}
