# go-web

[后端实现计划与多 Agent 任务表](docs/backend-implementation-plan.md) · [第一批验收](docs/progress/P0.md) · [第二批验收](docs/progress/batch2.md) · [第三批验收](docs/progress/batch3.md) · [第四批前专项修复](docs/progress/pre-batch4.md) · [101 条目标路由](server/test/contract/routes.csv)

前三批已完成 17/27 项后端任务，已接入 58/101 条目标路由。可以初始化管理员、登录和刷新会话、获取个人资料与授权、管理角色、权限、部门、岗位、字典和系统配置，以及查询与清理日志。用户管理、菜单管理等其余 43 条路由留到第四批。

| 目录 | 用途 |
| --- | --- |
| `deploy/` | API、迁移命令及可选的 PostgreSQL 18 和 Redis 开发环境 |
| `server/` | Go、Gin、sqlc 和 pgx v5 后端 |
| `web/` | 现有前端，Vite 将 `/api` 请求代理到 `http://localhost:3000` |

## 在根目录用 Make 开发

全部命令都在项目根目录执行。运行 `make` 或 `make help` 可查看命令清单。

```sh
make init
# 先创建 Go 专用空库，在 server/.env 中配置连接、迁移库名及 Redis
make db-status
make db-migrate
make db-status
make db-seed
make dev
```

`make init` 只在缺少 `server/.env` 时复制示例，随后下载 Go 依赖。若已安装 mise，它会按 `server/.tool-versions` 准备 Go 1.25.12 和 sqlc 1.31.1。未使用 mise 时，Make 直接调用 PATH 中的工具。仓库包含生成代码，运行 API 只需要 Go。

`make dev` 在前台运行 API，按 Ctrl+C 停止。默认监听 `127.0.0.1:3000`，可通过 `HTTP_ADDR` 修改。数据库可使用 `PG*` 变量或 `DATABASE_URL`，进程环境变量优先于文件中的同名配置。API 启动时需要连接 PostgreSQL 并领取发号节点，首次启动前须完成迁移。

在另一个终端里检查服务。

```sh
make health
make ready
# 自定义地址时，例如
make ready API_URL=http://127.0.0.1:8080
```

- `make health` 请求 `GET /api/health/liveness`，只检查 HTTP 服务是否存活。
- `make ready` 和 Compose 健康检查请求 `GET /api/health/readiness`，与 `GET /api/health` 一样检查数据库、Redis 读写和 Snowflake。任一依赖不可用会返回 503，`data.services` 给出各项状态。
- `GET /api/health/snowflake` 只读发号状态。四条健康路由均公开，跳过业务限流。
- Go 扩展 `GET /api/ready` 保留原有数据库探针及响应，超时为 2 秒。

### 数据库、缓存和日志

- 参照 [后端环境样例](server/.env.example)。使用独立的 PostgreSQL 空库，例如 `go_web`。不要配置 Nest 库。迁移账户需要目标 schema 的建表权限。使用 `DATABASE_URL` 时也要把 `GO_WEB_MIGRATION_DATABASE` 设为实际目标库名。
- `make db-status` 只读查询迁移状态。`make db-migrate` 仅在实际库名与迁移目标一致时执行 Goose 升级。应用启动不会自动升级数据库或填入初始数据。
- 给 Go 业务和 Asynq 各分配独立 Redis 逻辑库，`REDIS_DB` 和 `ASYNQ_REDIS_DB` 必须不同。按实际占用情况修改示例值，项目之间使用独立的 `REDIS_PREFIX`。业务限流、登录和就绪检查使用业务 Redis。
- 默认只写控制台日志。设置 `LOG_DIR=logs` 可开启文件轮转。登录计数清理和审计写入失败日志沿用请求的 `traceId`。
- `TRUST_PROXY_CIDRS` 默认为空。仅对可信代理解析 `X-Forwarded-For`，忽略单独的 `X-Real-IP`。
- `CORS_ORIGINS` 未设置时默认 `*`，不允许跨域携带凭据。显式留空时不允许任何跨域来源。跨域发送 Cookie 时请用逗号分隔列出受信任的前端来源。

### 初始化管理员与清理任务

`make db-seed` 在用户、角色、菜单和权限四张表均为空时初始化组织、管理员、授权、字典、配置和公告。开发环境默认管理员为 `super_admin`，邮箱为 `superadmin@example.com`。首次执行前可以用 `SEED_SUPER_ADMIN_USERNAME`、`SEED_SUPER_ADMIN_EMAIL` 和 `SEED_SUPER_ADMIN_PASSWORD` 设置自己的凭据。用户名限 3–50 位英文字母、数字、下划线或连字符。开发环境默认创建演示资料，可用 `SEED_CREATE_DEMO_USERS=false` 关闭。

