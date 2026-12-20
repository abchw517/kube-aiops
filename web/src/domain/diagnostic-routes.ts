export const javaRuntimePath = "#/diagnostics/java-runtime";

export const javaRuntimePaths = {
  overview: `${javaRuntimePath}/overview`,
  instances: `${javaRuntimePath}/instances`,
  history: `${javaRuntimePath}/tasks`,
  operations: `${javaRuntimePath}/operations`,
  rules: `${javaRuntimePath}/rules`,
  policy: `${javaRuntimePath}/policy`,
  workbench: `${javaRuntimePath}/workbench`,
} as const;

export function javaRuntimeView(hash: string): keyof typeof javaRuntimePaths | undefined {
  const [path, search] = hash.split("?", 2);
  if (path === javaRuntimePath && /^[a-f0-9]{32}$/.test(new URLSearchParams(search).get("session") ?? "")) return "workbench";
  if (path === javaRuntimePath) return new URLSearchParams(search).has("namespace") ? "instances" : "overview";
  return (Object.keys(javaRuntimePaths) as Array<keyof typeof javaRuntimePaths>).find((view) => javaRuntimePaths[view] === path);
}

export function javaWorkbenchLink(session: string, template?: string): string {
  const query = new URLSearchParams({ session });
  if (template) query.set("template", template);
  return `${javaRuntimePaths.workbench}?${query}`;
}

export const incidentTopologyPath = "#/diagnostics/topology";
export const incidentRcaPath = "#/diagnostics/rca";

export const diagnosticListPaths = {
  findings: "#/findings",
  overview: "#/diagnostics",
  events: "#/diagnostics/events",
} as const;

export type DiagnosticListView = keyof typeof diagnosticListPaths;

export function diagnosticListView(hash: string): DiagnosticListView {
  const path = hash.split("?", 1)[0] ?? "";
  if (path === diagnosticListPaths.overview) return "overview";
  if (path === diagnosticListPaths.events || path.startsWith(`${diagnosticListPaths.events}/`) || path.startsWith("#/diagnostics/incidents/")) return "events";
  return "findings";
}

export function diagnosticDetailLink(id: string, cluster: string, view: DiagnosticListView, returnQuery: string): string {
  const query = new URLSearchParams({ cluster, return: returnQuery });
  if (view === "overview") query.set("from", view);
  const listPath = diagnosticListPaths[view === "findings" ? "findings" : "events"];
  return `${listPath}/${encodeURIComponent(id)}?${query}`;
}
