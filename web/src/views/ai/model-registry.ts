import { escapeHtml as h } from "../../components/html.ts";
import { aiDialog, requestAI, scopeOf, scopeText, showResult, type Scope } from "./services.ts";
import { aiServicesEndpoint, dialogFooter, options, pill, scopeDetails } from "./workspace.ts";

export const registryEndpoint = `${aiServicesEndpoint}?action=models`;
const providers = ["DeepSeek", "智谱 AI", "OpenAI 兼容"];
const efforts: [string, string][] = [["", "提供商默认"], ["low", "低"], ["medium", "中"], ["high", "高"]];
const presets: Record<string, string> = { DeepSeek: "https://api.deepseek.com", "智谱 AI": "https://open.bigmodel.cn/api/paas/v4" };

type ModelConnection = {
  id: string;
  name: string;
  provider: string;
  model: string;
  baseUrl: string;
  reasoningEffort?: string;
  maxTokens?: number;
  scope: Scope;
  alias: string;
  checkedAt?: string;
};
export type ModelRegistry = { items: ModelConnection[]; version: number; defaultId: string };

function fields(scopes: Scope[], item?: ModelConnection) {
  const currentScope = item ? scopes.findIndex(scope => JSON.stringify(scopeOf(scope)) === JSON.stringify(scopeOf(item.scope))) : -1;
  return `<div class="model-fields">
    <label>提供商<select name="provider">${options(providers.map(name => [name, name]), item?.provider ?? providers[0])}</select></label>
    <label>模型名称<input name="name" required maxlength="120" value="${h(item?.name)}" placeholder="例如 日常诊断"></label>
    <label>模型 ID<input name="model" required maxlength="200" value="${h(item?.model)}" placeholder="输入提供商的模型 ID"></label>
    <label>Base URL<input name="baseUrl" required type="url" value="${h(item?.baseUrl ?? presets.DeepSeek)}"></label>
    <label>API Key<input name="apiKey" ${item ? "" : "required"} type="password" maxlength="2048" autocomplete="new-password" placeholder="${item ? "留空保留原凭据" : "输入提供商凭据"}"></label>
    <label>目标 Holmes 范围<select name="scope" required><option value="">请选择绑定范围</option>${options(scopes.map((scope, index) => [String(index), scopeText(scope)]), String(currentScope))}</select></label>
  </div><details><summary>高级参数</summary><div class="model-fields">
    <label>推理强度<select name="reasoningEffort">${options(efforts, item?.reasoningEffort ?? "")}</select></label>
    <label>最大输出 tokens<input name="maxTokens" type="number" min="1" max="999999" value="${item?.maxTokens || ""}" placeholder="提供商默认"></label></div></details>`;
}

export function modelRegistryMarkup(registry: ModelRegistry | undefined, scopes: Scope[]) {
  if (!registry) return '<section class="panel model-registry"><h2>模型连接</h2><p class="muted">当前无法读取模型连接。</p></section>';
  const rows = registry.items.map((item, index) => `<article class="model-connection">
    <div><h3>${h(item.name)} ${item.id === registry.defaultId ? pill("默认", "good") : ""}</h3><small>${h(item.provider)} · ${h(scopeText(item.scope))}</small></div>
    <div><code>${h(item.model)}</code><small>${h(item.baseUrl)}</small></div>
    <div>${item.checkedAt ? pill("已回读别名", "good") : pill("待部署", "warn")}<small>${h(item.alias)}</small></div>
    <div class="actions">
      <button class="btn small" type="button" data-model-action="test" data-model-index="${index}">测试连接</button>
      <button class="btn small" type="button" data-model-action="export" data-model-index="${index}">部署配置</button>
      <button class="btn small" type="button" data-model-action="verify" data-model-index="${index}">检查 Holmes</button>
      ${item.id === registry.defaultId ? "" : `<button class="btn small" type="button" data-model-action="default" data-model-index="${index}">设为默认</button>`}
      <button class="btn small" type="button" data-model-action="edit" data-model-index="${index}">编辑</button>
      <button class="btn small" type="button" data-model-action="delete" data-model-index="${index}">删除</button>
    </div>
  </article>`).join("");
  return `<section class="panel model-registry" aria-label="第三方模型接入">
    <div class="row between"><div><h2>第三方模型接入</h2><p class="muted">测试提供商连接，再部署到 Holmes 并回读别名。</p></div>
      ${scopes.length ? '<button class="btn primary" type="button" data-model-new>测试并接入</button>' : ""}</div>
    ${scopes.length ? "" : '<p class="binding-note">新增范围绑定后，可选择该范围对应的 Holmes 服务作为部署目标。</p>'}
    ${rows ? `<p class="muted">默认连接用于档位编辑时快捷填入。</p>${rows}` : '<p class="empty">暂无第三方模型连接。</p>'}
  </section>`;
}

