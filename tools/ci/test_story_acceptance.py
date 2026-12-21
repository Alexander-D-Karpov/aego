"""Synthetic evidence exercises the validator only, never the product matrix."""

import json
from pathlib import Path
import tempfile
import unittest

import story_acceptance as gate


class StoryValidation(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.revision = {"source_sha": "e" * 40, "tree_id": "f" * 40}
        self.rows = gate.plan(self.revision)
        self.payload = self.folder / "test.log"
        self.payload.write_text("fixture output\n", encoding="utf-8")
        self.sample = self.folder / "skip.json"
        gate.save(self.sample, list(gate.skip_points()))

    def check(self, rows=None):
        gate.validate(self.rows.values() if rows is None else rows, self.revision, self.folder)

    def protocol(self, row, **changes):
        name = gate.key(row)
        actual = dict(status="PASS", executed=True, observed="verified fixture",
                      environment="synthetic unit test", renderer=row["renderer"],
                      device="fixture only", emulated=False, backend="fixture",
                      browser_version="test", versions="test", container="mkv", profile="mjpeg",
                      dimensions="320x240", time_base="1 ms", measurements="72 frames", **row["checks"])
        actual.update(changes)
        output = self.folder / (name.replace("/", "_") + ".json")
        cmd = "synthetic fixture"
        proof = dict(**self.revision, key=name, actual=actual, command_or_protocol=cmd,
                     artifacts=[gate.evidence(self.folder, self.payload)])
        gate.save(output, proof)
        row.update(actual=actual, command_or_protocol=cmd, status="PASS",
                   evidence=[gate.evidence(self.folder, output), *proof["artifacts"]])

    def go(self, mode="headless", *, skip=False, omit=False):
        selected = [r for r in self.rows.values() if r["variant"] == "go-" + mode]
        tests = {test for row in selected for test in row["tests"]}
        log = self.folder / (mode + ".jsonl")
        packages = set()
        with log.open("w", encoding="utf-8") as f:
            for test in sorted(tests):
                pkg, name = test.split(".Test")
                packages.add(pkg)
                for action in ("run", "pass"):
                    if action == "pass" and skip:
                        print(json.dumps(dict(Package=pkg, Action="skip", Test="Test"+name+"/skipped")), file=f)
                    print(json.dumps(dict(Package=pkg, Action=action, Test="Test"+name)), file=f)
            for pkg in packages:
                print(json.dumps(dict(Package=pkg, Action="pass")), file=f)
        samples = [gate.evidence(self.folder, self.sample)] if gate.SKIP_TEST in tests and not omit else []
        manifest = self.folder / (mode + ".json")
        proof = dict(revision=self.revision, mode=mode, log=gate.evidence(self.folder, log),
                     samples=samples, command="go test -json", exit=0)
        gate.save(manifest, proof)
        for row in selected:
            row.update(status="PASS", command_or_protocol=proof["command"],
                       actual=dict(executed=True, status="PASS", tests=row["tests"]),
                       evidence=[gate.evidence(self.folder, manifest), proof["log"], *samples])

    def test_full_fixture(self):
        self.assertEqual(len(gate.IDS), 100)
        for mode in gate.TAGS:
            self.go(mode)
        for row in self.rows.values():
            if not row["tests"]:
                self.protocol(row)
        self.assertTrue(all(r["status"] == "PASS" for r in self.rows.values()))
        self.check()

    def test_inventory_and_identity(self):
        self.check()
        rows = list(self.rows.values())
        for bad in (rows[:-1], rows + [rows[0]], [r for r in rows if r["id"] != "S15-A03"]):
            with self.assertRaises(ValueError):
                self.check(bad)
        for field in ("source_sha", "tree_id", "expected", "base_revision", "initial", "status"):
            with self.subTest(field=field), self.assertRaises(ValueError):
                self.check([{**rows[0], field:"SKIPPED"}, *rows[1:]])

    def test_all_fixed_boundaries_and_negative_controls(self):
        expected = list(gate.skip_points())
        for branch in ("open", "seal"):
            points = [p for p in expected if p["Branch"] == branch]
            self.assertEqual([p["Frame"] for p in points if p["Frame"] >= 0], list(range(481)))
            self.assertEqual(len(points), 495)
        for bad in (expected[1:], expected[:-1]+[expected[0]], [{**expected[0],"Coins": 7}, *expected[1:]],
                    [*expected[:-1], {**expected[-1], "GateOpen": 0}]):
            gate.save(self.sample, bad)
            self.go()
            with self.assertRaisesRegex(ValueError, "skip"):
                self.check()

    def test_missing_sample_file_and_skipped_child(self):
        self.go(omit=True)
        with self.assertRaisesRegex(ValueError, "skip samples"):
            self.check()
        self.go(skip=True)
        with self.assertRaisesRegex(ValueError, "incomplete Go"):
            self.check()

    def test_unexecuted_and_wrong_result(self):
        row = self.rows["S15-J02/coop-en-open/chromium/webgl2"]
        for changes in (dict(status="SKIPPED"), dict(executed=False), dict(observed=" "),
                        dict(observed="SKIP"), dict(coins=7), dict(gate_open=1),
                        dict(renderer="canvas2d"), dict(browser_version=None)):
            self.protocol(row, **changes)
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.check()
        self.protocol(row)
        row["actual"] = {}
        with self.assertRaises(ValueError):
            self.check()

    def test_artifacts_and_device(self):
        row = self.rows["S15-J09/touchscreen/linux-amd64/physical"]
        self.protocol(row, emulated=True)
        with self.assertRaisesRegex(ValueError, "physical device"):
            self.check()
        self.protocol(row)
        self.check()
        self.payload.write_bytes(b"other file")
        with self.assertRaisesRegex(ValueError, "evidence changed"):
            self.check()
        self.payload.unlink()
        with self.assertRaisesRegex(ValueError, "missing evidence"):
            self.check()


if __name__ == "__main__":
    unittest.main()
