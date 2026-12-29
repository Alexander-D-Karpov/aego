#!/usr/bin/env python3
"""Gate the original tracked platformer against its existing web baseline.

The website demo deliberately adjusts one floor; it is a different workload.
Only tracked project inputs are copied to a private directory. Nothing is
exported into the user's project or into the site directory.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import subprocess
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[2]
PROJECT = 'examples/platformer-stable'
BASELINE = ROOT / 'tools/websmoke/bench-platformer-head-baseline.json'
BASELINE_SHA256 = '15eaf504785fb0b4c4468ee18a52a7fee4a6060dcce3091ceab64f2f38d6bea5'
REPLAY = ROOT / 'tests/integration/testdata/platformer_run.aeinput'
REPLAY_SHA256 = 'a59af4a9456873767ff6b84dd3944e585849b99a9c7726983d960ffd7acafeb1'
# This tracked input set is byte-identical to the platformer at a46347e2, where the original platformer reference was recorded.
PROJECT_SHA256 = '8b4ceeff7b06ca3e7a4eb043d21ba8f9d89f63f7e5e5c38284bef677880d6ce7'
FIXTURES = ROOT / 'tools/websmoke/fixtures'
ORIGINAL_INPUTS = {
    PROJECT + '/scenes/main.aescene': FIXTURES / 'platformer-main.aescene',
    PROJECT + '/scripts/lightingdemo/lighting.aes': FIXTURES / 'platformer-lighting.aes',
    PROJECT + '/scripts/player/player.aes': FIXTURES / 'platformer-player.aes',
}
# Restore only the inputs that diverged from the pinned benchmarks.
SCOUT_UI_FIXTURE = FIXTURES / 'platformer-scout.zip'
SCOUT_UI_FILES = {'assets/foundry.aeloc', 'assets/foundry.aeui', 'assets/player-profile.aeui',
                  'scripts/player/player.aes'}
HUD_FIXTURE = FIXTURES / 'platformer-hud.zip'
HUD_FILES = {'project.aego', 'scenes/main.aescene', 'assets/foundry.aeloc',
             'assets/foundry.aeui', 'scripts/player/player.aes'}
SCOUT_FILES = {'assets/audio/enemy_die.wav', 'assets/audio/hit.wav', 'assets/audio/jump_a.wav',
               'assets/audio/jump_b.wav', 'assets/sprites/cavern_gallery.png',
               'assets/sprites/cavern_gallery.png.meta', 'scenes/cavern.aescene', 'native/module.go', 'go.mod'}
SCOUT_INPUTS_SHA256 = 'b3b19e590c6ff416ae5e0c781fa97b88b4961fdd2cd51d651d42e881f3cb101f'
HUD_INPUTS_SHA256 = '4a1183987b9b5054e8cb95b7284a17d3a47685a136c9638013d6d7c66f64b63b'
SCOUT_BASELINE = ROOT / 'tools/websmoke/bench-site-scout-baseline.json'
SCOUT_BASELINE_SHA256 = '702080f36fbd905e25158ddc2da8c203b6ae4eeea61e1e42b67cce6ae611f9be'
HUD_BASELINE = ROOT / 'tools/websmoke/bench-site-hud-baseline.json'
HUD_BASELINE_SHA256 = '617e45e45470f3e33d806156226079ecfedce30e26d24a8c8a3e991916628644'
# The progress renderer dropped an occluded rectangle. Retain original timing and allocation budgets.
PROGRESS_COUNTERS = {
    HUD_BASELINE: 'a79879fc4838a0a7ba25a5aa90230bbd1e10731f547d8121e60350bf227040b2',
    SCOUT_BASELINE: '485e803e8af0ce22d7ff7fe21129c2bf409b5d64a1749ce68ee8aab9f4416934',
}
ORIGINAL_FILES = FIXTURES / 'platformer-files.txt'
MAX_FILE_BYTES = 64 * 1024 * 1024
MAX_PROJECT_BYTES = 256 * 1024 * 1024
MAX_FILES = 10000
SITE_BASELINE_SHA256 = '1c0112634b1dda865be0900710864a5821649bcccb3637badda2c3216c1b735f'
SITE_INPUTS_SHA256 = '439c42a0d494cd19271f5382dc0251c509dd6159546921526600c93461b05a38'
HUD = b"""    component "gameui.UIRoot" version=1 {
      document=asset("14a1000000000000000000000000ff02")
      player=-1
      order=1
      visible=true
      scale=1
    }
