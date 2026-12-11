import { bindJavaSessionTTL, renderJavaSessionTTL } from "./java-session-ttl.ts";
import { bindHeapPath } from "./java-heap-workbench.ts";
import type { JavaRuntimeImages, JavaRuntimePolicyStatus } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { bindJavaExecutor, executorStates, renderJavaExecutor } from "./java-executor.ts";
import { javaExecutionReason } from "./java-runtime-capabilities.ts";
import { bindJavaRuntimeImages, imageSources, renderJavaRuntimeImages } from "./java-runtime-images.ts";

type Scope = { cluster: string; namespace: string };

export function renderJavaRuntimePolicy(scope: Scope): string {
  return `<div class="java-policy-workspace" data-java-policy>
    <section class="panel java-policy-readiness" data-java-capabilities aria-live="polite">
      <h2>当前诊断能力</h2><p>${scope.namespace ? "正在核对范围能力…" : "选择授权的命名空间后查看诊断能力。"}</p>
    </section>
    <nav class="java-runtime-tabs" aria-label="运行策略视图">
      <button type="button" data-policy-tab="overview" aria-pressed="true">范围就绪</button>
      <button type="button" data-policy-tab="images" aria-pressed="false">Arthas 调试镜像</button>
      <button type="button" data-policy-tab="ttl" aria-pressed="false">会话有效期</button>
      <button type="button" data-policy-tab="heap" aria-pressed="false">快照路径</button>
      <button type="button" data-policy-tab="changes" aria-pressed="false">变更记录</button>
    </nav>
    <p role="status" data-java-policy-notice hidden></p>
    <div data-policy-view="overview" class="java-policy-grid"></div>
    <div data-policy-view="images" hidden>${renderJavaRuntimeImages(scope)}</div>
    <div data-policy-view="ttl" hidden>${renderJavaSessionTTL()}</div>
    <section data-policy-view="heap" class="panel java-policy-card" hidden>
      <h2>默认堆快照路径</h2><p class="muted">目标 JVM 容器内的绝对文件路径。生成时可调整本次路径。</p>
      <div data-heap-path-editor></div><p data-heap-path-status role="status"></p>
    </section>
    <section data-policy-view="changes" class="panel java-policy-card" hidden>
      <h2>当前范围变更</h2><p class="muted">包括当前命名空间的配置和影响该范围的上级镜像版本。</p>
      <div data-policy-changes></div>
    </section>
    ${renderJavaExecutor()}
    <dialog class="java-runtime-dialog java-policy-drawer" data-java-policy-confirm aria-labelledby="java-policy-confirm-title">
      <h2 id="java-policy-confirm-title">编辑诊断会话策略</h2>
      <p class="muted">${h(scope.cluster)} / ${h(scope.namespace)} · 保存后影响新会话</p>
      <div data-java-policy-settings></div>
      <p role="status" data-policy-save-status></p>
    </dialog>
  </div>`;
}

const changeLabels: Record<string, string> = {
  "executor:enable": "核验并启用执行器", "executor:disable": "停用执行器",
  "executor:unassign": "解除执行器范围归属",
  "Java 调试镜像 register": "登记镜像", "Java 调试镜像 register-publish": "登记并发布镜像", "Java 调试镜像 publish": "发布镜像",
  "Java 调试镜像 rollback": "回滚镜像", "Java 调试镜像 delete": "删除镜像历史版本", "Java 调试镜像 inherit": "恢复镜像继承",
};

function policyError(error: unknown): string {
  switch ((error as { status?: number } | null)?.status) {
    case 401: return "登录会话已过期，请重新登录。";
    case 403: return "当前账号没有此范围的策略权限。";
    case 404: return "运行策略接口未启用，请核对 Web 和 API 的发布版本。";
    case 409: return "策略已被修改，请重新核对后保存。";
    default: return "暂时无法读取或保存策略，请重试。";
  }
}

function readiness(data: JavaRuntimePolicyStatus, scope: Scope): string {
  const available = data.executionReason === "AVAILABLE";
  const action = data.executionReason === "EXECUTION_POLICY_DISABLED" && data.canEdit
    ? '<button type="button" class="button" data-policy-edit>编辑会话策略</button>'
    : data.executionReason === "EXECUTION_IMAGE_UNAVAILABLE"
    ? '<button type="button" class="button" data-policy-open-tab="images">查看 Arthas 镜像</button>'
    : (data.executionReason === "EXECUTION_NOT_CONFIGURED" || data.executionReason === "EXECUTION_SAFETY_GATE") && data.canConfigureExecutor
    ? '<button type="button" class="button" data-java-executor-open="configure">配置执行器</button>'
    : "";
  return `<div><p class="muted">当前诊断能力 · ${h(scope.cluster)} / ${h(scope.namespace)}</p>
    <h2>${available ? "可启动诊断会话" : "暂不可启动诊断"}</h2>
    <p>${available ? "新会话将使用当前范围生效的镜像版本。" : h(javaExecutionReason(data))}</p></div>${action}`;
}

