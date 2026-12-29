//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"debug/buildinfo"
	"image"
	"image/color"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/export/icon"
	"go.akarpov.ru/aego/app/export/macos"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/sdk"
	"go.akarpov.ru/aego/tests/fixture"
)

func applicationScene(t *testing.T, p *project.Project, engine string) ids.AssetID {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(engine, "engine/res/templates/empty/scenes/main.aescene"))
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.Replace(data, []byte(`name="Camera"`), []byte(`name="BuildCamera"`), 1)
	writeMaterialExportSource(t, p.Root, "scripts/preflight/preferences.aes", `package preflight
import (
    "aego/log"
    "aego/settings"
)
script Preferences {
    func Ready() {
        log.Info("Loaded preferences " + settings.GetString("settings.language") + " " + string(settings.GetFloat("display.renderScale")))
    }
}
`)
	data = bytes.Replace(data, []byte("transform {"), []byte(`component "engine.Script" version=1 { script "`+p.Module+`.preflight.Preferences" {} }
    transform {`), 1)
	if err := os.WriteFile(filepath.Join(p.ScenesDir(), "startup.aescene"), data, 0600); err != nil {
		t.Fatal(err)
	}
	snap, closeProject, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeProject()
	var scene ids.AssetID
	snap.Index().Each(func(e *asset.Entry) {
		if filepath.Base(e.Source) == "startup.aescene" {
			if e.Error != "" {
				t.Error(e.Error)
			}
			scene = e.ID
		}
	})
	if scene.IsZero() || scene == p.MainScene {
		t.Fatal("startup scene did not get its own asset ID")
	}
	return scene
}

func checkApplicationFiles(t *testing.T, l layout, target Target, app project.BuildApplication, img image.Image) {
	t.Helper()
	check := func(path string, want []byte) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || len(want) == 0 || !bytes.Contains(data, want) {
			t.Fatalf("missing application metadata or icon in %s: %v", path, err)
		}
	}
	if target.Web() {
		png, err := icon.PNG(icon.Sized(img, webIconSize))
		if err != nil {
			t.Fatal(err)
		}
		check(filepath.Join(l.root, webIcon), png)
		check(filepath.Join(l.root, webIndex), []byte(`<link rel="icon" href="favicon.png">`))
		file, err := os.Open(l.binary())
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		var header [8]byte
		if _, err := io.ReadFull(file, header[:]); err != nil || string(header[:]) != "\x00asm\x01\x00\x00\x00" {
			t.Fatal("expected WebAssembly module", err)
		}
		return
	}
	info, err := buildinfo.ReadFile(l.binary())
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"GOOS": target.OS, "GOARCH": target.Arch}
	for _, s := range info.Settings {
		if v, ok := expected[s.Key]; ok && s.Value == v {
			delete(expected, s.Key)
		}
	}
	if len(expected) != 0 {
		t.Fatalf("binary target mismatch: %v", expected)
	}
	png, err := icon.PNG(icon.Sized(img, 256))
	if err != nil {
		t.Fatal(err)
	}
	switch target.OS {
	case "linux":
		check(filepath.Join(l.root, l.exe+".desktop"), []byte("X-Aego-Application-ID="+app.AppID+"\n"))
		check(filepath.Join(l.root, "icon.png"), png)
	case "darwin":
		check(filepath.Join(l.app, "Contents/Info.plist"), []byte("<string>"+app.AppID+"</string>"))
		icns, err := macos.ICNS(img)
		if err != nil {
			t.Fatal(err)
		}
		check(filepath.Join(l.app, "Contents/Resources/icon.icns"), icns)
	case "windows":
		check(l.binary(), png)
	default:
		t.Fatalf("unverified icon format on %s", target.OS)
	}
}

