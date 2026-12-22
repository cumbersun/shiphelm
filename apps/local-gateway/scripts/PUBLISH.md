# 本地打包，通过制品发布

在仓库根目录执行：

```bash
./apps/local-gateway/scripts/build-publish.sh --notarize
```

需要本地 Go 1.24+、Xcode 命令行工具、zip，以及已安装在钥匙串的 Developer ID 签名证书。
脚本默认加载 local-gateway/.env.dev（存在时）；也支持在 `--notarize` 前指定 `.env.prod`。
签名配置为 `MACOS_CERT_NAME`，公证配置为 `APPLE_ID`、`APPLE_TEAM_ID`、`APPLE_PASSWORD`。
不传 `--notarize` 时仍签名，但跳过公证。裸 CLI 二进制不执行 staple，公证依赖在线校验。

脚本不连接 S3、不需要 Docker。它编译 Linux/macOS × amd64/arm64，签名并公证 macOS 二进制后，
将二进制、四个 ZIP、安装/卸载脚本、Skills、构建信息和 SHA256SUMS 写入
`apps/local-gateway/publish-artifacts/`。失败时保留上次成功的发布包。
ZIP 内的脚本和 Skills 与镜像上传使用同一份快照。

## 产物不进入 Git

`publish-artifacts/` 是生成目录，已被忽略；不要使用 `git add -f` 提交。
GitLab 在推送和合并请求流水线中检查 Git 跟踪文件，发现该目录中的文件会失败。
原始脚本与 Skills 仍从 `scripts/`、`skills/` 维护；不要手改产物中的副本。

### 在已有产物的机器上构建镜像

完成上面的编译、签名和公证后，在同一工作区执行：

```bash
(cd apps/local-gateway/publish-artifacts && shasum -a 256 -c SHA256SUMS)
docker build -f apps/local-gateway/Dockerfile.publish -t codriver-gateway-publish .
```

Git 忽略规则不影响 Docker 读取本地构建上下文。构建好的镜像通过现有镜像仓库交付，
容器仍使用部署环境的角色身份上传 S3；不需要把二进制写回 Git。

### 由独立 CI / Nimbus 环境构建镜像

只拉取源码不再包含安装包。签名机器应将**同一次构建的完整目录**作为 CI 制品或上传到
制品存储，并使用提交号及构建编号区分版本；不要混用不同版本的二进制、校验文件和脚本。
例如在签名机器打包至仓库外（不要提交压缩包）：

```bash
tar -czf /tmp/codriver-gateway-publish-artifacts.tar.gz -C apps/local-gateway publish-artifacts
```

在发布构建环境中，从制品存储取得指定版本的压缩包后，在干净的源码工作区还原并构建：

```bash
tar -xzf /tmp/codriver-gateway-publish-artifacts.tar.gz -C apps/local-gateway
(cd apps/local-gateway/publish-artifacts && sha256sum -c SHA256SUMS)
docker build -f apps/local-gateway/Dockerfile.publish -t codriver-gateway-publish .
```

制品只能来自可信的签名构建任务；下载身份由 CI 配置，不写入仓库或镜像。
现有仅通过 Git 获取 `publish-artifacts/` 的 Nimbus 任务必须先增加制品还原步骤，
或改用前一种方式交付已构建镜像，再进行下一次 Gateway 发布。
源码 Dockerfile 仍保留，但它不能替代 macOS 签名、公证产物的发布流程。

## 团队同步

这是普通删除提交，不改写历史、不强推，其他开发正常合入 master 即可。
拉取时 Git 可能删除原来跟踪的产物；有本地修改时先备份到仓库外。
旧分支若出现安装包的修改/删除冲突，统一保留删除结果，需要的产物重新生成或下载。
不要为解决冲突把产物重新提交。本次不清理历史对象，因此历史克隆体积不会立即减少。

## 发布容器

镜像校验发布包 SHA256，不重新编译。Dockerfile 专用的 dockerignore 确保 Skills 文档和 bin 产物
不会被根目录规则排除，并且不包含本地环境文件。
默认启动时先上传 S3，成功后启动 gateway server；上传失败则容器退出非零。
若只需要执行一次上传，将容器命令覆盖为：

```bash
docker run --rm codriver-gateway-publish ./bin/codriver-gateway publish
```

以上运行命令需要放在已注入工作负载身份的测试环境中；仅构建镜像不会获得角色权限。
沿用现有部署向容器注入身份（例如 ServiceAccount 的 Web Identity token 或容器凭证端点），
并确保角色有目标 Bucket/前缀的 `s3:PutObject` 权限，以及容器能访问 S3 和身份服务。
保留平台注入的 AWS 环境变量及 token 挂载，不把 token 或凭证打进镜像。

容器配置至少包括：

```text
GATE_CODRIVER_PUBLISH_S3_Bucket=<测试环境 bucket>
GATE_CODRIVER_PUBLISH_S3_Region=ap-northeast-1
GATE_CODRIVER_PUBLISH_S3_BaseURL=https://<bucket>.s3.ap-northeast-1.amazonaws.com
```

`BaseURL` 用于向 install.sh 注入实际下载地址。其他前缀、Endpoint、server 配置沿用现有部署。
删除旧的 `GATE_CODRIVER_PUBLISH_S3_AccessKey` / `SecretKey`，并清除历史静态
`AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` / `AWS_SESSION_TOKEN` 配置，使用默认凭证链的角色身份。
原有 Dockerfile 保留；发布本地公证产物时应选择 `Dockerfile.publish`。
