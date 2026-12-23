# MultiCA 自动化工作流方案

本文记录 ShipHelm 在 Instabox Linux 开发机上接入 MultiCA 的当前配置，以及围绕开发验证环境设计的自动化工作流目标。机器状态属于一次性环境事实；具体 Agent、模型、权限、任务分派和工作流状态规则仍待维护者讨论确认。

## 当前配置

Instabox 上已完成以下配置：

- 已安装并授权 MultiCA CLI，连接 MultiCA Cloud；本机 daemon 正在运行。
- MultiCA workspace：`ShipHelm`（slug：`shiphelm`）。
- MultiCA project：`ShipHelm`，位于上述 workspace。
- 项目本机目录资源：`/data/home/shiphelm`，绑定到 Instabox daemon，执行模式为 `worktree`。
- daemon 的 `workspaces_root` 已设置为 `/data/home/.worktrees`，供后续运行目录使用。
- 配置 `workspaces_root` 影响该 daemon 上所有 workspace 的新运行目录，不只影响 ShipHelm。已有运行目录不会自动移动。
- Instabox daemon 检测到 Claude、Codex、OpenCode 和 Antigravity CLI。具体 Agent 注册、模型、授权和执行策略仍需在 MultiCA 中确认。

上述 workspace/project/daemon 标识符和账号信息不在文档中固化；实际状态以 Instabox 上的 `multica` CLI 与 MultiCA 页面为准。

## Instabox 安装与配置命令

以下命令适用于 Linux SSH 开发机。命令会在 Instabox 上安装/授权 CLI，并创建 workspace/project、绑定本机仓库。**Token 和一次性登录验证码只在终端交互输入，不要写进命令参数或提交到仓库。**

### 1. 安装、登录并检查 daemon

```bash
curl -fsSL https://raw.githubusercontent.com/multica-ai/multica/main/scripts/install.sh | bash
multica version
multica setup --remote
multica auth status
multica daemon status --output json
```

`setup --remote` 会输出浏览器登录链接；在另一台有浏览器的设备完成登录后，将一次性验证码输入回 Instabox 终端。完成后，`auth status` 应显示已登录，daemon 状态应为 `running`。若 CLI 已安装并授权，跳过安装和登录，只需检查版本与 daemon 状态。不要使用安装脚本的 `--with-server`，除非明确要在 Instabox 部署 MultiCA 服务端。

### 2. 创建并切换到 ShipHelm workspace

先检查 slug 是否已存在：

```bash
multica workspace list --output json
```

若列表中没有 `shiphelm`，创建 workspace；若已经存在，跳过创建：

```bash
multica workspace create --name "ShipHelm" --slug shiphelm --issue-prefix SH
multica workspace switch shiphelm
```

### 3. 创建 ShipHelm project 并绑定本机仓库

在当前 workspace 创建项目：

```bash
multica project create --title "ShipHelm"
```

从创建结果复制项目 `id`。再从 daemon 状态 JSON 复制 `daemon_id`（不要误用 workspace 内的 runtime ID）：

```bash
multica daemon status --output json
```

将两个值代入下面命令：

```bash
multica project resource add <project-id> \
  --type local_directory \
  --local-path /data/home/shiphelm \
  --daemon-id <daemon-id> \
  --execution-mode worktree
```

确认项目资源：

```bash
multica project resource list <project-id>
```

结果应列出 `local_directory` 资源和 `/data/home/shiphelm` 路径。路径必须已存在，并且 daemon 用户有读写权限。`worktree` 为 Git 仓库提供隔离并行运行；每个项目在同一 daemon 上最多绑定一个本机目录。

### 4. 设置本机运行目录根路径

```bash
mkdir -p /data/home/.worktrees
multica config set workspaces_root /data/home/.worktrees
multica daemon restart
multica daemon status
```

这是 daemon 当前 profile 的全局设置，会影响该 Instabox daemon 上所有 workspace/project 的新运行目录；不会搬动旧目录。可用 `multica daemon disk-usage` 查看使用情况。

## 系统职责与状态

GitHub Issue 标签和 MultiCA Issue 状态各自表达不同信息，不互相替代：

