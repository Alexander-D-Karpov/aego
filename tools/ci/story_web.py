"""Portable Last Signal checks from the shipped web player, with and without Web Audio."""

import os
import re
import shlex
import subprocess
import time

from gameui_acceptance import ROOT, digest, evidence, key

RUNNER = ROOT / "tools/websmoke/gameui.mjs"
RELEASE_CASES = {"S15-C10", "S15-H07", "S15-H10", "S15-J07"}
SCREENS = ("archive-on", "archive-off", "rewound", "return-call")


def selected(row):
    return row["renderer"] in ("webgl2", "canvas2d") and row["id"] in RELEASE_CASES


def profile_for(row):
    return "development" if row["variant"] == "dev" else "release"


def game_root(folder, profile, target="web"):
    return folder / "last-signal" / (target+"-dev" if profile == "development" else target) / profile


def require(condition, message):
    if not condition:
        raise ValueError("portable player: " + message)


def downloads(row):
    prefix = row["platform"] + ("-webgl" if row["renderer"] == "webgl2" else "-canvas")
    for suffix in ("", "-noaudio"):
        name = prefix + suffix
        yield name + ".json"
        for screen in SCREENS:
            yield f"{name}-{screen}.png"
        if not suffix:
            yield name + "-recover.png"


def inventory(game, source, binary="game.wasm"):
    paths = {item["path"] for item in source["files"]}
    required = {binary, "data/manifest.aetext"}
    if binary == "game.wasm":
        required.update(("audio-mixer.wasm", "audio-worker.js", "audio-worker-host.js",
                         "index.html", "wasm_exec.js", "loader.js"))
    require(required <= paths, "incomplete distribution")
    require(not any(p.endswith((".go", ".aes", ".aescene", ".aeui", ".aesequence", ".aedialogue", ".wav", ".mkv"))
                    for p in paths), "authoring source in player")
    doc = (game / "export.aetext").read_text(encoding="utf-8")
    licenses = sorted(re.findall(r'^    license="([^"]+)"$', doc, re.M))
    require(licenses and all(p.startswith("licenses/") and p in paths for p in licenses), "missing notices")
    kinds = set(re.findall(r'^  data "([^"]+)"', doc, re.M))
    require({"video", "videopage", "videoposter", "dialogue", "sequence", "audio", "locales", "uidoc"} <= kinds,
            "missing media or UI")
    return licenses


