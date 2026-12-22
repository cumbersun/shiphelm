#!/bin/bash
# 只验证正式 Docker 构建与打包，不加载发布凭据，不签名、上传或启动服务。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
IMAGE="codriver-gateway-build-check:local"

# --skip-build 用于对已构建的同名镜像单独重跑产物检查。
if [ "${1:-}" != --skip-build ]; then
  bash "$SCRIPT_DIR/build-image.sh" "$IMAGE"
fi
IMAGE_PLATFORM="$(docker image inspect "$IMAGE" --format '{{.Os}}/{{.Architecture}}')"
docker run --rm --platform "$IMAGE_PLATFORM" --entrypoint sh "$IMAGE" -ec '
  test -s /app/bin/codriver-gateway
  /app/bin/codriver-gateway --help >/dev/null
  for platform in darwin-arm64 darwin-amd64 linux-amd64 linux-arm64; do
    test -s /app/bin/codriver-gateway-$platform
    unzip -t /app/bin/codriver-gateway-$platform.zip
    unzip -p /app/bin/codriver-gateway-$platform.zip skills/gate-codriver-cli/SKILL.md | grep -q .
  done
  test -s /app/scripts/install.sh
  test -s /app/scripts/uninstall.sh
'
