# Export

`aego export` builds a game that runs on a machine without Go, without the engine sources and without the project.

```
aego export [dir] --target host|linux|windows|darwin[/amd64|/arm64]|web --debug|--development|--release --out dir
aego export --check --release        pre-export checks only
aego export --json                   report as JSON
```

In the editor: File → Export… opens the Export panel (target, profile, Check, Export, Reveal in File Manager). Progress is in Task Center, the report stays in the panel. Project Health lists what would block a release export.

## What is built

| Part | Content |
|---|---|
| binary | `cmd/aego-runtime` (or the generated main of a native project) built with `-tags aego_runtime`: no editor, pipeline, compiler, workspace or docs. SDL3 is linked statically. |
| `data/manifest.aetext` | engine version, profile, target, the `game` block (name, module, version, start scene, window, `defaults`, project sections) and the asset index |
| `data/artifacts/` | Debug and Development builds store prepared artifacts as individual files named by content hash. |
| `data/<hash>.aepak` | Release builds store prepared artifacts in one archive by default. With `--split-levels`, v3 lists the core, shared and level packages. The v2 data manifest identifies the archive by its entry-table SHA-256. |
| `export.aetext` | Export Manifest: versions, target, profile, modules, binary and its size, libraries with licenses, start scene, data sizes by kind, content hash, build time |
| `licenses/` | SDL3 license |

Native releases read the archive table at startup and read individual payloads on demand. A web release with multiple scenes or paged video requests the archive header and table, then fetches the compressed byte ranges of resources as the game opens them. A server that replies with HTTP 200 to the first range request supplies the full archive once. Single-scene releases without paged video download the archive during startup. Each read verifies the decompressed payload against its SHA-256. The player continues to accept v1 manifests for loose artifacts.

| Target | Layout |
|---|---|
| linux | `game`, `data/`, `game.desktop`, `icon.png` |
| windows | `game.exe` with icon, version info and a PerMonitorV2 manifest; release has no console |
| darwin | `Game.app/Contents/{Info.plist, MacOS/game, Resources/data, Resources/icon.icns}`, ad-hoc signed when `codesign` exists |

Use `aego pak list <archive>` to see individual entries, `aego pak info <archive>` for size totals, and `aego pak verify <archive>` to read and verify every payload. `aego pak extract <archive> <directory>` expands the prepared files. `aego pak report [project-directory]` shows logical core, shared and per-level dependencies. Use `--release --split-levels` to keep level packages separate.

## Compare exports

Keep both JSON reports outside the output directory. Run `aego export --release --json > before.json`, edit a resource, then run `aego export --release --compare before.json --json > after.json`. The reader checks disk totals, owner charges and startup bytes before comparing the two reports. `bundle` names a logical group and `package` tracks the archive holding the block. One can change independently of the other. The full block SHA-256 comes from reading the final export through the player. `newBlockBytes` counts new or differently encoded blocks. Downloading a whole archive can cost more.

## Profiles

- **Debug** includes script locations, local names and source hashes. Keep this build private. In a desktop export, use `--headless --script-step` to stop at the first statement. Enter steps once, `stack` shows the call stack and `continue` resumes normal execution. The web player can load Debug scripts. Terminal controls require the desktop player.
- **Development** keeps the binary unstripped, enables debug drawing and logs to stderr.
- **Release** builds with `-trimpath -s -w`, disables debug mode and writes the log to `<profile>/logs/game.log`. Use `--trace` to enable tracing. Missing asset references block the export.
- **Server** checks component owners against the headless catalog. Use `--server --check`.
- **Mobile** reports UI documents, input actions, touch mode and render scale. Use `--mobile --check`. The `preflight.screens` array measures visible focusable controls and their smallest clipped dimension at 360×800 and 800×360. These are static layouts before text measurement, scripts or scrolling.

A saved `buildPreset` can override four project defaults. Open **Export → Preset → … → Application** to edit them. Empty fields inherit the project values.

| Field | Accepted value |
|---|---|
| `appId` | A dotted ID such as `org.example.preview`. Each label starts with a lowercase ASCII letter and can contain digits and internal hyphens. The player uses this ID for settings and saves. Omitting it keeps the existing module directory. |
| `gameVersion` | Three decimal numbers between 0 and 65535, without leading zeros, such as `1.2.3`. |
| `icon` | Relative PNG path inside the project. Each dimension must be 16–4096 pixels. The file must fit in 32 MiB. |
| `mainScene` | The scene's 32-character lowercase hexadecimal asset ID. The build report calls this field `startScene`. |

