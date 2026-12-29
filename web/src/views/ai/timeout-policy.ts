import { escapeHtml as h } from "../../components/html.ts";
import { aiServicesEndpoint } from "./workspace.ts";

export const timeoutPolicyEndpoint = aiServicesEndpoint + "?action=timeout-policy";
export type TimeoutPolicy = {
  syncSeconds: number;
  rcaModelSeconds: number;
  rcaTaskSeconds: number;
  rcaLeaseSeconds: number;
  slotWaitSeconds: number;
  concurrency: number;
};
export type TimeoutPolicyResponse = { version: number; config: TimeoutPolicy; defaults: TimeoutPolicy };
const fields = [
  ["syncSeconds", "同步模型请求", 5, 120, "秒", "告警 AI 调查、事件追问、JVM 证据调查的请求上限"],
  ["rcaModelSeconds", "后台 RCA 模型请求", 15, 600, "秒", "单次深度分析，包括读取模型响应"],
  ["rcaTaskSeconds", "后台 RCA 整体任务", 35, 900, "秒", "取证关联、并发等待及模型分析的总时限"],
  ["rcaLeaseSeconds", "任务执行租约", 65, 1200, "秒", "防止异常退出后的旧任务重复写入"],
  ["slotWaitSeconds", "后台并发等待", 0, 60, "秒", "并发已满时等待的最长时间，0 表示立即返回"],
  ["concurrency", "Holmes 共享并发上限", 1, 16, "个", "每个 Portal API 实例；降低上限不取消执行中请求"],
] as const;

export function validateTimeoutPolicy(p: TimeoutPolicy): string {
  for (const [key,label,min,max] of fields) {
    if (!Number.isInteger(p[key]) || p[key]<min || p[key]>max) return label + "须为 " + min + "–" + max + " 的整数。";
  }
  if (p.rcaTaskSeconds < p.rcaModelSeconds + p.slotWaitSeconds + 20) return "整体任务时限至少为模型请求 + 并发等待 + 20 秒。";
  if (p.rcaLeaseSeconds < p.rcaTaskSeconds + 30) return "任务租约至少比整体任务长 30 秒。";
  return "";
}

export function isTimeoutPolicyResponse(value: unknown): value is TimeoutPolicyResponse {
  if (!value || typeof value !== "object") return false;
  const candidate = value as TimeoutPolicyResponse;
  return Number.isInteger(candidate.version) && candidate.version >= 0 &&
    !!candidate.config && !!candidate.defaults &&
    !validateTimeoutPolicy(candidate.config) && !validateTimeoutPolicy(candidate.defaults);
}

export function timeoutPolicyMarkup(data?: TimeoutPolicyResponse): string {
  if (!isTimeoutPolicyResponse(data)) return '<section class="panel"><h2>调查超时设置</h2><p role="alert">暂时无法读取调查策略。请重新加载页面，不能以空值覆盖现有配置。</p><button type="button" class="btn" data-timeout-reload>重新加载</button></section>';
  const input = ([key,label,min,max,unit,note]: (typeof fields)[number]) => {
    return `<label>${h(label)}（${unit}）<input required type="number" step="1" min="${min}" max="${max}" name="${key}" value="${h(data.config[key])}"><small class="muted">${h(note)} · 默认 ${h(data.defaults[key])}${unit}</small></label>`;
  };
  return `<section class="panel"><div class="row between"><div><h2>调查超时设置</h2><p class="muted">全局生效 · 仅系统管理员可修改</p></div><div class="actions"><span class="pill" data-timeout-version>${data.version ? "版本 v"+data.version : "默认策略"}</span><button type="button" class="btn" data-timeout-reload>重新加载</button></div></div>
  <form data-timeout-form>
    <h3>同步请求与后台分析</h3><div class="grid-2">${fields.slice(0,4).map(input).join("")}</div>
    <h3>并发控制</h3><div class="grid-2">${fields.slice(4).map(input).join("")}</div>
    <p class="muted" data-timeout-budget></p>
    <p class="muted">保存后，新请求和新认领的任务使用新时限；执行中的任务保留原时限和租约。知识问答等业务的独立安全时限、证据过期时间及外部网关时限仍然有效。若经过内置模型网关，其单次转发 42 秒、首包 18 秒时限独立于此策略。</p>
    <div class="row between"><div role="status" aria-live="polite" data-timeout-status></div><div class="actions"><button type="button" class="btn" data-timeout-default>恢复默认值</button><button type="submit" class="btn primary" data-timeout-save>保存并生效</button></div></div>
  </form></section>`;
}

