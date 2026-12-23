# React 前端

使用 `web/package.json` 指定的 Node.js 和 pnpm。以下源码路径相对 `web/src/`。TypeScript 别名 `@/` 指向源码根，`#/` 指向 `types/`。

## 定位文件

| 位置 | 代码归属 |
| --- | --- |
| `main.tsx`、`bootstrap.tsx`、`App.tsx` | 会话恢复、应用启动、全局上下文。运行配置从 `global-config.ts` 的 GLOBAL_CONFIG 读取 |
| `pages/management/system/<模块>/index.tsx` | 系统管理页面。页面目录和同目录子组件用短横线命名，如 `scheduled-task/run-detail-drawer.tsx` |
| `pages/management/user/`、`pages/sys/`、`pages/dashboard/` | 个人账户与资料、登录与错误页、仪表盘 |
| `routes/sections/dashboard/`、`layouts/` | 管理端路由与布局。检查当前路由模式和菜单来源 |
| `types/contracts/` | 按领域维护请求、响应类型和 Zod 校验，通用 ID、时间、分页复用 `common.ts` |
| `api/services/`、`api/apiClient.ts` | 模块请求文件用小驼峰加 Service，如 `sysConfigService.ts`。公共客户端处理授权、刷新和响应解包 |
| `auth/`、`store/`、`lib/query-client.ts` | 会话与刷新、Zustand 全局状态、TanStack Query 服务端数据缓存 |
| `ui/`、`components/`、`hooks/`、`utils/` | UI 基础组件、跨页面组件、可复用 Hook 与工具。单页专用表单和抽屉可就近放置 |
| `locales/lang/`、`theme/`、`assets/` | 中英文文案、主题与静态资源。使用翻译键时同步 zh_CN 和 en_US |

## 从接口到页面

1. 在现有契约中寻找所属领域。账户用 `account.ts`，菜单、角色和权限用 `access.ts`，部门和岗位用 `organization.ts`，字典、配置和公告用 `settings.ts`。日志、文件、调度、健康检查分别用 `log.ts`、`file.ts`、`scheduled-task.ts`、`health.ts`。纯类型用 `import type`，运行时校验导入实际 schema。契约之间使用相对路径带 `.ts` 扩展名，便于 Node 测试直接加载。
2. 参照 `api/services/departmentService.ts` 复用 apiClient。服务使用 `/department` 等相对 API 路径，前缀由客户端配置。普通成功响应已经解包，另行处理 blob 或无响应体的场景。会话问题查 `auth/session.ts` 和 `auth/refresh-core.ts`，避免重复实现刷新逻辑。
3. 页面复用 React Query 的查询和变更，成功后使相关查询失效。表单可参照部门页面的 React Hook Form 与 `utils/shared-zod-resolver.ts`，区分表单初始值、创建和部分更新。沿用相邻页面的 UI 组件和 Ant Design 表格。操作可见性结合权限和接口提供的 allowedActions，参考角色页面。实际授权由服务端执行。
4. 从 `routes/sections/dashboard/index.tsx` 确认路由模式。`web/.env.example` 将 `VITE_APP_ROUTER_MODE` 设为 backend，未配置时 `global-config.ts` 回退到 frontend。backend 模式从 `store/userStore.ts` 的用户菜单生成路由，检查返回的 path、component、auth 与 `server/internal/seed/catalog.json` 的初始定义。菜单地址和组件路径可能不同，例如 `/notice` 对应 `/pages/management/system/notice`。检查 `backend.tsx` 的路径规范化和 `utils.tsx` 的懒加载，目标页面需默认导出。frontend 模式查 `frontend.tsx` 静态表。按实际启用的模式验证。
5. 联调前确认 `VITE_APP_USE_MOCK`、API 前缀 `VITE_API_PREFIX_URL` 及 `web/vite.config.ts` 的代理目标 `VITE_API_BASE_URL`。真实接口验证用 Vite 开发服务或现有联调环境。静态预览 `make web-preview` 不代理 API。

## 按范围验证

在仓库根执行 `make web-check` 做类型检查。契约用例放在 `web/tests/*.test.mjs`，使用 `pnpm --dir web test` 运行。涉及路由加载、构建或完整交付时执行 `make web-build`。有界面改动时通过对应页面验证加载、空数据、失败、权限及提交后刷新等相关场景。按 `web/biome.json` 格式化涉及的文件，避免改写无关源码和生成的 `web/dist/`。
