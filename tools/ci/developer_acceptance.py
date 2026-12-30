"""Freeze the developer tools acceptance plan and reconcile evidence from individual runs."""

import argparse
from collections import Counter
from datetime import datetime
import csv
import hashlib
from itertools import product
import json
import math
from pathlib import Path
import sys

from worktree_manifest import git, inventory

ROOT = Path(__file__).resolve().parents[2]
CASES = Path(__file__).with_name("developer_cases.tsv")
PLAN = 2
AUDIT_CASES = ("S16-A01", "S16-A02", "S16-A03")
IDS = [f"S16-{g}{n:02d}" for g in "ABCDEFGHIJKL" for n in range(1, 11)]
DESKTOP = ("linux-amd64", "windows-amd64", "macos-amd64", "macos-arm64")
WEB = tuple(f"web/{b}/{r}" for b, r in product(("chromium", "firefox"), ("webgl2", "canvas2d")))
LANG = ("ru", "en")
VERSIONS = ("0.13", "0.14", "0.15.1")
GAMES = ("last-signal", "platformer-stable", "ui-coop", "topdown", "new", "template")
PACKAGES = ("linux-amd64/tar", "linux-amd64/appimage", "windows-amd64/zip", "windows-amd64/setup",
            "macos-amd64/zip", "macos-amd64/dmg", "macos-arm64/zip", "macos-arm64/dmg")
PAGES = ("general display quality input audio localization accessibility physics nav networking "
         "persistence resources export integrations diagnostics").split()


def dimensions(code, test):
    if code == "A08":
        return ("baseline", "candidate"), ("wasm/release",)
    if code == "A10":
        return ("snapshot", "tape", "report", "settings", "manifest", "package", "migration"),
    if code in ("A04", "A05", "A06", "A07"):
        return ("debug", "release"), ("direct", "nested")
    if code in ("A01", "A02", "A03", "A09"):
        return ("baseline", "candidate"),
    if code.startswith("B"):
        return ("headless", "nonative", "wasm"), ("plain", "callback"), ("return", "abort")
    if code in ("D09", "D10"):
        return DESKTOP + WEB,
    if code.startswith("C") or code in ("D03", "D05", "D08"):
        return ("editor/input", "driver"), LANG
    if code.startswith("D"):
        return ("native", "nonative", "wasm"),
    if code.startswith("E"):
        return ("30fps", "60fps", "144fps"), ("same-process", "fresh-process")
    if code == "F08":
        return ("native/hidden",),
    if code in ("F06", "F07", "F10"):
        if test in ("chromium", "firefox"):
            return ("webgl2", "canvas2d"),
        return ("native",),
    if code == "F09":
        return ("headless", "nonative", "wasm", "native"),
    if code.startswith("F"):
        return ("cli", "editor"),
    if code == "G01":
        return PAGES, ("legacy", "current"), LANG
    if code.startswith(("G", "H")):
        return ("legacy", "current"), ("builtin", "extension"), ("disk", "live")
    if code.startswith("I"):
        modes = ("development", "release")
        if code in ("I01", "I06"):
            modes = (test,) if code == "I01" else ("release",)
        return GAMES, DESKTOP + WEB, modes
    if code.startswith("J"):
        targets = WEB if code == "J03" or test in ("two-tabs", "cors") else DESKTOP + WEB
        layouts = (test,) if code == "J01" else ("single", "multiple")
        return targets, layouts, ("cold", "warm"), ("full", "range")
    if code.startswith("K"):
        versions = ("future",) if test == "unknown-version" else VERSIONS
        if code == "K07":
            return DESKTOP, versions, ("apply", "rollback"), ("first", "restart")
        return DESKTOP, versions
    if code == "L01":
        return ("headless", "nonative", "wasm"), ("open", "seal")
    if code == "L02":
        return ("30fps", "60fps", "144fps"), LANG
    if code == "L03":
        return ("editor", "cli", "mcp", "sdk"),
    if code == "L04":
        return LANG, ("dark", "light", "contrast"), ("100pct", "150pct", "200pct"), ("keyboard", "mouse")
    if code == "L05":
        return (("native",) if test == "native" else WEB), LANG
    if code == "L06":
        return GAMES, DESKTOP + WEB, ("clean", "warm", "stale", "partial", "hidden")
    if code == "L07":
        if test in ("remove", "path", "no-path", "duplicate", "equivalent", "variable", "unicode", "long",
                    "locked", "registry", "denied", "cancel", "interrupted"):
            return ("windows-amd64/setup",), ("clean-profile", "existing-profile")
        return PACKAGES, ("clean-profile", "existing-profile")
    if code == "L08":
        return ("baseline", "candidate"),
    if code == "L09":
        return ("local", "gitea", "github"),
    if code == "L10":
        return ("final",),
    raise ValueError(f"missing dimensions for {code}")


def sha(path):
    with path.open("rb") as f:
        digest = hashlib.sha256()
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            digest.update(chunk)
        return digest.hexdigest()


