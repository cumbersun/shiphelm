#!/usr/bin/env bash
# 在已执行 V001__init_schema.sql 的 PostgreSQL 上，用 goctl model pg datasource 生成 apps/backend/internal/model。
# 用法：在仓库根目录
#   export DATABASE_URL='postgres://USER:PASS@HOST:5432/DBNAME?sslmode=disable'
#   ./scripts/sql/regenerate_goctl_model.sh
#
# 需 goctl 1.10+（支持 PostgreSQL uuid）；优先使用 $(go env GOPATH)/bin/goctl，可执行：
#   go install github.com/zeromicro/go-zero/tools/goctl@latest
set -euo pipefail
export PATH="$(go env GOPATH 2>/dev/null)/bin:${PATH}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
BACKEND="$ROOT/apps/backend"
: "${DATABASE_URL:?请设置 DATABASE_URL，例如 postgres://postgres:secret@127.0.0.1:5432/gateai_aicp?sslmode=disable}"

cd "$BACKEND"
goctl model pg datasource \
  --url "$DATABASE_URL" \
  --dir internal/model \
  --style go_zero \
  --schema public \
  -t users \
  -t roles \
  -t skills \
  -t documents \
  -t document_histories \
  -t projects \
  -t requirements \
  -t requirement_participants \
  -t requirement_phases \
  -t requirement_nodes \
  -t requirement_tasks \
  -t requirement_assets

go mod tidy
