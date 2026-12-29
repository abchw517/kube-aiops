import {fresh as withinWindow} from "./rca-actions.ts";
import {decisionView} from "./incident-decision.ts";
import { releasePanel } from "./release-check.ts";
import type { EvidenceExtension, RCAComparison, RCAReceipt, RCATask, RCAWorkflowInput } from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";

export function integrationSlots(slots: EvidenceExtension[] = []): string {
  const extensions = slots;
  if (!extensions.length) return "";
  return `<details class="incident-actions" data-rca-extensions><summary>扩展证据 · ${slots.filter(slot => slot.state === "configured").length} 类已配置 · ${slots.filter(slot => slot.state === "reserved").length} 类待接入</summary>
    <p>仅对有采集权限的手动调查读取扩展线索。实际采集结果见任务记录，不计入支持度。</p>
    ${extensions.map(({name, provider, purpose, state}) => `<div class="incident-evidence-row">
      <strong>${h(name)}</strong> · ${h(provider)}<p>${h(purpose)} · ${state === "configured" ? "已配置" : "待接入"}</p></div>`).join("")}</details>`;
}

const outcomes = { verified: "人工验证通过", unknown: "待验证", failed: "验证失败", rolled_back: "已回退" };
const decisions = { confirm: "已确认", return: "已退回补证", inconclusive: "未确认根因" };

function reviewForm(x: RCAComparison, job: RCATask, inBoard: boolean,confirm=true): string {
  const now = Date.now();
  const fresh = !confirm ? [] : x.candidates.filter(c => [...c.support,...c.against].every(id => {
    const e=job.evidence.find(e=>e.id===id);
    return !!e && e.state!=="resolved" && withinWindow(e.observedAt,now);
  }));
  const options = fresh.map((c) => `<option value="${h(c.id)}">${h(c.id)} · ${h(c.title)}</option>`).join("");
  return `<form data-rca-review>
    ${fresh.length<x.candidates.length?"<p>已移除证据过期或不可用的采纳选项，请补采后重新分析。</p>":""}
    ${inBoard ? `<fieldset class="wf-choices"><legend>评审决定</legend>
      ${options ? '<label><input type="radio" name="decision" value="confirm" checked>确认候选</label>' : ""}
      <label><input type="radio" name="decision" value="return" ${options ? "" : "checked"}>退回补证</label>
      <label><input type="radio" name="decision" value="inconclusive">无结论</label>
    </fieldset>
    ${options ? `<label data-confirm-only>采纳方案<select name="candidateId" ${x.candidates.length===1?"hidden":""}>${options}</select>${x.candidates.length===1 ? `<strong>${h(fresh[0]?.title)}</strong>` : ""}</label>` : ""}` : `<div class="incident-form-grid">
      <label>评审决定<select name="decision">
        ${options ? '<option value="confirm">确认候选</option>' : ""}
        <option value="return">退回补证</option><option value="inconclusive">无结论</option></select></label>
      ${options ? `<label data-confirm-only>采纳方案<select name="candidateId">${options}</select></label>` : ""}
    </div>`}
    ${options ? '<label data-confirm-only>修订判断（选填）<textarea name="judgment" rows="2" maxlength="530" placeholder="留空使用候选标题"></textarea></label>' : ""}
    <label>评审依据<textarea required name="reason" rows="3" maxlength="530" placeholder="说明采纳理由、反证或待补充的证据"></textarea></label>
    <p data-form-status role="status">提交仅保存评审，不执行生产变更。</p>
    <button class="button primary" type="submit">提交评审</button></form>`;
}

function receiptForm(previous?: RCAReceipt, host = false): string {
  const field = (name: "ticket"|"before"|"after"|"actual"|"rollback", label: string) =>
    `<label>${label}<input required maxlength="${name === "ticket" ? 50 : 530}" name="${name}" value="${h(previous?.[name])}"></label>`;
  return `<form data-rca-receipt>
    <div class="incident-form-grid">${field("ticket","变更单号")}
      <label>开始时间（本地）<input required name="startedAt" type="datetime-local"></label>
      <label>结束时间（本地）<input required name="endedAt" type="datetime-local"></label>
    </div>
    ${field("actual","实际步骤与偏差")}
    ${host ? "<p>核对原触发器恢复状态，填写相同监控项、相同单位的处置前后读数。</p>" : releasePanel()}
    <div class="incident-form-grid">${field("before","处置前指标")}${field("after","处置后指标")}</div>
    ${field("rollback","回退情况")}
    <label>验证结果<select name="outcome">${(["unknown","verified","failed","rolled_back"] as const).map((k) =>
      `<option value="${k}">${outcomes[k]}</option>`).join("")}</select></label>
    <p data-form-status role="status">请按验证标准如实回填。事件恢复和关闭仍需在故障详情中操作。</p>
    <button class="button primary" type="submit">保存处置记录</button>
  </form>`;
}

