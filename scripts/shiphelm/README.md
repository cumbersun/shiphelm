# ShipHelm 候选源码导出

## 架构优化循环

runner 从最新 `origin/main` 创建隔离的 `arch/*` worktree，并以 OpenCode `--auto`
无人值守执行一个受控优化周期（支持手动、5 天定时与去重事件触发）：

```bash
python3 scripts/shiphelm/arch_evolve.py run
python3 scripts/shiphelm/arch_evolve.py run --trigger scheduled
python3 scripts/shiphelm/arch_evolve.py event --source ci-failure --event-id <id> --workflow "PR Checks" --commit <sha>
python3 scripts/shiphelm/arch_evolve.py event --source new-warning --warning-key <sig>
python3 scripts/shiphelm/arch_evolve.py status
```

入口使用 `.opencode/agents/shiphelm-arch-evolve.md`，通过共享 `flock` 文件锁拒绝
并发重叠运行，并在 `.shiphelm-arch/state/` 保存基线、运行状态与事件去重审计账本
（`events.json`）、在 `.shiphelm-arch/logs/` 保存执行日志。`state/` 与 `logs/` 为
本机状态，不应提交；复核报告写入 `.shiphelm-arch/reports/`。启动 Agent 子进程前，
runner 构建无 root 依赖的受限执行边界：剥离 `GH_*`/`GITHUB_*`/`MULTICA_*` 等远端
凭据变量、重定向 `HOME`/`XDG_CONFIG_HOME`/`GIT_CONFIG_GLOBAL` 到无凭据临时目录、
禁用 git credential helper 与 SSH 传输，并通过前置 `PATH` 封装硬拦截 `gh`/`multica`/
`git push`/`git remote` 写操作/`git reset --hard`/`git clean`（同时保留 worktree 内
本地编辑、测试与本地 commit 能力）。
有代码改动时保留 worktree 和分支；无代码改动且成功结束时只清理本轮新建的
worktree/分支，不执行自动回滚。成功的改动周期由外层控制器做卫生检查并 commit/push，
创建 #89 子 Issue 与 `Refs #<child>` PR，再创建 MultiCA issue 并转入 `in_review`。
Verifier 审验期间 GitHub Issue 保持 `task-agent-doing`；Verifier PASS 后现有
Dispatcher 才切到 `task-reviewing`。handoff 出错会保留 `handoff_pending`，下次运行先
续接交接；若 Verifier/维护者已将 MultiCA Issue 转入返工或阻塞，runner 保留该决定。
后续定时或事件触发会跳过新周期，直到该 MultiCA Issue 收口。事件去重、并发语义、安全
边界及五天 systemd user timer 部署详见
[架构演进优化循环](../../docs/automation/architecture-evolution.md)。
模型默认使用 `magpie/nvidia/nvidia/nemotron-3.5-super-vl-120b-a12b`，可用
`SHIPHELM_ARCH_MODEL` 覆盖。

---

## 候选源码导出

在仓库根目录执行以下命令，可按 `candidate-paths.txt` 导出当前 HEAD 的公开候选并扫描所有文件。目标目录必须尚不存在；清单变更需要逐项审查，并随源码增删同步维护。

```bash
python3 scripts/shiphelm/export-candidate.py --output /tmp/shiphelm-candidate
python3 scripts/shiphelm/check-hygiene.py --candidate-root /tmp/shiphelm-candidate
```

全量扫描对已批准的安全拒绝条件、PEM 标记和历史治理文字使用文件路径及完整行内容的精确例外；更改这些行须重新审查例外。该扫描不替代正式发布审批。

`export-candidate.py` 使用 Git 和 Python 3，把固定提交中已审核的普通文件导出到本地新建目录。清单采用 UTF-8，首行为 `commit <完整提交 ID>`，此后逐行填写仓库根目录相对文件名。文件内容和可执行位取自提交。导出目录可用于后续内容检查及可重建性比对。

```bash
python3 scripts/shiphelm/export-candidate.py \
  --repo . \
  --commit "$SHIPHELM_APPROVED_COMMIT" \
  --manifest /path/to/approved-paths.txt \
  --destination /path/to/new-staging-directory
```

路径按实际文件精确匹配。目录、Git 元数据路径、子模块、符号链接、重复条目及越界路径会报错。目标须为不存在的本地目录。此命令的出口为工作文件，正式公开仓库提交由发布负责人另行创建并按发布审批流程批准。

正式导出前，由仓库维护负责人确认候选提交和逐文件批准清单，由授权负责人确认许可证、第三方声明及资产授权，由内容负责人核对源码及制品的内部内容和凭据扫描结论，由发布负责人核对构建与分发制品的版本、摘要和审批记录。正式推送和发布前须获取明确授权（见根 [AGENTS.md](../../AGENTS.md) 与 [路线图](../../docs/roadmap.md)）。

### MultiCA PR 关联门禁

在仓库根目录执行 `python3 scripts/shiphelm/pr_link.py ensure --issue SH-49 --pr 123 --head-sha <交付的40位SHA> --json` 建立并回读关联；`verify` 是只读检查。退出 0 表示同仓库同编号的 MultiCA 关联与两次 GitHub 头 SHA 检查均通过；其他结果不得交接。`--attempts` 和 `--interval` 控制有界重试。替换示例参数为实际工单、PR 和 SHA。

`python3 scripts/shiphelm/multica_instructions.py check` 只读检查仓库指令与线上配置；`plan` 只输出维护者可审阅的应用命令，不执行配置变更。详见 `docs/automation/multica-workflow.md`。
