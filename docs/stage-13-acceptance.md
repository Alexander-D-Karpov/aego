# Stage 13 acceptance record

Baseline checks on 30 November 2026. Base commit `ba0449b9dde3d73638c7fceecfdc14d00e43a951`. Stage 13 remains open. The results below refer to local tests in the mixed tree. 30 November working tree SHA-256: `bb7002c9bbd5a5dc7c2f326a46ebf7a4695c24982ce0cb90aef358dce6ab0604`. The digest covers sorted tracked and nonignored untracked file paths, each followed by a NUL and the raw SHA-256 of its contents. It excludes this report, missing files and Python bytecode cache directories.

4 December local source fingerprint after the CameraZone2D, project download and geometry checks: `913ce28915a4c6d8156289553ce14ff707976733d7dfd39795b9b8f81929d822` (5080 files, same digest rules). Individual checks below identify their fixture and environment.

4 December source fingerprint after the aqueduct, pixel runner, noise, streaming and TMX work: `e294227d43dfbc3e4551c39656d79cbcb32484d2465d8c16e796abb1a700c4b6` (5086 files). Browser timings below identify individual focused runs; the complete gate on a single revision is outstanding.

4 December project import checks: `ff20c7e533ff308043755c9fae319be6585994745c171eb44cf785d81e4df0ab` (5089 files, same digest rules).

4 December Tiled layer reimport checks: `2eb6bcabf41981737a03c92574bab88495863a2b5d51a9f1dc6e813d52fa00bd` (5091 files, same digest rules).

4 December multi-tileset and editable Try archive checks: `d8d0013eadef526661056693bedf416b1e220c3f8112b2cd6bea3bc50c9c2cf8` (5094 files, same digest rules).

On this tree the local documentation build produced 281 pages and 1626 entries. Chromium and Firefox each opened the English CameraZone2D Try, ran at least 30 frames, changed Zoom to 2.375 and downloaded the project through the page. In both runs the archived entry scene matched the edited document byte for byte and every ZIP entry passed `unzip -tq`. The prepared archive keeps the entry scene last so the WASM runtime can replace it without importing the general ZIP packager. Both documentation languages passed strict checks and `make depcheck` passed. Production pages and the full browser catalog remain outstanding.

4 December LDtk reimport source fingerprint: `49dcc419bc748d1351fa160c5b81372f9c30ef79fb043368249db2dd4a41441c` (5095 files, same digest rules).

4 December layer appearance and time checks: `fd23a27c9023d86821e6ec9937757ba8ad60cba45f37092717a6c656fd5dd27d` (5098 files, same digest rules).

Tiled and LDtk reimport now include appearance in the same document transaction as the cells. A headless editor test verifies inherited Tiled tint, opacity and offsets, including conversion to a non-square destination grid. It checks Undo/Redo, hide/show and a conflicting hand edit that prevents both a property change and a cell deletion. The CLI test checks the reopened LDtk IntGrid's origin and opacity, followed by a no-op reimport. Hidden layers use zero opacity so their collision components stay enabled.

The Play hitstop regression failed on the previous implementation when seeking to a frame that still had two active requests. The fixed recorder keeps their token identities, owners and deadlines along with the base scale. Tests cover release, expiration, historical speed, replay from a different clock epoch, bounded recording memory and branching. For the scene replay workload a dynamic crate falls onto a static platform while the recorded player moves and jumps. Position, velocity and awake state agree across all six render-cap and time-scale runs. The non-race replay allocation check measured 0.04 allocations per replayed frame on this local run. The time profiler reports fixed work against raw elapsed time, including interrupted frames and stalls. Editor Play and the documentation Try both passed a 30-second stall through their host update paths. The portal test also verified keyboard movement and camera tracking after the scene transition. Clock and Play history tests passed under JS/WASM.

12 December: the Health Try passed its 11 actions in headless Go, native SDL, Chromium and Firefox. The browser run took 28.16 s in Chromium and 16.14 s in Firefox on the local docs build. At that checkpoint the inventory rejected 33 component contracts.

The foundry approach now streams a scenery-only scene before the cavern portal. Four repeated platformer runs checked the first-level finish, portal and return route, and four checked that approaching the portal kept one player. StreamingArea2D, TilemapCollider2D and VirtualCamera2D passed the native, Chromium and Firefox action suites. AnimationPlayer and CameraFollow2D passed the native, Chromium and Firefox action suites on the local documentation build. The VirtualCamera2D tests compare the actual camera position during linear and quarter-speed blends.

The next registry pass found 52 Try scenes, 52 contracts and 14 components with unaccounted fields. They were Animator, AudioSource2D, Camera2D, Light2D, LightOccluder2D, LightingEnvironment2D, MaterialOverride, Motion2D, ParticleSystem2D, Body2D, DistanceJoint2D, RevoluteJoint2D, PostProcess and Tilemap2D. Five collider fixtures passed their headless physics assertions. Mesh2D, Camera3D and MeshRenderer passed their native Game View pixel comparisons. The Portal2D contract passed native, Chromium and Firefox, including entry into a named on-demand scene instance. These runs used local builds.

12 December, later local runs. Both physics joints, Body2D, Camera2D, Light2D, LightOccluder2D, LightingEnvironment2D, MaterialOverride, AudioSource2D, PostProcess and Animator passed headless runtime checks and native SDL/llvmpipe component trials. Animator used the prepared custom controller and root-motion attack clip. The clip emits the built-in Hit event with a float payload. The particle fountain then passed headless checks and its native component trial (73 seconds), including sprite-mask emission, flipbook, curves, reduced-motion policy and Game View comparisons. The SDL audio run used dummy output. Chromium and Firefox results are recorded separately when complete.

The editor import test for Tiled and LDtk placed the target on a separate layer, updated the resolved reference, detected ambiguous duplicate placements and restored the previous mapping with Undo.

The next static inventory passed for all 52 registered components, including the Tilemap2D tools that edit chunk data, IntGrid, locks and import ownership. All declared actions in the aqueduct passed the headless and native suites. Motion2D passed the native trial with the ceiling, ledge, platform, dash and scheduled-input fixtures. Restart retained edits and Undo history in the headless document test, and Step advanced a paused simulation by one tick. The older per-component matrix below records the original audit. Full nested fields, methods, signals, physical devices and production remain separate acceptance items.

The complete headless docsview suite passed in 214 seconds after the two joint workflows loaded their actual scripts and compared the revolute arm at matching fixed ticks. The prepared animation container passed dependency validation at both pack and decode. The dependency checker and its own tests passed after splitting the animation-aware codec from the asset layer.

Two open copies of a prefab scene with matching original NodeIDs now participate in one placement Apply. The integration test checked the additional child in both documents, local-edit conflict rejection, Undo, stable IDs on Redo and saving the source placement. Rename propagation also passed the editor integration test. The particle accessibility check used two worlds and a real settings override. Disabling the local preview preserved the user's Hide policy.

The aqueduct now exposes six tile editing tools through the English and Russian pages. Native, Chromium and Firefox applied both source imports and verified the saved project. The Health event panel also passed actual keyboard input, source, payload, tick, count and Reset checks on both local page languages in Chromium and Firefox. Disposing and reopening a Try world passed a headless regression.

The API inventory now checks 97 component methods and 26 signals across 52 components. Each registered member requires a matching call or emission and an observable functional outcome in the same action. The docs and coverage unit suites passed. Examples include pausing and reversing a clip, selecting an integer Animator stance, draining a finite particle emitter, reading live shader parameters and receiving Collected from an authored pickup. An earlier Firefox wave passed ten lighting, camera, physics, audio and post-processing trials. The matching Chromium group reached its 45-minute test timeout. The final catalog on a common build remains open.

Streamed terrain now retains its noise profile, signed 64-bit seed, encoded recipe and ownership cells. The navigation service shares a fixed work allowance between agents, and the behavior-tree tests resume bounded evaluation at the pending child. A patrol whose arrival radius contains both endpoints now emits one arrival.

The visited-region slot test now restores a damaged Health component, nested spawned crates with stable parents and positions, script data collected at unload and read after Ready, and a mined cell in the west cache. It passed twice in headless integration. The native Noise Try rendered all eleven tested comparisons, including exact one-octave and zero-gain equality. Chromium and Firefox exercised the three noise guides in English and Russian, including a profile, a live fBM field and a 3D slice. The custom PostFX channel/inversion action passed the native pixel gate and both browser gates.

