import {submission,bindReviewDraft,progressDelay,singleFlight} from "./rca-actions.ts";
import {boardView, currentHostEvidence, failures} from "./workflow-board.ts";
import {routeNav,bindRoute,evidenceTimeline} from "./decision-route.ts";
import {bindDecisionEditor} from "./decision-editor.ts";
import {bindPreview,previewButton} from "./incident-decision.ts";
import { bindReleaseCheck } from "./release-check.ts";
import { comparisonMarkup, integrationSlots, workflowInput } from "./incident-review.ts";
import { bindIncidentKnowledge, incidentKnowledgePanel } from "./incident-knowledge.ts";
import { renderCursorPagination } from "../../components/pagination.ts";
import { apiClient } from "../../api/client.ts";
import type { IncidentDetail, IncidentEvidence, RCAConclusion, RCATask } from "../../api/generated.ts";
import { escapeHtml, formatTimestamp } from "../../components/html.ts";
import { incidentRcaPath } from "../../domain/diagnostic-routes.ts";
import { incidentFilters, incidentPrefix, incidentQuery } from "./incident-filters.ts";
import { incidentError } from "./incident-list.ts";

const states: Record<RCATask["state"], string> = {
  queued: "排队中", running: "分析中", succeeded: "已完成", failed: "失败", timed_out: "超时", canceled: "已取消",
};
export function incidentSubview(id: string, tab: "" | "rca" | "topology", hash: string, additions?: Record<string, string>): string {
  const old = new URLSearchParams(hash.split("?")[1]);
  const params = new URLSearchParams();
  for (const key of ["from", "return"]) {
    const value = old.get(key);
    if (value) params.set(key, value);
  }
  for (const [key, value] of Object.entries(additions ?? {})) params.set(key, value);
  return `${incidentPrefix}${encodeURIComponent(id)}${tab ? `/${tab}` : ""}${params.size ? `?${params}` : ""}`;
}

type RcaWorkspace = { client?: typeof apiClient; embedded?: boolean };

export function rcaAvailability(detail: IncidentDetail): string {
  const caps = detail.actions.rca ?? {};
  if (!detail.actions.evidence) return "当前账号缺少此范围的证据读取权限。";
  if (caps.hostUnavailable) return "当前告警或授权已变化。请核对 Zabbix 数据源、同步时间、活动状态和调查权限。";
  if (!caps.run) {
    if (caps.runAuthorized && detail.incident.resourceId?.startsWith("zbx:")) return "请在 AI 服务中核对当前环境、业务和 Zabbix 数据源的 Holmes 范围绑定。";
    if (caps.runAuthorized === true) return "当前事件范围没有可用的 Holmes 模型。请在 AI 服务配置中核对“故障根因分析”绑定的环境、业务、集群和命名空间。";
    if (caps.runAuthorized === false) return caps.read ? "当前账号仅可查看分析记录，发起分析需要 RCA 运行权限。" : "当前账号没有此范围的 RCA 读取或运行权限。";
    return "当前无法发起分析，请核对 RCA 运行权限及故障根因分析模型绑定。";
  }
  if (detail.incident.status === "closed" || detail.incident.mergedInto) return "事件已关闭或已归并，无法发起多候选分析。";
  if (!caps.compare) return "当前服务仅提供单结论分析。请核对 API 是否已启用多候选分析。";
  if (!caps.read) return "当前账号可提交分析，查看结果需要 RCA 读取权限。";
  return "";
}

