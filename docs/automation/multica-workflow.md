# MultiCA 自动化工作流方案

本文定义 ShipHelm 在 Instabox Linux 开发机上接入 MultiCA 的配置方式、单机并发与资源红线、角色职责（Dispatcher / Worker / Verifier）、按模块加载规则的硬约束，以及端到端流转与异常处理规则。

关联文档：
- 仓库硬不变量、泳道与任务卡字段：[AGENTS.md](../../AGENTS.md)
- 文档治理纲领与编码规范：[doc-rule.md](../../.codex/rules/doc-rule.md)、[code-rule.md](../../.codex/rules/code-rule.md)
- Instabox Free 机器底座、Docker 与 Playwright 配置：[Instabox 开发环境搭建手册](../instabox-dev-setup.md)
- GitHub Issue + Cloudflare Worker 保活与 Webhook 接入实操：[GitHub + Cloudflare + Instabox 接入指南](github-cloudflare-instabox-setup.md)
- 模块检查与验证入口：[开发指南](../development.md)

---

## 1. 当前配置现状

Instabox 与 MultiCA 上已完成以下基础接入（具体 workspace / project / daemon / agent UUID、Webhook URL 与账号凭据不在文档中固化，以本机 `multica` CLI 与 MultiCA 页面为准）：

- **Daemon 与并发**：已安装并授权 MultiCA CLI，连接 MultiCA Cloud；daemon 已配置为 **systemd user unit 开机自启**（`Linger=yes`），`workspaces_root` 为 `/data/home/.worktrees`，daemon 总并发上限 `max_concurrent_tasks = 3`，日志轮转 `10 MB × 3 / 7d`，看门狗 `agent_timeout=45m` / `agent_idle_watchdog=15m` / `agent_tool_watchdog=15m`，并配置 `multica-gc.timer` 每 6 小时按 `4 GiB` 上限自动回收工作区。
- **项目与仓库绑定**：MultiCA workspace `ShipHelm`（slug：`shiphelm`）、project `ShipHelm` 已绑定本机 `/data/home/shiphelm`（`worktree` 模式）。
- **已注册的三个 Agent（反向异构组合）**：
  - `ShipHelm Worker`：绑定本机 `Antigravity` Runtime，单 Agent 并发上限 **`2`**（开发实现、遵循模块规则、交付 `branch`/`base_sha`/`HEAD SHA`、遇阻塞同步 GitHub `task-blocked`）。
  - `ShipHelm Verifier`：绑定本机 `Codex` Runtime，单 Agent 并发上限 **`1`**（`--detach` 检出防分支锁、`in_review` 幂等短路、阶段 A 静态审查 + 阶段 B 动态验证、最大 3 次打回与 GitHub 标签同步）。
  - `ShipHelm Dispatcher`：绑定本机 `Codex` Runtime，单 Agent 并发上限 **`1`**（GitHub `task-todo` 幂等去重派单、通过 `multica agent tasks` 统计活跃 Run 配额、巡检并恢复崩溃/超时/断线的孤儿 Run 与状态同步）。
- **已配置的自动化**：
  - **MultiCA Workflow 状态自动交接（`Default`）**：不新增自定义状态，仅在 `in_progress → ShipHelm Worker`、`in_review → ShipHelm Verifier` 启用 `--route-by-instructions`。
  - **Webhook 触发型 Autopilot 与 GitHub 挂钩**：`ShipHelm GitHub Dispatcher`（`run_only` 模式 + Webhook 触发器，已配置 `event_filters` 仅放行 `issues` 的 `labeled` 且 `label.name == "task-todo"`）；GitHub 仓库已通过 Cloudflare Worker 网关（验签 + 保活唤醒 + 每 15 分钟积压巡检）打通并完成首轮端到端派单验证，详见 [GitHub + Cloudflare + Instabox 接入指南](github-cloudflare-instabox-setup.md)。
- **GitHub 标签与 Issue 模板**：仓库已创建 6 个流程标签（`task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked`、`task-failed`、`wbs-done`），并已配置标准任务卡表单模板 [.github/ISSUE_TEMPLATE/agent-task.yml](../../.github/ISSUE_TEMPLATE/agent-task.yml)（默认不自动加 `task-todo`，人工确认任务卡完备后手动贴 `task-todo` 触发派单）。

---

