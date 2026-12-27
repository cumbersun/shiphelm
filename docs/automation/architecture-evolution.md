# Architecture evolution cycle

The runner starts one unattended, bounded optimization cycle in a fresh
`arch/*` worktree based on the latest `origin/main`:

```bash
python3 scripts/shiphelm/arch_evolve.py run
python3 scripts/shiphelm/arch_evolve.py run --trigger scheduled
python3 scripts/shiphelm/arch_evolve.py status
```

OpenCode runs with `--auto` and the configured NVIDIA Magpie model. The
dedicated agent may edit and run shell commands in that one worktree. Its
instructions prohibit pushing, creating or merging PRs, changing Issue labels,
and posting GitHub/MultiCA comments; this is an agent policy, not an OS-level
command sandbox. Hard isolation of external writes remains follow-up work.
After a successful cycle with code changes, the runner runs hygiene checks,
commits and pushes the isolated branch, creates a child GitHub Issue under #89
and a non-draft `Refs #<child>` PR, then creates a MultiCA issue and moves it to
`in_review`. The GitHub issue carries `task-agent-doing` while Verifier runs.
After Verifier PASS, the existing Dispatcher changes it to `task-reviewing`;
the runner never sets that label before PASS. Handoff failures remain in
`handoff_pending` state and are resumed before another optimization cycle. If
Verifier or a maintainer has moved the MultiCA issue to rework or blocked, the
runner preserves that decision and does not reopen the verifier handoff. Later
scheduled ticks skip starting another cycle until the prior MultiCA issue is
`done` or `cancelled`.
A clean controller checkout is not needed.

The runner uses an exclusive file lock. It records the baseline and run state
under `.shiphelm-arch/state/`, logs under `.shiphelm-arch/logs/`, and a Markdown
report under `.shiphelm-arch/reports/`. These runtime artifacts and worktrees
are local and ignored by Git. The runner copies the report from the cycle
worktree into the controller checkout's local reports directory and includes
it in the GitHub and MultiCA handoff. A run with source changes retains its
worktree and branch; a successful
run with no source changes removes only its own fresh worktree and branch. The
runner does not automatically roll back changes.

## Five-day schedule

The user systemd timer is defined in
`deploy/systemd/user/shiphelm-arch-evolve.{service,timer}`. It runs first five
days after activation, then every five days measured from each service start.
Install and enable it with:

```bash
install -Dm644 deploy/systemd/user/shiphelm-arch-evolve.service \
  ~/.config/systemd/user/shiphelm-arch-evolve.service
install -Dm644 deploy/systemd/user/shiphelm-arch-evolve.timer \
  ~/.config/systemd/user/shiphelm-arch-evolve.timer
systemctl --user daemon-reload
systemctl --user enable --now shiphelm-arch-evolve.timer
systemctl --user list-timers shiphelm-arch-evolve.timer --no-pager
```

The service uses `/data/home/shiphelm` as the controller checkout. If deploying
elsewhere, update `WorkingDirectory` and `ExecStart` in the service unit. Each
scheduled cycle fetches `origin/main`, creates an isolated worktree, and writes
its trigger as `scheduled`. If the agent or runner is not present on `main`
when the timer fires, the service fails visibly in the journal and retries at
the next five-day interval.

The runner unit tests are run in PR CI from `scripts/shiphelm/` with:

```bash
python3 -W error -m unittest test_arch_evolve.py
```
