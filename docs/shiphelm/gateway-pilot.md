# Gateway Linux 与 Windows 技术试点

面向 M1 和 WBS 6.3、6.6、6.8。源码基线 `24bf773dc`，首轮只做静态预检。试点候选为 Codex CLI，同一候选版本在原生 Linux x86-64 和 Windows x86-64 验证。具体系统、浏览器和 CLI 版本由 1.1 根据试点结果确认。

| 项目 | 当前证据 | 试点前需要补齐 |
| --- | --- | --- |
| Linux 运行 | 发行脚本包含 Linux amd64、arm64，维护入口使用用户级 systemd，仓库已有 Linux autostart 检查。 | 6.6 在真实用户会话验证工具发现与停止，并接入受保护的设备凭据存储。当前绑定和忘记设备沿用 MacKeychain，其实现调用 macOS 的 security 命令。绑定请求和 Backend 校验目前都限定 Darwin，两端平台标识需按 1.2.2/6.1 同步调整。 |
| Windows 运行 | 当前发行脚本的目标只有 Linux 与 Darwin，autostart 支持范围同样限于这两类。 | 6.8 提供原生构建和用户级运行方式，接入对应的受保护凭据存储，并验证带空格及非 ASCII 的路径、停止与重启。 |
| Codex CLI | 仓库已有 Codex 适配器、连接测试及事件样例。本机 `codex --version` 返回 `codex-cli 0.178.0`。 | 两端从拟用的公共分发入口固定同一版本，在普通用户会话验证 Gateway 能发现工具、加载测试账号配置并读取流式事件。 |
| 浏览器 | 当前 Web 连接本机 `127.0.0.1:18082`，设备另有面向 Backend 的 WS。 | 依照 1.2.2 的连接契约，在 HTTPS 候选环境验证浏览器 loopback 授权和设备 WSS，记录同一次会话的两侧可观察结果。 |

## 一次试点的验收流程

1. 用干净的普通用户账号启动候选 Gateway 和已固定版本的 Codex CLI。记录系统、架构、浏览器、制品版本及摘要。验证本机工具在指定临时目录可启动，测试目录只包含合成文件。
2. 从候选 HTTPS 站点登录并绑定设备。观察绑定和设备 WS 上线，重启 Gateway 确认设备凭据仍可使用，再验证后端撤销会终止访问。
3. 在浏览器按正常 UI 发起一次本地任务并观察状态回传。再开启对话，读取合成文件并观察多段输出，发起第二轮后取消。记录事件顺序、取消结果和重新打开页面时能读取的历史。
4. 重复浏览器本地网络权限拒绝及恢复场景，检查 UI 呈现和恢复路径。两端使用同一组场景，记录缺失项并移交对应的 6.x 工作包。

试点通过需有 Linux 与 Windows 两端真实运行证据。安装器更新、签名发行及完整跨端回归分别由 6.5 和 9.1 验收。

## 预检证据

本地环境为 Ubuntu 24.04.5 LTS、x86-64。当前 PATH 有 Node 和 Codex CLI，未发现 Go、PowerShell 或 Chromium/Chrome。当前用户的 systemd bus 不可用。使用空白临时配置目录和精简进程环境启动 Codex 0.178.0 的 stdio app-server，JSON-RPC initialize 返回成功。未执行模型调用、HTTPS 浏览器流程或原生 Windows 验证。

- [发行目标](../../apps/local-gateway/scripts/build-publish.sh)、[Linux autostart 检查](../../apps/local-gateway/scripts/test-linux-autostart.sh)与 [systemd 入口](../../apps/local-gateway/internal/maintenance/autostart.go)
- [绑定命令](../../apps/local-gateway/cmd/bind.go)、[设备凭据存储](../../apps/local-gateway/internal/conversation/device/keychain.go)与 [Codex 连接测试](../../apps/local-gateway/internal/conversation/provider/codex_connection_test.go)
- [Web 对话入口](../../apps/frontend/src/views/local-conversation/session.ts)与 [设备 WS 客户端](../../apps/local-gateway/internal/conversation/platformclient/client.go)

## 本地构建与兼容检查

用临时 Go 1.25.11、公共 Go proxy 及 `-mod=readonly` 执行 `go test ./internal/conversation/device ./internal/conversation/provider ./internal/maintenance`，三组通过。共享协议模块的 `go test -mod=readonly ./...` 通过。Linux amd64 静态构建通过，临时空白配置下运行产物的 `--help` 正常。仓库的可丢弃容器 systemd 脚本已通过。首次运行中真实登录场景因维护套件先运行而遇到已有测试目录，将要求空目录的登录场景放到维护套件之前后，两组均通过。

Windows amd64 交叉构建已复现 Unix API 编译阻断。lifecycle 使用 `Flock` 与进程信号，attachments 使用 Unix 文件所有者和 no-follow 打开，skillcache 也使用文件锁及 no-follow 打开，providersetup 依赖 Unix 进程组创建及终止。6.8 需为这些能力建立平台实现，并覆盖锁竞争、拒绝非预期链接、进程树取消及重启；Go 交叉构建通过后仍需在原生 Windows 验证。两端设备绑定还需要 Backend 允许对应平台标识。

完成试点仍需要带用户级 systemd 会话的 Linux 目标环境、原生 Windows runner、目标浏览器与 HTTPS 测试站点，以及测试用 OAuth 应用和可用于模型调用的测试账号。已验证的空白配置握手可以作为 CLI 启动的单独证据。