export function bindModelRegistry(root: HTMLElement, dialog: HTMLDialogElement, registry: ModelRegistry | undefined, scopes: Scope[], reload: () => void) {
  if (!registry) return;
  const submit = (body: Record<string, unknown>) => requestAI(registryEndpoint, { ...body, version: registry.version });

  function bindForm(form: HTMLFormElement, item?: ModelConnection) {
    const provider = form.querySelector<HTMLSelectElement>('[name="provider"]');
    const base = form.querySelector<HTMLInputElement>('[name="baseUrl"]');
    provider?.addEventListener("change", () => {
      if (base && (!base.value || Object.values(presets).includes(base.value))) base.value = presets[provider.value] ?? "";
    });
    form.addEventListener("submit", event => {
      event.preventDefault();
      const button = form.querySelector<HTMLButtonElement>('[type="submit"]');
      const status = form.querySelector('[role="status"]');
      const key = form.querySelector<HTMLInputElement>('[name="apiKey"]');
      if (!button || !status || !key) return;
      const data = new FormData(form);
      const choice = String(data.get("scope") ?? "");
      const scope = choice ? scopes[Number(choice)] : undefined;
      if (!scope) { status.textContent = "请选择目标 Holmes 范围。"; return; }
      const apiKey = key.value;
      key.value = "";
      void showResult(button, status, async () => {
        await submit({ action: "save", id: item?.id, apiKey, model: {
          name: data.get("name"), provider: data.get("provider"), model: data.get("model"), baseUrl: data.get("baseUrl"),
          reasoningEffort: data.get("reasoningEffort"), maxTokens: Number(data.get("maxTokens")), scope: scopeOf(scope),
        } });
        dialog.close();
        reload();
      });
    });
  }

  root.querySelector("[data-model-new]")?.addEventListener("click", () => {
    aiDialog(dialog, "第三方模型接入", `<form class="ai-form" data-model-create><div class="dialog-body">${fields(scopes)}
      <p class="feedback" role="status"></p></div>${dialogFooter('<button class="btn primary" type="submit">测试并接入</button>')}</form>`);
    const form = dialog.querySelector("form");
    if (form) bindForm(form);
  });
  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-model-action]")) {
    button.addEventListener("click", () => {
      const item = registry.items[Number(button.dataset.modelIndex)];
      if (!item) return;
      const action = button.dataset.modelAction;
      if (action === "edit") {
        aiDialog(dialog, "编辑模型连接", `<form class="ai-form"><div class="dialog-body">${fields(scopes, item)}
          <p class="binding-note">已被档位引用的连接可修改名称。更换模型配置时请新建连接并发布档位。</p><p role="status" class="feedback"></p>
          </div>${dialogFooter('<button class="btn primary" type="submit">保存配置</button>')}</form>`);
        const form = dialog.querySelector("form");
        if (form) bindForm(form, item);
        return;
      }
      const titles: Record<string, string> = {test:"测试模型连接", export:"部署模型配置", verify:"检查 Holmes 模型", default:"设置默认连接", delete:"删除模型连接"};
      const help: Record<string, string> = {export:"将片段合并至目标 Holmes 的 Helm values，通过 Secret 单独配置 API Key，再部署并检查 Holmes。",
        test:"使用存储的凭据发送最小推理请求。", verify:"检查目标 Holmes 是否已加载该别名。", default:"仅用于在档位编辑时快捷填入。",
        delete:"删除 Portal 连接记录。通过 Helm 管理的模型配置由部署流程维护。"};
      if (!action || !titles[action]) return;
      aiDialog(dialog, titles[action], `<div class="dialog-body">${scopeDetails([["模型连接",item.name],["目标范围",scopeText(item.scope)],["Holmes 别名",item.alias]])}
        <p class="binding-note">${h(help[action])}</p><label data-model-export hidden>Helm 配置（JSON）<textarea readonly rows="12"></textarea></label>
        <p role="status" class="feedback"></p></div>
        ${dialogFooter(`<button class="btn primary" type="button" data-model-confirm>${action === "delete" ? "确认删除" : titles[action]}</button>`)}`);
      const confirm = dialog.querySelector<HTMLButtonElement>("[data-model-confirm]");
      const status = dialog.querySelector('[role="status"]');
      if (!confirm || !status) return;
      confirm.addEventListener("click", () => void showResult(confirm, status, async () => {
        const result = await submit({action, id:item.id});
        if (!confirm.isConnected || !dialog.open) return;
        if (action === "export") {
          const label = dialog.querySelector<HTMLElement>("[data-model-export]");
          const area = label?.querySelector("textarea");
          if (label && area) { area.value = JSON.stringify(result, null, 2); label.hidden = false; }
          status.textContent = "部署配置已生成。";
        } else if (action === "test") {
          status.textContent = "提供商推理测试通过。";
        } else { dialog.close(); reload(); }
      }));
      if (action === "test" || action === "export" || action === "verify") confirm.click();
    });
  }
}
