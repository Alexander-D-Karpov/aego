"""Remote measurements must belong to one run and reuse its own complete test groups."""

import io
import json
from pathlib import Path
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

    def test_separate_remote_jobs(self):
        workflow = acceptance.ROOT/".github/workflows"
        gitea = (workflow/"ci.yml").read_text()
        github = (workflow/"github-native.yml").read_text()
        self.assertIn("--feedback-host gitea --measurement cycle", gitea.split("\n  build:\n")[1])
        self.assertLess(gitea.index("make ci XVFB="), gitea.index("--feedback-host gitea --measurement skips"))
        self.assertIn("--feedback-host github .cache/github-ci/feedback", github)
        self.assertIn("path: .cache/github-ci/feedback/", github)
