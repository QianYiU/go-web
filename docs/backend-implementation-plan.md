# Go 后端实现计划与多 Agent 任务表

**基线日期 2026-12-14 · 2026-12-16 第三批验收通过 · 2026-12-18 第四批验收通过 · 2026-12-19 第五批验收通过 · 27/27 项后端任务完成 · W1 浏览器联调通过**

目标是让本项目的 `web/` 使用 Go API 完成原 Nest 后台的业务流程。以 **101 条 HTTP 路由、25 张业务及基础设施表、4 个内置任务处理器** 为验收范围。后台队列、审计、初始化和运维行为也要验收，不能只统计已注册的路由。

**当前进度**　[P0 总装与验收](progress/P0.md)、[B1 数据库](progress/B1.md)、[B2 HTTP](progress/B2.md)、[B3 Redis 与队列](progress/B3.md) 已完成。[第二批](progress/batch2.md)已完成发号、密码、授权与审计、初始化、邮件和调度公共能力。[第三批](progress/batch3.md)已完成账户与登录、健康检查、角色与权限、部门与岗位、字典与配置、审计查询与清理。[第四批前专项修复](progress/pre-batch4.md)通过后，[第四批](progress/batch4.md)已完成 A2、A3、R2、C2、F1、T1、T2。真实 API 已验证 101/101 条目标路由。[第五批](progress/batch5.md)完成 [T3 调度与执行](progress/T3.md)、[X1 全量契约](progress/X1.md)和 [X2 部署恢复](progress/X2.md)。[W1 浏览器联调](progress/W1.md)已用 Chrome、真实 API 与 Worker 独立验收。

