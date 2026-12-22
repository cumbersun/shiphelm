# Auth 导航

## 核心职责

平台认证：JWT 签发与校验、SSO Verifier、内置用户 Store、Auth 中间件配置加载。

## 关键文件与入口

- [`auth.go`](./auth.go) — 认证主逻辑与中间件入口。
- [`jwt.go`](./jwt.go) — JWT 解析与生成。
- [`store.go`](./store.go) — 用户/会话 Store。
- [`config.go`](./config.go) — Auth 配置结构。
- [`builtin.go`](./builtin.go) — 本地/内置用户。
- [`types.go`](./types.go) — Auth 相关类型。

## 典型业务调用链

```text
HTTP Request → middleware/auth → pkg/auth 校验
  → ctxkey 注入 userId
  → Handler / Logic
```

上级：[`../README.md`](../README.md)
