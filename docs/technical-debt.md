# 技术债务与发布阻断

这是当前仍影响 v0.1 的问题清单，不收录已完成事项。状态依据当前源码和仓库配置；关闭条目时删除本行，解决依据由 Git 记录。P0 必须在公开候选前关闭；P1 必须在稳定发布前关闭，或由维护者明确接受并记录延期。

| ID | 优先级 | 问题与证据 | 退出条件 |
| --- | --- | --- | --- |
| TD-01 | P0 | Backend Dockerfile 已公开化（S1-7）；Frontend、Event Consumer 等 Dockerfile 仍使用私有基础镜像；Frontend 还包含内部上传和 Console 构建路径。 | 首发镜像全部使用公开基础镜像；空缓存构建与 Compose 冷启动通过。 |
| TD-02 | P0 | Frontend 仍直接依赖 `@gate/*` 与私有包源；`build` 前运行产品知识同步脚本。 | 首发依赖公开可安装；内部知识和同步钩子退出公开构建；公开锁文件冻结安装通过。 |
| TD-03 | P0 | Backend 侧公开认证闭环已由 `S1-4` + `S1-5` 完成（GitHub OAuth、显式本地登录开关、首位管理员显式引导与开源 Profile 默认关闭 `/api/auth/login/sso`）；剩余 Frontend 登录流与界面接入归属 Stage 2 `S2-5`。 | Frontend 公开登录流接入 `GET /api/auth/providers`、GitHub OAuth 与可选本地登录，完成前后端端到端登录、会话撤销与跨空间拒绝验收后关闭本条目。 |
| TD-04 | P0 | Backend 侧跨平台（Linux/Windows）Gateway 绑定校验、设备列表/主动撤销接口与活跃 WS 即时断连已由 `S3-3` 完成；Gateway 企业默认地址与空 `SharedSecret`/通配 CORS 旁路已由 `S3-4` 清除并闭合；Local Gateway Linux/Windows 跨平台编译、平台受保护凭据存储（Linux Secret Service + `0600` 回退 / Windows DPAPI）与客户端撤销断连停机闭环已由 `S3-5` 完成；剩余前端设备管理页对接（`S3-6`）、公开构建发行与安装引导脚本跨平台改造（`S3-7`）以及 Linux/Windows 实机绑定、凭据保护与撤销重连验收（`S4-3`）待完成后关闭本条目。 | 无企业默认地址；Linux/Windows 原生绑定、设备凭据保护、撤销和重连实机通过。 |
| TD-05 | P0 | Backend 侧独立 MCP 个人凭据（`shmcp_`、`mcp_personal_tokens`、Outer `/api/mcp/tokens*` 与 Inner 四项路由独立 Bearer 鉴权及跨空间隔离）已由 `S3-1` 完成；MCP Server 客户端独立 `SHIPHELM_MCP_TOKEN` 校验、`Authorization: Bearer` 传输与 `401`/`403`/零泄露错误映射已由 `S3-2` 完成；剩余 Frontend 管理页对接（`S3-6`）及全链路撤销验收待交付。 | 凭据可签发、限权、轮换、撤销；Backend 对四项工具执行身份和资源授权，跨空间负例通过，且 MCP Server 客户端与 Frontend 管理页端到端闭环后关闭。 |
| TD-06 | P0 | 公开有序迁移集（`001~015`，含全部保留业务模块基线与全量表对账脚本）及合成 `demo-seed.sql` 已由 `S1-6a` + `S1-6b` 收口冻结；根 Compose `migrate` 服务接入（`S1-7`）待端到端冷启动实测确认。 | 根 Compose 端到端冷启动实测确认 `migrate` 自动迁移与 Backend 健康就绪后关闭本条目。 |
| TD-07 | P0 | Backend/Frontend/可选应用的 Docker 配置和仓库配置仍含企业域名、内部默认值或集成路径。 | 对首发源码、依赖、配置、容器、脚本和制品完成卫生扫描；默认自托管非 GitHub 外部出站为零。 |
| TD-08 | P1 | Gateway CLI 命令名与状态目录已由 `S3-4` 统一为 `shiphelm-gateway` / `~/.shiphelm-gateway`；MCP 包名、CLI 名、仓库元数据及 Gateway 公共发行/校验流程仍待清理（归属 `S3-2` / `S3-7`）。 | MCP 发布名、命令和文档使用公开标识；Gateway 公共发行流程可从源码构建并验证校验和。 |
| TD-09 | P1 | 尚无公开发布所需完整 CI、`SECURITY.md`、贡献文档、许可证核对和外部冷启动证据。 | 公开 CI、卫生与许可证门禁可运行；独立环境按文档完成端到端冷启动。 |
| TD-10 | P1 | 局部模块开发与验证脚本入口失配：Frontend `pnpm lint` 未安装 `eslint` 且无配置，额外 Vitest 配置与 `pnpm build` 阻塞状态未在规则校验路由对齐；`apps/local-gateway/Makefile` 缺 Windows 构建目标且沿用旧二进制名（根 `Makefile` 与根 `package.json` 已由 #1 清理完成）。 | 各核心模块文档声明的验证与开发命令可在标准 Linux/Bash 环境正常运行或明确适用边界；失效脚本与旧二进制命名全部清理。 |
| TD-11 | P1 | 自动化开发护栏尚未闭合：`.github/workflows/pr-checks.yml` 中 `mcp-server` 作业未隔离 workspace 导致受 `apps/frontend` 私有依赖牵连失败（当前阻塞 #3 / PR #4）；缺少可本地复用的卫生扫描脚本与激活的 Git Hooks（pre-commit / commit-msg）。 | PR CI 中 `mcp-server` 与未完成改造的前端私有依赖隔离；建立可本地及 CI 复用的卫生扫描、断链与依赖边界检查脚本及 Git Hooks。 |

发现新的首发阻断时补充最小条目和可验证退出条件；不把已完成历史工作留在本表。应用自身已有的代码债务若不影响 v0.1，不在此汇总。