export function comparisonMarkup(x: RCAComparison, job: RCATask, caps: Record<string,boolean>, link: (id: string)=>string, embedded: boolean, stale: boolean, inBoard = false): string {
  const { review, receipt } = x;
  const refs = (ids: string[]) => ids.map(id => {
    const e = job.evidence.find(item => item.id === id);
    return e ? `<a ${embedded ? 'class="ref" data-embedded-rca-link' : ""} href="${h(link(id))}">${h(e.source)} · ${h(e.summary || e.kind)}</a>` : "引用不可用";
  }).join("、") || "暂无";
  const cards = x.candidates.map((c, i) => {
    const s = c.score;
    return `<details class="incident-actions" ${(review ? review.candidateId === c.id : !i) ? "open" : ""}>
      <summary>${h(c.id)} · ${h(c.title)}　支持度 ${s.total} / 80${review?.candidateId === c.id ? " · 已采纳" : ""}</summary>
      <p>机制 ${s.mechanism} ＋ 独立佐证 ${s.independent} ＋ 时序 ${s.timing} ＋ 资源 ${s.resource} − 反证 ${s.penalty}</p>
      <dl class="rca-conclusion"><dt>支持证据</dt><dd>${refs(c.support)}</dd><dt>反证</dt><dd>${refs(c.against)}</dd>
      <dt>建议步骤</dt><dd>${h(c.steps)}</dd><dt>验证标准</dt><dd>${h(c.verify)}</dd>
      <dt>风险与停止条件</dt><dd>${h(c.risk)}</dd><dt>回退办法</dt><dd>${h(c.rollback)}</dd></dl>
    </details>`;
  }).join("");
  const needReceipt = review?.decision === "confirm" && (!receipt || receipt.outcome === "unknown");
  return `<section class="rca-review" data-comparison>
    ${x.decision && (embedded || stale) ? decisionView(x.decision,job.evidence,link,embedded) : ""}
    ${inBoard ? "" : `    <h3>候选根因 · ${x.candidates.length} 项</h3>
    <p>${h(x.rule)} · 按本次证据快照排序。支持度不代表发生概率。当前仅采用间接机制依据，最高 80 分。${x.rejected ? `已排除 ${x.rejected} 项不合格候选。` : ""}</p>
    ${cards || "<p>当前证据不足。请补采同一资源的现场证据，再发起分析。</p>"}
`}
    <h3>人工评审与处置</h3>
    ${review ? `<p>${decisions[review.decision]} · ${h(review.actor)} · ${formatTimestamp(review.at)}</p><p>${h(review.reason)}</p>` : ""}
    ${receipt ? `<p>${outcomes[receipt.outcome]} · ${h(receipt.ticket)} · ${h(job.revisions[0]?.actor)}</p>
      <p>${formatTimestamp(receipt.startedAt)} 至 ${formatTimestamp(receipt.endedAt)}</p>
      <p>${h(receipt.actual)}</p><p>指标变化　${h(receipt.before)} → ${h(receipt.after)}</p><p>回退情况　${h(receipt.rollback)}</p>` : ""}
    ${stale ? "<p>历史版本、已变更或已关闭事件的记录只读。</p>" :
      !review ? (caps.review ? reviewForm(x,job,inBoard,caps.confirm!==false) : "<p>当前账号仅可查看候选。</p>") :
      needReceipt ? (caps.record ? receiptForm(receipt,job.evidence.some(e=>e.source==="zabbix")) : "<p>回填需要评审和故障更新权限。</p>") :
      receipt?.outcome === "verified" && job.evidence.some(e=>e.source==="zabbix") ? "<p>已保存主机复盘，后续同主机同标题告警可召回验证。</p>" :
      receipt?.outcome === "verified" ? "<p>可在完整 RCA 页面通过相关知识创建复盘草稿。</p>" :
      "<p>请补充证据后重新发起调查。该版本不能生成已验证处置草稿。</p>"}
  </section>`;
}

export function workflowInput(data: FormData, record: boolean): RCAWorkflowInput {
  const value = (k: string) => String(data.get(k) ?? "").trim();
  if (!record) {
    const decision = value("decision");
    if (!value("reason")) throw new Error("请填写评审依据。");
    if (decision === "confirm" && value("candidateId")) {
      return {decision, reason:value("reason"), candidateId:value("candidateId"), judgment:value("judgment")};
    }
    if (decision === "return" || decision === "inconclusive") return {decision, reason:value("reason")};
    throw new Error("请选择候选方案。");
  }
  const start = Date.parse(value("startedAt")), end = Date.parse(value("endedAt"));
  if (!(start < end && end <= Date.now())) throw new Error("请核对起止时间，结束时间不能晚于当前时间。");
  const outcome = value("outcome");
  if (outcome !== "verified" && outcome !== "unknown" && outcome !== "failed" && outcome !== "rolled_back") throw new Error("请选择验证结果。");
  return {decision:"record", receipt:{ticket:value("ticket"), actual:value("actual"), before:value("before"), after:value("after"),
    rollback:value("rollback"), startedAt:new Date(start).toISOString(), endedAt:new Date(end).toISOString(), outcome}};
}
