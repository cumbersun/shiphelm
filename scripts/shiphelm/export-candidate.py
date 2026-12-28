#!/usr/bin/env python3
"""Export explicitly reviewed Git blobs into a new local directory."""

import argparse
import os
from pathlib import Path
import re
import shutil
import subprocess


REGULAR_MODES = {b"100644": 0o644, b"100755": 0o755}


def git(repo, *args, stdout=subprocess.PIPE):
    return subprocess.run(
        ["git", "--no-replace-objects", "-C", str(repo), *args],
        check=True, stdout=stdout,
    ).stdout


def reviewed_paths(manifest, commit):
    header, *paths = manifest.read_text(encoding="utf-8").split("\n")
    if header != f"commit {commit}":
        raise ValueError("manifest header must identify the selected commit")
    if paths and paths[-1] == "":
        paths.pop()
    if not paths:
        raise ValueError("manifest must include at least one file")

    seen = set()
    for path in paths:
        parts = path.split("/")
        if (
            any(part.rstrip(" .").casefold() in {"", ".git", "git~1"} for part in parts)
            or "\\" in path
            or ":" in path
            or any(ord(character) < 32 or ord(character) == 127 for character in path)
        ):
            raise ValueError(f"invalid manifest path: {path!r}")
        if path in seen:
            raise ValueError(f"duplicate manifest path: {path!r}")
        seen.add(path)
    return sorted(seen)


def tree_files(repo, commit):
    files = {}
    for entry in git(repo, "ls-tree", "-rz", "--full-tree", commit).split(b"\0"):
        if entry:
            metadata, path = entry.split(b"\t", 1)
            mode, kind, oid = metadata.split()
            if kind == b"blob" and mode in REGULAR_MODES:
                files[path] = (REGULAR_MODES[mode], oid.decode("ascii"))
    return files


def export(repo, commit, manifest, destination, *, path_list=False):
    if not re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", commit):
        raise ValueError("commit must be a full lowercase Git object ID")
    if git(repo, "cat-file", "-t", commit) != b"commit\n":
        raise ValueError("object must be a commit")

    if path_list:
        # The repository manifest is a maintained path list, independent of the
        # selected commit. Reuse the strict validation for reviewed manifests.
        import tempfile
        with tempfile.TemporaryDirectory() as temp:
            checked = Path(temp) / "manifest"
            checked.write_text(f"commit {commit}\n" + manifest.read_text(encoding="utf-8"), encoding="utf-8")
            paths = reviewed_paths(checked, commit)
    else:
        paths = reviewed_paths(manifest, commit)
    files = tree_files(repo, commit)
    for path in paths:
        if path.encode("utf-8") not in files:
            raise ValueError(f"path is not a tracked regular file in the commit: {path!r}")

    destination.mkdir(mode=0o700)
    try:
        for path in paths:
            target = destination / path
            mode, oid = files[path.encode("utf-8")]
            target.parent.mkdir(parents=True, exist_ok=True)
            with target.open("xb") as output:
                git(repo, "cat-file", "blob", oid, stdout=output)
            target.chmod(mode)
    except BaseException:
        shutil.rmtree(destination)
        raise

    print(f"Exported {len(paths)} files from {commit} to {destination}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path)
    parser.add_argument("--commit")
    parser.add_argument("--manifest", type=Path)
    parser.add_argument("--destination", type=Path)
    parser.add_argument("--output", type=Path, help="Export HEAD using the maintained candidate path list")
    args = parser.parse_args()

    try:
        if args.output:
            if any((args.repo, args.commit, args.manifest, args.destination)):
                parser.error("--output cannot be combined with explicit export options")
            repo = Path(__file__).resolve().parents[2]
            commit = git(repo, "rev-parse", "--verify", "HEAD^{commit}").decode().strip()
            export(repo, commit, repo / "scripts/shiphelm/candidate-paths.txt", args.output, path_list=True)
        else:
            if not all((args.repo, args.commit, args.manifest, args.destination)):
                parser.error("provide --output or all of --repo, --commit, --manifest and --destination")
            export(args.repo, args.commit, args.manifest, args.destination)
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"export failed: {error}\n")


if __name__ == "__main__":
    main()
