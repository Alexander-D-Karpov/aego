import json
from pathlib import Path
import tempfile
import unittest

import gameui_acceptance as gate


class TestAcceptance(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.revision = dict(source_sha="a" * 40, tree_id="b" * 40)
        self.rows = list(gate.plan(self.revision).values())
        self.log = self.folder / "run.jsonl"

    def check(self):
        gate.validate(self.rows, self.revision, self.folder)

    def test_inventory(self):
        self.check()
        self.assertEqual(len(gate.IDS), 87)
        for browser in ("chromium", "firefox"):
            for renderer in ("canvas", "webgl2"):
                self.assertIn(f"H10/resize-resume-offline/{browser}/{renderer}",
                              {gate.key(r) for r in self.rows})
        tests = {test for row in self.rows for test in row["tests"]}
        for pkg in {test.split(".")[0] for test in tests}:
            sources = "\n".join(p.read_text(encoding="utf-8") for p in (gate.ROOT / pkg).glob("*_test.go"))
            for test in tests:
                if test.startswith(pkg + "."):
                    self.assertIn("func " + test.partition(".")[2].partition("/")[0] + "(", sources)

    def test_missing_variant_and_duplicate(self):
        self.rows.pop()
        with self.assertRaisesRegex(ValueError, "missing"):
            self.check()
        self.rows.append(self.rows[0])
        with self.assertRaisesRegex(ValueError, "duplicate"):
            self.check()

    def test_wrong_revision(self):
        for field in self.revision:
            self.rows[0][field] = "c" * 40
            with self.assertRaisesRegex(ValueError, "wrong " + field):
                self.check()
            self.rows[0][field] = self.revision[field]

    def test_observations(self):
        row = next(r for r in self.rows if not r["tests"])
        self.log.write_text("protocol", encoding="utf-8")
        row.update(status="PASS", command="procedure", actual=" ", evidence=[gate.evidence(self.folder, self.log)])
        with self.assertRaisesRegex(ValueError, "observation"):
            self.check()
        row["actual"] = "observation"
        with self.assertRaisesRegex(ValueError, "unexecuted"):
            self.check()
        row["executed"] = True
        self.check()
        self.log.write_text("different", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "changed"):
            self.check()
        self.log.unlink()
        with self.assertRaisesRegex(ValueError, "missing"):
            self.check()

    def test_go_requires_runner_and_complete_subtests(self):
        row = self.rows[0]
        row.update(status="PASS", command="go test", actual="events")
        events = []
        for test in row["tests"]:
            pkg, name = test.split(".")
            for action in ("run", "pass"):
                events.append(dict(Package="go.akarpov.ru/aego/" + pkg, Test=name, Action=action))

        def run(log):
            self.log.write_text("\n".join(map(json.dumps, log)), encoding="utf-8")
            row.update(evidence=[gate.evidence(self.folder, self.log)])
            self.check()

        run(events)
        for bad in (events[1:], events[:-2], events + [dict(events[0], Test=events[0]["Test"] + "/sub", Action="skip")]):
            with self.assertRaisesRegex(ValueError, "incomplete Go"):
                run(bad)


if __name__ == "__main__":
    unittest.main()
