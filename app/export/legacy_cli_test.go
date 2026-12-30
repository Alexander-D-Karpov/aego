//go:build aego_export_smoke && !js

package export

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

// Use the published source for both the example contents and the code that creates a project.
const previousRelease = "d836b002158c2c42e67cb468dbd0761e40d7735d"

func legacyCommand(t *testing.T, dir, program string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s\n%.2048s", program, args, err, stderr.String(), out)
	}
	return out
}

func legacyEngine(t *testing.T, root string) string {
	t.Helper()
	dst := t.TempDir()
	file := filepath.Join(dst, "previous.zip")
	legacyCommand(t, root, "git", "archive", "--format=zip", "--output="+file, previousRelease)
	tree, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	src := filepath.Join(dst, "source")
	if err := os.CopyFS(src, tree); err != nil {
		t.Fatal(err)
	}
	return src
}

func buildExportCLI(t *testing.T, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aego")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	// Reuse compiled packages across independent source archives.
	legacyCommand(t, src, "go", "build", "-trimpath", "-buildvcs=false", "-tags", "aego_nonative", "-o", path, "./cmd/aego")
	return path
}

func TestLegacyExportCLI(t *testing.T) {
	checkLegacyExportCLI(t, "host")
}

func TestBrowserLegacyCLI(t *testing.T) {
	checkLegacyExportCLI(t, "web")
}

func checkLegacyExportCLI(t *testing.T, target string) {
	t.Helper()
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	old := legacyEngine(t, root)
	before, current := buildExportCLI(t, old), buildExportCLI(t, root)
	t.Logf("project creator %s", previousRelease)
	for _, game := range profileGames {
		t.Run(game, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "game")
			args := []string{"new", dir}
			switch game {
			case "new":
				args = append(args, "--template", "empty")
			case "template":
				args = append(args, "--template", "2d")
			default:
				args = append(args, "--example", game, "--engine", old)
			}
			legacyCommand(t, old, before, args...)
			p, err := project.Load(dir)
			if err != nil || len(p.Builds) != 0 {
				t.Fatal("expected a project without build presets", err)
			}
			if p.Native {
				legacyCommand(t, dir, "go", "mod", "edit", "-replace=go.akarpov.ru/aego="+root)
			}
			config := filepath.Join(dir, project.FileName)
			original, err := os.ReadFile(config)
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{bundle.Development, bundle.Release} {
				t.Run(mode, func(t *testing.T) {
					out := filepath.Join(t.TempDir(), "game")
					args := []string{"export", dir, "--" + mode, "--json", "--out", out, "--engine", root}
					if target == "web" {
						args = append(args, "--target", target)
					}
					data := legacyCommand(t, root, current, args...)
					var r Report
					if err := json.Unmarshal(data, &r); err != nil || !r.Published || r.Blocked || r.Profile != mode || r.PresetID != "" || r.Out != out || r.Binary == "" {
						t.Fatalf("legacy export %s: %v\n%.1024s", mode, err, data)
					}
					if target == "web" {
						checkWebPlayer(t, root, &r, p, game, "legacy")
					} else {
						for _, profile := range []string{bundle.Development, bundle.Release} {
							runWithSettings(t, &r, dir, profile, p.Module)
							t.Logf("legacy %s/%s/%s checked", game, mode, profile)
						}
					}
					after, err := os.ReadFile(config)
					if err != nil || !bytes.Equal(original, after) {
						t.Fatal("legacy project changed during export", err)
					}
				})
			}
		})
	}
}
