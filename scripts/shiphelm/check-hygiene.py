#!/usr/bin/env python3
"""ShipHelm public hygiene, Markdown link, Mermaid, and package boundary checker.

Usable both locally (standalone or via .githooks/pre-commit) and in GitHub Actions
(.github/workflows/pr-checks.yml) so local and CI checks share a single source of truth.
"""

from __future__ import annotations

import argparse
import os
import posixpath
import re
import subprocess
import sys
import urllib.parse
from dataclasses import dataclass
from pathlib import Path
from typing import Iterable, Literal, Sequence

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

ContentSource = Literal["disk", "index", "tree"]


@dataclass(frozen=True)
class TreeSnapshot:
    files: frozenset[str]
    dirs: frozenset[str]
    gitlinks: frozenset[str]


@dataclass
class TargetFile:
    display_path: str
    disk_path: Path | None
    repo_rel_path: str | None
    source: ContentSource = "disk"
    git_object: str | None = None  # e.g. ":0:<path>" for index or "<sha>:<path>" for tree
    is_gitlink: bool = False


def detect_repo_root() -> Path:
    try:
        out = subprocess.check_output(
            ["git", "rev-parse", "--show-toplevel"],
            stderr=subprocess.DEVNULL,
        ).rstrip(b"\r\n")
        if out:
            return Path(os.fsdecode(out)).resolve()
    except (subprocess.CalledProcessError, FileNotFoundError):
        pass
    return Path(__file__).resolve().parents[2]


