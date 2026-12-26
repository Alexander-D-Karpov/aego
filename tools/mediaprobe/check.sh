#!/usr/bin/env bash
# Use the checkout's existing Playwright setup and external FFmpeg for interoperability checks.
set -euo pipefail
cd "$(dirname "$0")/../.."
mkdir -p .cache
out=$(mktemp -d "$PWD/.cache/media.XXXXXXXX")
echo "$out"
go version
AEGO_RECORDING_PROBE="$out/clock.mkv" go test -count=1 ./format/capture
python3 -B tools/mediaprobe/verify_capture.py "$out/clock.mkv"
GOOS=js GOARCH=wasm go test -exec="env -i PATH='$PATH' GOMAXPROCS=1 '$(go env GOROOT)/lib/wasm/go_js_wasm_exec'" -count=1 ./format/capture
ffmpeg -version | sed -n '1p'
ffmpeg -v error -nostdin -threads 1 \
  -f lavfi -i 'testsrc=size=160x90:rate=30:duration=1' \
  -f lavfi -i 'aevalsrc=if(eq(n\,4800)\,0.8\,0):s=48000:d=1' \
  -ac 2 -c:v mjpeg -pix_fmt yuvj420p -q:v 3 -threads 1 -c:a pcm_s16le "$out/independent.mkv"
ffmpeg -v error -nostdin -threads 1 -i "$out/independent.mkv" \
  -c:v libvpx -pix_fmt yuv420p -threads 1 -c:a libopus "$out/independent.webm"

go test -count=1 ./format/matroska
go run ./tools/mediaprobe "$out/independent.mkv" "$out/native.mkv"
AEGO_TEST_MOVIE="$out/independent.mkv" go test -count=1 -tags aego_gltest -v -run '^TestMovieTextureAndAudio$' ./tools/mediaprobe | tee "$out/playback.log"
grep -q '^--- PASS: TestMovieTextureAndAudio ' "$out/playback.log"

ffmpeg -v error -nostdin -threads 1 -i "$out/native.mkv" -map 0:a:0 -c:a pcm_s16le -f s16le "$out/samples.bin"
ffprobe -v error -count_frames -show_streams -show_format -of json "$out/native.mkv" > "$out/metadata.json"
python3 - "$out" <<'PY'
import json,struct,sys
from pathlib import Path
d = Path(sys.argv[1])
meta = json.loads((d/"metadata.json").read_text())
streams = {s["codec_type"]: s for s in meta["streams"]}
v, a = streams["video"], streams["audio"]
assert (v["codec_name"],v["width"],v["height"],int(v["nb_read_frames"])) == ("mjpeg",160,90,30)
assert (a["codec_name"],a["channels"],int(a["sample_rate"])) == ("pcm_s16le",2,48000)
assert float(meta["format"]["duration"]) == 1
pcm = (d/"samples.bin").read_bytes()
assert len(pcm) == 48000 * 4
assert [i for i, (x,y) in enumerate(struct.iter_unpack("<hh",pcm)) if x or y] == [4800]
left, right = struct.unpack_from("<hh",pcm,4800*4)
assert left == right > 1000
PY
GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o "$out/movie.wasm" ./tools/mediaprobe
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/"
node tools/websmoke/media-probe.mjs "$out" | tee "$out/browsers.jsonl"
for name in chromium firefox; do
  if test -s "$out/$name.webm"; then
    ffprobe -v error -count_frames -show_streams -show_format -of json "$out/$name.webm" > "$out/$name.json"
  fi
done
