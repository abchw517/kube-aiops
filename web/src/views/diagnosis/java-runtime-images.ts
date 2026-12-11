import type { JavaRuntimeImageChange, JavaRuntimeImages } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { javaSessionDate } from "./java-runtime-sessions.ts";

export const imageSources = { deployment: "部署环境变量", global: "全局默认", cluster: "集群默认", namespace: "命名空间覆盖" };
const tabs = { publish: "发布配置", catalog: "镜像清单", history: "版本历史" };
type Tab = keyof typeof tabs;
type Scope = { cluster?: string; namespace?: string };

export function renderJavaRuntimeImages(scope: Scope): string {
  return `<section class="panel java-image-policy" data-java-images>
    <div class="java-session-heading"><div><h2>Arthas 调试镜像</h2><p class="muted">发布或回滚后，新建会话使用生效镜像。运行中的会话继续使用启动时的镜像。</p></div>
      <button type="button" class="button secondary" data-image-refresh>刷新镜像状态</button></div>
    <p class="muted">生效顺序：命名空间覆盖 › 集群默认 › 平台全局默认</p>
    <label>发布范围<select data-image-scope>
      ${scope.cluster && scope.namespace ? `<option value="namespace">${h(scope.cluster)} / ${h(scope.namespace)}</option>` : ""}
      ${scope.cluster ? `<option value="cluster">${h(scope.cluster)} · 集群默认</option>` : ""}
      <option value="global" ${scope.namespace ? "" : "selected"}>全局默认</option>
    </select></label>
    <p role="status" data-image-feedback></p>
    <section class="java-image-effective" data-image-effective aria-label="当前生效镜像" hidden></section>
    <div class="java-runtime-tabs" aria-label="镜像配置视图" data-image-tabs hidden>
      ${Object.entries(tabs).map(([key, label]) => `<button type="button" data-image-tab="${key}" aria-pressed="${key === "history"}">${label}</button>`).join("")}
    </div>
    <div data-image-content></div>
    <dialog class="java-runtime-dialog" data-image-confirm aria-labelledby="image-confirm-title"></dialog>
  </section>`;
}

function imageError(error: unknown): string {
  const { status, body } = (error ?? {}) as { status?: number; body?: { error?: { code?: string } } };
  const code = body?.error?.code;
  if (code === "IMAGE_ALREADY_REGISTERED") return "该镜像已登记，可在镜像清单中查看。";
  if (code === "INVALID_IMAGE_DIGEST") return "请粘贴 Harbor 制品中的完整摘要引用，格式为 repository@sha256: 后接 64 位十六进制字符。";
  if (code === "IMAGE_NOT_REGISTERED") return "该镜像尚未登记，请先在镜像清单中登记。";
  if (code === "INVALID_IMAGE_METADATA") return "请检查 Arthas 版本、JDK、架构和备注。";
  if (code === "INVALID_IMAGE_CHANGE") return "请检查版本和操作说明。";
  if (status === 401) return "登录会话已过期，请重新登录。";
  if (status === 403) return "当前账号无权操作此范围的镜像配置。";
  if (status === 404) return "镜像配置接口未启用，请核对 Web 和 API 的发布版本。";
  if (status === 409) return "镜像版本已变化或目标不可用，请刷新配置后重试。";
  return "镜像配置操作失败，请稍后重试。";
}

function imageReference(image: string): string {
  if (!image) return "继承上级";
  const digest = image.split("@sha256:")[1];
  const short = digest?.length === 64 ? `sha256:${digest.slice(0, 12)}…${digest.slice(-6)}` : image;
  return `<details class="java-image-reference"><summary><code>${h(short)}</code></summary><div class="java-row-actions"><code>${h(image)}</code><button type="button" class="button secondary" data-image-copy>复制完整地址</button></div></details>`;
}

function imageOverview(data: JavaRuntimeImages, scope: string): string {
  const active = data.effective;
  if (!active) return "";
  const entry = data.catalog.find(({ image }) => image === active.image);
  const previous = data.history.find(row => row.id !== data.version && row.image && row.image !== active.image);
  const canInherit = data.canPublish && scope !== "global" && data.version > 0 && Boolean(data.history[0]?.image);
  return `<div class="java-session-heading">
      <div><span class="status-pill ${active.image ? "success" : "warning"}">${active.image ? "当前生效" : "待发布"}</span>
      <h3>${h(entry?.name || (active.image ? "Arthas 调试镜像" : "暂无生效镜像"))}</h3></div>
      <div class="java-row-actions">
        ${previous && data.canRollback ? `<button type="button" class="button secondary" data-image-action="rollback" data-image-id="${previous.id}">回滚到 v${previous.id}</button>` : ""}
        ${data.canPublish ? '<button type="button" class="button" data-image-open-publish>发布镜像</button>' : ""}
        ${canInherit ? '<button type="button" class="button secondary" data-image-action="inherit">恢复继承</button>' : ""}
      </div></div>
      ${active.image ? `<p class="muted">${h(imageSources[active.source])} · ${active.revision ? `v${active.revision}` : "部署默认"}
      ${entry ? ` · Arthas ${h(entry.arthasVersion)} / ${h(entry.jdk)} · ${h(entry.architectures.join("、"))}` : ""}</p>${imageReference(active.image)}` : ""}`;
}

