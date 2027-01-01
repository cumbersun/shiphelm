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

- **Daemon 与并发**：已安装并授权 MultiCA CLI，连接 MultiCA Cloud；daemon 已配置为 **systemd user unit 开机自启**（`Linger=yes`），`workspaces_root` 为 `/data/home/.worktrees`，daemon 总并发上限 `max_concurrent_tasks = 3`，日志轮转 `10 MB × 3 / 7d`，看门狗 `agent_timeout=45m` / `agent_idle_watchdog=15m` / `agent_tool_watchdog=15m`，并配置 `multica-gc.timer`（每 6 小时 4 GiB 磁盘 GC）与 `multica-quota-recover.timer`（每 5 分钟 0-Token 5h 额度耗尽断点续跑守望）。
- **项目与仓库绑定**：MultiCA workspace `ShipHelm`（slug：`shiphelm`）、project `ShipHelm` 已绑定本机 `/data/home/shiphelm`（`worktree` 模式）。
- **已注册的三个 Agent（反向异构组合 + PR 交接 + 决策卡片模式）**：
  - `ShipHelm Worker`：绑定本机 `Antigravity` Runtime，单 Agent 并发上限 **`2`**（开发实现、遵循模块规则、本地自检、推送任务分支并创建指向 `main` 的 PR，正文写 `Refs #<N>` 严禁自动关单，交付 `pr_number`/`base_sha`/`head_sha` 及**小白可直接照做的人类验收步骤**）。
  - `ShipHelm Verifier`：绑定本机 `Codex` Runtime，单 Agent 并发上限 **`1`**（全程留在自身 worktree 不切分支，基于 `gh pr view`/`pr diff`/`pr checks` 审验精确 PR commit、GitHub Actions PR CI 与本地证据，输出**人类验收决策卡片**并双边贴到 MultiCA 与 GitHub PR 评论区，最大 3 次打回与 GitHub 标签同步，绝不关单或合 PR；PR 合并由 0-Token AutoMerge 定时器执行，缺 `VERIFIER_PR`/`VERIFIER_SHA` 的历史卡片仍由维护者人工合并）。
  - `ShipHelm Dispatcher`：绑定本机 `Codex` Runtime，单 Agent 并发上限 **`1`**（GitHub `task-todo` 幂等去重派单、通过 `multica agent tasks` 统计活跃 Run 配额、巡检并恢复崩溃/超时/断线的孤儿 Run 与状态同步）。
- **已配置的自动化**：
  - **MultiCA Workflow 状态自动交接（`Default`）**：不新增自定义状态，仅在 `in_progress → ShipHelm Worker`、`in_review → ShipHelm Verifier` 启用 `--route-by-instructions`。
  - **GitHub Actions PR CI**：[.github/workflows/pr-checks.yml](../../.github/workflows/pr-checks.yml) 对指向 `main` 的 PR 按改动路径自动运行公开卫生、Markdown 链接、根配置、共享 Go 包、Gateway、MCP Server 与 Backend 受影响包测试。
  - **Webhook 触发型 Autopilot 与 GitHub 挂钩**：`ShipHelm GitHub Dispatcher`（`run_only` 模式 + Webhook 触发器，已配置 `event_filters` 仅放行 `issues` 的 `labeled` 且 `label.name == "task-todo"`）；GitHub 仓库已通过 Cloudflare Worker 网关（验签 + 保活唤醒 + 每 15 分钟积压巡检）打通并完成首轮端到端派单验证，详见 [GitHub + Cloudflare + Instabox 接入指南](github-cloudflare-instabox-setup.md)。
- **GitHub 标签与 Issue 模板**：仓库已创建 6 个流程标签（`task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked`、`task-failed`、`wbs-done`），并已配置标准任务卡表单模板 [.github/ISSUE_TEMPLATE/agent-task.yml](../../.github/ISSUE_TEMPLATE/agent-task.yml)（默认不自动加 `task-todo`）。在贴 `task-todo` 派单前，可调用仓库级只读澄清 Skill [shiphelm-plan-issue](../../.agents/skills/shiphelm-plan-issue/SKILL.md) 完成需求澄清、影响面定位、任务定类（`bugfix` / `chore` / `feature` / `architecture`）并将 WBS 初步实施方案以 `PLAN_SPEC_VERSION` 评论形式写入 GitHub Issue，经人类确认后再贴 `task-todo`。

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

在当前单机 3 并发与 8 小时窗口下，将**静态代码审查**与**动态功能验证**合并为一个独立角色 **`Verifier`**（避免双倍冷启动、重复通读 diff 烧 Token 与多跳交接摩擦），但在单次 Verifier Run 内部强制实行**两阶段串行门禁**（先审后测，不通过直接打回）。下表另列 **AutoMerge 定时器**（系统级 0-Token 组件，不是 Agent 角色）：

