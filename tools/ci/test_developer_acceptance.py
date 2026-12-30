"""Negative controls for the result reader. No engine verdicts are produced here."""

from copy import deepcopy
import json
from pathlib import Path
import sys
import tempfile
import unittest

import developer_acceptance as a


class TestPlan(unittest.TestCase):
    def test_protected_data_rejects_changed_bytes_and_outside_paths(self):
        import developer_baseline as b
        file = self.root / "sample"
        file.write_bytes(b"old")
        hashes = {file.name: a.sha(file)}
        self.assertEqual(b.verify_files(self.root, hashes), 1)
        file.write_bytes(b"new")
        with self.assertRaisesRegex(ValueError, "protected"):
            b.verify_files(self.root, hashes)
        with self.assertRaisesRegex(ValueError, "inventory"):
            b.checksums(file, hashes[file.name])
        file.write_text("sum  ../outside")
        with self.assertRaisesRegex(ValueError, "checksum path"):
            b.checksums(file, a.sha(file))

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.obs = self.root / "observation.json"
        self.planned = dict(case="S16-J04", variant="web/firefox/webgl2/cold/206-wrong-range",
                            fixture="last-signal", sourceTree="tree", sourceCommit="commit", planVersion=1,
                            testRevision="rev", status="NOT_RUN", reason="planned", attempts=[])
        self.row = dict(self.planned, status="PASS", reason="")
        self.attempt = dict(command="run fixture", environment="linux", candidateId="tree",
                            buildId="dev-firefox", durationMs=35, observed="rejected bad range",
                            started="2026-01-01T14:00:00+00:00", status="PASS", reason="")
        self.row["attempts"] = [self.attempt]
        self.proof = dict(self.planned, **self.attempt, browser="firefox", backend="webgl2",
                          checks=dict(rejected=True, unchanged=True))
        self.write()

    def write(self):
        self.obs.write_text(json.dumps(self.proof), encoding="utf8")
        self.attempt["evidence"] = [dict(kind="observation", path=self.obs.name, sha256=a.sha(self.obs))]

    def check(self, *results):
        return a.reconcile([self.planned], results, self.root)

    def test_repository_check_rejects_a_different_source(self):
        from developer_capture import record
        for row in (self.planned, self.row, self.proof):
            row.update(case="S16-A01", fixture="repo", variant="candidate/tag")
        self.write()
        with self.assertRaisesRegex(ValueError, "missing repository audit"):
            self.check(self.row)
        file = self.root / "audit.json"
        for candidate in ("other", "tree"):
            file.write_text(json.dumps(dict(history=dict(candidate="commit", candidateDigest=candidate),
                                            cycle=[["go", "test"]])))
            self.attempt["buildId"] = self.proof["buildId"] = a.sha(file)
            self.write()
            self.attempt["evidence"].append(record(file, "repository"))
            if candidate == "other":
                with self.assertRaisesRegex(ValueError, "audit does not cover"):
                    self.check(self.row)
            else:
                self.check(self.row)

    def test_delivery_requires_each_browser_and_renderer_once(self):
        from developer_capture import airlock_cases, guide_observed, record
        for case, variant, mode, _, _, observed in airlock_cases():
            if mode != "browser":
                continue
            for row in (self.planned, self.row, self.proof):
                row.update(case=case, variant=variant)
            self.proof["observed"] = self.attempt["observed"] = observed
            deliveries = a.delivery_matrix(self.row)
            self.assertEqual(set(deliveries), set(a.WEB))
            log = self.root / "delivery.log"
            lines = [f"test.go:1: {msg}\n" for msg in deliveries.values()]
            self.assertTrue(guide_observed("".join(lines), observed))
            def check_with(markers):
                self.write()
                log.write_text("".join(markers), encoding="utf8")
                self.attempt["evidence"].append(record(log, "test-log"))
                return self.check(self.row)["statuses"]
            self.proof["deliveries"] = deliveries
            self.assertEqual(check_with(lines), {"PASS": 1})
            for i, web in enumerate(a.WEB):
                for invalid in (lines[:i] + lines[i+1:], lines + [lines[i]]):
                    with self.assertRaisesRegex(ValueError, "missing or repeated"):
                        check_with(invalid)
                self.proof["deliveries"] = {k: v for k, v in deliveries.items() if k != web}
                with self.assertRaisesRegex(ValueError, "incomplete browser"):
                    check_with(lines)
                self.proof["deliveries"] = deliveries

    def test_attempt_must_match_candidate_and_recorded_cost(self):
        self.attempt['candidateId'] = self.proof['candidateId'] = 'old build'
        self.write()
        with self.assertRaisesRegex(ValueError, 'another candidate'):
            self.check(self.row)
        self.attempt['candidateId'] = self.proof['candidateId'] = 'tree'
        self.proof['durationMs'] += 1
        self.write()
        with self.assertRaisesRegex(ValueError, 'durationMs'):
            self.check(self.row)

    def test_movable_report_rejects_overlap_and_missing_evidence(self):
        import developer_report as report
        other = dict(self.planned, variant='pending')
        planned = [self.planned, other]
        report.write_rows(self.root / 'results.jsonl', [self.row, other])
        output = self.root / 'collected'
        with self.assertRaisesRegex(ValueError, 'overlapping'):
            report.collect(planned, [self.root, self.root], output)
        self.assertFalse(output.exists())
        counts = report.collect(planned, [self.root], output)
        self.assertEqual(counts['statuses'], {'PASS': 1, 'NOT_RUN': 1})
        self.obs.unlink()
        moved = output.rename(self.root / 'Проверка отчёта')
        self.assertEqual(report.verify(moved), counts)
        copy = self.root / 'reassembled'
        with self.assertRaisesRegex(ValueError, 'isolated copy'):
            report.collect(planned, [moved], copy, verify_copy=lambda _: {})
        self.assertFalse(copy.exists())
        self.assertEqual(report.collect(planned, [moved], copy, verify_copy=report.verify), counts)
        with self.assertRaisesRegex(ValueError, 'plan differs'):
            report.verify(moved, [other])
        next((moved / 'evidence').rglob('observation.json')).unlink()
        with self.assertRaisesRegex(ValueError, 'file set changed'):
            report.verify(moved)

    def test_valid_and_missing(self):
        self.assertEqual(self.check(self.row)["statuses"], {"PASS": 1})
        self.assertEqual(self.check(self.planned)["statuses"], {"NOT_RUN": 1})
        for rows in ([], [self.row, self.row], [dict(self.row, attempts=[])],
                     [dict(self.row, sourceTree="changed")], [dict(self.row, variant="missing")]):
            with self.assertRaises(ValueError):
                self.check(*rows)
        self.obs.write_text("changed")
        with self.assertRaisesRegex(ValueError, "changed evidence"):
            self.check(self.row)

    def test_only_plan_can_exclude_variants(self):
        excluded = dict(self.planned, status="N/A", reason="no display on this target")
        with self.assertRaisesRegex(ValueError, "applicability"):
            self.check(excluded)
        counts = a.reconcile([excluded], [excluded], self.root)
        self.assertEqual(counts["statuses"], {"N/A": 1})
        with self.assertRaisesRegex(ValueError, "applicability"):
            a.reconcile([excluded], [self.row], self.root)
        with self.assertRaisesRegex(ValueError, "reason differs"):
            self.check(dict(self.row, reason="planned"))

    def test_report_checks_summary_and_extra_files_even_after_rehash(self):
        import developer_report as report
        report.write_rows(self.root / "results.jsonl", [self.row])
        for name, error in (("README.md", "summary differs"), ("draft.txt", "unrelated")):
            with self.subTest(name=name):
                folder = self.root / ("report-" + name)
                report.collect([self.planned], [self.root], folder)
                self.assertEqual((folder / "open.jsonl").read_bytes(), b"")
                path = folder / name
                path.write_text("unrelated")
                manifest = folder / "files.json"
                files = json.loads(manifest.read_bytes())
                files[name] = a.sha(path)
                manifest.write_text(json.dumps(files))
                with self.assertRaisesRegex(ValueError, error):
                    report.verify(folder)

    def test_resume_verifies_evidence_and_keeps_attempts(self):
        from developer_capture import save_batch, resume_batches
        planned = {(self.row["case"], self.row["variant"]): self.planned}
        save_batch(self.root, [(self.row, "test", "expected")])
        restored = resume_batches(self.root, planned)
        self.assertEqual(next(iter(restored.values())), self.row)
        self.obs.write_text("changed")
        with self.assertRaisesRegex(ValueError, "changed evidence"):
            resume_batches(self.root, planned)

    def test_resume_rejects_divergent_history(self):
        from developer_capture import save_batch, resume_batches
        planned = {(self.row["case"], self.row["variant"]): self.planned}
        save_batch(self.root, [(self.row, "test", "expected")])
        self.row["attempts"][0]["command"] = "another test"
        save_batch(self.root, [(self.row, "test", "expected")])
        with self.assertRaisesRegex(ValueError, "conflicting batch"):
            resume_batches(self.root, planned)

    def test_partial_recovery_skips_checked_groups(self):
        from developer_capture import save_batch, resume_batches
        from unittest.mock import patch
        import developer_capture as capture
        blocked = dict(self.planned, variant="other")
        planned = {(r["case"], r["variant"]): r for r in (self.planned, blocked)}
        save_batch(self.root, [(self.row, "ok", "expected")])
        (self.root / "temp").write_text("incomplete")
        recovered = resume_batches(self.root, planned)
        self.assertEqual(recovered[blocked["case"], "other"], blocked)
        recorded = [("S16-J04", self.row["variant"], "native", "example", "ok", "expected")]
        with (
            patch.object(capture, "fixtures", return_value=recorded),
            patch.object(capture.subprocess, "run") as launch,
            patch.object(capture.subprocess, "check_output", return_value="go test"),
        ):
            capture.capture(self.root, recovered)
            launch.assert_not_called()

    def test_invalid_observation(self):
        original = deepcopy(self.proof)
        for key, invalid in (("browser", "chromium"), ("backend", "canvas2d"), ("sourceTree", "old"),
                             ("checks", {}), ("checks", {"unchanged": False})):
            self.proof = dict(original, **{key: invalid})
            self.write()
            with self.assertRaises(ValueError):
                self.check(self.row)

    def test_repeat(self):
        self.row["attempts"].append(deepcopy(self.attempt))
        with self.assertRaisesRegex(ValueError, "retry"):
            self.check(self.row)

    def test_dimensions(self):
        keys = [(r["case"], r["variant"]) for r in a.plan({}, {("game.Component","run"): {"demo":"test"}})]
        self.assertEqual(len(set(keys)), len(keys))
        self.assertEqual(sorted(set(k[0] for k in keys)), a.IDS)
        for target in a.WEB:
            self.assertIn(("S16-J04", target+"/multiple/cold/range/206-wrong-range"), keys)
            for language in a.LANG:
                self.assertIn(("S16-L05", target+"/"+language+"/browser/game.Component/run"), keys)
        for package in a.PACKAGES:
            self.assertIn(("S16-L07", package+"/clean-profile/first"), keys)


