# Config 导航

## 核心职责

YAML 配置与 Go 结构体映射：RestConf、数据库、Redis、SSO、Lark、Nexus、Telemetry、Limen 代理、Storage 等。由 `gateai_aicp.go` 通过 go-zero `conf.Load` 加载。

## 关键文件与入口 (Files & Entrypoints)

- [`config.go`](./config.go) — 根 `Config` 结构体
- [`auth_redis.go`](./auth_redis.go) — 认证 Redis 配置
- [`context_sync_test.go`](./context_sync_test.go) — Context 同步配置测试

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
-f etc/aicp-local.yaml 或 Nacos 拉取
  → config.Config
  → svc.NewServiceContext
  → 各 pkg Client 读取 Config 子段（如 Config.Limen、Config.Nexus）
```

本地样例：[`../../etc/aicp-local.yaml`](../../etc/aicp-local.yaml)。Nacos 模式见 `docs/deployment/nacos-env-coexistence-spec.md`。上级：[`../../entry.md`](../../entry.md)
