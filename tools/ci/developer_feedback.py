"""Measure the real fast target and two edits in a throwaway clone."""

from datetime import datetime, timezone
import json
import os
import shlex
import shutil
from pathlib import Path
import platform
from contextlib import contextmanager
import subprocess
import sys
import tempfile
import time

import affected_packages
import change_plan
import integration_race
import integration_skips
import developer_acceptance as acceptance
from developer_evidence import record, save_batch, unused_path, write
from worktree_manifest import inventory

SCRIPT = 'examples/physics-sandbox/scripts/lab/laser.aes'
SCHEMA = 'engine/schema/access.go'
STEPS = ('cold', 'warm', 'partial', 'shard', 'shared-input', 'skips')


def feedback_cases():
    if sys.platform.startswith('linux'):
        for step in STEPS:
            yield 'S16-L09', 'local/' + step, 'feedback', '', step, 'local'


def measure(directory, environment, stream, *args):
    started = time.monotonic_ns()
    stream.write(('$ ' + ' '.join(args) + '\n').encode())
    stream.flush()
    code = subprocess.run(args, cwd=directory, env=environment, stdout=stream,
                          stderr=subprocess.STDOUT, timeout=900).returncode
    elapsed = (time.monotonic_ns()-started)//1_000_000
    stream.write(f'elapsedMs={elapsed} exit={code}\n'.encode())
    if code:
        raise ValueError(f'{args[0]} exited {code}')
    return elapsed


@contextmanager
def private_go_cache(cache):
    previous = os.environ.get('GOCACHE')
    os.environ['GOCACHE'] = str(cache)
    try:
        yield
    finally:
        if previous is None:
            del os.environ['GOCACHE']
        else:
            os.environ['GOCACHE'] = previous


def edit_plan(root, path, old, new):
    file = root / path
    original = file.read_bytes()
    if original.count(old) != 1:
        raise ValueError(f'expected a unique fixture in {path}')
    file.write_bytes(original.replace(old, new))
    paths = affected_packages.changed_paths(root, 'HEAD')
    if paths != [path]:
        raise ValueError(f'unexpected change set {paths}')
    plan = change_plan.plan(root, paths)
    if plan['host_go_graph_error']:
        raise ValueError(plan['host_go_graph_error'])
    if path == SCRIPT:
        if set(plan['suggested_make_targets']) != {'example-sandbox', 'check-physics'}:
            raise ValueError('wrong script checks')
    elif ('ci-full' not in plan['suggested_make_targets'] or not plan['host_go_packages']
          or not any(reason['reason'] == 'shared-schema' for reason in plan['full_plan_reasons'])):
        raise ValueError('a schema edit did not expand the plan')
    return plan


