import type { JavaConsoleVersion, JavaConsoleChange, JavaConsolePolicy, JavaHeapList } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import { consoleDecision, parseConsoleNames, describePolicy } from "./java-console-rules.ts";

const paths = {
  chevron: "M7 5l7 7-7 7",
  cube: "M12 2 3 7v10l9 5 9-5V7L12 2zM3 7l9 5 9-5M12 12v10M7 5l9 5",
  terminal: "M4 4h16q2 0 2 2v12q0 2-2 2H4q-2 0-2-2V6q0-2 2-2zM6 9l3 3-3 3m6 0h5",
  play: "M6 4v16l13-8z",
  shield: "M12 2q5 3 9 3v6q0 7-9 11-9-4-9-11V5q4 0 9-3zM8 12l3 3 5-6",
  reset: "M3 4v6h6m-6 0a9 9 0 1 1 2 8",
  ban: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0zM5 5l14 14",
  check: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0zM7.5 12l3 3 6-6",
  info: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0zM12 11v5m0-9v.5",
  plus: "M12 5v14M5 12h14",
  x: "M6 6l12 12M6 18 18 6",
  copy: "M9 9h12v12H9zM15 6V3H3v12h3",
  clear: "M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7",
  expand: "M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6",
  shrink: "M9 3v6H3m12-6v6h6m0 6h-6v6m-6 0v-6H3",
};
const icon = (name: keyof typeof paths) =>
  `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="${paths[name]}"/></svg>`;
