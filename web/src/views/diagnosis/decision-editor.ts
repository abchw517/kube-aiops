import type {
	DecisionRule,
	DecisionCatalog,
	IncidentEvidence,
	KubeAIOpsApiClient,
} from "../../api/generated.ts";
import { escapeHtml as h, formatTimestamp } from "../../components/html.ts";
import { decisionView } from "./incident-decision.ts";

const sources = ["prometheus", "victorialogs", "kubernetes-events"];
const units = [
	"ratio",
	"percent",
	"count",
	"bytes",
	"cores",
	"seconds",
	"milliseconds",
	"bytes_per_second",
	"requests_per_second",
];
function options(values: string[], selected?: string) {
	return values
		.map((v) => `<option ${v === selected ? "selected" : ""}>${v}</option>`)
		.join("");
}
function branch(r: DecisionRule): string {
	return `<fieldset data-rule class="incident-form-grid">
 <label>分支名称<input name="title" required maxlength="40" value="${h(r.title)}"></label>
 <label>证据来源<select name="source">${options(sources, r.source)}</select></label>
 <label>精确指标名或日志 / 事件关键词<input required name="match" maxlength="96" value="${h(r.match)}"></label>
 <label data-metric ${r.source === "prometheus" ? "" : "hidden"}>阈值 ≥<input type="number" min="0" step="any" name="minimum" value="${r.minimum ?? 0}"></label>
 <label data-metric ${r.source === "prometheus" ? "" : "hidden"}>单位<select name="unit">${options(units, r.unit)}</select></label>
 <label>下一步排查<input name="next" required maxlength="160" value="${h(r.next)}"></label>
 <button class="button secondary" type="button" data-drop>移除分支</button></fieldset>`;
}
function readRules(form: HTMLFormElement) {
	return Array.from(form.querySelectorAll("fieldset"), (row) => {
		const v = (name: string) =>
			row.querySelector<HTMLInputElement>(`[name=${name}]`)?.value.trim() ?? "";
		const source = v("source");
		if (source === "prometheus" && !v("minimum"))
			throw new Error("请设置数值阈值。");
		return {
			source,
			title: v("title"),
			match: v("match"),
			next: v("next"),
			...(source === "prometheus"
				? { minimum: Number(v("minimum")), unit: v("unit") }
				: {}),
		};
	});
}