The east cache now includes a carrier on five authored polygon floors. Headless gameplay verifies passage across the walkway, avoidance of the central gap and arrival at the dock. A 16-region mesh test and a 20-cell grid test compare independent searches running one expansion per tick and their resumed snapshots. Mesh tests exercise stale and cancelled requests, the CLI world-coordinate query and clearance along every segment of the copper walkway route. Native source-free exports of the platformer and top-down sample both ran successfully (346.01 s and 4.31 s for the respective tests, including packaging). Tile and savegame race tests and the visited-region integration tests passed. Noise and tile tests also passed in Node WASM with one Go scheduler thread.

The particle one-shot Try passed in Chromium and Firefox on the local batch-site build. The broader Animator, Motion and particle browser run reached its timeout before finishing. The offline evidence validator now verifies the post-setup baseline separately from the original reset state, requires complete schema field coverage and checks the actual edits made through author tools. Seventeen validator fixture tests passed, including compressed RGBA readback, truncation and decompression limits.

The SDL/OpenGL pixel tests passed for all eight rectangular tile transforms and for a moving sprite crossing the depth order of isometric tiles in adjacent chunks. The depth test also passed with the level translated to Y = −10,000 and +10,000. Targeted race tests passed for a shared ramp endpoint that changes after an adjacent chunk edit.

The two new SpriteRenderer depth experiments and the Tilemap2D depth-origin and batching experiments passed on native, Chromium and Firefox (English and Russian browser pages). SDL/OpenGL also compared the eight tile normal transforms with a CPU reference for debug normals and actual diffuse lighting. A missing TileID rendered magenta and then resolved to the replacement image after remapping, with the original saved cell reference preserved.

The elevation recipe now stores custom water and mountain thresholds. Undo, Redo, save, reopen and source-free host/web export passed on the custom-threshold fixture. Chromium 158 and Firefox 157 each matched all 256 rendered cells to the editor. The navigation mesh triangulates a concave walkable outline and respects its cutout with zero and positive clearance. Race and Node/WASM tests passed. A Scene View pointer test covers line preview, commit, cancellation on leaving the view and Escape. Numeric and pointer terrain lines share the same History operation.

## Verification on 13 December 2026

