import type { JavaExecutorRequest, JavaExecutorStatus } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";

type Scope = { cluster: string; namespace: string };
export const executorStates = {
  unconfigured: "未配置",
  verified: "已核验",
  disabled: "已停用",
  stale: "连接变更 · 待核验",
  legacy: "部署执行器",
};

function executorError(error: unknown, fallback: string): string {
  const { status, body } = (error ?? {}) as { status?: number; body?: { message?: string } };
  if (typeof body?.message === "string" && body.message) return body.message;
  if (status === 401) return "登录会话已过期，请重新登录。";
  if (status === 403) return "当前账号无权管理此命名空间的执行器。";
  if (status === 409) return "执行器核验未通过，当前 API 未返回详细原因。请核对 API 版本后重试。";
  return fallback;
}

export function renderJavaExecutor(): string {
  return `<dialog class="java-runtime-dialog java-policy-drawer" data-java-executor-dialog aria-labelledby="java-executor-title">
    <h2 id="java-executor-title">诊断执行器</h2>
    <p class="muted" data-java-executor-scope></p>
    <div data-java-executor-content></div>
    <p role="status" data-java-executor-message></p>
    <form method="dialog"><button class="button secondary">关闭</button></form>
  </dialog>`;
}

export async function bindJavaExecutor(panel: HTMLElement, scope: Scope, refresh: () => void): Promise<void> {
  const dialog = panel.querySelector<HTMLDialogElement>("[data-java-executor-dialog]");
  const content = dialog?.querySelector<HTMLElement>("[data-java-executor-content]");
  const message = dialog?.querySelector<HTMLElement>("[data-java-executor-message]");
  const heading = dialog?.querySelector<HTMLElement>("h2");
  if (!dialog || !content || !message || !heading) return;
  const { apiClient } = await import("../../api/client.ts");
  const label = dialog.querySelector("[data-java-executor-scope]");
  if (label) label.textContent = `${scope.cluster} / ${scope.namespace} · Kubernetes 集群管理 / 命名空间归属`;
  let current: JavaExecutorStatus | undefined;
  let busy = false;
  let generation = 0;

  const load = async (history: boolean, notice = "") => {
    const loading = ++generation;
    heading.textContent = history ? "配置记录" : "诊断执行器";
    current = undefined;
    content.replaceChildren();
    message.textContent = "正在读取范围配置…";
    try {
      const result = await apiClient.getJavaExecutor(scope);
      if (loading !== generation || !dialog.open) return;
      current = result;
      content.innerHTML = history ? renderHistory(result) : renderForm(result);
      message.textContent = notice;
    } catch (error) {
      if (loading === generation) message.textContent = executorError(error, "无法读取执行器，请重试。");
    }
  };

  panel.addEventListener("click", (event) => {
    if (!(event.target instanceof Element)) return;
    const trigger = event.target.closest<HTMLButtonElement>("[data-java-executor-open]");
    if (!trigger || busy) return;
    dialog.showModal();
    void load(trigger.dataset.javaExecutorOpen === "history");
  });

  content.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (!(event.target instanceof HTMLFormElement) || !(event.submitter instanceof HTMLButtonElement) || !current || busy) return;
    const form = event.target;
    const token = String(new FormData(form).get("token") ?? "").trim();
    const mode = new FormData(form).get("mode") === "custom" ? "custom" : "inherit";
    const action = event.submitter.value as JavaExecutorRequest["action"];
    const body: JavaExecutorRequest = { revision: current.config.revision, action, ...(action === "disable" ? {} : { mode, ...(mode === "custom" && token ? { token } : {}) }) };
    const buttons = form.querySelectorAll<HTMLButtonElement>("button");
    busy = true;
    for (const button of buttons) button.disabled = true;
    message.textContent = action === "disable" ? "正在停用…" : "正在核验 Kubernetes 身份和命名空间权限…";
    try {
      const result = await apiClient.changeJavaExecutor({ ...scope, body });
      if (action === "test") {
        message.textContent = `核验通过 · ${result.subject}。你可以保存配置。`;
        return;
      }
      refresh();
      if (dialog.open) await load(false, action === "enable" ? "已核验并保存执行器配置。" : "已停用执行器配置。");
    } catch (error) {
      message.textContent = executorError(error, "执行器操作失败，请重试。");
    } finally {
      busy = false;
      for (const button of buttons) button.disabled = false;
    }
  });
  content.addEventListener("change", (event) => {
    if (!(event.target instanceof HTMLInputElement) || event.target.name !== "mode") return;
    const custom = content.querySelector<HTMLElement>("[data-java-custom-identity]");
    if (custom) custom.hidden = event.target.value !== "custom";
    message.textContent = "";
  });
  dialog.addEventListener("close", () => {
    ++generation;
    content.replaceChildren();
  });
}

function renderForm({ state, config }: JavaExecutorStatus): string {
  const verified = config.verifiedAt ? new Date(config.verifiedAt * 1000).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }) : "";
  return `<dl class="java-runtime-details"><dt>配置状态</dt><dd>${h(executorStates[state])}</dd>
    <dt>诊断身份</dt><dd>${h(config.subject ?? "待核验")}</dd>${verified ? `<dt>上次核验</dt><dd>${h(verified)}</dd>` : ""}</dl>
    <form data-java-executor-form>
      <fieldset class="java-identity-options"><legend>执行身份</legend>
        <label><input type="radio" name="mode" value="inherit" ${config.mode !== "custom" ? "checked" : ""}> 继承集群连接身份</label>
        <label><input type="radio" name="mode" value="custom" ${config.mode === "custom" ? "checked" : ""}> 使用自定义 ServiceAccount</label>
      </fieldset>
      <div data-java-custom-identity ${config.mode === "custom" ? "" : "hidden"}>
        <label>诊断 ServiceAccount Token<input type="password" name="token" maxlength="7000" autocomplete="new-password"
          placeholder="${config.mode === "custom" && config.subject ? "留空沿用已保存凭据" : "输入用于此范围的诊断凭据"}"></label>
      </div>
      <p class="muted">继承当前集群的现有权限。保存时核验目标命名空间权限，会话仍按服务端准入规则执行。</p>
      <div class="java-session-actions"><button class="button secondary" value="test">仅核验</button>
        <button class="button" value="enable">保存并启用</button>
        ${config.enabled ? '<button class="button secondary" value="disable">停用配置</button>' : ""}</div>
    </form>`;
}

function renderHistory({ history }: JavaExecutorStatus): string {
  if (!history.length) return '<p class="muted">当前范围还没有执行器配置记录。</p>';
  const actions = { enable: "核验并启用", disable: "停用配置", unassign: "解除归属并清除凭据" };
  return `<div class="table-wrap"><table><thead><tr><th>版本</th><th>变更</th><th>操作人</th><th>时间（UTC+8）</th></tr></thead>
    <tbody>${history.map(item => `<tr><td>${item.revision}</td><td>${h(actions[item.action])}</td>
      <td>${h(item.actor)}</td><td>${h(new Date(item.at * 1000).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }))}</td></tr>`).join("")}</tbody>
    </table></div>`;
}
