.DEFAULT_GOAL := help

# 在 server/ 下执行，让 mise 读取该目录的 .tool-versions。
RUN := $(if $(shell command -v mise 2>/dev/null),mise exec --)
GO ?= $(RUN) go
AIR ?= $(RUN) air
SQLC ?= $(RUN) sqlc
PNPM ?= pnpm
API_URL ?= http://127.0.0.1:3000

.PHONY: help init dev worker build clean health ready
.PHONY: db-seed snowflake-status register-auth-session-cleanup register-log-cleanup
.PHONY: test test-race vet fmt tidy sqlc sqlc-check check
.PHONY: db-status db-migrate test-contract test-integration test-e2e test-browser require-test-env
.PHONY: openapi test-web-contract
.PHONY: web-install web-dev web-check web-build web-preview
.PHONY: deploy-init image-offline up down ps logs

help: ## 查看可用命令
	@awk 'BEGIN {print "在项目根目录执行 make <命令>"} \
		/^##@ / {printf "\n%s\n", substr($$0, 5)} \
		/^[a-z0-9-]+:.*## / {split($$0, a, ":"); sub(/^.*## /, ""); printf "  %-16s %s\n", a[1], $$0}' Makefile

##@ 后端开发
init: server/.env ## 初始化后端配置并下载 Go 依赖
	@if command -v mise >/dev/null 2>&1; then cd server && mise install; fi
	cd server && $(GO) mod download

server/.env deploy/.env: %: %.example
	@if [ ! -e "$@" ]; then umask 077 && cp "$<" "$@"; fi

dev: ## 用 Air 热重载 Go API，可与 web-dev 并行启动
	cd server && $(AIR) -c .air.api.toml

worker: ## 用 Air 热重载调度 Worker，按 SMTP 配置消费邮件
	cd server && $(AIR) -c .air.worker.toml

build: ## 编译 API、Worker、迁移、初始化和节点管理命令到 server/bin/
	cd server && $(GO) build -o bin/ ./cmd/...

clean: ## 仅移除后端编译产物
	rm -f server/bin/api server/bin/worker server/bin/migrate server/bin/seed server/bin/snowflake

health: ## 检查 API 存活状态
	@curl -fsS --max-time 5 -w '\n' "$(API_URL)/api/health/liveness"

ready: ## 检查数据库、Redis 和 Snowflake 就绪状态
	@curl -fsS --max-time 5 -w '\n' "$(API_URL)/api/health/readiness"

##@ 后端测试与代码生成
check: test vet sqlc-check ## 执行测试、静态检查和 SQL 校验

test: ## 运行 Go 测试
	cd server && $(GO) test ./...

test-race: ## 运行 Go 竞态测试
	cd server && $(GO) test -race ./...

test-contract: ## 核对 101 条路由与 100 个 OpenAPI 操作
	cd server && $(GO) test -count=1 -v ./test/contract

require-test-env:
	@test -n "$$GO_WEB_TEST_DATABASE_URL" && test -n "$$GO_WEB_TEST_REDIS_ADDR" && test -n "$$GO_WEB_TEST_REDIS_DB" && test -n "$$GO_WEB_TEST_ASYNQ_REDIS_DB" && test "$$GO_WEB_TEST_REDIS_DB" != "$$GO_WEB_TEST_ASYNQ_REDIS_DB" || { echo "请按 README 设置独立的 PostgreSQL 测试库和两个不同的 Redis 测试库" >&2; exit 1; }

test-e2e: require-test-env ## 启动真实 API 和 Worker，验证 101 条路由与任务执行
	@$(MAKE) build
	cd server && GO_WEB_TEST_BIN="$(CURDIR)/server/bin" $(GO) test -race -count=1 -v ./internal/app ./test/e2e

test-browser: require-test-env ## 用本机 Chrome 验证隔离环境中的管理端业务流程
	@$(MAKE) build
	cd server && GO_WEB_TEST_BIN="$(CURDIR)/server/bin" $(GO) test -tags=browser -count=1 -v ./test/e2e -run '^TestBrowser$$'

