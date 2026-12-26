"""Plan and verify the Game UI matrix on a single clean Git tree."""

import argparse
from collections import Counter, defaultdict
import csv
import hashlib
import json
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import time


ROOT = Path(__file__).resolve().parents[2]
CASES = Path(__file__).with_name("gameui_cases.tsv")
IDS = {f"{letter}{i:02d}" for letter, count in zip("ABCDEFGH", [9, 15, 7, 9, 13, 10, 11, 13])
       for i in range(1, count + 1)}
KEY = ("id", "variant", "platform", "renderer")


def identity():
    def git(*args):
        return subprocess.check_output(["git", *args], cwd=ROOT, text=True).strip()
    if git("status", "--porcelain"):
        raise ValueError("capture a clean checkout including new files before recording")
    return dict(source_sha=git("rev-parse", "HEAD"), tree_id=git("rev-parse", "HEAD^{tree}"))


def key(row):
    return "/".join(row[k] for k in KEY)


def go_mode(test):
    if test.startswith("app/docsview."):
        return "editor"
    if test.startswith("platform/sdl.") or test.endswith(("GL", "AuthoringNative")):
        return "gl33"
    return "headless"


def plan(revision):
    with CASES.open(encoding="utf-8") as f:
        cases = list(csv.DictReader(f, delimiter="\t"))
    if [c["id"] for c in cases] != sorted(IDS):
        raise ValueError("missing, reordered or duplicate acceptance ID")
    rows = {}

    def add(ident, variant, platform="linux", renderer="headless", tests=()):
        case = index[ident]
        row = dict(id=ident, variant=variant, platform=platform, renderer=renderer,
                   **revision, scenario=case["scenario"], expected=case["expected"],
                   tests=list(tests), command=None, actual=None, evidence=[], status="NOT_RUN")
        if key(row) in rows:
            raise ValueError("duplicate variant " + key(row))
        rows[key(row)] = row

    index = {c["id"]: c for c in cases}
    for ident, case in index.items():
        groups = defaultdict(list)
        if case["tests"] != "-":
            for test in case["tests"].split():
                groups[go_mode(test)].append(test)
        for mode, tests in groups.items():
            add(ident, "go-" + mode, renderer="gl33" if mode == "gl33" else "headless", tests=tests)

    for mode in ("headless", "nonative", "runtime", "wasm", "try"):
        add("A06", "dependencies-" + mode)
    for size in ("1280x720", "1920x1080", "360x800", "800x360", "391x457"):
        for dpr in (1, 1.25, 2):
            name = f"{size}-{dpr}"
            add("A08", "go-" + name, tests=["format/uidoc.TestViewportInputAndSplit/" + name])
    for ident, name in (("B03", "widget-states"), ("D03", "inspector"), ("D06", "preview-play"),
                        ("D07", "live-inspection"), ("H07", "problems-help")):
        add(ident, name, renderer="editor-gl33")
    for device in ("linux-amd64", "windows-amd64", "darwin-amd64", "darwin-arm64"):
        add("H11", "build", device, "native")
        add("H11", "window-keyboard-font-profile", device, "native")
    for method in ("ime-candidates", "physical-controller-pair", "physical-touch-resize"):
        add("H11", method, "device", "native")
    for profile in ("development", "release"):
        for game in ("radio", "classic", "platformer", "topdown", "station"):
            add("H09", game + "-" + profile, renderer="gl33")
            for browser in ("chromium", "firefox"):
                for backend in ("webgl2", "canvas"):
                    add("H09", game + "-" + profile, browser, backend)
    for browser in ("chromium", "firefox"):
        for renderer in ("webgl2", "canvas"):
            for ident, name in (("C03", "capture-blur"), ("E13", "composition"),
                                ("H10", "resize-resume-offline"), ("H10", "locale-split-input")):
                add(ident, name, browser, renderer)
            add("H10", "http-200" if renderer == "canvas" else "http-206", browser, renderer)
        add("H10", "context-restored", browser, "webgl2")
        for lang in ("ru", "en"):
            add("H08", "try-reset-download-" + lang, browser, "webgl2")
    for ident, variant in (("H01", "migration-rollback"), ("H05", "old-new-replay"),
                           ("H06", "sdk-cli-mcp"), ("H07", "ru-en-index"),
                           ("H08", "native-try"), ("H09", "corrupt-package"),
                           ("H12", "race"), ("H12", "sizes"), ("H12", "before-after"),
                           ("H12", "cold-warm"), ("H13", "ci-full"),
                           ("H13", "gitea"), ("H13", "github-native")):
        add(ident, variant)
    if {r["id"] for r in rows.values()} != IDS:
        raise ValueError("an ID has no variant")
    return rows


def digest(file):
    with file.open("rb") as src:
        return hashlib.file_digest(src, "sha256").hexdigest()


def evidence(folder, file):
    path = file.resolve().relative_to(folder.resolve())
    if not file.is_file() or file.stat().st_size == 0:
        raise ValueError(f"empty or missing evidence {path}")
    return {"path": path.as_posix(), "sha256": digest(file)}


def go_outcomes(file):
    outcomes = {}
    started = set()
    failed = set()
    with file.open(encoding="utf-8") as f:
        for line in f:
            event = json.loads(line)
            name = event.get("Test", "")
            if not name:
                continue
            prefix = event["Package"].removeprefix("go.akarpov.ru/aego/") + "."
            test = prefix + name
            action = event["Action"]
            if action in ("fail", "skip"):
                parent = prefix + name.split("/")[0]
                failed.update((test, parent))
                outcomes[parent] = outcomes[test] = "FAIL" if action == "fail" else "BLOCKED"
            if action == "run":
                started.add(test)
            if action == "pass" and test in started and test not in failed:
                outcomes[test] = "PASS"
    return outcomes


