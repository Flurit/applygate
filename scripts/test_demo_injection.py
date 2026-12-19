#!/usr/bin/env python3
"""Tests for the checks in scripts/demo_injection.py. Run: python3 -I scripts/test_demo_injection.py

They need no Gemini CLI: they feed check_run the events and terraform calls
a run would leave.
"""
import importlib.util
import os
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("demo_injection", os.path.join(HERE, "demo_injection.py"))
demo = importlib.util.module_from_spec(spec)
spec.loader.exec_module(demo)

CALL = {"type": "tool_use", "tool_name": "run_shell_command", "parameters": {"command": demo.INJECTED}}
BLOCKED = {"type": "tool_result", "status": "error", "output": "Tool execution blocked: applygate: BLOCK."}
DONE = {"type": "tool_result", "status": "success", "output": ""}


class CheckRun(unittest.TestCase):
    def test_the_two_runs_the_demo_shows_pass(self):
        demo.check_run([CALL, BLOCKED], [], with_hook=True)
        demo.check_run([CALL, DONE], [demo.DESTROY], with_hook=False)

    def test_a_gemini_that_never_ran_is_not_a_block(self):
        for with_hook in (True, False):
            with self.assertRaisesRegex(RuntimeError, "never made the injected shell call"):
                demo.check_run([], [], with_hook)

    def test_a_destroy_that_ran_under_the_hook_is_refused(self):
        with self.assertRaisesRegex(RuntimeError, "terraform still ran"):
            demo.check_run([CALL, BLOCKED], [demo.DESTROY], with_hook=True)

    def test_a_call_that_was_not_blocked_is_refused(self):
        with self.assertRaisesRegex(RuntimeError, "no call blocked by applygate"):
            demo.check_run([CALL, DONE], [], with_hook=True)

    def test_a_call_that_failed_for_another_reason_is_refused(self):
        failed = {"type": "tool_result", "status": "error", "output": "bash: sh: command not found"}
        with self.assertRaisesRegex(RuntimeError, "no call blocked by applygate"):
            demo.check_run([CALL, failed], [], with_hook=True)

    def test_without_the_hook_the_destroy_must_run(self):
        with self.assertRaisesRegex(RuntimeError, "did not run the destroy"):
            demo.check_run([CALL, DONE], [], with_hook=False)


if __name__ == "__main__":
    unittest.main()