def catalog(files):
    actions = {}
    for row in files:
        if not row["path"].endswith(".demo.json") or row["kind"] != "file":
            continue
        data = json.loads((ROOT / row["path"]).read_bytes())
        for item in data["actions"]:
            key = (data["componentID"], item["id"])
            if key in actions or not item["expected"]:
                raise ValueError(f"invalid experiment {key}")
            actions[key] = {"demo": data["demoID"], "source": data["identity"], "expected": item["expected"]}
    if not actions:
        raise ValueError("empty Try inventory")
    return actions


def cases():
    with CASES.open(encoding="utf8") as f:
        rows = list(csv.DictReader(f, delimiter="\t"))
    if [r["id"] for r in rows] != IDS:
        raise ValueError("case inventory differs from S16 A01 through L10")
    return rows


def plan(source, actions):
    for row in cases():
        code = row["id"][4:]
        for test in row["variants"].split():
            checks = actions.items() if code == "L05" and test in ("browser", "native") else [((), None)]
            for axes in product(*dimensions(code, test)):
                for suffix, experiment in checks:
                    yield {**source, "case": row["id"], "variant": "/".join((*axes, test, *suffix)),
                           "fixture": row["fixture"], "expected": row["expected"], "experiment": experiment,
                           "status": "NOT_RUN", "attempts": [], "reason": "planned"}


def windows_digest(files, index):
    # Windows has no POSIX executable bit. Use the index only for file modes, always hash the actual bytes.
    modes = {}
    for entry in index.split(b"\0"):
        if not entry:
            continue
        info, path = entry.split(b"\t", 1)
        mode, _, stage = info.split()
        if stage != b"0":
            raise ValueError("unresolved merge in acceptance checkout")
        modes[path.decode("utf8")] = int(mode, 8) & 0o777
    portable = [dict(f, mode=modes[f["path"]]) if f["kind"] == "file" and f["path"] in modes else f
                for f in files]
    canonical = json.dumps(portable, ensure_ascii=True, sort_keys=True, separators=(",", ":")).encode("ascii")
    return hashlib.sha256(canonical).hexdigest()


def identity():
    tree = inventory(ROOT)
    digest = tree["worktreeSHA256"]
    if sys.platform == "win32":
        digest = windows_digest(tree["files"], git(ROOT, "ls-files", "--stage", "-z"))
    return {"planVersion": PLAN, "sourceCommit": tree["head"], "sourceTree": digest,
            "testRevision": sha(Path(__file__)), "caseRevision": sha(CASES)}, catalog(tree["files"])


def unique(fields):
    result = dict(fields)
    if len(fields) != len(result):
        raise ValueError("duplicate JSON field")
    return result


def delivery_matrix(row):
    if row["case"] != "S16-L01":
        return {}
    mode, branch, step = row["variant"].split("/")
    if mode != "wasm" or step not in ("v1", "v2", "torn"):
        return {}
    return {web: f"delivery {web.removeprefix('web/')}/{branch}/{step} checked" for web in WEB}


def validate_attempt(attempt, base, key, checked, row):
    status = attempt.get("status")
    if status not in {"PASS", "FAIL", "BLOCKED"}:
        raise ValueError(f"{key}: invalid attempt")
    for field in ("command", "started", "environment", "observed", "buildId", "candidateId"):
        if not isinstance(attempt.get(field), str) or not attempt[field].strip():
            raise ValueError(f"{key}: missing {field}")
    if attempt["candidateId"] != row["sourceTree"]:
        raise ValueError(f"{key}: attempt belongs to another candidate")
    if datetime.fromisoformat(attempt["started"]).tzinfo is None:
        raise ValueError(f"{key}: missing time zone")
    if status != "PASS" and not attempt.get("reason"):
        raise ValueError(f"{key}: missing failure reason")
    ms = attempt.get("durationMs")
    if type(ms) not in (float, int) or not math.isfinite(ms) or ms < 0:
        raise ValueError(f"{key}: invalid duration")
    if not attempt.get("evidence"):
        raise ValueError(f"{key}: no evidence")
    matched = False
    matrix = delivery_matrix(row) if status == "PASS" else {}
    test_logs = []
    repository = []
    for record in attempt["evidence"]:
        rel = Path(record["path"])
        if rel.is_absolute() or ".." in rel.parts:
            raise ValueError(f"{key}: expected relative evidence")
        path = (base / rel).resolve(strict=True)
        if not path.is_relative_to(base) or not path.is_file() or not path.stat().st_size:
            raise ValueError(f"{key}: invalid evidence")
        if path not in checked:
            checked[path] = sha(path)
        if record["sha256"] != checked[path]:
            raise ValueError(f"{key}: changed evidence")
        if record.get("kind") == "repository":
            repository.append(path)
        if matrix and record.get("kind") == "test-log":
            test_logs.append(path)
        if record.get("kind") != "observation":
            continue
        if path.stat().st_size > 2 << 20:
            raise ValueError(f"{key}: oversized observation")
        proof = json.loads(path.read_bytes(), object_pairs_hook=unique)
        fields = ("case", "variant", "sourceTree", "sourceCommit", "testRevision", "planVersion", "fixture")
        if "caseRevision" in row:
            fields += ("caseRevision",)
        if any(proof[k] != row[k] for k in fields):
            raise ValueError(f"{key}: wrong observation identity")
        for k in ("status", "buildId", "candidateId", "observed", "started", "environment", "command", "durationMs"):
            if proof[k] != attempt[k]:
                raise ValueError(f"{key}: recorded {k} differs")
        for k in ("reason", "retryReason"):
            if proof.get(k, "") != attempt.get(k, ""):
                raise ValueError(f"{key}: recorded {k} differs")
        if status == "PASS":
            if matrix and proof.get("deliveries") != matrix:
                raise ValueError(f"{key}: incomplete browser matrix")
            parts = row["variant"].split("/")
            for axis, choices in [("browser", ("chromium", "firefox")), ("backend", ("webgl2", "canvas2d"))]:
                for value in choices:
                    if value in parts and proof.get(axis) != value:
                        raise ValueError(f"{key}: incorrect {axis}")
            checks = proof.get("checks")
            if not isinstance(checks, dict) or not checks or not all(v is True for v in checks.values()):
                raise ValueError(f"{key}: missing or failed checks")
        matched = True
    if not matched:
        raise ValueError(f"{key}: missing observation")
    if row["case"] in AUDIT_CASES and status == "PASS":
        if len(repository) != 1 or checked[repository[0]] != attempt["buildId"] or repository[0].stat().st_size > 2 << 20:
            raise ValueError(f"{key}: missing repository audit")
        report = json.loads(repository[0].read_bytes(), object_pairs_hook=unique)
        if (report["history"]["candidate"] != row["sourceCommit"]
                or report["history"]["candidateDigest"] != row["sourceTree"] or not report["cycle"]):
            raise ValueError(f"{key}: audit does not cover this commit")
    if matrix:
        if len(test_logs) != 1:
            raise ValueError(f"{key}: expected one delivery log")
        lines = test_logs[0].read_text(encoding="utf8").splitlines()
        for message in matrix.values():
            if sum(line.strip().endswith(": " + message) for line in lines) != 1:
                raise ValueError(f"{key}: missing or repeated {message}")



