import json
import contextlib
import io
import unittest

import token_baseline as bench


class TokenBaselineTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.replies = bench.samples()

    def test_repeatable(self):
        first = bench.measure(self.replies)
        self.assertEqual(len(first["entries"]), 10)
        self.assertLessEqual(sum(first["metadata"].values()), 271)
        for scenario in ("handoff", "interrupted"):
            self.assertLess(first["focused"][scenario], first["scenarios"][scenario])
        self.assertEqual(first, bench.measure(bench.samples()))
        self.assertEqual(first["scenarios"]["locate"], first["entries"]["wumode"] +
                         first["responses"]["capabilities"] + first["responses"]["next"])

    def test_shorter_but_unsafe(self):
        codec = bench.tokenizer()
        changes = [
            ("capabilities", lambda r: r["context"].update(project_id="other")),
            ("capabilities", lambda r: r["context"]["operations"]["access.approve"].update(status="available")),
            ("denied", lambda r: r.update(next="")),
            ("conflict", lambda r: r.update(conflicts=[])),
            ("conflict", lambda r: r.update(missing=[])),
            ("conflict", lambda r: r.update(payload="导出尚未验证。")),
            ("preview", lambda r: r.update(restrictions=[])),
            ("preview", lambda r: r["citations"].update(ticket=[])),
            ("work", lambda r: r["tickets"][0].update(text="")),
            ("work-pair-replay", lambda r: r["tickets"].pop()),
            ("work-noise-replay", lambda r: r.pop("rules_present")),
        ]
        for name, change in changes:
            with self.subTest(name=name, mutation=change):
                reply = json.loads(self.replies[name])
                change(reply)
                shorter = json.dumps(reply, ensure_ascii=False, separators=(",", ":"))
                self.assertLess(len(codec.encode_ordinary(shorter)),
                                len(codec.encode_ordinary(self.replies[name])))
                with self.assertRaises(ValueError):
                    bench.measure({**self.replies, name: shorter})

    def test_growth_cannot_hide_behind_a_saving(self):
        self.enterContext(contextlib.redirect_stdout(io.StringIO()))
        before = bench.measure(self.replies)
        responses = dict(before["responses"])
        responses["work"] -= 10
        bench.guard(before, {**before, "responses": responses})
        responses["work-pair-replay"] += 1
        with self.assertRaisesRegex(ValueError, "work-pair-replay"):
            bench.guard(before, {**before, "responses": responses})
        del responses["work"]
        with self.assertRaisesRegex(ValueError, "inventory"):
            bench.guard(before, {**before, "responses": responses})

    def test_comparison(self):
        before = bench.measure(self.replies)
        after = {**before, "responses": {**before["responses"], "next": 1}}
        self.assertEqual(list(bench.compare(before, after)),
                         [f"responses/next: {before['responses']['next']} -> 1"])
        with self.assertRaises(ValueError):
            list(bench.compare(before, {**after, "encoding": "different"}))


if __name__ == "__main__":
    unittest.main()
