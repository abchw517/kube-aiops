import { javaRuntimePaths } from "../../domain/diagnostic-routes.ts";
import type { JavaHeapList } from "../../api/generated.ts";
import { escapeHtml as h } from "../../components/html.ts";

const heapPath = /^\/(?:[A-Za-z0-9_-][A-Za-z0-9._-]*\/)*[A-Za-z0-9_-][A-Za-z0-9._-]*\.hprof$/;
const commands = ["jvm", "memory", "dashboard -n 1", "thread -n 3"];
const errors: Record<string, string> = {
  INVALID_COMMAND: "此命令或参数未获放行。heapdump 请使用「快照」入口。",
  INVALID_HEAP_REQUEST: "请输入带 .hprof 文件名的容器内绝对路径并确认。",
  INVALID_HEAP_PATH: "请输入带 .hprof 文件名的容器内绝对路径。",
  HEAP_PATH_UNAVAILABLE: "输出目录不可访问或文件已存在，请检查路径或更换文件名。",
  HEAP_FILE_UNAVAILABLE: "堆快照文件不可用，请检查输出目录、可用空间和会话状态。",
  HEAP_RUNNER_MISSING: "当前调试镜像缺少堆快照支持，请发布新版镜像后重新开会话。",
  SESSION_BUSY: "当前会话正在执行其他操作，请稍后重试。",
  SESSION_STATE_CONFLICT: "诊断会话当前不可执行。",
  JAVA_RUNTIME_POLICY_CHANGED: "默认路径已被更新。请重新打开此页签后保存。",
  FORBIDDEN: "当前账号缺少此操作的范围权限。",
};

function errorText(error: unknown): string {
  const apiError = error as { body?: { error?: { code?: string } }; status?: number } | null;
  return errors[apiError?.body?.error?.code ?? ""] ?? (apiError?.status === 401 ? "登录会话已过期。" : "操作未完成，请稍后重试。");
}

function validPath(input: HTMLInputElement): boolean {
  const path = input.value.trim();
  const valid = path.length <= 240 && heapPath.test(path);
  input.setCustomValidity(valid ? "" : "请填写容器内的绝对路径和 .hprof 文件名。");
  return valid;
}

export function renderHeapWorkspace(): string {
  return `<section class="panel java-session-card" data-java-heap hidden>
    <div class="java-session-heading"><h3>JVM 堆快照</h3><div class="java-row-actions">
      <a data-heap-policy class="button secondary">路径配置</a>
      <button class="button" data-heap-open type="button" disabled>快照</button>
    </div></div>
    <p class="muted" role="status" data-heap-notice></p>
    <details data-heap-files><summary>快照文件 <span data-heap-count></span></summary><div data-heap-items></div></details>
    <dialog class="java-runtime-dialog" data-heap-dialog aria-labelledby="heap-title">
      <h2 id="heap-title">生成 JVM 堆快照</h2>
      <p class="muted" data-heap-target></p>
      <form data-heap-form>
        <label>采集范围<select name="mode"><option value="live">仅存活对象</option><option value="all">全部对象</option></select></label>
        <label>目标容器内的输出路径<input name="path" required maxlength="240" placeholder="/tmp/dump.hprof"></label>
        <p class="muted">使用已有目录，包含 .hprof 文件名。已有文件需使用其他名称。</p>
        <p><code data-heap-command></code></p>
        <label class="java-create-ack"><input type="checkbox" name="confirmed" required> 我已了解堆快照会占用磁盘空间，并可能暂停 JVM</label>
        <p role="status" data-heap-form-status></p>
        <div class="java-row-actions">
          <button type="button" class="button secondary" data-heap-close>取消</button>
          <button type="submit" class="button">确认生成</button>
        </div>
      </form>
    </dialog>
  </section>
  <section class="panel java-session-card" data-java-console hidden>
    <details><summary>Arthas 控制窗口</summary>
      <p class="muted" data-console-status role="status"></p>
      <form data-console-form>
        <label>Arthas 命令<input name="command" maxlength="128" list="java-console-examples" autocomplete="off" required disabled></label>
        <datalist id="java-console-examples">${commands.map(command => `<option value="${command}"></option>`).join("")}</datalist>
        <div class="java-row-actions"><button class="button" type="submit" disabled>执行命令</button>
          <button type="button" class="button secondary" data-console-cancel hidden>停止等待</button></div>
      </form>
      <pre class="java-console-output" data-console-output tabindex="0" hidden></pre>
    </details>
  </section>`;
}

