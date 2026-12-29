import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

const chromeBin = process.env.CHROME_BIN;
if (!chromeBin) throw new Error("CHROME_BIN is required");

const port = Number(process.env.CHROME_DEBUG_PORT ?? "9222");
const userDataDir = await mkdtemp(join(tmpdir(), "kube-aiops-chrome-"));
const chrome = spawn(
  chromeBin,
  [
    "--headless=new",
    "--no-sandbox",
    "--disable-gpu",
    "--disable-dev-shm-usage",
    "--no-first-run",
    "--no-default-browser-check",
    `--remote-debugging-port=${port}`,
    `--user-data-dir=${userDataDir}`,
    "about:blank",
  ],
  { stdio: ["ignore", "ignore", "inherit"] },
);

try {
  const page = await waitForPage(port);
  const cdp = await createCdpClient(page.webSocketDebuggerUrl);
  try {
    await cdp.send("Page.enable");
    await cdp.send("Runtime.enable");

    await assertPage(cdp, "http://127.0.0.1:4173/#/findings", text=>text.includes("最近诊断"), "Legacy list did not redirect");
    await assertDOM(cdp, 'location.hash === "#/diagnostics" && document.documentElement.lang === "zh-CN"', "Expected Chinese incident overview");
    await assertPage(cdp, "http://127.0.0.1:4173/#/findings/finding-critical?cluster=local",
      text=>text.includes("历史诊断 · 只读") && text.includes("CrashLoopBackOff detected"), "Archived record missing");
    await assertDOM(cdp, '!document.querySelector("main script, main [data-finding-review]") && !performance.getEntriesByType("resource").some(r=>r.name.includes("/api/v1/findings"))', "Retired API call or unsafe historical content");
    await assertPage(cdp, "http://127.0.0.1:4173/#/findings/finding-critical?cluster=other",text=>text.includes("没有可核验的归档"),"Archive scope did not isolate duplicate IDs");
    await assertPage(cdp, "about:blank",text=>text==="","Could not reset archive");
    await fetch("http://127.0.0.1:4173/test/require-auth");
    await assertPage(
      cdp, "http://127.0.0.1:4173/#/diagnostics",
      (text) => text.includes("需要身份认证") && !text.includes("最近诊断结果"),
      "Unauthenticated diagnostic overview exposed results",
    );
    await assertPage(cdp, "about:blank", (text) => text === "", "Anonymous overview document was not cleared");
    await assertPage(
      cdp, "http://127.0.0.1:4173/#/findings",
      (text) => text.includes("需要身份认证") && text.includes("LDAP / Active Directory"),
      "Anonymous session did not show the login form",
    );
    for (const width of [1280, 390]) {
      await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 760, deviceScaleFactor: 1, mobile: false });
      await assertDOM(cdp, `(() => {
        const form = document.querySelector("[data-login]");
        const overview = document.querySelector(".login-overview").getBoundingClientRect();
        const card = document.querySelector(".login-card").getBoundingClientRect();
        const checkbox = form.elements.provider.getBoundingClientRect();
        const label = form.elements.provider.labels[0].getBoundingClientRect();
        return (${width} > 680 ? card.left >= overview.right : card.top >= overview.bottom) &&
          getComputedStyle(document.querySelector(".login-layout")).backgroundColor === "rgb(255, 255, 255)" &&
          Math.abs(checkbox.top + checkbox.bottom - label.top - label.bottom) < 2 &&
          form.querySelector('[type="submit"]').getBoundingClientRect().bottom <= innerHeight &&
          document.documentElement.scrollWidth <= document.documentElement.clientWidth;
      })()`, `Login backdrop or form layout failed at ${width}px`);
    }
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    for (const [password, expected] of [
      ["incorrect", "登录失败，请核对登录方式和账号密码。"],
      ["fixture-password", "最近诊断"],
    ]) {
      await cdp.send("Runtime.evaluate", {
        expression: `(() => {
          const form = document.querySelector("[data-login]");
          form.elements.username.value = "portal-test";
          form.elements.password.value = ${JSON.stringify(password)};
          form.requestSubmit();
        })()`,
      });
      await assertText(cdp, (text) => text.includes(expected), `Login did not show ${expected}`);
    }
    await assertDOM(cdp, '!!document.querySelector("[data-action=logout]") && !!document.querySelector(".unified-overview")', "Authenticated overview not ready before logout");
    await cdp.send("Runtime.evaluate", {
      expression: 'document.querySelector("[data-action=logout]").click()',
    });
    await assertText(cdp, (text) =>
      text.includes("需要身份认证") && !text.includes("CrashLoopBackOff detected"),
    "Logout did not clear the findings and restore the login form");
    await cdp.send("Runtime.evaluate", {
      expression: `(() => {
        const form = document.querySelector("[data-login]");
        form.elements.provider.click();
        form.elements.username.value = "ldap-test";
        form.elements.password.value = "fixture-password";
        form.requestSubmit();
      })()`,
    });
    await assertText(cdp, (text) => text.includes("最近诊断"), "Checked LDAP option did not log in");
    await assertDOM(cdp, '!!document.querySelector("[data-action=logout]") && !!document.querySelector(".unified-overview")', "Authenticated overview not ready before logout");
    await cdp.send("Runtime.evaluate", {
      expression: 'document.querySelector("[data-action=logout]").click()',
    });
    await assertText(cdp, (text) => text.includes("需要身份认证"), "LDAP logout did not restore login");
    await assertPage(cdp, "about:blank", (text) => text === "", "Previous Portal document was not cleared");
    await assertPage(cdp, "http://127.0.0.1:4173/#/findings/finding-critical",
      (text) => text.includes("需要身份认证"), "Logged out user still had access to a finding");
    await fetch("http://127.0.0.1:4173/test/admin-session");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/policy/new",
      (text) => text.includes("权限模块") && text.includes("角色成员"), "Role form did not render");
    const controls = await cdp.send("Runtime.evaluate", {
      expression: `(() => {
        const form = document.querySelector("[data-role-form]");
        return [...form.querySelectorAll('input[name="modules"]')].map((input) => ({
          value: input.value,
          checked: input.checked,
        }));
      })()`, returnByValue: true,
    });
    const modules = controls.result?.value ?? [];
    if (modules.length !== 10 || modules.some(({ checked }) => checked) ||
        !["environments:manage", "business-lines:manage"].every((capability) =>
          modules.some(({ value }) => value === capability))) {
      throw new Error("New role did not offer all ten permission modules unchecked");
    }
    await cdp.send("Runtime.evaluate", {
      expression: `(() => {
        const form = document.querySelector("[data-role-form]");
        form.elements.name.value = "开发环境观察员";
        form.elements.namespaces.value = "default， payments";
        form.elements.localGroups.value = "operators";
        form.elements.ldapGroups.value = "CN=Readers,DC=example,DC=com";
        form.querySelector('[value="findings:read"]').click();
        form.querySelector('[value="correlations:read"]').click();
        form.requestSubmit();
      })()`,
    });
    await assertText(cdp, (text) => text.includes("开发环境观察员") && text.includes("local:operators"),
      "Role was not listed after saving the selected modules");
    await cdp.send("Runtime.evaluate", {
      expression: `document.querySelector('a[href="#/admin/policy/observer-role"]').click()`,
    });
    await assertText(cdp, (text) => text.includes("编辑角色"), "Role editor did not open");
    const checked = await cdp.send("Runtime.evaluate", {
      expression: '[...document.querySelectorAll("[name=modules]:checked")].map((input) => input.value)',
      returnByValue: true,
    });
    if (JSON.stringify(checked.result?.value) !== '["findings:read","correlations:read"]') {
      throw new Error("Role editor did not restore selected checkboxes");
    }

    await assertPage(cdp, "http://127.0.0.1:4173/#/ai",
      text => text.includes("AI 服务配置") && text.includes("accurate-model"), "AI service configuration did not show the configured mapping");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector('[data-service-tab="timeouts"]').click()`});
    await assertDOM(cdp, 'document.querySelector("[data-timeout-task]")?.textContent === "150" && document.querySelector("[data-timeout-reserve]")?.textContent === "20 秒" && document.querySelector("[data-timeout-save]").disabled', "Timeout defaults and budget did not render");
    await cdp.send("Runtime.evaluate", {expression: `(() => { const input=document.querySelector('[name="rcaTaskSeconds"]'); input.value="149";input.dispatchEvent(new Event("input",{bubbles:true}));})()`});
    await assertDOM(cdp, 'document.querySelector("[name=rcaTaskSeconds]").getAttribute("aria-invalid")==="true" && document.querySelector("[data-timeout-save]").disabled', "Invalid task budget was not blocked");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector("[data-timeout-default]").click(); document.querySelector("[name=rcaTaskSeconds]").value="160";document.querySelector("[name=rcaTaskSeconds]").dispatchEvent(new Event("input",{bubbles:true}));document.querySelector("[name=rcaLeaseSeconds]").value="190";document.querySelector("[name=rcaLeaseSeconds]").dispatchEvent(new Event("input",{bubbles:true}))`});
    await assertDOM(cdp, 'document.querySelector("[data-timeout-reserve]").textContent==="30 秒" && !document.querySelector("[data-timeout-save]").disabled', "Valid timeout draft did not update the budget");
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-timeout-discard]").click()'});
    await assertDOM(cdp, 'document.querySelector("[name=rcaTaskSeconds]").value==="150" && document.querySelector("[data-timeout-save]").disabled', "Discard did not restore the live policy");
    await cdp.send("Runtime.evaluate", {expression:`document.querySelector("[name=syncSeconds]").value="90";document.querySelector("[name=syncSeconds]").dispatchEvent(new Event("input",{bubbles:true}));document.querySelector("[data-timeout-save]").click()`});
    await assertDOM(cdp, 'document.querySelector("[data-timeout-version]").textContent==="版本 v1" && document.querySelector("[data-timeout-save]").disabled', "Timeout policy did not save");
    // A reload first awaits the session lookup. The previous form can still match
    // the saved values during that interval; require a freshly rendered form.
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-timeout-form]").dataset.e2eBeforeReload="true";document.querySelector("[data-timeout-reload]").click()'});
    await assertDOM(cdp, 'Boolean(document.querySelector("[data-timeout-form]:not([data-e2e-before-reload])")) && !document.querySelector("[data-service-panel=timeouts]").hidden && document.querySelector("[data-timeout-version]")?.textContent==="版本 v1" && document.querySelector("[name=syncSeconds]")?.value==="90" && document.querySelector("[data-timeout-save]").disabled && !document.querySelector("[data-timeout-default]").disabled', "Saved timeout policy did not read back");
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-timeout-default]").click()'});
    await assertDOM(cdp, 'document.querySelector("[name=syncSeconds]").value==="45" && document.querySelector("[data-timeout-version]").textContent==="版本 v1" && !document.querySelector("[data-timeout-save]").disabled', "Restoring defaults must only change the draft");
    await cdp.send("Runtime.evaluate", {expression:`document.querySelector("[data-timeout-discard]").click();document.querySelector('[data-service-tab="bindings"]').click()`});
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-ai-architecture]").click()'});
    await assertDOM(cdp,'document.querySelector("[data-flow-summary]")?.textContent.includes("accurate-model") && !document.querySelector("[data-flow-summary]").textContent.includes("读取中")',"Service flow did not resolve the live model");
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-ai-close]").click()'});
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector("[data-ai-bind]").click();
      const source = document.querySelector(".ai-binding-form [name=source]");
      source.value = "wiki";
      source.dispatchEvent(new Event("change", {bubbles: true}));
    })()`});
    await assertDOM(cdp, 'document.querySelector("[data-binding-fields]")?.textContent.includes("共享 Holmes（holmes-pilot）")',
      "Shared Wiki transport was not shown in the binding dialog");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-binding-cancel]").click()'});
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector('[data-service-tab="models"]').click();
      document.querySelector("[data-model-new]").click();
      const form = document.querySelector("[data-model-create]");
      form.elements.name.value = "第三方诊断模型";
      form.elements.model.value = "fixture-model";
      form.elements.apiKey.value = "fixture-model-key";
      form.elements.scope.value = "0";
      form.requestSubmit();
    })()`});
    await assertText(cdp, text => text.includes("第三方诊断模型") && text.includes("待部署"), "Third-party model did not enter the deployment queue");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-model-action=export]").click()'});
    await assertDOM(cdp, 'document.querySelector("[data-model-export] textarea")?.value.includes("envRef:PORTAL_MODEL_FIXTURE")',
      "Model deployment fragment did not reference a Secret");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-close]").click(); document.querySelector("[data-model-action=verify]").click()'});
    await assertDOM(cdp, 'document.querySelector("[data-registry-row][data-status=verified]")?.textContent.includes("已回读别名")', "Runtime verification did not refresh the model connection");
    await assertDOM(cdp, 'document.querySelector("[data-gw=pool]")?.getBoundingClientRect().width>0', "Model tab was not restored after verification");
    await cdp.send("Runtime.evaluate",{expression: `document.querySelector('[data-gw="pool"]').click()`});
    await assertDOM(cdp,'document.querySelector("dialog[open]")?.textContent.includes("初始密钥")', "Credential pool unavailable");
    await cdp.send("Runtime.evaluate",{expression: `document.querySelector("[data-ai-close]").click();document.querySelector('[data-service-tab="routes"]').click(); document.querySelector('[data-gw="simulate"]').click();document.querySelector("dialog[open] form").requestSubmit()`});
    await assertDOM(cdp,'document.querySelector("[data-result]")?.textContent.includes("拦截")',"Route preview omitted the sensitive-data block");
    await cdp.send("Runtime.evaluate",{expression: `document.querySelector("[data-ai-close]").click();document.querySelector('[data-gw="new"]').click()`});
    await assertDOM(cdp, 'document.querySelector("dialog[open] [name=primary]")?.value==="test-model" && document.querySelector("dialog[open] [name=backup]")?.value===""',"Default routing selection lost the current scope");
    await cdp.send("Runtime.evaluate",{expression: `document.querySelector("[data-ai-close]").click();document.querySelector('[data-service-tab="gateway"]').click();document.querySelector('[data-gw="probe"]').click()`});
    await assertDOM(cdp,'document.querySelector("dialog[open]")?.textContent.includes("请先配置网关地址")',"Unconfigured gateway gave a misleading health result");
    await cdp.send("Runtime.evaluate",{expression: `document.querySelector("[data-ai-close]").click()`});
    await assertPage(cdp,"http://127.0.0.1:4173/#/ai/mcp/client",
      text => text.includes("MCP 客户端") && text.includes("Grafana MCP") && text.includes("1 项工具"), "MCP client listing did not render");
    await cdp.send("Runtime.evaluate", {expression:`(() => {
      document.querySelector('[data-int-action="mcp"]').click();
      const form = document.querySelector("dialog[open] form");
      form.querySelectorAll('input[name="scopes"]').forEach(input => input.click());
      form.elements.builtin.value = "prometheus";
      form.elements.builtin.dispatchEvent(new Event("input",{bubbles:true}));
      form.requestSubmit();
    })()`});
    await assertText(cdp, text => text.includes("Prometheus") && text.includes("production / ops、staging / ops"), "Selecting a built-in source lost its ranges");
    await cdp.send("Runtime.evaluate", {expression:`(() => {
      document.querySelector('[data-int-action="mcp"]').click();
      const form = document.querySelector("dialog[open] form");
      form.querySelector('input[name="origin"][value="external"]').click();
      form.querySelectorAll('input[name="scopes"]').forEach(input => input.click());
      form.elements.name.value = "第三方 MCP 测试";
      form.elements.endpoint.value = "https://mcp.example.test/mcp";
      form.querySelector('[data-int-action="runtime-discover"]').click();
    })()`});
    await assertDOM(cdp, `!!document.querySelector('dialog[open] input[value="read_status"]')`, "MCP tools did not appear after discovery");
    await cdp.send("Runtime.evaluate", {expression:`(() => {
      const form = document.querySelector("dialog[open] form");
      form.querySelector('input[value="read_status"]').click();
      form.requestSubmit();
    })()`});
    await assertDOM(cdp, `document.querySelector("dialog[open] textarea")?.value.includes("read_status") &&
      document.querySelector("dialog[open]").textContent.includes("staging / ops")`, "Third-party deployment preview lost its tool or ranges");
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("dialog[open] [data-ai-close]").click()'});

    await assertDOM(cdp, '!!document.querySelector(".release[data-id=stage-custom]")', "MCP deployment queue missing");
    await cdp.send("Runtime.evaluate",{expression:`document.querySelector(".release[data-id=stage-custom]").click();document.querySelector("[data-client-export]").click()`});
    await assertDOM(cdp,'document.querySelector("[data-deployed]")?.hidden===false',"Deployment preview did not enable manual confirmation");
    await cdp.send("Runtime.evaluate",{expression:`document.querySelector("[data-confirm-deployment]").click()`});
    await assertDOM(cdp,'document.querySelector("dialog[open] [role=status]")?.textContent.includes("请先确认")',"MCP acknowledgement required no confirmation");
    await cdp.send("Runtime.evaluate",{expression:`document.querySelector("[data-ack]").click();document.querySelector("[data-confirm-deployment]").click()`});
    await assertText(cdp,t=>t.includes("已确认 · 启用"),"MCP deployment acknowledgement did not persist");
    await assertPage(cdp,"http://127.0.0.1:4173/#/ai/mcp/server",
      text => text.includes("MCP 服务端") && text.includes("开放工具") && text.includes("已停用"), "MCP server settings did not render");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector('[data-mcp-server="toggle"]').click();
      document.querySelector('[data-mcp-server="confirm"]').click();
    })()`});
    await assertText(cdp, text => text.includes("已启用") && text.includes("0 项开放工具"), "MCP service did not enable");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector('[data-mcp-publish] input[value="investigate_alert"]').click();
      document.querySelector('[data-mcp-server="publish"]').click();
      document.querySelector('[data-mcp-server="confirm"]').click();
    })()`});
    await assertText(cdp, text => text.includes("1 项开放工具"), "MCP server did not publish the selected tool");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector('[data-mcp-server="issue"]').click()`});
    await assertDOM(cdp, `document.querySelector('dialog[open] input[name="actor"]')?.disabled`, "Executor was enabled by default");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector('dialog[open] input[value="investigate_alert"]').click()`});
    await assertDOM(cdp, `document.querySelector('dialog[open] input[name="actor"]')?.validity.valueMissing`, "Investigation grant did not require an operator");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const form = document.querySelector('dialog[open] form');
      for (const [key,value] of Object.entries({name:"cli",environmentId:"prod",businessId:"ops",actor:"operator"})) form.elements.namedItem(key).value=value;
      form.requestSubmit();
    })()`});
    await assertDOM(cdp, `document.querySelector('dialog[open] textarea')?.value === 'test-only-operator-token'`, "Scoped investigation grant did not include the operator");
    await cdp.send("Runtime.evaluate", {expression:'document.querySelector("dialog[open] [data-ai-close]").click()'});
    await assertPage(cdp,"http://127.0.0.1:4173/#/ai/mcp/server",t=>t.includes("执行账号 operator"),"Issued MCP grant not listed");
    await cdp.send("Runtime.evaluate",{expression:`(() => {
      document.querySelector("[data-check-grant]").click();
      const f=document.querySelector("dialog[open] form");
      f.elements.env.value="other";
      f.requestSubmit();
    })()`});
    await assertDOM(cdp,'document.querySelector("dialog[open] [role=status]")?.textContent.includes("超出授权范围")',"MCP preview allowed a different environment");
    await cdp.send("Runtime.evaluate",{expression:`document.querySelector("[data-ai-close]").click()`});
    await assertPage(cdp,"http://127.0.0.1:4173/#/ai?tab=models", text => text.includes("第三方诊断模型"), "AI model configuration did not survive MCP navigation");
    await cdp.send("Runtime.evaluate",{expression: `document.querySelector('[data-service-tab="bindings"]').click()`});

    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const input = document.querySelector("[data-ai-search]");
      input.value = "没有这个绑定";
      input.dispatchEvent(new Event("input",{bubbles:true}));
    })()`});
    await assertDOM(cdp, 'document.querySelector("[data-ai-model-row]").getBoundingClientRect().height === 0 && !document.querySelector("[data-ai-empty]").hidden',
      "Binding search did not hide unmatched records");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-clear]").click()'});
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-probe]").click()'});
    await assertDOM(cdp, 'document.querySelector("[data-ai-dialog] [role=status]")?.textContent.includes("2 个模型")', "AI service probe did not report the alias count");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-close]").click()'});
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector("[data-ai-edit]").click();
      document.querySelector("[data-ai-discover]").click()`});
    await assertText(cdp, text => text.includes("已发现 2 个"), "Model aliases were not loaded");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const form = document.querySelector("[data-ai-dialog] form");
      form.elements.name.value = "预发 vLLM";
      form.elements.fast.value = "fast-model";
      form.elements.accurate.value = "accurate-model";
      form.requestSubmit();
    })()`});
    await assertText(cdp, text => text.includes("预发 vLLM") && text.includes("待发布"), "Connection draft was not saved");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector("[data-ai-publish]").click();
      document.querySelector("[data-ai-confirm]").click()`});
    await assertText(cdp, text => text.includes("已发布") && text.includes("生效 v1"), "Connection draft was not published");
    await assertPage(cdp, "http://127.0.0.1:4173/#/ai/skills",
      text => text.includes("从手册转化") && text.includes("上传技能"), "Skills workspace did not load");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector('[data-skill-new="upload"]').click();
      const form = document.querySelector("[data-ai-dialog] form");
      form.elements.scope.value = "0";
      form.elements.name.value = "镜像检查";
      form.elements.body.value = "# 镜像检查";
      form.requestSubmit();
    })()`});
    await assertText(cdp, text => text.includes("待审核") && text.includes("镜像检查"), "Skill was not submitted for review");
    await cdp.send("Runtime.evaluate",{expression: `(() => {
      document.querySelector("[data-skill-preview]").click();
      const f=document.querySelector("dialog[open] form");
      f.elements.text.value="镜像检查";
      f.requestSubmit();
    })()`});
    await assertDOM(cdp,'document.querySelector("dialog[open] [role=status]")?.textContent.includes("未命中")',"Unreviewed skill appeared in the match preview");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-close]").click();document.querySelector("[data-skill-view]").click()'});
    await assertText(cdp, text => text.includes("等待另一位管理员审核"), "Skill review did not require a second administrator");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-close]").click()'});

    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector(".ai-assistant-trigger").click();
      const form = document.querySelector(".ai-assistant-drawer [data-wiki-ask]");
      form.elements.question.value = "镜像拉取怎么排查？";
      form.requestSubmit();
    })()`});
    await assertDOM(cdp, 'document.querySelector(".ai-assistant-drawer [role=log] a")?.href.includes("section=checks")',
      "Diagnostic assistant did not render the cited chapter");
    // Opening the catalogue and restoring a thread must not trigger another model request.
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const drawer = document.querySelector(".ai-assistant-drawer");
      drawer.querySelector('[data-da="new"]').click();
      drawer.querySelector('[data-da="skills"]').click();
      const input = drawer.querySelector('input[type="search"]');
      input.value = "VictoriaLogs";
      input.dispatchEvent(new Event("input"));
    })()`});
    await assertDOM(cdp, 'document.querySelector(".da-layer") && !document.querySelector(".da-layer .pick")',
      "Account without incident access could select log evidence");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const input = document.querySelector('.ai-assistant-drawer input[type="search"]');
      input.value = "JVM 堆溢出";
      input.dispatchEvent(new Event("input"));
    })()`});
    await assertDOM(cdp, 'document.querySelectorAll(".da-layer .pick").length===1 && document.querySelector(".da-layer .pick").textContent.includes("内存排障手册")',
      "Assistant catalogue did not filter the authorized skills");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const drawer = document.querySelector(".ai-assistant-drawer");
      drawer.querySelector('[data-da="choose:oom"]').click();
      drawer.querySelector('[data-da="expand"]').click();
    })()`});
    await assertDOM(cdp, 'document.querySelector(".ai-assistant-drawer.expanded textarea").value.includes("JVM 堆溢出")',
      "Choosing a skill did not prepare the composer");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const drawer = document.querySelector(".ai-assistant-drawer");
      drawer.querySelector('[data-da="expand"]').click();
      drawer.querySelector('[data-da="history"]').click();
      drawer.querySelector('[data-da="restore:0"]').click();
    })()`});
    await assertDOM(cdp, 'document.querySelector(".ai-assistant-drawer [role=log] a")?.href.includes("section=checks")',
      "Restoring a thread lost its knowledge citation");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector(\'[data-da="mode:Chat"]\').click()'});
    await assertDOM(cdp, '!document.querySelector(".ai-assistant-drawer [role=log]").textContent && !document.querySelector(".da-home .tile")',
      "Chat retained the Agent dialogue or resource selectors");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector(".ai-assistant-drawer [data-close-wiki-ask]").click()'});
    await assertPage(cdp, "http://127.0.0.1:4173/#/wiki?q=ImagePullBackOff",
      (text) => text.includes("运维知识库") && text.includes("镜像拉取排障") && text.includes("新建知识"),
      "Wiki search did not load the knowledge list");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-wiki-preview-id]").click()' });
    await assertText(cdp, text => text.includes("先查什么") && text.includes("验证仓库权限") && text.includes("恢复判断"),
      "Wiki quick preview did not load the visible version");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-wiki-preview-read]").click()' });
    await assertText(cdp, text => text.includes("返回检索结果") && text.includes("验证仓库权限"), "Wiki full document did not load from preview");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('a[href="#/wiki?q=ImagePullBackOff"]').click()` });
    await assertDOM(cdp, `document.querySelector("#wiki-search-term")?.value === "ImagePullBackOff"`, "Wiki return lost the search term");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const sort = document.querySelector("[data-wiki-sort]");
      sort.value = "recent";
      sort.dispatchEvent(new Event("change", { bubbles: true }));
    })()` });
    await assertDOM(cdp, `document.querySelector('[data-wiki-sort] option[value="recent"]')?.defaultSelected && location.hash.includes("sort=recent")`,
      "Wiki recent order failed to persist");
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 760, deviceScaleFactor: 1, mobile: false });
    await assertDOM(cdp, `document.documentElement.scrollWidth <= document.documentElement.clientWidth`, "Wiki results overflowed at 390 px");
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    const wikiDialog = await cdp.send("Runtime.evaluate", {
      expression: 'document.querySelector("[data-wiki-dialog]").open',
      returnByValue: true,
    });
    if (wikiDialog.result?.value !== false) throw new Error("Wiki should open on the document list without a dialog");
    await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-open-wiki-ask]").click()'});
    await assertText(cdp, (text) => text.includes("问题") && text.includes("发送"), "Wiki question dialog did not open");
    await cdp.send("Runtime.evaluate", {
      expression: `(() => {
        const form = document.querySelector("[data-wiki-ask]");
        form.elements.question.value = "镜像拉取怎么排查？";
        form.requestSubmit();
      })()`,
    });
    await assertText(cdp, (text) => text.includes("请验证仓库权限。"), "Wiki question answer did not render");
    await cdp.send("Runtime.evaluate", {
      expression: `document.querySelector('[data-wiki-dialog-log] a[href*="section=checks"]').click()`,
    });
    await assertText(cdp, (text) => text.includes("验证仓库权限") && text.includes("反馈将关联 v1 的当前章节"), "Wiki citation did not open the exact version and chapter");
    const anchor = await cdp.send("Runtime.evaluate", {expression: 'document.activeElement.id === "wiki-section-checks"', returnByValue: true});
    if (!anchor.result?.value) throw new Error("Wiki chapter was not focused");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const form = document.querySelector("[data-wiki-feedback]");
      form.elements.kind.value = "outdated";
      form.requestSubmit();
    })()`});
    await assertText(cdp, (text) => text.includes("反馈已记录"), "Feedback was not attached to the cited version and section");
    await assertPage(cdp, "http://127.0.0.1:4173/#/wiki?environment=测试",
      (text) => text.includes("AI 知识问答"), "Wiki scope did not load");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      document.querySelector("[data-open-wiki-ask]").click();
      const form = document.querySelector("[data-wiki-ask]");
      form.elements.question.value = "旧范围提问";
      form.requestSubmit();
      location.hash = "#/wiki?environment=生产";
    })()`});
    await assertText(cdp, (text) => text.includes("知识文档") && !text.includes("旧范围提问"), "Scope switch did not dismiss the old request");
    await sleep(400);
    const stale = await cdp.send("Runtime.evaluate", {expression: 'Boolean(document.querySelector("[data-wiki-dialog-log] section"))', returnByValue: true});
    if (stale.result?.value) throw new Error("An old answer reached the new scope");
    await cdp.send("Runtime.evaluate", {expression: `(() => {
      const source = document.querySelector("[data-wiki-sync]");
      source.closest("details").open = true;
      source.elements.id.value = "ops";
      document.querySelector('[data-wiki-run-action="reload"]').click();
    })()`});
    await assertText(cdp, (text) => text.includes("部分失败") && text.includes("查看明细"), "Remote source did not show persistent runs");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector('[data-wiki-run-action="detail"]').click()`});
    await assertText(cdp, (text) => text.includes("page-2") && text.includes("重试此页"), "Failed sync page could not be inspected");
    await cdp.send("Runtime.evaluate", {expression: `document.querySelector('[data-wiki-run-action="retry"][value="page-2"]').click()`});
    await assertText(cdp, (text) => text.includes("本次重试已记录"), "Failed page could not be retried");
    await assertPage(cdp, "http://127.0.0.1:4173/#/resources",
      (text) => text.includes("资源管理") && text.includes("Kubernetes 集群管理") && text.includes("环境管理"), "Resource navigation did not default to cluster onboarding");
    await assertDOM(cdp, `(() => {
      const shell = getComputedStyle(document.querySelector(".portal-console"));
      const nav = getComputedStyle(document.querySelector('.workspace-nav [aria-current]'));
      const card = getComputedStyle(document.querySelector(".resource-list-panel"));
      const input = getComputedStyle(document.querySelector('.resource-filters input[type="search"]'));
      return parseFloat(shell.fontSize) === 14 && parseFloat(nav.borderBottomWidth) === 3 &&
        nav.backgroundColor === "rgb(35, 57, 87)" && card.backgroundColor === "rgb(255, 255, 255)" &&
        parseFloat(card.borderTopLeftRadius) === 6 && parseFloat(input.fontSize) === 14 &&
        parseFloat(input.borderTopLeftRadius) === 4;
    })()`, "Resource workspace does not use the shared type and corner scales");
    const clusterLabels = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `[
      document.querySelector('.portal-sidebar a[aria-current="page"]')?.textContent,
      document.querySelector("main h1")?.textContent,
      document.querySelector("#cluster-list-title")?.textContent,
    ]` });
    if (clusterLabels.result?.value?.length !== 3 ||
        !clusterLabels.result.value.every(label => label === "Kubernetes 集群管理")) {
      throw new Error("Cluster navigation, page title and list heading must all say Kubernetes 集群管理");
    }
    await assertText(cdp, (text) => text.includes("有 NotReady 节点") && text.includes("接入集群"), "Cluster table did not separate node status from collection");
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 720, deviceScaleFactor: 1, mobile: true });
    await assertDOM(cdp, `document.documentElement.scrollWidth <= document.documentElement.clientWidth`, "Cluster rows overflowed at 390 px");
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-cluster-editor="choose"]').click();
      document.querySelector('[data-cluster-editor="pull"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("新增外部直连集群") && text.includes("启用实例"), "Direct cluster setup did not open");
    for (const width of [1280, 390]) {
      await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 720, deviceScaleFactor: 1, mobile: width === 390 });
      for (const { step, name, checked } of [
        { step: "basic", name: "enabled", checked: true },

      ]) {
        await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-editor-step="${step}"]').click()` });
        await assertDOM(cdp, `(() => {
          const input = document.querySelector('dialog[open] input[name="${name}"]');
          const labelText = input.labels[0].querySelector("span");
          const textRange = document.createRange();
          textRange.selectNodeContents(labelText);
          const lines = textRange.getClientRects();
          const checkbox = input.getBoundingClientRect();
          const text = lines[0];
          if (lines.length !== 1 || checkbox.width === 0 || checkbox.right >= text.left ||
              Math.abs((checkbox.top + checkbox.bottom - text.top - text.bottom) / 2) > 2 || input.checked !== ${checked}) return false;
          labelText.click();
          const toggled = input.checked !== ${checked};
          labelText.click();
          return toggled && input.checked === ${checked} && !document.querySelector("dialog[open] input[name=aiEnabled]");
        })()`, `Cluster checkbox ${name} was misaligned or its label could not toggle it at ${width} px`);
      }
    }
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open][data-cluster-dialog]').close()` });
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false });
    await assertDOM(cdp, `(() => {
      const search = document.querySelector("[data-tree-search]");
      const leaf = document.querySelector('[data-tree-cluster="dev-k8s"]');
      if (!search.offsetWidth || !leaf.offsetWidth) return false;
      search.value = "DEV-k8s";
      search.dispatchEvent(new Event("input"));
      const matched = !document.querySelector('[data-tree-cluster="local"]').offsetWidth;
      leaf.click();
      const selected = document.querySelector('[data-cluster-filter="cluster"]').value === "dev-k8s" &&
        leaf.getAttribute("aria-pressed") === "true" && location.hash.includes("cluster=dev-k8s") &&
        document.querySelector("[data-cluster-row]:not([hidden])").dataset.cluster === "dev-k8s";
      search.value = "";
      search.dispatchEvent(new Event("input"));
      document.querySelector("[data-cluster-clear]").click();
      return matched && selected && !location.hash.includes("cluster=") && leaf.getAttribute("aria-pressed") === "false";
    })()`, "Cluster tree failed to synchronize with the filter and URL");
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    const environmentScopes = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const field = document.querySelector('[data-cluster-filter="environment"]');
      const change = (value) => { field.value = value; field.dispatchEvent(new Event("change", { bubbles: true })); };
      const rows = [...document.querySelectorAll("[data-cluster-row]")];
      const environments = [...field.options].filter(item => item.value);
      const works = environments.length >= 2 && environments.every(option => {
        change(option.value);
        const matches = rows.filter(row => row.dataset.environment === option.value);
        return rows.every(row => row.hidden === !matches.includes(row)) &&
          document.querySelector("[data-cluster-count]").textContent === "显示 " + matches.length + " / " + matches.length + " 个集群";
      });
      change("研发");
      document.querySelector('[data-resource-metric="issue"]').click();
      const issueMatches = rows.filter(row => !row.hidden).every(row => row.dataset.category === "issue");
      return works && issueMatches;
    })()` });
    if (!environmentScopes.result?.value) throw new Error("Environment and issue filters did not scope cluster results");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-resource-tab="namespaces"]').click();
      const cluster = document.querySelector('[data-cluster-filter="cluster"]');
      cluster.value = "dev-k8s";
      cluster.dispatchEvent(new Event("change", { bubbles: true }));
    })()` });
    await assertText(cdp, (text) => text.includes("dev-app") && text.includes("显示 1 个命名空间") &&
      !text.includes("本地可恢复集群"), "Namespace view did not follow the selected cluster");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-resource-tab="clusters"]').click();
      document.querySelector('[data-cluster-clear]').click();
      document.querySelector('[data-cluster-details="dev-k8s"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("test-worker · NotReady") && text.includes("dev-app"), "Collection details omitted nodes or namespaces");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] [data-resource-close]").click()' });
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-cluster-details="local"]').click()` });
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] [data-collection-check="local"]').requestSubmit()` });
    await assertText(cdp, (text) => text.includes("本地可恢复集群") && text.includes("待接入"), "Local cluster could not refresh collection without closing details");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] [data-resource-close]").click()' });
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-cluster-editor="ownership-dev-k8s"]').click()` });
    await assertText(cdp, (text) => text.includes("请选择业务线后勾选命名空间。") && text.includes("保存归属"),
      "Namespace ownership did not start with business-line selection");
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 720, deviceScaleFactor: 1, mobile: true });
    const ownershipSetup = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const form = document.querySelector("dialog[open] [data-namespace-ownership]");
      const select = form.elements.businessId;
      const button = form.querySelector('button[type="submit"]');
      const choose = (id) => {
        select.value = id;
        select.dispatchEvent(new Event("change", { bubbles: true }));
      };
      const startsHidden = button.disabled && form.querySelector("[data-ownership-choices]").hidden;
      choose("yunfan");
      const list = form.querySelector('[aria-label="命名空间列表"]');
      const payments = form.querySelector('input[value="payments"]');
      const monitoring = form.querySelector('input[value="monitoring"]');
      const prefilled = monitoring.checked && !payments.checked;
      list.focus();
      list.scrollTop = list.scrollHeight;
      const scrollable = document.activeElement === list && list.scrollTop > 0 &&
        !list.contains(button) && button.getBoundingClientRect().bottom <= innerHeight;
      payments.checked = true;
      monitoring.checked = false;
      choose("platform");
      const otherLinePrefilled = payments.checked && !monitoring.checked;
      payments.checked = false;
      choose("yunfan");
      const draftPreserved = payments.checked && !monitoring.checked;
      form.requestSubmit();
      return startsHidden && prefilled && scrollable && otherLinePrefilled && draftPreserved &&
        !form.querySelector('input[value="retired-ns"]');
    })()` });
    if (!ownershipSetup.result?.value) throw new Error("Ownership choices, scroll region, or draft preservation failed");
    await assertText(cdp, (text) => text.includes("已保存当前业务线。其他业务线仍有未保存的勾选。"),
      "Business-scoped save should keep other drafts open");
    const actionsAreVisible = await cdp.send("Runtime.evaluate", {
      returnByValue: true,
      expression: `(() => {
        const dialog = document.querySelector("dialog[open]");
        const button = dialog.querySelector('button[type="submit"]');
        return button.getBoundingClientRect().bottom <= dialog.getBoundingClientRect().bottom;
      })()`,
    });
    if (!actionsAreVisible.result?.value) throw new Error("Ownership actions were clipped after the save status appeared");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] [data-namespace-ownership]");
      form.elements.businessId.value = "platform";
      form.elements.businessId.dispatchEvent(new Event("change", { bubbles: true }));
      form.requestSubmit();
    })()` });
    await assertText(cdp, (text) => !text.includes("保存归属") && text.includes("Kubernetes 集群管理"), "Namespace ownership did not save and close");
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const search = document.querySelector('[data-cluster-filter="query"]');
      search.value = "本地可恢复集群";
      search.dispatchEvent(new Event("input", { bubbles: true }));
    })()` });
    await assertDOM(cdp, `document.querySelector("[data-cluster-count]").innerText === "显示 1 / 1 个集群" &&
      document.querySelectorAll("[data-cluster-row]:not([hidden])").length === 1 &&
      document.querySelector("[data-cluster-row]:not([hidden])").dataset.cluster === "local" &&
      !document.querySelector("[data-cluster-rows]").innerText.includes("dev-k8s")`, "Cluster search did not filter the directory");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-cluster-action="delete"][data-id="local"]').click()` });
    await assertText(cdp, (text) => text.includes("删除集群连接") && text.includes("清理 kube-aiops"), "Cluster deletion confirmation did not render");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] [data-cluster-close]').click()` });
    await assertText(cdp, (text) => text.includes("本地可恢复集群") && text.includes("待接入"), "Canceling deletion changed the local connection");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-cluster-action="delete"][data-id="local"]').click();
      document.querySelector('dialog[open] button[type="submit"]').click();
    })()` });
    await assertDOM(cdp, `!!document.querySelector('[data-cluster-row][data-category="removed"] [data-cluster-action="reconnect"]')`, "Deleted local connection did not expose reconnect");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-cluster-action="reconnect"][data-id="local"]').click();
      document.querySelector('dialog[open] button[type="submit"]').click();
    })()` });
    await assertDOM(cdp, `!!document.querySelector('[data-cluster-row][data-cluster="local"]:not([data-category="removed"])')`, "Reconnect did not restore the local row");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector("[data-cluster-clear]").click(); document.querySelector('[data-cluster-editor="edit-dev-k8s"]').click();` });
    await assertText(cdp, (text) => text.includes("环境已锁定") && text.includes("取消"), "Cluster editor did not display the locked environment");
    const lockedEnvironment = await cdp.send("Runtime.evaluate", {
      expression: 'document.querySelector("dialog[open] [data-onboarding-mode] input[name=environment]").readOnly', returnByValue: true,
    });
    if (!lockedEnvironment.result?.value) throw new Error("A collected cluster must have a read-only environment");
    const catalogOrigin = "http://127.0.0.1:4173";
    await assertPage(cdp, `${catalogOrigin}/#/resources/environments`,
      (text) => text.includes("环境管理") && text.includes("新增环境"), "Environment catalog did not render");
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 720, deviceScaleFactor: 1, mobile: true });
    await assertDOM(cdp, `document.documentElement.scrollWidth <= document.documentElement.clientWidth`, "Catalog overflowed at 390 px");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-catalog-action="add"]').click()` });
    const idPattern = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const form = document.querySelector("[data-resource-catalog]");
      const id = form.elements.id;
      id.value = "new-dev";
      const valid = id.checkValidity();
      id.value = "INVALID";
      const invalid = !id.checkValidity();
      id.value = "";
      return valid && invalid && form.querySelector("footer").getBoundingClientRect().bottom <= innerHeight;
    })()` });
    if (!idPattern.result?.value) throw new Error("Catalog ID validation or mobile footer failed");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] [data-resource-close]').click()` });
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector('[data-catalog-action=detail]').click();
      document.querySelector('[data-detail-edit]').click();` });
    await assertDOM(cdp, `document.querySelector("[data-catalog-dialog] input[name=id]").readOnly &&
      document.querySelector("[data-catalog-id-fields]").hidden &&
      document.querySelector("[data-catalog-dialog] button[type=submit]").disabled`, "Existing ID must begin locked");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("[data-resource-catalog]");
      form.elements.name.value = "研发环境";
      form.elements.name.dispatchEvent(new Event("input", { bubbles: true }));
      form.querySelector("[data-resource-close]").click();
    })()` });
    await assertDOM(cdp, `document.querySelector("[data-catalog-discard]").open`, "Closing a modified draft did not ask for confirmation");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector("[data-keep-draft]").click();
      document.querySelector("[data-resource-catalog]").requestSubmit();` });
    await assertDOM(cdp, `!document.querySelector("[data-catalog-dialog]").open &&
      document.querySelector("[data-catalog-detail]").open &&
      document.querySelector('[data-entry-id=development] [data-catalog-action=detail]').textContent === "研发环境"`,
      "Name-only edit must preserve the current ID and update the open details");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector("[data-catalog-detail] [data-resource-close]").click();
      document.querySelector('[data-catalog-action=edit]').click();
      document.querySelector('[data-unlock-id]').click();
      document.querySelector("[data-resource-catalog]").elements.id.value = "retired-id";
      document.querySelector("[data-resource-catalog]").requestSubmit();` });
    await assertDOM(cdp, `document.querySelector("[name=id]").getAttribute("aria-invalid") === "true" &&
      document.querySelector('[id=catalog-id-error]').textContent.includes("历史 ID")`, "Server-side alias conflict did not identify the ID");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector("[name=id]").value = "new-dev";
      document.querySelector("[data-resource-catalog]").requestSubmit();` });
    await assertDOM(cdp, `!!document.querySelector('[data-entry-id=new-dev]') && !document.querySelector("[data-catalog-dialog]").open`, "Unlocked ID change was not saved");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector('[data-entry-id=new-dev] summary').click();
      document.querySelector('[data-catalog-action=delete]').click();
      document.querySelector("[data-resource-catalog]").requestSubmit();` });
    await assertDOM(cdp, `document.querySelector(".catalog-references li")?.textContent.includes("dev-k8s") &&
      !!document.querySelector("[data-copy-references]") && !!document.querySelector("[data-entry-id=new-dev]")`, "Deletion conflict must show references and keep the row");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: {
        writeText: async () => { throw new Error("fixture clipboard unavailable"); },
      } });
      document.querySelector("[data-copy-references]").click();
    })()` });
    await assertDOM(cdp, `document.querySelector("textarea[aria-label=待复制内容]")?.value === "dev-k8s"`,
      "Clipboard denial must offer the reference text");
    await cdp.send("Runtime.evaluate", { expression: `
      delete navigator.clipboard;
      document.querySelector('dialog[open] [data-resource-close]').click();` });
    await fetch(`${catalogOrigin}/test/catalog-mode?mode=save-error`);
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-catalog-action="add"]').click();
      const form = document.querySelector("[data-resource-catalog]");
      form.elements.id.value = "sandbox";
      form.elements.name.value = "沙盒";
      form.requestSubmit();
    })()` });
    await assertDOM(cdp, `document.querySelector("[data-catalog-form-status]")?.textContent.includes("操作失败") &&
      document.querySelector("[data-resource-catalog]").elements.name.value === "沙盒"`, "Failed creation did not preserve the draft");
    await fetch(`${catalogOrigin}/test/catalog-mode?mode=normal`);
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-resource-catalog]").requestSubmit()' });
    await assertDOM(cdp, `!!document.querySelector("[data-entry-id=sandbox]")`, "Catalog creation did not preserve the entered ID");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector('[data-entry-id=sandbox] summary').click();
      document.querySelector('[data-entry-id=sandbox] [data-catalog-action=delete]').click();
      document.querySelector("[data-resource-catalog]").requestSubmit();` });
    await assertDOM(cdp, `!document.querySelector("[data-entry-id=sandbox]")`, "Unreferenced catalog deletion failed");
    await cdp.send("Runtime.evaluate", { expression: `
      const search = document.querySelector('[data-catalog-search]');
      search.value = "no-match";
      search.dispatchEvent(new Event("input", { bubbles: true }));` });
    await assertText(cdp, text => text.includes("没有匹配的条目"), "Catalog search did not show an empty filter result");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('nav.catalog-tabs a[href="#/resources/business-lines"]').click()` });
    await assertText(cdp, (text) => text.includes("业务线 ID") && text.includes("云帆") && text.includes("新增业务线"), "Business catalog did not match the shared layout");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-entry-id=yunfan] [data-catalog-action=edit]').click();
      document.querySelector('[data-unlock-id]').click();
      const form = document.querySelector("[data-resource-catalog]");
      form.elements.id.value = "yunfan-app";
      form.requestSubmit();
    })()` });
    await assertDOM(cdp, `!!document.querySelector('[data-entry-id=yunfan-app]')`, "Business ID was not saved");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector('[data-entry-id=yunfan-app] summary').click();
      document.querySelector('[data-entry-id=yunfan-app] [data-catalog-action=delete]').click();
      document.querySelector("[data-resource-catalog]").requestSubmit();` });
    await assertDOM(cdp, `[...document.querySelectorAll(".catalog-references small")].map(el=>el.textContent).join("/") === "命名空间归属/角色范围"`,
      "Business deletion must distinguish namespace and role references");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector('dialog[open] [data-resource-close]').click();
      document.querySelector('nav.catalog-tabs a[href="#/resources/environments"]').click();` });
    await assertDOM(cdp, `document.querySelector('[data-catalog-kind=environments] [data-catalog-search]')?.value === "no-match"`,
      "Catalog tab switch lost environment filters");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('.resource-filters [data-catalog-action=clear]').click()` });
    await fetch(`${catalogOrigin}/test/catalog-mode?mode=load-error`);
    await assertPage(cdp, `${catalogOrigin}/#/resources/business-lines?case=unavailable`,
      text => text.includes("目录加载失败") && text.includes("重新加载"), "Catalog list failed without a retry state");
    await fetch(`${catalogOrigin}/test/catalog-mode?mode=normal`);
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector("[data-catalog-action=retry]").click()` });
    await assertDOM(cdp, `!!document.querySelector("[data-entry-id=yunfan-app]")`, "Catalog list did not recover in place");
    await fetch(`${catalogOrigin}/test/catalog-mode?mode=readonly`);
    await assertPage(cdp, `${catalogOrigin}/#/resources/business-lines?case=readonly`,
      text => text.includes("只读权限") && text.includes("云帆"), "Read-only catalog did not load");
    await assertDOM(cdp, `!document.querySelector("[data-catalog-action=add], [data-catalog-action=edit], [data-catalog-action=delete]") &&
      !!document.querySelector("[data-catalog-action=copy]")`, "Read-only catalog exposed a write action");
    await fetch(`${catalogOrigin}/test/catalog-mode?mode=normal`);
    await assertPage(cdp, `${catalogOrigin}/#/resources/business-lines`, text => text.includes("新增业务线"), "Catalog admin did not recover");
    const nav = await cdp.send("Runtime.evaluate", { expression: `(() => {
      const links = [...document.querySelectorAll(".workspace-nav > a")];
      const current = links.find((link) => link.getAttribute("aria-current") === "location");
      return {
        labels: links.map((link) => link.textContent).join("/"),
        indents: [...new Set(links.map((link) => getComputedStyle(link).paddingInlineStart))].length,
        current: current?.textContent,
        selectedBackground: current && getComputedStyle(current).backgroundColor,
        inactiveBackground: getComputedStyle(links[0]).backgroundColor,
      };
    })()`, returnByValue: true });
    const navigation = nav.result?.value;
    if (navigation?.labels !== "诊断控制台/资源管理/运维知识库/AI 服务/系统管理" || navigation.indents !== 1) {
      throw new Error("The five modules must be peers in the workspace navigation");
    }
    if (navigation.current !== "资源管理" || navigation.selectedBackground === navigation.inactiveBackground) {
      throw new Error("Workspace navigation must distinguish the active resource module");
    }
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/users",
      (text) => text.includes("账号类型") && text.includes("账号状态") && text.includes("最近登录") && text.includes("reader"), "User filters did not render");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-platform-select-all]").click()' });
    await assertText(cdp, (text) => text.includes("已选 1 项"), "Select all did not update the selection count");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-platform-batch]").click()' });
    await assertText(cdp, (text) => text.includes("已选 1 个账号") && text.includes("选择用户组"), "Batch assignment dialog did not open");
    const integrated = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const dialog = document.querySelector("dialog[open]");
      const select = dialog.querySelector("[data-assignment-kind]");
      select.value = "roles";
      select.dispatchEvent(new Event("change", { bubbles: true }));
      return dialog.querySelector('[data-assignment-options="groups"]').hidden &&
        !dialog.querySelector('[data-assignment-options="roles"]').hidden &&
        dialog.innerText.includes("管理员角色发生变更时，目标账号需重新登录");
    })()` });
    if (!integrated.result?.value) throw new Error("Authorization target did not switch to role checkboxes");
    const assignmentRoleIds = ["diagnosis-reader", "namespace-auditor", "system-admin"];
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] form");
      for (const id of ${JSON.stringify(assignmentRoleIds)}) form.querySelector('input[value="' + id + '"]').checked = true;
      form.requestSubmit(form.querySelector('button[value="assignment"]'));
    })()` });
    await assertText(cdp, (text) => text.includes("授权操作结果") && text.includes("已更新关联关系"), "Batch results did not display individual outcomes");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] a[href*="?record="]').click()` });
    await assertText(cdp, (text) => text.includes("授予角色") && text.includes("操作者") && text.includes("local:admin"),
      "Authorization result did not open the exact retained audit record");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/users",
      (text) => text.includes("reader") && text.includes("用户管理"), "The account list did not reload after viewing the audit");
    await assertText(cdp, (text) => text.includes("已选 0 项") && text.includes("LDAP 员工") && text.includes("全局管理与诊断查看"),
      "Batch grant did not show full administrator permissions while retaining the LDAP account type");
    await cdp.send("Runtime.evaluate", {
      awaitPromise: true,
      expression: `fetch("/test/admin-session?super=false").then(() => {
        location.hash = document.querySelector("[data-platform-row] a").hash;
      })`,
    });
    await assertText(cdp, (text) => text.includes("全局管理与诊断查看") && !text.includes("创建系统管理员"),
      "Ordinary administrator session did not load the account detail");
    const protectedLDAP = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const roles = document.querySelector('template[data-system-editor="batch"]').content;
      return document.querySelector('[data-platform-row] input[name="ids"]').disabled &&
        document.querySelector("[data-platform-delete]").disabled &&
        !document.querySelector('[data-system-open="assign"], [data-system-open="account-action"], [data-system-open="reset"]') &&
        !document.querySelector('a[href="#/admin/password"]') &&
        !roles.querySelector('input[value="system-admin"]') &&
        roles.querySelector('input[value="diagnosis-reader"]') && roles.querySelector('input[value="namespace-auditor"]') !== null;
    })()` });
    if (!protectedLDAP.result?.value) throw new Error("Ordinary administrator saw restricted account or password controls");
    const guardedPassword = await cdp.send("Runtime.evaluate", { awaitPromise: true, returnByValue: true, expression: `new Promise((resolve) => {
      const timer = setTimeout(() => resolve(false), 2000);
      function onRedirect() {
        if (location.hash !== "#/admin/users") return;
        window.removeEventListener("hashchange", onRedirect);
        clearTimeout(timer);
        resolve(!document.querySelector('[data-identity-resource="password"]'));
      }
      window.addEventListener("hashchange", onRedirect);
      location.hash = "#/admin/password";
    })` });
    if (!guardedPassword.result?.value) throw new Error("LDAP administrator could open the local password route");
    await cdp.send("Runtime.evaluate", { awaitPromise: true, expression: 'fetch("/test/admin-session")' });
    await assertPage(cdp, "http://127.0.0.1:4173/?local-admin-session#/admin/password",
      (text) => text.includes("为当前本地账号设置新密码"), "Local administrator lost the password route");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/users",
      (text) => text.includes("全局管理与诊断查看") && text.includes("创建系统管理员"),
      "Super administrator session did not restore account maintenance");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-system-open="assign"]').click();
      const form = document.querySelector("dialog[open] form");
      const kind = form.querySelector("[data-assignment-kind]");
      kind.value = "roles";
      kind.dispatchEvent(new Event("change", { bubbles: true }));
      const mode = form.querySelector("[data-assignment-mode]");
      mode.value = "remove";
      mode.dispatchEvent(new Event("change", { bubbles: true }));
      const search = form.querySelector("[data-assignment-search]");
      search.value = "命名空间";
      search.dispatchEvent(new Event("input", { bubbles: true }));
      if (form.querySelectorAll('[data-assignment-options="roles"] [data-assignment-choice]:not([hidden])').length !== 1) {
        throw new Error("Assignment search did not filter the current role options");
      }
      search.value = "";
      search.dispatchEvent(new Event("input", { bubbles: true }));
      for (const id of ${JSON.stringify(assignmentRoleIds)}) form.querySelector('input[value="' + id + '"]').checked = true;
      form.requestSubmit(form.querySelector('button[value="assignment"]'));
    })()` });
    await assertText(cdp, (text) => text.includes("授权操作结果") && text.includes("已更新关联关系"), "Single authorization did not show its outcome");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] footer [data-system-close]").click()' });
    await assertText(cdp, (text) => text.includes("用户组 运维") && !text.includes("全局管理与诊断查看"),
      "Revoking multiple roles did not restore scoped LDAP permissions");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-system-open=guest]").click()' });
    await assertText(cdp, (text) => text.includes("临时密码") && text.includes("取消"), "Create visitor dialog did not open");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] footer [data-system-close]").click()' });
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const kind = document.querySelector('[data-platform-filter="kind"]');
      kind.value = "guest";
      kind.dispatchEvent(new Event("change", { bubbles: true }));
    })()` });
    await assertText(cdp, (text) => text.includes("暂无符合条件的账号") && text.includes("已选 0 项") && text.includes("请选择一个账号"),
      "Filtering should clear hidden selections and unrelated details");
    const inlineSearch = await cdp.send("Runtime.evaluate", { expression: `(() => {
      const kind = document.querySelector('[data-platform-filter="kind"]');
      kind.value = "";
      const input = document.querySelector('[data-platform-filter="query"]');
      input.focus();
      input.value = "reader";
      input.dispatchEvent(new Event("input", { bubbles: true }));
      const audit = document.querySelector('.account-detail-header a[href*="account="]');
      return input === document.activeElement && !!document.querySelector('.account-detail-header [data-system-open="assign"]') &&
        new URLSearchParams(audit.hash.split("?")[1]).get("account").startsWith("ldap:cn=reader");
    })()`, returnByValue: true });
    if (!inlineSearch.result?.value) throw new Error("Unique account search did not restore details, focus, or the account audit shortcut");
    await assertText(cdp, (text) => text.includes("生效权限及来源") && text.includes("用户组 运维") &&
      text.includes("直接授予"), "User detail omitted permission origins");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-system-open="account-action"]').click()` });
    await assertText(cdp, (text) => text.includes("确认停用") && text.includes("确认"), "Account disable did not open its confirmation");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] footer [data-system-close]").click()' });
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-system-tab="bindings"]').click()` });
    await assertText(cdp, (text) => text.includes("直接角色") && text.includes("访客只读") && text.includes("分配或撤销"), "Account associations did not render");
    await assertAccountDetailLayout(cdp, 1440);
    await assertAccountDetailLayout(cdp, 390);
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-system-open="assign"]').click()` });
    await assertText(cdp, (text) => text.includes("分配用户组或角色") && text.includes("授权对象"), "Account assignment did not open from associations");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/ldap",
      (text) => text.includes("LDAP 连接配置") && text.includes("30 分钟"), "Authentication summaries did not render");
    await assertAuthenticationLayout(cdp, 1440, 222);
    await assertAuthenticationLayout(cdp, 390, 0);
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector(".auth-session-summary").click();
      window.saveFixtureSessionMinutes = (value) => {
        const input = document.querySelector("#session-minutes");
        input.value = value;
        input.dispatchEvent(new Event("input", { bubbles: true }));
        input.form.querySelector("button").click();
      };
      window.saveFixtureSessionMinutes("4");
    })()` });
    await assertText(cdp, (text) => text.includes("请输入 5 至 480 之间的整数。"), "Invalid duration was not explained");
    await cdp.send("Runtime.evaluate", { expression: `window.saveFixtureSessionMinutes("90")` });
    await assertText(cdp, (text) => text.includes("当前设置未更改"), "Session policy save failure was not shown");
    await cdp.send("Runtime.evaluate", { expression: `window.saveFixtureSessionMinutes("60")` });
    await assertText(cdp, (text) => text.includes("60 分钟") && text.includes("下次登录时生效"), "Saved duration did not update the summary");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/ldap",
      (text) => text.includes("60 分钟"), "Saved duration did not persist after reload");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector(".auth-ldap-card > summary").click()` });
    await assertText(cdp, (text) => text.includes("测试待启用配置"), "Expanded LDAP editor panels did not render");
    await assertLDAPEditorLayout(cdp, 1440, false);
    await assertLDAPEditorLayout(cdp, 390, true);
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-identity-resource="ldap"] button[value="test"]').click()` });
    await assertText(cdp, (text) => text.includes("请输入 LDAP 测试员工账号"), "Missing LDAP employee credentials were not explained");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector('[data-identity-resource="ldap"]');
      form.elements.testUsername.value = "fixture-employee";
      form.elements.testPassword.value = "fixture-password";
      form.querySelector('button[value="test"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("API Pod 无法建立到 LDAP 端口的 TCP 连接"), "LDAP TCP connection failure did not render");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector('[data-identity-resource="ldap"]');
      form.elements.url.value = "ldap://example.test";
      form.elements.allowPlainLDAP.click();
      form.elements.baseDN.value = "dc=fixed,dc=test";
      form.elements.baseDN.dispatchEvent(new Event("input", { bubbles: true }));
      form.querySelector('button[value="test"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("均成功，可以保存"), "LDAP test did not update the verification panel");
    const ldapFieldsCleared = await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector('[data-identity-resource="ldap"]');
      return form.elements.testUsername.value === "" && form.elements.testPassword.value === "";
    })()`, returnByValue: true });
    if (!ldapFieldsCleared.result?.value) throw new Error("Successful LDAP test did not clear employee credentials");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-identity-resource="ldap"] button[type="submit"]:not([value="test"])').click()` });
    await assertText(cdp, (text) => text.includes("已保存") && text.includes("已启用"), "LDAP save did not show confirmation in its own panel");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/access/groups",
      (text) => text.includes("新建用户组") && text.includes("运维"), "User group tab did not render");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-system-open="role:guest-readonly"]').click()` });
    await assertText(cdp, (text) => text.includes("预置角色的权限固定") && text.includes("历史诊断查看"), "Group link did not open the shared read-only role viewer");
    await cdp.send("Runtime.evaluate", { awaitPromise: true, expression: `new Promise(resolve => {
      const dialog = document.querySelector("dialog[open]");
      dialog.addEventListener("close", resolve, { once: true });
      dialog.querySelector("[data-system-close]").click();
    })` });
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-system-open="group:ops"]').click()` });
    const rolePreselected = await cdp.send("Runtime.evaluate", { returnByValue: true,
      expression: `document.querySelector('dialog[open] input[name="roles"]').checked` });
    if (!rolePreselected.result?.value) throw new Error("Group editor did not preload existing role associations");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] button[value="group-save"]').click()` });
    await assertText(cdp, (text) => text.includes("用户组保存结果"), "Group save did not show its result");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] footer [data-system-close]').click()` });
    await assertText(cdp, (text) => !text.includes("用户组保存结果") && text.includes("新建用户组"), "Group save did not refresh the list");
    await assertPage(cdp, "http://127.0.0.1:4173/?group-editor#/admin/access/groups",
      text => text.includes("新建用户组") && text.includes("查看成员权限"), "Group editor did not reload");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-system-open="group:"]').click();
      const form = document.querySelector("dialog[open] form");
      form.elements.name.value = "管理员演练组";
      form.querySelector("[data-group-admin]").click();
      form.querySelector("[data-group-save]").click();
    })()` });
    await assertText(cdp, text => text.includes("确认管理员角色变更") && text.includes("当前成员 0 人") && text.includes("后续加入"),
      "New administrator group did not confirm empty membership and future inheritance");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] [data-group-confirm]').click()` });
    await assertText(cdp, text => text.includes("用户组保存结果") && text.includes("查看本次审计"), "Administrator group save did not link to audit");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] footer [data-system-close]').click()` });
    await assertText(cdp, text => text.includes("管理员演练组") && !text.includes("用户组保存结果"), "New administrator group was not listed");
    await cdp.send("Runtime.evaluate", { awaitPromise: true, expression: 'fetch("/test/admin-session?super=false")' });
    await assertPage(cdp, "http://127.0.0.1:4173/?ordinary-group-view#/admin/access/groups", text => text.includes("管理员演练组"), "Could not reload groups as ordinary administrator");
    const lockedGroup = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const view = document.querySelector('[data-system-open="group:administrator-exercise"]');
      const create = document.querySelector('template[data-system-editor="group:"]').content;
      view.click();
      return view.textContent === "查看" && create.querySelector("[data-group-admin]").disabled &&
        !document.querySelector('[data-system-open="remove:administrator-exercise"]') &&
        !document.querySelector('dialog[open] button[value="group-save"]');
    })()` });
    if (!lockedGroup.result?.value) throw new Error("Ordinary administrator could edit or assign an administrator group");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] [data-system-close]").click()' });
    await cdp.send("Runtime.evaluate", { awaitPromise: true, expression: 'fetch("/test/admin-session")' });
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(\'.portal-sidebar a[href="#/admin/access"]\').click()' });
    await assertText(cdp, text => ["角色", "用户组", "全选本页", "授权清单", "预览并保存"].every(label => text.includes(label)),
      "Permission management entry did not display the role workspace");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] form");
      const field = form.querySelector("[data-pc-query]");
      field.value = "数据源管理";
      field.dispatchEvent(new Event("input", { bubbles: true }));
    })()` });
    const sourcePlacement = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const point = document.querySelector('[data-pc-check="diagnosis.connector.read"]');
      if (!point?.closest(".permission-list-group").textContent.includes("资源管理 › 平台目录")) return false;
      document.querySelector("[data-pc-read]").click();
      return point.isConnected === false && document.querySelectorAll("[data-pc-check]:checked").length === 1;
    })()` });
    if (!sourcePlacement.result?.value) throw new Error("Datasource permissions were misplaced or read-only batch picked a write action");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-role-picker] [data-system-open="role:namespace-auditor"]').click()` });
    await assertText(cdp, text => text.includes("编辑角色 · 命名空间审计员"), "Role picker did not change the active editor");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-role-picker] [data-system-open="role:diagnosis-reader"]').click()` });
    await assertText(cdp, text => text.includes("编辑角色 · 诊断观察员") && text.includes("总待添加 1 项"), "Role picker lost the edited draft");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(\'main a[href="#/admin/access/catalog"]\').click()' });
    await assertText(cdp, text => ["按业务页面查看权限", "点击详情查看接口与授权条件", "权限目录"].every(label => text.includes(label)),
      "Interface permission catalog did not render independent modules");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector('[data-pc-module="knowledge"]').click();
      const query = document.querySelector("[data-pc-query]");
      query.value = "knowledge.workflow.publish";
      query.dispatchEvent(new Event("input", { bubbles: true }));
      document.querySelector('[data-pc-point="knowledge.workflow.publish"]').click();
    })()` });
    await assertText(cdp, text => text.includes("action=publish") && text.includes("/api/v1/wiki/candidates/{id}") && !text.includes("保存草稿"),
      "Catalog search did not isolate the publish action");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-pc-details] a[href*="permission="]').click()` });
    await assertText(cdp, text => text.includes("授权清单") && text.includes("1 个接口权限点"),
      "Catalog did not carry the permission search into the role workspace");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/access/catalog",
      text => text.includes("按业务页面查看权限"), "Could not return to the read-only permission catalog");
    await assertRolePermissionSelection(cdp);
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] footer [data-system-close]').click()` });
    await assertText(cdp, text => text.includes("接口授权检查") && !text.includes("角色保存结果"), "Role list did not refresh after confirming the save");
    const configuredScope = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const form = document.querySelector("[data-role-workspace] dialog[open] form");
      if (!document.querySelector('[data-system-open="role:interface-audit"][aria-current=true]') ||
          form?.dataset.id !== "interface-audit" || form.querySelectorAll("[data-role-grant]").length !== 3) return false;
      form.querySelector('[data-pc-module="system"]').click();
      const filter = form.querySelector("[data-pc-filter]");
      filter.value = "configured";
      filter.dispatchEvent(new Event("change", { bubbles: true }));
      const point = form.querySelector('[data-pc-point="system.audit.list"]');
      point?.click();
      const visible = Boolean(point?.hasAttribute("data-pc-configured")) &&
        form.querySelector("[data-pc-details]").textContent.includes("已保存");
      const audit = [...form.querySelectorAll("[data-role-grant]")].find(row => JSON.parse(row.dataset.roleGrant).code === "system.audit.list");
      audit.querySelector("[data-role-grant-remove]").click();
      const removed = !form.querySelector('[data-pc-point="system.audit.list"]');
      document.querySelector("dialog[open] header [data-system-close]").click();
      return visible && removed;
    })()` });
    if (!configuredScope.result?.value) throw new Error("Role editor did not show or refresh configured interface scopes");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/access?role=missing-role",
      text => text.includes("角色不存在或已不可见"), "Missing role did not show a recovery message");
    await assertDOM(cdp, '!document.querySelector("[data-role-edit]")', "Missing role selected a different role");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/access/roles",
      (text) => text.includes("权限管理") && text.includes("权限目录") && text.includes("新建角色") &&
        text.includes("编辑角色 · 诊断观察员"), "Legacy role entry did not open the shared workspace");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const toggle = document.querySelector("[data-role-toggle]");
      if (toggle?.offsetWidth && toggle.getAttribute("aria-expanded") === "false") toggle.click();
    })()` });
    await assertText(cdp, text => text.includes("访客只读") && text.includes("命名空间审计员"),
      "Role picker did not show preset and custom roles");
    const permissionNames = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `({
      title: document.querySelector("main h1")?.textContent,
      tab: document.querySelector(".portal-sidebar [aria-current=page]")?.textContent,
      catalog: document.querySelector('main a[href="#/admin/access/catalog"]')?.textContent
    })` });
    if (permissionNames.result?.value?.title !== "权限管理" || permissionNames.result?.value?.tab !== "权限管理" ||
        permissionNames.result?.value?.catalog !== "权限目录") throw new Error("Permission workspace labels do not match their purpose");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector("[data-pc-check]:not(:disabled)").click();
      document.querySelector('[data-system-open="remove:namespace-auditor"]').click();
    })()` });
    await assertText(cdp, text => text.includes("确认删除") && text.includes("命名空间审计员"), "Delete role dialog did not open");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog:modal footer [data-system-close]").click()' });
    await assertDOM(cdp, 'Boolean(document.querySelector("[data-role-edit][data-id=diagnosis-reader] [data-pc-check]:checked"))',
      "Cancelling role deletion lost the active role or selection");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-system-open="role:"]').click()` });
    await assertDOM(cdp, 'document.querySelector("[data-role-edit]")?.dataset.id === ""', "Create role reused the active role ID");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] form");
      form.elements.name.value = "浏览器检查";
      const realFetch = window.fetch;
      window.fetch = (input, options) => {
        if (!String(input).startsWith("/api/v1/admin/namespace-business?cluster=")) return realFetch(input, options);
        window.fetch = realFetch;
        return Promise.resolve(new Response("", { status: 503 }));
      };
      const cluster = form.querySelector('[name="cluster"]');
      cluster.value = "local";
      cluster.dispatchEvent(new Event("change", { bubbles: true }));
    })()` });
    await assertText(cdp, (text) => text.includes("命名空间暂不可用") && text.includes("重试加载"),
      "Namespace directory failure did not give a retry");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] form");
      form.querySelector("[data-scope-add]").click();
      if (form.querySelector("[data-saved-scope]")) throw new Error("Namespace failure added an overbroad grant");
      form.querySelector("[data-scope-retry]").click();
    })()` });
    for (let attempt = 0; attempt < 40; attempt += 1) {
      const loaded = await cdp.send("Runtime.evaluate", { returnByValue: true,
        expression: `Boolean(document.querySelector('dialog[open] input[name="namespace"][value="payments"]'))` });
      if (loaded.result?.value) break;
      if (attempt === 39) throw new Error("Role editor did not populate namespaces");
      await sleep(100);
    }
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] button[value="role-preview"]').click()` });
    await assertText(cdp, (text) => text.includes("请添加至少一项授权范围"), "Saving used an uncommitted scope");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] form");
      for (const name of ["payments", "monitoring"]) form.querySelector('input[name="namespace"][value="' + name + '"]').click();
      form.querySelector('[data-scope-add="preview"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("新增权限 · 2 项") && text.includes("payments") && text.includes("monitoring") && text.includes("确认保存"),
      "Role preview did not display both selected namespaces");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("dialog[open] form");
      form.querySelector("[data-role-back]").click();
      if (form.querySelectorAll("[data-saved-scope]").length !== 2) throw new Error("Preview lost the draft");
      form.querySelector('button[value="role-preview"]').click();
      form.querySelector('button[value="role-save"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("角色名称已使用") && text.includes("确认保存"), "Role editor did not keep the form open on conflict");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] header [data-system-close]").click()' });
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/users",
      (text) => text.includes("reader") && text.includes("删除用户"), "User deletion is missing from the selection bar");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const button = document.querySelector("[data-platform-delete]");
      if (!button.disabled) throw new Error("Deletion was enabled without a selection");
      document.querySelector('[data-platform-row] input[name="ids"]').click();
      button.click();
    })()` });
    await assertText(cdp, (text) => text.includes("确定删除「reader」") && text.includes("无法通过原 LDAP 身份再次登录"), "Deletion confirmation did not show the selected account or impact");
    const cancelFocused = await cdp.send("Runtime.evaluate", { expression: 'document.activeElement.textContent === "取消"', returnByValue: true });
    if (!cancelFocused.result?.value) throw new Error("Deletion dialog must focus Cancel");
    await cdp.send("Runtime.evaluate", { expression: 'document.activeElement.click()' });
    await assertText(cdp, (text) => text.includes("reader") && !text.includes("确定删除"), "Cancelling deletion did not keep the account");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector("[data-platform-delete]").click();
      document.querySelector('dialog[open] button[value="delete"]').click();
    })()` });
    await assertText(cdp, (text) => text.includes("共 0 个账号") && !text.includes("reader"), "Deleted account still appeared in the list");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/operations",
      (text) => text.includes("操作审计") && text.includes("创建账号") && text.includes("local:guest"), "Operation audit did not render");
    await assertText(cdp, (text) => text.includes("2026年11月18日15:43:19") && ["3 天", "5 天", "7 天"].every((label) => text.includes(label)), "Audit time or default retention did not render");
    await assertText(cdp, (text) => text.includes("共 76 条") && text.includes("第 1 / 8 页"), "Audit did not default to 10 rows per page");
    for (const width of [1440, 390, 320]) {
      await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: false });
      await assertDOM(cdp, `(() => {
        const footer = document.querySelector("[data-pagination]");
        const nav = footer.querySelector(".page-navigation").getBoundingClientRect();
        const prev = footer.querySelector("[data-audit-previous]").getBoundingClientRect();
        const next = footer.querySelector("[data-audit-next]").getBoundingClientRect();
        const size = footer.querySelector("[data-audit-limit]").getBoundingClientRect();
        return document.documentElement.scrollWidth <= document.documentElement.clientWidth &&
          footer.innerText.includes("显示第 1–10 条 · 共 76 条") &&
          Math.abs(prev.top - size.top) < 2 && Math.abs(next.top - size.top) < 2 && size.right <= nav.right + 1 &&
          size.width < 135 && document.querySelector("[data-audit-previous]").disabled;
      })()`, `Audit pagination must share the recent diagnostics layout at ${width}`);
    }
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-next]").click()' });
    await assertText(cdp, (text) => text.includes("第 2 / 8 页") && !text.includes("local:guest"), "Audit next page kept first-page results");
    await assertPage(cdp, "about:blank", (text) => text === "", "Audit document was not cleared");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/operations?page=2",
      (text) => text.includes("第 2 / 8 页"), "Audit page number did not survive a fresh load");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-previous]").click()' });
    await assertText(cdp, (text) => text.includes("第 1 / 8 页") && text.includes("local:guest"), "Audit previous page failed after refresh");
    await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const select = document.querySelector("[data-audit-limit]");
      select.value = "custom";
      select.dispatchEvent(new Event("change", { bubbles: true }));
      const form = document.querySelector("[data-audit-limit-form]");
      form.elements.customLimit.value = "13";
      form.requestSubmit();
    })()` });
    await assertText(cdp, (text) => text.includes("第 1 / 6 页"), "Custom audit page size did not recalculate pages");
    const customPage = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `({
      size: document.querySelector("[data-audit-limit]").value,
      rows: document.querySelectorAll("[data-audit-detail]").length,
      saved: new URLSearchParams(location.hash.split("?")[1]).get("limit"),
    })` });
    if (customPage.result?.value?.size !== "13" || customPage.result?.value?.rows !== 13 || customPage.result?.value?.saved !== "13") {
      throw new Error("Custom audit page size was not applied or retained in the URL");
    }
    for (const [size, pages, rows] of [[50, 2, 50], [20, 4, 20]]) {
      await cdp.send("Runtime.evaluate", { expression: `(() => {
        const select = document.querySelector("[data-audit-limit]");
        select.value = "${size}";
        select.dispatchEvent(new Event("change", { bubbles: true }));
      })()` });
      await assertText(cdp, (text) => text.includes("共 76 条") && text.includes(`第 1 / ${pages} 页`), "Audit page size change did not recalculate pages");
      const count = await cdp.send("Runtime.evaluate", { returnByValue: true,
        expression: 'document.querySelectorAll("[data-audit-detail]").length' });
      if (count.result?.value !== rows) throw new Error(`Audit page size ${size} returned ${count.result?.value} rows`);
    }
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 820, deviceScaleFactor: 1, mobile: false });
    const auditLayout = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const table = document.querySelector('.audit-records [role="region"]');
      return table.tabIndex === 0 && table.scrollWidth > table.clientWidth && document.documentElement.scrollWidth <= innerWidth;
    })()` });
    if (!auditLayout.result?.value) throw new Error("Audit table must scroll within the mobile layout and support keyboard focus");
    await cdp.send("Emulation.clearDeviceMetricsOverride");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("[data-audit-filter]");
      form.elements.account.value = "批量操作";
      form.requestSubmit();
    })()` });
    await assertText(cdp, (text) => text.includes("共 1 条") && text.includes("批量加入用户组") && !text.includes("local:guest"),
      "Audit account search did not narrow the list before opening the batch");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(\'[data-audit-detail="75"]\').click()' });
    await assertText(cdp, (text) => text.includes("批次结果") && text.includes("ldap:alice") && text.includes("查看同批次"), "Audit batch detail did not render per-target outcomes");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-show-batch]").click()' });
    await assertText(cdp, (text) => text.includes("清除批次") && text.includes("ldap:alice") && !text.includes("local:guest"), "Batch filter did not exclude unrelated records");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-next]").click()' });
    await assertText(cdp, (text) => text.includes("ldap:bob") && text.includes("第 2 / 2 页") && !text.includes("ldap:alice"), "Audit paging did not advance within the batch");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(\'[data-audit-detail="54"]\').click()' });
    await assertText(cdp, (text) => text.includes("失败原因") && text.includes("账号已停用"), "Audit details omitted a per-target failure reason");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-close]").click(); document.querySelector("[data-audit-previous]").click();' });
    await assertText(cdp, (text) => text.includes("ldap:alice") && !text.includes("ldap:bob"), "Audit paging did not return to the first batch page");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-clear-batch]").click()' });
    await assertText(cdp, (text) => text.includes("local:guest") && !text.includes("清除批次"), "Clearing the audit batch failed");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector("[data-audit-edit]").click();
      const form = document.querySelector("[data-audit-retention]");
      form.elements.low.value = "2";
      form.elements.medium.value = "6";
      form.elements.high.value = "9";
      form.requestSubmit();
    })()` });
    await assertText(cdp, (text) => text.includes("已保存保留策略") && text.includes("local:guest") && ["2 天", "6 天", "9 天"].every((label) => text.includes(label)), "Audit retention did not save");
    const zeroMedium = `(() => {
      document.querySelector("[data-audit-edit]").click();
      const form = document.querySelector("[data-audit-retention]");
      form.elements.medium.value = "0";
      form.requestSubmit();
    })()`;
    await cdp.send("Runtime.evaluate", { expression: zeroMedium });
    await assertText(cdp, (text) => text.includes("确认不保留审计记录") && text.includes("清除中风险"), "Disabling a retention tier did not show an explicit confirmation");
    const auditCancel = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: 'document.activeElement.matches("[data-audit-back]")' });
    if (!auditCancel.result?.value) throw new Error("Audit purge confirmation must focus Cancel");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-back]").click(); document.querySelector("[data-audit-close]").click()' });
    if (await fetch("http://127.0.0.1:4173/test/audit-saves").then((response) => response.json()) !== 1) throw new Error("Cancelling audit purge still saved the policy");
    await cdp.send("Runtime.evaluate", { expression: zeroMedium });
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-confirm]").requestSubmit()' });
    await assertText(cdp, (text) => text.includes("不保留") && text.includes("local:guest") && !text.includes("批量加入用户组"), "Disabling audit retention did not remove affected records");

    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/operations?risk=%E9%AB%98",
      (text) => text.includes("local:guest") && text.includes("编辑保留策略"), "Audit filter deep link did not load");
    const filterReady = await cdp.send("Runtime.evaluate", { returnByValue: true, awaitPromise: true, expression: `new Promise(resolve => {
      const ready = () => document.querySelector('[data-audit-filter] select[name=risk]')?.value === "高";
      if (ready()) { resolve(true); return; }
      const observer = new MutationObserver(() => { if (ready()) { observer.disconnect(); resolve(true); } });
      observer.observe(document.querySelector("#app"), { childList: true, subtree: true });
      setTimeout(() => { observer.disconnect(); resolve(false); }, 3000);
    })` });
    if (!filterReady.result?.value) throw new Error("Audit view was not initialized with the deep link filter");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-audit-edit]").click()' });
    await fetch("http://127.0.0.1:4173/test/require-auth");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const form = document.querySelector("[data-audit-retention]");
      form.elements.low.value = "4";
      form.requestSubmit();
    })()` });
    await assertText(cdp, (text) => text.includes("登录后可继续使用操作审计") && !text.includes("local:guest"), "Expired audit session did not clear the page and request sign-in");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      const login = document.querySelector("[data-login]");
      login.elements.username.value = "portal-test";
      login.elements.password.value = "fixture-password";
      login.requestSubmit();
    })()` });
    await assertText(cdp, (text) => text.includes("local:guest") && text.includes("2 天") && !text.includes("4 天"), "Audit login did not return to a read-only refresh of the current route");
    const auditFilterState = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: 'document.querySelector("[data-audit-filter] select[name=risk]").value' });
    if (auditFilterState.result?.value !== "高" || await fetch("http://127.0.0.1:4173/test/audit-saves").then((response) => response.json()) !== 2) {
      throw new Error("Audit sign-in lost the filter or replayed the unsaved PUT");
    }
    await fetch("http://127.0.0.1:4173/test/admin-session?super=false");
    await cdp.send("Runtime.evaluate", { expression: `(() => {
      document.querySelector("[data-audit-edit]").click();
      const form = document.querySelector("[data-audit-retention]");
      form.elements.low.value = "4";
      form.requestSubmit();
    })()` });
    await assertText(cdp, (text) => text.includes("无访问权限") && !text.includes("需要身份认证"),
      "Audit retention permission denial incorrectly prompted sign-in");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/operations",
      (text) => text.includes("审计保留策略") && text.includes("local:guest") && !text.includes("编辑保留策略"), "Ordinary administrators should only read audit retention");
    await fetch("http://127.0.0.1:4173/test/admin-session");
    await assertPage(cdp, "http://127.0.0.1:4173/#/admin/clusters",
      (text) => text.includes("Kubernetes 集群管理") && text.includes("接入集群"), "Legacy cluster route did not lead to resource management");
    await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-cluster-editor="choose"]').click(); document.querySelector('[data-cluster-editor="push"]').click();` });
    await assertDOM(cdp, `!!document.querySelector('dialog[open] form[data-onboarding-mode="push"]')`, "Collector enrollment dialog did not render");
    await cdp.send("Runtime.evaluate", {
      expression: `(() => {
        const form = document.querySelector("[data-onboarding-mode]");
        form.elements.id.value = "dev-yunfan-01";
        form.elements.name.value = "研发实例";
        form.elements.environment.value = "研发环境";
        form.elements.business.value = "云帆";
        form.elements.group.value = "应用集群";
        form.requestSubmit();
      })()`,
    });
    await assertText(cdp, (text) => text.includes("请将上报凭据保存到采集端 Secret"), "Enrollment did not return credentials");
    await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog[open] [data-cluster-close]").click()' });
    await assertText(cdp, (text) => text.includes("Kubernetes 集群管理") && !text.includes("上报凭据保存"), "Enrollment did not return to the cluster list");

    await assertIncidentLifecycle(cdp);
    await assertRemainingDiagnosticPages(cdp);
    await assertDatasourceTabs(cdp, "http://127.0.0.1:4173");
    await assertPortalFollowupPrototypes(cdp);
    await assertPermissionPrototype(cdp);
    await assertAIIntegrationPrototypes(cdp);
    await assertJavaRuntimeWorkspace(cdp);
  } finally {
    cdp.close();
  }

  console.log("Portal browser E2E: PASS");
} finally {
  chrome.kill("SIGTERM");
  if (chrome.exitCode === null) await once(chrome, "exit");
  await rm(userDataDir, {
    recursive: true,
    force: true,
    maxRetries: 5,
    retryDelay: 100,
  });
}

