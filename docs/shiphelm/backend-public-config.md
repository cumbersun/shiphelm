# Go 私有依赖与公开启动路径

以集成任务的原始基线 `24bf773dc` 为盘点起点。Backend 属于 v0.1，Event Consumer 和 Data Platform 的默认交付仍按首发能力清单。

| 依赖 | 正常入口和消费方 | 公开交付核对 |
| --- | --- | --- |
| `dbresolver` | Backend `internal/config/pgconf.go` 的 YAML/JSON 数据库配置，配置测试构造 `DSN` | 现有字段大小写和连接串处理，主写库、可选读库、连接池、错误暴露。 |
| `gorm-zero` | Backend `internal/svc/service_context.go` 实例化 GORM 与生成模型用的 SQL 连接；`cmd/lark-abee-local` 与数据库测试也调用连接入口 | 真实 PostgreSQL 启动、查询、写入、事务回滚与跨模型写入。若读写路由取决于 resolver，明确事务中和直接使用底层连接时的行为。 |
| `gateio-lib-base-go` | Backend `internal/config/config.go` 的 Nacos bootstrap、业务配置读取及发布协调器；Event Consumer `internal/config/nacos.go` 启动时加载 default | 公开本地文件正常启动、配置缺失明确报错、环境变量覆盖、配置改动后的状态，遗留部署的 Nacos 命名空间/组/凭据及配置格式。Event Consumer 只在启动时读取。 |
| Nacos 私有 fork 与间接依赖 | 基线的 Backend、Event Consumer、Data Platform 各自有版本替换，前两者额外包含 `git.fulltrust.link/tp/go-common/*` 等间接引用 | 每个 module 独立使用公开 GOPROXY 生成和检查依赖树，验证上游 SDK 是否支持原配置部署模式。Data Platform 是单独的延期模块。 |

## 当前集成状态

Backend 现使用仓库内 PostgreSQL 单主库配置与公开 GORM PostgreSQL 驱动，生成模型与 GORM 共享主连接池。默认启动走 `etc/aicp-local.yaml`，保留可选的 Nacos bootstrap 和校验后的配置热更新。从应用 Go 源码及 Go 模块清单复查，三个私有模块和 Nacos 私有 fork 已退出。当前参数见 [PostgreSQL 连接配置](../deployment/pgsql-connection-spec.md#当前连接配置)和 [Nacos 启动方式](../deployment/nacos-env-coexistence-spec.md#当前启动方式)。

发布入口有独立的镜像阻断。根 `docker-compose.yml` 以仓库根为构建上下文，后端使用 `apps/backend/Dockerfile`，前端使用 `apps/frontend/Dockerfile`。两者基线均依赖私有基础镜像。Compose 明确关闭 Nacos、挂载本地配置，PostgreSQL 只自动应用 V001。后端镜像默认走 `etc/aicp-api.yaml` 的 Nacos 路径。重复复制的本地 Go module 也应随公开镜像入口核对。Gateway 正常 Dockerfile 使用公共 Golang/Alpine，`Dockerfile.publish` 仍引用私有基础镜像。Event Consumer 的默认 Dockerfile 同样使用私有基础镜像，并显式用 `etc/event-consumer-api.yaml` 启动。其 `etc/event-consumer-local.yaml` 是独立文件路径。

公开启动验收分别执行 Go 命令、仓库根 Docker build、Compose 启动和健康检查。对空数据库应用约定的迁移流并访问实际后端入口。依赖检查至少应覆盖：

```sh
rg -n 'dbresolver|gorm-zero|gateio-lib-base-go|git\.fulltrust\.link' apps --glob 'go.mod' --glob 'go.sum' --glob '*.go'
rg -n 'nexus-.*fulltrust|GOPROXY|GOPRIVATE' apps deploy --glob '*Dockerfile*' --glob '*.yml' --glob '*.sh'
```

Event Consumer 已用公开 Nacos SDK 构建 worker。使用独立 Nacos 2.5.1 和 PostgreSQL 16，以合成 YAML 和现有 `etc/event-consumer-api.yaml` 运行实际 worker，`/readyz` 返回 `ready`。这次验证使用 loopback、单节点 Nacos 和合成配置。带身份认证的遗留部署仍待其环境核对。

Event Consumer 与 Data Platform 的公开 Go 模块图均解析到 `github.com/nacos-group/nacos-sdk-go/v2 v2.3.1`。Data Platform 沿用现有 Nacos 调用。两个延期组件的内部镜像和目标部署验证仍按各自发布工作包处理。
