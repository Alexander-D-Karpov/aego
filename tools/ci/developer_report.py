"""Combine disjoint acceptance runs from one checkout into a movable local report."""

import argparse
from collections import Counter
import json
import os
from pathlib import Path
import shutil
import tempfile

import developer_acceptance as acceptance


def read_rows(file):
    with file.open(encoding="utf8") as stream:
        for line in stream:
            yield json.loads(line, object_pairs_hook=acceptance.unique)


def write_rows(path, rows):
    with path.open('x', encoding='utf8') as out:
        for row in rows:
            print(json.dumps(row, ensure_ascii=False, separators=(',', ':')), file=out)


def summary(rows, counts):
    by_case = {}
    for row in rows:
        by_case.setdefault(row['case'], Counter())[row['status']] += 1
    first = rows[0]
    yield '# Aego developer tools'
    yield ''
    yield f"Commit `{first['sourceCommit']}` · tree `{first['sourceTree']}`"
    yield ''
    yield f"{counts['cases']} cases · {counts['variants']} variants · {counts['exceptions']} exceptions"
    yield ' · '.join(f"{counts['statuses'].get(status, 0)} {status}" for status in
                     ('PASS', 'FAIL', 'BLOCKED', 'NOT_RUN', 'N/A'))
    yield ''
    yield '[Plan](plan.jsonl) · [Results and evidence](results.jsonl) · [Open variants](open.jsonl)'
    yield ''
    yield '| Case | PASS | FAIL | BLOCKED | NOT_RUN | N/A | Exceptions |'
    yield '|---|---:|---:|---:|---:|---:|---:|'
    exceptions = Counter(r['case'] for r in rows if r.get('exception'))
    for name, stats in by_case.items():
        yield (f"| {name} | {stats['PASS']} | {stats['FAIL']} | {stats['BLOCKED']} |"
               f" {stats['NOT_RUN']} | {stats['N/A']} | {exceptions[name]} |")
    yield ''
    attempts = Counter(counts['attempts'])
    yield f"Attempts · {attempts['PASS']} passed · {attempts['FAIL']} failed · {attempts['BLOCKED']} blocked"
    yield ''
    yield 'The last attempt determines the status of each variant. The results retain earlier attempts and retry reasons.'


def verify(directory, expected=None):
    directory = directory.resolve(strict=True)
    files = set()
    for path in directory.rglob('*'):
        if path.is_symlink() or not (path.is_dir() or path.is_file()):
            raise ValueError('symbolic link or special file in report')
        if path.is_file():
            files.add(path.relative_to(directory).as_posix())
    manifest = json.loads((directory / 'files.json').read_bytes(), object_pairs_hook=acceptance.unique)
    if not isinstance(manifest, dict) or set(manifest) != files - {'files.json'}:
        raise ValueError('report file set changed')
    for name, digest in manifest.items():
        if acceptance.sha(directory / name) != digest:
            raise ValueError(f'changed report file {name}')
    plan = list(read_rows(directory / 'plan.jsonl'))
    if not plan or (expected is not None and plan != expected):
        raise ValueError('report plan differs from the checkout')
    rows = list(read_rows(directory / 'results.jsonl'))
    counts = acceptance.reconcile(plan, rows, directory)
    referenced = {record['path'] for row in rows for attempt in row['attempts'] for record in attempt['evidence']}
    if not referenced or set(manifest) != referenced | {'README.md', 'plan.jsonl', 'results.jsonl', 'open.jsonl'}:
        raise ValueError('missing evidence or unrelated file in report')
    if (directory / 'README.md').read_text(encoding='utf8') != '\n'.join(summary(rows, counts))+'\n':
        raise ValueError('report summary differs from results')
    if list(read_rows(directory / 'open.jsonl')) != [r for r in rows if r['status'] != 'PASS']:
        raise ValueError('open variants differ from results')
    return counts


def collect(planned, inputs, output, *, verify_copy=None):
    if not inputs or not planned:
        raise ValueError('missing input or plan')
    if output.exists():
        raise ValueError('output must be a new directory')
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as work:
        folder = Path(work).resolve() / 'report'
        folder.mkdir()
        completed = {}
        for i, source in enumerate(inputs):
            source = source.resolve(strict=True)
            assembled = (source / 'files.json').is_file()
            if assembled:
                verify(source, planned)
            actual = list(read_rows(source / 'results.jsonl'))
            acceptance.reconcile(planned, actual, source)
            if not any(row['attempts'] for row in actual):
                raise ValueError(f'no executed variants in {source}')
            dest = folder / 'evidence' / f'run-{i+1:03d}'
            dest.mkdir(parents=True)
            for row in actual:
                key = (row['case'], row['variant'])
                if not row['attempts'] and not row.get('exception'):
                    continue
                if key in completed:
                    raise ValueError(f'overlapping run for {key}, resume the original run instead')
                completed[key] = row
                for attempt in row['attempts']:
                    for record in attempt['evidence']:
                        path = Path(record['path'])
                        if ((not assembled and path.name != record['path']) or (source / path).is_symlink()
                                or path.is_absolute() or '..' in path.parts):
                            raise ValueError('expected a local evidence file')
                        target = dest / path
                        if not target.exists():
                            target.parent.mkdir(parents=True, exist_ok=True)
                            shutil.copyfile(source / path, target)
                        record['path'] = target.relative_to(folder).as_posix()
        rows = [completed.get((r['case'], r['variant']), r) for r in planned]
        counts = acceptance.reconcile(planned, rows, folder)
        write_rows(folder / 'plan.jsonl', planned)
        write_rows(folder / 'results.jsonl', rows)
        write_rows(folder / 'open.jsonl', (r for r in rows if r['status'] != 'PASS'))
        (folder / 'README.md').write_text('\n'.join(summary(rows, counts))+'\n', encoding='utf8')
        manifest = {p.relative_to(folder).as_posix(): acceptance.sha(p)
                    for p in sorted(folder.rglob('*')) if p.is_file()}
        (folder / 'files.json').write_text(json.dumps(manifest, sort_keys=True)+'\n', encoding='utf8')
        verify(folder, planned)
        if verify_copy and verify_copy(folder) != counts:
            raise ValueError('isolated copy differs from the original report')
        os.rename(folder, output)
    return counts


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('operation', choices=('collect', 'verify'))
    parser.add_argument('directory', type=Path)
    parser.add_argument('inputs', nargs='*', type=Path)
    args = parser.parse_args()
    if args.operation == 'collect':
        planned = list(acceptance.plan(*acceptance.identity()))
        result = collect(planned, args.inputs, args.directory)
    else:
        if args.inputs:
            parser.error('verify accepts only the report directory')
        result = verify(args.directory)
    print(json.dumps(result, sort_keys=True))


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, RuntimeError, KeyError, TypeError) as error:
        raise SystemExit(f'invalid report: {error}')
