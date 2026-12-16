import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";
import type { Finding } from "../../api/generated.ts";
export async function renderArchive(cluster:string,id:string):Promise<string>{
 const back='<a href="#/diagnostics">返回诊断总览</a>';
 try{
 const response=await fetch(`/api/v1/history/diagnoses?${new URLSearchParams({cluster,id})}`,{cache:"no-store"});
 if([403,404].includes(response.status))return `<section class="panel"><h2>历史诊断</h2><p>没有可核验的归档，或当前账号无权访问。已保存的故障事件和知识正文不受影响。</p>${back}</section>`;
 if(!response.ok)throw new Error();
 const {item,history}:{item:Finding;history:{revision:number;conclusion:string}[]}=await response.json();
 return `<section class="panel">${back}<h2>历史诊断 · 只读</h2><p>${h(cluster)} / ${h(item.namespace)} / ${h(item.resource.name)} · ${h(formatTimestamp(item.createdAt))}</p><h3>${h(item.problem)}</h3><pre class="pre">${h(item.details||"原始说明未留存")}</pre>
 ${history.map(v=>`<details><summary>复核 v${h(v.revision)}</summary><pre class="pre">${h(v.conclusion)}</pre></details>`).join("")}</section>`;
 }catch{return `<section class="panel"><p>暂时无法读取归档，请检查登录状态后重试。</p>${back}</section>`;}
}