- **GitHub `task-*` 标签**：Dispatcher 的派单、Agent 阶段交接和阻塞信号。
- **GitHub `wbs-done` 标签**：该 Issue 的需求、开发、验证、部署全过程已完成。当前项目没有生产环境，Issue 的目标部署环境是 dev；因此当前阶段完成 dev 部署并通过用户验收后即可标记 `wbs-done`，不代表生产发布。
- **MultiCA Issue status**：任务生命周期，继续使用现有 `todo`、`in_progress`、`in_review`、`blocked`、`done`、`cancelled`。不增加自定义状态。
- **MultiCA Run status**：一次 Agent 执行的排队/运行/成功/失败状态。Run 结束不等于 Issue 完成；Issue 只有在你最终验收通过后才进入 `done`。

GitHub 执行阶段标签互斥，任一时刻只保留一个：`task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked`、`task-failed`。Agent 的本地测试不新增 `task-testing` 标签：Worker 与 Tester 都属于 `task-agent-doing` 阶段，通过 MultiCA 当前 assignee 和运行记录区分角色。`wbs-done` 是独立里程碑标签，可与 Issue 关闭状态共存。

## 自动化与开发环境验收流程

```mermaid
flowchart TD
  A[GitHub task-todo<br/>MultiCA todo] --> B[Dispatcher 去重并派 Worker]
  B --> C[GitHub task-agent-doing<br/>MultiCA in_progress]
  C --> D[Worker 在隔离 worktree 开发并做本地检查]
  D --> E[Tester 对同一分支和 SHA 做独立本地验证]
  E -->|失败| C
  E -->|通过| F[MultiCA in_review<br/>GitHub task-reviewing]
  F --> G[一个或多个通过验证的变更合批部署到 dev]
  G --> H[用户在 dev 环境最终验收]
  H -->|失败| C
  H -->|通过| I[MultiCA done<br/>GitHub wbs-done 并关闭]
  G -->|dev 环境不可用| J[MultiCA blocked<br/>GitHub task-blocked]
  J -->|环境恢复| F
```

1. **创建需求**：GitHub Issue 进入 `task-todo`；Dispatcher 检查 Issue 是否重复、是否已有活跃/排队的 MultiCA Run，再创建或关联 MultiCA Issue 并指派 Worker。
2. **开发与本地检查**：GitHub 标签为 `task-agent-doing`，MultiCA Issue 为 `in_progress`。Worker 在绑定仓库的隔离 worktree 中实现需求，运行受影响模块的本地检查，并记录分支和 HEAD SHA。
3. **独立本地验证**：Dispatcher 将同一 MultiCA Issue 交给 Tester；GitHub 标签继续为 `task-agent-doing`，MultiCA Issue 继续为 `in_progress`。Tester 验证 Worker 的同一分支和 SHA，运行任务要求的本地测试。Tester 不部署共享 dev 环境。
4. **测试失败**：Tester 把失败命令、错误和复现信息写入 MultiCA Issue，Dispatcher 交回 Worker；仍处于 `in_progress` / `task-agent-doing`，修复后重复本地验证。
5. **等待用户验收**：Tester 通过后，MultiCA Issue 进入 `in_review`，GitHub 标签变为 `task-reviewing`。这表示 Agent 阶段结束，等待你在 dev 验收。
6. **部署与用户验收**：将一个或多个已通过本地验证的变更合批部署到共享 dev 环境。你在 dev 环境验收；不让 Tester 在每个 Agent 交接点重复部署。最终部署 SHA 和验收结果写入相关 Issue。
7. **完成**：你验收通过后，MultiCA Issue 进入 `done`，GitHub Issue 添加 `wbs-done` 并关闭。发现后续 Bug 时新建 Issue。

**落地前置检查**：现有项目使用 `local_directory` + `worktree`。必须先通过一个试验任务验证 Worker 与 Tester 的连续交接能让 Tester 检查 Worker 实际产出的分支和 HEAD SHA；若 MultiCA 新 Run 没有沿用该分支，需要明确分支交接方式后再启用自动派单。

