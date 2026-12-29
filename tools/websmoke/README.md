# Browser checks

Run these scripts from `tools/websmoke` after `npm ci`. Set `CHROMIUM` to an installed Chromium executable. The existing `make web-smoke` builds the site and runs the playground, runtime demo, Try, audio, theme and runtime benchmark gates. Tests do not publish the site.

## Build profiles

From the repository root, check one exported project with the installed browsers.
The command below uses a private X server on Linux.

```sh
AEGO_WEB_BROTLI=off SDL_AUDIO_DRIVER=dummy SDL_AUDIODRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 \
  sh tools/websmoke/private-xvfb.sh go test -tags aego_export_smoke -count=1 -timeout=15m \
  -v -run '^TestBrowserProfiles$/^topdown$/^development$' ./app/export
```

Set `AEGO_EPISODE_CASE=firefox/canvas2d` for a quick rerun. The acceptance
runner clears this filter and requires both renderers in both browsers.
It serves only the exported folder, moves the source project out of reach
and checks the startup scene, player settings directory and actual build mode.
Server and Mobile are preflight checks. The Development player also runs at
both screen sizes reported by the Mobile check.

Run `python3 -B tools/ci/developer_capture.py --only S16-I01,S16-I06,S16-I08 OUTPUT`
on a clean checkout for the complete profile, Release and size checks.
Use a new output directory outside the checkout. To retry unfinished groups on
the same revision, repeat the command with `--resume "reason for retry"`.

## Browser diagnostics

Run `AEGO_CI_PREPARED=1 make web-diagnostics-check` to test the Release
player with WebAssembly enabled and disabled. A controlled failure after
the first few frames checks that the error screen returns and the downloaded
JSON matches the preview. The consent check runs Go tests in WebAssembly
with a test receiver and rejects any unexpected network requests.

## Streaming and video

Run `AEGO_CI_PREPARED=1 make web-episode-check` from the repository root.
It builds one player for eight Last Signal exports. The single-scene game starts the
archive film. The two-scene game has no video. The complete game keeps the yard
and Night watch chapters on demand. A fourth edition omits Night watch.
The test opens a real Night watch save in that edition, attempts to overwrite
it and checks the warning and original bytes. It also installs the full game
in two tabs, disconnects the server and restores an evicted cache without
clearing the save. Each edition runs with a single package and a split
catalog, over full responses and byte ranges, on cold and warm loads. The test
compares overlapping reads against each original file and checks the aggregate
startup limits. Set `AEGO_EPISODE_CASE=firefox/webgl2` or another browser and
backend pair listed below for a local rerun.

## Older games

Run `AEGO_CI_PREPARED=1 make web-compatibility-check` from a checkout with
the previous release in its Git history. The test builds the older export
tool in a temporary directory, keeps its loose and packed game data, then
replaces the web player with the current one. The same Save and Load actions
run on those games and a new split export after the sources are moved away.

## Offline updates

Run `AEGO_CI_PREPARED=1 make web-update-check`. The same local URL serves
three Last Signal exports in succession. Start without Night watch, install
it, change the antenna image, then return to the base game. The check reads a
voice recording across the update and compares the new files with a separate
clean installation. It also cancels one of two concurrent reads and reports
archive bytes received with and without HTTP range support.

Use `make web-update-reject-check` to serve another app, changed scripts,
a conflicting path, a bad size and corrupted archives at the same address.
After each rejection the original copy must still start without the server.

Run `make web-update-restart-check` to interrupt the download, verification,
activation and first launch. Each check closes the browser and reopens its
temporary profile with the server disconnected. The verification test pauses
a copy of the service worker just before it writes the catalog. The launch
test interrupts WebAssembly startup. Both versions must load the original save.
Set `AEGO_EPISODE_CASE` to rerun a single browser and renderer.

## HTTP delivery

Run `AEGO_CI_PREPARED=1 make web-delivery-check` from the repository root.
The local server returns partial archives, changed validators, truncated bodies
and errors while a released game keeps running. A second origin exercises CORS.
The quota check overrides the reported free space in a fresh installer tab.
It never fills the host disk. The runner checks the active generation and
reads original bytes again before reporting a successful batch.

## Offline Web exports

Use an unpacked Web export built with `--release --split-levels --start-muted`.
Pass a second directory to cover the Development player. On a prepared Linux runner use

```sh
AEGO_CI_PREPARED=1 make web-offline-check OFFLINE_RELEASE=/path/to/release OFFLINE_DEVELOPMENT=/path/to/development
```

Chromium and Firefox run on an isolated display with WebGL2 and Canvas 2D.
The test interrupts the first installation, serves damaged bytes, races two tabs,
cuts the local HTTP connection, verifies package ranges, reloads the offline game,
evicts browser storage and repairs the same version. Set `AEGO_OFFLINE_CASE` to
`chromium/webgl2`, `chromium/canvas2d`, `firefox/webgl2` or `firefox/canvas2d` for a targeted rerun.

## Platformer portals and component audio

Serve a development web export of `examples/platformer-stable` over local HTTP. From the
repository root, run the following with the address of that export.

