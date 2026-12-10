import { apiClient } from "../../api/client.ts";
import { ApiError, type JavaDiscoveryCondition, type JavaDiscoveryConfig, type JavaRulesPreview, type JavaRulesRevision } from "../../api/generated.ts";
import { escapeHtml as html } from "../../components/html.ts";
import { javaRuntimePaths } from "../../domain/diagnostic-routes.ts";

const fields = { label: "Pod 标签", annotation: "Pod 注解", name: "容器名", image: "容器镜像", command: "启动项末段", env: "环境变量名" };
const operators = { equals: "等于任一", exists: "存在", prefix: "前缀匹配", contains: "包含任一" };
const validOps: Record<keyof typeof fields, (keyof typeof operators)[]> = {
  label: ["equals", "exists"], annotation: ["equals", "exists"], name: ["equals", "prefix"],
  image: ["equals", "contains", "prefix"], command: ["equals"], env: ["equals"],
};
const statuses = { candidate: "Java 候选", unresolved: "待定位", excluded: "排除", unmatched: "未命中" };
type Scope = { cluster?: string; namespace?: string };
const values = (value: string) => [...new Set(value.split(/[，,\r\n]/).map((entry) => entry.trim()).filter(Boolean))];
const options = (map: Record<string, string>, current: string) => Object.entries(map).map(([key, name]) =>
  `<option value="${html(key)}"${key === current ? " selected" : ""}>${html(name)}</option>`).join("");

const tabs = { rules: "识别规则", containers: "业务容器", preview: "命中预览", history: "版本历史" };
type RulesTab = keyof typeof tabs;

export const javaRulesShell = `<div class="java-runtime-page java-rules-workspace">
  <header class="java-runtime-head"><div><h1>识别规则</h1><p>预览草稿与当前命中的差异，再发布到全局或指定命名空间。</p></div></header>
  <section class="panel java-rule-panel java-rules-scope"><form data-rule-scope class="java-rule-fields">
    <label>适用范围<select name="scope"><option value="global">全局默认</option><option value="namespace">指定集群 / Namespace</option></select></label>
    <label>集群<select name="cluster" aria-describedby="java-rule-catalog-status" disabled><option value="">正在加载集群…</option></select></label>
    <label>Namespace<input name="namespace" placeholder="选择或输入命名空间" list="java-rule-namespaces" disabled></label><datalist id="java-rule-namespaces"></datalist>
    <button class="button secondary" type="submit">载入配置</button></form>
    <p class="muted" role="status" id="java-rule-catalog-status" aria-live="polite"></p>
    <p role="status" data-rule-status aria-live="polite"></p></section>
    <div data-rule-content></div>
  <dialog class="java-runtime-dialog" data-rule-dialog aria-labelledby="java-rule-dialog-title"></dialog></div>`;

function describe(condition: JavaDiscoveryCondition): string {
  return [fields[condition.field], condition.key, operators[condition.operator], condition.values?.join("、")].filter(Boolean).join(" · ");
}

function previewTable(result: JavaRulesPreview): string {
  const renderResult = ({ status, rule }: JavaRulesPreview["items"][number]["current"]) => html([statuses[status], rule].filter(Boolean).join(" · "));
  return `${result.scopeOverride ? "<p>此命名空间使用独立规则，全局草稿发布后这里仍使用当前规则。</p>" : ""}<p>已比较 ${result.scannedPods} 个 Pod${result.truncated ? "，仅显示首批样本" : ""}。</p>
    <div class="table-wrap"><table><thead><tr><th>Pod / 容器</th><th>当前规则</th><th>草稿结果</th></tr></thead><tbody>
      ${result.items.map((item) => `<tr><td>${html(item.pod)} / ${html(item.container)}</td><td>${renderResult(item.current)}</td><td>${renderResult(item.draft)}</td></tr>`).join("") || `<tr><td colspan="3">当前范围没有 Pod。</td></tr>`}
    </tbody></table></div>`;
}

