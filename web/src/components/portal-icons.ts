import { portalPages } from "../domain/page-registry.ts";

const paths = {
  cube: "m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5m-9 5v10",
  grid: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  alert: "M12 3 1.8 20h20.4L12 3ZM12 9v5m0 3v.2",
  doc: "M5 2h10l4 4v16H5ZM14 2v5h5M8 11h8m-8 4h6",
  tune: "M3 6h4m4 0h10M7 4h4v4H7ZM3 17h11m4 0h3m-7-2h4v4h-4Z",
  pulse: "M3 12h4l3-8 4 16 3-8h4",
  cpu: "M5 5h14v14H5ZM9 9h6v6H9ZM9 2v3m6-3v3M9 19v3m6-3v3M2 9h3m-3 6h3m14-6h3m-3 6h3",
  task: "M9 4H5v17h14V4h-4M9 2h6v4H9zM8 12l3 3 5-5",
  scan: "M3 9V4h5m8 0h5v5M3 15v5h5m8 0h5v-5M2 12h20M8 8v1m4-1v1m4-1v1M8 15v1m4-1v1m4-1v1",
  gear: "M9 3h6l.5 2 2.4 1.4 2-.3 2.2 4-1.9 1.5v2l1.7 1.2-2.4 4-2-.6-2.1 1.1L15 22H9l-.7-2.6L6 18l-2 .6-2-4 1.8-1.3v-2.6L2 9.3l2.2-3.8 2 .6L8.5 5ZM16 12.3a4 4 0 1 1-8 0 4 4 0 0 1 8 0",
  history: "M3 12a9 9 0 1 0 3-6.7L3 8m0-5v5h5M12 7v5l3 2",
  folder: "M2 5h8l2 2h10v13H2zM2 10h20",
  book: "M12 6Q8 3 2 5v14q5-2 10 1 5-3 10-1V5Q16 3 12 6v14",
  server: "M3 3h18v7H3zM3 14h18v7H3zM6 6.5h2m-2 11h2",
  spark: "M10 3q1.5 8 9 9-7.5 1-9 9-1.5-8-8-9 6.5-1 8-9ZM19 2v6m-3-3h6M19 16v5m-2.5-2.5h5",
  user: "M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM4 21a8 7 0 0 1 16 0",
  lock: "M5 10h14v11H5ZM8 10V7a4 4 0 0 1 8 0v3m-4 4v3",
  search: "M17 10.5A6.8 6.8 0 1 1 3.4 10.5a6.8 6.8 0 0 1 13.6 0Zm-2 5 6 6",
  fold: "M3 5h18M3 12h10M3 19h18m0-11-4 4 4 4",
  mode: "M3 4h18v16H3zM3 9h18M9 9v11",
  close: "m5 5 14 14M19 5 5 19",
};

type Icon = keyof typeof paths;
const pageIcons: Record<string, Icon> = {
  "diagnosis.overview": "grid", "diagnosis.alerts":"alert", "diagnosis.incidents": "alert", "diagnosis.incidents.rca": "spark", "diagnosis.policy": "tune",
  "diagnosis.java-runtime": "pulse", "diagnosis.java-instances": "cpu", "diagnosis.java-tasks": "task",
  "diagnosis.java-rules": "scan", "diagnosis.java-policy": "gear", "diagnosis.java-operations": "history",
  "resource.clusters": "cube", "resource.environments": "server", "resource.business": "folder", "resource.datasources": "pulse",
  "knowledge.search": "book", "knowledge.manage": "doc", "ai.configuration": "spark", "ai.mcp-client": "server",
  "ai.mcp-server": "cube", "ai.skills": "spark", "system.ldap": "lock", "system.users": "user",
  "system.access": "tune", "system.password": "lock", "system.audit": "history",
};
const iconsByRoute = new Map(Object.values(portalPages).map(page => [page.route, pageIcons[page.id]]));

export function portalIcon(icon: Icon) {
  return `<svg class="portal-icon" aria-hidden="true" width="18" height="18" viewBox="0 0 24 24" fill="none"
    stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="${paths[icon]}"/></svg>`;
}

export function pageIcon(href: string) {
  return portalIcon(iconsByRoute.get(href) ?? "grid");
}
