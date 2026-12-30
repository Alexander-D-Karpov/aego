//go:build !js

package export

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/tests/storyreplay"
)

const watchPackage = "level:16ea0000000000000000000000000001"

func watchProject(t *testing.T) *project.Project {
	t.Helper()
	return copyExampleProject(t, "last-signal")
}

func copyExampleProject(t *testing.T, example string) *project.Project {
	t.Helper()
	dir := t.TempDir()
	src := os.DirFS(filepath.Join("../../examples", example))
	for _, name := range []string{"assets", "scripts", "scenes"} {
		tree, err := fs.Sub(src, name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.CopyFS(filepath.Join(dir, name), tree); err != nil {
			t.Fatal(err)
		}
	}
	b, err := fs.ReadFile(src, project.FileName)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, project.FileName), b, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func watchExport(t *testing.T, p *project.Project, target Target) (string, *content.Catalog, string) {
	t.Helper()
	snap, close, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	out := t.TempDir()
	j := job{p: p, t: target, snap: snap, profile: bundle.Release, out: out, l: layoutFor(target, out, p), opt: Options{Split: true}, rep: &Report{}}
	if ds := checkInputs(p, snap, bundle.Release, false, &j); Blocking(ds) > 0 {
		t.Fatalf("release: %+v", ds)
	}
	if err = j.data(); err != nil {
		t.Fatal(err)
	}
	c, err := content.Verify(t.Context(), j.l.data)
	if err != nil {
		t.Fatal(err)
	}
	data, v, err := player.Mount(j.l.data)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Unmount(bundle.Scheme)
	for _, pkg := range data.Packages {
		if pkg.ID != watchPackage {
			continue
		}
		count := 0
		for _, b := range j.rep.Layout.Blocks {
			if b.Package == pkg.ID {
				count++
				if b.Startup {
					t.Fatal("eager chapter block", b)
				}
			}
		}
		if count < 3 {
			t.Fatal("incomplete chapter", count, pkg.Paths)
		}
		t.Logf("%s revision=%s bytes=%d chapter=%d blocks=%d", target.String(), c.Revision, c.Bytes, pkg.Size, count)
		return j.l.data, c, pkg.Archive
	}
	t.Fatal("missing optional chapter", data.Packages)
	return "", nil, ""
}

func TestNightWatchDelivery(t *testing.T) {
	for _, target := range []Target{{OS: "linux", Arch: "amd64"}, webTarget} {
		t.Run(target.String(), func(t *testing.T) {
			p := watchProject(t)
			ctx := t.Context()
			store := t.TempDir()
			slots := save.NewMemoryStore()
			sealed := save.NewMemoryStore()
			check := func(dir, reply, version string, restore bool) {
				t.Helper()
				watchPlayer(t, dir, slots, reply, restore, false)
				t.Logf("delivery %s/open/%s checked", target.String(), version)
				watchPlayer(t, dir, sealed, "", restore, true)
				t.Logf("delivery %s/seal/%s checked", target.String(), version)
			}
			dir, first, pak := watchExport(t, p, target)
			name := filepath.Join(dir, pak)
			if err := os.Rename(name, name+".offline"); err != nil {
				t.Fatal(err)
			}
			watchPlayer(t, dir, slots, "", false, false)
			watchPlayer(t, dir, save.NewMemoryStore(), "", false, true)
			if err := os.Rename(name+".offline", name); err != nil {
				t.Fatal(err)
			}
			if _, err := content.Stage(ctx, dir, store, first.Revision, content.DefaultQuota); err != nil {
				t.Fatal(err)
			}
			if _, err := content.Select(ctx, store, first.Revision, false); err != nil {
				t.Fatal(err)
			}
			check(filepath.Join(store, first.Revision), "I flashed my lamp twice. The other light flashed twice, too.", "v1", false)
			script := filepath.Join(p.Root, "assets/night-watch.aedialogue")
			src, err := os.ReadFile(script)
			if err != nil {
				t.Fatal(err)
			}
			update := func(reply string) (string, *content.Catalog, string) {
				t.Helper()
				b := bytes.Replace(src, []byte("radio.watchReply"), []byte(reply), 1)
				if err := os.WriteFile(script, b, 0600); err != nil {
					t.Fatal(err)
				}
				return watchExport(t, p, target)
			}
			fetch := func(dir string, c *content.Catalog, cut string) (content.Result, error) {
				fs := http.StripPrefix("/data/", http.FileServer(http.Dir(dir)))
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if cut != "" && strings.HasSuffix(r.URL.Path, "/"+cut) {
						var start, end int64
						if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
							t.Error(err)
							w.WriteHeader(400)
							return
						}
						for _, f := range c.Files {
							if f.Path == cut {
								w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, f.Size))
								w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
								w.WriteHeader(206)
								_, _ = w.Write([]byte("x"))
								return
							}
						}
						t.Error("unexpected package", cut)
						return
					}
					fs.ServeHTTP(w, r)
				}))
				defer srv.Close()
				return content.Fetch(ctx, srv.URL+"/data/", store, c.Revision, content.DefaultQuota)
			}
			dir, next, _ := update("radio.watchReplyAlt")
			trial, err := fetch(dir, next, "")
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("transfer=%d reused=%d peak=%d", trial.Transferred, trial.Reused, trial.Plan.Peak)
			if !slices.Equal(trial.Plan.Changed, []string{"16ea0000000000000000000000000003"}) || len(trial.Plan.Added)+len(trial.Plan.Removed) > 0 || trial.Reused < trial.Transferred || trial.Current != first.Revision {
				t.Fatal(trial)
			}
			const reply = "Three short flashes. The night train is coming home."
			check(trial.Directory, reply, "v2", true)
			if _, err := content.Select(ctx, store, next.Revision, false); err != nil {
				t.Fatal(err)
			}
			dir, broken, pak := update("radio.watchLights")
			if _, err := fetch(dir, broken, pak); err == nil || !strings.Contains(err.Error(), "interrupted content transfer") {
				t.Fatal("expected an interrupted transfer", err)
			}
			status, err := content.Status(store)
			if err != nil || status.Current != next.Revision || status.Trial != "" || status.Previous != first.Revision {
				t.Fatal(status, err)
			}
			check(filepath.Join(store, status.Current), reply, "torn", true)
		})
	}
}

