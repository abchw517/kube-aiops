import assert from "node:assert/strict";
import test from "node:test";
import { paginationSummary, renderPagination, renderCursorPagination, renderPageSizeOptions } from "../src/components/pagination.ts";

test("pagination summaries describe empty, last and partial pages accurately", () => {
  assert.equal(paginationSummary(0, 1, 10), "显示第 0–0 条 · 共 0 条");
  assert.equal(paginationSummary(82, 9, 10), "显示第 81–82 条 · 共 82 条");
  assert.equal(paginationSummary(199, 1, 5, true), "显示第 1–5 条 · 已获取 199 条");
});
test("numbered paging disables boundaries and retains custom sizes", () => {
  const output = renderPagination({ label: "记录分页", page: 2, total: 13, size: 7,
    previous: { attributes: { "data-prev": true } }, next: { attributes: { "data-next": true } },
    limit: { value: 7, custom: { id: "limit", name: "size", max: 100 } } });
  assert.match(output, /第 2 \/ 2 页/);
  assert.match(output, /data-next="" disabled/);
  assert.match(output, /data-prev="">上一页/);
  assert.match(output, /value="7" selected>7 条\/页/);
  assert.match(output, /aria-controls="limit"/);
  assert.match(output, /max="100"/);
  assert.equal((renderPageSizeOptions(10).match(/value="10"/g) ?? []).length, 1);
});
test("cursor paging provides no invented totals or editable sizes", () => {
  const output = renderCursorPagination({ label: "结果分页", count: 3,
    first: { href: "#/findings?q=a&b=c" }, next: { href: "#/findings?continue=%3Ccursor%3E" } });
  assert.match(output, /本页 3 条/);
  assert.match(output, /q=a&amp;b=c/);
  assert.match(output, /当前页/);
  assert.doesNotMatch(output, /共 \d|第 \d|<select/);
  assert.match(output, /disabled>上一页/);
});
test("pagination treats labels, selectors and attributes as escaped data", () => {
  const output = renderPagination({ label: '<img src="x">', summary: "<unsafe>",
    next: { attributes: { "data-cursor": '"><script>', onclick: "bad()" } } });
  assert.doesNotMatch(output, /<img|<unsafe>|onclick|<script>/);
  assert.match(output, /&lt;unsafe&gt;/);
});
