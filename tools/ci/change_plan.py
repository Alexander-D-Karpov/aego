#!/usr/bin/env python3
"""Recommend local checks for changed files without replacing any CI gate."""

import argparse
import json
import os
from pathlib import Path, PurePosixPath
import subprocess
import sys

import affected_packages


# These are advisory starting points, not a complete dependency graph. Unknown files, build inputs and toolchain changes must fall back to the complete CI.
RULES = {
    'ci-infrastructure': ('ci-infrastructure-test', 'ci-full'),
    'go': (),
    'shared-runtime': ('test-wasm', 'component-try', 'ci-full'),
    'shared-schema': ('site-check', 'test-wasm', 'component-try', 'ci-full'),
    'generated-input': ('site-check', 'component-try', 'ci-full'),
    'sandbox-script': ('example-sandbox', 'check-physics'),
    'platformer-script': ('example-platformer', 'check-all', 'web-bench-platformer'),
    'component-demo': ('site-check', 'component-try'),
    'web-loader': ('web-smoke', 'stage12-release-check', 'component-try', 'ci-full'),
    'story': ('test-story-fast', 'test-story-wasm'),
    'docs': ('site-check', 'web-smoke', 'component-try'),
    'web': ('ci-fast', 'web-smoke', 'stage12-release-check', 'component-try'),
    'studio-web': ('studio-web-test', 'web-smoke', 'component-try'),
    'shader': ('shader-validator', 'materials-check', 'test-gl', 'web-materials',
               'web-gpu-smoke', 'web-lighting'),
    'unknown': ('ci-full',),
}


FOCUSED = {
    'shared-runtime': ('script/vm/', 'vfs/', 'contracts/'),
    'shared-schema': ('engine/schema/',),
    'web-loader': ('tools/gendocs/site/static/loader.js',),
    'debugger': ('script/debugger/', 'script/vm/', 'script/runtime/', 'script/compiler/',
                 'script/bytecode/', 'editor/panels/scripteditor/', 'editor/panels/watch/',
                 'app/run/debugger.go', 'app/edit/scripts.go', 'tests/integration/developer_tools',
                 'app/edit/debugger', 'app/edit/scenario_debug', 'app/run/scenario_debug',
                 'editor/core/context/tests.go', 'app/edit/tests.go', 'editor/shell/code.go',
                 'tests/integration/scenario'),
    'replay': ('script/vm/', 'script/runtime/', 'script/coroutine/', 'core/clock/', 'core/rewind/',
               'engine/snapshot', 'editor/core/play/', 'tests/integration/external_rewind'),
    'scenarios': ('project/scenario/', 'project/diagnostics/summary/', 'app/run/scenario',
                  'app/run/golden', 'app/run/uidriver', 'app/run/testtool', 'app/run/testworker', 'app/run/plan.go',
                  'cmd/aego/testworker', 'cmd/aego/scripts.go', 'app/edit/internal/playcopy/',
                  'app/edit/tests.go', 'editor/panels/scripteditor/', 'editor/panels/problems/',
                  'editor/shell/testresults', 'tests/integration/scenario', 'app/edit/scenario',
                  'tests/integration/gameui_driver',
                  'editor/core/context/tests.go', 'editor/shell/code.go'),
    'migration': ('app/projects/upgrade/', 'project/refactor/', 'project/preserve',
                  'app/edit/upgrade', 'engine/module/sections'),
    'packages': ('vfs/pakfs/', 'app/export/', 'runtime/bundle/', 'runtime/player/'),
    'web-ranges': ('vfs/pakfs/', 'app/export/web', 'app/export/offline', 'app/export/packages',
                   'runtime/player/', 'tools/websmoke/offline.mjs'),
    'installers': ('tools/release/', 'tools/ci/test_protocol_install', 'tests/update/', 'install.sh'),
}
RULES.update({
    'debugger': ('test-debugger',),
    'replay': ('test-portable-replay',),
    'scenarios': ('test-scenarios',),
    'migration': ('test-project-upgrade',),
    'packages': ('test-content-packages',),
    'web-ranges': ('test-web-ranges',),
    'installers': ('test-installers',),
})


