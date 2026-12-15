import { bindPagination, renderPagination, renderCursorPagination } from "../src/components/pagination.ts";

const samples = [
  { id: "recent", title: "最近诊断", total: 199, size: 5 },
  { id: "audit", title: "操作审计", total: 82, size: 10 },
  { id: "jvm-operations", title: "JVM 操作记录", total: 61, size: 10 },
  { id: "tasks", title: "诊断任务", total: 11, size: 10 },
  { id: "empty", title: "空结果", total: 0, size: 5 },
];
for (const sample of samples) {
  const host = document.querySelector<HTMLElement>(`[data-example="${sample.id}"]`);
  if (!host) continue;
  host.id = sample.id;
  let page = 1;
  let size = sample.size;
  const render = () => {
    host.innerHTML = `<h2>${sample.title}</h2><p class="sample-rows">${sample.total ? `记录 ${(page - 1) * size + 1} 至 ${Math.min(page * size, sample.total)}` : "暂无符合条件的记录"}</p>` +
      renderPagination({ label: `${sample.title}分页`, page, size, total: sample.total, previous: {}, next: {},
        limit: { value: size, custom: { id: `${sample.id}-size`, name: "limit", max: 100 } } });
  };
  bindPagination(host, () => ({ page, size }), (next, limit) => { page = next; size = limit; render(); });
  render();
}
const cursor = document.querySelector<HTMLElement>("[data-example=cursor]");
if (cursor) {
  let older = false;
  const render = () => {
    cursor.innerHTML = `<h2>游标接口</h2><p class="sample-rows">${older ? "较早记录" : "最新记录"}</p>` +
      renderCursorPagination({ label: "游标记录分页", count: older ? 2 : 20,
        first: older ? { attributes: { "data-first": true } } : undefined,
        next: older ? undefined : { attributes: { "data-older": true } } });
  };
  cursor.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    if (event.target.closest("[data-older]")) older = true;
    else if (event.target.closest("[data-first]")) older = false;
    else return;
    render();
  });
  render();
}
