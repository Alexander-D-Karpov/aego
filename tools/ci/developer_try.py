"""Exercise the generated Try catalog with real Inspector, Game View and archive readers."""

from collections import Counter, defaultdict
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shlex
import subprocess
import tempfile
import time

import developer_acceptance as acceptance
from developer_baseline import effects
from developer_evidence import guide_observed, passed, record, run_tests, save_batch, unused_path, write

ROOT = acceptance.ROOT
NATIVE = "TestSelectedTryExperiment"
ARCHIVES = "TestGameUIStationProjects"


def cases(plan, target=None):
    for (case, variant), row in plan.items():
        if case != "S16-L05":
            continue
        backend = "native" if variant.startswith("native/") else "/".join(variant.split("/")[:3])
        if target and backend != target:
            continue
        group = "workspace" if row["experiment"] is None else "experiments"
        yield case, variant, "catalog", backend, group, row["experiment"]


def identity(site, source, actions):
    def load(name):
        return json.loads((site / name).read_bytes(), object_pairs_hook=acceptance.unique)

    manifest = load("docs-build.json")
    revision = manifest["commit"]
    if not re.fullmatch("[0-9a-f]{8,40}", revision) or not source["sourceCommit"].startswith(revision):
        raise ValueError("different Try site commit")
    if manifest["registrySHA256"] != acceptance.sha(site / "docs-registry.json"):
        raise ValueError("Try registry changed")
    observed = {}
    for entry in load("docs-registry.json")["entries"]:
        demo = entry.get("Demo")
        if not demo:
            continue
        for action in demo["actions"]:
            key = (entry["ID"], action["id"])
            if key in observed or key[0] != demo["componentID"] or entry["TrySelect"] != key[0]:
                raise ValueError(f"duplicate or mismatched Try action {key}")
            observed[key] = dict(demo=demo["demoID"], source=demo["identity"], expected=effects(action["expected"]))
    if not actions or observed != {key: dict(item, expected=effects(item["expected"])) for key, item in actions.items()}:
        raise ValueError("Try registry does not match the source experiments")
    files = {name: acceptance.sha(site / name) for name in (
        "try/aego-docs.wasm", "try/story.wasm", "try/wasm_exec.js", "docs-build.json", "docs-registry.json",
        "assets/loader.js", "assets/try.js", "assets/style.css")}
    for asset in ("loader.js", "try.js", "style.css"):
        if files["assets/"+asset] != acceptance.sha(ROOT / "tools/gendocs/site/static" / asset):
            raise ValueError(f"stale Try asset {asset}")
    pages = hashlib.sha256()
    for component in sorted({component for component, _ in actions}):
        for prefix in ("", "ru/"):
            pages.update((site / (prefix+"ref/"+component+".html")).read_bytes())
    return dict(id=manifest["buildID"], files=files, pages=pages.hexdigest())


def matches(actual, expected, tolerance):
    if isinstance(actual, list) and isinstance(expected, list):
        return len(actual) == len(expected) and all(matches(x, y, tolerance) for x, y in zip(actual, expected))
    if type(actual) in (int, float) and type(expected) in (int, float):
        return abs(actual - expected) <= tolerance
    return type(actual) is type(expected) and actual == expected


def observed(reading, expected):
    name, before, after = reading
    tolerance = expected.get("tolerance", 0)
    return (name == expected["observable"] and matches(after, expected["equals"], tolerance)
            and (not expected.get("changes") or not matches(after, before, tolerance)))


def check_log(text, target, group, code):
    lines = Counter(text.splitlines())
    values = {}
    for line in lines:
        if line.startswith("readings "):
            _, variant, data = line.split(" ", 2)
            if variant in values or lines[line] != 1:
                raise ValueError(f"duplicate Try readings for {variant}")
            values[variant] = json.loads(data)
    native_ok = code == 0 and passed(text, NATIVE)
    opened = code == 0 and passed(text, ARCHIVES)

    def observation(row):
        variant = row["variant"]
        parts = variant.removeprefix(target+"/").split("/")
        lang, test = parts[:2]
        if target == "native":
            return native_ok and guide_observed(text, variant+" checked"), None
        key = target.removeprefix("web/")+"/"+lang+"/"
        if group == "workspace":
            ok = opened and lines["workspace "+key+test+" checked"] == 1
            if test in ("original", "edited"):
                file = "current" if test == "edited" else "original"
                ok = ok and guide_observed(text, f"station {lang}/{file} checked")
            return ok, None
        actual = values.get(variant, [])
        expected = row["experiment"]["expected"]
        checked = code in (0, 1) and lines["catalog "+key+parts[2]+" checked"] == 1
        ok = checked and len(actual) == len(expected) and all(observed(x, y) for x, y in zip(actual, expected))
        return ok, actual

    return observation