"""


def digest(path, limit=None):
    h = hashlib.sha256()
    size = 0
    with path.open('rb') as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b''):
            size += len(chunk)
            if limit is not None and size > limit:
                raise ValueError('file exceeds the copy budget: ' + str(path))
            h.update(chunk)
    return h.hexdigest()


def copy_tracked_project(root, dest):
    """Copy only clean, regular tracked files; reject staged edits and symlinks."""
    root = Path(root).resolve(strict=True)
    dest = Path(dest)
    if dest.is_symlink() or not dest.is_dir() or any(dest.iterdir()):
        raise ValueError('project destination must be a new empty directory')
    dest = dest.resolve(strict=True)
    project = root / PROJECT
    if not project.is_dir() or project.is_symlink() or dest == project or project in dest.parents or dest in project.parents:
        raise ValueError('source and destination must be separate directories')
    for args in (['git', 'diff', '--quiet', 'HEAD', '--', PROJECT],
                 ['git', 'diff', '--cached', '--quiet', 'HEAD', '--', PROJECT]):
        diff = subprocess.run(args, cwd=root, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        if diff.returncode:
            raise ValueError('tracked platformer inputs must match HEAD')
    raw = subprocess.check_output(['git', 'ls-files', '-s', '-z', '--', PROJECT], cwd=root)
    entries = [entry for entry in raw.split(b'\0') if entry]
    if not entries or len(entries) > MAX_FILES:
        raise ValueError('unexpected tracked platformer inventory')
    copied = {}
    total = 0
    for entry in entries:
        info, separator, raw_name = entry.partition(b'\t')
        fields = info.split(b' ')
        if not separator or len(fields) != 3 or fields[0] not in (b'100644', b'100755') or fields[2] != b'0':
            raise ValueError('tracked project entries must be regular stage-zero files')
        name = os.fsdecode(raw_name)
        path = PurePosixPath(name)
        prefix = PurePosixPath(PROJECT)
        if (path.is_absolute() or path.as_posix() != name or prefix not in path.parents or
                any(part in ('', '.', '..') for part in path.parts)):
            raise ValueError('invalid tracked project path')
        relative = path.relative_to(prefix)
        source = root
        for part in path.parts:
            source = source / part
            if source.is_symlink():
                raise ValueError('tracked project inputs cannot contain symlinks')
        if not source.is_file():
            raise ValueError('tracked project input is missing: ' + name)
        length = source.stat().st_size
        total += length
        if length > MAX_FILE_BYTES or total > MAX_PROJECT_BYTES:
            raise ValueError('tracked project exceeds the copy budget')
        target = dest.joinpath(*relative.parts)
        target.parent.mkdir(parents=True, exist_ok=True)
        before = digest(source, MAX_FILE_BYTES)
        with source.open('rb') as src, target.open('xb') as out:
            written = 0
            while chunk := src.read(64 * 1024):
                written += len(chunk)
                if written > MAX_FILE_BYTES or total - length + written > MAX_PROJECT_BYTES:
                    raise ValueError('tracked project exceeds the copy budget')
                out.write(chunk)
        if digest(target, MAX_FILE_BYTES) != before or digest(source, MAX_FILE_BYTES) != before:
            raise ValueError('tracked project changed while being copied: ' + name)
        os.chmod(target, 0o755 if fields[0] == b'100755' else 0o644)
        copied[name] = before
    if 'examples/platformer-stable/go.mod' not in copied or 'examples/platformer-stable/scenes/main.aescene' not in copied:
        raise ValueError('tracked platformer inputs are incomplete')
    return copied


def inventory_digest(copied):
    h = hashlib.sha256()
    for name, value in sorted(copied.items()):
        # The recorded digest includes the original repository prefix.
        relative = PurePosixPath(name).relative_to(PROJECT)
        h.update(('examples/platformer/' + relative.as_posix()).encode('utf-8'))
        h.update(b'\0')
        h.update(value.encode('ascii'))
        h.update(b'\n')
    return h.hexdigest()


def restore_inputs(project, inputs, archive, names, limit, *, allow_missing=()):
    for name in sorted(names):
        key = PROJECT + '/' + name
        if (key not in inputs and name not in allow_missing) or archive.getinfo(name).file_size > limit:
            raise ValueError('invalid fixture input: ' + name)
        target = project / name
        target.write_bytes(archive.read(name))
        inputs[key] = digest(target, limit)


def restore_scout_workload(project, copied):
    """Restore the fixed-size Scout interface before the responsive layout."""
    inputs = dict(copied)
    with zipfile.ZipFile(SCOUT_UI_FIXTURE) as ui:
        if len(ui.infolist()) != len(SCOUT_UI_FILES) or set(ui.namelist()) != SCOUT_UI_FILES:
            raise ValueError('unexpected Scout UI fixture entries')
        restore_inputs(project, inputs, ui, SCOUT_UI_FILES, 256 * 1024)
    with zipfile.ZipFile(HUD_FIXTURE) as z:
        expected = HUD_FILES | SCOUT_FILES
        if len(z.infolist()) != len(expected) or set(z.namelist()) != expected:
            raise ValueError('unexpected HUD fixture entries')
        restore_inputs(project, inputs, z, SCOUT_FILES, 1024 * 1024,
                       allow_missing={'assets/sprites/cavern_gallery.png', 'assets/sprites/cavern_gallery.png.meta'})
        if inventory_digest(inputs) != SCOUT_INPUTS_SHA256:
            raise ValueError('Scout project differs from the pinned inputs')
    return inputs


def restore_hud_workload(project, copied):
    inputs = restore_scout_workload(project, copied)
    with zipfile.ZipFile(HUD_FIXTURE) as z:
        restore_inputs(project, inputs, z, HUD_FILES, 256 * 1024)
    for suffix in ('', '.meta'):
        name = 'assets/briefing.aesequence' + suffix
        del inputs[PROJECT + '/' + name]
        (project / name).unlink()
    if inventory_digest(inputs) != HUD_INPUTS_SHA256:
        raise ValueError('HUD project differs from the pinned inputs')
    return inputs


def restore_original_workload(project, copied):
    """Use the original first level and its dependencies in the private copy."""
    files = {PROJECT + '/' + PurePosixPath(name).relative_to('examples/platformer').as_posix()
             for name in ORIGINAL_FILES.read_text(encoding='utf-8').splitlines()}
    scene = PROJECT + '/scenes/main.aescene'
    if not files <= copied.keys() or not ORIGINAL_INPUTS.keys() <= files:
        raise ValueError('missing original platformer inputs')
    original = {name: copied[name] for name in files}
    for name, source in ORIGINAL_INPUTS.items():
        original[name] = digest(source, MAX_FILE_BYTES)
    if inventory_digest(original) != PROJECT_SHA256:
        raise ValueError('tracked platformer differs from the original baseline workload')
    for name in copied.keys() - files:
        (project / Path(name).relative_to(PROJECT)).unlink()
    for name, source in ORIGINAL_INPUTS.items():
        target = project / Path(name).relative_to(PROJECT)
        target.write_bytes(source.read_bytes())
        if digest(target, MAX_FILE_BYTES) != original[name]:
            raise ValueError('original input changed during restoration: ' + name)
    return original[scene]


def restore_site_workload(project, copied):
    """Rebuild the 0.13 website inputs in the private copy and verify every byte before export."""
    paths = set(copied)
    for name in ('foundry.aeui', 'player-profile.aeui', 'foundry.aeloc'):
        for suffix in ('', '.meta'):
            rel = 'assets/' + name + suffix
            paths.remove(PROJECT + '/' + rel)
            (project / rel).unlink()
    for name in ('main', 'cavern'):
        scene = project / 'scenes' / (name + '.aescene')
        data = scene.read_bytes()
        if data.count(HUD) != 1:
            raise ValueError('expected the player HUD in ' + name)
        scene.write_bytes(data.replace(HUD, b''))
    script = 'scripts/player/player.aes'
    (project / script).write_bytes(ORIGINAL_INPUTS[PROJECT + '/' + script].read_bytes())
    inputs = {name: digest(project / Path(name).relative_to(PROJECT), MAX_FILE_BYTES) for name in paths}
    if inventory_digest(inputs) != SITE_INPUTS_SHA256:
        raise ValueError('0.13 site input inventory differs from the pinned project')
    return inputs[PROJECT + '/scenes/main.aescene']


def verify_receipts(report, demo, runs):
    expected = {'game.wasm': digest(demo / 'game.wasm'),
                'manifest.aetext': digest(demo / 'data/manifest.aetext')}
    rows = report.get('results', {}).get('chromium', {}).get('runs', [])
    if (len(rows) != runs or any(row.get('frames') != 600 or row.get('errors') != [] or
                                 row.get('receipts') != expected for row in rows)):
        raise ValueError('platformer benchmark receipts do not match the exported artifact')
    return expected


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--runs', type=int, default=1, help='five runs also compare timing')
    website = parser.add_mutually_exclusive_group()
    website.add_argument('--site-baseline', type=Path, help='run the pinned pre-HUD website workload')
    website.add_argument('--scout', action='store_true', help='run the site with the fixed-size Scout HUD')
    website.add_argument('--hud', action='store_true', help='run the pinned website workload with the original HUD')
    args = parser.parse_args()
    baseline = args.site_baseline or BASELINE
    baseline_hash = SITE_BASELINE_SHA256 if args.site_baseline else BASELINE_SHA256
    project_hash = SITE_INPUTS_SHA256 if args.site_baseline else PROJECT_SHA256
    if args.hud:
        baseline, baseline_hash, project_hash = HUD_BASELINE, HUD_BASELINE_SHA256, HUD_INPUTS_SHA256
    if args.scout:
        baseline, baseline_hash, project_hash = SCOUT_BASELINE, SCOUT_BASELINE_SHA256, SCOUT_INPUTS_SHA256
    if not 1 <= args.runs <= 20:
        parser.error('--runs must be between 1 and 20')
    if digest(baseline) != baseline_hash or digest(REPLAY) != REPLAY_SHA256:
        raise ValueError('original platformer baseline or replay changed; review it independently')
    counter_args = []
    if args.hud or args.scout:
        counters = baseline.with_name(baseline.name.replace('-baseline.', '-progress-baseline.'))
        if digest(counters) != PROGRESS_COUNTERS[baseline]:
            raise ValueError('progress counter measurements changed')
        counter_args = ['--counter-baseline=' + str(counters)]
    cli = ROOT / '.cache/bin/aego'
    if not cli.is_file():
        raise ValueError('build the current CLI first: make cli')
    env = dict(os.environ, AEGO_CI_REQUIRE_WEB_BASELINE='1', GOWORK='off')
    with tempfile.TemporaryDirectory(prefix='aego-platformer-bench-') as temp:
        work = Path(temp)
        # Keep the project-relative ../.. replacement inside the private workspace.
        project = work / PROJECT
        project.mkdir(parents=True)
        copied = copy_tracked_project(ROOT, project)
        hud = restore_scout_workload(project, copied) if args.scout else restore_hud_workload(project, copied)
        if args.scout or args.hud:
            scene_digest = hud[PROJECT + '/scenes/main.aescene']
        else:
            restore = restore_site_workload if args.site_baseline else restore_original_workload
            scene_digest = restore(project, hud)
        prepare = ['--fix-checkpoint-gap'] if args.scout or args.hud or args.site_baseline else []
        from benchmark_workspace import use_engine
        use_engine(work, project, ROOT, env)
        demo = work / 'demo'
        subprocess.run(['sh', str(ROOT / 'tools/site-demo.sh'), str(demo), *prepare, str(cli), 'export', str(project),
                        '--target', 'web', '--release', '--engine', str(ROOT)], cwd=ROOT, env=env, check=True)
        report = work / 'bench.json'
        subprocess.run(['node', 'bench.mjs', '--root=' + str(demo), '--replay=' + str(REPLAY),
                        '--out=' + str(report), '--baseline=' + str(baseline), *counter_args, '--browsers=chromium',
                        '--runs=' + str(args.runs), '--profile=true', '--receipts=true', '--gate'],
                       cwd=ROOT / 'tools/websmoke', env=env, check=True)
        receipts = verify_receipts(json.loads(report.read_text()), demo, args.runs)
        if (digest(baseline) != baseline_hash or digest(REPLAY) != REPLAY_SHA256 or
                (counter_args and digest(counters) != PROGRESS_COUNTERS[baseline]) or
                any(digest(ROOT / name, MAX_FILE_BYTES) != h for name, h in copied.items())):
            raise ValueError('original baseline, replay or tracked project changed during the benchmark')
        print('Original tracked platformer, baseline and HTTP receipts verified: ' + json.dumps({
            'runs': args.runs, 'baselineSHA256': baseline_hash, 'replaySHA256': REPLAY_SHA256,
            'projectSHA256': project_hash, 'sceneSHA256': scene_digest,
            'receipts': receipts,
        }, sort_keys=True), flush=True)


if __name__ == '__main__':
    main()
