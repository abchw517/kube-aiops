import type { JavaRuntimeImageChange, JavaRuntimeImages } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";

const sources = { deployment: "部署环境变量", global: "全局默认", cluster: "集群默认", namespace: "命名空间覆盖" };
const states = { PENDING: "待审核", PUBLISHED: "已发布", REJECTED: "已驳回" };
type Scope = { cluster?: string; namespace?: string };

export function renderJavaRuntimeImages(scope: Scope, admin: boolean): string {
  return `<section class="panel java-image-policy" data-java-images>
    <div class="java-session-heading"><div><h2>Arthas 调试镜像</h2><p class="muted">发布供新建会话使用，运行中的会话继续使用原镜像。</p></div>
      <button type="button" class="button secondary" data-image-refresh ${!scope.namespace && !admin ? "disabled" : ""}>刷新配置</button></div>
    <label>发布范围<select data-image-scope ${!scope.namespace && !admin ? "disabled" : ""}>
      ${scope.namespace ? `<option value="namespace">${h(scope.cluster ?? "")} / ${h(scope.namespace)}</option>` : ""}
      ${admin && scope.cluster ? `<option value="cluster">${h(scope.cluster)} · 集群默认</option>` : ""}
      ${admin ? '<option value="global">全局默认</option>' : !scope.namespace ? '<option value="">请选择命名空间</option>' : ""}
    </select></label>
    <p role="status" data-image-feedback>${!scope.namespace && !admin ? "选择授权的命名空间后查看生效镜像。" : ""}</p><div data-image-content></div>
    <dialog class="java-runtime-dialog" data-image-confirm aria-labelledby="image-confirm-title"><h2 id="image-confirm-title"></h2><div data-image-confirm-body></div>
      <form method="dialog" class="java-session-actions"><button class="button secondary" value="cancel">取消</button><button class="button" value="confirm">确认</button></form>
    </dialog>
  </section>`;
}

function imageError(error: unknown): string {
  const status = (error as { status?: number } | null)?.status;
  if (status === 401) return "登录会话已过期，请重新登录。";
  if (status === 403) return "当前账号无权操作此范围的镜像配置。";
  if (status === 404) return "镜像配置接口未启用，请核对 Web 和 API 的发布版本。";
  if (status === 409) return "配置版本已变化，或当前账号不能审核自己的变更。请刷新后重试。";
  if (status === 422) return "镜像须使用 SHA-256 digest，并出现在运维批准清单中。";
  return "镜像配置暂不可读，请检查批准清单或稍后重试。";
}

function imageFields(data: JavaRuntimeImages): string {
  const approved = data.catalog.find(({ image }) => image === data.effective.image);
  const fields = [
    ["配置来源", sources[data.effective.source]],
    ["生效镜像", data.effective.image || "未配置"],
    ["Arthas / JDK", approved ? `${approved.arthasVersion} / ${approved.jdk}` : "—"],
    ["架构", approved?.architectures.join("、") ?? "—"],
    ["配置版本", data.effective.revision ? `v${data.effective.revision}` : "部署默认"],
    ["校验状态", approved ? "已列入运维批准清单" : !data.effective.image ? "待配置" : data.effective.source === "deployment" ? "沿用部署配置" : "已离开批准清单，新诊断暂停"],
  ];
  return `<dl class="java-runtime-details">${fields.map(([key, value]) => `<dt>${key}</dt><dd>${h(value)}</dd>`).join("")}</dl>`;
}

function imageHistory(data: JavaRuntimeImages): string {
  const actions = (id: number, action: string, label: string) => `<button type="button" class="button secondary" data-image-action="${action}" data-image-id="${id}">${label}</button>`;
  return `<details data-image-history><summary>版本历史与审批（${data.history.length}）</summary>
    ${!data.history.length ? '<p class="muted">该范围暂无平台发布记录。</p>' : `<div class="table-wrap"><table aria-label="镜像配置版本"><thead><tr><th>版本 / 镜像</th><th>状态</th><th>申请人 / 审核人</th><th>操作</th></tr></thead>
      <tbody>${data.history.map((row) => `<tr><td><strong>v${row.id}</strong><br>${h(row.image || "继承上级")}</td><td>${states[row.state]}</td><td>${h(row.author)}${row.reviewer ? `<br>${h(row.reviewer)}` : ""}</td><td>
      ${row.state === "PENDING" && row.author !== data.viewer ? actions(row.id, "publish", "批准并发布") + actions(row.id, "reject", "驳回") :
      row.state === "PUBLISHED" && row.id !== data.version ? actions(row.id, "rollback", "申请回滚") : "—"}</td></tr>`).join("")}</tbody></table></div>`}
  </details>`;
}

