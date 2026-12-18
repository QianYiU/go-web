.DEFAULT_GOAL := help

# 在 server/ 下执行，让 mise 读取该目录的 .tool-versions。
RUN := $(if $(shell command -v mise 2>/dev/null),mise exec --)
GO ?= $(RUN) go
SQLC ?= $(RUN) sqlc
PNPM ?= pnpm
API_URL ?= http://127.0.0.1:3000

.PHONY: help init dev worker build clean health ready
.PHONY: db-seed snowflake-status register-auth-session-cleanup register-log-cleanup
.PHONY: test test-race vet fmt tidy sqlc sqlc-check check
.PHONY: db-status db-migrate test-contract test-integration
.PHONY: web-install web-dev web-check web-build web-preview
.PHONY: deploy-init up down ps logs

help: ## 查看可用命令
	@awk 'BEGIN {print "在项目根目录执行 make <命令>"} \
		/^##@ / {printf "\n%s\n", substr($$0, 5)} \
		/^[a-z-]+:.*## / {split($$0, a, ":"); sub(/^.*## /, ""); printf "  %-16s %s\n", a[1], $$0}' Makefile

##@ 后端开发
init: server/.env ## 初始化后端配置并下载 Go 依赖
	@if command -v mise >/dev/null 2>&1; then cd server && mise install go sqlc; fi
	cd server && $(GO) mod download

server/.env deploy/.env: %: %.example
	@if [ ! -e "$@" ]; then umask 077 && cp "$<" "$@"; fi

dev: ## 启动 Go API，按 Ctrl+C 停止
	cd server && $(GO) run ./cmd/api

worker: ## 启动邮件 Worker（需开启 SMTP）
	cd server && $(GO) run ./cmd/worker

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

test-contract: ## 比对已注册路由和 101 条目标接口，报告未接入的路由
	cd server && $(GO) test -count=1 -v ./test/contract

test-integration: ## 在显式指定的隔离 PostgreSQL 和 Redis 测试库运行集成测试
	@test -n "$$GO_WEB_TEST_DATABASE_URL" && test -n "$$GO_WEB_TEST_REDIS_ADDR" && test -n "$$GO_WEB_TEST_REDIS_DB" && test -n "$$GO_WEB_TEST_ASYNQ_REDIS_DB" && test "$$GO_WEB_TEST_REDIS_DB" != "$$GO_WEB_TEST_ASYNQ_REDIS_DB" || { echo "请按 README 设置独立的 PostgreSQL 测试库和两个不同的 Redis 测试库" >&2; exit 1; }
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

##@ 前端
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
	@echo "启动前请确认 deploy/.env 中的 POSTGRES_PASSWORD 已设置。"

up: ## 构建并启动 API、独立 PostgreSQL 和 Redis
	cd deploy && docker compose up -d --build --wait

down: ## 停止 Compose 服务，保留数据库卷
	cd deploy && docker compose down

ps: ## 查看 Compose 服务状态
	cd deploy && docker compose ps

logs: ## 持续查看 Compose 日志
	cd deploy && docker compose logs -f --tail=100
