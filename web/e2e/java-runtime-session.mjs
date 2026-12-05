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
  await send("Page.navigate", { url: `${process.argv[2]}/#/diagnostics?source=alertmanager` });
  await until("Boolean(document.querySelector('[data-login]'))");
  await evaluate(`(() => {
    const form = document.querySelector('[data-login]');
    form.elements.username.value = "admin";
    form.elements.password.value = ${JSON.stringify(process.env.JAVA_RUNTIME_BROWSER_PASSWORD)};
    form.requestSubmit();
  })()`);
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
  await evaluate("document.querySelector('[data-session-action=command]').click()");
  await until("document.querySelector('[data-session-output]')?.textContent.includes('JVM lab sample')");
  await until("Boolean(document.querySelector('[data-session-evidence-list] summary'))");
  await evaluate("document.querySelector('[data-session-evidence-list] summary').click()");
  await until("document.querySelector('[data-session-evidence-list]').innerText.includes('当前线程数')");
  assert.equal(await evaluate("document.querySelector('[data-session-evidence-list]').textContent.includes('discard-this-value')"), false);
  assert.equal(await evaluate("Boolean(document.querySelector('[data-session-output] script') || window.badOutput)"), false);
  await evaluate("window.confirm = () => true; document.querySelector('[data-session-action=end]').click()");
  await until("document.querySelector('[data-session-detail] strong')?.textContent === '已停止'");
  await evaluate("document.querySelector('a[href$=\"/java-runtime/tasks\"]').click()");
  await until("Boolean(document.querySelector('[data-java-task][data-state=STOPPED] a'))");
  await evaluate("document.querySelector('[data-java-task][data-state=STOPPED] a').click()");
  await until("Boolean(document.querySelector('[data-session-evidence-list] summary'))");
  await evaluate("document.querySelector('[data-session-evidence-list] summary').click()");
  await until("document.querySelector('[data-session-evidence-list]').innerText.includes('当前线程数')");
  assert.equal(await evaluate("document.querySelector('[data-session-output]').hidden"), true);
  await evaluate("document.querySelector('[data-evidence-id]').click()");
  await evaluate("document.querySelector('[data-session-action=investigate]').click()");
  await until("document.querySelector('[data-session-investigation]')?.textContent.includes('当前观测到 12 个线程')");
  assert.equal(await evaluate("document.querySelector('[data-session-investigation]').textContent.includes(document.querySelector('[data-evidence-id]').dataset.evidenceId)"), true);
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
