package export

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/vfs"
)

const (
	pickupDir    = "prefabs/cache"
	pickupPath   = pickupDir + "/supply.aeprefab"
	safePath     = "prefabs/backup.aeprefab"
	sparePath    = "prefabs/cache-old/unused.aeprefab"
	choiceScript = "scripts/cache/choose.aes"
)

type routeImporter struct{}

func (routeImporter) SourceDependencies() bool    { return true }
func (routeImporter) ID() string                  { return "route.Station" }
func (routeImporter) Version() int                { return 1 }
func (routeImporter) Extensions() []string        { return []string{".station"} }
func (routeImporter) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (routeImporter) Import(c *pipeline.ImportContext) (*pipeline.Result, error) {
	id, ok := c.Lookup("prefabs/bonus.aeprefab")
	if !ok {
		return nil, fmt.Errorf("missing bonus")
	}
	const kind asset.ArtifactKind = "station"
	return &pipeline.Result{Kind: kind, Deps: []ids.AssetID{id}, Artifacts: []pipeline.Produced{{Kind: kind, Data: c.Source}}}, nil
}

func addRoutePrefabs(t *testing.T, p *project.Project) {
	t.Helper()
	write := func(path, body string) { writeMaterialExportSource(t, p.Root, path, body) }
	for i, path := range []string{pickupPath, safePath, sparePath, "prefabs/bonus.aeprefab"} {
		write(path, fmt.Sprintf("prefab version=1 { node \"%032x\" name=\"%s\" {} }", 100+i, []string{"Supply", "Backup", "Unused", "Bonus"}[i]))
	}
	write(choiceScript, `package cache
import (
 "aego/scene"
 "aego/log"
)
script Choose {
 @export var Name string = "supply"
 func Ready() {
  item := scene.PrefabOr(Name + ".aeprefab", "prefabs/cache", "prefabs/backup.aeprefab")
  instance := scene.Instantiate(item, nil)
  log.Info("Selected " + Name + " -> " + instance.Name())
 }
}
`)
	main := "scenes/main.aescene"
	data, err := os.ReadFile(filepath.Join(p.Root, main))
	if err != nil {
		t.Fatal(err)
	}
	write(main, strings.Replace(string(data), `scene version=1 {`, `scene version=1 {
 node "71000000000000000000000000000001" name="SupplyPoint" {
  component "engine.Script" version=1 { script "`+p.Module+`.cache.Choose" {} }
 }
 node "71000000000000000000000000000002" name="MissingPoint" {
  component "engine.Script" version=1 { script "`+p.Module+`.cache.Choose" { Name="absent" } }
 }`, 1))
}

func routeProject(t *testing.T, current, extension bool) (*project.Project, *pipeline.Pipeline) {
	t.Helper()
	p := copyExampleProject(t, "topdown")
	if current {
		p.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release", Split: true, TrimPrefabs: true, PrefabFolders: pickupDir}.Duplicate("Station")}
		if err := p.Save(); err != nil {
			t.Fatal(err)
		}
		var err error
		p, err = project.Load(p.Root)
		if err != nil || len(p.Builds) != 1 || p.Builds[0].PrefabFolders != pickupDir {
			t.Fatal("reopen", err)
		}
	}
	addRoutePrefabs(t, p)
	ws, err := projects.OpenWorkspace(p, "", false)
	if err != nil {
		t.Fatal(err)
	}
	imps, err := run.Importers(ws)
	if err != nil {
		t.Fatal(err)
	}
	if extension {
		if err := imps.Register(routeImporter{}); err != nil {
			t.Fatal(err)
		}
		writeMaterialExportSource(t, p.Root, "assets/entrance.station", "east")
	}
	pl, err := pipeline.Open(p, imps, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pl.Close)
	if _, _, err := pl.Scan(); err != nil {
		t.Fatal(err)
	}
	if b, err := pl.ImportAll(); err != nil || len(b.Failed) > 0 || len(b.Retry) > 0 {
		t.Fatalf("import: %v %+v", err, b.Failed)
	}
	return p, pl
}

func TestTopdownPackages(t *testing.T) {
	for _, format := range []string{"legacy", "current"} {
		for _, provider := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := format + "/" + provider + "/" + source
				t.Run(name, func(t *testing.T) {
					checkTopdownPackages(t, name, format == "current", provider == "extension", source == "live")
				})
			}
		}
	}
}