async function waitForPage(debugPort) {
  const url = `http://127.0.0.1:${debugPort}/json/list`;
  let lastError;
  // Chrome can take over 30 seconds to open DevTools on a cold CI runner.
  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    try {
      const response = await fetch(url, { signal: AbortSignal.timeout(2_000) });
      if (response.ok) {
        const pages = await response.json();
        const page = pages.find(
          (item) => item.type === "page" && item.webSocketDebuggerUrl,
        );
        if (page) return page;
      }
    } catch (error) {
      lastError = error;
    }
    await sleep(100);
  }
  throw new Error(`Chrome DevTools endpoint did not become ready: ${lastError ?? "unknown error"}`);
}

// 按原型验证两块默认折叠、桌面侧栏和移动工作区。
async function assertAuthenticationLayout(cdp, width, sidebarWidth) {
  await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: width < 680 });
  const result = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `({
    session: document.querySelector(".auth-session-card")?.open,
    ldap: document.querySelector(".auth-ldap-card")?.open,
    sidebar: document.querySelector(".portal-sidebar")?.getBoundingClientRect().width,
    overflows: document.documentElement.scrollWidth > innerWidth,
    active: document.querySelector(".portal-sidebar [aria-current=page]")?.textContent
  })` });
  const layout = result.result?.value;
  if (!layout || layout.session !== false || layout.ldap !== false || layout.sidebar !== sidebarWidth ||
      layout.overflows || layout.active !== "认证配置") {
    throw new Error(`Authentication layout at ${width}px: ${JSON.stringify(layout)}`);
  }
}