export function renderJavaConsole(): string {
  return `<section data-java-console hidden>
<button id="jc-jump" class="btn">${icon("shield")}命令策略</button>
<div class="grid">
<div class="left">
<section class="card command" id="jc-control">
<div class="between"><div class="row title">${icon("terminal")}<h2>Arthas 命令</h2></div><div class="pill" id="jc-decision" role="status"></div></div>
<form id="jc-form" data-console-form><div class="prompt">${icon("chevron")}<input id="jc-cmd" name="command" maxlength="2048" aria-label="Arthas 命令" value="dashboard -n 1" placeholder="输入 Arthas 命令及参数" autocomplete="off" spellcheck="false"><button class="btn primary" id="jc-run" type="submit" disabled>${icon("play")}执行命令</button></div></form>
<div class="quick row" id="jc-quick"></div>
<p id="jc-availability" class="desc" role="status"></p><div class="feedback" id="jc-reason" hidden></div>
</section>
<section class="card output" id="jc-panel">
<div class="outhead between">
<div class="row tabs" role="tablist" aria-label="命令结果"><button role="tab" aria-selected="true" id="jc-outputTab">执行输出</button><button role="tab" aria-selected="false" id="jc-historyTab">执行历史 <span class="count" id="jc-count"></span></button></div>
<div class="row tools"><button class="icon" id="jc-copy" title="复制输出" aria-label="复制输出">${icon("copy")}</button><button class="icon" id="jc-clear" title="清空输出" aria-label="清空输出">${icon("clear")}</button><button class="icon" id="jc-expand" title="放大窗口" aria-label="放大窗口">${icon("expand")}</button></div>
</div>
<div class="outbody" data-console-output id="jc-out" role="tabpanel" aria-live="polite"></div>
<div class="outfoot between"><span class="row" id="jc-status"></span><span><button class="link ok" type="button" id="jc-abort" hidden>停止等待</button></span></div>
</section>
</div>
<aside id="jc-policy">
<section class="card policy">
<div class="between"><div class="row title">${icon("shield")}<h2>命令策略</h2></div><button class="link" id="jc-edit" hidden>编辑策略</button></div>
<div id="jc-summary" class="summary" role="status"></div>
<p id="jc-scope" class="tagline"></p><div id="jc-live"></div>
<p class="note">按命令名匹配所有参数，白名单优先于黑名单和 ALL。</p>
</section>
<section class="card policy">
<div class="between"><div class="row title">${icon("reset")}<h2>策略变更</h2></div><button class="link" id="jc-versions">版本历史 ›</button></div>
<div id="jc-recent"></div>
</section></aside></div>
<dialog id="jc-editor" aria-label="编辑命令策略" class="policy drawer">
<div class="between"><h2>编辑命令策略</h2><button class="link" id="jc-reset">${icon("reset")}恢复默认</button></div>
<div id="jc-editScope" class="summary"></div>
<div class="between"><div class="row label red">${icon("ban")}<h3>黑名单</h3><span id="jc-blackNum" class="num">0</span></div><label class="check"><input type="checkbox" id="jc-all">禁止全部 (ALL)</label></div>
<p class="desc">禁止执行名单中的命令。</p>
<div class="tags" id="jc-blackTags"><input id="jc-black" aria-label="添加黑名单命令" placeholder="输入命令名，如 trace" autocomplete="off" spellcheck="false"><button class="tiny" id="jc-blackAdd" aria-label="添加到黑名单" title="添加到黑名单">${icon("plus")}</button></div>
<p id="jc-blackError" class="error" role="alert" hidden></p>
<div class="section">
<div class="between"><div class="row label green">${icon("check")}<h3>白名单</h3><span id="jc-whiteNum" class="num">0</span></div><span class="priority">优先级最高</span></div>
<p class="desc">优先放行，即使黑名单包含同名命令或 ALL。</p>
<div class="tags" id="jc-whiteTags"><input id="jc-white" aria-label="添加白名单命令" placeholder="输入命令名，如 jvm" autocomplete="off" spellcheck="false"><button class="tiny" id="jc-whiteAdd" aria-label="添加到白名单" title="添加到白名单">${icon("plus")}</button></div>
<p id="jc-whiteError" class="error" role="alert" hidden></p>
</div>
<div class="note">${icon("info")}<span>仅匹配命令名，适用于所有参数。按回车添加，多条命令可用逗号分隔。</span></div>
<label>草稿试算<input id="jc-trial" class="field" placeholder="输入命令及参数，不会执行"></label>
<div class="preview" id="jc-preview" aria-live="polite"></div>
<label>变更原因（必填）<textarea class="field" id="jc-note" maxlength="160" rows="3" placeholder="说明变更目的或关联工单"></textarea></label>
<p class="error" id="jc-saveError" role="alert" hidden></p><div class="actions row"><button class="btn" id="jc-cancel">取消</button><button class="btn primary" id="jc-save" disabled>保存策略</button></div>
</dialog>
<dialog id="jc-archive" class="policy drawer" aria-label="版本历史">
<div class="between"><h2>版本历史</h2><button id="jc-close" class="link">关闭</button></div>
<p class="tagline" id="jc-historyScope"></p>
<input class="field" id="jc-filter" type="search" maxlength="160" placeholder="搜索修改人、命令、版本或变更原因">
<div id="jc-rows"></div><button class="link" id="jc-more" hidden>加载更多</button>
</dialog>
<dialog id="jc-confirm" class="policy" aria-labelledby="jc-heading">
<h2 id="jc-heading"></h2><div id="jc-diff"></div>
<label id="jc-rollbackLabel">回滚原因（必填）<textarea class="field" id="jc-rollbackNote" maxlength="160" rows="2"></textarea></label>
<p class="error" id="jc-conflict" role="alert"></p>
<div class="actions row"><button id="jc-back" class="btn">返回</button><button id="jc-commit" class="btn primary">确认保存</button></div>
</dialog><div id="jc-toast" hidden role="status"></div></section>`;
}

// Keep unknown Arthas versions and extra sections intact as plain text.
export function renderConsoleOutput(cmd: string, output: string): string {
  const raw = `<pre>${h(output)}</pre>`;
  if (cmd.toLowerCase() !== "memory") return raw;
  const rows = output
    .trim()
    .split(/\r?\n/)
    .map((line) => line.trim().split(/\s+/));
  const header = rows.shift();
  if (
    header?.join(" ").toLowerCase() !== "memory used total max usage" ||
    !rows.length ||
    rows.some((r) => r.length !== 5)
  )
    return raw;
  return `<table class="memoryTable"><thead><tr>${header.map((v) => `<th>${h(v)}</th>`).join("")}</tr></thead><tbody>${rows
    .map(
      (row) =>
        `<tr>${row
          .map((v, i) => {
            const bar =
              i === 4 && /^\d+(?:\.\d+)?%$/.test(v)
                ? `<progress max="100" value="${Number.parseFloat(v)}" aria-hidden="true"></progress>`
                : "";
            return `<td>${bar}${h(v)}</td>`;
          })
          .join("")}</tr>`,
    )
    .join("")}</tbody></table>`;
}

