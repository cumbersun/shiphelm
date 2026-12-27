# ShipHelm Agent 开发 CLI 与工具规范

> 最高指导纲领见 [doc-rule.md](doc-rule.md)，编码与推进规范见 [code-rule.md](code-rule.md)。本文只记录 Agent **无法凭常识推断**的已装工具、仓库约定与高频踩坑；通用命令语法自行通过 `--help` 查，基础构建/测试命令按根与模块 `AGENTS.md`、[开发指南](../../docs/development.md) 执行，不在本文重复。

## 1. 跨端红线

- **凭据零落盘**：不得在命令参数、提交、Issue/PR 评论、日志或规则文档中写入真实 Token、API Key、Cookie 或 Secret；`multica auth status` 等会打印凭据前缀，禁止原样粘贴输出。
- **只读优先、最小副作用**：审查/澄清任务只用只读命令；非任务授权不改无关文件、不切分支、不合并 PR、不关闭 Issue。
- **规则加载与软链接**：`.codex/rules/*.md` 是规则真源。Codex/OpenCode 通过根 [AGENTS.md](../../AGENTS.md)“必读真源”引用读取；Antigravity 原生扫描 workspace 的 `.agents/rules/*.md`，因此 `.agents/rules/` 下每个规则文件都维护为指向 `.codex/rules/` 同名文件的相对软链接。新增/重命名规则时须同步建链并更新根 `AGENTS.md` 引用。

## 2. GitHub：`gh`（已安装并登录）

查询/操作 GitHub Issue、PR、标签、评论与 CI 一律用 `gh` CLI（在 MultiCA Agent Run 内优先使用 `"$MULTICA_GH_PATH"` 以通过托管凭据代理，未设置时回退 `/usr/bin/gh`），显式带 `-R cumbersun/shiphelm`，不要靠网页抓取或裸 `curl`。

```bash
gh -R cumbersun/shiphelm issue view <N> --comments
gh -R cumbersun/shiphelm issue list --state open --label task-todo --limit 200 --json number,title,labels
gh -R cumbersun/shiphelm issue edit <N> --add-label task-agent-doing --remove-label task-todo
gh -R cumbersun/shiphelm issue comment <N> --body-file <评论文件>
gh -R cumbersun/shiphelm pr view <N> --json state,baseRefName,headRefOid,body,url
gh -R cumbersun/shiphelm pr diff <N> --name-only
gh -R cumbersun/shiphelm pr checks <N> --json name,state,bucket
```