| 角色 | 并发配额 | 职责边界 | 禁止事项 |
| --- | --- | --- | --- |
| **Dispatcher** | **≤ 1** | 负责入站派单与异常 Run 恢复：<br>1) **异常中断 Run 巡检（每次运行最先执行）**：检查 `in_progress` / `in_review` 下 `multica issue runs --active` 为空、非 `PASS` 待人工验收、且最新 Run 异常终止的孤儿 Issue，通过 `multica issue rerun-task <run-id>` 最多自动恢复 **1 次**（记录 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`），仍失败则置 `blocked` + GitHub `task-failed`/`task-blocked` 转人工；<br>2) **入站去重派单**：通过 `multica agent tasks` 统计真实活跃 Run 实施限流（`Worker ≤ 2`、`Verifier ≤ 1`）、拦截共享文件冲突、将 GitHub `task-todo` 切为 `task-agent-doing` 并把 MultiCA 推入 `in_progress` | 不直接改业务代码；不干预正常执行中的 `in_progress ↔ in_review` Workflow 流转；对存在活跃 Run 或已 `PASS` 的 Issue 绝不重复触发 |
| **Worker** | **≤ 2** | 由 Workflow `in_progress` 触发：先读取关联 GitHub Issue 正文及评论，若存在 `PLAN_SPEC_VERSION` 评论则以最新一条 `PLAN_SPEC` 的 `TASK_TYPE`、生效授权范围（含需更新 `docs/`）与 WBS 清单为基准（不再重做任务类型分类），先对照最新 `main` review 并细化方案（局部细节微调在交接评论说明；若方案不合理或需扩权则先发 `PLAN_REVIEW_FEEDBACK` 评论并切 `blocked`/`task-blocked`）；在隔离 worktree 中开发实现、**先读取受影响模块对应规则**、落实方案中的技术文档更新（如有）与局部自检（前端 UI 变更跑本地 Playwright 真实浏览器并贴证据）、**在任务分支 commit 并推送到 `origin`**（确保不混入无关 `chore(agent): baseline` 脏提交）、创建/更新指向 `main` 的 PR（正文写 `Refs #<N>` 严禁写 `Closes/Fixes`），并在 PR 正文与交接评论中提供**“人类验收步骤（小白可直接照做）”**（含前置准备、可复制命令/操作路径与预期结果）；核对 PR `headRefOid == 本地 HEAD SHA` 后发表交接评论并移至 `in_review`；遇阻塞移至 `blocked` 并同步 GitHub `task-blocked` | 不得未读模块规则盲改；不得擅自推翻 `PLAN_SPEC` 或跨泳道越界修改共享文件；不得省略小白版人类验收步骤；不得在 PR 正文写自动关单关键字；不得直接合入或推送 `main` |
| **Verifier（基于 PR 的独立审验官）** | **≤ 1** | 由 Workflow `in_review` 触发（与 Worker 独立会话、异构模型），**全程留在自身 worktree 不切分支、不 checkout Worker 代码**，通过 `/usr/bin/gh` 审验精确 PR：<br>**阶段 0（幂等短路 + PR 与 PLAN_SPEC 核验）**：读取 GitHub Issue 正文与最新 `PLAN_SPEC_VERSION` 评论（如有）；若最新 `head_sha` 已有 `VERIFIER_RESULT: PASS` 则立即退出；否则用 `gh pr view` 核验 PR 为 `OPEN`、目标为 `main`、`headRefOid == 交付 head_sha` 且正文无自动关单词。<br>**阶段 A（静态审查 + 方案与验收步骤核查）**：按 `gh pr diff --name-only` 精准读取命中模块的 `AGENTS.md`，审查 `gh pr diff` 的公开卫生、安全边界、改动范围（以最新 `PLAN_SPEC` 生效授权为准，核对技术文档编写/更新、编码与验证是否齐全）、跨端契约与模块禁令，并检查 Worker 是否给出了清晰可照做的小白版人类验收步骤。<br>**阶段 B（PR Checks、逐条场景核验与决策卡片输出）**：用 `gh pr checks` 核验 GitHub Actions PR CI 全部通过、复核 Worker 本地证据并逐条核验每条验收场景；将结构化**“人类验收决策卡片”**（醒目结论横幅能否合并 PR + 概况表 + 逐条用例通过/失败表 + 小白版 dev 验收步骤）**同时**发到 MultiCA 与 GitHub PR 评论区。**PASS** 保持 `in_review` 并同步 GitHub `task-reviewing`；**打回 ≤ 3 次** 退回 `in_progress`；**打回 > 3 次** 或安全阻断移至 `blocked` + `task-blocked` | 不直接修改业务代码；不得 `git checkout`/`git switch` 切 Worker 分支；不得声称在本地重跑了 Worker 测试；不得由 Agent 自行 `gh pr merge`、不得关闭 GitHub Issue、不得部署 dev（PR 合并交由本节目标 AutoMerge 门禁执行；上线前由维护者人工合并） |
| **AutoMerge（0-Token 定时合并器）** | **N/A（系统定时器）** | 本机 `systemd --user` 每 5 分钟运行 `scripts/shiphelm/automerge.py`（`flock` 互斥，全程 0 Token），仅在全部合并门禁通过后执行 `gh pr merge <N> --merge --match-head-commit <sha>`，消除“Verifier PASS 但无人合并”导致的依赖链中断：<br>1) 门禁全过 → 合并进 `main`、PR 评论 `AUTO_MERGE: done (sha=…, mode=merge)` → 记录待办并触发 `dispatch.py apply` 解锁下游 `DEPENDS_ON`（锁被占用时下轮重试，绝不静默丢弃）；<br>2) `mergeStateStatus == DIRTY`（冲突不可合）或 `gh pr merge` 失败 → PR + GitHub Issue + MultiCA 三处贴 `AUTO_MERGE_BLOCKED`，工单 `in_review → in_progress`、GitHub 标签 `task-reviewing → task-agent-doing`（Worker 在同一 PR rebase 后重走 Verifier）；<br>3) 同一 PR 自上次 Worker 交接起**连续** auto-merge 失败 2 次 → `blocked` + `task-blocked` 转人工 | 不修改业务代码；不改写 Worker 分支；不合并未通过全部门禁的 PR；不关闭 GitHub Issue；不部署 dev；不干预 5h 额度恢复 |

