# Contributing

## Build and run

```sh
bash tools/bootstrap-native.sh
make cli
[ -d examples/platformer ] || make platformer-sandbox
.cache/bin/aego edit examples/platformer
```

`make res` regenerates icons, previews and ES shaders; `make golden-update` rewrites golden images after an intended UI change.

## Check levels

| Level | When | Command |
|---|---|---|
| 1 | after a Go edit | `make quick`: build and short tests selected from the current host's Go dependency graph |
| 2 | before a commit | `make affected`, plus `make check-camera`, `check-audio`, `check-gameplay`, `check-mutate`, `check-editor`, `check-web` or `check-docs` for the areas you touched, and `make golden` after UI changes |
| 3 | before a push or a tag | `make ci` |

`tools/affected.sh [base]` lists host Go packages (default base `origin/master`, uncommitted files included). It rejects non-Go changes, nested modules, deleted packages, shallow checkouts and incomplete dependency graphs instead of silently reporting success. It does not cover other platforms, build tags, browsers or asset-specific gates; run the relevant checks and the full `make ci` in a protected snapshot. Gitea runs all prerequisites of `make ci` across two required jobs.

On Linux x86-64, `make test-update` installs a temporary CLI under a user path containing spaces and Cyrillic text. It checks the signed update, rejects an altered manifest and restores the previous version after an interrupted launch. To exercise the actual previous updater, set `AEGO_PREVIOUS_SOURCE` to the absolute path of a clean, bootstrapped v0.15.1 source tree. Both builds use a temporary test key and a loopback server. The AppImage test here checks replacement of the executable. Test the packaged image separately.

`make ci-fast` checks CI scripts, web policies, demo fixtures, Try project ZIPs, clocks and noise. In Gitea the `fast` job runs alongside `checks` and the Linux build with a 10-minute timeout. For one focused set, use `make ci-suite SUITE=integration-race`, `studio-core`, `component-try`, `gl`, `web`, `web-gpu`, `web-materials`, `web-lighting`, `web-particles`, `stage12-release`, `remote-examples`, `editor`, `nonative`, `lint`, `depcheck` or `infra`. Some suites generate files and must run in a protected snapshot. Use `make ci-full` for the full `make ci` suite.

To measure local feedback, use `python3 -B tools/ci/developer_capture.py --only S16-L09 --measurement cycle OUTPUT` from a clean Linux checkout with full Git history. If `git rev-parse --is-shallow-repository` prints `true`, run `git fetch --unshallow` first. The change planner needs the history to find the merge base.

The runner creates a disposable clone and an empty Go build cache. It runs `make ci-fast` three times, checks incomplete batches, then tests a change to the sandbox laser and a change to the shared schema. The schema edit must select full CI. The local probe runs just the schema package for that edit. See `feedback.json` for timing and selection details. Server timings and the audit of skipped tests have separate results.

On pushes to master, the Linux build on Gitea measures the same cycle in
parallel with the full regression. The checks job reads the test events and
the allocation log produced by that regression. It saves the audit under
`aego-full-ci-…/skips`. GitHub Native runs the measurements and a targeted
integration check on its Linux runner. Download `feedback-<run>-<attempt>`
from each server to compare timings. Each observation includes its run URL.
A completed audit can still contain individual unverified tests.

The Linux build job runs `make ci-web-exports` after the feedback measurements.
It benchmarks the historical games and tests platformer, top-down and noise
exports in isolated browser sessions. The checks job runs `make ci-regression`,
including the site build, Studio and component Try. Both jobs check the
working tree at the end. Run `make ci` to reproduce both groups together.

The Gitea checks job uses two workers for the eight integration groups under
the race detector. Each group has its own temporary directory and 30-minute
timeout. To reproduce it locally, use
`AEGO_RACE_WORKERS=2 make test-race-integration`. The summary records wall
time and individual group durations. Allocation measurements run separately.

The integration report lists each known skip as `UNVERIFIED` with its prerequisite. New skips, missing groups and incomplete subtests fail the run. Use `make test-integration-perf` for allocation measurements and rewind timing outside the race detector.

