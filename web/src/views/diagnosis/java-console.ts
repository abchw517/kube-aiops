import type { JavaConsolePolicy, JavaHeapList } from "../../api/generated.ts";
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
<details open>
<summary class="windowTitle">Arthas 控制窗口</summary>
<div class="ctx">${icon("cube")}<span class="pod" id="jc-target"></span><span class="pill" id="jc-session"></span><button id="jc-jump" class="btn">${icon("shield")}命令策略</button></div>
<div class="grid">
<div class="left">
<section class="card command" id="jc-control">
<div class="between"><div class="row title">${icon("terminal")}<h2>Arthas 命令</h2></div><div class="pill" id="jc-decision" role="status"></div></div>
<form id="jc-form" data-console-form><div class="prompt">${icon("chevron")}<input id="jc-cmd" name="command" maxlength="2048" aria-label="Arthas 命令" value="memory" placeholder="输入 Arthas 命令及参数" autocomplete="off" spellcheck="false"><button class="btn primary" id="jc-run" type="submit" disabled>${icon("play")}执行命令</button></div></form>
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
<aside id="jc-policy" class="card policy" aria-label="命令策略">
<div class="between"><div class="row title">${icon("shield")}<h2>命令策略</h2></div><button class="link" id="jc-reset">${icon("reset")}恢复默认</button></div>
<p id="jc-scope" class="tagline"></p><div id="jc-summary" class="summary" role="status"></div>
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
<div class="preview" id="jc-preview" aria-live="polite" hidden></div>
<p class="error" id="jc-saveError" role="alert" hidden></p><div class="actions row"><button class="btn" id="jc-cancel" disabled>取消修改</button><button class="btn primary" id="jc-save" disabled>保存策略</button></div>
</aside>
</div>
</details><div id="jc-toast" hidden role="status"></div></section>`;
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
    const changed = sides.some((side) => {
      const field = side === "black" ? "blacklist" : "whitelist";
      return next[field].length !== saved[field].length || next[field].some((key) => !saved[field].includes(key));
    });
    return { next, invalid, changed, dirty: typing || changed || invalid || draft.revision !== saved.revision };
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
      ? `<div class="row"><span class="dot"></span><strong>当前生效 · ${live.name}</strong></div><p>${live.detail}</p>`
      : "无法读取命令策略，已暂停执行。";
    const { next, invalid, changed, dirty } = readDraft();
    const lock = !editable || saving;
    button("save").disabled = lock || stale || invalid || !changed;
    button("save").textContent = saving ? "保存中…" : "保存策略";
    button("cancel").disabled = saving || !dirty;
    button("reset").disabled =
      lock || (!draft.blacklist.length && !draft.whitelist.length && !input("black").value && !input("white").value);
    all.disabled = lock;
    all.checked = draft.blacklist.includes("ALL");
    for (const side of sides) input(side).disabled = lock;
    for (const b of root.querySelectorAll<HTMLButtonElement>(".token button")) b.disabled = lock;
    const preview = el("preview");
    preview.hidden = !dirty;
    if (!dirty) return;
    const after = describePolicy(next),
      test = consoleDecision(cmd.value, next);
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
  button("reset").onclick = () => {
    loadDraft(empty(saved.revision));
    toast(button("save").disabled ? "已恢复默认" : "请保存策略以恢复默认放行");
  };
  button("cancel").onclick = () => {
    loadDraft(saved);
    toast("已取消修改");
  };
  button("save").onclick = async () => {
    if (button("save").disabled) return;
    const { next } = readDraft();
    saving = true;
    update();
    try {
      const { apiClient } = await import("../../api/client.ts");
      const result = await apiClient.saveJavaConsolePolicy({ id, body: next });
      if (result.revision >= saved.revision) saved = result;
      loadDraft(saved);
      toast("命令策略已保存");
      if (root.clientWidth <= 850) el("control").scrollIntoView({ block: "start" });
    } catch (err) {
      message("saveError", errorText(err));
    } finally {
      saving = false;
      update();
      refresh();
    }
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
    target(cluster: string, namespace: string, pod: string, container: string) {
      el("target").textContent = [cluster, namespace, pod, container].join(" / ");
      el("scope").textContent = `适用范围 · ${cluster} / ${namespace}`;
    },
    sync(data?: JavaHeapList) {
      const collecting = data?.items.some((x) => x.state === "collecting");
      ready = !!data?.consolePolicy;
      available = ready && !!data?.canConsole && !collecting;
      editable = ready && !!data?.canEditConsolePolicy;
      el("session").textContent = available ? "会话已连接" : collecting ? "正在生成快照" : "当前不可执行";
      el("session").className = `pill${available ? "" : " neutral"}`;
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
        const wasDirty = readDraft().dirty;
        saved = policy;
        if (!wasDirty || !editable) loadDraft(saved);
        else {
          stale = true;
          message("saveError", "其他人已更新策略。请取消修改以加载最新名单，再重新编辑。");
        }
      }
      if (!editable && ready) loadDraft(saved);
      update();
      if (historyOpen) render();
    },
  };
}
