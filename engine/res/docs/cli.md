---
id: cli
search_names: [export to browser, web export, build game, command line]
title: The aego command
group: ref-cli
order: 1
---

# The aego command

Project-oriented commands take the project directory as their first argument and look for `project.aego` upwards from the current directory when it is left out. Commands report errors with a non-zero status, so they can run in CI.

## aego examples

Manages local copies of data-only remote example projects without Git. `aego examples help` lists the operations. For example:

```text
aego examples clone --url https://example.org/example.json --approve-origin https://example.org
aego examples recent
aego examples reopen --id LOCAL_COPY_ID
aego examples check --id LOCAL_COPY_ID --approve-origin https://example.org
```

Cloning requires an explicitly approved exact HTTPS origin, checks the actual engine version and built-in modules, and verifies the manifest, archive, paths, sizes and SHA-256 hashes. `open` first reuses a local copy, including offline edits; `clone` creates a new copy; `check` reports updates without overwriting files. Results include the local directory and entry scene. These commands do not run the project or open the editor: invoke `aego edit <directory>` separately after reviewing the example. `link` and `inspect` only generate or parse a link; they do not register a protocol handler or grant trust.

The local store currently rejects writable Windows directories because its private-directory check does not yet validate Windows ACLs. Windows storage support is not yet available; link inspection remains data-only.

## aego new

Creates a project from a template or an engine example and checks it.

| Flag | Meaning |
|---|---|
| `--template empty\|2d\|2.5d\|3d` | starting contents, `2d` by default |
| `--module name` | module path of the scripts, the directory name by default |
| `--example name` | copy an engine example instead of a template |
| `--native` | add a native Go module under `native/` |
| `--engine dir` | engine source tree, needed for native projects and examples |

## aego edit

Opens the project in the editor. Without a project it opens the launcher. Native projects run under a supervisor that rebuilds and restarts the editor when Go code changes.

| Flag | Meaning |
|---|---|
| `--profile name` | player settings profile used by Play |
| `--debug` | verbose logging and GPU debug output |
| `--cpuprofile file` | write a CPU profile |
| `--hidden`, `--headless`, `--frames n` | for tests: hidden window, no window, stop after n frames |

## aego run

Imports assets and runs the main scene. Assets and scripts reload on save; native code is rebuilt and the game restarts with its state.

| Flag | Meaning |
|---|---|
| `--scene file` | run this scene instead of the main scene |
| `--profile name` | player settings profile |
| `--trace file` | write a Chrome trace of the last frames on exit |
| `--headless`, `--frames n` | run without a window, stop after n frames |
| `--debug` | verbose logging and GPU debug output |

## aego check

Parses every document, audits `.meta` sidecars, checks project sections and assets and type-checks every script package. Exit 1 on problems, 2 when native code does not build.

Check opens the asset index read-only unless `--ensure-meta` is given; a script outside `scripts/` is reported as an import error.

| Flag | Meaning |
|---|---|
| `--explain` | print the reference entry of every reported diagnostic code |
| `--ensure-meta` | write missing `.meta` files instead of reporting them |
| `--manifest file` | check against this bindings manifest instead of building one |

## aego crash

Run these commands from a project directory or add `--project dir`. They read local reports even if a script fails to compile.

1. Run `aego crash list` and copy a report ID.
2. Run `aego crash preview <id>`. Check the public JSON, ZIP size and digest. File numbers replace paths. The summary omits logs, messages, scene data and replay inputs.
3. Run `aego crash export <id> <digest>` with the reviewed digest. The ZIP stays in `.aego/diagnostics`. A mismatch stops the export.

Run `aego crash provider` to check the current computer. Linux reports the core file pattern or collector, Windows checks for the WER LocalDumps registry key and macOS checks for the user’s DiagnosticReports directory. These checks do not enable collection or confirm that a particular dump exists.

In a browser, expand **Local failure report** on the error screen to preview or save a JSON summary. It identifies the build, startup or play phase, failure category, WebAssembly availability and active renderer. The renderer is `unknown` if startup failed before graphics initialization. The report excludes URLs, error text, game data, stacks and memory dumps.

For a local Linux x86-64 or ARM64 dump, use the PID shown in Crash Reports, for example `aego crash verify-core 1234 game.core game game.debug`. The verifier checks the PID, main image and GNU build ID against the symbols. If the original executable contains DWARF, pass that same file twice. Missing notes or an incomplete header prevent verification. Keep all three files private. The command does not attach them to the report.

