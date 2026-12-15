import { readFile, writeFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
const root = fileURLToPath(new URL("../", import.meta.url));
const result = spawnSync("npx", ["--yes", "esbuild@0.25.9", "demo/pagination-preview.ts", "--bundle", "--format=iife", "--minify"], { cwd: root, encoding: "utf8", maxBuffer: 1024 * 1024 });
if (result.status !== 0) throw new Error(result.stderr);
const css = await Promise.all(["src/components/theme.css", "src/components/pagination.css"].map(path => readFile(root + path, "utf8")));
await writeFile(`${root}../docx/portal-ui/pagination.html`, `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>统一分页 · kube-aiops</title>
<style>${css.join("\n")}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--ink);font:14px/1.6 system-ui,sans-serif}main{max-width:1180px;margin:24px auto;padding:0 16px}h1{font-size:22px}h2{font-size:17px;margin:0}section{background:white;border:1px solid var(--line);border-radius:6px;padding:18px;margin:16px 0}.sample-rows{background:var(--surface-soft);padding:18px;color:var(--muted)}.intro{color:var(--muted)}button,input,select{font:inherit}input{border:1px solid var(--control-line);border-radius:4px;padding:5px}button:focus-visible,a:focus-visible,input:focus-visible,select:focus-visible{outline:3px solid var(--focus);outline-offset:2px}
</style></head><body><main><h1>统一分页子功能</h1><p class="intro">本页直接使用前端共享分页组件。可体验翻页、每页条数、自定义输入与取消。示例数据均为模拟数据。</p>
<section data-example="recent"></section><section data-example="audit"></section><section data-example="jvm-operations"></section><section data-example="tasks"></section><section data-example="jvm-instances"></section><section data-example="empty"></section><section data-example="cursor"></section>
<p class="intro">游标接口仅展示本页数量、下一页和返回首页。后端未提供总数或条数配置时不显示这些控件。</p></main><script>${result.stdout.replaceAll("</script", "<\\/script")}</script></body></html>`);
console.log("Updated docx/portal-ui/pagination.html from shared pagination component");