Use `make ci-suite SUITE=editor-race` to repeat the editor tests under the race
detector. The log shows test starts and finishes, with goroutine, heap, stack
and GC counters every 30 seconds. One minute before timeout, it prints a bounded
stack snapshot. Match the last unfinished test to its waiting functions before
investigating a stalled input queue, graphics call or lock.

### Focused developer checks

Run these from the repository root. Each command uses fresh test results. Go can reuse compiled packages.

| Command | Coverage |
|---|---|
| `make ci-suite SUITE=debugger` | Step through signals and coroutines, select callers and variables in Code, inspect the stopped game from the CLI and editor bridge |
| `make ci-suite SUITE=replay` | Restore a script and a two-portal Play recording in a fresh process, check the Code picker, progress isolation, music and invalid input, and replay external results |
| `make ci-suite SUITE=scenarios` | Run scenarios and script tests with unsaved changes, compare image regions and follow results in Code |
| `make ci-suite SUITE=migration` | Review, interrupt, restore and retry an upgrade on temporary projects |
| `make ci-suite SUITE=packages` | Check references, install chapters, resume downloads and roll back content |
| `make ci-suite SUITE=web-ranges` | Verify startup ranges and the offline catalog, then run the package bridge in Go WASM under Node |
| `make ci-suite SUITE=installers` | Exercise the Linux updater and installer fixtures, including the interrupted launch described above |

Use a fresh directory to record debugger input, coroutine steps, nested profiler calls and private report handling on the current worktree. The capture writes the complete plan before testing and keeps the untouched variants marked `NOT_RUN`. Each recorded observation names its Go test and links to the corresponding log. Several assertions can share one test process and duration.

```sh
python3 -B tools/ci/developer_capture.py .cache/developer-run
python3 -B tools/ci/developer_acceptance.py check .cache/developer-run/results.jsonl
```

To combine two runs from the same checkout, select different cases for each run.
Keep the report private. It contains the logs referenced by each attempt.

```sh
python3 -B tools/ci/developer_capture.py --only S16-B01 .cache/steps
python3 -B tools/ci/developer_capture.py --only S16-B02 .cache/callbacks
python3 -B tools/ci/developer_report.py collect .cache/report .cache/steps .cache/callbacks
python3 -B tools/ci/developer_report.py verify .cache/report
```

Open `README.md` for counts by case and `open.jsonl` for outstanding variants.
Move the whole directory to keep the links intact. Verification checks the
included plan, file hashes, observations and totals. To check completion against
the checkout, run `developer_acceptance.py check` on the merged `results.jsonl`.
For retries use `--resume "reason"` on the original capture. The collector
rejects overlapping runs so a later result cannot hide an earlier failure.

For final verification, combine the Linux captures with the Windows and both
macOS desktop artifacts and the feedback results from each service. The Linux
desktop job overlaps local Linux tests. Select one source for each case.
Once only the four S16-L10 entries remain open, use both run IDs from the
same master commit. This command needs Linux, Bubblewrap and read access to
the GitHub API through `gh`.

```sh
python3 -B tools/ci/developer_candidate.py .cache/report .cache/verified \
  --gitea "$GITEA_RUN_ID" --github "$GITHUB_RUN_ID"
```

The command checks master on both services, the required jobs, the attempt
that produced each timing and the report contents. It reopens the result
without network or checkout access under a Unicode directory name.
The verified directory appears only after the second read succeeds.

GitHub Native runs the desktop matrix on each `master` host. Windows and
Intel macOS have separate delivery jobs so packaging can run in parallel.
A failed delivery job can be retried without rebuilding the installer. For example,
`python3 -B tools/ci/developer_capture.py --desktop macos-arm64 OUTPUT` on
Apple silicon checks telemetry consent, exports, package delivery and upgrades.
Use a full clone with the prepared native libraries. Other host names are
`macos-amd64`, `windows-amd64` and `linux-amd64`. Add `--only S16-K07` to
isolate recovery after an interrupted upgrade. The host must match the target.
Keep results from browser runs and cross-platform preflight checks separate.

