import assert from "node:assert/strict";
import test from "node:test";
import { isTimeoutPolicyResponse, timeoutPolicyMarkup, validateTimeoutPolicy, type TimeoutPolicy } from "../src/views/ai/timeout-policy.ts";

const defaults: TimeoutPolicy = {syncSeconds:45,rcaModelSeconds:120,rcaTaskSeconds:150,rcaLeaseSeconds:180,slotWaitSeconds:10,concurrency:4};

test("调查策略默认值、参数联动和整数边界", () => {
  assert.equal(validateTimeoutPolicy(defaults),"");
  assert.equal(validateTimeoutPolicy({...defaults,slotWaitSeconds:0}),"");
  assert.match(validateTimeoutPolicy({...defaults,rcaTaskSeconds:149}),/整体任务/);
  assert.match(validateTimeoutPolicy({...defaults,rcaLeaseSeconds:179}),/任务租约/);
  assert.match(validateTimeoutPolicy({...defaults,syncSeconds:121}),/同步模型请求/);
  assert.match(validateTimeoutPolicy({...defaults,concurrency:1.5}),/并发上限/);
  assert.match(validateTimeoutPolicy({...defaults,slotWaitSeconds:NaN}),/并发等待/);
});

test("调查策略表单显示有效版本、默认值、六个数值输入及生效按钮；读取失败不提交空值",()=>{
  const result={version:2,config:{...defaults,syncSeconds:90},defaults};
  assert.equal(isTimeoutPolicyResponse(result),true);
  assert.equal(isTimeoutPolicyResponse({status:"configured"}),false);
  const html=timeoutPolicyMarkup(result);
  assert.match(html,/版本 v2/);
  assert.match(html,/name="syncSeconds" value="90"/);
  assert.match(html,/默认 45秒/);
  assert.equal((html.match(/type="number"/g)||[]).length,6);
  assert.match(html,/恢复默认值/);
  assert.match(html,/保存并生效/);
  assert.match(html,/执行中的任务保留原时限和租约/);
  assert.doesNotMatch(timeoutPolicyMarkup(),/data-timeout-form/);
});
