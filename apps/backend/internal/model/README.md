# Model

由 `goctl model pg datasource` 生成（`-style go_zero`）：**每个表两个文件** — `*_model.go`（可手写扩展）与 `*_model_gen.go`（勿手改）。底层为 **go-zero `sqlx`**（非 GORM）。

请使用 **goctl 1.10+**（支持 PostgreSQL `uuid`）；`regenerate_goctl_model.sh` 会优先使用 `$(go env GOPATH)/bin/goctl`。

## 重新生成

在仓库根目录：

```bash
export DATABASE_URL='postgres://USER:PASS@HOST:5432/DBNAME?sslmode=disable'
./scripts/sql/regenerate_goctl_model.sh
```
