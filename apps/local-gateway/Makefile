GO ?= go

VERSION ?= 0.5.1
BUILD_TIME ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

LDFLAGS = -X gateai_aicp/apps/local-gateway/pkg/version.Version=$(VERSION) \
          -X gateai_aicp/apps/local-gateway/pkg/version.BuildTime=$(BUILD_TIME) \
          -X gateai_aicp/apps/local-gateway/pkg/version.Commit=$(COMMIT)

.PHONY: build build-local clean prepare run dev prod local

BIN = codriver-gateway

TARGET_ARCH ?= $(shell go env GOARCH)

# 编译全部平台（Linux/macOS × amd64/arm64），输出到 bin/
build: clean prepare
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-linux-amd64 .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-linux-arm64 .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-darwin-amd64 .
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-darwin-arm64 .
	cp bin/$(BIN)-linux-$(TARGET_ARCH) bin/$(BIN)
	@echo "已生成: bin/$(BIN), bin/$(BIN)-{linux,darwin}-{amd64,arm64}"

# 仅编译当前本地 OS/架构，输出 bin/$(BIN)（本地开发用）
build-local: prepare
	mkdir -p bin
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN) .
	@echo "已生成: bin/$(BIN)"

clean:
	rm -rf bin/

prepare:
	go mod download
	mkdir -p bin

# 本地快速启动
run: build-local
	./bin/$(BIN) server

# 本地开发启动（test 环境对齐）：BackendURL/AllowedOrigins 与 test install 等效
dev: build-local
	GATEWAY_LOG_LEVEL=DEBUG ./bin/$(BIN) -f etc/gateway-test.yaml

# 本地开发启动（prod 环境对齐）：BackendURL/AllowedOrigins 与 prod install 等效
prod: build-local
	GATEWAY_LOG_LEVEL=DEBUG ./bin/$(BIN) -f etc/gateway-prod.yaml

# 完全放开 CORS 的纯本地调试入口（AllowedOrigins=*），保留给本地前端联调使用
local: build-local
	GATEWAY_LOG_LEVEL=DEBUG ./bin/$(BIN) -f etc/gateway-local.yaml
