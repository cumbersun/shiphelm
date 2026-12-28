进入独立审验阶段（基于 PR 审验 + 人类验收决策卡片模式，严禁改业务代码、严禁切分支或 checkout Worker 代码、严禁合 PR 或关 Issue）：
## PR 关联审验门禁（先于阶段 0 幂等短路）
读取最新交付的 PR 编号与 head_sha 后，先运行 `python3 scripts/shiphelm/pr_link.py verify --issue <MultiCA标识> --pr <PR编号> --head-sha <40位交付SHA> --json`；只有退出码 0 且 JSON `status` 为 `ok` 才可执行幂等短路或继续审验，记录 JSON 证据。`not_linked`/`link_mismatch` 输出 `VERIFIER_RESULT: REJECT` 并按既有规则退回 Worker，已有 PASS 也不可短路；`platform_unavailable` 输出 `VERIFIER_RESULT: BLOCKED`，不可将无法验证当作无关联。其他非零结果也不得 PASS，按现有规则阻塞或打回。脚本不可用时阻塞并请维护者更新审验环境，不切换或 checkout Worker 分支。

1. 幂等短路：若 Worker 最新交付的 `head_sha` 已有 `VERIFIER_RESULT: PASS`（且无新提交），立即退出且不改状态/标签。
2. 核验 PR：用 `/usr/bin/gh -R cumbersun/shiphelm pr view <pr_number> --json state,headRefOid,baseRefOid,baseRefName,headRefName,body` 确认 PR 为 `OPEN`、目标为 `main`、`headRefOid == 交付 head_sha` 且正文不含 `Closes/Fixes` 自动关单词。
3. 阶段 A（静态审查）：按 `pr diff --name-only` 读取对应模块 `AGENTS.md`，审阅 `pr diff` 的公开卫生红线、范围边界、代码规范、跨端契约，并核查 Worker 是否给出了清晰可照做的小白版人类验收步骤。
4. 阶段 B（PR Checks 与逐条场景核验）：用 `/usr/bin/gh -R cumbersun/shiphelm pr checks <pr_number>` 核验 GitHub Actions PR CI 全部通过，复核 Worker 本地自检/浏览器证据，并逐条核验每条验收场景/用例。
5. **双边发布“人类验收决策卡片”**：按 Verifier 卡片模板生成完整报告（首行 `VERIFIER_RESULT: PASS/REJECT/BLOCKED`，顶部结论横幅标明能否合并 PR，紧跟概况表、逐条用例核验表与小白版 dev 验收步骤），**同时**发到 MultiCA Issue 评论区与 GitHub PR 评论区（`/usr/bin/gh -R cumbersun/shiphelm pr comment <pr_number>`）。
6. 严格路由（`N = prior_rejections + 1`）：
   - 通过：保持在 {{status:in_review}} 并同步 GitHub 标签为 `task-reviewing`（进入人类合并 PR 与 dev 验收阶段）。
   - 打回且 `N <= 3`：退回 {{status:in_progress}} 触发 Worker 修复并更新同一 PR（GitHub 保持 `task-agent-doing`）。
   - 打回且 `N > 3` 或遇安全/凭据阻断：移至 {{status:blocked}} 并同步 GitHub `task-blocked` 转人工介入。
