"""Atomic evidence files shared by the local acceptance runners."""

import json
from pathlib import Path
import re
import subprocess
import tempfile

import developer_acceptance as acceptance


def guide_observed(log, message):
    return all(sum(line.strip().endswith(": " + expected) for line in log.splitlines()) == 1
               for expected in message.split(" && "))


def passed(log, name):
    events = [line.split()[1].rstrip(":") for line in log.splitlines()
              if re.match(r"^\s*(?:=== RUN\s+|--- \w+: )" + re.escape(name) + r"(?:\s|$)", line)]
    return events == ["RUN", "PASS"] and log.rstrip().endswith("PASS")


def record(path, kind):
    return {"kind": kind, "path": path.name, "sha256": acceptance.sha(path)}


def write(path, data):
    with path.open("x", encoding="utf8") as out:
        json.dump(data, out, ensure_ascii=False)
        out.write("\n")


def run_tests(cmd, cwd, env, log, *, timeout=300):
    with log.open("xb") as out:
        try:
            return subprocess.run(cmd, cwd=cwd, env=env, stdout=out,
                                  stderr=subprocess.STDOUT, timeout=timeout).returncode
        except subprocess.TimeoutExpired:
            out.write(f"\nFAIL: test group timed out after {timeout} seconds\n".encode())
            return 124


def unused_path(directory, name, suffix):
    path = directory / (name + suffix)
    number = 1
    while path.exists():
        number += 1
        path = directory / f"{name}-{number}{suffix}"
    return path


def save_batch(directory, batch):
    # Only complete groups can be resumed, even if the OS stopped a disk write.
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf8", dir=directory, delete=False) as temp:
        for row, _, _ in batch:
            print(json.dumps(row, ensure_ascii=False), file=temp)
    path = Path(temp.name)
    path.rename(path.with_suffix(".batch"))