function overview(data: JavaRuntimePolicyStatus, scope: Scope, images?: JavaRuntimeImages): string {
  const params = new URLSearchParams({ bindSource: "java-runtime", sourceId: scope.cluster, namespace: scope.namespace });
  const executor = data.executorState ? executorStates[data.executorState] : data.executorConfigured ? "已配置" : "未配置";
  const image = images?.effective?.revision ? images.effective : undefined;
  const imageEntry = images?.catalog.find(entry => entry.image === image?.image);
  const imageBlocked = data.executionReason === "EXECUTION_IMAGE_UNAVAILABLE";
  const card = (title: string, status: string, ready: boolean, detail: string, action: string) =>
    `<section class="panel java-policy-card"><div class="java-session-heading"><h2>${title}</h2>
      <span class="status-pill ${ready ? "success" : "warning"}">${h(status)}</span></div>
      <div class="java-policy-card-detail">${detail}</div>${action}</section>`;
  const facts = (list: [string, string][]) => `<dl class="java-policy-facts">${list.map(([label, value]) =>
    `<div><dt>${h(label)}</dt><dd>${h(value)}</dd></div>`).join("")}</dl>`;
  return [
    card("诊断执行器", executor, data.executorConfigured, facts([
      ["身份来源", data.executor?.mode === "custom" ? "自定义 ServiceAccount" : data.executorState === "legacy" ? "部署配置" : "继承集群连接"],
      ["执行身份", data.executor?.subject || "待核验"],
    ]), data.canConfigureExecutor ? '<button type="button" class="button secondary" data-java-executor-open="configure">配置执行器</button>' : ""),
    card("诊断会话策略", data.policy.enabled ? "策略允许新建" : "已暂停", data.policy.enabled, facts([
      ["旧命名空间回退时长", `${data.policy.defaultTTLMinutes} 分钟`], ["活动会话上限", `${data.policy.maxActive} 个`],
    ]), data.canEdit ? '<button type="button" class="button secondary" data-policy-edit>编辑会话策略</button>' : ""),
    card("Java 证据调查", data.investigationBound ? "已绑定" : "待绑定", data.investigationBound,
      "<p>使用现有 Holmes。保存绑定与发起调查时核验证据隔离。</p>",
      data.canConfigureExecutor ? `<a class="button secondary" href="#/ai?${h(params.toString())}">${data.investigationBound ? "修改范围绑定" : "配置范围绑定"}</a>` : ""),
    card("Arthas 调试镜像", imageBlocked ? "新会话不可用" : image?.image ? imageSources[image.source] : "待核对", Boolean(image?.image) && !imageBlocked, facts([
      ["当前生效", imageEntry ? `Arthas ${imageEntry.arthasVersion}` : image?.image || "—"],
      ["生效版本", image?.revision ? `v${image.revision}` : "—"],
    ]), '<button type="button" class="button secondary" data-policy-open-tab="images">查看镜像</button>'),
    `<section class="panel java-policy-card"><details><summary>Pod 只读发现 · ${data.discoveryConfigured ? "已配置" : "未配置"}</summary>
      <p class="muted">按集群接入身份读取当前范围中的 Pod。</p></details></section>`,
  ].join("");
}

function settingsFields({ policy }: JavaRuntimePolicyStatus): string {
  return `<form data-java-policy-form>
    <label class="java-policy-check"><input name="enabled" type="checkbox" ${policy.enabled ? "checked" : ""}>允许发起新的诊断会话</label>
    <div class="java-policy-fields">
      <label>旧命名空间回退时长（分钟）<input required type="number" name="defaultTTLMinutes" min="1" max="30" value="${policy.defaultTTLMinutes}"></label>
      <label>活动会话上限<input required type="number" name="maxActive" min="1" max="16" value="${policy.maxActive}"></label>
    </div>
    <div class="java-session-actions">
      <button type="button" class="button secondary" data-policy-cancel>取消</button>
      <button type="submit" class="button" value="save">保存会话策略</button>
    </div>
  </form>`;
}

