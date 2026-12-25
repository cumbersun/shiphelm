# 从源码构建发布制品与校验和

ShipHelm Local Gateway v0.1 覆盖 **Linux（`amd64` / `arm64`）** 与 **Windows（`amd64`）**，发布制品全部通过公开 Go 工具链从源码构建，不依赖私有镜像或内部发布源。

## 1. 一键从源码打包并生成 SHA256SUMS

在仓库根目录执行：

```bash
./apps/local-gateway/scripts/build-release.sh
```

或在 `apps/local-gateway` 目录执行：

```bash
make release
```

构建完成后，产物输出到 `apps/local-gateway/dist/`（已被 `.gitignore` 忽略，严禁提交入仓）：

- `shiphelm-gateway-linux-amd64` / `shiphelm-gateway-linux-amd64.zip`
- `shiphelm-gateway-linux-arm64` / `shiphelm-gateway-linux-arm64.zip`
- `shiphelm-gateway-windows-amd64.exe` / `shiphelm-gateway-windows-amd64.zip`
- `BUILD_INFO`（记录构建版本、Git 提交号、构建时间与目标平台）
- `SHA256SUMS`（所有发布文件的 SHA-256 校验和）

可选参数：

- `--version <ver>`：覆写编译注入的版本号（默认沿用源码定义）
- `--output-dir <dir>`：指定输出目录（默认 `apps/local-gateway/dist`）

## 2. 校验 SHA256SUMS

```bash
(cd apps/local-gateway/dist && sha256sum -c SHA256SUMS)
```

所有条目均输出 `OK` 且退出码为 `0` 即表示校验通过。也可以在 `apps/local-gateway` 目录直接运行 `make verify-release`。

## 3. 清理本地产物

发布或本地校验完成后，清理临时构建目录以保持工作区洁净：

```bash
(cd apps/local-gateway && make clean)
```

> **产物不入仓**：`dist/`、`bin/`、`publish-artifacts/` 均为本地生成目录，严禁使用 `git add -f` 提交。

## 4. 可选：构建公开容器镜像

`apps/local-gateway/Dockerfile.publish`（与 `apps/local-gateway/Dockerfile`）均基于公开镜像（`golang:1.24-alpine` 与 `alpine:3.22`）从源码直接构建并在镜像构建阶段执行 `sha256sum -c SHA256SUMS`：

```bash
docker build -f apps/local-gateway/Dockerfile.publish -t shiphelm-gateway-publish .
```

镜像不包含任何 `.env`、凭据或内部默认发布源；若自托管部署需要将制品同步到自有对象存储，请按部署环境文档显式配置目标存储与凭据。