class TestCapture(unittest.TestCase):
    def test_desktop_requires_every_local_case(self):
        from unittest.mock import patch
        import developer_capture as capture
        planned = {(r["case"], r["variant"]) for r in a.plan({}, {("game.Component", "run"): {}})}
        seen = set()
        for host in a.DESKTOP:
            with self.subTest(host=host), patch.object(capture, "local_target", return_value=host):
                entries = capture.desktop_selection(planned, host)
                self.assertEqual({item[2] for item in entries}, {"native", "export", "window"})
                self.assertTrue(all(host in variant.split("/") for _, variant, *_ in entries))
                keys = {item[:2] for item in entries}
                self.assertFalse(keys & seen)
                seen.update(keys)
                with self.assertRaisesRegex(ValueError, "requested host"):
                    capture.desktop_selection(planned, next(h for h in a.DESKTOP if h != host))
                with patch.object(capture, "fixtures", return_value=entries[:-1]):
                    with self.assertRaisesRegex(ValueError, "incomplete"):
                        capture.desktop_selection(planned, host)
                retry = capture.desktop_selection(planned, host, "S16-K07")
                self.assertEqual({e[:2] for e in retry}, {key for key in keys if key[0] == "S16-K07"})
        for case, variant in planned:
            if case == "S16-L07" and not variant.startswith("linux-amd64/"):
                self.assertIn((case, variant), seen)
            if case in ("S16-D09", "S16-D10", "S16-L06") or case[4] in "IJK":
                if "web" not in variant.split("/") and not variant.endswith(("/server", "/mobile")):
                    self.assertIn((case, variant), seen)

    def test_windows_identity_uses_git_modes_but_checks_worktree_bytes(self):
        import hashlib
        files = [dict(path="tool", mode=0o755, kind="file", sha256="content")]
        digest = hashlib.sha256(json.dumps(files, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        files[0]["mode"] = 0o666
        index = b"100755 abc 0\ttool\0"
        self.assertEqual(a.windows_digest(files, index), digest)
        files[0]["sha256"] = "different"
        self.assertNotEqual(a.windows_digest(files, index), digest)
        with self.assertRaisesRegex(ValueError, "unresolved"):
            a.windows_digest(files, b"100755 abc 2\ttool\0")

    def test_logs(self):
        from developer_capture import passed
        name = "TestCase/ru/driver"
        good = f"=== RUN   {name}\n    --- PASS: {name} (0.01s)\nPASS\n"
        self.assertTrue(passed(good, name))
        for bad in (good.replace("PASS:", "SKIP:"), good.replace("RUN", "PAUSE"),
                    good.replace("driver", "driver_more"), good + "FAIL\n", good + good):
            self.assertFalse(passed(bad, name))

    def test_workspace_matrix(self):
        modes = a.dimensions("L04", "debug")
        self.assertEqual(modes, (("ru", "en"), ("dark", "light", "contrast"),
                                 ("100pct", "150pct", "200pct"), ("keyboard", "mouse")))

    def test_guide_observation(self):
        from developer_capture import guide_observed, guide_cases
        _, _, _, _, _, message = next(guide_cases())
        line = f"    guides_gl_test.go:95: {message}\n"
        self.assertTrue(guide_observed(line, message))
        self.assertFalse(guide_observed(line * 2, message))
        self.assertFalse(guide_observed(line.replace("keyboard", "mouse"), message))
        self.assertFalse(guide_observed("PASS", message))

    def test_editor_batches_cover_every_case_once(self):
        from developer_capture import fixtures, test_batches
        import re
        items = [(variant, test, result) for _, variant, mode, package, test, result
                 in fixtures(native_gl=True) if mode == "native" and package == "app/edit"]
        seen = []
        groups = set()
        for name, pattern, members in test_batches("native-app-edit", items):
            self.assertNotIn(name, groups)
            groups.add(name)
            expected = [item for item in items if all(re.fullmatch(part, value)
                        for part, value in zip(pattern.split("/"), item[1].split("/")))]
            self.assertCountEqual(members, expected)
            seen.extend(members)
        self.assertEqual(len(groups), 7)
        self.assertCountEqual(seen, items)

    def test_timeout_preserves_log_and_next_batch_can_run(self):
        import os
        from developer_capture import run_tests
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        log = root / "slow.log"
        self.assertEqual(124, run_tests([sys.executable, "-c", "import time; time.sleep(5)"],
                                        root, os.environ, log, timeout=0.1))
        self.assertIn("timed out", log.read_text())
        self.assertEqual(0, run_tests([sys.executable, "-c", "print('done')"],
                                      root, os.environ, root / "ok.log"))

    def test_select_cases(self):
        from developer_capture import selection, fixtures
        cases = {"S16-I01", "S16-B01"}
        self.assertEqual(selection("S16-I01, S16-B01"), [item for item in fixtures() if item[0] in cases])
        self.assertEqual(selection(None), list(fixtures()))
        for bad in ("", "S16-I01,", "S16-I01,S16-I01", "S16-I01,typo", "S16-L04"):
            with self.assertRaises(ValueError):
                selection(bad)

    def test_upgrade_receipts(self):
        from developer_capture import guide_observed, local_target, test_batches, upgrade_cases
        items = [(variant, test, msg) for _, variant, _, _, test, msg in upgrade_cases()]
        if not local_target():
            self.assertFalse(items)
            return
        groups = list(test_batches("export-app-projects-upgrade", items))
        self.assertEqual(len(groups), 5)
        self.assertEqual(sorted(items), sorted(item for _, _, batch in groups for item in batch))
        for variant, _, msg in items:
            self.assertEqual(msg, "upgrade " + variant.split("/", 1)[1] + " checked")
            line = "    migration_test.go:17: " + msg + "\n"
            self.assertTrue(guide_observed(line, msg))
            self.assertFalse(guide_observed(line + line, msg))
            self.assertFalse(guide_observed("--- PASS: TestArchivedProjects", msg))

    def test_restart_batches(self):
        from developer_capture import export_cases, test_batches
        items = [(variant, test, msg) for case, variant, mode, _, test, msg in export_cases()
                 if case == "S16-J08" and mode == "browser"]
        batches = list(test_batches("browser-app-export", items))
        self.assertEqual(len(batches), len(a.WEB))
        for _, _, batch in batches:
            self.assertEqual(len(batch), 32)
            for variant, test, msg in batch:
                self.assertEqual(test, "TestWebRestart/" + "/".join(variant.split("/")[1:3]))
                self.assertEqual(msg, f"restart {variant} checked")

    def test_build_requires_exact_player_and_export(self):
        from developer_capture import build_cases, guide_observed
        for backend in a.WEB:
            for case, variant, mode, _, test, msg in build_cases(backend):
                self.assertEqual(mode, "browser")
                self.assertIn("/" + backend + "/", variant)
                self.assertIn("/" + backend + "/", msg)
                self.assertTrue(test.startswith("TestBrowser"))
                lines = ["    fixture_test.go:42: " + s + "\n" for s in msg.split(" && ")]
                log = "".join(lines)
                self.assertTrue(guide_observed(log, msg))
                self.assertFalse(guide_observed(log.replace(backend, "web/other"), msg))
                for line in lines:
                    self.assertFalse(guide_observed(log.replace(line, ""), msg))
                    self.assertFalse(guide_observed(log + line, msg))
                if case == "S16-I05":
                    self.assertEqual(len(lines), 3)

    def test_launch_needs_both_builds(self):
        from developer_capture import guide_observed, launch_cases, test_batches
        from unittest.mock import patch
        with patch("developer_capture.local_target", return_value="linux-amd64"):
            runs = list(launch_cases())
        self.assertEqual(len(runs), len(a.GAMES) * (len(a.WEB) + 1) * 5)
        for mode in ("window", "browser"):
            items = [(key, test, msg) for _, key, runner, _, test, msg in runs if runner == mode]
            groups = list(test_batches(mode + "-app-export", items))
            self.assertEqual(len(groups), len(a.GAMES))
            for _, _, group in groups:
                for key, test, msg in group:
                    self.assertEqual(key.split("/")[0], test.split("/")[1])
                    first, second = ["launch_test.go:13: " + m + "\n" for m in msg.split(" && ")]
                    self.assertTrue(guide_observed(first + second, msg))
                    for invalid in (first, second, first + first + second, first + second.replace("/release/", "/debug/")):
                        self.assertFalse(guide_observed(invalid, msg))

    def test_size_checks_reuse_the_http_player(self):
        from developer_capture import fixtures, test_batches
        items = [(variant, test, msg) for case, variant, mode, _, test, msg in fixtures()
                 if case in ("S16-A08", "S16-L08") and mode == "browser"]
        runs = list(test_batches("browser-app-export", items))
        self.assertEqual(len(runs), 2)
        for _, _, group in runs:
            self.assertEqual({row[0].split("/")[-1] for row in group}, {"sizes", "minimal", "stock"})
            self.assertEqual(len({row[1] for row in group}), 1)

    @unittest.skipUnless(sys.platform.startswith('linux'), 'Linux feedback probe')
    def test_local_feedback_does_not_certify_servers(self):
        from developer_capture import selection
        from developer_feedback import SCRIPT, SCHEMA, edit_plan
        from unittest.mock import patch
        selected = selection("S16-L09")
        self.assertEqual({v for _, v, *_ in selected},
                         {'local/cold', 'local/warm', 'local/partial', 'local/shard', 'local/shared-input', 'local/skips'})
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for name in (SCRIPT, SCHEMA):
                file = root / name
                file.parent.mkdir(parents=True)
                file.write_bytes(b'one')
                with patch('affected_packages.changed_paths', return_value=[name]), \
                     patch('affected_packages.affected_packages', return_value=['schema']):
                    plan = edit_plan(root, name, b'one', b'two')
                    self.assertEqual('ci-full' in plan['suggested_make_targets'], name == SCHEMA)
                    with self.assertRaisesRegex(ValueError, 'unique fixture'):
                        edit_plan(root, name, b'one', b'two')

    def test_performance_pair_runs_in_one_process(self):
        from developer_capture import fixtures, test_batches, local_target
        items = [(variant, test, msg) for case, variant, mode, _, test, msg in fixtures()
                 if case == "S16-L08" and variant.endswith("/pairs") and mode == "export"]
        if local_target() != "linux-amd64":
            self.assertEqual(items, [])
            return
        [(name, pattern, batch)] = test_batches("export-app-export", items)
        self.assertEqual(pattern, "^TestPairedPerformance$")
        self.assertEqual(name, "export-app-export-TestPairedPerformance")
        self.assertEqual([v for v, _, _ in batch], ["baseline/pairs", "candidate/pairs"])

    def test_studio_retries_are_isolated_by_version(self):
        from developer_capture import test_batches, guide_observed
        items = [(phase, f"TestStudioBrowser/{phase}", f"{phase}/studio chromium checked && {phase}/studio firefox checked")
                 for phase in ("baseline", "candidate")]
        batches = list(test_batches("studio-tools-artstudio-release", items))
        self.assertEqual(len(batches), 2)
        for index, (_, pattern, rows) in enumerate(batches):
            phase, _, checks = items[index]
            self.assertEqual(rows, [items[index]])
            self.assertEqual(pattern, f"^TestStudioBrowser$/^{phase}$")
            log = f"browser.go:76: {phase}/studio chromium checked"
            self.assertFalse(guide_observed(log, checks))
            self.assertTrue(guide_observed(log + "\n" + log.replace("chromium", "firefox"), checks))

    def test_browser_legacy_batches(self):
        from developer_capture import export_cases, test_batches
        items = [(variant, test, msg) for case, variant, mode, _, test, msg in export_cases()
                 if case == "S16-I02" and mode == "browser"]
        groups = list(test_batches("browser-app-export", items))
        self.assertEqual(len(groups), 3)
        self.assertCountEqual([i for _, _, batch in groups for i in batch], items)
        for _, pattern, batch in groups:
            self.assertTrue(pattern.startswith("^TestBrowserLegacyCLI$/"))
            self.assertEqual(len({test.split("/")[1] for _, test, _ in batch}), 2)

    def test_export_batches(self):
        from developer_capture import export_cases, test_batches
        import re
        items = [(variant, test, msg) for _, variant, mode, _, test, msg in export_cases() if mode == "export"]
        groups = list(test_batches("export-app-export", items))
        legacy = [test for _, test, _ in items if test.startswith("TestLegacyExportCLI/")]
        standalone = {test for _, test, _ in items if test not in legacy}
        games = {test.split("/")[1] for test in legacy}
        expected = (len(games) + 1) // 2 if sys.platform == "win32" else bool(legacy)
        self.assertEqual(len(groups), len(standalone) + expected)
        self.assertEqual(sorted(items), sorted(item for _, _, batch in groups for item in batch))
        for _, pattern, batch in groups:
            for item in items:
                matched = all(re.fullmatch(p, value) for p, value in zip(pattern.split("/"), item[1].split("/"), strict=True))
                self.assertEqual(matched, item in batch)

    def test_windows_export_batches(self):
        from developer_capture import export_cases, test_batches
        from unittest.mock import patch
        with patch("developer_capture.local_target", return_value="windows-amd64"), patch("sys.platform", "win32"):
            items = [(variant, test, msg) for case, variant, mode, _, test, msg in export_cases()
                     if mode == "export" and case in ("S16-I02", "S16-J01")]
            batches = list(test_batches("export-app-export", items))
        self.assertCountEqual([row for _, _, batch in batches for row in batch], items)
        layouts = set()
        for _, _, batch in batches:
            tests = {test for _, test, _ in batch}
            if batch[0][1].startswith("TestExportCompatibility/"):
                self.assertEqual(len(tests), 1)
                self.assertEqual(len(batch), 4)
                layouts.add(tests.pop().split("/")[1])
            else:
                self.assertLessEqual(len({test.split("/")[1] for test in tests}), 2)
        self.assertEqual(layouts, {"loose", "single", "multiple"})

    def test_legacy_resume_skips_completed_combinations(self):
        from developer_capture import test_batches
        import re
        cases = [(game, mode) for game in ("template", "ui-coop", "topdown")
                 for mode in ("development", "release")]
        pending = [("id", f"TestLegacyExportCLI/{game}/{mode}", "msg")
                   for game, mode in cases if (game, mode) not in
                   {("template", "release"), ("ui-coop", "development")}]
        groups = list(test_batches("export-app-export", pending))
        self.assertEqual(len(groups), 3)
        self.assertCountEqual([item for _, _, batch in groups for item in batch], pending)
        for _, pattern, batch in groups:
            for game, mode in cases:
                name = f"TestLegacyExportCLI/{game}/{mode}"
                matched = all(re.fullmatch(p, s) for p, s in zip(pattern.split("/"), name.split("/"), strict=True))
                self.assertEqual(matched, ("id", name, "msg") in batch)

    def test_try_runner_requires_ui_readings_for_every_requested_variant(self):
        import developer_try as catalog
        action = {"expected": [{"observable": "Velocity", "equals": 2, "changes": True}]}
        plan = {(r["case"], r["variant"]): r for r in a.plan({}, {("Body", "move"): action})}
        all_cases = list(catalog.cases(plan))
        self.assertEqual({key for key in plan if key[0] == "S16-L05"}, {row[:2] for row in all_cases})
        self.assertEqual(len(all_cases), 10+8*8)
        backend = "web/firefox/canvas2d"
        selected = list(catalog.cases(plan, backend))
        self.assertTrue(all(row[3] == backend for row in selected))
        variant = backend+"/en/browser/Body/move"
        row = plan["S16-L05", variant]
        data = 'readings '+variant+' [["Velocity",1,2]]\n'
        done = "catalog firefox/canvas2d/en/Body checked\n"
        def ok(text):
            return catalog.check_log(text, backend, "experiments", 0)(row)[0]
        self.assertTrue(ok(data+done))
        for partial in (done, data, data+done*2, data+done.replace("en/", "ru/"),
                        data.replace("Velocity", "wrong")+done, data.replace("1,2", "2,2")+done,
                        data.replace("1,2", "1,3")+done):
            self.assertFalse(ok(partial))
        with self.assertRaisesRegex(ValueError, "duplicate"):
            ok(data*2+done)

    def test_try_archive_requires_editor_play_and_resave(self):
        from developer_try import check_log
        backend = "web/chromium/webgl2"
        row = {"variant": backend+"/ru/edited"}
        markers = "workspace chromium/webgl2/ru/edited checked\n"
        native = ("=== RUN   TestGameUIStationProjects\n    test.go:1: station ru/current checked\n"
                  "--- PASS: TestGameUIStationProjects (1.0s)\nPASS\n")
        def ok(log):
            return check_log(log, backend, "workspace", 0)(row)[0]
        self.assertTrue(ok(markers+native))
        self.assertFalse(ok(markers))
        self.assertFalse(ok(markers+native.replace("/current", "/original")))

    def test_repository_audit_is_explicit(self):
        from developer_capture import selection
        cases = {"S16-A01", "S16-A02", "S16-A03"}
        ids = ",".join(sorted(cases))
        with self.assertRaisesRegex(ValueError, "no local runner"):
            selection(ids)
        expected = {(r["case"], r["variant"]) for r in a.plan({}, {}) if r["case"] in cases}
        actual = [(case, variant) for case, variant, *_ in selection(ids, audit=True)]
        self.assertEqual(set(actual), expected)
        self.assertEqual(len(actual), 20)

    def test_archive_status_and_coverage(self):
        import developer_baseline as b
        rows = [dict(id=i % 87, variant=i, platform="linux", renderer="gl", commit=b.RELEASE,
                     tree=b.TREE, raw_status="PASS", acceptance="PASS") for i in range(213)]
        for row in rows[-2:]:
            row.update(raw_status="NOT_RUN", acceptance="ACCEPTED_BY_OWNER")
        self.assertEqual(b.previous(rows, "14")["passed"], 211)
        with self.assertRaisesRegex(ValueError, "duplicate"):
            b.previous(rows[:-1] + [rows[-2]], "14")
        rows[-1].update(raw_status="PASS", acceptance="PASS")
        with self.assertRaisesRegex(ValueError, "status"):
            b.previous(rows, "14")
        self.assertEqual(b.effects([{"changes": False}]), b.effects([{"tolerance": 0}]))
        self.assertNotEqual(b.effects([{"changes": True}]), b.effects([{}]))
        self.assertNotEqual(b.effects([{"tolerance": 1}]), b.effects([{}]))

    def test_unique_variants(self):
        from developer_capture import fixtures, local_target
        target = local_target()
        keys = [(case, variant) for case, variant, *_ in fixtures(native_gl=True)]
        self.assertEqual(len(keys), len(set(keys)))
        self.assertEqual(set(keys), {
            (r["case"], r["variant"]) for r in a.plan({}, {})
            if "S16-A04" <= r["case"] <= "S16-A10" or r["case"].startswith(("S16-B", "S16-C")) or "S16-D01" <= r["case"] <= "S16-D08"
            or r["case"] in ("S16-E01", "S16-E02", "S16-E03", "S16-E04", "S16-E05", "S16-E06", "S16-E07", "S16-E08", "S16-E09", "S16-E10", "S16-F01", "S16-F02", "S16-F03", "S16-F04", "S16-F05", "S16-F09", "S16-G01", "S16-G02", "S16-G03", "S16-G04", "S16-G05", "S16-G06", "S16-G07", "S16-G08", "S16-G09", "S16-G10", "S16-H01", "S16-H02", "S16-H03", "S16-H04", "S16-H05", "S16-H06", "S16-H07", "S16-H08", "S16-H09", "S16-H10", "S16-L01", "S16-L02", "S16-L03", "S16-L04")
            or (r["case"] == "S16-L08" and r["variant"].endswith("/sizes"))
            or (r["case"] == "S16-L08" and target == "linux-amd64" and r["variant"].endswith(("/lifecycle-100", "/studio", "/pairs")))
            or (r["case"] == "S16-L07" and target in a.DESKTOP and r["variant"].startswith(target+"/"))
            or (r["case"] == "S16-L06" and (r["variant"].split("/")[1] == target
                or target == "linux-amd64" and r["variant"].split("/")[1] == "web"))
            or (r["case"].startswith("S16-I") and r["variant"].split("/")[1] == "web")
            or (r["case"] == "S16-I01" and r["variant"].split("/")[1] in a.DESKTOP
                and (r["variant"].endswith(("/server", "/mobile")) or r["variant"].split("/")[1] == target))
            or (r["case"] in ("S16-I02", "S16-I03", "S16-I04", "S16-I05", "S16-I06", "S16-I07", "S16-I08", "S16-I09", "S16-I10") and r["variant"].split("/")[1] == target)
            or (r["case"] in ("S16-J01", "S16-J02", "S16-J04", "S16-J05", "S16-J06", "S16-J07", "S16-J08", "S16-J09", "S16-J10") and target and r["variant"].startswith(target + "/"))
            or (r["case"].startswith("S16-K") and target and r["variant"].startswith(target + "/"))
            or (r["case"] in ("S16-J01", "S16-J02", "S16-J04", "S16-J05", "S16-J06", "S16-J07", "S16-J08", "S16-J09", "S16-J10") and r["variant"].startswith("web/"))
            or r["case"] in ("S16-F06", "S16-F08", "S16-F10", "S16-J03")
            or (r["case"] == "S16-F07" and (r["variant"] != "native/visible" or sys.platform.startswith("linux")))
            or (r["case"] in ("S16-D09", "S16-D10") and r["variant"].startswith("web/"))
            or (r["case"] == "S16-D09" and target in a.DESKTOP and r["variant"].startswith(target + "/"))
            or (r["case"] == "S16-D10" and target and r["variant"].startswith(target + "/"))
        })