生产环境请显式设置 `APP_ENV=production`。首次初始化必须提供管理员邮箱和至少 16 个字符的密码，禁止创建演示账户，自助注册默认关闭。密码写入模式 `PASSWORD_HASH_WRITE_MODE` 默认 `legacy`（bcrypt），可改为 `scrypt-v1`。两种模式均能验证两种格式。已有核心数据时只升级安全、文件和定时任务权限及相应菜单。默认授权仅随权限首次内置或任务菜单首次创建写入，重跑保留已有密码和人工撤权。详见[初始化说明](docs/progress/B7.md)。

`make register-auth-session-cleanup` 和 `make register-log-cleanup` 分别注册会话、日志清理定义。任务默认停用且仅预演，保留期分别为 30 天和 180 天。重复注册保留已有设置。自动调度与消费在 T3 接入，详见[调度公共能力](docs/progress/T0.md)。

### 发号节点与恢复

API、Worker 和 seed 分别默认使用节点 `(1,1)`、`(1,2)`、`(1,3)`。生产环境按进程指定唯一的 `SNOWFLAKE_DATACENTER_ID` 和 `SNOWFLAKE_WORKER_ID` 组合，两项范围均为 0–31。收到 SIGTERM 或 Ctrl+C 后，API 停止接收新请求。现有请求有 30 秒完成，随后会收到取消通知。进程等待处理器收尾后才释放发号节点和连接。Compose 为 API 预留 90 秒停机时间。

`make snowflake-status` 只读查看节点。输出中的所有者令牌仅供运维使用。异常退出后，确认原进程已经停止，再在 `server/` 执行 `mise exec -- go run ./cmd/snowflake recover --datacenter 1 --worker 1 --owner-token <uuid> --confirm-owner-stopped`，替换为实际节点和令牌。恢复保留预留时间上限。详见[发号与恢复说明](docs/progress/B4.md)。

### 邮件 Worker

SMTP 默认关闭，此时 `make worker` 正常退出。启用时设置 `SMTP_ENABLED=true`、`SMTP_HOST` 和 `SMTP_FROM_EMAIL`，如需认证请同时设置用户名和密码。按邮件服务配置 TLS、超时和 `SMTP_VERIFY_ON_STARTUP`。另开终端运行 `make worker`，与 API 共用数据库、Redis 配置及前缀，分别领取发号节点。

邮件队列只重试尚未确认的地址。SMTP 已接受但队列未保存状态时仍有重复投递的可能。密码重置验证码使用进程内发送器，相关 HTTP 接口在 A3 接入。详见[邮件说明](docs/progress/M1.md)。

## 登录与会话

生产 API 启动前，在运行环境中分别设置 `JWT_SECRET` 和 `JWT_REFRESH_SECRET`，两者必须不同且各至少 32 字节。可分别用 `openssl rand -hex 32` 生成。开发和测试环境中，留空的密钥由进程随机生成，重启后对应令牌失效。多实例部署应共用同一组稳定的密钥。启动 seed、Worker 无需这两个密钥。

向 `POST /api/auth/login` 提交 JSON，提供 `username` 或 `email`，以及 `password`。使用返回的 `data.accessToken` 作为 Bearer 凭据请求 `GET /api/auth/me?includeAccess=true` 获取资料、角色、权限和菜单。默认令牌有效期 15 分钟。带上 HttpOnly Cookie 请求 `POST /api/auth/refresh` 轮换凭据，客户端需保存新的 Cookie。重复使用旧刷新凭据会撤销该会话。生产环境需通过 HTTPS 传递 Secure Cookie。退出使用 `POST /api/auth/logout`。

刷新默认有效 7 天，`REFRESH_TOKEN_EXPIRATION_MODE` 支持 `sliding` 和 `fixed`。开启 `LOGIN_SINGLE_SIGN_ON=true` 后，新登录会撤销同一账号的旧会话。详见[登录与会话说明](docs/progress/A1.md)。

## 后端目录

| 服务端目录 | 用途 |
| --- | --- |
| `server/cmd/` | API、邮件 Worker、迁移、初始化及发号运维命令入口 |
| `server/internal/app/`、`server/internal/api/` | 运行时装配、路由注册与公共中间件 |
| [server/internal/modules/](server/internal/modules/) | `iam/` 管理身份与访问，`organization/` 管理部门与岗位，`system/` 管理字典与配置。审计、首页和调度分别放在 `audit/`、`home/`、`scheduler/` |
| `server/internal/platform/` | 配置、数据库连接、缓存、日志、队列、邮件、发号和健康检查等基础设施 |
| `server/internal/shared/` | HTTP 工具、后台表单校验、授权、身份、密码和审计写入等共享能力 |
| `server/db/`、`server/internal/db/` | SQL 迁移与查询、sqlc 生成的 Go 代码 |
| `server/internal/seed/`、`server/internal/testutil/` | 初始化实现与 Go 测试辅助 |
| `server/test/contract/` | 目标路由清单与 HTTP 契约测试 |

