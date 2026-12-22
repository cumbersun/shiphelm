# Pkg 导航

## 核心职责

Backend 内部可复用客户端与横切能力：认证、外部 SaaS 集成、Webhook、Context 同步、Agent 凭证等。

## 关键文件与入口

- [`auth/README.md`](./auth/README.md) — JWT / SSO / 内置用户认证。
- [`service/README.md`](./service/README.md) — 对外部 HTTP 服务的薄封装。
- [`tool/README.md`](./tool/README.md) — MCP tool disposition 等工具辅助。
- `larknotify/` — 飞书通知与卡片推送。
- `larkopenapi/` / `larkcallback/` — 飞书 Open API 与回调验签。
- `nexus/` — Nexus Wiki 客户端。
- `gitlab/` — GitLab API 客户端。
- `multica/` — Multica 平台客户端。
- `webhook/` — Webhook 签名与 Secret 存储。
- `contextsync/` — Agent 上下文文件同步合约。
- `agentcredential/` — Agent API 凭证。
- `limenproxy/` — Limen SSE 代理。

## 典型业务调用链

```text
Logic → pkg/* Client → 外部 HTTP / 消息通道
```

各子包内部流转见对应源码；认证入口见 `auth/` README。

上级：[`../../entry.md`](../../entry.md)
