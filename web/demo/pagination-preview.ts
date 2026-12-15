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

const inventory = document.querySelector<HTMLElement>("[data-example=jvm-instances]");
if (inventory) {
  const batchCounts = [47, 12];
  let batch = 0;
  let page = 1;
  let size = 10;
  const paint = () => {
    const total = batchCounts[batch] ?? 0;
    const pages = Math.max(1, Math.ceil(total / size));
    const end = Math.min(page * size, total);
    inventory.innerHTML = `<h2>JVM 实例</h2><p class="sample-rows">第 ${batch + 1} 批 Pod · ${total} 个候选实例</p>` +
      renderPagination({
        label: "JVM 实例分页", pageLabel: `批内 ${page} / ${pages} 页`,
        summary: `显示本批第 ${(page - 1) * size + 1}–${end} 条 · 本批匹配 ${total} 条`,
        previous: page > 1 ? {} : batch > 0 ? { attributes: { "data-demo-previous-batch": true } } : undefined,
        next: page < pages ? {} : batch < batchCounts.length - 1 ? { attributes: { "data-demo-next-batch": true } } : undefined,
        limit: { value: size, custom: { id: "demo-instance-size", name: "limit", max: 100 } },
      });
  };
  inventory.id = "jvm-instances";
  inventory.addEventListener("click", event => {
    if (!(event.target instanceof Element)) return;
    if (event.target.closest("[data-demo-next-batch]")) {
      batch++; page = 1;
    } else if (event.target.closest("[data-demo-previous-batch]")) {
      batch--; page = Math.ceil((batchCounts[batch] ?? 0) / size);
    } else return;
    event.stopImmediatePropagation();
    paint();
  });
  bindPagination(inventory, () => ({ page, size }), (next, chosenSize) => { page = next; size = chosenSize; paint(); });
  paint();
}