func checkTopdownPackages(t *testing.T, name string, current, extension, live bool) {
	p, pl := routeProject(t, current, extension)
	snap := Take(pl)
	opt := Options{Project: p, Snapshot: snap, CheckOnly: true, Target: "web", Profile: bundle.Release, TrimPrefabs: true, Out: filepath.Join(t.TempDir(), "export")}
	if live {
		editor := p.Clone()
		if !current {
			editor.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release", Split: true, TrimPrefabs: true}.Duplicate("Draft")}
		}
		editor.Builds[0].PrefabFolders = pickupDir
		editor.Builds[0].Name = "Unsaved station"
		snap.BindProject(editor)
		editor.Builds[0].PrefabFolders = ""
		p = snap.ProjectOr(nil)
		if p == nil || p.Builds[0].Name != "Unsaved station" || p.Builds[0].PrefabFolders != pickupDir {
			t.Fatal("lost captured project")
		}
	}
	folders := pickupDir
	if current || live {
		folders = p.Builds[0].PrefabFolders
	}
	line := prefabCallLine(t, p.Root, choiceScript)
	reject := func(hint string) {
		t.Helper()
		r, err := Export(opt)
		if err == nil || r == nil || !r.Blocked || !slices.ContainsFunc(r.Issues, func(i Issue) bool {
			return i.Code == CodeMissing && i.Line == line && strings.HasSuffix(i.File, choiceScript) && strings.Contains(i.Message, hint)
		}) {
			t.Fatalf("expected %q at %s:%d: %v %+v", hint, choiceScript, line, err, r)
		}
		if _, err := os.Stat(opt.Out); !os.IsNotExist(err) {
			t.Fatal("blocked export wrote output", err)
		}
	}
	reject("--prefab-folders")
	opt.PrefabFolders = folders
	opt.Split = true
	if current || live {
		opt.PresetID = p.Builds[0].ID
	}
	if r, err := Export(opt); err != nil || r.Blocked {
		t.Fatalf("declared: %v %+v", err, r)
	}
	paths := asset.PrefabPaths(snap.idx)
	for _, n := range []string{pickupPath, safePath, sparePath, "prefabs/bonus.aeprefab"} {
		if paths[n].IsZero() {
			t.Fatal("fixture lost", n)
		}
	}
	drop := func(path string) {
		t.Helper()
		id := paths[path]
		b, err := pl.Delete(id)
		if err != nil || len(b.Failed) != 0 || len(b.Retry) != 0 || !slices.Contains(b.Removed, id) {
			t.Fatalf("delete %s: %v %+v", path, err, b)
		}
		snap = Take(pl)
		if live {
			snap.BindProject(p)
		}
		opt.Snapshot = snap
		if e, ok := snap.idx.Lookup(id); ok && !e.Missing {
			t.Fatal("removed asset still present", path)
		}
	}
	targets := []Target{{OS: "linux", Arch: "amd64"}, webTarget}
	type route struct {
		fps      int
		language string
	}
	routes := []route{{60, "en"}}
	if current && !extension && !live {
		routes = nil
		for _, fps := range []int{30, 60, 144} {
			for _, lang := range []string{"ru", "en"} {
				routes = append(routes, route{fps, lang})
			}
		}
	}
	baselines := make([]routeState, len(targets)*len(routes))
	stores := make([]*save.Store, len(baselines))
	for _, mode := range []string{"full", "reduced", "optional"} {
		if mode == "optional" {
			drop(pickupPath)
		}
		for k, target := range targets {
			output := t.TempDir()
			j := job{p: p, t: target, snap: snap, profile: bundle.Release, out: output, l: layoutFor(target, output, p), rep: &Report{}}
			j.opt.Split = true
			if mode != "full" {
				j.opt.TrimPrefabs = true
				j.opt.PrefabFolders = folders
			}
			if ds := checkInputs(p, snap, bundle.Release, false, &j); Blocking(ds) > 0 {
				t.Fatalf("checking %s: %+v", mode, ds)
			}
			if err := j.data(); err != nil {
				t.Fatal(mode, err)
			}
			game, files := mountPreparedGame(t, &j)
			required := map[string]bool{safePath: true, pickupPath: mode != "optional", sparePath: mode == "full", "prefabs/bonus.aeprefab": mode == "full" || extension}
			for path, want := range required {
				if _, found := game.Index.Lookup(paths[path]); found != want {
					t.Fatalf("%s %s %t, want %t", mode, path, found, want)
				}
			}
			verifyDelivery(t, &j, game.Index, files)
			for i, r := range routes {
				slot := k*len(routes) + i
				if mode == "full" {
					stores[slot] = save.NewMemoryStore()
				}
				state := playRoute(t, &j, stores[slot], mode, r.fps, r.language)
				if mode == "full" {
					baselines[slot] = state
				} else if mode == "reduced" && state != baselines[slot] {
					t.Fatalf("full and reduced differ %v %+v %+v", r, baselines[slot], state)
				}
			}
			t.Logf("%s %s read %d blocks, stored %d bytes", target.String(), mode, len(j.rep.Layout.Blocks), j.rep.Layout.Payload)
		}
	}
	if current && !extension && !live {
		for _, r := range routes {
			t.Logf("game %dfps/%s/topdown checked", r.fps, r.language)
		}
	}
	drop(safePath)
	reject("required fallback")
	opt.TrimPrefabs = false
	opt.PresetID = ""
	reject("required fallback")
	for _, action := range []string{"declared", "missing", "required", "optional", "fallback", "full", "reduced"} {
		t.Logf("delivery %s/%s checked", name, action)
	}
}

