import { escapeHtml as h } from "./html.ts";

export const paginationSizes = [5, 10, 15, 20, 50] as const;
type Attributes = Record<string, string | number | boolean | undefined>;
export type PageAction = { href?: string; attributes?: Attributes; disabled?: boolean; label?: string };
export interface PageSizeControl {
  value: number;
  options?: readonly number[];
  attributes?: Attributes;
  custom?: { id: string; max: number; name: string; formAttributes?: Attributes; cancelAttributes?: Attributes; errorId?: string };
}
export interface PaginationOptions {
  label: string;
  page?: number;
  pages?: number;
  total?: number;
  size?: number;
  count?: number;
  partial?: boolean;
  summary?: string;
  summaryAttributes?: Attributes;
  pageAttributes?: Attributes;
  pageLabel?: string;
  previous?: PageAction;
  next?: PageAction;
  first?: PageAction;
  limit?: PageSizeControl;
}

function attributes(values: Attributes = {}): string {
  return Object.entries(values).filter(([name, value]) => /^(data-[\w-]+|aria-[\w-]+|id)$/.test(name) && value !== undefined && value !== false)
    .map(([name, value]) => ` ${name}="${h(value === true ? "" : String(value))}"`).join("");
}

export function paginationSummary(total: number, page: number, size: number, partial = false): string {
  const start = total ? Math.min((page - 1) * size + 1, total) : 0;
  return `显示第 ${start}–${Math.min(page * size, total)} 条 · ${partial ? "已获取" : "共"} ${total} 条`;
}

export function renderPageSizeOptions(value: number, options: readonly number[] = paginationSizes, custom = true): string {
  return [...new Set([...options, value])].filter(size => Number.isSafeInteger(size) && size > 0).sort((a, b) => a - b)
    .map(size => `<option value="${size}"${size === value ? " selected" : ""}>${size} 条/页</option>`).join("") +
    (custom ? '<option value="custom">自定义…</option>' : "");
}

function action(action: PageAction | undefined, label: string, disabled: boolean): string {
  const off = disabled || !action || action.disabled;
  const text = h(action?.label ?? label);
  if (action?.href && !off) return `<a class="page-control"${attributes({ "data-page-direction": label === "上一页" ? "previous" : label === "下一页" ? "next" : undefined, ...action.attributes })} href="${h(action.href)}">${text}</a>`;
  return `<button type="button" class="page-control"${attributes({ "data-page-direction": label === "上一页" ? "previous" : label === "下一页" ? "next" : undefined, ...action?.attributes })}${off ? " disabled" : ""}>${text}</button>`;
}

/** Shared layout for numbered pages and cursor APIs. Only show totals the API supplies. */
export function renderPagination(options: PaginationOptions): string {
  const { label, previous, next, first, limit } = options;
  const page = Math.max(1, options.page ?? 1);
  const pages = options.pages ?? (options.total !== undefined && options.size ? Math.max(1, Math.ceil(options.total / options.size)) : undefined);
  const summary = options.summary ?? (options.total !== undefined && options.size
    ? paginationSummary(options.total, page, options.size, options.partial)
    : options.count !== undefined ? `本页 ${options.count} 条` : "按当前筛选浏览");
  const custom = limit?.custom;
  return `<footer class="list-pagination" data-pagination>
    <span class="page-summary"${attributes(options.summaryAttributes)} role="status">${h(summary)}</span>
    <nav class="page-navigation" aria-label="${h(label)}">
      ${first ? action(first, "返回首页", false) : ""}
      ${action(previous, "上一页", options.page !== undefined && page <= 1)}
      <span class="page-number"${attributes(options.pageAttributes)} aria-live="polite">${h(options.pageLabel ?? (options.page !== undefined ? `第 ${page}${pages !== undefined ? ` / ${pages}` : ""} 页` : "当前页"))}</span>
      ${action(next, "下一页", pages !== undefined && page >= pages)}
      ${limit ? `<select class="page-size" aria-label="每页条数"${attributes(limit.attributes)}${custom ? ` aria-controls="${h(custom.id)}"` : ""}>${renderPageSizeOptions(limit.value, limit.options, Boolean(custom))}</select>` : ""}
    </nav>
    ${custom ? `<form class="page-size-editor" id="${h(custom.id)}"${attributes(custom.formAttributes)} hidden novalidate>
      <label>自定义每页条数<input name="${h(custom.name)}" type="number" min="1" max="${custom.max}" step="1" required aria-describedby="${h(custom.id)}-hint${custom.errorId ? ` ${h(custom.errorId)}` : ""}"></label>
      <small id="${h(custom.id)}-hint">1–${custom.max} 条</small>
      <button class="page-control page-apply" type="submit">应用</button>
      <button class="page-control" type="button"${attributes({ "data-page-cancel": true, ...custom.cancelAttributes })}>取消</button>
      ${custom.errorId ? `<p id="${h(custom.errorId)}" class="page-error" role="alert"></p>` : ""}
    </form>` : ""}
  </footer>`;
}

export function renderCursorPagination(options: Omit<PaginationOptions, "page" | "pages" | "total" | "size" | "limit">): string {
  return renderPagination(options);
}

/** Delegate events so a business can repaint the footer without rebinding controls. */
export function bindPagination(root: HTMLElement, state: () => { page: number; size: number }, change: (page: number, size: number) => void): void {
  const cancel = (form: HTMLFormElement) => {
    form.hidden = true;
    const select = form.closest("[data-pagination]")?.querySelector<HTMLSelectElement>(".page-size");
    if (select) { select.value = String(state().size); select.focus(); }
  };
  root.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    const button = event.target.closest<HTMLButtonElement>("button[data-page-direction]");
    if (button && !button.disabled) {
      change(Math.max(1, state().page + (button.dataset.pageDirection === "previous" ? -1 : 1)), state().size);
    }
    const cancelButton = event.target.closest("[data-page-cancel]");
    const form = cancelButton?.closest<HTMLFormElement>(".page-size-editor");
    if (form) cancel(form);
  });
  root.addEventListener("change", event => {
    const select = event.target;
    if (!(select instanceof HTMLSelectElement) || !select.matches(".page-size")) return;
    if (select.value !== "custom") { change(1, Number(select.value)); return; }
    const form = select.closest("[data-pagination]")?.querySelector<HTMLFormElement>(".page-size-editor");
    const input = form?.querySelector<HTMLInputElement>("input");
    if (form && input) { form.hidden = false; input.value = String(state().size); input.select(); }
  });
  root.addEventListener("submit", event => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement) || !form.matches(".page-size-editor")) return;
    event.preventDefault();
    const input = form.querySelector<HTMLInputElement>("input");
    const value = Number(input?.value);
    if (!input || !Number.isSafeInteger(value) || value < 1 || value > Number(input.max)) { input?.reportValidity(); return; }
    cancel(form);
    change(1, value);
  });
  root.addEventListener("keydown", event => {
    const form = event.target instanceof Element ? event.target.closest<HTMLFormElement>(".page-size-editor") : null;
    if (form && event.key === "Escape") { event.preventDefault(); cancel(form); }
  });
}
