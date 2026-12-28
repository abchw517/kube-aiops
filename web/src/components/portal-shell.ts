import { diagnosticListPaths } from "../domain/diagnostic-routes.ts";
import { resolvePortalNavigation, type PortalNavigationState } from "../domain/portal-navigation.ts";
import { escapeHtml } from "./html.ts";
import { pageIcon, portalIcon } from "./portal-icons.ts";

interface PortalShellState extends PortalNavigationState {
  showLogout: boolean;
  apiDocsRead?: boolean;
  contentOwnsHeading?: boolean;
}

type Navigation = ReturnType<typeof resolvePortalNavigation>;

function renderGroups({ groups, allGroups }: Navigation) {
  return allGroups.map(group => {
    const here = groups.includes(group);
    return `<details class="portal-group${here ? " current-module" : ""}" ${here ? "open" : ""}>
      <summary><span class="group-module">${escapeHtml(group.moduleLabel)} / </span>${escapeHtml(group.label)}</summary>
      ${group.links.map(link => `<a href="${escapeHtml(link.href)}" title="${escapeHtml(link.label)}"${link.active ? ' aria-current="page"' : ""}>${pageIcon(link.href)}<span>${escapeHtml(link.label)}</span></a>`).join("")}
    </details>`;
  }).join("");
}

function tools() {
  return `<button type="button" data-portal-search title="搜索功能 (Ctrl + K)" aria-label="搜索功能" aria-haspopup="dialog">${portalIcon("search")}</button>
    <button type="button" data-portal-layout title="切换独立或嵌入布局" aria-label="嵌入布局" aria-pressed="false">${portalIcon("mode")}<span>嵌入布局</span></button>`;
}

/** 侧栏、搜索和模块导航共用当前身份可见的页面目录。 */
export function renderPortalShell(content: string, state: PortalShellState): string {
  const navigation = resolvePortalNavigation(state);
  const { module, title, moduleLabel, allGroups, modules } = navigation;
  const isRestricted = state.signedOut || state.mustChangePassword;
  const showSidebar = allGroups.length > 0;
  return `<div class="portal-console">
    <a class="skip-link" href="#portal-content" data-action="skip-content">跳到主要内容</a>
    <header class="topbar">
      <div class="topbar-inner">
      <a class="brand" href="${diagnosticListPaths.overview}" aria-label="kube-aiops 诊断首页">
        <span class="brand-mark" aria-hidden="true">${portalIcon("cube")}</span><span class="brand-name" translate="no">kube-aiops</span>
      </a>
      ${isRestricted ? "" : `<nav class="workspace-nav" aria-label="模块导航">${modules.map(({ href, label, active }) =>
        `<a href="${escapeHtml(href)}"${active ? ' aria-current="location"' : ""}>${escapeHtml(label)}</a>`).join("")}</nav>`}
      <div class="portal-actions">
        ${state.apiDocsRead && !isRestricted ? `<a class="portal-docs" href="/apidox" target="_blank" rel="noopener" aria-label="API 接口文档" title="在新窗口打开 API 接口文档">${portalIcon("book")}<span>API 文档</span></a>` : ""}
        ${showSidebar ? tools() : ""}
        ${state.canChangePassword && !state.identityAdmin && !isRestricted && module !== "admin" ?
          '<a class="button secondary" href="#/admin/password">修改密码</a>' : ""}
        ${state.showLogout && !state.signedOut ? '<button class="button secondary" type="button" data-action="logout">退出登录</button>' : ""}
      </div>
      ${showSidebar ? `<button class="portal-menu-toggle" type="button" data-action="toggle-portal-menu"
        aria-expanded="false" aria-controls="portal-sidebar">栏目</button>` : ""}
      </div>
    </header>
    <div class="portal-layout${showSidebar ? "" : " portal-layout-single"}${state.signedOut ? " portal-signed-out" : ""}">
      ${showSidebar ? `<nav class="portal-sidebar" id="portal-sidebar" aria-label="模块栏目">
        <div class="portal-sidehead"><h2>${escapeHtml(moduleLabel)}</h2>
        <button type="button" data-sidebar-fold aria-label="折叠侧栏" aria-expanded="true">${portalIcon("fold")}</button></div>
        ${module === "diagnostics" && !isRestricted && state.incidentsAvailable && state.resourceAccess.datasources ?
          `<a class="wf-entry" href="#/diagnostics?source=zabbix&amp;workflow=1">${pageIcon("#/diagnostics/rca")}<span>迭代路线</span><small>P0 → P2</small></a>` : ""}
        ${renderGroups(navigation)}
      </nav>` : ""}
      <main class="page-shell" id="portal-content" tabindex="-1">
        ${state.signedOut ? "" : `<header class="page-intro">
          ${state.contentOwnsHeading ? "" : `<h1>${escapeHtml(title)}</h1>`}
          ${!state.mustChangePassword ? `<nav aria-label="面包屑">${escapeHtml(moduleLabel)} <span aria-hidden="true">›</span> <span aria-current="page">${escapeHtml(title)}</span></nav>` : ""}
          ${state.demoMode ? '<p class="demo-notice">演示数据</p>' : ""}
        </header>`}
        ${content}
      </main>
    </div>
    ${showSidebar ? `<dialog class="portal-search" aria-label="搜索功能">
      <form method="dialog"><label>${portalIcon("search")}<input type="search" aria-label="搜索菜单" placeholder="搜索页面或模块名称" autocomplete="off"></label>
      <button aria-label="关闭搜索" type="submit">${portalIcon("close")}</button></form>
      <nav aria-label="功能搜索结果"></nav><p hidden>没有匹配的功能</p>
    </dialog>` : ""}
  </div>`;
}