def probes(root, env, stream):
    result = {}
    (root / ".cache/bin").mkdir(parents=True, exist_ok=True)
    for phase in ('cold', 'warm1', 'warm2'):
        if phase == 'cold' and any(Path(env['GOCACHE']).iterdir()):
            raise ValueError('Go cache already populated')
        result[phase] = measure(root, env, stream, 'make', 'ci-fast')
        if not any(Path(env['GOCACHE']).iterdir()):
            raise ValueError('no Go cache after fast checks')
    result['shard'] = measure(root / 'tools/ci', env, stream, sys.executable, '-B', '-m', 'unittest', '-v',
                              'test_integration_race.IntegrationRaceEnumerationTests.test_partial_or_duplicated_group_is_rejected')
    result['partial'] = measure(root / 'tools/ci', env, stream, sys.executable, '-B', '-m', 'unittest', '-v',
                                'test_integration_race.IntegrationRaceEnumerationTests.test_missing_duplicate_and_unexpected_results_cannot_pass',
                                'test_integration_race.IntegrationRaceEnumerationTests.test_subtests_must_finish_once')
    # Prepare the CLI once so the script edit measures recompilation of the game.
    result['cli'] = measure(root, env, stream, 'go', 'build', '-tags', 'aego_nonative', '-o', '.cache/bin/aego', './cmd/aego')
    for path, old, new in ((SCRIPT, b'float = 40', b'float = 39'),
                           (SCHEMA, b'value kind does not match the field', b'field value has an incompatible kind')):
        original = (root / path).read_bytes()
        started = time.monotonic_ns()
        try:
            plan = edit_plan(root, path, old, new)
            result[path] = dict(plan=plan, planMs=(time.monotonic_ns()-started)//1_000_000)
            if path == SCRIPT:
                args = ['.cache/bin/aego', 'test', 'examples/physics-sandbox', '--run', 'laser']
            else:
                args = ['go', 'test', '-count=1', '-tags', 'aego_nonative', './engine/schema']
            result[path]['testMs'] = measure(root, env, stream, *args)
        finally:
            (root / path).write_bytes(original)
    return result


def run_cycle(source, stream):
    with tempfile.TemporaryDirectory() as work:
        root = Path(work) / 'src'
        cache = Path(work) / 'cache'
        cache.mkdir()
        env = dict(os.environ, GOWORK='off', GOCACHE=str(cache), AEGO_CI_PREPARED='1',
                   SDL_AUDIODRIVER='dummy', SDL_AUDIO_DRIVER='dummy', SDL_VIDEODRIVER='dummy',
                   PYTHONDONTWRITEBYTECODE='1')
        setup = measure(work, env, stream, 'git', 'clone', '-q', '--shared', '--no-checkout',
                        str(acceptance.ROOT), str(root))
        setup += measure(root, env, stream, 'git', 'checkout', '-q', '--detach', source['sourceCommit'])
        before = inventory(root)
        if before['worktreeSHA256'] != source['sourceTree']:
            raise ValueError('feedback needs a clean commit')
        with private_go_cache(cache):
            result = probes(root, env, stream)
        if inventory(root) != before:
            raise ValueError('CI probes changed the checkout')
        result.update(setupMs=setup, commit=source['sourceCommit'], sourceTree=source['sourceTree'])
        return result


def integration_run(names, env, stream, race):
    cmd = ['go', 'test', *(['-race'] if race else []), '-count=1', '-timeout=30m', '-json',
           '-run', integration_race.selector(sorted(names)), './tests/integration']
    stream.write(('$ ' + shlex.join(cmd) + '\n').encode())
    stream.flush()
    with tempfile.TemporaryFile() as events:
        code = subprocess.run(cmd, cwd=acceptance.ROOT, env=env, stdout=events, stderr=stream, timeout=1900).returncode
        events.seek(0)
        shutil.copyfileobj(events, stream)
        events.seek(0)
        group = integration_race.check_events(map(json.loads, events), names)
    group['selected'] = list(names)
    problems = integration_race.check_batches(names, [group], 'race' if race else 'native', env)
    if code or problems or group['failures'] or (not race and group['skipped']):
        raise ValueError(f'integration exit {code}, {problems}, {group["failures"]}, see test log')
    return group


def run_skips(source, stream):
    before = inventory(acceptance.ROOT)
    if before['worktreeSHA256'] != source['sourceTree']:
        raise ValueError('skip audit requires the planned checkout')
    env = dict(os.environ, SDL_AUDIO_DRIVER='dummy', SDL_AUDIODRIVER='dummy')
    # Only the isolated Codex CLI with a loopback model can be enabled in this audit.
    for key in integration_race.OPTIONAL_INPUTS.values():
        if key != 'AEGO_CODEX_PROTOCOL_CLI':
            env.pop(key, None)
    names = sorted(set(integration_skips.CHECKS) | set(integration_skips.CHECKS.values()))
    with tempfile.TemporaryDirectory() as work:
        if env.get('CC_WINDOWS_AMD64'):
            env.update(WINEPREFIX=str(Path(work) / 'wine'), WINEDEBUG='-all', WINEDLLOVERRIDES='mscoree,mshtml=')
        group = integration_run(names, env, stream, race=True)
        rows, problems = integration_skips.audit([group])
        if problems:
            raise ValueError(', '.join(problems))
        rewind = Path(work) / 'rewind.txt'
        env['AEGO_REWIND_MEASURE'] = str(rewind)
        perf = integration_run(sorted(integration_skips.PERFORMANCE), env, stream, race=False)
        if not rewind.stat().st_size:
            raise ValueError('empty rewind measurement')
        stream.write(rewind.read_bytes())
    if inventory(acceptance.ROOT) != before:
        raise ValueError('integration tests changed the checkout')
    for row in rows:
        row['performance'] = perf['topLevel'].get(row['test'], 'N/A')
    return dict(audit=rows, commit=source['sourceCommit'], sourceTree=source['sourceTree'])


def capture(output, rows, selected, retry):
    for audit in (False, True):
        remaining = [rows[c, v] for c, v, *_ in selected
                     if rows[c, v]['status'] != 'PASS' and v.endswith('/skips') == audit]
        if remaining:
            capture_group(output, remaining, retry, audit)


def capture_group(output, remaining, retry, audit):
    log = unused_path(output, 'feedback', '.log')
    started = datetime.now(timezone.utc).isoformat()
    begin = time.monotonic_ns()
    timings = {}
    reason = ''
    with log.open('xb') as stream:
        try:
            timings = (run_skips if audit else run_cycle)(remaining[0], stream)
        except (ValueError, RuntimeError, subprocess.SubprocessError, OSError) as error:
            reason = str(error) or type(error).__name__
            stream.write(('FAIL ' + reason + '\n').encode())
    elapsed = (time.monotonic_ns()-begin)//1_000_000
    status = 'FAIL' if reason else 'PASS'
    report = unused_path(output, 'feedback', '.json')
    write(report, dict(status=status, timings=timings, durationMs=elapsed))
    receipt = record(report, 'feedback')
    batch = []
    for row in remaining:
        step = row['variant'].split('/')[-1]
        observation = unused_path(output, 'feedback-'+step, '.json')
        attempt = dict(buildId=receipt['sha256'], candidateId=row['sourceTree'], started=started,
                       command='python3 -B tools/ci/developer_capture.py --only S16-L09 ' +
                               ('--measurement skips ' if audit else '') + 'OUTPUT',
                       durationMs=elapsed, environment=platform.platform() + (' isolated integration' if audit else ' private Go cache'),
                       status=status, observed=reason or f'local/{step} checked', reason=reason)
        if row['attempts']:
            attempt['retryReason'] = retry
        fields = ('case', 'variant', 'sourceTree', 'sourceCommit', 'testRevision', 'planVersion', 'fixture', 'caseRevision')
        write(observation, {**{k: row[k] for k in fields}, **attempt, 'checks': {step: not reason}})
        attempt['evidence'] = [receipt, record(log, 'test-log'), record(observation, 'observation')]
        row.update(status=status, attempts=[*row['attempts'], attempt], reason=reason)
        batch.append((row, step, None))
    save_batch(output, batch)
