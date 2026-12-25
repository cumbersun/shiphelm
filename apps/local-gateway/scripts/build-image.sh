#!/bin/bash
# 构建工具在 Docker 主机原生架构运行；安装包交叉编译 v0.1 首发目标平台（Linux amd64/arm64 + Windows amd64）。
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

case "$(docker info --format '{{.Architecture}}')" in
  arm64|aarch64) native_arch=arm64 ;;
  amd64|x86_64) native_arch=amd64 ;;
  *) echo '不支持的 Docker 主机架构，仅支持 ARM64 和 AMD64' >&2; exit 1 ;;
esac

docker build --platform "linux/$native_arch" \
  --build-arg "TARGETARCH=$native_arch" \
  -f "$PROJECT_ROOT/apps/local-gateway/Dockerfile" \
  -t "${1:-shiphelm-gateway:latest}" "$PROJECT_ROOT"
