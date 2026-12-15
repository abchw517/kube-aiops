import { createOverviewClient } from "../../api/client.ts";
import { ApiError } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";
import {
  availableSkills,
  modules,
  routeQuestion,
  skills,
  targetSkill,
  type AgentScope,
  type AssistantAccess,
  type Conversation,
  type Skill,
  type Target,
  type Turn,
} from "../../domain/assistant-skills.ts";
import { failure, queryAgent } from "./agent-data.ts";
import { glyph, ic, mascot } from "./agent-art.ts";

const button = (action: string, content: string, cls = "", attrs = "") =>
  `<button type="button" data-da="${h(action)}" class="${cls}" ${attrs}>${content}</button>`;
const icon = (action: string, name: string, label: string, attrs = "") =>
  button(action, ic(name, 18), "icon", `title="${label}" aria-label="${label}" ${attrs}`);
const scopeLabel = (s: AgentScope) => [s.cluster, s.namespace].filter(Boolean).join(" / ") || "全部授权范围";
function shell() {
  return `<div class="between ahead"><h2 class="row" id="assistant-title"><span class="blue">${ic("star", 23)}</span>诊断助手</h2>
  <div class="row tools">${button("new", `${ic("plus", 16)}新对话`, "new", 'aria-label="新对话"')}${icon("history", "history", "历史对话")}${icon("expand", "expand", "全屏")}${icon("close", "x", "关闭助手", "data-close-wiki-ask")}</div></div>
  <div class="da-feed"><div class="da-home"></div><div class="da-dialogue" role="log" aria-label="对话记录" aria-live="polite"></div></div>
  <form data-wiki-ask class="bottom">
    <div class="row scope"></div><p class="da-status" role="status"></p>
    <div class="composer"><textarea name="question" required aria-label="输入问题" maxlength="2000" rows="2"></textarea>
    <div class="between"><div class="row da-mode"></div><button class="send" type="submit" aria-label="发送" title="发送（Enter）">${ic("up", 20)}</button></div></div>
    <div class="note">AI 生成内容仅供参考 · 请核对原始证据</div>
  </form><div class="da-layer" hidden></div>`;
}

function card(turn: Turn, index: number, allowed: Skill[]) {
  const { answer, skill, question, target } = turn;
  const title =
    answer.channel === "wiki" ? "运维知识问答" : answer.channel === "finding" ? "诊断追问" : skills[skill][1];
  const items =
    answer.choices
      ?.map((item, j) => {
        const content = `<span class="grow"><b>${h(item.label)}</b>${item.note ? `<small>${h(item.note)}</small>` : ""}</span>${ic("right", 15)}`;
        return item.href
          ? `<a class="pick" href="${h(item.href)}">${content}</a>`
          : button(`choice:${index}:${j}`, content, "pick");
      })
      .join("") ?? "";
  const next = (answer.follow ?? []).filter((k) => allowed.includes(k) && k !== skill);
  return `<div class="me">${h(question)}</div><div class="reply">
    <div class="row by"><span class="blue">${ic("star", 19)}</span><b>${h(title)}</b><small>${h(answer.scopeLabel ?? target?.id)}</small></div>
    <div class="result"><p>${h(answer.text)}</p>${answer.original ? `<details class="original"><summary>原始诊断说明</summary><p>${h(answer.original)}</p></details>` : ""}${items}</div>
    ${answer.evidence ? `<details class="evidence" open><summary>关联证据</summary>${answer.evidence}</details>` : ""}
    <div class="row next wrap">${next.map((k) => button(`run:${k}`, skills[k][1] + ic("arrow", 12))).join("")}
    ${button(`copy:${index}`, `${ic("copy", 14)}复制`)}</div>
  </div>`;
}

