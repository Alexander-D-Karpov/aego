"""Compare disabled capture, the exported game recorder and a deterministic offline minute."""

import json
import os
import platform
import shlex
import struct
import subprocess
import sys
import time

from gameui_acceptance import ROOT, digest, evidence, key

PLAYER = ROOT / "tools/mediaprobe/check_player.py"
OFFLINE = ROOT / "tools/mediaprobe/offline/main.go"
SECOND = 10**9


def require(ok, message):
    if not ok:
        raise ValueError("recording stress: " + message)


def packets(path, offline, seconds=60, fps=30, *, expected_rate=48000):
    report = json.loads(subprocess.check_output([
        "ffprobe", "-v", "error", "-show_packets", "-show_entries",
        "stream=index,width,height,time_base,codec_name,sample_rate,channels:packet=stream_index,pts,size:format=duration",
        "-of", "json", path], timeout=45))
    v, a = report["streams"]
    require((v["codec_name"], v["width"], v["height"]) == ("mjpeg", 1280, 720), "video profile")
    require(a["codec_name"] == "pcm_s16le" and a["channels"] == 2, "audio profile")
    require(v["time_base"] == a["time_base"] == "1/1000000000", "clock")
    require(float(report["format"]["duration"]) == seconds, "duration")
    rate = int(a["sample_rate"])
    frames, samples, prev, error_ns = 0, 0, -1, 0
    for packet in report["packets"]:
        size, pts = int(packet["size"]), packet["pts"]
        require(size > 0 and 0 <= pts < seconds * SECOND, "invalid packet")
        if packet["stream_index"] == v["index"]:
            n = (pts * fps + SECOND // 2) // SECOND
            require(prev < n < seconds * fps and (frames > 0 or n == 0), "picture order")
            require(not offline or frames == n, "offline frame skipped")
            error_ns = max(error_ns, abs(pts - (n * SECOND + fps // 2) // fps))
            prev = n
            frames += 1
        else:
            require(packet["stream_index"] == a["index"] and size % 4 == 0, "unexpected track or partial sample")
            error_ns = max(error_ns, abs(pts - samples * SECOND // rate))
            samples += size // 4
    require(error_ns == 0 and samples == rate * seconds, "packet timing")
    result = dict(frames=frames, samples=samples, rate=rate, bytes=path.stat().st_size,
                  sha256=digest(path), pts_error_ns=error_ns)
    if offline:
        require(frames == 1800 and rate == expected_rate, "offline duration or rate")
        decode = ["ffmpeg", "-nostdin", "-v", "error", "-xerror", "-threads", "2", "-i", path]
        raw = subprocess.check_output([*decode, "-map", "0:v", "-vf",
                                      "crop=1100:560:90:120,scale=11:7:flags=neighbor",
                                      "-fps_mode", "passthrough", "-pix_fmt", "gray", "-f", "rawvideo", "-"], timeout=120)
        require(len(raw) == frames * 77, "decoded picture count")
        pcm = subprocess.check_output([*decode, "-map", "0:a", "-f", "s16le", "-"], timeout=45)
        require(len(pcm) == samples * 4, "PCM length")
        expected = bytearray(len(pcm))
        for i in range(frames):
            pos = 77 * i
            bits = sum((pixel > 128) << bit for bit, pixel in enumerate(raw[pos+11:pos+22]))
            require(bits == i, "decoded frame number")
            require((raw[pos+66] > 200) == (i % 30 == 0), "flash outside pulse")
            if i % 30 == 0:
                struct.pack_into("<hh", expected, (i // 30) * rate * 4, 18200, -15400)
        require(pcm == expected, "stereo impulse alignment")
        result.update(pulses=60, counter=frames)
    return result


def summary(report, live, offline):
    enabled, video, audio, disabled, silent, muted, still = report["measurements"]
    for row in (enabled, disabled, silent, still):
        require(row["exit"] == 0 and row["peakKiB"] > 0 and row["frames"] > 0 and row["elapsed"] > 0
                and row["fps"] == row["frames"] / row["elapsed"], "incomplete measurement")
    require(enabled["frames"] == disabled["frames"] and not disabled["args"] and disabled["status"] is None,
            "different frame budgets")
    require(enabled["args"][2:] == ["--record-seconds", "60", "--record-fps", "30"]
            and enabled["args"][0] == "--record" and silent["args"][-1] == "--record-no-audio"
            and muted["seconds"] == 2 and still["args"][1].endswith(".png"), "wrong workload")
    st = enabled["status"]
    count = live["frames"]
    require(st["Done"] is True and st["Err"] is None and st["Duration"] == 60 * SECOND
            and 2 <= count <= 1800 and count == video["frames"] == st["Frames"]
            and 1800 - count == video["missed"] == st["Dropped"]
            and st["Bytes"] == video["bytes"] == live["bytes"] and 0 <= st["Peak"] <= 35
            and st["Queued"] == 0 and 0 <= st["SilentSamples"] <= 1024, "bad live counters")
    for stage in ("Readback", "Encode"):
        total, worst = st["Total" + stage], st["Max" + stage]
        require(0 < worst <= total <= count * worst, "missing " + stage)
    require(audio["samples"] == live["samples"] == 60 * live["rate"] and audio["rate"] == live["rate"]
            and 40 < audio["peak"] <= 32768, "invalid game audio")
    out = report["offline"]
    require(offline["frames"] == offline["counter"] == out["Frames"] == out["Total"] == 1800
            and offline["samples"] == out["Samples"] == 2880000 and offline["pulses"] == 60
            and offline["pts_error_ns"] == live["pts_error_ns"] == 0
            and 0 < out["MaxDraw"] <= out["Draw"] < out["Elapsed"], "offline timing or content")
    return dict(status="PASS", executed=True, observed="Gameplay frames compared with capture off and on. "
                "Checked every offline counter, flash, stereo pulse and packet timestamp.",
                environment=report["machine"], backend=report["driver"], versions=report["versions"],
                container="Matroska", dimensions="1280x720", time_base="1/1000000000",
                profile="MJPEG 30 fps with stereo PCM16", measurements=f"{count}/1800 live, 1800/1800 offline",
                off=disabled, on=enabled, export=out, game_pcm=audio, packets=[live, offline])


def validate_capture(report, revision, source, command, files):
    require(report["revision"] == revision and report["source"] == source and report["command"] == command
            and report["runner"] == digest(PLAYER) and report["generator"] == digest(OFFLINE)
            and report["outputs"] == files and len(files) == 4, "input or file mismatch")
    for info, name in zip(files, ("watch.mkv", "offline.mkv", "silent.mkv", "still.png"), strict=True):
        require(info["path"].endswith("/"+name), "missing " + name)
    for info, item in zip(files[:2], report["packets"], strict=True):
        require(info["sha256"] == item["sha256"], "recording digest")
    return summary(report, *report["packets"])


def run(row, revision, folder, game, source, save):
    directory = folder / f"stress-{time.time_ns()}"
    directory.mkdir()
    live = directory / "capture"
    offline = directory / "offline.mkv"
    commands = [[sys.executable, "-B", str(PLAYER), str(game), str(live), "--seconds", "60"],
                ["go", "run", "./tools/mediaprobe/offline", str(offline)]]
    command = " && ".join(map(shlex.join, commands))
    results = [subprocess.check_output(cmd, cwd=ROOT, text=True, timeout=600) for cmd in commands]
    outputs = [evidence(folder, p) for p in (live / "watch.mkv", offline, live / "silent.mkv", live / "still.png")]
    versions = [subprocess.check_output([tool, "-version"], text=True).splitlines()[0] for tool in ("ffmpeg", "ffprobe")]
    system = platform.uname()
    report = dict(command=command, source=source, revision=revision, outputs=outputs, runner=digest(PLAYER),
                  generator=digest(OFFLINE), measurements=[json.loads(s) for s in results[0].splitlines()],
                  offline=json.loads(results[1]), packets=[packets(live / "watch.mkv", False), packets(offline, True)],
                  machine=f"{system.system} {system.release} {system.machine}",
                  driver="SDL dummy audio / " + os.getenv("SDL_VIDEODRIVER", "default") +
                         " / " + os.getenv("GALLIUM_DRIVER", "default"),
                  versions=" / ".join([json.loads(results[1])["Go"], *versions]))
    actual = validate_capture(report, revision, source, command, outputs)
    manifest = directory / "measurements.json"
    save(manifest, report)
    logs = [evidence(folder, manifest), *outputs]
    proof = directory / "performance.json"
    save(proof, dict(**revision, key=key(row), command_or_protocol=command, actual=actual, artifacts=logs))
    row.update(status="PASS", actual=actual, command_or_protocol=command, evidence=[evidence(folder, proof), *logs])


VISIBILITY = ROOT / "tools/websmoke/release-visibility.sh"


def hidden_summary(row, result, movie_size):
    require(result["browser"] == row["platform"] and result["passed"] is True
            and result["movie"] == row["platform"] + "-resumed.webm" and "failure" not in result
            and (result["renderer"] == "Canvas 2D") == (row["renderer"] == "canvas2d"),
            "wrong browser or renderer")
    events = result["events"]
    index = result["measuredFromEvent"]
    require(index > 0 and [e["kind"] for e in events[index-1:]] ==
            ["recording", "hidden", "visible", "resumed", "captured"], "visibility sequence")
    start, hide, show, resumed, stop = events[index-1:]
    require(all(e["trusted"] is True for e in (start, hide, show))
            and show["at"] - hide["at"] >= 2000 and start["audio"]["running"] and stop["audio"]["running"],
            "missing trusted tab switch or audio")
    require(hide["stats"]["ticks"] == show["stats"]["ticks"]
            and hide["stats"]["frames"] == show["stats"]["frames"] == resumed["stats"]["frames"] - 1
            and 0 <= result["activeSecondsWhileHidden"] <= 0.05 and 0 <= result["clampedOnResume"] <= 0.05,
            "hidden simulation advanced")
    held, visible, final = [event["capture"] for event in (hide, show, stop)]
    require(held["active"] and held["paused"] and not visible["paused"]
            and held["frames"] == visible["frames"] and abs(visible["seconds"]-held["seconds"]) < .1,
            "hidden interval entered the recording")
    data = result["decoded"]
    require(final["ready"] and not final["active"] and final["audio"] and not final["reason"]
            and (final["width"], final["height"]) == (1280, 720)
            and final["frames"] >= held["frames"] + 6 and final["seconds"] >= visible["seconds"] + 2
            and final["bytes"] == movie_size > 0 and final["missed"] >= 0,
            "unfinished resume")
    require(data["frames"] >= 2 and data["firstPeak"] > 30 and data["lastPeak"] > 30
            and abs(data["audioSeconds"] - final["seconds"]) < .5, "missing or discontinuous audio")
    return dict(status="PASS", executed=True, renderer=row["renderer"], backend=result["renderer"],
                browser_version=result["version"], versions=result["version"], profile=data["codec"]+" / "+data["audio"],
                container="WebM", time_base="seconds", dimensions="1280x720", environment="Linux, Xvfb, web export",
                observed="Trusted tab events. Engine and capture paused. Decoded image and PCM before and after resume.",
                measurements=f"{data['frames']} decoded frames, {data['audioSeconds']} s PCM", capture=final,
                hidden_ms=show["at"]-hide["at"], decoded=data)


def verify_tabs(row, revision, source, folder, files, cmd, load):
    require(len(files) == 3, "missing browser report, movie or command")
    proof, result, movie = [folder / f["path"] for f in files]
    manifest = load(proof)
    require(manifest == dict(command=cmd, revision=revision, source=source, results=files[1], renderer=row["renderer"],
                             runner=digest(VISIBILITY.with_suffix(".mjs")), decoder=digest(VISIBILITY.with_name("recording.mjs"))),
            "wrong release or browser run")
    raw = load(result)
    hashes = {v["path"]: v["sha256"] for v in source["files"] if v["path"] in ("game.wasm", "data/manifest.aetext")}
    require(raw["project"] == "examples/last-signal" and raw["digests"] == hashes and len(hashes) == 2, "wrong game")
    selected, = [b for b in raw["browsers"] if b["browser"] == row["platform"]]
    require(selected["served"] == hashes and movie == result.parent / selected["movie"]
            and selected["movieHash"] == files[2]["sha256"], "unrelated recording")
    return hidden_summary(row, selected, movie.stat().st_size)


def run_tabs(rows, revision, folder, game, source, save, load):
    for renderer in ("webgl2", "canvas2d"):
        directory = folder / f"tabs-{renderer}-{time.time_ns()}"
        args = ["bash", str(VISIBILITY), "--root="+str(game), "--out="+str(directory),
                "--recording=1", "--renderer="+renderer]
        cmd = shlex.join(args)
        subprocess.run(args, cwd=ROOT, check=True, timeout=600,
                       env={k: v for k,v in os.environ.items() if k != "WAYLAND_DISPLAY"} | {"XDG_SESSION_TYPE":"x11"})
        manifest = directory / "manifest.json"
        result = evidence(folder, directory / "results.json")
        save(manifest, dict(command=cmd, revision=revision, source=source, results=result, renderer=renderer,
                            runner=digest(VISIBILITY.with_suffix(".mjs")), decoder=digest(VISIBILITY.with_name("recording.mjs"))))
        for row in rows:
            if row["variant"] != "resize-pause-resume" or row["renderer"] != renderer:
                continue
            movie = directory / (row["platform"]+"-resumed.webm")
            files = [evidence(folder, manifest), result, evidence(folder, movie)]
            actual = verify_tabs(row, revision, source, folder, files, cmd, load)
            proof = directory / (row["platform"]+".json")
            save(proof, dict(**revision, key=key(row), command_or_protocol=cmd, actual=actual, artifacts=files))
            row.update(status="PASS", actual=actual, command_or_protocol=cmd, evidence=[evidence(folder, proof), *files])


FILMS = ROOT / "tools/websmoke/gameui.mjs"
OUTPUTS = (".png", ".webm", "-muted.webm", "-silent.webm", "-airlock.webm")


def film_id(row):
    return row["platform"] + ("-webgl" if row["renderer"] == "webgl2" else "-canvas")


def film_summary(row, raw, size, control_size):
    data, controls = raw["report"], raw["controls"]
    backend = "webgl2" if row["renderer"] == "webgl2" else "canvas"
    require(data["release"] and data["scenario"] == "last-signal" and data["renderer"] == backend
            and data["id"] == controls["recording"] == film_id(row) and data["version"], "wrong recording target")
    require(controls["icons"] == 8 and controls["stats"]["ready"] and controls["stats"]["audio"]
            and controls["stats"]["bytes"] == control_size > 0, "recorder controls")
    audible, muted, silent = (controls[k] for k in ("details", "mutedMix", "videoOnly"))
    require(all(v["frames"] >= 2 for v in (audible, muted, silent))
            and audible["audio"] and audible["peak"] >= 30 and muted["audio"] and muted["peak"] <= 3
            and "audio" not in silent and "audioSeconds" not in silent, "recording audio selection")
    film = data["film"]
    status, decoded = film["status"], film["decoded"]
    require(status["ready"] and not status["active"] and not status["reason"] and status["audio"]
            and status["bytes"] == size > 0 and (status["width"], status["height"]) == (1280, 720)
            and status["missed"] >= 0 and decoded["peak"] >= 30 and decoded["audio"]
            and abs(decoded["audioSeconds"]-status["seconds"]) < .5, "incomplete recorded sequence")
    lit, dark = film["lit"], film["dark"]
    require(0 <= lit["index"] < dark["index"] < decoded["frames"]
            and all(pic["title"] >= 35 and pic["sun"] >= 155 for pic in (lit, dark))
            and lit["windows"] >= 25 and 0 <= 2 * dark["windows"] < lit["windows"], "station picture or caption")
    return dict(status="PASS", executed=True, renderer=row["renderer"], backend=backend,
                browser_version=data["version"], versions=data["version"], profile=decoded["codec"]+" / "+decoded["audio"],
                container="WebM", time_base="seconds", dimensions="1280x720", environment="Linux, headless browser, software GPU",
                observed="Station lights went out under the caption. Game mix, mute and video-only tracks decoded.",
                measurements=f"{decoded['frames']} decoded frames, {decoded['audioSeconds']} s PCM", film=film, controls=controls)


def film_inputs(revision, source, cmd):
    return dict(command=cmd, revision=revision, source=source, runner=digest(FILMS),
                decoder=digest(FILMS.with_name("recording.mjs")))


def verify_films(row, revision, source, folder, files, cmd, load):
    require(len(files) == 2+len(OUTPUTS), "missing film evidence")
    manifest, result, *media = [folder / f["path"] for f in files]
    require(load(manifest) == film_inputs(revision, source, cmd), "wrong recorder or build")
    raw = load(result)
    wasm, = [v["sha256"] for v in source["files"] if v["path"] == "game.wasm"]
    prefix = film_id(row)
    require(raw["game"] == wasm and result == manifest.parent / (prefix+".json")
            and media == [result.parent / (prefix+suffix) for suffix in OUTPUTS]
            and raw["files"] == {p.name: item["sha256"] for p,item in zip(media, files[2:])}, "wrong game or download")
    return film_summary(row, raw, media[-1].stat().st_size, media[1].stat().st_size)


def run_films(rows, revision, folder, game, source, save, load):
    directory = folder / f"films-{time.time_ns()}"
    args = ["node", str(FILMS), str(game), str(directory), "last-signal"]
    cmd = "AEGO_RECORD_STORY=1 " + shlex.join(args)
    subprocess.run(args, cwd=ROOT, check=True, timeout=1200, env=os.environ | {"AEGO_RECORD_STORY": "1"})
    manifest = directory / "manifest.json"
    save(manifest, film_inputs(revision, source, cmd))
    for row in rows:
        if row["variant"] != "bus-and-hud":
            continue
        prefix = film_id(row)
        files = [evidence(folder, manifest)]
        files.extend(evidence(folder, directory / (prefix+suffix)) for suffix in (".json", *OUTPUTS))
        actual = verify_films(row, revision, source, folder, files, cmd, load)
        proof = directory / (prefix+"-proof.json")
        save(proof, dict(**revision, key=key(row), command_or_protocol=cmd, actual=actual, artifacts=files))
        row.update(status="PASS", actual=actual, command_or_protocol=cmd, evidence=[evidence(folder, proof), *files])
