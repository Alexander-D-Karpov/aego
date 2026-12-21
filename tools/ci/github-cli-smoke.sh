#!/usr/bin/env bash
set -euo pipefail

root="$PWD/.cache/github-ci"
mkdir -p "$root/bin"
exe="$root/bin/aego"
if [[ "$(go env GOOS)" == windows ]]; then exe="$exe.exe"; fi
go build -trimpath -o "$exe" ./cmd/aego
"$exe" version
"$exe" new "$root/project"
"$exe" import "$root/project"
"$exe" check "$root/project"
"$exe" run "$root/project" --headless --frames 60
"$exe" check examples/platformer-stable
"$exe" run examples/platformer-stable --headless --frames 120
"$exe" check examples/ui-coop
"$exe" scene run --project examples/ui-coop --ui station --frames 200 --json
go test -v -count=1 ./engine/settings ./render/text/shaped -run '^Test(ProfileAtomicEditing|PortableTextAndBreaks)$'
if [[ "$(go env GOOS)" == linux && -z "${DISPLAY:-}" ]]; then
    export SDL_VIDEODRIVER=offscreen
fi
go run -tags aego_gltest ./tools/ci/windowcheck
python_cmd=(python3)
if [[ "$(go env GOOS)" == windows ]]; then python_cmd=(py -3); fi
"${python_cmd[@]}" -B tools/ci/story_platform.py "$exe" "$root/logs/story" --logs-only