async function assertLDAPEditorLayout(cdp, width, stacked) {
  await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: width < 680 });
  const result = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector('[data-identity-resource="ldap"]');
    const [connection, validation] = form.querySelectorAll(".auth-ldap-section");
    const bounds = connection.getBoundingClientRect();
    const testBounds = validation.getBoundingClientRect();
    return {
      stacked: testBounds.top >= bounds.bottom,
      usable: ["url", "bindDN", "baseDN", "testUsername", "testPassword"].every(name => {
        const field = form.elements[name];
        const input = field.getBoundingClientRect();
        const label = field.closest("label").getBoundingClientRect();
        return input.top > label.top + 8 && input.width >= label.width - 1 && input.height >= 36;
      }),
      plainAligned: (() => {
        const field = form.elements.allowPlainLDAP;
        const checkbox = field.getBoundingClientRect();
        const text = field.nextElementSibling.getBoundingClientRect();
        return checkbox.right < text.left &&
          Math.abs(checkbox.top + checkbox.height / 2 - text.top - text.height / 2) <= 1;
      })(),
      clipped: document.documentElement.scrollWidth > innerWidth,
      advanced: form.querySelector(".auth-ldap-advanced")?.open,
      steps: validation.querySelectorAll("[data-ldap-step]").length,
      saveLocked: form.querySelector('button[type="submit"]:not([value="test"])').disabled,
    };
  })()` });
  const layout = result.result?.value;
  if (!layout || layout.stacked !== stacked || !layout.usable || !layout.plainAligned || layout.clipped || layout.advanced ||
      layout.steps !== 4 || !layout.saveLocked) {
    throw new Error(`LDAP editor layout at ${width}px: ${JSON.stringify(layout)}`);
  }
}

async function createCdpClient(webSocketUrl) {
  const socket = new WebSocket(webSocketUrl);
  const pending = new Map();
  let sequence = 0;

  await new Promise((resolve, reject) => {
    socket.addEventListener("open", resolve, { once: true });
    socket.addEventListener("error", reject, { once: true });
  });

  socket.addEventListener("message", (event) => {
    const message = JSON.parse(String(event.data));
    if (!message.id) return;
    const request = pending.get(message.id);
    if (!request) return;
    pending.delete(message.id);
    if (message.error) {
      request.reject(new Error(message.error.message ?? "Chrome DevTools error"));
      return;
    }
    request.resolve(message.result ?? {});
  });

  return {
    send(method, params = {}) {
      sequence += 1;
      const id = sequence;
      const promise = new Promise((resolve, reject) => {
        pending.set(id, { resolve, reject });
      });
      socket.send(JSON.stringify({ id, method, params }));
      return promise;
    },
    close() {
      socket.close();
    },
  };
}

// 验证说明可通过悬停、聚焦和点按阅读，关闭不改变筛选。

async function assertAccountDetailLayout(cdp, width) {
  await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: width < 560 });
  const response = await cdp.send("Runtime.evaluate", {
    expression: `(() => {
      const detail = document.querySelector(".system-detail");
      const rect = (selector) => detail.querySelector(selector).getBoundingClientRect();
      const status = rect(".account-status");
      const action = rect('[data-system-open="account-action"]');
      const bindings = rect(".account-bindings");
      const bindingAction = rect('[data-system-open="assign"]');
      const rows = [...detail.querySelectorAll(".account-binding")];
      const identity = detail.querySelector(".account-identity");
      const dn = document.createRange();
      dn.selectNodeContents(identity.querySelector("code"));
      const bounds = identity.getBoundingClientRect();
      return {
        overflow: document.documentElement.scrollWidth > innerWidth,
        aligned: Math.abs(status.top + status.height / 2 - action.top - action.height / 2) <= 1,
        actionSeparated: action.left - status.right >= 10,
        rowsFillPanel: rows.length === 2 && rows.every((row) => {
          const label = row.querySelector("dt").getBoundingClientRect();
          const value = row.querySelector("dd").getBoundingClientRect();
          return Math.abs(row.getBoundingClientRect().right - bindings.right) <= 1 && value.left > label.right;
        }),
        headerActions: bindingAction.bottom < bindings.top && bindingAction.width > 0 &&
          detail.querySelector(".account-detail-header a").textContent === "账号审计",
        wrapsDN: [...dn.getClientRects()].every((line) => line.right <= bounds.right + 1),
      };
    })()`,
    returnByValue: true,
  });
  const layout = response.result?.value;
  if (!layout || layout.overflow || (width >= 560 && (!layout.aligned || !layout.actionSeparated)) || !layout.rowsFillPanel || !layout.headerActions || !layout.wrapsDN) {
    throw new Error(`Account detail layout at ${width}px: ${JSON.stringify(response.exceptionDetails ?? layout)}`);
  }
}

async function submitIncidentForm(cdp) {
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-incident-create]");
    form.elements.title.value = "订单服务故障";
    form.elements.severity.value = "P1";
    form.elements.clusterId.value = "local";
    form.elements.clusterId.dispatchEvent(new Event("change"));
  })()` });
  // Another incident in the directory can already mention "default".
  await assertDOM(cdp, `!!document.querySelector('[data-incident-create] select[name="namespace"]:enabled option[value="default"]')`,
    "Incident form did not load namespaces");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-incident-create]");
    form.elements.namespace.value = "default";
    form.requestSubmit();
  })()` });
}

async function assertIncidentLifecycle(cdp) {
  await fetch("http://127.0.0.1:4173/test/incident-mode");
  await assertPage(cdp, "http://127.0.0.1:4173/#/diagnostics/events", text=>text.includes("显示第 0–0 条 · 共 0 条"),"Missing numbered pagination on empty incidents");
  await assertDOM(cdp, 'document.querySelector(".page-size")?.value==="10" && document.querySelector("[data-page-direction=previous]")?.disabled', "Shared pager size or boundary missing");

  await assertPage(cdp, "http://127.0.0.1:4173/#/diagnostics/events", text => text.includes("暂无故障"),
    "Empty incident directory did not load");
  await assertDOM(cdp, `!!document.querySelector('[data-rca-directory-link]') &&
    !!document.querySelector('.portal-sidebar a[href="#/diagnostics/rca"]')`,"Missing RCA entry on empty incident list");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('.portal-sidebar a[href="#/diagnostics/rca"]').click()` });
  await assertDOM(cdp, `!!document.querySelector('[data-rca-directory] [data-rca-create]') &&
    !!document.querySelector('.portal-sidebar a[href="#/diagnostics/rca"][aria-current=page]')`, "RCA directory not active");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-rca-create]").click()' });
  await assertDOM(cdp, `!!document.querySelector("[data-rca-directory] [data-incident-create]")`,"Missing RCA creation form");
  await submitIncidentForm(cdp);
  await assertDOM(cdp, `!!document.querySelector("[data-rca-page] [data-rca-collect]")`, "New incident did not enter RCA");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-rca-start]");
    form.elements.observation.value = "保留现场观察";
    form.elements.compare.checked = true;
    document.querySelector("[data-rca-collect]").click();
  })()` });
  await assertDOM(cdp, `document.querySelector("[data-rca-start] [name=evidenceIds]:checked") &&
    document.querySelector("[data-rca-start] [name=compare]").checked &&
    document.querySelector("[data-rca-start] [name=observation]").value === "保留现场观察"`,
    "RCA collection did not load evidence and preserve the draft");
  await assertPage(cdp, "http://127.0.0.1:4173/#/diagnostics/events?create=1", (text) =>
    text.includes("人工创建故障") && text.includes("故障列表"), "Incident mode did not show the create form");
  await submitIncidentForm(cdp);
  await assertText(cdp, (text) => text.includes("订单服务故障") && text.includes("版本 1") &&
    text.includes("故障时间线"), "Persisted incident did not open after creation");
  await fetch("http://127.0.0.1:4173/test/incident-pagination?enabled=1");
  await assertPage(cdp,"http://127.0.0.1:4173/#/diagnostics/events?limit=5&page=1",text=>text.includes("显示第 1–5 条 · 共 12 条") && text.includes("共 12 条故障"),"First incident page or scoped counts missing");
  await cdp.send("Runtime.evaluate",{expression:'document.querySelector("[data-page-direction=next]").click()'});
  await assertDOM(cdp,'location.hash.includes("page=2") && document.querySelector(".incident-table tbody")?.textContent.includes("分页故障 6")',"Next incident page failed");
  await cdp.send("Runtime.evaluate",{expression:'document.querySelector(".incident-table tbody tr td a").click()'});
  await assertDOM(cdp,'location.hash.startsWith("#/diagnostics/incidents/") && document.body.innerText.includes("故障时间线")',"Incident detail did not load from page two");
  await cdp.send("Runtime.evaluate",{expression:`Array.from(document.querySelectorAll("#portal-content a")).find(a=>a.href.includes("#/diagnostics/events?") && a.href.includes("page=2")).click()`});
  await assertDOM(cdp,'location.hash.includes("page=2") && document.querySelector("[data-incident-page]")?.dataset.incidentPage==="2"',"Incident return lost page and size");

  await cdp.send("Runtime.evaluate",{expression:'document.querySelector("[data-page-direction=previous]").click()'});
  await assertDOM(cdp,'location.hash.includes("page=1") && document.querySelector("[data-incident-page]")?.dataset.incidentPage==="1" && document.querySelector(".incident-table tbody tr")?.textContent.includes("分页故障 1")',"Previous incident page failed");
  await cdp.send("Runtime.evaluate",{expression:`(()=>{const select=document.querySelector(".page-size");select.value="custom";select.dispatchEvent(new Event("change",{bubbles:true}));const form=document.querySelector("#incident-custom-page-size");form.elements.customLimit.value="7";form.requestSubmit()})()`});
  await assertDOM(cdp,'location.hash.includes("limit=7") && document.querySelectorAll(".incident-table tbody tr").length===7',"Custom incident size failed");
  await assertPage(cdp,"http://127.0.0.1:4173/#/diagnostics/rca?page=2&limit=5",text=>text.includes("显示第 6–10 条 · 共 12 条"),"RCA did not reuse numbered pagination");
  await assertPage(cdp,"http://127.0.0.1:4173/#/diagnostics/topology?page=2&limit=5",text=>text.includes("显示第 6–10 条 · 共 12 条")&&text.includes("查看关联拓扑"),"Topology directory did not reuse numbered pagination");
  await cdp.send("Runtime.evaluate",{expression:`(()=>{const f=document.querySelector("[data-incident-filters]");f.elements.origin.value="manual";f.requestSubmit()})()`});
  await assertDOM(cdp,'location.hash.includes("origin=manual") && location.hash.includes("limit=5") && !location.hash.includes("page=2") && document.querySelector("[data-incident-page]")?.dataset.incidentPage==="1"',"Filtering did not reset page and preserve limit");
  await assertPage(cdp, "http://127.0.0.1:4173/#/diagnostics/events?origin=alertmanager&limit=5", text=>text.includes("没有符合当前筛选条件的事件") && text.includes("共 0 条故障"), "Filtered empty page not explained");
  await fetch("http://127.0.0.1:4173/test/incident-pagination?enabled=0");
  await assertPage(cdp,"http://127.0.0.1:4173/#/resources/tools",text=>text.includes("数据库 MCP")&&text.includes("配置 1 条范围绑定"),"Tools directory did not read integration inventory");
  await assertPage(cdp,"http://127.0.0.1:4173/#/ai/cli",text=>text.includes("生成命令"),"Missing CLI builder");
  await cdp.send("Runtime.evaluate",{expression:`(()=>{const f=document.querySelector("[data-cli-builder]");for(const [name,value] of Object.entries({sourceId:"ops",id:"evt-1",occurrence:"2026-12-18T00:00:00.123456789Z",requestId:"req-1"}))f.elements[name].value=value;f.requestSubmit()})()`});
  await assertDOM(cdp,'document.querySelector("[data-cli-output]:not([hidden]) pre")?.textContent.includes("123456789Z")',"CLI lost time precision");
  await cdp.send("Runtime.evaluate",{expression:`(()=>{const el=document.querySelector("[data-cli-builder] [name=requestId]");el.value="new";el.dispatchEvent(new Event("input",{bubbles:true}))})()`});
  await assertDOM(cdp,'document.querySelector("[data-cli-output]")?.hidden && !document.querySelector("[data-cli-output] pre")?.textContent',"Changing inputs left a stale CLI command");
  await assertPage(cdp,"http://127.0.0.1:4173/#/ai/bot",text=>text.includes("尚未加载自建应用回调配置"),"Bot status was not displayed");
  await assertPage(cdp,"http://127.0.0.1:4173/#/wiki/import",text=>text.includes("生成逐文件预览"),"Document import workspace missing");
  await assertDOM(cdp,'!!document.querySelector("[data-wiki-batch]")&&!document.querySelector("[data-wiki-sync]")',"Document workspace does not reuse import form");
  await assertPage(cdp,"http://127.0.0.1:4173/#/wiki/sync",text=>text.includes("立即同步"),"Wiki sync workspace missing");
  await assertDOM(cdp,'!!document.querySelector("[data-wiki-sync]")&&!document.querySelector("[data-wiki-batch]")',"Wiki sync workspace does not reuse sync form");

  await fetch("http://127.0.0.1:4173/test/wiki-runs-only?enabled=1");
  await assertPage(cdp,"http://127.0.0.1:4173/#/wiki/sync?viewer=1",text=>text.includes("同步执行记录")&&!text.includes("立即同步"),"Read-only sync workspace missing");
  await assertDOM(cdp,'!document.querySelector("[data-wiki-sync] button, [data-wiki-sync] input[type=password]")',"Viewer saw privileged controls");
  await cdp.send("Runtime.evaluate",{expression:`(()=>{document.querySelector("[data-wiki-sync]").elements.id.value="ops";document.querySelector('[data-wiki-run-action="reload"]').click()})()`});
  await assertDOM(cdp,'document.querySelector("[data-wiki-runs-list]")?.textContent.includes("部分失败") && !document.querySelector("[data-wiki-run-action=detail], [data-wiki-run-action=retry]")',"Viewer saw unavailable sync details");
  await fetch("http://127.0.0.1:4173/test/wiki-runs-only?enabled=0");
  await assertPage(cdp,"http://127.0.0.1:4173/#/admin/deliveries",text=>text.includes("供应商受理")&&text.includes("订单服务故障"),"Delivery directory did not display authorized record");
  await cdp.send("Runtime.evaluate",{expression:`(()=>{const f=document.querySelector("[data-delivery-filter]");f.elements.channel.value="local";f.requestSubmit()})()`});
  await assertDOM(cdp,'document.querySelector("[data-delivery-directory] table a")?.href.includes("local")',"Delivery return did not include channel");
  await cdp.send("Runtime.evaluate",{expression:'document.querySelector("[data-delivery-directory] table a").click()'});
  await assertDOM(cdp,'document.body.innerText.includes("返回投递与签收")',"Delivery return missing");
  await cdp.send("Runtime.evaluate",{expression:`Array.from(document.querySelectorAll("#portal-content a")).find(a=>a.textContent.includes("返回投递与签收")).click()`});
  await assertDOM(cdp,'document.querySelector("[data-delivery-filter] [name=channel]")?.value==="local"',"Delivery filter lost on return");
  await cdp.send("Runtime.evaluate",{expression:'document.querySelector("[data-delivery-ack]").click()'});
  await assertDOM(cdp,'!document.querySelector("[data-delivery-ack]") && document.querySelector("[data-delivery-directory]")?.textContent.includes("local:admin")',"Delivery acknowledgement did not refresh");

  await assertPage(cdp,"http://127.0.0.1:4173/#/diagnostics/incidents/fixture-p1",text=>text.includes("故障时间线"),"Could not return to persisted incident");

  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector('[data-incident-operation="update"]');
    form.closest("details").open = true;
    form.elements.status.value = "investigating";
    form.elements.reason.value = "确认受影响";
    form.requestSubmit();
  })()` });
  await assertText(cdp, (text) => text.includes("处理中") && text.includes("版本 2") &&
    text.includes("确认受影响"), "Incident status and timeline did not refresh");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-incident-collect]").click()' });
  await assertText(cdp, (text) => text.includes("版本 3") && text.includes("来源部分可用") &&
    text.includes("VictoriaLogs 日志") && text.includes("Prometheus 指标"), "Incident aggregation did not show source health");
  const state = await cdp.send("Runtime.evaluate", {
    expression: `Array.from(document.querySelectorAll(".incident-source"), item => item.open)`, returnByValue: true,
  });
  if (state.result?.value?.join(",") !== "false,false,false,false") throw new Error("Expected all incident evidence groups collapsed");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const button = document.querySelector("[data-incident-evidence]");
    button.closest("details").open = true;
    button.click();
  })()` });
  await assertText(cdp, (text) => text.includes("Unhealthy"), "Evidence detail did not load on demand");
  await cdp.send("Runtime.evaluate", { expression: `
    window.originalOverviewClock = Date.now;
    Date.now = () => Date.parse("2026-11-28T12:00:00Z");
  ` });
  await assertPage(cdp, "http://127.0.0.1:4173/#/diagnostics", (text) =>
    ["严重度分布", "近 7 天无新增", "最近诊断", "订单服务故障"].every((label) => text.includes(label)),
  "Unified overview did not show historical records and a compact empty trend");
  const trendLayout = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const analytics = document.querySelector(".overview-analytics");
    const records = document.querySelector(".overview-records");
    const ring = getComputedStyle(document.querySelector(".overview-ring"));
    const criticalShare = parseFloat(ring.getPropertyValue("--overview-ring-critical")) / 100;
    const warningShare = parseFloat(ring.getPropertyValue("--overview-ring-warning")) / 100 - criticalShare;
    window.overviewRecordsBeforeWindowChange = records;
    document.querySelector("[data-overview-jump]").click();
    return {
      emptyPlot: document.querySelector(".overview-plot") === null,
      focus: document.activeElement.id,
      beforeRecords: analytics.getBoundingClientRect().bottom <= records.getBoundingClientRect().top,
      ringRendered: ring.backgroundImage.startsWith("conic-gradient"),
      criticalShare,
      warningShare,
    };
  })()` });
  const layout = trendLayout.result?.value;
  if (!layout?.emptyPlot || !layout.ringRendered || layout.focus !== "overview-recent-title" || !layout.beforeRecords ||
      Math.abs(layout.criticalShare - 1) > .01 || Math.abs(layout.warningShare - 0) > .01) {
    throw new Error(`Overview layout or severity widths: ${JSON.stringify(layout ?? trendLayout.exceptionDetails)}`);
  }
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(".overview-trend-empty a").click()' });
  await assertText(cdp, text => text.includes("窗口内 1 条") && text.includes("订单服务故障"), "Wider trend did not expose the historical record");
  const trendInteraction = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const lines = document.querySelector(".overview-lines");
    const levels = document.querySelector("[data-overview-note] .trend-levels");
    if (!levels.offsetWidth || !levels.innerText.includes("严重 1") || !levels.innerText.includes("警告 0")) return false;
    if (!lines.getBoundingClientRect().width || lines.querySelectorAll("path[vector-effect]").length !== 3) return false;
    const mode = document.querySelector("[data-trend-mode]");
    mode.value = "bar";
    mode.dispatchEvent(new Event("change"));
    const selected = document.querySelector('[data-overview-point][aria-pressed=true]');
    const bar = selected.querySelector(".overview-trend-bars span").getBoundingClientRect();
    const plot = selected.getBoundingClientRect();
    const note = document.querySelector("[data-overview-note]");
    const details = new URLSearchParams(document.querySelector(".unified-recent a").href.split("?")[1]).get("return");
    const correct = selected.getAttribute("aria-label").includes("2026-11-20（UTC+8）共 1 条，故障事件 1 条") &&
      note.textContent.includes("故障事件 1") && Math.abs(bar.bottom - plot.bottom) <= 1.5 &&
      Math.abs(bar.height - (plot.height - 1) / 4) <= 1 &&
      window.overviewRecordsBeforeWindowChange === document.querySelector(".overview-records") &&
      details.includes("trendDays=14") && location.hash.includes("trendDays=14") &&
      document.querySelector('[name="trendDays"]').value === "14";
    selected.dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true }));
    const first = document.querySelector('[data-overview-point="0"]');
    const keyboard = first === document.activeElement && first.tabIndex === 0 && selected.tabIndex === -1 &&
      note.textContent.includes("0 条");
    delete window.overviewRecordsBeforeWindowChange;
    return correct && keyboard;
  })()` });
  if (!trendInteraction.result?.value) throw new Error("Trend window changed records or single-day selection was incorrect");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(".overview-distribution .overview-critical a").click()' });
  await assertText(cdp, text => text.includes("查看全部级别") && !text.includes("测试集群容量建议"), "Severity distribution did not apply the page filter");
  await assertDOM(cdp, `(() => {
    const selector = document.querySelector("[data-distribution]");
    const switchTo = value => { selector.value = value; selector.dispatchEvent(new Event("change")); };
    switchTo("source");
    const visible = document.querySelector("[data-source-distribution]").offsetWidth > 0 &&
      getComputedStyle(document.querySelector("[data-source-ring]")).backgroundImage.includes("conic-gradient") &&
      document.querySelector("[data-level-distribution]").hidden;
    switchTo("level");
    return visible && document.querySelector("[data-source-distribution]").hidden;
  })()`, "Source distribution did not render or restore severity");
  const filteredDistribution = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const ring = getComputedStyle(document.querySelector(".overview-ring"));
    const stops = ["critical", "warning", "mapped"].map(name => parseFloat(ring.getPropertyValue("--overview-ring-" + name)));
    const labels = [...document.querySelectorAll("[data-level-distribution] .overview-distribution-row small")].map(label => parseFloat(label.textContent));
    return stops.every(stop => stop === 100) && labels.join(",") === "100,0,0";
  })()` });
  if (!filteredDistribution.result?.value) throw new Error("Filtered severity proportions are incorrect");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(".overview-distribution .overview-critical a").click()' });
  await assertText(cdp, text => text.includes("订单服务故障") && !text.includes("查看全部级别"), "Selected severity did not clear the filter");
  await assertDOM(cdp, `(() => {
    const selector = document.querySelector("[data-distribution]");
    selector.value = "source";
    selector.dispatchEvent(new Event("change"));
    const button = document.querySelector('[data-source-records="incident"]');
    const count = Number(button.querySelector("strong").textContent);
    button.click();
    const records = [...document.querySelectorAll(".unified-recent .record")];
    const matched = count > 0 && records.length === count
      && location.hash.includes("recentSource=incident") && !location.hash.includes("source=incident");
    document.querySelector("[data-recent-clear]").click();
    selector.value = "level";
    selector.dispatchEvent(new Event("change"));
    return matched && !location.hash.includes("recentSource=");
  })()`, "Source drilldown must preserve the unified set of deduplicated records");
  await assertIncidentDashboard(cdp);
  await cdp.send("Runtime.evaluate", { expression: "Date.now = window.originalOverviewClock; delete window.originalOverviewClock" });
}