- `gh issue list` 默认 `--state open`、`--limit 30`；查全量/复核标签须显式传参。**严禁**用 `gh issue list --json ...,body` 一次拉多条长正文（易触发工具输出截断丢单且不含评论）；应先拉轻量列表（`number,title,labels`），再逐条 `gh issue view <N> --comments` 或调用 `python3 scripts/shiphelm/dispatch.py plan --json`。
- 阶段标签（`task-todo` / `task-agent-doing` / `task-reviewing` / `task-blocked` / `task-failed`）互斥；流转时同时 `--add-label` 与 `--remove-label`。
- 多行评论/PR 正文用 `--body-file` 或 heredoc 临时文件；Worker PR 正文写 `Refs #<N>`，禁止自动关单关键字。
- `gh pr checks` 仍有 pending 时退出码为 **8**，需结合 `--json` 的 `bucket`/`state` 判断；Verifier 不 checkout Worker 分支，不得由 Agent 自行 `gh pr merge` 或 `gh issue close`。自动合并仅经由 0-Token 门禁脚本 `scripts/shiphelm/automerge.py`（`shiphelm-automerge.timer` 已上线；缺 `VERIFIER_PR`/`VERIFIER_SHA` 的历史 PASS 卡片仍由维护者人工合并；见 [MultiCA 自动化工作流 §4.1](../../docs/automation/multica-workflow.md#41-角色职责精简三角色)）。
- 不要打印 `gh auth token`；HTTPS 登录配置见 [开发指南](../../docs/development.md)。

### 2.1 Git 凭据配置（Agent 必读，避免 `git` 命令 401/认证报错）

本仓库远程为 `https://github.com/cumbersun/shiphelm.git`。Agent 在 MultiCA Run 内执行 `git push/pull/clone` 前，必须先完成 Git 凭据配置，否则会报 `could not read Username for 'https://github.com'` 或 401 错误。

**推荐方式（HTTPS，复用 `gh` 登录态，无需 SSH 密钥）：**
```bash
gh auth setup-git
```
该命令会将 `gh` 的 GitHub token 配置为 Git 的凭据助手，后续 `git push/pull` 走 HTTPS 自动认证。

**可选方式（SSH 密钥）：**
```bash
ssh-keygen -t ed25519 -C "agent@shiphelm"        # 生成密钥对（如未存在）
gh ssh-key add ~/.ssh/id_ed25519.pub             # 将公钥上传到 GitHub 账号
git remote set-url origin git@github.com:cumbersun/shiphelm.git  # 切换远程为 SSH
```

MultiCA Agent Run 内若 `gh` 已登录（`gh auth status` 显示 `✓ Logged in`），直接运行 `gh auth setup-git` 即可，无需额外处理 token。禁止将真实 token 明文写入脚本、日志或 Issue 评论。

## 3. MultiCA：`multica`（已安装，daemon 托管）

仓库自动化任务编排以 `multica` 为准（workspace/project、Issue 状态与评论、Agent Run 与重跑、Workflow/Autopilot）。任务只操作当前 Run 绑定的 workspace，完整角色与流转见 [MultiCA 自动化工作流](../../docs/automation/multica-workflow.md)。

```bash
multica daemon status --output json
multica agent list --output json
multica agent tasks <agent-id> --output json --limit 200
multica issue list --output json --limit 100
multica issue get <id> --output json --compact
multica issue runs <id> --active --output json
multica issue status <id> in_progress --no-start
multica issue update <id> --description-file <文件> --no-start
multica issue comment add <id> --content-file <文件>
multica issue label list <id> --output json
multica label list --output json
multica issue rerun-task <run-id>
```

- `multica issue list` 默认隐藏 `cancelled`（及 closed 分类自定义状态），且单页 `--limit` 上限为 **100**；需要全量对账/去重时必须显式带 `--include-closed --limit 100` 并按 `has_more` 配合 `--offset` 分页。`--property` 不支持 `!=`，日期不支持 `>=`/`<=`；值含 `<`/`>` 时必须加引号防 shell 重定向。
- `multica issue status` 接收状态 **key**（`backlog`/`todo`/`in_progress`/`in_review`/`done`/`blocked`/`cancelled`），不是展示名；默认会启动工单 Run，仅同步状态时加 `--no-start`。
- `multica issue label add/remove` 接收 MultiCA label **UUID**（先 `multica label list --output json`），不是 GitHub 标签名。
- `--description-file` / `--content-file` / `--attachment` 默认只允许读取**当前工作目录内**文件；确实需要才加 `--allow-external-file`，优先放当前目录或用 stdin。
- `multica issue rerun-task` 接受完整 Run UUID，或短前缀配合 `--issue <issue-id>`；默认复用原工作目录与会话断点续跑，只有明确要全新会话/目录才加 `--fresh`。重跑前必须确认无活跃 Run，并遵循 Dispatcher 最多 1 次自动恢复上限。
- `multica issue runs <id> --siblings` 仅作并发提示（最多 20 条、可能截断），无锁/预留语义；限流看 `multica agent tasks` 与 daemon 并发上限。
- 输出默认不统一：`issue get/update/create/rerun-task` 默认 JSON，`issue list/runs/status/comment list` 默认 table；脚本中显式指定 `--output`。
- 非 Dispatcher/运维任务不得改 daemon、`workspaces_root`、并发上限、定时器或 Agent 配置；`multica auth status` 输出禁止粘贴。

## 4. Agent 运行时与机器环境

- MultiCA daemon 已注册 `codex`、`opencode`、`claude`、`agy`（Antigravity）作为执行 Runtime；自动化 Run 内不要无授权嵌套启动另一个 Agent CLI（额外消耗额度，并可能与当前 worktree/并发配额冲突）。
- 本机是 Instabox sandbox，`instabox` CLI 可用；机器资源边界、端口转发与 `suspend` 避坑见 [Instabox 开发环境搭建手册](../../docs/instabox-dev-setup.md)，不在此重复基础命令。
- 遗留/产品运行期技能文件隔离清单见根 [AGENTS.md](../../AGENTS.md) 第 0 节，开发期严禁加载。