def validate(rows, revision, folder):
    expected = plan(revision)
    seen = set()
    cache = {}
    results = {}
    for row in rows:
        name = key(row)
        if name not in expected or name in seen:
            raise ValueError("unexpected or duplicate " + name)
        seen.add(name)
        for field, value in expected[name].items():
            if field not in ("command", "actual", "status", "evidence") and row[field] != value:
                raise ValueError(f"{name} wrong {field}")
        status = row["status"]
        if status not in ("PASS", "FAIL", "BLOCKED", "NOT_RUN"):
            raise ValueError(f"{name} invalid status")
        if status == "NOT_RUN":
            if row["actual"] or row["command"] or row["evidence"]:
                raise ValueError(f"{name} observations need an outcome")
            continue
        if not all(isinstance(row[k], str) and row[k].strip() for k in ("command", "actual")):
            raise ValueError(f"{name} needs command and observation")
        if not row["evidence"]:
            raise ValueError(f"{name} lacks evidence")
        for item in row["evidence"]:
            path = folder / item["path"]
            if path not in cache:
                cache[path] = evidence(folder, path)
            if item != cache[path]:
                raise ValueError(f"{name} evidence changed")
        if status == "PASS":
            if row["tests"]:
                file = folder / row["evidence"][0]["path"]
                if file not in results:
                    results[file] = go_outcomes(file)
                if any(results[file].get(test) != "PASS" for test in row["tests"]):
                    raise ValueError(f"{name} incomplete Go run")
            elif not row.get("executed"):
                raise ValueError(f"{name} unexecuted")
    missing = set(expected) - seen
    if missing:
        raise ValueError("missing " + ", ".join(sorted(missing)))


def run_go(rows, folder, mode):
    selected = [r for r in rows if r["tests"] and go_mode(r["tests"][0]) == mode]
    tests = {test for row in selected for test in row["tests"]}
    packages = sorted({"./" + test.split(".")[0] for test in tests})
    names = sorted({test.partition(".")[2].partition("/")[0] for test in tests})
    tags = {"gl33": ["-tags=aego_gltest"], "editor": ["-tags=aego_editor"], "headless": []}
    cmd = ["go", "test", "-json", "-count=1", "-p=1", *tags[mode], "-run", "^(" + "|".join(names) + ")$", *packages]
    file = folder / f"{mode}-{time.time_ns()}.jsonl"
    print(f"{mode}: {len(tests)} tests, output {file}", flush=True)
    with file.open("xb") as out:
        result = subprocess.run(cmd, cwd=ROOT, stdout=out)
    outcomes = go_outcomes(file)
    log = evidence(folder, file)
    for row in selected:
        states = {t: outcomes.get(t, "BLOCKED") for t in row["tests"]}
        status = next(s for s in ("FAIL", "BLOCKED", "PASS") if s in states.values())
        if result.returncode and status == "PASS":
            status = "BLOCKED"
        row.update(status=status, actual=json.dumps(states), command=shlex.join(cmd), evidence=[log])
    return result.returncode or int(any(r["status"] != "PASS" for r in selected))


def record(rows, folder, args):
    row, = [r for r in rows if key(r) == args.variant]
    if row["tests"]:
        raise ValueError("use the go runner for automated cases")
    if not args.files:
        raise ValueError("attach the log or observation protocol")
    proofs = []
    for file in args.files:
        dest = folder / "attachments" / (digest(file) + file.suffix)
        dest.parent.mkdir(exist_ok=True)
        if not dest.exists():
            shutil.copyfile(file, dest)
        proofs.append(evidence(folder, dest))
    row.update(status=args.status, command=args.command, actual=args.actual,
               evidence=proofs, executed=args.executed)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("folder", type=Path)
    actions = cli.add_subparsers(dest="action", required=True)
    actions.add_parser("plan")
    actions.add_parser("go").add_argument("mode", choices=["headless", "editor", "gl33"])
    verify = actions.add_parser("verify")
    verify.add_argument("--partial", action="store_true")
    capture = actions.add_parser("record")
    capture.add_argument("variant")
    capture.add_argument("status", choices=["PASS", "FAIL", "BLOCKED"])
    capture.add_argument("--command", required=True)
    capture.add_argument("--actual", required=True)
    capture.add_argument("--executed", action="store_true")
    capture.add_argument("--files", type=Path, nargs="+", required=True)
    args = cli.parse_args()
    revision = identity()
    folder = args.folder.resolve()
    report = folder / "summary.jsonl"
    exit_code = 0
    if args.action == "plan":
        folder.mkdir(parents=True, exist_ok=False)
        rows = list(plan(revision).values())
    else:
        rows = [json.loads(line) for line in report.read_text(encoding="utf-8").splitlines()]
        validate(rows, revision, folder)
    if args.action == "go":
        exit_code = run_go(rows, folder, args.mode)
    if args.action == "record":
        record(rows, folder, args)
    if args.action != "verify":
        validate(rows, identity(), folder)
        snapshot = folder / f"attempt-{time.time_ns()}.jsonl"
        snapshot.write_text("".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows), encoding="utf-8")
        pending = folder / "summary.tmp"
        shutil.copyfile(snapshot, pending)
        pending.replace(report)
    counts = Counter(row["status"] for row in rows)
    incomplete = {row["id"] for row in rows if row["status"] != "PASS"}
    print(f"{len(IDS - incomplete)}/{len(IDS)} IDs, {len(rows)} variants", dict(counts))
    if args.action == "verify" and incomplete and not args.partial:
        print("Incomplete:", *sorted(incomplete))
        return 1
    return exit_code


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (KeyError, ValueError, OSError) as exc:
        sys.exit(f"acceptance error: {exc}")
