GO ?= go

VERSION ?= 0.5.1
BUILD_TIME ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

LDFLAGS = -X gateai_aicp/apps/local-gateway/pkg/version.Version=$(VERSION) \
          -X gateai_aicp/apps/local-gateway/pkg/version.BuildTime=$(BUILD_TIME) \
          -X gateai_aicp/apps/local-gateway/pkg/version.Commit=$(COMMIT)

.PHONY: build build-all build-linux build-windows build-darwin build-local clean prepare run dev prod local

BIN = shiphelm-gateway

TARGET_OS ?= $(shell $(GO) env GOOS)
TARGET_ARCH ?= $(shell $(GO) env GOARCH)
EXE_EXT := $(if $(filter windows,$(TARGET_OS)),.exe,)

# 默认构建目标：当前阶段仅编译 Linux 首发目标（amd64/arm64）。
# 说明：v0.1 首发覆盖 Linux + Windows，但 GOOS=windows 交叉编译当前受 Unix 专属 syscall 阻塞
# （由 Stage 3 S3-5 解决），因此默认 build 暂不纳入 Windows，避免破坏 Linux 开发者构建；
# 如需触发全量首发平台或单独跟踪 Windows 缺口，请使用 build-all / build-windows。
build: clean build-linux

# 编译 v0.1 首发目标平台（Linux + Windows）；注意：build-windows 在 Stage 3 S3-5 完成前预期失败
build-all: clean build-linux build-windows

# 编译 v0.1 首发 Linux 目标平台（linux/amd64、linux/arm64），输出到 bin/
build-linux: prepare
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-linux-amd64 .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-linux-arm64 .
	@if [ "$(TARGET_OS)" = "linux" ] && [ -f "bin/$(BIN)-linux-$(TARGET_ARCH)" ]; then \
		cp "bin/$(BIN)-linux-$(TARGET_ARCH)" "bin/$(BIN)"; \
	fi
	@echo "已生成: bin/$(BIN)-linux-{amd64,arm64}"

# 编译 v0.1 首发 Windows 目标平台（windows/amd64），输出 .exe 到 bin/
# 说明：GOOS=windows 交叉编译当前受 Unix 专属 syscall 阻塞（由 Stage 3 S3-5 解决），
# 在 S3-5 关闭前仅用于跟踪/重现 Windows 平台编译缺口，暂不纳入默认 build 目标。
build-windows: prepare
	mkdir -p bin
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-windows-amd64.exe .
	@echo "已生成: bin/$(BIN)-windows-amd64.exe"

# 编译 macOS 目标平台（darwin/amd64、darwin/arm64，v0.1 后续支持），输出到 bin/
build-darwin: prepare
	mkdir -p bin
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-darwin-amd64 .
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-darwin-arm64 .
	@echo "已生成: bin/$(BIN)-darwin-{amd64,arm64}"

# 仅编译当前本地 OS/架构，输出 bin/$(BIN)（Windows 下自动带 .exe，本地开发用）
build-local: prepare
	mkdir -p bin
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)$(EXE_EXT) .
	@echo "已生成: bin/$(BIN)$(EXE_EXT)"

clean:
	rm -rf bin/

prepare:
	$(GO) mod download
	mkdir -p bin

# 本地快速启动（按当前环境配置启动服务）
run: build-local
	./bin/$(BIN)$(EXE_EXT) server

# [遗留内部调试入口 · 非公开自托管入口] 指向旧版 etc/gateway-test.yaml（配置清理归属 Stage 3 S3-4）
dev: build-local
	GATEWAY_LOG_LEVEL=DEBUG ./bin/$(BIN)$(EXE_EXT) -f etc/gateway-test.yaml

# [遗留内部调试入口 · 非公开自托管入口] 指向旧版 etc/gateway-prod.yaml（配置清理归属 Stage 3 S3-4）
prod: build-local
	GATEWAY_LOG_LEVEL=DEBUG ./bin/$(BIN)$(EXE_EXT) -f etc/gateway-prod.yaml

# [遗留本地调试入口 · 非公开自托管入口] 指向旧版 etc/gateway-local.yaml（内部默认 Origin 清理归属 Stage 3 S3-4）
local: build-local
	GATEWAY_LOG_LEVEL=DEBUG ./bin/$(BIN)$(EXE_EXT) -f etc/gateway-local.yaml
