#!/bin/bash
# 只验证公开 Docker 构建与打包，不加载发布凭据，不签名、上传或启动服务。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
IMAGE="shiphelm-gateway-build-check:local"

# --skip-build 用于对已构建的同名镜像单独重跑产物检查。
if [ "${1:-}" != --skip-build ]; then
  bash "$SCRIPT_DIR/build-image.sh" "$IMAGE"
fi
IMAGE_PLATFORM="$(docker image inspect "$IMAGE" --format '{{.Os}}/{{.Architecture}}')"
docker run --rm --platform "$IMAGE_PLATFORM" --entrypoint sh "$IMAGE" -ec '
  test -s /app/bin/shiphelm-gateway
  /app/bin/shiphelm-gateway --help >/dev/null
  (cd /app/dist && sha256sum -c SHA256SUMS)
  for platform in linux-amd64 linux-arm64; do
    test -s /app/dist/shiphelm-gateway-$platform
    unzip -t /app/dist/shiphelm-gateway-$platform.zip
    unzip -p /app/dist/shiphelm-gateway-$platform.zip skills/shiphelm-gateway-cli/SKILL.md | grep -q .
  done
  test -s /app/dist/shiphelm-gateway-windows-amd64.exe
  unzip -t /app/dist/shiphelm-gateway-windows-amd64.zip
  test -s /app/scripts/install.sh
  test -s /app/scripts/uninstall.sh
'
