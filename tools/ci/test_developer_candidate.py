"""Candidate checks against fixture jobs. These tests never submit a CI verdict."""

from copy import deepcopy
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import developer_candidate as candidate


class CandidateTest(unittest.TestCase):
    def test_finalization_refuses_an_unverified_case_or_an_exception(self):
        labels = ("local", "gitea", "github", "isolated-report")
        rows = [dict(case="S16-L10", variant="final/"+name, status="NOT_RUN", attempts=[]) for name in labels]
        sample = dict(case="S16-B05", variant="native", status="PASS")
        candidate.check_input([sample, *rows])
        for invalid in (rows[:-1], [*rows, dict(sample, exception={"id": "x"})],
                        [*rows, dict(sample, status="NOT_RUN")], [*rows, dict(sample, status="BLOCKED")],
                        [*rows, dict(sample, status="FAIL")], [*rows, *rows]):
            with self.assertRaises(ValueError):
                candidate.check_input(invalid)

    @patch.object(candidate.services, "pages")
    @patch.object(candidate.services, "github")
    def test_latest_native_attempt_per_host(self, api, pages):
        run = dict(id=123, head_sha="a"*40, head_branch="master", path=".github/workflows/github-native.yml",
                   status="completed", conclusion="success", event="push", run_attempt=2,
                   html_url="https://example.invalid/actions/runs/123")
        api.return_value = run
        jobs = [dict(name=name, id=i, head_sha=run["head_sha"], run_id=123, run_attempt=1, status="completed",
                     conclusion="success", started_at="start", completed_at="end", html_url="https://example.invalid/job")
                for i, name in enumerate(sorted(candidate.services.NATIVE_JOBS))]
        jobs.append(dict(jobs[0], run_attempt=2))
        jobs[0]["conclusion"] = "failure"
        pages.return_value = jobs
        result = candidate.github_results(123, run["head_sha"])
        self.assertEqual(result["jobs"][jobs[0]["name"]]["attempt"], 2)
        for invalid in [jobs[:-1], jobs[2:], jobs+jobs[:1], jobs+[dict(jobs[2], run_attempt=3)],
                        jobs+[dict(jobs[1], run_attempt=2, head_sha="b"*40)]]:
            pages.return_value = invalid
            with self.assertRaises(ValueError):
                candidate.github_results(123, run["head_sha"])
        with self.assertRaises(ValueError):
            candidate.github_results(456, run["head_sha"])

    def test_partial_rerun_keeps_only_real_executions(self):
        job = dict(id=1, name="linux amd64 native", run_id=123, head_sha="a"*40, run_attempt=1,
                   created_at="2026-12-31T08:00:00Z", started_at="2026-12-31T08:01:00Z",
                   completed_at="2026-12-31T08:02:00Z", status="completed", conclusion="success",
                   runner_id=100, steps=[{"name": "test", "conclusion": "success"}])
        copied = dict(job, id=2, created_at="2026-12-31T09:00:00Z", run_attempt=2)
        rerun = dict(copied, started_at="2026-12-31T09:01:00Z", completed_at="2026-12-31T09:02:00Z")
        self.assertEqual(list(candidate.github_executions([copied, job])), [job])
        self.assertEqual(list(candidate.github_executions([rerun, job])), [job, rerun])
        for invalid in ([copied], [job, dict(copied, runner_id=101)], [job, dict(copied, steps=[])],
                        [job, dict(copied, conclusion="failure")], [job, dict(copied, head_sha="b"*40)]):
            with self.assertRaises(ValueError):
                list(candidate.github_executions(invalid))

    def test_timings_from_another_commit_or_job_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            report = Path(tmp)
            detail = dict(host="github", attempt="1", run="11")
            record = dict(kind="feedback", sha256="hash", path="feedback.json")
            run = dict(run="11", commit="a"*40, attempt="2", jobs={"linux amd64 native": dict(attempt=1)})
            data = dict(status="PASS", ci=detail, timings=dict(commit=run["commit"], sourceTree="tree"))
            (report/"feedback.json").write_text(json.dumps(data))
            rows = [dict(case="S16-L09", variant="github/"+step, sourceTree="tree",
                         attempts=[dict(buildId="hash", evidence=[record])])
                    for step in ("cold", "warm", "skips", "shard", "partial", "shared-input")]
            candidate.check_feedback(report, rows, "github", run)
            later = deepcopy(run)
            later["jobs"]["linux amd64 native"]["attempt"] = 2
            for invalid in (later, dict(run, commit="b"*40), dict(run, run="22")):
                with self.assertRaises(ValueError):
                    candidate.check_feedback(report, rows, "github", invalid)
            with self.assertRaises(ValueError):
                candidate.check_feedback(report, rows[:-1], "github", run)
