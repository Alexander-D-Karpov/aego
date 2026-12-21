"""Decode the station clock fixture independently with FFmpeg and check the A/V timing."""

import hashlib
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
        "-show_entries", "stream=index,codec_name,channels,sample_rate,width,height,pix_fmt,time_base:format=duration,format_name:packet=stream_index,pts",
        "-of", "json", str(path),
    ]))
    video, audio = probe["streams"]
    require("matroska" in probe["format"]["format_name"].split(","), "container")
    require(video["pix_fmt"] == "yuvj420p", "JPEG pixel format")
    require(video["time_base"] == audio["time_base"] == "1/1000000000", "time base")
    require(video["codec_name"] == "mjpeg" and (video["width"], video["height"]) == (160, 90), "video format")
    require(audio["codec_name"] == "pcm_s16le" and audio["sample_rate"] == "48000" and audio["channels"] == 2, "PCM format")
    require(Fraction(probe["format"]["duration"]) == 10, "recording duration")
    max_error = Fraction(0)
    packet_times = []
    for stream in (video, audio):
        times = [p["pts"] * Fraction(stream["time_base"]) for p in probe["packets"] if p["stream_index"] == stream["index"]]
        require(len(times) == 300, "packet count")
        packet_times.append(times)
        for index, timestamp in enumerate(times):
            error = abs(timestamp - Fraction(index, 30))
            require(error <= Fraction(1, 1_000_000_000), f"unexpected PTS at {index}")
            max_error = max(max_error, error)
    video_times, audio_times = packet_times
    max_drift = max(abs(a - v) for a, v in zip(audio_times, video_times, strict=True))
    require(max_drift <= Fraction(1, 10**9), "audio and picture diverged")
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
        for x in range(160):
            distance = x - (index % 144 + 4)
            if distance not in (-1, 0, 9, 10):
                require((pic[3 * (160 * 63 + x) + 2] > 160) == (0 <= distance < 10),
                        f"moving bar at {index}, x={x}")
        require((pic[3 * (160 * 44 + 80)] > 200) == (index * 1600 in pulses), f"flash mismatch at {index}")
    def version(tool):
        return subprocess.check_output([tool, "-version"], text=True).splitlines()[0]
    return dict(ffmpeg=version("ffmpeg"), ffprobe=version("ffprobe"),
                sha256=hashlib.sha256(path.read_bytes()).hexdigest(), frames=len(pictures) // stride,
                stereo_frames=len(samples) // 4, pulses=list(pulses), max_pts_error_ns=str(max_error * 10**9),
                first_pts=int(video_times[0] * 10**9), last_pts=int(video_times[-1] * 10**9),
                last_audio_pts=int(audio_times[-1] * 10**9), drift_ns=int(max_drift * 10**9), time_base=video["time_base"],
                width=video["width"], height=video["height"], pixel_format=video["pix_fmt"],
                video=video["codec_name"], audio=audio["codec_name"], channels=audio["channels"],
                sample_rate=int(audio["sample_rate"]), padding=len(samples) // 4 - 480000)


if __name__ == "__main__":
    print(json.dumps(verify(Path(sys.argv[1])), sort_keys=True))
