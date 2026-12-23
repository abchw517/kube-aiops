import { escapeHtml as h } from "../../components/html.ts";
import { aiDialog, requestAI, showResult } from "./services.ts";
import { required, aiDialogMarkup, dialogFooter, pill, options,stat } from "./workspace.ts";

const endpoint = "/api/v1/admin/mcp-server";
type Tool = { name: string; description: string };
type Grant = { actor?: string; id: string; name: string; environmentId: string; businessId: string; tools: string[]; expiresAt: string };
type Settings = { endpoint: string; version: number; enabled: boolean; tools: string[]; catalogue: Tool[]; grants: Grant[] };

const action = (id: string, label: string, tone = "small") =>
  `<button class="btn ${tone}" type="button" data-mcp-server="${id}">${label}</button>`;

const config = (url: string) => JSON.stringify({ url, transport: "streamable-http", headers: { Authorization: "Bearer <MCP_ACCESS_TOKEN>" } }, null, 2);

export async function loadMCPServer() {
  const data = await requestAI<Settings>(endpoint);
  const url = new URL(data.endpoint, window.location.origin).href;
  const html = `<div class="portal-ai-page ai-workspace mcp-server-workspace">
    <div class="page-head row between"><div><h1>MCP 服务端</h1><p class="subtitle">按业务发布查询工具与告警调查。调查会创建事件并消耗模型资源。</p></div>
      <a class="btn" href="#/ai/mcp/client">MCP 客户端</a></div>
    <section class="hero"><div><h2>kube-aiops 平台工具</h2><div class="chips">${pill(data.enabled ? "已启用" : "已停用", data.enabled ? "good" : "warn")}
    ${pill("Streamable HTTP")}${pill(`${data.enabled ? data.tools.length : 0} 项开放工具`)}</div></div>
    <div class="end"><div class="inline-stats">${stat(data.enabled?data.tools.length:0,"开放工具")}${stat(data.grants.length,"访问令牌")}${stat(data.version,"配置版本")}</div><div class="actions">${action("test", "测试连接")}${action("toggle", data.enabled ? "停用服务" : "启用服务", "primary")}</div></div></section>
    <div class="workspace"><div class="stack"><section class="panel mcp-section"><div class="row between"><h2>接入地址</h2>${pill("Bearer 令牌","good")}</div>
      <div class="row between mcp-url"><code>${h(url)}</code>${action("copy-url", "复制地址")}</div>
      <details><summary>连接参数示例</summary><div class="mcp-section">
        <div class="row between"><p class="muted">将令牌占位符替换为已签发的访问令牌。</p>${action("copy-config", "复制配置")}</div>
        <pre class="mcp-config">${h(config(url))}</pre></div></details></section>
    <div class="stack">
    <section class="panel mcp-section"><div class="row between"><h2>开放工具</h2>${pill(`配置版本 v${data.version}`)}</div>
      <p class="muted">勾选后先预览新增和收回的工具，再确认发布。</p>
      <form class="ai-form tool-checks" data-mcp-publish>${data.catalogue.map(tool => {
        const selected = data.tools.includes(tool.name);
        return `<label class="mcp-tool-row"><input name="tools" type="checkbox" value="${h(tool.name)}"${selected ? " checked" : ""}>
          <span><strong>${h(tool.name)}</strong><br><small>${h(tool.description)}</small></span>
          <span data-mcp-tool-status="${h(tool.name)}">${pill(selected ? "已发布" : "未开放",selected ? "good" : "")}</span></label>`;
      }).join("")}
      <div class="row between"><small role="status" data-mcp-draft>暂无待发布变更</small>
        <div class="actions">${action("reset","撤销更改","quiet small")}${action("publish","预览并发布","primary")}</div></div>
      </form></section>
    <section class="panel mcp-section"><div class="row between"><h2>访问令牌</h2>${action("issue", "签发令牌")}</div>
      <p class="muted">每个令牌限定环境、业务、工具和有效期。签发后只显示一次。</p>
      ${data.grants.map(grant => `<div class="row between"><div><h3>${h(grant.name)}${grant.actor ? ` · 执行账号 ${h(grant.actor)}` : ""}</h3><small>${h(grant.environmentId)} / ${h(grant.businessId)} · ${h(grant.tools.join("、"))} · ${h(new Date(grant.expiresAt).toLocaleDateString("zh-CN"))} 到期</small></div>
        ${action(`revoke:${h(grant.id)}`, "撤销令牌")}</div>`).join("") || '<p class="empty">暂无访问令牌。</p>'}</section></div></div><aside class="stack"><section class="panel"><h2>授权边界</h2><p class="side-note">令牌范围、授权工具和已发布工具需同时匹配。撤销令牌后立即失效。</p></section><section class="panel"><h2>告警调查</h2><p class="side-note">investigate_alert 需要非管理员执行账号，执行时复核权限。</p></section>
 <section class="panel"><h2>接入验证</h2><p class="side-note">核对当前令牌和开放工具的交集，不发起实际调查。</p><button class="btn small" data-check-grant>模拟工具调用</button></section></aside></div>${aiDialogMarkup}</div>`;
  return { html, data, url };
}

