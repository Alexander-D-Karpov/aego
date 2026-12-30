//go:build aego_export_smoke && !js

package edit

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/editor/shell/launcher"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

func TestLauncherDelivery(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	engine, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ game, template string }{{"new", projects.TemplateEmpty}, {"template", projects.Template2D}} {
		for _, lang := range []string{"ru", "en"} {
			t.Run(tc.game+"/"+lang, func(t *testing.T) {
				base := t.TempDir()
				for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"} {
					t.Setenv(k, base)
				}
				t.Setenv("AEGO_LANG", lang)
				root := filepath.Join(base, "Projects", "Starter")
				launch, err := OpenLauncher(Config{Headless: true, Recent: filepath.Join(base, "recent")})
				if err != nil {
					t.Fatal(err)
				}
				launch.UI.SetTab(launcher.TabNew)
				_, err = launch.UI.Create(root, tc.template, "starter", "")
				if err == nil {
					for i := 0; i < 3 && launch.Step(); i++ {
					}
				}
				launch.Close()
				created, ok := launch.UI.Result()
				if err != nil || !ok || created != root || i18n.Default().Language() != lang {
					t.Fatal("launcher", created, lang, i18n.Default().Language(), err)
				}
				if tc.game == "template" {
					// The 0.15.1 2D template omitted the optional project name.
					path := filepath.Join(root, project.FileName)
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					old := bytes.Replace(data, []byte("  name=\"Starter\"\n"), nil, 1)
					if bytes.Equal(data, old) {
						t.Fatal("unexpected 2D template header")
					}
					if err := os.WriteFile(path, old, 0600); err != nil {
						t.Fatal(err)
					}
				}
				checkProjectMove(t, engine, root, tc.game, lang)
			})
		}
	}
}

func checkProjectMove(t *testing.T, engine, root, game, lang string) {
	t.Helper()
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	preset := project.BuildPreset{Mode: bundle.Release, Target: "host", MaxBytes: 1 << 30}.Duplicate("Local")
	p.Builds = []project.BuildPreset{preset}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	scenarios := filepath.Join(root, "tests", "scenarios")
	if err := os.MkdirAll(scenarios, 0700); err != nil {
		t.Fatal(err)
	}
	const source = `{"version":1,"project":"starter","id":"pause","scene":"scenes/main.aescene","fixedHz":60,"seed":"42","maxFrames":60,
"steps":[{"frame":3,"phase":"before","pause":true},{"frame":12,"phase":"before","pause":false}]}`
	if err := os.WriteFile(filepath.Join(scenarios, "pause.scenario.json"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	runTest := func(p *project.Project) string {
		t.Helper()
		r, err := run.RunScenario(p, "pause", 60, false)
		if err != nil || r.Error != "" || len(r.Steps) != 2 || r.Hash == "" || r.Frames != 12 || r.Tick != 3 {
			t.Fatalf("pause: %+v, %v", r, err)
		}
		return r.Hash
	}
	first := runTest(p)
	out := filepath.Join(t.TempDir(), "Standalone")
	rep, err := export.Export(export.Options{Project: p, Engine: engine, Profile: bundle.Release, PresetID: preset.ID, Target: preset.Target, MaxBytes: preset.MaxBytes, Out: out})
	if err != nil || !rep.Published || rep.Blocked || rep.PresetID != preset.ID {
		t.Fatalf("export %+v, %v", rep, err)
	}
	moved := filepath.Join(t.TempDir(), "Новая папка")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	p, err = project.Load(moved)
	if err != nil || len(p.Builds) != 1 || p.Builds[0].ID != preset.ID || runTest(p) != first {
		t.Fatal("changed scenario or preset after move", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(out, filepath.FromSlash(rep.Binary)), "--headless", "--frames", "60", "--log", filepath.Join(out, "run.log"))
	cmd.Dir = t.TempDir()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("standalone %v: %s", err, output)
	}
	logData, err := os.ReadFile(filepath.Join(out, "run.log"))
	if err != nil || !bytes.Contains(logData, []byte("profile=release ")) {
		t.Fatal("missing runtime log", err, string(logData))
	}
	data := filepath.Join(out, bundle.DataDir)
	if runtime.GOOS == "darwin" {
		app, _, ok := strings.Cut(filepath.ToSlash(rep.Binary), "/Contents/")
		if !ok {
			t.Fatal(rep.Binary)
		}
		data = filepath.Join(out, app, "Contents", "Resources", bundle.DataDir)
	}
	for _, fps := range []int{30, 60, 144} {
		exercise := func() [32]byte {
			t.Helper()
			g, err := player.Open(player.Config{Data: data, Headless: true, NoProfile: true, Logger: log.Nop(), Seed: 42, FrameTime: 1 / float64(fps)})
			if err != nil {
				t.Fatal(err)
			}
			defer g.Close()
			if !g.Step() || g.Engine.MainWorld().Time.Tick() != 0 {
				t.Fatal("startup advanced simulation")
			}
			for range fps {
				if !g.Step() || len(g.Scripts.Faults()) != 0 {
					t.Fatal("step", g.Engine.Err(), g.Scripts.Faults())
				}
			}
			if g.Scene.Find(g.Scene.Root(), "Camera").IsZero() || g.Scene.Find(g.Scene.Root(), "Sprite").IsZero() != (game == "new") {
				t.Fatal("wrong nodes", game)
			}
			w := g.Engine.MainWorld()
			if w.Time.Tick() != 60 {
				t.Fatal("wrong simulation time", fps, w.Time.Tick())
			}
			sum, _ := w.StateDigest(rewind.NewHasher(), nil)
			return sum
		}
		if a, b := exercise(), exercise(); a != b {
			t.Fatal("runtime diverged", a, b)
		}
		t.Logf("game %dfps/%s/%s checked", fps, lang, game)
	}
}
