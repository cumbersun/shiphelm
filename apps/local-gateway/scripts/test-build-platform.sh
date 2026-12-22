#!/bin/bash
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

# 隔离 Docker 守护进程，只检查真实构建入口传递的平台和二进制架构。
docker() {
  if [ "$1" = info ]; then
    echo "$TEST_ARCH"
  else
    printf '%s\n' "$@"
  fi
}
export -f docker

for pair in aarch64:arm64 arm64:arm64 x86_64:amd64 amd64:amd64; do
  export TEST_ARCH="${pair%:*}"
  expected="${pair#*:}"
  output="$(bash "$SCRIPT_DIR/build-image.sh" gateway-test)"
  [[ "$output" == *"linux/$expected"* ]]
  [[ "$output" == *"TARGETARCH=$expected"* ]]
done
export TEST_ARCH=unsupported
if bash "$SCRIPT_DIR/build-image.sh" gateway-test >/dev/null 2>&1; then
  echo 'Unsupported architecture must fail' >&2
  exit 1
fi
echo 'Docker native platform tests passed'
