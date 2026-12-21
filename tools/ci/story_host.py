"""Boot the copied Linux distribution and inspect a movie recorded by its actual player."""

import array
import base64
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import story_capture
from gameui_acceptance import ROOT, evidence, key
from story_web import game_root, inventory, profile_for

INPUT = ROOT / "tests/storyreplay/testdata/airlock.aeinput"
FILES = ("open.aeinput", "run.log", "out.json", "movie.mkv")
SECONDS, FPS = 17, 12


def selected(row):
    return row["platform"] == "linux-amd64" and (
        (row["id"] == "S15-J07" and row["renderer"] == "gl33") or
        (row["id"] == "S15-H10" and row["renderer"] == "native"))


def require(ok, reason):
    if not ok:
        raise ValueError("standalone game: " + reason)


def tape(project="last-signal", owner=None):
    lines = INPUT.read_text(encoding="ascii").splitlines()
    require(lines[1] == "project last-signal" and lines[6] == "frames 400", "unexpected tape")
    lines[1], lines[6] = "project " + project, "frames 900"
    for i in range(7, len(lines)):
        payload = lines[i].removeprefix("c ")
        command = json.loads(base64.b64decode(payload + "=" * (-len(payload) % 4), validate=True))
        if i == len(lines)-1:
            require(command["Action"] == "skip" and command["Tick"] == 336, "expected final skip")
        if owner:
            command["Owner"] = dict(Hi=int(owner[:16], 16), Lo=int(owner[16:], 16))
            lines[i] = "c " + base64.b64encode(json.dumps(command, separators=(",", ":")).encode()).decode().rstrip("=")
    return ("\n".join(lines[:-1]) + "\n").encode("ascii")


def arguments(project):
    return ["./"+project, "--seed", "42", "--windowed", "--frame-limit", "60", "--replay", FILES[0],
            "--record", FILES[3], "--record-seconds", str(SECONDS), "--record-fps", str(FPS),
            "--quit-after-record", "--log", FILES[1]]


def launch(root, source, directory, project="last-signal", owner=None):
    directory.mkdir()
    with tempfile.TemporaryDirectory(prefix="aego-story-") as temp:
        home = Path(temp).resolve()
        require(not home.is_relative_to(ROOT), "run outside the source checkout")
        copy = shutil.copytree(root, home / "game", symlinks=True)
        require(not any(p.is_symlink() for p in copy.rglob("*")), "linked file in standalone game")
        require(source["files"] == [evidence(copy, p) for p in sorted(copy.rglob("*")) if p.is_file()],
                "copied artifacts differ")
        (copy / FILES[0]).write_bytes(tape(project, owner))
        env = {k: os.environ[k] for k in ("PATH", "GALLIUM_DRIVER", "LP_NUM_THREADS", "GOMAXPROCS",
                                          "LIBGL_ALWAYS_SOFTWARE") if k in os.environ}
        env.update(HOME=temp, XDG_CONFIG_HOME=temp+"/cfg", XDG_DATA_HOME=temp+"/data", XDG_STATE_HOME=temp+"/state",
                   XDG_CACHE_HOME=temp+"/cache", TMPDIR=temp, SDL_VIDEO_DRIVER="offscreen", SDL_AUDIO_DRIVER="dummy")
        with (directory / FILES[2]).open("wb") as out:
            subprocess.run(arguments(project), cwd=copy, env=env, stdout=out, timeout=240, check=True)
        for name in (FILES[0], FILES[1], FILES[3]):
            shutil.move(copy / name, directory / name)


def decode(movie):
    data = story_capture.packets(movie, False, SECONDS, FPS)
    args = ["ffmpeg", "-nostdin", "-v", "error", "-threads", "2", "-xerror", "-i", movie]
    image = subprocess.check_output([*args, "-map", "0:v", "-vf", "fps=1,scale=320:180", "-pix_fmt", "rgb24",
                                     "-f", "rawvideo", "-"], timeout=120)
    pcm = array.array("h", subprocess.check_output([*args, "-map", "0:a", "-f", "s16le", "-"], timeout=60))
    if sys.byteorder != "little":
        pcm.byteswap()
    require(len(image) == SECONDS*320*180*3 and len(pcm) == 2*data["samples"], "incomplete decoded movie")
    data["views"] = []
    stride = 2*data["rate"]
    for second in range(SECONDS):
        def pixels(x, y, w, h, accept):
            count = 0
            for j in range(y, y+h):
                start = ((second*180+j)*320+x)*3
                for i in range(start, start+w*3, 3):
                    count += accept(*image[i:i+3])
            return count

        data["views"].append(dict(
            operator=pixels(50, 32, 71, 94, lambda r, g, b: r > 108 and r > g*1.4),
            sun=pixels(167, 25, 55, 58, lambda r, g, b: r > 215 and g > 180 and b > 89),
            door=pixels(188, 56, 40, 68, lambda r, g, b: g > 182 and b > 153 and r < 160),
            call=pixels(109, 150, 99, 24, lambda r, g, b: b > 62 and g > 52),
            peak=max(map(abs, pcm[second*stride:(second+1)*stride]))))
    return data