export async function bindHeapWorkspace(root: HTMLElement, id: string): Promise<void> {
  const heap = root.querySelector<HTMLElement>("[data-java-heap]");
  const consolePanel = root.querySelector<HTMLElement>("[data-java-console]");
  if (!heap || !consolePanel) return;
  const { apiClient, createOverviewClient, resolveApiBaseUrl } = await import("../../api/client.ts");
  const dialog = heap.querySelector<HTMLDialogElement>("[data-heap-dialog]");
  const form = heap.querySelector<HTMLFormElement>("[data-heap-form]");
  const formPath = form?.querySelector<HTMLInputElement>("[name=path]");
  const mode = form?.querySelector<HTMLSelectElement>("[name=mode]");
  const close = form?.querySelector<HTMLButtonElement>("[data-heap-close]");
  const submit = form?.querySelector<HTMLButtonElement>("[type=submit]");
  const open = heap.querySelector<HTMLButtonElement>("[data-heap-open]");
  const rail = heap.querySelector<HTMLDetailsElement>("[data-heap-files]");
  const list = heap.querySelector<HTMLElement>("[data-heap-items]");
  const count = heap.querySelector<HTMLElement>("[data-heap-count]");
  const policy = heap.querySelector<HTMLAnchorElement>("[data-heap-policy]");
  const target = heap.querySelector<HTMLElement>("[data-heap-target]");
  const commandPreview = heap.querySelector<HTMLElement>("[data-heap-command]");
  const status = heap.querySelector<HTMLElement>("[data-heap-notice]");
  const formStatus = form?.querySelector<HTMLElement>("[data-heap-form-status]");
  const consoleForm = consolePanel.querySelector<HTMLFormElement>("[data-console-form]");
  const consoleInput = consoleForm?.querySelector<HTMLInputElement>("[name=command]");
  const consoleSubmit = consoleForm?.querySelector<HTMLButtonElement>("[type=submit]");
  const consoleCancel = consoleForm?.querySelector<HTMLButtonElement>("[data-console-cancel]");
  const consoleStatus = consolePanel.querySelector<HTMLElement>("[data-console-status]");
  const consoleOutput = consolePanel.querySelector<HTMLElement>("[data-console-output]");
  if (!dialog || !form || !formPath || !mode || !close || !submit || !open || !rail || !list || !count ||
      !policy || !target || !commandPreview || !status || !formStatus || !consoleForm || !consoleInput ||
      !consoleSubmit || !consoleCancel || !consoleStatus || !consoleOutput) return;
  let latest: JavaHeapList | undefined;
  let request: AbortController | undefined;
  let saving = false;
  let timer: number | undefined;
  let sequence = 0;

  const sync = () => {
    const collecting = latest?.items.some(item => item.state === "collecting");
    open.disabled = !latest?.canCreate || Boolean(collecting) || saving;
    consoleInput.disabled = consoleSubmit.disabled = !latest?.canConsole || Boolean(collecting) || Boolean(request);
    consoleCancel.hidden = !request;
    consoleStatus.textContent = collecting ? "正在生成 JVM 堆快照。" : latest?.canConsole
      ? "可执行 jvm、memory、dashboard -n 1 和 thread -n 3。"
      : "需要活动会话及当前范围的控制窗口执行权限。";
  };

  const refresh = async () => {
    if (!heap.isConnected) return;
    window.clearTimeout(timer);
    const current = ++sequence;
    try {
      const data = await apiClient.listJavaHeaps({ id });
      if (!heap.isConnected || current !== sequence) return;
      heap.hidden = consolePanel.hidden = false;
      if (JSON.stringify(latest) === JSON.stringify(data)) return;
      latest = data;
      count.textContent = String(data.items.length);
      list.innerHTML = data.items.length ? data.items.map(file => {
        const state = file.state === "collecting" ? "正在生成" : file.state === "ready" ? "已生成" : "生成失败";
        const url = `${resolveApiBaseUrl().replace(/\/$/, "")}/api/v1/diagnostics/java/sessions/${encodeURIComponent(id)}/heap-snapshots/${encodeURIComponent(file.id)}/download`;
        const filename = file.path.split("/").at(-1) ?? "dump.hprof";
        const download = file.state === "ready" && data.canDownload
          ? `<a class="button secondary" href="${h(url)}" download="${h(filename)}">下载 HPROF</a>`
          : file.state === "ready" ? '<span class="muted">下载需要活动会话及当前范围的下载权限</span>' : "";
        return `<article class="java-heap-item"><b>${state}</b> · ${file.live ? "仅存活对象" : "全部对象"}
          <p><code>${h(file.path)}</code></p><p class="muted">${h(new Date(file.createdAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }))}${file.size ? ` · ${file.size.toLocaleString()} 字节` : ""}</p>
          ${file.errorCode ? `<p class="muted">${h(errors[file.errorCode] ?? "生成失败")}</p>` : ""}${download}</article>`;
      }).join("") : '<p class="muted">当前会话暂无堆快照。</p>';
      status.textContent = data.items.some(item => item.state === "collecting") ? "正在生成堆快照…" : "";
    } catch (error) {
      if (!heap.isConnected || current !== sequence) return;
      latest = undefined;
      status.textContent = errorText(error);
    } finally {
      if (heap.isConnected && current === sequence) {
        sync();
        timer = window.setTimeout(() => void refresh(), latest?.items.some(item => item.state === "collecting") ? 1300 : 7500);
      }
    }
  };

  const preview = () => {
    validPath(formPath);
    commandPreview.textContent = `heapdump ${mode.value === "live" ? "--live " : ""}${formPath.value.trim()}`;
  };
  form.addEventListener("input", preview);
  open.addEventListener("click", () => {
    form.reset();
    formPath.value = latest?.defaultPath ?? "/tmp/dump.hprof";
    formStatus.textContent = "";
    preview();
    dialog.showModal();
  });
  close.addEventListener("click", () => dialog.close());
  dialog.addEventListener("cancel", event => { if (saving) event.preventDefault(); });
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (saving || !form.reportValidity()) return;
    saving = submit.disabled = close.disabled = true;
    formStatus.textContent = "正在提交…";
    try {
      await apiClient.createJavaHeap({ id, body: {
        path: formPath.value.trim(), live: mode.value === "live", confirmed: true,
      } });
      dialog.close();
      rail.open = true;
      void refresh();
    } catch (error) {
      formStatus.textContent = errorText(error);
    } finally {
      saving = submit.disabled = close.disabled = false;
    }
  });
  consoleCancel.addEventListener("click", () => request?.abort());
  consoleForm.addEventListener("submit", async event => {
    event.preventDefault();
    if (request || !latest?.canConsole) return;
    const command = consoleInput.value.trim();
    request = new AbortController();
    const { signal } = request;
    sync();
    consoleOutput.hidden = false;
    consoleOutput.textContent = `arthas> ${command}\n执行中…`;
    try {
      const { output } = await createOverviewClient(signal).runJavaConsole({ id, body: { command } });
      consoleOutput.textContent = `arthas> ${command}\n${output}`;
    } catch (error) {
      consoleOutput.textContent = `arthas> ${command}\n${signal.aborted ? "已停止等待输出。" : errorText(error)}`;
    } finally {
      request = undefined;
      sync();
    }
  });
  try {
    const { session } = await apiClient.getJavaRuntimeSessionStatus({ id });
    const { cluster, namespace, pod, container } = session.target;
    policy.href = `${javaRuntimePaths.policy}?${new URLSearchParams({ cluster, namespace, tab: "heap" })}`;
    target.textContent = `${cluster} / ${namespace} · ${pod} / ${container}`;
  } catch {
    // The session view already reports status failures.
  }
  await refresh();
}

