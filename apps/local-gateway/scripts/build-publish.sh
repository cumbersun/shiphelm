#!/bin/bash
# 本地编译、签名和公证；S3 上传由 Dockerfile.publish 容器执行。
# 用法: ./apps/local-gateway/scripts/build-publish.sh [.env.dev | .env.prod] [--notarize]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
LOCAL_GW_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
ENV_FILE=""
ENABLE_NOTARIZE=false
for arg in "$@"; do
    case "$arg" in
        --notarize) ENABLE_NOTARIZE=true ;;
        --help|-h)
            echo "用法: $0 [环境文件，默认 .env.dev（存在时加载）] [--notarize]"
            echo "仅本地打包，产物输出到 apps/local-gateway/publish-artifacts/，不会上传 S3。"
            exit 0 ;;
        -*) echo "未知选项: $arg" >&2; exit 1 ;;
        *)
            if [ -n "$ENV_FILE" ]; then
                echo "只能指定一个环境文件" >&2; exit 1
            fi
            ENV_FILE="$arg" ;;
    esac
done

if [ -n "$ENV_FILE" ]; then
    [[ "$ENV_FILE" = /* ]] || ENV_FILE="$LOCAL_GW_DIR/$ENV_FILE"
    [ -f "$ENV_FILE" ] || { echo "环境文件不存在: $ENV_FILE" >&2; exit 1; }
else
    ENV_FILE="$LOCAL_GW_DIR/.env.dev"
fi
if [ -f "$ENV_FILE" ]; then
    set -a
    source "$ENV_FILE"
    set +a
fi

for tool in go codesign zip shasum; do
    command -v "$tool" >/dev/null || { echo "缺少工具: $tool" >&2; exit 1; }
done
: "${MACOS_CERT_NAME:?请通过环境变量或环境文件设置 MACOS_CERT_NAME}"
if [ "$ENABLE_NOTARIZE" = true ]; then
    command -v xcrun >/dev/null || { echo "缺少 xcrun" >&2; exit 1; }
    : "${APPLE_ID:?请设置 APPLE_ID}"
    : "${APPLE_TEAM_ID:?请设置 APPLE_TEAM_ID}"
    : "${APPLE_PASSWORD:?请设置 APPLE_PASSWORD}"
fi

cd "$LOCAL_GW_DIR"
# 在临时目录完成所有步骤，成功后才替换上次可发布产物。
STAGING="$(mktemp -d "$LOCAL_GW_DIR/.publish-staging.XXXXXX")"
trap 'rm -rf "$STAGING"' EXIT
mkdir -p "$STAGING/bin" "$STAGING/scripts"
cp scripts/install.sh scripts/uninstall.sh "$STAGING/scripts/"
cp -R skills "$STAGING/skills"

BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
COMMIT="$(git rev-parse --short HEAD)"
LDFLAGS="-X gateai_aicp/apps/local-gateway/pkg/version.BuildTime=$BUILD_TIME -X gateai_aicp/apps/local-gateway/pkg/version.Commit=$COMMIT"
if [ -n "${VERSION:-}" ]; then
    LDFLAGS="$LDFLAGS -X gateai_aicp/apps/local-gateway/pkg/version.Version=$VERSION"
fi

for plat in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
    binary="$STAGING/bin/codriver-gateway-$plat"
    echo "编译: $plat"
    CGO_ENABLED=0 GOOS="${plat%%-*}" GOARCH="${plat#*-}" \
        go build -trimpath -ldflags "$LDFLAGS" -o "$binary" .
    case "$plat" in
        darwin-*)
            echo "签名: $plat"
            codesign --force --sign "$MACOS_CERT_NAME" --options runtime --timestamp "$binary"
            codesign --verify --strict "$binary"
            if [ "$ENABLE_NOTARIZE" = true ]; then
                echo "公证: $plat"
                (cd "$STAGING/bin" && zip -q "$STAGING/notary.zip" "codriver-gateway-$plat")
                # notarytool 的退出状态不等于公证获批；必须检查返回的 status。
                xcrun notarytool submit "$STAGING/notary.zip" \
                    --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" \
                    --password "$APPLE_PASSWORD" --wait --output-format plist > "$STAGING/notary.plist"
                status="$(/usr/libexec/PlistBuddy -c 'Print :status' "$STAGING/notary.plist")"
                if [ "$status" != Accepted ]; then
                    cat "$STAGING/notary.plist" >&2
                    echo "公证未通过: $plat ($status)" >&2; exit 1
                fi
                rm "$STAGING/notary.zip" "$STAGING/notary.plist"
            fi
            ;;
    esac
    mkdir -p "$STAGING/pkg"
    cp "$binary" "$STAGING/pkg/codriver-gateway"
    cp "$STAGING/scripts/"*.sh "$STAGING/pkg/"
    cp -R "$STAGING/skills" "$STAGING/pkg/skills"
    (cd "$STAGING/pkg" && zip -qr "$STAGING/bin/codriver-gateway-$plat.zip" .)
    rm -rf "$STAGING/pkg"
done

printf 'commit=%s\nbuild_time=%s\nnotarized=%s\n' "$COMMIT" "$BUILD_TIME" "$ENABLE_NOTARIZE" > "$STAGING/BUILD_INFO"
(cd "$STAGING" && find bin scripts skills -type f -exec shasum -a 256 {} \; > SHA256SUMS)
rm -rf "$LOCAL_GW_DIR/publish-artifacts"
mv "$STAGING" "$LOCAL_GW_DIR/publish-artifacts"
echo "打包完成: $LOCAL_GW_DIR/publish-artifacts"
echo "publish-artifacts/ 不进入 Git；请在当前构建上下文构建 Dockerfile.publish，或将完整目录作为 CI 制品传递后构建。"
