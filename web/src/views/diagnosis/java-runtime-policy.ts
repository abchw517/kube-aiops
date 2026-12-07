import type { JavaRuntimePolicy, JavaRuntimePolicyStatus } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaApprovalExecutionReason } from "./java-runtime-approvals.ts";

type Scope = { cluster: string; namespace: string };

export function renderJavaRuntimePolicy(scope: Scope): string {
  return `<div class="java-policy-grid" data-java-policy>
    <section class="panel java-policy-card"><h2>范围能力</h2><p class="muted">服务端能力决定实例和工作台可用的操作。</p>
      <div data-java-capabilities></div>
      <button type="button" class="button secondary" data-java-policy-reload ${scope.namespace ? "" : "disabled"}>重新核对能力</button>
    </section>
    <section class="panel java-policy-card"><h2>诊断会话策略</h2><p class="muted">策略适用于当前集群和命名空间的新会话。</p>
      <div data-java-policy-settings></div><p role="status" data-java-policy-notice>${scope.namespace ? "正在读取范围策略…" : "选择授权的命名空间后查看或配置策略。"}</p>
    </section>
    <dialog class="java-runtime-dialog" data-java-policy-confirm aria-labelledby="java-policy-confirm-title">
      <h2 id="java-policy-confirm-title">确认范围策略</h2><div data-java-policy-diff></div>
      <form method="dialog" class="java-session-actions"><button class="button secondary" value="cancel">取消</button><button class="button" value="save">确认保存</button></form>
    </dialog>
  </div>`;
}

function policyError(error: unknown): string {
  switch ((error as { status?: number } | null)?.status) {
    case 401: return "登录会话已过期，请重新登录。";
    case 403: return "当前账号没有此范围的策略权限。";
    case 404: return "运行策略接口未启用，请核对 Web 和 API 的发布版本。";
    case 409: return "策略已被修改，请重新核对后保存。";
    default: return "暂时无法读取或保存策略，请重试。";
  }
}

function capabilityFields(data: JavaRuntimePolicyStatus): string {
  const fields = [
    ["Pod 只读发现", data.discoveryConfigured ? "已配置" : "未配置", !data.discoveryConfigured],
    ["诊断执行器", data.executorConfigured ? "已配置" : "未配置", !data.executorConfigured],
    ["会话执行", data.executionReason === "AVAILABLE" ? "可发起" : javaApprovalExecutionReason(data), data.executionReason !== "AVAILABLE"],
    ["证据调查绑定", data.investigationBound ? "已绑定" : "待配置", !data.investigationBound],
  ] as const;
  return `<dl class="java-runtime-details">${fields.map(([label, value, warn]) => `<dt>${label}</dt><dd><span class="status-pill ${warn ? "warning" : "success"}">${h(value)}</span></dd>`).join("")}</dl>`;
}

function settingsFields(data: JavaRuntimePolicyStatus): string {
  const { policy, canEdit, approvalMandatory } = data;
  return `<form data-java-policy-form>
    <fieldset ${canEdit ? "" : "disabled"}>
      <label class="java-policy-check"><input name="enabled" type="checkbox" ${policy.enabled ? "checked" : ""}>允许发起诊断会话</label>
      <label class="java-policy-check"><input name="requireApproval" type="checkbox" ${policy.requireApproval || approvalMandatory ? "checked" : ""} ${approvalMandatory ? "disabled" : ""}>新会话需要提供审批记录</label>
      ${approvalMandatory ? '<p class="muted">平台要求审批，此范围必须遵循该要求。</p>' : ""}
      <div class="java-policy-fields">
        <label>默认有效期（分钟）<input required type="number" name="defaultTTLMinutes" min="1" max="30" value="${policy.defaultTTLMinutes}"></label>
        <label>活动会话上限<input required type="number" name="maxActive" min="1" max="16" value="${policy.maxActive}"></label>
      </div>
      ${canEdit ? '<button class="button" type="submit">核对并保存</button>' : '<p class="muted">当前账号可查看策略。</p>'}
    </fieldset>
  </form>`;
}

export async function bindJavaRuntimePolicy(root: HTMLElement, scope: Scope): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-policy]");
  const capabilities = panel?.querySelector<HTMLElement>("[data-java-capabilities]");
  const settings = panel?.querySelector<HTMLElement>("[data-java-policy-settings]");
  const notice = panel?.querySelector<HTMLElement>("[data-java-policy-notice]");
  const confirm = panel?.querySelector<HTMLDialogElement>("[data-java-policy-confirm]");
  const diff = confirm?.querySelector<HTMLElement>("[data-java-policy-diff]");
  const reload = panel?.querySelector<HTMLButtonElement>("[data-java-policy-reload]");
  if (!panel || !capabilities || !settings || !notice || !confirm || !diff || !reload || !scope.namespace) return;
  const { apiClient } = await import("../../api/client.ts");
  let current: JavaRuntimePolicyStatus | undefined;
  let draft: JavaRuntimePolicy | undefined;
  let busy = false;
  const load = async (message = "") => {
    if (busy || !panel.isConnected) return;
    busy = reload.disabled = true;
    current = undefined;
    settings.replaceChildren();
    notice.textContent = "正在读取范围策略…";
    try {
      current = await apiClient.getJavaRuntimePolicy(scope);
      capabilities.innerHTML = capabilityFields(current);
      settings.innerHTML = settingsFields(current);
      notice.textContent = message;
    } catch (error) {
      capabilities.replaceChildren();
      notice.textContent = policyError(error);
    } finally { busy = reload.disabled = false; }
  };
  reload.addEventListener("click", () => { void load(); });
  settings.addEventListener("submit", (event) => {
    event.preventDefault();
    if (!current?.canEdit || busy || !(event.target instanceof HTMLFormElement)) return;
    const data = new FormData(event.target);
    draft = {
      revision: current.policy.revision,
      enabled: data.has("enabled"),
      requireApproval: current.approvalMandatory ? current.policy.requireApproval : data.has("requireApproval"),
      defaultTTLMinutes: Number(data.get("defaultTTLMinutes")),
      maxActive: Number(data.get("maxActive")),
    };
    diff.innerHTML = `<dl class="java-runtime-details"><dt>范围</dt><dd>${h(scope.cluster)} / ${h(scope.namespace)}</dd>
      <dt>会话执行</dt><dd>${draft.enabled ? "允许（受运行能力限制）" : "关闭"}</dd>
      <dt>审批要求</dt><dd>${draft.requireApproval || current.approvalMandatory ? "需要审批" : "按平台要求"}</dd>
      <dt>有效期</dt><dd>${draft.defaultTTLMinutes} 分钟</dd><dt>活动会话上限</dt><dd>${draft.maxActive}</dd></dl><p>保存后，当前范围未使用的审批需重新申请。运行中的会话继续执行。</p>`;
    confirm.returnValue = "";
    confirm.showModal();
  });
  confirm.addEventListener("close", async () => {
    const policy = draft;
    draft = undefined;
    if (confirm.returnValue !== "save" || !policy || busy) return;
    busy = reload.disabled = true;
    try {
      await apiClient.saveJavaRuntimePolicy({ ...scope, body: policy });
    } catch (error) {
      notice.textContent = policyError(error);
      return;
    } finally { busy = reload.disabled = false; }
    await load("范围策略已保存。");
  });
  await load();
}