export async function bindJavaRuntimePolicy(root: HTMLElement, scope: Scope): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-policy]");
  const capabilities = panel?.querySelector<HTMLElement>("[data-java-capabilities]");
  const overviewPanel = panel?.querySelector<HTMLElement>('[data-policy-view="overview"]');
  const changes = panel?.querySelector<HTMLElement>("[data-policy-changes]");
  const notice = panel?.querySelector<HTMLElement>("[data-java-policy-notice]");
  const confirm = panel?.querySelector<HTMLDialogElement>("[data-java-policy-confirm]");
  const settings = panel?.querySelector<HTMLElement>("[data-java-policy-settings]");
  const status = panel?.querySelector<HTMLElement>("[data-policy-save-status]");
  if (!panel || !capabilities || !overviewPanel || !changes || !notice || !confirm || !settings || !status) return;
  const client = import("../../api/client.ts").then(module => module.apiClient);
  let current: JavaRuntimePolicyStatus | undefined;
  let busy = false;
  let imageBound = false;
  let revision = 0;

  const showNotice = (message: string) => {
    notice.textContent = message;
    notice.hidden = !message;
  };
  const load = async (message = "") => {
    if (!scope.namespace || !panel.isConnected) return;
    const request = ++revision;
    const apiClient = await client;
    const [policy, images] = await Promise.allSettled([apiClient.getJavaRuntimePolicy(scope), apiClient.getJavaRuntimeImages(scope)]);
    if (request !== revision || !panel.isConnected) return;
    if (policy.status === "rejected") {
      current = undefined;
      capabilities.innerHTML = "<h2>当前诊断能力</h2><p>未能核对范围能力。</p>";
      overviewPanel.replaceChildren();
      changes.replaceChildren();
      showNotice(policyError(policy.reason));
      return;
    }
    current = policy.value;
    capabilities.dataset.ready = String(current.executionReason === "AVAILABLE");
    capabilities.innerHTML = readiness(current, scope);
    overviewPanel.innerHTML = overview(current, scope, images.status === "fulfilled" ? images.value : undefined);
    changes.innerHTML = current.changes?.length ? `<div class="table-wrap"><table><thead><tr><th>变更</th><th>范围</th><th>操作人</th><th>时间（UTC+8）</th></tr></thead><tbody>
      ${current.changes.map(row => `<tr><td>${h(changeLabels[row.action] ?? row.action)}</td><td>${h(row.scope === "/" ? "全局" : row.scope.replace(/\/$/, ""))}</td><td>${h(row.actor)}</td>
        <td>${h(new Date(row.at * 1000).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }))}</td></tr>`).join("")}</tbody></table></div>`
      : `<p class="muted">${current.canEdit ? "当前范围暂无变更记录。" : "当前账号可查看范围能力。变更记录由管理员查看。"}</p>`;
    showNotice(message);
  };
  const showTab = (tab: string) => {
    for (const el of panel.querySelectorAll<HTMLElement>("[data-policy-view]")) el.hidden = el.dataset.policyView !== tab;
    for (const el of panel.querySelectorAll<HTMLButtonElement>("[data-policy-tab]")) el.setAttribute("aria-pressed", String(el.dataset.policyTab === tab));
    if (tab === "images" && !imageBound) {
      imageBound = true;
      void bindJavaRuntimeImages(panel, scope, () => { void load(); });
    }
    if (tab === "ttl") void bindJavaSessionTTL(panel, scope);
    if (tab === "changes") void load();
    if (tab === "heap") void bindHeapPath(panel, scope);
  };
  const params = new URLSearchParams(window.location.hash.split("?", 2)[1]);
  const section = params.get("tab");
  if (section === "heap" || section === "ttl") showTab(section);
  panel.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    const button = event.target.closest<HTMLButtonElement>("button");
    const tab = button?.dataset.policyTab ?? button?.dataset.policyOpenTab;
    if (tab) showTab(tab);
    if (button?.hasAttribute("data-policy-edit") && current?.canEdit) {
      settings.innerHTML = settingsFields(current);
      settings.dataset.revision = String(current.policy.revision);
      status.textContent = "";
      confirm.showModal();
    }
    if (button?.hasAttribute("data-policy-cancel") && !busy) confirm.close();
  });
  confirm.addEventListener("cancel", event => { if (busy) event.preventDefault(); });
  settings.addEventListener("submit", async event => {
    event.preventDefault();
    if (!current?.canEdit || busy || !(event.target instanceof HTMLFormElement)) return;
    const form = event.target;
    const data = new FormData(form);
    busy = true;
    for (const element of form.querySelectorAll<HTMLButtonElement | HTMLInputElement>("button,input")) element.disabled = true;
    try {
      const apiClient = await client;
      await apiClient.saveJavaRuntimePolicy({ ...scope, body: {
        revision: Number(settings.dataset.revision), enabled: data.has("enabled"),
        defaultTTLMinutes: Number(data.get("defaultTTLMinutes")), maxActive: Number(data.get("maxActive")),
      } });
      confirm.close();
      await load("范围策略已保存。");
    } catch (error) {
      status.textContent = policyError(error);
    } finally {
      busy = false;
      for (const element of form.querySelectorAll<HTMLButtonElement | HTMLInputElement>("button,input")) element.disabled = false;
    }
  });
  if (scope.namespace) void bindJavaExecutor(panel, scope, () => { void load("执行器配置已更新。"); });
  await load();
}