function imageDate(timestamp: number): string {
  return timestamp > 0 ? javaSessionDate(new Date(timestamp).toISOString()) : "—";
}

function imageCatalog(data: JavaRuntimeImages): string {
  return `<div class="java-session-heading"><p class="muted">各发布范围共用此镜像清单。</p>
    ${data.canRegister ? '<button type="button" class="button" data-image-action="register">登记镜像</button>' : ""}</div>
    ${data.catalog.length ? `<div class="table-wrap"><table aria-label="镜像清单"><thead><tr><th>镜像 / 构建信息</th><th>登记人 / 时间</th><th>备注</th></tr></thead>
    <tbody>${data.catalog.map((entry) => `<tr><td>${entry.name ? `<strong>${h(entry.name)}</strong><br>` : ""}${imageReference(entry.image)}<small>Arthas ${h(entry.arthasVersion)} · JDK ${h(entry.jdk)} · ${h(entry.architectures.join(" / "))}</small></td>
      <td>${h(entry.author)}<br><small>${imageDate(entry.createdAt)}</small></td><td>${h(entry.note || "—")}</td></tr>`).join("")}</tbody></table></div>`
    : '<p class="muted">尚未登记镜像。登记后可在发布配置中选用。</p>'}`;
}

function imagePublish(data: JavaRuntimeImages, scope: string, label: string): string {
  if (!data.canPublish) return '<p class="muted">当前账号可查看镜像配置。</p>';
  const canInherit = scope !== "global" && data.version > 0 && Boolean(data.history[0]?.image);
  return `<h3>发布到 ${h(label)}</h3>
    ${data.catalog.length ? `<form data-image-form>
      <label>选择已登记镜像<select name="image" required><option value="">请选择镜像</option>
        ${data.catalog.map((entry) => `<option ${entry.image === data.history[0]?.image ? "disabled" : ""} value="${h(entry.image)}">${h(`${entry.name ? `${entry.name} · ` : ""}Arthas ${entry.arthasVersion} · ${entry.image}`)}</option>`).join("")}</select></label>
      <label>发布说明<textarea name="note" required maxlength="240" placeholder="填写升级原因或关联工单"></textarea></label>
      <button type="submit" class="button">发布镜像</button></form>` : '<p class="muted">暂无可发布镜像。</p>'}
    <div class="java-session-actions java-image-publish-actions">${data.canRegister ? '<button type="button" class="button secondary" data-image-action="register-publish">登记并发布</button>' : ""}
    ${canInherit ? '<button type="button" class="button secondary" data-image-action="inherit">恢复继承</button>' : ""}</div>`;
}

function imageHistory(data: JavaRuntimeImages, label: string): string {
  return `<p class="muted">${h(label)} · 每次发布、恢复继承和回滚都会创建新版本。</p>
    ${data.history.length ? `<div class="table-wrap"><table aria-label="镜像配置版本"><thead><tr><th>版本 / 操作</th><th>镜像 / 操作说明</th><th>操作人 / 时间</th><th>操作</th></tr></thead>
      <tbody>${data.history.map((row) => `<tr${row.id === data.version ? ' class="java-image-current"' : ""}><td><strong>v${row.id}</strong> ${row.id === data.version ? `<span class="status-pill success">${row.image ? "当前生效" : "当前配置"}</span>` : ""}
      <br><small>${row.rollbackFrom ? `回滚到 v${row.rollbackFrom}` : row.operation === "register-publish" ? "登记并发布" : row.image ? "发布" : "恢复继承"}</small></td>
      <td>${imageReference(row.image || "")}<small>${h(row.note || "—")}</small></td><td>${h(row.author)}<br><small>${imageDate(row.createdAt)}</small></td>
      <td>${data.canRollback && row.id !== data.version && row.image !== data.history[0]?.image ? `<button type="button" class="button secondary" data-image-action="rollback" data-image-id="${row.id}">回滚</button>` : "—"}</td></tr>`).join("")}</tbody></table></div>`
    : '<p class="muted">当前范围暂无版本记录。</p>'}`;
}

