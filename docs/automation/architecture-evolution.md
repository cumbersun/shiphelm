# Architecture evolution cycle

The runner starts one unattended, bounded optimization cycle in a fresh
`arch/*` worktree based on the latest `origin/main`:

```bash
python3 scripts/shiphelm/arch_evolve.py run
python3 scripts/shiphelm/arch_evolve.py run --trigger scheduled
python3 scripts/shiphelm/arch_evolve.py event \
  --source ci-failure \
  --event-id 123456 \
  --workflow "PR Checks" \
  --commit "<sha>" \
  --summary "backend test failed"
python3 scripts/shiphelm/arch_evolve.py event \
  --source new-warning \
  --warning-key "govet:apps/backend/internal/foo.go:42"
python3 scripts/shiphelm/arch_evolve.py status
```

OpenCode runs with `--auto` and the configured NVIDIA Magpie model. The
dedicated agent may edit, run local tests, and make local commits in that one
worktree. Before launching the `opencode` subprocess, `arch_evolve.py` builds a
non-root, credential-stripped execution boundary (`agent_execution_env`):

- Strips remote credential and proxy variables (`GH_*`, `GITHUB_*`,
  `MULTICA_*`, `SSH_AUTH_SOCK`, `SSH_AGENT_PID`, `GIT_ASKPASS`, `GIT_SSH*`,
  `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_KEY_*`, `NETRC`).
- Redirects `HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `GH_CONFIG_DIR`, and
  `GIT_CONFIG_GLOBAL` into a fresh credential-free temporary directory, sets
  `GIT_CONFIG_NOSYSTEM=1`, `GIT_TERMINAL_PROMPT=0`, `GIT_ASKPASS=/bin/false`,
  and `GIT_SSH_COMMAND=/bin/false`, and disables `credential.helper`.
- Prepends fail-closed shims onto `PATH` (exit code `126`) blocking `gh`,
  `multica`, `git push`, `git remote` mutations, `git credential*`,
  `git reset --hard`, `git clean`, `git config --global/--system`, and `-c`
  overrides for credential/transport settings, while keeping local reversible
  `git status`/`add`/`commit`/`diff`/`log` working inside the worktree.
- Residual limitation: this is a non-root process-environment, credential, and
  `PATH`-shim boundary rather than a kernel user/network namespace or seccomp
  container. Because host credentials are stripped and unreachable from the
  isolated `HOME`/`XDG_CONFIG_HOME`, the agent cannot authenticate remote
  GitHub/MultiCA writes even if it invokes binaries by absolute path; kernel
  containerization remains optional defense-in-depth.

After a successful cycle with code changes, the outer controller runner (which
retains controller credentials) runs hygiene checks, commits and pushes the
isolated branch, creates a child GitHub Issue under #89 and a non-draft
`Refs #<child>` PR, then creates a MultiCA issue and moves it to `in_review`.
The GitHub issue carries `task-agent-doing` while Verifier runs. After Verifier
PASS, the existing Dispatcher changes it to `task-reviewing`; the runner never
sets that label before PASS, and only existing AutoMerge gates may merge.
Handoff failures remain in `handoff_pending` state and are resumed before
another optimization cycle. If Verifier or a maintainer has moved the MultiCA
issue to rework or blocked, the runner preserves that decision and does not
reopen the verifier handoff. Later scheduled or event ticks skip starting
another cycle until the prior MultiCA issue is `done` or `cancelled`.
A clean controller checkout is not needed.

## Deduplicated event triggers and audit ledger

Both `arch_evolve.py event` and `arch_evolve.py run --trigger event` accept
`--source` (`ci-failure` or `new-warning`), optional `--fingerprint`, and event
metadata (`--event-id`, `--workflow`, `--commit`, `--warning-key`, `--summary`,
`--metadata`). If `--fingerprint` is omitted, the runner computes a
deterministic SHA-256 fingerprint from the canonical event attributes (requiring
at least one identifying field; empty event payloads fail closed with exit code
`2`).

Event deliveries and deduplication state are stored atomically in
`.shiphelm-arch/state/events.json` (protected by
`.shiphelm-arch/state/events.lock`), while cycle execution uses the same
exclusive `flock` lock (`.shiphelm-arch/state/lock.json`) shared by `manual`,
`scheduled`, and `event` triggers:

- **`accepted`**: first delivery for a fingerprint when no cycle is running and
  no prior handoff is pending/intervened. Records trigger source, fingerprint,
  `loop_id`, `branch`, and final `head_commit` / `handoff` outcome.
- **`duplicate_skipped`**: repeat delivery of an already-recorded fingerprint.
  Increments `delivery_count` / `duplicate_count`, appends an audit entry
  referencing the original `loop_id` and `branch`, and exits `0` without
  starting a duplicate cycle.
- **`skipped_busy`**: new event received while another `manual`/`scheduled`/
  `event` cycle holds `lock.json`. Appends an audit entry without consuming the
  fingerprint and exits `2` without touching the active cycle's worktree,
  branch, or `last-run.json`.
- **`skipped_pending_handoff`**: new event received while a previous cycle is
  still in `handoff_pending` or `handoff_intervened`. Appends an audit entry
  without consuming the fingerprint and exits `0`.

The runner uses an exclusive file lock. It records the baseline, event ledger,
and run state under `.shiphelm-arch/state/`, logs under `.shiphelm-arch/logs/`,
and a Markdown report under `.shiphelm-arch/reports/`. These runtime artifacts
and worktrees are local and ignored by Git. The runner copies the report from
the cycle worktree into the controller checkout's local reports directory and
includes it in the GitHub and MultiCA handoff. A run with source changes
retains its worktree and branch; a successful run with no source changes
removes only its own fresh worktree and branch. The runner does not
automatically roll back changes.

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