func watchPlayer(t *testing.T, dir string, slots *save.Store, reply string, restore, seal bool) {
	t.Helper()
	g, err := player.Open(player.Config{Headless: true, Data: dir, NoProfile: true, Logger: log.Nop(), Seed: 42, FrameTime: 1.0 / 60})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	g.Engine.SetService(persistence.StoreID, slots)
	step := func() {
		t.Helper()
		if !g.Step() || len(g.Scripts.Faults()) > 0 {
			t.Fatal(g.Engine.Err(), g.Scripts.Faults())
		}
	}
	current := func() *savegame.Service { return savegame.Of(g.Engine.MainWorld()) }
	if !restore {
		s := storyreplay.Session{Seal: seal, Engine: g.Engine, Scene: g.Scene, Scripts: g.Scripts, Step: g.Step}
		if _, err := s.Run(60, "en", true, nil); err != nil {
			t.Fatal(err)
		}
		if reply == "" && !seal {
			return
		}
	} else {
		step()
		before := current()
		if err := before.Load("watch"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 60 && current() == before; i++ {
			step()
		}
		if current() == before {
			t.Fatal("chapter save did not replace the world")
		}
	}
	if seal {
		if v, ok := current().Global("status"); !ok || v.Str != "Sealed" {
			t.Fatal("sealed route changed", v)
		}
		for k, n := range map[string]int64{"coins": 7, "rewardCount": 0, "arrivals": 0} {
			if v, ok := current().Global(k); v.Int != n || !ok && k != "arrivals" {
				t.Fatal(k, v)
			}
		}
		if v, ok := current().Global("gateOpen"); !ok || v.Bool {
			t.Fatal("opened the sealed gate")
		}
		if !restore {
			saveWatch(t, current(), step, slots)
		}
		return
	}
	wait := func(action, text string) gameui.ElementInfo {
		t.Helper()
		for range 360 {
			h := gameui.Of(g.Engine.MainWorld())
			for _, node := range g.Scene.PreOrder() {
				for _, e := range h.Elements(node) {
					if e.Visible && e.Enabled && e.Action == action && (text == "" || text == e.Text) {
						return e
					}
				}
			}
			step()
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("missing %q %q", action, text)
		return gameui.ElementInfo{}
	}
	tap := func(action, text string) {
		t.Helper()
		el := wait(action, text)
		pt, err := gameui.Of(g.Engine.MainWorld()).ClickPoint(gameui.Address{Element: el.Element.String()})
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
			g.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: kind, Mouse: raw.MouseEvent{Pos: pt, Button: raw.MouseLeft}})
			step()
		}
	}
	caption := "Night watch"
	if restore {
		caption = "Listen again"
	}
	tap("watch", caption)
	tap("watchNext", "Keep listening")
	wait("", reply)
	tap("watchNext", "")
	wait("watch", "Listen again")
	for k, n := range map[string]int64{"coins": 12, "rewardCount": 1, "arrivals": 1} {
		if v, ok := current().Global(k); !ok || v.Int != n {
			t.Fatal(k, v)
		}
	}
	if !restore {
		saveWatch(t, current(), step, slots)
	}
}

func saveWatch(t *testing.T, service *savegame.Service, step func(), slots *save.Store) {
	t.Helper()
	if err := service.Save("watch"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 120 && !slots.Exists("watch"); i++ {
		step()
	}
	if !slots.Exists("watch") {
		t.Fatal("no chapter save")
	}
}