## 2. Instabox 安装与自启动配置

以下命令适用于 Linux SSH 开发机。**Token 和一次性登录验证码仅在终端交互输入，严禁写入命令行参数或提交到仓库。**

### 2.1 安装、登录并检查 daemon

```bash
curl -fsSL https://raw.githubusercontent.com/multica-ai/multica/main/scripts/install.sh | bash
multica version
multica setup --remote
multica auth status
multica daemon status --output json
```

不要使用 `--with-server`，除非明确要在 Instabox 上部署 MultiCA 服务端。

### 2.2 创建 workspace / project 并绑定本机仓库

```bash
# 1. 检查并按需创建 workspace
multica workspace list --output json
multica workspace create --name "ShipHelm" --slug shiphelm --issue-prefix SH
multica workspace switch shiphelm

# 2. 创建 project 并获取 <project-id> 与 daemon 的 <daemon-id>
multica project create --title "ShipHelm"
multica daemon status --output json

# 3. 绑定仓库为 worktree 模式
multica project resource add <project-id> \
  --type local_directory \
  --local-path /data/home/shiphelm \
  --daemon-id <daemon-id> \
  --execution-mode worktree

multica project resource list <project-id>
```

### 2.3 设置运行目录与总并发上限

```bash
mkdir -p /data/home/.worktrees
multica config set workspaces_root /data/home/.worktrees

# daemon 级总并发天花板：支持 Worker <= 2 + Verifier <= 1 并行，详见第 3 节
multica config set max_concurrent_tasks 3
```

`workspaces_root` 与 `max_concurrent_tasks` 为 daemon 当前 profile 全局配置（影响该 daemon 下所有 workspace）；修改后重启 daemon 生效。

### 2.4 配置开机自启动（systemd user unit）

Instabox 机器在冷重启（`stop` / `start` 或 `restart`）后非托管进程不会恢复，必须通过 MultiCA 原生 `autostart` 注册 systemd 用户服务，并确认 `Linger=yes`（无需 SSH 登录即可开机拉起）：

```bash
# 1. 注册 systemd user unit（~/.config/systemd/user/multica-daemon.service）
multica daemon autostart enable

# 2. 注入开发验证所需环境变量（使用 drop-in，避免被 autostart 刷新覆盖）
# 注：无桌面密钥环的 systemd 后台环境中，注入 SSH_CONNECTION 可让 agy (Antigravity CLI) 直接使用文件型 OAuth 凭据，避免弹出交互登录超时
mkdir -p ~/.config/systemd/user/multica-daemon.service.d
cat >~/.config/systemd/user/multica-daemon.service.d/10-dev-env.conf <<'EOF'
[Service]
Environment="NODE_PATH=/data/home/.local/lib/playwright/node_modules"
Environment="TMPDIR=/data/tmp"
Environment="INSTABOX_HEADLESS=1"
Environment="SSH_CONNECTION=127.0.0.1 1 127.0.0.1 22"
EOF

# 3. 设置日志轮转、看门狗与定时 4 GiB 磁盘 GC（避免默认 50 GiB GC 撑满 20 GiB /data）
multica config set daemon_log_max_size_mb 10
multica config set daemon_log_max_backups 3
multica config set daemon_log_max_age_days 7
multica config set agent_timeout 45m
multica config set agent_idle_watchdog 15m
multica config set agent_tool_watchdog 15m

cat >~/.config/systemd/user/multica-gc.service <<'EOF'
[Unit]
Description=Multica workspace disk garbage collection (4 GiB cap)

[Service]
Type=oneshot
ExecStart=/usr/local/bin/multica daemon gc --max-bytes 4GiB
EOF

cat >~/.config/systemd/user/multica-gc.timer <<'EOF'
[Unit]
Description=Periodic Multica workspace GC (every 6h)

[Timer]
OnBootSec=15m
OnUnitActiveSec=6h
Persistent=true

[Install]
WantedBy=timers.target
EOF

# 4. 切交到 systemd 托管并验证
multica daemon stop || true
systemctl --user daemon-reload
systemctl --user enable --now multica-gc.timer
systemctl --user start multica-daemon.service
systemctl --user is-enabled multica-daemon.service
systemctl --user is-active multica-daemon.service multica-gc.timer
multica daemon autostart status
multica daemon status
```

---

