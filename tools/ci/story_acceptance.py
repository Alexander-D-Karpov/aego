"""Plan, run and verify the story and media matrix for a clean revision."""

import argparse
from collections import Counter, defaultdict
import csv
from itertools import product
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import time

from gameui_acceptance import ROOT, evidence, go_outcomes, identity, key


CASES = Path(__file__).with_name("story_cases.tsv")
BASE = "812502abe35babd9a74fb9d0acf153c618d9b4eb"
IDS = [f"S15-{letter}{i:02d}" for letter in "ABCDEFGHIJ" for i in range(1, 11)]
MUTABLE = {"command_or_protocol", "actual", "evidence", "status"}
TARGETS = ("linux-amd64", "windows-amd64", "darwin-amd64", "darwin-arm64")
BROWSERS = ("chromium", "firefox")
WEB = list(product(BROWSERS, ("webgl2", "canvas2d")))
TAGS = {"headless": "", "nonative": "aego_nonative", "native": "aego_editor,aego_gltest",
        "release": "aego_export_smoke", "downloads": "aego_story_downloads,aego_nonative",
        "docs": "", "wasm": "aego_nonative"}
SKIP_TEST = "format/sequence.TestAirlockSkipMatrix"
SECOND = 70_560_000


def test_modes(test):
    if test.startswith("app/edit.") or test.endswith((".TestStoryAgentTakeAndMix", ".TestMovieTextureAndAudio")):
        return ("native",)
    if test.startswith("tools/gendocs/"):
        return ("docs",)
    if test.endswith(".TestMusicEditorReleaseExports"):
        return ("release",)
    if test.endswith(".TestStoryBrowserDownloads"):
        return ("downloads",)
    if test == SKIP_TEST:
        return ("headless", "nonative", "wasm")
    return ("headless", "nonative")


def plan(revision):
    with CASES.open(encoding="utf-8") as f:
        cases = list(csv.DictReader(f, delimiter="\t"))
    if [c["id"] for c in cases] != IDS:
        raise ValueError("missing, duplicate or reordered scenario")
    index = {c["id"][4:]: c for c in cases}
    rows = {}

    def add(code, variant, platform="linux-amd64", renderer="none", tests=(), expected=None):
        case = index[code]
        row = dict(id=case["id"], variant=variant, **revision, base_revision=BASE,
                   fixture=case["fixture"], initial="clean copy of " + case["fixture"],
                   scenario=case["scenario"], expected=case["expected"], seed=42 if any(t.startswith('tests/integration.') for t in tests) else None,
                   fixed_hz=60 if code.startswith(('D', 'E', 'J02')) else None,
                   platform=platform, renderer=renderer, tests=sorted(tests), checks=expected or {},
                   command_or_protocol=None, actual=None, evidence=[], status="NOT_RUN")
        if key(row) in rows:
            raise ValueError("duplicate " + key(row))
        rows[key(row)] = row

    for code, case in index.items():
        groups = defaultdict(set)
        for test in case["tests"].split():
            if not re.fullmatch(r"[a-z0-9/_]+\.Test\w+", test):
                raise ValueError(f"invalid test {test}")
            for mode in test_modes(test):
                groups[mode].add(test)
        for mode, tests in groups.items():
            add(code, "go-" + mode, "js-wasm" if mode == "wasm" else TARGETS[0],
                "gl33" if mode == "native" else "none", tests)
        if case["protocols"] != "-":
            for variant in case["protocols"].split():
                add(code, variant)

    for platform, renderer in WEB:
        for code, variant in (("C10", "unlock-and-seek"), ("H03", "split-dpr"),
                              ("H07", "autoplay-hidden-recovery"), ("H09", "worker-failure"),
                              ("H10", "decode-offline"), ("I09", "movie-roundtrip"),
                              ("J07", "dev"), ("J07", "release")):
            add(code, variant, platform, renderer)
        for response in (200, 206):
            add("H08", f"http-{response}-seek-disconnect", platform, renderer)
    for platform in TARGETS:
        for code, variant in (("H10", "decode-offline"), ("I09", "movie-roundtrip"),
                              ("J09", "native-execution")):
            add(code, variant, platform, "native")
    for variant in ("dev", "release"):
        add("J07", variant, TARGETS[0], "gl33")
    for browser, locale, lesson in product(BROWSERS, ("en", "ru"),
                                           ("dialogue", "line", "sequence", "mix", "music", "video", "record")):
        add("J06", f"{locale}-{lesson}", browser, "wasm-canvas")
    for device in ("mouse", "keyboard", "touchscreen", "gamepad", "two-pads-disconnect", "audio-output"):
        add("J09", device, TARGETS[0], "physical")
    hosts = [(TARGETS[0], r) for r in ("headless", "nonative", "gl33")] + WEB
    for (platform, renderer), lang in product(hosts, ("en", "ru")):
        for rate, audio in product((30, 60, 144), ("audio", "silent")):
            add("E10", f"replay-{lang}-{rate}-{audio}", platform, renderer)
        for route, checks in (("reject", (7, 0, False, 0)), ("single-load", (7, 0, False, 0)),
                              ("seal", (7, 0, False, 0)), ("open", (12, 1, True, 1)),
                              ("skip", (12, 1, True, 1)), ("cancel-before", (7, 0, False, 0)),
                              ("resume-after", (12, 1, True, 1)), ("retry", (12, 1, True, 1)),
                              ("revisit", (12, 1, True, 1))):
            add("J02", f"coop-{lang}-{route}", platform, renderer,
                expected=dict(zip(("coins", "reward_count", "gate_open", "transitions"), checks, strict=True)))
    if {row["id"] for row in rows.values()} != set(IDS):
        raise ValueError("scenario with no variants")
    return rows


