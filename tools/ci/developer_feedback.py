"""Measure the real fast target and two edits in a throwaway clone."""

from datetime import datetime, timezone
import os
from pathlib import Path
import platform
from contextlib import contextmanager
import subprocess
import sys
import tempfile
import time

import affected_packages
import change_plan
import developer_acceptance as acceptance
from developer_evidence import record, save_batch, unused_path, write
from worktree_manifest import inventory

SCRIPT = 'examples/physics-sandbox/scripts/lab/laser.aes'
SCHEMA = 'engine/schema/access.go'
STEPS = ('cold', 'warm', 'partial', 'shard', 'shared-input')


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


def capture(output, rows, selected, retry):
    remaining = [rows[c, v] for c, v, *_ in selected if rows[c, v]['status'] != 'PASS']
    if not remaining:
        return
    log = unused_path(output, 'feedback', '.log')
    started = datetime.now(timezone.utc).isoformat()
    begin = time.monotonic_ns()
    timings = {}
    reason = ''
    with log.open('xb') as stream:
        try:
            timings = run_cycle(remaining[0], stream)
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
                       command='python3 -B tools/ci/developer_capture.py --only S16-L09 OUTPUT',
                       durationMs=elapsed, environment=platform.platform()+' prepared dependencies, private Go cache',
                       status=status, observed=reason or f'local/{step} checked', reason=reason)
        if row['attempts']:
            attempt['retryReason'] = retry
        fields = ('case', 'variant', 'sourceTree', 'sourceCommit', 'testRevision', 'planVersion', 'fixture', 'caseRevision')
        write(observation, {**{k: row[k] for k in fields}, **attempt, 'checks': {step: not reason}})
        attempt['evidence'] = [receipt, record(log, 'test-log'), record(observation, 'observation')]
        row.update(status=status, attempts=[*row['attempts'], attempt], reason=reason)
        batch.append((row, step, None))
    save_batch(output, batch)