export async function loadRcaPage(id: string, hash: string, workspace: RcaWorkspace = {}) {
  const client = workspace.client ?? apiClient;
  const detail = await client.getIncident({ id });
  const caps = detail.actions.rca ?? {};
  const params = new URLSearchParams(hash.split("?")[1]);
  const after = params.get("runsFrom") || undefined;
  const preparing=params.get("prepare")==="1";
  const specified=preparing?null:params.get("run");
  const historyRequest=caps.read ? client.listRcaRuns({id,limit:20,continue:after}) : Promise.resolve({items:[] as RCATask[],pagination:{continue:undefined}});
  const [history,available,job]=await Promise.all([
    historyRequest,
    caps.run || (caps.read && !workspace.embedded) ? client.listIncidentEvidence({id,limit:25}).then(p=>p.items) : [],
    historyRequest.then(async history=>{
      const runId=specified||history.items[0]?.id;
      return !preparing && runId && caps.read ? client.getRcaRun({id,runId}):undefined;
    })
  ]);
  const next = history.pagination.continue;
  const notice = [rcaAvailability(detail),!after && job && history.items.length && history.items[0]?.id!==job.id ? "当前查看历史任务，最新任务可在调查记录中打开。" : ""].filter(Boolean).join(" ");
  const scope = detail.incident.scope;
  const back = params.get("from") === "deliveries" ? "" : incidentQuery(incidentFilters(`#?${params.get("return") ?? ""}`));
  const directory = `${incidentRcaPath}${back ? `?${back}` : ""}`;
  const host = !!detail.incident.resourceId?.startsWith("zbx:");
  const hasMetric = available.some(e=>e.kind==="metric" && currentHostEvidence(e));
  const collect = !caps.hostUnavailable && !workspace.embedded && detail.actions.correlate && (host ||
    !job && caps.run && !available.length && !["Host", "ECS", "CVM"].includes(detail.incident.resource.kind ?? ""));
  const overview = host ? `${incidentRcaPath}?origin=zabbix` : directory;
  const board=!!(!workspace.embedded && caps.read);
  const route = board ? routeNav(detail.actions.topology?incidentSubview(id,"topology",hash):"",host,overview,incidentSubview(id,"",hash)) : "";
  const html = `${board ? `${route}
  <div data-board>${boardView(detail,available,e=>incidentSubview(id,"",hash,{evidence:e}),job)}</div>
  <section class="panel incident-header" data-quality hidden></section>` : workspace.embedded ? "" : `<section class="panel incident-header">
    <div class="diagnostic-toolbar">
      <a href="${escapeHtml(overview)}">← ${host ? "Zabbix 事件列表" : "选择其他事件"}</a>
      <a data-rca-detail href="${escapeHtml(incidentSubview(id, "", hash))}">查看故障详情</a>
    </div>
    <h2>${escapeHtml(detail.incident.title)}</h2>
    ${host ? `<div class="host-investigation"><strong>${escapeHtml(detail.incident.description)} · ${escapeHtml(detail.incident.resource.name)}</strong>
      <span>首次发生 ${formatTimestamp(detail.incident.firstSeen)} · 只读调查</span></div>` : ""}
    ${detail.investigationId ? `<p>告警调查 ID · <code>${escapeHtml(detail.investigationId)}</code></p>` : ""}
    <p>${escapeHtml(detail.incident.displayKey)} · ${escapeHtml([scope.environmentId,scope.businessId,scope.clusterId,scope.namespace].filter(Boolean).join(" / "))}</p>
  </section>`}
  ${notice ? `<p class="system-notice" role="status" data-rca-notice>${escapeHtml(notice)}</p>` : ""}
  ${board ? '<div data-pane="0" class="wf-tools">' : ""}
  ${collect ? `<section class="panel incident-header" data-collect-box ${activeTask(job)?"hidden":""}><div class="diagnostic-toolbar">
    <p data-rca-collect-status role="status">${host ? hasMetric ? "已采集关联指标。补采会生成新快照，历史结论保留供对照。" : "缺少近 30 分钟的数值指标。请检查触发器关联监控项、数据时效和 item.get 读取权限。" : "多候选分析需要现场证据，请先采集。"}</p>
    <button class="button secondary" type="button" data-rca-collect>采集证据</button></div></section>` : ""}
  ${caps.run ? analysisForm(available, job, workspace.embedded, caps.compare, caps.read, host) : caps.read && !workspace.embedded ? `<section class="panel incident-header"><div data-rca-start><details><summary>只读验证 · 选择证据</summary>${available.map((e,n)=>`<label class="rca-evidence-option"><input type="checkbox" name="evidenceIds" value="${escapeHtml(e.id)}" ${n<5?"checked":""}>${escapeHtml(e.source)} · ${escapeHtml(e.summary||e.kind)}</label>`).join("")||"暂无现场证据。"}</details>${previewButton()}</div></section>` : ""}
  ${board ? '</div>' : ""}
  ${board ? '<div data-pane="4" class="wf-tools">' : ""}
  ${host && caps.read && !workspace.embedded ? `<details class="panel incident-header" data-host-cases><summary>知识召回验证 · 同主机历史复盘</summary><div role="status"></div></details>` : ""}
  ${!host && caps.read && !workspace.embedded && !job?.revisions.length ? `<details class="panel incident-header" data-before-run><summary>调查前 · 知识召回验证</summary>${incidentKnowledgePanel()}</details>`:""}
  ${caps.read && !workspace.embedded ? `<details class="panel incident-header" data-rule-panel><summary>${host?"主机决策树":"决策树编排与版本"} · ${escapeHtml(detail.incident.resource?.kind)}</summary><div data-editor></div></details>` : ""}
  ${board ? '</div>' : ""}
  <section class="panel incident-header" data-rca-task aria-live="polite" ${job ? "" : "hidden"}>${taskMarkup(job, caps, hash, detail, workspace.embedded)}</section>
  ${board ? '<div data-pane="4" class="wf-tools">' : ""}
  ${board && detail.investigationId ? `<p class="wf-id">告警调查 ID　<code>${escapeHtml(detail.investigationId)}</code></p>` : ""}
  ${integrationSlots(detail.extensions)}
  ${caps.read ? `<section class="panel incident-header" data-history><h2>运行记录</h2>
    ${history.items.length ? `<ul class="incident-timeline-list">${history.items.map((item) => `<li>
      <a ${workspace.embedded ? "data-embedded-rca-link" : ""} href="${escapeHtml(incidentSubview(id, "rca", hash, { run: item.id, ...(after ? { runsFrom: after } : {}) }))}">
        ${formatTimestamp(item.createdAt)} · ${states[item.state]}</a>
      <span> · ${escapeHtml(item.actor)}</span>
    </li>`).join("")}</ul>` : "<p>暂无分析任务。</p>"}
    ${renderCursorPagination({ label: "根因分析运行记录分页", count: history.items.length,
      first: after ? { href: incidentSubview(id, "rca", hash), attributes: { "data-embedded-rca-link": workspace.embedded } } : undefined,
      next: next ? { href: incidentSubview(id, "rca", hash, { runsFrom: next }), attributes: { "data-embedded-rca-link": workspace.embedded } } : undefined })}
  </section>` : ""}`;
  return { html: `<div data-rca-page class="${board?"decision-layout":""}">${html}${board?"</div>":""}</div>`, caps, job, detail, available };
}