function filterSignals(el: Element) {
  for (const source of ["prometheus", "victorialogs"]) {
    const section = el.querySelector<HTMLElement>(`details[data-evidence-source="${source}"]`);
    const rows = section?.querySelectorAll<HTMLElement>(".evidence-signal");
    if (!section || !rows?.length) continue;
    const label = document.createElement("label");
    label.className = "search";
    const field = document.createElement("input");
    field.type = "search";
    field.placeholder = source === "prometheus" ? "筛选指标名称或对象" : "筛选日志关键字";
    field.setAttribute("aria-label", field.placeholder);
    const total = document.createElement("small");
    label.append(field, total);
    field.oninput = () => {
      let count = 0;
      const q = field.value.trim().toLowerCase();
      for (const row of rows) {
        row.hidden = !row.textContent?.toLowerCase().includes(q);
        if (!row.hidden) count++;
      }
      total.textContent = `${count}/${rows.length}`;
    };
    section.querySelector("summary")?.after(label);
  }
}

export function mountAgent(root: HTMLElement, access: AssistantAccess, initial?: Target) {
  const entry = document.createElement("div");
  entry.className = "portal-ai-assistant";
  entry.innerHTML = `<button type="button" class="button ai-assistant-trigger" data-open-wiki-ask aria-haspopup="dialog" aria-expanded="false">${ic("star", 17)}诊断助手</button>`;
  (root.querySelector(".page-intro") ?? root).append(entry);
  const dialog = document.createElement("dialog");
  dialog.className = "ai-assistant-drawer";
  dialog.setAttribute("aria-labelledby", "assistant-title");
  dialog.innerHTML = shell();
  (root.querySelector(".portal-console") ?? root).append(dialog);
  const get = <T extends HTMLElement = HTMLElement>(selector: string) => {
    const el = dialog.querySelector<T>(selector);
    if (!el) throw new Error(`Missing assistant control ${selector}`);
    return el;
  };
  const field = get<HTMLTextAreaElement>("textarea"),
    send = get<HTMLButtonElement>(".send"),
    form = get<HTMLFormElement>("form");
  const log = get(".da-dialogue"),
    home = get(".da-home"),
    feed = get(".da-feed"),
    sheet = get(".da-layer"),
    status = get(".da-status");
  const trigger = entry.querySelector("button") as HTMLButtonElement;
  const params = new URLSearchParams(location.hash.split("?")[1]);
  const cluster = params.get("clusterId") || params.get("cluster");
  const pageScope: AgentScope =
    cluster && cluster !== "*" ? { cluster, namespace: params.get("namespace") || undefined } : {};
  let thread: Conversation = {
    scope: initial ? { cluster: initial.cluster, namespace: initial.namespace } : pageScope,
    target: initial,
    mode: "Agent",
    turns: [],
  };
  let selected: Skill | undefined;
  let group = 0,
    offset = 0;
  const history: Conversation[] = [];
  let pending: AbortController | undefined, loading: AbortController | undefined;
  let opener: HTMLElement = trigger;
  const lifetime = new AbortController();
  const allowed = () => availableSkills(access, thread.mode);
  function updateSend() {
    send.disabled = !pending && !field.value.trim();
    send.type = pending ? "button" : "submit";
    send.title = pending ? "停止等待" : "发送（Enter）";
    send.setAttribute("aria-label", pending ? "停止等待" : "发送");
    send.innerHTML = ic(pending ? "stop" : "up", 20);
  }
  function controls() {
    const target = thread.target;
    get(".scope").innerHTML =
      (thread.mode === "Agent"
        ? button(
            "scope",
            `${ic("cube", 14)}<span>${h(scopeLabel(thread.scope))}</span>${ic("down", 12)}`,
            "chip active",
          )
        : "") +
      button("skills", ic("layers", 14) + (selected ? skills[selected][1] : "选择技能") + ic("down", 12), "chip") +
      (selected ? button("deselect", ic("x", 13), "chip", 'aria-label="取消技能"') : "") +
      (target
        ? button(
            "clear",
            `${ic("doc", 14)}<span>${h(target.title)}</span>${ic("x", 13)}`,
            "chip active",
            'data-assistant-context data-assistant-clear title="清除诊断上下文"',
          )
        : "");
    get(".da-mode").innerHTML = (access.wiki ? ["Agent", "Chat"] : ["Agent"])
      .map((m) =>
        button(
          `mode:${m}`,
          ic(m === "Agent" ? "star" : "chat", 14) + m,
          thread.mode === m ? "active" : "",
          `aria-pressed="${thread.mode === m}"`,
        ),
      )
      .join("");
    field.placeholder = selected
      ? skills[selected][2]
      : thread.mode === "Chat"
        ? "向运维知识库提问…"
        : target?.kind === "finding" && target.chat
          ? "围绕当前诊断继续追问…"
          : "描述问题，或输入 / 选择技能…";
    updateSend();
  }
  function suggestions() {
    const keys = allowed().filter((k) => skills[k][0] === group);
    const hasFinding = thread.target?.kind === "finding" && thread.target.chat && access.chat && group === 0;
    const prompts = hasFinding
      ? ["当前证据说明了什么？", "接下来要核对哪些证据？", "如何验证可能的原因？"]
      : keys.map((k) => skills[k][2]);
    const order = prompts.map((_, i) => (i + offset) % prompts.length).slice(0, 3);
    return `<div class="da-suggest">
      <div class="between minor">${group === 0 ? "你可以这样问" : `${modules[group]} · 推荐问题`}
      ${prompts.length > 1 ? button("swap", `${ic("refresh", 14)}换一换`) : ""}</div>
      <div ${hasFinding ? "data-assistant-finding-prompts" : "data-assistant-general-prompts"}>${order.map((i) => button(hasFinding ? "prompt" : `run:${keys[i]}`, ic("chat", 16) + h(prompts[i]) + ic("arrow", 15), "prompt", "data-assistant-prompt")).join("")}</div></div>`;
  }
  function welcome() {
    const groups = [...new Set(allowed().map((k) => skills[k][0]))];
    if (!groups.some((n) => n === group)) group = groups[0] ?? 0;
    const tiles = [...groups.filter((g) => g < 5), 5];
    home.innerHTML = `<div class="hero">${mascot}<div><div class="hello">你好，我是<span>诊断助手</span></div>
      <p>${thread.mode === "Agent" ? "帮你排查故障、分析告警、查看证据" : "基于已发布的运维知识回答问题"}</p></div></div>
      <div data-assistant-knowledge>${
        thread.mode === "Agent"
          ? `<div class="between minor">常用模块${button("skills", `全部技能${ic("right", 13)}`)}</div>
      <div class="tiles">${tiles.map((g) => button(g === 5 ? "skills" : `module:${g}`, glyph(g) + modules[g], `tile ${g === group ? "selected" : ""}`, `aria-pressed="${g === group}"`)).join("")}</div>`
          : `<div class="result row">${glyph(4)}<div><b>运维知识问答</b><p class="sub">仅查询已授权的知识文档，不带入诊断记录。</p></div></div>`
      }
      ${suggestions()}</div>`;
  }
  function draw() {
    home.hidden = thread.turns.length > 0;
    if (home.hidden) home.replaceChildren();
    else welcome();
    log.innerHTML = thread.turns.map((turn, i) => card(turn, i, allowed())).join("");
    for (const [i, el] of [...log.querySelectorAll(".reply")].entries()) {
      filterSignals(el);
      const key = thread.turns[i]?.skill;
      const source = key === "metrics" ? "prometheus" : key === "logs" ? "victorialogs" : undefined;
      if (source) el.querySelector<HTMLDetailsElement>(`[data-evidence-source="${source}"]`)?.setAttribute("open", "");
    }
    controls();
    const last = log.querySelector<HTMLElement>(".me:nth-last-child(2)");
    feed.scrollTop = last ? last.offsetTop - 12 : 0;
  }
  function back() {
    loading?.abort();
    loading = undefined;
    sheet.replaceChildren();
    sheet.hidden = true;
    feed.inert = false;
    form.inert = false;
  }
  function panel(title: string, body: string) {
    back();
    sheet.hidden = false;
    feed.inert = true;
    form.inert = true;
    sheet.innerHTML = `<div class="between layer-bar"><div class="row">${icon("back", "left", "返回对话")}<h2>${title}</h2></div>${icon("back", "x", "关闭面板")}</div><div class="layer-body">${body}</div>`;
    sheet.querySelector("button")?.focus();
  }
  function catalog() {
    panel(
      "模块与技能",
      `<label class="search">${ic("search")}<input type="search" placeholder="搜索模块、技能或问题" aria-label="搜索技能"></label><div class="options"></div>`,
    );
    const input = get<HTMLInputElement>(".search input");
    const render = () => {
      const q = input.value.trim().toLowerCase();
      get(".options").innerHTML =
        modules
          .map((name, g) => {
            const keys = allowed().filter(
              (k) => skills[k][0] === g && (name + skills[k].slice(1).join(" ")).toLowerCase().includes(q),
            );
            return keys.length
              ? `<h3 class="category">${glyph(g, "catalog")}${name}<small>${keys.length}</small></h3>${keys.map((k) => button(`choose:${k}`, `<span class="grow"><b>${skills[k][1]}</b><small>${skills[k][2]}</small></span>${ic(k === selected ? "check" : "right", 15)}`, "pick")).join("")}`
              : "";
          })
          .join("") || '<div class="empty">没有匹配的技能</div>';
    };
    input.oninput = render;
    render();
    input.focus();
  }
  function stop() {
    if (pending) {
      pending.abort();
      pending = undefined;
      status.textContent = "已停止等待，问题已保留。";
      updateSend();
    }
  }
  function reset(scope: AgentScope, mode: Conversation["mode"] = "Agent", target?: Target, save = true) {
    stop();
    back();
    if (save && thread.turns.length) {
      history.unshift(thread);
      history.splice(20);
    }
    thread = { scope, mode, target, turns: [] };
    field.value = "";
    selected = undefined;
    status.textContent = "";
    group = mode === "Agent" ? 0 : 4;
    offset = 0;
    draw();
  }
  function historyPanel() {
    const items = history
      .map((t, i) =>
        button(
          `restore:${i}`,
          `${ic("chat")}<span class="grow"><b>${h(t.turns[0]?.question.slice(0, 65))}</b><small>${t.mode} · ${h(scopeLabel(t.scope))} · ${t.turns.length} 轮</small></span>${ic("right", 15)}`,
          "pick",
        ),
      )
      .join("");
    panel(
      "历史对话",
      `<small>仅在当前页面保留，离开后清除。</small>${items || '<div class="empty">新建对话后，可在此恢复上一段对话。</div>'}`,
    );
  }
  async function scopePanel(java: boolean, question?: string, key?: Skill) {
    panel(
      java ? "选择 Arthas 授权范围" : "选择诊断范围",
      `<p class="sub">切换范围将新建对话，仅显示获授权的资源。</p>
      <label class="field">集群<select class="cluster" disabled></select></label>
      <label class="field">命名空间<select class="namespace" disabled></select></label>
      <p class="loading" role="status">正在读取授权范围…</p>
      <div class="between">${button("clear", "清除上下文", "btn")}<button type="button" class="btn primary apply" disabled>${question ? "应用并查询" : "应用范围"}</button></div>`,
    );
    const c = get<HTMLSelectElement>(".cluster"),
      n = get<HTMLSelectElement>(".namespace"),
      apply = get<HTMLButtonElement>(".apply"),
      info = get(".loading");
    const controller = new AbortController();
    loading = controller;
    const makeClient = () => createOverviewClient(AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]));
    const init = (el: HTMLSelectElement, values: { value: string; label: string }[], value?: string) => {
      el.replaceChildren(
        new Option(java ? "请选择" : "全部授权范围", ""),
        ...values.map((i) => new Option(i.label, i.value)),
      );
      if (value && values.some((v) => v.value === value)) el.value = value;
      el.disabled = false;
    };
    let serial = 0;
    const update = () => {
      apply.disabled = (java && (!c.value || !n.value)) || (key === "owner" && !c.value);
    };
    const namespaces = async () => {
      const id = ++serial;
      init(n, []);
      n.disabled = true;
      apply.disabled = true;
      info.textContent = "";
      if (!c.value) {
        update();
        return;
      }
      info.textContent = "正在读取命名空间…";
      try {
        const client = makeClient();
        const result = java
          ? await client.listJavaRuntimeNamespaces({ cluster: c.value, purpose: key === "jlog" ? "audit" : undefined })
          : await client.listNamespaces({ cluster: c.value });
        if (controller.signal.aborted || id !== serial) return;
        init(
          n,
          result.items.map((x) => ({ value: x.name, label: x.name })),
          thread.scope.cluster === c.value ? thread.scope.namespace : undefined,
        );
        info.textContent = result.items.length ? "" : "当前集群暂无可选命名空间。";
        update();
      } catch (error) {
        if (id === serial && !controller.signal.aborted) info.textContent = failure(error);
      }
    };
    c.onchange = () => void namespaces();
    n.onchange = update;
    apply.onclick = () => {
      const scope = { cluster: c.value || undefined, namespace: n.value || undefined };
      if (scope.cluster !== thread.scope.cluster || scope.namespace !== thread.scope.namespace) reset(scope);
      else back();
      if (question && key) void run(question, key);
    };
    try {
      const client = makeClient();
      const clusters = java ? await client.listJavaRuntimeClusters() : await client.listClusters();
      if (controller.signal.aborted) return;
      init(
        c,
        clusters.items.map((x) => ({ value: x.id, label: x.name === x.id ? x.name : `${x.name}（${x.id}）` })),
        thread.scope.cluster,
      );
      await namespaces();
    } catch (error) {
      if (!controller.signal.aborted) info.textContent = failure(error);
    }
  }
  async function run(question: string, key?: Skill) {
    if (pending || !question || !dialog.open) return;
    const id = routeQuestion(question, thread, key);
    if (id === "unsupported") {
      status.textContent = "助手不会执行资源变更，请在对应工作台操作。";
      return;
    }
    if (id !== "ask") {
      if (!allowed().includes(id)) {
        status.textContent = "当前账号未开通此功能。";
        return;
      }
      const java = skills[id][0] === 2;
      if ((java && (!thread.scope.cluster || !thread.scope.namespace)) || (id === "owner" && !thread.scope.cluster)) {
        await scopePanel(java, question, id);
        return;
      }
    }
    const task = new AbortController();
    pending = task;
    const signal = AbortSignal.any([lifetime.signal, task.signal, AbortSignal.timeout(180000)]);
    const current = thread;
    field.value = question;
    selected = key;
    controls();
    status.textContent = "正在查询，请稍候…";
    try {
      const answer = await queryAgent(current, question, id, access, signal);
      if (task !== pending || thread !== current || !dialog.open || !dialog.isConnected) return;
      signal.throwIfAborted();
      thread.turns.push({ question, skill: id === "ask" ? "kb" : id, target: thread.target, answer });
      if (thread.turns.length > 30) thread.turns.shift();
      if (field.value === question) field.value = "";
      selected = undefined;
      status.textContent = "";
      draw();
    } catch (error) {
      if (task !== pending || !dialog.open) return;
      if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
        history.length = 0;
        reset({}, "Agent", undefined, false);
      }
      status.textContent = failure(error);
    } finally {
      if (task === pending) {
        pending = undefined;
        updateSend();
      }
    }
  }
  function open(el: HTMLElement) {
    opener = el;
    if (!dialog.open) {
      if (matchMedia("(max-width:760px)").matches) dialog.showModal();
      else dialog.show();
    }
    trigger.setAttribute("aria-expanded", "true");
    field.focus({ preventScroll: true });
  }
  function close() {
    stop();
    back();
    dialog.close();
    trigger.setAttribute("aria-expanded", "false");
    if (opener.isConnected) opener.focus({ preventScroll: true });
  }
  function bindTarget(target: Target) {
    reset({ cluster: target.cluster || undefined, namespace: target.namespace }, "Agent", target);
    if (target.kind === "alertmanager" || target.kind === "webhook" || target.kind === "zabbix") {
      selected = targetSkill(target);
      field.value = `调查告警「${target.title}」`;
      controls();
    } else void run(`查看「${target.title}」的诊断证据`, targetSkill(target));
  }
  trigger.onclick = () => (dialog.open ? close() : open(trigger));
  const detail = root.querySelector<HTMLElement>("[data-findings-assistant]");
  if (detail && initial)
    detail.onclick = () => {
      if (thread.target !== initial)
        reset({ cluster: initial.cluster, namespace: initial.namespace }, "Agent", initial);
      open(detail);
    };
  root.addEventListener(
    "assistant-record",
    (e) => {
      if (!(e instanceof CustomEvent) || !(e.target instanceof HTMLElement)) return;
      open(e.target);
      bindTarget(e.detail as Target);
    },
    { signal: lifetime.signal },
  );
  form.onsubmit = (e) => {
    e.preventDefault();
    void run(field.value.trim(), selected);
  };
  send.onclick = (e) => {
    if (pending) {
      e.preventDefault();
      stop();
    }
  };
  field.oninput = () => {
    if (field.value === "/" && !pending) {
      field.value = "";
      catalog();
    }
    updateSend();
  };
  field.onkeydown = (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      if (!pending) form.requestSubmit();
    }
  };
  dialog.oncancel = (e) => {
    e.preventDefault();
    if (!sheet.hidden) back();
    else close();
  };
  dialog.onkeydown = (e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      if (!sheet.hidden) {
        back();
        field.focus();
      } else close();
    }
  };
  dialog.onclick = (e) => {
    const el = e.target instanceof Element ? e.target.closest<HTMLButtonElement>("[data-da]") : null;
    if (!el?.dataset.da) return;
    const [action = "", value, sub] = el.dataset.da.split(":");
    const n = Number(value),
      k = value as Skill;
    if (pending && !["clear", "close", "expand", "new", "mode", "scope"].includes(action)) return;
    switch (action) {
      case "close":
        close();
        break;
      case "expand": {
        const full = dialog.classList.toggle("expanded");
        el.title = full ? "还原窗口" : "全屏";
        el.setAttribute("aria-label", el.title);
        el.innerHTML = ic(full ? "shrink" : "expand", 18);
        break;
      }
      case "history":
        historyPanel();
        break;
      case "restore": {
        const prev = history.splice(n, 1)[0];
        if (prev) {
          reset({});
          thread = prev;
          draw();
        }
        break;
      }
      case "new":
        reset(thread.scope, thread.mode);
        field.focus();
        break;
      case "clear":
        reset({}, "Agent", undefined, false);
        field.focus();
        break;
      case "mode":
        if (value !== thread.mode) reset(value === "Chat" ? {} : pageScope, value === "Chat" ? "Chat" : "Agent");
        break;
      case "module":
        group = n;
        offset = 0;
        selected = undefined;
        field.value = "";
        draw();
        break;
      case "swap":
        offset += 1;
        welcome();
        break;
      case "prompt":
        field.value = el.textContent?.trim() ?? "";
        field.focus();
        updateSend();
        break;
      case "run":
        void run(skills[k][2], k);
        break;
      case "skills":
        catalog();
        break;
      case "scope":
        stop();
        void scopePanel(group === 2 || (!!selected && skills[selected][0] === 2), undefined, selected);
        break;
      case "back":
        back();
        field.focus();
        break;
      case "choose":
        selected = k;
        group = skills[k][0];
        field.value = skills[k][2];
        back();
        draw();
        field.focus();
        field.select();
        break;
      case "deselect":
        selected = undefined;
        field.value = "";
        controls();
        field.focus();
        break;
      case "choice": {
        const choice = thread.turns[n]?.answer.choices?.[Number(sub)];
        if (!choice?.target || !choice.skill) return;
        const t = choice.target;
        if (
          thread.target &&
          (t.kind !== thread.target.kind ||
            t.cluster !== thread.target.cluster ||
            t.id !== thread.target.id ||
            t.sourceId !== thread.target.sourceId)
        ) {
          reset({ cluster: t.cluster || undefined, namespace: t.namespace }, "Agent", t);
        } else {
          thread.target = t;
          thread.scope = { cluster: t.cluster || undefined, namespace: t.namespace };
        }
        void run(`${skills[choice.skill][1]} · ${t.title}`, choice.skill);
        break;
      }
      case "copy": {
        const text = thread.turns[n]?.answer.text;
        if (text && navigator.clipboard)
          void navigator.clipboard.writeText(text).then(
            () => {
              el.textContent = "已复制";
            },
            () => {
              status.textContent = "请手动选择并复制内容。";
            },
          );
        else status.textContent = "请手动选择并复制内容。";
        break;
      }
    }
  };
  draw();
  return () => {
    lifetime.abort();
    stop();
    loading?.abort();
    history.length = 0;
    thread.turns.length = 0;
    dialog.remove();
    entry.remove();
  };
}