export async function bindJavaDiscoveryRules(root: HTMLElement, hash: string) {
  const panel = root.querySelector<HTMLElement>(".java-rule-panel");
  const contentNode = root.querySelector<HTMLElement>("[data-rule-content]");
  const scopeForm = panel?.querySelector<HTMLFormElement>("[data-rule-scope]");
  const status = panel?.querySelector<HTMLElement>("[data-rule-status]");
  const modalNode = root.querySelector<HTMLDialogElement>("[data-rule-dialog]");
  if (!panel || !scopeForm || !contentNode || !status || !modalNode) return;
  const content = contentNode;
  const modal = modalNode;
  const cluster = scopeForm.elements.namedItem("cluster") as HTMLSelectElement;
  const namespace = scopeForm.elements.namedItem("namespace") as HTMLInputElement;
  const scopeMode = scopeForm.elements.namedItem("scope") as HTMLSelectElement;
  const query = new URLSearchParams(hash.split("?")[1]);
  namespace.value = query.get("namespace")?.trim() || "";
  const requestedCluster = query.get("cluster")?.trim() || (namespace.value ? "local" : "");
  scopeMode.value = namespace.value ? "namespace" : "global";
  let scope: Scope = {};
  let snapshot: Awaited<ReturnType<typeof apiClient.getJavaDiscoveryRules>> | undefined;
  let draft: JavaDiscoveryConfig | undefined;
  let preview: JavaRulesPreview | undefined;
  let versions: JavaRulesRevision[] | undefined;
  let generation = 0;
  let pending = false;
  let tab: RulesTab = "rules";
  let copied = false;
  const dirty = () => copied || Boolean(snapshot && draft && JSON.stringify(draft) !== JSON.stringify(snapshot.config));
  const editable = () => !snapshot?.inherited || copied;
  const message = (text: string) => { status.textContent = text; };
  function showError(error: unknown) {
    if (error instanceof ApiError && error.status === 409) message("规则版本已变更或当前范围不支持实时发现。草稿已保留，可重新载入后核对。");
    else if (error instanceof ApiError && error.status === 403) message("当前账号无权管理此范围的 Java 规则。");
    else if (error instanceof ApiError && error.status === 400 && typeof error.body === "string") message(error.body.trim());
    else message("操作失败，请检查权限与集群连接后重试。");
  }
  function instancesLink(): string {
    const coordinates = new URLSearchParams();
    const activeCluster = scope.cluster ?? cluster.value;
    const activeNamespace = scope.namespace ?? namespace.value.trim();
    if (activeCluster) coordinates.set("cluster", activeCluster);
    if (activeCluster && activeNamespace) coordinates.set("namespace", activeNamespace);
    return coordinates.size ? `${javaRuntimePaths.instances}?${coordinates}` : javaRuntimePaths.instances;
  }
  function updateInstancesLink() {
    const link = content.querySelector<HTMLAnchorElement>("[data-rule-view-instances]");
    if (link) link.setAttribute("href", instancesLink());
  }
  function draw() {
    if (!snapshot || !draft) { content.replaceChildren(); return; }
    const canEdit = editable() ? "" : " disabled";
    content.innerHTML = `<section class="panel java-rule-panel java-rules-scope-line">
      <div><strong>${scope.namespace ? html(`${scope.cluster} / ${scope.namespace}`) : "全局默认"}</strong>
      <span class="status-pill muted">${snapshot.inherited ? "继承全局 · " : ""}${snapshot.version ? `v${snapshot.version}` : "内置规则"}</span>
      ${dirty() ? '<span class="status-pill warning">未发布草稿</span>' : ""}</div>
      <div class="java-rule-actions">
      ${snapshot.inherited && !copied ? '<button type="button" class="button secondary" data-rule-action="copy">从全局创建副本</button>' : ""}
      ${scope.namespace && !snapshot.inherited ? '<button type="button" class="button secondary" data-rule-action="inherit">恢复全局继承</button>' : ""}
      ${dirty() ? '<button type="button" class="button secondary" data-rule-action="discard">放弃草稿</button>' : ""}
      <button type="button" class="button secondary" data-rule-action="preview-open">命中预览</button>
      <a class="button secondary" data-rule-view-instances href="${html(instancesLink())}">查看 JVM 实例</a><button type="button" class="button" data-rule-action="publish"${canEdit}>发布规则</button></div></section>
      <nav class="java-rule-tabs" aria-label="识别规则分区">${Object.entries(tabs).map(([key,label]) =>
        `<button type="button" data-rule-tab="${key}" aria-pressed="${key === tab}">${label}</button>`).join("")}</nav>
      <section class="panel java-rules-card" ${tab === "rules" ? "" : "hidden"}>
      <div class="java-rules-card-head"><div><h2>匹配条件</h2><p>首条启用且命中的规则生效。可拖动规则，或使用「上移」调整优先级。</p></div>
      <div class="java-rule-actions"><button type="button" class="button secondary" data-rule-action="reset"${canEdit}>恢复出厂默认</button>
      <button type="button" class="button" data-rule-action="add"${canEdit}>新增规则</button></div></div>
      <div class="table-wrap java-rules-table" role="region" aria-label="Java 识别规则表格" tabindex="0"><table aria-label="Java 识别规则"><thead><tr><th>优先级</th><th>规则名称</th><th>匹配条件</th><th>状态</th><th>操作</th></tr></thead>
      <tbody data-rule-rows>${draft.rules.map((rule, index) => `<tr data-rule-index="${index}"${editable() ? ' data-rule-sortable tabindex="0"' : ""}>
        <td data-rule-rank>${index + 1}</td><td><strong>${html(rule.name)}</strong></td><td>${html(rule.conditions.map(describe).join(rule.any ? " 或 " : " 且 "))}</td>
        <td><span class="status-pill ${rule.enabled ? "success" : "muted"}">${rule.enabled ? "已启用" : "已停用"}</span></td><td><div class="java-rule-row-actions">
        <button type="button" data-rule-action="up" aria-label="上移 ${html(rule.name)}"${index === 0 ? " disabled" : canEdit}>上移</button>
        <button type="button" data-rule-action="edit"${canEdit}>编辑</button><button type="button" data-rule-action="toggle"${canEdit}>${rule.enabled ? "停用" : "启用"}</button>
        <button type="button" data-rule-action="delete"${canEdit}>删除</button></div></td></tr>`).join("") || '<tr><td colspan="5">没有规则。发布空规则集后，该范围不会发现 Java 候选。</td></tr>'}</tbody></table></div>
      <div class="java-rules-card-foot">${draft.rules.length} 条规则 · ${draft.rules.filter((rule) => rule.enabled).length} 条启用</div></section>
      <section class="panel java-rule-panel" ${tab === "containers" ? "" : "hidden"}><h2>业务容器定位</h2>
      <p>多容器 Pod 需明确业务容器。排除名单优先，初始化容器和临时容器不会进入候选。</p>
      <form data-rule-containers class="java-rule-fields"><label>业务容器名<input name="business" value="${html((draft.business ?? []).join(", "))}" placeholder="多个名称用逗号分隔"${canEdit}></label>
      <label>排除容器名<input name="excluded" value="${html((draft.excluded ?? []).join(", "))}" placeholder="如 istio-proxy"${canEdit}></label></form></section>
      <section class="panel java-rule-panel" ${tab === "preview" ? "" : "hidden"}><h2>命中预览</h2><p>使用同一批 Pod 对比生效规则与草稿。只想筛选有指定标签的 Pod，可使用 JVM 实例页的标签过滤。</p>
      <div class="java-rule-actions"><button type="button" class="button" data-rule-action="preview">预览草稿</button></div>
      ${preview ? `<section data-rule-preview-result>${previewTable(preview)}</section>` : ""}</section>
      <section class="panel java-rule-panel" ${tab === "history" ? "" : "hidden"}><h2>版本历史</h2>
      ${versions ? versions.map((item, index) => `<button class="button secondary" data-rule-action="restore" data-version-index="${index}"${item.config && editable() ? "" : " disabled"}>v${item.version} · ${html(new Date(item.createdAt * 1000).toLocaleString("zh-CN"))}${item.config ? " · 载入草稿" : " · 恢复继承"}</button>`).join(" ") || "暂无发布历史" : "正在加载版本历史…"}</section>`;
  }
  function changed() { preview = undefined; draw(); message("草稿已更新。预览或发布后可核对生效范围。"); }
  async function load(next: Scope) {
    const token = ++generation;
    message("正在加载规则…");
    content.inert = true;
    try {
      const result = await apiClient.getJavaDiscoveryRules(next);
      if (token !== generation || !root.contains(content)) return;
      scope = next; snapshot = result; draft = structuredClone(result.config); copied = false; tab = "rules"; preview = undefined; versions = undefined;
      draw(); message("");
    } catch (error) { if (token === generation) showError(error); }
    finally { if (token === generation) content.inert = false; }
  }
  function open(title: string, inner: string, confirm: string, submit: (form: HTMLFormElement) => unknown) {
    modal.innerHTML = `<form><h2 id="java-rule-dialog-title">${html(title)}</h2>${inner}<div class="java-runtime-pagination">
      <button class="button secondary" type="button" data-rule-cancel>取消</button><button class="button" type="submit">${html(confirm)}</button></div></form>`;
    modal.querySelector("[data-rule-cancel]")?.addEventListener("click", () => modal.close());
    modal.querySelector("form")?.addEventListener("submit", (event) => {
      event.preventDefault();
      if (submit(event.currentTarget as HTMLFormElement) !== false) modal.close();
    });
    modal.showModal();
  }
  function editor(index: number) {
    const rule = draft?.rules[index] ?? { name: "", enabled: true, any: false, conditions: [{ field: "label", operator: "equals" }] };
    open(index < 0 ? "新增规则" : "编辑规则", `<div class="java-rule-fields"><label>规则名称<input name="name" required maxlength="60" value="${html(rule.name)}"></label>
      <label>匹配关系<select name="any">${options({ no: "全部满足", yes: "任一满足" }, rule.any ? "yes" : "no")}</select></label></div>
      <div data-conditions></div><p role="alert" data-editor-error></p><button type="button" class="button secondary" data-add-condition>添加条件</button>`, "保存到草稿", (form) => {
      if (!draft) return;
      const conditions = [...form.querySelectorAll<HTMLElement>("[data-condition]")].map((row) => {
        const field = row.querySelector<HTMLSelectElement>("[name=field]")!.value as JavaDiscoveryCondition["field"];
        const operator = row.querySelector<HTMLSelectElement>("[name=operator]")!.value as JavaDiscoveryCondition["operator"];
        const key = row.querySelector<HTMLInputElement>("[name=key]")!.value.trim();
        return { field, operator, ...(field === "label" || field === "annotation" ? { key } : {}), ...(operator === "exists" ? {} : { values: values(row.querySelector<HTMLInputElement>("[name=values]")!.value) }) };
      });
      function invalid(text: string) {
        const error = form.querySelector("[data-editor-error]");
        if (error) error.textContent = text;
        return false;
      }
      if (!conditions.length) return invalid("请保留至少一个匹配条件。");
      const data = new FormData(form);
      const item = { name: String(data.get("name")).trim(), enabled: rule.enabled, any: data.get("any") === "yes", conditions };
      if (!item.name || draft.rules.some((row,i) => i !== index && row.name === item.name)) return invalid("请输入唯一的规则名称。");
      if (index >= 0) draft.rules[index] = item;
      else draft.rules.push(item);
      changed();
    });
    const container = modal.querySelector<HTMLElement>("[data-conditions]")!;
    const add = (condition: JavaDiscoveryCondition) => {
      if (container.childElementCount >= 8) return;
      const row = document.createElement("div");
      row.className = "java-rule-fields";
      row.dataset.condition = "";
      row.innerHTML = `<label>字段<select name="field">${options(fields, condition.field)}</select></label>
        <label>运算符<select name="operator"></select></label><label>键<input name="key" value="${html(condition.key ?? "")}"></label>
        <label>匹配值<input name="values" value="${html((condition.values ?? []).join(", "))}"></label>
        <button class="button secondary" type="button" data-remove-condition>移除条件</button>`;
      const field = row.querySelector<HTMLSelectElement>("[name=field]")!;
      const operator = row.querySelector<HTMLSelectElement>("[name=operator]")!;
      const tune = (current: string) => {
        const allowed = validOps[field.value as keyof typeof fields];
        operator.innerHTML = options(Object.fromEntries(allowed.map((key) => [key, operators[key]])), current);
        const key = row.querySelector<HTMLInputElement>("[name=key]")!;
        const value = row.querySelector<HTMLInputElement>("[name=values]")!;
        key.required = ["label", "annotation"].includes(field.value); key.parentElement!.hidden = !key.required;
        value.required = operator.value !== "exists"; value.parentElement!.hidden = !value.required;
      };
      tune(condition.operator);
      field.addEventListener("change", () => tune(""));
      operator.addEventListener("change", () => tune(operator.value));
      row.querySelector("[data-remove-condition]")?.addEventListener("click", () => { if (container.childElementCount > 1) row.remove(); });
      container.append(row);
    };
    for (const condition of rule.conditions) add(condition as JavaDiscoveryCondition);
    modal.querySelector("[data-add-condition]")?.addEventListener("click", () => add({ field: "label", operator: "equals" }));
  }
  function move(from: number, to: number) {
    if (!draft || from === to || from < 0 || to < 0 || to >= draft.rules.length) return;
    const rule = draft.rules[from];
    if (!rule) return;
    draft.rules.splice(from,1);
    draft.rules.splice(to,0,rule);
    changed();
    content.querySelector<HTMLElement>(`[data-rule-index="${to}"]`)?.focus({ preventScroll: true });
  }
  bindRowSorting(content, move);
  content.addEventListener("keydown", (event) => {
    const row = event.target as HTMLElement;
    if (!row.matches("[data-rule-sortable]") || !["Enter"," "].includes(event.key) || !draft || draft.rules.length < 2) return;
    event.preventDefault();
    const index = Number(row.dataset.ruleIndex);
    open("移动规则", `<label>目标优先级<select name="position">${draft.rules.map((_, position) => `<option value="${position}" ${position === index ? "selected" : ""}>第 ${position+1} 位</option>`).join("")}</select></label>`, "移动", (form) => move(index, Number(new FormData(form).get("position"))));
  });
  const request = (source: NonNullable<typeof snapshot>, config: JavaDiscoveryConfig) => ({ version: source.version, scopeVersion: source.scopeVersion, config: structuredClone(config) });
  async function publish(inherit: boolean) {
    if (!draft || !snapshot || pending) return;
    pending = true;
    const input = request(snapshot, draft);
    try {
      await apiClient.publishJavaDiscoveryRules({ ...scope, body: inherit ? { scopeVersion: input.scopeVersion, version: input.version, inherit: true } : input });
      await load(scope);
      message("规则已发布。JVM 实例刷新后使用新版本。");
    } catch (error) { showError(error); }
    finally { pending = false; }
  }
  panel.addEventListener("submit", (event) => {
    event.preventDefault();
    if (event.target !== scopeForm || pending) return;
    if (scopeMode.value === "namespace" && (!namespace.value.trim() || !cluster.value.trim())) { message("请选择集群和命名空间。"); return; }
    if (dirty() && !window.confirm("放弃未发布草稿并载入范围？")) return;
    void load(scopeMode.value === "global" ? {} : { cluster: cluster.value.trim(), namespace: namespace.value.trim() });
  });
  content.addEventListener("input", (event) => {
    const input = event.target as HTMLInputElement;
    if (!draft || !input.closest("[data-rule-containers]")) return;
    if (input.name === "business") draft.business = values(input.value);
    if (input.name === "excluded") draft.excluded = values(input.value);
    preview = undefined;
    content.querySelector("[data-rule-preview-result]")?.remove();
  });
  content.addEventListener("click", async (event) => {
    const target = event.target as HTMLElement;
    const selectedTab = target.closest<HTMLButtonElement>("[data-rule-tab]")?.dataset.ruleTab as RulesTab | undefined;
    if (selectedTab && !pending) {
      tab = selectedTab; draw();
      content.querySelector<HTMLElement>(`[data-rule-tab="${tab}"]`)?.focus();
      if (tab !== "history" || versions) return;
      const token = generation;
      try { const response = await apiClient.listJavaDiscoveryRuleVersions(scope); if (token === generation) { versions = response.items; if (tab === "history") draw(); } }
      catch (error) { showError(error); }
      return;
    }
    const button = target.closest<HTMLButtonElement>("[data-rule-action]");
    if (!button || button.disabled || !draft || !snapshot || pending) return;
    const index = Number(button.closest<HTMLElement>("[data-rule-index]")?.dataset.ruleIndex);
    const action = button.dataset.ruleAction;
    const rule = draft.rules[index];
    if (action === "preview-open") { tab = "preview"; draw(); return; }
    if (action === "copy") { copied = true; changed(); return; }
    if (action === "discard") {
      const original = snapshot.config;
      open("放弃草稿", "<p>当前范围的未发布变更将被清除。</p>", "放弃草稿", () => {
        copied = false; draft = structuredClone(original); preview = undefined; draw(); message("已放弃草稿。");
      });
      return;
    }
    if (action === "up" && rule && editable()) { move(index, index - 1); return; }
    if (action === "edit") editor(index);
    if (action === "add") { if (draft.rules.length < 50) editor(-1); else message("最多保存 50 条规则。"); }
    if (action === "delete" && rule) open("删除规则", `<p>${html(rule.name)} 将从草稿删除。</p>`, "删除", () => { draft?.rules.splice(index,1); changed(); });
    if (action === "toggle" && rule) { rule.enabled = !rule.enabled; changed(); }
    if (action === "restore") {
      const previous = versions?.[Number(button.dataset.versionIndex)]?.config;
      if (previous) { draft = structuredClone(previous); changed(); }
    }
    if (action === "publish" || action === "inherit") {
      const inherit = action === "inherit";
      const label = scope.namespace ? `${scope.cluster} / ${scope.namespace}` : "全局";
      const explanation = inherit ? "该命名空间将跟随全局规则。" : draft.rules.some((item) => item.enabled) ? "刷新后，实例发现与告警目标核对使用发布后的规则。" : "该规则集没有启用项。发布后候选列表为空。";
      open("确认发布", `<p>${html(label)} · ${html(explanation)}</p>`, "确认发布", () => { void publish(inherit); });
    }
    if (["reset","preview"].includes(action ?? "")) {
      pending = true;
      try {
        if (action === "reset") {
          const defaults = await apiClient.getJavaDiscoveryRules({ defaults: true });
          draft = structuredClone(defaults.config); changed();
        } else {
          const sample = scope.namespace ? scope : { cluster: cluster.value.trim(), namespace: namespace.value.trim() };
          if (!sample.namespace || !sample.cluster) { message("请填写用于预览的集群和 Namespace。"); return; }
          preview = await apiClient.previewJavaDiscoveryRules({ ...sample, body: { ...request(snapshot, draft), globalDraft: !scope.namespace } }); draw();
        }
      } catch (error) { showError(error); }
      finally { pending = false; }
    }
  });
  const catalogStatus = panel.querySelector<HTMLElement>("#java-rule-catalog-status");
  const namespaceOptions = panel.querySelector<HTMLDataListElement>("#java-rule-namespaces");
  const describeCatalog = (text: string) => { if (catalogStatus) catalogStatus.textContent = text; };
  let namespaceGeneration = 0;
  const lookupNamespaces = async () => {
    const id = cluster.value;
    const token = ++namespaceGeneration;
    namespaceOptions?.replaceChildren();
    namespace.disabled = !id;
    if (!id) { describeCatalog("请选择已接入的 Kubernetes 集群。"); return; }
    describeCatalog("正在加载所选集群的命名空间…");
    try {
      const { items } = await apiClient.listNamespaces({ cluster: id });
      if (!panel.isConnected || token !== namespaceGeneration) return;
      if (namespaceOptions) namespaceOptions.innerHTML = items.map(({ name }) => `<option value="${html(name)}"></option>`).join("");
      describeCatalog(items.length ? "" : "目录尚无可选命名空间，可输入已知且有权访问的命名空间。");
    } catch {
      if (panel.isConnected && token === namespaceGeneration) {
        describeCatalog("暂时无法读取此集群的命名空间，可输入已知且有权访问的命名空间。");
      }
    }
  };
  cluster.addEventListener("change", () => {
    namespace.value = "";
    updateInstancesLink();
    void lookupNamespaces();
  });
  namespace.addEventListener("input", updateInstancesLink);

  const scopedRequest = scopeMode.value === "namespace";
  if (!scopedRequest) void load({});
  try {
    const { items } = await apiClient.listClusters();
    if (!panel.isConnected) return;
    const unique = [...new Map(items.map((item) => [item.id, item])).values()];
    if (!unique.length) {
      cluster.replaceChildren(new Option("暂无可选集群", ""));
      describeCatalog("当前账号没有可用的 Kubernetes 集群。");
      return;
    }
    cluster.replaceChildren(new Option("选择已接入的集群", ""), ...unique.map(({ id, name }) =>
      new Option(name && name !== id ? `${name} · ${id}` : id, id)));
    cluster.disabled = false;
    if (requestedCluster && unique.some(({ id }) => id === requestedCluster)) cluster.value = requestedCluster;
    else if (!requestedCluster && !scopedRequest && unique.length === 1) cluster.value = unique[0]?.id ?? "";
    if (scopedRequest && !cluster.value) {
      namespace.value = "";
      describeCatalog("链接中的集群不在当前可用目录中，请重新选择集群。");
      return;
    }
    updateInstancesLink();
    void lookupNamespaces();
    if (scopedRequest) await load({ cluster: cluster.value, namespace: namespace.value.trim() });
  } catch {
    if (!panel.isConnected) return;
    cluster.replaceChildren(new Option("集群加载失败", ""));
    describeCatalog("暂时无法读取 Kubernetes 集群目录，请刷新页面后重试。");
  }
}

