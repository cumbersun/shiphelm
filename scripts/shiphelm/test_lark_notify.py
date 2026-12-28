#!/usr/bin/env python3
"""Unit tests for structured Lark notification rendering."""

from __future__ import annotations

import importlib.util
import pathlib
import unittest
from zoneinfo import ZoneInfo

SCRIPT = pathlib.Path(__file__).with_name("lark-notify.py")
SPEC = importlib.util.spec_from_file_location("lark_notify", SCRIPT)
assert SPEC and SPEC.loader
lark_notify = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(lark_notify)


class RenderEventTests(unittest.TestCase):
    def test_blocked_prefers_issue_body_structured_reason_and_action(self) -> None:
        message = lark_notify.render_event(
            {
                "type": "blocked",
                "time": "2026-12-27T12:00:00Z",
                "issue_number": 47,
                "title": "blocked task",
                "body": "## 阻塞原因\n等上游依赖合并\nNEEDS_HUMAN: 请确认是否调整计划",
                "comments": [{"body": "BLOCKER: 评论中的旧原因"}],
            },
            ZoneInfo("UTC"),
        )
        self.assertIn("原因摘要: 等上游依赖合并", message)
        self.assertIn("需要补充/决定: 请确认是否调整计划", message)
        self.assertNotIn("评论中的旧原因", message)
        self.assertIn("发生变化: 进入阻塞\n", message)
        self.assertNotIn("(task-blocked)", message)
        self.assertNotIn("（task-blocked）", message)

    def test_blocked_falls_back_to_latest_comment_when_body_has_no_fields(self) -> None:
        message = lark_notify.render_event(
            {
                "type": "blocked",
                "time": "2026-12-27T12:00:00Z",
                "issue_number": 47,
                "body": "No structured reason",
                "comments": [
                    {"body": "BLOCKER: old reason\nNEEDS_HUMAN: old action"},
                    {"body": "BLOCKER: current reason\nNEEDS_HUMAN: current action"},
                ],
            },
            ZoneInfo("UTC"),
        )
        self.assertIn("原因摘要: current reason", message)
        self.assertIn("需要补充/决定: current action", message)

    def test_empty_dispatch_renders_reason_and_issue_link(self) -> None:
        message = lark_notify.render_event(
            {
                "type": "empty_dispatch",
                "time": "2026-12-27T12:00:00Z",
                "issue_number": 47,
                "issue_title": "blocked task",
                "reason": "等待上游依赖",
            },
            ZoneInfo("UTC"),
        )
        self.assertIn("当前没有可分派任务", message)
        self.assertIn("拦截原因: 等待上游依赖", message)
        self.assertIn("https://github.com/cumbersun/shiphelm/issues/47", message)


if __name__ == "__main__":
    unittest.main()
