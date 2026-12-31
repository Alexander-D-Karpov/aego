"""Remote measurements must belong to one run and reuse its own complete test groups."""

import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import developer_acceptance as acceptance
import developer_feedback as feedback
import integration_race as race
import integration_skips as skips


class FeedbackTest(unittest.TestCase):
    source = dict(sourceCommit="f"*40, sourceTree="2"*64)

    @patch("sys.platform", "linux")
    def test_host_and_attempt(self):
        for host, url in feedback.REMOTE.items():
            base, owner, name = url.rsplit("/", 2)
            env = dict(GITHUB_SHA=self.source["sourceCommit"], GITHUB_REF="refs/heads/master",
                       GITHUB_SERVER_URL=base, GITHUB_REPOSITORY=owner+"/"+name,
                       GITHUB_RUN_ID="512", GITHUB_RUN_ATTEMPT="2")
            identity = feedback.run_identity(host, self.source, env)
            self.assertEqual(identity["url"], url+"/actions/runs/512/attempts/2")
            for key in env:
                with self.subTest(key=key), self.assertRaises(ValueError):
                    feedback.run_identity(host, self.source, {**env, key: "other"})
            self.assertEqual({variant for _, variant, *_ in feedback.feedback_cases(host)},
                             {host+"/"+step for step in feedback.STEPS})

    def create_groups(self, root):
        folder = root/"integration-race"/"run-one"
        folder.mkdir(parents=True)
        names = sorted(set(skips.CHECKS) | set(skips.CHECKS.values()))
        (folder/"binary-list.log").write_text("\n".join(names))
        groups = []
        for i, selected in enumerate(race.groups_for(names), 1):
            events = [dict(Test=test, Action=action, Package=race.PACKAGE)
                      for test in selected for action in ("run", "pass")]
            file = folder/f"group-{i:02d}"/"events.jsonl"
            file.parent.mkdir()
            file.write_text("".join(json.dumps(row)+"\n" for row in events))
            group = race.check_events(events, selected)
            group.update(selected=selected, testExitCode=0)
            group["events.jsonlSHA256"] = acceptance.sha(file)
            groups.append(group)
        report = dict(head=self.source["sourceCommit"], sourceFingerprint=self.source["sourceTree"], profile="race",
                      exitCode=0, coverageComplete=True, sourceUnchanged=True, status="PASS",
                      groups=groups, skipAudit=skips.audit(groups)[0], testBinarySHA256="3"*64)
        (folder/"summary.json").write_text(json.dumps(report))
        perf = root/"integration-perf.one"
        perf.mkdir()
        (perf/"rewind.txt").write_text("sample")
        (perf/"tests.log").write_text("".join(f"--- PASS: {n} (1s)\n" for n in skips.PERFORMANCE)+"PASS\n")
        return folder, perf

    def test_replay_requires_all_events_and_uninstrumented_performance(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            folder, perf = self.create_groups(root)
            result = feedback.read_race(root, self.source, io.BytesIO())
            self.assertEqual(len(result["audit"]), len(skips.CHECKS))
            self.assertEqual(sum(row["performance"] == "PASS" for row in result["audit"]), len(skips.PERFORMANCE))
            with self.assertRaises(ValueError):
                feedback.read_race(root, {**self.source, "sourceCommit": "b"*40}, io.BytesIO())
            for path in (perf/"tests.log", perf/"rewind.txt", folder/"group-01"/"events.jsonl"):
                original = path.read_bytes()
                path.write_bytes(b"")
                with self.subTest(file=path), self.assertRaises(ValueError):
                    feedback.read_race(root, self.source, io.BytesIO())
                path.write_bytes(original)
            (root/"integration-perf.two").mkdir()
            (root/"integration-perf.two"/"tests.log").write_text("PASS\n")
            with self.assertRaisesRegex(ValueError, "expected one"):
                feedback.read_race(root, self.source, io.BytesIO())

    @patch("sys.platform", "linux")
    def test_write_and_read_feedback_receipts(self):
        def example_run(source, stream):
            stream.write(b"test run completed")
            return {}

        for host in ("local", *feedback.REMOTE):
            with self.subTest(host=host), tempfile.TemporaryDirectory() as tmp:
                folder = Path(tmp)
                remote = None if host == "local" else dict(host=host, url="https://example.invalid/run")
                source = dict(self.source, testRevision="a"*64, caseRevision="b"*64, planVersion=acceptance.PLAN)
                planned = [r for r in acceptance.plan(source, {}) if r["case"] == "S16-L09"
                           and r["variant"].startswith(host+"/")]
                rows = {(r["case"], r["variant"]): dict(r) for r in planned}
                with (patch.object(feedback, "run_cycle", side_effect=example_run) as cycle,
                      patch.object(feedback, "run_skips", side_effect=example_run) as skipped,
                      patch.object(feedback, "read_race", side_effect=lambda _, *args: example_run(*args)) as loaded):
                    feedback.capture(folder, rows, list(feedback.feedback_cases(host)), "", remote)
                cycle.assert_called_once()
                self.assertEqual(skipped.call_count, int(host != "gitea"))
                self.assertEqual(loaded.call_count, int(host == "gitea"))
                self.assertEqual(acceptance.reconcile(planned, rows.values(), folder)["statuses"], {"PASS": 6})
                for row in rows.values():
                    attempt, = row["attempts"]
                    self.assertEqual(attempt["observed"], row["variant"]+" checked")
                    self.assertEqual("--feedback-host" in attempt["command"], host != "local")
                    self.assertIn("--measurement skips" if row["variant"].endswith("/skips") else "--measurement cycle",
                                  attempt["command"])

    def test_shallow_source_stops_before_any_measurement(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp)/"origin"
            clone = Path(tmp)/"shallow"
            subprocess.run(["git", "init", "-q", str(repo)], check=True)
            subprocess.run(["git", "-C", str(repo), "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid",
                            "-c", "commit.gpgsign=false", "commit", "-qm", "fixture", "--allow-empty"], check=True)
            subprocess.run(["git", "clone", "-q", "--depth=1", repo.resolve().as_uri(), str(clone)], check=True)
            with patch.object(acceptance, "ROOT", clone), patch.object(feedback, "measure") as measure:
                with self.assertRaisesRegex(ValueError, "shallow checkout"):
                    feedback.run_cycle(self.source, io.BytesIO())
                measure.assert_not_called()

    def test_separate_remote_jobs(self):
        workflow = acceptance.ROOT/".github/workflows"
        gitea = (workflow/"ci.yml").read_text()
        github = (workflow/"github-native.yml").read_text()
        build = gitea.split("\n  build:\n")[1].split("\n  release:\n")[0]
        self.assertIn("--feedback-host gitea --measurement cycle", build)
        for job in (build, github.split("\n  native:\n")[1]):
            checkout = job.split("uses: actions/checkout@", 1)[1].split("\n      - ", 1)[0]
            self.assertIn("fetch-depth: ${{ (github.ref == 'refs/heads/master' && '0') || '1' }}", checkout)
        self.assertLess(gitea.index("make ci-regression XVFB="), gitea.index("--feedback-host gitea --measurement skips"))
        self.assertIn("--feedback-host github .cache/github-ci/feedback", github)
        self.assertIn("path: .cache/github-ci/feedback/", github)
