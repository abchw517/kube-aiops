import { diagnosticListView, javaRuntimeView } from "./diagnostic-routes.ts";
import { comparePageTrails, pageTrail, portalPages, type PageRegistry } from "./page-registry.ts";
import { resourcePageIds, resolveResourceTab, type ResourceAccess } from "./resource-routes.ts";

export interface PortalNavigationState {
  hash: string;
  demoMode: boolean;
  identityAdmin: boolean;
  permissionCatalog: boolean;
  auditRead: boolean;
  resourceAccess: ResourceAccess;
  wikiGovernance: boolean;
  mustChangePassword: boolean;
  canChangePassword: boolean;
  signedOut: boolean;
  diagnosticPolicies?: boolean;
  incidentsAvailable?: boolean;
  incidentRead?: boolean;
  incidentTopology?: boolean;
  wikiImport?: boolean;
  wikiSync?: boolean;
  javaRuntimeRead?: boolean;
  javaRuntimeAudit?: boolean;
}

const modules = { diagnosis: "diagnostics", resources: "resources", knowledge: "wiki", ai: "ai", system: "admin" } as const;
type PortalModule = typeof modules[keyof typeof modules];
type PageLink = { href: string; label: string; active: boolean };
type PageGroup = { owner: string; moduleLabel: string; label: string; links: PageLink[] };