def summarize(renderer, profile, licenses, log, result, data, project="last-signal"):
    device = re.search(r'gpu vendor=.* renderer="(.+?)" version="(\d+)\.(\d+) \(Core Profile\)(.*?)"', log)
    require(device and (int(device[2]), int(device[3])) >= (3, 3) and "video_driver=offscreen" in log
            and "audio output rate=%d " % data["rate"] in log and "channels=2" in log
            and f" profile={profile} data=" in log and "replaying input " in log
            and f" project={project} seed=42" in log and " ERROR " not in log, "unexpected driver, project or startup")
    rec = result["Recording"]
    require(rec["Done"] is True and rec["Err"] is None and rec["Duration"] == SECONDS*10**9
            and rec["Bytes"] == data["bytes"] > 0 and result["Rendered"] > 0
            and rec["Frames"] == data["frames"] > 0 and rec["Dropped"] + rec["Frames"] == SECONDS*FPS
            and rec["SilentSamples"] == 0 and data["rate"] in (44100, 48000)
            and data["samples"] == data["rate"]*SECONDS and data["pts_error_ns"] == 0, "incomplete recording")
    views = data["views"]
    require(len(views) == SECONDS, "missing recording samples")
    steps = []
    for i, view in enumerate(views):
        if view["peak"] < 256:
            continue
        if not steps and view["operator"] > 600 and view["door"] < 100:
            steps.append(i)
        elif len(steps) == 1 and view["sun"] > 180 and view["operator"] < 100:
            steps.append(i)
        elif len(steps) == 2 and view["door"] > 1500 and view["sun"] < 100:
            steps.append(i)
        elif len(steps) == 3 and view["call"] > 1000 and view["door"] < 100 and view["operator"] < 150:
            steps.append(i)
    require(len(steps) == 4, "missing voiced portrait, film, open gate or return call")
    return dict(status="PASS", executed=True, renderer=renderer, backend=device[1], versions=device[0],
                container="Matroska", profile="MJPEG, PCM s16le stereo", dimensions="1280x720",
                time_base="1 ns", licenses=licenses, environment="Linux SDL3 offscreen, dummy audio, isolated home",
                observed="Recorded the operator, solar flare, open gate and yard call in order with nonzero PCM",
                seconds=steps, measurements=f"{rec['Frames']} frames, {rec['Dropped']} dropped, {data['samples']} stereo samples")


def verify(row, revision, folder, source, files, cmd, load):
    profile = profile_for(row)
    directory = (folder / files[0]["path"]).parent
    require([folder / f["path"] for f in files[1:]] == [directory/n for n in FILES], "wrong capture files")
    proof = load(folder / files[0]["path"])
    require(proof["revision"] == revision and proof["command"] == cmd == shlex.join(arguments("last-signal"))
            and proof["artifacts"] == files[1:] and proof["source"] == source and proof["profile"] == profile
            and proof["data"]["sha256"] == files[-1]["sha256"] and (directory/FILES[0]).read_bytes() == tape(),
            "stale standalone capture")
    licenses = inventory(game_root(folder, profile, "host"), source, "last-signal")
    return summarize(row["renderer"], profile, licenses, (directory/FILES[1]).read_text(encoding="utf-8"),
                     load(directory/FILES[2]), proof["data"])


def run(rows, revision, folder, root, source, profile, save, load):
    inventory(root, source, "last-signal")
    directory = folder / f"desktop-{profile}-{time.time_ns()}"
    launch(root, source, directory)
    cmd = shlex.join(arguments("last-signal"))
    files = [evidence(folder, directory / name) for name in FILES]
    manifest = directory / "capture.json"
    save(manifest, dict(command=cmd, revision=revision, source=source, profile=profile, artifacts=files,
                        data=decode(directory / FILES[3])))
    files.insert(0, evidence(folder, manifest))
    for row in rows:
        if selected(row) and profile_for(row) == profile:
            actual = verify(row, revision, folder, source, files, cmd, load)
            proof = directory / (key(row).replace("/", "-")+".json")
            save(proof, dict(**revision, key=key(row), command_or_protocol=cmd, actual=actual, artifacts=files))
            row.update(status="PASS", actual=actual, command_or_protocol=cmd, evidence=[evidence(folder, proof), *files])