// 验收统一筛选、跨来源下钻和窄屏键盘操作。
async function assertIncidentDashboard(cdp) {
  const overview = "http://127.0.0.1:4173/#/diagnostics";
  await assertPage(cdp, `${overview}?clusterId=local&severity=critical&trendDays=14`, text => text.includes("订单服务故障") &&
    !text.includes("测试集群容量建议"), "Unified instance and severity scope did not apply");
  await assertDOM(cdp, `document.querySelector(".unified-recent a")?.href.includes("clusterId%3Dlocal") && document.querySelector(".unified-recent a")?.href.includes("trendDays%3D14")`, "Scoped overview has not finished loading");
  const summary = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => ({
    total: document.querySelector('[aria-label="诊断指标"] .metric-total strong').textContent,
    links: [...document.querySelectorAll('.unified-recent a')].map(a => a.getAttribute("href")),
  }))()` });
  if (summary.result?.value?.total !== "1" || summary.result.value.links.length !== 1 ||
      !summary.result.value.links[0].includes("/incidents/")) throw new Error("Linked Finding was counted twice");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(".unified-recent a").click()' });
  await assertDOM(cdp, `document.querySelector("#workbench[open] a[href*='/incidents/']")?.href.includes("trendDays%3D14")`,
    "Incident workbench did not preserve its overview origin");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("#workbench a[href*=incidents]").click()'});
  await assertText(cdp, text => text.includes("返回诊断总览"), "Full incident detail did not preserve its overview origin");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('main a[href="#/diagnostics?clusterId=local&severity=critical&trendDays=14"]').click()` });
  await assertText(cdp, text => text.includes("最近诊断") && text.includes("订单服务故障"), "Overview did not restore scope");

  await assertPage(cdp, `${overview}?clusterId=local&severity=info`,
    text => text.includes("当前范围暂无诊断记录"), "Empty unified overview did not report zero results");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    window.originalOverviewFetch = window.fetch;
    window.fetch = (input, options) => {
      const url = new URL(typeof input === "string" ? input : input.url, location.origin);
      if (url.pathname === "/api/v1/diagnostics/incidents") {
        return Promise.resolve(new Response("{}", { status: 503 }));
      }
      return window.originalOverviewFetch(input, options);
    };
  })()` });

  await assertPage(cdp, `${overview}?clusterId=test-k8s&trendDays=14`,
    text => text.includes("最近诊断暂不可用") && text.includes("诊断趋势暂不可用"), "Both unavailable sources were presented as zero");
  const unavailableTotal = await cdp.send("Runtime.evaluate", { expression: `
    document.querySelector(".metric-total strong").textContent`, returnByValue: true });
  if (unavailableTotal.result?.value !== "—") throw new Error("Failure had a definitive count");
  await cdp.send("Runtime.evaluate", { expression: "window.fetch = window.originalOverviewFetch; delete window.failBothOverviewSources; delete window.originalOverviewFetch" });
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector(".overview-notice button").click()' });
  await assertText(cdp, text => text.includes("当前范围暂无诊断记录") && !text.includes("诊断趋势暂不可用"), "Retry did not restore the requested range");
  await assertPage(cdp, `${overview}?trendDays=30`, text => text.includes("全部可见实例") && text.includes("订单服务故障") &&
    text.includes("窗口内 1 条"), "Unified overview failed to reload");
  for (const [width, height] of [[1920, 900], [1440, 900], [1280, 800], [390, 844], [320, 780]]) {
    await cdp.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: false });
    const state = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const table = document.querySelector(".unified-recent");
      const cards = [...document.querySelectorAll(".recent-workspace .record")];
      return {
        scopeVisible: document.querySelector("[data-unified-filters]").getBoundingClientRect().height > 0,
        pageOverflow: document.documentElement.scrollWidth > document.documentElement.clientWidth,
        tableVisible: getComputedStyle(table).display !== "none",
        cardsFit: cards.every(card => card.scrollWidth <= card.clientWidth + 1),
        recordsHeadingBottom: document.querySelector(".overview-record-heading").getBoundingClientRect().bottom,
        plotScrolls: document.querySelector(".overview-plot-scroll").scrollWidth >
          document.querySelector(".overview-plot-scroll").clientWidth,
        stacked: document.querySelector(".overview-distribution-panel").getBoundingClientRect().top >=
          document.querySelector(".overview-trend").getBoundingClientRect().bottom - 1,
      };
    })()` });
    const layout = state.result?.value;
    const desktop = width > 850;
    if (!layout?.scopeVisible || layout.pageOverflow || !layout.tableVisible ||
        !layout.cardsFit || layout.stacked === desktop ||
        layout.plotScrolls === desktop || (desktop && layout.recordsHeadingBottom >= height)) {
      throw new Error(`Incident overview does not fit at ${width}px: ${JSON.stringify(layout ?? state.exceptionDetails)}`);
    }
  }
  const mobile = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const button = document.querySelector(".portal-menu-toggle");
    button.click();
    const opened = button.getAttribute("aria-expanded") === "true" &&
      [...document.querySelectorAll(".portal-group")].every(group => group.offsetWidth > 0) &&
      document.activeElement.matches(".portal-sidebar a[aria-current=page]");
    document.activeElement.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    const closed = button.getAttribute("aria-expanded") === "false" && document.activeElement === button;
    button.click();
    const link = document.querySelector('.portal-sidebar a[href="#/diagnostics/events"]');
    link.focus();
    link.click();
    return opened && closed;
  })()` });
  if (!mobile.result?.value) throw new Error("Mobile sidebar did not move and restore keyboard focus");
  await assertText(cdp, text => text.includes("故障列表"), "Mobile sidebar navigation failed");
  const after = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `
    document.querySelector(".portal-menu-toggle").getAttribute("aria-expanded") === "false" &&
    document.activeElement.id === "portal-content"
  ` });
  if (!after.result?.value) throw new Error("Mobile navigation did not close the menu and focus the workspace");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    window.originalPagedFetch = window.fetch;
    window.fetch = (input, options) => {
      const url = new URL(typeof input === "string" ? input : input.url, location.origin);
      if (url.pathname !== "/api/v1/diagnostics/incidents") return window.originalPagedFetch(input, options);
      const items = Array.from({length: 23}, (_, index) => ({
        id: "paged-" + index, scope: {clusterId:"local",namespace:"default"}, title: "分页诊断 " + (index + 1),
        severity: "P3", source:"manual",status:"open",firstSeen: new Date(Date.UTC(2026, 10, 25 - index)).toISOString()
      }));
      return Promise.resolve(Response.json({items, pagination: {},coverage:"complete"}));
    };
  })()` });
  await assertPage(cdp, `${overview}?source=incident`, text => text.includes("显示第 1–5 条") && text.includes("共 23 条"), "Recent diagnostics were not paginated");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-overview-page="2"]').click()` });
  await assertDOM(cdp, `document.querySelector(".unified-recent .record")?.textContent.includes("分页诊断 6") &&
    location.hash.includes("recentPage=2") && document.querySelector(".unified-recent a")?.href.includes("recentPage%3D2")`, "Second diagnostics page or return link was incorrect");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector(".unified-recent [data-agent-recent]").click()'});
  await assertDOM(cdp, 'document.querySelector(".ai-assistant-drawer[open] [data-assistant-context]")?.textContent.includes("分页诊断 6")',
    "Assistant selected a different record after pagination");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector(".ai-assistant-drawer [data-close-wiki-ask]").click()'});
  await assertDOM(cdp, 'location.hash.includes("recentPage=2") && document.activeElement.matches("[data-agent-recent]")',
    "Closing assistant lost the page or the triggering record");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const select = document.querySelector("[data-overview-limit]");
    select.value = "custom";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    const form = document.querySelector("#overview-custom-limit");
    form.elements.limit.value = "101";
    form.requestSubmit();
  })()` });
  await assertText(cdp, text => text.includes("请输入 1–100 之间的整数"), "Custom diagnostics limit accepted an invalid value");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("#overview-custom-limit");
    form.elements.limit.value = "7";
    form.requestSubmit();
  })()` });
  await assertDOM(cdp, `document.querySelectorAll(".unified-recent .record").length === 7 &&
    location.hash.includes("recentPageSize=7") && !location.hash.includes("recentPage=2")`, "Custom limit did not return to the first page");
  await cdp.send("Runtime.evaluate", { expression: "window.fetch = window.originalPagedFetch; delete window.originalPagedFetch" });
}