function analysisForm(available: IncidentEvidence[], job?: RCATask, embedded = false, compare = false, canPreview = false, host = false): string {
  const previous = new Set(job?.evidence.map(({ id }) => id));
  const suggestions=host?available.filter(item=>currentHostEvidence(item)).slice(0,12):available.slice(0,5);
  const selected = available.some(item => previous.has(item.id)) ? previous : new Set(suggestions.map(item => item.id));
  return `<section class="panel incident-header">${embedded ? `<details data-rca-options ${job?.state === "succeeded" ? "" : "open"}><summary>人工观察与证据</summary>` : "<h2>发起分析</h2>"}
    <form data-rca-start>
      <label>人工观察<textarea name="observation" rows="2" placeholder="填写已核实的变更或现场现象（选填）" maxlength="1300">${escapeHtml(job?.observation)}</textarea></label>
      <details class="incident-actions"><summary>选择证据（最多 12 条）</summary>
        ${available.length ? available.map((item) => `<label class="rca-evidence-option"><input type="checkbox" name="evidenceIds" value="${escapeHtml(item.id)}"${selected.has(item.id) ? " checked" : ""}>
        ${escapeHtml(item.source)} · ${formatTimestamp(item.observedAt)} · ${escapeHtml(item.summary || item.kind)}</label>`).join("") :
        "<p>暂无已采集证据。请在故障详情核对证据来源。</p>"}
      </details>
      ${compare ? `<label class="rca-evidence-option"><input type="checkbox" name="compare" ${job?.compare ?? (host || job?.revisions[0]?.conclusion.comparison) ? "checked" : ""}> 比较候选根因（最多 3 项，需模型支持结构化输出）</label>` : ""}
      ${canPreview ? previewButton() : ""}
      <p data-form-status role="status"></p>
      <button class="button" type="submit">发起根因分析</button>${job && (job.state==="failed"||job.state==="timed_out")?'<button type="reset" class="button secondary">还原原参数</button>':""}
    </form>${embedded ? "</details>" : ""}
  </section>`;
}