#### PR 自动合并（AutoMerge）方案

由 `scripts/shiphelm/automerge.py` 确定性执行，避免在 Verifier 的 LLM 会话里主观裁定“范围外 CI 失败是否可豁免”，也避免“人类必须先手动合并 PR 才能让下游 `DEPENDENCY_GATE: merged` 解锁”的自动化断链。**只有新格式 PASS 决策卡片才会被自动合并**；任意一项门禁不满足即跳过并记录原因（Fail-Closed，不猜测）：

1. PR 为 `OPEN`、`baseRefName == main`、非 draft，且 `mergeable == MERGEABLE`；
2. 权威信号为 PR 上的最新 `VERIFIER_RESULT` 决策卡片为 `PASS`，其后无新的 reset 信号（`VERIFIER_RESULT: REJECT/BLOCKED`、`HUMAN_UAT_REJECT`（写在 GitHub Issue 评论）、`AUTO_MERGE_BLOCKED`、或新的 Worker 交接头）；
3. 该 PASS 卡片带显式机器可读字段 `VERIFIER_PR: <当前 PR 号>` 与 `VERIFIER_SHA: <40 位十六进制 headRefOid>`（均按行首匹配），且 `VERIFIER_SHA == 当前 headRefOid`。**不回退识别历史卡片里的 SHA 片段**（存量 PASS 卡片如 PR `#52`–`#56` 只有 8 位前缀或没有 SHA，无法安全唯一绑定）；缺字段的历史 PR 一律跳过并标 `legacy_no_sha`，继续由维护者人工合并；
4. PR 正文不含 `Closes/Fixes/Resolves` 自动关单关键字；
5. 通过 PR 正文 `Refs #<N>`（或 MultiCA identifier）唯一解析到关联 GitHub Issue，且该 Issue 为 `OPEN`（无 `wbs-done`）、关联 MultiCA 工单为 `in_review`，并且该 Issue/工单**无活跃 Run**（`multica issue runs --active` 为空）。若 Verifier 已 PASS 但 `task-reviewing` 尚未可见，记为 `issue_label_pending_reviewing` 并等待下一轮，不计作 AutoMerge 失败；Dispatcher 在确认 PASS 且无活跃 Run 后幂等同步标签并回读确认。
6. `statusCheckRollup` 有至少一条检查、全部已终态且无进行中项（`IN_PROGRESS`/`QUEUED`/`WAITING`），同时 `mergeStateStatus != UNKNOWN`。**不要求全绿**，以适配 `main` 基线已有且属授权范围外的预存 CI 失败；`BEHIND` 不阻断合并（本仓为私有 Free 仓库，无分支保护，`--merge` 可直接生成合并提交），仅 `DIRTY` 触发降级；
7. 合并命令显式带 `--match-head-commit <sha>` 防止竞态（无分支保护时这是唯一的服务端防误合校验，其余门禁均为客户端脚本约束）。

**Verifier 决策卡片机器可读元数据**：Verifier 卡片模板在首行 `VERIFIER_RESULT: PASS` 之后固定输出两行字段，供 AutoMerge 精确绑定 PR 与 40 位提交哈希：

```
VERIFIER_PR: <PR 编号>
VERIFIER_SHA: <40 位 headRefOid>
```