Save the preset before assigning language and quality defaults to it in **Project Settings**. Export applies the selected values to a copy of the project. Keep separate output directories for different application IDs.

Server and Mobile support saved presets and checks only. Their byte limit applies to prepared resources before compression, counted once per content digest and artifact kind. The JSON report includes `preflight.canBuild=false`. Neither check writes to the export folder.

If a preset sets `maxBytes`, `--check` packs the data in a temporary directory and compares its size with the limit. Allow extra space for the runtime and support files. Export checks the full installation before publishing it.

Release checks Go dependencies for development packages and scripts for embedded local paths. The JSON report counts inspected packages in `checkedPackages`. The Release player rejects `--debug` and `--script-step`.

## Project fields

```
project version=1 {
  gameVersion="1.2.3"
  icon="branding/icon.png"
}
```

The icon must be a PNG of at least 16×16; 1024×1024 square is recommended.

## Checks (D288)

| Code | Meaning | Severity |
|---|---|---|
| EXP001 | no start scene, or it is not an imported scene | error |
| EXP002 | scripts do not compile | error |
| EXP003 | an asset failed to import | error |
| EXP004 | an asset references a missing asset | error in release, warning in development |
| EXP005 | the icon is missing or not a PNG | error |
| EXP006 | missing, invalid or duplicate `.meta` identities | error |
| EXP007 | a scene does not load | error |
| EXP008 | a scene uses a component no module registers | warning |
| EXP016 | a scene or input setup is incompatible with the Server or Mobile profile | error |
| EXP017 | unsupported export target | error |
| EXP018 | package data or the finished build exceeds the preset budget | error |

Asset validators (DATxxx and module validators) run as well. A blocked export exits with code 2.

## Running the game

```
game [--data dir] [--profile name] [--windowed|--fullscreen] [--scene id|path]
     [--log file] [--trace file] [--replay file] [--headless --frames n] [--seed n]
     [--observe-checkpoint node-id] [--script-step] [--check-window]
```

The player flag `--profile` selects saved player settings. Choose the build mode at export time.

Run the desktop game with `--windowed --frames 48 --check-window --log window.log` to check that its window hides and reappears. The player checks both states through SDL and exits with an error if either transition fails.

For a replay check, pass the stable 32-hex-digit ID of a node with `gameplay.Checkpoint2D`.
The optional observer subscribes to its `Reached(by)` signal. On exit stdout contains a
JSON object with `node`, signal `count`, last simulation `tick` and the activating node's
`by` ID. Before the first signal, count and tick are zero and `by` is absent.
In a web release, set `?observeCheckpoint=<node-id>` and read the same object from
`JSON.parse(aegoGame.stats()).checkpoint`.

Settings, saves, logs and crash bundles live in `UserConfigDir/aego/<module>/profiles/<name>/`, never next to the game.

## Toolchains

The export needs Go and the SDL build for the target in `.cache/native/<os>_<arch>` of the engine tree.

| From → to | Setup |
|---|---|
| host | `make bootstrap` |
| linux → windows | `CC=x86_64-w64-mingw32-gcc GOOS=windows make bootstrap`, then `aego export --target windows --cc x86_64-w64-mingw32-gcc`, or `zig cc -target x86_64-windows-gnu` |
| linux → darwin | osxcross: `CC=o64-clang GOOS=darwin make bootstrap`, `--cc o64-clang` |
| any → web | nothing beyond Go: the build is GOOS=js GOARCH=wasm without cgo |

`CC_<OS>_<ARCH>` (for example `CC_WINDOWS_AMD64`) replaces `--cc`.

## Prefab selection

By default the export includes unreferenced prefabs. To see which prefabs you can omit, run `aego export --check --trim-prefabs`. For dynamic lookups, pass the project directories to retain with `--prefab-folders prefabs/rooms,prefabs/props`. The report lists the decision for each prefab. Native code may look up any prefab, so projects with native modules retain them all.

Installer creation and notarization remain separate distribution steps.

## Web (D295)

For games that use their own touch controls, turn on **Web touch without virtual gamepad** in Project Settings → Project → Window. This writes `directTouch=true` in the `window` block of `project.aego`. Export again to omit the virtual pad and its event listeners. Keyboard and connected controllers still work. Projects without this field keep the standard pad.

