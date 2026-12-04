import type { JavaRuntimeInstances } from "../../api/generated.ts";
import { escapeHtml } from "../../components/html.ts";
import { javaRuntimePath } from "../../domain/diagnostic-routes.ts";
import { bindJavaRuntimeSessions, renderJavaRuntimeSessions } from "./java-runtime-sessions.ts";

export interface JavaRuntimePage {
  cluster: string;
  namespace: string;
  limit: number;
  result?: JavaRuntimeInstances;
  session?: string;
}

export function javaRuntimeError(error: unknown): string {
  if (typeof error === "object" && error !== null && "status" in error) {
    const status = Number((error as { status: unknown }).status);
    if (status === 401) return "登录会话已过期，请重新登录。";
    if (status === 403) return "当前账号没有该集群或命名空间的 Java 运行时读取权限。";
    if (status === 404) return "集群或命名空间不存在，或已不可用。";
    if (status === 409) return "该集群暂不支持 Kubernetes Pod 实时发现，请确认集群采用可直连的拉取模式。";
    if (status === 503) return "Kubernetes API 或授权服务暂不可用，请稍后重试。";
  }
  return "Java 实例发现失败，请检查集群连接和 kube-aiops-api 的只读 RBAC。";
}

export async function loadJavaRuntimePage(hash: string): Promise<JavaRuntimePage> {
  const query = new URLSearchParams(hash.split("?", 2)[1] ?? "");
  const cluster = query.get("cluster")?.trim() || "local";
  const namespace = query.get("namespace")?.trim() || "";
  const rawLimit = Number(query.get("limit") || 50);
  const limit = Number.isInteger(rawLimit) && rawLimit >= 1 && rawLimit <= 200 ? rawLimit : 50;
  const session = query.get("session") ?? "";
  const page: JavaRuntimePage = { cluster, namespace, limit, session: /^[a-f0-9]{32}$/.test(session) ? session : undefined };
  if (namespace) {
    const { apiClient } = await import("../../api/client.ts");
    page.result = await apiClient.listJavaRuntimeInstances({
      cluster, namespace, limit, continue: query.get("continue") || undefined,
    });
  }
  return page;
}

function renderRows(result: JavaRuntimeInstances): string {
  if (result.items.length === 0) {
    return '<div class="state-card"><h2>没有发现 Java 容器</h2><p class="muted">当前命名空间内没有匹配到 Java 镜像、Java 启动命令或 JVM 环境变量名称的容器。</p></div>';
  }
  return `<div class="table-wrap"><table aria-label="Java JVM 候选实例">
    <thead><tr><th>Pod / 容器</th><th>镜像</th><th>节点</th><th>运行状态</th><th>重启</th><th>识别依据</th><th>操作</th></tr></thead>
    <tbody>${result.items.map((item, index) => `<tr>
      <td><strong>${escapeHtml(item.pod)}</strong><br><span class="muted">${escapeHtml(item.container)}</span></td>
      <td>${escapeHtml(item.image || "未知")}</td>
      <td>${escapeHtml(item.node || "未知")}</td>
      <td><span class="status-pill ${item.ready ? "success" : "warning"}">${escapeHtml(item.phase || "Unknown")} · ${item.ready ? "Ready" : "Not Ready"}</span></td>
      <td>${item.restartCount}</td>
      <td>${item.detection === "image" ? "Java 镜像特征" : item.detection === "command" ? "Java 启动命令" : "JVM 环境变量名称"}</td>
      <td><details><summary>实例详情</summary><dl class="java-runtime-details">
        <dt>Pod UID</dt><dd><code>${escapeHtml(item.podUid)}</code></dd>
        <dt>Container ID</dt><dd><code>${escapeHtml(item.containerId || "尚无运行时 ID")}</code></dd>
        <dt>Owner</dt><dd>${escapeHtml([item.ownerKind, item.ownerName].filter(Boolean).join(" / ") || "无")}</dd>
        <dt>Started At</dt><dd>${escapeHtml(item.startedAt || "未知")}</dd>
      </dl>${result.sessionCreate && item.containerId && item.phase === "Running"
        ? `<button class="button secondary" type="button" data-java-session-create="${index}">发起诊断</button>`
        : ""}</details></td>
    </tr>`).join("")}</tbody>
  </table></div>`;
}

