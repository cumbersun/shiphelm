# Etc 导航

## 核心职责

服务 YAML 配置：RestConf、数据库、Redis、第三方集成、Telemetry。入口 `-f` 指向的文件决定 Nacos 或本地全量加载模式。

## 关键文件与入口 (Files & Entrypoints)

- [`aicp-api.yaml`](./aicp-api.yaml) · Nacos 连接配置，需显式选择。
- [`aicp-local.yaml`](./aicp-local.yaml) · 默认本地全量配置。

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```bash
# 默认本地配置
go run .

# 可选 Nacos
go run . -f etc/aicp-api.yaml
```

`Databases.default` 为 PostgreSQL 连接；校验与配置结构见 [`internal/config/pgconf.go`](../internal/config/pgconf.go) 与 [`aicp-local.yaml`](./aicp-local.yaml)。上级：[`../entry.md`](../entry.md)

## 自动信息审查测试白名单

在本地 YAML 或 Nacos 的完整业务配置中设置：

```yaml
RequirementReviewAI:
  Enabled: true
  InfoReviewSkipUserIDs:
    - "测试用户的 UUID"
```

`InfoReviewSkipUserIDs` 默认空列表，按自动审查触发人的 userId 匹配，覆盖创建需求及节点重新完成的共用入口。命中后不调用 AI，沿用现有 AI 失败后的人工确认状态与页面表现；信息审查工作项不会自动完成，确认前仍阻塞后续流程。质量审查、现有重试规则与历史记录不变。`Enabled: false` 时仍沿用原有全局关闭后的自动通过逻辑。此白名单仍需要 PostgreSQL 和 MongoDB 正常可用。
