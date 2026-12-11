import type { JavaRuntimeSession, JavaSessionTTLList, JavaSessionTTLRule } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";

const levels: Record<JavaSessionTTLRule["level"], string> = {
  application: "应用", cluster: "集群", environment: "环境", global: "全局",
  namespace: "旧命名空间策略", default: "平台默认",
};

const ordered = ["application", "cluster", "environment", "global", "namespace", "default"] as const;
const defaultRule: JavaSessionTTLRule = { level: "global", minutes: 15, revision: 0 };

export function javaSessionTTLLabel(rule?: JavaSessionTTLRule): string {
  if (!rule) return "原会话记录";
  const target = [rule.environment, rule.cluster, rule.namespace, rule.application].filter(Boolean).join(" / ");
  return target ? `${levels[rule.level]} · ${target}` : levels[rule.level];
}

export function javaSessionTTLMinutes(session: JavaRuntimeSession): string {
  if (session.ttlPolicy) return `${session.ttlPolicy.minutes} 分钟`;
  const seconds = Math.round((Date.parse(session.expiresAt) - Date.parse(session.createdAt)) / 1000);
  if (!Number.isSafeInteger(seconds) || seconds < 0) return "—";
  return seconds % 60 ? `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒` : `${seconds / 60} 分钟`;
}

export function renderJavaSessionTTL(): string {
  return `<div class="java-ttl" data-java-ttl>
    <div class="java-policy-grid">
      <section class="panel java-policy-card"><div class="java-session-heading"><h2>全局默认</h2><button class="button secondary" type="button" data-ttl-global disabled>编辑默认值</button></div>
        <p class="java-ttl-minutes" data-ttl-default>—</p><p class="muted">未匹配更高优先级的规则时使用。</p></section>
      <section class="panel java-policy-card"><h2>生效顺序</h2><p class="java-ttl-order">应用 → 集群 → 环境 → 全局</p><p class="muted">保存后仅新建会话使用新配置。未设置新规则时，沿用已有命名空间策略或平台默认值。</p></section>
    </div>
    <div class="java-ttl-grid">
      <section class="panel java-policy-card"><div class="java-session-heading"><h2>范围覆盖</h2><button class="button" type="button" data-ttl-add disabled>新增覆盖</button></div>
        <div class="java-runtime-filter"><label>范围<select data-ttl-filter><option value="">全部范围</option><option value="environment">环境</option><option value="cluster">集群</option><option value="application">应用</option></select></label>
          <label>搜索<input type="search" placeholder="搜索范围目标" data-ttl-search></label></div>
        <div class="table-wrap"><table aria-label="会话有效期范围覆盖"><thead><tr><th>范围</th><th>目标</th><th>有效期</th><th>操作</th></tr></thead><tbody data-ttl-rows></tbody></table></div>
      </section>
      <section class="panel java-policy-card"><h2>生效预览</h2><p class="muted">选择一个诊断目标，查看新会话的配置来源。</p>
        <form class="java-create-form" data-ttl-preview>
          <label>集群<select name="cluster" required></select></label><label>命名空间<select name="namespace" required></select></label>
          <label>应用<input name="application" list="java-ttl-preview-apps" maxlength="253" placeholder="留空预览命名空间范围"></label>
          <datalist id="java-ttl-preview-apps"></datalist><button class="button secondary" type="submit">查看生效时长</button>
        </form><div class="java-ttl-preview-result" data-ttl-preview-result aria-live="polite"></div>
      </section>
    </div>
    <p data-ttl-status role="status"></p>
    <dialog class="java-runtime-dialog" data-ttl-dialog aria-labelledby="java-ttl-dialog-title">
      <form class="java-create-form" data-ttl-editor><h2 id="java-ttl-dialog-title"></h2><p class="muted" data-ttl-context></p>
        <label data-ttl-level>范围级别<select name="level"><option value="environment">环境</option><option value="cluster">集群</option><option value="application">应用</option></select></label>
        <label data-ttl-environment>环境<select name="environment"></select></label>
        <label data-ttl-cluster>集群<select name="cluster"></select></label>
        <label data-ttl-namespace>命名空间<select name="namespace"></select></label>
        <label data-ttl-application>应用<input name="application" list="java-ttl-editor-apps" maxlength="253" placeholder="选择或输入应用名称"></label>
        <datalist id="java-ttl-editor-apps"></datalist>
        <label data-ttl-time>会话有效期（1–30 分钟）<input name="minutes" type="number" min="1" max="30" step="1"></label>
        <p class="muted" data-ttl-dialog-status role="status"></p>
        <div class="java-row-actions"><button class="button secondary" data-ttl-cancel type="button">取消</button><button class="button" type="submit">保存配置</button></div>
      </form>
    </dialog>
  </div>`;
}