function taskMarkup(job: RCATask | undefined, caps: Record<string, boolean>, hash: string, detail: { version: number; incident: { status: string; resourceId?: string } }, embedded = false): string {
  if (!job) return "<p>选择一项运行记录查看详情。</p>";
  const conclusion = job.revisions[0]?.conclusion;
  const status = `<h2>任务状态 · ${states[job.state]}</h2>
    <p>${formatTimestamp(job.createdAt)} · ${escapeHtml(job.actor)}${job.policyVersion ? ` · 策略版本 ${job.policyVersion}` : ""}</p>
    ${job.contextFacts?.length ? `<details open><summary>扩展线索 · 不计入支持度</summary>${job.contextFacts.map(f=>`<p>${escapeHtml(({threads:"Arthas · 线程数（仅本人）",deadlockedThreads:"Arthas · 死锁线程（仅本人）",loadedClasses:"Arthas · 已加载类（仅本人）",slowSpans:"慢调用数", impactedDependencies:"受影响依赖数", waitingConnections:"等待连接数",consumerLag:"消费积压",blockedClients:"阻塞客户端数",recentReleases:"近期发布次数"} as Record<string,string>)[f.metric] ?? f.metric)} · ${f.state==="observed" && f.observedAt ? `${Number(f.value)} · ${formatTimestamp(f.observedAt)}` : "本次未获取有效数据"}</p>`).join("")}</details>` : ""}
    ${job.errorCode ? `<p role="alert">${failures[job.errorCode] ?? "分析未完成，请核对模型和权限配置。"}</p>` : ""}
    ${job.observation ? `<p class="incident-description">人工观察 · ${escapeHtml(job.observation)}</p>` : ""}
    ${caps.cancel && active(job) ? '<button type="button" data-rca-cancel class="button secondary">取消任务</button><p role="status" data-rca-cancel-status></p>' : ""}`;
  const full = !embedded && caps.read;
  const meta = full ? `<section data-pane="${active(job)?3:4}" class="panel wf-card">${status}${evidenceTimeline(job,evidence=>incidentSubview(job.incidentId,"",hash,{evidence}))}</section>` : status;
  if (!conclusion) return meta;
  const comparison = conclusion.comparison;
  const stale = detail.incident.status === "closed" || detail.version !== comparison?.incidentVersion;
  return `${meta}${full ? '<div data-pane="1" class="panel wf-card">' : ""}${full && comparison ? `<details class="wf-original"><summary>查看原始结论与引用</summary>${conclusionMarkup(conclusion, job, hash)}</details>` : `${embedded ? "" : "<h3>当前结论</h3>"}${conclusionMarkup(conclusion, job, hash, embedded)}`}
    ${comparison ? comparisonMarkup(comparison, job, caps, evidence => incidentSubview(job.incidentId, "", hash, {evidence}), embedded, stale, !!full) : caps.save ? editConclusion(conclusion) : ""}
    ${!embedded && caps.run && caps.chat ? `<section class="panel"><h3>追问事件结论</h3><p>基于已保存的结论与本次证据。对话仅在当前页面保留。</p><div data-answers aria-live="polite"></div><form data-ask-rca><label>问题<textarea name="question" maxlength="1200" required></textarea></label><button class="button primary">发送追问</button><p role="status"></p></form></section>` : ""}
    ${full ? '</div><div data-pane="4" class="wf-tools">' : ""}
    ${embedded || detail.incident.resourceId?.startsWith("zbx:") ? "" : incidentKnowledgePanel()}
    ${job.revisions.length > 1 ? `<h3>历史版本</h3>${job.revisions.slice(1).map((item) =>
      `<details class="incident-actions"><summary>版本 ${item.version} · ${escapeHtml(item.actor)} · ${formatTimestamp(item.at)}</summary>
        ${conclusionMarkup(item.conclusion, job, hash, embedded)}
        ${item.conclusion.comparison ? comparisonMarkup(item.conclusion.comparison, {...job, revisions:[item]}, {}, evidence => incidentSubview(job.incidentId,"",hash,{evidence}), embedded, true) : ""}</details>`).join("")}` : ""}${full ? "</div>" : ""}`;
}