async function assertDatasourceTabs(cdp, origin) {
  const links = ["监控与诊断", "资产数据源", "告警接入", "Holmes 数据源"];
  for (const [view, index] of [["", 0], ["?view=assets", 1], ["?view=webhooks", 2], ["?view=holmes", 3]]) {
    await assertPage(cdp, `${origin}/#/resources/datasources${view}`,
      text => text.includes("数据源管理") && links.every(label => text.includes(label)), "Datasource tabs did not load");
    await assertDOM(cdp, `(() => {
      const tabs = [...document.querySelectorAll('.resource-list-panel > .resource-view-tabs > *')];
      const selected = tabs.filter(tab => tab.matches('[aria-pressed="true"], [aria-current="page"]'));
      return tabs.map(tab => tab.textContent.trim()).join('|') === ${JSON.stringify(links.join("|"))} &&
        selected.length === 1 && selected[0] === tabs[${index}] &&
        tabs.every(tab => getComputedStyle(tab).borderRadius === getComputedStyle(tabs[0]).borderRadius && getComputedStyle(tab).minHeight === '40px');
    })()`, "Datasource tabs must share the same order, styling and exactly one active item");

    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 720, deviceScaleFactor: 1, mobile: true });
    await assertDOM(cdp, "document.documentElement.scrollWidth <= document.documentElement.clientWidth", "Datasource tabs overflow at 390 px");
    await cdp.send("Emulation.clearDeviceMetricsOverride");

    if (index === 2) {
      await cdp.send("Runtime.evaluate", { expression: `(() => {
        const form = document.querySelector('[data-integration-directory] form');
        form.elements.query.value = '支付';
        form.elements.query.dispatchEvent(new Event('input', {bubbles: true}));
        form.elements.grouped.click();
      })()` });
      await assertDOM(cdp, `document.querySelector('[data-int-directory-count]').textContent.includes('1 / 2') &&
        document.querySelector('[data-int-directory-group]').textContent.includes('Webhook')`, "Webhook filters did not narrow and group results");
      await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-integration-directory] button[type="reset"]').click()` });
      await assertDOM(cdp, `document.querySelector('[data-int-directory-count]').textContent.includes('2 / 2') &&
        document.querySelector('[name="grouped"]').checked`, "Reset did not clear Webhook filters and keep grouping");
      await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-int-action="webhook"][data-id="live"]').click()` });
      await assertDOM(cdp, `document.querySelector('dialog[open] input[name="name"]').value === "生产支付告警"`, "Webhook configuration did not open");
      await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open]').close()` });
    }
    if (index === 3) {
      await assertDOM(cdp, `document.querySelector('tbody').textContent.includes('集群指标草稿') &&
        !document.querySelector('tbody').textContent.includes('外部 MCP 工具')`, "Holmes evidence list showed the wrong connector records");
      await cdp.send("Runtime.evaluate", { expression: `document.querySelector('.resource-page-head [data-int-action="open-catalog"]').click()` });
      await assertDOM(cdp, `document.querySelector('.int-catalog').open && document.activeElement.matches('[data-int-query]')`, "Holmes catalog did not open and focus search");
    }
  }
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('.resource-view-tabs a[href$="?view=assets"]').click()` });
  await assertDOM(cdp, `document.querySelector('[data-source-tab="assets"][aria-pressed="true"]') !== null`, "Asset tab was unreachable from Holmes");
}

async function assertRemainingDiagnosticPages(cdp) {
  const origin = "http://127.0.0.1:4173";
  await assertPage(cdp, `${origin}/#/diagnostics/events?severity=P1`, text => text.includes("订单服务故障"), "Incident missing");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-rca-directory-link]").click()' });
  await assertDOM(cdp, `location.hash.includes("rca?severity=P1") && !!document.querySelector("[data-rca-directory] [data-incident-rca]")`,
    "RCA list lost event filter");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-incident-rca]").click()' });
  await assertText(cdp, text => text.includes("诊断概览") && text.includes("运行记录"), "RCA page did not load");
  await cdp.send("Runtime.evaluate",{expression:`document.querySelector('[data-step="0"]').click();document.querySelector("[data-preview-tree]").click();document.querySelector("[data-rule-panel]").open=true`});
  await assertDOM(cdp,`document.querySelector("[data-tree-output] [data-hit=true]")?.textContent.includes("就绪检查") && !!document.querySelector("[data-editor] [data-test]")`,"P0 or editor missing");
  await cdp.send("Runtime.evaluate",{expression:`document.querySelector("[data-editor] [data-test]").click()`});
  await assertDOM(cdp,`document.querySelector("[data-result]")?.textContent.includes("草稿试算")`,"Rule simulation missing");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-rca-start]");
    form.elements.compare.checked = true;
    form.elements.observation.value = "已核对发布记录";
    form.requestSubmit();
  })()` });
  await assertText(cdp, (text) => text.includes("探针失败需要核查容器状态") && text.includes("已核对发布记录"), "RCA result missing");
  await assertDOM(cdp,`!document.querySelector('[data-pane="3"]').hidden && document.querySelector('[data-pane="1"]').hidden`,"RCA summary should be the primary view");
  await cdp.send("Runtime.evaluate",{expression:`document.querySelector('[data-step="4"]').click()`});
  await assertText(cdp, text => text.includes("消费积压") && text.includes("不计入支持度"),"RCA context not shown");
  await cdp.send("Runtime.evaluate",{expression:`document.querySelector('[data-step="1"]').click()`});
  await assertDOM(cdp, `document.querySelector("[data-rca-extensions]")?.textContent.includes("Kafka") &&
    document.querySelector("[data-candidate]")?.innerText.includes("支持度 50")`, "RCA comparison or extension slots missing");
  await cdp.send("Runtime.evaluate", {expression: `(() => {
    const form = document.querySelector("[data-rca-review]");
    form.elements.reason.value = "已对照探针路径";
    form.requestSubmit();
  })()`});
  await assertDOM(cdp, '!!document.querySelector("[data-rca-receipt]")', "Review did not unlock receipt");
  await cdp.send("Runtime.evaluate",{expression:`document.querySelector('[data-step="1"]').click()`});
  await cdp.send("Runtime.evaluate", {expression: `(() => {
    const form = document.querySelector("[data-rca-receipt]");
    for (const [k,v] of Object.entries({baseline:"1000",baselineErrors:"12",current:"1000",currentErrors:"1",ready:"3",expected:"3"})) form.elements[k].value=v;
    form.elements.complete.click();
    form.querySelector("[data-release-copy]").click();
    if (!form.elements.after.value.includes("未触发") || form.elements.outcome.value !== "unknown") return;
    for (const [k,v] of Object.entries({ticket:"CHG-12",actual:"已复核路径",rollback:"无",
       startedAt:new Date(Date.now()-60000-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16),endedAt:new Date(Date.now()-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16),outcome:"verified"})) form.elements[k].value = v;
    form.requestSubmit();
  })()`});
  await assertText(cdp, text => text.includes("人工验证通过") && text.includes("CHG-12") && text.includes("未触发"), "Receipt was not rendered");
  await cdp.send("Runtime.evaluate",{expression:`document.querySelector('[data-step="2"]').click()`});
  await assertDOM(cdp,`document.querySelector("[data-quality]")?.textContent.includes("100.0%")`,"Verified quality missing");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-rca-task] a[href*="evidence="]').click()` });
  await assertText(cdp, (text) => text.includes("故障时间线") && text.includes("Unhealthy"), "RCA reference did not open the matching evidence");

  await assertText(cdp,text=>text.includes("企微已受理"),"Delivery status missing");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-notice-ack]").click()'});
  await assertText(cdp,text=>text.includes("local:admin 已签收"),"Operator ack missing");
  await assertPage(cdp, `${origin}/#/diagnostics?source=incident`, text => text.includes("订单服务故障") &&
    text.includes("最近诊断"), "Recent incident entry did not load");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-recent-ai]").click()'});
  await assertDOM(cdp, 'document.querySelector("#workbench [data-workbench=run-rca]")?.textContent === "运行事件 RCA"',
    "The incident RCA action was not available in the workbench");
  await assertText(cdp, text => text.includes("探针路径不匹配") && text.includes("证据引用"),
    "The workbench did not render the saved RCA result");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("#workbench [data-embedded-rca-link][href*=evidence]").click()'});
  await assertDOM(cdp, `document.activeElement.matches("[data-incident-ref]") &&
    document.activeElement.closest("details").open && location.hash.includes("source=incident")`,
    "The RCA reference did not open the matching evidence in the same workbench");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("#workbench [data-workbench=close]").click()'});

  await assertPage(cdp, `${origin}/#/diagnostics/incidents/fixture-p1/topology`, (text) => text.includes("资源节点") &&
    text.includes("业务主机 fixture"), "Topology page did not show affected resources");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-topology-node="asset:host-fixture"]').click()` });
  await assertText(cdp, (text) => text.includes("部署记录核对") && text.includes("已确认"), "Topology node details did not show link provenance");

  await assertPage(cdp, `${origin}/#/diagnostics/datasources?continue=fixture`, (text) => text.includes("监控与诊断") && text.includes("暂无资产数据源"), "Datasource page did not load");
  const sourceRoute = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `
    location.hash === "#/resources/datasources?continue=fixture" &&
    document.querySelector(".portal-sidebar [aria-current=page]").textContent === "数据源管理"
  ` });
  if (!sourceRoute.result?.value) throw new Error("Datasource alias lost its cursor or resource navigation");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-source-add]').click()` });
  const cloudOptions = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `
    [...document.querySelectorAll('[data-source-picker] [data-source-kind]')].map(option => option.dataset.sourceKind).join(",") === "aliyun-ecs,tencent-cvm"
  ` });
  if (!cloudOptions.result?.value) throw new Error("The asset creation picker must offer only cloud providers");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    document.querySelector('[data-source-kind="tencent-cvm"]').click();
    document.querySelector('[data-source-next]').click();
    const form = document.querySelector("[data-datasource-form]");
    form.elements.name.value = "云资产数据源 fixture";
    form.elements.region.value = "ap-guangzhou";
    form.elements.assetIds.value = "10010";
    form.elements.credentialRef.value = "fixture-inventory.json";
    form.elements.clusterId.value = "local";
    form.elements.namespace.value = "default";
    form.requestSubmit();
  })()` });
  await assertText(cdp, (text) => text.includes("云资产数据源 fixture") && text.includes("测试并同步"), "Datasource was not created");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 720, deviceScaleFactor: 1, mobile: true });
  await assertDOM(cdp, `document.documentElement.scrollWidth <= document.documentElement.clientWidth`, "Datasource rows overflowed at 390 px");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-source-action="run"]').click()` });
  await assertText(cdp, (text) => text.includes("已返回测试与同步结果"), "Datasource health did not update");
  await cdp.send("Runtime.evaluate", { expression: `
    document.querySelector('[data-source-action="detail"]').click();
    document.querySelector("[data-source-inventory]").open = true;` });
  await assertText(cdp, (text) => text.includes("已读取配置资产") && text.includes("已同步主机") && text.includes("fixture-asset"), "Datasource health and inventory were not shown");
  await cdp.send("Runtime.evaluate", { expression: `
    document.querySelector('[data-source-detail] [data-resource-close]').click();
    document.querySelector('[data-source-tab="monitor"]').click();
    document.querySelector('.resource-page-head [data-source-add]').click();
    document.querySelector('[data-source-kind="zabbix"]').click();
    document.querySelector('[data-source-next]').click();` });
  for (const width of [1100, 390]) {
    await cdp.send("Emulation.setDeviceMetricsOverride", { width, height: 800, deviceScaleFactor: 1, mobile: false });
    const layout = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const dialog = document.querySelector(".zabbix-dialog");
      const grid = dialog.querySelector(".zabbix-setup-grid");
      const [left, right] = grid.children;
      const panel = dialog.getBoundingClientRect();
      const footer = dialog.querySelector("footer").getBoundingClientRect();
      return dialog.querySelector('[name="method"]:checked').value === "token" &&
        !!dialog.querySelector(".zabbix-scope-wait") && dialog.querySelector("[data-zabbix-save]").disabled &&
        left.contains(dialog.querySelector('[name="environmentId"]')) && left.contains(dialog.querySelector('[name="sourceName"]')) &&
        parseFloat(getComputedStyle(dialog).borderTopLeftRadius) === 8 &&
        panel.left >= 0 && panel.right <= innerWidth && footer.bottom <= innerHeight &&
        (innerWidth > 760 ? left.offsetTop === right.offsetTop : left.offsetTop < right.offsetTop);
    })()` });
    if (!layout.result?.value) throw new Error(`Zabbix onboarding dialog layout is incorrect at ${width} px`);
  }
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  for (const position of ["footer", "header"]) {
    const closed = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const dialog = document.querySelector(".zabbix-dialog[open]");
      const form = dialog.querySelector("[data-zabbix-form]");
      form.elements.sourceName.value = "未保存的 Zabbix";
      form.elements.sourceName.dispatchEvent(new Event("input", { bubbles: true }));
      form.elements.secret.value = "unsaved-fixture-token";
      form.elements.secret.dispatchEvent(new Event("input", { bubbles: true }));
      const confirm = window.confirm;
      let prompted = false;
      window.confirm = () => { prompted = true; return false; };
      try {
        dialog.querySelector('${position} [data-zabbix-action="close"]').click();
        return !prompted && !dialog.open;
      } finally {
        window.confirm = confirm;
      }
    })()` });
    if (!closed.result?.value) throw new Error(`Zabbix ${position} close must dismiss a changed form without asking for confirmation`);
    await assertDOM(cdp, `!document.querySelector("[data-zabbix-form]") && !document.body.innerText.includes("未保存的 Zabbix")`,
      "Closing Zabbix did not clear its unsaved draft");
    await cdp.send("Runtime.evaluate", { expression: `
      document.querySelector('.resource-page-head [data-source-add]').click();
      document.querySelector('[data-source-kind="zabbix"]').click();
      document.querySelector('[data-source-next]').click();` });
    await assertDOM(cdp, `(() => {
      const form = document.querySelector(".zabbix-dialog[open] [data-zabbix-form]");
      return !!form && form.elements.sourceName.value === "" && form.elements.secret.value === "";
    })()`, "Reopening Zabbix should start with a blank form");
  }
  const authCards = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("[data-zabbix-form]");
    const password = form.querySelector('[name="method"][value="password"]');
    const token = form.querySelector('[name="method"][value="token"]');
    const account = form.querySelector("[data-zabbix-account]");
    form.elements.secret.value = "previous-token";
    password.click();
    const passwordSelected = password.checked && !account.hidden && !form.elements.secret.value &&
      form.elements.secret.placeholder.includes("密码");
    token.click();
    return passwordSelected && token.checked && account.hidden && form.elements.secret.placeholder.includes("Token");
  })()` });
  if (!authCards.result?.value) throw new Error("Zabbix authentication cards do not switch credentials");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-zabbix-form]");
    form.elements.endpoint.value = "https://blocked.example";
    form.elements.secret.value = "fixture-zabbix-token";
    form.querySelector('[data-zabbix-action="test"]').click();
  })()` });
  await assertText(cdp, text => text.includes("地址未在平台允许列表中") && text.includes("先测试连接"),
    "Zabbix policy rejection did not explain the issue");

  const environmentBeforeTest = await cdp.send("Runtime.evaluate", { returnByValue: true, awaitPromise: true, expression: `(async () => {
    const form = document.querySelector("[data-zabbix-form]");
    const environment = form.elements.environmentId;
    for (let times = 0; environment.disabled && times < 30; times++) {
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    environment.value = "production";
    environment.dispatchEvent(new Event("change", { bubbles: true }));
    return environment.value === "production" && !form.elements.businessId && form.elements.sourceName.required;
  })()` });
  if (!environmentBeforeTest.result?.value) throw new Error("Zabbix environment must be selectable before the connection test");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-zabbix-form]");
    form.elements.endpoint.value = "https://zabbix.example";
    form.elements.secret.value = "fixture-zabbix-token";
    form.querySelector('[data-zabbix-action="test"]').click();
  })()` });
  await assertText(cdp, text => text.includes("连接成功") && text.includes("Windows 应用主机"), "Zabbix connection test did not show groups");
  const scope = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("[data-zabbix-form]");
    const environment = form.elements.environmentId;
    const business = form.elements.businessId;
    const initialScope = environment.value === "production" && form.querySelectorAll('[name="environmentId"]').length === 1;
    business.value = "ops";
    environment.value = "testing";
    environment.dispatchEvent(new Event("change", { bubbles: true }));
    const businessReset = business.value === "" && [...business.options].some(option => option.value === "test") &&
      ![...business.options].some(option => option.value === "ops");
    environment.value = "production";
    environment.dispatchEvent(new Event("change", { bubbles: true }));
    business.value = "ops";
    business.dispatchEvent(new Event("change", { bubbles: true }));
    form.querySelector('[name="groupId"]').click();
    return initialScope && businessReset;
  })()` });
  if (!scope.result?.value) throw new Error("Zabbix business options did not follow the selected environment");
  await assertText(cdp, text => text.includes("1 台主机") && text.includes("Windows 内存使用率高"), "Zabbix problem preview was not shown");
  const nameRequired = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("[data-zabbix-form]");
    const save = form.querySelector("[data-zabbix-save]");
    const name = form.elements.sourceName;
    name.value = "  ";
    name.dispatchEvent(new Event("input", { bubbles: true }));
    const blocked = save.disabled;
    name.value = "  生产运维 Zabbix  ";
    name.dispatchEvent(new Event("input", { bubbles: true }));
    const enabled = !save.disabled;
    save.click();
    return blocked && enabled;
  })()` });
  if (!nameRequired.result?.value) throw new Error("Zabbix datasource name did not gate saving");
  await assertText(cdp, text => text.includes("生产运维 Zabbix") && text.includes("生产 / 运维") && text.includes("同步正常"), "Zabbix source could not be saved");
  await fetch(`${origin}/test/observability-unavailable?enabled=1`);
  await assertPage(cdp, `${origin}/#/resources/datasources?view=monitor&scenario=partial`,
    text => text.includes("已加载来源") && text.includes("生产运维 Zabbix") && text.includes("重试加载"), "One failed connector excluded healthy sources");
  await fetch(`${origin}/test/observability-unavailable?enabled=0`);
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('[data-source-retry="observability"]').click()` });
  await assertText(cdp, text => text.includes("生产运维 Zabbix") && !text.includes("已加载来源"), "Failed connector did not recover in place");
  await assertPage(cdp, "about:blank", text => text === "", "Could not unload the datasource page");
  await assertPage(cdp, `${origin}/#/resources/datasources`,
    text => text.includes("生产运维 Zabbix") && text.includes("同步正常"), "Zabbix source name did not survive reloading");
  await cdp.send("Runtime.evaluate", {expression: `document.querySelector('[data-source-row="zabbix:zabbix-fixture"] a[href*="bindSource=zabbix"]').click()`});
  await assertDOM(cdp, 'document.querySelector("[data-ai-dialog] [name=sourceId]")?.value === "zabbix-fixture"',
    "Data source action did not preselect the configured source");
  const layoutCheck = `(() => {
    const dialog = document.querySelector("[data-ai-dialog]");
    const picker = dialog.querySelector("[name=sourceId]");
    picker.selectedOptions[0].textContent = "生产全局监控".repeat(60);
    const id = dialog.querySelector("[data-binding-scope] dd:last-child");
    id.textContent = "VULS37GACIR2MXC32GOMUXK7".repeat(8);
    return dialog.scrollWidth <= dialog.clientWidth + 1 && dialog.querySelector("select").getBoundingClientRect().right < dialog.getBoundingClientRect().right;
  })()`;
  await assertDOM(cdp, layoutCheck, "Long data source names overflowed the binding dialog");
  await cdp.send("Emulation.setDeviceMetricsOverride", {width: 375, height: 700, deviceScaleFactor: 1, mobile: false});
  await assertDOM(cdp, layoutCheck, "The binding dialog overflowed at a mobile viewport");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-binding-discover]").click()'});
  await assertDOM(cdp, `document.querySelector(".ai-binding-feedback[data-state=error]")?.textContent.includes("HTTP 401") &&
    document.querySelector(".ai-binding-form [type=submit]").disabled &&
    document.querySelector(".ai-binding-form [name=sourceId]").value === "zabbix-fixture"`, "Discovery failure lost the scope or enabled save");
  await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-binding-discover]").click()'});
  await assertText(cdp, text => text.includes("已发现 2 个模型别名"), "Binding form did not recover after discovery retry");
  await cdp.send("Runtime.evaluate", {expression: `(() => {
    const form = document.querySelector("[data-ai-dialog] form");
    form.elements.model.value = "accurate-model";
    form.requestSubmit();
  })()`});
  await assertText(cdp, text => text.includes("服务已就绪") && text.includes("production / ops") && text.includes("生产运维 Zabbix") && text.includes("Portal 绑定"),
    "The saved scope did not appear in AI service configuration");
  await cdp.send("Runtime.evaluate", {expression: `document.querySelector("[data-ai-edit-binding]").click()`});
  await assertDOM(cdp, `(() => {
    const dialog = document.querySelector("[data-ai-dialog]");
    const select = dialog.querySelector("[name=model]");
    return dialog.open && !select.disabled && dialog.querySelector('[type=submit]').disabled &&
      select.value === "accurate-model" && dialog.textContent.includes("production / ops");
  })()`, "Binding edit did not load models while retaining the selected range");
  await cdp.send("Emulation.setDeviceMetricsOverride", {width: 375, height: 700, deviceScaleFactor: 1, mobile: false});
  await assertDOM(cdp, `(() => {
    const dialog = document.querySelector("[data-ai-dialog]");
    return dialog.scrollWidth <= dialog.clientWidth + 1;
  })()`, "Binding edit dialog overflowed on mobile");
  await cdp.send("Runtime.evaluate", {expression: `(() => {
    const form = document.querySelector("[data-ai-dialog] form");
    form.elements.model.value = "fast-model";
    form.elements.model.dispatchEvent(new Event("change", {bubbles:true}));
    form.querySelector('[type=submit]').click();
  })()`});
  await assertDOM(cdp, `document.querySelector('[data-ai-model-row="production"] .models')?.textContent.includes("fast-model") &&
    document.querySelector("[data-ai-binding-notice]")?.textContent.includes("已更新")`, "Updated binding was not rendered");
  const showRemoval = `(() => {
    document.querySelector(".binding-more summary").click();
    document.querySelector("[data-ai-delete-binding]").click();
  })()`;
  await cdp.send("Runtime.evaluate", {expression: showRemoval});
  await assertDOM(cdp, `(() => {
    const dialog = document.querySelector("[data-ai-dialog]");
    return dialog.open && dialog.textContent.includes("生产运维 Zabbix") &&
      dialog.textContent.includes("数据源和已有诊断记录会保留") &&
      document.activeElement === dialog.querySelector("[data-ai-dismiss]") &&
      dialog.scrollWidth <= dialog.clientWidth + 1;
  })()`, "Delete confirmation did not identify the scoped impact or focus cancellation");
  await cdp.send("Runtime.evaluate", {expression: 'document.querySelector("[data-ai-dismiss]").click()'});
  await assertDOM(cdp, '!document.querySelector("[data-ai-dialog]").open && !!document.querySelector("[data-ai-delete-binding]")', "Cancel should keep the binding");
  await cdp.send("Runtime.evaluate", {expression: `${showRemoval}; document.querySelector("[data-ai-dialog] button.danger").click()`});
  await assertDOM(cdp, `document.querySelector("[data-ai-binding-notice]")?.textContent.includes("已删除") &&
    !document.querySelector("[data-ai-delete-binding]") && !!document.querySelector("[data-ai-model-row]")`, "Deleting a Portal binding should leave the deployment row");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await assertPage(cdp, `${origin}/#/resources/datasources`, text => text.includes("生产运维 Zabbix") && text.includes("监控与诊断") && text.includes("资产数据源"), "Could not return to data sources");
  const groupCollapse = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    document.querySelector('[data-source-filter="grouped"]').click();
    const toggle = () => document.querySelector('[data-source-group="monitor:zabbix"]');
    toggle().click();
    const closed = toggle().getAttribute("aria-expanded") === "false" && !document.querySelector('[data-source-row="zabbix:zabbix-fixture"]');
    toggle().click();
    document.querySelector('[data-source-action="detail"][data-source-key="zabbix:zabbix-fixture"]').click();
    document.querySelector('[data-source-detail] a').click();
    return closed;
  })()` });
  if (!groupCollapse.result?.value) throw new Error("Zabbix type group did not collapse or reopen");
  await assertText(cdp, text => text.includes("WIN-01") && text.includes("Windows 内存使用率高") && text.includes("最近诊断"),
    "Zabbix problems did not load into the unified overview");
  await cdp.send("Runtime.evaluate", {expression: `(() => {
    const input = document.querySelector('[data-recent-filter=recentText]');
    window.recentOverviewTotal = document.querySelector(".metric-total strong").textContent;
    input.value = "WIN-01";
    input.dispatchEvent(new Event("input",{bubbles:true}));
  })()`});
  await assertDOM(cdp, `document.querySelectorAll(".unified-recent .record").length === 1 &&
    document.querySelector(".metric-total strong").textContent === window.recentOverviewTotal &&
    location.hash.includes("recentText=WIN-01")`, "Local record search changed overview counts or lost its state");
  await cdp.send("Runtime.evaluate", {expression: `document.querySelector("[data-recent-record][data-recent-ai]").click();
    document.querySelector("#workbench [data-workbench=run]").click()`});
  await assertText(cdp, text => text.includes("已核对测试证据") && text.includes("已应用技能 内存排查"), "Zabbix investigation did not render the scoped response");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("#workbench [data-workbench=snapshot]").click()'});
  await assertDOM(cdp, 'document.querySelector("#workbench [data-health-snapshot]").open && document.activeElement.matches("[data-health-snapshot] summary")', "Evidence citation did not open and focus the source snapshot");
  const readable = await cdp.send("Runtime.evaluate", {returnByValue:true,expression:`(() => {
    const dialog=document.querySelector("#workbench");
    dialog.querySelector("h2").textContent="kafka_consumer_group_".repeat(100);
    dialog.style.width="320px";
    const content=dialog.querySelector(".drawer-body");
    content.scrollTop=content.scrollHeight;
    const close=dialog.querySelector("[data-workbench=close]");
    const visible=close.getBoundingClientRect().top >= dialog.getBoundingClientRect().top && content.scrollWidth<=content.clientWidth+1;
    close.click();
    return visible && !dialog.open;
  })()`});
  if (!readable.result?.value) throw new Error("Long alert overflowed or close control was inaccessible");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-recent-record]").click()'});
  await cdp.send("Input.dispatchKeyEvent", {type:"keyDown",key:"Escape",code:"Escape",windowsVirtualKeyCode:27});
  await cdp.send("Input.dispatchKeyEvent", {type:"keyUp",key:"Escape",code:"Escape",windowsVirtualKeyCode:27});
  const closed=await cdp.send("Runtime.evaluate",{returnByValue:true,expression:'!document.querySelector("dialog[open]")'});
  if (!closed.result?.value) throw new Error("Escape did not dismiss alert details");
  await assertDOM(cdp, 'document.querySelector("[data-recent-filter=recentText]").value === "WIN-01" && document.activeElement.matches("[data-recent-record]")',
    "Closing the workbench lost the local filter or keyboard focus");
  await cdp.send("Runtime.evaluate", {expression:'document.querySelector("[data-recent-clear]").click(); delete window.recentOverviewTotal'});
  for (const days of [7, 14, 30]) {
    const plot = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      document.querySelector('[data-overview-window="${days}"]').click();
      const mode = document.querySelector("[data-trend-mode]");
      mode.value = "bar";
      mode.dispatchEvent(new Event("change"));
      const grid = document.querySelector(".overview-plot-grid");
      const dates = document.querySelector(".overview-dates");
      const columnCount = node => getComputedStyle(node).gridTemplateColumns.split(" ").length;
      const first = grid.firstElementChild.getBoundingClientRect();
      const last = grid.lastElementChild.getBoundingClientRect();
      const bar = grid.querySelector(".overview-trend-bars .overview-series-zabbix").getBoundingClientRect();
      return {
        columns: columnCount(grid),
        dateColumns: columnCount(dates),
        rowAligned: first.top === last.top && first.left < last.left,
        barHeight: bar.height,
        zabbixCount: document.querySelector("[data-overview-note] .overview-series-zabbix").textContent,
      };
    })()` });
    const layout = plot.result?.value;
    if (layout?.columns !== days || layout.dateColumns !== days || !layout.rowAligned ||
        layout.barHeight <= 0 || layout.zabbixCount !== "Zabbix 1") {
      throw new Error(`Zabbix ${days}-day trend did not render under the Portal CSP: ${JSON.stringify(layout ?? plot.exceptionDetails)}`);
    }
  }

  const hostClick=expression=>cdp.send("Runtime.evaluate",{expression});
  await assertDOM(cdp,'!!document.querySelector(".record-actions [data-alert-investigate]")',"Missing Zabbix row action");
  await hostClick('document.querySelector(".wf-entry").click()');
  await assertDOM(cdp, 'document.querySelector(".wf-intro")?.innerText.includes("P2") && !!document.querySelector("[data-host-choice]")',"Missing workflow entry");
  await assertDOM(cdp,`!!document.querySelector(".record-actions [data-alert-investigate]") && !document.querySelector(".recent-title [data-alert-investigate]")`,"One-click must stay in the actions column");
  await hostClick('document.querySelector(".record-actions [data-alert-investigate]").click()');
  await assertDOM(cdp,'location.hash.includes("z-host/rca?run=z-run") && document.querySelector(".host-investigation")?.textContent.includes("#511")',"Host alarm did not reach RCA");
  await assertDOM(cdp,`document.querySelector(".portal-sidebar").getBoundingClientRect().width>0 && document.querySelector(".wf-result").getBoundingClientRect().width>0`,"Global navigation or RCA summary not visible");
  await hostClick(`document.querySelector("[data-open-cases]").click(); document.querySelector('[data-step="0"]').click();document.querySelector("[data-preview-tree]").click()`);
  await assertDOM(cdp,`document.querySelector("[data-tree-output]")?.textContent.includes("内存压力") && document.querySelector("[data-host-cases]").textContent.includes("暂无匹配")`,"Host evidence or recall missing");
  await assertDOM(cdp,`!!document.querySelector('[data-branch][aria-pressed=true]') && !!document.querySelector('[data-branch-info]:not([hidden]) .wf-ref')`,"Selected branch lost its evidence");
  await hostClick(`document.querySelector('[data-jump="compare"]').click()`);
  await assertDOM(cdp,`!!document.querySelector('[data-pane="1"]:not([hidden]) [data-candidate]')`,"P1 comparison not visible");
  await hostClick(`document.querySelector("[data-rca-review] [name=reason]").value="核对主机内存"; document.querySelector("[data-rca-review]").requestSubmit()`);
  await assertDOM(cdp,'!!document.querySelector("[data-rca-receipt]")',"Host review did not unlock receipt");
  await hostClick(`(() => {
    const f=document.querySelector("[data-rca-receipt]");
    for(const [key,value] of Object.entries({ticket:"CHG-511",actual:"人工核对",before:"92%",after:"60%",rollback:"无",startedAt:new Date(Date.now()-60000-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16),endedAt:new Date(Date.now()-new Date().getTimezoneOffset()*60000).toISOString().slice(0,16),outcome:"verified"}))f.elements[key].value=value;
    f.requestSubmit();
  })()`);
  await assertText(cdp,text=>text.includes("已保存主机复盘") && text.includes("CHG-511"),"Host receipt not saved");
  await hostClick(`document.querySelector('[data-step="2"]').click()`);
  await assertDOM(cdp,'document.querySelector("[data-quality]")?.textContent.includes("100.0%") && document.querySelector("[data-pane]:not([hidden]) .wf-chain")?.innerText.includes("WIN-01")',"Host quality missing");
  await assertPage(cdp,`${origin}/#/diagnostics/alerts?source=zabbix`,text=>text.includes("WIN-01") && text.includes("一键分析"),"Host alert center missing");
  await hostClick('document.querySelector("[data-alert-list] [data-alert-investigate]").click()');
  await assertDOM(cdp,'location.hash.includes("z-host/rca?run=z-run") && document.body.innerText.includes("CHG-511")',"Host investigation did not reopen");
  await assertPage(cdp, `${origin}/#/resources/datasources`, text => text.includes("新增数据源"), "Datasource workspace did not load");
  await cdp.send("Runtime.evaluate", { expression: `
    document.querySelector('.resource-page-head [data-source-add]').click();
    document.querySelector('[data-source-kind="alertmanager"]').click();
    document.querySelector('[data-source-next]').click();` });
  await assertText(cdp, text => text.includes("选择环境") && text.includes("多集群共享"), "Observability scope options were not available");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const f = document.querySelector("[data-observability-editor] form");
    const set = (name, value) => { const field = f.elements[name]; field.value = value; field.dispatchEvent(new Event("input",{bubbles:true})); };
    set("environment","testing");
    set("business","test");
    set("cluster","test-k8s");
    set("mapping","shared");
    set("label","cluster");
    set("value","test-a");
    set("name","测试告警中心");
    set("endpoint","https://alertmanager.example/alertmanager");
    set("secret","fixture-alertmanager-token");
    f.querySelector("[data-obs-test]").click();
  })()` });
  await assertText(cdp, text => text.includes("连接成功 · 可预览已选择范围"), "Alertmanager could not test the exact binding");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-obs-preview]").click()' });
  await assertText(cdp, text => text.includes("1 条活动告警"), "Alertmanager preview did not return the activity count");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-obs-save]").click()' });
  await assertText(cdp, text => text.includes("测试告警中心"), "Saved Alertmanager section was not expanded");
  await assertPage(cdp, `${origin}/#/diagnostics?source=alertmanager`, text => text.includes("GatewayErrors") && text.includes("窗口内 1 条"),
    "Alertmanager observations did not reach the unified overview");
  const alertBar = await cdp.send("Runtime.evaluate", { returnByValue: true, expression:
    `(() => {
      const mode = document.querySelector("[data-trend-mode]");
      mode.value = "bar";
      mode.dispatchEvent(new Event("change"));
      return document.querySelector(".overview-trend-bars .overview-series-alertmanager").getBoundingClientRect().height;
    })()` });
  if (!alertBar.result?.value) throw new Error("Alertmanager column did not render under CSP");
  await assertPage(cdp, `${origin}/#/diagnostics/alerts`, text=>text.includes("GatewayErrors")&&text.includes("一键分析"),"Alert investigation entry missing");
  await hostClick(`(() => {const source=document.querySelector("[data-alert-source]"); source.value="alertmanager";source.dispatchEvent(new Event("input"));})()`);
  await assertDOM(cdp, '!!document.querySelector("[data-alert-list] [data-alert-investigate]")',"Alert center not ready");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-alert-list] [data-alert-investigate]").click()' });
  await assertDOM(cdp, 'location.hash.includes("fixture-p1/rca?run=fixture-rca") && !!document.querySelector("[data-rca-extensions]")',"Investigation failed to open RCA");

  await assertPage(cdp, `${origin}/#/diagnostics/policies`, (text) => text.includes("新增诊断策略") && text.includes("暂无诊断策略"), "Policy page did not load");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const form = document.querySelector("[data-policy-form]");
    form.closest("details").open = true;
    form.elements.name.value = "订单服务自动复核";
    form.elements.clusterId.value = "local";
    form.elements.namespace.value = "default";
    form.elements.enabled.checked = true;
    form.requestSubmit();
  })()` });
  await assertText(cdp, (text) => text.includes("订单服务自动复核") && text.includes("自动触发"), "Policy was not created");
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("[data-policy-runs]").open = true' });
  await assertText(cdp, (text) => text.includes("succeeded"), "Policy did not show run history");
  await assertPage(cdp, `${origin}/#/resources/datasources`, text => text.includes("生产运维 Zabbix"), "Zabbix source did not reload");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const row = document.querySelector('[data-source-row="zabbix:zabbix-fixture"]');
    row.querySelector('[data-source-action="edit"]').click();
    const form = document.querySelector('[data-zabbix-editor] form');
    form.elements.sourceName.value = "已改名 Zabbix";
    form.requestSubmit();
  })()` });
  await assertText(cdp, text => text.includes("已改名 Zabbix") && text.includes("配置已保存"), "Zabbix rename did not update the list");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    const original = window.confirm;
    window.confirm = () => true;
    try { document.querySelector('[data-source-row="zabbix:zabbix-fixture"] [data-source-action="delete"]').click(); }
    finally { window.confirm = original; }
  })()` });
  await assertDOM(cdp, `!document.querySelector('[data-source-row="zabbix:zabbix-fixture"]') && document.querySelector('[data-source-notice]').textContent.includes("已删除")`,
    "Confirmed Zabbix deletion did not remove its row");
}


