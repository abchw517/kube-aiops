import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

const profile = await mkdtemp(join(tmpdir(), "java-runtime-session-"));
const browser = spawn(process.env.JAVA_RUNTIME_BROWSER_BIN, [
  "--headless=new", "--no-sandbox", "--disable-dev-shm-usage", "--ignore-certificate-errors",
  "--remote-debugging-port=0", `--user-data-dir=${profile}`, "about:blank",
], { stdio: ["ignore", "ignore", "ignore"] });
let socket;
try {
  let endpoint;
  for (let attempt = 0; attempt < 120 && !endpoint; attempt++) {
    try {
      const [port] = (await readFile(join(profile, "DevToolsActivePort"), "utf8")).split("\n");
      const pages = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
      endpoint = pages.find((page) => page.type === "page")?.webSocketDebuggerUrl;
    } catch {
      await delay(100);
    }
  }
  assert.ok(endpoint, "Chrome DevTools endpoint did not start");
  socket = new WebSocket(endpoint);
  await once(socket, "open");
  let nextID = 0;
  const pending = new Map();
  socket.addEventListener("message", ({ data }) => {
    const reply = JSON.parse(data);
    const handler = pending.get(reply.id);
    if (!handler) return;
    pending.delete(reply.id);
    handler(reply);
  });
  function send(method, params) {
    return new Promise((resolve, reject) => {
      const id = ++nextID;
      const timer = setTimeout(() => {
        pending.delete(id);
        reject(new Error(`CDP timed out: ${method}`));
      }, 5000);
      pending.set(id, (reply) => {
        clearTimeout(timer);
        if (reply.error) reject(new Error(reply.error.message));
        else resolve(reply.result);
      });
      socket.send(JSON.stringify({ id, method, params }));
    });
  }
  async function evaluate(expression) {
    const response = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
    if (response.exceptionDetails) throw new Error(response.exceptionDetails.exception?.description ?? "Evaluation failed");
    return response.result.value;
  }
  async function until(expression) {
    const deadline = Date.now() + 10_000;
    while (Date.now() < deadline) {
      if (await evaluate(expression)) return;
      await delay(100);
    }
    throw new Error(`Condition did not become true: ${expression}\n${await evaluate("document.body.innerText")}`);
  }
  await send("Page.navigate", { url: `${process.argv[2]}/apidox` });
  await until("Boolean(document.querySelector('[data-login]'))");
  await evaluate(`(() => {
    const form = document.querySelector('[data-login]');
    form.elements.username.value = "admin";
    form.elements.password.value = ${JSON.stringify(process.env.JAVA_RUNTIME_BROWSER_PASSWORD)};
    form.requestSubmit();
  })()`);
  await until("location.pathname === '/apidox' && document.querySelector('#description')?.textContent.includes('OpenAPI')");
  assert.equal(await evaluate("document.querySelector('.downloads a').getAttribute('href')"),"/apidox/openapi.yaml");
  await send("Page.navigate", { url: `${process.argv[2]}/#/diagnostics?source=alertmanager` });
  await until("Boolean(document.querySelector('.topbar a[href=\"/apidox\"]'))");
  console.log("PASS /apidox → Web login → authorized explorer and console link");
  await until("[...document.querySelectorAll('[data-recent-record]')].some(row => row.textContent.includes('JvmEvidenceLab'))");
  await evaluate("[...document.querySelectorAll('[data-recent-record]')].find(row => row.textContent.includes('JvmEvidenceLab')).click()");
  await until("Boolean(document.querySelector('[data-workbench=java-check]'))");
  await evaluate("document.querySelector('[data-workbench=java-check]').click()");
  await until("Boolean(document.querySelector('[data-workbench=java-confirm]'))");
  await evaluate("document.querySelector('[data-workbench=java-confirm]').click()");
  await until("Boolean(document.querySelector('[data-java-alert-suggestion] a'))");
  await evaluate("document.querySelector('[data-java-alert-suggestion] a').click()");
  await until("Boolean(document.querySelector('select[data-session-pid] option[value=\"123\"]'))");
  await evaluate(`document.querySelector('[data-session-pid]').value = '123';
    document.querySelector('[data-session-action=select]').click()`);
  await until("Boolean(document.querySelector('[data-session-action=command]'))");
  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 820, deviceScaleFactor: 1, mobile: true });
  await evaluate("document.querySelector('[data-pane=\"1\"]').click()");
  await evaluate("document.querySelector('[data-session-action=command]').click()");
  await until("document.querySelector('[data-session-output]')?.textContent.includes('JVM lab sample')");
  await until("Boolean(document.querySelector('[data-session-evidence-list] summary'))");
  await evaluate("document.querySelector('[data-pane=\"3\"]').click()");
  await evaluate("document.querySelector('[data-session-evidence-list] summary').click()");
  await until("document.querySelector('[data-session-evidence-list]').innerText.includes('当前线程数')");
  assert.equal(await evaluate("document.querySelector('[data-session-evidence-list]').textContent.includes('discard-this-value')"), false);
  assert.equal(await evaluate("Boolean(document.querySelector('[data-session-output] script') || window.badOutput)"), false);
  await evaluate("document.querySelector('[data-pane=\"0\"]').click()");
  await until("document.querySelector('#jc-run')?.disabled === false");
  await evaluate("document.querySelector('#jc-edit').click(); document.querySelector('#jc-all').click(); document.querySelector('#jc-note').value='回归验证'; document.querySelector('#jc-save').click();document.querySelector('#jc-commit').click()");
  await until("document.querySelector('#jc-summary').textContent.includes('全部禁止') && document.querySelector('#jc-run').disabled");
  await evaluate(`(() => {
    document.querySelector("#jc-edit").click();
    const input = document.querySelector("#jc-white");
    input.value = "thread";
    input.dispatchEvent(new Event("input"));
    document.querySelector("#jc-note").value="回归验证"; document.querySelector("#jc-save").click();document.querySelector("#jc-commit").click();
  })()`);
  await until("document.querySelector('#jc-summary').textContent.includes('仅放行白名单')");
  await evaluate(`(() => {
    const cmd = document.querySelector("#jc-cmd");
    cmd.value = "thread -n 12";
    cmd.dispatchEvent(new Event("input"));
    document.querySelector("#jc-run").click();
  })()`);
  await until("document.querySelector('#jc-out').textContent.includes('thread console fixture') && document.querySelector('#jc-status').textContent.includes('白名单')");
  await evaluate("document.querySelector('#jc-edit').click(); document.querySelector('#jc-reset').click(); document.querySelector('#jc-note').value='回归验证'; document.querySelector('#jc-save').click();document.querySelector('#jc-commit').click()");
  await until("document.querySelector('#jc-summary').textContent.includes('全部放行')");
  await evaluate("document.querySelector('#jc-versions').click()");
  await until("document.querySelector('#jc-rows').textContent.includes('回归验证')");
  await evaluate("document.querySelector('#jc-filter').value='thread';document.querySelector('#jc-filter').dispatchEvent(new Event('input'))");
  await until("document.querySelector('#jc-rows .jc-entry') && !document.querySelector('#jc-rows').textContent.includes('当前生效')");
  await evaluate("document.querySelector('#jc-rows .jc-entry').click(); document.querySelector('#jc-rollbackNote').value='测试回滚';document.querySelector('#jc-commit').click()");
  await until("document.querySelector('#jc-summary').textContent.includes('仅放行白名单') && document.querySelector('#jc-recent').textContent.includes('测试回滚')");
  console.log("PASS Browser → Portal API → SQLite console policy and authenticated fixture transport");
  await evaluate("window.confirm = () => true; document.querySelector('[data-session-action=end]').click()");
  await until("document.querySelector('[data-session-detail] strong')?.textContent === '已停止'");
  const stoppedSession = await evaluate("new URLSearchParams(location.hash.split('?')[1]).get('session')");
  await evaluate("document.querySelector('a[href$=\"/java-runtime/tasks\"]').click()");
  const taskButton = `[data-state=STOPPED] [data-java-task-detail="${stoppedSession}"]`;
  await until(`Boolean(document.querySelector(${JSON.stringify(taskButton)}))`);
  await evaluate(`document.querySelector(${JSON.stringify(taskButton)}).click()`);
  await until("Boolean(document.querySelector('[data-java-task-drawer][open] [data-java-task-info] a'))");
  await evaluate("document.querySelector('[data-java-task-drawer] [data-java-task-info] a').click()");
  await until("Boolean(document.querySelector('[data-session-evidence-list] summary'))");
  await evaluate("document.querySelector('[data-pane=\"3\"]').click()");
  await evaluate("document.querySelector('[data-session-evidence-list] summary').click()");
  await until("document.querySelector('[data-session-evidence-list]').innerText.includes('当前线程数')");
  assert.equal(await evaluate("document.querySelector('[data-session-output]').hidden"), true);
  await evaluate("(() => { const input = document.querySelector('[data-evidence-id]'); if (!input.checked) input.click(); })()");
  await until("!document.querySelector('[data-session-action=investigate]').disabled && !document.querySelector('[data-session-action=investigate]').hidden");
  await evaluate("document.querySelector('[data-session-action=investigate]').click()");
  await until("document.querySelector('[data-session-investigation]')?.textContent.includes('当前观测到 12 个线程')");
  assert.equal(await evaluate("document.querySelector('[data-session-investigation]').textContent.includes(document.querySelector('[data-evidence-id]').dataset.evidenceId)"), true);
  await send("Page.navigate", { url: `${process.argv[2]}/#/diagnostics/java-runtime/policy?cluster=local&namespace=orders` });
  await until("Boolean(document.querySelector('[data-policy-tab=images]'))");
  await evaluate("document.querySelector('[data-policy-tab=images]').click()");
  await until("Boolean(document.querySelector('[data-image-tab=catalog]')) && !document.querySelector('[data-image-scope]').disabled");
  await evaluate("document.querySelector('[data-image-tab=catalog]').click()");
  await until("Boolean(document.querySelector('[data-image-action=register]'))");
  const image = `registry.test/arthas@sha256:${"d".repeat(64)}`;
  await evaluate(`(() => {
    document.querySelector('[data-image-scope]').value = 'global';
    document.querySelector('[data-image-scope]').dispatchEvent(new Event('change'));
  })()`);
  await until("document.querySelector('[data-image-effective]')?.textContent.includes('全局默认')");
  await evaluate("document.querySelector('[data-image-action=register]').click()");
  await evaluate(`(() => {
    const form = document.querySelector('[data-image-dialog-form]');
    form.elements.image.value = ${JSON.stringify(image)};
    form.elements.name.value = "Browser integration image";
    form.elements.arthasVersion.value = '4.3.5';
    form.elements.jdk.value = '21';
    form.requestSubmit();
  })()`);
  await until("document.querySelector('[data-image-feedback]')?.textContent.includes('镜像已登记')");
  const publishImage = async (target, note) => {
    await evaluate("document.querySelector('[data-image-tab=publish]').click()");
    await evaluate(`(() => {
      const form = document.querySelector('[data-image-form]');
      form.elements.image.value = ${JSON.stringify(target)};
      form.elements.note.value = ${JSON.stringify(note)};
      form.requestSubmit();
    })()`);
    await until(`document.querySelector('[data-image-effective]')?.textContent.includes(${JSON.stringify(target)}) &&
      document.querySelector('[data-image-content]')?.textContent.includes(${JSON.stringify(note)})`);
  };
  const earlier = `registry.test/arthas@sha256:${"b".repeat(64)}`;
  await publishImage(earlier, "OPS-BROWSER-1");
  await publishImage(image, "OPS-BROWSER-2");
  await evaluate("document.querySelector('[data-image-action=rollback]').click()");
  await evaluate(`(() => {
    const form = document.querySelector('[data-image-dialog-form]');
    form.elements.note.value = 'OPS-BROWSER-3';
    form.requestSubmit();
  })()`);
  await until(`document.querySelector('[data-image-effective]')?.textContent.includes(${JSON.stringify(earlier)}) &&
    document.querySelector('[data-image-content]')?.textContent.includes('OPS-BROWSER-3')`);
  await send("Page.navigate", { url: `${process.argv[2]}/#/diagnostics/java-runtime/operations?cluster=local&namespace=orders` });
  await until("document.querySelector('[data-operation-table]')?.textContent.includes('执行命令')");
  await until("Boolean(document.querySelector('[data-operation-count]')) && document.querySelector('[data-operation-count]').textContent.includes('共')");
  await evaluate("(() => { const select = document.querySelector('[data-operation-limit]'); select.value = '5'; select.dispatchEvent(new Event('change', { bubbles: true })); })()");
  await until("location.hash.includes('limit=5') && document.querySelectorAll('[data-operation-id]').length <= 5 && document.querySelector('[data-operation-limit]').value === '5'");
  await evaluate(`(() => {
    const form = document.querySelector('[data-operation-filter]');
    form.elements.action.value = '执行命令';
    form.elements.q.value = 'jvm';
    form.requestSubmit();
  })()`);
  await until("Boolean(document.querySelector('[data-operation-id]')) && !document.querySelector('[data-operation-table]').textContent.includes('选择 JVM')");
  await evaluate("document.querySelector('[data-operation-id]').click()");
  await until(`document.querySelector('[data-operation-fields]')?.textContent.includes('PID 123') &&
    document.querySelector('[data-operation-fields]').textContent.includes('pod-uid')`);
  assert.equal(await evaluate("document.documentElement.scrollWidth <= innerWidth"), true);
  console.log("PASS Browser → Portal API → SQLite JVM command audit and scoped filters");
  console.log("PASS Browser → Portal API → SQLite Arthas image registration, direct publication and rollback");
  console.log("PASS Browser → Alertmanager suggestion and confirmation → Portal session lifecycle → evidence investigation after stop");
} finally {
  socket?.close();
  if (browser.exitCode === null && browser.signalCode === null) {
    const exited = once(browser, "exit");
    browser.kill();
    await exited;
  }
  await rm(profile, { recursive: true, force: true });
}