function conclusionMarkup(value: RCAConclusion, job: RCATask, hash: string, embedded = false): string {
  const status = value.comparison && !value.comparison.review && value.comparison.candidates.length ? "待人工评审" : { supported: "有证据支持", insufficient: "证据不足", conflicting: "证据冲突" }[value.state];
  const refs = value.references.length ? `<ul>${value.references.map((id) => {
    const ref = job.evidence.find((item) => item.id === id);
    if (!ref) return "";
    const href = incidentSubview(job.incidentId, "", hash, { evidence: id });
    return `<li><a ${embedded ? 'class="ref" data-embedded-rca-link' : ""} href="${escapeHtml(href)}">${escapeHtml(ref.source)} · ${escapeHtml(ref.summary || ref.kind)}</a></li>`;
  }).join("")}</ul>` : "";
  return embedded ? `<div class="result">
    <section class="card"><div class="row between"><h3>当前判断</h3><span class="pill">${status ?? ""}</span></div><p>${escapeHtml(value.judgment)}</p></section>
    <section class="card"><h3>证据引用</h3>${refs || "<p>没有可定位的证据引用。</p>"}</section>
    <section class="card"><h3>待验证</h3><p>${escapeHtml(value.gaps)}</p></section>
    <section class="card"><h3>下一步</h3><p>${escapeHtml(value.next)}</p></section></div>` : `
    <dl class="rca-conclusion"><dt>判断</dt><dd>${status ?? ""} · ${escapeHtml(value.judgment)}</dd>
      <dt>待验证项</dt><dd>${escapeHtml(value.gaps)}</dd>
      <dt>只读验证建议</dt><dd>${escapeHtml(value.next)}</dd></dl>${refs}`;

}

function editConclusion(value: RCAConclusion): string {
  return `<details class="incident-actions"><summary>人工修订结论</summary>
    <form data-rca-save>
      <label>判断<textarea name="judgment" required maxlength="530">${escapeHtml(value.judgment)}</textarea></label>
      <label>待验证项<textarea name="gaps" required maxlength="530">${escapeHtml(value.gaps)}</textarea></label>
      <label>只读验证建议<textarea name="next" required maxlength="530">${escapeHtml(value.next)}</textarea></label>
      <p data-form-status role="status"></p><button type="submit" class="button">保存新版本</button>
    </form></details>`;
}

const active = (job: RCATask) => job.state === "queued" || job.state === "running";