[任务表](#tasks) · [协作与交接](#coordination) · [公共契约](#contracts) · [数据库与初始化](#database) · [业务验收](#domains) · [测试与交付](#release) · [101 条路由](#routes)

<a id="baseline"></a>
## 1. 范围与已确认的选择

| 项目 | 实现口径 |
| --- | --- |
| 现有栈 | 沿用 `server/` 中的 Go 1.25.12、Gin 1.12、pgx v5、sqlc 1.31.1、slog 和根目录 Makefile。默认 API 地址 `127.0.0.1:3000`，前缀 `/api`。 |
| 数据 | **新建独立 PostgreSQL 库**，开发环境沿用 PostgreSQL 18。按原项目最终表结构、ID 规则和接口实现。Goose 管 SQL 迁移，Go 命令初始化。用户数据、旧会话、旧上传卷、旧队列不做搬迁，两端不共写。 |
| Redis | go-redis。缓存、限流、登录尝试、重置挑战使用业务 Redis，Asynq 使用独立逻辑库或实例。Go 的库、队列名、键空间与 Nest、其他环境分离。 |
| 异步任务 | **Asynq + Redis** 承担调度执行与通用邮件队列，PostgreSQL 保存任务定义、执行身份、租约和投递记录。保持业务行为，无须读写 BullMQ 内部格式，也无须常驻 Node 服务。 |
| 前端 | 兼容现有调用、Cookie、DTO、菜单和文件地址。前端页面重写、演示接口、额外业务功能不纳入后端范围。W1 单列源码联调准备。 |

**现状**　[Go 入口](../server/cmd/api/main.go) 通过 [app](../server/internal/app/app.go) 装配发号器、密码、授权与审计、Redis 和邮件。业务处理器通过 [Routes](../server/internal/api/routes.go) 接入。[Goose 基线](../server/db/migrations/00001_baseline.sql) 在独立库建成 25 张表，sqlc 直接读取迁移目录。[Compose](../deploy/compose.yaml) 包含 API、Worker、PostgreSQL、Redis、迁移、授权、初始化及节点管理命令。[Worker](../server/cmd/worker/main.go) 独立执行调度任务，并在启用 SMTP 时消费邮件。[路由装配](../server/internal/app/http.go)已接入 101 条目标路由，均通过真实 API 请求验证。`GET /api/health/liveness` 检查存活，`GET /api/health` 和 `GET /api/health/readiness` 检查 PostgreSQL、Redis 和发号器。清单外的 `GET /api/ready` 仍单独检查 PostgreSQL，超时 2 秒。

### 证据与核对顺序

原仓库为 `/Users/wlongr/Documents/project/nest-web`，核对版本 `578026f0a2c77a1d57d4afdd3c50443f2a25e08d`。以下用 `N` 表示该仓库的 `apps/nest/`，`P` 表示 `packages/`。所有 Go 项目路径均相对本项目根目录。原仓库只读，构建后的 Go 服务不依赖相邻目录。

1. 从 `N/src/main.ts`、`N/src/app.module.ts` 追到领域模块、Controller、Guard、Service 和 mapper，确认实际注册及行为。用 `N/test/e2e/` 与 `N/src/**/*.spec.ts` 复核成功和失败结果。
2. 请求、响应和字段规范以 `P/shared/src/index.ts`、`P/nest-http/src/` 及 Controller 绑定的 schema 为准。对照 [API 客户端](../web/src/api/apiClient.ts)、[前端服务](../web/src/api/services/) 和 [刷新逻辑](../web/src/auth/refresh-core.ts)。对不一致的行为，用固定输入复现并记录差异，不能直接删掉未在页面调用的接口。
3. 数据层同时看 `N/src/database/schema/`、`N/drizzle/migrations/`、`N/scripts/`。原 README 中有关 Redis 会话、分片状态和缺少调度的描述已过时。实际会话在 PostgreSQL，分片进度来自磁盘，`ScheduledTaskModule` 已注册。
4. 统计来自 19 个 Controller，包含根路由及 2 条授权后返回 410 的旧路由。`N/src/openapi/document.spec.ts` 的 98 条来自手工测试列表，遗漏 `PasswordResetController` 两条，根路由显式排除在 Swagger 外。目标 OpenAPI 业务操作数为 100。Go 兼容探针、Swagger 静态资源、CORS 预检另计。

<a id="tasks"></a>
## 2. 任务表

**共 27 项后端任务和 1 项可选前端任务。** 主 Agent 统一更新状态。「可领」表示所有前置任务均已完成，「待依赖」在前置通过后转为可领。认领时填入负责人和日期，状态依次为「进行中 → 待验收 → 完成」。阻塞时写明所缺依赖及可继续的部分。表中接口数只计本任务独占的路由，0 表示交付公共能力或验证。

| ID | 状态 | 负责人 | 前置 | 接口数 | 独占范围与完成条件 |
| --- | --- | --- | --- | ---: | --- |
| P0 | 完成 | 主 Agent · 12-14 | — | 0 | 统一依赖、装配入口、测试环境约定和契约清单。固定跨包接口与每条路由的验收样例格式。 |
| B1 | 完成 | schema · 12-14 | — | 0 | `db/migrations`、`sqlc.yaml`、`internal/platform/store`、`cmd/migrate`。空库建成 25 表，约束可验证，事务与 sqlc 生成流程可用。 |
| B2 | 完成 | http · 12-14 | — | 0 | `internal/platform/config`、`internal/shared/httpx`、`internal/platform/logging`。配置校验、追踪、响应、错误、CORS、验证与日志通过 httptest。 |
| B3 | 完成 | queues · 12-14 | — | 0 | `internal/platform/cache`、`internal/platform/jobqueue`。Redis、限流、Asynq 客户端与消费生命周期。用隔离队列验证入队、消费、重试和停机。 |
| B4 | 完成 | ids · 12-14 | B1 | 0 | [雪花 ID 方案](snowflake-plan.md)。`internal/platform/snowflake` 封装第三方库，`cmd/snowflake` 提供状态和恢复命令。验收节点独占、持久化预留、重启和并发防重。 |
| B5 | 完成 | password · 12-14 | P0 | 0 | `internal/shared/password`。密码规则、bcrypt 和 scrypt-v1 双读、容量限制及跨语言样例。 |
| B6 | 完成 | security · 12-15 | B1、B4 | 0 | `internal/shared/security`、`internal/shared/auditwrite`。当前主体、授权范围、锁顺序、事务审计、登录日志和普通操作日志写入。 |
| B7 | 完成 | seed · 12-15 | B1、B4、B5 | 0 | `internal/seed`、`cmd/seed`。初始化管理员、RBAC、字典与配置，支持重复执行并校验权限完整性。 |
| A0 | 完成 | 主 Agent / accessview · 12-16 | B5、B6 | 0 | `internal/modules/iam/account`、`internal/modules/iam/accessview`。账户读写、注册开关复核、凭据更新、会话撤销、用户权限和菜单树查询，供多个模块共用。 |
| A1 | 完成 | auth · 12-16 | A0、B2、B3 | 8 | `internal/modules/iam/auth`。注册双路径、登录、刷新、退出、个人资料与改密，提供真实 Bearer 中间件，验证并发刷新。 |
| H1 | 完成 | 主 Agent · 12-16 | B2、B3、B4、A1 | 5 | `internal/platform/health`、`internal/modules/home`。根路由、4 个健康接口、额外保留 Go 的 `/api/ready`。依赖失败时存活与就绪可区分。 |
| A2 | 完成 | identity · 12-18 | A0、B2 | 9 | `internal/modules/iam/users`、`internal/modules/iam/online`。用户管理、在线分页、踢下线，测授权范围、会话撤销和旧地址 410。 |
| M1 | 完成 | mail / mailtests · 12-15 | B2、B3 | 0 | `internal/platform/mail`。SMTP 直发、通用队列、逐收件人进度与重试。用本地假 SMTP 验证部分成功。 |
| A3 | 完成 | identity · 12-18 | A0、B2、B3、M1 | 2 | `internal/modules/iam/passwordreset`。发码、原子消费、重置和会话撤销，验证账号隐私及限额。 |
| R1 | 完成 | identity · 12-16 | B2、B6 | 12 | `internal/modules/iam/role`、`internal/modules/iam/permission`。角色、权限定义和授权事务，验证管理范围、系统角色与菜单祖先。 |
| R2 | 完成 | admin · 12-18 | A0、B2 | 6 | `internal/modules/iam/menu`。用户树、管理树、菜单增删改查与并发防环。复用 A0 的用户菜单投影。 |
| R3 | 完成 | identity · 12-16 | B2、B6 | 11 | `internal/modules/organization/department`、`internal/modules/organization/position`。部门树及平铺、岗位、引用删除与并发防环。 |
| C1 | 完成 | settings · 12-16 | B2、B6 | 16 | `internal/modules/system/dictionary`、`internal/modules/system/sysconfig`。字典类型和项、配置读写、保留键、注册开关并发切换。 |
| C2 | 完成 | admin · 12-18 | B2、B6 | 5 | `internal/modules/system/notice`。公告分页、创建人、更新、删除和普通操作审计。 |
| L1 | 完成 | audit · 12-16 | B2、B6 | 6 | `internal/modules/audit`。两类日志查询、单删和过期清理，提供按批清理接口给调度。安全审计不可删除。 |
| F1 | 完成 | 主 Agent · 12-18 | B2、B6 | 8 | `internal/modules/files`、`internal/platform/filestore`。上传准入、续传、合并、私有下载、分页、删除与回收。 |
| T0 | 完成 | 主 Agent · 12-15 | B1、B4 | 0 | `internal/modules/scheduler/core`。统一 Cron、时区、处理器元数据、执行键、任务快照、事务内 outbox 写入和锁接口。 |
| T1 | 完成 | scheduler · 12-18 | T0、B2、B6 | 9 | `internal/modules/scheduler/definition`。任务管理、预览、版本校验、手动触发、写入执行快照和 outbox。 |
| T2 | 完成 | scheduler · 12-18 | T0、B2、B6 | 4 | `internal/modules/scheduler/run`。历史查询清理、原子认领、租约心跳、结束、墓碑及恢复扫描。 |
| T3 | 完成 | dispatch / handlers · 12-19 | T1、T2、B3、H1、A0、L1 | 0 | `internal/modules/scheduler/worker`、`internal/modules/scheduler/handlers`。投递、调度、对账、4 个处理器、故障恢复，真实双 Worker 验证。 |
| X1 | 完成 | contracts / 主 Agent · 12-19 | H1、B7、A2、A3、R1、R2、R3、C1、C2、L1、F1、T3 | 0 | `server/test/contract`、`server/test/e2e`、`server/openapi`。逐条核对 101 条路由及 100 个 OpenAPI 操作，汇总跨域和故障测试。 |
| X2 | 完成 | 主 Agent · 12-19 | X1 | 0 | 完成部署与恢复演练，核对 Make、配置样例、镜像、卷、运维文档和测试证据，签收后端。 |
| W1 | 完成 | 主 Agent / webreview · 12-19 | P0 | 0 | [前端联调与浏览器验收](progress/W1.md)。使用本地契约、锁文件和真实 Go 服务。独立命令 `make test-browser` 不影响 Go 服务构建。 |

### 推荐分批方式

按 **主 Agent + 最多 3 个执行 Agent** 排班。各列为可复用的工作槽，行内箭头表示该槽顺序，实际开工以任务表的前置为准。已可独立验证的任务无须等待整批完成。

| 批次 | 数据与身份 | HTTP 与管理 | 基础设施与异步 | 主 Agent 验收点 |
| --- | --- | --- | --- | --- |
| 1 | B1 | B2 | B3 | P0 固定模块边界，准备测试库、键空间和路由核对表 |
| 2 | B4 → B6 | B5 → B7 | M1 → T0 | 表结构、双读密码、发号、初始化和安全事务可复用 |
| 3 | A0 → A1 → H1 | R1 → R3 | C1 → L1 | 在真实依赖上用初始管理员完成首条登录闭环 |
| [第四批前专项](progress/pre-batch4.md) | 请求追踪 | 审计与接口兼容 | Cron 解析与预览 | 先验收长请求停机与调度，再复测其余兼容性和 58 条已接入路由 |
| [4](progress/batch4.md) | A2 → A3 | R2 → C2 | T1 → T2 | 主 Agent 实现 F1，验收全部业务路由、授权负例和手动任务入库 |
| [5](progress/batch5.md) | 身份与 RBAC 回归 | 文件与审计回归，必要时 W1 | T3 | 合并 X1，执行真实任务与异常恢复，再完成 X2 |

A2、R1 等模块可以用测试注入的主体做包内测试。只在真实鉴权、限流和审计接入后签收 HTTP 行为。不同工作槽可交换完整任务，不能同时写同一包。

<a id="coordination"></a>
## 3. 协作、目录与交接

任务表中的 `cmd/`、`internal/`、`db/` 和 `sqlc.yaml` 均相对 `server/`。采用一个 Go 模块，API 和 Worker 独立进程，按业务包组织处理器、业务逻辑、持久化和测试。无需为每个 Nest Provider 建一层 Go 接口。

| 目录 | 用途 |
| --- | --- |
| `internal/app/`、`internal/api/` | 进程装配、路由注册与公共中间件 |
| `internal/db/`、`internal/seed/`、`internal/testutil/` | sqlc 生成代码、初始化实现与测试辅助 |
| `internal/modules/iam/` | `auth`、`account`、`accessview`、`role`、`permission`、`users`、`menu`、`online`、`passwordreset` |
| `internal/modules/organization/` | `department`、`position` |
| `internal/modules/system/` | `dictionary`、`sysconfig`、`notice` |
| `internal/modules/` | 独立业务模块 `audit`、`home`、`scheduler`、`files` |
| `internal/platform/` | `config`、`store`、`cache`、`logging`、`jobqueue`、`mail`、`snowflake`、`health`、`filestore` |
| `internal/shared/` | `httpx`、`adminform`、`security`、`identity`、`password`、`auditwrite` |

**2026-12-18 目录整理验收**　将 26 个目录归入 `modules/`、`platform/` 和 `shared/`，保留包名与业务逻辑。`make check`、`make test-contract` 和 `make test-integration` 均通过。全量竞态测试覆盖 32 个有测试的包，152 项顶层测试全部通过，无跳过。真实 API 进程验证了已接入的 58 条路由，契约检查未发现意外路由。任务进度仍为 17/27。

<a id="module-conventions"></a>
### 模块文件命名与依赖

`internal/modules/` 下的包按职责创建文件。HTTP 注册函数 `Register` 放在 `routes.go`，简短处理器可内联。较复杂的处理器和请求绑定放在 `http.go`。`Service`、`New` 和主要业务逻辑放在 `service.go`，共用的请求和响应类型及映射放在 `types.go`，成组的校验放在 `validate.go`。独立主题使用 `access.go`、`password.go`、`policy.go`、`retention.go`、`cron.go` 等文件名。无 HTTP 入口的包无需创建路由文件。

单元测试使用对应源码文件名加 `_test.go`，例如 `service_test.go`。依赖数据库、Redis 等外部服务的集成测试使用 `integration_test.go`，也可按主题命名为 `<主题>_integration_test.go`。

`internal/app` 负责装配业务模块，`internal/api` 提供路由设施与公共中间件。`internal/api`、`internal/platform` 和 `internal/shared` 均不依赖 `internal/modules`。业务模块之间通过导出函数或消费方定义的小接口协作，避免循环依赖，不引入其他模块的 HTTP 层。

新增模块可参考[字典管理](../server/internal/modules/system/dictionary/)的完整分工。复用 `adminform.Register` 的简单增删改查可参考[岗位管理](../server/internal/modules/organization/position/)，直接使用公共处理器。

**2026-12-18 模块文件整理验收**　已整理 12 个业务包，9 个提供 HTTP 接口的包均用 `routes.go` 注册路由。角色授权的两个处理器从内联函数提取到 [http.go](../server/internal/modules/iam/role/http.go)，核对了函数体、注册顺序和权限。重新执行 `make check`、`make test-contract` 和 `make test-integration` 均通过。全量竞态测试通过 32 个包的 152 项顶层测试，无跳过。真实进程覆盖现有 58 条路由，当时另有 43 条路由待开发。

### 文件归属

| 范围 | 写入人 | 并行约定 |
| --- | --- | --- |
| `server/cmd/api`、`server/cmd/worker`、`server/internal/app`、`server/internal/api`、`go.mod`、`go.sum`、根 Makefile、部署文件、环境样例、README、本计划 | 主 Agent | 业务包导出路由注册函数和所需依赖，主 Agent 统一装配。新增依赖先交给主 Agent 一次性引入，汇总后运行 `make tidy`。 |
| `server/db/migrations/`、`server/sqlc.yaml`、`server/internal/db/` | B1，移交后由主 Agent 接管 | 始终只有一名生成负责人。业务 Agent 交 SQL 和测试，负责人分批运行 `make sqlc`，同步生成代码后继续编译。禁止手改生成文件。 |
| `server/db/queries/<领域>.sql`、领域包、同包 `*_test.go` | 对应任务负责人 | 使用唯一文件名和有领域前缀的 sqlc 查询名，如 `AuthLockSession`。跨域能力用对方导出的函数或消费方定义的小接口。共享约束由主 Agent 接管。 |
| `server/test/contract/`、`server/test/e2e/`、`server/openapi/` | P0 建基线，X1 接管 | 各任务提供以任务 ID 命名的用例、请求样本与预期结果，X1 统一执行和汇总。W1 不修改任何 Go 包。 |

同一工作目录下不并发执行 `make fmt`、`make tidy`、`make sqlc` 或全仓改写脚本。个人只格式化自己负责的文件。若使用独立检出，可在各自目录生成和测试，合并后由生成负责人重新生成一次。没有 Git 元数据时按上述目录直接协作，不依赖分支或提交号传递状态。

### P0 公共约定与后续接入

- **HTTP**　统一 `Register` 的参数、公开和受保护路由的声明、权限码、请求主体与错误类型。每个模块声明自己的路由，`internal/api` 统一安装中间件，`internal/app/http.go` 装配模块。路由清单与 Gin 注册结果按方法和标准化路径比对，缺失与多出分别报告。
- **数据库**　B1 提供带 `context.Context` 的事务入口，回调内使用绑定当前 `pgx.Tx` 的 sqlc 查询。需要会话级 advisory lock 时独占同一物理连接，释放锁后才能归还，连接失效要取消持锁工作。
- **共享写操作**　B6 独占授权策略和审计写入。A0 统一账户、会话撤销、密码变更及当前用户权限读取。C1 管配置修改，A0 读注册策略并在开户事务内复核。R2 和 A0 共用菜单组树逻辑。T0 定义执行快照、队列负载和运行记录操作接口，T1、T2 分别实现定义与执行记录操作，T3 装配处理器。
- **运行时**　P0 协调 pgx 连接池、Redis 客户端、时钟、ID 生成器、任务发布器、SMTP 与文件根目录的注入。B2 管配置解析，B3 管连接和队列，M1 与 T3 只注册各自的生产和消费逻辑。进程退出时停止接收新请求或任务，等待在途工作，最后释放节点、连接和文件句柄。

### 认领与交接

主 Agent 分配前记录任务 ID、负责人、允许写入的目录、依赖版本与目标验收场景。执行 Agent 先读对应 Nest 源码和测试，再实现并提交以下记录。主 Agent 复跑关键场景后更新任务表，失败或跳过的测试单列。使用 `docs/progress/<任务ID>.md` 保存跨会话交接，各任务只写自己的文件。

```text
任务 ID / 负责人 / 更新时间 / 状态
已对照的 Nest 文件、路由和相关测试
改动文件、SQL、配置项与公开函数
验证命令、实际结果、通过或跳过的场景
未解决问题、需要主 Agent 装配的改动、可解锁的任务
```

<a id="contracts"></a>
## 4. 公共契约与运行时

### HTTP 与前端

| 检查项 | 验收规则 |
| --- | --- |
| 成功 | JSON 包含 `success=true`、`status=0`、`message="Success"`、`data`、`timestamp`、`traceId`。空结果为 `data: null`。保留 200、201、202 的区别，下载成功直接返回二进制。 |
| 错误 | 保留真实 HTTP 状态。返回 `success=false`、`status=-1`、`message`、`timestamp`、`traceId`、不含查询串的 `path`。校验问题可附 `errors[{field,message}]`。普通错误省略 `data`，聚合健康 503 保留诊断。生产 500 隐藏细节。 |
| 数据库异常 | 对照 `N/src/common/http/application-exception.mapper.ts`。`23505`、`23503`、`23001` 映射 409，`57014` 映射 503。连接串、原始 SQL 和内部异常不返回客户端。 |
| 字段 | JSON 用 camelCase，日期按 UTC ISO 8601 毫秒输出。按 schema 区分缺省、空字符串、`null`、空数组和数值 0。区分严格拒绝未知字段的 DTO 与允许剔除额外字段的 DTO。更新请求要能表达只改一个字段或显式清空。 |
| ID | Snowflake 入参为 1 至 19 位十进制字符串，允许前导零，值为 1 至 9223372036854775807。内部用 int64，HTTP 输出十进制字符串。会话、上传 ID 和手动执行幂等键分别按 UUID 规则校验。 |
| 列表 | 页码从 1 起，默认 10 条，上限 100。分页返回 `list,total,page,pageSize,totalPages`，空页为 `[]`，空集总页数为 0。按各 Service 的过滤和排序实现，同时间戳要稳定翻页。树、数组和分页不能互换。 |
| 鉴权顺序 | CORS 预检后，业务请求依次检查限流、Token、角色、权限。默认需要 Bearer，公开路由见附录。角色满足其一，权限必须全部满足。未认证 401，缺权限 403。`super_admin` 仍须通过接口权限检查。 |
| 追踪与日志 | 优先 `X-Trace-Id`，再取 `X-Request-Id`，否则生成 UUID。HTTP、应用及错误日志使用同一追踪值。访问日志使用路由模板。开发环境记录递归脱敏后的请求参数和 JSON 响应，生产与测试环境按白名单记录摘要。参考 `P/nest-logger/src/` 做脱敏、轮转、保留与压缩，不记录令牌、验证码、密码、Cookie、文件内容或完整查询串。 |
| CORS 与客户端 | 仅信任配置的代理 CIDR。明确的 Origin 白名单可携带凭据，通配来源不带凭据。保留 Authorization、Content-Type、X-Trace-Id、Idempotency-Key。前端依赖带 Cookie 的刷新、401 后重放、409 提示和 Blob 下载。 |

### 配置、限流与探针

- 在 `server/.env.example` 和 `deploy/.env.example` 分组说明配置名、默认值和必填条件。保留 `HTTP_ADDR`、`PG*`、`DATABASE_URL`，增加运行环境、前缀、数据库连接池与超时、TLS、Redis、JWT、Snowflake、上传、SMTP、队列、日志、代理、CORS 和 Swagger。参考 `N/src/config/env.schema.ts`。真实凭据仅从运行环境或忽略的本地文件加载。
- 业务和队列 Redis 分开配置，建议使用 `REDIS_DB` 和 `ASYNQ_REDIS_DB`。同一实例的两个 DB 不能相同。按应用和环境限制键空间，清理只操作本任务拥有的数据。全局限流按路由和客户端标识用 Redis 原子计数，默认每 60 秒 100 次，超限 429，限流存储不可用返回 503。登录失败的额外计数取本机与 Redis 较大值，不能绕过全局限流。
- `GET /api/health` 和 `/api/health/readiness` 并行检查数据库、Redis 读写与 Snowflake 状态，返回版本、运行毫秒、时间和 `services.database/cache/snowflake`。任一不可用返回 503。`/api/health/liveness` 独立返回 200，`/api/health/snowflake` 只读指标，不消耗 ID。四者公开且跳过限流。
- **兼容安排**　`/api/ready` 是 Go 扩展，保留现有数据库探针的响应和超时，单独测试。H1 已接入，`make health` 指向 liveness，`make ready` 与 Compose 就绪检查指向完整 readiness。根路由 `GET /api` 需要认证，成功数据为 `Hello World!`。
- Swagger 受 `SWAGGER_ENABLED` 控制，兼容 `/api-docs`、`/api-docs-json`、`/api-docs-yaml`。OpenAPI 的 `servers` 持有 `/api`，路径不重复加前缀。说明 Bearer、refresh Cookie、文件 multipart、二进制下载、健康 503、已退役的 410 与手动触发头。

<a id="database"></a>
## 5. 数据库、ID 与初始化

### 25 张表的归属

| 领域 | 表名 | 关键核对点 |
| --- | --- | --- |
| 账户与组织 4 | `users`、`departments`、`positions`、`user_positions` | 用户名与规范化邮箱唯一。部门父子、用户部门引用受限。岗位关联复合主键。 |
| 授权 6 | `roles`、`permissions`、`menus`、`user_roles`、`role_permissions`、`role_menus` | 关联表双外键、复合主键和反查索引。保留角色 `system_key`、权限和菜单层级。 |
| 会话 2 | `auth_sessions`、`refresh_tokens` | 会话 UUID，刷新摘要唯一，每会话最多一条未使用且未撤销的刷新记录。 |
| 配置与内容 4 | `dict_types`、`dict_items`、`sys_configs`、`notices` | 字典类型内值唯一，删除类型级联删除项，内置键和公告创建人语义不变。 |
| 文件 2 | `files`、`file_uploads` | 上传会话 UUID，`files.upload_id` 唯一。保留所有者、校验时间、完成关联、软删字段和分页索引。 |
| 审计 2 | `login_logs`、`operation_logs` | `category` 只允许 `security` 与 `operation`。保留时间、类别和 ID 索引。 |
| 调度 4 | `scheduled_tasks`、`scheduled_task_runs`、`scheduled_task_outbox`、`scheduled_task_execution_tombstones` | 执行键、队列任务 ID、事件键唯一。任务删除后运行记录的任务引用置空，执行身份仍可追溯。 |
| 发号 1 | `snowflake_nodes` | 数据中心与工作节点复合主键，所有者、预留水位与取值范围约束。 |

### B1 建库路径

1. 以 `N/drizzle/migrations/meta/_journal.json` 登记的 0000 至 0014 共 15 版迁移和最终 schema 为依据，整理成**面向空库**的 Goose 基线。排除 Drizzle 元数据，Goose 版本表不计入 25 张表。原项目 `src/database/migrations/001_create_rbac_tables.sql` 只覆盖旧 RBAC，不作为初始化入口。
2. 对照隔离参考库的 `pg_catalog` 核对列、默认值、可空性、主外键、删除策略、CHECK、表达式索引、条件唯一与分页索引。保留 `timestamp` 按 UTC 解释和 `timestamptz` 的区别。`files.upload_by`、`file_uploads.file_id`、`scheduled_task_outbox.task_id` 等业务关联按原约束实现，避免擅加外键。记录新库与历史序列残留等差异。
3. `server/db/migrations/` 是后续 DDL 的唯一维护入口。sqlc 直接读取 Goose 迁移目录。若部分语句解析受限，由脚本从迁移后的隔离库导出可重建的 `db/schema.sql`，检查快照差异，禁止两份手写 DDL。
4. 建立独立迁移命令，API 启动不自动建表或写种子。校验空库升级、重复升级无变化、失败回滚、索引反例和迁移状态。暂存库才演练破坏性降级。生产回退优先回滚兼容应用版本，数据恢复按备份演练执行。

### B4 发号与 B7 初始化

- B4 按[雪花 ID 方案](snowflake-plan.md)实施。选用 `github.com/bwmarrin/snowflake v0.3.0` 生成候选 ID，`internal/platform/snowflake` 统一校验后返回。以 2024-01-01 UTC 为纪元，保持时间 41 位、数据中心 5 位、节点 5 位、序列 12 位。普通业务主键显式发号，保留 UUID、复合键和墓碑字符串主键。
- 每个发号进程独占一个节点。PostgreSQL 同步持久化 1 秒预留窗口，业务只能收到时间戳大于上一任预留上限、且不超过本次已确认上限的 ID。异常退出后先确认旧进程已停止，再按原所有者令牌人工恢复。节点所有权不靠 TTL 自动转移。
- 对照 `N/scripts/seed.ts`、`seed-if-empty.ts` 与 `sync-*-rbac.ts`，覆盖部门、岗位、角色、权限、菜单、关联、用户、字典、6 个内置配置和示例公告。空库初始化在事务与互斥保护下执行。已有核心数据时跳过全量插入，按需幂等同步安全、文件和任务权限，不能重设密码或覆盖人工授权。提供两个清理任务注册入口，参考 `register-auth-session-cleanup.ts`、`register-log-cleanup.ts`。
- 生产要求显式提供管理员邮箱和至少 16 字符的密码，禁止演示账户，注册默认关。开发环境可创建演示资料，注册默认开。验证重复初始化、部分数据、非默认管理员、缺少必要配置、并发启动和失败中断，确保不会输出密码。

<a id="domains"></a>
## 6. 业务规则与验收样例

### A0–A3、B5–B6　身份、授权和密码

- **注册与登录**　账号邮箱 trim 后小写，唯一索引为 `lower(btrim(email))`。注册和 signup 先读取 `sys.account.registerEnabled`，插入前在事务内锁行复核。缺失、非布尔或未开启返回 403，读取异常 503。注册成功返回用户资料，不建会话。测试邮箱或用户名登录，失败按账户 5 次、IP 20 次、15 分钟窗口限制，正确区分 401、429 和 503。
- **密码**　对照 `P/shared/src/index.ts` 与 `N/src/common/security/password-hasher.ts`。新密码按 Unicode 码点计 8–100 位，含字母和十进制数字，检查规范化弱密码表。已有密码验证不能套用新密码策略。兼容 bcrypt 与 scrypt-v1，沿用 `PASSWORD_HASH_WRITE_MODE=legacy` 默认写入，支持登录时渐进升级。用 Nest 样例验证 UTF-8 多字节、bcrypt 长输入边界、非法摘要、未知账号相同工作量、容量上限和并发改密。
- **会话**　Access JWT 仅允许 HS256，校验 `sub/sid/jti/type=access` 和有效期。默认 15 分钟。刷新令牌为 32 字节随机值，库中仅存 HMAC-SHA256 摘要。登录和刷新 JSON 仅返回 `accessToken`。`refreshToken` Cookie 采用 HttpOnly、SameSite=Lax、生产 Secure、Path 为 `/{API_PREFIX}/auth`。`rememberMe` 默认 true，关闭时改用浏览器会话 Cookie。刷新默认 7 天，按登录时快照区分 fixed 与 sliding，支持单点登录撤旧会话。
- **竞态**　并发刷新同一 Cookie 只能一次成功，旧令牌重放时撤销及审计必须先提交再返回 401，刚取得的令牌随后也失效。刷新失败清 Cookie。退出支持 Cookie 和签名 Bearer 回退，重复退出仍清 Cookie。改密、重置、禁用和用户软删除均撤销该用户所有会话。踢下线按 sessionId 只撤目标设备。
- **授权**　`N/src/modules/identity/auth/auth.service.ts` 的 `validateAccessToken` 用同一 PostgreSQL 查询核对会话、账号和启用角色、权限。已提交撤销或撤权后，下一请求立即得到 401 或 403。事务遵循 `security-transaction.ts` 的锁顺序，即策略锁、用户 ID 升序、会话 ID 升序。敏感写入在锁内重新验证主体、权限和目标范围。安全审计写失败必须使敏感变更回滚。
- **账户管理**　`GET /auth/me` 默认只有资料，`includeAccess=true` 才附角色、权限和菜单。用户及角色列表和详情按当前主体给 `allowedActions`。禁止禁用或删除自己，保护最后一个启用的系统管理员，禁止用管理员重置接口给自己改密。在线列表只含仍有效的设备会话，旧列表授权后返回 410。
- **找回密码**　对照 `password-reset.service.ts`。发码和重置分别每分钟限 10、30 次。六位码 10 分钟有效，重发间隔 60 秒，每小时最多 5 次，错误 5 次失效。Redis 原子签发和单次消费，摘要绑定账号、邮箱与当前密码摘要。未知和停用账号与正常账号的公开响应一致。SMTP 未启用时发码返回 503，Redis 挑战不可用返回 503。投递错误与延迟不暴露给请求方。

### R1–R3、C1–C2、L1　后台管理

| 任务 | 必测场景 |
| --- | --- |
| R1 | 角色和权限 code 不可改，系统角色不可禁用或删除，权限定义写入要求系统管理员。授权同时替换权限和菜单，自动补齐菜单祖先，不能超出操作者范围。返回已授权和可授予的两组 ID，任一无效 ID 不能留下部分修改。 |
| R2、R3 | `/menu` 是当前用户树，`/menu/all` 是管理树。保留前端组件路径、隐藏、禁用、外链、缓存、固定页签和子节点。部门根返回树，`/list` 返回平铺。测试权限、菜单、部门自引用、缺父、并发互设父级和删除引用，岗位校验唯一性。 |
| C1 | 按 code 获取带字典项的类型，按原顺序返回项。类型内值冲突、跨类型更新、删除级联都要测。内置配置禁止改键、改类型或删除，5 个保留配置只读，注册开关只接受布尔类型的 `"true"` 或 `"false"`。与 A0 联测关闭注册时的并发请求。 |
| C2 | 创建人取自当前主体，检查公告标题、内容、类型、状态、关键词、分页、详情和删除后的 404。 |
| L1 | 登录成败留登录日志，普通装饰器审计按原行为记录并脱敏，避免重复写事务成功记录。`security` 类操作日志永久保留。普通操作日志及登录日志至少保留 180 天，单删、清理和 `allowedActions` 使用同一规则。`/clean` 返回删除数、截止时间和 `hasMore`，分批清理支持取消与并发跳过锁定行。 |

### F1　文件存储与私有访问

对照 `N/src/modules/content/file/`、`P/file-storage/` 和 [前端上传服务](../web/src/api/services/fileService.ts)。采用独立私有持久卷，不把上传目录直接发布成静态站点。多个 API 实例必须能访问同一份文件，首版按单 API 实例部署验证。

1. 先鉴权、检查操作权限与资源配额，再读取 multipart 到受限临时目录。默认普通上传上限 10 MiB，分片文件总量上限 1 GiB，默认块 8 MiB，块硬上限 20 MiB，每用户最多 10 个未完成会话，有效期 24 小时。默认进程并发 4，磁盘预留 512 MiB。验证 408、413、繁忙 503、`Retry-After` 和断连清理。
2. `check` 按所有者、已验证 SHA-256 和实际大小判断复用。续传以 `file_uploads` 和磁盘上的块为准。用户级锁限制会话数，上传级锁保护写块与合并。验证越权、过期、索引与尾块长度、重复块、哈希不符、重复合并、锁丢失和服务重启。
3. 流式合并校验摘要与大小，同一事务写 `files` 和完成状态。文件落盘与数据库提交之间可能中断，需验证临时文件、孤儿、过期会话和软删文件的补偿回收。保留路径边界和链接检查。调整当前入口固定的 15 秒读、30 秒写超时，使上传与合并按路由执行有界超时，保留普通请求限制。
4. 列表、下载、删除同时校验动作权限及本人所有或 `file:manage-all`。对不可见的文件不暴露存在性。URL 为同源 `/api/file/download/<文件名>`，下载返回实际 MIME、`nosniff`、`private, no-store` 和附件文件名。测试中途取消、无服务器路径泄露、两万条文件稳定分页和私有头像加载。

### M1　邮件

- 密码重置按 `N/src/modules/identity/auth/password-reset.service.ts` 使用受控异步 SMTP 直发。请求不等待 SMTP，不把验证码明文放进持久化任务。关闭 SMTP 后仍注册找回密码接口，发码返回 503。
- 复刻 `P/nest-mail/src/` 的通用直发、生产和消费能力。支持文本、HTML、抄送、密送、Reply-To、TLS、连接限制、超时和可选启动校验。关闭 SMTP 时拒绝通用邮件入队并停用该消费者，调度消费者仍能运行。
- 独立邮件队列默认并发 5，所有 Worker 合计每秒最多 5 个邮件任务，最多尝试 5 次，10 秒为基数的指数退避加抖动。成功保留上限 24 小时或 1000 条，失败 7 天或 5000 条。验证业务键在保留期内去重、按收件人保存投递进度、部分成功后只重试未确认地址。SMTP 接受后、持久化进度前发生崩溃仍有重复风险，需记录边界。

### T0–T3　定时任务与 Asynq

参考 `N/src/modules/system/scheduled-task/`。数据库负责判定任务版本和某次执行是否已完成，Asynq 负责投递。以下是 Go 版适配方案，保留原接口中的 `bullJobId` 和数据库列 `bull_job_id`，值使用可追踪的稳定任务标识。

| 环节 | 实现与测试 |
| --- | --- |
| 定义 | 校验处理器白名单、16 KiB 参数上限、超时、5 或 6 段 Cron 和 IANA 时区。预览默认返回未来 5 次。预览和实际调度共用解析器，以固定时钟对照原结果，覆盖秒级和夏令时切换。更新、启停在请求体带 `expectedVersion`，删除在查询串带版本，竞态冲突 409。 |
| 手动触发 | 需要 UUID `Idempotency-Key`，按 `manual:<用户>:<任务>:<键>` 去重。可手动运行停用的定义。执行快照与 ENQUEUE 事件同事务写入，返回 202。并发同键及删除定义后重试返回原手动记录。 |
| 定时触发 | 按 `scheduled:<任务>:v<版本>:<计划毫秒>` 标识一次执行，用计划时刻而非消费时刻。Go 调度循环在数据库锁下认领到期定义，持久化本次执行、事件和下一次时间。旧版本、停用、删除和重叠执行必须按原条件跳过并可追踪。 |
| 投递与对账 | 定义变更与 UPSERT/REMOVE 事件原子落库。以数据库时间判断是否可投递，outbox 默认每 5 秒取至多 50 条，失败退避，30 秒对账。共用集群锁防旧快照覆盖新变更。处理崩溃后滞留的 PROCESSING 事件、送达但未确认、队列丢失及过期租约。只清理到期且已同步的事件。 |
| 执行与恢复 | 区分 SCHEDULED、MANUAL、RECOVERY。按任务独占，使用租约令牌和心跳，旧持有者不能覆盖新结果。状态包括 QUEUED、RUNNING、SUCCESS、FAILED、SKIPPED。限制任务耗时、输出和错误大小。测试双 Worker、锁连接中断、执行超时与重启恢复。 |
| 历史 | 只清理非手动终态记录。删除详情前同事务持久化执行键墓碑，延迟重投不能重跑。手动终态单删返回 409。覆盖并发清理、超时后的部分批次提交和多页恢复扫描。 |

| 处理器键 | 验收条件 |
| --- | --- |
| `system.health-check` | 调用 H1，服从任务取消和剩余超时。 |
| `scheduler.cleanup-runs` | 默认保留 30 天，走 T2 的终态记录和墓碑逻辑。 |
| `auth.cleanup-sessions` | 默认预览、保留 30 天，分批先清已过期或撤销会话的令牌，再删空会话。保留活动会话的旧令牌用于识别重放。 |
| `audit.cleanup-logs` | 默认预览，最少保留 180 天且保护安全审计。定义写入和手动执行检查相应任务权限与两项日志删除权限，手动任务被消费时重新检查当前账号和权限。 |

<a id="release"></a>
## 7. 测试与交付

### 验收命令

在项目根目录执行，数据库命令和集成测试请先按 [README](../README.md) 配置独立环境。

```sh
make check
make test-race
make test-integration
make test-contract
make test-web-contract
make test-e2e
make build
```

数据库命令包括 `make db-status`、`make db-migrate` 和 `make db-seed`。`make worker` 启动调度和可选邮件消费者，`make snowflake-status` 供运维检查节点。两项清理任务由 `make register-auth-session-cleanup` 和 `make register-log-cleanup` 按需注册。`make check` 覆盖 Go 测试、vet、sqlc vet 和 diff。外部依赖场景由 `make test-integration` 显式启用，该目标在 `server/` 执行 `go test -race -count=1 -v ./...`，覆盖整个 Go 模块。契约测试检查 [CSV 清单](../server/test/contract/routes.csv) 和 Gin 注册表，第四批起默认拒绝任何缺失和意外路由。`make test-e2e` 单独运行进程验收，`make test-web-contract` 使用本地前端依赖验证服务、Zod 和文档一致性。

优先复用已运行的本地 PostgreSQL、Redis 服务。测试为 Go 项目分配独立测试库、Redis 键空间及测试队列、临时文件目录和假 SMTP。测试启动前核验目标库名和环境，禁止对 Nest 库或共享 Redis 做重置。多 Agent 共享测试环境时按任务隔离数据、队列、节点编号和端口。测试期间保持服务运行，最终只关闭本轮自行启动的资源。

### 验收清单

- [x] **数据库**　新库执行迁移和初始化两次，核对 25 表、关键约束、最小权限、管理员登录和持久化发号。参考 `N/src/database/*integration.spec.ts`、`N/test/snowflake-node.integration.ts`。
- [x] **逐接口验证**　按附录的任务、方法、路径、权限、请求、状态、响应建立用例。比较实际 Gin 路由集合与清单。对每个受保护端点测匿名，每个权限端点测缺权限，每组写接口测无效输入和持久化结果。对齐时间、ID 或令牌等动态值的类型和关系，不能直接忽略字段。测试 `POST /api/auth/signin` 仍为 404。
- [x] **跨域回归**　覆盖 `N/test/e2e/` 的 auth、user、password-reset、online-user、security-repair、health、file-privacy、file-pagination、auth-retention-task。使用独立固定样例，按需在隔离环境对照 Nest 响应。原 Jest 测试可能直接访问 Nest 容器或数据库，需移植断言，不能仅替换 base URL。
- [x] **并发与故障**　对照 `N/src/modules/system/tree-concurrency.integration.spec.ts`、`N/src/modules/system/scheduled-task/scheduled-task.reliability.integration.spec.ts`、`N/src/modules/content/file/file-lock-loss.integration.spec.ts` 和 `P/nest-mail/src/mail.integration.spec.ts`。执行竞态测试、并发刷新、权限变更、上传中断、队列断连重投、数据库超时与恢复。确认大列表有界分页，上传不会整文件读入内存。
- [x] **前端契约**　核对 [现有服务目录](../web/src/api/services/) 的登录、静默刷新、动态菜单、角色分配、私有头像、在线分页、配置与手动任务。`/user/tokenExpired` 属于前端演示，不增加后端接口。已验证本地契约、服务映射与 TypeScript 类型。[W1](progress/W1.md) 已独立通过浏览器业务验收。
- [x] **部署**　X2 更新 API 和 Worker 镜像、Redis 持久化、文件卷、一次性迁移与初始化、独立 Snowflake 节点、时区数据、TLS 根证书和健康检查。按「依赖就绪 → 迁移 → 条件初始化 → API 与 Worker」启动。演练重启、备份恢复、停机及兼容版本回退，验证文件、排队任务和会话状态。按[雪花 ID 方案](snowflake-plan.md)演练主库切换，确认旧主库已隔离、节点预留上限未倒退。
- [x] **签收**　主 Agent 留存命令、环境、通过及跳过项、接口差异和未解决问题。101 条路由均有验证证据，权限和状态码匹配，4 个处理器可运行，所有必选任务完成后才能标记后端迁移完成。

<a id="routes"></a>
## 附录　101 条 HTTP 路由与任务对应表

按 Nest Controller 声明逐条核对。路径已包含默认 `/api`，参数沿用 `:id` 形式。「公开」只表示跳过 Bearer 验证，仍执行该接口的其他检查。「登录」表示仅要求有效 Bearer。其余为登录后还必须具备的权限码，资源归属、事务内授权和限流规则见正文。

请求列给出 `P/shared/src/index.ts` 的 schema 名，省略统一的 `Schema` 后缀。`?` 表示查询参数，其他默认是 JSON 请求体，路径参数已在路径中列出。响应列表示成功时的 `data`，省略 `ResponseSchema` 后缀，`[]` 表示数组，`Page<T>` 表示分页。410 行表示旧接口通过鉴权后的固定结果，下载直接返回文件流。

校验总数为 **GET 42、POST 24、PUT 16、DELETE 19**。其中 **11 条公开、5 条仅登录、85 条带权限码**。正常业务路径与已退役路径合计 **200 × 80、201 × 18、202 × 1、410 × 2**。健康异常、未授权、冲突及其他错误另测。

### H1　首页与探针（5）

对照 `N/src/app.controller.ts`、`N/src/modules/health/health.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `GET /api` | 登录 | — | 200 | `string` |
| `GET /api/health` | 公开 | — | 200 | `Health` |
| `GET /api/health/liveness` | 公开 | — | 200 | `Liveness` |
| `GET /api/health/snowflake` | 公开 | — | 200 | `SnowflakeHealth` |
| `GET /api/health/readiness` | 公开 | — | 200 | `Health` |

### A1　登录与资料（8）

对照 `N/src/modules/identity/auth/auth.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/auth/register` | 公开 | `register` | 201 | `User` |
| `POST /api/auth/signup` | 公开 | `register` | 201 | `User` |
| `POST /api/auth/login` | 公开 | `login` | 200 | `Auth` |
| `POST /api/auth/refresh` | 公开 | `refreshToken Cookie` | 200 | `Token` |
| `GET /api/auth/me` | 登录 | `?currentUserQuery` | 200 | `CurrentUser` |
| `PUT /api/auth/me` | 登录 | `updateProfile` | 200 | `User` |
| `PUT /api/auth/password` | 登录 | `changePassword` | 200 | `null` |
| `POST /api/auth/logout` | 公开 | `Cookie / Bearer` | 200 | `null` |

### A2　用户与在线会话（9）

对照 `N/src/modules/identity/user/user.controller.ts`、`N/src/modules/identity/online-user/online-user.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/users` | `user:create` | `createUser` | 201 | `User` |
| `GET /api/users` | `user:view` | `?pagination` | 200 | `Page<User>` |
| `GET /api/users/:id` | `user:view` | — | 200 | `User` |
| `PUT /api/users/:id` | `user:update` | `updateUser` | 200 | `User` |
| `PUT /api/users/:id/password` | `user:reset-password` | `resetPassword` | 200 | `null` |
| `DELETE /api/users/:id` | `user:delete` | — | 200 | `null` |
| `GET /api/online-user` | `online:view` | — | 410 | `已退役` |
| `GET /api/online-user/page` | `online:view` | `?onlineUserPageQuery` | 200 | `Page<OnlineUser>` |
| `DELETE /api/online-user/:sessionId` | `online:kickout` | — | 200 | `Message` |

### A3　邮件重置（2）

对照 `N/src/modules/identity/auth/password-reset.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/auth/password-reset/code` | 公开 | `requestPasswordResetCode` | 200 | `null` |
| `POST /api/auth/password-reset` | 公开 | `resetPasswordByEmail` | 200 | `null` |

### R1　角色和权限（12）

对照 `N/src/modules/system/role/role.controller.ts`、`N/src/modules/system/permission/permission.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/role` | `role:create` | `createRole` | 201 | `Role` |
| `GET /api/role` | `role:view` | — | 200 | `Role[]` |
| `GET /api/role/:id/access` | `role:view` | — | 200 | `RoleAccess` |
| `PUT /api/role/:id/access` | `role:assign-access` | `roleAccess` | 200 | `RoleAccess` |
| `GET /api/role/:id` | `role:view` | — | 200 | `Role` |
| `PUT /api/role/:id` | `role:update` | `updateRole` | 200 | `Role` |
| `DELETE /api/role/:id` | `role:delete` | — | 200 | `null` |
| `POST /api/permission` | `permission:create` | `createPermission` | 201 | `Permission` |
| `GET /api/permission` | `permission:view` | — | 200 | `Permission[]` |
| `GET /api/permission/:id` | `permission:view` | — | 200 | `Permission` |
| `PUT /api/permission/:id` | `permission:update` | `updatePermission` | 200 | `Permission` |
| `DELETE /api/permission/:id` | `permission:delete` | — | 200 | `null` |

### R2　菜单（6）

对照 `N/src/modules/system/menu/menu.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `GET /api/menu` | 登录 | — | 200 | `Menu[]` |
| `GET /api/menu/all` | `menu:view` | — | 200 | `Menu[]` |
| `POST /api/menu` | `menu:create` | `createMenu` | 201 | `Menu` |
| `GET /api/menu/:id` | `menu:view` | — | 200 | `Menu` |
| `PUT /api/menu/:id` | `menu:update` | `updateMenu` | 200 | `Menu` |
| `DELETE /api/menu/:id` | `menu:delete` | — | 200 | `null` |

### R3　部门和岗位（11）

对照 `N/src/modules/system/department/department.controller.ts`、`N/src/modules/system/position/position.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/department` | `dept:create` | `createDepartment` | 201 | `Department` |
| `GET /api/department` | `dept:view` | — | 200 | `Department[]` |
| `GET /api/department/list` | `dept:view` | — | 200 | `Department[]` |
| `GET /api/department/:id` | `dept:view` | — | 200 | `Department` |
| `PUT /api/department/:id` | `dept:update` | `updateDepartment` | 200 | `Department` |
| `DELETE /api/department/:id` | `dept:delete` | — | 200 | `null` |
| `POST /api/position` | `position:create` | `createPosition` | 201 | `Position` |
| `GET /api/position` | `position:view` | — | 200 | `Position[]` |
| `GET /api/position/:id` | `position:view` | — | 200 | `Position` |
| `PUT /api/position/:id` | `position:update` | `updatePosition` | 200 | `Position` |
| `DELETE /api/position/:id` | `position:delete` | — | 200 | `null` |

### C1　字典和配置（16）

对照 `N/src/modules/settings/dictionary/dictionary.controller.ts`、`N/src/modules/settings/sys-config/sys-config.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/dictionary/type` | `dict:create` | `createDictType` | 201 | `DictType` |
| `GET /api/dictionary/type` | `dict:view` | — | 200 | `DictType[]` |
| `GET /api/dictionary/type/:id` | `dict:view` | — | 200 | `DictType` |
| `PUT /api/dictionary/type/:id` | `dict:update` | `updateDictType` | 200 | `DictType` |
| `DELETE /api/dictionary/type/:id` | `dict:delete` | — | 200 | `null` |
| `GET /api/dictionary/code/:code` | `dict:view` | — | 200 | `DictType` |
| `POST /api/dictionary/item` | `dict:create` | `createDictItem` | 201 | `DictItem` |
| `GET /api/dictionary/item/type/:typeId` | `dict:view` | — | 200 | `DictItem[]` |
| `PUT /api/dictionary/item/:id` | `dict:update` | `updateDictItem` | 200 | `DictItem` |
| `DELETE /api/dictionary/item/:id` | `dict:delete` | — | 200 | `null` |
| `POST /api/sys-config` | `config:update` | `createSysConfig` | 201 | `SysConfig` |
| `GET /api/sys-config` | `config:view` | — | 200 | `SysConfig[]` |
| `GET /api/sys-config/key/:key` | `config:view` | — | 200 | `SysConfig` |
| `GET /api/sys-config/:id` | `config:view` | — | 200 | `SysConfig` |
| `PUT /api/sys-config/:id` | `config:update` | `updateSysConfig` | 200 | `SysConfig` |
| `DELETE /api/sys-config/:id` | `config:update` | — | 200 | `null` |

### C2　公告（5）

对照 `N/src/modules/content/notice/notice.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/notice` | `notice:create` | `createNotice` | 201 | `Notice` |
| `GET /api/notice` | `notice:view` | `?pagination` | 200 | `Page<Notice>` |
| `GET /api/notice/:id` | `notice:view` | — | 200 | `Notice` |
| `PUT /api/notice/:id` | `notice:update` | `updateNotice` | 200 | `Notice` |
| `DELETE /api/notice/:id` | `notice:delete` | — | 200 | `null` |

### L1　审计（6）

对照 `N/src/modules/audit/login-log/login-log.controller.ts`、`N/src/modules/audit/operation-log/operation-log.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `GET /api/login-log` | `login-log:view` | `?pagination` | 200 | `Page<LoginLog>` |
| `DELETE /api/login-log/clean` | `login-log:delete` | — | 200 | `LogCleanup` |
| `DELETE /api/login-log/:id` | `login-log:delete` | — | 200 | `null` |
| `GET /api/operation-log` | `operation-log:view` | `?pagination` | 200 | `Page<OperationLog>` |
| `DELETE /api/operation-log/clean` | `operation-log:delete` | — | 200 | `LogCleanup` |
| `DELETE /api/operation-log/:id` | `operation-log:delete` | — | 200 | `null` |

### F1　文件（8）

对照 `N/src/modules/content/file/file.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `POST /api/file/upload/check` | `file:upload` | `checkFile` | 201 | `CheckFile` |
| `POST /api/file/upload/chunk` | `file:upload` | `multipart: file + uploadChunk` | 201 | `UploadChunk` |
| `POST /api/file/upload/merge` | `file:upload` | `mergeChunks` | 201 | `File` |
| `POST /api/file/upload` | `file:upload` | `multipart: file` | 201 | `File` |
| `GET /api/file/download/:fileName` | `file:view` | — | 200 | `文件流` |
| `GET /api/file/page` | `file:view` | `?filePageQuery` | 200 | `Page<File>` |
| `GET /api/file` | `file:view` | — | 410 | `已退役` |
| `DELETE /api/file/:id` | `file:delete` | — | 200 | `null` |

### T1　任务定义与触发（9）

对照 `N/src/modules/system/scheduled-task/scheduled-task.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `GET /api/scheduled-task/handlers` | `scheduled-task:view` | — | 200 | `ScheduledTaskHandlerMetadata[]` |
| `POST /api/scheduled-task/preview` | `scheduled-task:view` | `scheduledTaskPreview` | 201 | `ScheduledTaskPreview` |
| `GET /api/scheduled-task` | `scheduled-task:view` | `?scheduledTaskListQuery` | 200 | `Page<ScheduledTask>` |
| `GET /api/scheduled-task/:id` | `scheduled-task:view` | — | 200 | `ScheduledTask` |
| `POST /api/scheduled-task` | `scheduled-task:create` | `createScheduledTask` | 201 | `ScheduledTask` |
| `PUT /api/scheduled-task/:id` | `scheduled-task:update` | `updateScheduledTask` | 200 | `ScheduledTask` |
| `PUT /api/scheduled-task/:id/status` | `scheduled-task:update` | `updateScheduledTaskStatus` | 200 | `ScheduledTask` |
| `POST /api/scheduled-task/:id/run` | `scheduled-task:run` | `Idempotency-Key` | 202 | `ScheduledTaskRun` |
| `DELETE /api/scheduled-task/:id` | `scheduled-task:delete` | `?scheduledTaskVersion` | 200 | `null` |

### T2　运行记录（4）

对照 `N/src/modules/system/scheduled-task/scheduled-task-run.controller.ts`。

| 方法与路径 | 访问要求 | 请求 | HTTP | 响应 |
| --- | --- | --- | ---: | --- |
| `GET /api/scheduled-task-run` | `scheduled-task-run:view` | `?scheduledTaskRunListQuery` | 200 | `Page<ScheduledTaskRun>` |
| `GET /api/scheduled-task-run/:id` | `scheduled-task-run:view` | — | 200 | `ScheduledTaskRun` |
| `DELETE /api/scheduled-task-run/clean` | `scheduled-task-run:delete` | — | 200 | `number` |
| `DELETE /api/scheduled-task-run/:id` | `scheduled-task-run:delete` | — | 200 | `null` |