export function openPortalSearch(root: HTMLElement) {
  const dialog = root.querySelector<HTMLDialogElement>(".portal-search");
  if (!dialog || dialog.open) return false;
  const list = dialog.querySelector("nav");
  const field = dialog.querySelector("input");
  const empty = dialog.querySelector("p");
  if (!list || !field || !empty) return false;
  const pages = [...root.querySelectorAll<HTMLAnchorElement>(".portal-group a")];
  const update = () => {
    const term = field.value.trim().toLowerCase();
    list.replaceChildren();
    for (const page of pages) {
      const group = page.closest("details")?.querySelector("summary")?.textContent ?? "";
      if (!(group + page.textContent).toLowerCase().includes(term)) continue;
      const result = page.cloneNode(true) as HTMLAnchorElement;
      const section = document.createElement("small");
      section.textContent = group;
      result.append(section);
      list.append(result);
    }
    empty.hidden = list.childElementCount !== 0;
    list.scrollTop = 0;
  };
  field.value = "";
  field.oninput = update;
  field.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing) {
      event.preventDefault();
      list.querySelector("a")?.click();
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      list.querySelector("a")?.focus();
    }
  };
  list.onclick = event => {
    if (event.target instanceof Element && event.target.closest("a")) dialog.close();
  };
  dialog.onclose = () => list.replaceChildren();
  update();
  dialog.showModal();
  field.focus();
  return true;
}

// 布局切换只改外框，不销毁正文中的输入、会话和抽屉。
export function bindPortalShell(root: HTMLElement) {
  const shell = root.querySelector<HTMLElement>(".portal-console");
  const layout = shell?.querySelector<HTMLButtonElement>("[data-portal-layout]");
  const fold = shell?.querySelector<HTMLButtonElement>("[data-sidebar-fold]");
  if (!shell || !layout || !fold) return;
  const setFold = (compact: boolean) => {
    root.toggleAttribute("data-compact-navigation", compact);
    shell.classList.toggle("sidebar-compact", compact);
    fold.setAttribute("aria-expanded", String(!compact));
    fold.title = compact ? "展开侧栏" : "折叠侧栏";
    fold.setAttribute("aria-label", fold.title);
    if (compact) {
      for (const group of shell.querySelectorAll<HTMLDetailsElement>(".current-module")) group.open = true;
    }
  };
  const setLayout = (embedded: boolean) => {
    shell.classList.toggle("portal-embedded", embedded);
    layout.setAttribute("aria-pressed", String(embedded));
    const text = layout.querySelector("span");
    if (text) text.textContent = embedded ? "独立运行" : "嵌入布局";
    layout.title = embedded ? "切换到独立运行" : "切换到嵌入布局";
    if (embedded) setFold(false);
  };
  const url = new URL(window.location.href);
  setFold(root.hasAttribute("data-compact-navigation"));
  setLayout(url.searchParams.get("embed") === "1");
  layout.addEventListener("click", () => {
    const next = new URL(window.location.href);
    const embedded = !shell.classList.contains("portal-embedded");
    if (embedded) next.searchParams.set("embed", "1");
    else next.searchParams.delete("embed");
    history.replaceState(history.state, "", next);
    setLayout(embedded);
  });
  fold.addEventListener("click", () => setFold(!shell.classList.contains("sidebar-compact")));
  shell.querySelector("[data-portal-search]")?.addEventListener("click", () => openPortalSearch(root));
  const active = shell.querySelector<HTMLElement>(".portal-sidebar a[aria-current]");
  shell.querySelector(".portal-sidebar")?.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    const link = event.target.closest("a");
    if (link?.hash === location.hash) {
      shell.querySelector(".portal-layout")?.classList.remove("menu-open");
      shell.querySelector(".portal-menu-toggle")?.setAttribute("aria-expanded", "false");
      shell.querySelector<HTMLElement>("main")?.focus();
    }
  });
  if (active?.parentElement instanceof HTMLDetailsElement) active.parentElement.open = true;
  const sidebar = shell.querySelector<HTMLElement>(".portal-sidebar");
  if (active && sidebar && active.offsetTop + active.offsetHeight > sidebar.clientHeight) {
    sidebar.scrollTop = active.offsetTop - sidebar.clientHeight / 2;
  }
}