async function assertRolePermissionSelection(cdp) {
  const readOnly = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const readOnly = !document.querySelector("[data-pc-check]");
    const fetchPlatform = window.fetch;
    let failCatalog = true;
    window.roleSaveRequests = 0;
    window.restorePlatformFetch = () => { window.fetch = fetchPlatform; };
    window.fetch = (input, options) => {
      if (input === "/api/v1/admin/permission-catalog" && failCatalog) {
        failCatalog = false;
        return Promise.resolve(new Response(null, { status: 503 }));
      }
      if (input === "/api/v1/admin/access" && options?.method === "POST") window.roleSaveRequests++;
      return fetchPlatform(input, options);
    };
    return readOnly;
  })()` });
  if (!readOnly.result?.value) throw new Error("Read-only catalog offers grant controls");
  await cdp.send("Runtime.evaluate", { expression: `[...document.querySelectorAll(".portal-sidebar a")]
    .find(link => link.textContent.trim() === "权限管理").click()` });
  await assertText(cdp, text => ["角色", "用户组", "授权清单", "重试加载接口权限"].every(label => text.includes(label)),
    "Permission management navigation did not directly open the editable role workspace");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    document.querySelector('[data-role-picker] [data-system-open="role:"]').click();
  })()` });
  await assertText(cdp, text => text.includes("新建角色") && text.includes("重试加载接口权限"),
    "New role did not open inside the workspace");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector("dialog[open] [data-role-edit]").elements.name.value = "接口授权检查"` });
  await assertText(cdp, text => text.includes("重试加载接口权限"), "Catalog failure removed the role editor recovery entry");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector("[data-role-catalog-retry]").click()` });
  await assertText(cdp, text => text.includes("全选本页") && text.includes("选择接口权限"), "Retry did not restore permission controls");

  const paging = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("[data-role-edit]");
    const find = selector => form.querySelector(selector);
    const count = selector => form.querySelectorAll(selector).length;
    if (count("[data-pc-check]") !== 10) return "initial page size";
    const first = find("[data-pc-check]").dataset.pcCheck;
    find("[data-pc-check]").click();
    find('[data-page-direction="next"]').click();
    if (find("[data-pc-check]").dataset.pcCheck === first) return "page unchanged";
    find("[data-pc-all]").click();
    const selected = count("[data-pc-check]:checked");
    if (!selected || !find("[data-pc-selected]").textContent.includes("总待添加 " + (selected + 1) + " 项")) return "page batch";
    find('[data-page-direction="previous"]').click();
    if (!find("[data-pc-check]").checked || count("[data-pc-check]:checked") !== 1) return "cross-page retention";
    find("[data-pc-clear]").click();
    find("[data-pc-read]").click();
    const readCount = Number(find("[data-pc-read]").textContent.split("·")[1]);
    if (readCount <= 10 || !find("[data-pc-selected]").textContent.includes("总待添加 " + readCount + " 项")) return "cross-page read";
    find("[data-pc-matched]").click();
    const matched = Number(find("[data-pc-matched]").textContent.split("·")[1]);
    if (matched <= readCount || !find("[data-pc-selected]").textContent.includes("总待添加 " + matched + " 项")) return "cross-page select";
    find("[data-pc-clear]").click();
    const size = find(".page-size");
    size.value = "20";
    size.dispatchEvent(new Event("change", { bubbles: true }));
    if (count("[data-pc-check]") !== 20) return "page size";
    find('[data-page-direction="next"]').click();
    const query = find("[data-pc-query]");
    query.value = "diagnosis.discovery.";
    query.dispatchEvent(new Event("input", { bubbles: true }));
    if (!find('[data-page-direction="previous"]').disabled) return "search page reset";
    return "ok";
  })()` });
  if (paging.result?.value !== "ok") throw new Error(`Permission pagination failed: ${JSON.stringify(paging)}`);
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 760, deviceScaleFactor: 1, mobile: false });
  const position = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("dialog[open] form");
    const check = form.querySelector('[data-pc-check="diagnosis.discovery.clusters"]');
    const action = form.querySelector('[data-pc-point="diagnosis.discovery.clusters"]');
    const matrix = check.closest(".permission-catalog-table");
    if (form.elements.name.value !== "接口授权检查" || matrix.scrollWidth > matrix.clientWidth ||
        !form.closest("[data-role-workspace]") || form.closest("dialog").matches(":modal") ||
        document.documentElement.scrollWidth > 390) return null;
    check.scrollIntoView({ block: "center", inline: "center" });
    const checkBounds = check.getBoundingClientRect();
    const actionBounds = action.getBoundingClientRect();
    const x = checkBounds.x + checkBounds.width / 2;
    const y = checkBounds.y + checkBounds.height / 2;
    return checkBounds.right <= actionBounds.right && document.elementFromPoint(x, y) === check ? { x, y } : null;
  })()` });
  if (!position.result?.value) throw new Error("Narrow-screen role checkbox was clipped, displaced or lost on catalog retry");
  for (const type of ["mousePressed", "mouseReleased"]) {
    await cdp.send("Input.dispatchMouseEvent", { type, ...position.result.value, button: "left", clickCount: 1 });
  }
  for (const expected of [false, true]) {
    await cdp.send("Input.dispatchKeyEvent", { type: "keyDown", key: " ", code: "Space", windowsVirtualKeyCode: 32 });
    await cdp.send("Input.dispatchKeyEvent", { type: "keyUp", key: " ", code: "Space", windowsVirtualKeyCode: 32 });
    const selection = await cdp.send("Runtime.evaluate", { returnByValue: true,
      expression: `document.querySelector('[data-pc-check="diagnosis.discovery.clusters"]').checked` });
    if (selection.result?.value !== expected) throw new Error("Focused permission checkbox did not toggle with Space");
  }
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  const operation = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("dialog[open] form");
    const find = '[data-pc-check="diagnosis.discovery.clusters"]';
    const summary = '[data-pc-check="diagnosis.discovery.namespaces"]';
    const toolkit = '[data-pc-toolkit-toggle="诊断控制台 › 诊断工作区"]';
    const filter = value => {
      const query = form.querySelector("[data-pc-query]");
      query.value = value;
      query.dispatchEvent(new Event("input", { bubbles: true }));
    };
    const module = id => form.querySelector('[data-pc-module="'+id+'"]').click();

    if (document.activeElement !== form.querySelector(find) || !form.querySelector(find).checked) return "native checkbox focus";
    form.querySelector('[data-pc-point="diagnosis.discovery.clusters"]').click();
    if (!form.querySelector(find).checked || !form.querySelector("[data-pc-all]").indeterminate) return "independent detail and checkbox";
    filter("diagnosis.discovery.namespaces");
    form.querySelector(toolkit).click();
    if (!form.querySelector(summary).checked || !form.querySelector("[data-pc-all]").checked || form.querySelector(find)) return "filtered toolkit selection";
    form.querySelector("[data-pc-all]").click();
    if (form.querySelector(summary).checked || !form.querySelector("[data-pc-selected]").textContent.includes("总待添加 1 项")) return "filtered bulk deselection";
    filter("no-such-permission");
    if (!form.querySelector("[data-pc-all]").disabled) return "empty bulk selection";
    filter("diagnosis.discovery.namespaces");
    form.querySelector("[data-pc-all]").click();
    filter("");
    module("system");
    filter("system.retention.update");
    if (!form.querySelector('[data-pc-check="system.retention.update"]').disabled) return "restricted action";
    filter("system.audit.list");
    form.querySelector("[data-pc-all]").click();
    const kind = form.querySelector("[data-role-scope-kind] select");
    if (kind.disabled || kind.value !== "") return "mixed-scope confirmation";
    form.querySelector("[data-role-add-grants]").click();
    if (!form.querySelector("[data-role-grant-status]").textContent.includes("请选择本次添加的范围类型")) return "missing-scope validation";
    kind.value = "资源范围";
    form.elements.environment.value = "testing";
    form.elements.environment.dispatchEvent(new Event("change", { bubbles: true }));
    form.querySelector("[data-role-add-grants]").click();
    if (form.querySelectorAll("[data-role-grant]").length !== 2 ||
        !form.querySelector('[data-pc-check="system.audit.list"]').checked) return "selected-scope batch lost hidden or remaining permissions";
    form.querySelector('button[value="role-preview"]').click();
    if (form.querySelector("[data-role-preview]").hidden === false ||
        !form.querySelector(".system-editor-status").textContent.includes("加入授权清单")) return "pending permissions bypassed preview guard";
    form.querySelector("[data-role-add-grants]").click();
    if (form.querySelectorAll("[data-role-grant]").length !== 3 || window.roleSaveRequests !== 0) return "draft authorization was saved early";
    const grantQuery = form.querySelector("[data-grant-query]");
    grantQuery.value = "system.audit.list";
    grantQuery.dispatchEvent(new Event("input", { bubbles: true }));
    if (form.querySelectorAll("[data-role-grant]:not([hidden])").length !== 1) return "grant search";
    filter("");
    module("diagnosis");
    form.querySelector('button[value="role-preview"]').click();
    if (form.querySelector("[data-role-preview]").hidden || !form.closest("dialog").matches(":modal")) return "role preview";
    form.querySelector("[data-role-back]").click();
    if (window.roleSaveRequests !== 0 || form.closest("dialog").matches(":modal") ||
        form.querySelectorAll("[data-role-grant]").length !== 3) return "return to role draft";
    form.querySelector('button[value="role-preview"]').click();
    return "ok";
  })()` });
  if (operation.result?.value !== "ok") {
    throw new Error(`Role permission selection failed: ${operation.result?.value ?? operation.exceptionDetails?.exception?.description}`);
  }
  await cdp.send("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27 });
  await cdp.send("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27 });
  const canceled = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const form = document.querySelector("[data-role-workspace] dialog[open]:not(:modal) [data-role-edit]");
    if (!form || window.roleSaveRequests !== 0 || form.querySelectorAll("[data-role-grant]").length !== 3) return false;
    form.querySelector('button[value="role-preview"]').click();
    return true;
  })()` });
  if (!canceled.result?.value) throw new Error("Escape did not close review and retain the role draft");
  await assertText(cdp, text => ["新增接口授权", "查询审计列表", "查询可见实例", "查询可见命名空间"].every(label => text.includes(label)),
    "Scoped interface grants missing from role preview");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('dialog[open] button[value="role-save"]').click()` });
  await assertText(cdp, text => text.includes("角色保存结果") && text.includes("查看本次审计") && text.includes("前往用户管理"),
    "Saving interface grants did not show the audit or role assignment shortcut");
  const writes = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    window.restorePlatformFetch();
    return window.roleSaveRequests;
  })()` });
  if (writes.result?.value !== 1) throw new Error("Role confirmation did not send exactly one save request");
}

