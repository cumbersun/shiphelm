# 构建上下文必须为仓库根目录：docker build -f apps/backend/Dockerfile .
FROM golang:1.24-alpine AS build

# 与构建目标平台一致（CI 可用 docker build --platform linux/amd64）
ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /src/apps/backend

COPY packages/ /src/packages/
COPY apps/backend/go.mod apps/backend/go.sum ./

RUN GOTOOLCHAIN=auto go mod download

COPY apps/backend/ ./

RUN GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -trimpath -o main ./gateai_aicp.go

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=build /src/apps/backend/main /app/main
COPY --from=build /src/apps/backend/etc/shiphelm-oss.yaml /app/etc/shiphelm-oss.yaml

EXPOSE 3460
# Inner :9580 仅供容器内网/反代使用，请勿直接映射到公网
EXPOSE 9580

CMD ["/app/main", "-f", "/app/etc/shiphelm-oss.yaml"]