Windows and macOS run L07 on a fresh GitHub-hosted machine. These checks
install local packages, open a project, upgrade from 0.15.1, restore it and
compare the project on disk. Windows also runs the uninstaller and checks
the registry and shortcuts after an interrupted update. macOS verifies the
architecture and signature of the app from both the ZIP and the mounted
disk image. The log records Gatekeeper’s decision. These package tests
use a temporary update key. Run Linux L07 separately with the pinned
AppImage tools described below.

To verify the historical baseline from a clean clone with full history, use
`--only S16-A01,S16-A02,S16-A03 --audit SOURCE REPORTS`. Supply the original
workspace with the frozen `.cache/stage16/base` records and the unpacked 14/15
report directory. The audit compares the release, archived remote refs, UI
changes and current commit. It checks private file hashes before and after a
headless test and build in the clone. Keep these inputs local. The report lists
counts and experiment IDs and separates owner acceptance from executed tests.

Use `--only S16-A08,S16-A09` to compare Release builds and check input fingerprints. The size check needs the source commit tagged `v0.15.1` and Chromium. It builds each player twice to attribute function sizes, once with names and once stripped. The gzip budget applies to the stripped player. The HTTP check records the full body bytes served through the first five frames, then another 30 frames with the right arrow held. The independent import check edits a texture, its filter and the window title in a temporary project, restoring the original build identity after each change.

On Linux amd64, `--only S16-L06` builds two versions of each game in Development and Release. It needs Xvfb, xdotool, Chromium and Firefox. The runner checks the renderer, network requests, cache hits and tab visibility in fresh browser profiles. For desktop exports it starts the SDL player from a separate working directory, hides and restores its window, and checks frame traces. Development uses loose files. Release downloads the catalog from a local server and resumes an interrupted update. Both profile checks must pass for each result.

Use `--only S16-L07` on Linux amd64 to try the archive and AppImage with fresh and existing profiles. Supply the pinned `APPIMAGETOOL` and `APPIMAGE_RUNTIME` from `tools/release/appimage.sh`. The test builds 0.15.1 and the current CLI, starts the editor on a private X display, checks a damaged manifest and rolls back through a loopback server. It generates a temporary update key and leaves the installed editor alone.

Use `--only S16-L08 --measurement sizes` to compare the two builds over HTTP. The demo and Playground each have an 8 MiB gzip limit. The main Try module has a 10 MiB limit. The dialogue runtime and audio mixer appear separately in the log. Each download must decompress to the exact WASM file in the build. Selecting A08 and L08 together shares one web build per revision.

For the Linux measurements, start from a clean clone with the 0.15.1 commit and a prepared Go cache. Run each command with a fresh output directory.

| Options | What to check |
|---|---|
| `--only S16-L08 --measurement pairs` | Run six alternating pairs on an idle Linux host. Both builds read the same platformer and input recording. Compare 2,000 scripted nodes and 360 seeks across 3,600 frames. The log includes profiler costs, dropped events, allocations, peak RSS and first-page timings for the debugger and asset graph. |
| `--only S16-L08 --measurement lifecycle-100` | Compare 100 Play sessions on both versions. On the current version also attach the debugger, reopen crash reports and load a chapter repeatedly. Compare the heap, goroutines and open files every 25 cycles. |
| `--only S16-L08 --measurement studio` | Build both versions of Studio, check the files over local HTTPS and restore an unsaved sprite after reloading Chromium and Firefox. |

Studio requires Bubblewrap, OpenSSL, certutil and Playwright. Set `ARTSTUDIO_PYTHON` to the prepared Python interpreter. Use `ARTSTUDIO_CHROMIUM_EXECUTABLE` and `ARTSTUDIO_FIREFOX_EXECUTABLE` for browsers installed outside Playwright. Each run uses a private network namespace with only loopback. Certificate trust is confined to temporary browser profiles and the test process.

