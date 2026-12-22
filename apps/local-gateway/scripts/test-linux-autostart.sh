#!/usr/bin/env bash
# Runs real systemd in a disposable container; never mounts the host HOME or Gateway.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/codriver-systemd.XXXXXX")
CONTAINER="codriver-systemd-test-$$"
IMAGE="codriver-systemd-test:run-$$"
cleanup() {
  docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
  docker image rm "$IMAGE" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT
case "$(docker info --format '{{.Architecture}}')" in
  aarch64|arm64) ARCH=arm64 ;;
  x86_64|amd64) ARCH=amd64 ;;
  *) echo 'Unsupported Docker architecture' >&2; exit 1 ;;
esac
cd "$ROOT"
GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go test -c -o "$WORK/cmd.test" ./cmd
GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go test -c -o "$WORK/maintenance.test" ./internal/maintenance
cat > "$WORK/Dockerfile" <<'DOCKERFILE'
FROM debian:bookworm-slim
ENV container=docker
RUN apt-get update && apt-get install -y --no-install-recommends systemd dbus libpam-systemd dbus-user-session procps ca-certificates && rm -rf /var/lib/apt/lists/*
CMD ["/lib/systemd/systemd"]
DOCKERFILE
# Only the Dockerfile is needed by the build; copy test binaries into the running container.
printf '*\n!Dockerfile\n' > "$WORK/.dockerignore"
docker build -q -t "$IMAGE" "$WORK"
docker run -d --name "$CONTAINER" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp:exec "$IMAGE"
for attempt in {1..20}; do
  if docker exec "$CONTAINER" systemctl start user@0.service; then break; fi
  sleep 1
done
docker cp "$WORK/cmd.test" "$CONTAINER:/root/cmd.test"
docker cp "$WORK/maintenance.test" "$CONTAINER:/root/maintenance.test"
# The systemd login fixture requires an untouched Gateway home.
docker exec -e XDG_RUNTIME_DIR=/run/user/0 -e CODRIVER_SYSTEMD_TEST=1 "$CONTAINER" /root/cmd.test -test.run '^(TestLinuxSystemdLoginStopAndStart|TestManagedStartStopRestartAndForeignPort|TestMaintenanceWorkerRestartAndRollback)$' -test.v -test.timeout=120s
docker exec "$CONTAINER" /root/maintenance.test -test.v -test.timeout=60s
