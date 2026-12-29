import { createOverviewClient } from "../../api/client.ts";
import { bindPagination, renderPagination } from "../../components/pagination.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { incidentPrefix } from "./incident-filters.ts";
import { incidentError } from "./incident-list.ts";
import { bindHealthInvestigation } from "./health-investigation.ts";
import { recentSources, recordDate, recordStatus, recordTags, recordTarget, type RecentRecord } from "./recent-records.ts";

export const alertsPath = "#/diagnostics/alerts";

function reference(row: RecentRecord) {
  const source = row.source;
  if (source === "zabbix") {
    const p = row.problem;
    if (!p?.sourceId || p.recovered || !p.startedAt || !p.hosts.length) return;
    return {source, sourceId:p.sourceId, id:p.id, occurrence:p.startedAt} as const;
  }
  if (source !== "alertmanager" && source !== "webhook") return;
  const sourceId = row.alert?.sourceId ?? row.webhook?.sourceId;
  if (!sourceId || !row.observed || (row.alert ? row.alert.state !== "active" : row.webhook?.state !== "firing")) return;
  return { source, sourceId, id: row.id, occurrence: row.observed } as const;
}

export function startAction(row: RecentRecord, index: number, enabled: boolean): string {
  if (!enabled) return "";
  if (row.problem?.recovered) return "<small>已恢复 · 仅查看</small>";
  if (!reference(row)) return row.problem ? "<small>请核对主机归属</small>" : "";
  const ns = row.alert?.namespace ?? row.webhook?.scope.namespace;
  if (!row.problem && (!row.cluster || !ns || !(row.alert?.scope.businessId ?? row.webhook?.scope.businessId))) return '<small>待绑定业务、集群和命名空间</small>';
  return `<button class="button primary" type="button" title="根据此告警建立或复用事件并发起分析" data-alert-investigate="${index}">一键分析</button>`;
}

export function bindStart(root: HTMLElement, rows: RecentRecord[], signal: AbortSignal) {
  let pending = false;
  root.addEventListener("click", async event => {
    const button = event.target instanceof Element && event.target.closest<HTMLButtonElement>("[data-alert-investigate]");
    if (!button || button.disabled || pending) return;
    const row = rows[Number(button.dataset.alertInvestigate)];
    const body = row && reference(row);
    if (!body) return;
    const feedback = root.querySelector<HTMLElement>("[data-alert-feedback]");
    pending = true;
    if (feedback) feedback.hidden = true;
    root.setAttribute("aria-busy","true");
    button.disabled = true;
    button.textContent = "正在建单…";
    try {
      const result = await createOverviewClient(AbortSignal.any([signal, AbortSignal.timeout(15000)])).startInvestigation({
        body, "Idempotency-Key": Array.from(crypto.getRandomValues(new Uint8Array(16)), b=>b.toString(16).padStart(2,"0")).join(""),
      });
      if (!signal.aborted && root.isConnected) window.location.hash = `${alertsPath}?investigation=${encodeURIComponent(result.investigationId)}`;
    } catch (error) {
      if (feedback && !signal.aborted) {
        feedback.hidden = false;
        feedback.textContent = incidentError(error);
        feedback.focus();
      }
    } finally {
      pending = false;
      root.removeAttribute("aria-busy");
      button.disabled = false;
      button.textContent = "一键分析";
    }
  }, { signal });
}

const reasons: Record<string,string> = {
  needs_evidence: "请进入事件 RCA 补采现场证据。Zabbix 需要触发器关联的近 30 分钟数值指标。",
  unavailable: "证据采集失败，请在事件 RCA 中重试采集。",
  access_changed: "告警已失效、范围或权限已变化。请重新核对。",
  event_changed: "事件版本已变化，请查看最新记录。",
  model_unavailable: "当前范围的 Holmes 多候选分析不可用，已保留采集结果。",
};

export function investigationProgress(id: string) {
  return {html: `<section class="panel incident-header"><h2>告警调查</h2><p>任务 ${h(id)}</p>
    <p role="status" data-progress>正在确认调查进度…</p>
    <div class="diagnostic-toolbar"><a href="${alertsPath}">返回告警中心</a>
    <a class="button" data-progress-link hidden>查看事件 RCA</a><button class="button secondary" data-progress-retry hidden>刷新进度</button></div></section>`,
    bind(root: HTMLElement, signal: AbortSignal) {
      const text = root.querySelector<HTMLElement>("[data-progress]");
      const link = root.querySelector<HTMLAnchorElement>("[data-progress-link]");
      const retry = root.querySelector<HTMLButtonElement>("[data-progress-retry]");
      if (!text || !link || !retry) return;
      const update = async (attempt: number) => {
        retry.hidden = true;
        try {
          const result = await createOverviewClient(AbortSignal.any([signal, AbortSignal.timeout(10000)])).getInvestigation({id});
          if (signal.aborted || !text.isConnected) return;
          link.href = `${incidentPrefix}${encodeURIComponent(result.incidentId)}/rca`;
          link.hidden = false;
          if (result.runId) {
            window.location.replace(`${link.href}?run=${encodeURIComponent(result.runId)}`);
            return;
          }
          const reason = reasons[result.state];
          if (reason || attempt >= 40) {
            text.textContent = reason ?? "任务仍在排队，可稍后通过本页链接继续查看。";
            retry.hidden = false;
            return;
          }
          text.textContent = result.state === "pending" ? "故障已登记，等待取证。" : "正在采集证据，关闭本页后任务仍会继续。";
          const timer = window.setTimeout(()=>void update(attempt+1), 1500);
          signal.addEventListener("abort",()=>clearTimeout(timer),{once:true});
        } catch(error) {
          if (!signal.aborted) { text.textContent=incidentError(error); retry.hidden=false; }
        }
      };
      retry.onclick = ()=>void update(0);
      void update(0);
    }};
}

