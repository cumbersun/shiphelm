# Backend

Go + go-zero 后端服务。

## Workflow 节点重新处理迁移

`sql/migrations/20261021_workflow_reprocess.sql` 须在手动执行、任务取消和文档产物迁移之后应用。它同时更新发布绑定保护和任务取消保护两个触发器函数：已完成任务只能通过重新处理节点恢复，取消、跳过和删除任务仍受保护。回归测试 `TestManualFormPostgresClosure` 会加载任务取消触发器，防止仅验证单个触发器而漏掉真实环境冲突。

**Agent 导航入口**：[`entry.md`](./entry.md)（1 + N 树状索引，优先于本文件做模块定位）。

## 架构设计

采用 Outer/Inner 双服务器架构，实现网络层面的接口隔离：

- **Outer Server**（端口 3460）：处理外部用户请求，路径前缀 `/api/v1/aicp`
- **Inner Server**（端口 9580）：处理内部接口，路径前缀 `/internal/v1`

### 数据层

- **PostgreSQL**：业务数据与 JSONB 字段（表结构与迁移脚本见 [`scripts/sql/`](../../scripts/sql/README.md) 与 [架构概览](../../docs/architecture/overview.md)）。
- **配置** · `Databases.default` 由 `config.PGConf` 校验并通过公开 GORM PostgreSQL 驱动初始化，供 `ServiceContext.DefaultDB` 使用。
- **访问方式**：目标为 **GORM**；迁移完成前 `internal/model` 仍可能为 goctl **`sqlx`**，通过 **`sqlx.NewSqlConnFromDB`** 与 `internal/sqladapter` 同 GORM 共用底层 `*sql.DB`。
- **入口**：`gateai_aicp.go` 中 `_ "github.com/lib/pq"` 注册 `database/sql` 的 PostgreSQL 驱动。
- **依赖说明**：`go.mod` 中的 `github.com/go-sql-driver/mysql` 为 **go-zero 传递依赖**，并非本项目主库驱动；主库仅使用 PostgreSQL。

## 目录结构

```
backend/
├── api/                    # API 定义文件
│   ├── outer/              # 外部接口定义
│   │   └── outer.api       # outer 路由定义
│   └── inner/              # 内部接口定义
│       └── inner.api       # inner 路由定义
├── etc/                    # 配置文件
│   ├── aicp-api.yaml       # Nacos 连接配置，现有容器部署显式选择此文件
│   └── aicp-local.yaml     # 默认全量本地配置，支持进程环境变量
├── internal/               # 业务代码
│   ├── config/             # 配置定义
│   ├── handler/            # HTTP Handler
│   │   ├── pinghandler.go  # outer ping handler
│   │   ├── innerpinghandler.go  # inner ping handler
│   │   └── routes.go       # 路由注册
│   ├── logic/              # 业务逻辑
│   │   ├── pinglogic.go    # outer ping logic
│   │   └── innerpinglogic.go  # inner ping logic
│   ├── svc/                # ServiceContext
│   ├── types/              # 类型定义
│   ├── model/              # 数据库模型
│   ├── pkg/                # 内部包
│   ├── tasks/              # 定时任务
│   └── utils/              # 工具函数
├── Dockerfile              # 多阶段构建镜像
├── go.mod                  # Go 模块
└── gateai_aicp.go          # 服务入口 main 函数
```

## 主入口文件

- `gateai_aicp.go` - 服务入口 main 函数，同时启动 Outer 和 Inner 两个 Server
- `go.mod` / `go.sum` - Go 模块依赖

## 配置说明

- **默认本地配置** · `-f` 默认为 `etc/aicp-local.yaml`，支持环境变量替换。可通过 `-f` 选用另一份完整配置。
- **可选 Nacos** · 使用 `-f etc/aicp-api.yaml`，或为包含 `Nacos` 段的自定义文件设置 `NACOS_ENABLED=true`。启动时从 `Nacos.Configs.default` 读取完整配置，运行期间应用验证通过的更新。Backend 只消费 `default` 业务文档。Nacos 连接由公开上游 SDK 提供。

`aicp-local.yaml` 须包含 **`Databases.default`**（数据库连接），示例与字段校验见 [`etc/aicp-local.yaml`](./etc/aicp-local.yaml) 与 [`internal/config/pgconf.go`](./internal/config/pgconf.go)。

## 启动方式

### Docker 方式

在项目根目录执行：

```bash
make dev
```

### 本地直接运行

```bash
cd apps/backend
go mod tidy
# 先确保 PostgreSQL 已执行 scripts/sql/V001__init_schema.sql
# 选用 Nacos：配置 NACOS_* 后
go run . -f etc/aicp-api.yaml
# 或使用默认本地文件：
go run .

# 热更新(需要先安装[air](https://github.com/air-verse/air))
NACOS_ENABLED=false air \
  --build.cmd "go build -o ./tmp/gateai_aicp gateai_aicp.go" \
  --build.entrypoint "./tmp/gateai_aicp" \
  -- -f etc/aicp-local.yaml

# 热更新(需要先安装[air](https://github.com/air-verse/air))
chmod +x ./hmr.sh # [首次可选]
./hmr.sh
```

`/internal/v1/tasks/*` 相关接口会通过 model 层读取 PostgreSQL 中的 `requirement_tasks`、`requirement_nodes`、`skills`、`requirement_assets`、`documents`。

## 可用接口

| 接口 | 地址 | 响应 |
|------|------|------|
| Outer Ping | `GET /api/v1/aicp/ping` | `{"message":"pong"}` |
| Inner Ping | `GET /internal/v1/ping` | `{"message":"pong"}` |
| Get Task | `GET /internal/v1/tasks/:task_id` | 返回任务对象，包含需求标题/描述、`skill_id`、`skill_ids`、按同顺序排列的 `skills` 摘要，以及任务关联文档 |
| Update Task Status | `POST /internal/v1/tasks/:task_id/status` | `{"task_id":"task-1","status":"running"}` |
| Submit Task Result | `POST /internal/v1/tasks/:task_id/result` | `{"task_id":"task-1","status":"completed"}` |