const presets = ["jvm", "memory", "dashboard -n 1", "thread -n 3", "sysprop", "help"];
const sides = ["black", "white"] as const;
type Side = (typeof sides)[number];
type Entry = { cmd: string; time: string; result: string; output: string };
const empty = (revision = 0): JavaConsolePolicy => ({ blacklist: [], whitelist: [], revision });
function errorText(err: unknown) {
  const e = err as { status?: number; body?: { error?: { code?: string } } };
  const errors: Record<string, string> = {
    CONSOLE_COMMAND_DENIED: "当前命令已被服务端策略拦截。",
    INVALID_COMMAND: "请检查命令格式。一次只能执行一条命令。",
    SESSION_BUSY: "会话正在执行其他操作，请稍后重试。",
    SESSION_STATE_CONFLICT: "会话不可执行，请检查会话状态。",
    JAVA_RUNTIME_POLICY_CHANGED: "策略版本已变更，请取消修改后重新编辑。",
    INVALID_CONSOLE_POLICY: "策略格式有误，请检查黑白名单。",
    FORBIDDEN: "当前账号缺少此操作的范围权限。",
  };
  return (
    errors[e.body?.error?.code ?? ""] ?? (e.status === 401 ? "登录已过期。" : "操作失败，请检查会话状态及输入后重试。")
  );
}