type RequestPolicy = (path: string, body?: unknown) => Promise<TimeoutPolicyResponse>;
export function bindTimeoutPolicy(root: HTMLElement, data: TimeoutPolicyResponse | undefined, request: RequestPolicy, reload: () => void) {
  const reloadButton = root.querySelector<HTMLButtonElement>("[data-timeout-reload]");
  const form = root.querySelector<HTMLFormElement>("[data-timeout-form]");
  if (!form || !data) { reloadButton?.addEventListener("click", reload); return; }
  const status = form.querySelector<HTMLElement>("[data-timeout-status]");
  const budget = form.querySelector<HTMLElement>("[data-timeout-budget]");
  const save = form.querySelector<HTMLButtonElement>("[data-timeout-save]");
  const defaults = form.querySelector<HTMLButtonElement>("[data-timeout-default]");
  const version = root.querySelector<HTMLElement>("[data-timeout-version]");
  const controls: { key: keyof TimeoutPolicy; input: HTMLInputElement }[] = [];
  for (const [key] of fields) {
    const input = form.elements.namedItem(key);
    if (input instanceof HTMLInputElement) controls.push({key,input});
  }
  if (!status || !budget || !save || !defaults || !version || controls.length !== fields.length) {
    form.addEventListener("submit", event => event.preventDefault());
    if (save) save.disabled = true;
    if (status) status.textContent = "配置表单不可用，请重新加载。";
    reloadButton?.addEventListener("click", reload);
    return;
  }
  let current = data, saving = false;
  const read = (): TimeoutPolicy => Object.fromEntries(controls.map(({key,input}) => [key,input.valueAsNumber])) as TimeoutPolicy;
  const set = (p: TimeoutPolicy) => controls.forEach(({key,input}) => {input.value = String(p[key]);});
  const update = (message = "") => {
    const p = read(), error = validateTimeoutPolicy(p);
    const changed = fields.some(([key]) => p[key] !== current.config[key]);
    save.disabled = saving || !!error || !changed;
    defaults.disabled = saving;
    if (reloadButton) reloadButton.disabled = saving;
    budget.textContent = error ? "" : `任务预留 ${p.rcaTaskSeconds-p.rcaModelSeconds-p.slotWaitSeconds} 秒 · 租约预留 ${p.rcaLeaseSeconds-p.rcaTaskSeconds} 秒`;
    status.textContent = error || message || (changed ? "有未保存的修改。" : "当前策略已生效。");
  };
  reloadButton?.addEventListener("click",()=>{
    if (!fields.some(([key])=>read()[key]!==current.config[key]) || window.confirm("重新加载会丢弃未保存的修改，是否继续？")) reload();
  });
  form.addEventListener("input",()=>update());
  defaults.addEventListener("click",()=>{set(current.defaults); update("已填入默认值，保存后生效。");});
  form.addEventListener("submit",async event=>{
    event.preventDefault();
    const p = read();
    if (saving || validateTimeoutPolicy(p) || fields.every(([key])=>p[key]===current.config[key])) return;
    saving=true;
    controls.forEach(({input})=>{input.disabled=true;});
    update("正在保存…");
    let errorMessage="";
    try {
      const result=await request(timeoutPolicyEndpoint,{version:current.version,config:p});
      if (!isTimeoutPolicyResponse(result)) throw new Error("保存结果无法核验，请刷新策略。");
      current=result;
      if (!form.isConnected) return;
      set(current.config);
      version.textContent=current.version ? "版本 v"+current.version : "默认策略";
    } catch(error) {
      errorMessage=error instanceof Error ? error.message : "保存失败，请重试。";
    } finally {
      saving=false;
      controls.forEach(({input})=>{input.disabled=false;});
      if (form.isConnected) update(errorMessage || "保存成功，新任务按此策略执行。");
    }
  });
  update();
}
