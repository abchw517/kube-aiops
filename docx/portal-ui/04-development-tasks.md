# 前端 UI · 开发任务

[设计方案](design.md) · [PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

<a id="zabbix-113"></a>

## PC-T113 · 主机调查入口

复用 alert-center.ts 的引用构造和幂等请求，incident-rca.ts 根据事件范围展示主机视图。

在 portal-shell 和 unified-overview 接入路线。workflow-board 渲染阶段、分支、候选与资源范围，decision-route 处理导航和质量刷新。复核沿用既有版本校验。

[PC-D113](design.md#zabbix-113) · [PC-R113](00-prd.md#zabbix-113) · [PC-P113](01-pages.md#zabbix-113) · [PC-F113](02-features.md#zabbix-113) · [PC-US113](03-user-stories.md#zabbix-113) · [PC-UT113](05-unit-test-cases.md#zabbix-113) · [Zabbix 调查演练](../portal-ui/aiops-workspace.html#zabbix)

<a id="roadmap-112"></a>

## PC-T112 · 跨模块迭代路线

decision-route.ts 负责导航和时间线，decision-editor.ts 负责试算和版本。incident-topology.ts 展示有向一跳关系，agent-data.ts 消费授权结果。

[PC-D112](design.md#roadmap-112) · [PC-R112](00-prd.md#roadmap-112) · [PC-P112](01-pages.md#roadmap-112) · [PC-F112](02-features.md#roadmap-112) · [PC-US112](03-user-stories.md#roadmap-112) · [PC-UT112](05-unit-test-cases.md#roadmap-112) · [迭代路线演练](../portal-ui/aiops-workspace.html#rca)

<a id="six-layers-v3"></a>

**V3.1 · 调查与通知入口**　按部署说明复核配置与回退。检查空列表入口、已存在同命名空间事件时再次创建、执行账号联动、禁用账号及窄屏展示。 [接入与验证](../install-deployment.md#v31)

**V3 迭代实现 · 统一入口**　alert-center.ts 和 unified-overview.ts 共用启动逻辑，优先依赖 API 能力声明。 [配置、边界与回退](../install-deployment.md#v3-rollout)

## 五模块统一工作区 · PC-T100 · V3 规划

P0 基于 page-registry、portal-navigation 和 app 增补告警中心与任务深链接，兼容事件详情书签。维护共享场景和离线打包，增加窄屏功能导航及键盘检查。

[交互演练](../portal-ui/aiops-workspace.html#overview) · [总体设计](../diagnosis-console/design.md#six-layers-v3) · [PC-P100](01-pages.md#six-layers-v3) → [PC-F100](02-features.md#six-layers-v3) → [PC-US100](03-user-stories.md#six-layers-v3) → [PC-T100](04-development-tasks.md#six-layers-v3) → [PC-UT100](05-unit-test-cases.md#six-layers-v3)

全站外框、导航、视觉和登录是本模块的维护范围。业务页面流程分别维护在对应模块中。当前以[浅蓝工作区](layout.html)为视觉基准。

<a id="current-98"></a>

## 导航与旧书签兼容（当前版本）

通过 Portal 外框传入 `incidentsAvailable`，注册目录路径，将单事件分析深链接的活动菜单指向同一项。

对照 web/src/app.ts、views/diagnosis/archive.ts 以及 web/e2e/browser-test.mjs。检查导航、浏览器前进后退、权限切换和旧接口请求数。

[PC-P98](01-pages.md#current-98) → [PC-F98](02-features.md#current-98) → [PC-US98](03-user-stories.md#current-98) → [PC-T98](04-development-tasks.md#current-98) → [PC-UT98](05-unit-test-cases.md#current-98) · [交互原型](prototype.html)

> 下文与本节冲突的旧引擎接入、实时诊断结果和在线复核流程已退役。存量升级见[迁移清单](../install-deployment.md#存量实例切换清单)。

## 登录页

| 任务 | 改动 | 验收 |
| --- | --- | --- |
| DWL-DEV-06 | 接入双栏登录与窄屏堆叠，使用 CSS 装饰并移除画布监听 | DWL-TC-09、DWL-TC-10 |

## 全站布局与共享工作区

由 `resolvePortalNavigation` 统一产生模块和可搜索页面。`bindPortalShell` 只更新布局类和 URL，路由切换后按 URL 恢复。助手放在页首工具区。

| 任务 | 实施内容 | 代码入口 | 验收用例 |
| --- | --- | --- | --- |
| DEV-01 | 收敛全局色板、字号、圆角和阴影；建立深色导航与浅蓝选中态 | components/theme.css、styles.css、components/portal-shell.css | TC-01、TC-02 |
| DEV-02 | 登录卡片、LDAP 选择与状态提示按操作顺序重排 | components/states.ts、components/portal-shell.css | TC-03 |
| DEV-03 | 总览指标卡、独立趋势与严重度环图；用 CSSOM 应用比例 | views/diagnosis/unified-overview.ts、unified-overview.css | TC-04 至 TC-06 |
| DEV-04 | 资源列表、切换标签、配置弹窗与详情侧栏对齐；集成集群复选框和 Zabbix 关闭修复 | views/resources、views/clusters、views/diagnosis/zabbix-sources.ts | TC-07 至 TC-09 |
| DEV-05 | 知识检索和系统工作区接入公共视觉变量 | views/wiki/wiki.css、views/permissions 中的对应样式 | TC-10、TC-11 |
| DEV-06 | 执行静态检查、单元测试和浏览器回归，覆盖窄屏、CSP 与真实路由 | web/e2e/browser-test.mjs、Makefile | TC-01 至 TC-12 |

集成顺序为公共外框、工作区样式与总览、端到端回归。已有集群复选框和 Zabbix 关闭修复进入同一开发分支，用于完整验证交互。

## 共享外框实现边界

导航模型位于 `web/src/domain/portal-navigation.ts`，壳组件位于 `web/src/components/portal-shell.ts` 与 `portal-shell.css`。`web/src/app.ts` 管理路由、授权入口、移动侧栏焦点及页面切换时的渲染代次。各业务模块维护自己的请求、表单及派生状态。会话、LDAP、权限及审计的实现边界见[系统管理](../system-management/04-development-tasks.md#认证用户管理与审计)。

## AI 服务导航与诊断助手外框

**PC-T90-C**　PortalApp 按现有助手权限挂载和销毁 agent-drawer.ts，agent.css 限定助手样式。图标和欢迎插画由 agent-art.ts 内联输出。诊断控制台与前端 UI 共用一份模块化助手原型。

全站原型由 `full-portal.html` 复用 AI 服务与数据源的独立 HTML 场景。离线打包通过 `scripts/package-prototypes.py` 注入场景和桥接消息。新增真实入口时同时核对导航注册表、演示直链及打包后入口。

**PC-T90**

`web/src/domain/page-registry.ts` 与 `portal-navigation.ts` 定义菜单、栏目和路由投影。`web/src/app.ts` 挂载助手、处理加载与鉴权。助手样式在 `web/src/views/diagnosis/agent.css`，知识问答复用 `wiki-tools.ts`。保持键盘、焦点和窄屏回归。

[测试用例](05-unit-test-cases.md#ai-服务导航与诊断助手外框)

- PC-T90 补充。核对 `web/src/app.ts`、`web/src/domain/portal-navigation.ts` 和共享工作区样式的深链与窄屏。维护全站原型及模块场景的导航链接。
- 日志修复入口为 `api/internal/portal/main.go` 的 Logger 初始化及 `web/Dockerfile` 的 NGINX 时区。API、Web 镜像需分别验证。

## 统一分页子功能

已增加共享渲染、样式及事件绑定，并迁移现有分页调用。新分页接入时传递真实数据和业务回调，游标服务调用 `renderCursorPagination`。组件示例由 `node web/scripts/pagination-prototype.mjs` 从实际组件生成，重生成后核对交互。共享单元测试位于 `web/tests/pagination.test.ts`，浏览器回归覆盖操作审计与任务条数切换。

[共享组件交互原型](pagination.html)

共享组件接入示例使用稳定容器接收委托事件。业务回调负责重新查询或截取记录，更新当前状态后重新调用渲染函数。控件本身不触发接口请求。

```ts
import { renderPagination, bindPagination } from "../../components/pagination.ts";

function paintPager() {
  host.innerHTML = renderPagination({
    label: "业务记录分页", page: state.page, size: state.size, total: state.total,
    previous: {}, next: {},
    limit: { value: state.size, custom: { id: "records-limit", name: "limit", max: 100 } },
  });
}
bindPagination(host, () => state, async (page, size) => {
  // 按业务实现防重复提交、错误恢复及请求过期检查。
  await loadRecords(page, size);
  paintPager();
});
```

路由型列表可以通过 `PageAction.href` 提供已保留筛选条件的地址，组件统一转义。仅游标接口使用 `renderCursorPagination`。审计等已具备异步控制器的业务复用组件渲染函数，其请求状态、URL 及聚焦行为继续由业务控制器管理。


## V3.2 原型一致性修复（2026-12-18）

同步 page-registry、portal-navigation、app 路由与 aiops-workspace.html。真实配置状态、操作结果由 API 返回。

维护 deliveryParams 与 deliveryReturn 的字段白名单。用浏览器验证路由回跳和表单失效状态。

## API 接口文档

Portal 外框读取 `apiDocsRead` 决定入口可见性。服务端独立校验所有页面、静态资源、目录和契约。使用浏览器验证登录回跳与授权后的文档检索。

- 配置：API_DOCS_ENABLED 默认 true、严格布尔解析、显式 Deployment env。
- 服务端：嵌入契约、页面、样式和脚本，集中启停、限制方法及缓存，保留业务处理链。
- Gateway：增加 /apidox 前缀路由；指标和健康检查仍不进入外部入口。
- 页面：契约与权限目录去重检索、参数详情、示例及下载；生成同源离线交互原型。
- 发布：更新客户端契约指纹、部署手册、测试及 CI 冒烟。修改契约或页面后执行 `python3 scripts/generate-apidox-prototype.py`（需要 PyYAML）。
