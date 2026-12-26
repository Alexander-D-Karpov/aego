import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


class StandaloneDependencyBudgetTest(unittest.TestCase):
    def run_budget(self, extra_dependency):
        with tempfile.TemporaryDirectory() as tmp:
            artifact = Path(tmp)
            manifest = {
                'wasm': {'path': 'assets/core.wasm', 'bytes': 100},
                'previewWasm': {'path': 'assets/preview.wasm', 'bytes': 200},
                'files': [
                    {'path': 'assets/core.wasm.gz', 'bytes': 50},
                    {'path': 'assets/preview.wasm.gz', 'bytes': 100},
                ],
            }
            (artifact / 'manifest.json').write_text(json.dumps(manifest))
            (artifact / 'dependency-audit.txt').write_text(
                'fmt\ngo.akarpov.ru/aego/modules/art/document\ngo.akarpov.ru/aego/tools/artstudio/host\n'
                'go.akarpov.ru/aego/tools/artstudio/wasm\n' + extra_dependency + '\n'
            )
            (artifact / 'preview-dependency-audit.txt').write_text('go.akarpov.ru/aego/modules/art/document\n')
            return subprocess.run(
                [sys.executable, str(Path(__file__).with_name('budgets.py')),
                 '--artifact', str(artifact)],
                capture_output=True, text=True, check=False,
            )

    def test_only_the_explicit_internal_codec_is_allowed(self):
        result = self.run_budget('go.akarpov.ru/aego/modules/art/document/internal/aseprite')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)['standaloneBudget'], 'PASS')
        for forbidden in ('go.akarpov.ru/aego/modules/art/document/internal', 'go.akarpov.ru/aego/modules/art/document/internal/other',
                          'go.akarpov.ru/aego/modules/art/document/internal/aseprite/other', 'go.akarpov.ru/aego/editor/shell'):
            with self.subTest(dependency=forbidden):
                result = self.run_budget(forbidden)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('unexpected engine dependency: ' + forbidden, result.stderr)


if __name__ == '__main__':
    unittest.main()