## 3. Instabox Free 运行边界与资源红线方案

### 3.1 8 小时上限、Cloudflare 唤醒与失联窗口处理

Instabox Free 机器存在 **30 分钟固定空闲暂停**与**单次最长 8 小时（480 分钟）运行上限 + 递增冷却惩罚**（详见 [Instabox 开发环境搭建手册](../instabox-dev-setup.md#21-运行时长自动暂停与冷却惩罚)）：

- **唤醒与防队列饥饿**：通过外部 **Cloudflare Worker / Pages** 定时或按需触发唤醒，同时可承担两项轻量前置职责：(1) 校验 GitHub Webhook 的 `X-Hub-Signature-256` 签名后再转发 MultiCA Webhook；(2) 当此前并发满载导致部分 `task-todo` Issue 延后排队时，由 Cloudflare Worker 轻量检查 GitHub 是否有积压的 `task-todo` 并在有槽位时再调一次 Webhook，避免队列永久饥饿且不触发 Codex 定时空跑。冷重启后依托第 2.4 节的 systemd 自启动自动恢复 `multica-daemon.service` 与 Docker 中间件。
- **失联窗口预期**：触达 8 小时上限强制暂停后存在不可跳过的冷却失联窗口（连续第 1 次 5–20 分钟、第 2 次 60–75 分钟、第 3 次及以上 120–135 分钟）。
  - **关键避坑建议**：若 Cloudflare Worker 每次冷却结束后立刻持续跑满下一个 8 小时，冷却会阶梯升级到 2 小时以上。建议在非工作时段或每连续运行 5–6 小时后允许自然空闲暂停（或主动 `suspend`），清零连续计数以规避长冷却。
- **失联期间的状态保护**：机器休眠或冷却失联期间，daemon 暂时离线不视为代码失败；恢复上线后由 Dispatcher 先回读 GitHub 与 MultiCA 现场状态，再决定继续派单或标记 `blocked`（见第 7 节边界状态表）。

### 3.2 单机并发与资源红线（4 vCPU / 8 GiB RAM / 14 GiB 可用 `/data`）

由于 Agent 执行时大部分时间在等待 LLM API 响应，真正吃 CPU/内存的是编译、全量测试和共享端口联调。因此采用 **“轻量并发（3 路）+ 重型任务文件锁串行（`flock`）”** 方案：

| 资源维度 | 风险现状 | 落地红线方案 |
| --- | --- | --- |
| **并发控制（两层配合）** | `max_concurrent_tasks` 仅控制 daemon 总并发，不区分角色；多路同时跑重型构建易触发 OOM | 1) **Daemon 层**：`max_concurrent_tasks = 3`；<br>2) **Dispatcher / Agent 层**：按角色限流 **`Worker ≤ 2`、`Verifier ≤ 1`**；<br>3) 涉及高竞争共享文件（`routes.go`、`service_context.go`、`go.mod`、`pnpm-lock.yaml`）或 `packages/*` 的 Issue 不同时派给多个 Worker |
| **重型命令互斥锁（`flock`）** | 3 路并发下若撞在一起跑全量 `go test ./...`、`pnpm build` 或占用同一端口，会打爆 8 GiB 内存或端口冲突 | 读代码、写代码、等 LLM、静态审查 **3 路完全并行**；全量测试、前端打包、占用共享 PG/Redis 或固定端口（`:3460` / `:9580` / `:5173`）的命令统一套文件锁串行：<br>`flock /data/tmp/shiphelm-heavy.lock -c '<command>'` |
| **Go 测试资源分级** | 实测 `apps/backend` 含 **110 个包 / 1,999 个 `*_test.go`**，`apps/local-gateway` 含 **33 个包 / 140 个 `*_test.go`**；不限核并发编译测试二进制峰值可达 3–5+ GiB 内存 | 1) 所有 worktree 自动共享 `GOMODCACHE` 与 `GOCACHE`（零重复下载）；<br>2) Go 测试一律加 **`GOMAXPROCS=2 go test -p 1`**；<br>3) **分级执行**：Worker 仅跑受影响包（`./internal/<pkg>`），全量 `./...` 留给 Verifier 阶段 B 或合批前加 `flock` 串行执行 |
| **`node_modules` 复用** | 每个 worktree 独立装全套前端依赖会快速消耗 14 GiB `/data` 空间 | **首选 pnpm 硬链接 Store**（`/data/home/.local/share/pnpm/store/v10`）：各 worktree 执行 `pnpm install --prefer-offline` 几乎不额外占盘，且天然隔离依赖差异与 `node_modules/.vite` 缓存。<br>**受控软连接复用前提**：仅当任务分支与主仓 `package.json` + `pnpm-lock.yaml` **完全一致且不修改依赖**时，才可软连接复用主仓 `node_modules`；且必须避免并发写同一 `node_modules/.vite`（配置独立 `cacheDir` 或走 `flock` 串行） |
| **数据库 / Redis / 浏览器** | `worktree` 仅隔离文件系统，不隔离本机共享 PostgreSQL、Redis 与服务端口 | 单元测试优先 `miniredis` / `sqlite` / `sqlmock`；真实 PG/Redis 与本地端口联调统一走 `flock` 串行；前端真实浏览器验收复用 `/data/home/.local/lib/playwright` + `/usr/bin/chromium` + `INSTABOX_HEADLESS=1` |
| **磁盘水位与回收** | `/data` 仅剩 ~13–14 GiB 且不可扩容，而 daemon 默认 GC 上限高达 `50 GiB / 14 天` | 通过 `multica-gc.timer` 每 6 小时自动执行 `multica daemon gc --max-bytes 4GiB`；Run 结束清理临时产物；必要时手动执行 `multica daemon disk-usage` 与 `multica daemon gc --artifacts-only` |

