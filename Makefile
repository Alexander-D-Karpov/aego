GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
NATIVE := .cache/native/$(GOOS)_$(GOARCH)
SDL_VERSION := $(shell awk -F= '$$1=="version"{print $$2}' third_party/sdl/version.txt)
STAMP := $(NATIVE)/.sdl-$(SDL_VERSION)
SMOKE_FRAMES ?= 600
DEMO ?= basic
UI_FONT ?= $(CURDIR)/third_party/fonts/Inter-Regular.ttf
DOCS_REPO ?= https://git.akarpov.ru/sanspie/aego
DOCS_BUILD_ARGS ?=
FUZZTIME ?= 15s
STATICCHECK_VERSION ?= v0.8.2
STATICCHECK = python3 -B tools/ci/staticcheck_runner.py $(STATICCHECK_VERSION) --
# Benchmarks run pinned to one CPU.
BENCH_COUNT ?= 10
BENCH_CPU ?= 2
BENCH_PIN = $(shell command -v taskset >/dev/null && echo taskset -c $(BENCH_CPU))
EDITOR_VERSION ?= 0.1.0
EDITOR_ICON ?= app/brand/png
EXPORT_SMOKE = $(CURDIR)/.cache/export-smoke
EXPORT_HOME = $(CURDIR)/.cache/export-home
CHROMIUM ?= $(shell command -v chromium || command -v chromium-browser || command -v google-chrome)
WEB_SMOKE = cd tools/websmoke && CHROMIUM=$(CHROMIUM) node smoke.mjs --site=$(CURDIR)/site
WASM_BUDGET = 8388608
WEB_DEMO_PROJECT ?= examples/platformer-stable
WEB_DEMO = cd tools/websmoke && CHROMIUM=$(CHROMIUM) node demo.mjs --site=$(CURDIR)/site
WEB_DEMO_EXPORT = sh tools/site-demo.sh site/demo $(if $(filter examples/platformer-stable,$(WEB_DEMO_PROJECT)),--fix-checkpoint-gap,)
WEB_DEMO_BUDGET = @size=$$(stat -c %s site/demo/game.wasm.gz); echo "demo game.wasm.gz: $$size bytes"; \
	if [ $$size -gt $(WASM_BUDGET) ]; then echo "the web demo is over the 8 MB gzip budget"; exit 1; fi
TRY_BUDGET = 10485760
STORY_AUDIO = $(if $(filter 1,$(AEGO_CI_PREPARED)),sh ../ci/env/virtual_audio.sh)
WEB_STORY = cd tools/websmoke && CHROMIUM="$(CHROMIUM)" $(STORY_AUDIO) node story.mjs $(CURDIR)/site $(CURDIR)/.cache/story-try
WEB_TRY = cd tools/websmoke && CHROMIUM=$(CHROMIUM) node try.mjs --site=$(CURDIR)/site
WEB_AUDIO = cd tools/websmoke && CHROMIUM=$(CHROMIUM) node audio.mjs --site=$(CURDIR)/site
WEB_THEME = cd tools/websmoke && CHROMIUM=$(CHROMIUM) node theme.mjs --site=$(CURDIR)/site --out=$(CURDIR)/.cache/web-theme
WEB_BENCH_BROWSERS ?= chromium,firefox
WEB_BENCH_ARGS ?=
WEB_BENCH_BASELINE ?= $(CURDIR)/.cache/web-bench.base.json
WEB_CURRENT_BASELINE ?= $(WEB_BENCH_BASELINE)
WEB_STAGE12_BENCH_RUNS ?= 1
WEB_PLATFORMER_BENCH_RUNS ?= 1
WEB_BENCH = cd tools/websmoke && CHROMIUM=$(CHROMIUM) node bench.mjs --site=$(CURDIR)/site \
	--replay=$(CURDIR)/tests/integration/testdata/platformer_run.aeinput \
	--out=$(CURDIR)/.cache/web-bench.json --baseline=$(WEB_CURRENT_BASELINE)
TRY_SIZE_CHECK = size=$$(stat -c %s site/try/aego-docs.wasm.gz); echo "aego-docs.wasm.gz: $$size bytes"; \
	if [ $$size -gt $(TRY_BUDGET) ]; then echo "the docs runtime is over the 10 MB gzip budget, see make try-size"; exit 1; fi
