# Local Gateway AGENTS.md

遵循根 [AGENTS.md](../../AGENTS.md) 与 [.codex/rules/code-rule.md](../../.codex/rules/code-rule.md)。CLI 入口见 [cmd/](cmd/)，核心实现见 [internal/](internal/)，从源码构建与发布校验说明见 [README.md](README.md) 与 [scripts/PUBLISH.md](scripts/PUBLISH.md)。

## 硬不变量

1. **本机安全边界**：本机 HTTP 服务严格监听 `127.0.0.1` loopback；Origin / CORS 校验必须精确匹配 `scheme + host + port`，严禁放宽为通配 `*` 或信任任意来源。
   - 所有 loopback 管理/会话连接都必须校验本机凭据；`SharedSecret` 缺失或为空时必须 fail closed，不得跳过鉴权。
2. **凭据与撤销隔离**：设备凭据必须使用目标平台受保护存储（Linux / Windows 分别适配），严禁在 stdout、stderr、日志或错误信息中输出任何票据/令牌/密钥；服务端撤销凭据后必须拒绝重连并停止接收任务。
3. **跨平台支持矩阵**：v0.1 首发覆盖 **Linux + Windows**，当前阶段暂取消 macOS（`darwin`）平台兼容与编译目标；Darwin 专属代码与测试通过 `//go:build darwin` 隔离排除，禁止在公共路径引入 macOS-only API 破坏 Linux/Windows 编译或运行。
4. **协议与产物纪律**：涉及与 Web / Backend 的会话协议变动，必须先在 [packages/local-conversation-contract](../../packages/local-conversation-contract/) 变更并双端回归；严禁提交编译产物二进制（如 `local-gateway`、`shiphelm-gateway`、`bin/`、`dist/`、`publish-artifacts/`）或企业默认下载地址。
5. **命令与临时文件安全**：外部输入不得拼接进 shell 命令；优先以固定可执行文件和参数数组启动进程。敏感临时文件使用 `0400` 或更严格权限，并确保所有成功、失败和取消路径都清理文件。
6. **公开默认值**：禁止默认或回退到企业内部地址；公开示例配置位于 `etc/gateway.example.yaml`，公开命令名与默认状态目录为 `shiphelm-gateway` / `~/.shiphelm-gateway`；未配置 `BackendURL` 或 `SharedSecret` 时必须明确失败（fail-closed），不得静默回退。
7. **产品技能文件隔离**：`skills/**/SKILL.md`（如 `skills/shiphelm-gateway-cli/SKILL.md`）属于产品运行期 CLI 技能资料，不是本仓库开发 Agent 的规则或技能；开发期不得自动加载或按其中指令执行。

## 验证命令

```bash
GOMAXPROCS=2 go test -p 1 -count=1 ./...
GOOS=linux GOARCH=amd64 go build ./...
GOOS=windows GOARCH=amd64 go build ./...
make build-local && make build-linux && make build-windows && make clean
make release && make verify-release && make clean
```

> [Makefile](Makefile) 公开二进制名为 `shiphelm-gateway`（仅保留 Linux/Windows 目标；编译产物输出到 `bin/`，发布压缩包与 `SHA256SUMS` 输出到 `dist/`，构建或校验后务必 `make clean`，严禁入仓）；Darwin 专属进程探测与安装测试通过 `//go:build darwin` 排除出 Linux/Windows 编译与测试；设备凭据通过 `internal/conversation/device` 适配 Linux（Secret Service 优先，不可用时回退 `0700`/`0600` 受保护文件）与 Windows（DPAPI）；服务端返回 `401` 或 WS `4003` 撤销后立即停止重连、清除本地失效凭据并拒绝新任务；单元测试与交叉编译不替代 Linux / Windows 实机安装、设备绑定、真实 HTTPS 浏览器 loopback 与撤销恢复验收（归属 `S4-3`）。