**合并后动作与降级**：合并成功后 PR 评论 `AUTO_MERGE: done (sha=…, mode=merge)`，GitHub 标签保持 `task-reviewing` 不变，AutoMerge 将关联 MultiCA 工单置 `done`（失败保留待办重试；若合并后状态发生变化则保留待办供人工检查）（代码侧收口，**不代表人类 dev 验收通过**）。随后每轮用持久化待办（`~/.local/state/shiphelm-automerge.json` 记录"已合并但尚未完成派单刷新"的 PR）调用一次 `python3 scripts/shiphelm/dispatch.py apply`：`dispatch.py apply` 使用**它自己的锁** `shiphelm-dispatch.lock`，若与 Webhook 触发的 Dispatcher 冲突会输出 `{"skipped": true, ...}` 并返回 0，因此必须把 `skipped` 或异常视为**未完成**并在下一轮重试，直到 `dispatch.py` 不再返回 skipped 才清除待办（即使脚本在合并后崩溃也不会丢）。`AUTO_MERGE_BLOCKED` 同时写入 PR、GitHub Issue 与 MultiCA 工单评论（Worker 读的是 GitHub Issue 正文/评论与 MultiCA），并在 `_multica_common.has_verifier_pass_since_last_handover` 中纳入 reset 信号，避免退回后残留 PASS 态导致 `dispatch.py`/`quota-recover.py` 误判。失败计数按"自上次 Worker 交接起连续失败次数"统计，Worker 新交接或 PR head 变更即归零，与"3 次打回"独立。退回 `in_progress` 后由 Workflow 触发新 Worker Run；在 Worker 新 Run 注册为活跃之前，Dispatcher 不得按 `orphan_no_runs` 重跑旧 Worker Run（实现时需为刚退回的 Issue 加宽限或检查最新交接评论，避免同一 Issue 出现双 Worker）。触发方式采用本机 `systemd --user` 5 分钟 timer（0-Token、复用本机 `gh` 身份），脚本启动先校验 `gh auth status` 与 `multica daemon status`（认证失效按错误处理并退出非 0，不伪装成"无待办"）；部署与验证见 [接入指南 6.6 节](github-cloudflare-instabox-setup.md#66-pr-自动合并automerge定时器部署与验证)。

**Dispatcher 派单判定硬规则（由 [scripts/shiphelm/dispatch.py](../../scripts/shiphelm/dispatch.py) 确定性执行）**：

- **全量无截断采集**：先拉全量 `task-todo` 编号，再逐条读取完整正文与评论（严禁用 `gh issue list --json ...,body` 一次输出多条长正文触发截断），并带 `--include-closed --limit 100`（配合 `--offset` 分页）拉取全量 MultiCA Issue 与全量 PR。
- **全局节流只看活跃 Worker Run**：以 `multica agent tasks` 返回的真实活跃 Worker Run 数为准；`Worker < 2` 有空槽时继续扫描并派发就绪候选，**不得以 `blocked` Issue 数量、依赖链长度或等待队列规模作为整轮停派条件**。仅当活跃 Worker Run 达到上限 `2` 时，本轮才不新增派单。
- **结构化前置准入与 Fail-Closed**：按最新 `PLAN_SPEC_VERSION` 评论头部（无 `PLAN_SPEC` 时回退正文）解析 `DEPENDS_ON`、`DEPENDENCY_GATE`、`SHARED_LOCKS`。**缺失或格式非法的候选一律 Fail-Closed 拦截（`hold_missing_header`，保留 `task-todo` 等待补齐，绝不猜测为“无前置依赖”）**；同时执行 DAG 环检测与高竞争共享文件锁冲突检查。
- **前置完成真源（严禁混淆 PR 合并与人类验收）**：
  - `DEPENDENCY_GATE: merged`（默认）：只要前置 Issue 关联的 PR 已 **`MERGED` 进 `main`**（或前置 GitHub Issue 已 `CLOSED` 完结 / 含 `wbs-done`），下游即可解锁开发。**PR 合并仅代表代码已合入主干以解锁下游代码依赖，不代表人类 dev 验收通过**；
  - `DEPENDENCY_GATE: accepted`（显式声明时）：必须等待前置 GitHub Issue 经人类 dev 验收通过（带 `wbs-done` 或已 `CLOSED` 完结）后才解锁。
  - AutoMerge 在 PR 合并后将关联工单归档为 `done`（仅代表代码侧收口、清空工程看板），**不代表人类 dev 验收通过**，也不作为前置完成的独立依据；人类验收闭环仍以 GitHub `task-reviewing → wbs-done + CLOSED`（`shiphelm-uat close-merged`）为唯一真源。
- **三步原子幂等落库**：先在 MultiCA 创建 `todo`（`--no-start`）或复用既有 `todo` 工单 → 再互斥切换 GitHub `task-todo → task-agent-doing`（失败即中止，不触发 Run）→ 最后切 MultiCA `in_progress` 触发 `ShipHelm Worker`；若已存在 `blocked` / `done` 关联工单则拒绝重复建单。
- **Verifier 配额仅用于恢复/异常检查**，非 5h 额度崩溃恢复由 Dispatcher/脚本执行，5h 额度/429 失败一律让权给 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py)。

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
- **只有 Agent（Verifier）验收通过后，Issue 才会进入合并 PR 与 dev 验收阶段**；且 **PR 合并进 `main` 不代表人类验收通过**——PR 合并后 GitHub Issue 仍保持 `OPEN` + `task-reviewing` 等待 dev 批验，只有人类实测通过并执行 `shiphelm-uat close-merged` 后才打上 `wbs-done` 并关闭 Issue（代码前置依赖默认仅要求前置 PR 已合入 `main`，无需阻塞到人类批验关单）。由于 MultiCA 仅保留单一内置 `in_review` 状态，**“Verifier 审验中”与“已通过审验、待合并 / 待人类 dev 验收”**通过以下三层信号严格区分：
   1. **GitHub 互斥标签**：Verifier 审验中仍为 `task-agent-doing`；只有 Verifier 输出 `VERIFIER_RESULT: PASS` 后才切为 `task-reviewing`（标志正式进入待合并 / 人类验收阶段）。
   2. **MultiCA 评论与活跃 Run**：审验中存在活跃的 `ShipHelm Verifier` Run 且最新 `HEAD SHA` 尚无 `VERIFIER_RESULT: PASS`；通过后无活跃 Run 且最新 `HEAD SHA` 已有 `VERIFIER_RESULT: PASS` 报告（Dispatcher 通过 `multica agent tasks` 查活跃 Run，不会把待合并/待人工验收的 `in_review` 误算为 Verifier 并发占用）。
  3. **Verifier 阶段 0 幂等短路**：即使 Issue 后续因 dev 环境故障从 `blocked` 移回 `in_review`，只要最新 `HEAD SHA` 已有 `VERIFIER_RESULT: PASS`，Verifier 首步即直接退出，不会重复审验或烧 Token。