function currentPage(path: string, state: PortalNavigationState): [string, string] {
  if (state.mustChangePassword) return ["system.password", "system.password"];
  const directory = ["resource.tools","resource.storage","knowledge.import","knowledge.sync","ai.agent","ai.cli","ai.bot","system.channels","system.deliveries","system.health"]
    .find(id=>portalPages[id]?.route===path);
  if(directory)return [directory,directory];
  if (path === "#/ai" || path === "#/ai/skills" || path === "#/ai/mcp" || path === "#/ai/mcp/client" || path === "#/ai/mcp/server") {
    const page = path.endsWith("/skills") ? "ai.skills" : path.endsWith("/server") ? "ai.mcp-server" : path.includes("/mcp") ? "ai.mcp-client" : "ai.configuration";
    return [page, page];
  }
  if (/^#\/admin(?:\/|$)/.test(path)) {
    if (path === "#/admin/access/catalog") return ["system.catalog", state.identityAdmin ? "system.access" : "system.catalog"];
    if (/^#\/admin\/(?:access|policy)(?:\/|$)/.test(path)) return ["system.access", "system.access"];
    const page = path.startsWith("#/admin/operations") ? "system.audit" : path === "#/admin/password" ? "system.password" :
      path.startsWith("#/admin/users") ? "system.users" : path === "#/admin/ldap" || path === "#/admin" ? "system.ldap" : "system";
    return [page, page];
  }
  if (/^#\/resources(?:\/|$)/.test(path)) {
    const selected = resolveResourceTab(path, state.resourceAccess);
    if (path.startsWith("#/resources/clusters/")) return ["resource.ownership", selected ? resourcePageIds[selected] : ""];
    if (selected) return [resourcePageIds[selected], resourcePageIds[selected]];
    return [path === portalPages["resource.datasources"]?.route ? "resource.datasources" : "resources", ""];
  }
  if (/^#\/wiki(?:\/|$)/.test(path)) {
    if (/^#\/wiki\/(?:governance|draft|manage)(?:\/|$)/.test(path)) return ["knowledge.manage", "knowledge.manage"];
    return [path === "#/wiki" ? "knowledge.search" : "knowledge.detail", "knowledge.search"];
  }
  if (path === "#/diagnostics/alerts") return ["diagnosis.alerts","diagnosis.alerts"];
  if (path==="#/diagnostics/topology")return ["diagnosis.incidents.topology","diagnosis.incidents.topology"];
  if (path === portalPages["diagnosis.incidents.rca"]?.route) return ["diagnosis.incidents.rca", "diagnosis.incidents.rca"];
  if (path === portalPages["diagnosis.policy"]?.route) return ["diagnosis.policy", "diagnosis.policy"];
  switch (javaRuntimeView(state.hash)) {
    case "overview": return ["diagnosis.java-runtime", "diagnosis.java-runtime"];
    case "instances": return ["diagnosis.java-instances", "diagnosis.java-instances"];
    case "history": return ["diagnosis.java-tasks", "diagnosis.java-tasks"];
    case "rules": return ["diagnosis.java-rules", "diagnosis.java-rules"];
    case "policy": return ["diagnosis.java-policy", "diagnosis.java-policy"];
    case "operations": return ["diagnosis.java-operations", "diagnosis.java-operations"];
    case "workbench": return ["diagnosis.java-workbench", "diagnosis.java-tasks"];
  }
  if (/^#\/diagnostics\/(?:events|incidents)\/[^/]+/.test(path)) {
    const page = path.endsWith("/topology") ? "diagnosis.incidents.topology" : path.endsWith("/rca") ?
      "diagnosis.incidents.rca" : "diagnosis.incident-detail";
    return [page, page === "diagnosis.incidents.rca" || (page==="diagnosis.incidents.topology" && new URLSearchParams(state.hash.split("?")[1]).get("from")==="topology") ? page : "diagnosis.incidents"];
  }
  if (path.startsWith("#/findings/")) return ["diagnosis.finding-detail", "diagnosis.overview"];
  if (path === "#/diagnostics/webhook-alerts") return ["diagnosis.overview", "diagnosis.overview"];
  const view = diagnosticListView(path);
  const page = view === "overview" ? "diagnosis.overview" : view === "events" ? "diagnosis.incidents" : "diagnosis.overview";
  return [page, page];
}

export function resolvePortalNavigation(state: PortalNavigationState, registry: PageRegistry = portalPages) {
  const path = state.hash.split("?", 1)[0] ?? "";
  const [pageId, activePage] = currentPage(path, state);
  const moduleId = pageTrail(pageId, registry)[0]?.id ?? "diagnosis";
  const module: PortalModule = modules[moduleId as keyof typeof modules] ?? "diagnostics";
  const moduleLabel = registry[moduleId]?.label ?? "";
  const title = registry[pageId]?.label ?? moduleLabel;
  if (state.signedOut || state.mustChangePassword) return { title, moduleLabel, module, groups: [], allGroups: [], modules: [] };
  const allowed = [
    "diagnosis.overview", "diagnosis.incidents",
    ...(state.resourceAccess.datasources ? ["diagnosis.alerts"] : []),
    ...(state.incidentsAvailable ? ["diagnosis.incidents.rca"] : []),
    ...(state.incidentsAvailable && (state.identityAdmin || state.incidentRead && state.incidentTopology) ? ["diagnosis.incidents.topology"] : []),
    ...(state.javaRuntimeRead ? ["diagnosis.java-runtime", "diagnosis.java-instances", "diagnosis.java-tasks", "diagnosis.java-policy", ...(state.identityAdmin ? ["diagnosis.java-rules"] : []), ...(state.javaRuntimeAudit ? ["diagnosis.java-operations"] : [])] : []),
    ...(state.diagnosticPolicies ? ["diagnosis.policy"] : []),
    ...Object.entries(resourcePageIds).filter(([key]) => state.resourceAccess[key as keyof ResourceAccess]).map(([, id]) => id),
    ...(!state.demoMode ? ["knowledge.search"] : []),
    ...(state.wikiGovernance ? ["knowledge.manage"] : []),
    ...(state.identityAdmin || state.wikiImport ? ["knowledge.import"] : []),
    ...(state.identityAdmin || state.wikiSync ? ["knowledge.sync"] : []),
    ...(state.identityAdmin ? ["system.ldap", "system.users", "system.access"] : state.permissionCatalog ? ["system.catalog"] : []),
    ...(state.identityAdmin && !state.demoMode ? ["ai.configuration", "ai.mcp-client", "ai.mcp-server", "ai.skills","ai.agent","ai.cli","ai.bot","resource.tools","resource.storage","system.channels","system.health"] : []),
    ...(state.canChangePassword ? ["system.password"] : []),
    ...(state.auditRead ? ["system.audit"] : []),
    ...(state.incidentsAvailable && (state.identityAdmin || state.incidentRead) && !state.demoMode ? ["system.deliveries"] : []),
  ].map((id) => pageTrail(id, registry)).filter((trail) => trail.length > 0).sort(comparePageTrails);
  const groups = new Map<string, PageGroup>();
  for (const trail of allowed) {
    const owner = trail[0];
    const section = trail[1];
    const item = trail.at(-1);
    if (!owner || !section || !item?.route) continue;
    const group = groups.get(section.id) ?? { owner: owner.id, moduleLabel: owner.label, label: section.label, links: [] };
    group.links.push({ href: item.route, label: item.label, active: item.id === activePage });
    groups.set(section.id, group);
  }
  const nav = Object.keys(modules).sort((a, b) => comparePageTrails(pageTrail(a, registry), pageTrail(b, registry))).map((id) => {
    // Current module landing URLs are aliases. Moved pages can supply the first remaining link.
    const pending = allowed.filter((trail) => trail[0]?.id === id);
    if (!pending.length) return undefined;
    const landing = id === "resources" && pending.some((trail) => trail.at(-1)?.route?.startsWith("#/resources/")) ? "#/resources" :
      pending.find((trail) => trail.at(-1)?.id !== "system.password")?.at(-1)?.route;
    return landing ? { href: landing, label: registry[id]?.label ?? "", active: id === moduleId } : undefined;
  }).filter((item) => item !== undefined);
  const allGroups = [...groups.values()];
  return { title, moduleLabel, module, groups: allGroups.filter(group => group.owner === moduleId), allGroups, modules: nav };
}
