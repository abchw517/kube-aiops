import test from "node:test";
import assert from "node:assert/strict";
import { comparisonMarkup, integrationSlots, workflowInput } from "../src/views/diagnosis/incident-review.ts";
import { checkRelease } from "../src/views/diagnosis/release-check.ts";

function fields(values: Record<string,string>) {
  const data = new FormData();
  for (const [k,v] of Object.entries(values)) data.set(k,v);
  return data;
}
const review = {decision:"confirm",candidateId:"H1",actor:"sre",at:"2026-01-01T00:00:00Z",reason:"matched"};
const candidate = {id:"H1",title:"<script>bad</script>",support:["a"],against:[],steps:"check",risk:"stop",verify:"ok",rollback:"revert",
  score:{mechanism:20,independent:0,timing:10,resource:20,penalty:0,total:50}};
const x = {rule:"snapshot-v1",candidates:[candidate],rejected:0,incidentVersion:1};
const job = {evidence:[{id:"a",source:"logs",summary:"<img>"}],revisions:[]};

test("reserved bridges are descriptive, escaped and optional", () => {
  assert.equal(integrationSlots(),"");
  const html = integrationSlots([{id:"db",name:"数据库",provider:"<svg>",purpose:"慢查询",state:"reserved"}]);
  assert.match(html,/1 类待接入/);
  assert.doesNotMatch(html,/<svg|button|href=|<input/);
});

test("candidate cards distinguish read access, stale state and insufficient data", () => {
  const html = comparisonMarkup(x,job,{},id=>"#"+id,true,false);
  assert.match(html,/data-embedded-rca-link/);
  assert.doesNotMatch(html,/<script>|<img>|data-rca-review/);
  assert.match(html,/支持度 50/);
  assert.doesNotMatch(comparisonMarkup(x,job,{review:true},String,false,true),/data-rca-review/);
  const empty = comparisonMarkup({...x,candidates:[]},job,{review:true},String,false,false);
  assert.match(empty,/当前证据不足/);
  assert.doesNotMatch(empty,/确认候选/);
});

test("only an authorized pending receipt can be updated", () => {
  for (const outcome of ["unknown","verified","failed","rolled_back"]) {
    const item = {...x,review,receipt:{outcome,startedAt:review.at,endedAt:review.at}};
    assert.equal(comparisonMarkup(item,job,{record:true},String,false,false).includes("data-rca-receipt"),outcome==="unknown");
    assert.doesNotMatch(comparisonMarkup(item,job,{},String,false,false),/data-rca-receipt/);
  }
});

test("return ignores hidden selection, reason and chronological window required", () => {
  assert.deepEqual(workflowInput(fields({decision:"return",candidateId:"H1",judgment:"old",reason:" more "}),false),{decision:"return",reason:"more"});
  assert.throws(()=>workflowInput(fields({decision:"confirm",reason:" "}),false),/依据/);
  assert.throws(()=>workflowInput(fields({startedAt:"2026-01-01",endedAt:"2025-01-01"}),true),/时间/);
});

test("manual release comparison checks sample validity before inclusive thresholds", () => {
  const f = fields({baseline:"1000",current:"1000",baselineErrors:"4",currentErrors:"14",expected:"3",ready:"3"});
  assert.match(checkRelease(f).message,/未知/);
  f.set("complete","on");
  assert.match(checkRelease(f).message,/建议暂停/);
  f.set("currentErrors","13");
  assert.match(checkRelease(f).message,/未触发/);
  f.set("ready","2");
  assert.match(checkRelease(f).message,/建议暂停/);
  for (const count of ["999","0","-1","11.3","","1e4"]) {
    f.set("current",count);
    assert.equal(checkRelease(f).before,undefined);
  }
});