export function bindJavaConsole(root: HTMLElement, id: string, refresh: () => void) {
  const el = <T extends HTMLElement = HTMLElement>(key: string) => {
    const n = root.querySelector<T>(`#jc-${key}`);
    if (!n) throw new Error(`Missing Arthas control ${key}`);
    return n;
  };
  const button = (key: string) => el<HTMLButtonElement>(key);
  const input = (key: string) => el<HTMLInputElement>(key);
  const cmd = input("cmd"),
    all = input("all");
  const message = (key: string, text: string) => {
    el(key).textContent = text;
    el(key).hidden = !text;
  };
  let timer: number | undefined;
  function toast(text: string) {
    window.clearTimeout(timer);
    message("toast", text);
    timer = window.setTimeout(() => message("toast", ""), 2300);
  }
  let saved = empty(),
    draft = empty();
  let available = false,
    editable = false,
    ready = false,
    saving = false,
    stale = false;
  let request: AbortController | undefined;
  let historyOpen = false,
    current: Entry | undefined;
  const records: Entry[] = [];
  function fill(s: string) {
    cmd.value = s;
    update();
    cmd.focus();
  }
  el("quick").onclick = (e) => {
    const b = (e.target as Element).closest("button");
    if (b) fill(b.dataset.cmd ?? "");
  };
  cmd.oninput = () => update();
  button("jump").onclick = () => el("policy").scrollIntoView({ block: "start" });
  function readDraft() {
    const next = structuredClone(draft);
    let invalid = false,
      typing = false;
    for (const side of sides) {
      const raw = input(side).value;
      const { items, error } = parseConsoleNames(raw, side === "white");
      const field = side === "black" ? "blacklist" : "whitelist";
      invalid ||= !!error;
      typing ||= !!raw.trim();
      message(`${side}Error`, error);
      button(`${side}Add`).disabled = !editable || saving || !raw.trim() || !!error;
      if (!error) next[field] = [...new Set([...draft[field], ...items])];
    }
    const changed = differs(next);
    return { next, invalid, changed, dirty: typing || changed || invalid || draft.revision !== saved.revision };
  }
  function differs(next: JavaConsolePolicy) {
    return sides.some((side) => {
      const field = side === "black" ? "blacklist" : "whitelist";
      return next[field].length !== saved[field].length || next[field].some((key) => !saved[field].includes(key));
    });
  }
  function update() {
    const d = consoleDecision(cmd.value, saved);
    const decision = el("decision");
    const blocked = !available || !ready;
    decision.className = `pill ${blocked || d.invalid ? "neutral" : d.ok ? "" : "bad"}`;
    decision.innerHTML = blocked
      ? "暂不可执行"
      : icon(d.invalid ? "info" : d.ok ? "check" : "ban") +
        (d.invalid ? d.why : `${d.ok ? "允许执行" : "禁止执行"} · ${d.why}`);
    button("run").disabled = blocked || !!request || !d.ok;
    cmd.disabled = blocked || !!request;
    button("abort").hidden = !request;
    message(
      "reason",
      blocked || d.ok || !d.name
        ? ""
        : d.invalid
          ? "请检查引号和命令名。一次只提交一条命令，最长 2048 字节。"
          : `当前策略已拦截 ${d.name}。${editable ? "可在白名单中添加该命令并保存策略。" : "请联系策略管理员。"}`,
    );
    el("quick").innerHTML = `<span>常用命令</span>${presets
      .map((s) => {
        const r = consoleDecision(s, saved);
        return `<button data-cmd="${s}" class="chip ${!r.ok ? "block" : s === cmd.value.trim() ? "on" : ""}" title="填入命令 · ${r.why}" ${blocked || request ? "disabled" : ""}>${r.ok ? "" : icon("ban")}${s}</button>`;
      })
      .join("")}`;
    const live = describePolicy(saved);
    el("summary").className = `summary ${live.tone}`;
    el("summary").innerHTML = ready
      ? `<div class="row"><span class="dot"></span><strong>v${saved.revision} · ${live.name}</strong></div><p>${live.detail}</p>`
      : "无法读取命令策略，已暂停执行。";
    button("edit").hidden = !editable;
    button("versions").disabled = !ready;
    if (ready && loadedRevision !== saved.revision) {
      loadedRevision = saved.revision;
      el("live").innerHTML = listMarkup(saved);
      void versions(true);
      if (archive.open && !saving) void versions();
    }
    const { next, invalid, changed } = readDraft();
    const lock = !editable || saving;
    button("save").disabled = lock || stale || invalid || !changed;
    button("save").textContent = saving ? "保存中…" : "保存策略";
    button("cancel").disabled = saving;
    button("reset").disabled =
      lock ||
      stale ||
      (!draft.blacklist.length && !draft.whitelist.length && !input("black").value && !input("white").value);
    all.disabled = lock;
    all.checked = draft.blacklist.includes("ALL");
    for (const side of sides) input(side).disabled = lock;
    for (const b of root.querySelectorAll<HTMLButtonElement>(".token button")) b.disabled = lock;
    const preview = el("preview");
    if (!editor.open) return;
    const after = describePolicy(next),
      test = consoleDecision(input("trial").value, next);
    const conflicts = next.whitelist.filter((key) => next.blacklist.includes(key));
    preview.innerHTML = invalid
      ? "修改尚未生效，请检查名单格式。"
      : `<strong>保存后 · ${after.name}</strong><p>${after.detail}</p>` +
        (conflicts.length ? `<p>${h(conflicts.join("、"))} 同时在两份名单中，按白名单放行。</p>` : "") +
        (test.invalid
          ? ""
          : `<p>当前输入 <code>${h(test.name)}</code> 将${test.ok ? "放行" : "被拦截"}（${test.why}）</p>`);
  }
  function tags() {
    for (const side of sides) {
      const box = el(`${side}Tags`);
      box.querySelectorAll(".token").forEach((n) => {
        n.remove();
      });
      const names = draft[side === "black" ? "blacklist" : "whitelist"];
      names.forEach((key, index) => {
        const token = document.createElement("span");
        token.className = "token";
        token.textContent = key;
        const b = document.createElement("button");
        b.setAttribute("aria-label", `移除 ${key}`);
        b.innerHTML = icon("x");
        b.onclick = () => {
          names.splice(index, 1);
          tags();
          input(side).focus();
        };
        token.append(b);
        box.insertBefore(token, input(side));
      });
      el(`${side}Num`).textContent = String(names.length);
      input(side).placeholder = names.length ? "继续添加" : `输入命令名，如 ${side === "black" ? "trace" : "jvm"}`;
    }
    update();
  }
  function loadDraft(p: JavaConsolePolicy) {
    draft = structuredClone(p);
    stale = false;
    message("saveError", "");
    for (const side of sides) input(side).value = "";
    tags();
  }
  function add(side: Side) {
    if (!editable || saving) return;
    const { items, error } = parseConsoleNames(input(side).value, side === "white");
    if (error || !items.length) return;
    const field = side === "black" ? "blacklist" : "whitelist";
    const old = draft[field].length;
    draft[field] = [...new Set([...draft[field], ...items])];
    if (old === draft[field].length) toast("命令已在名单中");
    input(side).value = "";
    tags();
    input(side).focus();
  }
  for (const side of sides) {
    button(`${side}Add`).onclick = () => add(side);
    input(side).oninput = () => update();
    input(side).onkeydown = (e) => {
      if (e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        add(side);
      }
    };
    input(side).onpaste = (e) => {
      const text = e.clipboardData?.getData("text") ?? "";
      if (/[\r\n]/.test(text)) {
        e.preventDefault();
        input(side).setRangeText(text.replace(/[\r\n]+/g, ","));
        update();
      }
    };
  }
  all.onchange = () => {
    draft.blacklist = draft.blacklist.filter((x) => x !== "ALL");
    if (all.checked) draft.blacklist.unshift("ALL");
    tags();
  };
  const editor = el<HTMLDialogElement>("editor");
  const archive = el<HTMLDialogElement>("archive");
  const confirmDialog = el<HTMLDialogElement>("confirm");
  const reason = el<HTMLTextAreaElement>("note");
  const rollbackNote = el<HTMLTextAreaElement>("rollbackNote");
  const scope = () => el("scope").textContent ?? "";
  let before: number | undefined;
  let historyRequest = 0;
  let recentRequest = 0;
  let loadedRevision = -1;
  const actor = (v: JavaConsoleVersion) => v.actor || (v.revision === 0 ? "系统" : "修改人未知");
  const when = (v: JavaConsoleVersion) =>
    v.changedAt
      ? new Date(v.changedAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false })
      : "时间未记录";
  function listMarkup(p: JavaConsolePolicy) {
    return sides
      .map((side) => {
        const names = side === "black" ? p.blacklist : p.whitelist;
        return `<div class="jc-list ${side}"><b>${side === "black" ? "黑名单" : "白名单"} · ${names.length}</b>
        <div>${names.map((n) => `<code>${h(n)}</code>`).join("") || "未配置"}</div></div>`;
      })
      .join("");
  }
  function entry(v: JavaConsoleVersion) {
    const row = document.createElement("button");
    row.className = "jc-entry";
    const source = v.sourceRevision !== undefined ? `回滚自 v${v.sourceRevision} · ` : "";
    row.innerHTML = `<span><b>v${v.revision} ${v.revision === saved.revision ? "当前生效" : ""}</b><small>${h(when(v))}</small></span>
      <span>${h(actor(v))} · ${source}${h(v.reason)}</span>`;
    row.onclick = () => compare(v);
    return row;
  }
  async function versions(recent = false, more = false) {
    const target = el(recent ? "recent" : "rows");
    const seq = recent ? ++recentRequest : ++historyRequest;
    const valid = () => root.isConnected && seq === (recent ? recentRequest : historyRequest);
    if (!more) target.textContent = "正在读取版本…";
    if (!recent) button("more").hidden = true;
    try {
      const { apiClient } = await import("../../api/client.ts");
      const page = await apiClient.listJavaConsoleVersions({
        id,
        search: recent ? undefined : input("filter").value.trim(),
        before: more ? before : undefined,
      });
      if (!valid()) return;
      if (!more) target.replaceChildren();
      if (!page.items.length && !more) target.textContent = recent ? "暂无策略变更。" : "未找到版本记录。";
      for (const v of recent ? page.items.slice(0, 3) : page.items) target.append(entry(v));
      if (!recent) {
        before = page.before;
        button("more").hidden = before === undefined;
      }
    } catch {
      if (valid()) target.textContent = "版本读取失败，请重新打开版本历史。";
      if (recent && valid()) loadedRevision = -1;
    }
  }
  button("versions").onclick = () => {
    input("filter").value = "";
    el("historyScope").textContent = `${scope()} · 北京时间`;
    archive.showModal();
    void versions();
  };
  button("more").onclick = () => void versions(false, true);
  button("close").onclick = () => archive.close();
  let searchTimer: number | undefined;
  input("filter").oninput = () => {
    historyRequest++;
    button("more").hidden = true;
    window.clearTimeout(searchTimer);
    searchTimer = window.setTimeout(() => void versions(), 200);
  };
  button("edit").onclick = () => {
    if (!editable) return;
    loadDraft(saved);
    reason.value = "";
    input("trial").value = cmd.value;
    el("editScope").textContent = `${scope()} · 当前 v${saved.revision}。保存后影响此命名空间内的所有会话。`;
    editor.showModal();
    update();
  };
  input("trial").oninput = update;
  reason.oninput = () => {
    if (!stale) message("saveError", "");
  };
  button("reset").onclick = () => {
    if (editable && !stale) loadDraft(empty(draft.revision));
  };
  function cancelEditor() {
    if (saving || ((readDraft().dirty || reason.value.trim()) && !window.confirm("放弃未保存的策略修改和变更原因？")))
      return;
    editor.close();
    loadDraft(saved);
  }
  editor.oncancel = (e) => {
    e.preventDefault();
    cancelEditor();
  };
  button("cancel").onclick = cancelEditor;
  button("back").onclick = () => confirmDialog.close();
  confirmDialog.oncancel = (e) => {
    if (saving) e.preventDefault();
  };
  function compare(version?: JavaConsoleVersion) {
    const next = version ?? readDraft().next;
    const base = saved.revision;
    const different = differs(next);
    const writable = editable && different && (!version || version.revision < base);
    el("heading").textContent = version ? `版本对比 · v${version.revision}` : "确认策略变更";
    el("diff").innerHTML = `<p class="tagline">${h(scope())}</p>
      <div class="jc-compare"><section><b>当前 v${base}</b>${listMarkup(saved)}</section>
      <section><b>${version ? `查看 v${version.revision}` : `待生效 v${base + 1}`}</b>${listMarkup(next)}</section></div>
      <p>${version ? h(`${actor(version)} · ${when(version)} · ${version.reason}`) : h(reason.value.trim())}</p>
      <div class="summary">${describePolicy(next).detail} ${writable ? `确认后将生成 v${base + 1}，立即生效。` : !different ? "与当前名单一致。" : "当前仅可查看。"}</div>`;
    el("rollbackLabel").hidden = !version || !writable;
    rollbackNote.value = "";
    const commit = button("commit");
    commit.hidden = !writable;
    commit.textContent = version ? "确认回滚" : "确认保存";
    message("conflict", "");
    commit.onclick = async () => {
      if (saving || !editable || !writable || base !== saved.revision) {
        message("conflict", "策略或权限已变化，请重新打开核对。");
        return;
      }
      const note = (version ? rollbackNote : reason).value.trim();
      if (!note) {
        message("conflict", "请填写变更原因。");
        return;
      }
      const body: JavaConsoleChange = version
        ? { revision: base, sourceRevision: version.revision, reason: note }
        : { ...next, reason: note };
      saving = commit.disabled = button("back").disabled = true;
      update();
      try {
        const { apiClient } = await import("../../api/client.ts");
        const result = await apiClient.saveJavaConsolePolicy({ id, body });
        if (result.revision >= saved.revision) saved = result;
        confirmDialog.close();
        archive.close();
        editor.close();
        loadDraft(saved);
        toast(`策略已生效 · v${result.revision}`);
      } catch (err) {
        message("conflict", errorText(err));
      } finally {
        saving = commit.disabled = button("back").disabled = false;
        update();
        refresh();
      }
    };
    confirmDialog.showModal();
  }
  button("save").onclick = () => {
    if (button("save").disabled) return;
    if (!reason.value.trim()) {
      message("saveError", "请填写变更原因。");
      reason.focus();
      return;
    }
    compare();
  };

  function render() {
    el("count").textContent = String(records.length);
    button("outputTab").setAttribute("aria-selected", String(!historyOpen));
    button("historyTab").setAttribute("aria-selected", String(historyOpen));
    button("copy").hidden = button("clear").hidden = historyOpen;
    button("copy").disabled = !current;
    button("clear").disabled = !current || !!request;
    const out = el("out");
    if (historyOpen) {
      out.innerHTML =
        records
          .map(
            (r, i) =>
              `<div class="between hist"><div><code>${h(r.cmd)}</code><small>${h(r.time)} · ${h(r.result)}</small></div><button data-index="${i}" ${request || !available ? "disabled" : ""}>重新填入</button></div>`,
          )
          .join("") || '<div class="empty">本页暂无执行历史</div>';
      el("status").textContent = `本页共 ${records.length} 条记录`;
    } else if (current) {
      out.innerHTML = `<div class="line"><span><em>[arthas]$</em> ${h(current.cmd)}</span><time>${h(current.time)}</time></div>${renderConsoleOutput(current.cmd, current.output)}`;
      el("status").textContent = current.result;
    } else {
      out.innerHTML = '<div class="empty">等待执行命令</div>';
      el("status").textContent = "暂无输出";
    }
    out.scrollTop = 0;
  }
  el("form").onsubmit = async (event) => {
    event.preventDefault();
    update();
    if (button("run").disabled) return;
    const command = cmd.value.trim();
    const entry = {
      cmd: command,
      time: new Date().toLocaleTimeString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false }),
      result: "执行中…",
      output: "正在等待 Arthas 输出…",
    };
    request = new AbortController();
    const { signal } = request;
    current = entry;
    historyOpen = false;
    update();
    render();
    try {
      const { createOverviewClient } = await import("../../api/client.ts");
      const result = await createOverviewClient(signal).runJavaConsole({ id, body: { command } });
      entry.output = result.output || "命令已返回，无输出。";
      entry.result = `执行成功 · ${result.decision === "whitelist" ? "白名单放行" : "默认放行"}`;
    } catch (err) {
      entry.output = signal.aborted ? "已停止等待输出。" : errorText(err);
      entry.result = signal.aborted ? "已停止等待" : "执行未完成";
      if (!signal.aborted) refresh();
    } finally {
      records.unshift({ ...entry, output: "" });
      request = undefined;
      update();
      render();
    }
  };
  button("abort").onclick = () => request?.abort();
  button("outputTab").onclick = () => {
    historyOpen = false;
    render();
  };
  button("historyTab").onclick = () => {
    historyOpen = true;
    render();
  };
  el("out").onclick = (e) => {
    const b = (e.target as Element).closest<HTMLButtonElement>("button[data-index]");
    if (!b) return;
    const record = records[Number(b.dataset.index)];
    if (record) {
      expand(false);
      fill(record.cmd);
      toast("已按当前策略重新检查");
    }
  };
  button("clear").onclick = () => {
    current = undefined;
    render();
  };
  button("copy").onclick = async () => {
    const out = el("out");
    try {
      await navigator.clipboard.writeText(current ? `[arthas]$ ${current.cmd}\n${current.output}` : out.innerText);
      toast("已复制输出");
    } catch {
      const selection = window.getSelection(),
        range = document.createRange();
      range.selectNodeContents(out);
      selection?.removeAllRanges();
      selection?.addRange(range);
      if (document.execCommand("copy")) {
        selection?.removeAllRanges();
        toast("已复制输出");
      } else toast("已选中输出，请手动复制");
    }
  };
  function expand(on: boolean) {
    el("panel").classList.toggle("expanded", on);
    const toggle = button("expand");
    toggle.innerHTML = icon(on ? "shrink" : "expand");
    toggle.title = on ? "还原窗口" : "放大窗口";
    toggle.setAttribute("aria-label", toggle.title);
    el("control").inert = el("policy").inert = on;
    toggle.focus();
  }
  button("expand").onclick = () => expand(!el("panel").classList.contains("expanded"));
  root.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && el("panel").classList.contains("expanded")) expand(false);
  });
  render();
  update();
  return {
    target(cluster: string, namespace: string) {
      el("scope").textContent = `适用范围 · ${cluster} / ${namespace}`;
    },
    sync(data?: JavaHeapList) {
      const collecting = data?.items.some((x) => x.state === "collecting");
      ready = !!data?.consolePolicy;
      available = ready && !!data?.canConsole && !collecting;
      editable = ready && !!data?.canEditConsolePolicy;
      if (!ready || (!editable && (editor.open || (confirmDialog.open && !button("commit").hidden)))) {
        confirmDialog.close();
        editor.close();
        archive.close();
      }
      if (!ready) {
        recentRequest++;
        historyRequest++;
        loadedRevision = -1;
        el("live").replaceChildren();
        el("recent").replaceChildren();
        el("rows").replaceChildren();
      }

      message(
        "availability",
        !ready
          ? "策略加载失败，正在重试。"
          : collecting
            ? "正在生成 JVM 堆快照。"
            : !available
              ? "需要活动会话及当前范围的控制窗口执行权限。"
              : !editable
                ? "命令策略只读，修改需要当前范围的策略管理权限。"
                : "",
      );
      const policy = data?.consolePolicy;
      if (policy && policy.revision > saved.revision) {
        const editing = editor.open;
        saved = policy;
        if (!editing || !editable) loadDraft(saved);
        else {
          stale = true;
          message("saveError", "其他人已更新策略。请取消修改以加载最新名单，再重新编辑。");
        }
      }
      if (!editable && ready && readDraft().dirty) loadDraft(saved);
      update();
      if (historyOpen) render();
    },
  };
}
