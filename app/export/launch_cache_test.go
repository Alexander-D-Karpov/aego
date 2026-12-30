//go:build aego_export_smoke && !js

package export

import (
	"encoding/json"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestBrowserLaunchCache(t *testing.T) {
	checkLaunchVersions(t, "web", launchBrowserVersions)
}

func checkLaunchVersions(t *testing.T, target string, check func(*testing.T, string, string, [2]*Report)) {
	if (runtime.GOOS == "linux" || target == "web") && os.Getenv("AEGO_PRIVATE_XVFB") != "1" {
		t.Fatal("run under tools/websmoke/private-xvfb.sh")
	}
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	for _, game := range profileGames {
		t.Run(game, func(t *testing.T) {
			for _, mode := range []string{bundle.Development, bundle.Release} {
				t.Run(mode, func(t *testing.T) {
					p := profileProject(t, game)
					if target == "host" {
						// Keep the 48-frame visibility cycle affordable on software renderers.
						p.Window.Width, p.Window.Height = 640, 360
						if runtime.GOOS == "darwin" && runtime.GOARCH == "amd64" {
							p.Window.Width, p.Window.Height = 320, 180
						}
					}
					var builds [2]*Report
					for i, v := range []string{"1.0.0", "1.0.1"} {
						p.GameVersion = v
						if mode == bundle.Release {
							materialDependencyPNG(t, p, "assets/launch-marker.png", color.NRGBA{R: byte(127 * i), A: 255})
						}
						if err := p.Save(); err != nil {
							t.Fatal(err)
						}
						out := filepath.Join(t.TempDir(), "Игры и тесты")
						opt := Options{Project: p, Engine: root, Target: target, Profile: mode, Out: out, StartMuted: target == "web", Split: mode == bundle.Release}
						builds[i] = standaloneBuild(t, opt)
						if builds[i].GameVersion != v {
							t.Fatal("wrong game version", builds[i].GameVersion)
						}
					}
					if builds[0].StartScene != builds[1].StartScene {
						t.Fatal("update changed entry scene")
					}
					if err := os.Rename(p.Root, filepath.Join(t.TempDir(), "offline")); err != nil {
						t.Fatal(err)
					}
					check(t, root, game, builds)
				})
			}
		})
	}
}

func launchBrowserVersions(t *testing.T, root, game string, builds [2]*Report) {
	for _, renderer := range []string{"webgl2", "canvas2d"} {
		t.Run(renderer, func(t *testing.T) {
			out := t.TempDir()
			command := exec.CommandContext(t.Context(), "node", "tools/websmoke/release-visibility.mjs",
				"--root="+builds[0].Out, "--updated="+builds[1].Out, "--out="+out,
				"--game="+game, "--scene="+builds[0].StartScene, "--renderer="+renderer)
			command.Dir = root
			text, err := command.CombinedOutput()
			logWebChecks(t, text)
			if err != nil {
				t.Error(err)
			}
			var report struct {
				Browsers []struct {
					Browser, Renderer, Version string
					Passed                     bool
					Visits                     []struct{ Phase, Build string }
				}
			}
			raw := readEpisodeFile(t, out, "results.json")
			if err := json.Unmarshal(raw, &report); err != nil || len(report.Browsers) != 2 {
				t.Fatal("missing browser results", err)
			}
			for i, name := range []string{"chromium", "firefox"} {
				b := report.Browsers[i]
				if b.Browser != name || !b.Passed || len(b.Visits) != 4 || b.Renderer == "" || (b.Renderer == "Canvas 2D") != (renderer == "canvas2d") {
					t.Fatal("incomplete browser check", name, b)
				}
				t.Logf("%s %s on %s", name, b.Version, b.Renderer)
				for n, phase := range []string{"clean", "warm", "stale", "partial", "hidden"} {
					if n < 4 && (b.Visits[n].Phase != phase || b.Visits[n].Build == "") {
						t.Fatal("wrong visit", b.Visits)
					}
					t.Logf("launch %s/web/%s/%s/%s/%s checked", game, name, renderer, builds[0].Profile, phase)
				}
			}
		})
	}
}
