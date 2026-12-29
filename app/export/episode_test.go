//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/content"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

type episode struct {
	dir string
	*content.Catalog
}

func readEpisodeFile(t *testing.T, dir, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func putEpisodeFile(t *testing.T, dir, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), b, 0600); err != nil {
		t.Fatal(err)
	}
}

// Export Night Watch alone or with the yard scene, using the same importer and player as Last Signal.
func episodeProject(t *testing.T, layout string) *project.Project {
	t.Helper()
	src := "../../examples/last-signal"
	dir := t.TempDir()
	files := []string{
		"assets/voice/incident.en.radio.wav", "assets/night-watch.aedialogue", "assets/night-watch.aeui",
		"assets/antenna.png", "assets/mira.png", "assets/radio.aeloc", "scripts/radio/watch.aes", "scenes/night-watch.aescene",
	}
	if layout == "multiple" {
		files = append(files, "scripts/radio/cart.aes", "scenes/yard.aescene", "assets/cart.aeui", "assets/subtitles.aeui")
	}
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{file, file + ".meta"} {
			putEpisodeFile(t, dir, name, readEpisodeFile(t, src, name))
		}
	}
	raw := readEpisodeFile(t, src, project.FileName)
	putEpisodeFile(t, dir, project.FileName, bytes.Replace(raw, []byte("15000000000000000000000000000001"), []byte(strings.TrimPrefix(watchPackage, "level:")), 1))
	const loc = "assets/radio.aeloc"
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(readEpisodeFile(t, dir, loc), &catalog); err != nil {
		t.Fatal(err)
	}
	delete(catalog, "Media")
	raw, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	putEpisodeFile(t, dir, loc, raw)
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func exportEpisode(t *testing.T, p *project.Project, layout string) episode {
	t.Helper()
	return exportEpisodeWith(t, p, layout, Options{Split: true})
}

func exportEpisodeWith(t *testing.T, p *project.Project, layout string, opt Options) episode {
	t.Helper()
	snap, close, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	out := t.TempDir()
	target := Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	j := job{p: p, t: target, snap: snap, profile: bundle.Release, out: out, l: layoutFor(target, out, p), opt: opt, rep: &Report{}}
	if ds := checkInputs(p, snap, bundle.Release, false, &j); Blocking(ds) > 0 {
		t.Fatalf("release: %+v", ds)
	}
	if err := j.data(); err != nil {
		t.Fatal(err)
	}
	c, err := content.Verify(t.Context(), j.l.data)
	if err != nil {
		t.Fatal(err)
	}
	if (len(c.Files) == 2) != (layout == "single") {
		t.Fatal(layout, len(c.Files))
	}
	return episode{j.l.data, c}
}

func playEpisode(t *testing.T, dir string) {
	t.Helper()
	runEpisode(t, dir, nil)
}

func runEpisode(t *testing.T, dir string, onLine func()) {
	t.Helper()
	g, err := player.Open(player.Config{Headless: true, Data: dir, NoProfile: true, Logger: log.Nop(), Seed: 42, FrameTime: 1.0 / 60})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	for range 20 {
		if !g.Step() || len(g.Scripts.Faults()) > 0 {
			t.Fatal(g.Engine.Err(), g.Scripts.Faults())
		}
		ui := gameui.Of(g.Engine.MainWorld())
		for _, node := range g.Scene.PreOrder() {
			for _, el := range ui.Elements(node) {
				if el.Visible && el.Enabled && el.Action == "watchNext" && el.Text == "Keep listening" {
					if onLine != nil {
						onLine()
					}
					return
				}
			}
		}
	}
	t.Fatal("missing Night Watch dialogue after opening exported build")
}

func (e episode) install(t *testing.T, store string) {
	t.Helper()
	out, err := content.Stage(t.Context(), e.dir, store, e.Revision, content.DefaultQuota)
	if err != nil || out.Trial != e.Revision {
		t.Fatal(out, err)
	}
	if _, err := content.Select(t.Context(), store, e.Revision, false); err != nil {
		t.Fatal(err)
	}
}

func episodeVersions(t *testing.T, layout string) (base, next, large episode) {
	t.Helper()
	p := episodeProject(t, layout)
	large = exportEpisode(t, p, layout)
	smallEpisode(t, p)
	base = exportEpisode(t, p, layout)
	materialDependencyPNG(t, p, "assets/antenna.png", color.NRGBA{B: 90, A: 255})
	next = exportEpisode(t, p, layout)
	plan, err := content.Compare(base.Catalog, next.Catalog)
	if err != nil || len(plan.Changed) != 1 || plan.Changed[0] != "15d20000000000000000000000000001" || plan.Reuse <= plan.Transfer {
		t.Fatal(plan, err)
	}
	if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
		t.Fatal(err)
	}
	for _, e := range []episode{base, next, large} {
		t.Logf("%s %s core=%d bytes total=%d", layout, e.Revision, e.Files[1].Size, e.Bytes)
		playEpisode(t, e.dir)
	}
	return
}

func smallEpisode(t *testing.T, p *project.Project) {
	t.Helper()
	// Keep the protocol fixture below the full-response limit while retaining the HUD and dialogue.
	meta := readEpisodeFile(t, p.Root, "assets/antenna.png.meta")
	putEpisodeFile(t, p.Root, "assets/mira.png.meta", bytes.Replace(meta, []byte("15d20000000000000000000000000001"), []byte("15d10000000000000000000000000001"), 1))
	materialDependencyPNG(t, p, "assets/mira.png", color.NRGBA{G: 90, A: 255})
	materialDependencyPNG(t, p, "assets/antenna.png", color.NRGBA{R: 90, A: 255})
}