def capture(output, rows, selected, site, manifest, retry):
    pending = defaultdict(list)
    for case, variant, _, target, group, _ in selected:
        row = rows[case, variant]
        if row["status"] != "PASS":
            lang = variant.split("/")[1] if target == "native" else ""
            pending[target, group, lang].append(row)
    with tempfile.TemporaryDirectory() as tmp:
        tools = {}
        for target, group, lang in sorted(pending, key=lambda k: (k[1]!="workspace", k[0], k[2])):
            batch = pending[target, group, lang]
            labels = ["try", target.replace("/", "-"), group]
            if lang:
                labels.append(lang)
            name = "-".join(labels)
            print(name, len(batch), flush=True)
            log = unused_path(output, name, ".log")
            env = dict(os.environ, SDL_AUDIO_DRIVER="dummy", SDL_AUDIODRIVER="dummy",
                       LIBGL_ALWAYS_SOFTWARE="1", LP_NUM_THREADS="2")
            command = ["python3", "tools/ci/developer_capture.py", "--only", "S16-L05",
                       "--try-site", str(site), "--try-target", target, "OUTPUT"]
            native = target == "native"
            components = sorted({row["variant"].split("/")[-2] for row in batch})
            if native or group == "workspace":
                pkg, tags = ("app/docsview", "aego_editor,aego_gltest") if native else ("tests/integration", "aego_nonative")
                if pkg not in tools:
                    binary = Path(tmp) / pkg.split("/")[-1]
                    subprocess.run(["go", "test", "-tags", tags, "-c", "-o", binary, "./"+pkg],
                                   cwd=ROOT, env=env, check=True)
                    tools[pkg] = binary
                exe = tools[pkg]
            started = datetime.now(timezone.utc).isoformat()
            begin = time.monotonic_ns()
            environment = platform.platform()+" muted"
            if native:
                env.update(AEGO_TRY_LANGUAGE=lang, AEGO_TRY_COMPONENT=",".join(components),
                           AEGO_TRY_EXPERIMENT="", AEGO_TRY_ENVIRONMENT="native", SDL_VIDEODRIVER="offscreen")
                code = run_tests([str(exe), "-test.v", "-test.run=^"+NATIVE+"$", "-test.timeout=30m"],
                                 ROOT / pkg, env, log, timeout=1900)
                digest = acceptance.sha(exe)
                environment += " SDL offscreen software GL"
            else:
                backend = target.removeprefix("web/")
                env["AEGO_EPISODE_CASE"] = backend
                downloads = Path(tmp) / name
                args = [str(downloads)] if group == "workspace" else ["--catalog", *components]
                cmd = ["sh", "tools/websmoke/private-xvfb.sh", "node", "tools/websmoke/try-workspace.mjs", str(site), *args]
                code = run_tests(cmd, ROOT, env, log, timeout=600 if group == "workspace" else 7200)
                digest = manifest["files"]["try/aego-docs.wasm"]
                environment += " private Xvfb "+backend+" docs "+manifest["id"]
                if group == "workspace" and code == 0:
                    env["AEGO_STATION_DOWNLOADS"] = str(downloads / backend)
                    with log.open("ab") as out:
                        code = subprocess.run([exe, "-test.v", "-test.run=^"+ARCHIVES+"$", "-test.timeout=3m"],
                                              env=env, cwd=ROOT / pkg, stdout=out, stderr=subprocess.STDOUT).returncode
                    environment += " editor "+acceptance.sha(exe)
            elapsed = (time.monotonic_ns()-begin)//1_000_000
            text = log.read_text(encoding="utf8")
            observe = check_log(text, target, group, code)
            proof_log = record(log, "test-log")
            for row in batch:
                ok, readings = observe(row)
                status = "PASS" if ok else "FAIL"
                reason = "" if ok else f"Try check missing or failed in {log.name}, group exit {code}"
                attempt = dict(buildId=digest, candidateId=row["sourceTree"], started=started, durationMs=elapsed,
                               command=shlex.join(command), environment=environment, status=status, reason=reason,
                               observed=row["variant"]+" checked" if ok else reason)
                if row["attempts"]:
                    attempt["retryReason"] = retry
                path = unused_path(output, "try-"+row["variant"].replace("/", "-"), ".json")
                proof = {k: row[k] for k in ("case", "variant", "sourceTree", "sourceCommit", "testRevision",
                                            "planVersion", "fixture", "caseRevision")}
                if not native:
                    proof["browser"], proof["backend"] = backend.split("/")
                write(path, {**proof, **attempt, "checks": {group: ok}, "group": name, "readings": readings})
                attempt["evidence"] = [proof_log, record(path, "observation")]
                row.update(status=status, attempts=[*row["attempts"], attempt], reason=reason)
            save_batch(output, [(row, group, None) for row in batch])
