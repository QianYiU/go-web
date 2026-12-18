# 第二批开发与验收

2026-12-15 · 主 Agent 验收通过 · [任务表](../backend-implementation-plan.md#tasks)

第二批 6 项全部完成，后端累计完成 10/27 项。沿用 Go 1.25.12、sqlc 1.31.1、pgx v5.13.0 和 Asynq v0.26.0。主 Agent 负责调度公共能力、配置、API 与 Worker 装配、生成代码、命令和全仓验证。发号与授权事务使用 `gpt-6.3-astra`，密码、初始化和邮件使用 `gpt-6.2-sol`。以下路径相对 server。

| 任务 | 负责人 | 独占文件 | 重点验证 |
| --- | --- | --- | --- |
| [B4](B4.md) | ids | internal/platform/snowflake、cmd/snowflake、db/queries/snowflake.sql | bwmarrin/snowflake v0.3.0，持久化预留、并发防重、独占与故障恢复 |
| [B5](B5.md) | password | internal/shared/password | x/crypto v0.48.0，跨语言样例、双读和容量上限 |
| [M1](M1.md) | mail、mailtests | internal/platform/mail | 本地 SMTP、分收件人重试、Asynq 去重和限速 |
| [B6](B6.md) | security | internal/shared/security、internal/shared/auditwrite、db/queries/security.sql、db/queries/auditwrite.sql | 事务复核、锁顺序与审计回滚 |
| [B7](B7.md) | seed | internal/seed、cmd/seed、db/queries/seed.sql | 空库、重复、并发、权限同步和非默认管理员 |
| [T0](T0.md) | 主 Agent | internal/modules/scheduler/core、db/queries/scheduler_core.sql | robfig/cron v3.0.1、时区、执行键、快照、锁和 outbox 原子性 |

## 复测结果

复用本机 PostgreSQL 的 `go_web_batch1_test` 专用库和 Redis 逻辑库 9、10。每组数据库用例创建随机 schema，缓存和队列使用随机前缀。邮件测试使用本机回环假 SMTP，未向外部投递。运行步骤与环境变量见 [README](../../README.md)。

| 检查 | 结果 |
| --- | --- |
| `make sqlc`、`make check`、`make test-race` | 通过。Go 测试、vet、sqlc vet、sqlc diff 和竞态检测均通过。`gofmt -l` 与 `go mod tidy -diff` 无差异。 |
| `make test-integration` | 14 个包的 69 个顶层测试通过，未跳过。测试包使用 `-race -count=1`，命令联调另用 `make build` 生成的可执行文件。 |
| `make test-contract` | 迁移阶段检查通过。匹配目标路径 1/101，缺 100，意外路由 0。Go 独立探针 `GET /api/ready` 单列。第二批新增业务路由 0，未执行最终严格模式。 |
| `make build`、Linux arm64 交叉编译、`docker build --file deploy/Dockerfile server` | 均通过。容器在只读文件系统、断网、UID 10001 条件下确认 5 个命令可执行、CA 证书存在、关闭 SMTP 时 Worker 正常退出。 |
| Compose | 默认只启 API、PostgreSQL、Redis。检查 tools 配置的入口、参数、数据库依赖及初始化凭据范围通过。未另启整套服务。 |

## 跨模块验证

- [命令联调](../../server/internal/app/commands_test.go) 在新 schema 用生产配置拒绝缺少凭据的初始化，再以指定用户名和邮箱写入 scrypt-v1 管理员。第二次未传凭据也可同步权限，原密码仍可由 legacy 模式验证。插入测试会话后，B6 读到管理员及清单所需权限。两项清理任务显式注册后默认停用且仅预演，通过 T0 定义校验。
- API 和邮件 Worker 同时运行，节点状态与进程 PID 一致。两个探针均返回 200，Asynq 识别隔离队列及并发 5。SIGTERM 后两个进程正常退出，节点全部释放。另验证 SMTP 启动校验失败时也能释放节点。
- 事务用例覆盖等锁期间撤权和撤销会话、审计失败回滚、初始化并发及取消、调度快照和事件原子写入、持锁连接断开后回调取消及再次取锁。邮件覆盖更换 Worker 后部分重试、跨实例限速、第五次失败归档、终态保留与到期复用。

## 第三批启动前复核

2026-12-15 对照原仓库 `578026f` 复核六项交付，修复并重测了以下问题。

- [B7](B7.md) 按登录表单规则校验自定义管理员用户名与邮箱。空库初始化前拒绝不能登录的用户名。首次升级才写入相应默认授权，回归用例确认再次执行保留 4 条权限撤销和 1 条菜单撤销。
- [T0](T0.md) 修正星期步长遗漏周日和范围上界 7 解析错误。12 组 BullMQ 样例各核对未来 5 次执行。
- [M1](M1.md) 修复长邮件头折行和 Worker 中断重入的尝试次数。连续 5 次中断后，下一次消费直接归档，已接受地址未重复投递。
- 修复前 `make test-integration` 通过 69 项，补测后 14 个包共 74 项顶层测试通过，未跳过。复用上述隔离环境。`make check`、`make test-race`、`make test-contract` 通过，格式和依赖无差异。补齐 Compose API 的 17 个 SMTP 配置项，解析配置确认默认关闭且不传给数据库、Redis 和工具命令。未发现阻塞第三批的问题。

## 后续验收

第三批从 A0、R1、C1 开始。A1 才接入 HTTP 登录、刷新和退出，H1 接完整健康检查。A3 验证验证码请求和 SMTP 关闭时的 503。T1–T3 负责调度接口、认领、恢复和运行处理器。SMTP 已接受、Redis 尚未记录时仍有重复投递窗口。X2 保留整套部署、主库切换与恢复演练。