function bindRowSorting(root: HTMLElement, move: (from: number, to: number) => void) {
  type Row = HTMLElement;
  let drag: { row: Row; touch: boolean; armed: boolean; y: number; x: number; timer?: number; target: number;
    rows: Row[]; originalNext: Element | null; origin: number; midpoints: number[] } | undefined;
  const numberRows = (container: HTMLElement) => {
    [...container.querySelectorAll("[data-rule-rank]")].forEach((cell, i) => { cell.textContent = String(i+1); });
  };
  function start(target: EventTarget | null, x: number, y: number, touch: boolean) {
    if (!(target instanceof HTMLElement) || target.closest("button,a,input,select,label")) return false;
    const row = target.closest<HTMLElement>("[data-rule-sortable]");
    const body = row?.parentElement;
    if (!row || !body || body.children.length < 2) return false;
    const rows = [...body.querySelectorAll<Row>("[data-rule-index]")].filter((item) => item !== row);
    const midpoint = (item: Row) => { const bounds = item.getBoundingClientRect(); return bounds.top+bounds.height/2; };
    const top = body.getBoundingClientRect().top;
    const item = { row, armed: !touch, touch, x, y, target: Number(row.dataset.ruleIndex), timer: 0,
      rows, originalNext: row.nextElementSibling, origin: midpoint(row)-y, midpoints: rows.map((r) => midpoint(r)-top) };
    drag = item;
    if (touch) item.timer = window.setTimeout(() => { if (drag === item) item.armed = true; }, 240);
    return true;
  }
  function position(x: number,y: number) {
    const body = drag?.row.parentElement;
    if (!drag || !body) return;
    if (!drag.armed) { if (Math.hypot(x-drag.x,y-drag.y) > 7) finish(false); return; }
    if (Math.abs(y-drag.y) < 5 && !drag.row.classList.contains("java-rule-dragging")) return;
    drag.row.classList.add("java-rule-dragging");
    const center = y+drag.origin-body.getBoundingClientRect().top;
    const next = drag.midpoints.findIndex((midpoint) => center < midpoint);
    const target = next < 0 ? drag.rows.length : next;
    if (target !== drag.target) {
      drag.target = target;
      body.insertBefore(drag.row, drag.rows[target] ?? null);
      numberRows(body);
    }
  }
  function finish(commit: boolean) {
    if (!drag) return;
    const completed = drag;
    drag = undefined;
    window.clearTimeout(completed.timer);
    completed.row.classList.remove("java-rule-dragging");
    const body = completed.row.parentElement;
    if (!body) return;
    body.insertBefore(completed.row, completed.originalNext);
    numberRows(body);
    if (commit && completed.armed) move(Number(completed.row.dataset.ruleIndex), completed.target);
  }
  root.addEventListener("pointerdown", (event) => {
    if (!event.isPrimary || event.pointerType === "touch" || event.button !== 0) return;
    if (start(event.target,event.clientX,event.clientY,false)) {
      event.preventDefault();
      root.setPointerCapture(event.pointerId);
    }
  });
  root.addEventListener("pointermove", (event) => { if (drag && !drag.touch) position(event.clientX,event.clientY); });
  root.addEventListener("pointerup", () => { if (drag && !drag.touch) finish(true); });
  root.addEventListener("pointercancel", () => { if (!drag?.touch) finish(false); });
  root.addEventListener("lostpointercapture", () => { if (drag && !drag.touch) finish(false); });
  root.addEventListener("keydown", (event) => { if (event.key === "Escape") finish(false); });
  root.addEventListener("touchstart", (event) => {
    if (event.touches.length === 1 && event.touches[0]) start(event.target,event.touches[0].clientX,event.touches[0].clientY,true);
    else finish(false);
  }, { passive: true });
  root.addEventListener("touchmove", (event) => {
    if (!drag?.touch) return;
    if (drag.armed) {
      if (!event.cancelable) { finish(false); return; }
      event.preventDefault();
    }
    const touch = event.touches[0];
    if (touch) position(touch.clientX,touch.clientY);
  }, { passive: false });
  root.addEventListener("touchend", () => { if (drag?.touch) finish(true); });
  root.addEventListener("touchcancel", () => finish(false));
  root.addEventListener("contextmenu", (event) => { if (drag?.touch) event.preventDefault(); });
}