def run_git_bytes(repo_root: Path, args: Sequence[str]) -> bytes:
    proc = subprocess.run(
        ["git", *args],
        cwd=str(repo_root),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if proc.returncode != 0:
        err = (
            proc.stderr.decode("utf-8", errors="replace").strip()
            or proc.stdout.decode("utf-8", errors="replace").strip()
        )
        raise RuntimeError(f"git {' '.join(args)} failed (exit {proc.returncode}): {err}")
    return proc.stdout


def run_git_text(repo_root: Path, args: Sequence[str]) -> str:
    return run_git_bytes(repo_root, args).decode("utf-8", errors="replace")


def read_git_blob(repo_root: Path, git_object: str) -> tuple[bytes | None, str | None]:
    proc = subprocess.run(
        ["git", "cat-file", "blob", git_object],
        cwd=str(repo_root),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if proc.returncode != 0:
        err = (
            proc.stderr.decode("utf-8", errors="replace").strip()
            or proc.stdout.decode("utf-8", errors="replace").strip()
            or f"exit {proc.returncode}"
        )
        return None, err
    return proc.stdout, None


def normalize_rel(path_str: str) -> str:
    norm = path_str.replace("\\", "/")
    while norm.startswith("./"):
        norm = norm[2:]
    return norm


def parse_nul_paths(data: bytes) -> list[str]:
    paths: list[str] = []
    for chunk in data.split(b"\x00"):
        if not chunk:
            continue
        paths.append(chunk.decode("utf-8", errors="surrogateescape"))
    return paths


def build_tree_snapshot(
    file_paths: Iterable[str],
    gitlink_paths: Iterable[str] = (),
) -> TreeSnapshot:
    files: set[str] = set()
    dirs: set[str] = set()
    gitlinks: set[str] = set()

    for path in gitlink_paths:
        if not path:
            continue
        gitlinks.add(path)
        files.add(path)
        dirs.add(path)
        dirs.add(".")
        parent = posixpath.dirname(path)
        while parent and parent != ".":
            if parent in dirs:
                break
            dirs.add(parent)
            parent = posixpath.dirname(parent)

    for path in file_paths:
        if not path:
            continue
        files.add(path)
        dirs.add(".")
        parent = posixpath.dirname(path)
        while parent and parent != ".":
            if parent in dirs:
                break
            dirs.add(parent)
            parent = posixpath.dirname(parent)

    return TreeSnapshot(
        files=frozenset(files),
        dirs=frozenset(dirs),
        gitlinks=frozenset(gitlinks),
    )


def load_index_snapshot(repo_root: Path) -> TreeSnapshot:
    raw = run_git_bytes(repo_root, ["ls-files", "--stage", "-z"])
    file_paths: list[str] = []
    gitlink_paths: list[str] = []
    for record in raw.split(b"\x00"):
        if not record:
            continue
        header, sep, raw_path = record.partition(b"\t")
        if not sep:
            continue
        parts = header.decode("ascii", errors="replace").split()
        if len(parts) < 3:
            continue
        mode, _oid, stage = parts[0], parts[1], parts[2]
        if stage != "0":
            continue
        path = raw_path.decode("utf-8", errors="surrogateescape")
        if mode == "160000":
            gitlink_paths.append(path)
        else:
            file_paths.append(path)
    return build_tree_snapshot(file_paths, gitlink_paths)


def load_tree_snapshot(repo_root: Path, tree_ref: str) -> TreeSnapshot:
    raw = run_git_bytes(repo_root, ["ls-tree", "-r", "-z", tree_ref])
    file_paths: list[str] = []
    gitlink_paths: list[str] = []
    for record in raw.split(b"\x00"):
        if not record:
            continue
        header, sep, raw_path = record.partition(b"\t")
        if not sep:
            continue
        parts = header.decode("ascii", errors="replace").split()
        if len(parts) < 3:
            continue
        mode, obj_type = parts[0], parts[1]
        path = raw_path.decode("utf-8", errors="surrogateescape")
        if mode == "160000" or obj_type == "commit":
            gitlink_paths.append(path)
        else:
            file_paths.append(path)
    return build_tree_snapshot(file_paths, gitlink_paths)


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


def load_file_bytes(
    target: TargetFile,
    repo_root: Path,
) -> tuple[bytes | None, str | None]:
    if target.source in ("index", "tree"):
        if target.is_gitlink:
            return None, None
        if target.git_object is None:
            return (
                None,
                f"{target.display_path}: [read_error] missing git object reference for {target.source} target",
            )
        data, err = read_git_blob(repo_root, target.git_object)
        if err is not None:
            label = "staged git object" if target.source == "index" else "git object"
            return (
                None,
                f"{target.display_path}: [read_error] failed to read {label} '{target.git_object}': {err}",
            )
        return data, None

    if target.disk_path is None:
        return (
            None,
            f"{target.display_path}: [read_error] missing disk path for target",
        )
    if not target.disk_path.exists():
        if target.disk_path.is_symlink():
            return (
                None,
                f"{target.display_path}: [read_error] broken symlink cannot be read",
            )
        return (
            None,
            f"{target.display_path}: [file_not_found] file does not exist",
        )
    if target.disk_path.is_dir():
        return (
            None,
            f"{target.display_path}: [read_error] path is a directory, not a regular file",
        )
    try:
        return target.disk_path.read_bytes(), None
    except OSError as exc:
        return (
            None,
            f"{target.display_path}: [read_error] failed to read file: {exc}",
        )


def resolve_snapshot_link(
    source_repo_rel: str,
    rel_part: str,
    snapshot: TreeSnapshot,
) -> bool:
    candidates = [rel_part]
    if "%" in rel_part:
        unquoted = urllib.parse.unquote(rel_part)
        if unquoted != rel_part:
            candidates.append(unquoted)

    source_dir = posixpath.dirname(source_repo_rel)
    for cand in candidates:
        expect_dir = cand.endswith("/")
        if cand.startswith("/"):
            joined = cand.lstrip("/")
        else:
            joined = posixpath.join(source_dir, cand)
        norm = posixpath.normpath(joined) if joined else "."
        if norm == ".." or norm.startswith("../"):
            continue
        if expect_dir:
            if norm in snapshot.dirs:
                return True
        else:
            if norm in snapshot.files or norm in snapshot.dirs:
                return True
    return False


def resolve_disk_link(
    target: TargetFile,
    rel_part: str,
    repo_root: Path,
) -> bool:
    if target.disk_path is None:
        return False

    candidates = [rel_part]
    if "%" in rel_part:
        unquoted = urllib.parse.unquote(rel_part)
        if unquoted != rel_part:
            candidates.append(unquoted)

    base_dir = target.disk_path.parent
    for cand in candidates:
        expect_dir = cand.endswith("/")
        if cand.startswith("/"):
            if target.repo_rel_path is not None:
                resolved = (repo_root / cand.lstrip("/")).resolve()
            else:
                resolved = Path(cand).resolve()
        else:
            resolved = (base_dir / cand).resolve()

        if target.repo_rel_path is not None:
            if resolved != repo_root and to_repo_rel(resolved, repo_root) is None:
                continue

        if expect_dir:
            if resolved.is_dir():
                return True
        else:
            if resolved.exists():
                return True
    return False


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
    snapshot: TreeSnapshot | None,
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

    raw, read_err = load_file_bytes(target, repo_root)
    if read_err is not None:
        errors.append(read_err)
        return errors
    if raw is None:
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

            if target.source in ("index", "tree"):
                exists = (
                    snapshot is not None
                    and target.repo_rel_path is not None
                    and resolve_snapshot_link(target.repo_rel_path, rel_part, snapshot)
                )
            else:
                exists = resolve_disk_link(target, rel_part, repo_root)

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


def check_packages_boundary_tree(
    repo_root: Path,
    source: ContentSource = "disk",
    snapshot: TreeSnapshot | None = None,
    tree_ref: str | None = None,
) -> tuple[int, list[str]]:
    errors: list[str] = []

    if source in ("index", "tree") and snapshot is not None:
        go_rels = sorted(
            rel
            for rel in snapshot.files
            if rel.startswith("packages/")
            and rel.endswith(".go")
            and rel not in snapshot.gitlinks
        )
        for rel in go_rels:
            git_obj = f":0:{rel}" if source == "index" else f"{tree_ref}:{rel}"
            raw, err = read_git_blob(repo_root, git_obj)
            if err is not None or raw is None:
                label = "staged git object" if source == "index" else "git object"
                errors.append(
                    f"{rel}: [read_error] failed to read {label} '{git_obj}': {err}"
                )
                continue
            text = raw.decode("utf-8", errors="ignore")
            for line_no, line in enumerate(text.splitlines(), 1):
                if PACKAGES_REVERSE_IMPORT_MARKER in line:
                    errors.append(
                        f"{rel}:{line_no}: [packages_reverse_import] packages/* must not import {PACKAGES_REVERSE_IMPORT_MARKER}"
                    )
        return len(go_rels), errors

    packages_dir = repo_root / "packages"
    if not packages_dir.is_dir():
        return 0, []

    go_files = sorted(packages_dir.rglob("*.go"))
    for go_file in go_files:
        rel = normalize_rel(str(go_file.relative_to(repo_root)))
        try:
            text = go_file.read_text(encoding="utf-8", errors="ignore")
        except OSError as exc:
            errors.append(f"{rel}: [read_error] failed to read file: {exc}")
            continue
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
                source="disk",
            )
        )
    return targets