共享 dev 环境按部署批次串行使用。Agent 的本地检查尽量用隔离 worktree 和本地依赖完成；对数据库或 Redis 的集成测试按仓库资源纪律串行运行。这样普通开发与 Agent 返工不会各自部署 dev，只有准备好的人类验收批次才部署。

## 边界状态

| 情况 | MultiCA Issue 状态 | GitHub 标签与处理 |
| --- | --- | --- |
| 缺少验收条件、目标环境或需要外部决定 | `blocked` | `task-blocked`；记录缺少的信息，不让 Agent 猜测。 |
| Worker 本地构建/测试失败 | `in_progress` | `task-agent-doing`；Worker 修复，不作为终态 `task-failed`。 |
| Tester 本地验证失败 | `in_progress` | `task-agent-doing`；将具体证据交回 Worker，循环至通过或达到约定重试上限。 |
| Worker 与 Tester 的分支或 SHA 不一致 | `blocked` | `task-blocked`；重新建立准确交接，不 reset 或丢弃现场。 |
| dev 部署因代码缺陷失败 | `in_progress` | `task-agent-doing`；退回 Worker，修复并重新本地验证后进入后续部署批次。 |
| dev 不可用、部署失败于基础设施或被另一批次占用 | `blocked` | `task-blocked`；环境恢复后回到等待验收，不重复创建 Issue 或 Run。 |
| 用户在 dev 验收不通过 | `in_progress` | `task-agent-doing`；把用户观察到的问题交回 Worker，再做本地验证。 |
| 用户验收通过，但状态或标签写入部分失败 | 以回读到的状态为准 | Dispatcher 先回读 GitHub/MultiCA，再幂等补写；不重复派单。 |
| 同一 Issue 的事件重复投递或 Dispatcher 重启 | 保留现状 | 检查已有 MultiCA Issue、assignee 和活跃/排队 Run 后再决定是否继续。 |
| 技术执行重试耗尽 | `in_progress` 或 `blocked`，按实际原因记录 | `task-failed` 用于最终技术失败；外部条件未满足用 `task-blocked`。 |
| 任务已关闭后发现新 Bug | 原 Issue 保持 `done` | 新建 GitHub 和 MultiCA Issue，不重开旧事项。 |

任何凭据、内部文件或来源不明的数据都不得进入提交。发现相关风险时停止并置为 `blocked`，报告脱敏路径和原因。

## 执行目录和 Git 边界

- `/data/home/shiphelm` 是已绑定的源仓库目录；`worktree` 模式为运行创建隔离工作树，尽量避免 Agent 直接改动当前 checkout。
- `/data/home/.worktrees` 是 Instabox daemon 的运行目录根路径。它是 daemon 级设置，不是项目级设置。
- Agent 结果仍需按仓库规则审查；MultiCA 运行成功只表示一次 Agent run 正常结束，不代表任务验收通过。
- 多机开发时，每台机器需要自己的在线 daemon 和项目本地目录绑定；同一个项目可有不同机器的本机目录资源。
- 真实凭据、登录验证码和个人 Token 不进入仓库文档、Issue 正文或运行提示。MultiCA/Agent 自身授权按其本机或平台凭据机制配置。

## 后续待定

以下项目不视为已经配置，后续讨论后再补充为可执行规则：

- Agent 划分：开发、审查、测试/验收分别由哪些 Agent 或 Squad 承担。
- 各 Agent 的模型、权限模式、并发限制、超时、工具/MCP 和仓库写入权限。
- Issue 模板与必要字段：目标、允许改动范围、验收命令、环境依赖、证据和交接信息。
- Worker、Tester 与 Dispatcher 的具体 Agent 指令、权限、模型和派单/恢复去重协议。
- 本地测试命令、dev 部署批次的触发和协调方式，以及各类环境阻塞的恢复规则。
- PR、分支、提交、合并和发布动作的授权边界。

在这些决策确认前，工作流应保持简单：Worker 开发并完成本地检查，Tester 在同一分支和 SHA 上独立验证；通过后等待用户在 dev 环境验收。只有用户验收通过，Issue 才进入完成状态。
