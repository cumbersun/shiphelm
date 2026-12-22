SHELL := /bin/zsh
.DEFAULT_GOAL := dev
BACKEND_LOCAL_CONFIG ?= etc/aicp-local.yaml
AIR ?= $(shell command -v air 2>/dev/null || echo "$(HOME)/go/bin/air")

.PHONY: dev up down logs rebuild clean urls build run run-local dev-local dev-backend dev-backe tidy data-platform-build data-platform-run data-platform-run-nacos data-platform-backfill-worker-run-nacos data-platform-tunnel data-platform-tunnel-check data-platform-test data-platform-contract-test

# Docker Compose — 一键部署（构建并启动全部服务）
dev:
	docker compose up --build -d
	@$(MAKE) --no-print-directory urls

# Docker Compose — 启动（不重建镜像；首次或镜像缺失请先 make dev / make rebuild）
up:
	docker compose up -d
	@$(MAKE) --no-print-directory urls

# Docker Compose — 停止服务
down:
	docker compose down

# Docker Compose — 查看服务日志（跟随）
logs:
	docker compose logs -f

# Docker Compose — 代码变更后重建镜像并启动
rebuild:
	docker compose up --build -d --remove-orphans
	@$(MAKE) --no-print-directory urls

# Docker Compose — 停止并删除卷、网络与本 compose 相关镜像（含 postgres:16-alpine、api、web）
clean:
	docker compose down -v --rmi all

# Docker Compose — 仅打印访问地址（供 dev / up / rebuild 复用；不启动容器）
urls:
	@echo "----------------------------------------"
	@echo "服务已启动！"
	@echo "  前端: http://localhost:80"
	@echo "  后端 Outer: http://localhost:3460"
	@echo "  后端 Inner: http://localhost:9580"
	@echo "  PostgreSQL: localhost:5432 (database: aicp_dev)"

# 本地 Go — 编译后端
build:
	cd apps/backend && go build -o bin/aicp-api ./gateai_aicp.go

# 本地 Go — 前台运行后端（非 Docker），默认读取 etc/aicp-local.yaml
run:
	cd apps/backend && go run gateai_aicp.go

# 本地 Go — 纯本地 YAML，不连 Nacos（无 Nacos 时用此目标）
run-local:
	cd apps/backend && NACOS_ENABLED=false go run gateai_aicp.go -f $(BACKEND_LOCAL_CONFIG)

# 本地 Go — 纯本地 YAML + 热更新，配置与 run-local/dev-local 保持一致。
dev-local: dev-backend

# 本地 Go — 热更新运行后端（需要先安装 air：go install github.com/air-verse/air@latest）
dev-backend:
	@test -x "$(AIR)" || { echo "air 未安装，请先运行：go install github.com/air-verse/air@latest"; exit 1; }
	cd apps/backend && BACKEND_LOCAL_CONFIG=$(BACKEND_LOCAL_CONFIG) NACOS_ENABLED=false "$(AIR)" -c .air.toml

# 兼容常见少打后缀的目标名。
dev-backe: dev-backend

# 本地 Go — go mod tidy
tidy:
	cd apps/backend && go mod tidy

# Codrive Data Platform — 公用数据处理平台骨架
data-platform-build:
	cd apps/data-platform && go build ./cmd/data-platform

data-platform-run:
	cd apps/data-platform && NACOS_ENABLED=false go run ./cmd/data-platform -f etc/data-platform-local.yaml

data-platform-run-nacos:
	cd apps/data-platform && go run ./cmd/data-platform -f etc/data-platform-api.yaml

data-platform-backfill-worker-run-nacos:
	cd apps/data-platform && go run ./cmd/data-platform-backfill-worker -f etc/data-platform-api.yaml

data-platform-tunnel:
	@if nc -z -w 3 127.0.0.1 18848 2>/dev/null && nc -z -w 3 127.0.0.1 19848 2>/dev/null; then \
		echo "Nacos tunnel already active"; \
	else \
		ssh -o ExitOnForwardFailure=yes -f -N dev-nat && echo "Nacos tunnel opened (HTTP 18848, gRPC 19848)"; \
	fi

data-platform-tunnel-check:
	@if nc -z -w 3 127.0.0.1 18848 2>/dev/null && nc -z -w 3 127.0.0.1 19848 2>/dev/null; then \
		echo "Nacos tunnel is active (HTTP 18848, gRPC 19848)"; \
	else \
		echo "Nacos tunnel is not active. Run 'make data-platform-tunnel'."; \
		exit 1; \
	fi

data-platform-test:
	cd apps/data-platform && go test ./...

data-platform-contract-test:
	cd packages/data-platform-contract && go test ./...
# MCP Server
mcp-install:
	cd apps/mcp-server && pnpm install

mcp-build:
	cd apps/mcp-server && pnpm build

mcp-dev:
	cd apps/mcp-server && pnpm dev

mcp-test:
	cd apps/mcp-server && pnpm test

mcp-typecheck:
	cd apps/mcp-server && pnpm typecheck