def categories(name):
    path = PurePosixPath(name)
    if not name or path.is_absolute() or any(part in ('', '.', '..') for part in name.split('/')):
        raise ValueError('invalid changed path: ' + repr(name))
    lower = name.lower()
    basename = path.name.lower()
    if (name.startswith(('.github/', 'tools/ci/')) or basename in
            ('makefile', 'go.mod', 'go.sum', 'go.work', 'go.work.sum', 'dockerfile',
             'package.json', 'package-lock.json') or
            basename.endswith(('.mk', '.sh', '.ps1', '.yml', '.yaml'))):
        return ['ci-infrastructure']
    if name.endswith('.aes') and name.startswith('examples/physics-sandbox/scripts/'):
        return ['sandbox-script']
    if name.endswith('.aes') and name.startswith('examples/platformer-stable/scripts/'):
        return ['platformer-script']
    if (name.startswith(('engine/res/docs/try/', 'modules/')) and '/res/docs/try/' in name
            and name.endswith(('.aetry', '.demo.json'))):
        return ['component-demo']
    if name.endswith('.go'):
        return ['go']
    if lower.endswith(('.glsl', '.vert', '.frag', '.aesh')):
        return ['shader']
    if name.startswith('tools/artstudio/release/web/') and lower.endswith(('.js', '.mjs', '.cjs', '.css', '.html')):
        return ['studio-web']
    if name.startswith(('tools/websmoke/', 'tools/gendocs/site/static/')) and lower.endswith(
            ('.js', '.mjs', '.cjs', '.css', '.html')):
        return ['web']
    if name.startswith(('docs/', 'engine/res/docs/')) and lower.endswith(('.md', '.markdown')):
        return ['docs']
    return ['unknown']


def plan(root, paths):
    groups = []
    targets = set()
    go_paths = []
    for name in sorted(set(paths)):
        names = categories(name)
        names.extend(area for area, prefixes in FOCUSED.items() if name.startswith(prefixes))
        if name.endswith(('.scenario.json', '.ui.json', '_test.aes')):
            names.append('scenarios')
        names = list(dict.fromkeys(names))
        if name.startswith(("format/dialogue/", "format/sequence/", "format/captions/", "format/matroska/",
                            "format/capture/", "core/mediatime/", "modules/audio/core/mix/", "render/recording/",
                            "modules/narrative/", "examples/last-signal/", "tools/mediaprobe/", "tests/storyreplay/")):
            names.append("story")
        if name.startswith('tools/gen') and not name.startswith('tools/gendocs/site/static/'):
            names.append('generated-input')
        groups.append({'path': name, 'categories': names})
        for category in names:
            targets.update(RULES[category])
        if 'go' in names:
            go_paths.append(name)
    packages = []
    go_graph_error = None
    if go_paths:
        try:
            packages = affected_packages.affected_packages(root, go_paths)
            if not packages:
                raise ValueError('Go changes produced an empty host package graph')
        except (OSError, ValueError, UnicodeError, json.JSONDecodeError, subprocess.SubprocessError) as error:
            go_graph_error = str(error)
            targets.add('ci-full')
    return {
        'schema': 1,
        'scope': 'local advisory only; no checks were run and the full CI remains mandatory',
        'full_ci_required': True,
        'changes': groups,
        'suggested_make_targets': sorted(targets),
        'full_plan_reasons': [dict(path=change['path'], reason=category)
                              for change in groups for category in change['categories']
                              if 'ci-full' in RULES[category]],
        'host_go_packages': packages,
        'host_go_graph_error': go_graph_error,
        'limitations': ['Go packages cover only the current host graph and build configuration',
                        'non-Go suggestions are not a complete dependency graph',
                        'Git and working-tree observations are not atomic'],
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base', default='origin/master')
    args = parser.parse_args()
    try:
        root = Path(os.fsdecode(affected_packages.run(
            ['git', 'rev-parse', '--show-toplevel'], Path.cwd())).strip()).resolve(strict=True)
        paths = affected_packages.changed_paths(root, args.base)
        result = plan(root, paths)
        result['base'] = args.base
        print(json.dumps(result, indent=2, ensure_ascii=True))
        return 0
    except (OSError, ValueError, UnicodeError, json.JSONDecodeError, subprocess.SubprocessError) as error:
        print('change plan failed: ' + str(error), file=sys.stderr)
        return 2


if __name__ == '__main__':
    raise SystemExit(main())