---

## 4. 角色分工与按模块加载规则硬约束

### 4.1 角色职责（精简三角色）

在当前单机 3 并发与 8 小时窗口下，将**静态代码审查**与**动态功能验证**合并为一个独立角色 **`Verifier`**（避免双倍冷启动、重复通读 diff 烧 Token 与多跳交接摩擦），但在单次 Verifier Run 内部强制实行**两阶段串行门禁**（先审后测，不通过直接打回）：

| 角色 | 并发配额 | 职责边界 | 禁止事项 |
| --- | --- | --- | --- |
| **Dispatcher** | **≤ 1** | 负责入站派单与异常 Run 恢复：<br>1) **异常中断 Run 巡检（每次运行最先执行）**：检查 `in_progress` / `in_review` 下 `multica issue runs --active` 为空、非 `PASS` 待人工验收、且最新 Run 异常终止的孤儿 Issue，通过 `multica issue rerun-task <run-id>` 最多自动恢复 **1 次**（记录 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`），仍失败则置 `blocked` + GitHub `task-failed`/`task-blocked` 转人工；<br>2) **入站去重派单**：通过 `multica agent tasks` 统计真实活跃 Run 实施限流（`Worker ≤ 2`、`Verifier ≤ 1`）、拦截共享文件冲突、将 GitHub `task-todo` 切为 `task-agent-doing` 并把 MultiCA 推入 `in_progress` | 不直接改业务代码；不干预正常执行中的 `in_progress ↔ in_review` Workflow 流转；对存在活跃 Run 或已 `PASS` 的 Issue 绝不重复触发 |
| **Worker** | **≤ 2** | 由 Workflow `in_progress` 触发：在干净基线的隔离 worktree 中开发实现、**先读取受影响模块对应规则**、记录 `base_sha`、运行局部检查、**在独立任务分支完成 commit**，发表含 `branch`/`base_sha`/`HEAD SHA`/`rules_read`/实跑证据的交接评论后移至 `in_review`；遇阻塞移至 `blocked` 并同步 GitHub `task-blocked` | 不得未读模块规则盲改；不得跨泳道越界修改共享文件；不得留未提交脏改动给 Verifier；不得直接合入 `main` |
| **Verifier（审查 + 验证一体化）** | **≤ 1** | 由 Workflow `in_review` 触发（与 Worker 独立会话、异构模型），直接负责审验与结果路由：<br>**阶段 0（幂等短路 + 安全检出）**：若最新 `HEAD SHA` 已有 `VERIFIER_RESULT: PASS` 则立即退出；否则用 **`git checkout --detach <HEAD_SHA>`**（严禁 `git checkout <branch>` 防分支锁）校验 SHA 一致并统计历史 `REJECT` 次数。<br>**阶段 A（静态代码审查）**：基于 `git diff <base_sha>..HEAD` 与受影响模块规则审查公开卫生、安全边界、跨端契约与模块禁令；不通过直接打回，跳过阶段 B。<br>**阶段 B（动态本地验证）**：阶段 A 通过后套 `flock` 跑模块测试与 Playwright 真实浏览器验收；**PASS** 保持 `in_review` 并同步 GitHub `task-reviewing`（正式进入人类验收阶段）；**打回 ≤ 3 次** 退回 `in_progress`；**打回 > 3 次** 或安全/SHA 阻断移至 `blocked` 并同步 GitHub `task-blocked` | 不直接修改业务代码；不得 `git checkout <branch>` 或 `git reset --hard`；不得跳过阶段 A 静态审查；不在每次交接部署共享 dev |

### 4.2 按模块强制读取规则与验证路由（Worker 与 Verifier 共同遵守）

**硬不变量**：无论是 **Worker**（开发自检）还是 **Verifier**（阶段 A 静态审查 + 阶段 B 动态验证），在动手或审查前**必须根据改动路径及其上级目录链读取对应的仓库规范与模块级 `AGENTS.md`**，不得用通用经验替代模块规则，并在交接/验证报告中列出实际依据的规则文件。

#### 1) 所有任务通用必读真源

- 仓库级入口与硬不变量（企业集成 A/B 组边界、6 类凭据隔离、公开卫生红线、跨端锁点、资源纪律）：[AGENTS.md](../../AGENTS.md)
- 文档治理纲领：[doc-rule.md](../../.codex/rules/doc-rule.md)
- 项目推进与编码规范：[code-rule.md](../../.codex/rules/code-rule.md)

#### 2) 按改动模块匹配专属规则与验证重点

| 改动路径 | 必读模块规则 | 静态审查与质量验证重点 |
| --- | --- | --- |
| `apps/backend/` | [apps/backend/AGENTS.md](../../apps/backend/AGENTS.md) | 路由真源 `routes.go` 与装配 `service_context.go` 边界、企业集成零非预期出站、鉴权与跨空间隔离；限核串行 `GOMAXPROCS=2 go test -p 1`（全量套 `flock`） |
| `apps/frontend/` | [apps/frontend/AGENTS.md](../../apps/frontend/AGENTS.md) | 禁止新增 `@gate/*` 与企业引用；**禁止对 UI/页面/交互 Hook 新增 JSDOM 渲染或源码断言单测**；可见交互/布局/弹窗/登录流必须用真实浏览器验证（`playwright-core` 复用 `/usr/bin/chromium`） |
| `apps/local-gateway/` | [apps/local-gateway/AGENTS.md](../../apps/local-gateway/AGENTS.md) | loopback 监听与凭据边界、无企业默认地址、`local-conversation-contract` 契约对齐；`GOMAXPROCS=2 go test -p 1 ./...` 与跨平台构建检查 |
| `apps/mcp-server/` | [apps/mcp-server/AGENTS.md](../../apps/mcp-server/AGENTS.md) | `src/tools/` 实际注册工具名与 `backend-client.ts` ↔ `/internal/v1/*` 契约一致、独立 MCP 凭据与授权校验；`pnpm typecheck && pnpm build && pnpm test` |
| `packages/*` | [packages/AGENTS.md](../../packages/AGENTS.md) | 严禁反向依赖 `apps/*`；改动必须同步核对并回归**全部下游消费端**（如 `backend` + `local-gateway`），并读取对应下游模块规则 |
| `docs/`、规则或脚本 | [doc-rule.md](../../.codex/rules/doc-rule.md)、[docs/README.md](../README.md) | 检查相对链接有效、格式清晰、无敏感信息与过期事实，不机械跑全量业务构建 |

> [!WARNING]
> **遗留技能隔离红线**：Worker 与 Verifier 均严禁自动加载或按产品运行期/遗留技能文件执行（`apps/mcp-server/skills/**/SKILL.md`、`apps/mcp-server/skills/**/CLAUDE.md.disabled`、`apps/local-gateway/skills/**/SKILL.md`、`apps/data-platform/**/SKILL.md`）。

---

## 5. 多系统状态映射

GitHub Issue 标签与 MultiCA Issue 状态各自表达不同信息，不互相替代：

- **GitHub `task-*` 执行阶段标签（严格互斥，任一时刻仅保留一个）**：`task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked`、`task-failed`。
- **GitHub `wbs-done` 里程碑标签**：表示该 Issue 的需求、开发、审验、dev 部署与用户验收全过程已完成（当前无生产环境，以 dev 验收通过为准，可与 Issue 关闭共存）。
- **MultiCA Issue status（严格复用内置，不新增 `ready_for_dev` 等自定义状态）**：`todo`、`in_progress`、`in_review`、`blocked`、`done`、`cancelled`。
- **只有 Agent（Verifier）验收通过后，Issue 才会进入人类 dev 验收阶段**。由于 MultiCA 仅保留单一内置 `in_review` 状态，**“Verifier 审验中”与“已通过审验、等待人类 dev 验收”**通过以下三层信号严格区分：
  1. **GitHub 互斥标签**：Verifier 审验中仍为 `task-agent-doing`；只有 Verifier 输出 `VERIFIER_RESULT: PASS` 后才切为 `task-reviewing`（标志正式进入人类验收阶段）。
  2. **MultiCA 评论与活跃 Run**：审验中存在活跃的 `ShipHelm Verifier` Run 且最新 `HEAD SHA` 尚无 `VERIFIER_RESULT: PASS`；通过后无活跃 Run 且最新 `HEAD SHA` 已有 `VERIFIER_RESULT: PASS` 报告（Dispatcher 通过 `multica agent tasks` 查活跃 Run，不会把待人工验收的 `in_review` 误算为 Verifier 并发占用）。
  3. **Verifier 阶段 0 幂等短路**：即使 Issue 后续因 dev 环境故障从 `blocked` 移回 `in_review`，只要最新 `HEAD SHA` 已有 `VERIFIER_RESULT: PASS`，Verifier 首步即直接退出，不会重复审验或烧 Token。

| 流水线阶段 | GitHub 标签 | MultiCA Issue status | 对应 [AGENTS.md](../../AGENTS.md) 状态流转 |
| --- | --- | --- | --- |
| 待派单 / 就绪 | `task-todo` | `todo` | 待解锁 / 就绪 |
| Worker 开发实现 | `task-agent-doing` | `in_progress`（触发 `ShipHelm Worker`） | 执行中 |
| Verifier 阶段 A（静态审查）+ 阶段 B（动态验证） | `task-agent-doing` | `in_review`（进入时触发 `ShipHelm Verifier`） | 待审查 |
| 审验通过，等待合批部署与用户验收 | `task-reviewing` | `in_review`（`VERIFIER_RESULT: PASS` 后停留等待人工） | 待集成 |
| 外部阻塞 / 超过 3 次打回 / 需人工介入 | `task-blocked` | `blocked` | 阻塞（人工介入） |
| 不可恢复技术失败 | `task-failed` | `blocked` | 失败（人工决策重试或关闭） |
| 用户 dev 验收通过 | `wbs-done`（并关闭） | `done` | 已验收 |

---

## 6. 自动化与开发环境验收流转图

### 6.1 端到端主流程图（Worker → Verifier 两段门禁 + 最大 3 次打回转人工）

```mermaid
flowchart TD
  A["GitHub: task-todo / MultiCA: todo"] --> B["Dispatcher 查 agent tasks 活跃 Run + 去重派单"]
  B --> C["GitHub: task-agent-doing / MultiCA: in_progress"]
  C --> D["Worker: 读模块规则 -> worktree 开发 -> commit 交付 branch/base_sha/SHA"]
  D -->|"移至 in_review"| V0["Verifier 阶段 0: 幂等短路检查 + detached HEAD 检出校验 SHA"]
  V0 -->|"SHA 已 PASS"| F["人工验收态: MultiCA in_review + GitHub task-reviewing"]
  V0 -->|"校验通过"| VA["Verifier 阶段 A: 读模块规则 -> 静态审查 (卫生/安全/契约/规范)"]
  VA -->|"审查通过"| VB["Verifier 阶段 B: 套 flock 跑动态测试 / 真实浏览器验证"]
  VA -->|"审查打回"| K{"累计打回次数 N <= 3 ?"}
  VB -->|"验证打回"| K
  K -->|"是 (N = 1~3): REJECT"| C
  K -->|"否 (N > 3): BLOCKED"| M["MultiCA: blocked / GitHub: task-blocked (转人工介入)"]
  VB -->|"全部通过: PASS"| F
  F --> G["合批部署至共享 dev (独立集成/预览分支)"]
  G --> H["用户在 dev 环境最终验收"]
  H -->|"验收不通过"| C
  H -->|"验收通过"| I["MultiCA: done / GitHub: wbs-done 并关闭"]
  G -->|"dev 环境不可用"| J["MultiCA: blocked / GitHub: task-blocked"]
  J -->|"环境恢复移回 in_review (触发幂等短路)"| F
