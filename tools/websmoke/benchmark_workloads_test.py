"""Verify the current site and each historical benchmark independently."""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

import platformer_bench
import stage12_bench


ROOT = Path(__file__).resolve().parents[2]
SITE_BASELINE = ROOT / 'tools/websmoke/bench-site-demo-baseline.json'
SOURCE_SCENE_SHA256 = '6cea61e2a9b69c3dcbf80c3944ae7545e4f6874881a8131f52f6643ec667ecec'
SITE_SCENE_SHA256 = 'f82f78d1518de6bd533af873038f9fc0792e197b457bcdb487d34fe0adfcf22b'
HUD = platformer_bench.HUD


class BenchmarkWorkloadsTest(unittest.TestCase):
    def test_ci_keeps_distinct_gates(self):
        with tempfile.TemporaryDirectory(prefix='aego-bench-make-test-') as directory:
            env = dict(os.environ, HOME=directory, XDG_CONFIG_HOME=directory, GOTELEMETRY='off')
            for name in ('MAKEFLAGS', 'MFLAGS', 'MAKELEVEL', 'GNUMAKEFLAGS'):
                env.pop(name, None)
            result = subprocess.run(['make', '-f', 'Makefile', '-qp', 'GOOS=linux', 'GOARCH=amd64', 'ci'],
                                    cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                    text=True, stdin=subprocess.DEVNULL, timeout=30)
            self.assertIn(result.returncode, (0, 1), result.stderr)
            lines = result.stdout.splitlines()
            targets = [line for line in lines if line.startswith('ci: ') and ':=' not in line]
            self.assertEqual(len(targets), 1, targets)
            deps = set(targets[0].split()[1:])
            self.assertTrue({'web-smoke', 'web-bench-platformer', 'web-bench-stage12',
                             'web-platformer-fixture-test', 'web-stage12-fixture-test', 'web-bench-legacy-site',
                             'web-bench-hud', 'web-bench-scout'} <= deps)
            assignments = [line for line in lines if line.startswith('ci: WEB_BENCH_BASELINE := ')]
            self.assertEqual(assignments, ['ci: WEB_BENCH_BASELINE := ' + str(SITE_BASELINE)])
            current = SITE_BASELINE.with_name('bench-site-responsive-baseline.json')
            self.assertIn('ci: WEB_CURRENT_BASELINE := ' + str(current), lines)

    def test_scout_workload_keeps_the_recorded_five_samples(self):
        path = SITE_BASELINE.with_name('bench-site-scout-baseline.json')
        self.assertEqual(platformer_bench.digest(path),
                         '702080f36fbd905e25158ddc2da8c203b6ae4eeea61e1e42b67cce6ae611f9be')
        before = json.loads(platformer_bench.HUD_BASELINE.read_text())['swiftshader']['results']['chromium']['summary']
        data = json.loads(path.read_text())['swiftshader']
        meta = data['meta']
        self.assertEqual((meta['viewport'], meta['warmup'], meta['frames']), ('1280x720', 120, 600))
        rows = data['results']['chromium']['runs']
        self.assertEqual(len(rows), 5)
        for sample in rows:
            self.assertEqual(sample['frames'], 600)
            self.assertEqual(sample['errors'], [])
            self.assertIn('SwiftShader', sample['renderer'])
            self.assertEqual(round((sample['drawsPerFrame'] - before['drawsPerFrame']) * 600), 80)
            self.assertLess(sample['frameBytesPerFrame'], before['frameBytesPerFrame'])

    def test_original_baselines_and_replay_remain_pinned(self):
        self.assertEqual(platformer_bench.digest(platformer_bench.BASELINE), platformer_bench.BASELINE_SHA256)
        self.assertEqual(platformer_bench.digest(platformer_bench.REPLAY), platformer_bench.REPLAY_SHA256)
        self.assertEqual(platformer_bench.digest(SITE_BASELINE), platformer_bench.SITE_BASELINE_SHA256)
        self.assertEqual(stage12_bench.digest(stage12_bench.BASELINE), stage12_bench.BASELINE_SHA256)
        self.assertEqual(stage12_bench.digest(stage12_bench.FIXTURE), stage12_bench.FIXTURE_SHA256)

    def test_pre_hud_and_original_exports_keep_all_pinned_bytes(self):
        for restore in (platformer_bench.restore_site_workload, platformer_bench.restore_original_workload):
            with self.subTest(restore=restore.__name__), tempfile.TemporaryDirectory() as scratch:
                project = Path(scratch)
                copied = platformer_bench.copy_tracked_project(ROOT, project)
                hud = platformer_bench.restore_hud_workload(project, copied)
                restore(project, hud)

    def test_scout_ui_overlay_is_private_and_rejects_unrelated_changes(self):
        with tempfile.TemporaryDirectory() as scratch:
            project = Path(scratch)
            copied = platformer_bench.copy_tracked_project(ROOT, project)
            source = copied.copy()
            profile = 'assets/player-profile.aeui'
            (project / profile).write_bytes(b'changed demo profile')
            copied[platformer_bench.PROJECT + '/' + profile] = platformer_bench.digest(project / profile)
            hud = platformer_bench.restore_hud_workload(project, copied)
            self.assertEqual(platformer_bench.inventory_digest(hud), platformer_bench.HUD_INPUTS_SHA256)
            self.assertEqual(platformer_bench.digest(ROOT / platformer_bench.PROJECT / profile),
                             source[platformer_bench.PROJECT + '/' + profile])
            self.assertNotEqual(hud, copied)
            unrelated = 'project.aego'
            (project / unrelated).write_bytes(b'changed project')
            copied[platformer_bench.PROJECT + '/' + unrelated] = platformer_bench.digest(project / unrelated)
            with self.assertRaisesRegex(ValueError, 'Scout project differs'):
                platformer_bench.restore_hud_workload(project, copied)

    def test_site_scene_and_its_reference_are_independently_pinned(self):
        with tempfile.TemporaryDirectory() as scratch:
            project = Path(scratch)
            copied = platformer_bench.copy_tracked_project(ROOT, project)
            current = project / 'scenes/main.aescene'
            self.assertIn(b'name="Scout"', current.read_bytes())
            self.assertIn(b'Briefing=asset(', current.read_bytes())
            self.assertIn(b'go.akarpov.ru/aego', (project / 'go.mod').read_bytes())
            platformer_bench.restore_hud_workload(project, copied)
            scene = current.read_bytes()
        self.assertEqual(platformer_bench.digest(platformer_bench.HUD_BASELINE), platformer_bench.HUD_BASELINE_SHA256)
        self.assertEqual(scene.count(HUD), 1)
        self.assertEqual(hashlib.sha256(scene.replace(HUD, b'')).hexdigest(), SOURCE_SCENE_SHA256)
        self.assertEqual(hashlib.sha256(scene).hexdigest(),
                         '0cdbbab1511fdaa85b4b0a0c10051a4d299b588739472889be26e14442cf455b')
        spec = importlib.util.spec_from_file_location('site_demo_prepare', ROOT / 'tools/site_demo_prepare.py')
        prepare = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(prepare)
        prepared = prepare.close_checkpoint_gap(scene.decode('utf-8')).encode('utf-8')
        self.assertEqual(hashlib.sha256(prepared.replace(HUD, b'')).hexdigest(), SITE_SCENE_SHA256)
        self.assertEqual(hashlib.sha256(prepared).hexdigest(),
                         'bf2bfe0f40296bc602d544117be1f3b8679406fff5113fb5dce8c5ccff54c9c3')
        baseline = json.loads(SITE_BASELINE.read_text())['swiftshader']
        self.assertEqual(baseline['meta']['viewport'], '1280x720')
        self.assertEqual((baseline['meta']['warmup'], baseline['meta']['frames']), (120, 600))
        result = baseline['results']['chromium']
        self.assertGreaterEqual(len(result['runs']), 5)
        for row in result['runs']:
            self.assertEqual(row['frames'], 600)
            self.assertEqual(row['errors'], [])
            self.assertIn('SwiftShader', row['renderer'])
            self.assertEqual(row['drawsPerFrame'], 14.835)
        old = json.loads(platformer_bench.BASELINE.read_text())['swiftshader']['results']['chromium']['summary']
        self.assertLessEqual(result['summary']['frameBytesPerFrame'], old['frameBytesPerFrame'])


if __name__ == '__main__':
    unittest.main()
