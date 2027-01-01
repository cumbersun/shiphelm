# ShipHelm 文档

这里记录长期有效的项目现状、开发方式、公开边界、路线和未解决问题。文档以当前源码为依据；历史试点、旧 WBS 和过去的环境观察通过 Git 历史查询，不在这里维护副本。

## 从这里开始

| 文档 | 用途 |
| --- | --- |
| [自托管部署指南](self-hosting.md) | 零基础 Docker Compose 启动、GitHub OAuth/本地登录、首位管理员引导、同机受控 Inner 接入、MCP 与 Linux/Windows Gateway 安装绑定 |
| [架构概览](architecture/overview.md) | 应用职责、运行拓扑、核心数据流和代码入口 |
| [认证与会话架构](architecture/auth.md) | 开源自托管 GitHub OAuth 登录、身份映射、CSRF 防护与 Redis 会话撤销 |
| [安全与信任边界](security.md) | 当前风险、凭据边界、开源默认行为和安全目标（漏洞披露见根 [SECURITY.md](../SECURITY.md)） |
| [开发指南](development.md) | 环境、启动方式、常用检查与卫生门禁（贡献流程见根 [CONTRIBUTING.md](../CONTRIBUTING.md)） |
| [Instabox 开发环境搭建手册](instabox-dev-setup.md) | Instabox Free 机器规格限制、Docker 中间件搭建与运维规程 |
| [路线图](roadmap.md) | v0.1 范围、阶段目标、Issue 拆分计划与完成门禁 |
| [技术债务](technical-debt.md) | 当前未解决的发布阻断项和架构风险 |
| [自动化工作流总览](automation/workflow-overview.md) | 从 Issue 创建、澄清、MultiCA 自动开发到 PR 合并与 dev 验收的端到端流程、异常场景与常驻组件 |
| [MultiCA 自动化工作流](automation/multica-workflow.md) | Instabox MultiCA Agent、Workflow 自动交接、资源红线与验收流转规范 |
| [架构演进优化循环](automation/architecture-evolution.md) | 架构优化 Agent 的无人值守入口、五天定时器、权限边界与运行记录 |
| [GitHub + Cloudflare + Instabox 接入指南](automation/github-cloudflare-instabox-setup.md) | Instabox 保活 Worker 改造、GitHub Webhook/Issue 模板配置与排障 FAQ |
| [Lark 自动化通知方案](automation/lark-notifications.md) | GitHub/MultiCA 事件、配额恢复和每日摘要的持久通知出口与中文模板 |
| [OpenCode + magpie 免费多源评审与实施方案](automation/opencode-megaseek-magpie-review.md) | MegaSeek + NVIDIA NIM + OpenCode Zen 聚合号池支撑 Dispatcher / Verifier 的对抗性评审、配置步骤与准入门禁（目标方案，未上线） |

项目 Agent 规则在仓库根 [AGENTS.md](../AGENTS.md)。模块内规则和更细入口见各模块 `AGENTS.md` 与 `entry.md`。

## 文档维护约定

- 只记录需要持续指导开发或部署的事实、决策和未完成事项。一次性调查过程和旧环境输出留在 Git 历史。
- 描述实现现状时链接源码、配置或自动化检查；计划和目标必须明确标为“目标”或“未完成”。
- 代码行为变化时同步修正文档；涉及某个模块时先检查该模块入口和 `AGENTS.md`。
- 技术债务条目以可验证的退出条件关闭。问题已解决后移除条目，解决过程由 Git commit 记录。
- 文档不复制完整 API、目录清单或测试输出；这些内容以源码和命令结果为准。

- [Gateway 环境切换配置](architecture/gateway-environments.md)：部署方显式配置和双端信任校验。
