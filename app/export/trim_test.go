//go:build aego_export_smoke && !js

package export

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/tests/storyreplay"
)

func TestStandaloneTrim(t *testing.T) { checkStandaloneTrim(t, "host") }

func TestBrowserTrim(t *testing.T) { checkStandaloneTrim(t, "web") }

func checkStandaloneTrim(t *testing.T, name string) {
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
				addRoutePrefabs(t, p)

				build := func(trim bool) *Report {
					t.Helper()
					opts := Options{Project: p, Engine: root, Target: name, Profile: mode, Out: filepath.Join(t.TempDir(), "game"), TrimPrefabs: trim}
					if trim {
						opts.PrefabFolders = pickupDir
					}
					rep := standaloneBuild(t, opts)
					if target.Web() {
						scenario := "full"
						if trim {
							scenario = "reduced"
						}
						checkWebPlayer(t, root, rep, p, game, scenario)
					} else {
						runStandalone(t, rep, p.Root)
					}
					return rep
				}
				full, small := build(false), build(true)
				compareTrim(t, full, small, p.Native)
				if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
					t.Fatal(err)
				}
				slots := save.NewMemoryStore()
				var baseline routeState
				for _, r := range []*Report{full, small} {
					l := layoutFor(target, r.Out, p)
					readRouteSave(t, game, l.data, slots, r.TrimPrefabs)
					if game == "topdown" {
						route := "full"
						if r.TrimPrefabs {
							route = "reduced"
						}
						j := &job{l: l, t: target}
						if target.Web() {
							var index webList
							raw, err := os.ReadFile(filepath.Join(l.data, WebFiles))
							if err != nil {
								t.Fatal(err)
							}
							if err := json.Unmarshal(raw, &index); err != nil || len(index.Files) == 0 {
								t.Fatal("invalid web download list", err)
							}
							j.files = index.Files
						}
						result := playRoute(t, j, slots, route, 60, "en")
						if r.TrimPrefabs && result != baseline {
							t.Fatal("hero position or audio state changed", baseline, result)
						}
						baseline = result
					}
					if game == "last-signal" {
						for _, route := range []string{"seal", "open"} {
							playDecision(t, l.data, route)
						}
					}
				}
				if _, err := os.Stat(p.Root); !os.IsNotExist(err) {
					t.Fatal("source project became available during playback")
				}
				for _, action := range []string{"full", "reduced", "found", "missing"} {
					t.Logf("trim %s/%s/%s checked", game, mode, action)
				}
			})
		}
	}
}

func compareTrim(t *testing.T, full, small *Report, native bool) {
	t.Helper()
	c, err := Compare(full, small)
	if err != nil || !slices.Contains(c.Settings, "prefabs") {
		t.Fatalf("missing selection diff: %+v %v", c, err)
	}
	if !native && small.DataSize >= full.DataSize {
		t.Fatal("unused prefabs did not reduce build", full.DataSize, small.DataSize)
	}
	for _, r := range []*Report{full, small} {
		keep := !r.TrimPrefabs || native
		for path, want := range map[string]bool{pickupPath: true, safePath: true, sparePath: keep, "prefabs/bonus.aeprefab": keep} {
			present := slices.ContainsFunc(r.Layout.Assets, func(a AssetRecord) bool { return a.Source == path })
			if present != want {
				t.Fatalf("trim=%t native=%t %s present=%t", r.TrimPrefabs, native, path, present)
			}
		}
	}
	previous := map[string]AssetRecord{}
	for _, a := range full.Layout.Assets {
		previous[a.ID] = a
	}
	for _, a := range small.Layout.Assets {
		b, ok := previous[a.ID]
		if !ok || b.Source != a.Source || b.Input != a.Input || b.Kind != a.Kind || a.Prepared != b.Prepared {
			t.Fatalf("unexpected change to %s", a.Source)
		}
		delete(previous, a.ID)
	}
	for _, a := range previous {
		removed := slices.ContainsFunc(small.Prefabs, func(d PrefabDecision) bool {
			return d.ID == a.ID && d.Excluded && d.Reason == "no incoming references or declared lookups"
		})
		if native || a.Kind != asset.ArtPrefab || !removed {
			t.Fatal("lost asset", a.Source)
		}
	}
	t.Logf("game data %d → %d bytes, %d prefabs omitted, native=%t", full.DataSize, small.DataSize, len(previous), native)
}

func readRouteSave(t *testing.T, game, dir string, slots *save.Store, restore bool) {
	t.Helper()
	g := profilePlayer(t, game, dir)
	defer g.Close()
	g.Engine.SetService(persistence.StoreID, slots)
	step := func() {
		t.Helper()
		if !g.Step() || len(g.Scripts.Faults()) != 0 {
			t.Fatal(g.Engine.Err(), g.Scripts.Faults())
		}
	}
	step()
	paths := asset.PrefabPaths(g.Data.Index)
	for _, path := range []string{pickupPath, safePath} {
		if paths[path].IsZero() {
			t.Fatal("missing asset", path)
		}
	}
	count := map[string]int{}
	for _, id := range g.Scene.PreOrder() {
		count[g.Scene.Name(id)]++
	}
	if count["Supply"] != 1 || count["Backup"] != 1 || count["Unused"] != 0 {
		t.Fatalf("dynamic choice or fallback failed: %v", count)
	}
	svc := savegame.Of(g.Engine.MainWorld())
	const slot = "exportroute"
	if !restore {
		if err := svc.ApplyFacts([]aetext.Field{{Name: "delivery", Value: aetext.Int(73)}}); err != nil {
			t.Fatal(err)
		}
		if err := svc.Save(slot); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 120 && !slots.Exists(slot); i++ {
			step()
		}
		if _, err := slots.Load(slot); err != nil {
			t.Fatal(err)
		}
		return
	}
	if _, ok := svc.Global("delivery"); ok {
		t.Fatal("state leaked between players")
	}
	original := g.Scene
	if err := svc.Load(slot); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 240 && g.Scene == original; i++ {
		step()
	}
	if g.Scene == original {
		t.Fatal("save did not restore the scene")
	}
	if v, ok := savegame.Of(g.Engine.MainWorld()).Global("delivery"); !ok || v.Int != 73 {
		t.Fatal("lost saved fact", v)
	}
}

func playDecision(t *testing.T, dir, route string) {
	t.Helper()
	input := new(storyreplay.CrewInput)
	g := profilePlayer(t, "last-signal", dir, input)
	defer g.Close()
	s := storyreplay.Session{Engine: g.Engine, Scene: g.Scene, Scripts: g.Scripts, Step: g.Step}
	result, err := s.Crew(input, g.Loader, "en", route)
	if err != nil || result.DecisionCount != 1 {
		t.Fatalf("%s: %v %+v", route, err, result)
	}
	t.Logf("%s: %s, reward count %d", route, result.State, result.RewardCount)
}
