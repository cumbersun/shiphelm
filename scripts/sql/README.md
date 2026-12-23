# SQL

数据库迁移脚本。数据层概览见 [架构概览](../../docs/architecture/overview.md)，公开迁移骨架说明见 [shiphelm/README.md](./shiphelm/README.md)，具体表结构以本目录 SQL 脚本为准。

## 文件命名规范

- `V001__init_schema.sql` - 初始建表（PostgreSQL）
- `V002__add_xxx.sql` - 后续变更
- `regenerate_goctl_model.sh` - 对已迁移的库执行 `goctl model pg datasource`，生成 `apps/backend/internal/model`

## 创建数据库（PostgreSQL）

在已安装并启动的本机 PostgreSQL 上执行。**Docker Compose** 默认库名为 `aicp_dev`（见根目录 `docker-compose.yml`）；下文示例库名为 `gateai_aicp`，按需二选一即可。

**SQL（在任意已连接实例的 `psql` 中执行）：**

```sql
CREATE DATABASE gateai_aicp
  OWNER postgres
  ENCODING 'UTF8'
  LC_COLLATE 'en_US.UTF-8'
  LC_CTYPE 'en_US.UTF-8'
  TEMPLATE template0;
```

**命令行（需在 `PATH` 中能调用 `psql` / `createdb`，或通过 Homebrew 的绝对路径调用）：**

```bash
# 可选：export PGPASSWORD='你的密码'
createdb -h 127.0.0.1 -U postgres -E UTF8 -O postgres gateai_aicp
```

若未把 `postgresql@17` 加入 `PATH`，可将 `psql`、`createdb` 换为例如：`/opt/homebrew/opt/postgresql@17/bin/psql`。

## 执行迁移

在仓库根目录下，按版本号顺序对目标库执行脚本（将连接参数按本机环境调整）：

```bash
export PGHOST=127.0.0.1
export PGPORT=5432
export PGUSER=postgres
export PGDATABASE=gateai_aicp
# 若使用密码认证：export PGPASSWORD='你的密码'

psql -f scripts/sql/V001__init_schema.sql
# 后续：psql -f scripts/sql/V002__add_xxx.sql
```

也可单行指定数据库：

```bash
psql -h 127.0.0.1 -U postgres -d gateai_aicp -f scripts/sql/V001__init_schema.sql
```

### REQ-5821 所属站点迁移

发布包含所属站点的新后端前，在已确认的目标库执行：

```bash
psql -X -v ON_ERROR_STOP=1 --single-transaction \
  -f apps/backend/sql/migrations/20261013_requirement_info_review_sites.sql
```

该脚本幂等新增可空的 `info_review_sites text[]`，历史记录不回填站点。本地 `setup-local-dev.sh` 的 Schema 补丁阶段会执行同一文件，包括已初始化并跳过全量迁移的库；SQL 文件报错时停止初始化。完成后检查 `information_schema.columns` 中该列的 `udt_name=_text`、`is_nullable=YES`，再启动新后端。回滚应用版本时保留该兼容列；新代码运行期间不能删除该列。

## 执行方式（摘要）

1. **PostgreSQL**：先建库，再按版本号顺序执行 `V001__init_schema.sql` 等（见上）。
2. **goctl model**：需连上已建好表的数据库，设置 `DATABASE_URL` 后运行 `./scripts/sql/regenerate_goctl_model.sh`。脚本会把 `$(go env GOPATH)/bin` 加入 `PATH`，请使用 **goctl 1.10+**（旧版会报 `unsupported database type: uuid`），可执行 `go install github.com/zeromicro/go-zero/tools/goctl@latest`。`goctl model pg datasource` 必须带 `-t` 表名，脚本已列出 MVP 全部业务表。
