进入开发实现阶段（PR 交接 + 小白版人类验收步骤模式）：
1. 读取 `AGENTS.md` 及改动路径对应的模块级 `AGENTS.md`（若为打回返工，逐条修复并在同一分支与同一 PR 上追加提交）。
2. 在独立任务分支完成最小完整改动并 commit（Conventional Commits），推送前确认 `git log origin/main..HEAD` 不混入无关脏 baseline。
3. 运行受影响模块局部自检（Go 测试 `GOMAXPROCS=2 go test -p 1`，重型/共享资源命令套 `flock /data/tmp/shiphelm-heavy.lock`；前端 UI 变更跑本地 Playwright 真实浏览器验证）。
4. 推送任务分支并用 `/usr/bin/gh` 创建/更新指向 `main` 的 PR（正文写 `Refs #<N>`，严禁写 `Closes/Fixes`），并在 PR 正文附带 **`## 人类验收步骤（小白可直接照做）`**（含前置准备、可直接复制执行的命令或精确界面点击步骤、以及每步预期看到的结果），核对 PR `headRefOid == 本地 HEAD SHA`。
5. 在 MultiCA 发表含 `pr_number`、`pr_url`、`branch`、`base_sha`、`head_sha`、`rules_read`、实跑证据与 **`## 人类验收步骤（小白可直接照做）`** 的交接评论后，移至 {{status:in_review}}（GitHub 标签暂保 `task-agent-doing`）。遇阻断时移至 {{status:blocked}} 并同步 GitHub `task-blocked`。

## PR 关联交接门禁
创建或更新 PR 并核对交付 SHA 后、交接 `in_review` 前，运行 `python3 scripts/shiphelm/pr_link.py ensure --issue <MultiCA标识> --pr <PR编号> --head-sha <40位交付SHA> --json`。只有退出码 0 且 JSON `status` 为 `ok` 才可交接，将 JSON 证据写入交接评论。该检查分别核实 MultiCA 同仓库同编号关联以及 GitHub 两次读取的 PR 头 SHA；失败或超时按阻塞/重试流程处理，不得宣称已关联。PR 正文继续使用 `Refs #<N>`，禁止自动关单词。
