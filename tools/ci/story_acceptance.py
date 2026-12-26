"""Plan, run and verify the story and media matrix for a clean revision."""

import argparse
import base64
import hashlib
from collections import Counter, defaultdict
import csv
from itertools import product
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import time

import story_capture
import story_host
import story_platform
import story_tutorial
import story_web
from gameui_acceptance import ROOT, digest, evidence, go_outcomes, identity, key


CASES = Path(__file__).with_name("story_cases.tsv")
BASE = "812502abe35babd9a74fb9d0acf153c618d9b4eb"
IDS = [f"S15-{letter}{i:02d}" for letter in "ABCDEFGHIJ" for i in range(1, 11)]
MUTABLE = {"command_or_protocol", "actual", "evidence", "status"}
TARGETS = ("linux-amd64", "windows-amd64", "darwin-amd64", "darwin-arm64")
BROWSERS = ("chromium", "firefox")
WEB = list(product(BROWSERS, ("webgl2", "canvas2d")))
TAGS = {"headless": "", "nonative": "aego_nonative", "native": "aego_editor,aego_gltest",
        "release": "aego_export_smoke", "downloads": "aego_story_downloads,aego_nonative",
        "profile": "aego_nonative,aego_story_profile", "stress": "aego_editor,aego_gltest,aego_story_profile",
        "race": "aego_nonative", "docs": "", "wasm": "aego_nonative"}
REPLAY_TEST = "tests/integration.TestDialogueAirlockRecording"
DOWNLOAD_TEST = "tests/integration.TestStoryBrowserDownloads"
CREW_TEST = "tests/integration.TestLastSignalCrew"
TAPE = ROOT / "tests/storyreplay/testdata/airlock.aeinput"
MIX_TEST = "modules/audio.TestMixerLoad"
SKIP_TEST = "format/sequence.TestAirlockSkipMatrix"
SECOND = 70_560_000
MEDIA_TEST = "modules/audio.TestTenMinutesOfMedia"
LOAD_TESTS = {
    "lifetime-100": ("stress", ["app/edit.TestStoryPlayLifetimes", "modules/narrative.TestSequencePendingLifetime",
                               "modules/narrative.TestIdleStoryNoAllocations"]),
    "graph-and-timeline": ("profile", ["modules/narrative/editor.TestLargeDialogue",
                                      "modules/narrative/editor.TestLongTimeline"]),
    "long-media": ("profile", [MEDIA_TEST]),
    "race": ("race", ["modules/narrative.TestSequencePendingLifetime", "modules/audio/core/mix.TestTapConcurrent",
                      "format/dialogue.TestVisitBuffersArePrivateUntilCommit", "script/bind.TestRepeatedHostLabels",
                      "script/vm.TestHostStringCacheIsBoundedAndWeak", "modules/narrative/editor.TestLiveDialogueSearchAndUndo",
                      "render/recording.TestCancelOnFlush"]),
}



def test_modes(test):
    if test.startswith("app/edit.") or test.endswith((".TestStoryAgentTakeAndMix", ".TestMovieTextureAndAudio")):
        return ("native",)
    if test.startswith("tools/gendocs/"):
        return ("docs",)
    if test.endswith(".TestMusicEditorReleaseExports"):
        return ("release",)
    if test.endswith(".TestStoryBrowserDownloads"):
        return ("downloads",)
    if test.startswith('modules/audio.TestBrowserWorker'):
        return ('wasm',)
    if test == SKIP_TEST:
        return ("headless", "nonative", "wasm")
    return ("headless", "nonative")