- [x] Reproduce the production image failure on `b585a8ee`. Dependency collection for Tilemap2D pulled SDL and OpenGL into the docs compiler. On `b75ad7f2` the collector lives in `modules/tiles/tiledeps`. The project dependency rules, Try artifacts and generator packages passed. The latter two ran with cgo disabled. The dependency checker itself requires a native toolchain to inspect all build variants.
- [x] Check the native failures from `b585a8ee` after updating the fixtures in `6ab91bfd`. The platformer test mounted the release archive, compared the exported assets with the editor cache and ran the game for 120 frames. The launcher downloaded the current example over loopback TLS. All five focused editor tests passed in 22.754 seconds.
- [x] Reproduce a Retry race on a warm Chromium page. Auto-start had already failed when the first click started a second request. The focused cold and warm runs on the local site each rejected corrupt WASM, diagnosed the missing dependency, recovered on the same page and passed Pause and Resume.
- [x] Build the production Docker image from `81ffc581` and verify it in an isolated HTTPS namespace. Studio verification covered 214 files. The probe matched 104 English and Russian pages to the catalog and recorded hashes for the registry, Try, the Go bridge, the demo and the playground. This was a local release rehearsal.
- [x] Exercise Scene View pointer events for terrain and freehand across cells −35 through −28. A local Go overlay connected the real input handler to a scene document. Preview left History untouched, one Undo cleared the entire stroke and Redo restored the cells and terrain neighbors. The separate Escape, out-of-bounds and repeated-visit tests passed.
- [x] Test the six-frame AnimationPlayer speed action on `3eeaed16` and compare Game View captures when changing sprite order. Moving the sprite behind the background changed pixels. Moving it between two positions in front changed only the Inspector. The native GL docsview group passed in 334.671 seconds.
- [x] Reproduce [run 668](https://git.akarpov.ru/sanspie/aego/actions/runs/668) on `b585a8ee`. The Linux build passed, checks failed and native authoring was skipped. The mixer could read five frames before the test consumed the ring. Three of 500 runs at the old revision failed. The synchronized decoder fixture in `0eedba0c` passed 2,000 repetitions with the race detector and the codec and mixer suites.
- [x] Run the Chromium Try UI script from `844a190f` against the `81ffc581` site. It passed the Health edit, history, both Reset paths, all three bilingual noise guides and the Motion2D reference comparison. The Game View alone had zero mismatches at the existing 0.1 pixelmatch threshold against the old reference. The refreshed toolbar and Inspector reduced whole-canvas mismatches to 0.413%.
- [ ] Repeat release verification against the final published commit and retain the production receipts.

- [x] Compare documentation screenshots with `shotdiff`. One X11 run stalled on a slow-frame notice. SDL offscreen with llvmpipe and six raster workers completed both themes. Programming now shows the cavern script folder and the new documentation groups. The dark image changed by 3.26% and the light image by 2.67%. After updating the pair, all 48 captures passed the original 3% comparison limit.

- [x] Gitea run 663 on `9d01ed9c` failed on five editor images after the palette groups and Design layout changed. The same five failed locally. Added the missing Levels and Navigation icons and Russian labels, reviewed the affected images and reran the full golden suite on the `1d070dc4` sources. It passed in 98.43 s with the original tolerances. The eight integration race groups in 663 ran with skips. Linux, Windows, macOS arm64 and macOS amd64 passed in GitHub run 49106333481 on `9d01ed9c`.
- [x] Verify TileSet availability during export in `44c362f4`. The export snapshot now supplies prepared TileSet bytes to validators. The two-set regression reports zero warnings for valid tiles and one per scene and prefab after removing a tile from the second set. All six example checks passed. The web export on `1d070dc4` no longer reported the seven spurious TIL001 warnings in the cavern.
- [x] Build the local site on `1d070dc4`. The 104 component pages matched all 486 action IDs per language, their typed payloads, input sequences and observed field lists. This checks the generated pages before interactive browser execution.

- [x] Separate shared projection into `core/grid2d` and resumable search into `navigation/grid` in `05248561`. The tile module retains the component API. Native race and WASM tests cover cancellation, revision changes and different search budgets. All 17 WASM package runs passed.
- [x] Recheck gameplay after the split. The native integration subset passed in 61.317 s including both games across eight seeds, cavern controls and camera, top-down saves and source-free execution.
- [x] Verify top-down region changes, F5 and F9 in Chromium and Firefox. An idle rerun reported no Chromium long tasks over 50 ms. The loaded run recorded 52 and 59 ms. Firefox did not provide long-task measurements. The remote drawing tests passed with simulated pen input in both browsers.
- [x] Match the inventory to the contracts. The 52 components declare 413 properties, 33 nested paths, 100 methods and 26 signals across 486 actions. Of these, 226 request frame comparisons. The Motion2D selector test observed [7, 0], 32 calls to Move and release after Reset on EN and RU in both browsers. Per-component results come from `componentCoverage` in the verified report.

- [x] Reproduce the bottom-left corner trap from Gitea run 655. Six out of ten seed-4 runs and all three direct corner probes failed before the change. Grunts now retreat while the hero recovers from contact damage. Both games passed six runs of all eight seeds, including the corner regression and the patrol/chase/attack replay.
- [x] Pin the two-level source and website scenes independently. Reconstruct the original platformer benchmark from the historical scene and file list and check its original project digest. The site graph exercises the playground build tag and the Remote Art browser test. All fixture tests, fast CI, both staticcheck passes and the editor and tile packages passed locally.
- [ ] Verify all 52 components in one run. The 590a154c run was interrupted during Animator and produced no final report. Recheck both published languages after deployment.

Warm headless Go 1.27.4, Linux amd64, i7-1260P, GOMAXPROCS=3, 300 ms benchmark samples. A 9×9 brush across four chunks took 0.170 ms including layer serialization and rebuild. Decoding a million cells at 15% occupancy took 7.24 ms. The 32×32 biome recipe with seed -9007199254740993 took 0.958 ms to generate, 0.203 ms to prepare and 0.0105 ms to activate. The 100-query grid benchmark took 114.85 ms for the batch with median 0.901 ms and p95 2.885 ms per query. These measurements cover CPU work on a shared development machine. The tick budget needs separate verification.

## Open work

The first full catalog run reached its 45-minute deadline with 14 of 52 components verified in all three environments. Three earlier failures were reproducible in camera output selection, following a moving target and switching light occluder geometry. The browser harness advanced multiple simulation frames per draw, while the camera's follow pose is evaluated during rendering. Presenting each controlled frame matched the native sequence. The three affected contracts then passed on both language pages in Chromium (658 s total) and Firefox (268 s total) with the original numeric and pixel limits.

Local candidate `317fd139` produced the English and Russian site and exported the platformer. Its compressed playground, platformer and Try runtimes were 8,344,087, 7,684,147 and 9,319,701 bytes. Candidate `590a154c` entered a fresh full catalog run. Both commits are local verification points. Production and release checks remain open.


Use this list for current work. The requirement table and component matrix below record the acceptance checks for each item.

- [x] Cover all 13 SpriteRenderer properties with edits, engine readback, Game View pixel comparisons and Reset on native.
- [x] Exercise 14 Tilemap2D settings in the native aqueduct scene, including actual stone sampling and placing a keystone from a second TileSet. Verify the prepared Inspector picker, Undo/Redo and the downloaded project.
- [ ] Run every component contract on native, Chromium and Firefox on the same commit.
- [x] Verify all declared property actions for Hurtbox2D and Checkpoint2D on native, Chromium and Firefox, including both local page languages and Reset.
- [x] Verify all seven CameraZone2D settings and ten actions on native, Chromium and Firefox. Exercise keyboard traversal and Reset on both local page languages.
- [x] Verify closed spline mesh/collision seams, corner limits and concave collision decomposition at small and translated coordinates on native and WASM.
- [x] Make the automation path query respect TileSet metadata, world placement and tag masks. Verified with the east relay fixture through the command registry.
- [x] Recover on the same RU component page after a corrupt WASM response in Chromium and Firefox. The loader unit test also covers a runtime that exits after signaling readiness.
- [x] Download the current Try project with its edited entry scene and source dependencies. Verified archive contents after real Chromium and Firefox downloads.
- [ ] Verify nested controls, methods, signals, restart and downloads across the catalog, then run the published RU/EN pages.
- [x] Paint an IntGrid line from numeric cell coordinates in the editor and through automation. Verify adjacent chunks and atomic Undo/Redo.
- [x] Inspect grouped TMX/TMJ maps and external TSX/TSJ tilesets through the project CLI command. Verify layer order, inherited appearance, object references, image dependencies and missing inputs.
- [x] Preserve LDtk layer IIDs, definition names and source tileset links. Detect a missing reader or mismatched external level. Inspect levels from multiple worlds, including external levels, through the project command.
- [x] Reimport a single-tileset Tiled cell layer into an existing Tilemap2D. Preview additions, updates, removals and conflicts, preserve independent hand edits across reopen, and restore the cells and baseline together through editor History.
- [x] Create editable TileSets from Tiled sources and merge multiple source sets into one tile layer. Verify sparse tile and animation IDs, collision contours, per-cell asset identity, conflict checks and dependency collection for scenes and prefabs.
- [x] Import an editable LDtk atlas, then merge the external layer’s baked visual tiles and IntGrid into an existing Tilemap2D by level and layer IID. Verify conflict rejection, no-op reimport after reopening and a single Undo/Redo for both kinds of cells.
- [x] Merge Tiled and LDtk layer offsets and opacity, including inherited Tiled tint and visibility. Include property edits and conflicts in preview, apply and Undo.
- [x] Import Tiled object groups and LDtk entity layers as editable child nodes. Reopen a saved scene, preserve stable object IDs, detect hand-edit conflicts and undo the complete layer import. External references to unloaded maps and unsupported shape conversions remain part of the import compatibility matrix.
- [x] Capture a 72-cell cavern stamp, rotate it into a different chunk through the project CLI and reopen the scene. Preview matched the saved placement, and repeating it preserved the file hash. The race-tested planner covers multi-layer mappings, all eight transforms, ID preservation and invalid extent rejection.
- [ ] Finish terrain authoring, rendered tile transforms, import compatibility, collision seams and multi-document prefab History (T03–T15).
- [x] Save the top-down hero and two visited regions using the QuickSave action, move away, then QuickLoad into a new scene and revisit both regions.
- [x] Seek the editor timeline to frame zero while a worker holds the east-cache artifact open. Release the read, verify the abandoned region stays absent, then re-enter and activate it from a second file read. The race test passed three runs.
- [x] Retain 16 closed reader/lease pairs after unmounting compressed 1 MiB level entries. The shared material stays readable and the GC releases every level archive. The VFS suite passed under the race detector.
- [ ] Finish gameplay save/load across instances, seek during I/O, activation ordering and shared-bundle lifetime measurements (T16–T21).
- [x] Place linked prefab instances with deterministic density and spacing. One stroke supports Undo/Redo and preserves manual edits. A CLI dry run on a copy of the cavern matched all three saved placements for seed `-9007199254740993`; reopening and repeating left the scene byte-identical.
- [ ] Finish navigation scheduling, AI, streamed procedural recipes and the NoiseProfile editor acceptance matrix (T22–T24).
- [x] Load packed scene entries on demand in Chromium and Firefox. In the route fixture each browser requested 12,406 of 15,324 archive bytes across 18 ranges.
- [x] Regenerate the west cache from its saved recipe during region preparation. Headless integration checks 128 generated cells and restores collected ore from the save slot. Both exported browser players visited two regions and restored the earlier slot.
- [x] Drive a dynamic sled across the seam between negative and nonnegative collision chunks in both directions.
- [x] Slice an atlas with pixel margin and spacing, repeat the slice, and undo/redo it through the source journal. The TileSet editor test preserves the existing tile name and ID, skips a remapped ID, and checks the reopened source.
- [ ] Finish per-level web loading, runtime regeneration, export memory and latency measurements (T25–T26).
- [x] Check fixed input edges, catch-up budgets, interrupted frames, a 30-second stall, hitstop timeline seek and recorded gameplay/rigid-body motion at 30/60/144 FPS (T01–T02).
- [x] Pair over a verified TLS connection with a one-time link and separate save permission. Use the shared editor History to undo a remote stroke, redo it, save and read back the pixel from the reopened source. The second delivery of Save receives a duplicate acknowledgement.
- [x] Draw, undo, redo and save through the Remote Art browser UI in Chromium and Firefox. The local loopback fixture took 6.19 s and 5.99 s respectively. It used mouse input.
- [ ] Run Remote Art on physical Android and iPad styluses, including pressure, sleep and reconnect (T27–T29).
- [x] Extract the grid/mesh query contract and scene-independent mesh solver. Existing tile components retain serialized identities. Clearance, portals and incremental search passed under native race and Node/WASM.
- [x] Switch the active desktop document during a real tablet stroke. The stroke completes on its original document, and desktop Undo and remote Redo restore the same pixels. Local desktop gestures retain their switch guard.
- [ ] Run the complete acceptance suite on one revision (T30), build the release, deploy the website and verify both published languages.

## Verification on 12 December 2026

The registry inventory now reports 52 demos, 413 top-level fields, 33 nested schema leaves, 100 methods and 26 signals. The static checker rejects missing edits for registered nested leaves, including lists with no populated element. Each result records the actions that set each leaf. The native mirrored-curve experiment passed after adding the tangent mode to its typed edit. Browser and native acceptance is tracked separately from this inventory.

The top-down slot regression initially failed because the hero returned to the authored spawn after loading. The hero now carries `save.Persist`, and the sample maps F5/F9 to QuickSave/QuickLoad. Three headless runs of `TestTopdownVisitedRegionsThroughGameSlot` exercised the gameplay actions with a private slot directory. Each restored the hero at the east cache, kept its destroyed marking absent and recovered the disabled west marking, modified IntGrid value and cell lock after visiting the unloaded west cache again.

The source-free native export ran for 600 frames. Chromium 158.0.8127.107 and Firefox 157.0 exercised F5 and F9 with both the development web export (`6c026c302a9d07fd`) and release web export (`7034be92049819ac`). The browser test read the quick slot, traversed the regions and verified that loading restored the earlier visit count. These exports were served locally.

NavMesh now includes points on a polygon edge and rejects the next representable float outside it. Before the fix the query accepted outside targets at two of the three tested scales. The spline collision provider now reflects in-place control-point edits, subdivisions and closure changes; widening a strip or moving a polygon vertex changes the affected contour revision. Changing a node’s position or its unused vertex ID counter preserves the revision. Invalid PolygonMesh2D vertices produce a blocking TIL002 diagnostic on the affected field. The tiles package passed headless, the new geometry tests passed with the race detector and on JS/WASM, and strict EN/RU documentation checks reported zero warnings and errors.

An earlier local registry check rejected 34 of 52 Try contracts. No Android devices were listed by ADB on this host. The deployed site responded to HTTP; no Stage 13 production browser sweep or tag was published in this pass.

The combined shape query returns polygon and spline contours on the same node and rolls back both outputs on a buffer budget error. The prepared fast CI suite passed after correcting a timing race in the native log test. The final working tree for these checks is `45129fa7a1ee7d7aac9a35b615e3e127fd07e27669f5aae9b3989471dc3573ef` (5098 files).

## Verification on 4 December 2026

Working tree SHA-256 after this pass: `da52085aed321eb860984065c539355d6e330bb49dd921ec7ede690079c1d9a2`, using the exclusions above. Addressed gates ran incrementally. A final suite on a single revision is outstanding.

The registry contains 52 component contracts. The latest static inventory rejects 34. Its diagnostics identify 293 missing schema-field edits or runtime-field observations. ParticleSystem2D has 48 outstanding fields, Motion2D has 34 and Tilemap2D has nine. Hurtbox2D now covers both contact shapes, their bounds, activation, damage scaling and the Health reference. Checkpoint2D exercises competing priorities, the trigger area, a separate landing node and repeat visits. The signal counter moves on the real Reached event. A death triggers the actual Respawn component. Both headless workflows passed. The focused native/Chromium/Firefox tests passed for all six Hurtbox actions (239.31 s) and all five Checkpoint actions (310.80 s). These used the locally built RU and EN pages. Both downloaded projects passed the CLI project check.

The streaming manager now deduplicates identical requests and replaces requests with a changed destination, placement or deadline. A race test verifies the old worker cannot publish and that a later deadline releases the old simulation barrier. A damaged level identity, destroyed-node reference or duplicate instance in a save is rejected before any previous visit is replaced.

The project command `tiles.preflight-tiled` reads external tilesets relative to their maps and resolves images relative to their tilesets. The paired XML/JSON fixtures check nested group order, combined opacity, color and offsets, an object reference and polyline vertices. The CLI smoke opened a TMX map and TSX atlas from separate directories, resolved the image AssetID, and returned the three source paths and the correct occupied layer bounds. An unresolved image yields TIL005. A missing external tileset fails the command. For existing Tilemap2D destinations, the editor Navigation panel and the command `tiles.import-tiled-layer` now merge one cell layer from a map with one tileset. Both use the persisted source layer ID and prior imported cells. The headless editor test applies sparse Tiled local ID 9 to destination tile 10, previews without changing history, and checks Undo/Redo. The command test saves and reopens a scene, renames the source layer, changes firstgid, then checks that a conflict prevents an unrelated cell update and that a later clean merge preserves a hand-painted cell. The built CLI passed dry-run, apply and a second process reopening the saved scene after a layer rename. Targeted race tests passed in the tiles and command packages, and the Tiled importer tests passed under Node JS/WASM. The editor History check ran headless. Automated widget clicks were not run for these controls.

The multi-tileset import fixture creates two editable assets from an external and an embedded source. Both use local tile zero. Reopening the scene resolves the two distinct asset IDs, and changing the source order and firstgid creates no edit. An explicit reassignment conflicts with the saved mapping. The XML/JSON fixture produces matching editable source, a sparse frame reference to TileID 10 and the same rotated rectangle, polygon and open chain. Unsupported ellipse collision produces TIL005. The scene and prefab importer now includes occupied chunk palette references in the dependency graph. The native and web release data tests read and decode both TileSets from mounted packages.

The LDtk layer merge now uses the source level and layer instance IIDs across renames. A headless editor test previews an external layer, imports a flipped tile at a negative coordinate and its logical IntGrid, then undoes and redoes both. A conflict in the IntGrid prevents an unrelated tile deletion. When the source no longer conflicts, removing the last visual tile preserves the independent logical edit. In a temporary project, the standalone CLI created a textured atlas, previewed and applied an external layer, and reopened it in another process without changing the scene bytes. Source placement warnings cover stacked and off-grid tiles. The import command refuses to flatten those layouts. The editor tests exercised the panel callback and document History. Browser interaction with these editor controls remains unverified. Both strict documentation checks (EN and RU) finished with zero errors and warnings. The LDtk importer tests also passed under Node JS/WASM. On the same tree the headless platformer keyboard and camera test passed in 3.95 s, and the cavern patrol and return test passed in 3.23 s.

The LDtk fixture checks the standard `__identifier`, stable layer IID, default opacity, hidden layer state, correspondence between a cell and the source tileset UID, and failure when an external level's IID differs from the project. Files that used the older `identifier` spelling for a layer still import. The standalone CLI test opened two worlds, loaded an external level, preserved their names and positions, resolved the image, and returned only the expected TIL006 warning for baked auto-layer rules. Both package suites passed on headless native. Targeted race tests passed for the importers and command registry, and the importer cases passed on JS/WASM under Node. Strict documentation checks completed with zero errors and warnings for each language.

A TMX regression imports a two-cell chunk crossing from −33 to −32, a flipped image, layer offset, visibility and opacity, and an image collection with sparse IDs and a forward animation reference. Frame durations of 45 and 180 ms survive the import.

All 11 SpriteRenderer actions passed the native, Chromium and Firefox screenshot comparisons, including Reset. Chromium took 833.09 s and Firefox 175.35 s for both page languages combined. Both source projects passed the CLI project check.

On the aqueduct fixture the 14-action rendered comparison took 792.61 s in Chromium and 447.26 s in Firefox, including both languages. A local single-action run of SpriteRenderer Filter took 7.09 s on native after the test binary started. The focused selector rejects unknown actions.

The chunk guide now overlays all 65 samples of the whole interval on the two independently drawn chunks and shows the hovered cell and value. The native Game View comparison found identical pixels after reversing the chunk order and different pixels after enabling the overlay or shifting the origin. Script tests distinguish all six seed boundary cases at a fractional point on native and WASM.

On Linux/amd64 (Core i7-1260P, Go 1.27.0, GOMAXPROCS=2), sampling a 2D field with 1, 4 and 16 octaves took 998, 2189 and 5793 ns per point. The corresponding 3D samples took 703, 2442 and 9062 ns. Filling a 256 × 256 field took 151.5 ms. All reported zero allocations. A separate 32 × 32 region at seed −9007199254740993 took 3.20 ms to generate its biome IDs, 0.877 ms to prepare the text scene containing that IntGrid and 0.057 ms to instantiate the prepared scene. These headless figures exclude I/O, GPU, physics insertion and subsequent rendering. The host also ran browser tests during measurement.

When all eight hitstop slots have owners, a new request returns zero. A regression verifies that each issued token still releases its own request and a freed slot can be reused.

At cell index 2147483647, a local fraction just below one can round the combined float64 position up to 2147483648. Noise now validates the index and fraction before combining them, then validates each transformed octave. Native race and Go/WASM tests cover the last cell, a 3D slice at that coordinate, and rejection at frequency one.

The CLI/MCP command `tiles.query-path` now reads the prepared TileSet associated with the scene. The command regression queries the east relay in a translated tilemap. It checks the world-space destination, the crossing cost of 0.5, an excluded tag and an overflowing mask. Missing Hurtbox2D owners are rejected by the Try bridge before editing scene history. The gameplay validator checks whether an explicitly referenced node or an ancestor actually supplies Health.

The Navigation & AI panel and the `tiles.paint-terrain` command use the same terrain-line calculation. A regression paints from cell −32 into its neighbor, checks the resulting visual tile in the preceding chunk at −33, and verifies erase, Undo, Redo and a repeated stroke. The automation regression also checks a dry run, invalid bounds and a missing rule against the unchanged document. The tests exercise the panel action and numeric parser separately. Pointer gestures remain open.

The NoiseProfile preview can regenerate the same seed. Its legend follows the active output range or terrain palette, and its grid shows individual cells once they are at least eight display units wide. A warm 256 × 256 field calculation and recoloring took 89.2 ms total with the null graphics device, spread over 32 sampling batches in the editor. Sampler preparation took 462 ns, raw Perlin2 took 157 ns, and raw Perlin3 took 575 ns. All four measurements reported zero allocations per operation on Linux/amd64, Go 1.27.0, Core i7-1260P, GOMAXPROCS=2, 500 ms benchmark target. Other tests shared the host. These measurements exclude physical GPU upload, presentation and UI interaction.

CameraZone2D now compares two competing shots with a fallback camera. All seven settings have behavioral assertions against the active camera, its center or its zoom. Tests cover entering the east zone, leaving both zones and returning to the overlap. The camera service now tests the target in zone-local coordinates so a rotated or mirrored outline matches the actual trigger. The downloaded project passed `aego check`.

The current project download captures a committed Inspector edit even before the next simulation frame. The Go package test verifies the scene, project file, script and metadata. Both page languages link to the correct entry scene and source package digest. The RU and EN strict documentation checks each reported zero errors and zero warnings. Chromium and Firefox each downloaded a valid ZIP containing the edited scene.

Closed spline joins now share both collision-edge endpoints. The geometry fixture checks a square loop, cumulative UV distance, miter limiting and rejection of a non-finite segment split. Oversized curves fail before allocating samples. Concave polygon fixtures verify the summed collision triangle areas for a tiny contour and a translated clockwise contour. Native package tests and targeted Go/WASM regressions passed. An asymmetric Bézier split also retained both adjacent handles and the sampled shape at 33 parameters.

## Verification on 3 December 2026

| Requirement | Implementation and exercise | Result |
| --- | --- | --- |
| Export the editor-authored elevation recipe | [Release regression](../editor/shell/noise_mask_export_test.go) bakes the unsaved preview, performs Undo/Redo, saves, reopens, then exports through the standard native and web release pipelines. It removes the source project before reading either release. Both releases resolve the TileSet and saved profile (seed `9007199254740997`). The captured recipe retains its distinct seed `-9007199254740993`. Regenerating the mask from each release matches the editor at every cell. | PASS |
| Display baked tiles in shipping players | The native release ran headlessly. The [browser probe](../tools/websmoke/noise-bake.mjs) reads the actual game canvas. Chromium 152.0.7977.82 and Firefox 157.0 each reproduced all 256 editor cell classifications after launch. The two-browser run with both builds took 164.66 seconds. | PASS |
| Package and load prepared resources | Release exports generate a v2 data manifest and one content-addressed `.aepak`. Native loads entries by file range. Web mounts the downloaded archive. The reader checks archive identity, manifest entries, byte ranges and payload hashes. Development exports and older v1 manifests retain their loose-file layout. | PASS for the source-free games, browser regression and archive tests. Independent physical web bundles and their streaming budgets remain open. |
| Inspect the dependency plan | `aego pak report` on a fresh copy of the top-down example identifies four distinct level bundles, one shared group and the core group. [Regression](../runtime/bundle/bundle_test.go) checks linked levels with identical short-ID prefixes and a common texture. | PASS |
| Tile geometry and materials | The tile renderer applies the same eight cell transforms as the collision builder. Tests exercise rectangular cells, an offset and a mirrored, rotated owner. Animated-tile extraction checks the frame's material and the atlas crop of the normal and RGB emission textures. | PASS in the Tiles package. Hardware lighting and all contact scenarios remain open. |
| Game regressions | Source-free native exports of platformer and top-down, portal traversal with input and camera follow, and four-region traversal with unload/reload. | PASS |
| Documentation and architecture | Both strict language checks passed. The localization check found 4859 English and 4859 Russian keys, with zero missing translations. The architecture dependency check passed. | PASS |
| State machine Try | The localized example shows Idle, Run and Stunned, reports the indices from Changed, and displays elapsed state time. Editing Initial, reordering States, keyboard transitions and Reset passed on native, Chromium and Firefox (105.42 s). A headless race regression removed the active state, requested it again, and successfully entered another state afterwards. | PASS for six top-level fields and the tested actions. |
| Kill zone Try | Both localized pages and native exercised tag matching, extending the right boundary over a stationary target, and walking a target into the original zone. Observations include actual Health.Dead for both targets and the rendered edge position. The three-environment check took 126.65 s. | PASS |
| Pickup Try | The English and Russian examples use a spawned token, two tagged targets and a counter driven by Collected. Four actions verify tag filtering, area expansion, repeat collection and return to the pool. Native, Chromium and Firefox passed, including frame comparisons and Reset (156.30 s). The generated project ZIP and its files matched the manifest hashes and the extracted project ran headlessly for 60 frames. | PASS for all four top-level fields and these actions. |
| Reproducible tile chunks | The v1 writer emits only referenced palette entries, in first-use order as it traverses cells. Painting, overwriting and erasing cells produces identical bytes to baking the same final cells. The release export probe on the new encoding reproduced all 256 expected cells in Chromium and Firefox (157.02 s). | PASS |
| Visited terrain and nested regions | An instance round trip through serialized save data retains a modified IntGrid value and a cleared lock. A chunk-only save retains the authored terrain of a newly loaded instance. A conflicting terrain edit keeps the instance loaded. Restoring an older save discards later unloaded visits; a rejected save leaves existing visits intact. Disabling a streaming owner captures its nested visit and cancels pending child activation. The top-down game traverses four regions and restores the edited IntGrid and locked cell. | PASS |
| Tile storage timing | Warm headless Go on a Linux/amd64 Core i7-1260P, one Go execution thread, three runs of ten operations, 1000×1000 cells, exactly 15% occupied, four tile variants. Encoding took 12.92–14.83 ms and decoding took 4.34–4.72 ms per layer. This measures the CPU serializer including base64. | Measured; excludes disk, GPU and physics activation. |
| TileSet navigation and streamed patrols | The editor and game query the placed tile alternative, including remapped IDs, cost, tags and clearance. The north relay drone goes around a wall. The east drone must cross the only marked opening. Loaded bounds changes resume a waiting agent. Headless regressions cover both games and both source-free native releases. | PASS |
| NavMesh availability | Two portals join the same pair of regions. Closing one leaves the other traversable. Closing both prevents travel in both directions. Reopening a region restores travel. A shared boundary can belong to either region allowed by the query mask. | PASS under native race detection and Go/WASM |
| Navigation timing | 100 queries on a warm 256×256 grid, Linux/amd64 Core i7-1260P, one Go execution thread, three runs of three batches. A batch took 84–96 ms. Per-query p50 was 0.59–0.78 ms and p95 was 1.97–3.00 ms. | Measured zero allocations per warm batch. The shared per-tick scheduler budget remains open. |
| NavAgent Try | All 17 actions ran on native and both localized pages in Chromium and Firefox. They cover ten schema fields, scripted commands, path endpoints, neighbor velocity and three terminal signals. The focused run took 217.57 s. The probe takes frames only for actions with image assertions and retains baseline, action and Reset observations for each action. | PASS for component behavior. Full catalog UI and production checks remain open. |
| Platformer portal | Scene changes keep portal state in the owning level manager. The destination resolves the requested spawn in the traveler's parent space. Rewind restores the pending destination and cooldown. The editor regression exercises D, Space and the follow camera after entering the cavern. A malformed scene fails before the development player replaces its active scene or ID. The web development export `d0a37ddf1de14c80` returned from the cavern by keyboard in Chromium 152.0.7977.82 at tick 269 and Firefox 157.0 at tick 274. Rendering continued after the return. | PASS in targeted editor, runtime and package checks |
| Component catalog and final gate | 52 component Try scenes are present. 38 contracts still fail the inventory check. | FAIL for complete catalog coverage. Full required CI, published catalog and physical Remote Art devices remain open. |

Local logs under `.cache/placement-tmp/` include `basin-packed-browsers.log`, `packed-games-final.log`, `packed-race-final.log`, `packed-wasm-final.log`, `packed-topdown-plan.json`, `pak-validation-final.log`, `packed-i18n.log`, `packed-depcheck.log` `fsm-inventory.log`, `fsm-race.log`, `fsm-browsers.log` `killzone-browsers.log`, `pickup-browsers.log`, `collect-bake-export.log`, `collect-chunk-benchmark.log` and `visit-final-*.log`. Navigation results are in `nav-try-browsers.log`, `nav-close-games.log`, `nav-close-wasm.log`, `nav-close-race.log`, `nav-web-game.log`, `nav-hundred.log` and `nav-inventory.log`. The module layout migration is scheduled immediately before the full run.

Final working-tree fingerprint for this pass: `548a6607246397b7a6ad2a3025cbd35347a6029a3d233a80248c952eadd9de14`. The base commit and digest convention are recorded above.

## Verification on 2 December 2026

Working tree SHA-256 `f2c3ff27fb7b904a8b38214eb46720906459edbda49ff8ccc61b2d7fe3e58ea4`, using the baseline convention above. The base commit is unchanged. The following checks apply to this local tree.

| Requirement | Implementation and check | Result |
| --- | --- | --- |
| Play through the cavern | [Portal regression](../tests/integration/platformer_cavern_test.go) exercises keyboard movement, jumping, camera follow, patrol and return. Both sample games also ran from native release exports with their source projects removed. | PASS |
| Bake the field shown in the editor | [Noise Bake](../modules/tiles/noise_bake.go) samples visible cell centers. Ordered terrain rules turn the resulting IntGrid into editable tiles in one scene history operation. The recipe stores the profile settings, seed, version, region and slice. | PASS for the tested editor flow |
| Regenerate, Undo and reopen | `TestNoiseMaskSceneHistoryAndReopen` checks actual tile IDs, idempotence, Undo/Redo and save/reopen. The scene also round-trips through AESC in a compressed pak. Edited, erased and locked cells survive regeneration. The same regression ran in native Go and Go/WASM under Node. | PASS. The subsequent release-export check is recorded on 3 December. |
| Cave ownership and terrain diagnostics | Cave regeneration uses shared ownership handling in the editor and CLI. A missing terrain pattern produces TIL003 with an executable fixture. Failed terrain classification preserves the original scene. | PASS for targeted tests |
| Noise documentation | [Field, chunk and biome guides](../modules/noise/res/docs) run the Go sampler through script bindings. Browser tests open each guide in English and Russian, interact with the scene and reset it. Native tests compare the field across chunk order and origin changes. | PASS in native GL, Chromium and Firefox. Editing every fBM parameter directly on the page remains open. |
| Tile collision geometry | `TestTileShapeProviderPreservesDiamondAndOpenChain` reads the actual contours for a diamond and a mirrored open edge. It checks the direction of the edge, disabling the collider and rollback when the destination buffer fills. The cavern and four-region traversal tests passed after the change. | PASS in the native race suite and Go/WASM. The cavern still uses its authored walkway for player physics. |
| Component behavior | The tilemap draws a four-chunk aqueduct. Five actions alter the rendered map. The shake example exercises five fields and overlapping impulses. Baseline images return after Reset. | PASS for both semantic probes in native GL, Chromium and Firefox. |
| Catalog and publication | The docs generator produced 281 pages. Both strict localized checks pass with zero warnings. The registry contains 52 public components and 52 Try scenes. The coverage gate reports gaps in 41 component contracts. The published Russian noise field URL returned HTTP 404. | FAIL for catalog completeness and that production URL. Complete production sweep, final CI, Android stylus and iPad/Pencil remain unverified. |

Local run logs include `guide-games.log`, `guide-native-platformer.log`, `terrain-transaction-wasm.log`, `visual-final-race.log`, `mask-final-browsers.log`, `shake-browsers.log`, `guide-final-{chromium,firefox}.log` and `closure-final-{en,ru}.log` under `.cache/placement-tmp/`.

## User workflows

- **Platformer.** `TestPlatformerCavernPatrolAndReturn` enters through the first portal, verifies the scout patrol and generated ore, drives the player with move/jump input, checks that the destination camera follows the moving player, and reaches the return portal. The expanded regression passed twice.
- **Top-down.** The main scene places four streamed regions. Visit the four floor markings to load them. The north and east relays have independent tile grids and patrolling drones. `TestTopdownStreamsFourRegionsAndRestoresEdits` traverses the regions, checks drone motion relative to the translated relay, unloads an edited region and verifies the edit on return. `TestTopdownExample` checks combat, pickups and patrol at the same simulated tick across runs.
- **Export.** `TestTopdownReleaseRunsWithoutSources` builds and runs the native release after removing the source project. The development web export includes five scenes and one tileset. `tools/websmoke/topdown-streaming.mjs` uses keyboard input and runtime region counters to check departure and return in Chromium and Firefox.
- **Authoring guide.** The Tiles guide describes area placement, margins, target tags and instance-local navigation in English and Russian. The docs generator built 277 pages. The component inventory gate still fails.

## Requirement coverage

| Requirement | Verification in this pass | Outstanding acceptance |
| --- | --- | --- |
| T01–T02 time and input | Fixed input tests cover zero-step and multi-step frames, held state through a streaming barrier, and replay. Engine and clock tests cover the interrupted fixed loop, pause/step, a 30-second stall, and the four/eight-step fast-forward budgets. Editor Play replays two overlapping hitstops across release and expiry. The platformer replay compares player movement and a falling rigid body on ticks 60, 120 and 180 at 30/60/144 render FPS. | Headless checks passed for these workloads. |
| T03–T04 coordinates and editing | Tiles negative-coordinate and cross-chunk stroke/undo tests. | Numeric terrain strokes now pass through editor History and the CLI/MCP command. Direct pointer painting in Scene View still needs acceptance. |
| T05–T08 tiles | Winding, normal direction, depth ordering, remapping, unequal animation durations and binary round trips in Tiles tests. | Art Studio reimport through the editor. Rendered transforms, diffuse normals, missing references, remapping and cross-chunk sprite order passed the local GL checks above. |
| T09–T14 authoring and geometry | Tiles tests cover multi-layer IntGrid with overrides, multi-tileset Tiled import, external LDtk levels, reimport conflict detection, Bézier split and collider decomposition. | Full import compatibility matrix and moving-body seam checks. |
| T15 prefab Apply | **Partial.** `TestPrefabEditorFlow` covers Apply, Undo/Redo, Revert, Unpack and reopening a saved scene. `TestApplyNearestThroughAddedPrefabPlacement` checks nested renames and applying a newly inserted nested prefab through both editor History and automation. | Other structural overrides and coordinated changes across multiple open documents. |
| T16–T18 instances and visited state | `TestSceneInstanceIsolationUnloadReloadAndGenerationGuard` checks independent IDs, unloading, destroyed-node tracking, serialized section round trip and restoration of disabled state and position. | Full gameplay-slot workflow with persistent player and runtime-spawned entities across multiple visited levels. |
| T19–T20 rewind and activation | Paired scene/service snapshot restores an active instance which can be unloaded again. Concurrent duplicate completions, failure, retry and stale generation are covered. Editor replay regression passes. | End-to-end editor seek while a real file read is outstanding. |
| T21 mount lifetime | `TestUnmountWhileOpeningRetainsBackingThroughFileClose` checks a worker opening a file during unmount. VFS packages passed with the race detector. | Shared-bundle memory measurements over repeated play/seek cycles. |
| T22–T24 navigation and generation | Grid clearance, bounded search, partial-path continuation, motion intent, stable chunk generation and noise golden tests pass. Two placed relay scenes exercise independent navigation grids. The editor path query uses the same world-space grid adapter. A regression test checks that a missing grid releases the movement intent and that restoring it resumes the original goal. Noise and Tiles tests also pass in Go/WASM under Node. | Deterministic activation timing and streamed regeneration of the editor-authored recipe. The 3 December check covers standalone native/web export, recipe readback and baked output. |
| T25–T26 packaging | Native source-free game releases, web development export and a packed web release displaying the editor-baked region. Pak reader corruption tests pass. | Per-level web fetch, memory and latency budgets, runtime activation of regenerated regions. |
| T27–T29 Remote Art | Remote package race tests cover dirty document editing, shared Undo, lost acknowledgements, and snapshot saves. | Real Android stylus and iPad/Pencil sessions, including network loss and device sleep. |
| T30 integration | Both example games run locally. Docs inventory finds 52 public components, 52 Try scenes and 52 contracts. The 12 December static inventory passed for all 52 top-level field and API contracts. | Complete property coverage, bilingual production smoke, full native/web UI and required CI on one final revision. |

## Noise performance

One local Go benchmark run on Linux/amd64, Intel Core i7-1260P, `go test -run '^$' -bench . -benchmem -benchtime=500ms ./core/noise`. Sampling 2D fBM with 1/4/16 layers measured 110/372/1090 ns per sample. The 3D measurements were 320/815/5747 ns. Filling a 256×256 field measured 47.1 ms. All seven cases reported zero allocations per operation. These measurements do not cover browser responsiveness, chunk activation, GPU uploads or tablet latency.

## Prefab Apply follow-up, 2 December 2026

Nested ownership was also exercised with Camp → Tower → Sensor. The editor applied a Lens rename to Sensor, updated direct and nested instances, and preserved node identities through Undo, Redo and reopening. The automation test ran both preview and write for a new Sensor placement inside Tower and read back the resulting scene and prefab from disk. A separate mutation check compared serialized instance mappings before and after Undo/Redo. The targeted integration and refactor suites passed twice under the Go race detector. The RU and EN guides were rebuilt.

The source instance and its siblings keep their node handles throughout a rename. The integration test also covers an independent local rename that equals the new inherited value, a conflicting external source edit before Undo, and a read-only project index. Scene and history tests check that observers see the completed rename, failed writes preserve the redo branch, and import callbacks can create their own history entries. The prefab guides describe the supported workflow in both languages. This follow-up did not rerun the full Stage 13 matrix.

2 December working tree SHA-256 (same convention): `1bcc61efa0beb4c7da718edc8d58d31f618836e759f64e78d6400cdadaca97e0`. The final prefab integration test passed twice under the race detector. The component inventory check still reported 43 incomplete contracts across 52 public components.

## Nested prefab placement in editor History, 2 December 2026

The editor integration test selects Tower as the owner of a newly inserted Sensor in Camp. Apply updates Tower and its instances in the open scene. Undo restores the local insertion, Redo restores the same serialized descendant IDs, and the saved scene loads with those IDs. A conflicting local edit blocks Undo and preserves the file and history position. A separate asset pipeline test changes ownership during import and verifies that both the source and the prepared artifact roll back. The targeted native Go tests passed twice with the race detector and the headless backend. The English and Russian guides built as part of the 277-page documentation site. Interactive GUI and multi-document operations remain unverified in this run.

Working tree SHA-256 excluding this report and Python bytecode caches: `a072279c06b79d4f2a0cd16186f5c3d0ee005f4d3fdc10d336844482ed5444c4`. Base commit: `ba0449b9dde3d73638c7fceecfdc14d00e43a951`.

## Gameplay, replay and Try verification, 2 December 2026

Base commit `ba0449b9dde3d73638c7fceecfdc14d00e43a951`. Mixed working tree SHA-256: `84f6b9c211c54b12f1e5c29abbd8b2dd8ed810867ddc35b4a3369e58946b5758`. The runs below occurred during this working-tree pass. The two export hashes identify the actual web builds exercised.

| Workflow | Observed result |
| --- | --- |
| Platformer portal | PASS. The editor Play test retained keyboard capture across the first portal, applied D and Space, and rendered the moving camera in a 715×1120 Game View. The gameplay integration test places the player at the first portal. In the destination it checks the scout, completed ore generation, resolved camera target and moving camera, then uses move/jump input to reach the return portal. The web test starts in the cavern and traverses back to the first scene using the keyboard. |
| Top-down streaming | PASS. A typed NoiseProfile with seed `-9007199254740993` drives ore placement in West Cache. The integration test compares all 128 cells across unload/reload and checks a separate hand-edited marker. The standalone native release ran after removal of the source project. |
| Web game runs | PASS. Chromium 152.0.7977.82 and Firefox 157.0 exercised leaving and returning to a streamed region and the platformer return portal. Development export content hashes were `6e99c1dfa022d939` (top-down) and `f2df7811c38f269a` (platformer). |
| Input recording | PASS. One tape replayed at 30/60/144 render FPS matched player position, velocity and grounded state at ticks 60, 120 and 180. Format v2 stores the input actually consumed by fixed ticks. Legacy tapes retain their frame-based behavior. A targeted race test also restores a keyframe between queued press and release edges. |
| Navigation | PASS for tested convex insets, collapsed regions, straight corridors, bidirectional funnel paths around a turn, portals closed by radius clearance and rejected oversize queries. Tiles, Input and Noise package tests ran in Go/WASM under Node. |
| Noise preview | PASS for the editor tests covering superseded work, the 3D slice, palette reuse and texture release. The default 256×256 field is calculated incrementally. The subsequent editor Bake and export checks are recorded above. |
| AudioZone2D Try | PASS. The native, Chromium and Firefox component probe checked parameter changes, rendered output and Reset. Browsers exercised both localized pages. A separate headless test measured the real mixer gain ramp. Listening quality on physical speakers remains unverified. |
| Component catalog | FAIL. The docs build generated 277 pages. The inventory found 52 public components with scenes and contracts; 41 contracts have missing schema coverage. The gate now lists each missing property. Exported reference metadata has zero reported documentation problems. TIL003, TIL001 and LVL001–003 now reproduce in documented example scenes. Five collider overlays use provider geometry. Their full behavioral matrices remain open. |
| Final gates | NOT RUN on this working tree: complete CI, production catalog smoke, physical Android stylus and iPad/Pencil acceptance. |

The navigation editor accepts the full unsigned 32-bit wall TileID and signed 64-bit cave seed. Unit tests cover the maximum TileID, a negative seed beyond JavaScript integer precision, and rejection before Bake for invalid inputs. The English and Russian catalogs now include the navigation controls and error messages. Terrain neighbor sampling, painting and clearing at the signed 32-bit coordinate limits passed native race and WASM checks.

### 12 December local checks

The component registry has 52 entries. The current static gate accepts 26 contracts and rejects 26. The field counts below refer to the registered top-level schema. Nested controls, public methods and events have additional acceptance requirements.

| Requirement | Implementation | Check and result |
| --- | --- | --- |
| Tile collision in Play | Static physics bodies receive tile polygons, authored chains, layer filters and one-way platform edges. Shapes report their tilemap owner in raycasts. | Race tests verified chunk invalidation, filters, owner transform, unloading and rewind. |
| Finish checkpoint and cavern entry | The foundry walkway extends beyond Finish to the portal. Its visible floor, edge collider and shadow contour share the new endpoints. | The recorded 2,400-frame lighting route, cavern patrol and return, and editor keyboard/camera transition all passed. |
| Scene placement and streaming | Placed child scenes use the fixed-boundary loading service. Area names can target a placement in the enclosing instance. | Headless Try verified loading, unloading, pinning, hysteresis, re-entry and changing the selected room. |
| Prepared Try assets | One invocation of gendocs checks every source project under the modules tree. | Eight source projects, including the streaming and tile collider examples, passed together. |

### Earlier Try coverage snapshot

The earlier static audit reported the following missing top-level field records. Later checks appear in the dated entries. This count excludes nested-property, method, event, device and interaction acceptance.

| Component | Missing field records |
| --- | ---: |
| `animation.AnimationPlayer` | 7 |
| `animation.Animator` | 10 |
| `audio.AudioSource2D` | 15 |
| `camera.CameraFollow2D` | 6 |
| `camera.VirtualCamera2D` | 8 |
| `engine.Camera2D` | 8 |
| `engine.Camera3D` | 10 |
| `engine.Light2D` | 14 |
| `engine.LightOccluder2D` | 6 |
| `engine.LightingEnvironment2D` | 6 |
| `engine.MaterialOverride` | 1 |
| `engine.Mesh2D` | 5 |
| `engine.MeshRenderer` | 6 |
| `gameplay.Motion2D` | 34 |
| `particles.ParticleSystem2D` | 48 |
| `physics.Body2D` | 14 |
| `physics.BoxCollider2D` | 5 |
| `physics.CapsuleCollider2D` | 6 |
| `physics.CircleCollider2D` | 5 |
| `physics.DistanceJoint2D` | 8 |
| `physics.EdgeCollider2D` | 7 |
| `physics.PolygonCollider2D` | 5 |
| `physics.RevoluteJoint2D` | 8 |
| `render2d.PostProcess` | 1 |
| `tiles.Portal2D` | 3 |
| `tiles.Tilemap2D` | 9 |

## Historical catalog verification matrix

The published site served build `4a32b816933e02930662f6a443cb25abe6050d090c55e237cbff5c44ae9b25f8` (commit `df3a92324e408774b060b335a9e50cfeafd05e93`). Of 104 RU/EN URLs, 86 served HTML with the expected Try target and 18 returned HTTP 404. The final column records only that HTTP and markup check. Published runtime interactions are pending.

Field counts refer to unique top-level schema paths named in the contract. A declared path alone does not establish semantic or UI behavior. Action IDs identify the individual experiments. Runtime results refer only to component-specific semantic probes verified during this pass. Each component also requires separate UI and production checks. Source and translations for each example are available through its DemoID.

| Component | DemoID and action IDs | Declared fields / registry fields | Static coverage | Native / Chromium / Firefox (RU + EN pages) | Published HTML EN / RU |
| --- | --- | ---: | --- | --- | --- |
| `animation.AnimationPlayer` | `animation.AnimationPlayer.play-once` · play-run-clip | 1 / 8 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `animation.Animator` | `animation.Animator.run-state` · advance-run-state | 1 / 11 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `audio.AudioListener2D` | `audio.AudioListener2D.active-listener` · use-camera-fallback | 1 / 1 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `audio.AudioSource2D` | `audio.AudioSource2D.start-loop` · start-loop | 1 / 16 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `audio.AudioZone2D` | `audio.AudioZone2D.world-gain` · raise-zone-gain, exclude-listener, route-to-sfx, walk-into-overlap, win-the-overlap, smooth-gain-transition | 5 / 5 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `camera.CameraBrain2D` | `camera.CameraBrain2D.output` · select-main-output | 1 / 1 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `camera.CameraFollow2D` | `camera.CameraFollow2D.snap-distance` · snap-after-teleport | 1 / 7 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `camera.CameraShake2D` | `camera.CameraShake2D.rotation` · enable-camera-rotation, stop-translation, faster-vibration, soften-partial-hit, let-hit-decay, add-second-hit | 5 / 5 | PASS | PASS | 200 + widget / 200 + widget |
| `camera.CameraZone2D` | `camera.CameraZone2D.zone-zoom` · zoom, priority, Target, Camera, Area, bounds, leave and return | 7 / 7 | PASS | PASS / PASS / PASS (10 actions, 501.58 s). Keyboard traversal and Reset passed in both browsers on EN and RU pages. | 200 + widget / 200 + widget |
| `camera.VirtualCamera2D` | `camera.VirtualCamera2D.priority` · select-close-camera | 1 / 9 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.Camera2D` | `engine.Camera2D.zoom` · zoom-in | 1 / 9 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.Camera3D` | `engine.Camera3D.fov` · narrow-field-of-view | 1 / 11 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.Light2D` | `engine.Light2D.intensity` · turn-off-warm-light | 1 / 15 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.LightOccluder2D` | `engine.LightOccluder2D.layers` · move-occluder-to-another-layer | 1 / 7 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.LightingEnvironment2D` | `engine.LightingEnvironment2D.ambient` · increase-ambient-light | 1 / 7 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.MaterialOverride` | `engine.MaterialOverride.script-instance-flash` · enable-instance-flash | 0 / 1 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.Mesh2D` | `engine.Mesh2D.order` · move-behind-sprite | 1 / 6 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.MeshRenderer` | `engine.MeshRenderer.double-sided` · show-back-face | 1 / 7 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `engine.PrefabInstance` | `engine.PrefabInstance.independent-copy` · enable-one-instance-script | 0 / 0 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `engine.Script` | `engine.Script.attachment-enabled` · enable-script | 0 / 0 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `engine.SpriteRenderer` | `engine.SpriteRenderer.order` · pixel runner, draw order, transform, material and filtering | 11 / 11 | PASS | PASS / PASS / PASS for 11 actions and Reset | 200 + widget / 200 + widget |
| `engine.Tags` | `engine.Tags.parent-queries` · replace-enemy-tag | 1 / 1 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `gameplay.Checkpoint2D` | `gameplay.Checkpoint2D.priority` · prefer-gray-checkpoint, move-area-above-target, use-green-landing, single-visit, count-repeat-visit | 4 / 4 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.Health` | `gameplay.Health.starting-hit-points` · 11 actions covering health, teams, immunity, death and pooling | 8 / 8 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.Hitbox2D` | `gameplay.Hitbox2D.damage` · damage-target, miss-active, miss-area, miss-shape, switch-teams, friendly-fire, push-right, radial-impulse, short-interval, one-activation, pulse-attack, activate-again, periodic-repeat | 10 / 10 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.Hurtbox2D` | `gameplay.Hurtbox2D.damage-multiplier` · double-damage, miss-corner, move-vulnerable-area, disable-hurtbox, route-hit-to-partner, strike-right-guard | 5 / 5 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.KillZone2D` | `gameplay.KillZone2D.tag-filter` · match-tag, extend-right-boundary, walk-into-zone | 2 / 2 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.Lifetime` | `gameplay.Lifetime.countdown` · shorten-lifetime, unscaled-paused, game-clock-paused, return-pulse, destroy-pulse | 4 / 4 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `gameplay.Motion2D` | `gameplay.Motion2D.speed-limit` · allow-movement | 1 / 35 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `gameplay.Pickup2D` | `gameplay.Pickup2D.tag-filter` · match-tag, expand-area, collect-twice, return-to-pool | 4 / 4 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.Respawn` | `gameplay.Respawn.delay` · respawn-now, retain-damage, retain-velocity, save-return-point, revive-at-marker, stop-at-marker | 4 / 4 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `gameplay.StateMachine` | `gameplay.StateMachine.initial-state` · start-in-run, stun, reorder-states | 6 / 6 | PASS | PASS / PASS / PASS | 200 + widget / 200 + widget |
| `particles.ParticleSystem2D` | `particles.ParticleSystem2D.rate` · start-emission | 1 / 49 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.Body2D` | `physics.Body2D.gravity-scale` · increase-gravity | 1 / 15 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.BoxCollider2D` | `physics.BoxCollider2D.bounce` · bounce-on-contact | 1 / 6 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.CapsuleCollider2D` | `physics.CapsuleCollider2D.bounce` · bounce-on-contact | 1 / 7 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.CircleCollider2D` | `physics.CircleCollider2D.bounce` · bounce-on-contact | 1 / 6 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.DistanceJoint2D` | `physics.DistanceJoint2D.length` · shorten-joint | 1 / 9 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.EdgeCollider2D` | `physics.EdgeCollider2D.bounce` · bounce-on-edge | 1 / 8 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.PolygonCollider2D` | `physics.PolygonCollider2D.bounce` · bounce-on-contact | 1 / 6 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `physics.RevoluteJoint2D` | `physics.RevoluteJoint2D.motor-speed` · turn-motor | 1 / 9 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `render2d.PostProcess` | `render2d.PostProcess.enabled` · disable-output-stack | 1 / 2 | FAIL | NOT RUN | 200 + widget / 200 + widget |
| `save.Persist` | `save.Persist.save-transform` · omit-transform, omit-enabled | 2 / 2 | PASS | NOT RUN | 200 + widget / 200 + widget |
| `tiles.NavAgent2D` | `tiles.NavAgent2D.speed` · increase-agent-speed, disable-direct-movement, widen-clearance, disable-patrol, arrive-at-start, stop-patrol, cancel-patrol, invalid-destination, small-retarget, keep-small-retarget, retarget-immediately, delay-retarget, detect-stall, wait-before-reporting-stall, separate-from-neighbors, disable-separation, use-first-neighbor | 10 / 10 | PASS | PASS / PASS / PASS | 404 / 404 |
| `tiles.PolygonMesh2D` | `tiles.PolygonMesh2D.generate-collision` · enable-collision, triangular-flag, allocate-vertex | 3 / 3 | PASS | PASS / PASS / PASS | 404 / 404 |
| `tiles.Portal2D` | `tiles.Portal2D.target-spawn` · change-target-spawn | 1 / 4 | FAIL | NOT RUN | 404 / 404 |
| `tiles.SceneInstance` | `tiles.SceneInstance.keep-loaded` · unload-room, pin-loaded, eager-room, place-garden, rename-instance, reload-room | 5 / 5 | PASS | headless PASS; browser rerun pending | 404 / 404 |
| `tiles.SpawnPoint2D` | `tiles.SpawnPoint2D.spawn-id` · rename-spawn | 1 / 1 | PASS | NOT RUN | 404 / 404 |
| `tiles.SplineMesh2D` | `tiles.SplineMesh2D.width` · widen-spline, limit-join, remove-colliders, smooth-arc | 4 / 4 | PASS | PASS / PASS / PASS | 404 / 404 |
| `tiles.StreamingArea2D` | `tiles.StreamingArea2D.load-margin` · leave-workshop, return-to-workshop, move-loading-zone, preload-from-road, retain-at-margin, keep-room-loaded, load-garden, require-garden-asset | 6 / 6 | PASS | headless PASS; browsers NOT RUN | 404 / 404 |
| `tiles.Tilemap2D` | `tiles.Tilemap2D.opacity` · aqueduct material, masonry, projection, sorting, filter and placement | 14 / 23 | FAIL | PASS / PASS / PASS for 14 actions and Reset | 404 / 404 |
| `tiles.TilemapCollider2D` | `tiles.TilemapCollider2D.one-way` · floor, collision filters, slide, rebound, one-way and shadow contours | 7 / 7 | PASS | headless PASS; browser run pending | 404 / 404 |

### 12 December — rewind, prefab saves and release downloads

| Requirement | Implementation and exercise | Result on the local working tree |
|---|---|---|
| T15 | Saving an open prefab stages the new source and each affected open scene before publication. The physics sandbox changes a crate tint, saves the source, undoes from the scene, and reopens the project. | The sandbox, editor flow and nested placement passed together. |
| T19 | The generated geometry rendering cache is registered as a derived world view. Rewind captures the level manager and authoritative components. | The headless integration subset covering keyframe budgets, coroutine waits, camera restoration, climbing, FSM state, enemy death and scrub-cache equivalence passed in 30.34 s. |
| T25 | The web export marks a multi-scene archive for ranged reads. The player mounts its verified table and requests each compressed entry through the existing pak reader. A static server may return the entire archive on its first request. | Eight Node loader tests passed, including valid ranges, cached whole-file fallback, short and oversized payloads, mismatched Content-Range, cancellation and runtime rejection. |
| Noise bake | Edit seed and water/mountain thresholds, bake, Undo/Redo, save and reopen, then run the packed game. | All 256 expected cells matched the source-free native, Chromium and Firefox exports in the 268.51 s integration check. |

The broad headless authoring run found outdated canonical example files and registry goldens as well as the rewind and prefab-save regressions above. The canonical example and module registry fixtures were regenerated with the engine serializer. The release tag, deployment, physical tablet tests and final catalog gate remain open.
