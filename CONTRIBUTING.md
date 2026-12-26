# 贡献指南（Contributing to ShipHelm）

感谢关注并参与 [ShipHelm](README.md) 的共建！在动手编码或提交 PR 前，请先阅读本指南与 [开发指南](docs/development.md)。

## 贡献流程

1. **确认范围与讨论**：
   - 修复小型缺陷或文档问题可直接提交 PR；
   - 涉及架构调整、公开 API 变更或新功能，建议先提交 GitHub Issue 讨论方案。
2. **Fork 与创建分支**：
   - Fork 本仓库并基于最新 `main` 创建独立功能/修复分支（如 `feat/xxx`、`fix/xxx`、`docs/xxx`）。
3. **启用本地 Git Hooks（推荐）**：
   ```bash
   git config core.hooksPath .githooks
   ```
   - `.githooks/pre-commit`：自动对暂存文件运行公开卫生与断链检查；
   - `.githooks/commit-msg`：校验提交标题符合 Conventional Commits 格式。
4. **保持最小完整改动**：
   - 遵循 [编码规范](.codex/rules/code-rule.md) 与对应模块目录的 `AGENTS.md`（若存在）；
   - 避免在单次 PR 中夹带无关格式化、跨模块重构或未授权的可选应用改动；
   - 文档或行为变化时同步更新相关文档。
5. **运行本地自检并提交 PR**：
   - 推送分支并向 `main` 发起 Pull Request；
   - PR 描述中写明改动背景、变更摘要、本地验证命令及结果；
   - 等待 GitHub Actions（`PR Checks`）通过并完成代码评审后合入。

## 提交信息规范（Conventional Commits）

所有提交标题须遵循 [Conventional Commits](https://www.conventionalcommits.org/) 格式：

```text
<type>(<scope>): <subject>
```

常用 `<type>` 说明：

- `feat`：新增用户可见功能或接口
- `fix`：缺陷修复或安全修复
- `docs`：文档新增与更新
- `refactor`：不改变外部行为的代码重构
- `test`：补充或修复自动化测试
- `chore`：构建脚本、依赖维护、配置与发布流程调整
- `ci`：CI 工作流配置调整

示例：

```text
feat(backend): support GitHub OAuth bootstrap admin
fix(local-gateway): stop reconnect loop on WS 4003 revocation
docs(security): add SECURITY.md and self-hosting guide
```

## 本地开发环境与检查命令

环境前置要求（Go 1.24+、Node.js >=20 / 建议 22 LTS、pnpm 10.12.4、Docker Engine + Compose v2）见 [开发指南](docs/development.md)。

### 1. 公开卫生、文档链接与包边界检查（所有改动必跑）

```bash
# 检查当前全部未提交改动
python3 scripts/shiphelm/check-hygiene.py --all-changed

# 按提交区间检查（与 PR CI 一致）
python3 scripts/shiphelm/check-hygiene.py --base origin/main --head HEAD

# 检查 packages/* 不得反向依赖 apps/*
python3 scripts/shiphelm/check-hygiene.py --check-packages-boundary
```

### 2. Backend（Go，`apps/backend`）

重型 Go 测试请统一限核串行运行，避免并发跑多套全量测试导致资源争抢：

```bash
cd apps/backend
GOMAXPROCS=2 go test -p 1 -count=1 ./internal/<pkg>
# 需要全量回归时：
GOMAXPROCS=2 go test -p 1 -count=1 ./...
```

### 3. Local Gateway（Go，`apps/local-gateway`）

```bash
cd apps/local-gateway
GOMAXPROCS=2 go test -p 1 -count=1 ./...
GOOS=linux GOARCH=amd64 go build ./...
GOOS=windows GOARCH=amd64 go build ./...
```

### 4. 共享 Go 包（`packages/*`）

修改 `packages/*` 时须同步验证全部下游消费端（`apps/backend`、`apps/local-gateway` 等）：

```bash
python3 scripts/shiphelm/check-hygiene.py --check-packages-boundary
for mod in packages/context-search packages/data-platform-contract packages/local-conversation-contract packages/safego; do
  (cd "$mod" && GOMAXPROCS=2 go test -p 1 -count=1 ./...)
done
```

### 5. Frontend（React + TypeScript，`apps/frontend`）

```bash
# 仓库根目录冻结安装公开依赖
pnpm install --frozen-lockfile

# 类型检查与公开构建
NODE_OPTIONS="--max-old-space-size=4096" pnpm --filter frontend typecheck
NODE_OPTIONS="--max-old-space-size=4096" pnpm --filter frontend build

# 按领域运行前端测试（在 apps/frontend 目录）
cd apps/frontend
pnpm test:ui
pnpm test:activity
pnpm test:task-management
```

### 6. MCP Server（Node / TypeScript，`apps/mcp-server`）

```bash
cd apps/mcp-server
pnpm typecheck
pnpm build
pnpm test
```

## 公开卫生与合规要求

- **零凭据与零内部地址**：严禁提交真实 API Key、Token、Cookie、私钥、内部测试域名或真实个人/员工业务数据；
- **零编译产物**：严禁提交编译后的二进制或发布归档（如 `apps/local-gateway/local-gateway`、`apps/local-gateway/dist/`、`publish-artifacts/`）；
- **开源协议**：本项目采用 [Apache License 2.0](LICENSE)。向本仓库提交贡献即表示您同意依据 Apache-2.0 第 5 条授权您的贡献内容。新增第三方依赖须与 Apache-2.0 兼容，不得引入 GPL/AGPL 等强传染性或未授权商业依赖；
- **安全漏洞**：若发现安全隐患，请勿提交公开 Issue 或 PR，遵循 [SECURITY.md](SECURITY.md) 进行私密披露。