export function bindDecisionEditor(
	root: HTMLElement,
	id: string,
	client: KubeAIOpsApiClient,
	ev: IncidentEvidence[],
	link: (id: string) => string,
	tree?: { get: () => Promise<DecisionCatalog>; invalidate: () => void },
) {
	const panel = root.querySelector<HTMLDetailsElement>("[data-rule-panel]");
	const body = panel?.querySelector<HTMLElement>("[data-editor]");
	if (!body || !panel) return;
	let loaded = false;
	let invalidate: (() => void) | undefined;
	const start = root.querySelector("[data-rca-start]");
	start?.addEventListener("change", () => invalidate?.());
	const show = (data: DecisionCatalog) => {
		const current = data.history[0];
		if (!current) return;
		body.innerHTML = `<p>生效版本 v${current.version} · 仅作用于同环境、业务、集群、命名空间和资源类型的新调查。历史任务保留入队快照。</p>
 <label>版本历史（最近 20 版及内置版本）<select data-versions>${data.history.map((v, n) => `<option value="${n}">v${v.version} · ${h(v.actor)} · ${v.at ? formatTimestamp(v.at) : "默认"} · ${h(v.reason)}</option>`).join("")}</select></label>
 <div data-rule-body></div>`;
		const select = body.querySelector<HTMLSelectElement>("[data-versions]");
		const holder = body.querySelector<HTMLElement>("[data-rule-body]");
		if (!select || !holder) return;
		const draw = () => {
			const v = data.history[Number(select.value)];
			if (!v) return;
			if (!data.canWrite) {
				holder.innerHTML =
					"<p>当前范围只读。发布需完整归属、活动事件和策略写权限。</p>" +
					v.rules
						.map(
							(r) =>
								`<p>${h(r.title)} · ${h(r.source)} · ${h(r.match)} ${r.minimum !== undefined ? `≥ ${r.minimum} ${h(r.unit)}` : ""} · ${h(r.next)}</p>`,
						)
						.join("");
				return;
			}
			holder.innerHTML = `<form><div data-branches>${v.rules.map(branch).join("")}</div>
 <div class="system-actions"><button type="button" class="button secondary" data-add>新增分支</button>
 <button type="button" class="button secondary" data-test>用所选证据试算</button></div>
 <div data-result></div><label>变更说明<input name="reason" required maxlength="120" value="${v === current ? "" : `从 v${v.version} 恢复`}"></label>
 <button class="button primary">${v === current ? "发布新版本" : `以 v${v.version} 为基础发布新版`}</button><p role="status"></p></form>`;
			const form = holder.querySelector("form");
			const rows = holder.querySelector<HTMLElement>("[data-branches]");
			const output = holder.querySelector<HTMLElement>("[data-result]");
			const message = holder.querySelector<HTMLElement>("[role=status]");
			if (!form || !rows || !output || !message) return;
			let seq = 0;
			function reset() {
				seq++;
				if (output) output.innerHTML = "";
			}
			invalidate = reset;
			form.oninput = reset;
			form.onchange = (e) => {
				if (
					e.target instanceof HTMLSelectElement &&
					e.target.name === "source"
				) {
					for (const el of e.target
						.closest("fieldset")
						?.querySelectorAll<HTMLElement>("[data-metric]") ?? [])
						el.hidden = e.target.value !== "prometheus";
				}
			};
			const save = async (publish: boolean) => {
				const n = ++seq;
				try {
					const rules = readRules(form);
					if (!rules.length || rules.length > 10)
						throw new Error("请保留 1 至 10 条分支。");
					if (publish) {
						if (
							!window.confirm(
								`将对当前范围发布 v${current.version + 1}，是否继续？`,
							)
						)
							return;
						select.disabled = true;
						form.inert = true;
						const reason = String(
							new FormData(form).get("reason") ?? "",
						).trim();
						const next = await client.publishDecisionTree({
							id,
							"If-Match": `"${current.version}"`,
							body: { rules, reason },
						});
						if (!body.isConnected) return;
						tree?.invalidate();
						start?.dispatchEvent(new Event("change"));
						show({
							...data,
							history: [
								next,
								...data.history.filter((v, i) => i < 19 || v.version === 1),
							],
						});
						body.insertAdjacentHTML(
							"afterbegin",
							`<p role="status">v${next.version} 已发布。</p>`,
						);
					} else {
						const ids = Array.from(
							root.querySelectorAll<HTMLInputElement>(
								"[data-rca-start] [name=evidenceIds]:checked",
							),
							(el) => el.value,
						);
						if (!ids.length || ids.length > 12)
							throw new Error("请在发起分析区域选择 1 至 12 条证据。");
						const trace = await client.previewDecision({
							id,
							body: { rules, evidenceIds: ids },
						});
						if (n === seq)
							output.innerHTML = decisionView(
								trace,
								ev.filter((e) => ids.includes(e.id)),
								link,
							);
					}
				} catch (e) {
					message.textContent =
						e instanceof Error && !("status" in e)
							? e.message
							: "操作失败，请核对分支、权限与版本。如版本冲突，请刷新后重试。";
				} finally {
					select.disabled = false;
					form.inert = false;
				}
			};
			form.onclick = (e) => {
				if (!(e.target instanceof HTMLButtonElement)) return;
				const b = e.target;
				message.textContent = "";
				if (b.hasAttribute("data-test")) {
					void save(false);
					return;
				}
				if (b.hasAttribute("data-add") && rows.children.length < 10)
					rows.insertAdjacentHTML(
						"beforeend",
						branch({ title: "", source: "victorialogs", match: "", next: "" }),
					);
				if (b.hasAttribute("data-drop") && rows.children.length > 1)
					b.closest("fieldset")?.remove();
				reset();
			};
			form.onsubmit = (e) => {
				e.preventDefault();
				if (!select.disabled) void save(true);
			};
		};
		select.onchange = draw;
		draw();
	};
	panel.ontoggle = async () => {
		if (!panel.open || loaded) return;
		loaded = true;
		body.textContent = "正在读取范围内规则…";
		try {
			show(await (tree?.get() ?? client.getDecisionTree({ id })));
		} catch {
			body.textContent = "无法获取版本，请核对权限后重新展开。";
			loaded = false;
		}
	};
}
