# 第五批后端验收

2026-12-19 · 对照 Nest `578026f` · [实施计划](../backend-implementation-plan.md#tasks)

**T3、X1、X2 全部通过，后端累计完成 27/27 项。** 本批保持 25 表基线与 101 条 HTTP 目标清单，增加 100 个 OpenAPI 操作、双 Worker 调度执行和部署恢复验收。

| 任务 | 交付与验收 |
| --- | --- |
| [T3 调度引擎](T3.md)与[内置处理器](T3-handlers.md) | 调度、outbox、Asynq、对账、租约、心跳、超时、重投和过期事件清理。真实 Worker 执行健康检查、运行历史、认证会话和审计日志清理。 |
| [X1 契约](X1.md) | 19 个 Controller 对应的 101 条路由、100 个 OpenAPI 操作与 91 个前端业务调用。验证文档开关、Cookie、权限、请求头、下载、503、410 和自定义前缀。 |
| [X2 部署与恢复](X2.md) | 本地 Linux 容器演练重复迁移和初始化、应用角色授权、停机备份、恢复、旧主库隔离、发号节点切换、兼容回退与再发布。 |

主 Agent 完成应用装配、SQL 生成、进程测试、部署恢复与最终复验。调度引擎由 `gpt-6.3-astra` 高推理子代理实现，两个 `gpt-6.2-sol` 高推理子代理分别实现内置处理器和 OpenAPI 契约。

## 复验记录

- `make tidy` 将项目已有的 YAML、errgroup 依赖标记为直接引用，版本未变。`make sqlc`、`make check`、`make test-race`、`git diff --check` 通过。Go 1.25.12，sqlc 1.31.1。
- `GO_WEB_CONTRACT_STRICT=1 make test-contract` 确认 101/101 条路由、0 缺失、0 意外。对比 JSON 和 YAML，单测覆盖 100 个操作及所有引用。临时本地服务加载嵌入的 Swagger UI，无头 Chrome 渲染 100 个操作，包括邮件重置和调度。
- `make test-web-contract` 通过 11 项，包含文档重新生成一致性和前端原有 7 项校验。`pnpm --dir web test` 及 `make web-check` 通过。使用 Node 24 和既有 web 依赖。
- `make test-e2e`、`make test-integration` 均通过。全量集成运行 `go test -race -count=1 -v ./...`，44 个有测试的包、194 项顶层测试全部通过，无跳过。复用开发机已运行的 PostgreSQL 和 Redis，在专用测试库中创建随机 schema，Redis DB 9、10 使用随机键和队列，配合临时目录和本机假 SMTP。
- `make image-offline GO_WEB_IMAGE=go-web-b5:final` 和 [部署演练](../../deploy/rehearse.py)通过。隔离的 PostgreSQL 18、Redis 7、API 和 Worker 容器及卷已清理，保留本机原有服务。

## 关键场景

[API 进程回归](../../server/internal/app/http_test.go)要求每条路由取得预期状态，检查 UTC 毫秒时间、追踪头、错误路径、Cookie 轮换和持久化结果。90 条受保护路由逐一验证匿名请求。85 条权限路由先以普通用户验证 403，再在隔离 schema 中对已有全部权限的管理员逐项停用对应的 52 个权限码并复测，恢复每项后再检查下一项。另测两条退役接口的 410 和旧登录别名的 404。

[调度进程回归](../../server/test/e2e/scheduler_test.go)先用独立 API 创建停用定义，手动触发并以相同 UUID 重试，再启动两个关闭 SMTP 的 Worker。四个处理器各执行一次。会话预演找到 1 个会话和 3 个令牌，保持原数据。停止首个 Worker 后，另一个按单批上限删除 2 个令牌，保留仍有令牌的会话。启用的健康检查按计划时刻执行，所有进程停机后释放发号节点。额外验证凭据跨域预检和明确空白名单拒绝。

[故障测试](../../server/internal/modules/scheduler/worker/integration_test.go)单独中断测试锁连接和队列投递，验证退避、送达未确认、丢失或归档的消息恢复、超时、租约替换和墓碑。已有并发刷新、重放检测、权限变更、树防环、两万条私有文件分页、分片中断与邮件逐地址重试场景随全量测试复跑。

## 适用范围

Go 开放额外的数据库探针 `GET /api/ready`，根路由和探针不计入 OpenAPI。任务投递允许故障重试，已提交清理批次会保留。错过多个周期时只补原计划的一次执行。生产启用前需确认任务保留策略、节点和稳定密钥。部署演练使用本机隔离环境，未上线、迁移旧数据或运行 Nest 服务。本批前端验收覆盖服务契约和类型检查，后续的管理页面浏览器联调见 [W1](W1.md)。
