import { escapeHtml as h } from "../../components/html.ts";
import { aiDialog, requestAI, scopeOf, scopeText, showResult } from "./services.ts";
import {
  required,
  aiServicesEndpoint,
  dialogFooter,
  options,
  pill,
  scopeDetails,
  updateWorkspaceQuery,
} from "./workspace.ts";
import type { ModelConnection } from "./model-registry.ts";
import { pageRows } from "./list.ts";

const path = `${aiServicesEndpoint}?action=gateway`;
type Key = { id: string; name: string; weight: number; disabled: boolean; retryAt?: number };
type Target = ModelConnection & { keys: Key[] };
type Rule = {
  id: string;
  name: string;
  priority: number;
  enabled: boolean;
  match: string;
  primary: string;
  backup: string;
};
type Config = {
  enabled: boolean;
  weighted: boolean;
  cooldown: number;
  cache: boolean;
  threshold: number;
  private: string[];
  rules: Rule[];
};
export type Gateway = {
  version: number;
  config: Config;
  items: Target[];
  internal: string[];
  authorized: string[];
  public: string[];
  base: string;
  embedding: boolean;
  stats: {
    requests: number;
    blocked: number;
    sensitive: number;
    fallback: number;
    failed: number;
    hits: number;
    saved: number;
    ttft: Record<string, number>;
    tokens?: Record<string,{prompt:number;completion:number;measured:number;missing:number}>;
    usage?: Record<string, { requests: number; sensitive: number; blocked: number; fallback: number }>;
  };
};
export async function loadGateway() {
  const data = await requestAI<Gateway>(path).catch(() => undefined);
  if (!data?.config || !data.stats) return;
  data.items ??= [];
  data.public ??= [];
  data.config.rules ??= [];
  data.config.private ??= [];
  return data;
}
const scopeKey = (m: Target) => JSON.stringify(scopeOf(m.scope));
const available = (k: Key) => !k.disabled && (!k.retryAt || k.retryAt <= Date.now());
const action = (name: string, title: string, index = 0, style = "") =>
  `<button type="button" class="btn small ${style}" data-gw="${name}" data-index="${index}">${title}</button>`;
const sections = [
  ["bindings", "范围与模型"],
  ["models", "第三方模型接入"],
  ["routes", "智能路由"],
  ["gateway", "网关设置"],
  ["timeouts", "调查超时设置"],
] as const;
export const tabs = () =>
  `<nav class="service-nav" aria-label="AI 服务配置">${sections.map(([id, label]) => `<button type="button" data-service-tab="${id}">${label}</button>`).join("")}</nav>`;