export function alertCenter(rows: RecentRecord[], notice: string, enabled: boolean, available: boolean, selected = false) {
  const html = `<div class="incident-overview alert-center">${notice}
    <section class="panel incident-header"><div class="diagnostic-toolbar"><h2>告警筛选</h2>${selected ? `<a href="${alertsPath}">查看全部告警</a>` : ""}<a href="#/diagnostics/rca">事件 RCA</a></div>
    <p>${enabled?"一键分析会创建或复用故障、采集证据并启动 Holmes 调查。仅执行只读排查。":"当前为查询模式，发起调查需故障创建、采集、证据与 RCA 权限。"} Zabbix 按环境、业务和主机取证。AI 调查可单独解读告警，不创建事件。</p>
    <div class="incident-filter-actions"><input data-alert-filter aria-label="搜索告警" placeholder="搜索告警、对象、集群或命名空间">
    <select data-alert-source aria-label="告警来源"><option value="">全部来源</option>${["alertmanager","webhook","zabbix"].map(k=>`<option value="${k}">${recentSources[k as keyof typeof recentSources]}</option>`).join("")}</select>
    <select data-alert-severity aria-label="告警级别"><option value="">全部级别</option><option value="critical">严重</option><option value="warning">警告</option><option value="info">信息</option></select></div>
    <p role="status" tabindex="-1" data-alert-feedback></p></section><section class="panel table-panel" data-alert-list></section></div>`;
  return {html,bind(root:HTMLElement,signal:AbortSignal) {
    const list=root.querySelector<HTMLElement>("[data-alert-list]");
    if(!list)return;
    let page=1, size=10;
    const draw=()=>{
      const value=(name:string)=>root.querySelector<HTMLInputElement>(`[data-alert-${name}]`)?.value.trim().toLowerCase()??"";
      const q=value("filter"),source=value("source"),severity=value("severity");
      const items=rows.map((row,i)=>({row,i})).filter(({row})=>(!source||source===row.source)&&(!severity||row.severity===severity)&&
        [row.id,row.problem?.eventId,row.title,row.cluster,row.alert?.namespace,row.webhook?.scope.namespace,recordTarget(row)].join(" ").toLowerCase().includes(q));
      page=Math.min(page,Math.max(1,Math.ceil(items.length/size)));
      list.innerHTML = `<div class="table-wrap"><table><thead><tr><th>告警与对象</th><th>来源</th><th>级别与状态</th><th>首次发现</th><th>操作</th></tr></thead>
      <tbody>${items.slice((page-1)*size,page*size).map(({row,i})=>`<tr><td><button type="button" class="alert-title" data-recent-record="${i}">${h(row.title)}</button><small>${h([recordTarget(row),row.alert?.namespace??row.webhook?.scope.namespace].filter(Boolean).join(" / "))}</small></td>
      <td>${recentSources[row.source]}</td><td class="alert-tags" aria-label="${h(recordStatus(row))}">${recordTags(row)}</td><td>${h(recordDate(row))}</td>
      <td><div class="incident-filter-actions">${startAction(row,i,enabled)}<button type="button" class="button secondary" data-recent-record="${i}" data-recent-ai>AI 调查</button></div></td></tr>`).join("")}</tbody></table></div>
      ${items.length?"":`<p class="incident-overview-empty">${available?"当前范围没有匹配的告警。":"暂无可用来源，请检查数据源与读取权限。"}</p>`}
      ${renderPagination({label:"告警分页",page,size,total:items.length,partial:true,previous:{},next:{},limit:{value:size,custom:{id:"alert-page-size",max:100,name:"limit"}}})}`;
    };
    root.querySelectorAll("[data-alert-filter],[data-alert-source],[data-alert-severity]").forEach(el=>{ el.addEventListener("input",()=>{page=1;draw()},{signal}); });
    bindPagination(list,()=>({page,size}),(nextPage,nextSize)=>{page=nextPage;size=nextSize;draw()});
    draw();
    bindHealthInvestigation(list, rows,signal,new URLSearchParams());
    bindStart(root,rows,signal);
  }};
}
