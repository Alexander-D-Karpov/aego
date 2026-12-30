"""Measure the real fast target and two edits in a throwaway clone."""

from datetime import datetime, timezone
import json
import os
import shlex
import shutil
from pathlib import Path
import platform
import re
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


REMOTE = {'gitea': 'https://git.akarpov.ru/sanspie/aego',
          'github': 'https://github.com/Alexander-D-Karpov/aego'}


def run_identity(host, source, env):
    server, owner, repo = REMOTE[host].rsplit('/', 2)
    run, attempt = env.get('GITHUB_RUN_ID', ''), env.get('AEGO_CI_ATTEMPT') or env.get('GITHUB_RUN_ATTEMPT', '')
    expected = {'GITHUB_SERVER_URL': server, 'GITHUB_REPOSITORY': owner+'/'+repo,
                'GITHUB_REF': 'refs/heads/master', 'GITHUB_SHA': source['sourceCommit']}
    if (not sys.platform.startswith('linux') or any(env.get(k) != v for k, v in expected.items())
            or not all(re.fullmatch(r'[1-9][0-9]*', v) for v in (run, attempt))):
        raise ValueError('CI host, candidate, run or attempt mismatch')
    return dict(host=host, run=run, attempt=attempt, url=f'{REMOTE[host]}/actions/runs/{run}/attempts/{attempt}')


def feedback_cases(host='local'):
    if sys.platform.startswith('linux'):
        for step in STEPS:
            yield 'S16-L09', host + '/' + step, 'feedback', '', step, host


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
    affected_packages.require_history(acceptance.ROOT)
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


def read_race(root, source, stream):
    summaries = list((root / 'integration-race').glob('run-*/summary.json'))
    performance = list(root.glob('integration-perf.*/tests.log'))
    if len(summaries) != 1 or len(performance) != 1:
        raise ValueError('expected one complete race and performance run')
    file, = summaries
    report = json.loads(file.read_bytes(), object_pairs_hook=acceptance.unique)
    if (report['head'] != source['sourceCommit'] or report['sourceFingerprint'] != source['sourceTree']
            or report['profile'] != 'race' or report['exitCode'] != 0 or not report['coverageComplete']
            or not report['sourceUnchanged'] or report['status'] not in ('PASS', 'COMPLETED_WITH_SKIPS')):
        raise ValueError('integration result is incomplete or from a different checkout')
    names = integration_race.names_from((file.parent / 'binary-list.log').read_text())
    groups = report['groups']
    if [g['selected'] for g in groups] != integration_race.groups_for(names):
        raise ValueError('integration groups differ from binary')
    for i, group in enumerate(groups, 1):
        events = file.parent / f'group-{i:02d}' / 'events.jsonl'
        if group['testExitCode'] != 0 or group['events.jsonlSHA256'] != acceptance.sha(events):
            raise ValueError('integration process failed or events changed')
        with events.open(encoding='utf8') as inp:
            actual = integration_race.check_events(map(json.loads, inp), group['selected'])
        if actual['failures'] or not actual['coverageComplete'] or actual['topLevel'] != group['topLevel']:
            raise ValueError('missing or failed integration tests')
        group.update(actual)
    errors = integration_race.check_batches(names, groups, 'race')
    rows, problems = integration_skips.audit(groups)
    if errors or problems or rows != report['skipAudit']:
        raise ValueError('inconsistent skip audit: ' + ', '.join(errors + problems))
    test_log, = performance
    rewind = test_log.parent / 'rewind.txt'
    results = test_log.read_text(encoding='utf8')
    if not rewind.stat().st_size or not re.search(r'^PASS$', results, re.M):
        raise ValueError('missing integration performance result')
    for row in rows:
        name = row['test']
        row['performance'] = 'N/A'
        if name in integration_skips.PERFORMANCE:
            if len(re.findall(r'^--- PASS: ' + re.escape(name) + r' ', results, re.M)) != 1:
                raise ValueError('expected one performance result for ' + name)
            row['performance'] = 'PASS'
    for item in (test_log, rewind):
        stream.write(item.read_bytes())
    return dict(audit=rows, raceSummary=acceptance.sha(file), binary=report['testBinarySHA256'],
                commit=source['sourceCommit'], sourceTree=source['sourceTree'])


def capture(output, rows, selected, retry, remote=None):
    for audit in (False, True):
        remaining = [rows[c, v] for c, v, *_ in selected
                     if rows[c, v]['status'] != 'PASS' and v.endswith('/skips') == audit]
        if remaining:
            capture_group(output, remaining, retry, audit, remote)


def capture_group(output, remaining, retry, audit, remote):
    host = remote['host'] if remote else 'local'
    option = f'--feedback-host {host} ' if remote else ''
    measurement = 'skips' if audit else 'cycle'
    log = unused_path(output, 'feedback', '.log')
    started = datetime.now(timezone.utc).isoformat()
    begin = time.monotonic_ns()
    timings = {}
    reason = ''
    with log.open('xb') as stream:
        try:
            if audit and host == 'gitea':
                timings = read_race(acceptance.ROOT / '.cache', remaining[0], stream)
            else:
                timings = (run_skips if audit else run_cycle)(remaining[0], stream)
        except (ValueError, RuntimeError, subprocess.SubprocessError, OSError) as error:
            reason = str(error) or type(error).__name__
            stream.write(('FAIL ' + reason + '\n').encode())
    elapsed = (time.monotonic_ns()-begin)//1_000_000
    status = 'FAIL' if reason else 'PASS'
    report = unused_path(output, 'feedback', '.json')
    write(report, dict(status=status, timings=timings, durationMs=elapsed, ci=remote))
    receipt = record(report, 'feedback')
    batch = []
    for row in remaining:
        step = row['variant'].split('/')[-1]
        observation = unused_path(output, 'feedback-'+step, '.json')
        attempt = dict(buildId=receipt['sha256'], candidateId=row['sourceTree'], started=started,
                       command='python3 -B tools/ci/developer_capture.py --only S16-L09 ' + option +
                               f'--measurement {measurement} OUTPUT',
                       durationMs=elapsed, environment=platform.platform() + ' ' + (remote['url'] if remote else 'local') +
                       (' integration results' if audit else ' private Go cache'),
                       status=status, observed=reason or f'{host}/{step} checked', reason=reason)
        if row['attempts']:
            attempt['retryReason'] = retry
        fields = ('case', 'variant', 'sourceTree', 'sourceCommit', 'testRevision', 'planVersion', 'fixture', 'caseRevision')
        write(observation, {**{k: row[k] for k in fields}, **attempt, 'checks': {step: not reason}})
        attempt['evidence'] = [receipt, record(log, 'test-log'), record(observation, 'observation')]
        row.update(status=status, attempts=[*row['attempts'], attempt], reason=reason)
        batch.append((row, step, None))
    save_batch(output, batch)
