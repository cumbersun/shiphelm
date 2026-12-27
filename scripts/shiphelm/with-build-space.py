#!/usr/bin/env python3
"""Run a local build with shared cache storage and a disk-space check."""

import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys

GIB = 1024**3
MIN_FREE = 3 * GIB // 2
DATA = Path("/data")


def available(path):
    usage = os.statvfs(path)
    return usage.f_bavail * usage.f_frsize


def reclaim(command, **kwargs):
    print(f"磁盘空间不足，执行 {' '.join(command)}", file=sys.stderr, flush=True)
    subprocess.run(command, check=False, **kwargs)


def clean_if_needed(cache, cache_env):
    if available(cache) < MIN_FREE and shutil.which("go"):
        reclaim(["go", "clean", "-cache"], cwd="/", env=cache_env | {"GOTOOLCHAIN": "local"})

    # Use the local daemon even when a remote Docker context is selected.
    if available(DATA) < MIN_FREE and shutil.which("docker"):
        docker_env = os.environ.copy()
        docker_env.pop("DOCKER_CONTEXT", None)
        docker = ["docker", "--host", "unix:///var/run/docker.sock"]
        info = subprocess.run(
            docker + ["info", "--format", "{{.DockerRootDir}}"],
            env=docker_env, capture_output=True, text=True, check=False,
        )
        docker_root = Path(info.stdout.strip())
        if info.returncode == 0 and docker_root.is_absolute() and DATA in docker_root.parents:
            reclaim(docker + ["builder", "prune", "--force"], env=docker_env)


def guarded_build(command):
    import fcntl

    cache = Path("/var/tmp") / f"shiphelm-build-{os.getuid()}"
    cache.mkdir(mode=0o700, exist_ok=True)
    lock = os.open(cache, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        metadata = os.fstat(lock)
        if metadata.st_uid != os.getuid() or stat.S_IMODE(metadata.st_mode) != 0o700:
            raise OSError(f"构建缓存目录必须由当前用户独占（权限 0700）: {cache}")

        cache_env = os.environ | {"GOCACHE": str(cache / "go-cache")}
        build_env = cache_env | {"GOCACHE": os.getenv("GOCACHE") or cache_env["GOCACHE"]}
        fcntl.flock(lock, fcntl.LOCK_SH)
        disks = (DATA, cache)
        if any(available(path) < MIN_FREE for path in disks):
            # Release before taking the exclusive lock so parallel callers cannot deadlock.
            fcntl.flock(lock, fcntl.LOCK_UN)
            fcntl.flock(lock, fcntl.LOCK_EX)
            clean_if_needed(cache, cache_env)
            fcntl.flock(lock, fcntl.LOCK_SH)

        for path in disks:
            free = available(path)
            if free < MIN_FREE:
                print(f"{path} 仅剩 {free / GIB:.2f} GiB，低于 {MIN_FREE / GIB:g} GiB，已停止构建。", file=sys.stderr)
                return 1

        return subprocess.run(command, env=build_env, check=False).returncode
    finally:
        os.close(lock)


def main():
    command = sys.argv[1:]
    if not command:
        print("用法: with-build-space.py <构建命令> [参数 ...]", file=sys.stderr)
        return 2

    if Path.home().is_relative_to("/data/home") and DATA.is_mount():
        return guarded_build(command)

    os.execvp(command[0], command)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except OSError as error:
        print(f"构建空间检查失败: {error}", file=sys.stderr)
        sys.exit(1)
