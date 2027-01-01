"""Check an assembled candidate against the two services and read it off-line."""

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import time

import developer_acceptance as acceptance
from developer_evidence import record, write
import developer_report as reports
import mirror_releases as services
import native_artifacts_guard as guard


def gitea_results(run, commit):
    number = str(run)
    data = guard.fetch_run(number)
    guard.validate_gitea_run(data, number, commit)
    jobs = {job['jobId']: dict(duration=job['duration'], url='https://git.akarpov.ru'+job['link'])
            for job in data['jobs'] if job['jobId'] in guard.REQUIRED_JOBS}
    return dict(commit=commit, run=number, attempt=str(data['runAttempt']), jobs=jobs,
                duration=data['duration'], url=guard.RUN_URL+number+'/attempts/'+str(data['runAttempt']))


def github_executions(items):
    # GitHub copies completed jobs into partial reruns with a new ID and creation time.
    previous = {}
    for item in sorted(items, key=lambda j: j['run_attempt']):
        created, end = item.get('created_at'), item.get('completed_at')
        if created and end and datetime.fromisoformat(created) > datetime.fromisoformat(end):
            first = previous.get(item['name'])
            fields = ('run_id', 'head_sha', 'status', 'conclusion', 'started_at', 'completed_at', 'runner_id', 'steps')
            if (not first or first['run_attempt'] >= item['run_attempt'] or not item.get('runner_id')
                    or not item.get('steps') or any(first[k] != item[k] for k in fields)):
                raise ValueError('unverified copied native job for '+item['name'])
            continue
        previous[item['name']] = item
        yield item


def github_results(run, commit):
    path = 'actions/runs/' + str(run)
    data = services.github(path)
    if (data['id'] != run or data['head_sha'] != commit or data['head_branch'] != 'master'
            or data['path'] != '.github/workflows/github-native.yml' or data['event'] not in ('push', 'workflow_dispatch')
            or data['status'] != 'completed' or data['conclusion'] != 'success'):
        raise ValueError('expected successful GitHub Native run for master at '+commit)
    attempt = data['run_attempt']
    jobs, seen, items = {}, set(), []
    for item in services.pages(services.github, path+'/jobs?filter=all', 'jobs'):
        name, number = item['name'], item['run_attempt']
        if name not in services.NATIVE_JOBS:
            continue
        if (item['run_id'] != run or item['head_sha'] != commit or not 1 <= number <= attempt
                or (name, number) in seen):
            raise ValueError('ambiguous native jobs for '+name)
        seen.add((name, number))
        items.append(item)
    for item in github_executions(items):
        name, number = item['name'], item['run_attempt']
        if name not in jobs or jobs[name]['attempt'] < number:
            jobs[name] = dict(attempt=number, url=item['html_url'], status=item['status'],
                              conclusion=item['conclusion'], start=item['started_at'], end=item['completed_at'])
    if jobs.keys() != services.NATIVE_JOBS or any((job['status'], job['conclusion']) != ('completed', 'success')
                                                for job in jobs.values()):
        raise ValueError('native job matrix incomplete')
    return dict(commit=commit, run=str(run), attempt=str(attempt), jobs=jobs,
                url=data['html_url']+'/attempts/'+str(attempt))


def check_input(rows):
    rows = list(rows)
    open_rows = [r for r in rows if r['status'] != 'PASS']
    remaining = {row['variant'] for row in open_rows if row['case'] == 'S16-L10'
                 and row['status'] == 'NOT_RUN' and not row['attempts']}
    if (len(open_rows) != 4 or remaining != {'final/'+name for name in ('local', 'gitea', 'github', 'isolated-report')}
            or any(row.get('exception') for row in rows)):
        raise ValueError('review open.jsonl first, all cases before S16-L10 must have passed')


def check_feedback(report, rows, host, result):
    phases = set()
    for row in rows:
        if row['case'] != 'S16-L09' or not row['variant'].startswith(host+'/'):
            continue
        phase = row['variant'].split('/')[1]
        attempt = row['attempts'][-1]
        record, = [item for item in attempt['evidence'] if item['kind'] == 'feedback']
        data = json.loads((report/record['path']).read_bytes(), object_pairs_hook=acceptance.unique)
        ci = data['ci']
        if (record['sha256'] != attempt['buildId'] or data['status'] != 'PASS'
                or ci['host'] != host or ci['run'] != result['run']
                or data['timings']['commit'] != result['commit'] or data['timings']['sourceTree'] != row['sourceTree']):
            raise ValueError('wrong feedback run for '+row['variant'])
        if host == 'github':
            if ci['attempt'] != str(result['jobs']['linux amd64 native']['attempt']):
                raise ValueError('feedback is from an earlier Linux job')
        elif not 1 <= int(ci['attempt']) <= int(result['attempt']):
            raise ValueError('wrong Gitea attempt')
        phases.add(phase)
    if phases != {'cold', 'warm', 'skips', 'shard', 'partial', 'shared-input'}:
        raise ValueError('incomplete server measurements')


