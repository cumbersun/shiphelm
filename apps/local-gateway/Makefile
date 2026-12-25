GO ?= go

VERSION ?= 0.5.1
BUILD_TIME ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

LDFLAGS = -X gateai_aicp/apps/local-gateway/pkg/version.Version=$(VERSION) \
          -X gateai_aicp/apps/local-gateway/pkg/version.BuildTime=$(BUILD_TIME) \
          -X gateai_aicp/apps/local-gateway/pkg/version.Commit=$(COMMIT)

.PHONY: build build-all build-linux build-windows build-local release verify-release clean prepare run

BIN = shiphelm-gateway

TARGET_OS ?= $(shell $(GO) env GOOS)
TARGET_ARCH ?= $(shell $(GO) env GOARCH)
EXE_EXT := $(if $(filter windows,$(TARGET_OS)),.exe,)

# 默认构建目标：编译 v0.1 首发全平台（Linux amd64/arm64 + Windows amd64）
build: clean build-linux build-windows

# 编译 v0.1 首发全平台（Linux + Windows）
build-all: build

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
build-windows: prepare
	mkdir -p bin
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)-windows-amd64.exe .
	@echo "已生成: bin/$(BIN)-windows-amd64.exe"

# 仅编译当前本地 OS/架构，输出 bin/$(BIN)（Windows 下自动带 .exe，本地开发用）
build-local: prepare
	mkdir -p bin
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/$(BIN)$(EXE_EXT) .
	@echo "已生成: bin/$(BIN)$(EXE_EXT)"

# 从公开源码构建 Linux（amd64/arm64）与 Windows（amd64）发布压缩包并生成 dist/SHA256SUMS
release:
	VERSION="$(VERSION)" BUILD_TIME="$(BUILD_TIME)" COMMIT="$(COMMIT)" ./scripts/build-release.sh

# 校验 dist/SHA256SUMS
verify-release:
	cd dist && sha256sum -c SHA256SUMS

clean:
	rm -rf bin/ dist/

prepare:
	$(GO) mod download
	mkdir -p bin

# 本地快速启动（按当前环境配置启动服务，需先配置 BackendURL 与 SharedSecret）
run: build-local
	./bin/$(BIN)$(EXE_EXT) server
