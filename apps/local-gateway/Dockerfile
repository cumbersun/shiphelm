# 从仓库根目录执行 bash apps/local-gateway/scripts/build-image.sh。
# 官方多架构镜像使 Go 编译器在 Docker 主机原生架构运行，避免 QEMU 编译崩溃。
FROM golang:1.24-alpine AS build
ARG TARGETARCH=amd64
WORKDIR /workspace/apps/local-gateway

# 复制 local-gateway 子项目的 go.mod 和 go.sum
COPY apps/local-gateway/go.mod apps/local-gateway/go.sum ./
# 保持仓库相对路径，供 go.mod 的本地 replace 解析共享协议包。
COPY packages/local-conversation-contract/ /workspace/packages/local-conversation-contract/
RUN go mod download

# 复制整个子项目
COPY apps/local-gateway/ ./

# 编译 v0.1 首发目标平台（Linux amd64/arm64 + Windows amd64）并打包 ZIP 与 SHA256SUMS
RUN apk add --no-cache bash zip coreutils && \
    bash ./scripts/build-release.sh --output-dir /workspace/apps/local-gateway/dist && \
    (cd /workspace/apps/local-gateway/dist && sha256sum -c SHA256SUMS) && \
    mkdir -p /workspace/out/bin && \
    cp /workspace/apps/local-gateway/dist/shiphelm-gateway-linux-${TARGETARCH} /workspace/out/bin/shiphelm-gateway && \
    chmod +x /workspace/out/bin/shiphelm-gateway

# 产物分发镜像
FROM alpine:3.22
WORKDIR /app
RUN apk add --no-cache ca-certificates

# 拷贝编译产物、校验和与安装脚本
COPY --from=build /workspace/out/bin/shiphelm-gateway /app/bin/shiphelm-gateway
COPY --from=build /workspace/apps/local-gateway/dist/ /app/dist/
COPY --from=build /workspace/apps/local-gateway/scripts/install.sh /app/scripts/install.sh
COPY --from=build /workspace/apps/local-gateway/scripts/uninstall.sh /app/scripts/uninstall.sh
COPY --from=build /workspace/apps/local-gateway/skills /app/skills

EXPOSE 18082

CMD ["./bin/shiphelm-gateway", "server"]
