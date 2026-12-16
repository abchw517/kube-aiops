import { execFileSync } from "node:child_process";
import { readFile, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

const web = fileURLToPath(new URL("../", import.meta.url));
const code = execFileSync("npx", ["--yes", "esbuild@0.25.9", "demo/permission-workspace.mjs", "--bundle", "--target=es2022", "--charset=utf8"], { cwd: web, encoding: "utf8" });
const styles = await Promise.all(["components/pagination", "components/theme", "styles", "components/portal-shell",
  "views/permissions/permission-workspace", "views/resources/catalog"].map(file => readFile(`${web}src/${file}.css`, "utf8")));
await writeFile(`${web}../docx/system-management/permission-workspace.html`, `<!doctype html>
<!-- 运行 node web/scripts/permission-preview.mjs 更新本原型。 -->
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>权限管理 · kube-aiops</title>
<style>
${styles.join("\n")}
#help { width:min(520px,95vw); padding:24px; line-height:1.7; border:0; border-radius:10px; }
#help h2 {margin:0} #help button {margin:4px 4px 0 0}
#help code {overflow-wrap:anywhere} #demo a:not([href]) {pointer-events:none}
@media(max-width:520px){.portal-actions>span {display:none}}
</style>
<body><div id="demo"></div>
<dialog id="help"><form method="dialog"><button class="button secondary" style="float:right">关闭</button></form>
<h2>权限管理演示</h2>
<p>角色和用户组为示例数据。所有修改仅在本页模拟，刷新后重置。演示范围为角色、用户组和权限目录，其他导航只展示入口。</p>
<p>可搜索「故障事件」，勾选读取权限，选择数据范围，添加到授权清单后预览。跨页操作覆盖符合筛选条件的所有页。</p>
<h3>验证菜单同步</h3><p>以下操作会打开权限目录并重载当前草稿。可搜索「数据源」核对分组和名称。</p>
<button class="button secondary" data-lab="rename">改名为采集数据源</button>
<button class="button secondary" data-lab="move">移至诊断控制台</button>
<button class="button secondary" data-lab="reset">恢复菜单</button>
<p>源码位于 <code>web/src/views/permissions/</code> 下的 <code>platform-admin.ts</code> 和 <code>permission-catalog.ts</code>。</p></dialog>
<script>${code.replaceAll(/<\/script/gi, "<\\/script")}</script></body></html>\n`);