def summarize(row, runs, wasm, licenses):
    backend = "webgl2" if row["renderer"] == "webgl2" else "canvas"
    live, silent = runs
    for data, no_output, name in zip(runs, (False, True), [n[:-5] for n in downloads(row) if n.endswith(".json")]):
        require(data["scenario"] == "last-signal" and data["id"] == name and data["silent"] is no_output
                and data["release"] is (profile_for(row) == "release") and data["renderer"] == backend
                and data["version"] == live["version"] and data["wasm"] == wasm and data["external"] == []
                and data["observedFrames"] >= 10 and data["initialBytes"] > 0, "unexpected target or request")
        require(data["initial"]["activated"] is False and ("audio" in data["initial"]) != no_output,
                "browser already activated or missing device test")
        if data["release"]:
            require(any(p["status"] == (206 if backend == "webgl2" else 200)
                        for p in data["archive"]), "missing package request")
        if data["release"] and backend == "webgl2" and no_output:
            requests = data["archive"]
            require(len(requests) >= 2, "missing archive retry")
            first, retry = requests[:2]
            length = first["end"] - first["start"] + 1
            require(first["status"] == retry["status"] == 206 and 0 <= first["start"] <= first["end"] < first["size"]
                    and all(first[k] == retry[k] for k in ("start", "end", "size"))
                    and 0 < first["bytes"] < length == retry["bytes"], "invalid archive recovery")
        view = data["station"]
        require(view["on"] > 110 and 0 <= view["off"] < view["on"]/2 and view["seek"] > 110
                and view["caption"] > 50 and view["header"] and view["recovered"] > 80
                and data["lastLine"] > 150, "missing movie, caption, in-film save or final line")
    state, output, pause = live["initial"], live["unlocked"], live["paused"]
    require(state["label"] == "Enable sound" and state["audio"]["running"] is False
            and state["audio"]["consumed"] == 0 and output["running"] and not output["muted"]
            and output["consumed"] > 0 and output["out"] > 0 and output["backend"] == "worker"
            and live["voice"]["running"] and live["voice"]["consumed"] > output["consumed"]
            and silent["voice"] is None, "missing real activation or device-free run")
    require(pause["simulated"] and pause["before"] == pause["after"] > 0 and not pause["audio"] and live["resumed"]
            and (backend == "canvas" or live["contextRestored"]) and live["afterResume"]["sun"] > 80
            and live["afterResume"]["title"] > 50, "hidden time, GL restore or resume")
    return dict(status="PASS", executed=True, renderer=row["renderer"], backend=backend, browser_version=live["version"],
                environment="Linux software GPU, simulated visibility and absent AudioContext, muted device output",
                versions=live["version"], container="Matroska", profile="MJPEG yuvj420p, PCM s16le mono 48 kHz",
                dimensions="320x180", time_base="24 fps, 60 Hz simulation", licenses=licenses,
                observed="Started audio by gesture. Saved a captioned movie, loaded after blackout, received the final call twice in separate worlds.",
                measurements=f"{live['initialBytes']} startup bytes, {live['voice']['consumed']} audio frames consumed",
                active=live["station"], silent=silent["station"], pause=pause, mixer=live["voice"])


def verify(row, revision, folder, source, files, cmd, load):
    expected = list(downloads(row))
    manifest = folder / files[0]["path"]
    directory = manifest.parent
    require([folder / item["path"] for item in files[1:]] == [directory / name for name in expected],
            "incomplete or unrelated browser run")
    profile = profile_for(row)
    proof = load(manifest)
    require(proof["revision"] == revision and proof["command"] == cmd and proof["source"] == source
            and proof["profile"] == profile and proof["runner"] == digest(RUNNER)
            and all(proof["outputs"][name] == f["sha256"] for name, f in zip(expected, files[1:])), "changed report")
    runs = [load(directory / name) for name in expected if name.endswith(".json")]
    wasm, = [item["sha256"] for item in source["files"] if item["path"] == "game.wasm"]
    return summarize(row, runs, wasm, inventory(game_root(folder, profile), source))


def run(rows, revision, folder, root, source, profile, save, load):
    inventory(root, source)
    directory = folder / f"web-{profile}-{time.time_ns()}"
    args = ["node", str(RUNNER), str(root), str(directory), "last-signal"]
    cmd = "AEGO_STORY_RECOVERY=1 " + shlex.join(args)
    env = os.environ | {"AEGO_STORY_RECOVERY":"1", "AEGO_RECORD_STORY":"0", "AEGO_RECORDING_ONLY":"0"}
    subprocess.run(args, cwd=ROOT, check=True, timeout=1800, env=env)
    selected_rows = [r for r in rows if selected(r) and profile_for(r) == profile]
    outputs = {name:evidence(folder, directory/name) for name in {n for r in selected_rows for n in downloads(r)}}
    manifest = directory / "manifest.json"
    save(manifest, dict(command=cmd, revision=revision, source=source, runner=digest(RUNNER),
                        profile=profile, outputs={k:v["sha256"] for k,v in outputs.items()}))
    for row in selected_rows:
        files = [evidence(folder, manifest), *(outputs[name] for name in downloads(row))]
        actual = verify(row, revision, folder, source, files, cmd, load)
        proof = directory / (key(row).replace("/", "-")+".json")
        save(proof, dict(**revision, key=key(row), command_or_protocol=cmd, actual=actual, artifacts=files))
        row.update(status="PASS", actual=actual, command_or_protocol=cmd, evidence=[evidence(folder, proof), *files])
