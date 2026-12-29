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
  ["syncSeconds", "同步模型请求", 5, 120, "秒", "告警 AI 调查、事件追问与 JVM 证据调查"],
  ["rcaModelSeconds", "后台 RCA 模型请求", 15, 600, "秒", "单次深度分析，包含读取模型响应"],
  ["rcaTaskSeconds", "后台 RCA 整体任务", 35, 900, "秒", "取证关联、并发等待与模型分析的总时限"],
  ["rcaLeaseSeconds", "任务执行租约", 65, 1200, "秒", "防止异常退出后的旧任务重复写入"],
  ["slotWaitSeconds", "后台并发等待", 0, 60, "秒", "并发已满时的最长等待，0 表示立即返回"],
  ["concurrency", "Holmes 共享并发上限", 1, 16, "个", "每个 Portal API 实例；降低上限不取消执行中请求"],
] as const;

type PolicyIssues = Partial<Record<keyof TimeoutPolicy, string>>;
export function timeoutPolicyIssues(p: TimeoutPolicy): PolicyIssues {
  const issues: PolicyIssues = {};
  for (const [key,label,min,max] of fields) {
    if (!Number.isInteger(p[key]) || p[key]<min || p[key]>max) issues[key] = label + "须为 " + min + "–" + max + " 的整数。";
  }
  if (!issues.rcaTaskSeconds && !issues.rcaModelSeconds && !issues.slotWaitSeconds &&
    p.rcaTaskSeconds < p.rcaModelSeconds + p.slotWaitSeconds + 20) {
    issues.rcaTaskSeconds = "整体任务时限至少为模型请求 + 并发等待 + 20 秒。";
  }
  if (!issues.rcaLeaseSeconds && !issues.rcaTaskSeconds && p.rcaLeaseSeconds < p.rcaTaskSeconds + 30) {
    issues.rcaLeaseSeconds = "任务租约至少比整体任务长 30 秒。";
  }
  return issues;
}

export function validateTimeoutPolicy(p: TimeoutPolicy): string {
  return Object.values(timeoutPolicyIssues(p))[0] ?? "";
}

export function isTimeoutPolicyResponse(value: unknown): value is TimeoutPolicyResponse {
  if (!value || typeof value !== "object") return false;
  const candidate = value as TimeoutPolicyResponse;
  return Number.isInteger(candidate.version) && candidate.version >= 0 &&
    !!candidate.config && !!candidate.defaults &&
    !validateTimeoutPolicy(candidate.config) && !validateTimeoutPolicy(candidate.defaults);
}

