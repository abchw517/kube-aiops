// Manual comparison only. No pipeline credentials, no deployment side effects.
const inputs = [
  ["baseline", "发布前请求量"], ["baselineErrors", "发布前 5xx 数"],
  ["current", "发布后请求量"], ["currentErrors", "发布后 5xx 数"],
  ["expected", "期望端点数"], ["ready", "就绪端点数"],
] as const;

export function releasePanel(): string {
  return `<details class="incident-actions" data-release-check><summary>发布核验 · 手动对照（选填）</summary>
    <p>按同一服务、相近负载，对照发布前与新版本稳定后各 10 分钟。每侧至少 1,000 次请求。5xx 增幅达到 1 个百分点或就绪端点不足时建议暂停下一批。</p>
    <div class="incident-form-grid">${inputs.map(([name,label]) =>
      `<label>${label}<input inputmode="numeric" autocomplete="off" maxlength="12" name="${name}"></label>`).join("")}</div>
    <label class="rca-evidence-option"><input type="checkbox" name="complete"> 已核对发布批次，两段窗口完整且不重叠</label>
    <p role="status" data-release-status>待填写，仅辅助判断，不会自动回滚或修改验证结果。</p>
    <button class="button secondary" type="button" data-release-copy disabled>填入空白指标栏</button>
  </details>`;
}

export function checkRelease(data: FormData) {
  const count = (name: string) => {
    const raw = String(data.get(name) ?? "").trim();
    return /^\d{1,12}$/.test(raw) ? Number(raw) : NaN;
  };
  const baseline = count("baseline"), current = count("current");
  const oldErrors = count("baselineErrors"), newErrors = count("currentErrors");
  const expected = count("expected"), ready = count("ready");
  if (!inputs.every(([name]) => Number.isFinite(count(name))) || oldErrors > baseline || newErrors > current || !expected) {
    return {message:"未知 · 请核对计数、期望端点及 5xx 数。"};
  }
  if (!data.has("complete") || baseline < 1000 || current < 1000) {
    return {message:"未知 · 窗口未核对或样本量不足。"};
  }
  // Compare exact fractions so that an increase of precisely one point is included.
  const excessive = 100n * (BigInt(newErrors)*BigInt(baseline) - BigInt(oldErrors)*BigInt(current)) >= BigInt(baseline)*BigInt(current);
  const change = (newErrors/current - oldErrors/baseline)*100;
  const message = excessive || ready < expected ? "建议暂停下一批并复核" : "两项均未触发暂停条件";
  const summary = (total: number, errors: number) => `10 分钟 5xx ${errors}/${total}（${(100*errors/total).toFixed(3)}%）`;
  return {message:`${message} · 5xx 变化 ${change.toFixed(3)} 个百分点，就绪 ${ready}/${expected}。`,
    before: summary(baseline, oldErrors), after: `${summary(current, newErrors)}，就绪 ${ready}/${expected}，${message}`};
}

export function bindReleaseCheck(form: HTMLFormElement) {
  const panel = form.querySelector("[data-release-check]");
  const status = panel?.querySelector<HTMLElement>("[data-release-status]");
  const copy = panel?.querySelector<HTMLButtonElement>("[data-release-copy]");
  if (!panel || !copy || !status) return;
  panel.addEventListener("input", () => {
    const result = checkRelease(new FormData(form));
    status.textContent = result.message;
    copy.disabled = !result.before;
  });
  copy.addEventListener("click", () => {
    const result = checkRelease(new FormData(form));
    if (!result.before || !result.after) return;
    const before = form.querySelector<HTMLInputElement>("[name=before]");
    const after = form.querySelector<HTMLInputElement>("[name=after]");
    if (!before || !after) return;
    if (before.value || after.value) {
      status.textContent = result.message + " 已保留原有内容，请先清空两个指标栏再填入。";
      return;
    }
    before.value = result.before;
    after.value = result.after;
    status.textContent = result.message + " 已填入，请核对后选择验证结果。";
  });
}
