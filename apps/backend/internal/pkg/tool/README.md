# Tool 导航

## 核心职责

Agent/MCP 工具相关辅助：tool call disposition 判定等横切逻辑。

## 关键文件与入口

- [`disposition.go`](./disposition.go) — Tool disposition 规则。
- [`disposition_test.go`](./disposition_test.go) — 单测。

## 典型业务调用链

```text
Agent MCP Handler → pkg/tool/disposition → 允许/拒绝 tool 执行
```

上级：[`../README.md`](../README.md)