const registrationFields = `<label>镜像地址与 digest<input name="image" required maxlength="512" placeholder="registry/repository@sha256:…"></label>
  <small class="muted">在 Harbor 制品详情复制 Digest 引用。可直接粘贴带有 digest 的 docker pull 命令。</small>
  <label>镜像名称<input name="name" required maxlength="60"></label>
  <label>Arthas 版本<input name="arthasVersion" required maxlength="40"></label>
  <label>JDK 版本<input name="jdk" required maxlength="40"></label>
  <label>镜像架构<select name="architectures" required><option value="amd64">amd64</option><option value="arm64">arm64</option><option value="amd64,arm64">amd64 / arm64</option></select></label>
  `;

export async function bindJavaRuntimeImages(root: HTMLElement, range: Scope, onChange?: () => void): Promise<void> {
  const panel = root.querySelector<HTMLElement>("[data-java-images]");
  const scope = panel?.querySelector<HTMLSelectElement>("[data-image-scope]");
  const content = panel?.querySelector<HTMLElement>("[data-image-content]");
  const overview = panel?.querySelector<HTMLElement>("[data-image-effective]");
  const nav = panel?.querySelector<HTMLElement>("[data-image-tabs]");
  const feedback = panel?.querySelector<HTMLElement>("[data-image-feedback]");
  const dialog = panel?.querySelector<HTMLDialogElement>("[data-image-confirm]");
  if (!panel || !scope || !content || !overview || !nav || !feedback || !dialog) return;
  const { apiClient } = await import("../../api/client.ts");
  let data: JavaRuntimeImages | undefined;
  let tab: Tab = "history";
  let busy = false;

  const label = () => scope.selectedOptions[0]?.textContent ?? "";
  const selectedScope = (): Scope => {
    if (scope.value === "namespace") return range;
    return scope.value === "cluster" ? { cluster: range.cluster } : {};
  };

  const render = (): void => {
    if (!data) return;
    if (!data.effective) tab = "catalog";
    overview.hidden = !data.effective;
    overview.innerHTML = imageOverview(data, scope.value);
    nav.hidden = !data.effective;
    for (const button of nav.querySelectorAll<HTMLButtonElement>("[data-image-tab]")) {
      button.setAttribute("aria-pressed", String(button.dataset.imageTab === tab));
    }
    content.innerHTML = tab === "catalog" ? imageCatalog(data) : tab === "publish" ? imagePublish(data, scope.value, label()) : imageHistory(data, label());
  };

  const load = async (message = ""): Promise<void> => {
    if (!panel.isConnected || busy) return;
    busy = scope.disabled = true;
    feedback.textContent = "正在查询镜像配置…";
    overview.hidden = nav.hidden = true;
    content.replaceChildren();
    data = undefined;
    try {
      data = await apiClient.getJavaRuntimeImages(selectedScope());
      render();
      feedback.textContent = message;
    } catch (error) {
      feedback.textContent = !range.namespace && scope.value === "global" && (error as { status?: number }).status === 403
        ? "选择授权的命名空间后查看生效镜像。"
        : imageError(error);
    } finally {
      busy = scope.disabled = false;
    }
  };

  const mutate = async (body: JavaRuntimeImageChange, form: HTMLFormElement, success: string): Promise<void> => {
    if (busy) return;
    const notification = dialog.open ? dialog.querySelector<HTMLElement>("[data-image-form-error]") ?? feedback : feedback;
    const submit = form.querySelector<HTMLButtonElement>('button[type="submit"]');
    if (submit) submit.disabled = true;
    busy = scope.disabled = true;
    notification.textContent = "";
    try {
      await apiClient.changeJavaRuntimeImage({ ...(body.action === "register" ? {} : selectedScope()), body });
    } catch (error) {
      notification.textContent = imageError(error);
      return;
    } finally {
      if (submit) submit.disabled = false;
      busy = scope.disabled = false;
    }
    if (dialog.open) dialog.close();
    tab = body.action === "register" ? "catalog" : "history";
    await load(success);
    onChange?.();
  };

  const showDialog = (title: string, fields: string, action: string, submitLabel: string, id = 0): void => {
    dialog.innerHTML = `<form data-image-dialog-form data-image-dialog-action="${action}" data-image-id="${id}"><h2 id="image-confirm-title">${title}</h2>
      ${fields}<p role="alert" data-image-form-error></p>
      <div class="java-session-actions"><button type="button" class="button secondary" data-image-cancel>取消</button><button type="submit" class="button">${submitLabel}</button></div></form>`;
    dialog.showModal();
  };

  scope.addEventListener("change", () => { void load(); });
  panel.querySelector("[data-image-refresh]")?.addEventListener("click", () => { void load(); });
  nav.addEventListener("click", (event) => {
    const key = (event.target as Element).closest<HTMLButtonElement>("[data-image-tab]")?.dataset.imageTab as Tab | undefined;
    if (key && !busy) { tab = key; render(); feedback.textContent = ""; }
  });
  content.addEventListener("submit", (event) => {
    event.preventDefault();
    if (!data?.canPublish || !(event.target instanceof HTMLFormElement)) return;
    const fields = new FormData(event.target);
    void mutate({ action: "publish", version: data.version, image: String(fields.get("image")), note: String(fields.get("note")).trim() }, event.target, "镜像配置已发布。");
  });
  panel.addEventListener("click", (event) => {
    if (!(event.target instanceof Element) || !data || busy) return;
    if (event.target.closest("[data-image-open-publish]") && data.canPublish) {
      tab = "publish";
      render();
      content.querySelector<HTMLElement>("[data-image-form] select, [data-image-action=register-publish]")?.focus();
      return;
    }
    const copy = event.target.closest("[data-image-copy]");
    if (copy) {
      const reference = copy.parentElement?.querySelector("code");
      if (reference?.textContent) {
        void (async () => {
          try {
            await navigator.clipboard.writeText(reference.textContent ?? "");
            feedback.textContent = "已复制镜像地址。";
          } catch {
            const range = document.createRange();
            range.selectNodeContents(reference);
            document.getSelection()?.removeAllRanges();
            document.getSelection()?.addRange(range);
            feedback.textContent = "已选中镜像地址，请手动复制。";
          }
        })();
      }
      return;
    }
    const control = event.target.closest<HTMLButtonElement>("button[data-image-action]");
    if (!control) return;
    const action = control.dataset.imageAction;
    if ((action === "register" || action === "register-publish") && data.canRegister &&
        (action === "register" || data.canPublish)) {
      const publish = action === "register-publish";
      const fields = `${publish ? `<p>发布范围 · ${h(label())}</p>` : ""}${registrationFields}
        <label>${publish ? "发布说明" : "备注（选填）"}<textarea name="note" maxlength="240"${publish ? " required" : ""}></textarea></label>`;
      showDialog(publish ? "登记并发布镜像" : "登记 Arthas 镜像", fields, action, publish ? "登记并立即发布" : "保存镜像");
      return;
    }
    const row = data.history.find(({ id }) => id === Number(control.dataset.imageId));
    if (action === "rollback" && data.canRollback && row) {
      showDialog(`回滚到 v${row.id}`, `<p>${h(label())} · 当前配置 v${data.version}</p>${imageReference(row.image || "")}
        <p class="java-impact-note">回滚将生成新版本，只影响新建会话。</p>
        <label>回滚原因<textarea name="note" required maxlength="240"></textarea></label>`, action, "确认回滚", row.id);
    } else if (action === "inherit" && data.canPublish) {
      showDialog("恢复继承", `<p>${h(label())} · 恢复后，新会话使用上级范围的镜像。</p>
        <label>操作说明<textarea name="note" required maxlength="240"></textarea></label>`, action, "确认恢复");
    }
  });
  dialog.addEventListener("cancel", (event) => { if (busy) event.preventDefault(); });
  dialog.addEventListener("click", (event) => {
    if (!busy && (event.target as Element).closest("[data-image-cancel]")) dialog.close();
  });
  dialog.addEventListener("submit", (event) => {
    event.preventDefault();
    if (!data || !(event.target instanceof HTMLFormElement)) return;
    const form = event.target;
    const fields = new FormData(form);
    const value = (name: string) => String(fields.get(name) ?? "").trim();
    const action = form.dataset.imageDialogAction;
    if ((action === "register" || action === "register-publish") && data.canRegister &&
        (action === "register" || data.canPublish)) {
      void mutate({
        action, name: value("name"), image: value("image").replace(/^docker\s+pull\s+/i, ""),
        arthasVersion: value("arthasVersion"), jdk: value("jdk"),
        architectures: value("architectures").split(",").filter((arch) => arch === "amd64" || arch === "arm64"),
        version: action === "register-publish" ? data.version : undefined, note: value("note"),
      }, form, action === "register-publish" ? "登记与发布已完成，新会话立即使用。" : "镜像已登记，可在发布配置中选用。");
    } else if (action === "rollback" && data.canRollback) {
      void mutate({ action, version: data.version, target: Number(form.dataset.imageId), note: value("note") }, form, "回滚已生效，已生成新版本。");
    } else if (action === "inherit" && data.canPublish) {
      void mutate({ action, version: data.version, note: value("note") }, form, "已恢复继承，已生成新版本。");
    }
  });
  await load();
}