```

### 6.2 角色与 Workflow 交接时序图

```mermaid
sequenceDiagram
  participant GH as GitHub Issue
  participant DP as Dispatcher (Webhook/<=1)
  participant WF as MultiCA Workflow
  participant WK as Worker (Antigravity/<=2)
  participant VF as Verifier (Codex/<=1)
  participant DEV as 共享 dev 环境
  participant USR as 维护者/用户

  GH->>DP: labeled = task-todo (Webhook 过滤放行)
  DP->>DP: 查 agent tasks 活跃 Run + 去重 + 共享文件检查
  DP->>GH: 切为 task-agent-doing
  DP->>WF: 创建/置 MultiCA Issue 为 in_progress
  WF->>WK: 自动触发 in_progress handoff
  WK->>WK: 读模块 AGENTS.md -> 开发 + 局部检查 + commit
  WK->>WF: 发交接评论 (branch/base_sha/SHA/rules_read) -> 移至 in_review
  WF->>VF: 自动触发 in_review handoff
  VF->>VF: 阶段 0: 幂等检查 + git checkout --detach SHA
  VF->>VF: 阶段 A: 静态审查 (卫生/安全/跨端契约/模块禁令)
  alt 阶段 A 或 阶段 B 打回 (N <= 3)
    VF->>WF: 发 VERIFIER_RESULT: REJECT (N/3) -> 退回 in_progress (自动重派 Worker)
  else 打回超过 3 次 (N > 3) 或安全/SHA 阻断
    VF->>WF: 发 VERIFIER_RESULT: BLOCKED -> 移至 blocked
    VF->>GH: 切为 task-blocked (转人工介入)
  else 阶段 A + 阶段 B 全部通过
    VF->>WF: 发 VERIFIER_RESULT: PASS -> 停留 in_review
    VF->>GH: 切为 task-reviewing (正式进入人类验收阶段)
    USR->>DEV: 合批部署到独立集成/预览分支并验收
    USR-->>GH: 验收通过 -> MultiCA done + wbs-done 关闭 (合入 main 另行授权)
  end