async function assertPortalFollowupPrototypes(cdp) {
  const portalPrototype = new URL("../../docx/portal-ui/shell-regression.html", import.meta.url);
  await assertPage(cdp, `${portalPrototype.href}#/diagnostics`,
    text => text.includes("全部可见范围") && text.includes("最近故障事件"), "Prototype did not show the on-call dashboard");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 900, deviceScaleFactor: 1, mobile: false });
  const table = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const region = document.querySelector(".incident-results .scroll");
    return region.scrollWidth > region.clientWidth && region.querySelector("td").getBoundingClientRect().width >= 160;
  })()` });
  if (!table.result?.value) throw new Error("Prototype fault titles were compressed on a narrow screen");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    document.querySelector(".scope-bar summary").click();
    const form = document.querySelector("#incident-filter");
    form.elements.environmentId.value = "production";
    form.requestSubmit();
  })()` });
  await assertText(cdp, text => text.includes("环境 生产") && text.includes("支付接口 5xx 错误率上升") &&
    !text.includes("日志采集延迟"), "Prototype incident filter did not apply consistently");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('.metric a[href*="severity=P1"]').click()` });
  await assertText(cdp, text => text.includes("故障列表") && text.includes("严重程度 P1 高风险") &&
    text.includes("共 2 条故障"), "Prototype lost the current scope when opening an operating queue");
  await assertPage(cdp, `${portalPrototype.href}#/resources/clusters`,
    text => text.includes("Kubernetes 集群管理") && text.includes("集群列表"), "Global prototype did not show the renamed cluster page");
  const labels = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `[
    document.querySelector('#sidebar [aria-current="page"]')?.textContent,
    document.querySelector("main h1")?.textContent,
    document.querySelector("[data-filter-region] h2")?.textContent,
  ]` });
  if (!labels.result?.value?.every(label => label === "Kubernetes 集群管理")) throw new Error("Global cluster prototype labels are inconsistent");
  const scopes = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const counts = {研发: 1, 测试: 1, 预发布: 1, 生产: 2};
    return Object.entries(counts).every(([name, count]) => {
      const scope = document.querySelector('summary[data-scope="' + name + '"]');
      if (!scope) return false;
      scope.click();
      const rows = [...document.querySelectorAll("#resource-table [data-row]:not([hidden])")];
      return rows.length === count && rows.every(row => row.cells[1].textContent === name) &&
        scope.parentElement.textContent.includes("全部" + name + "集群") === false;
    });
  })()` });
  if (!scopes.result?.value) throw new Error("Global prototype did not filter all environments from their headings");

  await assertPage(cdp, `${portalPrototype.href}#/admin/access`,
    text => text.includes("权限配置") && text.includes("角色列表"), "Global prototype lost the permission workspace");
  const catalog = await cdp.send("Runtime.evaluate", { returnByValue: true,
    expression: `document.querySelector('.permission-links a[href="../system-management/permission-catalog.html"]')?.textContent` });
  if (catalog.result?.value !== "权限配置") throw new Error("Global prototype did not rename the permission action");
  const frame = await cdp.send("Runtime.evaluate", { returnByValue: true,
    expression: `document.querySelector('iframe[title="角色配置与用户组"]')?.getAttribute("src")` });
  if (frame.result?.value !== "../system-management/group-admin-prototype.html?embed") {
    throw new Error("Global prototype is not using the PR #111 permission workflow");
  }

  await assertPage(cdp, `${portalPrototype.href}#/admin/ldap`,
    text => text.includes("LDAP 连接配置"), "Global LDAP prototype did not render");
  const ldap = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    const details = document.querySelector(".ldap");
    if (details.open) return false;
    details.querySelector("summary").click();
    const form = details.querySelector("form");
    const save = form.querySelector('[value="save"]');
    const test = form.querySelector('[value="test"]');
    if (!save.disabled || form.querySelectorAll("[data-ldap-step]").length !== 4) return false;
    form.elements.testUsername.value = "alice";
    form.elements.testPassword.value = "fixture-password";
    test.click();
    if (save.disabled || form.elements.testPassword.value !== "") return false;
    form.elements.url.value = "ldap://directory.example.test:389";
    form.elements.url.dispatchEvent(new Event("input", { bubbles: true }));
    if (!save.disabled) return false;
    const checkbox = form.elements.allowPlain;
    const copy = checkbox.nextElementSibling;
    const box = checkbox.getBoundingClientRect();
    const text = copy.getBoundingClientRect();
    if (box.height !== 14 || box.right >= text.left ||
      Math.abs(box.top + box.height / 2 - text.top - text.height / 2) > 1) return false;
    copy.click();
    if (!checkbox.checked) return false;
    form.elements.testUsername.value = "alice";
    form.elements.testPassword.value = "fixture-password";
    test.click();
    save.click();
    return save.disabled && form.querySelector("[data-ldap-save-message]").textContent.includes("已保存");
  })()` });
  if (!ldap.result?.value) throw new Error("Global LDAP prototype did not require verification before saving");

  const resource = new URL("../../docx/resource-management/cluster-onboarding.html", import.meta.url);
  await assertPage(cdp, resource.href, text => text.includes("Kubernetes 集群管理") && text.includes("采集状态"),
    "Resource-management prototype lost the renamed cluster page");
  const system = new URL("../../docx/system-management/admin-workspace.html#ldap", import.meta.url);
  await assertPage(cdp, system.href, text => text.includes("LDAP 连接配置"), "System-management LDAP prototype did not render");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector("[data-ldap-section] summary").click()` });
  await assertText(cdp, text => ["LDAP URL", "用户与组搜索设置", "测试员工认证", "保存并启用"].every(label => text.includes(label)),
    "System-management LDAP prototype did not expand to the redesigned form");
}