export async function bindHeapPath(panel: HTMLElement, scope: { cluster: string; namespace: string }): Promise<void> {
  const editor = panel.querySelector<HTMLElement>("[data-heap-path-editor]");
  const notice = panel.querySelector<HTMLElement>("[data-heap-path-status]");
  if (!editor || !notice) return;
  editor.replaceChildren();
  if (!scope.namespace) {
    notice.textContent = "选择授权的命名空间后查看默认路径。";
    return;
  }
  notice.textContent = "正在读取默认路径…";
  try {
    const { apiClient } = await import("../../api/client.ts");
    const current = await apiClient.getJavaHeapPath(scope);
    if (!editor.isConnected) return;
    notice.textContent = "";
    if (!current.canEdit) {
      editor.innerHTML = `<p><code>${h(current.path)}</code></p><p class="muted">修改需要快照路径管理权限。</p>`;
      return;
    }
    editor.innerHTML = `<form class="java-create-form">
      <label>默认输出路径<input name="path" maxlength="240" required value="${h(current.path)}"></label>
      <button class="button" type="submit">保存默认路径</button></form>`;
    const form = editor.querySelector("form");
    const input = form?.querySelector<HTMLInputElement>("[name=path]");
    const submit = form?.querySelector("button");
    if (!form || !input || !submit) return;
    let revision = current.revision;
    input.addEventListener("input", () => validPath(input));
    form.addEventListener("submit", async event => {
      event.preventDefault();
      if (submit.disabled || !validPath(input)) {
        input.reportValidity();
        return;
      }
      submit.disabled = true;
      try {
        const saved = await apiClient.saveJavaHeapPath({ ...scope, body: { path: input.value.trim(), revision } });
        revision = saved.revision;
        input.value = saved.path;
        notice.textContent = "默认路径已保存。";
      } catch (error) {
        notice.textContent = errorText(error);
      } finally {
        submit.disabled = false;
      }
    });
  } catch (error) {
    notice.textContent = errorText(error);
  }
}