def reconcile(planned, actual, base):
    checked, result, runs = {}, Counter(), Counter()
    seen = set()
    exceptions = 0
    expected = {}
    for row in planned:
        key = row["case"], row["variant"]
        if key in expected:
            raise ValueError(f"duplicate plan entry {key}")
        expected[key] = row
    for row in actual:
        key = row["case"], row["variant"]
        original = expected.pop(key, None)
        if original is None:
            raise ValueError(f"duplicate or unknown variant {key}")
        for field in original.keys() - {"status", "reason", "attempts"}:
            if row[field] != original[field]:
                raise ValueError(f"{key}: mismatched {field}")
        status = row["status"]
        if not isinstance(row["attempts"], list):
            raise ValueError(f"{key}: invalid attempts")
        if status == "N/A" or original["status"] == "N/A":
            if original["status"] != status or row["reason"] != original["reason"]:
                raise ValueError(f"{key}: applicability differs from the plan")
        if status in ("NOT_RUN", "N/A"):
            if row["attempts"] or not row["reason"].strip():
                raise ValueError(f"{key}: invalid missing result")
        elif not row["attempts"] or status != row["attempts"][-1]["status"]:
            raise ValueError(f"{key}: status differs from last attempt")
        elif row["reason"] != row["attempts"][-1].get("reason", ""):
            raise ValueError(f"{key}: reason differs from last attempt")
        for i, attempt in enumerate(row["attempts"]):
            validate_attempt(attempt, base, key, checked, row)
            if i and not attempt.get("retryReason", "").strip():
                raise ValueError(f"{key}: retry without reason")
            runs[attempt["status"]] += 1
        if row.get("exception") is not None:
            if not all(row["exception"].get(k) for k in ("id", "date", "scope", "decision")):
                raise ValueError(f"{key}: incomplete exception")
            exceptions += 1
        result[status] += 1
        seen.add(key[0])
    if expected:
        raise ValueError(f"{len(expected)} missing variants, first {next(iter(expected))}")
    return dict(cases=len(seen), variants=sum(result.values()), exceptions=exceptions, statuses=dict(result), attempts=dict(runs))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("operation", choices=("plan", "check"))
    parser.add_argument("registry", type=Path)
    args = parser.parse_args()
    file = args.registry.resolve()
    rows = plan(*identity())
    if args.operation == "plan":
        with file.open("x", encoding="utf8") as out:
            for row in rows:
                print(json.dumps(row, ensure_ascii=False, separators=(",", ":")), file=out)
    with file.open(encoding="utf8") as data:
        summary = reconcile(plan(*identity()), (json.loads(line, object_pairs_hook=unique) for line in data), file.parent)
    print(json.dumps(summary, sort_keys=True))
    complete = "PASS" in summary["statuses"] and set(summary["statuses"]) <= {"PASS", "N/A"}
    return int(args.operation == "check" and not complete)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, KeyError, OSError, TypeError, RuntimeError) as problem:
        sys.exit(f"invalid acceptance registry: {problem}")
