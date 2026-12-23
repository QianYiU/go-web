# 第四批后端验收

2026-12-18 · 对照 Nest `578026f` · [实施计划](../backend-implementation-plan.md#tasks)

第四批 7 项通过，新增 43 条路由。累计完成 **24/27 项后端任务**，真实 API 覆盖 **101/101 条目标路由**。保留额外的 `GET /api/ready` 数据库探针。没有更改目标清单、25 表基线或前端源码。

| 任务 | 新增路由 | 真实进程和包内测试验证 |
| --- | ---: | --- |
| [A2 用户与会话](A2.md) | 9 | [两设备登录、单设备踢出、管理员改密和软删除](../../server/internal/app/identity_http_test.go)，授权范围、审计回滚、旧列表 410 |
| [A3 邮件重置](A3.md) | 2 | [本地 SMTP 验证码](../../server/internal/app/reset_http_test.go)、Redis 单次消费、错误次数、每分钟 10 次发码和 30 次重置、凭据失效 |
| [R2 菜单](R2.md) | 6 | [用户与管理菜单](../../server/internal/app/admin_http_test.go)、路由字段、并发防环、权限及审计 |
| [C2 公告](C2.md) | 5 | [作者、分页与操作日志](../../server/internal/app/admin_http_test.go)、增删改查、删除后 404 |
| [F1 文件](F1.md) | 8 | [私有头像与分片流程](../../server/internal/app/files_http_test.go)、授权隔离、超时和断连、两万条记录分页、丢锁重试、回收 |
| [T1 任务定义](T1.md) | 9 | [处理器元数据、预览、版本冲突、手动触发](../../server/internal/app/scheduler_http_test.go)、定义删除后同键重试、快照和投递事件 |
| [T2 运行记录](T2.md) | 4 | [查询、单删与批量清理](../../server/internal/app/scheduler_http_test.go)、租约接管、心跳、终态、墓碑及恢复扫描 |

主 Agent 负责 F1、SQL 生成、装配、审计中间件、进程测试及验收。三个 `gpt-6.2-sol` 高推理子代理分别负责 A2/A3、R2/C2 和 T1/T2，并交叉复核文件处理和邮件重置流程。

## 验收结果

- `make tidy` 未改变依赖。执行 `make sqlc` 后，`make check` 的普通测试、Go vet、sqlc vet 和 diff 全部通过。
- `GO_WEB_CONTRACT_STRICT=1 make test-contract` 通过，匹配 101 条，缺失 0 条，意外 0 条。[契约测试](../../server/test/contract/routes_test.go)从本批起默认严格核对清单。
- `make test-integration` 编译所有命令并执行 `go test -race -count=1 -v ./...`。41 个有测试的包、172 项顶层测试全部通过，无跳过。复用已运行的 PostgreSQL 和 Redis，使用专用测试库的随机 schema、两个独立 Redis DB 的随机键前缀、临时文件目录和本地假 SMTP。
- [进程测试](../../server/internal/app/commands_test.go)运行实际 API 与邮件 Worker。[HTTP 用例](../../server/internal/app/http_test.go)要求每条路由都命中清单中的预期状态，另检查全部 90 条受保护路由的匿名请求和 85 条权限路由的无权限请求。两条退役接口在通过授权后返回 410。
- Linux API 交叉编译、Compose 配置解析和 `git diff --check` 通过。没有执行线上部署、旧数据迁移或前端浏览器联调。

## 第五批交接

手动触发返回 202 后，运行快照与 ENQUEUE 事件已同事务持久化。当前 Worker 只消费邮件。T3 将负责计划触发、投递、对账、四个内置处理器及双 Worker 故障恢复。X1 负责全量 OpenAPI、契约及跨域回归，X2 负责部署、备份恢复和最终签收。W1 仍为独立可选项。