```

### 6.3 关键执行契约

1. **源仓库基线洁净与强制 commit 交付**：创建 worktree 前源仓库应具备干净基线；Worker 交付前**必须在独立任务分支完成 commit**（遵循 Conventional Commits，可推送工作分支），并在 Issue 写入 `branch`、`base_sha`、`HEAD SHA`、改动文件、依据的模块规则、实跑命令与结果。
2. **跨 worktree 防分支锁与幂等审验**：Verifier 严禁执行 `git checkout <branch>`（历史 worktree 在回收前可能占用同一分支引用），必须以 **`git checkout --detach <HEAD_SHA>`** 检出；并在阶段 0 先执行最新 `HEAD SHA` 已 `PASS` 的幂等短路检查。
3. **打回计数与人工介入上限（硬规则）**：Verifier 阶段 A 与阶段 B 共享同一 Issue 的累计打回计数 `N = prior_rejections + 1`，**最大允许 3 次打回**。`N <= 3` 时输出 `VERIFIER_RESULT: REJECT`（`rejection_count: N/3`）并退回 `in_progress` 触发 Worker 修复重走完整两阶段；`N > 3`（超过最大 3 次）时输出 `VERIFIER_RESULT: BLOCKED` 并移至 `blocked` + 同步 GitHub `task-blocked`，汇总前 3 轮失败根因与最后 `branch`/`SHA` **转人工介入**。
4. **合批部署与主分支授权边界**：只有 Verifier 输出 `VERIFIER_RESULT: PASS`（GitHub 切为 `task-reviewing`）的变更才进入人类 dev 验收阶段。共享 dev 环境按批次串行部署，**合批使用独立集成/预览分支**（v0.1 初期建议每批 1 个 Issue 或强相关小组）；合入 `main` 主分支、打 tag 或发布正式制品前，仍须按 [AGENTS.md](../../AGENTS.md#4-资源纪律与-git-规范) 先获用户明确授权。
5. **落地前置试验**：启用全自动派单前，须先提交当前主仓未提交基线，并用 1 个试验任务验证 `Worker → Verifier` 的 `base_sha` / `--detach` 检出、模块 `AGENTS.md` 读取与 `PASS` 幂等短路链路。

---

## 7. 边界状态与异常处理

| 情况 | MultiCA Issue 状态 | GitHub 标签与处理 |
| --- | --- | --- |
| 缺少验收条件、目标环境、任务卡关键字段或需要外部决策 | `blocked` | `task-blocked`；Worker 或 Dispatcher 均须同步切 GitHub 标签并记录缺失信息，不让 Agent 猜测。 |
| Worker 本地构建/测试失败 | `in_progress` | `task-agent-doing`；Worker 自行修复，不计入打回次数，也不标为 `task-failed`。 |
| Verifier 阶段 A（静态审查）或阶段 B（动态验证）打回（累计 ≤ 3 次） | `in_progress` | `task-agent-doing`；写入违规规则/文件行号/失败命令与复现证据，回派 Worker 修复并重走完整两阶段。 |
| Verifier 累计打回超过 3 次 | `blocked` | `task-blocked`；停止自动派单，汇总前 3 轮失败根因与最后 `branch`/`SHA`，**转人工介入**。 |
| Worker 与 Verifier 的分支或 SHA 不一致 | `blocked` | `task-blocked`；停止执行并保留现场，重新建立准确交接，严禁 `reset --hard` 丢弃改动。 |
| Instabox 休眠、8 小时冷却、daemon 断线或 Agent 崩溃/超时导致 Run 异常终止（`failed` / `timed_out` / `cancelled` / `lost`） | 首次自动恢复保持原状态；重试 1 次仍失败则置 `blocked` | 唤醒或触发 Dispatcher 后先查 `multica issue runs --active` 确认无活跃 Run（防重复 Run）且非 `PASS` 待人工态：允许执行 `multica issue rerun-task <run-id>` 自动恢复 **1 次**（记录 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`）；若恢复后仍失败，则置 MultiCA `blocked`、GitHub 切为 `task-failed`（技术崩溃/超时）或 `task-blocked`（环境连续中断）转人工介入。 |
| 发现真实凭据、内部域名默认值或未授权跨泳道/共享包越界 | `blocked` | `task-blocked`；立即终止提交，报告脱敏路径与风险原因。 |
| dev 部署因代码缺陷失败 | `in_progress` | `task-agent-doing`；退回 Worker 修复并重走 Verifier 两阶段验证。 |
| dev 环境不可用、基础设施故障或被其他批次占用 | `blocked` | `task-blocked`；环境恢复后移回 `in_review`（Verifier 阶段 0 命中 `PASS` 幂等短路直接退出，不重复跑测），GitHub 恢复为 `task-reviewing`。 |
| 用户在 dev 验收不通过 | `in_progress` | `task-agent-doing`；将用户观察到的问题交回 Worker，修复后重走 Verifier 两阶段验证。 |
| 用户验收通过，但状态或标签写入部分失败 | 以回读状态为准 | Dispatcher 先回读 GitHub 与 MultiCA，再幂等补写，不重复派单。 |
| 同一 Issue 事件重复投递或 Dispatcher 重启 | 保留现状 | 检查已有 MultiCA Issue、assignee、打回次数与活跃/排队 Run 后再决定是否继续。 |
| 不可恢复的最终技术失败（非外部阻塞） | `blocked` | `task-failed`；不再自动重试，等待人工决策重启或关闭（避免 MultiCA 停在 `in_progress` 造成误判）。 |
| 任务已关闭后发现新 Bug | 原 Issue 保持 `done` | 新建 GitHub 与 MultiCA Issue，不重开旧事项。 |

---

## 8. 后续待定

以下策略待首轮试验闭环后按需固化为可执行配置：

- 按实际运行表现微调 Worker / Verifier 的具体模型（`--model`）、推理深度（`--thinking-level`）与超时看门狗（`agent_timeout` / `agent_idle_watchdog`）。
- dev 集成/预览分支命名规范、部署脚本与合批触发方式。
