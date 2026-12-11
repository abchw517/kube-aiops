import type { JavaRuntimeImageChange, JavaRuntimeImages } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { imageDate, imageSources, renderHistory, renderHistoryResults, renderRollbackComparison, renderVersionDetails, rollbackAvailable, shortImage } from "./java-runtime-image-history.ts";
import type { HistoryView } from "./java-runtime-image-history.ts";

export { imageSources } from "./java-runtime-image-history.ts";
const tabs = { publish: "发布配置", catalog: "镜像清单", history: "版本历史" };
type Tab = keyof typeof tabs;
type Scope = { cluster?: string; namespace?: string };

export function renderJavaRuntimeImages(scope: Scope): string {
  return `<section class="panel java-image-policy" data-java-images>
    <div class="java-session-heading java-image-header"><h2>Arthas 调试镜像</h2>
      <div class="java-row-actions"><label>发布范围<select data-image-scope>
      ${scope.cluster && scope.namespace ? `<option value="namespace">${h(scope.cluster)} / ${h(scope.namespace)}</option>` : ""}
      ${scope.cluster ? `<option value="cluster">${h(scope.cluster)} · 集群默认</option>` : ""}
      <option value="global" ${scope.namespace ? "" : "selected"}>全局默认</option>
    </select></label><button type="button" class="button secondary" data-image-refresh>刷新镜像状态</button></div></div>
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
  if (code === "IMAGE_DELETE_UNAVAILABLE") return "该版本已删除、当前生效或配置已变化，请关闭弹窗并刷新。";
  if (status === 401) return "登录会话已过期，请重新登录。";
  if (status === 403) return "当前账号无权操作此范围的镜像配置。";
  if (status === 404) return "镜像配置接口未启用，请核对 Web 和 API 的发布版本。";
  if (status === 409) return "镜像版本已变化或目标不可用，请刷新配置后重试。";
  return "镜像配置操作失败，请稍后重试。";
}

function imageReference(image: string): string {
  if (!image) return "继承上级";
  return `<details class="java-image-reference"><summary><code>${h(shortImage(image))}</code></summary><div class="java-row-actions"><code>${h(image)}</code><button type="button" class="button secondary" data-image-copy>复制完整地址</button></div></details>`;
}

function imageOverview(data: JavaRuntimeImages, scope: string): string {
  const active = data.effective;
  if (!active) return "";
  const entry = data.catalog.find(({ image }) => image === active.image);
  const previous = data.history.find(row => rollbackAvailable(data, row));
  const canInherit = data.canPublish && scope !== "global" && data.version > 0 && Boolean(data.history[0]?.image);
  return `<div class="java-session-heading">
      <div><div class="java-image-version"><span class="status-pill ${active.image ? "success" : "warning"}">${active.image ? "当前生效" : "待发布"}</span>
      <h3>${h(entry?.name || (active.image ? "Arthas 调试镜像" : "暂无生效镜像"))}${active.revision ? ` · v${active.revision}` : ""}</h3></div>
      ${active.image ? `<p class="muted">${imageSources[active.source]}
      ${data.version && data.version !== active.revision ? ` · 本范围配置 v${data.version} 继承上级` : ""}
      ${entry ? ` · Arthas ${h(entry.arthasVersion)} / ${h(entry.jdk)} · ${h(entry.architectures.join("、"))}` : ""}</p>
      <code>${h(shortImage(active.image))}</code><code hidden data-image-copy-reference>${h(active.image)}</code>` : ""}</div>
      <div class="java-row-actions">
        ${active.image ? '<button type="button" class="button secondary" data-image-copy data-image-copy-current>复制镜像地址</button>' : ""}
        ${previous ? `<button type="button" class="button secondary" data-image-action="rollback" data-image-id="${previous.id}">回滚到 v${previous.id}</button>` : ""}
        ${data.canPublish ? '<button type="button" class="button" data-image-open-publish>发布镜像</button>' : ""}
        ${canInherit ? '<button type="button" class="button secondary" data-image-action="inherit">恢复继承</button>' : ""}
      </div></div>`;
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
  let historyView: HistoryView = "available";
  let query = "";
  let dialogOpener: HTMLElement | undefined;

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
    content.innerHTML = tab === "catalog" ? imageCatalog(data) : tab === "publish" ? imagePublish(data, scope.value, label()) : renderHistory(data, historyView, query);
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
    historyView = "available";
    query = "";
    await load(success);
    feedback.tabIndex = -1;
    feedback.focus();
    onChange?.();
  };

  const showDialog = (title: string, fields: string, action: string, submitLabel: string, id = 0, opener?: HTMLElement): void => {
    dialogOpener = opener;
    dialog.innerHTML = `<form data-image-dialog-form data-image-dialog-action="${action}" data-image-id="${id}"><h2 id="image-confirm-title">${title}</h2>
      ${fields}<p role="alert" data-image-form-error></p>
      <div class="java-session-actions"><button type="button" class="button secondary" data-image-cancel${action === "delete" ? " autofocus" : ""}>${submitLabel ? "取消" : "关闭"}</button>
      ${submitLabel ? `<button type="submit" class="button${action === "delete" ? " java-image-danger-button" : ""}">${submitLabel}</button>` : ""}</div></form>`;
    dialog.showModal();
  };

  scope.addEventListener("change", () => { query = ""; void load(); });
  const renderHistoryRows = (): void => {
    const results = content.querySelector("[data-image-history-results]");
    if (data && results) results.innerHTML = renderHistoryResults(data, historyView, query);
  };
  content.addEventListener("input", event => {
    if (event.target instanceof HTMLInputElement && event.target.matches("[data-image-history-search]")) {
      query = event.target.value;
      renderHistoryRows();
    }
  });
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
    const historyTab = event.target.closest<HTMLButtonElement>("button[data-image-history-view]");
    if (historyTab) {
      historyView = historyTab.dataset.imageHistoryView === "deleted" ? "deleted" : "available";
      for (const button of content.querySelectorAll("button[data-image-history-view]")) {
        button.setAttribute("aria-pressed", String(button === historyTab));
      }
      renderHistoryRows();
      feedback.textContent = "";
      return;
    }
    const more = event.target.closest<HTMLDetailsElement>("[data-image-more]");
    for (const menu of content.querySelectorAll<HTMLDetailsElement>("[data-image-more][open]")) {
      if (menu !== more) menu.open = false;
    }
    if (event.target.closest("[data-image-open-publish]") && data.canPublish) {
      tab = "publish";
      render();
      content.querySelector<HTMLElement>("[data-image-form] select, [data-image-action=register-publish]")?.focus();
      return;
    }
    const copy = event.target.closest("[data-image-copy]");
    if (copy) {
      const reference = copy.hasAttribute("data-image-copy-current") ? overview.querySelector<HTMLElement>("[data-image-copy-reference]") : copy.parentElement?.querySelector("code");
      const notice = dialog.open ? dialog.querySelector("[data-image-form-error]") ?? feedback : feedback;
      if (reference?.textContent) {
        void (async () => {
          try {
            await navigator.clipboard.writeText(reference.textContent ?? "");
            notice.textContent = "已复制镜像地址。";
          } catch {
            reference.hidden = false;
            const range = document.createRange();
            range.selectNodeContents(reference);
            document.getSelection()?.removeAllRanges();
            document.getSelection()?.addRange(range);
            notice.textContent = "已选中镜像地址，请手动复制。";
          }
        })();
      }
      return;
    }
    const control = event.target.closest<HTMLButtonElement>("button[data-image-action]");
    if (!control) return;
    const action = control.dataset.imageAction;
    const opener = more?.querySelector<HTMLElement>("summary") ?? control;
    if (more) more.open = false;
    if ((action === "register" || action === "register-publish") && data.canRegister &&
        (action === "register" || data.canPublish)) {
      const publish = action === "register-publish";
      const fields = `${publish ? `<p>发布范围 · ${h(label())}</p>` : ""}${registrationFields}
        <label>${publish ? "发布说明" : "备注（选填）"}<textarea name="note" maxlength="240"${publish ? " required" : ""}></textarea></label>`;
      showDialog(publish ? "登记并发布镜像" : "登记 Arthas 镜像", fields, action, publish ? "登记并立即发布" : "保存镜像");
      return;
    }
    const target = Number(control.dataset.imageId);
    const row = data.history.find(({ id }) => id === target);
    const details = row ?? data.deletedHistory?.find(({ id }) => id === target);
    if (action === "details" && details) {
      showDialog(`版本 v${details.id}`, `<p class="muted">${h(label())}</p>${renderVersionDetails(details)}
        ${imageReference(details.image)}`, action, "", details.id, opener);
    } else if (action === "rollback" && row && rollbackAvailable(data, row)) {
      showDialog(`回滚到 v${row.id}`, `<p class="muted">${h(label())}</p>${renderRollbackComparison(data, row)}
        <p class="java-impact-note">${row.image ? "" : "此操作恢复继承策略，采用上级范围届时生效的镜像。"}回滚会生成新版本，仅新建会话使用。</p>
        <label>回滚原因<textarea name="note" required maxlength="240" placeholder="填写原因或关联工单"></textarea></label>`, action, "确认回滚", row.id, opener);
    } else if (action === "delete" && data.canDelete && row && row.id !== data.version) {
      showDialog(`删除版本 v${row.id}？`, `<p class="muted">${h(label())}</p><p>${h(row.image ? shortImage(row.image) : "继承上级镜像")}</p>
        <p class="java-impact-note java-image-delete-impact">该版本将退出可回滚列表。「已删除」保留操作留痕，当前生效配置和仓库制品继续可用。</p>`, action, "确认删除", row.id, opener);
    } else if (action === "inherit" && data.canPublish) {
      showDialog("恢复继承", `<p>${h(label())} · 恢复后，新会话使用上级范围的镜像。</p>
        <label>操作说明<textarea name="note" required maxlength="240"></textarea></label>`, action, "确认恢复");
    }
  });
  content.addEventListener("keydown", event => {
    const open = content.querySelector<HTMLDetailsElement>("[data-image-more][open]");
    if (event.key === "Escape" && open) {
      event.preventDefault();
      open.open = false;
      open.querySelector("summary")?.focus();
    }
  });
  dialog.addEventListener("close", () => {
    if (dialog.open) return;
    if (document.activeElement === document.body || dialog.contains(document.activeElement)) dialogOpener?.focus();
    dialogOpener = undefined;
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
    } else if (action === "delete" && data.canDelete) {
      const target = Number(form.dataset.imageId);
      void mutate({ action, version: data.version, target }, form, `已删除 v${target}，可在「已删除」查看操作记录。`);
    } else if (action === "rollback" && data.canRollback) {
      void mutate({ action, version: data.version, target: Number(form.dataset.imageId), note: value("note") }, form, "回滚已生效，已生成新版本。");
    } else if (action === "inherit" && data.canPublish) {
      void mutate({ action, version: data.version, note: value("note") }, form, "已恢复继承，已生成新版本。");
    }
  });
  await load();
}
