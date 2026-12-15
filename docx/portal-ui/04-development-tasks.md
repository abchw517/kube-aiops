# 前端 UI · 开发任务

[设计方案](design.md) · [PRD](00-prd.md) · [页面拆解](01-pages.md) · [功能拆解](02-features.md) · [用户故事](03-user-stories.md) · [测试用例](05-unit-test-cases.md) · [交互原型](prototype.html) · [文档维护规则](../development-standard.md)

全站外框、导航、视觉和登录是本模块的维护范围。业务页面流程分别维护在对应模块中。当前以[浅蓝工作区](layout.html)为视觉基准。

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
