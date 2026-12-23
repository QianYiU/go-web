---
name: go-web-dev
description: 在 go-web 仓库新增、修改、重构或审查 Go/Gin 服务端模块、React 管理页面及前后端接口时使用。按本项目目录与文件命名约定定位代码，核对菜单权限、Zod 契约、SQL 和测试。适用于单端开发和跨端联调。
---

# go-web 前后端开发

以下项目路径从包含 `Makefile`、`server/`、`web/` 的仓库根目录算起。先看相邻模块和当前实现，按任务范围选读指南。

- 修改 Go 模块、SQL、路由或测试时读 [服务端指南](references/server.md)。
- 修改 React 页面、菜单、请求服务或 Zod 契约时读 [前端指南](references/web.md)。
- 接口联调或跨端重构时读两份指南。只改一端时，核对另一端依赖的契约，保留任务范围外的行为。

## 从需求定位实现

1. 涉及后端的新功能先查 `docs/backend-implementation-plan.md` 中的任务表、目录归属和验收场景。涉及接口时，在 `server/test/contract/routes.csv` 按方法和路径定位目标，再检查 `server/internal/app/http.go` 与模块路由。清单和前端代码可能领先于已注册的 Go 接口。
2. 对照权限码、请求字段、状态码、响应结构和错误行为。Snowflake ID 在 JSON 中使用十进制字符串，前端保留字符串精度。区分字段缺省、空字符串、零值和 null，尤其注意部分更新与树形父节点。
3. 目录整理时保持包名、导出接口、路由、鉴权和事务语义。搜索旧路径在测试、生成配置、Makefile 和文档中的引用。仅在调整目标契约时修改目标清单。
4. 按改动范围运行指南中的检查。验收时分清实际通过、失败和因环境跳过的项目。涉及任务进度或约定变化时同步实施计划和相关说明。

## 跨端示例

部门管理页面在 `web/src/pages/management/system/department/index.tsx`，通过 `web/src/api/services/departmentService.ts` 调用接口，类型和校验来自 `#/contracts/organization`。后端对应 `server/internal/modules/organization/department/` 和 `server/db/queries/department.sql`。同一个 `dept:view` 权限下，`GET /api/department` 返回树，`GET /api/department/list` 返回平铺列表。排查显示问题时先确认页面调用的是 `tree()` 还是 `list()`。
