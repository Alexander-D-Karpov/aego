//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/pkgpolicy"
	"go.akarpov.ru/aego/app/projects"
)

func TestReleaseWasmBudget(t *testing.T) {
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("AEGO_WEB_BROTLI", "off")
	analyzer := filepath.Join(t.TempDir(), "wasmsize")
	legacyCommand(t, root, "go", "build", "-o", analyzer, "./tools/wasmsize")
	for _, phase := range []string{"baseline", "candidate"} {
		t.Run(phase, func(t *testing.T) {
			src := root
			if phase == "baseline" {
				src = legacyEngine(t, root)
				t.Log("baseline", previousRelease)
			}
			dir := t.TempDir()
			game := filepath.Join(dir, "project")
			out := filepath.Join(dir, "site")
			cli := buildExportCLI(t, src)
			t.Setenv("ARTSTUDIO_ARTIFACT", "")
			t.Setenv("ARTSTUDIO_MANIFEST_SHA256", "")
			docs := filepath.Join(dir, "docs")
			legacyCommand(t, src, cli, "docs", "build", "--engine", src, "--out", docs, "--demo")
			for _, item := range []struct {
				name   string
				budget int
			}{
				{"play/aego.wasm", WebBudget},
				{"try/aego-docs.wasm", 10 << 20},
				{"try/story.wasm", 0},
				{"play/audio-mixer.wasm", 0},
			} {
				raw := readEpisodeFile(t, docs, item.name)
				packed := readEpisodeFile(t, docs, item.name+".gz")
				if !bytes.Equal(packed, gzipped(raw)) || len(raw) == 0 {
					t.Fatalf("%s compression differs from the shipped build", item.name)
				}
				if item.budget > 0 && len(packed) > item.budget {
					t.Fatalf("%s gzip %d exceeds %d", item.name, len(packed), item.budget)
				}
				t.Logf("%s sha256=%x raw=%d gzip=%d budget=%d", item.name, sha256.Sum256(raw), len(raw), len(packed), item.budget)
			}
			legacyCommand(t, src, "python3", "-B", "tools/site_demo_prepare.py", "examples/platformer-stable", game)
			legacyCommand(t, dir, "go", "work", "init", src, game)
			t.Setenv("GOWORK", filepath.Join(dir, "go.work"))
			args := []string{"export", game, "--engine", src, "--target", "web", "--release", "--out", out}
			if phase == "candidate" {
				args = append(args, "--start-muted")
			}
			legacyCommand(t, dir, cli, args...)
			t.Setenv("GOOS", "js")
			t.Setenv("GOARCH", "wasm")
			t.Setenv("CGO_ENABLED", "0")
			checkReleaseWasm(t, analyzer, dir, "minimal", src, "./cmd/aego-runtime")
			checkReleaseWasm(t, analyzer, dir, "stock", game, "./.aego/generated/runtime")
			t.Logf("%s", legacyCommand(t, root, "node", "tools/websmoke/release-size.mjs", dir))
			t.Logf("%s/sizes checked", phase)
			for _, kind := range []string{"minimal", "stock"} {
				t.Logf("release %s/wasm/release/%s checked", phase, kind)
			}
		})
	}
}

func checkReleaseWasm(t *testing.T, analyzer, dir, kind, base, pkg string) {
	t.Helper()
	deps := strings.Fields(string(legacyCommand(t, base, "go", "list", "-deps", "-tags", runtimeTag, pkg)))
	forbidden := pkgpolicy.Forbidden()
	for _, dep := range deps {
		path, local := strings.CutPrefix(dep, "go.akarpov.ru/aego/")
		if (local && pkgpolicy.Matches(forbidden, path)) || dep == "testing" {
			t.Fatalf("%s reaches %s", kind, dep)
		}
	}
	t.Logf("%s imports %s", kind, strings.Join(deps, " "))
	file := filepath.Join(dir, kind+".wasm")
	build := func(output, flags string) {
		legacyCommand(t, base, "go", "build", "-tags", runtimeTag, "-trimpath", "-buildvcs=false", "-ldflags", flags, "-o", output, pkg)
	}
	build(file, "-s -w")
	wasm := readEpisodeFile(t, dir, kind+".wasm")
	compressed := gzipped(wasm)
	if len(compressed) > WebBudget {
		t.Fatalf("%s gzip %d exceeds %d", kind, len(compressed), WebBudget)
	}
	if kind == "stock" {
		if !bytes.Equal(compressed, readEpisodeFile(t, filepath.Join(dir, "site"), WebWasm+".gz")) {
			t.Fatal("exported player differs from Release build")
		}
	} else if err := os.WriteFile(filepath.Join(dir, "minimal.wasm.gz"), compressed, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s sha256=%x raw=%d gzip=%d remaining=%d", kind, sha256.Sum256(wasm), len(wasm), len(compressed), WebBudget-len(compressed))
	stripped := wasmBreakdown(t, dir, analyzer, file, "stripped")
	namedFile := filepath.Join(dir, kind+".named.wasm")
	build(namedFile, "-w")
	named := wasmBreakdown(t, dir, analyzer, namedFile, "named")
	if stripped.Code != named.Code || named.ByPkg["aego_script_vm"] == 0 {
		t.Fatalf("cannot attribute %s code: %d vs %d", kind, stripped.Code, named.Code)
	}
	for _, group := range []string{
		"aego_script_vm", "aego_script_runtime", "aego_script_bytecode", "aego_script_debugger",
		"aego_engine_module", "aego_app_assembly", "aego_format", "aego_asset_loader", "aego_runtime",
	} {
		size := 0
		for name, n := range named.ByPkg {
			if name == group || strings.HasPrefix(name, group+"_") {
				size += n
			}
		}
		t.Logf("%s %s function bytes %d", kind, group, size)
	}
}

type wasmSizes struct {
	Code  int
	ByPkg map[string]int
}

func wasmBreakdown(t *testing.T, dir, analyzer, file, mode string) wasmSizes {
	t.Helper()
	report := filepath.Base(file) + "." + mode + ".json"
	legacyCommand(t, dir, analyzer, "-top", "1", "-prev", report, file)
	var sizes wasmSizes
	if err := json.Unmarshal(readEpisodeFile(t, dir, report), &sizes); err != nil {
		t.Fatal(err)
	}
	return sizes
}