```sh
sh tools/websmoke/private-xvfb.sh node tools/websmoke/platformer-portal.mjs http://127.0.0.1:8000/
```

Chromium and Firefox open the cavern, cross it using keyboard input, enter the
return portal and check the active scene and draw counter. The editor transition
from the first level into the cavern is covered by
`TestPlatformerPortalKeepsKeyboardAndCamera`.

Run the sound component checks against a generated documentation site with
`node tools/websmoke/try.mjs --audio-only=true --site=/path/to/site`. The runner
measures the browser mixer output while editing the source, listener and zone.

Run the Lifetime keyboard check with
`node tools/websmoke/try.mjs --lifetime-only=true --site=/path/to/site`.
It presses P in Game View and reads the timer before and after a game pause
with each clock domain.

## Material contract and exported game

`make web-materials` builds the prepared-material fixture and checks actual WebGL2 rendering, typed overrides, source-over/Additive alpha, variants, sampler and block bindings, reload, resource counts and context loss during a pending reload. Missing WebGL2 is a failure, not a successful skip. The JSON states whether `KHR_parallel_shader_compile` is available; an absent extension does not prove the extension-supported path.

To run an already built fixture in two browsers sequentially:

```sh
node materials.mjs --site=../../.cache/web-materials --browsers=chromium,firefox --report=../../.cache/web-materials/report.json
```

`FIREFOX` selects a Firefox executable. Some Linux software-rendered Firefox installations require a display, for example `xvfb-run -a node ...`. `PLAYWRIGHT_MODULE` may select an explicitly installed compatible Playwright module; browser and driver versions are included in the reports.

To verify a completed `examples/materials` web export:

```sh
node export-materials.mjs --root=../../.cache/export-materials-web --browsers=chromium,firefox --report=../../.cache/export-materials-web.json
```

The runner serves only that export directory over local static HTTP. It checks real frames and visible Flash/Dissolve changes, dispatches an actual `WEBGL_lose_context` loss and waits for restoration, then checks animation again. It also rejects requests outside the prepared export files. Captured images are compared in memory; the report contains hashes, counts, versions, failures and the export hash.

## Optional after-only traffic measurements

The normal runtime benchmark records engine bridge counters and an allocation profile. Use the existing gate, without changing its limits:

```sh
node bench.mjs --site=../../site --replay=../../tests/integration/testdata/platformer_run.aeinput --out=../../.cache/web-bench.json --baseline=../../.cache/web-bench.base.json --browsers=chromium --runs=1 --gate
```

The playground and Try runners can additionally intercept WebGL2 calls before wasm initialization:

```sh
node smoke.mjs --site=../../site --traffic=true --report=../../.cache/web-playground-traffic.json
node try.mjs --site=../../site --traffic=true --report=../../.cache/web-try-traffic.json
```

The optional probe reports calls, timer-query calls, actual draw calls, buffer uploads and transferred buffer bytes per completed engine frame. Numeric `bufferData` allocation sizes are not counted as bytes transferred. All draws to that canvas, including presentation, are counted, so this may exceed the renderer's sprite draw count. It records frame-interval and callback-work quantiles; those timings include interception overhead and any host contention. These measurements have no implicit before baseline or frame-rate improvement claim. The optional probe adds no new performance threshold.

For a paired performance conclusion, retain the same browser, driver, build flags, scene, viewport, DPR, replay and measurement windows. Run software GPU workloads sequentially. Do not infer a before/after speedup from these three different profile scenes.

### Distinct benchmark workloads

The site platformer extends the floor at the checkpoint and includes the scout.
The recorded seed-42 walk passes the scout without starting a conversation.
The additional render work totals 80 draws over 600 frames. The reference in
`bench-site-scout-baseline.json` contains five Chromium runs from `a41d7653`
on an i7-1260P with SwiftShader at 1280×720 after 120 warm-up frames each.

| Required check | Workload | Reference |
| --- | --- | --- |
| `make ci` website export | Responsive HUD and scout | `bench-site-responsive-baseline.json` |
| `make web-bench-scout` | Fixed HUD and scout | `bench-site-scout-baseline.json` |
| `make web-bench-hud` | Site HUD at `812502ab` | `bench-site-hud-baseline.json` |
| `make web-bench-legacy-site` | Site before the HUD | `bench-site-demo-baseline.json` |
| `make web-bench-platformer` | Original platformer at `a46347e2` | `bench-platformer-head-baseline.json` |
| `make web-bench-stage12` | Archived Stage 12 fixture | Its original reference |

The progress bar now omits a rectangle hidden behind its track. The two
fixed layouts each upload 31,202 fewer buffer bytes over 600 frames.
Their `-progress-baseline.json` files supply the exact renderer counts
measured in five runs per layout. The original files still set the timing
and allocation budgets. The responsive layout has its own five measurements.
Use `WEB_PLATFORMER_BENCH_RUNS=5` to include timing in a historical check.

Run the GPU tests in sequence with dummy or muted audio. Historical exports
restore only tracked inputs in a temporary project. The four UI inputs in
`fixtures/platformer-scout.zip` restore the layout and prompts from `30e530c2`.
The separate `fixtures/platformer-hud.zip` restores the earlier scenes and HUD.
Both work in shallow checkouts. Each check validates the replay and project
hashes and the WASM and manifest bytes received by Chromium.

