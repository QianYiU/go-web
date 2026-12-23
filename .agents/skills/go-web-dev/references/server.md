# Go 服务端

下表路径相对 `server/`。Go 模块为 `go-web/server`，API 和 Worker 共用模块，各自有入口。

| 位置 | 代码归属 |
| --- | --- |
| `cmd/` | `api`、`worker`、`migrate`、`seed`、`snowflake` 入口 |
| `internal/app/`、`internal/api/` | 前者创建依赖并在 `http.go` 装配模块，后者提供路由框架和公共中间件 |
| `internal/modules/iam/` | 账户、认证、授权投影、角色、权限。用户、在线会话、菜单、密码重置按计划也归此处 |
| `internal/modules/organization/` | 部门、岗位 |
| `internal/modules/system/` | 字典、系统配置，公告按计划归 `notice/` |
| `internal/modules/` 直属 | `audit/`、`home/`、`scheduler/`，文件业务归 `files/` |
| `internal/platform/` | config、store、cache、logging、jobqueue、mail、snowflake、health，文件存储适配归 filestore |
| `internal/shared/` | httpx、adminform、security、identity、password、auditwrite |
| `internal/seed/`、`internal/testutil/` | 初始化数据和权限菜单目录、隔离测试辅助 |
| `db/migrations/`、`db/queries/`、`internal/db/` | Goose 迁移、按领域编写的查询、sqlc 生成的 Go 代码 |
| `test/contract/` | 目标路由和 HTTP 契约测试 |

表中包含计划归属。按实际需求建包，避免为未来任务创建占位目录。由 app 组合模块，api、platform、shared 不反向依赖 modules。跨业务包复用导出逻辑或消费方定义的小接口，避免循环依赖和调用对方的 HTTP 处理器。

## 模块内部

以 `internal/modules/system/dictionary/` 为完整示例。按职责选用文件，保留同一个 Go 包。

| 文件 | 职责 |
| --- | --- |
| `routes.go` | HTTP 的 Register、路径、方法和权限。简短处理器可内联。账户的业务方法 Register 与路由注册分开判断 |
| `http.go` | 绑定参数，读取当前主体，调用服务，用 httpx 或 adminform 返回结果 |
| `service.go` | Service、New、核心读写、事务和错误处理 |
| `types.go` | 共用输入、输出、JSON 标签和响应映射 |
| `validate.go` | 成组的字段与业务校验 |
| 主题文件 | 如角色授权 `access.go`、会话 `session.go`、配置保护 `policy.go`、日志清理 `retention.go`、调度 `cron.go` |
| 测试 | 单元测试跟随源码命名为 `*_test.go`，依赖外部服务的用例放在 `integration_test.go` 或 `<主题>_integration_test.go` |

- 标准管理接口可参考 `internal/modules/organization/position/routes.go` 的 `adminform.Register`。先检查列表形状、权限前缀和状态码是否适配。分页可参考 `internal/modules/audit/` 的查询和响应结构，额外动作参考角色授权的显式处理器。没有 HTTP 入口的包无需创建路由文件。
- 将模块路由的权限码与 `internal/seed/catalog.json`、`test/contract/routes.csv` 对照，在 `internal/api/routes.go` 核对鉴权流程。涉及授权范围和安全审计的写入参照 `internal/modules/iam/role/access.go`，沿用策略复核、锁顺序和事务内审计。需要普通操作日志时，检查 `internal/api/audit.go` 的 `operationFor` 是否匹配新模块、方法和路径，测试成功与失败日志。只注册路由不会自动开启审计，避免服务层重复写入。
- 修改 SQL 源文件后在仓库根执行 `make sqlc`，检查生成差异，禁止手改 `internal/db/`。事务内使用绑定当前事务的查询。仅改查询无需迁移数据库，生成代码也不会执行迁移。

## 按范围验证

从仓库根运行 Make 目标。单包测试可在 `server/` 执行 `mise exec -- go test ./internal/modules/system/dictionary -count=1`，按任务替换包路径。未使用 mise 时使用项目指定版本的 Go。

- `make check` 覆盖普通测试、go vet、sqlc vet 和 diff。改动路由时用 `make test-contract` 检查缺项和意外路由。迁移期间部分缺项只会记录在日志里，确认本次目标已实际注册并有行为测试。全部目标路由交付时再运行 `GO_WEB_CONTRACT_STRICT=1 make test-contract`。
- 全量测试按根 README 的“集成测试”配置专用 PostgreSQL 测试库和两个不同的 Redis 测试库，再执行 `make test-integration`。该目标先编译命令，再以竞态检测运行整个 Go 模块。普通测试可能跳过依赖外部服务的用例。
- 优先复用已运行的本地服务，使用测试夹具的随机 schema 和键前缀。测试期间保持服务运行，结束时仅关闭本轮启动的资源。避免重置共享库、清空 Redis 或将开发库当作测试库。
