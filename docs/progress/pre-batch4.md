# 第四批启动前专项修复与验收

2026-12-17 · 已通过 · [任务表](../backend-implementation-plan.md#tasks) · [第三批验收](batch3.md)

前三批 17 项后端任务维持完成。专项修复沿用原任务编号，不增加任务或路由。后端进度仍为 **17/27 项、58/101 条目标路由**，第四批尚未启动。对照版本为原 Nest 仓库 `578026f`。

## 停机顺序

原 API 在 `Shutdown` 等待 10 秒超时后会进入 `App.Close`，此时处理器可能仍需发号和写审计。[API 入口](../../server/cmd/api/main.go)现在先停止监听，沿用 HTTP 写超时作为请求宽限期（当前 30 秒）。到期取消请求上下文，继续等待处理器返回，再关闭共享资源。监听器异常退出也走这条路径。[Compose](../../deploy/compose.yaml) 给 API 预留 90 秒。处理器仍需响应上下文取消，外部强杀仍可能留下未释放节点。

- [真实进程回归](../../server/internal/app/commands_test.go)在独立 schema 锁住注册开关表，确认请求已进入数据库等锁后发送 SIGTERM。11 秒后新连接被拒绝，原请求仍在等待，发号节点仍归 API 进程。放锁后注册返回 201，用户与安全审计均落库，进程正常退出，API 与 Worker 节点均释放。
- [HTTP 超时回归](../../server/cmd/api/main_test.go)单独卡住取消后的收尾阶段，验证停机不会提前返回。[队列](../../server/internal/platform/jobqueue/queue.go)等待 Asynq 已取消的处理器退出，[验证码发送器](../../server/internal/platform/mail/reset.go)在宽限期结束后取消 SMTP 调用并等待发送协程退出，避免提前关闭依赖。

## Cron 调度

对照原项目 BullMQ 6.3.1 的 `getNextMillis`。[解析器](../../server/internal/modules/scheduler/core/cron.go)区分单独的通配符与步长表达式，普通日期和多个末日条件取并集。[固定时钟回归](../../server/internal/modules/scheduler/core/cron_test.go)从 2026-12-12 01:00 UTC 起验证以下结果，均在 UTC 零点执行。

| 表达式 | 未来五个执行日 |
| --- | --- |
| `0 0 */1 * 1` | 12 月 13、14、15、16、17 日 |
| `0 0 1,15,L * *` | 12 月 15、31 日，次年 1 月 1、15、31 日 |
| `0 0 * * 1L,5L` | 12 月 25、28 日，次年 1 月 25、29 日和 2 月 22 日 |

额外覆盖混合列表、世纪闰日、2 月第 5 个周一、无解日期、半小时跳时、午夜跳时和整日跳过。预览与单次计算共用 `Next`，搜索上限为 10,000 步，找不齐五次时预览返回错误。未穷举所有 cron-parser 扩展语法和时区历史规则。任务管理接口和实际消费分别留给 T1、T3。

## 兼容性与回归

| 范围 | 验收结果 |
| --- | --- |
| [配置](../../server/internal/platform/config/config.go)和[代理](../../server/internal/api/routes_test.go) | 未设置 `CORS_ORIGINS` 时默认 `*`，显式空值不授权跨域。可信代理只解析 `X-Forwarded-For`，单独的 `X-Real-IP` 不改变限流或处理器获得的 IP。Compose 已核对空值、通配符、白名单及代理配置仅传入 API。 |
| [编码路径](../../server/internal/app/http_test.go) | 真实 API 创建键和字典编码 `a/b` 后，以 `a%2Fb` 查询均返回原 ID。路由参数按路径规则解码一次，保留加号，原始斜杠仍分段。 |
| [操作审计](../../server/internal/shared/httpx/operation.go) | 重复创建岗位记录 `ConflictException`，成功删除岗位的 `result` 为 SQL NULL。覆盖校验、业务规则、授权、未找到和数据库错误分类。仅写受控类型名，保留事务审计去重与脱敏。 |
| [应用日志](../../server/internal/platform/logging/context.go)和[契约](../../server/test/contract/routes_test.go) | 登录计数清理及审计写入失败时沿用请求的 `traceId`。对比响应头和响应体后才移除动态字段。新增自动生成追踪值的样例，真实进程的成功和失败请求也逐次比对。 |

## 最终复测

- `make check`、`make test-race`、`make test-contract`、`go mod tidy -diff` 和格式检查通过。路由匹配 58 条，待接入 43 条，意外路由 0 条。额外的 `GET /api/ready` 单列。全量严格模式留到 X1。
- `make test-integration` 重新编译命令后通过 26 个包、126 项顶层测试，跳过 0 项。真实 API 验证全部 58 条已接入路由。复用本机 PostgreSQL 的 `go_web_batch1_test` 随机 schema 和 Redis 9、10 的随机前缀。仅使用回环假 SMTP。测试启动的进程已退出，原数据库和 Redis 保持运行。
- 在 `server/` 下用 `mise exec -- go test -race -count=5 -run 'TestDrainWaits|TestShutdownJoins|TestResetShutdownJoins|TestNest' ./cmd/api ./internal/platform/jobqueue ./internal/platform/mail ./internal/modules/scheduler/core` 连续验证五轮。Compose 示例通过 `docker compose --env-file deploy/.env.example -f deploy/compose.yaml --profile tools config -q`。
- 主 Agent 负责停机、HTTP 配置、路径解析、契约和集成验收。`gpt-6.3-astra` 子代理负责 Cron，两位 `gpt-6.2-sol` 子代理分别负责审计和日志追踪。