## Screenshot stability

Playground and Try canvas captures align only the CSS origin to a physical pixel. This avoids a fractional document position expanding an otherwise exact 351-pixel drawing buffer into a 352-pixel screenshot. The capture does not resize the canvas, resample its pixels or relax the image threshold.

The Try motion check first verifies that real keyboard input moves the player. Its final UI screenshot then uses an immediately reset and paused scene, with zero simulation frames and the declared initial player pose. This keeps camera follow and wall-clock physics out of the image comparison while preserving the input assertion. `try.mjs --shot=/absolute/path/candidate.png` saves that candidate for review without changing its reference.

Changes to reference images require review of the actual differences. The measurement options do not update goldens or budgets.

## Stage 12 standalone release checks

Run these commands from `tools/websmoke` against a fresh web release of `examples/platformer-stable`. Supply absolute output paths. Each run records the browser version, renderer, WASM and data manifest hashes and exits nonzero on failure. The finish check replays the canonical seed-42 input, observes the Player's actual checkpoint signal on tick 1811 and verifies its count at frame 2400. The restore case measures independent real WebGL loss, restoration, subsequent frames and PostFX execution.

```sh
node platformer-lighting.mjs --scenario=finish --root=/tmp/aego-release/web --out=/tmp/aego-release/check-finish
node platformer-lighting.mjs --scenario=restore --root=/tmp/aego-release/web --out=/tmp/aego-release/check-restore
sh release-visibility.sh --root=/tmp/aego-release/web --out=/tmp/aego-release/check-visibility
```

Visibility runs the normal wall clock in full headed Chromium and Firefox on a new Xvfb display. Install `xvfb-run`, `xauth` and `xdotool`, and use a full Chromium executable (a headless shell cannot test browser tabs). Browser-chrome shortcuts background the real game tab for at least two seconds. The report contains both trusted visibility events, simulation ticks, the resumed frame and the change in clamped time against the existing benchmark gate. Use separate output directories to retain each case.

For the separate topdown release run `node platformer-lighting.mjs --scenario=topdown --root=/tmp/aego-topdown/web --out=/tmp/aego-topdown/check`. It checks the exported module identity, rendered pixels, input events, ticking and draw submission. `TestTopdownExample` exercises collection, chase, damage and return to patrol in the integration runtime.

On desktop pass `--observe-checkpoint <node-id>` to the standalone game alongside `--headless --frames 2400 --seed 42 --replay <recording>` for a JSON summary of the count, last activating node and simulation tick. On web `?observeCheckpoint=<node-id>` enables the same read-only observation in `aegoGame.stats()`.

### Platformer PostFX timing

Run the unchanged demo smoke once against a private site with the candidate export under
`demo/`. Run timing probes separately from builds, CI and browser fixtures. For five
alternating on/off pairs on one immutable web release, use the following command
from the repository root. The result directory must be new.

```sh
python3 tools/websmoke/postfx-pair.py /path/to/export /path/to/new-results
```

Each probe uses seed 42 and the canonical platformer lighting replay, observes the
actual WASM and data manifest responses, verifies the player's camera stack setting,
warms up for 120 frames and measures 600 frame intervals without the frame limiter.
Each run records FPS and interval percentiles, GPU timing when available, scratch
acquisitions, physical passes and shadow-cache counters. The regular 26–32 FPS gate
still runs through `demo.mjs`. For the hardware series, add `--gpu=hard --expect-renderer=Iris`.

For all five particle-golden differences in one diagnostic run, pass
`--collect-all=true` to `particle-goldens.mjs`. It saves expected/actual/difference
images and returns a failing exit code if any original threshold fails.

For residual lighting measurements use `lighting-controls.py ENGINE CLI NEW_DIRECTORY`.
It clones only the canonical example, builds production, particles off, shadow
budget zero, unlit while retaining HDR resolve, and direct unlit using the same
game binary. Measure each with `bench.mjs --root=EXPORT --bool=render2d.postProcessing:0`
and the same replay, seed and interval window as the main pair. Send reports as
diagnostics. The genuine stock production export is the acceptance target.
For a separate pre- and post-mobile-tab observation, run `postfx-tab.mjs` with
the arguments for the demo smoke plus `--diagnose-tab=/path/to/tab.json`.

## Story lessons

Run `make story-try` to build the site once, exercise seven lessons in Chromium and Firefox on the English and Russian pages, and open the downloaded projects in the engine. The browser checks also run under `make web-smoke`. Use `node tools/websmoke/story.mjs site .cache/story-try` for an existing build. Then run `AEGO_STORY_DOWNLOADS="$PWD/.cache/story-try" go test -count=1 -tags aego_nonative,aego_story_downloads -run '^TestStoryBrowserDownloads$' ./tests/integration`. Each browser and locale gets a directory such as `firefox/ru/`. Each contains the original archive, seven edited archives with matching scenes, screenshots, two movies, a PNG and a JSON report per lesson. The parent directory holds the documentation build manifest and the tested WebAssembly module.