| 流水线阶段 | GitHub 标签 | MultiCA Issue status | 对应 [AGENTS.md](../../AGENTS.md) 状态流转 |
| --- | --- | --- | --- |
| 待派单 / 就绪 | `task-todo` | `todo` | 待解锁 / 就绪 |
| Worker 开发实现 | `task-agent-doing` | `in_progress`（触发 `ShipHelm Worker`） | 执行中 |
| Verifier 阶段 A（静态审查）+ 阶段 B（动态验证） | `task-agent-doing` | `in_review`（进入时触发 `ShipHelm Verifier`） | 待审查 |
| 审验通过，等待自动合并（AutoMerge 尚未落地时为等待人工合并） | `task-reviewing` | `in_review`（`VERIFIER_RESULT: PASS` 后停留） | 待集成 |
| PR 已自动/人工合并进 `main`，等待人类 dev 验收 | `task-reviewing` | `done`（AutoMerge 同步，仅代码侧收口；人工合并须另行同步） | 待集成 |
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
  C --> D["Worker: 读模块规则 -> 开发自检 -> 推分支建 PR (Refs #N) 交付 pr_number 与 head_sha"]
  D -->|"移至 in_review"| V0["Verifier 阶段 0: 幂等短路 + gh pr view 核验 OPEN/main/headRefOid==head_sha"]
  V0 -->|"SHA 已 PASS"| F["审验通过态: MultiCA in_review + GitHub task-reviewing"]
  V0 -->|"PR 核验通过"| VA["Verifier 阶段 A: 按 pr diff 读命中模块规则 -> 静态审查"]
  VA -->|"审查通过"| VB["Verifier 阶段 B: gh pr checks 核验 GitHub Actions CI + 复核 Worker 本地证据"]
  VA -->|"审查打回"| K{"累计打回次数 N <= 3 ?"}
  VB -->|"CI/证据打回"| K
  K -->|"是 (N = 1~3): REJECT"| C
  K -->|"否 (N > 3): BLOCKED"| M["MultiCA: blocked / GitHub: task-blocked (转人工介入)"]
  VB -->|"全部通过: PASS (发决策卡片到 PR 与 MultiCA)"| F
  F --> G["AutoMerge 门禁通过 (VERIFIER_SHA==headRefOid): 自动合并 PR 进 main -> dispatch.py apply 解锁下游"]
  F -.->|"AutoMerge 冲突 DIRTY: 退回 Worker rebase"| C
  F -.->|"AutoMerge 连续失败 2 次"| M
  G --> H["按 shiphelm-uat guide 小白步骤批量验收"]
  H -->|"单条验收不通过: shiphelm-uat reject"| C
  H -->|"验收通过: shiphelm-uat close-merged"| I["批量 GitHub wbs-done 并关闭 + MultiCA done 同步"]
  G -->|"dev 环境不可用"| J["MultiCA: blocked / GitHub: task-blocked"]
  J -->|"环境恢复移回 in_review (触发幂等短路)"| F
