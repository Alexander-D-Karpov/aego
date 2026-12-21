"""Recreate Beacon from the ZIP downloaded in the dialogue lesson and inspect both exports."""

import os
import re
import shlex
import subprocess
import time

import story_host
import story_web
from gameui_acceptance import ROOT, digest, evidence, go_outcomes, key

LESSON = "chromium/en/original.zip"
BUILD = "tests/integration.TestStoryTutorialDownload"
VIEWER = "app/edit.TestStoryTutorialViewer"
ROUTES = ("intro", "skip", "crew", "restore", "boundaries")
BROWSERS = [dict(platform=b, renderer=r, variant="release")
            for b in ("chromium", "firefox") for r in ("webgl2", "canvas2d")]
TRACKED = ["tutorial.json", "beacon/project.aego", "beacon/scenes/main.aescene", "beacon/assets/airlock.aesequence",
           "author.jsonl", "viewer.jsonl", "check.log", "host.log", "web.log", "browser.log",
           "first.png", "flare.png", "last.png", *("movie/"+p for p in story_host.FILES),
           *("browser/"+name for row in BROWSERS for name in story_web.downloads(row))]


def require(condition, message):
    if not condition:
        raise ValueError("tutorial: "+message)


def download(rows, folder):
    lesson, = [row for row in rows if row["renderer"] == "wasm-canvas"
               and row["platform"] == "chromium" and row["variant"] == "en-dialogue"]
    require(lesson["status"] == "PASS", "run go --mode downloads first")
    original, = [folder/item["path"] for item in lesson["evidence"] if item["path"].endswith("/"+LESSON)]
    return original


def commands(out, cli):
    def test(name, tags):
        pkg, function = name.split(".")
        return ["go", "test", "-json", "-count=1", "-timeout=5m", "-tags="+tags, "-run", "^"+function+"$", "./"+pkg]

    return {"author.jsonl":test(BUILD, "aego_story_downloads,aego_nonative"),
            "check.log":[cli, "check", str(out/"beacon")],
            **{target+".log":[cli, "export", str(out/"beacon"), "--target", target, "--engine", str(ROOT),
                              "--release", "--out", str(out/target)] for target in ("host", "web")},
            "viewer.jsonl":test(VIEWER, "aego_editor,aego_gltest,aego_story_downloads"),
            "browser.log":["node", str(story_web.RUNNER), str(out/"web"), str(out/"browser"), "last-signal"]}


def verify(row, original, revision, folder, files, cmd, load, exported):
    proof = folder / files[0]["path"]
    out = proof.parent
    report = load(proof)
    require(report["revision"] == revision and report["source"] == evidence(folder, original)
            and report["command"] == cmd and report["assets"] == files[1:]
            and [folder / f["path"] for f in files[1:]] == [out / n for n in TRACKED]
            and report["commands"] == commands(out, report["cli"]) and report["player"] == story_host.arguments("beacon")
            and report["runner"] == digest(story_web.RUNNER), "mixed lessons or runs")
    author = go_outcomes(out/"author.jsonl")
    require(all(author.get(name) == "PASS" for name in [BUILD, *(BUILD+"/"+route for route in ROUTES)])
            and go_outcomes(out/"viewer.jsonl").get(VIEWER) == "PASS", "missing recreation, route or movie inspection")
    ids = load(out/"tutorial.json")
    main, owner = ids["main"], ids["receiver"]
    require(all(re.fullmatch(r"[a-f0-9]{32}", value) for value in (main, owner)) and main != owner
            and main != "15000000000000000000000000000001" and owner != "15000000000000000000000000000012",
            "not a fresh scene")
    project = (out/"beacon/project.aego").read_text()
    scene = (out/"beacon/scenes/main.aescene").read_text()
    cut = (out/"beacon/assets/airlock.aesequence").read_text()
    require(all(item in project for item in ('module="beacon"', f'mainScene=asset("{main}")', "directTouch=true",
                                              "allowRecording=true")) and f'node "{owner}" name="Receiver"' in scene
            and "beacon.radio.Receiver" in scene and len(re.findall(r'\bat=123480000\b[^}]*group="openGate"', cut)) == 2,
            "missing tutorial changes")
    licenses = {}
    for target, binary in (("host","beacon"), ("web","game.wasm")):
        source = dict(files=exported(out/target, target, module="beacon"))
        require(report[target] == source and f'startScene=asset("{main}")' in (out/target/"export.aetext").read_text(),
                "wrong starter scene or changed export")
        licenses[target] = story_web.inventory(out/target, source, binary)
    movie = out/"movie"
    require((movie/"open.aeinput").read_bytes() == story_host.tape("beacon", owner)
            and report["movie"]["sha256"] == digest(movie/"movie.mkv")
            and len({digest(out/(name+".png")) for name in ("first","flare","last")}) == 3,
            "unrelated take or identical frames")
    native = story_host.summarize("gl33", "release", licenses["host"], (movie/"run.log").read_text(),
                                  load(movie/"out.json"), report["movie"], "beacon")
    wasm = digest(out/"web/game.wasm")
    browsers = {}
    for case in BROWSERS:
        results = [load(out/"browser"/name) for name in story_web.downloads(case) if name.endswith(".json")]
        browsers[case["platform"]+"/"+case["renderer"]] = story_web.summarize(case, results, wasm, licenses["web"])
    return dict(status="PASS", executed=True, environment=native["environment"]+", Chromium and Firefox",
                observed="Built a new two-camera Beacon, tested five paths, exported both players, reopened and sought the recording",
                main=main, archive=report["source"]["sha256"], native=native, browsers=browsers)


def run(rows, revision, folder, cli, save, load, exported):
    row, = [r for r in rows if r["variant"] == "tutorial"]
    original = download(rows, folder)
    out = folder / f"tutorial-{time.time_ns()}"
    out.mkdir()
    env = os.environ | dict(AEGO_TUTORIAL_OUT=str(out), AEGO_STORY_DOWNLOADS=str(original.parents[2]),
                            AEGO_STORY_RECOVERY="1", AEGO_RECORD_STORY="0", AEGO_RECORDING_ONLY="0")
    cli = str(cli.resolve())
    args = commands(out, cli)
    for name, command in args.items():
        print(name, shlex.join(command), flush=True)
        with (out/name).open("wb") as log:
            subprocess.run(command, env=env, cwd=ROOT, timeout=1800, stdout=log, check=True)
        if name == "host.log":
            host = dict(files=exported(out/"host", "host", module="beacon"))
            story_host.launch(out/"host", host, out/"movie", "beacon", load(out/"tutorial.json")["receiver"])
    cmd = shlex.join(["python3", "-B", "tools/ci/story_acceptance.py", "tutorial", "--cli", cli, "--dir", str(folder)])
    files = [evidence(folder, out/name) for name in TRACKED]
    manifest = out/"manifest.json"
    save(manifest, dict(revision=revision, source=evidence(folder, original), assets=files, cli=cli, commands=args,
                        runner=digest(story_web.RUNNER), command=cmd, player=story_host.arguments("beacon"),
                        host=host, web=dict(files=exported(out/"web","web",module="beacon")),
                        movie=story_host.decode(out/"movie/movie.mkv")))
    files.insert(0, evidence(folder, manifest))
    actual = verify(row, original, revision, folder, files, cmd, load, exported)
    proof = out/"protocol.json"
    save(proof, dict(**revision, key=key(row), command_or_protocol=cmd, actual=actual, artifacts=files))
    row.update(status="PASS", actual=actual, command_or_protocol=cmd, evidence=[evidence(folder, proof), *files])