export function keyColumn(m: ModelConnection, g: Gateway | undefined) {
  const i = g?.items.findIndex((x) => x.id === m.id) ?? -1;
  const model = g?.items[i];
  if (!g || !model) return '<span class="muted">—</span>';
  const count = model.keys.filter(available).length;
  return `<div>${action("pool", `密钥 ${count}/${model.keys.length}`, i, count ? "quiet" : "danger")}<small>${g.internal.includes(m.id) ? "内网" : "外部"} · ${!count ? "不可用" : model.keys.some((k) => !k.disabled && !available(k)) ? "冷却中" : g.authorized.includes(m.id) ? "已配令牌" : "未配令牌"}</small></div>`;
}
export function overview(g?: Gateway) {
  if (!g) return '<p class="binding-note">网关管理接口暂不可用，现有模型连接仍可维护。</p>';
  const { config: c, stats: s } = g;
  const keys = g.items.flatMap((m) => m.keys);
  const cards = [
    [
      "网关运行状态",
      c.enabled && g.base && g.authorized.length ? "已启用" : c.enabled ? "未就绪" : "未启用",
      "OpenAI 兼容协议",
    ],
    [
      "接入模型 / 密钥池",
      `${g.items.length} / ${keys.length}`,
      `${keys.filter(available).length} 个可用 · ${c.weighted ? "加权轮询" : "均匀轮询"}`,
    ],
    ["累计推理请求", s.requests.toLocaleString(), `缓存命中 ${s.hits} · 节省 ${s.saved} Tokens`],
    ["DLP 敏感请求", s.sensitive, `拦截 ${s.blocked} · 故障切换 ${s.fallback}`],
  ];
  return `<div class="gw-cards">${cards.map(([title, value, note]) => `<div class="panel"><small>${title}</small><strong>${value}</strong><small>${note}</small></div>`).join("")}</div>
 <div class="row between"><small>当前 API 实例启动以来的网关流量 · 失败 ${s.failed} 次</small><div class="actions">${action("usage", "用量明细")}${action("probe", "网关测活")}${action("refresh", "刷新状态")}${action("settings", `语义缓存 · ${c.cache ? c.threshold : "关闭"}`)}</div></div>`;
}
export function policies(g?: Gateway) {
  if (!g) return '<section class="panel">网关配置不可用，请刷新重试。</section>';
  const { config: c } = g;
  const label = (id: string) => h(g.items.find((m) => m.id === id)?.name ?? "未配置");
  return `<section class="panel gw-policy"><div class="row between"><div class="row"><h2>智能路由与容灾</h2>${pill(c.enabled ? "按优先级匹配" : "网关未启用", c.enabled ? "good" : "warn")}</div><div class="actions">${action("simulate", "路由演练")}${action("new", "＋ 新增规则", 0, "primary")}</div></div>
 <article class="gw-mandatory"><div class="row between"><div class="row"><b>敏感数据不出网</b>${pill("P1 · 强制执行", "good")}</div>${action("private", "配置内网目标")}</div>
 <div class="gw-chain"><span>敏感 / 未明确允许出网</span> → <span>同范围内网模型（已配 ${c.private.length} 个）</span> → <span>失败直接拦截</span></div>
 <small>仅部署侧明确允许的入口可以处理普通外部推理。敏感请求跳过缓存，禁止转公网。</small></article>
 ${c.rules
   .map(
     (
       r,
       i,
     ) => `<article><div class="row between"><div class="row"><b>${h(r.name)}</b>${pill(`P${r.priority}`)}${pill(r.enabled ? "已启用" : "已停用", r.enabled ? "good" : "")}</div><div class="actions">${action("rule", "编辑", i)}${action("toggle", r.enabled ? "停用" : "启用", i)}${action("remove", "删除", i, "quiet")}</div></div>
 <div class="gw-chain"><span>入口 · ${label(r.match)}</span> → <span>首选 · ${label(r.primary)}</span> → <span>异常 · ${r.backup ? label(r.backup) : "拦截"}</span></div></article>`,
   )
   .join("")}
 <small>普通请求按入口别名命中第一条启用规则。未命中时使用当前请求别名，最多切换一次备用模型。</small></section>`;
}
export function gatewaySettings(g?: Gateway) {
  if (!g) return '<section class="panel">网关配置无法读取。</section>';
  return `<section class="panel gw-settings"><div class="row between"><h2>全局网关配置</h2>${action("settings", "编辑配置", 0, "primary")}</div>${scopeDetails(
    [
      ["推理端点", g.base ? `${g.base}/chat/completions` : "部署侧未配置 HTTPS 服务地址"],
      ["独立服务令牌", `${g.authorized.length} 个入口已配置`],
      [
        "允许普通外部推理",
        g.items
          .filter((m) => g.public.includes(m.id))
          .map((m) => m.name)
          .join("、") || "未授权，所有请求执行 P1",
      ],
      ["密钥选择", `${g.config.weighted ? "加权轮询" : "均匀轮询"} · 限流冷却 ${g.config.cooldown} 秒`],
      ["内网向量服务", g.embedding ? "已配置" : "未配置"],
      ["缓存边界", "仅限非流式知识问答。同一用户、权限版本、知识版本及提示上下文。"],
      ["敏感策略", "内网清单由部署侧提供，未配置目标时拒绝调用。"],
    ],
  )}<p class="binding-note">仅经内部网关发出的请求受此处策略约束。已直连的 Holmes 须重新导出、部署并回读。关闭网关将拒绝现有网关请求，请先切回直连。</p>
 <div class="actions">${action("copy", "复制端点")}${action("simulate", "路由演练")}${action("private", "配置内网目标")}</div></section>`;
}
export function bindGateway(
  root: HTMLElement,
  dialog: HTMLDialogElement,
  g: Gateway | undefined,
  reload: () => void,
  params: URLSearchParams,
) {
  const choose = (tab: string) => {
    for (const b of root.querySelectorAll<HTMLElement>("[data-service-tab]"))
      b.setAttribute("aria-pressed", String(b.dataset.serviceTab === tab));
    for (const p of root.querySelectorAll<HTMLElement>("[data-service-panel]"))
      p.hidden = !p.dataset.servicePanel?.split(" ").includes(tab);
  };
  for (const b of root.querySelectorAll<HTMLElement>("[data-service-tab], [data-service-open]"))
    b.onclick = () => {
      const v = b.dataset.serviceTab || b.dataset.serviceOpen || "bindings";
      choose(v);
      updateWorkspaceQuery("tab", v === "bindings" ? "" : v);
    };
  const tab = params.get("tab");
  choose(tab && sections.some(([k]) => k === tab) ? tab : "bindings");
  const search = root.querySelector<HTMLInputElement>("[data-model-search]");
  const filter = root.querySelector<HTMLSelectElement>("[data-model-status]");
  const range = root.querySelector<HTMLSelectElement>("[data-model-range]");
  const rows = [...root.querySelectorAll<HTMLElement>("[data-registry-row]")];
  const page = pageRows(root, "models", rows);
  const update = () => {
    const list = rows.filter(
      (r) =>
        (!filter?.value || filter.value === r.dataset.status) &&
        (!range?.value || range.value === r.dataset.range) &&
        r.textContent?.toLowerCase().includes(search?.value.trim().toLowerCase() || ""),
    );
    page(list);
    const empty = root.querySelector<HTMLElement>("[data-model-empty]");
    if (empty) empty.hidden = !!list.length;
  };
  search?.addEventListener("input", update);
  filter?.addEventListener("change", update);
  range?.addEventListener("change", update);
  update();
  if (!g) return;
  const c = g.config;
  const send = <T>(data: Record<string, unknown>) => requestAI<T>(path, { ...data, version: g.version });
  const save = async (config: Config) => {
    await send({ action: "configure", config });
    dialog.close();
    reload();
  };
  const opened = () => g.items.filter((m) => m.checkedAt);
  const opts = (list: Target[], value?: string) =>
    options(
      list.map((m) => [m.id, `${m.name} · ${scopeText(m.scope)}`]),
      value,
    );
  const form = (title: string, body: string, submit: string, run: (data: FormData) => Promise<void>) => {
    aiDialog(
      dialog,
      title,
      `<form class="ai-form"><div class="dialog-body">${body}<p role="status" class="feedback"></p></div>${dialogFooter(`<button type="submit" class="btn primary">${submit}</button>`)}</form>`,
    );
    const f = required<HTMLFormElement>(dialog, "form");
    f.onsubmit = (e) => {
      e.preventDefault();
      const data = new FormData(f);
      const password = f.querySelector<HTMLInputElement>('[type="password"]');
      if (password) password.value = "";
      void showResult(required<HTMLButtonElement>(f, "button[type=submit]"), required(f, "[role=status]"), () =>
        run(data),
      );
    };
    return f;
  };
  const pool = (m: Target) => {
    aiDialog(
      dialog,
      `密钥池 · ${m.name}`,
      `<div class="dialog-body"><p class="binding-note">密钥以加密形式存储，禁用或冷却中的密钥不参与网关轮询。停用最后一个密钥将触发备用或拦截。</p>
   ${m.keys
     .map(
       (
         k,
         i,
       ) => `<div class="gw-key"><div class="row between"><b>${h(k.name)}</b>${pill(k.disabled ? "停用" : available(k) ? "可用" : `冷却至 ${new Date(k.retryAt || 0).toLocaleTimeString()}`, available(k) ? "good" : "warn")}</div>
   <div class="row between"><small>权重 ${k.weight}</small><div class="actions">${action("probe-key", "测试恢复", i)}${action("edit-key", "编辑 / 轮换", i)}${k.disabled && k.id !== "primary" ? action("remove-key", "移除", i) : ""}</div></div></div>`,
     )
     .join("")}
   <div class="actions">${action("add-key", "＋ 添加密钥", 0, "primary")}</div><p role="status"></p></div>`,
    );
    for (const b of dialog.querySelectorAll<HTMLButtonElement>("[data-gw]"))
      b.onclick = () => {
        const op = b.dataset.gw;
        const k = op === "add-key" ? undefined : m.keys[Number(b.dataset.index)];
        if (op === "probe-key") {
          void showResult(b, required(dialog, "[role=status]"), async () => {
            await send({ action: op, id: m.id, keyId: k?.id });
            dialog.close();
            reload();
          });
          return;
        }
        if (op === "remove-key") {
          form("移除密钥", `确认移除已停用的「${h(k?.name)}」？`, "确认移除", async () => {
            await send({ action: op, id: m.id, keyId: k?.id });
            dialog.close();
            reload();
          });
          return;
        }
        form(
          k ? "编辑密钥" : "添加密钥",
          `<label>密钥名称<input required maxlength="30" name="name" value="${h(k?.name)}"></label><label>分配权重<input type="number" required min="1" max="100" name="weight" value="${k?.weight || 1}"></label><label>API Key<input type="password" autocomplete="new-password" maxlength="2048" name="apiKey" ${k ? 'placeholder="留空保留原值"' : "required"}></label>
     <label class="check"><input type="checkbox" name="disabled" ${k?.disabled ? "checked" : ""}>停用此密钥</label><p class="muted">新增或轮换凭据时会调用提供商进行最小推理测试。仅影响网关流量。</p>`,
          "保存",
          async (d) => {
            await send({
              action: "key",
              id: m.id,
              keyId: k?.id,
              name: d.get("name"),
              weight: Number(d.get("weight")),
              apiKey: d.get("apiKey"),
              disabled: d.has("disabled"),
            });
            dialog.close();
            reload();
          },
        );
      };
  };
  const rule = (r?: Rule) => {
    const f = form(
      r ? "编辑路由规则" : "新增路由规则",
      `<div class="grid-2"><label>规则名称<input required maxlength="40" name="name" value="${h(r?.name)}"></label><label>优先级<input required type="number" min="2" max="999" name="priority" value="${r?.priority ?? Math.max(1, ...c.rules.map((x) => x.priority)) + 1}"></label></div>
   <label>当 · 请求入口<select required name="match">${opts(opened(), r?.match)}</select></label>
   <label>用 · 主模型<select required name="primary"></select></label><label>异常时 · 备用模型<select name="backup"></select></label>
   <label class="check"><input type="checkbox" name="enabled" ${r && !r.enabled ? "" : "checked"}>启用规则</label><p class="muted">只显示同范围已回读的模型。P1 敏感策略始终优先。</p>`,
      "保存规则",
      async (d) => {
        const next = {
          id: r?.id || "",
          priority: Number(d.get("priority")),
          name: String(d.get("name")),
          enabled: d.has("enabled"),
          match: String(d.get("match")),
          primary: String(d.get("primary")),
          backup: String(d.get("backup")),
        };
        await save({ ...c, rules: [...c.rules.filter((x) => x !== r), next] });
      },
    );
    const match = required<HTMLSelectElement>(f, "[name=match]");
    const populate = () => {
      const m = g.items.find((x) => x.id === match.value);
      const list = m ? opened().filter((x) => scopeKey(x) === scopeKey(m)) : [];
      required(f, "[name=primary]").innerHTML = opts(list, r?.match === m?.id ? r?.primary : m?.id);
      required(f, "[name=backup]").innerHTML =
        `<option value="">直接拦截</option>${opts(list, r?.match === m?.id ? r?.backup : "")}`;
    };
    match.onchange = populate;
    populate();
  };
  for (const b of root.querySelectorAll<HTMLButtonElement>("[data-gw]"))
    b.onclick = () => {
      const i = Number(b.dataset.index),
        m = g.items[i],
        r = c.rules[i];
      switch (b.dataset.gw) {
        case "usage":
          aiDialog(
            dialog,
            "网关用量明细",
            `<div class="dialog-body"><p class="binding-note">请求按入口统计，Token 按实际响应模型统计，含测活。仅统计本实例启动以来的流量。不含缓存命中和未返回完整用量的响应费用。</p>${
              g.items
                .map((x) => {
                  const u = g.stats.usage?.[x.id];
                  const t = g.stats.tokens?.[x.id];
                  return `<article class="gw-key"><h3>${h(x.name)}</h3><small>${h(scopeText(x.scope))}</small>${scopeDetails(
                    [
                      ["推理请求", String(u?.requests ?? 0)],
                      ["敏感请求", String(u?.sensitive ?? 0)],
                      ["策略拦截", String(u?.blocked ?? 0)],
                      ["故障切换", String(u?.fallback ?? 0)],
                      ["输入 / 输出 Token", `${t?.prompt??0} / ${t?.completion??0}`],
                      ["已计量 / 缺少用量", `${t?.measured??0} / ${t?.missing??0}`],
                    ],
                  )}${t?.measured?`<div data-cost class="actions"><label>输入单价（元 / 百万）<input type="number" step="any" min="0" required></label>
                  <label>输出单价（元 / 百万）<input type="number" step="any" min="0" required></label><output>输入单价估算费用</output></div>`:""}</article>`;
                })
                .join("") || "暂未接入模型"
            }</div>`,
          );
          dialog.querySelectorAll<HTMLElement>(".gw-key").forEach((row,index)=>{
            const item=g.items[index];if(!item)return;const t=g.stats.tokens?.[item.id];
            const output=row.querySelector("output");
            if(!t||!output)return;
            row.oninput=()=>{
              const [a,b]=row.querySelectorAll("input");
              if(!a||!b)return;
              const cost=(a.valueAsNumber*t.prompt+b.valueAsNumber*t.completion)/1e6;
              output.value=a.validity.valid&&b.validity.valid&&Number.isFinite(cost)?`估算 ¥${cost.toFixed(6)}`:"请填写两项非负单价";
            };
          });
          return;
        case "probe": {
          const ready = opened().filter((x) => g.authorized.includes(x.id));
          if (!g.base || !c.enabled || !ready.length) {
            aiDialog(
              dialog,
              "网关连通性测活",
              '<div class="dialog-body">请先配置网关地址和服务令牌、启用网关，并回读对应模型别名。</div>',
            );
            return;
          }
          const f = form(
            "网关连通性测活",
            `<label>入口别名<select name="id" required>${opts(ready)}</select></label><p class="binding-note">将从 Portal API 经网关发送一次最小推理请求，可能产生费用。入口需已绑定或发布。</p><p data-probe-result></p>`,
            "确认测活",
            async (d) => {
              required(f, "[data-probe-result]").textContent = "";
              const out = await send<{ elapsed: number }>({ action: "probe", id: d.get("id") });
              required(f, "[role=status]").textContent = "";
              required(f, "[data-probe-result]").textContent = `网关测活通过 · ${out.elapsed} ms`;
            },
          );
          f.onchange = () => {
            required(f, "[data-probe-result]").textContent = "";
          };
          return;
        }
        case "refresh":
          reload();
          return;
        case "copy":
          if (!g.base) {
            aiDialog(dialog, "推理端点", "<div class='dialog-body'>尚未配置网关地址。</div>");
            return;
          }
          aiDialog(
            dialog,
            "推理端点",
            `<div class="dialog-body"><input readonly value="${h(g.base)}/chat/completions"><small>如未自动复制，请手动复制选中内容。</small></div>`,
          );
          dialog.querySelector("input")?.select();
          void navigator.clipboard?.writeText(`${g.base}/chat/completions`).catch(() => {});
          return;
        case "pool":
          if (m) pool(m);
          return;
        case "new":
        case "rule":
          if (!opened().length) {
            aiDialog(dialog, "新增路由规则", '<div class="dialog-body">请先部署模型并回读 Holmes 别名。</div>');
            return;
          }
          rule(b.dataset.gw === "rule" ? r : undefined);
          return;
        case "remove":
        case "toggle":
          if (r)
            form(
              "变更路由规则",
              `确认${b.dataset.gw === "remove" ? "删除" : r.enabled ? "停用" : "启用"}「${h(r.name)}」？`,
              "确认",
              () =>
                save({
                  ...c,
                  rules:
                    b.dataset.gw === "remove"
                      ? c.rules.filter((x) => x !== r)
                      : c.rules.map((x) => (x === r ? { ...r, enabled: !r.enabled } : x)),
                }),
            );
          return;
        case "private": {
          const groups = [...new Set(opened().map(scopeKey))];
          form(
            "P1 · 敏感数据不出网",
            `<p class="binding-note">仅部署侧内网清单内的模型可选。无可用模型时直接拦截。</p>${groups
              .map((key) => {
                const all = opened().filter((x) => scopeKey(x) === key);
                if (!all[0]) return "";
                return `<label>${h(scopeText(all[0].scope))}<select name="local"><option value="">全部拦截</option>${opts(
                  all.filter((x) => g.internal.includes(x.id)),
                  all.find((x) => c.private.includes(x.id))?.id,
                )}</select></label>`;
              })
              .join("")}`,
            "保存内网目标",
            (d) => save({ ...c, private: d.getAll("local").map(String).filter(Boolean) }),
          );
          return;
        }
        case "settings":
          form(
            "网关设置",
            `<label class="check"><input type="checkbox" name="enabled" ${c.enabled ? "checked" : ""}>启用网关推理端点</label><p class="binding-note">启用后导出网关配置。请配置每个入口的独立服务令牌，重新部署 Holmes。停用会拒绝仍经网关的请求。</p>
     <label>密钥选择<select name="balance">${options(
       [
         ["weighted", "加权轮询"],
         ["even", "均匀轮询"],
       ],
       c.weighted ? "weighted" : "even",
     )}</select></label>
     <label>限流冷却时间（秒）<input name="cooldown" required type="number" min="1" max="3600" value="${c.cooldown}"></label>
     <label class="check"><input type="checkbox" name="cache" ${c.cache ? "checked" : ""}>开启语义缓存</label>
     <label>向量相似度阈值<input name="threshold" type="number" min="0.80" max="1" step="0.01" required value="${c.threshold}"></label><small>仅复用同权限和知识版本的非流式普通问答。需要内网向量服务。</small>`,
            "保存配置",
            (d) =>
              save({
                ...c,
                enabled: d.has("enabled"),
                weighted: d.get("balance") === "weighted",
                cooldown: Number(d.get("cooldown")),
                cache: d.has("cache"),
                threshold: Number(d.get("threshold")),
              }),
          );
          return;
        case "simulate": {
          if (!opened().length) {
            aiDialog(dialog, "路由演练", '<div class="dialog-body">请先回读至少一个模型别名。</div>');
            return;
          }
          const f = form(
            "路由演练",
            `<p class="binding-note">只验证路由与密钥可用性，不产生推理。实际流量还需网关启用、令牌鉴权和档位校验。</p><label>请求入口<select name="id">${opts(opened())}</select></label>
     <label>数据级别<select name="level"><option value="sensitive">敏感 / 含密钥</option><option value="normal">普通数据</option></select></label>
     <label>模拟状态<select name="failure"><option value="">正常</option><option value="429">主模型限流</option><option value="timeout">主模型超时</option><option value="all">全部异常</option></select></label><div data-result></div>`,
            "开始演练",
            async (d) => {
              required(f, "[data-result]").textContent = "";
              const out = await send<{ rule: string; result: string }>({
                action: "simulate",
                id: d.get("id"),
                sensitive: d.get("level") === "sensitive",
                failure: d.get("failure"),
              });
              required(f, "[role=status]").textContent = "";
              required(f, "[data-result]").innerHTML = scopeDetails([
                ["命中规则", out.rule],
                ["最终结果", out.result],
              ]);
            },
          );
          return;
        }
      }
    };
}
