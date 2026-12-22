FROM nexus-dev-image.fulltrust.link/base-images/golang:1.25-alpine AS build

# 与构建目标平台一致（Apple Silicon 上为 arm64；CI 可用 docker build --platform linux/amd64）
ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /gate/src

COPY packages/data-platform-contract /packages/data-platform-contract
COPY packages/context-search /packages/context-search
COPY packages/safego /packages/safego
COPY apps/backend/go.mod apps/backend/go.sum ./
COPY packages/context-search/ /packages/context-search/
COPY packages/local-conversation-contract/ /packages/local-conversation-contract/
COPY packages/safego/ /packages/safego/

RUN GOTOOLCHAIN=auto go mod download

COPY apps/backend/ ./

RUN GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -trimpath -o main ./gateai_aicp.go

FROM nexus-dev-image.fulltrust.link/base-images/alpine:latest

WORKDIR /app

COPY --from=build /gate/src/main /app/
COPY --from=build /gate/src/etc/aicp-api.yaml /app/etc/aicp-api.yaml

EXPOSE 3460
EXPOSE 9580

CMD ["/app/main", "-f", "/app/etc/aicp-api.yaml"]
