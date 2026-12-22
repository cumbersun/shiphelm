#!/usr/bin/env bash
# 从 icons/icon-1024.png（gen-icon.mjs 渲染的透明 1024 源图）切出 macOS iconset
# 全尺寸 + 生成 icon.icns。保留 alpha（圆角外透明 margin）。
# 用法：先跑 `electron scripts/gen-icon.mjs` 刷新 icon-1024.png，再跑本脚本。
set -euo pipefail
cd "$(dirname "$0")/.."

SRC=icons/icon-1024.png
SET=icons/icon.iconset
[ -f "$SRC" ] || { echo "missing $SRC — run: ./node_modules/.bin/electron scripts/gen-icon.mjs" >&2; exit 1; }

rm -rf "$SET" && mkdir -p "$SET"
specs=(
  "16:icon_16x16.png" "32:icon_16x16@2x.png"
  "32:icon_32x32.png" "64:icon_32x32@2x.png"
  "128:icon_128x128.png" "256:icon_128x128@2x.png"
  "256:icon_256x256.png" "512:icon_256x256@2x.png"
  "512:icon_512x512.png" "1024:icon_512x512@2x.png"
)
for s in "${specs[@]}"; do
  px="${s%%:*}"; name="${s##*:}"
  sips -z "$px" "$px" "$SRC" --out "$SET/$name" >/dev/null
done
iconutil -c icns "$SET" -o icons/icon.icns
echo "built icons/icon.icns + $SET ($(ls "$SET" | wc -l | tr -d ' ') sizes)"