def isolated(report):
    with tempfile.TemporaryDirectory() as work:
        tools = Path(work)
        for file in ('developer_report.py', 'developer_acceptance.py', 'worktree_manifest.py'):
            shutil.copyfile(Path(__file__).with_name(file), tools/file)
        location = '/Отчёт AEGO'
        args = ['bwrap', '--die-with-parent', '--unshare-net', '--clearenv', '--setenv', 'LANG', 'C.UTF-8',
                '--ro-bind', '/usr', '/usr', '--symlink', 'usr/lib', '/lib', '--symlink', 'usr/lib', '/lib64',
                '--dev', '/dev', '--proc', '/proc', '--ro-bind', str(tools), '/verify/tools/ci',
                '--ro-bind', str(report), location, '--chdir', location,
                '/usr/bin/python3', '-B', '/verify/tools/ci/developer_report.py', 'verify', '.']
        return json.loads(subprocess.check_output(args, timeout=600))


def finalize(report, output, gitea, github):
    if min(gitea, github) < 1:
        raise ValueError('use numeric run IDs')
    source, actions = acceptance.identity()
    planned = list(acceptance.plan(source, actions))
    rows = list(reports.read_rows(report/'results.jsonl'))
    check_input(rows)
    command = shlex.join(['python3', '-B', 'tools/ci/developer_candidate.py', 'INPUT', 'OUTPUT',
                          '--gitea', str(gitea), '--github', str(github)])
    final = [row for row in rows if row['case'] == 'S16-L10']
    started = datetime.now(timezone.utc).isoformat()
    begin = time.monotonic_ns()
    commit = source['sourceCommit']
    verified = reports.verify(report, planned)
    digest = acceptance.sha(report/'files.json')
    guard.check_refs(commit)
    results = {'local': dict(counts=verified, manifest=digest, commit=commit)}
    for host, run, runner in (('gitea', gitea, gitea_results), ('github', github, github_results)):
        results[host] = runner(run, commit)
        check_feedback(report, rows, host, results[host])
    if isolated(report) != verified or acceptance.sha(report/'files.json') != digest:
        raise ValueError('isolated review differs from the original')
    results['isolated-report'] = dict(counts=verified, manifest=digest, commit=commit, network=False)
    guard.check_refs(commit)
    if acceptance.identity() != (source, actions):
        raise ValueError('source changed during verification')
    elapsed = (time.monotonic_ns()-begin)//1_000_000
    with tempfile.TemporaryDirectory() as work:
        folder = Path(work)
        for row in final:
            name = row['variant'].split('/')[1]
            detail = results[name]
            info, evidence = folder/(name+'.json'), folder/(name+'-observed.json')
            write(info, detail)
            receipt = record(info, 'candidate')
            attempt = dict(buildId=receipt['sha256'], candidateId=source['sourceTree'], command=command,
                           environment=detail.get('url', 'offline Linux' if name == 'isolated-report' else 'Linux'),
                           observed=name+' verified at '+commit, status='PASS', started=started, durationMs=elapsed)
            write(evidence, dict(source, case=row['case'], variant=row['variant'], fixture=row['fixture'],
                                 checks={name: True}, **attempt))
            attempt['evidence'] = [receipt, record(evidence, 'observation')]
            row.update(status='PASS', attempts=[attempt], reason='')
        additions = {row['variant']: row for row in final}
        reports.write_rows(folder/'results.jsonl', (additions[r['variant']] if r['case'] == 'S16-L10' else r
                                                   for r in planned))
        return reports.collect(planned, [report, folder], output, verify_copy=isolated)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('report', type=Path)
    parser.add_argument('output', type=Path)
    parser.add_argument('--gitea', type=int, required=True)
    parser.add_argument('--github', type=int, required=True)
    args = parser.parse_args()
    try:
        print(json.dumps(finalize(args.report.resolve(), args.output.resolve(), args.gitea, args.github)))
    except (ValueError, OSError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
        sys.exit('candidate verification failed: '+str(error))
