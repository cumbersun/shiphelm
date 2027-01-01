#!/usr/bin/env python3
"""Static and docker-compose-config verification for default vs local-inner topology."""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_COMPOSE = REPO_ROOT / "docker-compose.yml"
OVERLAY_COMPOSE = REPO_ROOT / "deploy/local-inner/docker-compose.yml"
LOCAL_INNER_NGINX = REPO_ROOT / "deploy/local-inner/nginx.conf"
FRONTEND_NGINX = REPO_ROOT / "apps/frontend/nginx.conf"

SYNTHETIC_ENV = {
    "POSTGRES_PASSWORD": "synthetic-check-password",
    "SHIPHELM_JWT_SECRET": "synthetic-check-jwt-secret-32bytes",
}


def render_compose(files: list[Path]) -> dict:
    cmd = ["docker", "compose", "--env-file", "/dev/null"]
    for f in files:
        cmd.extend(["-f", str(f)])
    cmd.extend(["config", "--format", "json"])
    env = os.environ.copy()
    env.update(SYNTHETIC_ENV)
    proc = subprocess.run(cmd, cwd=REPO_ROOT, env=env, capture_output=True, text=True)
    if proc.returncode != 0:
        raise RuntimeError(f"command failed ({proc.returncode}): {' '.join(cmd)}\n{proc.stderr}")
    return json.loads(proc.stdout)


def check_default_compose() -> None:
    cfg = render_compose([DEFAULT_COMPOSE])
    services = cfg.get("services", {})
    assert "inner-proxy" not in services, "default compose must not define inner-proxy"
    for svc_name, svc in services.items():
        for port in svc.get("ports") or []:
            published = str(port.get("published", ""))
            target = str(port.get("target", ""))
            assert published not in {"9580", "19580"} and target not in {"9580", "19580"}, (
                f"default compose service {svc_name} must not publish Inner port: {port}"
            )
    api_ports = services["api"].get("ports") or []
    assert any(str(p.get("published")) == "3460" and str(p.get("target")) == "3460" for p in api_ports), (
        f"default compose api must publish Outer 3460: {api_ports}"
    )


def check_overlay_compose() -> None:
    cfg = render_compose([DEFAULT_COMPOSE, OVERLAY_COMPOSE])
    services = cfg.get("services", {})
    assert "inner-proxy" in services, "local-inner overlay must define inner-proxy"

    api_ports = services["api"].get("ports") or []
    inner_ports = [p for p in api_ports if str(p.get("published")) == "9580"]
    assert len(inner_ports) == 1, f"expected exactly one published 9580 mapping on api, got: {api_ports}"
    p = inner_ports[0]
    assert p.get("host_ip") == "127.0.0.1", f"9580 must bind strictly to 127.0.0.1, got: {p}"
    assert str(p.get("target")) == "19580", f"9580 must target inner-proxy 19580 (not 9580), got: {p}"

    proxy = services["inner-proxy"]
    assert proxy.get("network_mode") == "service:api", f"inner-proxy must share api netns, got: {proxy}"
    assert not proxy.get("ports"), f"inner-proxy must not declare its own ports: {proxy}"
    volumes = proxy.get("volumes") or []
    assert any(
        Path(v.get("source", "")).resolve() == LOCAL_INNER_NGINX.resolve()
        and v.get("target") == "/etc/nginx/conf.d/default.conf"
        and v.get("read_only") is True
        for v in volumes
    ), f"inner-proxy must mount {LOCAL_INNER_NGINX} read-only: {volumes}"


def check_nginx_configs() -> None:
    web_nginx = FRONTEND_NGINX.read_text(encoding="utf-8")
    assert "/internal/" not in web_nginx, "apps/frontend/nginx.conf must not proxy /internal/"
    assert ":9580" not in web_nginx and ":19580" not in web_nginx, (
        "apps/frontend/nginx.conf must not reference Inner port 9580/19580"
    )

    inner_nginx = LOCAL_INNER_NGINX.read_text(encoding="utf-8")
    required_snippets = [
        "listen 19580;",
        r'if ($http_host !~* "^(127\.0\.0\.1|localhost|\[::1\]):9580$")',
        "location ~ ^/internal/v1/tasks/[^/]+$",
        "location ~ ^/internal/v1/tasks/[^/]+/(status|result)$",
        "location ~ ^/internal/v1/skills/[^/]+/content$",
        "location = /internal/v1/local-gateways/bind",
        "location = /internal/v1/local-gateways/ws",
        "location = /internal/v1/gateway/config",
        "location = /internal/v1/gateway/version/latest",
        "proxy_pass http://127.0.0.1:9580;",
        "proxy_set_header Upgrade $http_upgrade;",
        "proxy_set_header Connection $connection_upgrade;",
    ]
    for snippet in required_snippets:
        assert snippet in inner_nginx, f"missing required snippet in {LOCAL_INNER_NGINX}: {snippet}"
    assert re.search(r"location\s+/\s*\{\s*return\s+403;\s*\}", inner_nginx), (
        f"missing default deny location / {{ return 403; }} in {LOCAL_INNER_NGINX}"
    )


def main() -> int:
    check_default_compose()
    check_overlay_compose()
    check_nginx_configs()
    print("OK: default compose isolates Inner; local-inner overlay and nginx allowlist verified.")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except AssertionError as exc:
        print(f"FAIL: {exc}", file=sys.stderr)
        raise SystemExit(1)