# Named routes reuse the same Go run and retain their own required leaf tests.
ROUTES = {
    ("J03","legacy-and-new-paths"): [
        "tests/integration.Test" + case for case in (
            "PlatformerRunReplays", "PlatformerPitRespawns", "AttackShowsTheSlash",
            "PlatformerSaveRoundTrip", "GameUIPlatformerPauseReplay", "GameUIPlatformerLegacySave",
            "GameUIPlatformer", "PlatformerScout", "GameUITopdown", "TopdownRadio", "StationRadio",
            "GameUIRelay", "GameUIRelayTwinPads", "GameUIRelayLoad")],
    ("J04","cli-mcp-undo"): ["tests/integration.TestStoryAgentRevisionAndSave",
                            "tests/integration.TestStoryEditingOnDisk"],
    ("J05","sdk-compiled-docs"): ["tests/integration.TestDialogueProjectSDK",
        "tests/integration.TestDialogueExamplesInBothLanguages", "tests/integration.TestDialogueScreening",
        "tests/docs.TestRunBlocksCompileWithEveryModule", "tests/docs.TestStoryHelpSearch",
        "format/dialogue.TestInvalidSource", "format/sequence.TestLinkedLimitsAndEdges",
        "format/matroska.TestRejectMalformed", "editor/panels/problems.TestProblemF1AndAgentSnapshot"],
}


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
                   scenario=case["scenario"], expected=case["expected"], seed=42 if code in ("E10", "J02") or any(t.startswith('tests/integration.') for t in tests) else None,
                   fixed_hz=60 if code.startswith(('D', 'E', 'J02')) else None,
                   platform=platform, renderer=renderer, tests=sorted(tests), checks=expected or {},
                   command_or_protocol=None, actual=None, evidence=[], status="NOT_RUN")
        if key(row) in rows:
            raise ValueError("duplicate " + key(row))
        rows[key(row)] = row

    for code, case in index.items():
        groups = defaultdict(set)
        for test in case["tests"].split():
            if not re.fullmatch(r"[a-z0-9/_]+\.Test\w+(?:/[\w-]+)*", test):
                raise ValueError(f"invalid test {test}")
            for mode in test_modes(test):
                groups[mode].add(test)
        for mode, tests in groups.items():
            add(code, "go-" + mode, "js-wasm" if mode == "wasm" else TARGETS[0],
                "gl33" if mode == "native" else "none", tests)
        if case["protocols"] != "-":
            for variant in case["protocols"].split():
                if code == "J08" and variant in LOAD_TESTS:
                    mode, tests = LOAD_TESTS[variant]
                    add(code, variant, renderer="gl33" if mode == "stress" else "none", tests=tests)
                else:
                    add(code, variant, tests=ROUTES.get((code,variant), ()))

    for platform, renderer in WEB:
        for code, variant in (("C10", "unlock-and-seek"), ("H03", "split-dpr"),
                              ("H07", "autoplay-hidden-recovery"), ("H09", "worker-failure"),
                              ("H10", "decode-offline"), ("I09", "movie-roundtrip"),
                              ("I04", "resize-pause-resume"), ("I05", "bus-and-hud"),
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
        prefix = f"{DOWNLOAD_TEST}/{browser}/{locale}/"
        add("J06", f"{locale}-{lesson}", browser, "wasm-canvas",
            tests=(DOWNLOAD_TEST, prefix+"original", prefix+lesson))
    for device in ("mouse", "keyboard", "touchscreen", "gamepad", "two-pads-disconnect", "audio-output"):
        add("J09", device, TARGETS[0], "physical")
    hosts = [(TARGETS[0], r) for r in ("headless", "nonative", "gl33")] + WEB
    for (platform, renderer), lang in product(hosts, ("en", "ru")):
        for rate, audio in product((30, 60, 144), ("audio", "silent")):
            tests = ()
            if renderer in ("headless", "nonative"):
                child = f"{REPLAY_TEST}/{rate}/{lang}/audio={str(audio == 'audio').lower()}"
                tests = (REPLAY_TEST, REPLAY_TEST + "/record", child)
            add("E10", f"replay-{lang}-{rate}-{audio}", platform, renderer, tests,
                dict(Language=lang, FPS=rate, Audio=audio == "audio"))
        for route, checks in (("reject", (7, 0, False, 0)), ("single-load", (7, 0, False, 0)),
                              ("seal", (7, 0, False, 0)), ("open", (12, 1, True, 1)),
                              ("skip", (12, 1, True, 1)), ("cancel-before", (7, 0, False, 0)),
                              ("resume-after", (12, 1, True, 1)), ("retry", (12, 1, True, 1)),
                              ("revisit", (12, 1, True, 1))):
            tests = ()
            if renderer in ("headless", "nonative"):
                tests = (CREW_TEST, f"{CREW_TEST}/{lang}/{route}")
            add("J02", f"coop-{lang}-{route}", platform, renderer, tests,
                expected=dict(zip(("coins", "reward_count", "gate_open", "transitions"), checks, strict=True)))
    if {row["id"] for row in rows.values()} != set(IDS):
        raise ValueError("scenario with no variants")
    return rows


def run_mode(row):
    if not row["tests"]:
        return None
    if row["id"] == "S15-J08" and row["variant"] in LOAD_TESTS:
        return LOAD_TESTS[row["variant"]][0]
    if (row["id"][4:],row["variant"]) in ROUTES:
        return "headless"
    if DOWNLOAD_TEST in row["tests"]:
        return "downloads"
    if row["variant"].startswith("go-"):
        return row["variant"][3:]
    return row["renderer"]


def replay_rows(rows):
    return [row for row in rows if row["id"] == "S15-E10" and row["checks"]]


def crew_rows(rows):
    return [row for row in rows if row["id"] == "S15-J02" and row["checks"]]


def exact(a, b):
    return json.dumps(a, sort_keys=True, allow_nan=False) == json.dumps(b, sort_keys=True, allow_nan=False)


def media_evidence(folder, log, *, write=False):
    parts = []
    with log.open(encoding="utf-8") as stream:
        for event in map(json.loads, stream):
            if (event["Action"] == "output"
                    and event["Package"].removeprefix("go.akarpov.ru/aego/") + "." + event.get("Test", "") == MEDIA_TEST):
                parts.append(event["Output"])
    output = "".join(parts)
    pattern = r"media segment=(\d+) locale=(\d+) seek_ns=(\d+) max_drift_ns=(\d+) heap=(\d+) ahead=(\d+)"
    samples = [tuple(map(int, m)) for m in re.findall(pattern, output)]
    if len(samples) != 20:
        raise ValueError("expected 20 complete media segments")
    for i, (segment, locale, seek, drift, heap, ahead) in enumerate(samples):
        if (segment != i or locale != i % 2 or not seek or drift > 10**9 // 48000
                or not 0 < heap <= samples[0][4] + 8 * 2**20 or not 4096 <= ahead <= 19456):
            raise ValueError(f"invalid media segment {i}")
    peak = max(s[3] for s in samples)
    totals = re.findall(r"audio_frames=(\d+) peak_voices=(\d+) max_lead_samples=(\d+) peak_image=(\d+) "
                        r"ready=(\d+) in_flight=(\d+) peak_heap=(\d+) drift_ns=(\d+)", output)
    if len(totals) != 1:
        raise ValueError("expected a single media summary")
    frames, voices, lead, image, ready, flight, memory, drift = map(int, totals[0])
    if (frames != 600*48000 or voices != 3 or lead != max(s[5] for s in samples)
            or not 0 < image <= 115200 or max(ready, flight) > 1
            or memory != max(s[4] for s in samples) or drift != peak):
        raise ValueError("media summary differs from samples or exceeds budget")
    metadata = dict(frames=frames, voices=voices, lead=lead, image=image, ready=ready, in_flight=flight,
                    peak_heap=memory, max_drift_ns=peak, seek_ns=[s[2] for s in samples])
    points = " ".join(f"{68+i*32},{218-v*180/20833:.3f}" for i, _, _, v, _, _ in samples)
    chart = f"""<svg xmlns="http://www.w3.org/2000/svg" width="744" height="268" viewBox="0 0 744 268">
<title>Peak absolute audio/video drift per 30 second interval, 48 kHz</title>
<rect width="744" height="268" fill="#18222e"/>
<g font-family="sans-serif" font-size="14" fill="#eef5fc">
<text x="24" y="24">One sample · 20,833 ns</text>
<path d="M68 38H676" stroke="#ff965a" stroke-dasharray="6 4"/>
<path d="M68 38V218H676" fill="none" stroke="#9aaeca"/>
<text x="22" y="222">0 ns</text>
<text x="68" y="246">1</text><text x="662" y="246">20</text>
<text x="372" y="246" text-anchor="middle">Interval · alternating languages</text>
<text x="372" y="125" text-anchor="middle">Peak drift · {peak} ns</text>
<polyline points="{points}" fill="none" stroke="#63ecc7" stroke-width="3"/>
</g></svg>
"""
    artifact = log.parent / "drift.svg"
    if write:
        artifact.write_bytes(chart.encode())
    elif artifact.read_bytes() != chart.encode():
        raise ValueError("drift chart differs from recording")
    return metadata, [evidence(folder, artifact)]


def mixer_evidence(folder, directory):
    def positive(x):
        return type(x) is int and x > 0

    results, files = {}, []
    window = 512 * 1_000_000_000 // 48000
    for backend in ("direct", "remote"):
        path = directory / ("mix-" + backend + ".json")
        files.append(evidence(folder, path))
        report = load_json(path)
        expected = dict(Backend=backend, OS="linux", Arch="amd64", Rate=48000, Frames=512,
                        Voices=37, Warmup=120, Dropped=0, EventsLost=0, Allocs=0)
        if (not exact({k: report.get(k) for k in expected}, expected)
                or not str(report.get("Go")).startswith("go1.")
                or not all(positive(report.get(k)) for k in ("CPUs", "Threads", "BaselineHeap", "PreparedHeap"))
                or not isinstance(report.get("Runs"), list) or len(report["Runs"]) != 3):
            raise ValueError(f"{backend} mixer configuration, losses or allocations")
        trials = []
        for run in report["Runs"]:
            samples = run["Blocks"]
            if (not isinstance(samples, list) or len(samples) != 600 or not all(map(positive, samples))
                    or not exact(run.get("Underruns"), 0) or not exact(run.get("FramesRead"), 600*512)
                    or not positive(run.get("PeakHeap"))):
                raise ValueError(f"{backend} incomplete mixer run or underrun")
            ns = sorted(samples)
            if ns[593] >= window:
                raise ValueError(f"{backend} mixer p99 over budget")
            trials.append(dict(peak_heap_bytes=run["PeakHeap"], frames=run["FramesRead"], underruns=0,
                               p50_ns=ns[299], p95_ns=ns[569], p99_ns=ns[593], max_ns=ns[-1],
                               slack_ns=window-ns[593], over_window=sum(n >= window for n in ns),
                               mean_window_pct=round(100*sum(ns)/(600*window), 4)))
        results[backend] = {**report, "Runs": trials}
    return results, files


def skip_points():
    # Independent oracle for airlock.aesequence, including both endpoints.
    end = 8 * SECOND
    points = {anchor * SECOND // 2 + delta: -1
              for anchor in (0, 1, 2, 4, 5, 10, 11, 12, 14, 16)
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


def read_results(log):
    ends, output = {}, defaultdict(list)
    with log.open(encoding="utf-8") as stream:
        for event in map(json.loads, stream):
            pkg = event["Package"].removeprefix("go.akarpov.ru/aego/")
            name = event.get("Test")
            if not name and event["Action"] in ("pass", "fail", "skip"):
                if pkg in ends:
                    raise ValueError(f"repeated result for {pkg}")
                ends[pkg] = event["Action"]
            if name and event["Action"] == "output" and (pkg + "." + name).startswith((REPLAY_TEST + "/", CREW_TEST + "/")):
                output[pkg + "." + name].append(event["Output"])
    metrics = {}
    for name, parts in output.items():
        for line in "".join(parts).splitlines():
            tag = ": crew " if name.startswith(CREW_TEST + "/") else ": replay "
            if tag + "{" not in line:
                continue
            if name in metrics:
                raise ValueError("duplicate player metrics for " + name)
            metrics[name] = json.loads(line.split(tag, 1)[1])
    return ends, metrics


def replay_child(row):
    return next(test for test in row["tests"] if "/audio=" in test)


def check_replay(row, result, reference):
    name = key(row)
    for field, expected in row["checks"].items():
        if not exact(result[field], expected):
            raise ValueError(f"{name} wrong replay {field}")
    trace = result["Trace"]
    tape = TAPE.read_bytes()
    if (trace["Tape"] != base64.b64encode(tape).decode() or
            result["TapeHash"] != hashlib.sha256(tape).hexdigest()):
        raise ValueError(f"{name} input recording changed")
    actions = ["call", "reveal", "call", "first", "relayA", "relayB", "talk", "skip", "option0", "skip"]
    ticks = [6, 28, 54, 74, 90, 108, 126, 146, 166, 336, 400]
    commands, marks = trace["Commands"], trace["Marks"]
    if ([c["Action"] for c in commands] != actions or
            not exact([c["Tick"] for c in commands], [n + 2 for n in ticks[:-1]]) or
            not exact([c["Order"] for c in commands], list(range(1, len(actions)+1))) or
            not all(description(c["Key"]) for c in commands) or
            not exact([m["Tick"] for m in marks], ticks) or
            any(not re.fullmatch("[0-9a-f]{64}", m["State"]) for m in marks) or
            len({m["State"] for m in marks}) < 2 or
            (reference is not None and not exact(trace, reference))):
        raise ValueError(f"{name} diverging replay decisions or states")
    if (type(result["Blocks"]) is not int or result["Blocks"] <= 0 or
            type(result["Frames"]) is not int or result["Frames"] < 400 * result["FPS"] // 60 or
            type(result["Peak"]) not in (float, int) or not 0 <= result["Peak"] <= 1 or
            (result["Peak"] > 0) != result["Audio"]):
        raise ValueError(f"{name} invalid replay cadence or audio output")
    check_renderer(row, result)
    return trace


def check_renderer(row, result):
    name = key(row)
    if row["tests"]:
        if result["Renderer"] != "null":
            raise ValueError(f"{name} expected headless playback")
    else:
        if row["platform"] in BROWSERS:
            if (result["browser"] != row["platform"] or result["renderer"] != row["renderer"]
                    or (result["OS"], result["Arch"]) != ("js", "wasm")):
                raise ValueError(f"{name} browser mismatch")
        elif result["OS"] + "-" + result["Arch"] != row["platform"]:
            raise ValueError(f"{name} native platform mismatch")
        if (result["Renderer"] == "null" or not description(result["Renderer"]) or
                type(result["Instances"]) is not int or result["Instances"] <= 0 or
                (result["Renderer"] == "Canvas 2D") != (row["renderer"] == "canvas2d") or
                row["renderer"] != "canvas2d" and result["Draws"] <= 0):
            raise ValueError(f"{name} renderer mismatch")


def display_summary(row, result):
    check_renderer(row, result)
    if (result["Route"] != "display" or result["Language"] != "en" or result["State"] != "Completed"
            or result["Joined"] is not True or result["Handover"] is not True or result["Transitions"] != 1
            or result["RewardCount"] != 1 or not 2 < result["CartMotion"] < 4
            or not description(result["Caption"]) or result["VideoFrames"] < 2):
        raise ValueError("missing split playback, skip or return to player")
    for shot, (mode, seat, dpr, area) in zip(result["Displays"], DISPLAYS, strict=True):
        if (shot["Mode"] != mode or (shot["Width"], shot["Height"]) != (645*dpr, 387*dpr)
                or shot["Owner"] != seat or shot["DPR"] != dpr or shot["Stray"] != 0
                or not exact(shot["Output"], dict(zip("XYWH",area))) or shot["Sun"] < 20
                or not 0 <= shot["ColorError"] < 12):
            raise ValueError("unexpected output, leaked video or color mismatch")
    return dict(status="PASS", executed=True, renderer=row["renderer"], backend=result["Renderer"],
                environment="Software GPU, synthetic controller and touch events",
                browser_version=result["version"], versions=result["version"], container="Matroska",
                profile="MJPEG, yuvj420p", dimensions="320x180", time_base="24 fps",
                measurements="576 colors per layout, all pixels outside the output compared", layouts=result["Displays"],
                observed="Shared, lower and left monitor. Skip leads to exactly one reward and restores control.")


DISPLAYS = (("shared", -1, 1, (0,0,645,387)), ("horizontal", 1, 2, (0,387,1290,387)),
            ("vertical", 0, 2, (0,0,645,774)))


def display_files(row, directory):
    prefix = f"{row['platform']}-{row['renderer']}-en-display"
    return [directory / (prefix + ".json"), *(directory / f"{prefix}-{mode}.png" for mode, *_ in DISPLAYS)]


def display_evidence(row, revision, folder, files, command):
    manifest = folder / files[-1]["path"]
    source = player_inputs(revision, folder / "last-signal/web/release", "web")
    metrics = display_files(row, manifest.parent / "output")
    saved = load_json(manifest)
    if (not exact({**revision, "command":command, "inputs":source},
                  {k:v for k,v in saved.items() if k not in ("binary", "outputs")})
            or not re.fullmatch("[0-9a-f]{64}", saved["binary"]["sha256"])
            or not exact(files[:-1], [evidence(folder, path) for path in metrics])
            or not exact(files[:-1], saved["outputs"][key(row)])):
        raise ValueError("unexpected split player or captures")
    for path, (_, _, dpr, _) in zip(metrics[1:], DISPLAYS, strict=True):
        with path.open("rb") as f:
            head = f.read(24)
        if (head[:8] != b"\x89PNG\r\n\x1a\n" or int.from_bytes(head[16:20],"big") != 645*dpr
                or int.from_bytes(head[20:24],"big") != 387*dpr):
            raise ValueError("wrong display capture size")
    return display_summary(row, load_json(metrics[0]))


def check_crew(row, result):
    name = key(row)
    _, lang, route = row["variant"].split("-", 2)
    end = row["checks"]["gate_open"]
    reloads = route in ("single-load", "resume-after")
    state = {"reject": "Active", "single-load": "Active", "seal": "Sealed",
             "cancel-before": "Opening"}.get(route, "Completed")
    mask = {"reject": 0, "single-load": 1}.get(route, 3)
    facts = dict(Language=lang, Route=route, Joined=True, Handover=route != "reject",
                 DecisionCount=int(mask == 3), SkippedIntro=route in ("skip", "seal"), Saved=reloads, Restored=reloads,
                 State=state, RelayMask=mask, Coins=row["checks"]["coins"],
                 RewardCount=row["checks"]["reward_count"], GateOpen=end, Collision=not end,
                 Transitions=row["checks"]["transitions"], YardReads=2 if route == "retry" else 0)
    for field, expected in facts.items():
        if not exact(result.get(field), expected):
            raise ValueError(f"{name} wrong crew {field}")
    if type(result["Frames"]) is not int or result["Frames"] < 60:
        raise ValueError(f"{name} missing simulation")
    movement = result["CartMotion"]
    if type(movement) not in (int, float) or not (2 < movement < 4 if end else movement == 0):
        raise ValueError(f"{name} cart control not restored")
    music = result["Music"]
    if not isinstance(music, list) or not music or music[0] != "watch" or end and music[-1] != "calm":
        raise ValueError(f"{name} missing music")
    if route == "open":
        caption = load_json(ROOT / "examples/last-signal/assets/radio.aeloc")
        entry = next(x for x in caption["Entries"] if x["Name"] == "storm" and x["Domain"] == "radio")
        if (music != ["watch", "alarm", "calm"] or type(result["VideoFrames"]) is not int
                or result["VideoFrames"] < 2 or result["Caption"] != entry["Translations"][lang]["Forms"]["other"]):
            raise ValueError(f"{name} missing localized archive or score")
    check_renderer(row, result)


def crew_summary(row, result):
    return dict(status="PASS", executed=True, renderer=row["renderer"], emulated=True,
                environment=result["OS"] + "/" + result["Arch"], backend=result["Renderer"],
                browser_version=result.get("version"), observed="Two seats via emulated keyboard and controller",
                frames=result["Frames"], state=result["State"], relays=result["RelayMask"],
                music=result["Music"], cart_motion=result["CartMotion"], handover=result["Handover"],
                video_frames=result["VideoFrames"], caption=result["Caption"], **row["checks"])


def replay_summary(row, result):
    return dict(status="PASS", executed=True, renderer=row["renderer"],
                environment=result["OS"] + "/" + result["Arch"], backend=result["Renderer"],
                browser_version=result.get("version"), observed="Nine commands and ten fixed checkpoints",
                frames=result["Frames"], blocks=result["Blocks"], peak=result["Peak"],
                tape_hash=result["TapeHash"], **row["checks"])


def lesson_files(row):
    locale, lesson = row["variant"].split("-", 1)
    prefix = Path(row["platform"]) / locale
    names = ["original.zip", lesson+".zip", lesson+".aescene", lesson+".png"]
    if lesson == "record":
        names.extend(("hud.mkv", "clean.mkv", "still.png"))
    return [prefix / (lesson+".json"), *(prefix / name for name in names)]


def check_lesson(row, report, revision, build, hashes):
    locale, lesson = row["variant"].split("-", 1)
    other = "ru" if locale == "en" else "en"
    if (report["locale"] != locale or report["id"] != lesson or report["browser"] != row["platform"]
            or not description(report["version"]) or not re.fullmatch("[a-f0-9]{7,40}", build["commit"])
            or not revision["source_sha"].startswith(build["commit"]) or report["commit"] != build["commit"]
            or report["build"] != build["buildID"] or not re.fullmatch("[a-f0-9]{64}", report["build"])
            or report["wasm"] != hashes["story.wasm"] or report["runner"] != digest(ROOT / "tools/websmoke/story.mjs")
            or report["viewport"] != (dict(width=390, height=844) if locale == "ru" else dict(width=1440, height=1000))):
        raise ValueError(f"{key(row)} wrong lesson browser or build")
    files = {path.name: hashes[path.as_posix()] for path in lesson_files(row)[1:]}
    if (report["hashes"] != files or files[lesson+".zip"] == files["original.zip"]
            or lesson == "record" and files["hud.mkv"] == files["clean.mkv"]):
        raise ValueError(f"{key(row)} wrong lesson downloads")
    if (not description(report["baseline"]) or report["baseline"] != report["reset"]
            or report["baseline"] == report["edited"] or report["initialCanvas"] == report["editedCanvas"]
            or any(not re.fullmatch("[a-f0-9]{64}", report[k]) for k in ("initialCanvas", "editedCanvas"))):
        raise ValueError(f"{key(row)} missing edit or reset")
    expected = {"dialogue": [other+"  ·", "opening → open"], "line": ["studio", "neutral"],
                "sequence": ["reward → Skip", "1 → 1", "12"], "mix": ["FX -", "Снаружи" if locale == "ru" else "Outside"],
                "music": ["alarm", "Граница" if locale == "ru" else "Boundary"],
                "video": [other+"  ·", "PTS 1.542"], "record": [locale+"  ·", "PTS 1.250"]}
    if not all(word in report["edited"] for word in expected[lesson]):
        raise ValueError(f"{key(row)} wrong lesson effect")
    return dict(browser_version=report["version"], build=report["build"], observed=report["edited"],
                viewport=report["viewport"], reset=report["reset"], wasm=report["wasm"])


def lesson_evidence(rows, folder, directory, revision):
    build = load_json(directory / "docs-build.json")
    common = [Path("docs-build.json"), Path("story.wasm")]
    hashes, files, checked = {}, {}, {}
    for row in rows:
        if row["renderer"] != "wasm-canvas":
            continue
        paths = common + lesson_files(row)
        for path in paths:
            if path not in files:
                files[path] = evidence(folder, directory / path)
                hashes[path.as_posix()] = files[path]["sha256"]
        report = load_json(directory / paths[2])
        checked[key(row)] = (check_lesson(row, report, revision, build, hashes), [files[p] for p in paths])
    if len({h for path, h in hashes.items() if path.endswith("/original.zip")}) != 1:
        raise ValueError("different original projects across lessons")
    return checked


def movie_summary(row, result, decoded, sha, *, portable=False):
    if not portable:
        check_renderer(row, result)
    runtime = dict(Frames=300, Uploads=0 if portable else 12, Seeks=12, Samples=480000, DurationNS=10**10,
                   LastPTS=9966666667, Pulses=[48000, 240000, 432000], SHA256=sha)
    independent = dict(sha256=sha, frames=300, stereo_frames=480000, pulses=runtime["Pulses"],
                       first_pts=0, last_pts=runtime["LastPTS"], last_audio_pts=9966666666,
                       drift_ns=1, max_pts_error_ns="2/3", padding=0, time_base="1/1000000000",
                       video="mjpeg", audio="pcm_s16le", pixel_format="yuvj420p", width=160, height=90,
                       sample_rate=48000, channels=2)
    for data, expected in ((result, runtime), (decoded, independent)):
        for field, value in expected.items():
            if not exact(data.get(field), value):
                raise ValueError(f"{key(row)} clock mismatch at {field}")
    if not result["Go"].startswith("go1.") or not all(decoded[t].startswith(t + " version ") for t in ("ffmpeg", "ffprobe")):
        raise ValueError("missing recorder or decoder version")
    return dict(executed=True, status="PASS", renderer=row["renderer"], backend=result["Renderer"],
                environment=result["OS"] + "/" + result["Arch"], browser_version=result.get("version"),
                observed=("Twelve indexed CPU reads from the reopened recording, frame markers and PCM pulses verified."
                          if portable else "Counter, moving bar, orientation, flash and stereo pulses verified. Twelve indexed texture reads."),
                versions=" / ".join((result["Go"], decoded["ffmpeg"], decoded["ffprobe"])), container="Matroska",
                profile="MJPEG yuvj420p, PCM16 stereo 48 kHz", dimensions="160x90", time_base=decoded["time_base"],
                measurements="300 frames, 480000 pairs, zero priming and padding, 1 ns max packet drift",
                decoded=decoded, playback=result)


def is_platform(row):
    return (row["renderer"] == "native" and row["platform"] in TARGETS
            and (row["variant"] == "native-execution" or row["platform"] != TARGETS[0]))


def platform_evidence(row, revision, folder, directory):
    data = story_platform.validate(revision, directory, row["platform"])
    report = load_json(directory / "verified.json")
    sha = data["Recording"]["SHA256"]
    if report["decoder"] != digest(ROOT / "tools/mediaprobe/verify_capture.py"):
        raise ValueError("wrong independent decoder")
    command = "tools/ci/github-cli-smoke.sh + tools/mediaprobe/verify_capture.py " + row["platform"]
    if report["command"] != command:
        raise ValueError("wrong native media command")
    actual = movie_summary(row, data["Recording"], report["decoded"], sha, portable=True)
    actual.update(locales=data["Locales"], launcher_exit=data["LauncherExit"], files=data["Files"])
    if row["variant"] != "movie-roundtrip":
        actual.update(observed="Standalone host launch and headless EN/RU gameplay, decoded archive pictures and PCM.",
                      profile="MJPEG, mono PCM16 48 kHz", dimensions="320x180",
                      measurements="Both archives have 72 pictures and 144000 PCM samples. Different takes and captions.")
    artifacts = [evidence(folder, directory / name) for name in (*story_platform.FILES, "verified.json")]
    return command, actual, artifacts


def collect_platform(rows, revision, folder, source):
    platform = load_json(source / "execution.json")["Target"]
    if platform not in TARGETS:
        raise ValueError("invalid target")
    recording = source / "clock.mkv"
    if not recording.exists():
        # CI retains the digest of the reopened native file. Decode only a byte-identical local copy.
        recording = folder / "linux-amd64" / "clock.mkv"
    story_platform.validate(revision, source, platform, recording)
    directory = folder / f"native-{platform}-{time.time_ns()}"
    directory.mkdir()
    for name in story_platform.FILES:
        shutil.copyfile(recording if name == "clock.mkv" else source / name, directory / name)
    decoder = ROOT / "tools/mediaprobe/verify_capture.py"
    decoded = json.loads(subprocess.check_output([sys.executable, "-B", decoder, directory / "clock.mkv"], timeout=120))
    command = "tools/ci/github-cli-smoke.sh + tools/mediaprobe/verify_capture.py " + platform
    save(directory / "verified.json", dict(command=command, decoder=digest(decoder), decoded=decoded))
    for row in rows:
        if row["platform"] != platform or not is_platform(row):
            continue
        cmd, actual, logs = platform_evidence(row, revision, folder, directory)
        proof = directory / (row["id"] + ".json")
        save(proof, dict(**revision, key=key(row), command_or_protocol=cmd, actual=actual, artifacts=logs))
        row.update(status="PASS", command_or_protocol=cmd, actual=actual, evidence=[evidence(folder, proof), *logs])


def movie_evidence(row, revision, folder, logs, cmd):
    if len(logs) != 4:
        raise ValueError("missing recording, decoder output or player")
    metrics, recording, independent, manifest = [folder / item["path"] for item in logs]
    run = load_json(manifest)
    if (run["command"] != cmd or not exact(run["revision"], revision)
            or not exact(run["outputs"].get(metrics.stem), logs[:3])
            or run["decoder"] != digest(ROOT / "tools/mediaprobe/verify_capture.py")):
        raise ValueError("mixed recording runs")
    return movie_summary(row, load_json(metrics), load_json(independent), digest(recording))


def finish_movies(rows, folder, directory, revision, command, binary, source):
    outputs = {}
    manifest = directory / "player.json"
    decoder = ROOT / "tools/mediaprobe/verify_capture.py"
    commands = [command]

    def tag_for(row):
        return f"{row['platform']}-{row['renderer']}-en-clock" if row["platform"] in BROWSERS else "host"

    for row in rows:
        tag = tag_for(row)
        if tag in outputs:
            continue
        metrics, recording, independent = [directory / "output" / (tag + ext) for ext in (".json", ".mkv", ".ffmpeg.json")]
        check = [sys.executable, "-B", str(decoder), str(recording)]
        commands.append(shlex.join(check))
        with independent.open("xb") as out:
            subprocess.run(check, stdout=out, check=True, timeout=90)
        outputs[tag] = [evidence(folder, file) for file in (metrics, recording, independent)]
    command = " && ".join(commands)
    save(manifest, dict(revision=revision, command=command, binary=binary, inputs=source, outputs=outputs,
                        decoder=digest(decoder)))
    for row in rows:
        tag = tag_for(row)
        artifacts = [*outputs[tag], evidence(folder, manifest)]
        actual = movie_evidence(row, revision, folder, artifacts, command)
        proof = directory / f"{row['id']}-{tag}.json"
        save(proof, dict(**revision, key=key(row), command_or_protocol=command, actual=actual, artifacts=artifacts))
        row.update(status="PASS", command_or_protocol=command, actual=actual,
                   evidence=[evidence(folder, proof), *artifacts])


def page_summary(row, result):
    check_renderer(row, result)
    worker = row["variant"] == "worker-failure"
    status = 206 if worker else int(row["variant"].split("-")[1])
    frames = [600, 600, 2399, 0, 1200, 1800, 2000, 600, 600]
    expected = dict(status=status, Cancelled=status == 206, Frames=2400, DurationNS=600_000_000_000,
                    Seeks=frames, Audio=[2000 + n for n in frames])
    if any(not exact(result.get(k), v) for k, v in expected.items()):
        raise ValueError("incorrect seek, audio or cancellation")
    size, requests = result["archive"], result["requests"]
    if (not (4 << 20) < result["Bytes"] <= (256 << 20) or not 0 < size <= 2**32
            or not result["Go"].startswith("go1.") or not requests):
        raise ValueError("invalid movie or archive")
    for r in requests:
        if r["status"] != status or not (0 <= r["at"] < r["at"] + r["length"] <= size):
            raise ValueError("invalid archive request")
    if status == 200:
        if ([r["phase"] for r in requests] != ["disconnect", "boot"]
                or any(r["at"] or r["length"] != size for r in requests)):
            raise ValueError("repeated full download or missing broken transfer")
        observed = "Rejected truncated startup and retried. All nine seeks used the retained archive."
    else:
        recovery = [r for r in requests if r["phase"].startswith("worker-")]
        failed = [r for r in recovery if r["phase"] == "worker-broken"]
        retried = [r for r in recovery if r["phase"] == "worker-retry"]
        if (not exact(result.get("Fallback"), 26) or not exact(result.get("Recovered"), 887)
                or not description(result.get("WorkerFailure"))
                or len(failed) != 1 or not retried or recovery.index(failed[0]) >= recovery.index(retried[0])
                or (failed[0]["at"], failed[0]["length"]) != (retried[0]["at"], retried[0]["length"])):
            raise ValueError("movie worker did not recover the broken range after showing the poster")
        pages = [r for r in requests if r["phase"] != "boot" and r not in recovery]
        if (not any(r["phase"] == "boot" for r in requests)
                or [r["phase"] for r in pages] != ["cancel", "broken", "seek-0", "seek-2", "seek-3",
                                                   "seek-4", "seek-5", "seek-6", "seek-7"]
                or pages[0].get("aborted") is not True or any(r["length"] >= size for r in requests)
                or len({(pages[i]["at"], pages[i]["length"]) for i in (0, 1, 2, -1)}) != 1
                or len({r["at"] for r in pages[2:8]}) != 6
                or sum(r["length"] for r in pages) >= size):
            raise ValueError("missing cancellation, transfer failure, page reuse or eviction")
        observed = "Closed the first transfer, lost the second and recovered. Six distinct pages, two warm seeks and one refetch."
    if worker:
        observed = "Decode failed during seek. Read poster 26 from the device, reopened and read frame 887."
    return dict(executed=True, status="PASS", renderer=row["renderer"], backend=result["Renderer"],
                environment="js/wasm", browser_version=result["version"], versions=result["Go"],
                observed=observed, container="Matroska", profile="MJPEG, PCM16 mono 8 kHz",
                dimensions="160x90", time_base="1/1000000000", playback=result,
                measurements=f"HTTP {status}, {len(requests)} requests, {size} archive bytes, 2400 frames, 600 s")


def page_evidence(row, revision, folder, logs, cmd):
    if len(logs) != 2:
        raise ValueError("missing page requests or player")
    metrics, manifest = [folder / item["path"] for item in logs]
    run = load_json(manifest)
    if (run["command"] != cmd or not exact(run["revision"], revision)
            or not exact(run["outputs"].get(metrics.stem), logs[0])
            or run["runner"] != digest(ROOT / "tools/websmoke/story-pages.mjs")
            or run["generator"] != digest(ROOT / "tools/mediaprobe/long/main.go")):
        raise ValueError("mixed archive tests")
    return page_summary(row, load_json(metrics))


def run_pages(rows, revision, folder, cli):
    """Use a fresh export with a long replacement take. Keep the example unmodified."""
    import tempfile
    directory = folder / f"pages-{time.time_ns()}"
    output = directory / "output"
    output.mkdir(parents=True)
    runner = ROOT / "tools/websmoke/story-pages.mjs"
    generator = ROOT / "tools/mediaprobe/long/main.go"
    selected = [r for r in rows if r["id"] == "S15-H08" and r["platform"] in BROWSERS]
    worker_rows = [r for r in rows if r["variant"] == "worker-failure"]
    commands = []

    def execute(*args, **env):
        commands.append(shlex.join([f"{name}={value}" for name, value in env.items()] + list(map(str, args))))
        subprocess.run(args, cwd=ROOT, check=True, env={**os.environ, **env})

    with tempfile.TemporaryDirectory(dir=directory) as tmp:
        project = Path(tmp) / "last-signal"
        package, wasm = Path(tmp) / "release", Path(tmp) / "probe.wasm"
        shutil.copytree(ROOT / "examples/last-signal", project, ignore=shutil.ignore_patterns(".aego"))
        movie = Path(tmp) / "long.mkv"
        execute("go", "run", "./tools/mediaprobe/long", movie)
        movie = movie.replace(project / "assets/archive.en.mkv")
        execute(cli.resolve(), "export", project, "--target", "web", "--engine", ROOT, "--release", "--out", package)
        source = exported_files(package, "web")
        execute("go", "build", "-tags=aego_runtime", "-ldflags=-s -w", "-trimpath", "-o", wasm,
                "./tools/storyreplay", GOOS="js", GOARCH="wasm")
        execute("node", runner, package, wasm, output)
        if not exact(exported_files(package, "web"), source) or identity() != revision:
            raise ValueError("changed archive test inputs")
        command = " && ".join(commands)
        manifest = directory / "player.json"
        outputs = {p.stem: evidence(folder, p) for p in output.glob("*.json")}
        if len(outputs) != len(selected):
            raise ValueError("incomplete browser archive run")
        save(manifest, dict(revision=revision, runner=digest(runner), generator=digest(generator),
                            binary=digest(wasm), movie=digest(movie), inputs=source,
                            command=command, outputs=outputs))
    for row in selected + worker_rows:
        variant = "http-206-seek-disconnect" if row in worker_rows else row["variant"]
        tag = "-".join([row["platform"], row["renderer"], variant])
        artifacts = [outputs[tag], evidence(folder, manifest)]
        actual = page_evidence(row, revision, folder, artifacts, command)
        proof = directory / (row["id"] + "-" + tag + ".json")
        save(proof, dict(**revision, key=key(row), command_or_protocol=command, actual=actual, artifacts=artifacts))
        row.update(status="PASS", command_or_protocol=command, actual=actual,
                   evidence=[evidence(folder, proof), *artifacts])


def validate(rows, revision, folder):
    rows = list(rows)
    planned = plan(revision)
    files, go, seen = {}, {}, set()
    replay_logs, reference, lessons = {}, None, {}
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
                ends, replay_logs[log] = read_results(log)
                go[first] = manifest, results, ends
            manifest, results, ends = go[first]
            log_path = folder / manifest["log"]["path"]
            extra = []
            if row["renderer"] == "wasm-canvas":
                if first not in lessons:
                    lessons[first] = lesson_evidence(planned.values(), folder, first.parent / "lessons", revision)
                observation, extra = lessons[first][name]
                if not exact(actual.get("lesson"), observation):
                    raise ValueError(f"{name} lesson metrics differ")
            if MIX_TEST in row["tests"]:
                observation, extra = mixer_evidence(folder, first.parent)
                if not exact(actual.get("mixer"), observation):
                    raise ValueError(f"{name} mixer metrics differ")
            if MEDIA_TEST in row["tests"]:
                observation, extra = media_evidence(folder, log_path)
                if not exact(actual.get("media"), observation):
                    raise ValueError(f"{name} media metrics differ")
            if run_mode(row) == "race" and "-race" not in shlex.split(cmd):
                raise ValueError(f"{name} missing race instrumentation")
            if (cmd != manifest["command"] or run_mode(row) != manifest["mode"]
                    or logs[1:] != [manifest["log"]] + manifest["samples"] + extra):
                raise ValueError(f"{name} mixed executions")
            tests = row["tests"]
            if (not exact(actual.get("tests"), tests)
                    or any(results.get(t) != "PASS" or ends.get(t.split(".Test")[0]) != "pass" for t in tests)):
                raise ValueError(f"{name} incomplete Go run")
            if SKIP_TEST in tests:
                if not manifest["samples"] or Path(manifest["samples"][0]["path"]).name != "skip.json":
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
            if row["variant"] == "split-dpr":
                if not exact(actual, display_evidence(row, revision, folder, logs[1:], cmd)):
                    raise ValueError(f"{name} monitor measurements differ")
            if row["variant"] == "tutorial":
                archive = story_tutorial.download(rows, folder)
                verified = story_tutorial.verify(row, archive, revision, folder, logs[1:], cmd, load_json, exported_files)
                if not exact(actual, verified):
                    raise ValueError(f"{name} tutorial results differ")
            if story_host.selected(row):
                profile = story_web.profile_for(row)
                source = player_inputs(revision, story_web.game_root(folder, profile, "host"), "host", profile)
                if not exact(actual, story_host.verify(row, revision, folder, source, logs[1:], cmd, load_json)):
                    raise ValueError(f"{name} desktop measurements differ")
            if story_web.selected(row):
                profile = story_web.profile_for(row)
                game = story_web.game_root(folder, profile)
                source = player_inputs(revision, game, "web", profile)
                verified = story_web.verify(row, revision, folder, source, logs[1:], cmd, load_json)
                if not exact(actual, verified):
                    raise ValueError(f"{name} browser measurements differ")
            if row["variant"] == "bus-and-hud":
                source = player_inputs(revision, folder / "last-signal/web/release", "web")
                if not exact(actual, story_capture.verify_films(row, revision, source, folder, logs[1:], cmd, load_json)):
                    raise ValueError(f"{name} film measurements differ")
            if row["variant"] == "resize-pause-resume":
                source = player_inputs(revision, folder / "last-signal/web/release", "web")
                if not exact(actual, story_capture.verify_tabs(row, revision, source, folder, logs[1:], cmd, load_json)):
                    raise ValueError(f"{name} tab measurements differ")
            if row["variant"] == "off-live-offline":
                source = player_inputs(revision, folder / "last-signal/host/release", "host")
                data = load_json(folder / logs[1]["path"])
                if not exact(actual, story_capture.validate_capture(data, revision, source, cmd, logs[2:])):
                    raise ValueError(f"{name} performance summary differs")
            if row["id"] in ("S15-H08","S15-H09") and row["platform"] in BROWSERS:
                if not exact(actual, page_evidence(row, revision, folder, logs[1:], cmd)):
                    raise ValueError(f"{name} archive measurements differ")
            if is_platform(row):
                command, expected, artifacts = platform_evidence(row, revision, folder, first.parent)
                if command != cmd or not exact(expected, actual) or logs[1:] != artifacts:
                    raise ValueError(f"{name} native execution differs")
            elif row["variant"] in ("movie-roundtrip", "ten-second-impulse"):
                verified = movie_evidence(row, revision, folder, logs[1:], cmd)
                if not exact(actual, verified):
                    raise ValueError(f"{name} recording summary differs")
        if row["id"] == "S15-E10" and row["checks"]:
            if row["tests"]:
                if not manifest["samples"] or not manifest["samples"][-1]["path"].endswith("airlock.json"):
                    raise ValueError(f"{name} missing replay capture")
                sample = folder / manifest["samples"][-1]["path"]
                observations = replay_logs[log_path]
                result = observations.get(replay_child(row))
                if not result:
                    raise ValueError(f"{name} missing replay subtest output")
                trace = load_json(sample)
                if result["Trace"]["Tape"] is not None:
                    raise ValueError("unexpected inline tape")
                result = {**result, "Trace": {**result["Trace"], "Tape": trace["Tape"]}}
                if not exact(trace, result["Trace"]):
                    raise ValueError(f"{name} state differs from capture")
            else:
                result = load_json(folder / logs[1]["path"])
                if not exact(replay_summary(row, result), actual):
                    raise ValueError(f"{name} inconsistent replay summary")
            reference = check_replay(row, result, reference)
        if row["id"] == "S15-J02" and row["checks"]:
            if row["tests"]:
                result = replay_logs[log_path].get(next(t for t in row["tests"] if t.startswith(CREW_TEST + "/")))
                if not result:
                    raise ValueError(f"{name} missing crew subtest output")
            else:
                result = load_json(folder / logs[1]["path"])
                if not exact(crew_summary(row, result), actual):
                    raise ValueError(f"{name} inconsistent crew summary")
            check_crew(row, result)
    if missing := set(planned) - seen:
        raise ValueError("missing " + ", ".join(sorted(missing)))


def save(path, obj):
    path.write_text(json.dumps(obj, ensure_ascii=False, indent=1, allow_nan=False) + "\n", encoding="utf-8")


def run_go(rows, revision, folder, mode):
    selected = [r for r in rows if run_mode(r) == mode]
    tests = sorted({t for row in selected for t in row["tests"]})
    packages, names = zip(*(t.split(".Test", 1) for t in tests))
    cwd = ROOT if mode != "docs" else ROOT / "tools/gendocs"
    paths = sorted({"./" + (ROOT / pkg).relative_to(cwd).as_posix() for pkg in packages})
    cmd = ["go", "test", "-count=1", "-json", "-p=1", "-timeout=45m"]
    if mode == "race":
        cmd.append("-race")
    if TAGS[mode]:
        cmd.append("-tags=" + TAGS[mode])
    attempt = folder / f"{mode}-{time.time_ns()}"
    env = os.environ.copy()
    if mode == "wasm":
        goroot = subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()
        # Bound the guest environment without changing the host Go toolchain or caches.
        runner = ["env", "-i", "PATH=" + os.environ["PATH"], "GOMAXPROCS=1"]
        if SKIP_TEST in tests:
            runner.append("AEGO_SEQUENCE_REPORT=" + str((attempt / "skip.json").resolve()))
        runner.append(str(Path(goroot) / "lib/wasm/go_js_wasm_exec"))
        cmd.append("-exec=" + shlex.join(runner))
        env.update(GOOS="js", GOARCH="wasm", GOMAXPROCS="1")
    cmd.extend(["-run", "^Test(" + "|".join(sorted({name.split("/")[0] for name in names})) + ")$", *paths])
    attempt.mkdir()
    if MIX_TEST in tests:
        env.update(AEGO_MIXER_MEASURE="1", AEGO_MIXER_REPORT=str(attempt.resolve()))
    samples = attempt / "skip.json"
    if SKIP_TEST in tests:
        env["AEGO_SEQUENCE_REPORT"] = str(samples.resolve())
    tape = attempt / "airlock.json"
    if REPLAY_TEST in tests:
        env["AEGO_STORY_TAPE"] = str(tape.resolve())
    lessons = {}
    if mode == "downloads":
        source = Path(env["AEGO_STORY_DOWNLOADS"]).resolve()
        directory = attempt / "lessons"
        files = {Path("docs-build.json"), Path("story.wasm")}
        for row in selected:
            if row["renderer"] == "wasm-canvas":
                files.update(lesson_files(row))
        for path in sorted(files):
            (directory / path).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source / path, directory / path)
        lessons = lesson_evidence(selected, folder, directory, revision)
        env["AEGO_STORY_DOWNLOADS"] = str(directory.resolve())
    log = attempt / "events.jsonl"
    start = time.monotonic()
    with log.open("wb") as out, (attempt / "stderr.txt").open("wb") as err:
        result = subprocess.run(cmd, cwd=cwd, stdout=out, stderr=err, env=env)
    command = shlex.join(cmd)
    if MIX_TEST in tests:
        command = "AEGO_MIXER_MEASURE=1 AEGO_MIXER_REPORT=" + shlex.quote(env["AEGO_MIXER_REPORT"]) + " " + command
    if mode == "downloads":
        command = "AEGO_STORY_DOWNLOADS=" + shlex.quote(env["AEGO_STORY_DOWNLOADS"]) + " " + command
    record = dict(revision=revision, mode=mode, exit=result.returncode,
                  command=command, cwd=cwd.relative_to(ROOT).as_posix(),
                  seconds=round(time.monotonic() - start, 3), log=evidence(folder, log),
                  samples=[evidence(folder, p) for p in (samples, tape) if p.is_file()])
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
        extra = []
        if MIX_TEST in row["tests"] and status == "PASS":
            try:
                actual["mixer"], extra = mixer_evidence(folder, attempt)
            except (ValueError, OSError, KeyError, TypeError) as err:
                status = "FAIL"
                actual.update(status=status, reason=f"mixer evidence: {err}")
        if MEDIA_TEST in row["tests"] and status == "PASS":
            try:
                actual["media"], extra = media_evidence(folder, log, write=True)
            except (ValueError, OSError, KeyError, TypeError) as err:
                status = "FAIL"
                actual.update(status=status, reason=f"media evidence: {err}")
        if key(row) in lessons:
            actual["lesson"], extra = lessons[key(row)]
        row.update(command_or_protocol=record["command"], actual=actual, evidence=proof+extra, status=status)
    print(attempt, record["seconds"], "s")
    return int(bool(result.returncode) or any(row["status"] != "PASS" for row in selected))


def exported_files(root, target, profile="release", module="signal"):
    """Check every file used to boot the standalone game or the recording probe."""
    declaration = (root / "export.aetext").read_text(encoding="utf-8").splitlines()
    platform = "web" if target == "web" else "linux/amd64"
    binary = "game.wasm" if target == "web" else "last-signal" if module == "signal" else module
    for line in [f'module="{module}"', f'profile="{profile}"', f'target="{platform}"', f'binary="{binary}"']:
        if declaration.count("  " + line) != 1:
            raise ValueError(f"expected a {module} export for {platform} {profile} with {line}")
    required = {"export.aetext", "data/manifest.aetext", binary}
    if target == "web":
        required.update(("data/files.json", "wasm_exec.js", "game.wasm.gz"))
    found = []
    for path in sorted(root.rglob("*")):
        if path.is_symlink():
            raise ValueError("linked file in player export")
        if path.is_file():
            found.append(evidence(root, path))
    paths = {item["path"] for item in found}
    payload = ".aepak" if profile == "release" else ".scene"
    if required.difference(paths) or not any(
            path.startswith("data/") and path.endswith(payload) for path in paths):
        raise ValueError("incomplete player export")
    return found


def player_inputs(revision, root, target, profile="release"):
    source = load_json(root.parent / "source.json")
    if (not exact(source["revision"], revision) or source["target"] != target
            or not exact(source["files"], exported_files(root, target, profile))):
        raise ValueError("player export changed or belongs to another build")
    return source


def run_replay(rows, revision, folder, target, export, mode):
    """Use the reference captured in this report and a clean, freshly prepared player."""
    recorded = next((row for row in replay_rows(rows)
                     if row["status"] == "PASS" and run_mode(row) == "headless"), None)
    crew = mode == "crew"
    movie = mode == "movie"
    display = mode == "display"
    if mode == "replay" and not recorded:
        raise ValueError("record the headless route first")
    ref = folder / recorded["evidence"][-1]["path"] if mode == 'replay' else None
    directory = folder / f"{mode}-{target}-{time.time_ns()}"
    directory.mkdir()
    root = export.resolve()
    source = player_inputs(revision, root, target)
    selected = [r for r in (crew_rows(rows) if crew else replay_rows(rows)) if not r["tests"] and
                (r["platform"] in BROWSERS) == (target == "web")]
    if movie:
        platforms = BROWSERS if target == "web" else TARGETS[:1]
        selected = [r for r in rows if r["variant"] in ("movie-roundtrip", "ten-second-impulse")
                    and r["platform"] in platforms]
    if display:
        selected = [r for r in rows if r["variant"] == "split-dpr"]
    report = directory / "output"
    report.mkdir()
    build = directory / ("story.wasm" if target == "web" else "story")
    cmd = ["go", "build", "-trimpath", "-tags=aego_runtime", "-ldflags=-s -w", "-o", str(build), "./tools/storyreplay"]
    env = os.environ.copy()
    if target == "web":
        env.update(GOOS="js", GOARCH="wasm")
    try:
        subprocess.run(cmd, cwd=ROOT, check=True, env=env)
        if target == "web":
            run = ["node", "tools/websmoke/story-replay.mjs", str(root), str(build), "--"+mode if mode != "replay" else str(ref), str(report)]
            subprocess.run(run, cwd=ROOT, check=True)
        elif movie:
            run = [str(build), "-data", str(root / "data"), "-movie", str(report / "host.mkv")]
            with (report / "host.json").open("xb") as native:
                subprocess.run(run, cwd=directory, stdout=native, check=True, timeout=90)
        else:
            run = [str(build), "-data", str(root / "data")] + (["-crew"] if crew else ["-trace", str(ref)])
            with (directory / "native.jsonl").open("w", encoding="utf-8") as native:
                subprocess.run(run, cwd=ROOT, check=True, stdout=native)
            for line in (directory / "native.jsonl").read_text(encoding="utf-8").splitlines():
                sample = json.loads(line)
                if crew:
                    suffix = sample["Route"]
                else:
                    audio = "audio" if sample["Audio"] else "silent"
                    suffix = f"{sample['FPS']}-{audio}"
                variant = f"{'coop' if crew else 'replay'}-{sample['Language']}-{suffix}"
                if variant not in {r["variant"] for r in selected}:
                    raise ValueError("unexpected native route")
                path = report / f"linux-amd64-gl33-{sample['Language']}-{suffix}.json"
                if path.exists():
                    raise ValueError("repeated native replay")
                save(path, sample)
        binary = evidence(directory, build)
    finally:
        build.unlink(missing_ok=True)
    if len(list(report.glob("*.json"))) != (1 if movie and target == 'host' else len(selected)):
        raise ValueError("incomplete playback matrix")
    command = shlex.join(cmd) + " && " + shlex.join(run)
    manifest = directory / "player.json"
    if not exact(player_inputs(revision, root, target), source):
        raise ValueError("export changed during the run")
    if movie:
        finish_movies(selected, folder, directory, revision, command, binary, source)
        return
    if display:
        outputs = {key(row):[evidence(folder, p) for p in display_files(row,report)] for row in selected}
        save(manifest, dict(**revision,command=command, binary=binary, inputs=source, outputs=outputs))
        for row in selected:
            files = [*outputs[key(row)],evidence(folder,manifest)]
            actual = display_evidence(row, revision, folder, files, command)
            proof = directory / (key(row).replace("/", "-") + ".json")
            save(proof, dict(**revision, key=key(row), command_or_protocol=command, actual=actual, artifacts=files))
            row.update(status="PASS", command_or_protocol=command, actual=actual,
                       evidence=[evidence(folder, proof), *files])
        return
    save(manifest, dict(**revision, command=command, binary=binary, inputs=source))
    for row in selected:
        sample_id = "-".join([row["platform"], row["renderer"], row["variant"].split("-", 1)[1]])
        metrics = report / (sample_id + ".json")
        observation = load_json(metrics)
        if crew:
            check_crew(row, observation)
            actual = crew_summary(row, observation)
        else:
            check_replay(row, observation, load_json(ref))
            actual = replay_summary(row, observation)
        proof = directory / (sample_id + ".json")
        artifacts = [evidence(folder, item) for item in (metrics, ref, manifest) if item is not None]
        save(proof, dict(**revision, key=key(row), command_or_protocol=command, actual=actual, artifacts=artifacts))
        row.update(status="PASS", command_or_protocol=command, actual=actual,
                   evidence=[evidence(folder, proof), *artifacts])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["plan", "go", "platform", "record", "verify", "replay", "crew", "movie", "pages", "export", "performance", "tabs", "films", "recovery", "display", "desktop", "tutorial"])
    parser.add_argument("--dir", type=Path)
    parser.add_argument("--mode", choices=sorted(TAGS))
    parser.add_argument("--proof", type=Path, action="append")
    parser.add_argument("--partial", action="store_true")
    parser.add_argument("--target", choices=("host", "web"))
    parser.add_argument("--profile", choices=("development", "release"), default="release")
    parser.add_argument("--cli", type=Path, default=ROOT / ".cache/bin/aego")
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
    if args.profile != "release" and args.action not in ("export", "recovery", "desktop"):
        parser.error("--profile development is for export, desktop and recovery")
    if args.action in ("export", "replay", "crew", "movie"):
        if not args.target:
            parser.error("choose --target host or web")
        parent = folder / "last-signal" / args.target
        if args.profile != "release":
            parent = parent.with_name(args.target+"-dev")
        root = parent / args.profile
        if args.action == "export":
            if parent.exists():
                parser.error(f"export directory already exists: {parent}")
            parent.mkdir(parents=True)
            subprocess.run([str(args.cli.resolve()), "export", "examples/last-signal", "--target", args.target,
                            "--engine", str(ROOT), "--"+args.profile, "--out", str(root)], cwd=ROOT, check=True)
            if identity() != revision:
                parser.error("checkout changed during export")
            save(parent / "source.json", dict(revision=revision, target=args.target,
                                               files=exported_files(root, args.target, args.profile)))
        else:
            run_replay(rows, revision, folder, args.target, root, args.action)
    if args.action == "display":
        run_replay(rows, revision, folder, "web", folder / "last-signal/web/release", "display")
    if args.action == "tutorial":
        story_tutorial.run(rows, revision, folder, args.cli, save, load_json, exported_files)
    if args.action == "desktop":
        root = story_web.game_root(folder, args.profile, "host")
        source = player_inputs(revision, root, "host", args.profile)
        story_host.run(rows, revision, folder, root, source, args.profile, save, load_json)
    if args.action == "recovery":
        root = story_web.game_root(folder, args.profile)
        source = player_inputs(revision, root, "web", args.profile)
        story_web.run(rows, revision, folder, root, source, args.profile, save, load_json)
    if args.action in ("tabs", "films"):
        root = folder / "last-signal/web/release"
        run = story_capture.run_tabs if args.action == "tabs" else story_capture.run_films
        run(rows, revision, folder, root, player_inputs(revision, root, "web"), save, load_json)
    if args.action == "performance":
        root = folder / "last-signal/host/release"
        row = next(r for r in rows if r["variant"] == "off-live-offline")
        story_capture.run(row, revision, folder, root, player_inputs(revision, root, "host"), save)
    if args.action == "pages":
        run_pages(rows, revision, folder, args.cli)
    if args.action == "platform":
        if not args.proof:
            parser.error("platform needs --proof PATH to native media logs")
        for directory in args.proof:
            collect_platform(rows, revision, folder, directory)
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
    except (OSError, TypeError, KeyError, IndexError, ValueError, subprocess.CalledProcessError) as exc:
        sys.exit(f"acceptance error: {exc}")