def exact(a, b):
    return json.dumps(a, sort_keys=True, allow_nan=False) == json.dumps(b, sort_keys=True, allow_nan=False)


def skip_points():
    # Independent oracle for airlock.aesequence, including both endpoints.
    end = 8 * SECOND
    points = {anchor * SECOND // 2 + delta: -1
              for anchor in (0, 1, 4, 5, 11, 12, 14, 16)
              for delta in (-1, 0, 1) if 0 <= anchor * SECOND // 2 + delta <= end}
    points.update({i * SECOND // 60: i for i in range(481)})
    for name in ("open", "seal"):
        paid = name == "open"
        for at, frame in sorted(points.items()):
            yield dict(At=at, Frame=frame, Branch=name, Status="Completed" if paid else "Sealed",
                       Coins=12 if paid else 7, Rewards=int(paid), GateOpen=paid, InYard=paid,
                       Commits=3 if paid else 1, Transitions=int(paid), Finals=1)


def verify_skip(path):
    expected = list(skip_points())
    actual = load_json(path)
    if not isinstance(actual, list) or len(actual) != len(expected):
        raise ValueError(f"incomplete skip matrix, expected {len(expected)} rows")
    for sample, oracle in zip(actual, expected, strict=True):
        if not exact(sample, oracle):
            raise ValueError(f"wrong skip outcome {oracle['Branch']} at {oracle['At']}")


def load_json(path):
    def fields(items):
        obj = dict(items)
        if len(obj) != len(items):
            raise ValueError("duplicate result field")
        return obj
    return json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=fields)


def description(value):
    return isinstance(value, str) and value.strip().upper() not in {
        "", "PASS", "FAIL", "SKIP", "SKIPPED", "BLOCKED", "NOT_RUN", "RUNNING", "N/A"}


def check_protocol(row, actual):
    name = key(row)
    if not description(actual.get("observed")) or not description(actual.get("environment")):
        raise ValueError(f"{name} requires observations and environment")
    for field, expected in row["checks"].items():
        if not exact(actual.get(field), expected):
            raise ValueError(f"{name} wrong {field}")
    renderer = row["renderer"]
    if renderer == "physical":
        if actual.get("emulated") is not False or not description(actual.get("device")):
            raise ValueError(f"{name} requires a physical device")
    if renderer in {"gl33", "native", "webgl2", "canvas2d", "wasm-canvas"}:
        if actual.get("renderer") != renderer or not description(actual.get("backend")):
            raise ValueError(f"{name} did not observe the selected renderer")
    if row["platform"] in BROWSERS:
        if not description(actual.get("browser_version")):
            raise ValueError(f"{name} missing browser version")
    if row["id"][4] in "HI":
        for field in ("backend", "versions", "container", "profile", "dimensions", "time_base", "measurements"):
            if not description(actual.get(field)):
                raise ValueError(f"{name} missing media {field}")


def validate(rows, revision, folder):
    planned = plan(revision)
    files, go, seen = {}, {}, set()
    for row in rows:
        name = key(row)
        if name in seen or name not in planned:
            raise ValueError(f"duplicate or unknown variant {name}")
        seen.add(name)
        original = planned[name]
        if set(row) != set(original) or any(not exact(row[k], v) for k, v in original.items() if k not in MUTABLE):
            raise ValueError(f"{name} changed plan or source identity")
        status = row["status"]
        if status not in ("NOT_RUN", "RUNNING", "BLOCKED", "FAIL", "PASS"):
            raise ValueError(f"{name} invalid status")
        if status == "NOT_RUN":
            if row != original:
                raise ValueError(f"{name} observations need an outcome")
            continue
        cmd = row["command_or_protocol"]
        actual = row["actual"]
        if not description(cmd) or not isinstance(actual, dict) or not actual:
            raise ValueError(f"{name} lacks command or actual result")
        logs = row["evidence"]
        if not isinstance(logs, list) or not logs:
            raise ValueError(f"{name} lacks evidence")
        for item in logs:
            path = folder / item["path"]
            if path not in files:
                files[path] = evidence(folder, path)
            if files[path] != item:
                raise ValueError(f"{name} evidence changed")
        if status != "PASS":
            if actual.get("status") != status or not description(actual.get("reason")):
                raise ValueError(f"{name} missing reason")
            continue
        if actual.get("executed") is not True or actual.get("status") != "PASS":
            raise ValueError(f"{name} unverified execution")
        first = folder / logs[0]["path"]
        if row["tests"]:
            if first not in go:
                manifest = load_json(first)
                if manifest["revision"] != revision or manifest["exit"] != 0 or not manifest["command"]:
                    raise ValueError(f"{name} wrong Go execution")
                log = folder / manifest["log"]["path"]
                if evidence(folder, log) != manifest["log"]:
                    raise ValueError(f"{name} wrong Go log")
                results = go_outcomes(log)
                with log.open(encoding="utf-8") as stream:
                    ends = {event["Package"].removeprefix("aego/"): event["Action"]
                            for event in map(json.loads, stream)
                            if "Test" not in event and event.get("Action") in ("pass", "fail", "skip")}
                go[first] = manifest, results, ends
            manifest, results, ends = go[first]
            if (cmd != manifest["command"] or row["variant"] != "go-" + manifest["mode"]
                    or logs[1:] != [manifest["log"]] + manifest["samples"]):
                raise ValueError(f"{name} mixed executions")
            tests = row["tests"]
            if (not exact(actual.get("tests"), tests)
                    or any(results.get(t) != "PASS" or ends.get(t.split(".Test")[0]) != "pass" for t in tests)):
                raise ValueError(f"{name} incomplete Go run")
            if SKIP_TEST in tests:
                if len(manifest["samples"]) != 1:
                    raise ValueError(f"{name} missing skip samples")
                verify_skip(folder / manifest["samples"][0]["path"])
        else:
            if len(logs) < 2:
                raise ValueError(f"{name} needs underlying evidence")
            proof = load_json(first)
            if not exact(proof, {**revision, "key": name, "command_or_protocol": cmd,
                                 "actual": actual, "artifacts": logs[1:]}):
                raise ValueError(f"{name} protocol disagrees with summary")
            if any((folder / item["path"]).resolve() == first.resolve() for item in logs[1:]):
                raise ValueError(f"{name} protocol cannot be its own evidence")
            check_protocol(row, actual)
    if missing := set(planned) - seen:
        raise ValueError("missing " + ", ".join(sorted(missing)))


def save(path, obj):
    path.write_text(json.dumps(obj, ensure_ascii=False, indent=1, allow_nan=False) + "\n", encoding="utf-8")


def run_go(rows, revision, folder, mode):
    selected = [r for r in rows if r["variant"] == "go-" + mode]
    tests = sorted({t for row in selected for t in row["tests"]})
    packages, names = zip(*(t.split(".Test", 1) for t in tests))
    cwd = ROOT if mode != "docs" else ROOT / "tools/gendocs"
    paths = sorted({"./" + (ROOT / pkg).relative_to(cwd).as_posix() for pkg in packages})
    cmd = ["go", "test", "-count=1", "-json", "-p=1", "-timeout=45m"]
    if TAGS[mode]:
        cmd.append("-tags=" + TAGS[mode])
    env = os.environ.copy()
    if mode == "wasm":
        goroot = subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()
        cmd.append("-exec=" + str(Path(goroot) / "lib/wasm/go_js_wasm_exec"))
        env.update(GOOS="js", GOARCH="wasm", GOMAXPROCS="1")
    cmd.extend(["-run", "^Test(" + "|".join(sorted(set(names))) + ")$", *paths])
    attempt = folder / f"{mode}-{time.time_ns()}"
    attempt.mkdir()
    samples = attempt / "skip.json"
    if SKIP_TEST in tests:
        env["AEGO_SEQUENCE_REPORT"] = str(samples.resolve())
    log = attempt / "events.jsonl"
    start = time.monotonic()
    with log.open("wb") as out, (attempt / "stderr.txt").open("wb") as err:
        result = subprocess.run(cmd, cwd=cwd, stdout=out, stderr=err, env=env)
    record = dict(revision=revision, mode=mode, exit=result.returncode,
                  command=shlex.join(cmd), cwd=cwd.relative_to(ROOT).as_posix(),
                  seconds=round(time.monotonic() - start, 3), log=evidence(folder, log),
                  samples=[evidence(folder, samples)] if samples.is_file() else [])
    manifest = attempt / "manifest.json"
    save(manifest, record)
    proof = [evidence(folder, manifest), record["log"], *record["samples"]]
    outcomes = go_outcomes(log)
    for row in selected:
        failed = [t for t in row["tests"] if outcomes.get(t) == "FAIL"]
        absent = [t for t in row["tests"] if outcomes.get(t) not in ("PASS", "FAIL")]
        status = "FAIL" if failed else "BLOCKED" if absent or result.returncode else "PASS"
        actual = dict(status=status, tests=row["tests"], executed=not absent)
        if status != "PASS":
            actual["reason"] = f"exit {result.returncode}, failed {failed}, skipped or missing {absent}"
        row.update(command_or_protocol=record["command"], actual=actual, evidence=proof, status=status)
    print(attempt, record["seconds"], "s")
    return int(any(row["status"] != "PASS" for row in selected))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["plan", "go", "record", "verify"])
    parser.add_argument("--dir", type=Path)
    parser.add_argument("--mode", choices=sorted(TAGS))
    parser.add_argument("--proof", type=Path, action="append")
    parser.add_argument("--partial", action="store_true")
    args = parser.parse_args()
    revision = identity()
    folder = (args.dir or ROOT / ".cache/stage15" / revision["source_sha"][:12]).resolve()
    folder.mkdir(parents=True, exist_ok=True)
    path = folder / "summary.json"
    if subprocess.run(["git", "merge-base", "--is-ancestor", BASE, revision["source_sha"]], cwd=ROOT).returncode:
        parser.error("missing integrated UI baseline")
    code = 0
    if args.action == "plan":
        if path.exists():
            parser.error(f"{path} already exists")
        rows = list(plan(revision).values())
    else:
        rows = load_json(path)
        validate(rows, revision, folder)
    if args.action == "go":
        if not args.mode:
            parser.error("go needs --mode")
        code = run_go(rows, revision, folder, args.mode)
    if args.action == "record":
        if not args.proof:
            parser.error("record needs --proof")
        by_name = {key(r): r for r in rows if not r["tests"]}
        seen = set()
        for report in args.proof:
            proof = load_json(report)
            name = proof["key"]
            if name in seen or any(proof[k] != v for k, v in revision.items()):
                raise ValueError(f"conflicting protocol {name}")
            seen.add(name)
            row = by_name[name]
            row.update(actual=proof["actual"], command_or_protocol=proof["command_or_protocol"],
                       status=proof["actual"]["status"], evidence=[evidence(folder, report), *proof["artifacts"]])
    if identity() != revision:
        parser.error("source changed during the run")
    if args.action != "verify":
        validate(rows, revision, folder)
        attempt = folder / f"attempt-{time.time_ns()}.json"
        save(attempt, rows)
        pending = attempt.with_suffix(".tmp")
        pending.write_bytes(attempt.read_bytes())
        pending.replace(path)
    counts = Counter(r["status"] for r in rows)
    missing = sorted({r["id"] for r in rows if r["status"] != "PASS"})
    print(f"{len(IDS) - len(missing)}/{len(IDS)} IDs, {counts['PASS']}/{len(rows)} variants", dict(counts))
    if args.action == "verify" and missing:
        print("Incomplete:", *missing)
        if not args.partial:
            return 1
    return code


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, TypeError, KeyError, ValueError) as exc:
        sys.exit(f"acceptance error: {exc}")
