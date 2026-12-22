# ShipHelm v0.1 候选路径清单

WBS 8.1 草案，按 `24bf773dc` 顶层跟踪路径盘点。纳入表示进入逐文件复核，替换表示由对应工作包生成公开版本。当前所有待纳入或替换路径均待内容与授权审核，候选快照只接收经确认的具体文件。

| 顶层路径 | 处置 | 负责人及复核重点 |
| --- | --- | --- |
| `apps/` | 条件纳入 | 各组件负责人只提报 Backend、Web、核心 MCP、Local Gateway 的必要文件。 |
| `packages/`、`contracts/` | 条件纳入 | 架构核对四组件依赖闭包，逐项说明协议、共享包和测试用途。 |
| `deploy/`、`docker-compose.yml` | 替换 | 自托管负责人提供公共 Compose、Dockerfile、代理和迁移入口。Kubernetes 暂延期。 |
| `.dockerignore`、`.gitignore`、`.env.example`、`.npmrc` | 替换 | 发布清理私有源、默认内部地址和凭据样例，以实际公开构建输入为准。 |
| `package.json`、`pnpm-workspace.yaml`、`pnpm-lock.yaml` | 替换 | Web 与发布收窄 workspace，按公共依赖重新解析锁文件。 |
| `patches/` | 条件纳入 | Web 对照锁文件保留实际使用且获授权的补丁。 |
| `.gitlab-ci.yml` | 替换 | 发布以公开 runner 流水线承接构建和制品校验。 |
| `Makefile`、`scripts/` | 替换或逐文件纳入 | 发布与后端审核命令、迁移依赖和合成数据，排除内部发布、监控和运维入口。 |
| `README.md`、`docs/`、`design/` | 替换或逐文件纳入 | 内容负责人提报公开实测文档和授权素材，逐项核对链接、附件、截图及生成资源。 |
| `AGENTS.md`、`CLAUDE.md`、`CONTEXT.md`、`RD-SOP.md` | 条件纳入 | 仓库维护仅提报公开贡献所需的规则，并核对依赖链接。 |
| `.agents/`、`.claude/`、`.codewhale/`、`.codex-tmp/`、`.codex/`、`.grok/`、`.nexus/`、`.opencode/`、`.ray/`、`install-plugin.sh` | 排除 | 仓库维护核对内部工具和插件入口无公开构建引用。 |
| `artifacts/`、`output/`、`outputs/`、`task-reports/`、`0-资源池0914.html` | 排除 | 内容负责人核查构建上下文和资产同步均无引用。 |

## 复核交接

- Backend 与 Gateway 逐个对照 Go module、replace、Docker COPY、嵌入文件和迁移入口。Gateway 的跟踪二进制和旧发布资源排除，由公共 CI 重新构建。
- Web 对照 workspace、import、Vite 静态目录和同步脚本。内部知识库、真实需求夹具及企业安装提示由公开帮助和合成示例替换。
- 核心 MCP 对照 npm 分发文件和独立安装文档。Console、Desktop、Agent MCP、Data Platform、Event Consumer、ABee 的应用目录排除，并清理跨应用 import、部署及打包入口。
- 仓库维护记录基线相对路径、处置、负责人、引用方以及内容、授权与凭据复核结论。公开许可证及第三方声明待 WBS 1.3 落定后纳入。父目录过程文档和 ZIP 不属于当前基线。
- 8.4 使用逐文件批准清单生成新仓库首个提交。8.2 单独核对 dist、镜像、MCP 包及 Gateway 安装制品，记录与候选提交对应的摘要和审查结论。
