FROM nexus-dev-image.fulltrust.link/base-images/golang:1.25-alpine AS build

ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /workspace/apps/data-platform

COPY packages/data-platform-contract /workspace/packages/data-platform-contract
COPY packages/context-search /workspace/packages/context-search
COPY apps/data-platform/go.mod apps/data-platform/go.sum ./
RUN GOTOOLCHAIN=auto go mod download

COPY apps/data-platform/ ./

RUN GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -trimpath -o data-platform ./cmd/data-platform \
    && GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -trimpath -o data-platform-backfill ./cmd/data-platform-backfill \
    && GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -trimpath -o data-platform-backfill-worker ./cmd/data-platform-backfill-worker

FROM nexus-dev-image.fulltrust.link/base-images/alpine:latest

RUN apk add --no-cache ca-certificates tzdata poppler-utils tesseract-ocr tesseract-ocr-data-eng tesseract-ocr-data-chi_sim \
        rsvg-convert libavif-apps font-noto-cjk \
        libreoffice-common libreoffice-writer libreoffice-calc libreoffice-impress \
    && addgroup -S -g 10001 app \
    && adduser -S -D -H -u 10001 -G app app

WORKDIR /app

COPY --from=build --chown=app:app /workspace/apps/data-platform/data-platform /app/data-platform
COPY --from=build --chown=app:app /workspace/apps/data-platform/data-platform-backfill /app/data-platform-backfill
COPY --from=build --chown=app:app /workspace/apps/data-platform/data-platform-backfill-worker /app/data-platform-backfill-worker
COPY --from=build --chown=app:app /workspace/apps/data-platform/etc /app/etc

USER app

EXPOSE 18089

HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=6 \
    CMD wget -q --spider http://127.0.0.1:18089/healthz || exit 1

CMD ["/app/data-platform", "-f", "/app/etc/data-platform-api.yaml"]
