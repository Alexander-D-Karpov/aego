import json
import os
import subprocess
import sys
import tempfile
import threading
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

import integration_skips
from integration_race import PACKAGE, check_batches, check_events, command, groups_for, log_tail, names_from, run_group, run_groups, selector


class IntegrationRaceEnumerationTests(unittest.TestCase):
    def event(self, name, action, output=''):
        return {'Package': PACKAGE, 'Test': name, 'Action': action, 'Output': output}

    def test_failed_group_log_is_bounded_and_optional(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / 'test.log'
            self.assertIn('Unable to read', log_tail(path))
            path.write_bytes(b'prefix' * 2000 + b'failure')
            self.assertEqual(log_tail(path, 7), 'failure')

    def test_names_and_groups_cover_every_seed_once(self):
        names = names_from('TestOne\nTestTwo\nExampleValue\nFuzzInput\nok  go.akarpov.ru/aego/tests/integration\n')
        groups = groups_for(names)
        self.assertEqual(sorted(name for group in groups for name in group), names)
        self.assertTrue(all(selector(group).startswith('^(') for group in groups))
        with self.assertRaises(ValueError):
            names_from('ok  package\n')
        with self.assertRaises(ValueError):
            names_from('TestOne\nTestOne\n')
        with self.assertRaises(ValueError):
            selector([])

    def test_native_and_nonative_use_the_same_build_tags_for_selection_and_execution(self):
        runner = Path(__file__).resolve().with_name("integration_race.py")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            package = root / "tests/integration"
            package.mkdir(parents=True)
            env = dict(os.environ, GOWORK="off", GOFLAGS="")
            subprocess.run(["git", "init", "-q"], cwd=root, env=env, check=True)
            (root / "go.mod").write_text("module go.akarpov.ru/aego\n\ngo 1.23\n")
            (package / "common_test.go").write_text(
                'package integration\nimport "testing"\n' +
                ''.join(f'func TestCase{i}(t *testing.T) {{}}\n' for i in range(11)))
            profiles = {"native": ("!aego_nonative", "TestNative"), "nonative": ("aego_nonative", "TestNonative")}
            for profile, (tag, name) in profiles.items():
                (package / f"{profile}_test.go").write_text(
                    f'//go:build {tag}\n\npackage integration\nimport "testing"\nfunc {name}(t *testing.T) {{}}\n')
            (root / ".gitignore").write_text("/.cache/\n")
            for profile, (_, name) in profiles.items():
                with self.subTest(profile=profile):
                    result = subprocess.run([sys.executable, "-B", str(runner), "--profile", profile,
                                             "--root", str(root), "--allow-unborn", "--require-no-skip"],
                                            cwd=root, env=env, text=True, capture_output=True, timeout=120)
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    report, = root.glob(f".cache/integration-{profile}/run-*/summary.json")
                    data = json.loads(report.read_text())
                    self.assertEqual((data["profile"], data["status"], data["race"]), (profile, "PASS", False))
                    self.assertEqual(len(data["groups"]), 8)
                    self.assertEqual(data['workers'], 1)
                    self.assertEqual({g["timeout"] for g in data["groups"]}, {"10m"})
                    self.assertCountEqual([n for g in data["groups"] for n in g["selected"]],
                                          [name] + [f"TestCase{i}" for i in range(11)])

    def test_missing_duplicate_and_unexpected_results_cannot_pass(self):
        expected = ['TestOne', 'TestTwo']
        valid = [self.event(name, action) for name in expected for action in ('run', 'pass')]
        self.assertTrue(check_events(valid, expected)['coverageComplete'])
        self.assertFalse(check_events(valid[:-1], expected)['coverageComplete'])
        self.assertFalse(check_events(valid + [self.event('TestOne', 'pass')], expected)['coverageComplete'])
        self.assertFalse(check_events(valid + [self.event('TestOther', 'run')], expected)['coverageComplete'])

    def test_skips_are_distinct_and_subtest_failures_are_retained(self):
        events = [self.event('TestOne', 'run'), self.event('TestOne/part', 'run'),
                  self.event('TestOne/part', 'output', 'SKIP: unavailable device\n'),
                  self.event('TestOne/part', 'skip'), self.event('TestOne', 'pass')]
        result = check_events(events, ['TestOne'])
        self.assertTrue(result['coverageComplete'])
        self.assertEqual(result['topLevel']['TestOne'], 'PASS')
        self.assertEqual(result['skipped'][0]['acceptance'], 'UNVERIFIED')
        events[3] = self.event('TestOne/part', 'fail')
        self.assertIn('TestOne/part', check_events(events, ['TestOne'])['failures'])

    def test_subtests_must_finish_once(self):
        events = [self.event('TestOne', 'run'), self.event('TestOne/sub', 'run'),
                  self.event('TestOne/sub', 'pass'), self.event('TestOne', 'pass')]
        self.assertTrue(check_events(events, ['TestOne'])['coverageComplete'])
        for bad in (events[:2] + events[3:], events[:1] + events[2:], events[:2] + events[1:]):
            self.assertFalse(check_events(bad, ['TestOne'])['coverageComplete'])

    def test_partial_or_duplicated_group_is_rejected(self):
        names = ['TestOne', 'TestTwo']
        groups = [dict(selected=[n], coverageComplete=True, topLevel={n: 'PASS'}) for n in names]
        self.assertFalse(check_batches(names, groups, 'race'))
        self.assertTrue(check_batches(names, groups[:1], 'race'))
        self.assertTrue(check_batches(names, groups + groups, 'race'))
        groups[1]['topLevel'] = {}
        self.assertTrue(check_batches(names, groups, 'race'))

    def test_historical_skips_need_independent_evidence(self):
        checks = integration_skips.CHECKS
        self.assertEqual(len(checks), 17)
        make = (Path(__file__).resolve().parents[2] / "Makefile").read_text()
        tests = make.split('INTEGRATION_PERF_TESTS := ', 1)[1].splitlines()[0].split()
        self.assertCountEqual(tests, integration_skips.PERFORMANCE)
        results = dict.fromkeys(set(checks) | set(checks.values()), 'PASS')
        name = 'TestCodexCallsAnEditorTool'
        results[name] = 'SKIP'
        group = dict(topLevel=results, skipped=[dict(name=name, requires='AEGO_CODEX_SMOKE',
                                                    reasonOutput='set AEGO_CODEX_SMOKE=1')])
        rows, errors = integration_skips.audit([group])
        self.assertFalse(errors)
        record, = [row for row in rows if row['test'] == name]
        self.assertEqual((record['race'], record['functionalRace']), ('SKIP', 'PASS'))
        self.assertIn('AEGO_CODEX_SMOKE=1', record['rerun'])
        self.assertTrue(all(row['rerun'] and row['requirements'] for row in rows))
        group['skipped'].append(dict(name=checks[name]+'/nested', requires='a device'))
        self.assertTrue(integration_skips.audit([group])[1])
        group['skipped'].pop()
        results.pop(checks[name])
        self.assertTrue(integration_skips.audit([group])[1])
        results[checks[name]] = 'PASS'
        group['skipped'].clear()
        self.assertTrue(integration_skips.audit([group])[1])

    def test_audit_does_not_opt_in_to_external_services(self):
        import developer_feedback as feedback
        inputs = {key: '1' for _, key, _ in integration_skips.PROVIDERS.values()}
        seen = []
        def run(names, env, stream, race):
            seen.append((race, set(names)))
            for key in inputs.keys() - {'AEGO_CODEX_PROTOCOL_CLI'}:
                self.assertNotIn(key, env)
            if not race:
                Path(env['AEGO_REWIND_MEASURE']).write_text('recorded')
            return dict(topLevel=dict.fromkeys(names, 'PASS'))
        with mock.patch.dict(os.environ, inputs), mock.patch.object(feedback, 'inventory', return_value={'worktreeSHA256':'t'}), \
                mock.patch.object(feedback, 'integration_run', side_effect=run), tempfile.TemporaryFile() as log:
            result = feedback.run_skips(dict(sourceTree='t', sourceCommit='c'), log)
        self.assertEqual(len(result['audit']), 17)
        self.assertEqual(seen[1], (False, set(integration_skips.PERFORMANCE)))
        self.assertTrue(seen[0][0])
        self.assertTrue(set(integration_skips.CHECKS.values()) <= seen[0][1])

    def test_skips_require_a_known_test_profile_and_reason(self):
        def check(name, reason, profile='race'):
            group = dict(selected=[name], coverageComplete=True, topLevel={name: 'SKIP'},
                         skipped=[dict(name=name, reasonOutput=reason)])
            return check_batches([name], [group], profile)

        race = 'frame allocations are not comparable under the race detector'
        self.assertFalse(check('TestPaletteFrameAllocs', race))
        self.assertTrue(check('TestPaletteFrameAllocs', race, 'native'))
        self.assertTrue(check('TestPaletteFrameAllocs', 'unknown'))
        self.assertTrue(check('TestReferrersAndReplace', 'missing test fixture'))
        with mock.patch.dict(os.environ, {}, clear=True):
            self.assertFalse(check('TestLiveAgentVision', 'opt in with AEGO_LIVE_VISION_PROVIDER'))
            os.environ['AEGO_LIVE_VISION_PROVIDER'] = 'codex'
            self.assertTrue(check('TestLiveAgentVision', 'opt in with AEGO_LIVE_VISION_PROVIDER'))

    def test_group_reports_failed_tests_without_accepting_failed_exits(self):
        cases = [
            (0, 'pass', 'PASS'),
            (0, 'skip', 'COMPLETED_WITH_SKIPS'),
            (1, 'fail', 'FAIL'),
            (1, 'pass', 'FAIL'),
            (0, None, 'FAIL'),
        ]
        for exit_code, terminal, status in cases:
            with self.subTest(exit_code=exit_code, terminal=terminal), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                events = [self.event('TestOne', 'run')]
                if terminal:
                    events += [self.event('TestOne', 'output', 'diagnostic\n'), self.event('TestOne', terminal)]

                def fake_command(argv, cwd, log, **kwargs):
                    self.assertFalse(kwargs['check'])
                    log.write_bytes(b'raw test output\n')
                    log.with_suffix('.exit').write_text(str(exit_code) + '\n')
                    return exit_code

                def fake_converter(argv, **kwargs):
                    kwargs['stdout'].write(b''.join((json.dumps(e) + '\n').encode() for e in events))
                    return SimpleNamespace(returncode=0)

                with mock.patch('integration_race.command', side_effect=fake_command), \
                     mock.patch('integration_race.subprocess.run', side_effect=fake_converter):
                    result = run_group(root / 'integration.test', ['TestOne'], root, root / 'group')
                self.assertEqual(result['status'], status)
                self.assertEqual(result['testExitCode'], exit_code)
                if terminal == 'fail':
                    self.assertEqual(result['failures'], ['TestOne'])
                    self.assertTrue((root / 'group' / 'events.jsonl').is_file())
                if exit_code:
                    self.assertIn('test binary exited', result['error'])

    def test_race_workers_keep_plan_order_and_isolated_buffers(self):
        ready = threading.Barrier(2, timeout=5)
        last = threading.Event()
        folders = {}

        def run(argv, cwd, log, **kwargs):
            name = 'TestOne' if 'TestOne' in argv[-1] else 'TestTwo'
            temp = Path(kwargs['env']['TMPDIR'])
            self.assertEqual(temp.parent, log.parent)
            self.assertTrue(temp.is_dir())
            folders[name] = temp
            ready.wait()
            if name == 'TestOne':
                self.assertTrue(last.wait(5))
            else:
                last.set()
            log.write_text(name)
            code = int(name == 'TestTwo')
            log.with_suffix('.exit').write_text(str(code))
            return code

        def convert(argv, **kwargs):
            name = kwargs['stdin'].read().decode()
            for event in ('run', 'pass' if name == 'TestOne' else 'fail'):
                kwargs['stdout'].write((json.dumps(self.event(name, event))+'\n').encode())
            return SimpleNamespace(returncode=0)

        with (tempfile.TemporaryDirectory() as tmp,
              mock.patch('integration_race.command', side_effect=run),
              mock.patch('integration_race.subprocess.run', side_effect=convert),
              mock.patch('builtins.print')):
            root = Path(tmp)
            plan = [['TestOne'], ['TestTwo']]
            groups = run_groups(root/'suite', plan, root, root, 30, 2)
            self.assertEqual([g['selected'] for g in groups], plan)
            self.assertEqual([g['status'] for g in groups], ['PASS', 'FAIL'])
            self.assertEqual(len(set(folders.values())), 2)
            self.assertFalse(any(path.exists() for path in folders.values()))
            self.assertEqual([g['timeout'] for g in groups], ['30m', '30m'])

    def test_command_only_allows_failed_exit_when_explicitly_requested(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            argv = [sys.executable, '-c', 'raise SystemExit(7)']
            with self.assertRaises(RuntimeError):
                command(argv, root, root / 'checked.log')
            code = command(argv, root, root / 'unchecked.log', check=False)
            self.assertEqual(code, 7)
            self.assertEqual((root / 'unchecked.exit').read_text(), '7\n')


if __name__ == '__main__':
    unittest.main()