func verifyDelivery(t *testing.T, j *job, index *asset.Index, files *vfs.VFS) {
	t.Helper()
	r := j.rep.Layout
	if len(r.Plan.Missing) > 0 || len(r.Assets) != index.Len() {
		t.Fatal("incomplete plan", r.Plan.Missing, len(r.Assets), index.Len())
	}
	planned := make(map[string]string)
	for _, reason := range r.Plan.Reasons {
		planned[reason.AssetID.String()] = reason.Bundle
	}
	for _, id := range r.Plan.Unreached {
		planned[id.String()] = "compatibility"
	}
	var charged int64
	for _, e := range r.Assets {
		want, ok := planned[e.ID]
		kept := want == "compatibility" && e.Bundle == "core" && e.Root != ""
		if !ok || want != e.Bundle && !kept {
			t.Fatalf("unexplained owner %s: %s, expected %s", e.ID, e.Bundle, want)
		}
		delete(planned, e.ID)
		charged += e.Charged
	}
	if charged != r.Payload || len(planned) > 0 {
		t.Fatal("unaccounted assets", charged, r.Payload, planned)
	}
	blocks := map[string]Block{}
	var prepared int64
	for _, b := range r.Blocks {
		path := bundle.Scheme + "://" + b.Path
		data, err := files.ReadFile(path)
		sum := sha256.Sum256(data)
		if _, duplicate := blocks[path]; duplicate || err != nil || int64(len(data)) != b.Prepared || fmt.Sprintf("%x", sum[:8]) != b.Hash {
			t.Fatalf("read %s: %v", path, err)
		}
		blocks[path] = b
		prepared += b.Prepared
	}
	if prepared != r.Prepared {
		t.Fatalf("prepared %d, read %d bytes", r.Prepared, prepared)
	}
	index.Each(func(e *asset.Entry) {
		for _, a := range e.Artifacts {
			b, ok := blocks[a.Path]
			if !ok || b.Prepared != a.Size || b.Hash != a.Hash || !slices.Contains(b.Owners, e.ID.String()) {
				t.Fatal("missing block or owner", e.ID, a.Path)
			}
			b.Owners = slices.DeleteFunc(slices.Clone(b.Owners), func(id string) bool { return id == e.ID.String() })
			if len(b.Owners) == 0 {
				delete(blocks, a.Path)
			} else {
				blocks[a.Path] = b
			}
		}
	})
	if len(blocks) != 0 {
		t.Fatalf("unreferenced blocks: %d", len(blocks))
	}
}

type routeState struct {
	Position mathx.Vec2
	Audio    [32]byte
}

