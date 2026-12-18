# 第三批开发与验收

2026-12-16 · 完成 7 项任务，后端累计 17/27 项 · [任务表](../backend-implementation-plan.md#tasks) · [第二批复核](batch2.md#第三批启动前复核)

从空库初始化到管理员登录、读取授权、刷新和退出，已使用编译后的 Go API 与真实 PostgreSQL、Redis 跑通。58 条第三批路由均验证了成功请求。另有独立的 Go 数据库探针 `GET /api/ready`。

| 任务 | 路由 | 验收重点 |
| --- | ---: | --- |
| [A0 账户](A0.md) 和[授权投影](A0-accessview.md) | 0 | 注册开关锁内复核、个人资料、改密、会话撤销、授权与菜单树 |
| [A1 登录与会话](A1.md) | 8 | 两条注册路径、登录、刷新、重放撤销、退出、资料、改密 |
| [H1 首页与探针](H1.md) | 5 | 首页鉴权、依赖诊断、独立存活、发号状态 |
| [R1 角色与权限](R1.md) | 12 | 管理范围、权限定义、菜单祖先、授权替换和审计回滚 |
| [R3 部门与岗位](R3.md) | 11 | 并发防环、部门引用约束、岗位唯一性及删除关联 |
| [C1 字典和配置](C1.md) | 16 | 字典排序、跨类型移动、级联删除、保留键与注册开关 |
| [L1 日志](L1.md) | 6 | 分页、单删、180 天保留期、安全审计保护、分批清理和取消 |

主 Agent 负责 A0、H1、HTTP 装配、跨域测试与验收。两位 `gpt-6.3-astra` 子代理分别负责 A1 与 R1/R3，一位 `gpt-6.2-sol` 子代理负责 C1/L1。工具链沿用 Go 1.25.12、sqlc 1.31.1、pgx v5.13.0、Gin 1.12，新增 golang-jwt/jwt/v5 v5.3.1。使用现有表结构，无新增迁移。

## 复测记录

- 复用 `go_web_batch1_test` 的随机 schema 和 Redis 9、10 的隔离前缀。SMTP 测试仅监听本机回环地址。测试命令启动的 API 和 Worker 正常退出并释放节点，原有数据库和 Redis 保持运行。配置见 [README](../../README.md#集成测试)。
- `make sqlc`、`make check`、`make test-race`、`make build` 均通过。`make test-integration` 最终通过 26 个包、119 项顶层测试，跳过 0 项。首轮进程测试误将改密时清除 Cookie 判成异常，对照原控制器后改为验证清除属性和旧会话失效。
- `make test-contract` 比对同一套[路由装配](../../server/internal/app/http.go)，匹配 58/101，待接入 43，多出 0。第三批路由缺失会使测试失败。全量严格模式留到 X1。Compose 示例已通过 `docker compose --env-file deploy/.env.example -f deploy/compose.yaml --profile tools config -q`。
- [进程测试](../../server/internal/app/commands_test.go) 在生产模式拒绝缺少签名配置的 API，并用测试凭据启动真实进程。[HTTP 用例](../../server/internal/app/http_test.go) 从[契约表](../../server/test/contract/routes.csv)读取成功状态码，逐条核对。49 条受保护路由匿名返回 401，其中 45 条管理接口在普通用户访问时返回 403。
- 初始管理员用规范化邮箱登录，获取 54 项权限和 2 个顶层菜单。授权投影另核对共 24 个菜单。验证 Cookie 的生产属性与轮换、退出及改密撤销、首页第 101 次访问限流、健康探针独立可用、操作日志脱敏及安全审计无重复写入。

## 第四批启动前复核

2026-12-17 [专项修复及回归验收](pre-batch4.md)通过。前三批 17 项任务维持完成，第四批尚未启动。

## 兼容与后续

- 生产 API 需要两个不同的密钥，各至少 32 字节。开发环境省略时按进程随机生成，重启后对应令牌失效。完整就绪检查使用 `/api/health/readiness`，存活检查使用 `/api/health/liveness`。
- 部分更新遵循计划中只改指定字段的要求。原 shared 的部分 Zod 4 表单会对省略字段填入创建默认值。Go 保留原值，例如给停用的权限仅提交新名称后，仍保留原 `status=0`、`type=3` 和排序。需要启用或重排时显式传值。
- 第四批剩余 43 条路由分布在 A2、A3、R2、C2、F1、T1、T2。定时消费由 T3 接入。前端源码联调、全量 OpenAPI 与部署恢复演练未纳入本批验收。
