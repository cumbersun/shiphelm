# 从仓库根目录执行 bash apps/local-gateway/scripts/build-image.sh。
# 官方多架构镜像使 Go 编译器在 Docker 主机原生架构运行，避免 QEMU 编译崩溃。
FROM golang:1.24-alpine AS build
ARG TARGETARCH=amd64
WORKDIR /gate/apps/local-gateway

# 复制 local-gateway 子项目的 go.mod 和 go.sum
COPY apps/local-gateway/go.mod apps/local-gateway/go.sum ./
# 保持仓库相对路径，供 go.mod 的本地 replace 解析共享协议包。
COPY packages/local-conversation-contract/ /gate/packages/local-conversation-contract/
RUN go mod download

# 复制整个子项目
COPY apps/local-gateway/ ./

# 编译多平台二进制并打包 ZIP 安装包
RUN apk add --no-cache zip && \
    mkdir -p bin pkg && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/codriver-gateway-linux-amd64 . && \
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/codriver-gateway-linux-arm64 . && \
    CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o bin/codriver-gateway-darwin-amd64 . && \
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o bin/codriver-gateway-darwin-arm64 . && \
    cp bin/codriver-gateway-linux-${TARGETARCH} bin/codriver-gateway && \
    for plat in darwin-arm64 darwin-amd64 linux-amd64 linux-arm64; do \
      os="${plat%%-*}"; arch="${plat#*-}"; \
      mkdir -p pkg/$plat && \
      cp bin/codriver-gateway-$plat pkg/$plat/codriver-gateway && \
      cp scripts/install.sh pkg/$plat/ && \
      cp scripts/uninstall.sh pkg/$plat/ && \
      cp -r skills pkg/$plat/ && \
      (cd pkg/$plat && zip -r ../../codriver-gateway-$plat.zip .); \
    done

# 产物分发镜像
FROM alpine:3.22
WORKDIR /app

# 拷贝编译产物和安装脚本
COPY --from=build /gate/apps/local-gateway/bin/codriver-gateway* /app/bin/
COPY --from=build /gate/apps/local-gateway/scripts/install.sh /app/scripts/install.sh
COPY --from=build /gate/apps/local-gateway/scripts/uninstall.sh /app/scripts/uninstall.sh
COPY --from=build /gate/apps/local-gateway/skills /app/skills
COPY --from=build /gate/apps/local-gateway/codriver-gateway-*.zip /app/bin/

EXPOSE 18082

# 先执行 publish（上传产物到 S3），完成后启动 server 常驻服务
# publish 失败不影响 server 启动，使用 exec 让 server 成为 PID 1，便于容器管理和健康检查
CMD ["sh", "-c", "cd /app && ./bin/codriver-gateway publish || true && exec ./bin/codriver-gateway server"]
