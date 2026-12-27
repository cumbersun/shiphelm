# ShipHelm Local Gateway (`shiphelm-gateway`)

ShipHelm Local Gateway 是运行在本机的常驻守护进程，仅监听 `127.0.0.1` loopback（默认端口 `18082`），用于在受信任的本机浏览器与自托管 ShipHelm Backend 之间建立设备通道并调度本机 AI 编码工具。

- 详细运行说明与命令清单见 [用户使用手册](cmd/docs/shiphelm-gateway用户手册-zh.md)（也可执行 `shiphelm-gateway help-doc` 导出）。
- 安全命令白名单与边界说明见 [SECURITY.md](SECURITY.md)。
- 公开示例配置见 [etc/gateway.example.yaml](etc/gateway.example.yaml)（默认状态目录 `~/.shiphelm-gateway/`）。

## 从源码构建

前置条件：Go 1.24+、`sha256sum`（或 `shasum`）、`zip`（或 `python3`）。

```bash
cd apps/local-gateway

# 编译当前主机架构到本地 bin/shiphelm-gateway（Windows 为 .exe）
make build-local

# 交叉编译 v0.1 首发目标平台（Linux amd64/arm64 + Windows amd64）
make build
```

## 生成发布压缩包与校验 `SHA256SUMS`

在仓库根目录执行：

```bash
./apps/local-gateway/scripts/build-release.sh
(cd apps/local-gateway/dist && sha256sum -c SHA256SUMS)
```

或在 `apps/local-gateway` 目录使用 `Makefile`：

```bash
make release
make verify-release
make clean
```

产物写入被 `.gitignore` 忽略的 `apps/local-gateway/dist/`，包含：

- `shiphelm-gateway-linux-amd64` / `shiphelm-gateway-linux-amd64.zip`
- `shiphelm-gateway-linux-arm64` / `shiphelm-gateway-linux-arm64.zip`
- `shiphelm-gateway-windows-amd64.exe` / `shiphelm-gateway-windows-amd64.zip`
- `BUILD_INFO`、`SHA256SUMS`

> 交付前务必运行 `make clean` 清理 `bin/` 与 `dist/`，严禁将编译二进制或压缩包提交入仓。更多发布与公开容器构建说明见 [scripts/PUBLISH.md](scripts/PUBLISH.md)。

多环境切换需要部署方显式配置双端映射；详见 [Gateway 环境切换配置](../../docs/architecture/gateway-environments.md)。