function toolOption(tool: Tool, selected = false) {
  return `<label class="check mcp-tool"><input name="tools" type="checkbox" value="${h(tool.name)}"${selected ? " checked" : ""}>
    <span><strong>${h(tool.name)}</strong><br><small>${h(tool.description)}</small></span></label>`;
}

export function bindMCPServer(root: HTMLElement, page: Awaited<ReturnType<typeof loadMCPServer>>, reload: () => void) {
  const dialog = root.querySelector<HTMLDialogElement>("[data-ai-dialog]");
  if (!dialog) return;
  const { data, url } = page;
  const write = <T>(body: Record<string, unknown>) => requestAI<T>(endpoint, { ...body, version: data.version });

  root.querySelector("[data-check-grant]")?.addEventListener("click",()=>{
  if(!data.grants.length){aiDialog(dialog,"模拟工具调用",'<div class="dialog-body">请先签发令牌。</div>');return}
  aiDialog(dialog,"模拟工具调用",`<form class="ai-form"><div class="dialog-body"><label>令牌<select name="id">${options(data.grants.map((g,i)=>[String(i),g.name]))}</select></label><label>目标环境<input name="env" required></label><label>业务<input name="biz" required></label><label>调用工具<select name="tool">${options(data.catalogue.map(t=>[t.name,t.name]))}</select></label><p class="feedback" role="status"></p></div>${dialogFooter('<button class="btn primary">校验权限</button>')}</form>`);
  const f=required<HTMLFormElement>(dialog,"form");
  const selector=required<HTMLSelectElement>(f,"[name=id]");
  const result=required(f,"[role=status]");
  const fill=()=>{const grant=data.grants[Number(selector.value)];if(!grant)return;
   required<HTMLInputElement>(f,"[name=env]").value=grant.environmentId;
   required<HTMLInputElement>(f,"[name=biz]").value=grant.businessId;};
  selector.onchange=fill;fill();f.oninput=()=>{result.textContent=""};
  f.onsubmit=e=>{e.preventDefault();const values=new FormData(f);const grant=data.grants[Number(selector.value)];const tool=String(values.get("tool"));
  result.textContent=!data.enabled?"服务已停用":!grant||!(Date.parse(grant.expiresAt)>Date.now())?"令牌已失效":grant.businessId!==values.get("biz")||grant.environmentId!==values.get("env")?"拒绝访问 · 超出授权范围":!grant.tools.includes(tool)||!data.tools.includes(tool)?"工具未授权或未发布":tool==="investigate_alert"&&!grant.actor?"调查未绑定账号":"静态授权匹配，实际调用时仍须鉴权。";};
  });
  const toolForm = root.querySelector<HTMLFormElement>("[data-mcp-publish]");
  const delta = () => {
    const tools = toolForm ? new FormData(toolForm).getAll("tools").map(String) : [];
    return { tools, added:tools.filter(tool=>!data.tools.includes(tool)), removed:data.tools.filter(tool=>!tools.includes(tool)) };
  };
  function updateDraft() {
    const {tools,added,removed} = delta();
    const changed = added.length + removed.length > 0;
    const summary = root.querySelector("[data-mcp-draft]");
    if (summary) summary.textContent = changed ? `待发布 · 新增 ${added.length} 项，收回 ${removed.length} 项` : "暂无待发布变更";
    for (const indicator of root.querySelectorAll<HTMLElement>("[data-mcp-tool-status]")) {
      const name = indicator.dataset.mcpToolStatus ?? "";
      indicator.innerHTML = added.includes(name) ? pill("待开放","warn") : removed.includes(name) ? pill("待收回","warn") :
        tools.includes(name) ? pill("已发布","good") : pill("未开放");
    }
    for (const button of root.querySelectorAll<HTMLButtonElement>('[data-mcp-server="reset"],[data-mcp-server="publish"]')) {
      button.disabled = !changed;
    }
  }
  toolForm?.addEventListener("change", updateDraft);
  updateDraft();

  function confirm(title: string, message: string, body: Record<string, unknown>, details = "") {
    if (!dialog) return;
    aiDialog(dialog, title, `<div class="dialog-body"><p>${h(message)}</p>${details}<p class="feedback" role="status"></p></div>${dialogFooter(action("confirm", "确认", "primary"))}`);
    const button = dialog.querySelector<HTMLButtonElement>('[data-mcp-server="confirm"]');
    const status = dialog.querySelector('[role="status"]');
    if (button && status) button.onclick = () => void showResult(button, status, async () => { await write(body); dialog.close(); reload(); });
  }

  async function copy(value: string, label: string) {
    if (!dialog) return;
    aiDialog(dialog, label, `<div class="dialog-body"><label>${label}<textarea readonly rows="7">${h(value)}</textarea></label><p role="status"></p></div>`);
    const textarea = dialog.querySelector("textarea");
    const status = dialog.querySelector('[role="status"]');
    try {
      await navigator.clipboard.writeText(value);
      if (status) status.textContent = "已复制。";
    } catch {
      textarea?.select();
      if (status) status.textContent = "已选中内容，请复制。";
    }
  }

  function issue() {
    if (!dialog) return;
    const catalog = data.catalogue.filter(tool => data.tools.includes(tool.name));
    if (!catalog.length) {
      aiDialog(dialog, "签发令牌", '<div class="dialog-body"><p>请先发布至少一项开放工具。</p></div>');
      return;
    }
    aiDialog(dialog, "签发令牌", `<form class="ai-form"><div class="dialog-body">
      <label>令牌名称<input name="name" required maxlength="100"></label>
      <div class="grid-2"><label>环境 ID<input name="environmentId" required></label><label>业务 ID<input name="businessId" required></label></div>
      <label>有效天数<input name="days" type="number" min="1" max="90" value="7" required></label>
      <fieldset class="group"><legend>授权工具</legend>${catalog.map(tool => toolOption(tool)).join("")}</fieldset>
      <div data-executor hidden><label>调查执行账号 ID<input name="actor" placeholder="填写非管理员运维账号 ID" disabled></label>
        <p class="binding-note">发起调查会创建或复用故障并消耗模型资源。系统会在执行时核对该账号的权限。</p></div>
      <p role="status" class="feedback"></p></div>${dialogFooter('<button type="submit" class="btn primary">签发</button>')}</form>`);
    const form = dialog.querySelector("form");
    const button = form?.querySelector<HTMLButtonElement>('[type="submit"]');
    const status = form?.querySelector('[role="status"]');
    if (!form || !button || !status) return;
    const investigate = form.querySelector<HTMLInputElement>('input[value="investigate_alert"]');
    const actor = form.querySelector<HTMLInputElement>('input[name="actor"]');
    const executor = form.querySelector<HTMLElement>("[data-executor]");
    if (investigate && actor && executor) {
      const updateExecutor = () => {
        executor.hidden = actor.disabled = !investigate.checked;
        actor.required = investigate.checked;
      };
      investigate.onchange = updateExecutor;
      updateExecutor();
    }
    form.onsubmit = event => {
      event.preventDefault();
      const fields = new FormData(form);
      void showResult(button, status, async () => {
        const { token } = await write<{token: string}>({
          action: "issue", actor: fields.get("actor") ?? "", name: fields.get("name"), environmentId: fields.get("environmentId"), businessId: fields.get("businessId"),
          days: Number(fields.get("days")), tools: fields.getAll("tools"),
        });
        aiDialog(dialog, "保存新令牌", `<div class="dialog-body"><label>访问令牌<textarea readonly rows="2">${h(token)}</textarea></label>
          <p class="binding-note">此令牌只展示一次。请复制到配置使用的安全凭据存储。</p></div>${dialogFooter(action("done", "完成", "primary"))}`);
        dialog.querySelector("textarea")?.select();
        dialog.querySelector<HTMLButtonElement>('[data-mcp-server="done"]')?.addEventListener("click", () => dialog.close());
        dialog.addEventListener("close", reload, {once:true});
      });
    };
  }

  function test() {
    if (!dialog) return;
    aiDialog(dialog, "测试 MCP 服务端", `<form class="ai-form"><div class="dialog-body">
      <label>访问令牌<input name="token" type="password" required autocomplete="new-password"></label><p class="feedback" role="status"></p></div>
      ${dialogFooter('<button class="btn primary" type="submit">测试握手与工具列表</button>')}</form>`);
    const form = dialog.querySelector("form");
    const button = form?.querySelector<HTMLButtonElement>('[type="submit"]');
    const tokenField = form?.querySelector<HTMLInputElement>('[name="token"]');
    const status = form?.querySelector('[role="status"]');
    if (!form || !button || !tokenField || !status) return;
    form.onsubmit = event => {
      event.preventDefault();
      const token = tokenField.value;
      tokenField.value = "";
      void showResult(button, status, async () => {
        const rpc = async (method: string, params: unknown = {}, id?: number, version?: string) => {
          const reply = await fetch(url, {method:"POST", credentials:"omit", headers:{
            Authorization:`Bearer ${token}`, "Content-Type":"application/json", Accept:"application/json, text/event-stream",
            ...(version ? {"MCP-Protocol-Version": version} : {}),
          },body:JSON.stringify({jsonrpc:"2.0",id,method,params})});
          if (!reply.ok) throw new Error(`测试失败（HTTP ${reply.status}）。请检查服务状态、访问令牌和范围。`);
          if (id === undefined) return {};
          const payload = await reply.json() as {result?: {protocolVersion?:string; tools?:Tool[]}};
          if (!payload.result) throw new Error("MCP 服务返回了协议错误。");
          return payload.result;
        };
        const initialized = await rpc("initialize", {protocolVersion:"2025-06-18",capabilities:{},clientInfo:{name:"kube-aiops-portal",version:"1"}}, 1);
        await rpc("notifications/initialized", {}, undefined, initialized.protocolVersion);
        const listed = await rpc("tools/list", {}, 2, initialized.protocolVersion);
        status.textContent = `握手和鉴权通过 · 可见 ${listed.tools?.length ?? 0} 项工具。`;
      });
    };
  }

  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-mcp-server]")) {
    button.onclick = () => {
      const key = button.dataset.mcpServer ?? "";
      if (key === "toggle") confirm(data.enabled ? "停用 MCP 服务端" : "启用 MCP 服务端",
        data.enabled ? "停用后外部客户端无法继续读取工具。" : "启用后只有有效令牌可以访问已发布工具。", {action:"toggle",enabled:!data.enabled});
      else if (key === "issue") issue();
      else if (key === "test") test();
      else if (key === "copy-url") void copy(url, "复制接入地址");
      else if (key === "copy-config") void copy(config(url), "复制连接配置");
      else if (key === "reset") {
        toolForm?.reset();
        updateDraft();
      } else if (key === "publish") {
        const {tools,added,removed} = delta();
        if (!added.length && !removed.length) return;
        const group = (label: string, names: string[]) =>
          `<section class="group"><strong>${label} · ${names.length} 项</strong>
            ${names.length ? `<ul>${names.map(name=>`<li><code>${h(name)}</code></li>`).join("")}</ul>` : "<p>无</p>"}</section>`;
        confirm("核对工具发布变更", `发布后保留 ${tools.length} 项工具。外部客户端只可读取其令牌授权且仍已发布的工具。`, {action:"publish",tools},
          group("新增开放",added)+group("收回工具",removed));
      } else if (key.startsWith("revoke:")) {
        const grant = data.grants.find(item => item.id === key.slice("revoke:".length));
        if (grant) confirm("撤销令牌", `撤销「${grant.name}」后，该令牌将立即失效。`, {action:"revoke",id:grant.id});
      }
    };
  }
}