export function timeoutPolicyMarkup(data?: TimeoutPolicyResponse): string {
  if (!isTimeoutPolicyResponse(data)) return '<section class="panel timeout-unavailable"><h2>调查超时设置</h2><p role="alert">暂时无法读取调查策略。请重新加载页面，不能以空值覆盖现有配置。</p><button type="button" class="btn" data-timeout-reload>重新加载</button></section>';
  const input = ([key,label,min,max,unit,note]: (typeof fields)[number]) => `
    <div class="timeout-field">
      <label for="timeout-${key}">${h(label)}</label>
      <div class="timeout-input"><input required id="timeout-${key}" type="number" step="1" min="${min}" max="${max}" name="${key}" value="${h(data.config[key])}" aria-describedby="timeout-${key}-hint timeout-${key}-error"><span aria-hidden="true">${unit}</span></div>
      <div id="timeout-${key}-hint" class="timeout-hint"><span>${h(note)}</span><span>默认 <b data-timeout-field-default="${key}">${h(data.defaults[key])}</b>${unit} · 范围 ${min}–${max}${unit}</span></div>
      <p id="timeout-${key}-error" class="timeout-field-error" data-timeout-field-error="${key}" hidden></p>
    </div>`;
  const group = (title: string, list: readonly (typeof fields)[number][]) => `
    <section class="panel timeout-group"><div class="timeout-group-heading"><h3>${title}</h3></div><div class="timeout-fields">${list.map(input).join("")}</div></section>`;
  return `<section class="timeout-workspace" aria-labelledby="timeout-heading">
    <div class="panel timeout-heading"><div><div class="row"><h2 id="timeout-heading">调查超时设置</h2><span class="pill good" data-timeout-version>${data.version ? "版本 v"+data.version : "默认策略"}</span></div><p class="muted">全局生效 · 仅系统管理员可修改</p></div><button type="button" class="btn" data-timeout-reload>重新加载</button></div>
    <form data-timeout-form novalidate>
      <div class="timeout-layout">
        <div class="timeout-groups">
          ${group("请求超时", fields.slice(0,2))}
          ${group("后台 RCA 任务", fields.slice(2,4))}
          ${group("并发控制", fields.slice(4))}
        </div>
        <div class="timeout-aside">
          <section class="panel timeout-preview" aria-labelledby="timeout-preview-title">
            <div class="row between"><h3 id="timeout-preview-title">时限预算</h3><span class="pill good" data-timeout-check>校验通过</span></div>
            <p class="muted">根据当前表单实时计算，保存前仅为预览。</p>
            <div class="timeout-totals"><div><small>整体任务</small><strong data-timeout-task>—</strong><small>秒</small></div><div><small>执行租约</small><strong data-timeout-lease>—</strong><small>秒</small></div></div>
            <div class="timeout-meter" aria-hidden="true"><span data-timeout-meter="model"></span><span data-timeout-meter="wait"></span><span data-timeout-meter="reserve"></span></div>
            <dl class="timeout-legend"><div><dt><i class="timeout-dot model"></i>模型请求</dt><dd data-timeout-model>—</dd></div><div><dt><i class="timeout-dot wait"></i>并发等待</dt><dd data-timeout-wait>—</dd></div><div><dt><i class="timeout-dot reserve"></i>任务预留（至少 20 秒）</dt><dd data-timeout-reserve>—</dd></div><div><dt>租约额外预留（至少 30 秒）</dt><dd data-timeout-lease-reserve>—</dd></div></dl>
            <p class="timeout-budget" data-timeout-budget></p>
          </section>
          <section class="panel timeout-impact"><h3>生效范围</h3><dl><div><dt>新请求与新任务</dt><dd>保存后使用新时限，无需重启。</dd></div><div><dt>执行中的任务</dt><dd>执行中的任务保留原时限和租约。</dd></div><div><dt>独立时限仍有效</dt><dd>知识问答的安全时限、证据过期时间、外部网关限制不受此设置影响。</dd></div></dl>
            <div class="timeout-notice"><b>内置模型网关</b><p>单次转发 42 秒、首包 18 秒时限独立于此策略。</p></div>
          </section>
        </div>
      </div>
      <div class="panel timeout-footer"><button type="button" class="btn" data-timeout-default>恢复默认值</button><div class="timeout-status" role="status" aria-live="polite" aria-atomic="true" data-timeout-status></div><div class="actions"><button type="button" class="btn" data-timeout-discard>放弃修改</button><button type="submit" class="btn primary" data-timeout-save>保存并生效</button></div></div>
    </form>
  </section>`;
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
  const discard = form.querySelector<HTMLButtonElement>("[data-timeout-discard]");
  const version = root.querySelector<HTMLElement>("[data-timeout-version]");
  const controls: { key: keyof TimeoutPolicy; input: HTMLInputElement }[] = [];
  for (const [key] of fields) {
    const input = form.elements.namedItem(key);
    if (input instanceof HTMLInputElement) controls.push({key,input});
  }
  if (!status || !budget || !save || !defaults || !discard || !version || controls.length !== fields.length) {
    form.addEventListener("submit", event => event.preventDefault());
    if (save) save.disabled = true;
    if (status) status.textContent = "配置表单不可用，请重新加载。";
    reloadButton?.addEventListener("click", reload);
    return;
  }
  let current = data, saving = false;
  const read = (): TimeoutPolicy => Object.fromEntries(controls.map(({key,input}) => [key,input.valueAsNumber])) as TimeoutPolicy;
  const set = (p: TimeoutPolicy) => controls.forEach(({key,input}) => {input.value = String(p[key]);});
  const changedCount = (p: TimeoutPolicy) => fields.filter(([key]) => p[key] !== current.config[key]).length;
  const text = (selector: string, value: string) => {
    const node = form.querySelector<HTMLElement>(selector);
    if (node) node.textContent = value;
  };
  const preview = (p: TimeoutPolicy, valid: boolean) => {
    const taskReserve = p.rcaTaskSeconds-p.rcaModelSeconds-p.slotWaitSeconds;
    const leaseReserve = p.rcaLeaseSeconds-p.rcaTaskSeconds;
    const check = form.querySelector<HTMLElement>("[data-timeout-check]");
    if (check) {
      check.textContent = valid ? "校验通过" : "待修正";
      check.classList.toggle("good",valid);
      check.classList.toggle("bad",!valid);
    }
    const seconds = (n: number) => valid ? `${n} 秒` : "—";
    text("[data-timeout-task]",valid ? String(p.rcaTaskSeconds) : "—");
    text("[data-timeout-lease]",valid ? String(p.rcaLeaseSeconds) : "—");
    text("[data-timeout-model]",seconds(p.rcaModelSeconds));
    text("[data-timeout-wait]",seconds(p.slotWaitSeconds));
    text("[data-timeout-reserve]",seconds(taskReserve));
    text("[data-timeout-lease-reserve]",seconds(leaseReserve));
    for (const [key,value] of [["model",p.rcaModelSeconds],["wait",p.slotWaitSeconds],["reserve",taskReserve]] as const) {
      const segment = form.querySelector<HTMLElement>(`[data-timeout-meter="${key}"]`);
      if (segment) segment.style.width = valid ? `${value/p.rcaTaskSeconds*100}%` : "0%";
    }
    budget.textContent = valid ? "" : "请修正标记的参数后重新计算预算。";
    budget.hidden = valid;
    budget.dataset.state = valid ? "success" : "error";
  };
  const update = (message = "", result?: "error" | "success" | "draft") => {
    const p = read(), issues = timeoutPolicyIssues(p), error = Object.values(issues)[0];
    const changed = changedCount(p);
    for (const {key,input} of controls) {
      const issue = issues[key];
      input.setAttribute("aria-invalid", String(!!issue));
      const node = form.querySelector<HTMLElement>(`[data-timeout-field-error="${key}"]`);
      if (node) { node.textContent = issue ?? ""; node.hidden = !issue; }
      text(`[data-timeout-field-default="${key}"]`,String(current.defaults[key]));
    }
    save.disabled = saving || !!error || changed === 0;
    defaults.disabled = saving || fields.every(([key]) => p[key] === current.defaults[key]);
    discard.disabled = saving || changed === 0;
    if (reloadButton) reloadButton.disabled = saving;
    form.setAttribute("aria-busy",String(saving));
    preview(p,!error);
    status.dataset.state = saving ? "saving" : error ? "error" : result ?? (changed ? "draft" : "success");
    status.textContent = error ? `请修正参数：${error}` : message || (changed ? `${changed} 项未保存的修改` : "当前策略已生效。");
  };
  reloadButton?.addEventListener("click",()=>{
    if (!changedCount(read()) || window.confirm("重新加载会丢弃未保存的修改，是否继续？")) reload();
  });
  form.addEventListener("input",()=>update());
  defaults.addEventListener("click",()=>{
    set(current.defaults);
    if (changedCount(read())) update("已填入默认值，保存后生效。","draft");
    else update("已恢复当前生效的默认策略，无需保存。","success");
  });
  discard.addEventListener("click",()=>{set(current.config); update("已放弃本地修改，恢复最近读取的配置。","success");});
  form.addEventListener("submit",async event=>{
    event.preventDefault();
    const p = read();
    if (saving || validateTimeoutPolicy(p) || !changedCount(p)) return;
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
      if (form.isConnected) update(errorMessage || "保存成功，新任务按此策略执行。",errorMessage ? "error" : "success");
    }
  });
  update();
}