func profilePlayer(t *testing.T, game, dir string, mods ...sdk.Module) *player.Player {
	t.Helper()
	if game == "platformer-stable" {
		mods = append(mods, fixture.Platformer{})
	}
	g, err := player.Open(player.Config{Data: dir, Headless: true, NoProfile: true, Seed: 42, FrameTime: 1.0 / 60, Logger: log.Nop()}, sdk.AdaptAll(mods)...)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestStandaloneApplication(t *testing.T) { checkStandaloneApplication(t, "host") }

func TestBrowserApplication(t *testing.T) { checkStandaloneApplication(t, "web") }

func checkStandaloneApplication(t *testing.T, name string) {
	t.Helper()
	target, err := ParseTarget(name)
	if err != nil {
		t.Fatal(err)
	}
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	for _, game := range profileGames {
		for _, mode := range []string{bundle.Development, bundle.Release} {
			t.Run(game+"/"+mode, func(t *testing.T) {
				p := profileProject(t, game)
				scene := applicationScene(t, p, root)
				app := project.BuildApplication{GameVersion: "2.3.4", AppID: "org.example.preview", MainScene: scene.String(), Icon: "build-icon.png"}
				img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
				draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{R: 37, G: 145, B: 64, A: 255}), image.Point{}, draw.Src)
				png, err := icon.PNG(img)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(p.Root, app.Icon), png, 0600); err != nil {
					t.Fatal(err)
				}
				b := project.BuildPreset{Mode: mode, Target: name, Stored: mode == bundle.Release, Application: app}.Duplicate("Preview")
				p.Builds = []project.BuildPreset{b}
				p.Override("desktop", "display.preset", aetext.Ident("High"))
				p.Override(b.ID, "settings.language", aetext.String("ru"))
				p.Override(b.ID, "display.preset", aetext.Ident("Low"))
				if err := p.Save(); err != nil {
					t.Fatal(err)
				}
				doc, err := project.Load(p.Root)
				if err != nil || len(doc.Builds) != 1 || doc.Builds[0] != b {
					t.Fatal("reload preset", err)
				}
				r := standaloneBuild(t, Options{Project: doc, Engine: root, Out: filepath.Join(t.TempDir(), "build"), Profile: mode, Target: b.Target, Stored: b.Stored, Application: doc.Builds[0].Application, PresetID: b.ID})
				if doc.Icon != p.Icon || doc.GameVersion != p.GameVersion || doc.MainScene != p.MainScene {
					t.Fatal("export changed project defaults")
				}
				l := layoutFor(target, r.Out, doc)
				checkApplicationFiles(t, l, target, app, img)
				if target.Web() {
					checkWebPlayer(t, root, r, doc, game, "application")
				} else {
					runWithSettings(t, r, p.Root, "sample", app.AppID)
				}
				g := profilePlayer(t, game, l.data)
				defer g.Close()
				if !g.Step() {
					t.Fatal("startup failed")
				}
				a := g.Data.Game
				if r.AppID != app.AppID || r.GameVersion != app.GameVersion || a.ApplicationID() != app.AppID || a.Version != app.GameVersion || a.Module != p.Module || g.Data.Profile != mode {
					t.Fatal("player identity mismatch", a.ApplicationID(), a.Version, a.Module, g.Data.Profile)
				}
				if r.StartScene != app.MainScene || a.MainScene != scene || !g.Scene.IsAlive(g.Scene.Find(g.Scene.Root(), "BuildCamera")) {
					t.Fatal("player did not load the configured scene")
				}
				s := g.Settings
				if lang := s.Text(s.Key("settings.language")); lang != "ru" {
					t.Fatalf("language=%q", lang)
				}
				if q := s.Float(s.Key("display.renderScale")); q != .65 {
					t.Fatalf("renderScale=%v", q)
				}
				if len(r.Layout.Blocks) == 0 || r.Stored != b.Stored {
					t.Fatal("missing packaging details")
				}
				for _, block := range r.Layout.Blocks {
					if block.Encoding != "stored" || (block.Package != "") != b.Stored {
						t.Fatal("unexpected packaging", block)
					}
				}
				for _, action := range []string{"identity", "icon", "language", "quality", "compression", "scene"} {
					t.Logf("application %s/%s/%s checked", game, mode, action)
				}
			})
		}
	}
}