业务模块按需用 `routes.go` 注册路由、`http.go` 处理请求、`service.go` 实现业务逻辑、`types.go` 定义共享类型、`validate.go` 集中校验。单元测试与源码文件同名并加 `_test.go` 后缀，集成测试用 `integration_test.go` 或 `<主题>_integration_test.go`。新增模块遵循[目录归属](docs/backend-implementation-plan.md#coordination)及[文件命名与依赖约定](docs/backend-implementation-plan.md#module-conventions)。

## 后端常用命令

| 命令 | 用途 |
| --- | --- |
| `make check` | 依次执行 Go 测试、`go vet`、`sqlc vet` 和 `sqlc diff` |
| `make test` / `make test-race` | 运行普通测试或竞态测试 |
| `make fmt` / `make tidy` | 格式化 Go 文件或整理模块依赖 |
| `make sqlc` | 更新 `server/internal/db/` 下的生成代码 |
| `make build` / `make clean` | 编译或移除 `server/bin/` 中的 api、worker、migrate、seed 和 snowflake |
| `make test-contract` | 对比 Gin 注册表与目标路由，运行 HTTP 样例 |
| `make test-integration` | 在显式指定的隔离环境中运行带竞态检测的 PostgreSQL 和 Redis 测试 |

后端入口位于 `server/cmd/api/`，路由在 `server/internal/app/http.go` 装配，公共中间件位于 `server/internal/api/`。修改 `server/db/migrations/` 或 `server/db/queries/` 后，执行 `make sqlc` 和 `make check`，将生成代码与 SQL 一起提交。sqlc 只生成 Go 代码，数据库结构变更需另行执行。

### 集成测试

复用已有 PostgreSQL 和 Redis。测试库名应含 `test`，账户需要在该库创建 schema 的权限。以下为无密码本地环境示例，请替换成专用测试库的连接和两个可用的测试 DB 编号。有密码时通过本机环境注入连接凭据和 `GO_WEB_TEST_REDIS_PASSWORD`。测试从当前 shell 读取这些变量，不会自动加载 `server/.env`。

```sh
export GO_WEB_TEST_DATABASE_URL='postgres://postgres@127.0.0.1:5432/go_web_batch1_test?sslmode=disable'
export GO_WEB_TEST_REDIS_ADDR=127.0.0.1:6379
export GO_WEB_TEST_REDIS_DB=9
export GO_WEB_TEST_ASYNQ_REDIS_DB=10
make test-integration
```

数据库测试创建并清理随机 schema，缓存及队列使用随机前缀。假 SMTP 只监听本机临时端口。集成测试先编译命令，再在 `server/` 执行 `go test -race -count=1 -v ./...`，覆盖整个 Go 模块，包括初始化、节点领取与回收、队列和真实进程启停。[进程测试](server/internal/app/http_test.go) 用初始管理员和新注册用户逐条验证第三批 58 条路由及授权限制。未配置时普通测试跳过外部依赖场景，`make test-integration` 会明确报错。`make test-contract` 当前会报告尚未接入的路由，已完成批次缺少路由或存在意外路由都会导致失败。最终验收用 `GO_WEB_CONTRACT_STRICT=1 make test-contract` 要求无缺项，业务语义仍需单独测试。

## 前端

用 `make web-preview` 可通过 Python 3 在 [127.0.0.1:4173](http://127.0.0.1:4173/) 查看已有的 `web/dist` 静态文件。该预览不提供热更新或 API 代理。

前端使用 Node.js 24 和 pnpm 10.8.0。在仓库根目录运行 `make web-install` 安装依赖，使用 `make web-dev` 启动 Vite，使用 `make web-check` 和 `make web-build` 检查类型和构建。构建前端镜像时使用 `web/` 作为构建上下文，例如 `docker build -t go-web-frontend web`。

接口类型和 Zod 校验规则位于 [web/src/types/contracts/](web/src/types/contracts/)。按业务模块维护请求、响应及校验规则，通用字段和分页定义放在 `common.ts`。前端通过 `#/contracts/模块名` 导入，纯类型使用 `import type`。运行 `pnpm --dir web test` 验证校验规则。

## 可选的 Docker Compose 启动方式

如果需要独立的开发库，先停止占用 3000 端口的本地 API。部署配置与 `server/.env` 分开管理。

```sh
make deploy-init
# 修改 deploy/.env 中的 POSTGRES_PASSWORD
docker compose -f deploy/compose.yaml --env-file deploy/.env run --rm --build migrate status
docker compose -f deploy/compose.yaml --env-file deploy/.env run --rm migrate up
# 可选，仅用于独立的本地开发库，默认包含演示资料
docker compose -f deploy/compose.yaml --env-file deploy/.env run --rm --build seed
make up
make ps
make logs
```

Compose 默认启动 API、PostgreSQL 和 Redis，迁移命令通过 `tools` 配置单独运行。API 的容器地址为 `api:3100`，宿主机通过 `127.0.0.1:3000` 访问。数据库和 Redis 使用独立卷，仅在 Compose 网络内提供服务。运行 `make down` 会保留数据卷。

可执行 `docker compose -f deploy/compose.yaml --env-file deploy/.env run --rm --build snowflake status` 检查节点。Compose 仅将 SMTP 配置传给 API，默认关闭。当前 Compose 不会自动初始化或启动邮件 Worker。