func saveRoute(t *testing.T, service *savegame.Service, step func(), slots *save.Store, slot string) {
	t.Helper()
	id, err := service.RequestWrite(slot)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		step()
		switch state := service.WriteStatus(id); state {
		case "saved":
			if _, err := slots.Load(slot); err != nil {
				t.Fatal(err)
			}
			return
		case "pending":
			if time.Now().After(deadline) {
				t.Fatalf("save %q (request %d) still pending", slot, id)
			}
			time.Sleep(time.Millisecond)
		default:
			t.Fatalf("save %q (request %d) ended with %s", slot, id, state)
		}
	}
}

func playRoute(t *testing.T, j *job, slots *save.Store, mode string, fps int, lang string) routeState {
	t.Helper()
	cfg := player.Config{Headless: true, NoProfile: true, Logger: log.Nop(), Seed: 42, FrameTime: 1.0 / float64(fps), Data: j.l.data}
	if j.t.Web() {
		cfg.Bundle = preparedWebBundle(t, j)
		cfg.Data = ""
	}
	g, err := player.Open(cfg)
	if err != nil {
		t.Fatal(mode, err)
	}
	defer g.Close()
	g.Engine.SetService(persistence.StoreID, slots)
	w := g.Engine.MainWorld()
	step := func() {
		t.Helper()
		before := w.Time.Tick()
		for range 4096 {
			if !g.Step() || len(g.Scripts.Faults()) > 0 {
				t.Fatal(mode, g.Engine.Err(), g.Scripts.Faults())
			}
			if g.Engine.MainWorld() != w || w.Time.Tick() != before {
				return
			}
			runtime.Gosched()
		}
		t.Fatal("simulation barrier")
	}
	step()
	ui := gameui.Of(w)
	if err := ui.SetLanguage(lang); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"en": "West cache", "ru": "Западный склад"}
	if got := ui.Translate("district.west", nil); got.Text != want[lang] || got.Language != lang {
		t.Fatal("district HUD", lang, got)
	}
	count := map[string]int{}
	for _, h := range g.Scene.PreOrder() {
		count[g.Scene.Name(h)]++
	}
	if mode == "optional" {
		if count["Backup"] != 1 || count["Backup_2"] != 1 || count["Supply"] != 0 {
			t.Fatal("fallback", count)
		}
	} else if count["Supply"] != 1 || count["Backup"] != 1 {
		t.Fatal("spawn", count)
	}
	hero := g.Scene.Find(g.Scene.Root(), "Hero")
	if hero.IsZero() {
		t.Fatal("hero")
	}
	start := g.Scene.WorldPosition(hero)
	if err := input.Of(w).Inject(0, "MoveX", 1); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		step()
	}
	pos := g.Scene.WorldPosition(hero)
	if pos == start {
		t.Fatal("input ignored")
	}
	if err := input.Of(w).Inject(0, "MoveX", 0); err != nil {
		t.Fatal(err)
	}
	hash := rewind.NewHasher()
	audio.Of(w).Hash(hash)
	service := savegame.Of(w)
	if mode == "full" {
		if err := service.ApplyFacts([]aetext.Field{{Name: "station", Value: aetext.Int(7)}}); err != nil {
			t.Fatal(err)
		}
		saveRoute(t, service, step, slots, "station")
	} else if mode == "reduced" {
		if err := service.Load("station"); err != nil {
			t.Fatal(err)
		}
		doc, err := slots.Load("station")
		if err != nil {
			t.Fatal(err)
		}
		id := g.Scene.ID(hero).String()
		var transform *save.Reader
		for _, n := range doc.Nodes {
			if n.Label == id {
				transform = save.NewReader(n, nil).Block("transform", "")
				break
			}
		}
		if transform == nil {
			t.Fatal("no saved hero transform", id)
		}
		saved := transform.Vec2("position", start)
		if saved == start {
			t.Fatal("hero never moved before save")
		}
		original := g.Scene
		for i := 0; i < 240 && g.Scene == original; i++ {
			step()
		}
		if g.Scene == original {
			t.Fatal("load did not restore scene")
		}
		hero = g.Scene.Find(g.Scene.Root(), "Hero")
		if hero.IsZero() || g.Scene.WorldPosition(hero) != saved {
			t.Fatal("lost hero position", fps, lang, "saved", saved, "after load", g.Scene.WorldPosition(hero))
		}
		if v, ok := savegame.Of(g.Engine.MainWorld()).Global("station"); !ok || v.Int != 7 {
			t.Fatal("lost saved state", v)
		}
	}
	return routeState{pos, hash.Sum()}
}