test-integration: require-test-env ## 在显式指定的隔离 PostgreSQL 和 Redis 测试库运行集成测试
	@$(MAKE) build
	cd server && GO_WEB_TEST_BIN="$(CURDIR)/server/bin" $(GO) test -race -count=1 -v ./...

db-status: ## 只读查看当前库的 Goose 迁移状态
	cd server && $(GO) run ./cmd/migrate status

db-migrate: ## 升级独立库（GO_WEB_MIGRATION_DATABASE 必须与目标数据库同名）
	cd server && $(GO) run ./cmd/migrate up

db-seed: ## 空库初始化，已有数据仅按需同步权限
	cd server && $(GO) run ./cmd/seed

register-auth-session-cleanup: ## 注册停用的会话清理任务
register-log-cleanup: ## 注册停用的日志清理任务
register-auth-session-cleanup register-log-cleanup:
	cd server && $(GO) run ./cmd/seed $@

snowflake-status: ## 只读显示节点状态和恢复令牌（仅限运维）
	cd server && $(GO) run ./cmd/snowflake status

vet: ## 运行 go vet
	cd server && $(GO) vet ./...

fmt: ## 格式化 Go 代码
	cd server && $(GO) fmt ./...

tidy: ## 整理 Go 模块依赖
	cd server && $(GO) mod tidy

sqlc: ## 从 SQL 生成 pgx 查询代码
	cd server && $(SQLC) generate

sqlc-check: ## 检查 SQL 和生成代码的一致性
	cd server && $(SQLC) vet
	cd server && $(SQLC) diff

##@ 前端与 OpenAPI
openapi: ## 根据前端 Zod 契约和路由清单更新 OpenAPI（需要 web 依赖）
	node server/openapi/generate.mjs

test-web-contract: ## 检查 OpenAPI 是否过期，验证前端服务和 Zod 契约
	node --test server/test/contract/frontend.test.mjs web/tests/*.test.mjs

web-install: ## 安装前端依赖
	cd web && $(PNPM) install

web-dev: ## 启动 Vite 开发服务器
	cd web && $(PNPM) run dev

web-check: ## 检查前端 TypeScript 类型
	cd web && $(PNPM) run check

web-build: ## 构建前端到 web/dist
	cd web && $(PNPM) run build

web-preview: ## 在 127.0.0.1:4173 静态预览已有的 web/dist
	@test -f web/dist/index.html || { echo "缺少 web/dist，请先执行 make web-build" >&2; exit 1; }
	python3 -m http.server 4173 --bind 127.0.0.1 --directory web/dist

##@ Docker Compose
deploy-init: deploy/.env ## 初始化独立部署配置，保留已有文件
	@echo "启动前请在 deploy/.env 中分别设置 POSTGRES_PASSWORD 和 RUNTIME_DB_PASSWORD。"

GO_WEB_IMAGE ?= go-web-server:local
image-offline: ## 从本机 Go 模块缓存和已有基础镜像构建，GO_WEB_IMAGE 指定本地标签
	@set -eu; context=$$(mktemp -d); trap 'rm -rf "$$context"' EXIT; \
	cd server; cp -R cmd internal db openapi go.mod go.sum "$$context/"; \
	GOPROXY=off $(GO) mod verify; GOPROXY=off $(GO) mod vendor -o "$$context/vendor"; \
	docker build --network=none --build-arg DEPS=vendored -t "$(GO_WEB_IMAGE)" -f ../deploy/Dockerfile "$$context"

up: ## 迁移并启动 API 与 Worker，首次初始化加 SEED=1，使用预构建镜像加 BUILD=0
ifneq ($(BUILD),0)
	cd deploy && docker compose build api
endif
	cd deploy && docker compose up -d --wait postgres redis
	cd deploy && docker compose run --rm -T --no-deps migrate up
	cd deploy && docker compose run --rm -T --no-deps grants < runtime.sql
ifeq ($(SEED),1)
	cd deploy && docker compose run --rm -T --no-deps seed
endif
	cd deploy && docker compose up -d --wait --no-build api worker

down: ## 停止 Compose 服务，保留数据库卷
	cd deploy && docker compose down

ps: ## 查看 Compose 服务状态
	cd deploy && docker compose ps

logs: ## 持续查看 Compose 日志
	cd deploy && docker compose logs -f --tail=100
