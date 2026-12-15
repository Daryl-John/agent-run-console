import copy
import unittest

import smoke


def make_run(failed=False):
    err = "crm-demo timed out after 1.0 s" if failed else None
    steps = [
        {"seq": 1, "kind": "tool", "name": "get_customer", "error": err, "latency_ms": 5},
        {"seq": 2, "kind": "tool", "name": "eval_check", "error": "tool errors" if failed else ""},
    ]
    return {
        "id": "r1",
        "status": "failed" if failed else "passed",
        "eval_result": "fail" if failed else "pass",
        "ended_at": "2026-01-01T00:00:00Z",
        "steps": steps,
    }


class DiffRunsTest(unittest.TestCase):
    def test_identical_passed(self):
        self.assertIsNone(smoke.diff_runs(make_run(), make_run()))

    def test_identical_failed_with_errors(self):
        self.assertIsNone(smoke.diff_runs(make_run(True), make_run(True)))

    def test_status_differs(self):
        after = make_run(True)
        after["status"] = "passed"
        self.assertEqual(smoke.diff_runs(make_run(True), after), "status before='failed' after='passed'")

    def test_eval_result_differs(self):
        after = make_run()
        after["eval_result"] = ""
        self.assertIn("eval_result", smoke.diff_runs(make_run(), after))

    def test_step_error_differs(self):
        after = make_run(True)
        after["steps"][0]["error"] = ""
        self.assertEqual(smoke.diff_runs(make_run(True), after),
                         "step 0 error before='crm-demo timed out after 1.0 s' after=''")

    def test_step_count_differs(self):
        after = make_run()
        after["steps"].pop()
        self.assertIn("step count", smoke.diff_runs(make_run(), after))

    def test_volatile_fields_ignored(self):
        after = make_run()
        after["ended_at"] = "2027-01-01T00:00:00Z"
        after["steps"][0]["latency_ms"] = 999
        self.assertIsNone(smoke.diff_runs(make_run(), after))

    def test_missing_error_equals_empty(self):
        before = make_run()
        after = copy.deepcopy(before)
        del before["steps"][1]["error"]
        after["steps"][1]["error"] = ""
        self.assertIsNone(smoke.diff_runs(before, after))


class DiffPromptsTest(unittest.TestCase):
    PROMPT = {"id": "p1", "name": "n", "task": "t", "created_at": "2026-01-01T00:00:00Z",
              "updated_at": "2026-01-01T00:00:00Z"}

    def test_identical(self):
        self.assertIsNone(smoke.diff_prompts(self.PROMPT, dict(self.PROMPT)))

    def test_field_differs(self):
        after = dict(self.PROMPT, updated_at="2026-01-02T00:00:00Z")
        self.assertEqual(smoke.diff_prompts(self.PROMPT, after),
                         "prompt updated_at before='2026-01-01T00:00:00Z' after='2026-01-02T00:00:00Z'")


class CheckFinishedTest(unittest.TestCase):
    def test_finished(self):
        smoke.check_finished(make_run())
        smoke.check_finished(make_run(True))

    def test_running(self):
        with self.assertRaisesRegex(smoke.Fail, "status is 'running'"):
            smoke.check_finished({"status": "running"})

    def test_no_eval_result(self):
        run = make_run()
        run["eval_result"] = ""
        with self.assertRaises(smoke.Fail):
            smoke.check_finished(run)


if __name__ == "__main__":
    unittest.main()