export function renderJavaRuntimePage(page: JavaRuntimePage): string {
  const result = page.result;
  return `
    <div class="diagnostic-toolbar">
      <p>发现授权范围内的 Java Pod 与容器，有权限时可对目标 JVM 发起 Arthas 诊断。</p>
    </div>
    <section class="panel java-runtime-filter">
      <form data-java-runtime-filter>
        <label>集群实例
          <input name="cluster" required maxlength="128" value="${escapeHtml(page.cluster)}" placeholder="local 或集群 ID">
        </label>
        <label>命名空间
          <input name="namespace" required maxlength="63" value="${escapeHtml(page.namespace)}" placeholder="输入目标 Namespace">
        </label>
        <label>每页数量
          <select name="limit">
            ${[20,50,100,200].map((n) => `<option value="${n}" ${page.limit === n ? "selected" : ""}>${n} 条</option>`).join("")}
          </select>
        </label>
        <button class="button" type="submit">发现 Java 实例</button>
      </form>
    </section>
    ${result ? `
      <section class="summary-grid" aria-label="Java 实例统计">
        <article class="metric-card"><span>候选容器</span><strong>${result.items.length}</strong></article>
        <article class="metric-card"><span>集群</span><strong>${escapeHtml(result.cluster)}</strong></article>
        <article class="metric-card"><span>命名空间</span><strong>${escapeHtml(result.namespace)}</strong></article>
        <article class="metric-card"><span>分页上限</span><strong>${result.limit}</strong></article>
      </section>
      <section class="panel table-panel">
        <div class="panel-heading"><div><h2>JVM 候选实例</h2><p class="muted">按 Pod UID 和 Container ID 识别目标，Pod 重建后必须重新发现。</p></div></div>
        ${renderRows(result)}
        ${result.continueToken ? `<div class="pagination"><button class="button" type="button" data-java-runtime-next data-token="${escapeHtml(result.continueToken)}">下一页</button></div>` : ""}
      </section>` : `
      <section class="state-card"><h2>选择诊断范围</h2><p>输入集群 ID 与 Namespace 后执行只读发现。建议先从单个业务命名空间开始，避免一次性扫描整个集群。</p></section>`}
    ${result?.sessionRead ? renderJavaRuntimeSessions() : ""}
    <p class="muted">Java 候选识别只检查镜像名、Pod Spec 中的 java/javaw 启动项和环境变量名称；不回显完整启动参数，不读取 JVM 运行时参数、环境变量值、Secret 或日志。</p>`;
}

export function bindJavaRuntimePage(root: HTMLElement, page: JavaRuntimePage): void {
  void bindJavaRuntimeSessions(root, page.result, page.session);
  root.querySelector<HTMLFormElement>("[data-java-runtime-filter]")?.addEventListener("submit", (event) => {
    event.preventDefault();
    const form = event.currentTarget as HTMLFormElement;
    const data = new FormData(form);
    const cluster = String(data.get("cluster") || "local").trim();
    const namespace = String(data.get("namespace") || "").trim();
    const limit = String(data.get("limit") || page.limit);
    if (!cluster || !namespace) return;
    window.location.hash = `${javaRuntimePath}?${new URLSearchParams({ cluster, namespace, limit })}`;
  });
  root.querySelector<HTMLButtonElement>("[data-java-runtime-next]")?.addEventListener("click", (event) => {
    const token = (event.currentTarget as HTMLButtonElement).dataset.token;
    if (!token) return;
    const query = new URLSearchParams({ cluster: page.cluster, namespace: page.namespace, limit: String(page.limit), continue: token });
    window.location.hash = `${javaRuntimePath}?${query}`;
  });
}