# Module targets, appended by modules/*/module.mk.
MODULE_CI :=
MODULE_BENCH_ALLOCS :=
MODULE_BENCH_BASELINE :=
# Extra bench-compare scenarios, "package:pattern". Scenarios of one package share a .bench file, joined into one -test.bench regexp.
MODULE_BENCH_COMPARE := ./tests/integration:RewindScrub
BENCH_PHYSICS_PKGS :=
.DEFAULT_GOAL := bootstrap
-include modules/*/module.mk
include tools/artstudio/release/release.mk

.PHONY: materials materials-check dmg nsis-check test-update clean-root appimage bootstrap build test test-nonative test-editor test-runtime test-gl vet lint depcheck smoke run genfont genicons icons icons-doc res genpreviews golden golden-update site-headless bench bench-baseline bench-scripts bench-build bench-compare bench-profile bench-scripts-run bench-allocs playground playground-size site site-check cli example example-platformer check-all ci clean fuzz runtime export-smoke editor-app shaders test-wasm web-smoke web-smoke-update web-bench web-bench-baseline try-size shots shots-check affected quick check-camera check-audio check-gameplay check-mutate check-editor check-web check-docs i18n-check pkgsize

# Run in a protected snapshot: site and npm ci replace generated output.
COMPONENT_TRY_SITE ?= $(CURDIR)/site
COMPONENT_TRY_REPORT ?= $(CURDIR)/.cache/component-try.json
COMPONENT_TRY_EVIDENCE ?= $(CURDIR)/.cache/component-try-evidence
TRY_ENVIRONMENT ?= native
.PHONY: try-experiment component-try web-deps
try-experiment: export AEGO_TRY_COMPONENT = $(COMPONENT)
try-experiment: export AEGO_TRY_EXPERIMENT = $(EXPERIMENT)
try-experiment: export AEGO_TRY_ENVIRONMENT = $(TRY_ENVIRONMENT)
try-experiment: export AEGO_TRY_SITE = $(COMPONENT_TRY_SITE)
try-experiment:
	@test -n "$$AEGO_TRY_COMPONENT" || { echo 'Set COMPONENT to a public component ID' >&2; exit 2; }
	$(GL_ENV) go test -tags 'aego_editor aego_gltest' -count=1 -timeout 45m -run '^TestSelectedTryExperiment$$' -v ./app/docsview


web-deps:
	@case "$${AEGO_CI_PREPARED:-0}" in \
	  0) cd tools/websmoke && npm ci --no-audit --no-fund ;; \
	  1) python3 -B tools/ci/prepared_web_deps.py --root "$(CURDIR)" ;; \
	  *) echo "Invalid AEGO_CI_PREPARED value" >&2; exit 2 ;; \
	esac

component-try: site web-deps
	CHROMIUM=$(CHROMIUM) AEGO_REMOTE_BROWSER=1 go test -count=1 -run '^TestTabletBrowserDrawUndoSave$$' -v ./tools/artstudio/remote
	CHROMIUM=$(CHROMIUM) AEGO_TRY_SITE=$(COMPONENT_TRY_SITE) AEGO_DEMOCHECK_REPORT=$(COMPONENT_TRY_REPORT) AEGO_DEMOCHECK_EVIDENCE=$(COMPONENT_TRY_EVIDENCE) $(GL_ENV) bash tools/acceptance-check.sh component-try

# Real Linux GIO dispatch, in a temporary HOME/XDG profile, without confirming or installing a remote project.
REMOTE_EXAMPLES_OUT ?= $(CURDIR)/.cache/remote-examples/os
.PHONY: remote-examples-check
remote-examples-check: cli
	python3 -B -m unittest discover -s tools/ci -p test_protocol_install.py
	$(GL_ENV) python3 -B tools/ci/remote_protocol_linux.py --binary "$(CURDIR)/.cache/bin/aego" --out "$(REMOTE_EXAMPLES_OUT)"

XVFB := $(shell command -v xvfb-run 2>/dev/null)
GL_OVERRIDE = MESA_GL_VERSION_OVERRIDE=3.3 MESA_GLSL_VERSION_OVERRIDE=330
ifneq ($(XVFB),)
GL_ENV = $(XVFB) -a -s "-screen 0 1280x720x24" env SDL_VIDEODRIVER=x11 SDL_AUDIO_DRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 GALLIUM_DRIVER=llvmpipe $(GL_OVERRIDE)
else
GL_ENV = env SDL_VIDEODRIVER=offscreen SDL_AUDIO_DRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 GALLIUM_DRIVER=llvmpipe $(GL_OVERRIDE)
endif

VET_PKGS = $$(go list ./... | grep -v -e '/gpu/gl33/gl$$')
LINT_PKGS = $$(go list ./... | grep -v -e '/gpu/gl33/gl$$' -e '/modules/audio/core/codec/vorbis/internal/' -e '/render/text/internal/typelib/')

bootstrap: $(STAMP)

$(STAMP): third_party/sdl/version.txt tools/bootstrap-native.sh
	bash tools/bootstrap-native.sh

build: bootstrap
	go build ./...

# Every package minus the dev-only ones, as defined by depcheck runtimeForbidden.
RUNTIME_PKGS = $$(go run -tags aego_nonative ./tools/depcheck -runtime-pkgs .)
# Go's WASM bootstrap has a fixed argv/env buffer. Keep host CI variables out of the guest.
WASM_EXEC = env -i PATH='$$PATH' GOMAXPROCS=1 '$(shell go env GOROOT)/lib/wasm/go_js_wasm_exec'
WASM_TEST_PKGS = ./tests/wasm ./runtime/player ./script/debugger ./script/vm ./script/runtime ./platform/input ./gpu/internal/glstate ./modules/audio/core/workerproto ./core/noise ./core/grid2d ./modules/navigation/ai ./modules/navigation/grid ./modules/navigation/mesh ./modules/tiles ./format/uidoc ./render/text/shaped ./modules/gameui

# The full integration package can exceed a cumulative 30-minute -race limit on smaller runners.
.PHONY: test-race-packages test-race-editor test-race-integration
.NOTPARALLEL: test
test: export SDL_AUDIO_DRIVER := dummy
test: export SDL_AUDIODRIVER := dummy
test: test-race-packages test-race-editor test-race-integration

test-race-packages: bootstrap
	@set -eu; \
	packages="$$(go list ./...)"; \
	printf '%s\n' "$$packages" | grep -Fqx 'go.akarpov.ru/aego/tests/integration'; \
	printf '%s\n' "$$packages" | grep -Fqx 'go.akarpov.ru/aego/app/edit'; \
	others="$$(printf '%s\n' "$$packages" | grep -Fvx -e 'go.akarpov.ru/aego/tests/integration' -e 'go.akarpov.ru/aego/app/edit')"; \
	[ -n "$$others" ]; \
	go test -race -count=1 -timeout 30m $$others

test-race-editor: bootstrap
	SDL_AUDIO_DRIVER=dummy SDL_AUDIODRIVER=dummy AEGO_EDITOR_RACE_PROGRESS=1 go test -race -count=1 -timeout 30m -v ./app/edit

test-race-integration: bootstrap
	python3 -B -m unittest discover -s tools/ci -p test_integration_race.py
	python3 -B tools/ci/integration_race.py $(if $(filter 1,$(AEGO_INTEGRATION_ALLOW_UNBORN)),--allow-unborn,)

test-editor: bootstrap
	go build -tags aego_editor ./...
	go test -count=1 -tags aego_editor ./editor/... ./app/... ./sdk/... ./modules/...

test-runtime: bootstrap
	go build -tags aego_runtime $(RUNTIME_PKGS)
	go test -count=1 -tags aego_runtime $(RUNTIME_PKGS)

# Engine on gpu/null under Node, plus the js packages compile (D289).
test-wasm:
	GOOS=js GOARCH=wasm go build ./cmd/aego-playground ./platform/web ./gpu/webgl2 ./engine
	GOOS=js GOARCH=wasm go build -tags aego_runtime -o /dev/null ./cmd/aego-runtime
	@if GOOS=js GOARCH=wasm go list -tags aego_runtime -deps ./cmd/aego-runtime | grep -E '^go[.]akarpov[.]ru/aego/(platform/sdl|gpu/gl33|asset/pipeline|asset/importers|editor)'; then echo "the web runtime pulls a native, pipeline or editor package"; exit 1; fi
	GOOS=js GOARCH=wasm go build -tags aego_editor,aego_try -o /dev/null ./cmd/aego-try
	GOOS=js GOARCH=wasm go test -tags aego_editor,aego_try -count=1 -exec="$(WASM_EXEC)" -run '^TestPlayWithoutTimeline$$' ./app/docsview
	@if GOOS=js GOARCH=wasm go list -tags aego_editor,aego_try -deps ./cmd/aego-try | grep -E '^go[.]akarpov[.]ru/aego/(platform/sdl|gpu/gl33|editor/shell|editor/panels/|asset/importers/script)' | grep -vE '^go[.]akarpov[.]ru/aego/editor/panels/(inspector|gameview)$$'; then echo "the docs runtime pulls a native, shell or extra panel package"; exit 1; fi
	GOOS=js GOARCH=wasm go vet ./platform/web ./gpu/webgl2
	GOOS=js GOARCH=wasm go test -count=1 -exec="$(WASM_EXEC)" $(WASM_TEST_PKGS)
	GOOS=js GOARCH=wasm go test -tags aego_scenario -count=1 -exec="$(WASM_EXEC)" -run '^TestAirlockIncident$$' ./tests/storyreplay
	GOOS=js GOARCH=wasm go test -count=1 -exec="$(WASM_EXEC)" -run '^TestModuleCombinationMatrix$$' ./tests/modulecheck
	GOOS=js GOARCH=wasm go test -count=1 -exec="$(WASM_EXEC)" -run '^TestNoiseField' ./modules/tiles
	GOOS=js GOARCH=wasm go test -count=1 -exec="$(WASM_EXEC)" -run "^TestWebAudio" ./platform/web
	GOOS=js GOARCH=wasm go test -count=1 -exec="$(WASM_EXEC)" -run '^TestCanvas(SurfaceRevision|TintReuse)$$' ./engine ./render
	GOOS=js GOARCH=wasm go test -exec="$(WASM_EXEC)" -count=1 -run '^(TestInputFence|TestFencedWeb)' ./platform/web
	GOOS=js GOARCH=wasm go test -exec="$(WASM_EXEC)" -count=1 -run '^TestDiscardTextEdit' ./ui/core
	GOOS=js GOARCH=wasm go test -exec="$(WASM_EXEC)" -count=1 -run '^TestValidateVolatileStates' ./editor/core/code
	GOOS=js GOARCH=wasm go test -tags aego_nonative -exec="$(WASM_EXEC)" -count=1 -run '^(TestBrowserWorker|TestGuardedPreviewSeek|TestGuardedMemorySeek|TestGuardedPreviewMemorySeek|TestPreviewRejectsChangedCachedMemorySource|TestPreviewAcceptsRestoredCachedMemorySource|TestPreviewMemoryWithoutDecodeProof|TestPreviewProof)' ./modules/audio
	GOOS=js GOARCH=wasm go test -tags aego_nonative -exec="$(WASM_EXEC)" -count=1 -run '^TestSourceAnalysisUnavailableLocalized$$' ./modules/audio/editor

.PHONY: test-native-packages
test-native-packages test-nonative: export SDL_AUDIO_DRIVER := dummy
test-native-packages test-nonative: export SDL_AUDIODRIVER := dummy
test-native-packages test-nonative:
	@set -eu; \
	packages="$$(go list ./...)"; \
	printf '%s\n' "$$packages" | grep -Fqx 'go.akarpov.ru/aego/tests/integration'; \
	others="$$(printf '%s\n' "$$packages" | grep -Fvx 'go.akarpov.ru/aego/tests/integration')"; \
	if [ "$@" = test-nonative ]; then \
		others="$$(printf '%s\n' "$$others" | grep -v -e '/platform/sdl$$' -e '/gpu/gl33$$' -e '/gpu/gl33/gl$$')"; \
	fi; \
	[ -n "$$others" ]; \
	go test -count=1 $(if $(filter test-nonative,$@),-tags aego_nonative) $$others
	python3 -B tools/ci/integration_race.py --profile $(if $(filter test-nonative,$@),nonative,native) $(if $(filter 1,$(AEGO_INTEGRATION_ALLOW_UNBORN)),--allow-unborn,)

# Tests needing a real GL context (offscreen SDL + llvmpipe).
test-gl: bootstrap
	$(GL_ENV) go test -count=1 -tags aego_gltest ./tests/gl/
	$(GL_ENV) go test -count=1 -tags aego_gltest -run '^TestModuleCombinationNative$$' ./tests/modulecheck
	$(GL_ENV) go test -tags aego_gltest -count=1 ./ui/richtext ./editor/panels/agent
	$(GL_ENV) go test -tags aego_gltest ./modules/render2d/editor -run '^TestArtAlphaPickerRenderedPixels$$' -count=1 -v
	$(GL_ENV) go test -tags aego_gltest ./modules/audio/editor -run '^Test(StereoWaveRenderedPixels|AudioTransportRenderedLayout|AudioDocumentWaveLayout)$$' -count=1 -v
	$(GL_ENV) go test -tags aego_gltest ./app/edit -count=1 -run '^Test((Material|Lighting|ImageAsset|ArtScene)AuthoringWorkflowNative|GameUIScreenAuthoringNative|AudioDocumentWaveNative|AudioSourceAnalysisNative|ArtTimelineDurationNative|ArtEffectTemplateNative|ArtWorkingAlphaShadowNative|AuthoredFlipbookParticleGameViewNative|VFXCanvasAndParticlePresetNative|PlatformerEditSourceArtNative|ArtPNGDoubleClickWithInspectorInAssetsDock|LinkedSourcePromptNativeLayout|PlatformerSlicedPNGCopyNative|PlatformerSlicedPNGGameUndoExportNative|RemoteProtocolLauncherNativeConfirmation|RemoteLauncherNativeConfirmation|RemoteLauncherClonesOverLocalTLS|CreateMenuFilePromptKeepsNativeKeyboardFocus|CreatePixelArtNativeEnterWaitsForConfirmation|AssetsEmptyGridContextMenuSDL|PlatformerVignetteGameView|PostFXEditPreviewWithoutPlay|CameraInspectorShowsRenderedPostStatus|PostFXAndParticlePresetThumbnails|ColdPostMaterialPreviewAndThumbnail|DiagnosticComposerConsoleProfilerNative|ScriptToolbarNative|DeveloperGuidesNative|SceneViewCaptureAfterEndFrameGL|SceneViewCaptureOrientationMatchesDisplayGL|SceneView3DShows2DSpritePixels)$$'
	$(GL_ENV) go test -tags aego_editor,aego_gltest -count=1 -run '^(Test(Mesh2D|SpriteRenderer)TryNativeVisibleOrderAndReset|TestComponentContractProbeRunsNativeAndRejectsUnrunWeb|TestComponentContractObservationWarmupNative|TestNativePersistReadyRequiresLoadedWorldTicks|TestNativePersistComponentWaitsForDelayedWorker|TestNativePersistContractPreservesGate|TestTryGameViewportExcludesInspectorNative|TestPhysicsBackedComponentDemosNative|TestCameraShakeComponentDemoDrivesRealCamera|TestBrowserProcessDeadlineFailsClosed|TestControlledGuideRealNativeViewportAndReset|TestAqueductTileEditsChangeGameView|TestSpritePropertyEditsChangeGameView|TestNoiseGuideGameViews)$$' ./app/docsview
	$(GL_ENV) SDL_AUDIO_DRIVER=dummy AEGO_PLATFORMER_SHOTS=$(CURDIR)/.cache/stage12/lighting-route AEGO_PARTICLE_SHOTS=$(CURDIR)/.cache/stage12/particle-route AEGO_POSTFX_SHOTS=$(CURDIR)/.cache/stage12/postfx go test -tags aego_gltest -count=1 -run GL\|Screenshots ./tests/integration/

vet: bootstrap
	go vet -cgocall=false -unsafeptr=false $(VET_PKGS)
	go vet ./platform/sdl

lint: bootstrap
	$(STATICCHECK) $(LINT_PKGS)
	$(STATICCHECK) -tags aego_editor ./editor/... ./app/... ./tests/...

# All graph variants, the semantic pass and the negative rule tests.
depcheck:
	go run -tags aego_nonative ./tools/depcheck -v .
	go test -tags aego_nonative -count=1 ./tools/depcheck

smoke: bootstrap
	go run ./cmd/sandbox --demo headless --frames $(SMOKE_FRAMES) --strict-allocs --alloc-profile $(CURDIR)/.cache/traces

run: bootstrap
	go run ./cmd/sandbox --demo $(DEMO) $(ARGS)

# Regenerate the embedded bitmap font atlas into engine/res/fonts.
genfont:
	cd tools/genfont && go mod tidy && go run . -ttf $(UI_FONT)

# Regenerate the committed resources: the icon atlas and the template and example previews (D280).
res: genicons genpreviews shaders materials

# GLSL ES 3.00 copies of engine/res/shaders for WebGL2 (D290).
shaders:
	go run ./tools/genshaders

# Builtin materials use the same source importers and reference validator as project assets.
materials:
	go run -tags aego_nonative ./tools/genmaterials

materials-check:
	go run -tags aego_nonative ./tools/genmaterials -check

.PHONY: shader-validator
shader-validator:
	bash tools/check-glslang.sh

genpreviews: bootstrap
	$(GL_ENV) go run ./tools/genpreviews -root $(CURDIR)

# Regenerate the embedded icon atlas into engine/res/icons.
genicons:
	cd tools/genicons && go mod tidy && go run . -init -src "$$(cd ../.. && go run ./tools/iconsrc)"

golden: bootstrap
	$(GL_ENV) go test -count=1 -tags aego_golden ./tests/golden/...

golden-update: bootstrap
	$(GL_ENV) go test -tags aego_golden ./tests/golden/... -update

BENCH_DIR = $(CURDIR)/.cache/bench
# Committed baselines; bench-allocs compares allocation counts only, so they hold on any machine.
BENCH_BASE_DIR = $(CURDIR)/tools/bench/baseline
BENCH_BASELINE = $(BENCH_BASE_DIR)/baseline.json
BENCH_OUT ?= $(BENCH_DIR)/out.txt
BENCH_GATE = go run ./tools/benchgate
BENCH_PKGS = ./script/vm ./script/coroutine ./script/signal ./script/runtime ./script/bind
BENCH_BASE ?= stage5

# Benchmark gate (D213).
bench: bootstrap
	go build -o .cache/bin/bench ./tools/bench
	$(BENCH_PIN) .cache/bin/bench -baseline $(BENCH_BASELINE) -count $(BENCH_COUNT)
	$(BENCH_PIN) .cache/bin/bench -demo stress-scene -baseline $(BENCH_BASELINE) -count $(BENCH_COUNT)

bench-baseline: bootstrap $(MODULE_BENCH_BASELINE)
	mkdir -p $(BENCH_DIR) $(BENCH_BASE_DIR)
	go build -o .cache/bin/bench ./tools/bench
	$(BENCH_PIN) .cache/bin/bench -baseline $(BENCH_BASELINE) -count $(BENCH_COUNT) -update
	$(BENCH_PIN) .cache/bin/bench -demo stress-scene -baseline $(BENCH_BASELINE) -count $(BENCH_COUNT) -update
	$(MAKE) bench-scripts-run BENCH_OUT=$(BENCH_BASE_DIR)/scripts.base.txt

bench-scripts-run:
	mkdir -p $(BENCH_DIR)
	$(BENCH_PIN) go test -run '^$$' -bench . -benchmem -count=$(BENCH_COUNT) $(BENCH_PKGS) > $(BENCH_OUT)

bench-scripts:
	$(MAKE) bench-scripts-run BENCH_OUT=$(BENCH_DIR)/scripts.txt
	$(BENCH_GATE) -base $(BENCH_BASE_DIR)/scripts.base.txt -head $(BENCH_DIR)/scripts.txt

# CI gate: allocations only, equal to the saved baseline.
.PHONY: test-integration-perf
INTEGRATION_PERF_TESTS := TestRewindScrubMeasure TestReplayAllocsPerFrame TestAnimatorPanelFrameAllocs TestAnimationPanelFrameAllocs TestPaletteFrameAllocs TestEditorFrameAllocsDetectsAddedAllocations TestAgentPanelBudgetOn500Messages TestAgentPanelIdleAllocs
test-integration-perf: bootstrap
	@set -eu; \
	out=$$(mktemp -d "$(CURDIR)/.cache/integration-perf.XXXXXXXX"); \
	echo "Integration measurements in $$out"; \
	pattern=$$(printf "%s\n" $(INTEGRATION_PERF_TESTS) | paste -sd '|' -); \
	AEGO_REWIND_MEASURE="$$out/rewind.txt" SDL_AUDIO_DRIVER=dummy SDL_AUDIODRIVER=dummy \
	  go test -count=1 -timeout=10m -v -run "^($$pattern)\$$" ./tests/integration >"$$out/tests.log" 2>&1 || { cat "$$out/tests.log"; exit 1; }; \
	cat "$$out/tests.log"; \
	test -s "$$out/rewind.txt"; \
	for name in $(INTEGRATION_PERF_TESTS); do \
	  grep -Fq -- "--- PASS: $$name (" "$$out/tests.log" || { echo "Missing result: $$name"; exit 1; }; \
	done

bench-allocs: bootstrap test-integration-perf $(MODULE_BENCH_ALLOCS)
	go build -o .cache/bin/bench ./tools/bench
	$(GL_ENV) .cache/bin/bench -baseline $(BENCH_BASELINE) -count 1 -time=false
	$(GL_ENV) .cache/bin/bench -demo stress-scene -baseline $(BENCH_BASELINE) -count 1 -time=false
	$(MAKE) bench-scripts-run BENCH_OUT=$(BENCH_DIR)/scripts.allocs.txt BENCH_COUNT=1
	$(BENCH_GATE) -time=false -base $(BENCH_BASE_DIR)/scripts.base.txt -head $(BENCH_DIR)/scripts.allocs.txt
	go test -run '^$$' -bench '^BenchmarkSpritesMaterials$$' -benchmem -count=1 ./render | tee $(BENCH_DIR)/materials.allocs.txt
	@awk '/^BenchmarkSpritesMaterials/ { seen++; for (i = 2; i <= NF; i++) if ($$i == "allocs/op" && $$(i-1) + 0 != 0) bad = 1 } END { if (seen != 1 || bad) { print "BenchmarkSpritesMaterials allocates or did not run"; exit 1 } }' $(BENCH_DIR)/materials.allocs.txt
	go test -run '^$$' -bench '^BenchmarkLightingRender$$' -benchmem -count=1 ./render | tee $(BENCH_DIR)/lighting.allocs.txt
	@awk '/^BenchmarkLightingRender\// { seen++; for (i = 2; i <= NF; i++) if ($$i == "allocs/op" && $$(i-1) + 0 != 0) bad = 1 } END { if (seen != 3 || bad) { print "BenchmarkLightingRender allocates or did not run all three scenarios"; exit 1 } }' $(BENCH_DIR)/lighting.allocs.txt


bench-build:
	rm -rf $(BENCH_DIR)/base $(BENCH_DIR)/base-bin $(BENCH_DIR)/head-bin $(BENCH_DIR)/base.txt $(BENCH_DIR)/head.txt
	mkdir -p $(BENCH_DIR)/base-bin $(BENCH_DIR)/head-bin
	git worktree prune
	git worktree add -f --detach $(BENCH_DIR)/base $(BENCH_BASE)
	cd $(BENCH_DIR)/base && for p in $(BENCH_PKGS); do [ -d $$p ] && go test -c -o $(BENCH_DIR)/base-bin/$$(basename $$p).test $$p; done; true
	cd $(BENCH_DIR)/base && for e in $(MODULE_BENCH_COMPARE); do p=$${e%%:*}; [ -d $$p ] && go test -c -o $(BENCH_DIR)/base-bin/$$(basename $$p).test $$p && f=$(BENCH_DIR)/base-bin/$$(basename $$p).bench && b=$${e#*:} && { [ ! -f $$f ] || { read ob od < $$f; b="$$ob|$$b"; }; } && echo "$$b $$p" > $$f; done; true
	git worktree remove --force $(BENCH_DIR)/base
	for p in $(BENCH_PKGS); do go test -c -o $(BENCH_DIR)/head-bin/$$(basename $$p).test $$p; done
	for e in $(MODULE_BENCH_COMPARE); do p=$${e%%:*}; go test -c -o $(BENCH_DIR)/head-bin/$$(basename $$p).test $$p && f=$(BENCH_DIR)/head-bin/$$(basename $$p).bench && b=$${e#*:} && { [ ! -f $$f ] || { read ob od < $$f; b="$$ob|$$b"; }; } && echo "$$b $$p" > $$f; done

bench-compare: bench-build
	for i in $$(seq $(BENCH_COUNT)); do \
		for v in base head; do \
			for t in $(BENCH_DIR)/$$v-bin/*.test; do \
				b=.; d=.; [ -f $${t%.test}.bench ] && read b d < $${t%.test}.bench; \
				(cd $$d && $(BENCH_PIN) $$t -test.run '^$$' -test.bench "$$b" -test.benchmem) >> $(BENCH_DIR)/$$v.txt; \
			done; \
		done; \
	done
	go run golang.org/x/perf/cmd/benchstat@latest $(BENCH_DIR)/base.txt $(BENCH_DIR)/head.txt
	$(BENCH_GATE) -base $(BENCH_DIR)/base.txt -head $(BENCH_DIR)/head.txt

bench-profile:
	[ -x $(BENCH_DIR)/base-bin/runtime.test ] || $(MAKE) bench-build
	go test -c -o $(BENCH_DIR)/head-bin/runtime.test ./script/runtime
	$(BENCH_PIN) $(BENCH_DIR)/base-bin/runtime.test -test.run '^$$' -test.bench 'Update2k$$' -test.benchtime 20000x -test.cpuprofile $(BENCH_DIR)/base.prof
	$(BENCH_PIN) $(BENCH_DIR)/head-bin/runtime.test -test.run '^$$' -test.bench 'Update2k$$' -test.benchtime 20000x -test.cpuprofile $(BENCH_DIR)/head.prof
	go tool pprof -top -nodecount 40 -diff_base $(BENCH_DIR)/base.prof $(BENCH_DIR)/head.prof

# Every site consumer shares the same generation and its playground graph guard.
.PHONY: playground-graph-check
playground-graph-check:
	@deps=$$(GOOS=js GOARCH=wasm go list -tags aego_playground -deps ./cmd/aego-playground) || exit $$?; \
	printf '%s\n' "$$deps" | grep -Fxq 'go.akarpov.ru/aego/cmd/aego-playground' || { echo "playground dependency graph is incomplete"; exit 1; }; \
	if printf '%s\n' "$$deps" | grep -E '^go[.]akarpov[.]ru/aego/(platform/sdl|gpu/gl33|asset/pipeline|asset/importers)'; then echo "playground graph pulls a native or pipeline package"; exit 1; fi

site: playground-graph-check cli
	.cache/bin/aego docs build --out site --repo $(DOCS_REPO) --demo $(DOCS_BUILD_ARGS)
	$(WEB_DEMO_EXPORT) .cache/bin/aego export $(WEB_DEMO_PROJECT) --target web --release
	@size=$$(stat -c %s site/play/aego.wasm.gz); echo "aego.wasm.gz: $$size bytes"; \
	if [ $$size -gt $(WASM_BUDGET) ]; then echo "playground is over the 8 MB gzip budget, see make playground-size"; exit 1; fi
	$(WEB_DEMO_BUDGET)
	@$(TRY_SIZE_CHECK)

playground: site

site-headless:
	CGO_ENABLED=0 go build -tags aego_nonative -o .cache/bin/aego-docs ./cmd/aego
	.cache/bin/aego-docs docs build --out site --engine $(CURDIR) --repo $(DOCS_REPO) --demo $(DOCS_BUILD_ARGS)
	$(WEB_DEMO_EXPORT) .cache/bin/aego-docs export $(WEB_DEMO_PROJECT) --target web --release --engine $(CURDIR)
	@size=$$(stat -c %s site/play/aego.wasm.gz); echo "aego.wasm.gz: $$size bytes"; \
	if [ $$size -gt $(WASM_BUDGET) ]; then echo "playground is over the 8 MB gzip budget, see make playground-size"; exit 1; fi
	$(WEB_DEMO_BUDGET)
	@$(TRY_SIZE_CHECK)

site-check: cli
	.cache/bin/aego docs check --strict --lang ru
	.cache/bin/aego docs export --out $(CURDIR)/.cache/docs.json
	cd tools/gendocs && AEGO_DOCS_EXPORT=$(CURDIR)/.cache/docs.json go test -count=1 ./...

playground-size:
	mkdir -p .cache
	GOOS=js GOARCH=wasm go build -tags aego_playground -trimpath -o .cache/aego-playground.wasm ./cmd/aego-playground
	go run ./tools/wasmsize -top 40 .cache/aego-playground.wasm
	go run ./tools/wasmsize -top 15 -depth 2 -prev .cache/aego-playground.size.json .cache/aego-playground.wasm

try-size:
	mkdir -p .cache
	GOOS=js GOARCH=wasm go build -tags aego_editor,aego_try -trimpath -o .cache/aego-try.wasm ./cmd/aego-try
	go run ./tools/wasmsize -top 40 .cache/aego-try.wasm
	go run ./tools/wasmsize -top 15 -depth 2 -prev .cache/aego-try.size.json .cache/aego-try.wasm

.PHONY: web-airlock-check web-diagnostics-check web-episode-check web-delivery-check web-compatibility-check web-update-check web-update-reject-check web-update-restart-check
web-diagnostics-check: WEB_EPISODE_TEST := TestBrowser(Consent|Diagnostics)
web-airlock-check: WEB_EPISODE_TEST := TestWebAirlockDelivery
web-episode-check: WEB_EPISODE_TEST := TestWebEpisode
web-delivery-check: WEB_EPISODE_TEST := TestWebDelivery
web-compatibility-check: WEB_EPISODE_TEST := TestWebCompatibility
web-update-check: WEB_EPISODE_TEST := TestWebUpdate
web-update-reject-check: WEB_EPISODE_TEST := TestWebRejectedUpdate
web-airlock-check web-diagnostics-check web-episode-check web-delivery-check web-compatibility-check web-update-check web-update-reject-check: web-deps
	CHROMIUM="$(CHROMIUM)" SDL_AUDIO_DRIVER=dummy SDL_AUDIODRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 sh tools/websmoke/private-xvfb.sh go test -tags aego_export_smoke -count=1 -timeout=15m -v -run '^$(WEB_EPISODE_TEST)$$' ./app/export

web-update-restart-check: web-deps
	@set -eu; for backend in $${AEGO_EPISODE_CASE:-chromium/webgl2 chromium/canvas2d firefox/webgl2 firefox/canvas2d}; do \
		AEGO_EPISODE_CASE="$$backend" CHROMIUM="$(CHROMIUM)" SDL_AUDIO_DRIVER=dummy SDL_AUDIODRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 \
		sh tools/websmoke/private-xvfb.sh go test -tags aego_export_smoke -count=1 -timeout=15m -v -run '^TestWebRestart$$' ./app/export; \
	done

.PHONY: web-offline-check
web-offline-check: web-deps
	@test -n "$(OFFLINE_RELEASE)" || { echo "Set OFFLINE_RELEASE to a split Web release directory"; exit 2; }
	CHROMIUM="$(CHROMIUM)" sh tools/websmoke/private-xvfb.sh node tools/websmoke/offline.mjs "$(OFFLINE_RELEASE)" "$(OFFLINE_DEVELOPMENT)"

.PHONY: story-try
story-try: site web-deps
	$(WEB_STORY)
	AEGO_STORY_DOWNLOADS="$(CURDIR)/.cache/story-try" go test -tags aego_nonative,aego_story_downloads -count=1 -run '^TestStoryBrowserDownloads$$' ./tests/integration

web-smoke: site web-deps story-try
	sh tools/webbudget.sh site
	$(WEB_SMOKE) --report=$(CURDIR)/.cache/web-sprites.json
	$(WEB_DEMO)
	$(WEB_TRY)
	$(WEB_AUDIO)
	$(WEB_THEME)
	$(WEB_BENCH) --browsers=chromium --runs=1 --gate

# One CI run checks historical counts and allocations. Five runs also compare timing.
.PHONY: web-bench-stage12 web-stage12-fixture-test web-bench-platformer web-platformer-fixture-test
web-bench-stage12: cli web-deps
	python3 tools/websmoke/stage12_bench.py --runs=$(WEB_STAGE12_BENCH_RUNS)

web-stage12-fixture-test:
	node --test tools/websmoke/release.test.mjs
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s tools/websmoke -p stage12_bench_test.py

# Keep the tracked platformer on its original baseline independently of the website's intentionally modified floor; never copy untracked user assets.
web-bench-platformer: cli web-deps
	python3 -B tools/websmoke/platformer_bench.py --runs=$(WEB_PLATFORMER_BENCH_RUNS)

.PHONY: web-bench-scout web-bench-hud web-bench-legacy-site
web-bench-scout: cli web-deps
	python3 -B tools/websmoke/platformer_bench.py --scout --runs=$(WEB_PLATFORMER_BENCH_RUNS)

web-bench-hud: cli web-deps
	python3 -B tools/websmoke/platformer_bench.py --hud --runs=$(WEB_PLATFORMER_BENCH_RUNS)

web-bench-legacy-site: WEB_BENCH_BASELINE := $(CURDIR)/tools/websmoke/bench-site-demo-baseline.json
web-bench-legacy-site: cli web-deps
	python3 -B tools/websmoke/platformer_bench.py --site-baseline=$(WEB_BENCH_BASELINE) --runs=$(WEB_PLATFORMER_BENCH_RUNS)

web-platformer-fixture-test:
	PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s tools/websmoke -p platformer_bench_test.py
	PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s tools/websmoke -p benchmark_workloads_test.py

web-bench: site web-deps
	$(WEB_BENCH) --browsers=$(WEB_BENCH_BROWSERS) --gate $(WEB_BENCH_ARGS)

web-bench-baseline: site web-deps
	$(WEB_BENCH) --browsers=$(WEB_BENCH_BROWSERS) --update-baseline $(WEB_BENCH_ARGS)

web-smoke-update: site web-deps
	$(WEB_SMOKE) --update
	$(WEB_DEMO) --update
	$(WEB_TRY) --update

cli: bootstrap
	go build -o .cache/bin/aego ./cmd/aego

icons-doc: cli
	.cache/bin/aego icons list --out docs/icons.md

icons: cli
	.cache/bin/aego icons check

example: cli
	.cache/bin/aego run examples/native-rotator --headless --frames 120

.PHONY: platformer-sandbox
platformer-sandbox:
	@mkdir examples/platformer || { echo "Cannot create examples/platformer. Existing files are left untouched." >&2; exit 1; }
	git archive HEAD:examples/platformer-stable | tar -xf - -C examples/platformer

example-platformer: cli
	.cache/bin/aego run examples/platformer-stable --headless --frames 600

check-all: cli
	.cache/bin/aego check examples/native-rotator
	.cache/bin/aego check examples/platformer-stable
	.cache/bin/aego test examples/platformer-stable
	.cache/bin/aego check examples/topdown
	.cache/bin/aego check examples/native-settings
	.cache/bin/aego check examples/native-editor
	.cache/bin/aego check app/playground/examples
	cd examples/native-editor && go vet -tags aego_editor ./...

# Fuzz the lexer and parser for FUZZTIME each.
fuzz:
	go test -run '^$$' -fuzz '^FuzzTokenize$$' -fuzztime $(FUZZTIME) ./script/lexer
	go test -run '^$$' -fuzz '^FuzzParse$$' -fuzztime $(FUZZTIME) ./script/parser
	go test -run '^$$' -fuzz '^FuzzDecodeVerify$$' -fuzztime $(FUZZTIME) ./script/verify
	go test -run '^$$' -fuzz '^FuzzDecodeVerifyV3$$' -fuzztime $(FUZZTIME) ./script/verify
	go test -run '^$$' -fuzz '^FuzzWAV$$' -fuzztime $(FUZZTIME) ./modules/audio/core/codec
	go test -run '^$$' -fuzz '^FuzzVorbis$$' -fuzztime $(FUZZTIME) ./modules/audio/core/codec


affected quick: export AEGO_AFFECTED_BASE := $(if $(BASE),$(BASE),origin/master)
affected:
	@pkgs=$$(sh tools/affected.sh "$$AEGO_AFFECTED_BASE") || exit $$?; if [ -z "$$pkgs" ]; then echo "nothing affected"; else go vet $$pkgs && go test -count=1 $$pkgs; fi

quick:
	@pkgs=$$(sh tools/affected.sh "$$AEGO_AFFECTED_BASE") || exit $$?; if [ -n "$$pkgs" ]; then go build -o $(CURDIR)/.cache/bin/affected/ $$pkgs && go test -count=1 -short $$pkgs; fi

check-camera:
	go test ./modules/camera/... ./tests/camera/...

check-audio:
	go test ./modules/audio/core/... ./modules/audio/... ./tests/audio/...

check-gameplay:
	go test ./modules/gameplay/... ./tests/gameplay/... ./modules/physics/...

check-mutate:
	go test ./scene/mutate/... ./tests/mutate/... ./app/agent/...

check-editor:
	go test ./editor/... ./app/edit/...

check-web: test-wasm web-smoke

check-docs: site-check

# The en catalog matches the code and every translation has the code's keys and placeholders (D348).
i18n-check:
	go run ./tools/i18n check

pkgsize:
	@sh tools/pkgsize.sh

.PHONY: ci-regression ci-web-exports

# ci requires glslangValidator: shader imports and the shader tests fail without it instead of skipping (D367).
ci ci-regression ci-web-exports: export AEGO_REQUIRE_GLSLANG := 1
ci ci-regression ci-web-exports: export SDL_AUDIO_DRIVER := dummy
ci ci-regression ci-web-exports: export SDL_AUDIODRIVER := dummy
# Two known environment-sensitive web checks remain visible as warnings in CI; direct web-smoke and standalone release checks stay strict by default.
ci ci-regression ci-web-exports: export AEGO_CI_WEB_WARN := 1
ci ci-regression ci-web-exports: export AEGO_CI_REQUIRE_WEB_BASELINE := 1
# The website demo has its own floor edit. Gate it against its own reference; the original platformer and historical benchmark remain independent required workloads.
ci ci-regression ci-web-exports: WEB_BENCH_BASELINE := $(CURDIR)/tools/websmoke/bench-site-demo-baseline.json
ci ci-regression ci-web-exports: WEB_CURRENT_BASELINE := $(CURDIR)/tools/websmoke/bench-site-responsive-baseline.json
.PHONY: web-warning-policy-test
web-warning-policy-test:
	node --test tools/websmoke/ci-warning-policy.test.mjs

.PHONY: web-bench-baseline-test
web-bench-baseline-test:
	node --test tools/websmoke/bench-baseline.test.mjs

.PHONY: web-audio-policy-test
web-audio-policy-test:
	node --test tools/websmoke/audio-gate.test.mjs tools/websmoke/audio-silence.test.cjs

.PHONY: web-visibility-lifecycle-test
web-visibility-lifecycle-test:
	node --test tools/websmoke/visibility-browser.test.mjs tools/websmoke/export-loader.test.mjs tools/websmoke/offline-update.test.mjs tools/websmoke/recording.test.mjs

.PHONY: web-private-xvfb-test
web-private-xvfb-test:
	node --test tools/websmoke/private-xvfb.test.mjs

.PHONY: web-try-pulse-test
web-try-pulse-test:
	node --test tools/websmoke/try-pulse.test.mjs

.PHONY: web-try-input-test
web-try-input-test:
	node --test tools/websmoke/try-input-hint.test.mjs tools/websmoke/persist-cycle.test.mjs tools/websmoke/try-capture.test.mjs tools/websmoke/try-archive.test.mjs tools/websmoke/try-navigation.test.mjs

ci ci-regression: web-warning-policy-test web-bench-baseline-test web-audio-policy-test web-visibility-lifecycle-test web-private-xvfb-test web-try-pulse-test web-try-input-test web-stage12-fixture-test shader-validator materials-check build site-check vet lint depcheck i18n-check test test-nonative test-editor test-runtime test-wasm runtime smoke fuzz golden shots-check test-gl cli playground web-smoke example example-platformer check-all export-smoke test-update $(MODULE_CI) bench-allocs
ci ci-regression: site-demo-prepare-test
ci ci-regression: studio-web-test
ci ci-web-exports: web-platformer-fixture-test web-bench-platformer web-bench-legacy-site web-bench-hud web-bench-scout web-bench-stage12
ci ci-regression ci-web-exports:
	@sh tools/ci-clean-root.sh

.PHONY: ci-infrastructure-test
ci-infrastructure-test:
	python3 -B -m unittest discover -s tools/ci -p test_gameui_acceptance.py
	python3 -B -m unittest discover -s tools/ci -p test_story_acceptance.py
	python3 -B -m unittest discover -s tools/ci -p test_developer_acceptance.py
	python3 -B -m unittest discover -s tools/ci -p test_developer_feedback.py
	python3 -B -m unittest discover -s tools/ci -p test_developer_candidate.py
	python3 -B -m unittest discover -s tools/ci -p test_component_try_evidence.py
	bash -n tools/acceptance-check.sh
	bash -n tools/ci/artstudio_snapshot_e2e.sh
	sh -n tools/affected.sh
	python3 -B -m unittest discover -s tools/ci -p test_affected_packages.py
	python3 -B -m unittest discover -s tools/ci -p test_change_plan.py
	python3 -B -m unittest discover -s tools/ci -p test_acceptance_ci_wrapper.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_env_preflight.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_prepared_workflow.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_workspace.py
	python3 -B -m unittest discover -s tools/ci -p test_prepared_web_deps.py
	python3 -B -m unittest discover -s tools/ci -p test_staticcheck_runner.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_shortcuts.py
	python3 -B -m unittest discover -s tools/ci -p test_go_test_freshness.py
	python3 -B -m unittest discover -s tools/ci -p test_go_cache_key.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_cache_workflow.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_regression_stream.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_native_stream.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_snapshot_handoff.py

ci ci-regression: ci-infrastructure-test

# Fast feedback is deliberately not a substitute for the complete CI gate.
.PHONY: ci-fast ci-suite ci-full ci-plan
ci-plan: export AEGO_CI_PLAN_BASE := $(if $(BASE),$(BASE),origin/master)
ci-plan:
	@python3 -B tools/ci/change_plan.py --base="$$AEGO_CI_PLAN_BASE"

ci-fast: ci-infrastructure-test web-platformer-fixture-test web-stage12-fixture-test site-demo-prepare-test web-warning-policy-test web-bench-baseline-test web-audio-policy-test web-visibility-lifecycle-test web-private-xvfb-test web-try-pulse-test web-try-input-test
	go run ./tools/genwebmaterials/main.go -check
	go run ./tools/genweblighting/main.go -check
	node --check tools/websmoke/try.mjs
	go test -tags aego_nonative ./core/clock ./core/noise
	@echo 'Fast checks passed. Full CI runs separately.'

.PHONY: test-debugger test-portable-replay test-scenarios test-project-upgrade test-content-packages test-web-ranges test-installers
test-debugger test-portable-replay test-scenarios test-project-upgrade test-content-packages test-web-ranges test-installers: export SDL_AUDIO_DRIVER := dummy
test-debugger test-portable-replay test-scenarios test-project-upgrade test-content-packages test-web-ranges test-installers: export SDL_AUDIODRIVER := dummy

test-debugger:
	go test -tags aego_nonative -count=1 -run '^Test(DebugDelivery|DebugImage|LocalScriptSteps|DebugPresetAndPlayerProfile|ExportProfileConflicts)$$' ./app/export ./runtime/player ./script/bytecode ./editor/panels/export ./cmd/aego
	go test -tags aego_nonative,aego_runtime -count=1 -run '^TestNoScriptStepsInPlayer$$' ./runtime/player
	go test -tags aego_nonative,aego_runtime,aego_scriptdebug -count=1 -run '^TestLocalScriptSteps$$' ./runtime/player
	go test -tags aego_nonative -count=1 -run '^Test(ScriptKeyAccess|GeneratedSettingsReferences|AgentTargetDefaults|ApplyAllOwnersAndUndoTogether|RestartSettingKeepsActiveOwner|VisibilityRevertsDisplayTrialBeforeDispatch)$$' ./modules/settings ./tests/docs ./app/agent ./editor/panels/projectsettings ./engine/settings
	go test -tags aego_nonative -count=1 ./editor/core/fuzzy ./script/debugger ./editor/panels/scripteditor ./editor/panels/watch ./editor/panels/docs
	go test -tags aego_nonative -count=1 -run '^Test(SignalDebugContinuation|DebugFilters|DebuggerFollowsSuspendedCoroutine|ScriptStopThroughEditorBridge|ScriptDebugProtocol|CodeStopFilters|SettingsHelp|SettingsLookup|SettingsConflict|SettingsDisplay|SettingsTransfer|CodeSettingDefinition|CodeBuildReport|CodeDeveloperHelp|DebugSignalInCode|CodeSelectsCaller|ScriptStopInPlay|ScriptReloadDuringStop|ScriptRepeatedPlayStop|CodeCoroutineStep|CodeCaller|CodeConditions|CodeWorkspace|CodeRunToCursor|CodeReload|CodeFixedStep|CodeLostCoroutine|CodeCoroutineLinks|EditorThemeCommand)$$' ./script/runtime ./tests/integration ./app/edit

test-portable-replay:
	go test -tags aego_nonative -count=1 -run '^Test(ClockPortableBoundary|PortableStreams|PoseSnapshot|PortablePulse|SnapshotCodecLifecycle|SnapshotStaging|SnapshotRejectsDuringTick|ImageObjectGraph|PortableScheduler|PortableRuntime|SnapshotRejectsWrongNodeAndBadSubscriber|RewindExternalResultsAndSlot|SignalRewardReplay|PlatformerPlayTape|PlatformerProjection|DeterminismCoverageJSON|CodeFixedTrace|CodeReplayBoundary|PlayTickTrace|PlayTapeData|PlayTapeAtSceneEntry|PlayTapePositions|PlayTapeTransient|SceneProgressIsolation|CodeTapePicker|CodePlayDiff|ReplayOneMusicLoop|RecordPrivateControls)$$' ./core/clock ./core/rewind ./engine ./scene ./script/vm ./script/coroutine ./script/runtime ./tests/integration ./modules/savegame ./modules/audio ./editor/core/play ./editor/panels/scripteditor ./platform/input ./app/edit

test-scenarios:
	go test -tags aego_nonative -count=1 -run '^Test(PlayButtonsKeepTickAndPrivacy|GoldenRegions|MovieSelection|MoviePublish|ScriptCaseReport|Scenario.*|RewardScenario|CodeCancelRender|CodeRunsScenario|CodeHistoryScenario|SignalRewardScenarioInCode|SignalSealedScenarioInCode|UIFixture.*|LastSignalUIFixtures|CodeRunsUnsavedTests|ConsoleKeyboard|ProblemKeyboard|ProblemSetting|ProblemF1AndAgentSnapshot|InspectScenarioSteps|SearchExecutedSteps|ResultKeys|ResultNavigation)$$' ./modules/input ./cmd/aego ./app/run ./app/edit ./app/edit/internal/playcopy ./editor/panels/console ./editor/panels/problems ./editor/panels/scripteditor ./project/diagnostics/summary ./tests/integration

test-project-upgrade:
	go test -tags aego_nonative -count=1 ./app/projects/upgrade ./project/refactor
	go test -tags aego_nonative -count=1 -run '^Test(UpgradeFromLauncher|ProjectEditPreservesText|SectionMigrates)$$' ./app/edit ./project ./engine/module

test-content-packages:
	go test -tags aego_nonative -count=1 -run '^Test(DependencyGraphScale|DependencyUpdateCost|DependenciesIncremental|DependencyReaders|ReportInclusion|ReportRoundTripRetainsReferenceView|ReferenceCycleRestoresAncestor|CodeBuildReport|BranchReferences|ScriptPrefabReferences|AssetDelete|AssetRelocation)$$' ./asset ./asset/pipeline ./editor/panels/references ./app/edit ./tests/integration
	go test -tags aego_nonative -count=1 ./vfs/pakfs ./app/export/content
	go test -tags aego_nonative -count=1 -run '^Test(NightWatchDelivery|MissingSavedChapterInstallAndRetry|RejectInvalidPackageSet|PackageLoadMetrics|DeferredChapterInstallAndLease|ConcurrentFirstChapterRead|RuntimeIdentityUsesCompiledSources|BuildIdentitySeparatesImportedContentFromSettings|PackagedPrefabPaths|BranchArchives|TopdownPackages)$$' ./runtime/player ./app/export

test-web-ranges:
	go test -tags aego_nonative,aego_export_smoke -count=1 -run '^TestWebReportNavigation$$' ./tests/integration
	go test -tags aego_nonative -count=1 -run '^Test(OfflineCatalog|RangedStartupFollowsMainSceneAssetsOnly)$$' ./app/export
	GOOS=js GOARCH=wasm go test -count=1 -exec="$(WASM_EXEC)" -run '^TestWeb(ArchiveAbort|PackageBridge)$$' ./runtime/player

test-installers: test-update
	python3 -B -m unittest discover -s tools/ci -p test_protocol_install.py

SUITE ?=
ci-suite: export AEGO_CI_SUITE := $(SUITE)
ci-suite:
	@case "$$AEGO_CI_SUITE" in \
	  infra) target=ci-infrastructure-test ;; \
	  integration-race) target=test-race-integration ;; \
	  editor-race) target=test-race-editor ;; \
	  integration-perf) target=test-integration-perf ;; \
	  debugger) target=test-debugger ;; \
	  replay) target=test-portable-replay ;; \
	  scenarios) target=test-scenarios ;; \
	  migration) target=test-project-upgrade ;; \
	  packages) target=test-content-packages ;; \
	  web-ranges) target=test-web-ranges ;; \
	  installers) target=test-installers ;; \
	  story) target=test-story-fast ;; \
	  studio-core) target=studio-web-test ;; \
	  component-try) target=component-try ;; \
	  editor) target=test-editor ;; \
	  nonative) target=test-nonative ;; \
	  gl) target=test-gl ;; \
	  web) target=web-smoke ;; \
	  web-materials) target=web-materials ;; \
	  web-gpu) target=web-gpu-smoke ;; \
	  web-lighting) target=web-lighting ;; \
	  web-particles) target=web-particle-goldens ;; \
	  stage12-release) target=stage12-release-check ;; \
	  remote-examples) target=remote-examples-check ;; \
	  lint) target=lint ;; \
	  depcheck) target=depcheck ;; \
	  *) echo "Unknown SUITE: $$AEGO_CI_SUITE" >&2; exit 2 ;; \
	esac; \
	printf 'Running focused suite %s; this is not full CI.\n' "$$AEGO_CI_SUITE"; \
	exec make "$$target"

ci-full: ci

.PHONY: site-demo-prepare-test
site-demo-prepare-test:
	python3 -B -m unittest discover -s tools/ci -p test_site_demo_prepare.py
	python3 -B -m unittest discover -s tools/ci -p test_site_build_graph.py
	python3 -B -m unittest discover -s tools/ci -p test_ci_clean_root_order.py

# test-update builds two versions of the CLI and updates one to the other through a release server on loopback (D362).
test-update: bootstrap
	SDL_AUDIO_DRIVER=dummy go test -tags aego_update -count=1 ./tests/update/

# clean-root fails when a build left a binary or a test binary in the checkout instead of .cache/bin.
clean-root:
	@sh tools/ci-clean-root.sh


# Documentation screenshots of the real editor on the platformer example, under a clean user profile.
SHOTS_TMP = $(CURDIR)/.cache/shots
ifneq ($(XVFB),)
SHOTS_ENV = $(XVFB) -a -s "-screen 0 1600x900x24" env SDL_VIDEODRIVER=x11 SDL_AUDIO_DRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 GALLIUM_DRIVER=llvmpipe $(GL_OVERRIDE)
else
SHOTS_ENV = $(GL_ENV)
endif
# A new private path per invocation isolates editor locks, native builds and saved state even when repeated captures or other workspace processes overlap.
SHOTS_RUN = set -eu; mkdir -p "$(SHOTS_TMP)"; \
	shots_work="$$(mktemp -d '$(SHOTS_TMP)/$(or $(2),dark).XXXXXX')"; \
	trap 'rm -rf "$$shots_work"' 0; \
	mkdir -p "$$shots_work/home"; cp -R examples/platformer-stable "$$shots_work/project"; \
	rm -rf "$$shots_work/project/.aego" "$$shots_work/project/exports" "$$shots_work/project/scripts/platform"; \
	cp tools/shots/testdata/main.aescene "$$shots_work/project/scenes/main.aescene"; \
	cp tools/shots/testdata/player_hurt.aeanim "$$shots_work/project/assets/anim/player_hurt.aeanim"; \
	sed -i.bak 's|=> ../..|=> $(CURDIR)|' "$$shots_work/project/go.mod"; \
	test ! -e "$$shots_work/project/.aego/editor.lock"; \
	XDG_CONFIG_HOME="$$shots_work/home" XDG_DATA_HOME="$$shots_work/home" $(SHOTS_ENV) env AEGO_LANG=en AEGO_SHOTS=$(1) AEGO_EDITOR_THEME=$(or $(2),dark) .cache/bin/aego edit "$$shots_work/project" --hidden

shots: cli
	rm -rf docs/shots
	$(call SHOTS_RUN,$(CURDIR)/docs/shots)
	$(call SHOTS_RUN,$(CURDIR)/docs/shots,light)

shots-check: cli
	rm -rf $(SHOTS_TMP)/out
	$(call SHOTS_RUN,$(SHOTS_TMP)/out)
	$(call SHOTS_RUN,$(SHOTS_TMP)/out,light)
	go run ./tools/shotdiff -want docs/shots -got $(SHOTS_TMP)/out

runtime: bootstrap
	go build -tags aego_runtime -o .cache/bin/aego-runtime ./cmd/aego-runtime

# Export the platformer and run it without Go, sources or the project cache (D286).
export-smoke: cli
	rm -rf $(EXPORT_SMOKE) $(EXPORT_HOME)
	mkdir -p $(EXPORT_HOME)
	.cache/bin/aego export examples/platformer-stable --development --out $(EXPORT_SMOKE)
	cd $(EXPORT_HOME) && env -i PATH=/usr/bin:/bin HOME=$(EXPORT_HOME) XDG_CONFIG_HOME=$(EXPORT_HOME) $(EXPORT_SMOKE)/platformer --headless --frames 120

# macOS only: Aego Editor.app with the native menu bar.
editor-app: bootstrap
	go build -o .cache/bin/aego-editor ./cmd/aego-editor
	go run ./tools/appbundle -bin .cache/bin/aego-editor -out .cache -version $(EDITOR_VERSION) $(if $(wildcard $(EDITOR_ICON)),-icon $(EDITOR_ICON))

dmg: editor-app
	tools/release/dmg.sh ".cache/Aego Editor.app" .cache/dist/Aego-$$(sed -n 's/^var Version = "\(.*\)"$$/\1/p' engine/config.go).dmg

nsis-check:
	sh tools/release/nsis-check.sh

appimage: cli
	mkdir -p .cache/stage/bin .cache/dist && cp .cache/bin/aego .cache/stage/bin/aego && printf 'dev\n' > .cache/stage/VERSION && cp tools/release/README.txt .cache/stage/
	sh tools/release/appimage.sh .cache/stage .cache/dist/Aego-dev-x86_64.AppImage

clean:
	rm -rf .cache/build .cache/bin

# Real WebGL2 material images, typed lanes, hot reload and context-loss integration. Missing WebGL2 or WEBGL_lose_context is a failed/unavailable check, never a skip.
WEB_MATERIAL_BROWSERS ?= chromium,firefox
.PHONY: web-materials
web-materials: web-deps
	go run ./tools/genwebmaterials/main.go
	mkdir -p .cache/web-materials
	GOOS=js GOARCH=wasm go build -trimpath -o .cache/web-materials/materials.wasm ./tests/webmaterials
	cp tests/webmaterials/index.html .cache/web-materials/index.html
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" .cache/web-materials/wasm_exec.js
	cd tools/websmoke && CHROMIUM=$(CHROMIUM) sh private-xvfb.sh node materials.mjs --site=$(CURDIR)/.cache/web-materials --browsers=$(WEB_MATERIAL_BROWSERS) --report=$(CURDIR)/.cache/web-materials/results.json

ci ci-regression: web-materials

# GPU resource contract checks run independently of the material renderer.
WEB_GPU_BROWSERS ?= chromium,firefox
.PHONY: gpu-smoke web-gpu-smoke image-gpu-smoke
gpu-smoke: bootstrap
	$(GL_ENV) go test -tags aego_gltest ./gpu/gl33 -count=1

image-gpu-smoke: bootstrap
	$(GL_ENV) go test -tags aego_gltest ./modules/render2d/editor -run '^TestImagePreviewLitPixelsAndLifetime$$' -count=1 -v

web-gpu-smoke: web-deps
	mkdir -p .cache/web-gpu
	GOOS=js GOARCH=wasm go build -trimpath -o .cache/web-gpu/gpu.wasm ./tests/webgpu
	cp tests/webgpu/index.html .cache/web-gpu/index.html
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" .cache/web-gpu/wasm_exec.js
	cd tools/websmoke && CHROMIUM=$(CHROMIUM) sh private-xvfb.sh node gpu.mjs --site=$(CURDIR)/.cache/web-gpu --browsers=$(WEB_GPU_BROWSERS) --report=$(CURDIR)/.cache/web-gpu/results.json

ci ci-regression: gpu-smoke web-gpu-smoke image-gpu-smoke

# The same independent CPU reference images run on desktop GL and real WebGL2.
WEB_LIGHTING_BROWSERS ?= chromium,firefox
.PHONY: lighting-smoke web-lighting
lighting-smoke: bootstrap
	go run ./tools/genweblighting/main.go
	$(GL_ENV) AEGO_LIGHTING_REPORT_DIR=$(CURDIR)/.cache/lighting/native go test -tags aego_gltest ./tests/gl -run '^TestLightingGPUContractImages$$' -count=1 -v

web-lighting: web-deps
	go run ./tools/genweblighting/main.go
	mkdir -p .cache/web-lighting
	GOOS=js GOARCH=wasm go build -trimpath -o .cache/web-lighting/lighting.wasm ./tests/weblighting
	cp tests/weblighting/index.html .cache/web-lighting/index.html
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" .cache/web-lighting/wasm_exec.js
	cd tools/websmoke && CHROMIUM=$(CHROMIUM) sh private-xvfb.sh node lighting.mjs --site=$(CURDIR)/.cache/web-lighting --browsers=$(WEB_LIGHTING_BROWSERS) --report=$(CURDIR)/.cache/web-lighting/results.json

ci ci-regression: lighting-smoke web-lighting

.PHONY: try-artifacts-check
try-artifacts-check:
	cd tools/gendocs && CGO_ENABLED=0 go run . -check-try-tree ../../modules

ci ci-regression site-check: try-artifacts-check

WEB_PARTICLE_BROWSERS ?= chromium,firefox
.PHONY: web-particle-goldens
web-particle-goldens: cli web-deps
	go run ./tools/genparticlefixtures -out .cache/particle-goldens/project
	.cache/bin/aego export .cache/particle-goldens/project --target web --release --out .cache/particle-goldens/web
	cd tools/websmoke && CHROMIUM=$(CHROMIUM) sh private-xvfb.sh node particle-goldens.mjs --root=$(CURDIR)/.cache/particle-goldens/web --browsers=$(WEB_PARTICLE_BROWSERS)

ci ci-regression: web-particle-goldens


# GPU timings must be collected on a quiet machine outside the concurrent CI workload.
.PHONY: particle-smoke-profile
particle-smoke-profile: bootstrap
	$(GL_ENV) go test -tags aego_gltest ./tests/integration -run '^TestParticleSmokeOverdrawGPUProfile$$' -count=1 -v

# Functional acceptance uses release folders served without the source checkout. Visibility starts its own X server and requires full desktop browser executables.
STAGE12_RELEASE_DIR = $(CURDIR)/.cache/stage12/releases
STAGE12_WEB_BROWSERS ?= chromium,firefox
.PHONY: stage12-release-check
stage12-release-check: cli web-deps
	.cache/bin/aego export examples/platformer-stable --target web --release --out "$(STAGE12_RELEASE_DIR)/platformer"
	.cache/bin/aego export examples/topdown --target web --release --out "$(STAGE12_RELEASE_DIR)/topdown"
	@cd tools/websmoke; failed=0; checks="$(STAGE12_RELEASE_DIR)/checks"; mkdir -p "$$checks"; \
	for scenario in lighting finish restore topdown bloom; do \
		project=platformer; if [ "$$scenario" = topdown ]; then project=topdown; fi; \
		xvfb-run -a -s "-screen 0 1600x1000x24 -nolisten tcp" env CHROMIUM="$(CHROMIUM)" node platformer-lighting.mjs \
			--scenario=$$scenario --root="$(STAGE12_RELEASE_DIR)/$$project" --out="$$checks/$$scenario" --browsers="$(STAGE12_WEB_BROWSERS)" >"$$checks/$$scenario.log" 2>&1 || failed=1; \
		cat "$$checks/$$scenario.log"; \
	done; \
	CHROMIUM="$(CHROMIUM)" sh release-visibility.sh --root="$(STAGE12_RELEASE_DIR)/platformer" --out="$$checks/visibility" --browsers="$(STAGE12_WEB_BROWSERS)" >"$$checks/visibility.log" 2>&1 || failed=1; \
	cat "$$checks/visibility.log"; exit $$failed

ci ci-web-exports: stage12-release-check

ci ci-regression: component-try

# ============================================================================== Developer shortcuts ==============================================================================
.PHONY: help fmt lint-affected check-remoteart

help:
	@printf "Aego common targets:\n"
	@printf "  make build            Build all Go packages (bootstraps SDL)\n"
	@printf "  make fmt              Run gofmt -s -w on the repo\n"
	@printf "  make vet              Run go vet\n"
	@printf "  make lint             Run staticcheck across the repo\n"
	@printf "  make lint-affected    Run gofmt check + go vet + staticcheck on changed packages\n"
	@printf "  make quick            Fast build & short tests for changed packages\n"
	@printf "  make test-editor      Build & test editor, app, sdk, modules\n"
	@printf "  make check-remoteart  Format, vet, lint & race-test Remote Art + Art Studio\n"
	@printf "  make i18n-check       Verify i18n catalogs match code\n"
	@printf "  make ci-fast          Check CI, web fixtures, Try ZIPs, clocks, noise and story media\n"
	@printf "  make ci               Run full CI gate\n"

fmt:
	gofmt -s -w .

lint-affected:
	@pkgs=$$(sh tools/affected.sh "$${AEGO_AFFECTED_BASE:-origin/master}") || exit $$?; \
	if [ -z "$$pkgs" ]; then echo "nothing affected"; else \
		go vet $$pkgs && $(STATICCHECK) $$pkgs; \
	fi

check-remoteart:
	gofmt -s -w tools/artstudio/remote tools/artstudio/web editor/panels/remoteart editor/shell modules/render2d/editor
	go vet ./tools/artstudio/remote/... ./tools/artstudio/web/... ./editor/panels/remoteart/... ./editor/shell/... ./modules/render2d/editor/...
	$(STATICCHECK) ./tools/artstudio/remote/... ./tools/artstudio/web/... ./editor/panels/remoteart/... ./editor/shell/... ./modules/render2d/editor/...
	go test -race -count=1 ./tools/artstudio/remote/... ./editor/panels/remoteart/... ./modules/render2d/editor/...

.PHONY: noise-bake-export
noise-bake-export: bootstrap web-deps
	CHROMIUM=$(CHROMIUM) SDL_AUDIO_DRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1 sh tools/websmoke/private-xvfb.sh go test -tags aego_export_smoke -count=1 -timeout=10m -run '^TestNoiseBakeReleaseExports$$' ./editor/shell

ci ci-web-exports: noise-bake-export