Use `--only S16-L02` to replay the stable platformer, Signal Station and the top-down game in English and Russian at 30, 60 and 144 FPS. The launcher also creates an empty project and opens the older 2D template. Both are moved after export. The check replays the same scenario at the new path and starts the exported player without the original directory. Prepare the native toolchain and SDL first.

For browser error reports, consent and native diagnostic providers, use
`--only S16-D09,S16-D10`. The Linux amd64 check uses a C compiler, GNU objcopy
and GDB to stop a private test process and inspect its temporary core file.
It checks process and symbol matching without changing the system crash policy.
The raw file never enters the report.

For a focused run, pass `--only S16-I01,S16-I06` to capture profile and Release checks available on this host. An unknown case or a missing local runner stops the command. The full plan still lists every untested platform and scenario.

For the old command line, use `--only S16-I02`. The checkout must include the commit tagged `v0.15.1` and the prepared SDL3 library for the host. The test builds both CLIs once. It creates six projects with the previous version, exports them with the current version and runs each game with two different player profiles. A damaged settings file in the temporary home identifies which profile the game read.

After an interruption, add `--resume "reason for retry"` to the capture command with the same directory and flags. Each completed group has a checkpoint. The runner verifies its evidence, the plan, source fingerprint and environment before skipping passed variants. Retries keep the earlier attempts. Use a fresh directory after editing sources.

The first command checks the selected fixtures. The second validates every planned variant and returns a nonzero status while any are outstanding. The Go WASM tests run under Node. Browser checks have separate results.

The browser check needs a real Web export built with `--split-levels`. With the prepared browser dependencies, run `node tools/websmoke/offline.mjs /path/to/release` to check offline startup from an isolated origin.

### File compatibility

Run `go test -tags aego_nonative -run 'Formats$|TestBackupBeforeTypeAnnotations' ./engine ./editor/core/play ./project ./project/diagnostics ./runtime/bundle ./vfs/pakfs ./app/projects/upgrade` after a format change.

Keep the old files under each package’s `testdata` intact. The package and two manifests came from the v0.15.1 writers. The version 1 world snapshot and Play recording came from commit `d0995272`. Write new files with the current implementation and check the restored state. Test damage and an unsupported version separately. A rejected read must leave the destination unchanged. A migration must still be able to restore an older backup.

## Rules for engine code

- **Modules talk through contracts.** A module never imports another module: shared types and services live in `contracts/` (`physics2d`, `camera2d`, `scriptcall`, `signals`, `debugdraw`, …). `tools/depcheck` enforces the import rules; an exception goes into `tools/depcheck/exceptions.txt` with its file and reason.
- **Kernel stays neutral.** Kernel, editor and `sdk` never name a built-in module, its components or its diagnostic codes in string literals; names come from the module catalog.
- **Every component has a Try it scene.** It lives at `res/docs/try/<Component>.aescene` (with `<Component>.aes` and prefabs next to it when needed), shows the component's own effect and runs without warnings; `aego docs check` fails without it.
- **Internal state is not a component.** Controller state lives in unexported fields of the component it belongs to or in a world service. A component that exists only to carry state for a service is registered `Hidden`: it is not in Create, Add Component, Try it or the docs.
- **Requirements add, they do not block.** Declare `Requires`; Add Component, `scene add-comp`, Paste and presets add the missing components in the same undo step.
- **Every diagnostic code has a page with an example.** Component codes (`CAM`, `AUD`, `GMP`, `PHY`, …) also have an example scene that produces the code; `aego docs check` fails without one. Asset codes say `scope: asset`, codes that only an edit during Play produces say `scope: play`.
- **Nodes are labelled, not pathed.** UI shows nodes with `props.NodeLabel` (icon and name, the path in the tooltip).
- **Editor edits go through history.** Every edit is a history command, normally `commands.Mutation`, so Undo, the Play changes diff and agents see it.
- **Hot paths do not allocate.** Systems, mixers and controllers allocate nothing per frame; add `testing.AllocsPerRun` checks and a benchmark next to new hot code.

## Commits

One commit per sub-stage, named `Stage <n><x>: <what>`; decisions go into `ARCHITECTURE.md` as `D<number>` in the same commit.