`aego export --target web` builds the same runtime for `js/wasm` and writes a folder that any static server can host:

| File | Content |
|---|---|
| `index.html` | a full-window canvas, the loader with progress and errors, a fullscreen button |
| `loader.js` | fetches `data/files.json`, then `game.wasm`, the manifest and its payloads (one or more archives for Release, loose artifacts for Development and Debug), and starts the game |
| `wasm_exec.js` | the Go WebAssembly support script of the toolchain that built the game, its license in `licenses/Go.txt` |
| `game.wasm` | `cmd/aego-runtime` with `-tags aego_runtime`; release adds `-trimpath -s -w` |
| `data/` | `manifest.aetext`, the game archives or loose artifacts, and `files.json` with download sizes |
| `export.aetext` | as for desktop targets, plus `binaryGzip` |

The Go license is copied from `GOROOT/LICENSE`. For a distribution that installs Go in `<prefix>/lib/go` and its license in `<prefix>/share/licenses/go/LICENSE`, the exporter uses that packaged license instead. If neither file exists, the license field is omitted from `export.aetext`; install a complete Go toolchain before distributing the export.

For eligible files that shrink by more than 10%, the exporter writes a `.gz` copy and, when `brotli` is on PATH, a `.br` copy. Set `AEGO_WEB_BROTLI=off` to skip Brotli during local iteration. Serve these copies with `gzip_static` or `brotli_static` and use `application/wasm` for `.wasm`. Artifacts are named by content hash and can be cached forever; `index.html`, `game.wasm`, the manifest and `files.json` carry the export hash in their query strings.

The game reads its data from memory: the loader hands the bytes to the runtime, which mounts them with `vfs/memfs` after checking every file against the manifest. Settings and saves go to `localStorage` through `platform.UserFiles()` (a few MB per site, writes past the quota fail with an error); there are no log files and no crash bundles, the log goes to the browser console. Fullscreen and pointer lock need a click or key press first. URL parameters `?scene=`, `?seed=`, `?profile=` and `?debug=1` replace the command-line flags.

Checks: EXP010 warns about an asset kind the web runtime cannot load (none yet), EXP011 warns that a native module must build without cgo. The target budget is 8 MB gzip for `game.wasm`; `make site` exports the platformer to `site/demo/` and fails above it.

Sound plays through an AudioWorklet and starts after the player's first click or key press; nothing else is needed from the host. When `index.html` is served with `Cross-Origin-Opener-Policy: same-origin` and `Cross-Origin-Embedder-Policy: require-corp`, the page is cross-origin isolated and the audio output uses a SharedArrayBuffer ring, which can use a smaller reserve than the message transport. With COEP every resource the page loads must be same-origin or carry CORP or CORS headers, so add the two headers only when the game loads nothing from other origins. The export does not set them; the engine's own site sends them for `/play/` (`deploy/nginx.conf`).

## Editor app on macOS

`make editor-app` builds `.cache/Aego Editor.app` with the native menu bar: File, Edit, Scene, Play, Assets, Window and Help move from the window into the system bar. Create stays in the Scene View "+" and the Hierarchy menu. Shortcuts are shown in the menu and still go to the editor, so text fields keep their own keys.

## Materials, lighting and surface dependencies

Strict material checks validate current sources/includes against a frozen imported snapshot even while the editor can display last-good. Export includes prepared AESH4/AEMT1, semantic AETX3 textures, AERG4 normal/emission frame mappings and every transitive normal/emission/cookie/height-derived dependency. The runtime compiles prepared shader stages with its graphics driver; it does not import source, expand includes, generate normals or require glslang.

Missing explicit NormalMap/EmissionMap references and broken animated surface-channel pairs block strict export while preserving their IDs for repair. Atlas normal materials are validated with their own region metadata. Frozen hashes include the actual atlas page pixels, so a stale region descriptor cannot hide a changed page. Cookie semantics are checked from prepared CPU metadata without inventing a GPU-ready preview in a headless export.

`make site` exports the canonical `examples/platformer-stable` to `site/demo`, including its lighting sources and updated surface assets. Compare the export content hash and artifact manifest, not only the iframe HTML. Preparing this folder is not a public deploy. Hardware/OS/browser combinations not exercised by a build remain unverified independently of a successful export.
