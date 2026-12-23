# 技术债务与发布阻断

这是当前仍影响 v0.1 的问题清单，不收录已完成事项。状态依据当前源码和仓库配置；关闭条目时删除本行，解决依据由 Git 记录。P0 必须在公开候选前关闭；P1 必须在稳定发布前关闭，或由维护者明确接受并记录延期。

| ID | 优先级 | 问题与证据 | 退出条件 |
| --- | --- | --- | --- |
| TD-01 | P0 | Backend、Frontend、Event Consumer 等 Dockerfile 使用私有基础镜像；Frontend 还包含内部上传和 Console 构建路径。 | 首发镜像全部使用公开基础镜像；空缓存构建与 Compose 冷启动通过。 |
| TD-02 | P0 | Frontend 仍直接依赖 `@gate/*` 与私有包源；`build` 前运行产品知识同步脚本。 | 首发依赖公开可安装；内部知识和同步钩子退出公开构建；公开锁文件冻结安装通过。 |
| TD-03 | P0 | Backend 当前登录路由仍为 SSO；自托管 GitHub OAuth/显式本地登录和首位管理员引导未形成公开闭环。 | GitHub OAuth、可选本地登录和显式管理员初始化可在空环境工作；会话撤销与跨空间拒绝通过验收。 |
| TD-04 | P0 | Gateway 默认配置含企业 Backend/Registry 地址；绑定请求和 Backend 校验当前限定 Darwin。 | 无企业默认地址；Linux/Windows 原生绑定、设备凭据保护、撤销和重连实机通过。 |
| TD-05 | P0 | MCP Backend 客户端未发送独立 MCP 凭据；当前四项工具不能证明独立用户授权和撤销闭环。 | 凭据可签发、限权、轮换、撤销；Backend 对四项工具执行身份和资源授权，跨空间负例通过。 |
| TD-06 | P0 | 根 Compose 仅初始化 V001，不能从空库完成全部首发 schema；公开迁移/合成 seed 尚未冻结。 | 唯一有序迁移集可重复执行并支持升级；空库及已有库升级验证通过。 |
| TD-07 | P0 | Backend/Frontend/可选应用的 Docker 配置和仓库配置仍含企业域名、内部默认值或集成路径。 | 对首发源码、依赖、配置、容器、脚本和制品完成卫生扫描；默认自托管非 GitHub 外部出站为零。 |
| TD-08 | P1 | MCP 包名、CLI 名和仓库元数据仍为内部品牌；Gateway 发行与校验流程仍依赖内部发布资源。 | MCP 发布名、命令和文档使用公开标识；Gateway 公共发行流程可从源码构建并验证校验和。 |
| TD-09 | P1 | 尚无公开发布所需完整 CI、`SECURITY.md`、贡献文档、许可证核对和外部冷启动证据。 | 公开 CI、卫生与许可证门禁可运行；独立环境按文档完成端到端冷启动。 |
| TD-10 | P1 | 开发与验证脚本入口失配：Frontend `pnpm lint` 未安装 `eslint` 且无配置，额外 Vitest 配置与 `pnpm build` 阻塞状态未在规则校验路由对齐；根 `Makefile` 硬编码 `/bin/zsh` 且残留内部 `dev-nat` 隧道目标；根 `package.json` 含指向缺失脚本的入口且 `name`/`license` 仍为旧值；`apps/local-gateway/Makefile` 缺 Windows 构建目标且沿用旧二进制名。 | 各核心模块文档声明的验证与开发命令可在标准 Linux/Bash 环境正常运行或明确适用边界；失效脚本、内部隧道目标与旧元数据全部清理。 |
| TD-11 | P1 | 缺少自动化 Agent 开发护栏与本地 Git Hooks：无 `.github/workflows/` 自动化校验与激活的 Git Hooks（pre-commit / commit-msg），公开卫生扫描、Markdown 断链检查、`packages/*` 反向依赖检查、Conventional Commits 校验及任务卡/跨端契约检查模板尚未自动化落地。 | 建立可本地及 CI 复用的卫生扫描、断链与依赖边界自动检查门禁及 Git Hooks；任务卡与跨端契约检查模板写入仓库并投入使用。 |

发现新的首发阻断时补充最小条目和可验证退出条件；不把已完成历史工作留在本表。应用自身已有的代码债务若不影响 v0.1，不在此汇总。
