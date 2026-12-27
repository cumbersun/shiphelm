#!/usr/bin/env python3
"""
极简 HTTP 触发服务：Cloudflare Worker POST 到这里，执行 dispatch.py apply（0-Token）。
仅监听本机 0.0.0.0，依赖 instabox 端口发布对外暴露。
"""
from __future__ import annotations

import http.server
import json
import os
import subprocess
import sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
DISPATCH_PY = SCRIPT_DIR / "dispatch.py"
WEBHOOK_TOKEN = os.environ.get("SHIPHELM_DISPATCH_WEBHOOK_TOKEN", "")
PORT = int(os.environ.get("SHIPHELM_DISPATCH_PORT", "8080"))


class Handler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path != "/dispatch":
            self._send(404, {"ok": False, "error": "not found"})
            return

        if WEBHOOK_TOKEN:
            auth = self.headers.get("Authorization", "")
            if auth != f"Bearer {WEBHOOK_TOKEN}":
                self._send(401, {"ok": False, "error": "unauthorized"})
                return

        length = int(self.headers.get("Content-Length", 0))
        _ = self.rfile.read(length) if length else b""

        try:
            proc = subprocess.run(
                [sys.executable, str(DISPATCH_PY), "apply", "--json"],
                capture_output=True,
                text=True,
                timeout=600,
            )
            result = {
                "ok": proc.returncode == 0,
                "returncode": proc.returncode,
                "stdout": proc.stdout,
                "stderr": proc.stderr,
            }
            status = 200 if proc.returncode == 0 else 500
        except subprocess.TimeoutExpired:
            result = {"ok": False, "error": "timeout"}
            status = 504
        except Exception as exc:
            result = {"ok": False, "error": str(exc)}
            status = 500

        self._send(status, result)

    def _send(self, status: int, payload: dict):
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, fmt, *args):
        pass


def main():
    server = http.server.HTTPServer(("0.0.0.0", PORT), Handler)
    print(f"dispatch-webhook listening on 0.0.0.0:{PORT}")
    server.serve_forever()


if __name__ == "__main__":
    main()
