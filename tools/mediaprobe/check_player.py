"""Exercise an exported Last Signal game outside the checkout on Linux."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import time


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def measure(game, frames, *args, fail=False):
    options = ["--frames", str(frames)] if frames else ["--quit-after-record"]
    cmd = [str(game), "--windowed", "--frame-limit", "60", *options, *args]
    start = time.monotonic()
    peak = 0
    with subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as p:
        try:
            while p.poll() is None:
                if time.monotonic() - start > max(300, frames / 10):
                    raise TimeoutError(cmd)
                try:
                    fields = Path(f"/proc/{p.pid}/status").read_text().splitlines()
                    for field in fields:
                        if field.startswith("VmHWM:"):
                            peak = max(peak, int(field.split()[1]))
                except (FileNotFoundError, ProcessLookupError):
                    pass
                time.sleep(.025)
        finally:
            if p.poll() is None:
                p.kill()
            output, err = p.communicate()
    elapsed = time.monotonic() - start
    check(p.returncode == 0 if not fail else p.returncode == 1, (cmd, p.returncode, err[-2000:]))
    if fail:
        return err
    stats = None
    if not frames:
        summary = json.loads(output.strip().splitlines()[-1])
        stats = summary["Recording"]
        frames = summary["Rendered"]
        check(stats["Done"] and not stats["Err"], summary)
    print(json.dumps(dict(args=args, frames=frames, status=stats, elapsed=elapsed, peakKiB=peak,
                          exit=p.returncode, fps=frames / elapsed)), flush=True)
    return frames, stats


def probe(path, audio, seconds, stats):
    info = json.loads(subprocess.check_output([
        "ffprobe", "-v", "error", "-count_frames", "-show_streams", "-show_format", "-of", "json", path]))
    streams = info["streams"]
    v, = [s for s in streams if s["codec_type"] == "video"]
    a = [s for s in streams if s["codec_type"] == "audio"]
    check(len(a) == int(audio), streams)
    check((v["width"], v["height"]) == (1280, 720), v)
    if seconds:
        count = int(v["nb_read_frames"])
        check(v["codec_name"] == "mjpeg" and 2 <= count <= 30 * seconds, v)
        check(float(info["format"]["duration"]) == seconds, info["format"])
        for step in ("Readback", "Encode"):
            total, worst = stats["Total" + step], stats["Max" + step]
            check(0 < worst <= total <= count * worst, (step, stats))
        check(stats["Peak"] <= 35, stats)
        if audio:
            # Reject silent gaps beyond one device callback at Stop.
            check(stats["SilentSamples"] <= 1024, stats)
        check(stats["Duration"] == seconds * 10**9 and stats["Frames"] == count, stats)
        check(stats["Dropped"] == 30 * seconds - count and stats["Peak"] <= 35, stats)
        check(stats["Bytes"] == path.stat().st_size, stats)
        print(json.dumps(dict(file=path.name, bytes=path.stat().st_size,
                              frames=count, missed=30 * seconds - count, seconds=seconds)), flush=True)
    else:
        check(v["codec_name"] == "png", v)
    decode = ["ffmpeg", "-v", "error", "-xerror", "-nostdin", "-threads", "2", "-i", path]
    subprocess.run([*decode, "-map", "0", "-f", "null", "-"], check=True)
    if audio:
        rate = int(a[0]["sample_rate"])
        check(a[0]["channels"] == 2 and a[0]["codec_name"] == "pcm_s16le", a)
        samples = subprocess.check_output([*decode, "-map", "0:a:0", "-f", "s16le", "-"])
        check(len(samples) == rate * seconds * 4, len(samples))
        peak = max(abs(n) for n, in struct.iter_unpack("<h", samples))
        check(peak > 40, "silent game mix")
        print(json.dumps(dict(samples=len(samples)//4, rate=rate, peak=peak)), flush=True)


def exercise(game, out, seconds):
    for name, sound in [("watch", True), ("silent", False)]:
        path = out / (name + ".mkv")
        duration = seconds if sound else 2
        frames, stats = measure(game, 0, "--record", str(path), "--record-seconds", str(duration),
                                "--record-fps", "30", *([] if sound else ["--record-no-audio"]))
        probe(path, sound, duration, stats)
        if sound:
            check(frames <= 65 * (duration + 1), "60 Hz frame limit did not apply")
            measure(game, frames)
    shot = out / "still.png"
    _, still = measure(game, 0, "--record", str(shot))
    probe(shot, False, 0, still)
    before = hashlib.sha256(shot.read_bytes()).digest()
    error = measure(game, 0, "--record", str(shot), fail=True)
    check(b"file already exists" in error, error)
    check(before == hashlib.sha256(shot.read_bytes()).digest(), "overwrote snapshot")
    check(sorted(p.name for p in out.iterdir()) == ["silent.mkv", "still.png", "watch.mkv"], "staging leak")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("bundle", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--seconds", type=int, default=10)
    args = parser.parse_args()
    check(2 <= args.seconds <= 120, "choose 2 to 120 seconds")
    dest = args.out.resolve()
    bundle = args.bundle.resolve(strict=True)
    check(not dest.is_relative_to(bundle), "keep results outside the game")
    dest.mkdir(parents=True)
    with tempfile.TemporaryDirectory(prefix="aego-record-") as root:
        root = Path(root)
        game = shutil.copytree(bundle, root / "game") / "last-signal"
        home = root / "home"
        home.mkdir()
        os.environ.update(HOME=str(home), XDG_CONFIG_HOME=str(home / "config"),
                          XDG_DATA_HOME=str(home / "share"), XDG_CACHE_HOME=str(home / "cache"),
                          SDL_AUDIODRIVER="dummy")
        os.chdir(root)
        exercise(game, dest, args.seconds)
