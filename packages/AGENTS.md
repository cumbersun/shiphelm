# Shared Packages AGENTS.md

遵循根 [AGENTS.md](../AGENTS.md) 与 [.codex/rules/code-rule.md](../.codex/rules/code-rule.md)。本目录存放跨 Go 应用复用的底层契约与通用包。

## 硬不变量

1. **单向依赖（DAG 叶子）**：`packages/*` 严禁反向导入任何 `apps/*` 代码；严禁引入公司私有 Go 模块或硬编码内部域名白名单。本目录属于根规则中的协调者门控跨端共享契约区，不归属单一应用泳道。
2. **模块边界稳定**：禁止为临时通过单测而擅自拆分、合并或重命名 Go module（例如 `packages/data-platform-contract/bugprogress/v1` 按既有决议保留原位）；任何模块结构调整须先经用户确认。
3. **契约兼容与全消费端回归**：线协议与共享类型变更保持向后兼容，修改后必须同步回归全部上游消费应用：
   - `local-conversation-contract` → `apps/backend` + `apps/local-gateway`
   - `data-platform-contract` / `context-search` → `apps/backend` + `apps/data-platform`
   - `safego` → `apps/backend`

## 验证命令

```bash
# 在具体改动包目录下执行
GOMAXPROCS=2 go test -p 1 -count=1 ./...
```