export function bindRcaPage(root: HTMLElement, id: string, hash: string, page: Awaited<ReturnType<typeof loadRcaPage>>, workspace: RcaWorkspace = {}): void {
  const client = workspace.client ?? apiClient;
  const tree=singleFlight(()=>client.getDecisionTree({id}));
  const region = root.querySelector<HTMLElement>("[data-rca-task]");
  if (!region) return;
  const cases=root.querySelector<HTMLDetailsElement>("[data-host-cases]");
  if(cases) cases.ontoggle=async()=>{
    const result=cases.querySelector<HTMLElement>("[role=status]");
    if(!cases.open || !result) return;
    result.textContent="正在核对同一来源、主机和告警标题的验证记录…";
    try {
      const {hostCases=[]}=await tree.get();
      result.innerHTML=`<p>仅展示同环境、同业务、同数据源、同一组主机且标题相同的已验证复盘，最多 3 条。历史记录不计入本次证据。</p>${hostCases.map(x=>`<article><a href="${escapeHtml(incidentSubview(x.incidentId,"rca",hash,{run:x.runId}))}">打开历史 RCA</a><p class="incident-description">${escapeHtml(x.summary)}</p></article>`).join("")||"暂无匹配的已验证复盘。"}`;
    } catch(error){ result.textContent=incidentError(error); }
  };
  const before=root.querySelector<HTMLDetailsElement>("[data-before-run]");
  if(before)before.ontoggle=()=>{
    if(before.open){before.ontoggle=null;bindIncidentKnowledge(before,id,"");}
  };
  const refreshQuality=bindRoute(root,id,client,tree.get);
  bindDecisionEditor(root,id,client,page.available,evidence=>incidentSubview(id,"",hash,{evidence}),tree);
  bindPreview(root,id,client,page.available,evidence=>incidentSubview(id,"",hash,{evidence}),!!workspace.embedded);
  let job = page.job;
  const render = (value: RCATask) => {
    if (!region.isConnected) return;
    job = value;tree.invalidate();
    if(value.revisions.length)before?.remove();
    const board=root.querySelector<HTMLElement>("[data-board]");
    if(board)board.innerHTML=boardView(page.detail,page.available,e=>incidentSubview(id,"",hash,{evidence:e}),value);
    region.hidden = false;
    region.innerHTML = taskMarkup(value, page.caps, hash, page.detail, workspace.embedded);
    if (workspace.embedded && value.state === "succeeded") root.querySelector("[data-rca-options]")?.removeAttribute("open");
    refreshQuality?.();
    bindTaskActions(value);
    if(board && page.detail.actions.correlate && page.detail.incident.resourceId?.startsWith("zbx:") && !activeTask(value)) {
      root.querySelector<HTMLElement>("[data-collect-box]")?.removeAttribute("hidden");
    }
  };
  const progressFeedback = root.querySelector<HTMLElement>("[data-wf-feedback]") ?? document.createElement("div");
  if (!progressFeedback.parentNode) {
    progressFeedback.setAttribute("role", "status");
    region.before(progressFeedback);
  }
  const poll = (value: RCATask,attempt=0,delay=1500) => {
    if (!active(value) || !page.caps.read) return;
    window.setTimeout(async () => {
      if (!region.isConnected || value.id !== job?.id || value.version !== job.version) return;
      try {
        const next = await client.getRcaRun({ id, runId: value.id });
        if (job?.id !== value.id || job.version !== value.version || !region.isConnected) return;
        progressFeedback.textContent="";
        if (next.version !== value.version) render(next);
        poll(next);
      } catch (error) {
        if (region.isConnected && job?.id === value.id && job.version === value.version) {
          progressFeedback.textContent = incidentError(error);
          const backoff=progressDelay(attempt,error);
          if(backoff){
            progressFeedback.append(" 进度读取暂时中断，正在自动重连…");
            poll(value,attempt+1,backoff);
          }else if(progressDelay(0,error)){
            const retry=document.createElement("button");
            retry.className="button secondary";
            retry.textContent="重新获取进度";
            retry.onclick=()=>{ progressFeedback.textContent="正在刷新…";poll(value); };
            progressFeedback.append(retry);
          }
        }
      }
    }, delay);
  };
  function bindTaskActions(value: RCATask): void {
    const revision=value.revisions[0]?.version;
    if(region && revision && !workspace.embedded){
      bindIncidentKnowledge(region,id,value.id,revision);
      const form=region.querySelector<HTMLFormElement>("[data-ask-rca]");
      const history:string[]=[];
      form?.addEventListener("submit", async event=>{
        event.preventDefault();
        const field=form.querySelector("textarea"),button=form.querySelector("button"),status=form.querySelector("[role=status]");
        const output=region.querySelector("[data-answers]");
        if(!field||!button||button.disabled||!status||!output||!field.value.trim())return;
        const question=field.value.trim();
        button.disabled=true;
        status.textContent="正在核对证据…";
        try{
          const answer=await client.askRcaQuestion({id,runId:value.id,body:{version:revision,question,history:history.slice(-8)}});
          if(!form.isConnected)return;
          const text=[answer.judgment,answer.gaps,answer.next,answer.references.join("、")].filter(Boolean).join("\n");
          const record=document.createElement("pre");
          record.className="pre";record.textContent=`${question}\n${text}`;
          output.append(record);history.push(question,text.slice(0,1000));field.value="";status.textContent="";
        }catch{status.textContent="追问失败，问题已保留。请核对模型绑定、当前权限及结论版本。";}
        finally{button.disabled=false;}
      });
    }
    const workflow = region?.querySelector<HTMLFormElement>("[data-rca-review], [data-rca-receipt]");
    if (workflow?.hasAttribute("data-rca-receipt")) bindReleaseCheck(workflow);
    const choice = workflow?.querySelector<HTMLSelectElement>("select[name=candidateId]");
    if(workflow && choice)bindReviewDraft(workflow,choice);
    const highlight = () => {
      choice?.setCustomValidity("");
      const selected = Array.from(root.querySelectorAll<HTMLButtonElement>("[data-choice]")).find(el=>el.dataset.choice===choice?.value);
      if (selected?.getAttribute("aria-pressed")==="false") selected.click();
    };
    choice?.addEventListener("change", highlight);
    if (choice) highlight();
    workflow?.addEventListener("change", event => {
      const decision=event.target;
      if (!(decision instanceof HTMLInputElement || decision instanceof HTMLSelectElement) || decision.name!=="decision") return;
      for (const label of workflow.querySelectorAll<HTMLElement>("[data-confirm-only]")) {
        label.toggleAttribute("hidden", decision.value !== "confirm");
      }
    });
    workflow?.addEventListener("submit", async event => {
      event.preventDefault();
      await submit(workflow, async data => {
        if(data.get("decision")==="confirm" && choice && choice.value!==root.querySelector<HTMLElement>('[data-candidate][aria-pressed=true]')?.dataset.choice && root.querySelector("[data-candidate]"))throw new Error("请先核对预览和采纳方案。");
        const body = workflowInput(data, workflow.hasAttribute("data-rca-receipt"));
        const revision = await client.updateRcaWorkflow({id, runId:value.id, "If-Match": `"${value.version}"`, body});
        if (workflow.isConnected && job?.id === value.id && job.version === value.version) {
          render({...value, version:revision.version, revisions:[revision, ...value.revisions]});
        }
      });
    });
    const cancel = region?.querySelector<HTMLButtonElement>("[data-rca-cancel]");
    cancel?.addEventListener("click", async () => {
      if (cancel.disabled) return;
      cancel.disabled = true;
      try {
        await client.cancelRcaRun({ id, runId: value.id });
        const next = page.caps.read ? await client.getRcaRun({ id, runId: value.id }) : { ...value, state: "canceled" as const };
        if (region?.isConnected) render(next);
      } catch (error) {
        if (cancel.isConnected) {
          const status = region?.querySelector<HTMLElement>("[data-rca-cancel-status]");
          if (status) status.textContent = incidentError(error);
          cancel.disabled = false;
        }
      }
    });
    const edit = region?.querySelector<HTMLFormElement>("[data-rca-save]");
    edit?.addEventListener("submit", async (event) => {
      event.preventDefault();
      const conclusion = value.revisions[0]?.conclusion;
      if (!conclusion) return;
      await submit(edit, async (fields) => {
        await client.saveRcaConclusion({ id, runId: value.id, "If-Match": `"${value.version}"`,
          body: { ...conclusion, judgment: String(fields.get("judgment")), gaps: String(fields.get("gaps")), next: String(fields.get("next")) } });
        if (edit.isConnected) render(await client.getRcaRun({ id, runId: value.id }));
      });
    });
  }
  if (job) {
    bindTaskActions(job);
    poll(job);
  }
  const start = root.querySelector<HTMLFormElement>("form[data-rca-start]");
  const collect = root.querySelector<HTMLButtonElement>("[data-rca-collect]");
  const feedback = root.querySelector<HTMLElement>("[data-rca-collect-status]");
  const wrapper = root.querySelector<HTMLElement>("[data-rca-page]");
  collect?.addEventListener("click", async () => {
    if (!wrapper || !feedback || collect.disabled) return;
    const submitButton = start?.querySelector<HTMLButtonElement>('button[type="submit"]');
    if (submitButton?.disabled) return;
    collect.disabled = true;
    if (submitButton) submitButton.disabled=true;
    feedback.textContent = "正在采集证据…";
    try {
      await client.collectIncidentEvidence({ id, "If-Match": `"${page.detail.version}"` });
      const draftHash = page.detail.incident.resourceId?.startsWith("zbx:") ? incidentSubview(id,"rca",hash,{prepare:"1"}) : hash;
      const fresh = await loadRcaPage(id, draftHash, workspace);
      if (!wrapper.isConnected) return;
      const fields = start ? new FormData(start) : new FormData();
      if(draftHash!==hash)window.history.replaceState(null,"",draftHash);
      wrapper.outerHTML = fresh.html;
      const observation = root.querySelector<HTMLTextAreaElement>("[data-rca-start] [name=observation]");
      const compare = root.querySelector<HTMLInputElement>("[data-rca-start] [name=compare]");
      if (observation) observation.value = String(fields.get("observation") ?? "");
      if (compare) compare.checked = fields.has("compare");
      const status = root.querySelector<HTMLElement>("[data-rca-collect-status]");
      if (status && !fresh.detail.incident.resourceId?.startsWith("zbx:")) status.textContent = "本次未采集到证据，请核对故障详情中的来源状态。";
      root.querySelector("[data-rca-start] details")?.setAttribute("open", "");
      bindRcaPage(root, id, draftHash, fresh, workspace);
      root.querySelector<HTMLButtonElement>('[data-step="0"]')?.click();
    } catch (error) {
      feedback.textContent = incidentError(error);
    } finally {
      collect.disabled = false;
      if (submitButton) submitButton.disabled=false;
    }
  });
  const submitIntent=submission(`${id}.${page.job?.id ?? "new"}`);
  start?.addEventListener("submit", async (event) => {
    event.preventDefault();
    await submit(start, async (fields) => {
      const body = { ...(fields.has("compare") ? { compare: true } : {}), observation: String(fields.get("observation") ?? ""), evidenceIds: fields.getAll("evidenceIds").map(String) };
      if (page.detail.incident.resourceId?.startsWith("zbx:") && !page.available.some(e=>e.kind==="metric" && currentHostEvidence(e) && body.evidenceIds.includes(e.id))) throw new Error("请先补采并选择近 30 分钟的 Zabbix 数值指标。");
      if (body.compare && !body.evidenceIds.length) throw new Error("比较候选根因需要现场证据，请先采集并勾选。");
      if (body.evidenceIds.length > 12) throw new Error("最多可选择 12 条证据。");
      if (activeTask(job)) throw new Error("当前故障已有运行中的任务。");
      body.evidenceIds.sort();
      const result = await submitIntent(JSON.stringify(body), key=>client.startRcaRun({id,body,"Idempotency-Key":key}));
      if (!start.isConnected) return;
      if (page.caps.read && !workspace.embedded) window.location.hash = incidentSubview(id, "rca", hash, { run: result.id });
      else {
        render(result);
        poll(result);
      }
    });
  });
}

function activeTask(job: RCATask | undefined): boolean { return job !== undefined && active(job); }

export async function submit(form: HTMLFormElement, operation: (fields: FormData) => Promise<void>): Promise<void> {
  const status = form.querySelector<HTMLElement>("[data-form-status]");
  const button = form.querySelector<HTMLButtonElement>('button[type="submit"]');
  if (!status || !button || button.disabled) return;
  button.disabled = true;
  status.textContent = "正在提交…";
  try {
    await operation(new FormData(form));
    if (form.isConnected) status.textContent = "已提交。";
  } catch (error) {
    if (form.isConnected) status.textContent = error instanceof Error && error.constructor === Error ? error.message : incidentError(error);
  } finally {
    button.disabled = false;
  }
}
