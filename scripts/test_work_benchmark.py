import json
import unittest

from work_benchmark import measure


class Codec:
    name = "fixture"
    encode_ordinary = staticmethod(list)


def reply(text="AC: keep me", rules="P03 must check", warm=False, **kw):
    review = {"rules_id": "a" * 32, "tickets": [{"key": "TEST-1", "text": text}]}
    if warm:
        review["rules_present"] = True
    else:
        review["tickets"][0]["uses"] = [1]
        review["shared"] = ["• 规则 [instruction/fixture] " + rules + " (v1)"]
    return (json.dumps(dict(review=review, **kw), ensure_ascii=False) + "\n").encode()


class Benchmark(unittest.TestCase):
    def run_case(self, *values):
        queue = iter(values)
        return measure(lambda *args: next(queue), Codec(), 1)

    def test_scoped(self):
        full, cold, warm = reply(rules="P03 must check. More text"), reply(), reply(warm=True)
        measured = self.run_case(full, cold, warm, cold, full)
        self.assertEqual(measured["full"]["characters"], len(full.decode()))
        self.assertEqual(measured["delta_tokens"], -11)
        self.assertNotIn("keep me", json.dumps(measured))

    def test_fail_closed(self):
        full, warm = reply(), reply(warm=True)
        for scenario in [
            [full, reply(text="")], [full, reply(text="different AC")],
            [full, reply(rules="lost principle")],
            [reply(rules="ZZ-128 must check"), reply(rules="missing")],
            [full, full, reply(text="lost AC", warm=True)],
            [full, full, warm, warm], [full, full, warm, full, reply(rules="edited source")],
            [b'{"stopped":[{"error":"denied"}]}'],
        ]:
            with self.assertRaises(ValueError):
                self.run_case(*scenario)

    def test_hold(self):
        hold = b'{"stopped":[{"key":"TEST-1","blocker":"hold"}]}'
        self.assertNotIn("replay", self.run_case(hold, hold, hold))


if __name__ == "__main__":
    unittest.main()