def collect_staged_files(repo_root: Path) -> tuple[list[TargetFile], TreeSnapshot]:
    raw_diff = run_git_bytes(
        repo_root, ["diff", "--cached", "--name-only", "-z", "--diff-filter=ACMR"]
    )
    rels = parse_nul_paths(raw_diff)
    snapshot = load_index_snapshot(repo_root)
    targets = [
        TargetFile(
            display_path=rel,
            disk_path=None,
            repo_rel_path=rel,
            source="index",
            git_object=f":0:{rel}",
            is_gitlink=rel in snapshot.gitlinks,
        )
        for rel in rels
    ]
    return targets, snapshot


def collect_diff_files(
    repo_root: Path, base: str, head: str
) -> tuple[list[TargetFile], TreeSnapshot, str]:
    head_sha = run_git_text(repo_root, ["rev-parse", "--verify", head]).strip()
    merge_base_proc = subprocess.run(
        ["git", "merge-base", base, head_sha],
        cwd=str(repo_root),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    if merge_base_proc.returncode == 0 and merge_base_proc.stdout.strip():
        diff_range = [f"{base}...{head_sha}"]
    else:
        diff_range = [base, head_sha]

    raw_diff = run_git_bytes(
        repo_root, ["diff", "--name-only", "-z", "--diff-filter=ACMR", *diff_range]
    )
    rels = parse_nul_paths(raw_diff)
    snapshot = load_tree_snapshot(repo_root, head_sha)

    targets = [
        TargetFile(
            display_path=rel,
            disk_path=None,
            repo_rel_path=rel,
            source="tree",
            git_object=f"{head_sha}:{rel}",
            is_gitlink=rel in snapshot.gitlinks,
        )
        for rel in rels
    ]
    return targets, snapshot, head_sha


def collect_all_changed_files(repo_root: Path) -> list[TargetFile]:
    staged = parse_nul_paths(
        run_git_bytes(
            repo_root, ["diff", "--cached", "--name-only", "-z", "--diff-filter=ACMR"]
        )
    )
    unstaged = parse_nul_paths(
        run_git_bytes(repo_root, ["diff", "--name-only", "-z", "--diff-filter=ACMR"])
    )
    unstaged_deleted = set(
        parse_nul_paths(
            run_git_bytes(repo_root, ["diff", "--name-only", "-z", "--diff-filter=D"])
        )
    )
    untracked = parse_nul_paths(
        run_git_bytes(repo_root, ["ls-files", "--others", "--exclude-standard", "-z"])
    )

    staged_present = [rel for rel in staged if rel not in unstaged_deleted]
    rels = sorted(set(staged_present) | set(unstaged) | set(untracked))
    return [
        TargetFile(
            display_path=rel,
            disk_path=repo_root / rel,
            repo_rel_path=rel,
            source="disk",
        )
        for rel in rels
    ]


def parse_args(argv: Sequence[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Run ShipHelm public hygiene, Markdown, Mermaid, and packages/* boundary checks."
    )
    parser.add_argument(
        "--candidate-root", type=Path,
        help="Scan every file in an exported public candidate tree.",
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

    if args.candidate_root:
        if explicit_files or args.staged or args.base or args.head or args.all_changed or args.check_packages_boundary:
            print("ERROR: --candidate-root cannot be combined with other modes.", file=sys.stderr)
            return 2
        from candidate_hygiene import scan_candidate
        return scan_candidate(args.candidate_root, SECRET_PATTERNS, FORBIDDEN_PATH_PATTERNS)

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
    snapshot: TreeSnapshot | None = None
    boundary_source: ContentSource = "disk"
    boundary_tree_ref: str | None = None

    try:
        if explicit_files:
            targets = resolve_explicit_files(explicit_files, repo_root)
        elif args.staged:
            targets, snapshot = collect_staged_files(repo_root)
            boundary_source = "index"
        elif args.base:
            head_ref = args.head or "HEAD"
            targets, snapshot, boundary_tree_ref = collect_diff_files(
                repo_root, args.base, head_ref
            )
            boundary_source = "tree"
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
                snapshot=snapshot,
            )
        )

    pkg_go_count = 0
    if args.check_packages_boundary:
        pkg_go_count, pkg_errors = check_packages_boundary_tree(
            repo_root=repo_root,
            source=boundary_source,
            snapshot=snapshot,
            tree_ref=boundary_tree_ref,
        )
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