export async function bindJavaRuntimeImages(root: HTMLElement, range: Scope): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-images]");
  const scope = panel?.querySelector<HTMLSelectElement>("[data-image-scope]");
  const content = panel?.querySelector<HTMLElement>("[data-image-content]");
  const feedback = panel?.querySelector<HTMLElement>("[data-image-feedback]");
  const dialog = panel?.querySelector<HTMLDialogElement>("[data-image-confirm]");
  if (!panel || !scope || !scope.value || !content || !feedback || !dialog) return;
  const { apiClient } = await import("../../api/client.ts");
  let data: JavaRuntimeImages | undefined;
  let validated = "";
  let pending: JavaRuntimeImageChange | undefined;
  let busy = false;

  function selectedScope(): Scope {
    if (scope?.value === "namespace") return range;
    return scope?.value === "cluster" ? { cluster: range.cluster } : {};
  }
  async function load(message = ""): Promise<void> {
    if (!panel?.isConnected || !scope || !content || !feedback || busy) return;
    busy = scope.disabled = true;
    const historyOpen = content.querySelector<HTMLDetailsElement>("[data-image-history]")?.open ?? false;
    data = undefined;
    pending = undefined;
    validated = "";
    feedback.textContent = "正在查询镜像配置…";
    content.replaceChildren();
    try {
      data = await apiClient.getJavaRuntimeImages(selectedScope());
      content.innerHTML = imageFields(data) + (data.canEdit ? `<form data-image-form>
        <label>镜像地址与 digest<input name="image" list="java-approved-images" maxlength="512" required placeholder="registry/repository@sha256:…"></label>
        <datalist id="java-approved-images">${data.catalog.map((entry) => `<option value="${h(entry.image)}">${h(`Arthas ${entry.arthasVersion} / JDK ${entry.jdk}`)}</option>`).join("")}</datalist>
        <p class="muted">${data.catalog.length ? "校验仅接受运维批准清单中的镜像 digest。" : "当前批准清单为空。现有部署默认镜像可继续使用，登记 digest 后可提交新版本。"}</p>
        <div class="java-session-actions"><button type="submit" class="button">校验镜像</button>
        <button type="button" class="button secondary" data-image-action="submit" disabled>提交发布审批</button>
        <button type="button" class="button secondary" data-image-history-open>版本历史</button>
        ${data.version ? '<button type="button" class="button secondary" data-image-action="inherit">恢复继承</button>' : ""}</div></form>${imageHistory(data)}` : "");
      if (historyOpen || message) content.querySelector<HTMLDetailsElement>("[data-image-history]")?.setAttribute("open", "");
      feedback.textContent = message;
    } catch (error) {
      feedback.textContent = imageError(error);
    } finally {
      busy = scope.disabled = false;
    }
  }

  async function mutate(body: JavaRuntimeImageChange): Promise<void> {
    if (!scope || !feedback || busy) return;
    busy = scope.disabled = true;
    try {
      await apiClient.changeJavaRuntimeImage({ ...selectedScope(), body });
    } catch (error) {
      feedback.textContent = imageError(error);
      return;
    } finally {
      busy = scope.disabled = false;
    }
    await load(body.action === "publish" ? "镜像配置已发布。" : body.action === "reject" ? "变更已驳回。" : "已提交，等待另一位管理员审核。");
  }

  function confirm(change: JavaRuntimeImageChange, label: string, image: string): void {
    if (!dialog || !scope) return;
    pending = change;
    const heading = dialog.querySelector<HTMLElement>("#image-confirm-title");
    const detail = dialog.querySelector<HTMLElement>("[data-image-confirm-body]");
    if (!heading || !detail) return;
    heading.textContent = label;
    detail.innerHTML = `<dl class="java-runtime-details"><dt>范围</dt><dd>${h(scope.selectedOptions[0]?.textContent ?? "")}</dd><dt>目标配置</dt><dd>${h(image || "继承上级")}</dd></dl><p>发布后使用新镜像的诊断审批需要重新确认。</p>`;
    dialog.returnValue = "";
    dialog.showModal();
  }

  dialog.addEventListener("close", () => {
    const change = pending;
    pending = undefined;
    if (dialog.returnValue === "confirm" && change) void mutate(change);
  });
  scope.addEventListener("change", () => { void load(); });
  panel.querySelector("[data-image-refresh]")?.addEventListener("click", () => { void load(); });
  content.addEventListener("input", () => {
    validated = "";
    const submit = content.querySelector<HTMLButtonElement>('[data-image-action="submit"]');
    if (submit) submit.disabled = true;
    feedback.textContent = "";
  });
  content.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (!data?.canEdit || busy || !(event.target instanceof HTMLFormElement)) return;
    const form = event.target;
    const image = String(new FormData(form).get("image") ?? "").trim();
    const submit = form.querySelector<HTMLButtonElement>('[data-image-action="submit"]');
    validated = "";
    if (submit) submit.disabled = true;
    busy = scope.disabled = true;
    feedback.textContent = "正在校验镜像…";
    try {
      await apiClient.changeJavaRuntimeImage({ ...selectedScope(), body: { action: "validate", image, version: data.version } });
      if (String(new FormData(form).get("image") ?? "").trim() !== image) return;
      validated = image;
      if (submit) submit.disabled = false;
      feedback.textContent = "镜像通过批准清单校验，可提交发布审批。";
    } catch (error) {
      feedback.textContent = imageError(error);
    } finally {
      busy = scope.disabled = false;
    }
  });
  content.addEventListener("click", (event) => {
    const target = event.target as Element;
    if (target.closest("[data-image-history-open]")) {
      const history = content.querySelector<HTMLDetailsElement>("[data-image-history]");
      if (history) { history.open = true; history.querySelector("summary")?.focus(); }
      return;
    }
    const control = target.closest<HTMLButtonElement>("[data-image-action]");
    if (!control || !data?.canEdit || control.disabled || busy) return;
    const row = data.history.find(({ id }) => id === Number(control.dataset.imageId));
    switch (control.dataset.imageAction) {
      case "submit":
        if (validated) confirm({ action: "submit", version: data.version, image: validated }, "提交镜像配置审批", validated);
        break;
      case "inherit": confirm({ action: "inherit", version: data.version }, "申请恢复继承", ""); break;
      case "rollback":
        if (row) confirm({ action: row.image ? "submit" : "inherit", version: data.version, image: row.image }, "申请回滚镜像", row.image);
        break;
      case "publish":
      case "reject":
        if (row) confirm({ action: control.dataset.imageAction, version: row.id }, control.dataset.imageAction === "publish" ? "批准并发布镜像" : "驳回镜像变更", row.image);
    }
  });
  await load();
}
