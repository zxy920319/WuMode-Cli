import json
import unittest
from unittest.mock import patch

import context_trial as trial


class TrialTest(unittest.TestCase):
    def test_isolated_input(self):
        value = {"session_id": "canary", "progress": ["PR #2", "token=canary",
                 "C:\\Users\\canary", "https://canary/test", "canary@example.org"]}
        case = {"case": "EX-1", "question": "status?", "arms": {"a": value, "b": "other-arm"}}
        response = {"choices": [{"message": {"content": "ok"}, "finish_reason": "stop"}],
                    "usage": {"prompt_tokens": 40, "completion_tokens": 7}}
        with patch.object(trial, "local", return_value=response) as call:
            row = trial.measure(18094, "local", case, "a")
        params = call.call_args.args[-1]
        wire = json.dumps(params)
        self.assertIn("PR #2", wire)
        self.assertNotIn("canary", wire)
        self.assertNotIn("other-arm", wire)
        self.assertFalse(params["cache_prompt"])
        self.assertEqual(row["inp"], 40)
        self.assertNotIn("PR #2", json.dumps(row))

    def test_never_follow_redirect(self):
        with patch.object(trial.http.client, "HTTPConnection") as ctor:
            ctor.return_value.getresponse.return_value.status = 302
            with self.assertRaises(RuntimeError):
                trial.local(18094, "/v1/models")
            ctor.assert_called_once_with("127.0.0.1", 18094, timeout=300)
            ctor.return_value.request.assert_called_once()


if __name__ == "__main__":
    unittest.main()