```

> 缺 `VERIFIER_PR` / `VERIFIER_SHA` 字段的存量 PASS 卡片（`legacy_no_sha`）不会触发自动合并，仍由维护者人工合并进 `main`。

### 6.2 角色与 Workflow 交接时序图

```mermaid
sequenceDiagram
  participant GH as GitHub Issue / PR / CI
  participant DP as Dispatcher (Webhook/<=1)
  participant WF as MultiCA Workflow
  participant WK as Worker (Antigravity/<=2)
  participant VF as Verifier (Codex/<=1)
  participant AM as AutoMerge timer (目标, 0-Token/5min)
  participant DEV as 共享 dev 环境
  participant USR as 维护者/用户

  GH->>DP: labeled = task-todo (CF Worker 验签转发)
  DP->>DP: dispatch.py plan: 巡检孤儿 + 查活跃 Run + Fail-Closed 前置/锁判定
  DP->>WF: Step 1: 创建/复用 MultiCA todo (--no-start)
  DP->>GH: Step 2: 互斥切为 task-agent-doing (失败即中止)
  DP->>WF: Step 3: 置 MultiCA 为 in_progress
  WF->>WK: 自动触发 in_progress handoff
  WK->>WK: 读模块 AGENTS.md -> 开发 + 本地自检 + commit
  WK->>GH: 推任务分支 + 建/更新指向 main 的 PR (Refs #N + 小白版验收步骤)
  GH->>GH: 自动触发 GitHub Actions PR Checks
  WK->>WF: 发交接评论 (pr_number/base_sha/head_sha/证据/验收步骤) -> 移至 in_review
  WF->>VF: 自动触发 in_review handoff (留在自身 worktree 不切分支)
  VF->>GH: gh pr view / pr diff / pr checks 核验精确 head_sha、diff、CI 与验收步骤
  alt 阶段 A 或 阶段 B 打回 (N <= 3)
    VF->>GH: 在 PR 评论区贴红色决策卡片 (暂勿合并 + 逐条失败原因)
    VF->>WF: 发 VERIFIER_RESULT: REJECT (N/3) -> 退回 in_progress (Worker 更新同一 PR)
  else 打回超过 3 次 (N > 3) 或安全阻断
    VF->>GH: 在 PR 评论区贴阻塞卡片 + Issue 切 task-blocked (转人工介入)
    VF->>WF: 发 VERIFIER_RESULT: BLOCKED -> 移至 blocked
  else 阶段 A + 阶段 B 全部通过 (PASS)
    VF->>GH: 在 PR 评论区贴绿色决策卡片 (VERIFIER_PR + VERIFIER_SHA, 可合并 + 逐条核验表 + 小白版 dev 步骤)
    VF->>WF: 发 VERIFIER_RESULT: PASS -> 停留 in_review
    opt AutoMerge 定时器执行（已上线）
      AM->>GH: 每 5min 巡检 OPEN PR: 核对 PASS + VERIFIER_SHA==headRefOid + 有 check 且无进行中项 + 正文无 Closes
      AM->>GH: gh pr merge <N> --merge --match-head-commit <sha> + PR 评论 AUTO_MERGE: done
      AM->>DP: 调用 dispatch.py apply -> 下游 DEPENDS_ON 依赖解锁 (被锁跳过则持久待办下轮重试)
      alt mergeStateStatus = DIRTY 或合并失败
        AM->>GH: PR + GitHub Issue + MultiCA 评论 AUTO_MERGE_BLOCKED
        AM->>GH: GitHub 标签 task-reviewing -> task-agent-doing
        AM->>WF: in_review -> in_progress (Worker 同一 PR rebase 并重走 Verifier); 自上次交接连续 2 次失败 -> blocked + task-blocked
      end
    end
    Note over GH,USR: 历史卡片 (legacy_no_sha): 维护者手动合并 PR 进 main
    USR->>DEV: 发布最新 main 到 dev -> 跑 shiphelm-uat guide 批量实测
    USR->>GH: 跑 shiphelm-uat close-merged (一键 wbs-done 关 GitHub + 同步 MultiCA done)
  end
```

### 6.3 关键执行契约

1. **PR 交接与小白版验收步骤**：日常保持 `/data/home/shiphelm` 源仓洁净；Worker 推送前须核对 `git log origin/main..HEAD` 不混入无关 `chore(agent): baseline` 提交，创建/更新指向 `main` 的 PR（正文写 `Refs #<N>`，严禁写 `Closes/Fixes` 自动关单），并必须在 PR 正文与交接评论中写出**把人类当作初学者、可直接照做的验收步骤**（含前置准备、可复制执行的命令或精确界面点击步骤、以及预期看到的结果），核对 PR `headRefOid == 本地 HEAD SHA` 后再交接。
2. **Verifier 零切分支审验与“人类验收决策卡片”**：MultiCA 平台要求 Agent 停留在各自任务分支上（禁止在当前 worktree 切分支或 detached HEAD）。Verifier 仅通过 `/usr/bin/gh -R cumbersun/shiphelm pr view / pr diff / pr checks` 审验精确 PR 提交，**不在本地 checkout Worker 代码，也不由 Agent 直接合并 PR 或关 Issue**；动态自动化测试由 [.github/workflows/pr-checks.yml](../../.github/workflows/pr-checks.yml) 在 PR head 上运行，前端真实浏览器验收由 Worker 本地用 `playwright-core` 跑完贴证据、Verifier 复核。Verifier 必须输出**人类验收决策卡片**（首行保留 `VERIFIER_RESULT: PASS/REJECT/BLOCKED`，紧随 `VERIFIER_PR: <N>` 与 `VERIFIER_SHA: <40位headRefOid>` 两行机器可读字段供 AutoMerge 精确绑定；顶部结论横幅一眼标明能否合并 PR，紧跟概况表、逐条验收场景/用例通过与否及原因表、以及小白版 dev 验收步骤）并**同步发到 MultiCA 与 GitHub PR 评论区**。
3. **打回计数与人工介入上限（硬规则）**：Verifier 阶段 A 与阶段 B 共享同一 Issue 的累计打回计数 `N = prior_rejections + 1`，**最大允许 3 次打回**。`N <= 3` 时输出 `VERIFIER_RESULT: REJECT`（`rejection_count: N/3`）并退回 `in_progress` 由 Worker 在**同一 PR** 追加提交修复；`N > 3`（超过最大 3 次）时输出 `VERIFIER_RESULT: BLOCKED` 并移至 `blocked` + 同步 GitHub `task-blocked`，汇总前 3 轮根因与 PR 链接**转人工介入**。
4. **合并 PR、dev 批量验收与一键双边收单（方案 A）**：
   - 只有 Verifier 输出 `VERIFIER_RESULT: PASS`（GitHub 切为 `task-reviewing`、PR 评论区贴绿色决策卡片）的 PR 才允许进入合并与 dev 验收阶段；**Verifier 绝不代为关闭 Issue**。
   - **合并方式**：由 §4.1 的 0-Token AutoMerge 定时器在 PASS + `VERIFIER_SHA == headRefOid` + 门禁全过的前提下自动执行 `gh pr merge` 并调用 `dispatch.py apply` 解锁下游（锁被占用时按持久待办重试）；`DIRTY` 冲突时自动退回 Worker rebase。缺新字段的历史卡片（`legacy_no_sha`）仍由维护者在 GitHub 手动合并进 `main`（`shiphelm-uat list` 的“🟡 待合并 PR”分组即为此阶段清单）。
   - **dev 批量验证节奏**：合并进 `main` 后 → 将 `main` 发布到 dev → 本机运行 `shiphelm-uat list` / `shiphelm-uat guide` 获取自动汇总的小白版验收手册并一次性实测 → 测完执行 `shiphelm-uat close-merged`（或 `--exclude <N>` + `shiphelm-uat reject <N> "<现象>"`）一键完成 GitHub `wbs-done` 关单与 MultiCA `done` 同步（脚本见 [scripts/shiphelm/uat.py](../../scripts/shiphelm/uat.py)）。
   - **零漂移兜底**：本机每 5 分钟运行的 [scripts/shiphelm/multica-quota-recover.py](../../scripts/shiphelm/multica-quota-recover.py) 同时巡检已关闭或已贴 `wbs-done` 的 GitHub Issue，自动将对应 MultiCA Issue 同步为 `done`（并在网页直接关单时自动把残留 `task-reviewing` 归一化为 `wbs-done`）。

---

## 7. 边界状态与异常处理

| 情况 | MultiCA Issue 状态 | GitHub 标签与处理 |
| --- | --- | --- |
| 缺少验收条件、目标环境或需要外部决策 | `blocked` | `task-blocked`；Worker 或 Dispatcher 均须同步切 GitHub 标签并记录缺失信息，不让 Agent 猜测。 |
| 缺少 `DEPENDS_ON` / `SHARED_LOCKS` 结构化头或格式非法 | 保持未建单 | 保留 `task-todo`（`dispatch.py` Fail-Closed 输出 `hold_missing_header`），等待补齐元数据，不误标 `task-blocked`、绝不猜测为“无前置依赖”。 |
| 显式标记为“仅因已批准方案前置依赖未满足”的 `task-blocked`（`dispatch.py block-deps <N>`） | 前置未满足时保持 `blocked`；全部依赖满足且通过实时重读校验后自动恢复为 `todo`（`--no-start`） | 必须存在可信 `DEPENDENCY_BLOCK_RECORD: v1` 且精确绑定当前 `BLOCK_EVENT_ID`、现行 `PLAN_SPEC_VERSION`、`DEPENDS_ON` 与 `DEPENDENCY_GATE`（关联 MultiCA 若为 `blocked` 须同步具备匹配记录），且无人工/安全/审验等其他阻塞信号、无活跃 Run；恢复时先切 MultiCA `todo --no-start` 再切 GitHub `task-todo` 并写 `DEPENDENCY_UNBLOCK_RECORD`，后续由正常 `task-todo` 队列决定派发。缺记录、记录过期、方案版本变化或存在其他阻塞时继续保持 `blocked` / `task-blocked` 等待人工。 |
| Worker 本地构建/测试失败 | `in_progress` | `task-agent-doing`；Worker 自行修复，不计入打回次数，也不标为 `task-failed`。 |
| Verifier 阶段 A（静态审查）或阶段 B（动态验证）打回（累计 ≤ 3 次） | `in_progress` | `task-agent-doing`；写入违规规则/文件行号/失败命令与复现证据，回派 Worker 修复并重走完整两阶段。 |
| Verifier 累计打回超过 3 次 | `blocked` | `task-blocked`；停止自动派单，汇总前 3 轮失败根因与最后 `branch`/`SHA`，**转人工介入**。 |
| PR `headRefOid` 与 Worker 交付 `head_sha` 不一致、PR 已关闭或目标非 `main` | `in_progress`（`N <= 3`）或 `blocked` | 不悄悄审另一个提交；要求 Worker 重新核对并交接最新精确 PR 与 `head_sha`。 |
| Verifier PASS 后 AutoMerge 无法合并（`mergeStateStatus` 为 `DIRTY`、rebase 冲突或 `gh pr merge` 失败，目标方案；`BEHIND` 不在此列，可直接合并） | 退回 `in_progress`（Worker 在同一 PR rebase 后重走 Verifier）；自上次 Worker 交接起连续失败 2 次后置 `blocked` | PR、GitHub Issue 与 MultiCA 评论 `AUTO_MERGE_BLOCKED`；GitHub 标签 `task-reviewing → task-agent-doing`（Worker 返工）；连续 2 次失败切 `task-blocked` 转人工介入。 |
| Codex / Antigravity 5h 额度耗尽（`agent_error.provider_capacity_or_rate_limit` / `429`） | 等待期间保持原状态；超过 6 小时仍未恢复则置 `blocked` | **不计入 3 次打回上限，也不计入 1 次崩溃重试上限**，不误标 `task-failed`。由本机 0-Token `multica-quota-recover.timer` 解析重置时间或按 `30m→60m` 阶梯退避，到点后按 Provider 金丝雀放行执行 `multica issue rerun-task <run-id>` 断点续跑（不加 `--fresh`）；超过 6 小时仍不可用再切 `blocked` / `task-blocked` 转人工，详见 [接入指南第 6 节](github-cloudflare-instabox-setup.md#6-codex--antigravity-5h-额度耗尽自动恢复0-token-本机守护)。 |
| Instabox 休眠、8 小时冷却、daemon 断线或 Agent 崩溃/超时导致 Run 异常终止（`failed` / `timed_out` / `cancelled` / `lost`） | 首次自动恢复保持原状态；重试 1 次仍失败则置 `blocked` | 唤醒或触发 Dispatcher 后通过 [scripts/shiphelm/dispatch.py](../../scripts/shiphelm/dispatch.py) 先查 `multica issue runs --active` 确认无活跃 Run（防重复 Run）、非 `PASS` 待人工态且**非 5h 额度/429 失败（额度失败严格让权给 `multica-quota-recover.py`）**：允许执行 `multica issue rerun-task <run-id>` 自动恢复 **1 次**（记录 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`）；若恢复后仍失败，则置 MultiCA `blocked`、GitHub 切为 `task-failed`（技术崩溃/超时）或 `task-blocked`（环境连续中断）转人工介入。 |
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

## PR 关联交接门禁与线上指令同步

Worker 在交接前运行 `pr_link.py ensure`，并在交接评论中提供成功的 JSON 回读证据；Verifier 在已有 PASS 的幂等短路之前独立运行 `pr_link.py verify`。MultiCA 记录只证明仓库与 PR 编号；GitHub 两次读取独立确认 `OPEN`、目标 `main` 与交付 SHA，并拒绝期间发生变化的 head。旧 PR 可以并存，但不能替代交付的 PR。确定缺失或错误关联时 Verifier 输出 REJECT 并按既有规则退回；平台不可用时输出 BLOCKED，不得当成缺失或者通过。PR 正文继续使用 `Refs #N`，不得触发 GitHub Issue 自动关闭。

在线 Workflow 和 Agent 的完整目标指令保存在 `docs/automation/multica-instructions/`。在此 PR 合入且有权限的维护者或运维应用并回读之前，门禁尚未在线生效；Worker 不得修改线上配置。维护者在仓库根目录执行：

1. `python3 scripts/shiphelm/multica_instructions.py plan` 查看四条应用命令及目标 Agent；先审阅文件与线上差异，确保不会覆盖并发修改。
2. 在确认目标 workspace 正确后执行 plan 输出的四条命令。命令使用 `MULTICA_CLI_PATH`；先确保该变量指向当前 daemon 的 CLI。
3. 运行 `python3 scripts/shiphelm/multica_instructions.py check`，预期退出码 0 且显示 `Instructions match`。也可运行 `"$MULTICA_CLI_PATH" workflow get default --output json` 和 `"$MULTICA_CLI_PATH" agent get <plan输出的Agent ID> --output json` 回读。若有漂移，先复核线上修改，切勿盲目覆盖。
4. 在专用测试工单与 PR 上运行 `python3 scripts/shiphelm/pr_link.py ensure --issue <测试工单> --pr <测试PR编号> --head-sha <测试PR头SHA> --json`，预期 `status` 为 `ok`；重复执行确认幂等，再用 `verify` 核对。用无关联的专用工单执行 `verify` 应返回非零及 `not_linked`，而平台不可用应为 `platform_unavailable`。合并测试 PR 后核对 MultiCA 状态及 GitHub Issue 仍等待 dev 验收，不操作无关工单。