function fillSelect(select: HTMLSelectElement, options: ReadonlyArray<{ id: string; name: string }>, selected = "", placeholder = "请选择"): void {
  select.replaceChildren(new Option(placeholder, ""), ...options.map(({ id, name }) => new Option(name === id ? name : `${name} (${id})`, id)));
  select.value = options.some(item => item.id === selected) ? selected : "";
  if (!select.value && options.length === 1) select.value = options[0]?.id ?? "";
}

function ttlError(error: unknown): string {
  const status = (error as { status?: number } | null)?.status;
  if (status === 403) return "当前账号没有管理会话有效期的权限。";
  if (status === 409) return "配置已被其他用户更新，请重新打开后再试。";
  if (status === 400) return "请检查所选范围、目标与有效期。";
  return "读取或保存会话有效期失败，请稍后重试。";
}

export async function bindJavaSessionTTL(panel: HTMLElement, initial: { cluster: string; namespace: string }): Promise<void> {
  const area = panel.querySelector<HTMLElement>("[data-java-ttl]");
  if (!area || area.dataset.bound) return;
  const global = area.querySelector<HTMLButtonElement>("[data-ttl-global]");
  const globalValue = area.querySelector("[data-ttl-default]");
  const add = area.querySelector<HTMLButtonElement>("[data-ttl-add]");
  const status = area.querySelector<HTMLElement>("[data-ttl-status]");
  const rows = area.querySelector<HTMLElement>("[data-ttl-rows]");
  const filter = area.querySelector<HTMLSelectElement>("[data-ttl-filter]");
  const search = area.querySelector<HTMLInputElement>("[data-ttl-search]");
  const dialog = area.querySelector<HTMLDialogElement>("[data-ttl-dialog]");
  const editor = area.querySelector<HTMLFormElement>("[data-ttl-editor]");
  const preview = area.querySelector<HTMLFormElement>("[data-ttl-preview]");
  const previewOutput = area.querySelector<HTMLElement>("[data-ttl-preview-result]");
  const title = area.querySelector("#java-ttl-dialog-title");
  const context = area.querySelector("[data-ttl-context]");
  const modalStatus = area.querySelector<HTMLElement>("[data-ttl-dialog-status]");
  const cancel = area.querySelector<HTMLButtonElement>("[data-ttl-cancel]");
  const save = editor?.querySelector<HTMLButtonElement>("[type=submit]");
  if (!global || !globalValue || !add || !status || !rows || !filter || !search || !dialog || !editor ||
      !preview || !previewOutput || !title || !context || !modalStatus || !cancel || !save) return;
  area.dataset.bound = "true";
  const { apiClient } = await import("../../api/client.ts");
  const select = (form: HTMLFormElement, name: string) => form.elements.namedItem(name) as HTMLSelectElement;
  const input = (form: HTMLFormElement, name: string) => form.elements.namedItem(name) as HTMLInputElement;
  let model: JavaSessionTTLList | undefined;
  let editing: JavaSessionTTLRule | undefined;
  let removing = false;
  let busy = false;
  let clusters: Array<{ id: string; name: string }> = [];
  const namespaceLoads = new WeakMap<HTMLFormElement, number>();
  const appLoads = new WeakMap<HTMLFormElement, number>();
  let previewVersion = 0;
  let previewShown = false;
  const redraw = () => {
    const data = model?.items ?? [];
    globalValue.textContent = `${(data.find(rule => rule.level === "global") ?? defaultRule).minutes} 分钟`;
    const query = search.value.trim().toLowerCase();
    const visible = data.flatMap((rule, index) => rule.level !== "global" && (!filter.value || filter.value === rule.level)
      && javaSessionTTLLabel(rule).toLowerCase().includes(query) ? [{ rule, index }] : []);
    rows.innerHTML = visible.length ? visible.map(({ rule, index }) => `<tr><td>${h(levels[rule.level])}</td>
      <td>${h([rule.environment, rule.cluster, rule.namespace, rule.application].filter(Boolean).join(" / "))}</td>
      <td>${rule.minutes} 分钟</td><td><div class="java-row-actions">
      <button type="button" class="button secondary" data-ttl-edit="${index}">编辑</button>
      <button type="button" class="button secondary" data-ttl-remove="${index}">恢复继承</button></div></td></tr>`).join("")
      : '<tr><td colspan="4" class="muted">暂无匹配的覆盖规则。</td></tr>';
  };
  const loadApps = async (form: HTMLFormElement) => {
    const token = (appLoads.get(form) ?? 0) + 1;
    appLoads.set(form, token);
    const app = input(form, "application");
    const list = area.querySelector<HTMLDataListElement>(`#${app.getAttribute("list")}`);
    list?.replaceChildren();
    const cluster = select(form, "cluster").value;
    const namespace = select(form, "namespace").value;
    if (!cluster || !namespace) return;
    try {
      const { items } = await apiClient.listJavaRuntimeInstances({ cluster, namespace, limit: 200 });
      if (appLoads.get(form) !== token) return;
      const apps = [...new Set(items.flatMap(item => item.application ? [item.application] : []))].sort();
      list?.replaceChildren(...apps.map(name => new Option(name, name)));
    } catch { /* An administrator can enter a known application identifier. */ }
  };
  const loadNamespaces = async (form: HTMLFormElement, selected = "") => {
    const token = (namespaceLoads.get(form) ?? 0) + 1;
    namespaceLoads.set(form, token);
    const cluster = select(form, "cluster").value;
    const namespace = select(form, "namespace");
    const list = area.querySelector<HTMLDataListElement>(`#${input(form, "application").getAttribute("list")}`);
    list?.replaceChildren();
    appLoads.set(form, (appLoads.get(form) ?? 0) + 1);
    fillSelect(namespace, []);
    if (!cluster) return;
    try {
      const result = await apiClient.listJavaRuntimeNamespaces({ cluster });
      if (namespaceLoads.get(form) !== token) return;
      fillSelect(namespace, result.items.map(item => ({ id: item.name, name: item.name })), selected);
      void loadApps(form);
    } catch {
      if (namespaceLoads.get(form) === token) status.textContent = "暂时无法读取集群的命名空间。";
    }
  };
  const runPreview = async () => {
    const cluster = select(preview, "cluster").value;
    const namespace = select(preview, "namespace").value;
    const application = input(preview, "application").value.trim();
    const version = ++previewVersion;
    if (!cluster || !namespace) {
      previewOutput.textContent = "请选择集群和命名空间。";
      return;
    }
    previewShown = true;
    previewOutput.textContent = "正在计算生效时长…";
    try {
      const result = await apiClient.previewJavaSessionTTL({ cluster, namespace, ...(application ? { application } : {}) });
      if (version !== previewVersion) return;
      previewOutput.innerHTML = `<p><strong>${result.effective.minutes} 分钟</strong> · ${h(javaSessionTTLLabel(result.effective))}</p>
        ${result.environment ? `<p class="muted">所属环境 · ${h(model?.environments.find(item => item.id === result.environment)?.name ?? result.environment)}</p>` : ""}
        <dl class="java-runtime-details">${ordered.flatMap(level => {
          const found = result.matches.find(rule => rule.level === level);
          if (!found && (level === "namespace" || level === "default")) return [];
          return [`<dt>${h(levels[level])}</dt><dd>${found ? `${found.minutes} 分钟${result.effective.level === found.level ? " · 命中" : ""}` : "未设置"}</dd>`];
        }).join("")}</dl>`;
    } catch (error) {
      if (version === previewVersion) previewOutput.textContent = ttlError(error);
    }
  };
  const syncEditor = () => {
    const level = editing?.level ?? select(editor, "level").value;
    const newRule = !editing;
    for (const [name, show] of [
      ["level", newRule], ["environment", newRule && level === "environment"],
      ["cluster", newRule && ["cluster", "application"].includes(level)],
      ["namespace", newRule && level === "application"], ["application", newRule && level === "application"],
      ["time", !removing],
    ] as const) {
      const label = editor.querySelector<HTMLElement>(`[data-ttl-${name}]`);
      if (!label) continue;
      label.hidden = !show;
      const control = label.querySelector<HTMLInputElement | HTMLSelectElement>("input,select");
      if (control) control.required = show;
    }
  };
  const openEditor = (rule?: JavaSessionTTLRule, remove = false) => {
    if (!model || dialog.open) return;
    editing = rule;
    removing = remove;
    editor.reset();
    fillSelect(select(editor, "environment"), model.environments);
    fillSelect(select(editor, "cluster"), clusters, select(preview, "cluster").value);
    input(editor, "minutes").value = remove ? "" : String(rule?.minutes ?? "");
    title.textContent = remove ? "恢复继承" : rule?.level === "global" ? "编辑全局默认" : rule ? "编辑覆盖" : "新增覆盖";
    context.textContent = rule ? javaSessionTTLLabel(rule) : "选择一个范围设置有效期。";
    modalStatus.textContent = remove ? "移除此规则后，新会话将按剩余配置重新计算有效期。" : "";
    save.textContent = remove ? "确认恢复" : "保存配置";
    syncEditor();
    if (!rule) void loadNamespaces(editor, select(preview, "namespace").value);
    dialog.showModal();
  };
  const invalidatePreview = () => {
    ++previewVersion;
    previewOutput.replaceChildren();
  };
  for (const form of [editor,preview]) {
    select(form, "cluster").addEventListener("change", () => {
      input(form, "application").value = "";
      if (form === preview) invalidatePreview();
      void loadNamespaces(form);
    });
    select(form, "namespace").addEventListener("change", () => {
      input(form, "application").value = "";
      if (form === preview) invalidatePreview();
      void loadApps(form);
    });
  }
  input(preview, "application").addEventListener("input", invalidatePreview);
  select(editor, "level").addEventListener("change", syncEditor);
  preview.addEventListener("submit", event => { event.preventDefault(); void runPreview(); });
  global.addEventListener("click", () => openEditor(model?.items.find(rule => rule.level === "global") ?? defaultRule));
  add.addEventListener("click", () => openEditor());
  rows.addEventListener("click", event => {
    const button = event.target instanceof Element ? event.target.closest<HTMLButtonElement>("button") : null;
    if (!button) return;
    const rule = model?.items[Number(button.dataset.ttlEdit ?? button.dataset.ttlRemove)];
    if (rule) openEditor(rule, button.dataset.ttlRemove !== undefined);
  });
  search.addEventListener("input", redraw);
  filter.addEventListener("change", redraw);
  cancel.addEventListener("click", () => dialog.close());
  dialog.addEventListener("cancel", event => { if (busy) event.preventDefault(); });
  editor.addEventListener("submit", async event => {
    event.preventDefault();
    if (busy) return;
    const level = editing?.level ?? select(editor, "level").value as JavaSessionTTLRule["level"];
    const rule: JavaSessionTTLRule = { level, revision: editing?.revision ?? 0, minutes: removing ? editing?.minutes ?? 0 : Number(input(editor, "minutes").value) };
    if (editing) Object.assign(rule, { ...editing, minutes: rule.minutes });
    else if (level === "environment") rule.environment = select(editor, "environment").value;
    else {
      rule.cluster = select(editor, "cluster").value;
      if (level === "application") {
        rule.namespace = select(editor, "namespace").value;
        rule.application = input(editor, "application").value.trim();
      }
    }
    busy = save.disabled = cancel.disabled = true;
    try {
      model = await apiClient.saveJavaSessionTTL({ body: { rule, remove: removing } });
      dialog.close();
      redraw();
      status.textContent = removing ? "已恢复继承。" : "已保存。新建会话将使用最新配置。";
      if (previewShown) void runPreview();
    } catch (error) {
      modalStatus.textContent = ttlError(error);
      if ((error as { status?: number })?.status === 409) {
        try { model = await apiClient.getJavaSessionTTL(); redraw(); } catch { /* Keep the conflict visible. */ }
      }
    } finally {
      busy = save.disabled = cancel.disabled = false;
    }
  });
  const [rules, inventory] = await Promise.allSettled([apiClient.getJavaSessionTTL(), apiClient.listClusters()]);
  if (!area.isConnected) return;
  if (rules.status === "fulfilled") {
    model = rules.value;
    global.disabled = add.disabled = false;
    redraw();
  } else status.textContent = ttlError(rules.reason);
  if (inventory.status === "fulfilled") {
    clusters = inventory.value.items.map(cluster => ({ id: cluster.id, name: cluster.name }));
    fillSelect(select(preview, "cluster"), clusters, initial.cluster);
    await loadNamespaces(preview, initial.namespace);
    if (initial.namespace && select(preview, "namespace").value) void runPreview();
  }
}