async function assertPermissionPrototype(cdp) {
  const directory = new URL("../../docx/system-management/permission-catalog.html", import.meta.url);
  await assertPage(cdp, directory.href, text => text.includes("编辑示例角色") && text.includes("权限编码"),
    "Permission catalog HTML prototype did not initialize");
  await cdp.send("Runtime.evaluate", { expression: `document.querySelector('a[href="group-admin-prototype.html"]').click()` });
  await assertText(cdp, text => text.includes("批量勾选当前结果") && text.includes("添加到授权清单"),
    "Catalog prototype link did not open the actionable role prototype");
  const result = await cdp.send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
    document.querySelector('[data-point="diagnosis.discovery.namespaces"]').click();
    document.querySelector('[data-module="system"]').click();
    document.querySelector('[data-point="system.audit.list"]').click();
    const kind = document.getElementById("grantKind");
    kind.value = "资源范围";
    kind.dispatchEvent(new Event("change", { bubbles: true }));
    document.getElementById("addGrants").click();
    if (!document.querySelector('[data-point="system.audit.list"]').checked ||
        !document.getElementById("grants").textContent.includes("查询可见命名空间")) return false;
    document.getElementById("addGrants").click();
    document.getElementById("saveRole").click();
    if (!document.getElementById("confirmDialog").open) return false;
    document.getElementById("confirmSave").click();
    return !document.getElementById("grants").textContent.includes("待保存");
  })()` });
  if (!result.result?.value) throw new Error("HTML role prototype did not preserve pending permissions and confirm both grants");
}

async function assertAIIntegrationPrototypes(cdp) {
  const ai = new URL("../../docx/system-management/ai-service-workspace.html", import.meta.url);
  await assertPage(cdp, ai.href, text => text.includes("第三方模型接入"), "AI services prototype did not load");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    document.querySelector('.subnav [onclick="go(0)"]').click();
    document.querySelector('[onclick="modelEdit()"]').click();
    for(const [id,v] of Object.entries({mn:"演练模型",mid:"fixture-model",alias:"portal-model-1",effort:"高",tokens:"256"})){
      document.getElementById(id).value=v;
    }
    document.querySelector('dialog[open] form').requestSubmit();
  })()` });
  await assertDOM(cdp, `(() => {
    const value=document.getElementById("snippet")?.textContent;
    const model=value&&JSON.parse(value).modelList["portal-model-1"];
    return model?.api_key.startsWith("envRef:")&&model.reasoning_effort==="high"&&model.max_tokens===256;
  })()`, "Model prototype lost advanced options or safe Helm export");
  ai.hash = "mcp-client";
  await cdp.send("Runtime.evaluate", { expression: 'document.querySelector("dialog").close()' });
  await assertPage(cdp, ai.href, text => text.includes("MCP 客户端") && text.includes("Grafana 观测工具"), "MCP client prototype did not load");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    document.querySelector('[onclick="clientDetail(2)"]').click();
    document.querySelector('[onclick="clientProbe(2)"]').click();
    if(!document.querySelector("#discoverResult").textContent.includes("通过"))throw new Error("probe");
    document.querySelector('dialog [onclick="clientConfig(2)"]').click();
  })()` });
  await assertDOM(cdp, `(() => {
    const value = document.querySelector('dialog #cfg')?.textContent;
    return Boolean(value && JSON.parse(value).mcp_servers["portal-2"].allowed_tools.includes("get_dashboard"));
  })()`, "MCP client detail lost its configuration export");

  const webhook = new URL("../../docx/resource-management/integration-workspace.html#alerts", import.meta.url);
  await assertPage(cdp, webhook.href, text => text.includes("生产支付告警"), "Webhook configuration prototype did not load");
  await cdp.send("Runtime.evaluate", { expression: `(() => {
    document.querySelector('[data-action="webhook"][data-id="wh-pay-018"]').click();
    document.querySelector('[data-action="issue-test"]').click();
    document.querySelector('[data-action="test-webhook"]').click();
    document.querySelector('[data-action="test-status"]').click();
  })()` });
  await assertDOM(cdp, `document.querySelector("#modal-feedback")?.textContent.includes("当前草稿已通过测试投递") === true &&
    document.querySelector("#demo-credentials input")?.value.startsWith("demo-test-") === true`,
    "Webhook prototype did not demonstrate credential issue and test revision");
}

async function assertJavaRuntimeWorkspace(cdp) {
  const base = "http://127.0.0.1:4173";
  const path = "#/diagnostics/java-runtime";
  const run = (expression) => cdp.send("Runtime.evaluate", { expression, returnByValue: true });
  const click = (selector) => run(`document.querySelector(${JSON.stringify(selector)}).click()`);
  await fetch(`${base}/test/java-runtime`);
  const scopedOverview = `${base}/${path}/overview?cluster=local&namespace=default`;
  await assertPage(cdp, scopedOverview, (text) => text.includes("运行总览") && text.includes("近期诊断任务") &&
    text.includes("业务容器待定位") && text.includes("近 24 小时任务") && text.includes("订单服务 JVM 线程数异常") &&
    !text.includes("其他范围告警"), "Java Runtime overview did not load the current scope");
  await assertDOM(cdp, 'document.querySelector("#java-inventory-panel, [data-java-runtime-next]") === null', "Overview duplicated the JVM instance list");
  await click("[data-java-overview-alert]");
  await click("[data-java-overview-alert-check]");
  await assertDOM(cdp, 'document.querySelector("[data-java-overview-alert-result]")?.textContent.includes("orders-java-0 / app") && document.querySelector("[data-java-overview-alert-confirm]")?.hidden === false', "Alert target did not require confirmation");
  await click("[data-java-overview-alert-dialog] form button");
  await click("[data-java-overview-primary]");
  await assertDOM(cdp, 'document.querySelector("[data-java-inventory-filter]")?.value === "all" && document.querySelectorAll("[data-java-instance]").length === 2', "JVM inventory shortcut did not open the full current page");
  await assertPage(cdp, scopedOverview, text => text.includes("告警与范围能力"), "Overview could not be reopened");
  await click(".java-runtime-metrics a[href*='filter=pending']");
  await assertText(cdp, text => text.includes("pending-worker") && !text.includes("JVM 候选实例"), "Pending drilldown did not show the current Pod page");
  await assertDOM(cdp, 'Boolean(document.querySelector("[data-java-runtime-next]") && document.querySelector("[data-java-instance-open]"))', "Pending drilldown did not finish refreshing");
  await click("[data-java-instance-open]");
  await assertDOM(cdp, 'document.querySelector("[data-java-instance-detail]")?.open && document.querySelector("[data-java-instance-detail]")?.textContent.includes("缺少明确的 Java 业务容器识别依据")', "Pending details did not expose recognition guidance");
  await click("[data-java-instance-detail] form button");
  await assertPage(cdp, scopedOverview, text => text.includes("近 24 小时任务"), "Overview could not be reopened");
  await click(".java-runtime-metrics a[href*='filter=day']");
  await assertDOM(cdp, 'document.querySelector("[data-task-state]")?.value === "day" && document.body.innerText.includes("local / default")', "Task drilldown lost its filter or scope");
  await assertPage(cdp, scopedOverview, text => text.includes("告警与范围能力"), "Overview capability panel missing");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 958, height: 960, deviceScaleFactor: 1, mobile: false });
  await assertDOM(cdp, `(() => {
    const grid = document.querySelector(".java-runtime-metrics");
    return grid?.children.length === 4 && getComputedStyle(grid).gridTemplateColumns.split(" ").length === 2;
  })()`, "Overview cards did not reflow into two columns at the prototype width");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await click(`a[href="${path}/tasks"]`);
  await assertDOM(cdp, "document.querySelectorAll('[data-java-task]:not([hidden])').length === 10", "History should load without namespace and paginate");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 800, deviceScaleFactor: 1, mobile: false });
  await assertDOM(cdp, `(() => {
    const row = document.querySelector("[data-java-task]:not([hidden])");
    return row.scrollWidth <= row.clientWidth && row.querySelector("[data-java-task-detail]").offsetWidth &&
      row.querySelector('[data-label="到期时间"]').textContent.length > 0 &&
      document.querySelector(".java-task-table .table-wrap").scrollWidth <= row.clientWidth + 1;
  })()`, "Task actions and expiry must fit on mobile");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1366, height: 800, deviceScaleFactor: 1, mobile: false });
  await assertDOM(cdp, `(() => {
    const field = document.querySelector("[data-task-search]");
    const hash = location.hash;
    const layout = document.querySelector("[data-portal-layout]");
    field.value = "draft";
    layout.click();
    const preserved = location.search.includes("embed=1") && location.hash === hash &&
      !document.querySelector(".workspace-nav").offsetWidth && document.querySelector("[data-task-search]") === field && field.value === "draft";
    layout.click();
    field.value = "";
    return preserved && !location.search.includes("embed=1") && document.querySelector(".workspace-nav").offsetWidth > 0;
  })()`, "Switching portal layout lost form state or navigation");
  await run(`window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true }))`);
  await assertDOM(cdp, `(() => {
    const dialog = document.querySelector(".portal-search[open]");
    const field = dialog?.querySelector("input");
    if (!field || document.activeElement !== field) return false;
    field.value = "JVM 实例";
    field.dispatchEvent(new Event("input"));
    const found = dialog.querySelectorAll("nav a").length === 1 && dialog.querySelector("nav a").hash.endsWith("/instances");
    dialog.close();
    return found;
  })()`, "Keyboard search did not show the authorized JVM page");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await run(`(() => {
    const select = document.querySelector("[data-task-pagination] .page-size");
    select.value = "5";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await assertDOM(cdp, "document.querySelectorAll('[data-java-task]:not([hidden])').length === 5", "Shared page size did not change task rows");
  await run(`(() => {
    const select = document.querySelector("[data-task-pagination] .page-size");
    select.value = "custom";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    const form = document.querySelector("#task-page-limit");
    form.querySelector("input").value = "3";
    form.requestSubmit();
  })()`);
  await assertDOM(cdp, "document.querySelectorAll('[data-java-task]:not([hidden])').length === 3", "Shared custom size did not change task rows");
  await run(`(() => {
    const select = document.querySelector("[data-task-pagination] .page-size");
    select.value = "10";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await click("[data-task-next]");
  await assertDOM(cdp, 'location.hash.includes("taskPage=2")', "Task page was not saved");
  const taskDocument = (await run("performance.timeOrigin")).result.value;
  await cdp.send("Page.reload");
  await assertDOM(cdp, `performance.timeOrigin !== ${taskDocument}`, "Task document did not reload");
  await assertDOM(cdp, "document.querySelectorAll('[data-java-task]:not([hidden])').length === 1", "History pagination missing");
  await run(`(() => {
    const state = document.querySelector("[data-task-state]");
    state.value = "FAILED";
    state.dispatchEvent(new Event("input"));
  })()`);
  await assertText(cdp, (text) => text.includes("错误详情") && text.includes("显示第 1–1 条 · 共 1 条"), "History status filter missing");
  await click("[data-java-task]:not([hidden]) [data-java-task-detail]");
  await assertDOM(cdp, 'document.querySelector("[data-java-task-drawer]")?.open === true && document.querySelector("[data-java-task-evidence]")?.textContent.includes("暂无 JVM")', "Historical evidence did not open in the prototype drawer");
  await click('[data-java-task-drawer] form button');
  await run('sessionStorage.removeItem("kube-aiops.java-runtime.last-success")');
  await click(`a[href="${path}/instances"]`);
  await assertDOM(cdp, "Boolean(document.querySelector('[data-java-runtime-filter]'))", "JVM discovery form missing");
  await run(`(() => {
    const form = document.querySelector("[data-java-runtime-filter]");
    form.elements.namespace.value = "default";
    form.requestSubmit();
  })()`);
  await assertDOM(cdp, "Boolean(document.querySelector('[data-java-instance]') && document.querySelector('[data-java-runtime-next]'))", "Discovery did not load candidate and continuation");
  await click("[data-java-runtime-next]");
  await assertText(cdp, (text) => text.includes("没有发现 Java 容器") && text.includes("返回首页"), "Pod continuation did not retain scope");
  await click("[data-java-runtime-prev]");
  await assertDOM(cdp, "Boolean(document.querySelector('[data-java-instance-open]'))", "Previous page lost the first cursor");
  await run(`(() => {
    const input = document.querySelector("[data-java-search]");
    input.value = "no-match";
    input.dispatchEvent(new Event("input"));
  })()`);
  await assertText(cdp, (text) => text.includes("本批没有匹配项"), "Instance search did not filter results");
  await run(`(() => {
    const input = document.querySelector("[data-java-search]");
    input.value = "orders";
    input.dispatchEvent(new Event("input"));
  })()`);
  await click("[data-java-instance-open]");
  await assertText(cdp, (text) => text.includes("java-pod-a") && text.includes("containerd://ordersfixture") &&
    text.includes("Pod 标签 language_type=java"), "Instance detail lacks target identity or label detection");
  await click("[data-java-instance-detail] form button");
  await click("[data-java-instance] [data-java-session-create]");
  await assertDOM(cdp, 'document.querySelector("[data-session-confirm]")?.open && document.querySelector("[data-wizard-target]")?.disabled', "Instance row did not open the target-specific confirmation");
  await run('document.querySelector("[data-wizard-template]").value = "thread.top"');
  await click("[data-wizard-next]");
  await assertText(cdp, (text) => text.includes("请先确认诊断影响"), "Confirmation skipped acknowledgement");
  if ((await (await fetch(`${base}/test/java-runtime`)).json()).posts !== 0) throw new Error("Confirmation posted a session early");
  await click("[data-wizard-ack]");
  await click("[data-wizard-next]");
  await assertDOM(cdp, 'document.querySelector("[data-session-template]")?.value === "thread.top"', "Workbench did not retain first template");
  const paneOrder = `[...document.querySelectorAll("[data-pane]")].map(tab => tab.textContent.trim()).join("|") === "诊断模板|堆快照|Arthas 控制窗口|证据与 AI" &&
    document.querySelector('[data-pane="0"]')?.getAttribute("aria-pressed") === "true" &&
    [...document.querySelectorAll("[data-pane-content]:not([hidden])")].map(pane => pane.dataset.paneContent).join("|") === "0"`;
  await assertDOM(cdp, paneOrder, "Session tabs must place Arthas third and keep it selected on desktop");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 820, deviceScaleFactor: 1, mobile: true });
  await assertDOM(cdp, paneOrder, "Session tab order or default pane changed on mobile");
  await click("[data-pane='1']");
  await assertDOM(cdp, "document.documentElement.scrollWidth <= innerWidth", "Workbench overflows at 390 px");
  await run(`(() => {
    const form = document.querySelector("[data-command-form]");
    form.querySelector("select").value = "thread.stack";
    form.querySelector("select").dispatchEvent(new Event("change", { bubbles: true }));
    form.elements.threadId.value = "42";
    form.requestSubmit();
  })()`);
  await assertText(cdp, (text) => text.includes("线程夹具 · PID 42"), "Workbench did not execute read-only thread template");
  await click("[data-command-group='0']");
  await click("[data-session-action='command']");
  await assertDOM(cdp, `document.querySelector("[data-session-summary]")?.innerText.includes("42") &&
    document.querySelector("[data-session-output]")?.hidden &&
    document.querySelector("[data-evidence-count]")?.textContent.includes("共 2 条 · 已选 1 条")`,
    "Workbench did not show the saved snapshot summary and select only the newest snapshot");
  await click("[data-result-tab='output']");
  await assertText(cdp, text => text.includes("JVM fixture · 42 threads"), "Raw output tab did not show the executed result");
  await click("[data-pane='3']");
  await click("[data-session-action='evidence']");
  await assertDOM(cdp, `document.querySelector("[data-evidence-id='snapshot-2']")?.checked === true &&
    document.querySelector("[data-evidence-id='snapshot-1']")?.checked === false &&
    !document.querySelector("[data-session-action=evidence]")?.disabled`, "Refresh reset the evidence selection");
  await run(`(() => {
    const create = URL.createObjectURL;
    URL.createObjectURL = blob => { void blob.text().then(text => { window.arthasEvidenceExport = JSON.parse(text); }); return create.call(URL, blob); };
    document.querySelector("[data-session-action='export']").click();
    URL.createObjectURL = create;
  })()`);
  await assertDOM(cdp, `(() => {
    const evidence = window.arthasEvidenceExport;
    return evidence?.length === 1 && evidence[0].id === "snapshot-2" && !("output" in evidence[0]);
  })()`, "Evidence export included an unselected snapshot or raw output");
  await click("[data-session-action='investigate']");
  await assertText(cdp, text => text.includes("所选快照包含 42 个线程"), "Investigation did not submit only the selected snapshot");
  await click("[data-pane='2']");
  await assertDOM(cdp, 'document.querySelector("[data-heap-open]")?.disabled === false', "Authorized heap snapshot button did not become available");
  await click("[data-heap-open]");
  await assertText(cdp, text => text.includes("heapdump --live /tmp/dump.hprof"), "Heap command preview lost the default path");
  await run(`(() => {
    const form = document.querySelector("[data-heap-form]");
    form.elements.path.value = "/tmp/browser.hprof";
    form.elements.path.dispatchEvent(new Event("input", { bubbles: true }));
    form.elements.confirmed.checked = true;
    form.requestSubmit();
  })()`);
  await assertDOM(cdp, 'document.querySelector("[data-heap-files] a[download]")?.download === "browser.hprof"', "Ready heap did not expose its download link");
  await click("[data-pane='0']");
  await assertDOM(cdp, 'document.querySelector("[data-java-console]")?.hidden === false && !document.querySelector("#jc-run").disabled', "Console did not open with an empty policy");
  await run(`(() => {
    const form = document.querySelector("[data-console-form]");
    form.elements.command.value = "memory";
    form.requestSubmit();
  })()`);
  await assertText(cdp, text => text.includes("Arthas memory fixture"), "Arthas console did not show output");
  await click("#jc-edit");
  await click("#jc-all");
  await assertDOM(cdp, '!document.querySelector("#jc-run").disabled && document.querySelector("#jc-preview").textContent.includes("全部禁止")', "Draft affected execution");
  await run('document.querySelector("#jc-note").value = "浏览器回归"');
  await click("#jc-save");
  await click("#jc-commit");
  await assertDOM(cdp, 'document.querySelector("#jc-run").disabled && document.querySelector("#jc-summary").textContent.includes("全部禁止")', "ALL did not block memory");
  await click("#jc-edit");
  await run(`(() => {
    const input = document.querySelector("#jc-white");
    input.value = "memory,thread";
    input.dispatchEvent(new Event("input"));
  })()`);
  await run('document.querySelector("#jc-note").value = "浏览器回归"');
  await click("#jc-save");
  await click("#jc-commit");
  await assertDOM(cdp, '!document.querySelector("#jc-run").disabled && document.querySelector("#jc-decision").textContent.includes("白名单")', "Whitelist did not override ALL");
  await click("#jc-historyTab");
  await click("#jc-out button");
  await click("#jc-edit");
  await click("#jc-reset");
  await run('document.querySelector("#jc-note").value = "浏览器回归"');
  await click("#jc-save");
  await click("#jc-commit");
  await assertDOM(cdp, 'document.querySelector("#jc-summary").textContent.includes("全部放行")', "Default policy did not reset");
  await click("[data-pane='2']");
  await click("[data-heap-policy]");
  await assertDOM(cdp, 'document.querySelector("[data-heap-path-editor] [name=path]")?.value === "/tmp/dump.hprof"', "Policy did not open scoped heap path tab");
  await run(`(() => {
    const form = document.querySelector("[data-heap-path-editor] form");
    form.elements.path.value = "/tmp/browser-default.hprof";
    form.requestSubmit();
  })()`);
  await assertText(cdp, text => text.includes("默认路径已保存"), "Scoped heap path update was not confirmed");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await assertPage(cdp, `${base}/${path}/rules`, text => text.includes("识别规则"), "Rules workspace unavailable");
  await assertDOM(cdp, `(() => {
    const cluster = document.querySelector("[data-rule-scope] select[name=cluster]");
    return !cluster?.disabled && Boolean([...cluster.options].find(option => option.value === "test-k8s" && option.text.includes("测试实例")));
  })()`, "Rules cluster dropdown did not show configured Kubernetes clusters without typing");
  await run(`(() => {
    const form = document.querySelector("[data-rule-scope]");
    form.elements.scope.value = "namespace";
    form.elements.cluster.value = "local";
    form.elements.cluster.dispatchEvent(new Event("change"));
  })()`);
  await assertDOM(cdp, 'Boolean(document.querySelector("#java-rule-namespaces option[value=default]"))', "Rules did not automatically load namespaces for the selected cluster");
  await run(`(() => {
    const form = document.querySelector("[data-rule-scope]");
    form.elements.namespace.value = "default";
    form.elements.cluster.value = "test-k8s";
    form.elements.cluster.dispatchEvent(new Event("change"));
  })()`);
  await assertDOM(cdp, `document.querySelector("[data-rule-scope] [name=namespace]")?.value === "" &&
    Boolean(document.querySelector("#java-rule-namespaces option[value=sandbox]")) &&
    !document.querySelector("#java-rule-namespaces option[value=default]")`, "Switching clusters leaked the previous namespace or suggestions");
  await run(`(() => {
    const form = document.querySelector("[data-rule-scope]");
    form.elements.namespace.value = "sandbox";
    form.requestSubmit();
  })()`);
  await assertText(cdp, text => text.includes("test-k8s / sandbox"), "Rules did not load the explicitly selected scope");
  await run(`location.hash = "${path}/rules?cluster=local&namespace=default"`);
  await assertText(cdp, (text) => text.includes("local / default") && text.includes("Java 镜像特征") && text.includes("发布规则"), "Discovery rules did not restore the linked scope");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 820, deviceScaleFactor: 1, mobile: true });
  await assertDOM(cdp, `document.documentElement.scrollWidth <= innerWidth &&
    document.querySelector(".java-rules-table")?.scrollWidth > document.querySelector(".java-rules-table")?.clientWidth`,
    "Discovery rules overflowed the page instead of scrolling within the table");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1360, height: 1000, deviceScaleFactor: 1, mobile: false });
  await run('document.querySelector("[data-rule-rows]").scrollIntoView({block:"center",behavior:"instant"})');
  const geometry = (await run(`(() => {
    const a = document.querySelector('[data-rule-index="1"] td:nth-child(2)').getBoundingClientRect();
    const b = document.querySelector('[data-rule-index="0"]').getBoundingClientRect();
    return {x: Math.round(a.x+20),y: Math.round(a.y+a.height/2),target: Math.round(b.y+2)};
  })()`)).result.value;
  await assertDOM(cdp,`document.elementFromPoint(${geometry.x},${geometry.y})?.closest("tr")?.dataset.ruleIndex === "1"`,"Source rule row is not reachable");
  await cdp.send("Input.dispatchMouseEvent",{type:"mousePressed",button:"left",buttons:1,x:geometry.x,y:geometry.y,clickCount:1});
  await cdp.send("Input.dispatchMouseEvent",{type:"mouseMoved",button:"left",buttons:1,x:geometry.x,y:geometry.target});
  await assertDOM(cdp,'document.querySelector("[data-rule-rows] tr").innerText.includes("Java 镜像特征")',"Row did not move during drag");
  await cdp.send("Input.dispatchMouseEvent",{type:"mouseReleased",button:"left",buttons:0,x:geometry.x,y:geometry.target,clickCount:1});
  await click('[data-rule-tab="containers"]');
  await assertDOM(cdp,'document.querySelector("[data-rule-containers]").getBoundingClientRect().height > 0',"Business container tab did not open");
  await click('[data-rule-action="preview-open"]');
  await click('[data-rule-action="preview"]');
  await assertText(cdp,(text)=>text.includes("已比较 1 个 Pod"),"Live draft preview failed");
  await click('[data-rule-action="publish"]');
  await click('[data-rule-dialog] button[type="submit"]');
  await assertText(cdp,(text)=>text.includes("规则已发布"),"Rule publication failed");
  await click('a[href*="/instances?cluster=local&namespace=default"]');
  await assertText(cdp,(text)=>text.includes("规则 v1"),"Instance discovery did not report the published version");
  await run(`(() => {
    const form = document.querySelector("[data-java-runtime-filter]");
    form.elements.podLabel.value = "language_type=java";
    form.requestSubmit();
  })()`);
  await assertDOM(cdp,'location.hash.includes("podLabel=language_type%3Djava")',"Label filter was not preserved in the runtime URL");
  await assertDOM(cdp,'document.querySelector("[data-java-runtime-next]")?.href.includes("podLabel=language_type%3Djava")',"Label filter was lost on the next page");
  await click(`a[href="${path}/overview"]`);
  const restoredOverview = 'document.querySelector(".java-overview-content") !== null && document.querySelector("[name=namespace]")?.value === "default" && document.querySelector("[name=podLabel], [data-java-instance]") === null';
  await assertDOM(cdp, restoredOverview, "Overview did not restore only the selected scope");
  await cdp.send("Page.reload");
  await assertDOM(cdp, restoredOverview, "Reload lost the selected overview scope");
  await click(`a[href="${path}/instances"]`);
  await assertDOM(cdp, 'document.querySelector("[name=podLabel]")?.value === "language_type=java" && document.querySelector("[data-java-runtime-next]") !== null', "Overview erased the last successful instance query");
  await assertPage(cdp, `${base}/${path}/overview?cluster=local&namespace=offline`,
    text => text.includes("Kubernetes API 或授权服务暂不可用") && text.includes("全部任务") && !text.includes("orders-java"),
    "Failed discovery displayed a different namespace snapshot or hid tasks");
  await fetch(`${base}/test/java-runtime?mode=blocked`);
  await assertPage(cdp, `${base}/${path}/instances?cluster=local&namespace=default`,
    text => text.includes("orders-java") && !text.includes("诊断审批"), "JVM instance still exposes approval");
  await assertDOM(cdp, `(() => {
    const names = [...document.querySelector("#java-namespaces").options].map(option => option.value);
    return names.includes("default") && !names.includes("kube-system");
  })()`, "Unassigned namespace appeared in the JVM list");
  await assertDOM(cdp, 'document.querySelector("[data-java-start]") === null', "Runtime safety gate did not block create");
  await assertPage(cdp, `${base}/${path}/operations?cluster=local&namespace=default`,
    text => text.includes("JVM 操作记录") && text.includes("thread 42"), "Command audit not visible");
  await click("[data-operation-id]");
  await assertText(cdp, text => text.includes("PID 123") && text.includes("Pod UID"), "Audit detail omitted process identity");
  await assertDOM(cdp, 'document.querySelector("[data-operation-session]")?.href.includes("/workbench?session=")', "Audit drawer did not expose the authorized session route");
  await run('document.querySelector("[data-operation-detail]").close()');
  await assertDOM(cdp, 'document.querySelectorAll("[data-operation-id]").length === 10 && document.querySelector("[data-operation-count]").textContent.includes("共 61 条")', "JVM operation paging must default to 10 rows");
  await click("[data-operation-next]");
  await assertDOM(cdp, 'location.hash.includes("page=2") && document.querySelector("[data-operation-pagination]").textContent.includes("第 2 / 7 页")', "Operation next page did not persist scope and page");
  await click("[data-operation-previous]");
  await assertText(cdp, text => text.includes("显示第 1–10 条") && text.includes("thread 42"), "Operation previous page lost newest records");
  await run(`(() => {
    const select = document.querySelector("[data-operation-limit]");
    select.value = "custom"; select.dispatchEvent(new Event("change", { bubbles: true }));
    const form = document.querySelector("#operation-page-size");
    form.querySelector("input").value = "13"; form.requestSubmit();
  })()`);
  await assertDOM(cdp, 'document.querySelectorAll("[data-operation-id]").length === 13 && location.hash.includes("limit=13")', "Operation custom size did not reach the API");
  await cdp.send("Page.reload", { ignoreCache: true });
  await assertDOM(cdp, 'document.querySelector("[data-operation-limit]")?.value === "13" && document.querySelectorAll("[data-operation-id]").length === 13', "Operation page size did not survive reload");
  await click("[data-operation-next]");
  await assertDOM(cdp, 'document.querySelector("[data-operation-pagination]").textContent.includes("第 2 / 5 页")', "Operation custom paging was incorrect");
  await run(`(() => {
    const form = document.querySelector("[data-operation-filter]");
    form.elements.result.value = "失败"; form.requestSubmit();
  })()`);
  await assertDOM(cdp, 'document.querySelector("[data-operation-count]").textContent.includes("共 30 条") && !location.hash.includes("page=2")', "Operation filter did not reset the page or count");
  await run(`(() => {
    const form = document.querySelector("[data-operation-filter]");
    form.elements.q.value = "nothing-matches"; form.requestSubmit();
  })()`);
  await assertDOM(cdp, 'document.querySelector("[data-operation-count]").textContent.includes("显示第 0–0 条 · 共 0 条") && document.querySelector("[data-operation-next]").disabled', "Empty operation pagination is incorrect");

  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 820, deviceScaleFactor: 1, mobile: true });
  await assertDOM(cdp, "document.documentElement.scrollWidth <= innerWidth", "JVM audit overflows on mobile");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await fetch(`${base}/test/java-runtime?mode=inventory-pagination`);
  await assertPage(cdp, `${base}/${path}/instances?cluster=local&namespace=default`,
    text => text.includes("批内 1 / 2 页") && text.includes("本批匹配 12 条"), "Instance paging did not load");
  await assertDOM(cdp, 'document.querySelectorAll("[data-java-instance]:not([hidden])").length === 10', "Instance page did not use 10 rows");
  await click("[data-instance-row-next]");
  await assertDOM(cdp, 'location.hash.includes("instancePage=2") && document.querySelectorAll("[data-java-instance]:not([hidden])").length === 2', "Instance local next page lost rows");
  const instanceDocument = (await run("performance.timeOrigin")).result.value;
  await cdp.send("Page.reload");
  await assertDOM(cdp, `performance.timeOrigin !== ${instanceDocument} && document.querySelector("[data-java-runtime-next]")?.href.includes("continue=")`, "Last local page did not survive refresh");
  await click("[data-java-runtime-next]");
  await assertDOM(cdp, 'location.hash.includes("continue=") && document.querySelectorAll("[data-java-instance]:not([hidden])").length === 2 && !!document.querySelector("[data-java-runtime-prev]")', "Kubernetes continuation did not show the next batch");
  await click("[data-java-runtime-prev]");
  await assertDOM(cdp, 'location.hash.includes("instancePage=2") && !location.hash.includes("continue=") && !!document.querySelector("[data-instance-row-previous]")', "Previous batch did not return to its last page");
  await run(`(() => {
    const size = document.querySelector("[data-instance-limit]");
    size.value = "custom"; size.dispatchEvent(new Event("change", { bubbles: true }));
    const form = document.querySelector("#instance-page-limit");
    form.querySelector("input").value = "3"; form.requestSubmit();
  })()`);
  await assertDOM(cdp, 'document.querySelectorAll("[data-java-instance]:not([hidden])").length === 3 && location.hash.includes("instanceSize=3") && !location.hash.includes("instancePage=")', "Instance size changed the Pod batch or failed to reset the row page");
  await click("[data-instance-row-next]");
  await run(`(() => {
    const search = document.querySelector("[data-java-search]");
    search.value = "orders-11"; search.dispatchEvent(new Event("input"));
  })()`);
  await assertDOM(cdp, 'document.querySelectorAll("[data-java-instance]:not([hidden])").length === 1 && !location.hash.includes("instancePage=")', "Instance search did not reset pagination");
  await fetch(`${base}/test/java-runtime?mode=write`);
  const policyURL = `${base}/${path}/policy?cluster=local&namespace=default`;
  await assertPage(cdp, policyURL, text => text.includes("Arthas 调试镜像") && text.includes("诊断会话策略"), "Policy overview unavailable");
  await assertText(cdp, text => text.includes("当前诊断能力") && text.includes("活动会话上限"), "Policy cards do not match the prototype");
  await click('[data-policy-tab="ttl"]');
  await assertDOM(cdp, 'document.querySelector("[data-ttl-default]")?.textContent === "15 分钟"', "TTL settings did not load");
  await click("[data-ttl-global]");
  await run('document.querySelector("[data-ttl-editor] [name=minutes]").value = "18"');
  await click('[data-ttl-editor] [type=submit]');
  await assertDOM(cdp, 'document.querySelector("[data-ttl-default]")?.textContent === "18 分钟"', "Global TTL did not save");
  await click("[data-ttl-add]");
  await run(`(() => {
    const form = document.querySelector("[data-ttl-editor]");
    form.elements.level.value = "cluster";
    form.elements.level.dispatchEvent(new Event("change"));
    form.elements.cluster.value = "local";
    form.elements.minutes.value = "25";
  })()`);
  await click('[data-ttl-editor] [type=submit]');
  await assertDOM(cdp, 'document.querySelector("[data-ttl-preview-result] strong")?.textContent === "25 分钟"', "Cluster override did not win preview");
  await click("[data-ttl-remove]");
  await click('[data-ttl-editor] [type=submit]');
  await assertDOM(cdp, 'document.querySelector("[data-ttl-preview-result] strong")?.textContent === "18 分钟"', "Removing override did not restore inheritance");
  await click("[data-ttl-add]");
  await run('document.querySelector("[data-ttl-editor] [name=minutes]").value = "21"');
  await click('[data-ttl-editor] [type=submit]');
  await assertDOM(cdp, 'document.querySelector("[data-ttl-preview-result] strong")?.textContent === "21 分钟"', "Environment override did not win preview");
  await click("[data-ttl-add]");
  await run(`(() => {
    const form = document.querySelector("[data-ttl-editor]");
    form.elements.level.value = "application";
    form.elements.level.dispatchEvent(new Event("change"));
  })()`);
  await assertDOM(cdp, 'document.querySelector("[data-ttl-editor] [name=namespace]")?.value === "default"', "App editor did not load scoped namespaces");
  await run(`(() => {
    const form = document.querySelector("[data-ttl-editor]");
    form.elements.application.value = "orders-java";
    form.elements.minutes.value = "29";
  })()`);
  await click('[data-ttl-editor] [type=submit]');
  await assertText(cdp, text => text.includes("local / default / orders-java"), "App rule did not save");
  await run(`(() => {
    const form = document.querySelector("[data-ttl-preview]");
    form.elements.application.value = "orders-java";
    form.requestSubmit();
  })()`);
  await assertDOM(cdp, 'document.querySelector("[data-ttl-preview-result] strong")?.textContent === "29 分钟"', "App override did not win preview");
  await click('[data-policy-tab="overview"]');
  await click('[data-policy-edit]');
  await run(`(() => {
    const form = document.querySelector("[data-java-policy-form]");
    form.elements.enabled.checked = false;
    form.elements.defaultTTLMinutes.value = 10;
    form.elements.maxActive.value = 2;
  })()`);
  await click('[data-java-policy-confirm] button[value="save"]');
  await assertText(cdp, text => text.includes("范围策略已保存") && text.includes("会话策略已关闭新诊断"), "Saved session policy was not reflected in the capability card");
  await click('[data-policy-view="overview"] [data-java-executor-open="configure"]');
  await assertText(cdp, text => text.includes("继承集群连接身份"), "Executor form did not open");
  await assertDOM(cdp, 'document.querySelector("[data-java-custom-identity]").hidden', "Inherited executor displayed a credential field");
  await click('[data-java-executor-form] button[value="enable"]');
  await assertText(cdp, text => text.includes("已核验并保存执行器配置"), "Verified inherited executor configuration was not saved");
  await run('document.querySelector("[data-java-executor-dialog]").close()');
  await click('[data-policy-tab="changes"]');
  await assertText(cdp, text => text.includes("核验并启用") && text.includes("local:admin"), "Executor change history omitted revision details");
  const openImages = async () => {
    await assertDOM(cdp, 'Boolean(document.querySelector("[data-policy-tab=images]"))', "Image tab was not rendered");
    await click('[data-policy-tab="images"]');
    await assertDOM(cdp, `(() => {
      const panel = document.querySelector('[data-policy-view="images"]');
      const message = panel?.querySelector("[data-image-feedback]")?.textContent;
      return panel?.hidden === false && Boolean(panel.querySelector("[data-image-tabs]:not([hidden])") ||
        panel.querySelector("[data-image-content]")?.childElementCount || (message && message !== "正在查询镜像配置…"));
    })()`, "Image content did not finish loading");
  };
  const reloadPolicy = async () => {
    await run("window.previousPolicyDocument = true");
    await cdp.send("Page.reload");
    await assertDOM(cdp, '!window.previousPolicyDocument && Boolean(document.querySelector("[data-java-policy]"))', "Policy did not reload");
  };
  const dialogControl = (selector) => `[data-image-confirm][open] ${selector}`;
  const pointerClick = async (selector) => {
    const { result: { value: position } } = await run(`(() => {
      const control = document.querySelector(${JSON.stringify(selector)});
      control.scrollIntoView({ block: "center" });
      const rect = control.getBoundingClientRect();
      return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
    })()`);
    for (const type of ["mousePressed", "mouseReleased"]) {
      await cdp.send("Input.dispatchMouseEvent", { type, ...position, button: "left", clickCount: 1 });
    }
  };
  const fillDialogField = async (name, text) => {
    const selector = `[name="${name}"]`;
    await pointerClick(dialogControl(selector));
    await cdp.send("Input.insertText", { text });
    await assertDOM(cdp, `document.querySelector(${JSON.stringify(dialogControl(selector))})?.value === ${JSON.stringify(text)}`,
      `Could not fill Arthas image field ${name}`);
  };
  const pressKey = async (key, keyCode) => {
    for (const type of ["keyDown", "keyUp"]) {
      await cdp.send("Input.dispatchKeyEvent", { type, key, code: key, windowsVirtualKeyCode: keyCode });
    }
  };
  const fillRegistration = async (image, version, name, note) => {
    await fillDialogField("image", image);
    await fillDialogField("name", name);
    await fillDialogField("arthasVersion", version);
    await fillDialogField("jdk", "21");
    await pressKey("Tab", 9);
    await pressKey("ArrowDown", 40);
    await assertDOM(cdp, 'document.activeElement.matches("[data-image-dialog-form] [name=architectures]") && document.activeElement.value === "arm64"',
      "Could not select the Arthas image architecture");
    await fillDialogField("note", note);
    await pointerClick(dialogControl('button[type="submit"]'));
  };
  const registerImage = async (image, version) => {
    await pointerClick('[data-image-action="register"]');
    await fillRegistration(image, version, "Arthas 标准镜像", "登记验证");
  };
  await fetch(`${base}/test/java-runtime?mode=image-registrar`);
  await reloadPolicy();
  await openImages();
  await click('[data-image-tab="catalog"]');
  await assertText(cdp, text => text.includes("登记镜像"), "Registrar has no registration control");
  await click('[data-image-tab="publish"]');
  await assertDOM(cdp, 'document.querySelector("[data-image-form]") === null', "Registrar received publishing controls");
  await click('[data-image-tab="catalog"]');
  await registerImage("registry.example/arthas:latest", "4.3.4");
  await assertText(cdp, text => text.includes("请粘贴 Harbor 制品中的完整摘要引用"), "Tag-only image was not rejected");
  await assertDOM(cdp, 'document.querySelector("[data-image-dialog-form] [name=image]")?.value === "registry.example/arthas:latest"',
    "Failed registration lost the entered image");
  await pointerClick(dialogControl("[data-image-cancel]"));
  await assertDOM(cdp, '!document.querySelector("[data-image-confirm]").open && document.activeElement.matches("[data-image-action=register]")',
    "Cancel did not close the registration dialog and return focus");
  await pointerClick('[data-image-action="register"]');
  await assertDOM(cdp, 'document.querySelector("[data-image-confirm][open] [name=image]")?.value === ""',
    "Reopening after cancel retained the abandoned draft");
  await pressKey("Escape", 27);
  await assertDOM(cdp, '!document.querySelector("[data-image-confirm]").open', "Escape did not close image registration");
  const imageA = `registry.example/arthas@sha256:${"b".repeat(64)}`;
  const imageB = `registry.example/arthas@sha256:${"c".repeat(64)}`;
  await registerImage(`docker pull ${imageA}`, "4.3.4");
  await assertText(cdp, text => ["镜像已登记", "sha256:bbbbbbbbbbbb", "arm64", "登记验证"].every(value => text.includes(value)),
    "Registered digest and metadata were not shown");
  await registerImage(imageB, "4.3.5");
  await assertText(cdp, text => text.includes("镜像已登记") && text.includes("sha256:cccccccccccc"), "Second digest not shown");
  await fetch(`${base}/test/java-runtime?mode=image-publisher`);
  await reloadPolicy();
  await openImages();
  await click("[data-image-open-publish]");
  await assertDOM(cdp, 'document.querySelector("[data-image-form]") !== null && document.querySelector("[data-image-action=register-publish]") === null', "Publisher received combined registration controls");
  await click('[data-image-tab="catalog"]');
  await assertText(cdp, text => text.includes("sha256:cccccccccccc") && !text.includes("登记镜像"), "Publisher cannot read the catalog without registration controls");
  const publishImage = async (image, note) => {
    await click('[data-image-tab="publish"]');
    await run(`(() => {
      const form = document.querySelector("[data-image-form]");
      form.elements.image.value = ${JSON.stringify(image)};
      form.elements.note.value = ${JSON.stringify(note)};
      form.requestSubmit();
    })()`);
  };
  await publishImage(imageA, "OPS-1 首次发布");
  await assertText(cdp, text => text.includes("镜像配置已发布") && text.includes("命名空间覆盖") && text.includes("4.3.4 / 21"), "Immediate publish not reflected in effective settings");
  await publishImage(imageB, "OPS-2 升级");
  await assertDOM(cdp, `document.querySelector("[data-image-effective]").textContent.includes(${JSON.stringify(imageB)})`, "Second version did not become effective");
  await click('[data-image-action="rollback"][data-image-id="1"]');
  await run(`(() => {
    const form = document.querySelector("[data-image-dialog-form]");
    form.elements.note.value = "OPS-3 回滚验证";
    form.requestSubmit();
  })()`);
  await assertText(cdp, text => text.includes("回滚已生效") && text.includes("回滚到 v1") && text.includes("OPS-3 回滚验证"), "Rollback did not append an effective history row");
  await assertDOM(cdp, `document.querySelector("[data-image-effective]").textContent.includes(${JSON.stringify(imageA)})`, "Rollback did not restore effective image");
  await fetch(`${base}/test/java-runtime?mode=write`);
  await reloadPolicy();
  await openImages();
  await click("[data-image-open-publish]");
  await pointerClick('[data-image-action="register-publish"]');
  const combinedImage = `registry.example/arthas@sha256:${"d".repeat(64)}`;
  await fillRegistration(combinedImage, "4.3.4", "标准制品", "OPS-4 一次发布");
  await assertText(cdp, text => text.includes("登记与发布已完成") && text.includes("OPS-4 一次发布") && text.includes("sha256:dddddddddddd"), "Combined publication did not activate the release");
  await assertDOM(cdp, 'document.querySelector(".java-image-current [data-image-action=delete]") === null',
    "Effective revision exposed delete");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 820, deviceScaleFactor: 1, mobile: true });
  await assertDOM(cdp, "document.documentElement.scrollWidth <= innerWidth", "Image history overflowed on mobile");
  await cdp.send("Emulation.clearDeviceMetricsOverride");
  await pointerClick("[data-image-history-search]");
  await cdp.send("Input.insertText", { text: "OPS-2" });
  await assertDOM(cdp, 'document.querySelectorAll("[data-image-history-results] tbody tr").length === 1',
    "Image history search did not isolate the matching version");
  await pointerClick('.java-image-history-table [data-image-more] summary');
  await pointerClick('.java-image-history-table [data-image-action="delete"][data-image-id="2"]');
  await assertDOM(cdp, 'document.querySelector("[data-image-confirm][open]").textContent.includes("退出可回滚列表")',
    "Delete confirmation omitted its impact");
  await pointerClick(dialogControl("[data-image-cancel]"));
  await assertDOM(cdp, `!document.querySelector("[data-image-confirm]").open && Boolean(document.querySelector('[data-image-action=rollback][data-image-id="2"]'))`,
    "Cancelling deletion removed the rollback target");
  await pointerClick('.java-image-history-table [data-image-more] summary');
  await pointerClick('.java-image-history-table [data-image-action="delete"][data-image-id="2"]');
  await pointerClick(dialogControl('button[type="submit"]'));
  await assertText(cdp, text => text.includes("已删除 v2"), "Deletion did not finish");
  await assertDOM(cdp, `!document.querySelector('[data-image-action=rollback][data-image-id="2"]') && document.querySelector("[data-image-effective]").textContent.includes("sha256:dddddddddddd")`,
    "Deleted revision remained a rollback target or changed the effective image");
  await pointerClick('[data-image-history-view="deleted"]');
  await pointerClick('.java-image-version-link[data-image-id="2"]');
  await assertText(cdp, text => text.includes("删除时间") && text.includes("操作时间") && text.includes("OPS-2"),
    "Deleted history lost the original change or deletion audit");
  await pointerClick(dialogControl("[data-image-cancel]"));
  await fetch(`${base}/test/java-runtime?mode=old-api`);
  await reloadPolicy();
  await openImages();
  await assertText(cdp, text => text.includes("Arthas 调试镜像") && text.includes("镜像配置接口未启用"), "Mixed deployment silently hid image settings");
  await fetch(`${base}/test/java-runtime?mode=readonly`);
  await run('sessionStorage.removeItem("kube-aiops.java-runtime.last-success")');
  await assertPage(cdp, `${base}/${path}/policy`, text => text.includes("选择授权的命名空间后查看诊断能力") && text.includes("Arthas 调试镜像"), "Read-only unscoped policy hid the image tab");
  await openImages();
  await assertText(cdp, text => text.includes("选择授权的命名空间后查看生效镜像"), "Unscoped image state lacked guidance");
  await assertPage(cdp, policyURL, text => text.includes("诊断会话策略") && text.includes("当前诊断能力 · local / default"), "Read-only scoped policy overview was unavailable");
  await openImages();
  await assertDOM(cdp, `document.querySelector("[data-image-effective]")?.textContent.includes(${JSON.stringify(combinedImage)}) &&
    !document.querySelector("[data-image-open-publish], [data-image-action='register'], [data-image-action='register-publish'], [data-image-action='rollback']")`,
    "Read-only scoped policy hid the effective digest or exposed mutation controls");
  await fetch(`${base}/test/java-runtime?mode=readonly`);
  await assertPage(cdp, `${base}/${path}/instances?cluster=local&namespace=default&limit=20`,
    (text) => text.includes("orders-java"), "Read-only user could not see authorized instances");
  await assertDOM(cdp, 'document.querySelector("[data-java-start], [data-java-session-create]") === null', "Read-only user received a create control");
  await assertPage(cdp, `${base}/${path}/overview?cluster=local&namespace=offline`,
    (text) => text.includes("Kubernetes API 或授权服务暂不可用") && text.includes("全部任务") && text.includes("查询失败"), "Discovery failure hid the runtime workspace");
  await fetch(`${base}/test/java-runtime?mode=scope-denied`);
  await assertPage(cdp, `${base}/${path}/overview?cluster=local&namespace=default`,
    text => text.includes("无权读取该命名空间"), "Revoked scope did not show access denial");
  await assertDOM(cdp, 'document.querySelector("[data-java-instance]") === null && sessionStorage.getItem("kube-aiops.java-runtime.last-success") === null',
    "Revoked scope was still shown or retained in the cache");
  await fetch(`${base}/test/java-runtime?mode=denied`);
  await cdp.send("Page.navigate", { url: `${base}/${path}/tasks` });
  await assertDOM(cdp, 'Boolean(document.querySelector("[data-testid=authorization-denied-state]")) && !document.body.innerText.includes("Arthas 工作台")', "Denied user can see Java Runtime");
}

async function assertPage(cdp, url, predicate, failureMessage) {
  await cdp.send("Page.navigate", { url });
  await assertText(cdp, predicate, failureMessage);
}

async function assertText(cdp, predicate, failureMessage) {
  let latestText = "";
  for (let attempt = 0; attempt < 80; attempt += 1) {
    const response = await cdp.send("Runtime.evaluate", {
      expression: "document.body?.innerText ?? ''",
      returnByValue: true,
    });
    latestText = response.result?.value ?? "";
    if (predicate(latestText)) return;
    await sleep(100);
  }
  throw new Error(`${failureMessage}. Final page text:\n${latestText}`);
}

async function assertDOM(cdp, expression, failureMessage) {
  for (let attempt = 0; attempt < 80; attempt += 1) {
    const response = await cdp.send("Runtime.evaluate", { expression, returnByValue: true });
    if (response.result?.value === true) return;
    await sleep(100);
  }
  throw new Error(failureMessage);
}

function sleep(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}
