#!/usr/bin/env bash
# 从公开源码交叉编译 ShipHelm Local Gateway（Linux amd64/arm64 + Windows amd64），
# 打包发布压缩包并生成 SHA256SUMS，产物输出到被 .gitignore 忽略的 dist/ 目录。
#
# 用法:
#   ./apps/local-gateway/scripts/build-release.sh [--output-dir <dir>] [--version <ver>]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
LOCAL_GW_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
OUTPUT_DIR="$LOCAL_GW_DIR/dist"
VERSION_OVERRIDE="${VERSION:-}"
BIN_NAME="shiphelm-gateway"

usage() {
    cat <<EOF
用法: $0 [--output-dir <dir>] [--version <ver>]

从源码交叉编译 ShipHelm Local Gateway（linux/amd64、linux/arm64、windows/amd64），
在目标目录生成二进制、ZIP 发布包、BUILD_INFO 与 SHA256SUMS。
默认输出目录: apps/local-gateway/dist（已被 .gitignore 忽略，严禁提交入仓）。
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --output-dir=*) OUTPUT_DIR="${1#*=}" ;;
        --output-dir) shift; OUTPUT_DIR="${1:?missing output directory}" ;;
        --version=*) VERSION_OVERRIDE="${1#*=}" ;;
        --version) shift; VERSION_OVERRIDE="${1:?missing version}" ;;
        --help|-h) usage; exit 0 ;;
        *) echo "未知参数: $1" >&2; usage >&2; exit 1 ;;
    esac
    shift
done

command -v go >/dev/null 2>&1 || { echo "缺少必要工具: go" >&2; exit 1; }

HASH_TOOL=""
if command -v sha256sum >/dev/null 2>&1; then
    HASH_TOOL="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
    HASH_TOOL="shasum"
else
    echo "缺少必要工具: sha256sum 或 shasum" >&2
    exit 1
fi

ZIP_TOOL=""
if command -v zip >/dev/null 2>&1; then
    ZIP_TOOL="zip"
elif command -v python3 >/dev/null 2>&1; then
    ZIP_TOOL="python3"
else
    echo "缺少必要工具: zip 或 python3" >&2
    exit 1
fi

create_zip() {
    local src_dir="$1"
    local dst_zip="$2"
    if [ "$ZIP_TOOL" = "zip" ]; then
        (cd "$src_dir" && zip -qr "$dst_zip" .)
    else
        python3 - "$src_dir" "$dst_zip" <<'PY'
import os, sys, zipfile
src_dir, dst_zip = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(dst_zip, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for root, _dirs, files in os.walk(src_dir):
        for name in sorted(files):
            full = os.path.join(root, name)
            rel = os.path.relpath(full, src_dir)
            zf.write(full, rel)
PY
    fi
}

generate_checksums() {
    local target_dir="$1"
    if [ "$HASH_TOOL" = "sha256sum" ]; then
        (cd "$target_dir" && find . -maxdepth 1 -type f ! -name SHA256SUMS -printf '%f\n' | LC_ALL=C sort | xargs sha256sum > SHA256SUMS)
    else
        (cd "$target_dir" && find . -maxdepth 1 -type f ! -name SHA256SUMS -exec basename {} \; | LC_ALL=C sort | xargs shasum -a 256 > SHA256SUMS)
    fi
}

# 解析相对输出路径（相对于调用者当前目录）
if [[ "$OUTPUT_DIR" != /* ]]; then
    OUTPUT_DIR="$(pwd)/$OUTPUT_DIR"
fi
mkdir -p "$(dirname "$OUTPUT_DIR")"

cd "$LOCAL_GW_DIR"

# 在同级临时目录完成所有构建与校验，失败时自动清理，不污染已有产物。
STAGING="$(mktemp -d "$(dirname "$OUTPUT_DIR")/.release-staging.XXXXXX")"
trap 'rm -rf "$STAGING"' EXIT

BUILD_TIME="${BUILD_TIME:-$(date -u +"%Y-%m-%dT%H:%M:%SZ")}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")}"
LDFLAGS="-X gateai_aicp/apps/local-gateway/pkg/version.BuildTime=${BUILD_TIME} -X gateai_aicp/apps/local-gateway/pkg/version.Commit=${COMMIT}"
if [ -n "$VERSION_OVERRIDE" ]; then
    LDFLAGS="${LDFLAGS} -X gateai_aicp/apps/local-gateway/pkg/version.Version=${VERSION_OVERRIDE}"
fi

PLATFORMS=(
    "linux:amd64:"
    "linux:arm64:"
    "windows:amd64:.exe"
)

for entry in "${PLATFORMS[@]}"; do
    IFS=':' read -r goos goarch ext <<< "$entry"
    plat="${goos}-${goarch}"
    bin_file="${BIN_NAME}-${plat}${ext}"
    pkg_dir="${STAGING}/pkg-${plat}"

    echo "[build-release] 编译 ${plat} -> ${bin_file}"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
        go build -trimpath -ldflags "$LDFLAGS" -o "${STAGING}/${bin_file}" .

    mkdir -p "$pkg_dir"
    cp "${STAGING}/${bin_file}" "${pkg_dir}/${BIN_NAME}${ext}"
    if [ "$goos" = "linux" ]; then
        cp scripts/install.sh scripts/uninstall.sh "$pkg_dir/"
        chmod +x "${pkg_dir}/install.sh" "${pkg_dir}/uninstall.sh"
    fi
    if [ -f "etc/gateway.example.yaml" ]; then
        mkdir -p "${pkg_dir}/etc"
        cp "etc/gateway.example.yaml" "${pkg_dir}/etc/"
    fi
    if [ -d "skills" ]; then
        cp -R skills "${pkg_dir}/skills"
    fi

    zip_file="${STAGING}/${BIN_NAME}-${plat}.zip"
    create_zip "$pkg_dir" "$zip_file"
    rm -rf "$pkg_dir"
done

{
    printf 'version=%s\n' "${VERSION_OVERRIDE:-source}"
    printf 'commit=%s\n' "$COMMIT"
    printf 'build_time=%s\n' "$BUILD_TIME"
    printf 'platforms=linux-amd64,linux-arm64,windows-amd64\n'
} > "${STAGING}/BUILD_INFO"

generate_checksums "$STAGING"

rm -rf "$OUTPUT_DIR"
mv "$STAGING" "$OUTPUT_DIR"

echo "[build-release] 打包完成: ${OUTPUT_DIR}"
echo "[build-release] 校验命令: (cd \"${OUTPUT_DIR}\" && sha256sum -c SHA256SUMS)"
