"""Run native exports outside the checkout and retain portable media for independent decoding."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
LICENSES = {"SDL3.txt", "Unicode.txt", "go-text.txt", "harfbuzz.txt", "oggvorbis.txt",
            "x-image-patents.txt", "x-image.txt"}
FILES = ("execution.json", "export.aetext", "manifest.aetext", "clock.mkv")


def check(value, message):
    if not value:
        raise ValueError("native media: " + message)


def checksum(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()


def validate(revision, directory, platform, recording=None):
    data = json.loads((directory / FILES[0]).read_bytes())
    movie = data["Recording"]
    target = movie["OS"] + "-" + movie["Arch"]
    check(target == platform == data["Target"] and revision == data["Revision"], "different target or revision")
    check(movie["Renderer"] == "CPU" and movie["Uploads"] == 0 and movie["Draws"] == 0
          and movie["Instances"] == 0 and movie["Go"].startswith("go1."), "incorrect backend")
    check(movie["SHA256"] == checksum(recording or directory / FILES[3]) and movie["Seeks"] == 12
          and movie["Frames"] == 300 and movie["Samples"] == 480000 and movie["Pulses"] == [48000,240000,432000]
          and movie["DurationNS"] == 10**10 and movie["LastPTS"] == 9966666667, "incomplete recording")
    check(data["LauncherExit"] == 0 and data["OutsideCheckout"] is True, "standalone launch")
    files = data["Files"]
    check(all(re.fullmatch("[0-9a-f]{64}", value) for value in files.values()), "invalid file digest")
    check(all("licenses/" + notice in files for notice in LICENSES), "missing notices")
    check(files.get("export.aetext") == checksum(directory / FILES[1]), "different export")
    declaration = (directory / FILES[1]).read_text(encoding="utf-8").splitlines()
    check(all('  ' + item in declaration for item in ('profile="release"', 'module="signal"',
          'target="' + platform.replace("-", "/") + '"')), "unexpected game export")
    binary, index = paths(platform)
    check(binary in files and files.get(index) == checksum(directory / FILES[2]), "missing player or data")
    manifest = (directory / FILES[2]).read_text(encoding="utf-8")
    archive = re.search(r'^  archive="([a-f0-9]{64})\.aepak"$', manifest, re.M)
    check(archive and index.removesuffix("manifest.aetext") + archive[1] + ".aepak" in files,
          "invalid release package")
    en, ru = data["Locales"]
    for lang, run in (("en", en), ("ru", ru)):
        check(run["Language"] == lang and run["Route"] == "open" and run["Renderer"] == "null"
              and run["State"] == "Completed" and run["RewardCount"] == run["Transitions"] == 1
              and run["Coins"] == 12 and run["GateOpen"] is True and run["Collision"] is False,
              "unexpected outcome in " + lang)
        check(run["Music"] == ["watch", "alarm", "calm"] and run["VideoFrames"] >= 2
              and run["FramesRead"] == 72 and run["Samples"] == 144000 and run["Caption"].strip()
              and re.fullmatch("[a-f0-9]{64}", run["Sound"]), "missing localized video or audio")
    check(en["Sound"] != ru["Sound"] and en["Caption"] != ru["Caption"], "locale did not change")
    return data


def paths(platform):
    if platform.startswith("darwin-"):
        base = "Last Signal.app/Contents/"
        return base + "MacOS/last-signal", base + "Resources/data/manifest.aetext"
    return ("last-signal.exe" if platform.startswith("windows-") else "last-signal"), "data/manifest.aetext"


def run(cli, folder, *, logs_only=False):
    def output(*args):
        return subprocess.check_output(args, cwd=ROOT, text=True).strip()

    target = "-".join(output("go", "env", "GOOS", "GOARCH").splitlines())
    revision = dict(source_sha=output("git", "rev-parse", "HEAD"), tree_id=output("git", "rev-parse", "HEAD^{tree}"))
    check(not os.getenv("GITHUB_SHA") or os.environ["GITHUB_SHA"] == revision["source_sha"], "wrong checkout")
    check(output("git", "status", "--porcelain") == "", "dirty checkout")
    folder.mkdir(parents=True)
    with tempfile.TemporaryDirectory(prefix="aego-native-") as temp:
        root = Path(temp).resolve()
        check(ROOT not in root.parents and root != ROOT, "expected a separate directory")
        game = root / "game"
        probe = root / ("inspect.exe" if os.name == "nt" else "inspect")
        subprocess.run([cli, "export", "examples/last-signal", "--target", "host", "--release",
                        "--engine", ROOT, "--out", game], cwd=ROOT, check=True)
        subprocess.run(["go", "build", "-trimpath", "-tags=aego_runtime", "-ldflags=-s -w", "-o", probe,
                        "./tools/storyreplay"], cwd=ROOT, check=True)
        binary, index = paths(target)
        check(not any(p.is_symlink() for p in game.rglob("*")), "link in distribution")
        files = {p.relative_to(game).as_posix(): checksum(p) for p in sorted(game.rglob("*")) if p.is_file()}
        env = {k:v for k,v in os.environ.items() if k.upper() in
               {"PATH", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "LANG", "GOMAXPROCS"}}
        env.update({name:temp for name in ("HOME", "TMP", "TEMP", "TMPDIR", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
                                           "XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME")})
        launch = subprocess.run([game / binary, "--headless", "--frames", "60", "--seed", "42"],
                                cwd=root, env=env, timeout=120, check=True)
        clip = root / "clock.mkv"
        data = json.loads(subprocess.check_output([probe, "-portable", "-data", (game / index).parent, "-movie", clip],
                                                  cwd=root, env=env, timeout=180))
        data.update(Files=files, LauncherExit=launch.returncode, OutsideCheckout=True, Revision=revision, Target=target)
        for src in (game / FILES[1], game / index):
            shutil.copyfile(src, folder / src.name)
        if not logs_only:
            shutil.copyfile(clip, folder / clip.name)
        (folder / FILES[0]).write_text(json.dumps(data, sort_keys=True, indent=2), encoding="utf-8")
        validate(revision, folder, target, clip)
    print(target, revision["source_sha"], "headless export, EN/RU archives and CPU recording passed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--logs-only", action="store_true", help="leave the generated media out of CI artifacts")
    args = parser.parse_args()
    run(args.cli.resolve(), args.output.resolve(), logs_only=args.logs_only)
