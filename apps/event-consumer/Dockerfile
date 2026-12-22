FROM nexus-dev-image.fulltrust.link/base-images/golang:1.25-alpine AS build

ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /gate/src

# 先复制依赖清单，充分利用 Docker 构建缓存。
COPY apps/event-consumer/go.mod apps/event-consumer/go.sum ./
RUN GOTOOLCHAIN=auto go mod download

COPY apps/event-consumer/ ./

RUN GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -trimpath -o event-consumer ./cmd/worker

FROM nexus-dev-image.fulltrust.link/base-images/alpine:latest

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 app \
    && adduser -S -D -H -u 10001 -G app app

WORKDIR /app

COPY --from=build --chown=app:app /gate/src/event-consumer /app/event-consumer
COPY --from=build --chown=app:app /gate/src/etc /app/etc
COPY --from=build --chown=app:app /gate/src/migrations /app/migrations

# 容器内必须监听所有网卡；业务配置由 Nacos 加载。
ENV EVENT_CONSUMER_ADDR=:18088

USER app

EXPOSE 18088

HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=6 \
    CMD wget -q --spider http://127.0.0.1:18088/healthz || exit 1

CMD ["/app/event-consumer", "-f", "/app/etc/event-consumer-api.yaml"]
