# Architecture evolution cycle

The architecture optimizer currently supports one manually started, bounded
cycle on a clean `arch/*` branch based on `origin/main`:

```bash
python3 scripts/shiphelm/arch_evolve.py run
python3 scripts/shiphelm/arch_evolve.py status
```

Run it from an interactive terminal. The runner refuses non-TTY execution and
uses OpenCode's interactive mode so Shell commands require approval. The agent
can read and edit repository files, but it does not push branches, create or
merge PRs, or write GitHub/MultiCA issues. Review and publish the resulting
branch through the existing Worker → Verifier → AutoMerge flow.

The runner uses an exclusive file lock and requires a clean branch named
`arch/*` whose history contains the current `origin/main`. It records the
baseline and run state under `.shiphelm-arch/state/`, logs under
`.shiphelm-arch/logs/`, and keeps a Markdown report under
`.shiphelm-arch/reports/`. State and logs are local and ignored by Git; reports
can be committed with the reviewed branch.

The agent may finish a cycle without changing code when it finds no useful,
low-risk candidate. It records the candidate evidence and package checks in the
report. The current runner does not perform automatic rollback and does not
install periodic or event-triggered execution. Those features need isolated
run worktrees and a reviewed rollback/trigger policy; they are tracked in
[Issue #97](https://github.com/cumbersun/shiphelm/issues/97).

The runner unit tests are run in PR CI from `scripts/shiphelm/` with:

```bash
python3 -W error -m unittest test_arch_evolve.py
```
