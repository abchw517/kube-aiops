import { bindPagination, renderPagination } from "../../components/pagination.ts";

// Keep event listeners on existing rows and page the filtered subset.
export function pageRows(root: HTMLElement, id: string, rows: HTMLElement[]) {
  const host = root.querySelector<HTMLElement>(`[data-list-pager="${id}"]`);
  let page = 1,
    size = 5,
    matched = rows;
  const draw = () => {
    if (!host) return;
    const visible = new Set(matched.slice((page - 1) * size, page * size));
    for (const row of rows) row.hidden = !visible.has(row);
    host.innerHTML = matched.length
      ? renderPagination({
          label: "列表分页",
          page,
          size,
          total: matched.length,
          previous: {},
          next: {},
          limit: { value: size },
        })
      : "";
  };
  if (host)
    bindPagination(
      host,
      () => ({ page, size }),
      (p, n) => {
        page = p;
        size = n;
        draw();
      },
    );
  return (filtered: HTMLElement[], focus?: HTMLElement) => {
    matched = filtered;
    page = focus ? Math.max(1, Math.floor(filtered.indexOf(focus) / size) + 1) : 1;
    draw();
  };
}
