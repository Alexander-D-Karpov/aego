"""Decode the station clock fixture independently with FFmpeg and check the A/V timing."""

import json
import struct
import subprocess
import sys
from fractions import Fraction
from pathlib import Path


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def verify(path):
    probe = json.loads(subprocess.check_output([
        "ffprobe", "-v", "error", "-show_streams", "-show_format", "-show_packets",
        "-show_entries", "stream=index,codec_name,channels,sample_rate,width,height,time_base:format=duration:packet=stream_index,pts",
        "-of", "json", str(path),
    ]))
    video, audio = probe["streams"]
    require(video["codec_name"] == "mjpeg" and (video["width"], video["height"]) == (160, 90), "video format")
    require(audio["codec_name"] == "pcm_s16le" and audio["sample_rate"] == "48000" and audio["channels"] == 2, "PCM format")
    require(Fraction(probe["format"]["duration"]) == 10, "recording duration")
    for stream in (video, audio):
        times = [p["pts"] * Fraction(stream["time_base"]) for p in probe["packets"] if p["stream_index"] == stream["index"]]
        require(len(times) == 300, "packet count")
        for index, timestamp in enumerate(times):
            require(abs(timestamp - Fraction(index, 30)) <= Fraction(1, 1_000_000_000), f"unexpected PTS at {index}")
    cmd = ["ffmpeg", "-v", "error", "-nostdin", "-threads", "1", "-i", str(path)]
    pictures = subprocess.check_output(cmd + ["-map", "0:v", "-threads", "1", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-f", "rawvideo", "-"])
    samples = subprocess.check_output(cmd + ["-map", "0:a", "-f", "s16le", "-"])
    require(len(samples) == 480000 * 4, "PCM duration")
    pulses = {i: pair for i, pair in enumerate(struct.iter_unpack("<hh", samples)) if pair != (0, 0)}
    require(pulses == {s * 48000: (18200, -15400) for s in (1, 5, 9)}, "missing or doubled pulses")
    stride = 160 * 90 * 3
    require(len(pictures) == 300 * stride, "picture count")
    for index in range(300):
        pic = memoryview(pictures)[index * stride: (index + 1) * stride]
        decoded = sum(1 << i for i in range(9) if pic[3 * (160 * 14 + 14 + 16 * i)] > 128)
        require(decoded == index, f"frame index {decoded} at {index}")
        require(pic[3 * (160 * 82 + 99) + 1] > 112, "orientation")
        require((pic[3 * (160 * 44 + 80)] > 200) == (index * 1600 in pulses), f"flash mismatch at {index}")
    print("FFmpeg verified 300 pictures, 480000 stereo frames and pulses at 1, 5 and 9 s")


if __name__ == "__main__":
    verify(Path(sys.argv[1]))