On Windows x64, use `aego crash verify-core 1234 game.dmp game.exe game.pdb`. The [minidump](https://learn.microsoft.com/en-us/windows/win32/api/minidumpapiset/ns-minidumpapiset-minidump_module) must include the process ID and the main module’s CodeView record. Keep the matching PDB from the build. A stripped executable without that record cannot be verified this way.

On macOS, use `aego crash verify-core 1234 game.ips game game.dSYM/Contents/Resources/DWARF/game`. Select a [JSON crash report](https://developer.apple.com/documentation/xcode/interpreting-the-json-format-of-a-crash-report) for the same process and the matching executable and dSYM for one architecture (arm64 or x86_64). The verifier compares the UUID of the main executable with both files. Universal binaries and older text reports are unsupported.

To delete one local report, run `aego crash remove <id>`, review the selection, then repeat with the returned confirmation as a final argument. A changed attachment or an unknown file prevents deletion. Saved ZIPs remain. MCP exposes only `crash_list` and `crash_preview`.

## aego debug

Start `aego debug examples/scriptreload --scene scenes/reward.aescene` in a terminal. The first JSON line identifies a private, headless session. Copy its `session` into each request below. Replace `STOP` with the string from `stack.stop` when execution stops.

```text
{"session":"SESSION","op":"points","file":"scripts/demo/reward.aes"}
{"session":"SESSION","op":"break","file":"scripts/demo/reward.aes","line":11,"condition":"dt > 0","every":"2"}
{"session":"SESSION","op":"continue","frames":4}
{"session":"SESSION","stop":"STOP","op":"watch","expression":"dt > 0"}
{"session":"SESSION","stop":"STOP","op":"close"}
```

Expect a stop on tick 2 and the string `true`. A line with several statements takes a one-based `column`. Use `clear` at the same position to remove the point. Add `log` to a breakpoint for a logpoint and read `logs`. The session also accepts `pause`, `into`, `over`, `out`, `cursor` with a position, and `cancel-step`. Execution runs at most 120 frames by default or up to 3600 per command. After a step, use the new stop ID. When the outer call returns, the driver reports completion at the frame boundary.

Use the `filter` operation to read or replace one stop filter. In the same session send `{"session":"SESSION","op":"filter","filter":{"kind":"function","name":"Reward.FixedUpdate"}}` before continuing. At a stop, include its `stop` ID. The kinds are `function`, `event`, `signal` and `fault`. The optional `node` is the 32-digit hex ID returned in a stack frame. An empty object clears the filter. For a single error code such as `AES6006`, start with `--fault=false` to disable the catch-all.

Use `stack`, `locals`, `watch` or `children` at a stop. Frame zero is the innermost frame. Pass an `expression` and a zero-based `offset` to page through children. Each request is a single JSON line under 64 KiB. A session accepts 4096 requests and up to 36000 frames. EOF discards an unfinished call.

For an existing Code session use `script stack` followed by `script watch` with the returned session and stop IDs. The corresponding MCP tools are `script_stack` and `script_watch`. The read-only inspector rejects function calls and expired stops.

## aego profile script

```sh
aego profile script examples/scriptreload --scenario single-reward > before.json
aego profile script examples/scriptreload --scenario single-reward --compare before.json
aego profile script examples/scriptreload --scenario single-reward --trace > calls.json
```

The scenario supplies its own seed and scene. For a fixed interval, replace `--scenario single-reward` with `--frames 60 --seed 73` and optionally `--scene scenes/reward.aescene`. Rows list script and host calls by self time. Total time includes nested calls. Both times and the signed difference in self time are in nanoseconds. Comparison requires matching project, scene, scenario contents, seed and frame count, with no dropped or truncated calls. The anonymous trace opens in Perfetto.

## aego test

Runs `*_test.aes` script tests headless, or with `--determinism` runs the game twice and compares state hashes.

Run `aego test examples/last-signal --file tests/ui/keys.ui.json --plan --json` to inspect a UI test without starting the game. Remove `--plan` to execute it. Check `UI[0].Results[2]` for the source line, actual frame and tick, and the expected and displayed text (`Answer`). JSON tests define their own seed. Edit the fixture to change it.

For native projects, the CLI waits up to ten minutes for the test process after building the project. It requires a complete report before printing results. An empty selection, missing result, timeout or crash returns a nonzero exit code.\n\nTo check one file, run `aego test . --file scripts/shared/shared_test.aes --seed 73 --json`. Each test gets a new VM and a random stream derived from the run seed, package, function name and variant. To repeat a single test, pass `--case` with the report’s `Package` and `Name` joined by a dot. An empty selection or a JSON write error returns a nonzero exit code. Without a file or exact case selector, the command also runs matching scenarios in `tests/ui` and `tests/scenarios`.

Use `aego test examples/scriptreload --scenario single-reward --plan --json` to inspect the saved file without starting a world. The plan includes the seed, rendering requirement, source lines, timing and targets. Asset and device checks happen when you run the scenario. The step report distinguishes the requested boundary (`TargetTick` or `TargetFrame`) from the clock at the observation (`Tick` and `Frame`). Before tick 12 begins, the report shows tick 11 as the last completed tick.

Run `aego test examples/scriptreload --scenario single-reward --json` to check a one-time reward. In `tests/scenarios/single-reward.scenario.json`, the first input goes down before tick 12. The next assertion reads the result after that tick. Frame numbers keep advancing during a pause. At tick 60 the player still has 12 coins and the counter shows one `Granted` signal. Use `aego scene run --scenario single-reward --frames 120` from the example directory or pass the same ID and frame limit to MCP `scene_run`.

A release player can replay the two presses from an input recording. Compare the game state at ticks 11, 12 and 60. The player moves two units to the right on the first press and stays there on the second. Editor pauses affect frame numbers. The standalone player replays the fixed inputs and runs without the editor’s pause commands or assertion tools.

Run `aego test examples/last-signal --scenario radio-reward --json` to replay the radio call. The scenario reads `airlock.aeinput` beside the JSON file. The `input` block pins its name without the extension, recording project and SHA-256. The seed and fixed rate must match. Use `assert.global` to read a boolean, integer or string from game save data. Write the expected value as text in `equals`. The result includes the last event, the failing step and the actual value.

Run `aego test examples/last-signal --scenario radio-sealed --json` to replay the choice to keep the gate closed. At tick 400, compare `Sealed`, 7 coins and no reward with `Completed`, 12 coins and one reward in `radio-reward`.

Use `aego test examples/last-signal --reproduce /path/to/report.zip --json` with a recording saved from Code. Use the absolute path printed by the editor. Aego checks the engine version, scenario and input, then starts the current scripts from the beginning. After fixing the script you can rerun the same test. A regular crash summary contains no input and cannot start a replay.

Run `aego test examples/scriptreload --scenario single-reward --render --movie 5..22+audio --json` to record 18 frames. The soundtrack comes from the game mixer. The reward scene starts silent. To hear a clip, add an Audio Source 2D with **Play On Start**. Omit `+audio` for video only. Use `--movie after:granted:6` for the six frames following the mark or `--movie failure:30` for up to 30 completed frames ending at a failed check. A passing test in failure mode writes no movie.

The 60 Hz recorder saves 640 × 360 MJPEG with optional stereo PCM under `.aego/cache/runs`. The limit is 3,600 frames per clip, 60 for the failure buffer and 512 MiB per file. Both ends of a range are included and must fit within `maxFrames`. To reuse a selection, set `"movie":{"first":5,"last":22,"audio":true}`, `"movie":{"after":"granted","frames":6}` or `"movie":{"beforeFailure":30}` at the top level of the scenario. Run with `--render`. An explicit `--movie` selection applies only to that run.

To check a picture, add `{"frame": 12, "phase": "after", "capture": "reward", "golden": {}}` after the mark and rerun with `--render`. The hidden renderer captures up to three full frames. Without it a requested picture fails the test. Inspect the actual PNG and any diff in `.aego/cache/runs`. To accept one reviewed image, repeat the command with `--accept-golden` and the exact `Review` digest. A different frame or CI environment prevents the update.

Comparisons are exact by default. `channel` allows a channel delta and `changedPPM` sets the number of differing pixels per million. Supply a `reason` for any tolerance, cropped `region` or ignored `mask`. Rectangles use `x`, `y`, `width` and `height` in pixels from the top left. A mask covers at most 5% of the region and must avoid the pixel-exact `critical` rectangle.

The determinism check runs background preparation jobs in submission order on a repeatable frame schedule so both runs compare the same checkpoints. Normal play prepares regions asynchronously.

| Flag | Meaning |
|---|---|
| `--file path`, `--case pkg.Test` | project-relative path and exact script test ID |
| `--variant id` | stable variant name for a separate random stream |
| `-run name` | only tests whose name contains this |
| `-v` | list passing tests too; with `--determinism`, the services the hash covers |
| `-budget n` | instruction budget per test |
| `-seed n` | seed of `aego/rand`, and of both runs with `--determinism` |
| `--determinism` | compare two runs instead of running tests |
| `--frames n`, `--every n`, `--scene file` | length of the runs, checkpoint spacing, scene to run |
| `--strict` | fail if any service lacks a state hash |
| `--json` | test results and seeds as decimal strings, or hash checkpoints and first difference in determinism mode |

Run `aego test . --determinism --frames 300 --every 60 --json` to compare both runs after every fixed tick and at each frame end. This report includes every 60th frame and the final frame. If a difference vanishes within the same frame, the report still identifies its first tick, phase and owner digests. Version 2 includes the clock, random stream and services ordered by ID in both the editor and CLI. Check `Skipped` for gaps in coverage. The comparison trace accepts up to 64 MiB of data. Reduce the frame count if it reaches that limit.

## aego export

Builds a distributable game that runs without Go and without the project sources.

| Flag | Meaning |
|---|---|
| `--target host\|linux\|windows\|darwin[/amd64\|/arm64]\|web` | target platform, `host` by default; `web` produces a browser build |
| `--debug`, `--release`, `--development` | build profile |
| `--server`, `--mobile` | check headless dependencies or mobile resources with `--check` |
| `--out dir` | output directory |
| `--check` | run the pre-export checks only |
| `--json` | print the build report as JSON |
| `--preset name` | select a saved project build by ID or name |
| `--trim-prefabs` | omit independent prefabs outside declared folders when the project has no native module |
| `--prefab-folders paths` | comma-separated project folders to keep, including subfolders |
| `--split-levels` | split a Release build into a core archive and packages for levels and shared assets as needed (manifest v3) |
| `--start-muted` | start the web game muted. Players can turn sound back on |
| `--compare file` | compare against a previous successful JSON build report |
| `--cc compiler` | C compiler for a cross target |
| `--release-json` | also pack the export into one archive and write the signed `release.json` its copies update from |
| `--channel stable\|nightly` | channel of that release |
| `--base-url url` | where the archive is downloaded from, `update.url/<channel>` by default |
| `--key-file file` | private key that signs `release.json`, from `aego release keygen` |

A game updates itself when `project.aego` has `update { url="https://…" publicKey="…" }`; upload the archive, `release.json` and `release.json.sig` to `<url>/<channel>/`. See [aego/update](ref:aego/update).

### Give a test build its own settings

In **File → Export**, open **…** beside **Preset** and choose **Application**. Set the application ID to `org.example.preview` to keep playtest settings and saves separate from the main game. Keep that ID for subsequent playtests. An empty ID uses the project's module name.

Enter a version such as `1.2.3`, a project-relative PNG path such as `assets/icon.png` and a startup scene. Each blank field inherits its project value. The scene picker stores the asset ID, so a rename keeps the link. Save the preset as **Preview**. Select it in **Project Settings** to set the default language and quality. Players can still change their preferences.

Run `aego export --preset Preview --json` in the project folder. Check `appId`, `gameVersion` and `startScene` in the report before distributing the build. Use a separate output folder for each application ID.

### Check headless dependencies or mobile resources

In **File → Export**, select **Server** or **Mobile** and click **Check**. Use the preset menu to save a limit in bytes or duplicate the profile. The target supplies platform defaults. Both profiles run checks only and leave the export folder untouched.

```sh
aego export examples/last-signal --check --mobile --json
aego export examples/last-signal --check --server --json
```

**Mobile** reports the render scale, direct touch setting, input actions and UI documents. For each screen size (360×800 and 800×360), `preflight.screens` counts visible, enabled focusable controls across UI documents. The smallest visible side in pixels (`minSidePx`) points to a document and element. Check the game on a phone too. Text measurement, scripts and scrolling can change these areas.

**Server** lists scene components that require modules outside the headless catalog. For example, a scene that draws particles needs a client module. A conflict blocks the check and names the source file.

The `preflight` section shows `canBuild=false` because neither profile produces an application. The budget covers unique prepared resource files before compression. It excludes the player, archive overhead and licenses. For a desktop or web build, the same limit applies to the entire output folder.

### Check the exported game window

Run the desktop game with `--windowed --frames 48 --check-window --log window.log`. The player hides its window, restores it, then exits. Look for `game window hidden` and `game window restored` in the log. The check requires at least 48 frames and a graphical session. A failed transition returns a nonzero exit code.

### Step through an exported script

If the preset sets `maxBytes`, `--check` measures packaged data in a temporary directory. Export checks the limit again with the runtime and support files included. In the Release report, `checkedPackages` counts Go packages inspected for development dependencies. The Release player rejects `--debug` and `--script-step`.

Choose **Debug** in Export or run `aego export --debug`. The game includes statement locations, local names and source hashes. Keep this build private. Use **Release** for players. If the imported bytecode differs from the current scripts, reimport them before exporting again.

To stop at the first statement, run the desktop game from a terminal with `--headless --script-step`. Press Enter to advance one statement. Type `stack` to print the call stack or `continue` to finish without further stops. Closing standard input also resumes the game. The session uses local standard input and error output. For breakpoints, Watch and inspection in **Code**, use Play in the editor. The exported terminal controls require a desktop Debug build.

To try this on Linux, run these commands from the engine checkout. At the first stop in `Receiver.Ready`, enter `stack`, press Enter on an empty line, then enter `continue`. The player exits after 120 frames.

```sh
aego export examples/last-signal --debug --target host --out build/signal-debug
./build/signal-debug/last-signal --headless --script-step --frames 120
```

The game flag `--profile` selects saved player settings. It does not change the build mode.

### Choose a prefab at runtime

If the player selects a room, pass its file name to [scene.PrefabOr](ref:aego/scene). For example, `scene.PrefabOr(room + ".aeprefab", "prefabs/rooms", "prefabs/start.aeprefab")` returns a reference for `scene.Instantiate`. A missing room uses the start room. Supply the directory and the fallback path as string literals so Check can locate the call and verify its inputs.

In Code, press **F12** on a literal file name or fallback to show the prefab in Assets. **Shift+F12** lists uses. Choose a script line to jump back. A computed name can match any file under its folder. Review those calls in Code before replacing references.

By default the export keeps all game prefabs. In **Export → Preset → …**, set **Prefab folders** to `prefabs/rooms`, enable **Omit unused prefabs**, then choose **Check**. Review the files marked for removal. The equivalent command is `aego export --release --check --trim-prefabs --prefab-folders prefabs/rooms --json`. The `prefabs` list gives a reason and prepared size per file. Shared bytes can make the actual reduction smaller. A missing fallback blocks the export. Clicking the diagnostic opens the call in Code.

Before shipping a smaller build, save in a room chosen by name. Open that save in the smaller build and check the player position and the next exit. Try a missing room name too. The fallback should open even when the requested prefab was never installed.

### Compare two builds

Run these commands from the project folder. Keep the reports outside the game folder. After the first command, rename a texture in Assets or change its import settings.

```sh
aego export --release --json > before.json
aego export --release --compare before.json --json > after.json
```

In **Export**, choose **Compare with previous build** after two successful builds in the same session. Click a resource to see its references. Click a diagnostic to open its source. If files have unsaved changes, choose which version to export. Changing the files while that choice is open invalidates the review.

Compare `projectHash` for settings and imported content, then `runtimeHash` for player sources, embedded files and build configuration. A completed export combines both in `inputHash`. A check without compilation reports the project inputs only. After verification, `payloadHash` identifies the files that ship with the game, excluding the timestamped `export.aetext` receipt.

In report version 1, `outputBytes.total` counts file contents, including the executable, game data, manifest, notices and web encodings. It excludes filesystem allocation overhead and external reports. `composition.assets` lists each resource by stable ID. Several assets can share the same bytes. Sum `chargedBytes` for unique payload size. The first owner in ID order carries the charge.

Check `comparison.assets` for a changed source path (`moved`), new bytes (`content`), a different importer or a change in dependencies. A logical group change appears as `bundle`. A block that moves to a different archive appears as `package`. These can change independently. `sharing` identifies changes to the set of owners. Each new report includes the full SHA-256 of each verified block. Older reports are compared using their content paths and stored hashes.

`comparison.settings` lists changes to the preset, resolved defaults, compression and build mode. `newBlockBytes` estimates the bytes in new or differently encoded blocks. A full archive download can be larger. `initialPayloadBytes` covers the planned web payload before transport encoding. It excludes the runtime, indexes and request overhead.

## aego project upgrade

Open an older project with an input axes block in the launcher. Review the conversion to actions before you choose **Update and open a copy**. The original stays in place. To inspect any local project, right-click it in **Recent** and choose **Review project format**. Updating in place requires confirmation and keeps a separate backup. You can roll back before entering the editor.

For the same operation from a shell, close the project. Run the first command and set the shell variable `id` to the full JSON `id`. Use new directories outside the project. The copy is an independent trial.

```sh
aego project upgrade plan game
aego project upgrade copy game trial "$id"
aego project upgrade backup game backup "$id"
aego project upgrade verify backup "$id"
aego project upgrade apply game backup "$id"
aego project upgrade status game backup "$id"
aego project upgrade rollback game backup "$id"
aego project upgrade restore backup restored "$id"
```

Only registered settings conversions change `project.aego`. An empty `steps` list means there is nothing to rewrite. Review `inputs` for the exact backup scope, including asset metadata. Keep separate copies of custom folders, credentials, caches and player profiles. Native projects need a matching module registry.

Before copying files, Aego checks available space on the destination volume. The backup needs the source bytes plus its manifest. Updating in place also needs a temporary project beside the backup and space for the new `project.aego` on the original volume. Imports and filesystem overhead can increase these estimates.

If the launcher finds an unfinished update, verify the backup path and choose **Resume update** or **Resume rollback**. Imports stay paused until the operation finishes. For a custom backup folder, use the CLI with the original path and plan ID.

After an interruption, inspect `status` and repeat the pending command with the same backup and ID. If source files changed, a stale plan is rejected. Keep your edits and use `restore` to recover the old sources in another directory. This leaves player saves alone.

## aego content

A split release writes `data/content.json`. Use its `revision` from a trusted build to test content changes with the same game binary. Keep the game, engine, target, entry scene, scripts and shaders compatible. The digest checks integrity. Distribute it through a trusted channel.

Choose **One package with catalog** in the Release preset menu or pass `--single-package` when you want a single updateable archive. Use `--split-levels` instead to package levels separately. Both options write a v3 manifest. For older players, leave both options off to keep the v2 archive.

```sh
aego export --release --split-levels --out build1
aego content catalog build1/data
aego content verify build1/data
aego content stage build1/data versions "$revision"
aego content status versions
```

Choose a new directory for `versions`. The first command in the content group computes the catalog from disk. Verification also mounts the archives and reads their entries. Stage checks each block, reuses matching bytes from the active installation and returns a trial `directory`. Pass it to the exported game with `--data` and use a separate player profile. Staging leaves the current selection in place. Run `aego content confirm versions "$revision"` after testing.

Run `aego content cache versions` to see bytes on disk and the reason each retained entry is in use. Keep a known working chapter for offline play with `aego content pin versions "$revision"`. Use `unpin` to release it. To free space, copy the exact `name` of an unused entry and run `aego content remove versions "$name"`. This also works for a partial download with a valid manifest. A name ending in `.removing` means cleanup was interrupted. Repeat the command with that name.

In **Export → Installed packages**, choose the same store directory. Select a version and open **Details** to pin it, release it or delete unused data. Check the full path in the confirmation dialog before deleting.

The current installation, rollback copy, trial and open game files stay protected. Close the player to release a busy entry. Check that you have a compatible build for your saves before removing an older version.

After exporting a second build to `build2`, run `aego content diff build1/data build2/data`. Inspect changed IDs, transfer bytes and peak storage. Stage again with the second revision. An optional final argument limits local data in bytes, including retained builds. Repeat the command after an interruption. Use `aego content rollback versions "$revision"` with the trial ID to discard it, or with the active ID to restore the previous selection when no trial is pending. Read `current` from status and launch with `--data "versions/$current"`.

Keep the same application ID across updates. If the build preset leaves it empty, the game uses its module name. Give each application ID its own installation directory, even when two builds share the same project.

To stage data from a server, use `aego content fetch "$base/data/" versions "$revision"`. Set `$revision` to the exact value from the trusted build. Serve `content.json`, `manifest.aetext` and the archives under one versioned directory. Use HTTPS or a numeric loopback address for a local test. Do not include credentials or query parameters. The client rejects redirects. It rechecks partial blocks on retry and accepts a full response instead of a range only for archives up to 2 MiB. Confirm the trial after restarting and testing the game.

Add `--progress` after the revision or quota to write progress as JSON lines to stderr. Read the final result from stdout. The byte counter advances as blocks pass verification, including blocks resumed from disk. Wait for `ready` before testing the trial directory.

Check the server with a request for `Range: bytes=0-15` on an archive. Expect status 206, exactly 16 bytes and `Content-Range: bytes 0-15/N`, where `N` is the archive size. If the server always returns 200, even a one-image update can download an entire archive. Compare `plan.transferBytes` (new blocks required) with `receivedBytes` (HTTP response bodies read by this fetch, including metadata and retries). The latter excludes headers and transport overhead.

Set the manifest's strong `ETag` to its quoted lowercase SHA-256 digest to enable revalidation. A 304 can reuse a local manifest only when its digest and the requested revision match the catalog. Otherwise the client requests the document again without a condition. Allow `If-None-Match`, `If-Range` and `Range` when configuring cross-origin requests.

With `--split-levels`, video pages used by the opening scene go in the shared package. The player can open the core package without fetching the whole film, even if the server always sends complete files. Video exclusive to a later chapter stays in its level package. The initial download plan allows up to 2,048 ranges and 32 MiB across all packages. WASM and subsequent reads are separate.

For web hosting, serve each release at a distinct URL. Serve WASM as `application/wasm` and archives as `application/octet-stream` with byte ranges and no transparent recompression. For cross-origin delivery allow the game origin and the `Range` and `If-Range` request headers. Expose `Content-Range`, `Content-Encoding`, `Retry-After` and `ETag`. Cache immutable URLs only while their contents stay fixed.

When serving `game.wasm.gz` at the `game.wasm` URL, send `Content-Encoding: gzip` and keep the WASM content type. In the browser network panel, compare the transferred body size with `wasmGzip` in `data/files.json` and the decoded size with `wasm`. The audio mixer and game archives have separate requests.

If the archive ETag changes or the server returns 416, the player stops using the old ranges and fetches the catalog again. Reload the page after restoring the matching release. If a server sends the entire archive instead of a range, the browser can cache up to 64 MiB across all archives. In a secure context the loader checks the manifest and full responses against the SHA-256 digests in `files.json`. The player also checks the package table and each entry it reads.

To shorten local web builds, set `AEGO_WEB_BROTLI=off` before exporting. The exporter still writes gzip copies of compressible files. Unset the variable to generate Brotli copies too when `brotli` is on your PATH.

### Save a Web game for offline play

Export with `aego export --target web --release --split-levels`. Serve the complete folder over HTTPS or on localhost. Open `offline.html` and choose **Save offline**. Once verification finishes, choose **Play offline** and bookmark the resulting `offline/` address. The regular game at the site root continues to stream packages.

The browser must allow service workers and have space for the verified files. The offline copy is limited to 128 MiB total and 64 MiB per file before compression. Larger games remain playable online. If a download stops, check storage and connectivity and choose **Retry**. To restore an evicted copy, reconnect and open the same version’s `offline.html` again. Keep old releases available at their own URLs.

To add a chapter or update an image, serve the new export at the same address and open `offline.html` again. Choose **Save offline**. You can finish playing in the old tabs while the browser verifies the update. Close them to switch versions. The installer reuses matching files and can request only the changed parts of an archive. Without HTTP range support it downloads the whole changed archive. Keep space for both versions until the updated game displays its first frame.

If the browser runs out of storage during installation, free space without clearing this game’s site data. Clearing it also deletes offline copies and local saves. If storage is blocked, allow it for this site or play online.

If the update stops, reopen `offline.html` and choose **Retry** or **Save offline**. The installer checks each saved file before reusing it. If the new game cannot start, choose **Play previous version** in the player or open `offline/last/` directly. Bookmark this address for offline play. It opens the last version that displayed a frame, even if you closed the browser while the update was waiting for a game tab. After the updated game displays its first frame, the browser can remove the previous copy.

For a data update, keep the game ID, main scene, scripts and shaders unchanged. The installer checks them before requesting the new archives. If you change code or replace the game, publish at a separate address so players can still use the existing installation.

If a save needs a chapter missing from the installed game, the player shows a warning and keeps the slot intact. Open the version that includes that chapter and load the same slot again. Clearing the offline game cache leaves saves intact. Clearing all site data can erase them.

## aego pak

Release exports place the prepared game resources in the `.aepak` named by `data/manifest.aetext`. Archive commands take a file path and work outside the source project.

A portal can link back to a previous scene. When two archives each require content from the other before loading, export and update validation stop. The message lists the packages and asset IDs along the cycle. Keep the shared inputs together or remove a required link.

For a multi-scene web release, serve the archive with HTTP byte ranges. A response with status 206 and the requested Content-Range lets the player download a region’s resources when it opens them. A server replying with status 200 sends the entire archive once.

| Command | Result |
|---|---|
| `aego pak list <archive>` | Entry paths, asset identifiers and sizes |
| `aego pak info <archive>` | Format version, entry count and total sizes as JSON |
| `aego pak verify <archive>` | Reads each entry and checks its content hash |
| `aego pak extract <archive> <directory>` | Writes the prepared resources to that directory |
| `aego pak report [project-directory]` | Imports the project and reports logical core, shared and per-level dependencies as JSON |

## aego build

Builds the native binary of a project with a `native/` module and prints its path.

## aego bootstrap

Regenerates `.aego/generated` for the native module without building it.

## aego import

Reimports every asset; `--force` ignores the artifact cache.

## aego source-recovery

If a source edit was interrupted, `aego source-recovery status [dir]` lists the
affected paths without changing them. Close the editor and other project
processes, inspect the files, then use `aego source-recovery restore [dir]
--confirm` to restore the previous source and metadata. If the transaction had
already committed or been restored, the command only finishes its recovery-file
cleanup. A changed source, sidecar or backup is not overwritten: resolve the
conflict deliberately and retain the files in `.aego/source-transactions/active`
while investigating. Recovery is not automatic, and content checks are not an
atomic compare-and-swap against other processes. An unreadable or incomplete
journal needs manual inspection; do not discard it blindly. This journal covers
guarded source transactions, not every multi-file editor operation. Power-loss
durability has not been verified; directory fsync is unavailable here on Windows.

## aego icons

`aego icons check` compares icon use with the icon sources and fails on missing or unused icons; `aego icons list [--json] [--out file]` prints the manifest.

## aego dump

`aego dump script <package|Type> [--func name]` disassembles a compiled script package with its source lines.

## aego version

`aego version` prints the engine version and the commit the binary was built from, such as `aego 0.11.0-dev (6151233e0586, 2026-10-25T13:17:32Z)`. A build from a checkout with uncommitted changes adds `-dirty` to the commit.

## aego update

`aego update [status|check|apply|restore] [--channel stable|nightly]` manages updates of an installed copy: `status` shows the version, the mode and how Aego was installed, `check` looks for a newer version, `apply` downloads and installs it for the next start, `restore` goes back to the version before the last update. See [Updates](ref:install).

## aego release

`aego release keygen [--out base]` makes the Ed25519 pair that signs releases: `<base>.key` is the private key, readable only by you and never committed; `<base>.pub` is the public key for `project.aego` or the build. Without `--out` the pair goes to `keys/release` in the user config folder. `aego release manifest --version v --channel c --base-url url [--notes file] [--min v] [--key-file file] [--out dir] <files>…` writes `release.json` for the files and signs it into `release.json.sig`.

## aego mcp

Serves the project over MCP on stdio, for tools such as Claude Code; see [Working with AI agents](ref:agents).

| Flag | Meaning |
|---|---|
| `--watch` | send resource updates when project files change |
| `--interval d` | how often `--watch` polls, 500ms by default |
| `--project dir` | project directory |

## Editing from the command line

These commands read and change scenes, prefabs, data assets and references without the editor. They use the same operations as the editor, and every change can be undone by applying its inverse.

- Paths are relative to the project root. A node is a path from the root (`Player/Sprite`) or `#<id>`. A value is written in scene syntax.
- Every command takes `--json` (a stable machine-readable report), `--quiet`, `--strict` (warnings fail too) and `--project dir`.
- Commands that write take `--dry-run`, which reports the changes and touches nothing.
- The exit status is 0 on success, 1 on an error and 2 when the result has error-level problems.
- While the editor has the project open, commands that create assets refuse to run. The editor picks up edits of existing files.

<!-- agent:begin -->
| Command | Meaning |
|---|---|
| `aego anim add-event <file> <time> <name> [--payload v] [--mode v] [--dry-run]` | add an event; the name must be declared in Project Settings → Animation |
| `aego anim expand-frames <file> <target> [--dry-run]` | turn a frames block into sprite tracks with step keys, so its frames can be edited one by one |
| `aego anim get <file>` | length, loop, tracks with their keys, frames blocks and events of a clip |
| `aego anim move-event <file> <index> <time> [--dry-run]` | move an event to another time |
| `aego anim move-key <file> <target> <prop> <time> <to> [--dry-run]` | move a key to another time |
| `aego anim remove-event <file> <index> [--dry-run]` | remove an event |
| `aego anim remove-key <file> <target> <prop> <time> [--dry-run]` | remove a key; the last key removes its track |
| `aego anim remove-track <file> <target> <prop> [--dry-run]` | remove a track with all its keys |
| `aego anim set <file> <attr> [<value>] [--dry-run]` | set length, loop or fps of a clip; no value clears loop or fps |
| `aego anim set-key <file> <target> <prop> <time> <value> [--kind v] [--interp v] [--tangent v] [--dry-run]` | set a key; a new track needs --kind |
| `aego art apply <file> [--revision v] [--label v] [--operations v] [--dry-run]` | Propose one atomic graphics edit at the revision returned by art.read. Agent panel edits require approval; CLI and external agents follow the editor's confirmation setting. All use the document's common Undo. Name new entities with as and refer to them as $name later. |
| `aego art capture <file> [--frame v] [--channel v] [--out path]` | Capture unsaved CPU pixels with document/frame/channel identity and revision. MCP returns a PNG image; the CLI writes it only with --out to a new file. |
| `aego art read <file> [--section v] [--offset v] [--limit v]` | Read the current art document, not its last saved file. Lists are paginated; revision is a decimal string for art.apply. |
| `aego asset delete <asset> [--force] [--revision v] [--dry-run]` | delete an asset; refuses while it is referenced unless --force |
| `aego asset import-variant [--variant v] [--path v] [--replace] [--dry-run]` | Import an inspected generated PNG variant from this editor conversation as a stable project source asset |
| `aego asset list [--kind v]` | assets with their ids and kinds |
| `aego asset move <asset> <to> [--dry-run]` | move an asset with its .meta; the id and every reference stay |
| `aego asset paint <path> [--ops v] [--width v] [--height v] [--source v] [--palette v] [--replace] [--dry-run]` | Edit a source PNG, create a transparent canvas, or paint on a copy of another source PNG. A single reversible batch; returns image pixels. Coordinates are top-left source pixels. |
| `aego asset pixels <path> [--grid v] [--palette v] [--scale v] [--flipbook] [--replace] [--dry-run]` | draw a sprite as text: each character of grid is a pixel colored by palette; lines like idle: start frames of one size, which become an atlas with one sprite per frame and a looping flipbook clip. Answers with a preview image |
| `aego asset rename <asset> <name> [--dry-run]` | rename an asset in its folder |
| `aego asset svg <path> [--svg v] [--width v] [--height v] [--replace] [--dry-run]` | draw a texture from SVG: path, rect, circle, ellipse, line, polyline, polygon, fill, stroke, opacity and transform; no filters, gradients or text. For tiles, UI and item icons. Answers with a preview image |
| `aego crash list` | list anonymous crash summaries for this project |
| `aego crash preview <id>` | preview the anonymous report and its local archive digest |
| `aego ctrl add-param <file> <name> <kind> [--default v] [--dry-run]` | add a parameter |
| `aego ctrl add-state <file> <name> [--clip v] [--speed v] [--loop v] [--pos v] [--dry-run]` | add a state |
| `aego ctrl add-transition <file> <from> <to> [--duration v] [--exit v] [--interrupt] [--cond v] [--dry-run]` | add a transition; from may be any |
| `aego ctrl entry <file> <name> [--dry-run]` | set the state the animator starts in |
| `aego ctrl get <file>` | parameters, states and transitions of a controller |
| `aego ctrl remove-param <file> <name> [--dry-run]` | remove a parameter; conditions on it become problems |
| `aego ctrl remove-state <file> <name> [--dry-run]` | remove a state and the transitions into and out of it |
| `aego ctrl remove-transition <file> <index> [--dry-run]` | remove a transition |
| `aego ctrl set-state <file> <name> <attr> [<value>] [--dry-run]` | set clip, speed, loop, events or pos of a state |
| `aego ctrl set-transition <file> <index> <attr> [<value>] [--dry-run]` | set to, duration, exitTime or interrupt of a transition |
| `aego data add-row <file> <id> [--dry-run]` | add a row with defaults |
| `aego data base <file> [<asset>] [--dry-run]` | set or clear the base asset of a data asset |
| `aego data export <file> <csv> [--dry-run]` | write the rows of a table to a csv file |
| `aego data get <file> [--row v]` | fields set in a data asset or a table row; omitted fields use the base or the type default |
| `aego data import <file> <csv> [--dry-run]` | replace the rows of a table with a csv file |
| `aego data remove-row <file> <id> [--dry-run]` | remove a row |
| `aego data rename-row <file> <id> <name> [--dry-run]` | change a row id |
| `aego data reset <file> <path> [--row v] [--dry-run]` | remove a field so it falls back to the base or the default |
| `aego data rows <file>` | row ids of a table |
| `aego data set <file> <path> <value> [--row v] [--dry-run]` | set a field |
| `aego locale export <file> [--format v] [--language v]` | Export the current table as text, including unsaved changes. |
| `aego locale get <file>` | Read languages, messages, translation status, dependencies and revision of a language table. |
| `aego locale import <file> [--revision v] [--format v] [--text v] [--baseline v] [--dry-run]` | Preview a translation diff with --dry-run or merge reviewed changes. |
| `aego locale patch <file> [--revision v] [--edits v] [--dry-run]` | Edit messages and languages as one operation. Use op add, language, set or rename with key, name, domain, context, language, form, text and state. |
| `aego material apply <file> [--tx v] [--expected v] [--dry-run]` | apply a material transaction atomically, using the same mutations and serialization as Inspector |
| `aego material assign <file> <node> <material> [--dry-run]` | assign a compatible material to SpriteRenderer or Mesh2D through the scene mutation service |
| `aego material create <file> <shader> [--dry-run]` | create a material inheriting defaults from a shader |
| `aego material get <file>` | read explicit/inherited parameters, unknown data, variants and source revision from the current document |
| `aego material reset <file> <param> [--expected v] [--dry-run]` | remove an explicit parameter and inherit the shader default |
| `aego material set <file> <param> <value> [--expected v] [--dry-run]` | set a typed explicit parameter as one semantic mutation |
| `aego material validate <file>` | validate material values, shader and texture references without changing the source |
| `aego material variants <file> [--keywords v] [--expected v] [--dry-run]` | select an allowed combination of comma-separated keywords; an empty string selects no keywords |
| `aego postfx get <file> <node>` | read the authored camera stack including stable instance IDs from the live scene |
| `aego postfx set <file> <node> <instance> <field> <value> [--dry-run]` | set an effect switch or typed numeric parameter by persistent instance ID in one scene edit |
| `aego prefab apply <file> <node> [--level v] [--owner v] [--field v] [--nearest] [--dry-run]` | write instance overrides into the prefab file |
| `aego prefab create <file> <node> <out> [--dry-run]` | turn a node into a prefab file and link the node to it |
| `aego prefab instantiate <file> <prefab> [--parent v] [--name v] [--index v] [--dry-run]` | add an instance of a prefab |
| `aego prefab overrides <file> <node>` | list the overrides of the instance a node belongs to |
| `aego prefab revert <file> <node> [--level v] [--owner v] [--field v] [--dry-run]` | drop instance overrides |
| `aego prefab unpack <file> <node> [--deep] [--dry-run]` | turn an instance into plain nodes |
| `aego project get [<section>] [--layer v] [--schema] [--search v] [--compare v]` | module sections of project.aego (physics, …) with their current values |
| `aego project input-action <name> [--type v] [--bind v] [--context v] [--active] [--dry-run]` | Create/update one action and add it to a context. Binding strings use the project input syntax. Only an empty initial stack is initialized. |
| `aego project main-scene <file> [--dry-run]` | Set an imported scene as the startup scene by project-relative path. |
| `aego project set <section> <field> [<value>] [--reset] [--layer v] [--revision v] [--dry-run]` | set a field of a module section in project.aego, for example physics gravity [0, -15] |
| `aego project validate` | missing assets and nodes, import errors, prefabs and scenes that do not load |
| `aego refs find <asset> [--requires]` | files and fields that reference an asset |
| `aego refs fix <from> [<to>] [--revision v] [--dry-run]` | point every reference to one asset at another (none clears them); originals go to .aego/recovery |
| `aego refs missing` | references to assets and nodes that do not exist |
| `aego scene add-comp <file> <node> <comp> [--preset v] [--no-required] [--dry-run]` | add a component with its defaults and the components it requires, or attach a script by its type name |
| `aego scene add-node <file> <name> [--parent v] [--space v] [--index v] [--dry-run]` | add an empty node |
| `aego scene apply <file> [--tx v] [--tx-file v] [--dry-run]` | apply a transaction (tx version=1 { op … }) in one step |
| `aego scene get <file> <node> [<path>]` | a node with its transform and every saved field, or one field |
| `aego scene move <file> <node> <parent> [--index v] [--keep-world] [--dry-run]` | move a node under another parent |
| `aego scene new <file> [--dry-run]` | create an empty scene |
| `aego scene remove-comp <file> <node> <comp> [--dry-run]` | remove a component |
| `aego scene remove-node <file> <node> [--dry-run]` | remove a node with its children |
| `aego scene rename <file> <node> <name> [--dry-run]` | rename a node |
| `aego scene reset <file> <node> <path> [--dry-run]` | reset a field to its default, a transform part to identity |
| `aego scene run [<file>] [--frames v] [--seed v] [--scenario v] [--ui v] [--watch v] [--input v] [--assert v] [--camera v] [--shot v] [--scale v] [--media] [--clip v]` | Run a scene and report its log, state hash and watched positions. Use --media for mixer state and --clip for a short silent recording. |
| `aego scene set <file> <node> <path> <value> [--dry-run]` | set a field |
| `aego scene tree <file> [--node v]` | node tree with IDs, components, scripts and prefab links |
| `aego scene validate <file>` | load problems and references to nodes the scene does not have |
| `aego schema list [--kind v]` | component and data types |
| `aego schema show <type> [--lang v]` | fields of a type: kind, range, unit, default, flags and docs |
| `aego script create <file> [--text v] [--dry-run]` | create a script file; it fails when the file exists, so change an existing script with script.edit |
| `aego script edit <file> [--old v] [--new v] [--dry-run]` | replace text in a script; old must match exactly once, so quote enough lines around the change |
| `aego script points <file> [--offset v]` | list executable statements in a script, using the loaded generation in Code |
| `aego script read <file> [--from v] [--to v]` | text of a script, as the editor has it, with unsaved changes; from and to read a part of a long one |
| `aego script stack` | read the current stopped script stack in the editor, including its session and stop IDs |
| `aego script watch [--session v] [--stop v] [--frame v] [--expression v]` | evaluate a read-only watch for a stopped frame in Code |
| `aego script write <file> [--text v] [--dry-run]` | replace the whole text of a script; for a small change script.edit is safer |
| `aego shader create <file> [--dry-run]` | create a portable sprite shader through the registered asset importer |
| `aego shader schema <shader>` | declared parameters, typed defaults, domain and allowed variants; checks current source and unsaved includes |
| `aego shader validate <shader>` | validate current source with the registered importer; reports schema/reference validation independently from GPU linking |
| `aego story create <file> [--source v] [--dry-run]` | Create a new dialogue or sequence under assets from a complete Aego text source. |
| `aego story get <file> [--at v] [--find v]` | Read the live or disk story, dirty flag, revision, IDs, fields and translation uses. Sample active clips at an absolute sequence tick. |
| `aego story patch <file> [--revision v] [--edits v] [--dry-run]` | Edit by stable ID. JSON operations insert, set, remove, move, split, shift cues by delta, or activate a take by language. The whole batch is validated before publication. Use dry-run to preview. |
| `aego story recordings <file> [--revision v] [--catalog v] [--catalogRevision v] [--format v] [--text v] [--folder v] [--dry-run]` | Review or import a returned recording sheet against indexed audio. Dry-run lists stale rows, conflicts and missing takes. |
| `aego story route <file> [--route v]` | Rehearse in isolation. Dialogue uses entry, player, globals, parameters, steps, budget, catalog and language. Sequence compares normal playback with Skip using answers, ready, globals, expect and skipAt. |
| `aego story save <file> [--revision v] [--dry-run]` | Save a live dialogue or sequence at its exact revision. Disk changes are already saved. |
| `aego story sheet <file> [--catalog v] [--format v]` | Export localized recording assignments with text revisions and stable line IDs. |
| `aego story video <file> [--budget v] [--scan]` | Check imported Matroska tracks, trim, poster, seek table and storage limits. Optional budget in bytes and full frame-header scan. |
| `aego texture apply <file> [--tx v] [--expected v] [--dry-run]` | atomic typed texture metadata transaction; same validation and Undo rules as Inspector |
| `aego texture channel <file> <channel> <asset> [--frame v] [--expected v] [--dry-run]` | assign a normal/height/emission source or frame by stable AssetID; unresolved IDs are retained with diagnostics |
| `aego texture channel-reset <file> <channel> [--frame v] [--expected v] [--dry-run]` | remove the explicit channel mapping without deleting source assets |
| `aego texture get <file>` | read current dirty metadata, stable frames, source size, roles and channel references |
| `aego texture reset <file> <setting> [--expected v] [--dry-run]` | remove an explicit import setting and inherit the importer default |
| `aego texture schema` | registered import roles/settings and source-frame channel contract |
| `aego texture set <file> <setting> <value> [--expected v] [--dry-run]` | set an import setting using the shared semantic mutation service |
| `aego texture validate <file>` | check source metadata and prepare a private import candidate without changing cache or GPU resources |
| `aego tiles capture-stamp <file> <node> [--layers v] [--stamp v] [--from-x v] [--from-y v] [--to-x v] [--to-y v] [--dry-run]` | Capture a rectangle from a tile layer as a reusable stamp |
| `aego tiles create-tileset <file> [--tile-width v] [--tile-height v] [--dry-run]` | Create a new .aetileset source asset under assets/ |
| `aego tiles generate <file> <node> [--seed v] [--width v] [--height v] [--wall-tile v] [--dry-run]` | Deterministically generate a cellular cave region into a node's Tilemap2D |
| `aego tiles import-ldtk-layer <file> <node> [--map v] [--level-iid v] [--layer-iid v] [--dry-run]` | Merge baked tiles and IntGrid values from an LDtk layer by IID. Preview changes and conflicts with --dry-run. |
| `aego tiles import-ldtk-tileset <file> [--map v] [--uid v] [--dry-run]` | Create an editable .aetileset from an LDtk atlas definition |
| `aego tiles import-tiled-layer <file> <node> [--map v] [--layer-id v] [--mapping v] [--dry-run]` | Merge cells from a Tiled layer into a Tilemap2D using saved or explicit TileSet mappings (Tiled local ID + 1). Preview conflicts with --dry-run. |
| `aego tiles import-tiled-tileset <file> [--map v] [--key v] [--dry-run]` | Create an editable .aetileset from a Tiled map source key |
| `aego tiles paint-terrain <file> <node> [--from-x v] [--from-y v] [--to-x v] [--to-y v] [--value v] [--dry-run]` | Paint an IntGrid line and regenerate its terrain tiles as one Undo step |
| `aego tiles place-stamp <file> <node> [--stamp v] [--x v] [--y v] [--transform v] [--layers v] [--dry-run]` | Place a stamp with explicit destination layers and a cell transform |
| `aego tiles preflight-ldtk <file>` | Inspect an LDtk project, its external levels, entities and baked auto-layers |
| `aego tiles preflight-tiled <file>` | Inspect a project TMX or TMJ map, its external tilesets, layer bounds and import diagnostics |
| `aego tiles query-mesh <file> <node> [--from-x v] [--from-y v] [--to-x v] [--to-y v] [--radius v]` | Find a world-space route across the polygons in a NavMesh group |
| `aego tiles query-path <file> <node> [--from-x v] [--from-y v] [--to-x v] [--to-y v] [--radius v] [--mask v]` | Run a bounded A* path query on a node's Tilemap2D / NavGrid2D |
| `aego tiles scatter-prefabs <file> <node> [--prefab v] [--from-x v] [--from-y v] [--to-x v] [--to-y v] [--seed v] [--rate v] [--spacing v] [--dry-run]` | Place linked prefabs using a density field in an inclusive cell rectangle |
| `aego tiles set-cell <file> <node> <x> <y> <tile> [--alt v] [--transform v] [--dry-run]` | Paint or clear a cell (x, y) on a node's Tilemap2D component as one Undo step |
| `aego ui create <file> [--template v] [--dry-run]` | Create an editable screen from an editor template. |
| `aego ui get <file>` | Inspect a screen source, stable tree, event vocabulary, bindings, origin and revision. |
| `aego ui layout <file> [--profile v]` | Resolve includes, compute hit stack, focus paths and bounds on a logical viewport. |
| `aego ui list` | List indexed screens and language tables with asset IDs and import diagnostics. |
| `aego ui patch <file> [--revision v] [--edits v] [--dry-run]` | Validate and apply insert, set, move and delete as one edit. Each JSON row uses op, id, parent, position, kind, name and fields (AEGO expressions as strings). |
| `aego ui save <file> [--revision v] [--dry-run]` | Save an open screen or language table at the given revision. CLI edits on disk are saved on apply. |
<!-- agent:end -->

Pass the `revision` returned by `aego project get physics --json` or a dry run to `aego project set physics gravity "[0, -15]" --revision "$revision"`. If the project has changed, read the current value and review a new dry run before applying.

Use `aego project get defaults --layer web --json` to inspect each value and its source. Preview a change with `aego project set defaults display.frameLimit 0 --layer web --dry-run`. Pass the returned revision with `--revision` when applying. Use `--reset` without a value to inherit. The layer can be `project` (default), `desktop`, `web` or a build ID. These commands leave the player's profile untouched.

To cancel, discard the preview or reject the proposed change in the editor. Neither action writes the file or adds an Undo step.

A stale edit returns `revision.conflict`. Read `code` in the CLI JSON response or `_meta["go.akarpov.ru/errorCode"]` in the MCP tool result. The CLI exits with status 1. The editor preserves the newer edit. In a Go extension, check `errs.Has(err, errs.RevisionConflict)` when applying a player settings transaction.

Two clients can preview different changes to the same setting. If a write fails because the revision changed, use `project_get` in MCP to read the new value and its source. Pass the new `revision` to `project_set` with `dry-run` enabled and review the difference before applying. The standalone server reads the file on each call. Restart it if you change the native module.

Run `aego project get defaults --layer web --compare desktop --search fps --schema --json` to compare frame limits. The schema includes the owner version, allowed range, dependencies and script functions for each result.

## aego docs

| Command | Meaning |
|---|---|
| `aego docs export [--out file]` | write the documentation registry as JSON |
| `aego docs check [--strict]` | broken links, missing groups and orders, undocumented bindings, Script API modules and script guides without a runnable example |
| `aego docs build [--out dir] [--playground=false] [--repo url]` | generate the static site with the playground |
| `aego docs serve [--addr host:port]` | build, serve on localhost and rebuild on changes |

`--project dir` documents a project's own scripts, `--engine dir` points at the engine source tree.
