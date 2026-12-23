#!/usr/bin/env python3
"""ShipHelm public hygiene, Markdown link, Mermaid, and package boundary checker.

Usable both locally (standalone or via .githooks/pre-commit) and in GitHub Actions
(.github/workflows/pr-checks.yml) so local and CI checks share a single source of truth.
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Iterable, Sequence

SECRET_PATTERNS: list[tuple[str, re.Pattern[str]]] = [
    ("multica_webhook_token", re.compile(r"awt_[A-Za-z0-9_-]{10,}")),
    ("multica_api_token", re.compile(r"\bmat_[A-Za-z0-9_-]{16,}\b")),
    (
        "github_token",
        re.compile(r"\b(?:ghp|gho|ghu|ghs|github_pat)_[A-Za-z0-9_]{10,}\b"),
    ),
    ("instabox_api_key", re.compile(r"\bibk_[A-Za-z0-9_-]{10,}\b")),
    ("private_key", re.compile(r"BEGIN [A-Z ]*PRIVATE KEY")),
    ("instabox_machine_id", re.compile(r"\bm_[a-z0-9]{18,}\b")),
    ("aws_access_key_id", re.compile(r"\bAKIA[0-9A-Z]{16}\b")),
]

FORBIDDEN_PATH_PATTERNS: list[tuple[str, re.Pattern[str]]] = [
    ("forbidden_artifact_path", re.compile(r"^publish-artifacts/")),
    ("forbidden_artifact_path", re.compile(r"^apps/local-gateway/local-gateway$")),
]

PACKAGES_REVERSE_IMPORT_MARKER = "gateai_aicp/apps/"
MARKDOWN_LINK_RE = re.compile(r"\[[^\]]+\]\(([^)]+)\)")
URI_SCHEME_RE = re.compile(r"^[A-Za-z][A-Za-z0-9+.-]*:")
MERMAID_BLOCK_RE = re.compile(r"```mermaid[ \t]*\r?\n(.*?)```", re.DOTALL)
FENCED_CODE_RE = re.compile(r"```[^\n]*\r?\n.*?```", re.DOTALL)
INLINE_CODE_RE = re.compile(r"`[^`\n]+`")


@dataclass
class TargetFile:
    display_path: str
    disk_path: Path | None
    repo_rel_path: str | None
    git_object: str | None = None  # e.g. ":path" for staged or "<ref>:path"


def detect_repo_root() -> Path:
    try:
        out = subprocess.check_output(
            ["git", "rev-parse", "--show-toplevel"],
            stderr=subprocess.DEVNULL,
            text=True,
        ).strip()
        if out:
            return Path(out).resolve()
    except (subprocess.CalledProcessError, FileNotFoundError):
        pass
    return Path(__file__).resolve().parents[2]


def run_git(repo_root: Path, args: Sequence[str]) -> str:
    proc = subprocess.run(
        ["git", *args],
        cwd=str(repo_root),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    if proc.returncode != 0:
        err = proc.stderr.strip() or proc.stdout.strip()
        raise RuntimeError(f"git {' '.join(args)} failed (exit {proc.returncode}): {err}")
    return proc.stdout


def run_git_bytes(repo_root: Path, args: Sequence[str]) -> bytes | None:
    proc = subprocess.run(
        ["git", *args],
        cwd=str(repo_root),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if proc.returncode != 0:
        return None
    return proc.stdout


def normalize_rel(path_str: str) -> str:
    norm = path_str.replace("\\", "/")
    while norm.startswith("./"):
        norm = norm[2:]
    return norm


def to_repo_rel(path: Path, repo_root: Path) -> str | None:
    try:
        return normalize_rel(str(path.resolve().relative_to(repo_root)))
    except ValueError:
        return None


def mask_preserving_newlines(text: str, pattern: re.Pattern[str]) -> str:
    def _repl(match: re.Match[str]) -> str:
        return "".join("\n" if ch == "\n" else " " for ch in match.group(0))

    return pattern.sub(_repl, text)


def line_number_at(text: str, offset: int) -> int:
    return text.count("\n", 0, offset) + 1


def load_file_bytes(target: TargetFile, repo_root: Path) -> bytes | None:
    if target.git_object is not None:
        data = run_git_bytes(repo_root, ["show", target.git_object])
        if data is not None:
            return data
    if target.disk_path is not None and target.disk_path.is_file():
        return target.disk_path.read_bytes()
    return None


def is_packages_go_file(target: TargetFile) -> bool:
    candidate = target.repo_rel_path or normalize_rel(target.display_path)
    if not candidate.endswith(".go"):
        return False
    if target.repo_rel_path is not None:
        return target.repo_rel_path.startswith("packages/")
    return candidate.startswith("packages/") or "/packages/" in candidate


def check_target_file(
    target: TargetFile,
    repo_root: Path,
    staged_rel_paths: set[str],
    require_exists: bool,
) -> list[str]:
    errors: list[str] = []

    # 1. Forbidden artifact path check
    path_for_forbidden = target.repo_rel_path
    if path_for_forbidden is None and not os.path.isabs(target.display_path):
        path_for_forbidden = normalize_rel(target.display_path)
    if path_for_forbidden is not None:
        for rule_name, pat in FORBIDDEN_PATH_PATTERNS:
            if pat.search(path_for_forbidden):
                errors.append(
                    f"{target.display_path}: [{rule_name}] forbidden artifact path"
                )

    raw = load_file_bytes(target, repo_root)
    if raw is None:
        if require_exists:
            errors.append(f"{target.display_path}: [file_not_found] file does not exist")
        return errors

    # Skip binary content for text-based checks
    if b"\x00" in raw:
        return errors

    text = raw.decode("utf-8", errors="ignore")

    # 2. Sensitive credentials & internal secret patterns
    for line_no, line in enumerate(text.splitlines(), 1):
        for rule_name, pat in SECRET_PATTERNS:
            if pat.search(line):
                errors.append(
                    f"{target.display_path}:{line_no}: [{rule_name}] matched sensitive pattern"
                )

    # 3. Markdown relative links & Mermaid <br> check
    lower_path = target.display_path.lower()
    if lower_path.endswith(".md") or lower_path.endswith(".markdown"):
        base_dir = (
            target.disk_path.parent
            if target.disk_path is not None
            else (repo_root / Path(target.display_path).parent)
        )

        # Mask fenced code blocks and inline code spans before checking Markdown links
        masked_text = mask_preserving_newlines(text, FENCED_CODE_RE)
        masked_text = mask_preserving_newlines(masked_text, INLINE_CODE_RE)

        for match in MARKDOWN_LINK_RE.finditer(masked_text):
            raw_link = match.group(1).strip()
            if not raw_link:
                continue
            if raw_link.startswith("<") and ">" in raw_link:
                link_part = raw_link[1 : raw_link.index(">")].strip()
            else:
                link_part = raw_link.split()[0]

            if not link_part or link_part.startswith("#") or URI_SCHEME_RE.match(link_part):
                continue

            rel_part = link_part.split("#", 1)[0].split("?", 1)[0]
            if not rel_part:
                continue

            resolved = (base_dir / rel_part).resolve()
            exists = resolved.exists()
            if not exists and staged_rel_paths:
                resolved_rel = to_repo_rel(resolved, repo_root)
                if resolved_rel is not None and resolved_rel in staged_rel_paths:
                    exists = True
            if not exists:
                line_no = line_number_at(masked_text, match.start())
                errors.append(
                    f"{target.display_path}:{line_no}: [broken_markdown_link] broken relative link -> {link_part}"
                )

        for idx, match in enumerate(MERMAID_BLOCK_RE.finditer(text), 1):
            block = match.group(1)
            if "<br" in block.lower():
                line_no = line_number_at(text, match.start())
                errors.append(
                    f"{target.display_path}:{line_no}: [mermaid_html_br] mermaid block {idx} contains HTML <br> tag"
                )

    # 4. packages/* reverse dependency boundary check
    if is_packages_go_file(target):
        for line_no, line in enumerate(text.splitlines(), 1):
            if PACKAGES_REVERSE_IMPORT_MARKER in line:
                errors.append(
                    f"{target.display_path}:{line_no}: [packages_reverse_import] packages/* must not import {PACKAGES_REVERSE_IMPORT_MARKER}"
                )

    return errors


def check_packages_boundary_tree(repo_root: Path) -> tuple[int, list[str]]:
    packages_dir = repo_root / "packages"
    if not packages_dir.is_dir():
        return 0, []

    go_files = sorted(packages_dir.rglob("*.go"))
    errors: list[str] = []
    for go_file in go_files:
        rel = normalize_rel(str(go_file.relative_to(repo_root)))
        text = go_file.read_text(encoding="utf-8", errors="ignore")
        for line_no, line in enumerate(text.splitlines(), 1):
            if PACKAGES_REVERSE_IMPORT_MARKER in line:
                errors.append(
                    f"{rel}:{line_no}: [packages_reverse_import] packages/* must not import {PACKAGES_REVERSE_IMPORT_MARKER}"
                )
    return len(go_files), errors


def resolve_explicit_files(paths: Iterable[str], repo_root: Path) -> list[TargetFile]:
    cwd = Path.cwd()
    targets: list[TargetFile] = []
    seen: set[str] = set()
    for raw in paths:
        if not raw or raw in seen:
            continue
        seen.add(raw)
        p = Path(raw)
        if p.is_absolute():
            disk_path = p
            repo_rel = to_repo_rel(p, repo_root)
            display = repo_rel if repo_rel is not None else str(p)
        else:
            cwd_candidate = cwd / p
            repo_candidate = repo_root / p
            if cwd_candidate.exists():
                disk_path = cwd_candidate.resolve()
                repo_rel = to_repo_rel(disk_path, repo_root)
                display = repo_rel if repo_rel is not None else raw
            elif repo_candidate.exists():
                disk_path = repo_candidate.resolve()
                repo_rel = to_repo_rel(disk_path, repo_root)
                display = repo_rel if repo_rel is not None else raw
            else:
                disk_path = cwd_candidate
                repo_rel = to_repo_rel(disk_path, repo_root)
                display = normalize_rel(raw)
        targets.append(
            TargetFile(
                display_path=display,
                disk_path=disk_path,
                repo_rel_path=repo_rel,
            )
        )
    return targets


def collect_staged_files(repo_root: Path) -> tuple[list[TargetFile], set[str]]:
    out = run_git(repo_root, ["diff", "--cached", "--name-only", "--diff-filter=ACMR"])
    rels = [normalize_rel(line.strip()) for line in out.splitlines() if line.strip()]
    targets = [
        TargetFile(
            display_path=rel,
            disk_path=repo_root / rel,
            repo_rel_path=rel,
            git_object=f":{rel}",
        )
        for rel in rels
    ]
    return targets, set(rels)


def collect_diff_files(repo_root: Path, base: str, head: str) -> list[TargetFile]:
    merge_base_proc = subprocess.run(
        ["git", "merge-base", base, head],
        cwd=str(repo_root),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    if merge_base_proc.returncode == 0 and merge_base_proc.stdout.strip():
        diff_range = [f"{base}...{head}"]
    else:
        diff_range = [base, head]

    out = run_git(
        repo_root, ["diff", "--name-only", "--diff-filter=ACMR", *diff_range]
    )
    rels = [normalize_rel(line.strip()) for line in out.splitlines() if line.strip()]

    head_sha = run_git(repo_root, ["rev-parse", head]).strip()
    current_head_sha = run_git(repo_root, ["rev-parse", "HEAD"]).strip()
    use_git_object = head_sha != current_head_sha

    return [
        TargetFile(
            display_path=rel,
            disk_path=repo_root / rel,
            repo_rel_path=rel,
            git_object=f"{head}:{rel}" if use_git_object else None,
        )
        for rel in rels
    ]


def collect_all_changed_files(repo_root: Path) -> list[TargetFile]:
    staged = run_git(repo_root, ["diff", "--cached", "--name-only", "--diff-filter=ACMR"])
    unstaged = run_git(repo_root, ["diff", "--name-only", "--diff-filter=ACMR"])
    untracked = run_git(repo_root, ["ls-files", "--others", "--exclude-standard"])

    rels = sorted(
        {
            normalize_rel(line.strip())
            for chunk in (staged, unstaged, untracked)
            for line in chunk.splitlines()
            if line.strip()
        }
    )
    return [
        TargetFile(
            display_path=rel,
            disk_path=repo_root / rel,
            repo_rel_path=rel,
        )
        for rel in rels
    ]


def parse_args(argv: Sequence[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Run ShipHelm public hygiene, Markdown, Mermaid, and packages/* boundary checks."
    )
    parser.add_argument(
        "--files",
        nargs="+",
        action="extend",
        default=[],
        metavar="FILE",
        help="Explicit list of files to check (repo-relative or absolute paths).",
    )
    parser.add_argument(
        "--staged",
        action="store_true",
        help="Check files currently staged in the Git index.",
    )
    parser.add_argument(
        "--base",
        metavar="REF",
        help="Base Git ref/SHA for diff mode (use with --head, which defaults to HEAD).",
    )
    parser.add_argument(
        "--head",
        metavar="REF",
        help="Head Git ref/SHA for diff mode (defaults to HEAD when --base is set).",
    )
    parser.add_argument(
        "--all-changed",
        action="store_true",
        help="Check staged, unstaged modified, and untracked non-ignored files.",
    )
    parser.add_argument(
        "--check-packages-boundary",
        action="store_true",
        help="Scan all packages/**/*.go files for forbidden reverse imports of apps/*.",
    )
    parser.add_argument(
        "positional_files",
        nargs="*",
        help="Optional positional file paths to check (same as --files).",
    )
    return parser.parse_args(argv)


def main(argv: Sequence[str]) -> int:
    args = parse_args(argv)
    explicit_files = [*args.files, *args.positional_files]

    if args.head and not args.base:
        print("ERROR: --head requires --base.", file=sys.stderr)
        return 2

    modes_selected = sum(
        bool(x)
        for x in (explicit_files, args.staged, args.base, args.all_changed)
    )
    if modes_selected > 1:
        print(
            "ERROR: choose only one file-selection mode among --files, --staged, --base/--head, and --all-changed.",
            file=sys.stderr,
        )
        return 2

    repo_root = detect_repo_root()
    targets: list[TargetFile] = []
    staged_rel_paths: set[str] = set()
    require_exists = False

    try:
        if explicit_files:
            targets = resolve_explicit_files(explicit_files, repo_root)
            require_exists = True
        elif args.staged:
            targets, staged_rel_paths = collect_staged_files(repo_root)
        elif args.base:
            head_ref = args.head or "HEAD"
            targets = collect_diff_files(repo_root, args.base, head_ref)
        elif args.all_changed or not args.check_packages_boundary:
            targets = collect_all_changed_files(repo_root)
    except RuntimeError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 2

    errors: list[str] = []
    for target in targets:
        errors.extend(
            check_target_file(
                target=target,
                repo_root=repo_root,
                staged_rel_paths=staged_rel_paths,
                require_exists=require_exists,
            )
        )

    pkg_go_count = 0
    if args.check_packages_boundary:
        pkg_go_count, pkg_errors = check_packages_boundary_tree(repo_root)
        # Avoid duplicate lines if a packages/*.go file was also in targets
        existing = set(errors)
        for err in pkg_errors:
            if err not in existing:
                errors.append(err)
                existing.add(err)

    if errors:
        print(f"HYGIENE CHECK FAILED ({len(errors)} issue(s)):")
        for err in errors:
            print(f"  - {err}")
        return 1

    parts: list[str] = []
    if targets or not args.check_packages_boundary:
        parts.append(f"{len(targets)} file(s)")
    if args.check_packages_boundary:
        parts.append(f"{pkg_go_count} packages/*.go file(s) boundary check")
    print(f"Hygiene check passed ({', '.join(parts)}).")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
