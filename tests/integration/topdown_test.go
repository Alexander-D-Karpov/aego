package integration

import (
	"go.akarpov.ru/aego/format/aetext"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/modules/spawn"
	"go.akarpov.ru/aego/modules/tiles"
	"runtime"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/gameplay"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/scene"
)

type topdown struct {
	t    *testing.T
	app  *run.App
	in   *input.Service
	hero scene.NodeHandle
	axes [3]float32
}

func openTopdown(t *testing.T) *topdown {
	t.Helper()
	return openTopdownProject(t, copyExample(t, "topdown"))
}

func openTopdownProject(t *testing.T, root string) *topdown {
	t.Helper()
	app := openAt(t, root)
	sc := app.Scene
	td := &topdown{t: t, app: app, hero: sc.Find(sc.Root(), "Hero")}
	td.in = input.Of(app.Engine.MainWorld())
	if td.in == nil || td.hero.IsZero() {
		t.Fatal("the top-down example has no input service or no Hero")
	}
	return td
}

func (td *topdown) set(i int, name string, v float32) {
	if td.axes[i] != v {
		td.axes[i] = v
		if err := td.in.Inject(0, name, v); err != nil {
			td.t.Fatal(err)
		}
	}
}

// walk steers the hero towards a point with the move axes.
func (td *topdown) walk(to mathx.Vec2) float32 {
	d := to.Sub(td.app.Scene.WorldPosition(td.hero))
	l := d.Len()
	if l > 0.15 {
		d = d.Scale(1 / l)
	} else {
		d = mathx.Vec2{}
	}
	td.set(0, "MoveX", d.X)
	td.set(1, "MoveY", d.Y)
	return l
}

func (td *topdown) step() {
	tick := td.app.Engine.MainWorld().Time.Tick()
	for i := 0; i < 4096; i++ {
		td.app.Engine.Step(td.app.Driver())
		if td.app.Engine.MainWorld().Time.Tick() != tick {
			return
		}
		runtime.Gosched()
	}
	td.t.Fatalf("simulation stalled at tick %d", tick)
}

type topdownRun struct {
	damaged, chased, patrolAgain bool
	stats                        gameplay.Stats
	hash                         uint64
}

func driveTopdown(t *testing.T) topdownRun {
	td := openTopdown(t)
	sc := td.app.Scene
	grunt := sc.Find(sc.Root(), "GruntC")
	coin := sc.WorldPosition(sc.Find(sc.Root(), "Coin1"))
	svc := gameplay.Of(td.app.Engine.MainWorld())
	var res topdownRun
	phase := 0
	for i := 0; i < 600; i++ {
		fsm, _ := scene.Get[gameplay.StateMachine](sc, grunt)
		hp, _ := scene.Get[gameplay.Health](sc, grunt)
		if fsm != nil && fsm.Current == "Chase" {
			res.chased = true
		}
		if hp != nil && hp.Current > 0 && hp.Current < hp.Max || !sc.IsAlive(grunt) {
			res.damaged = true
		}
		switch phase {
		case 0:
			if td.walk(coin) < 0.2 || svc.Stats().Pickups > 0 {
				phase = 1
			}
		case 1:
			if td.walk(mathx.Vec2{X: -7, Y: 1}) < 0.3 {
				phase = 2
			}
		case 2:
			if !sc.IsAlive(grunt) || res.damaged {
				phase = 3
				break
			}
			if td.walk(sc.WorldPosition(grunt)) < 1.3 {
				td.set(2, "Attack", float32(i/10%2))
			}
		case 3:
			td.set(2, "Attack", 0)
			td.walk(mathx.Vec2{X: -10, Y: -5})
			if res.chased && fsm != nil && fsm.Current == "Patrol" {
				res.patrolAgain = true
			}
		}
		td.step()
	}
	res.stats = svc.Stats()
	pf := &platformer{app: td.app}
	pf.noFaults(t)
	res.hash = digest(pf)
	return res
}

func TestTopdownExample(t *testing.T) {
	a := driveTopdown(t)
	if a.stats.Pickups == 0 {
		t.Fatal("the hero did not pick up a coin")
	}
	if !a.damaged {
		t.Fatal("the sword never hurt GruntC")
	}
	if !a.chased || !a.patrolAgain {
		t.Fatalf("chase %v, back to patrol %v", a.chased, a.patrolAgain)
	}
	if b := driveTopdown(t); b.hash != a.hash {
		t.Fatal("two runs of the same input differ")
	}
}

func TestTopdownHeroCanLeaveCornerAfterContact(t *testing.T) {
	td := openTopdown(t)
	sc := td.app.Scene
	grunt := sc.Find(sc.Root(), "GruntC")
	sc.SetPosition(td.hero, mathx.V2(-11.59, 6.59))
	sc.SetPosition(grunt, mathx.V2(-10.89, 6.19))
	td.step()
	hp, ok := scene.Get[gameplay.Health](sc, td.hero)
	if !ok || hp.Current >= hp.Max {
		t.Fatal("expected contact damage at the corner")
	}
	start := sc.WorldPosition(td.hero)
	td.set(1, "MoveY", -1)
	for range 20 {
		td.step()
	}
	if end := sc.WorldPosition(td.hero); start.Y-end.Y < 0.5 {
		t.Fatalf("hero trapped between the walls and GruntC: %v -> %v", start, end)
	}
}

func TestTopdownStreamsFourRegionsAndRestoresEdits(t *testing.T) {
	td := openTopdown(t)
	sc := td.app.Scene
	regions := []string{"west_cache", "north_relay", "east_cache", "east_relay"}
	waitFor := func(id ids.NodeID, loaded bool) scene.NodeHandle {
		t.Helper()
		for i := 0; i < 240; i++ {
			td.step()
			h := sc.Handle(id)
			if (!h.IsZero()) == loaded {
				return h
			}
			runtime.Gosched()
		}
		t.Fatalf("region %v did not reach loaded=%v", id, loaded)
		return scene.NodeHandle{}
	}
	depositPattern := func(root scene.NodeHandle) [128]bool {
		t.Helper()
		tm, ok := scene.Get[tiles.Tilemap2D](sc, sc.Find(root, "Copper deposits"))
		if !ok {
			t.Fatal("west cache is missing the deposit layer")
		}
		grid := tm.IntGridMap()
		if len(grid) != 128 || tm.NoiseBakeData == "" {
			t.Fatalf("region did not generate its 16×8 elevation recipe: %d cells", len(grid))
		}
		var pattern [128]bool
		count := 0
		for i := range pattern {
			cell := tiles.CellCoord{X: int32(i%16) - 8, Y: int32(i/16) - 4}
			pattern[i] = !tm.LayerState().GetCell(cell).IsEmpty()
			if pattern[i] {
				count++
			}
		}
		if count == 0 || count == len(pattern) {
			t.Fatalf("expected distinct exposed copper and bare ground, got %d copper cells", count)
		}
		return pattern
	}
	manualCell := tiles.CellCoord{X: -6, Y: 1}
	var firstDeposits [128]bool
	var first, previous ids.NodeID
	for i, name := range regions {
		areaNode := sc.Find(sc.Root(), name+" area")
		area, ok := scene.Get[tiles.StreamingArea2D](sc, areaNode)
		if !ok {
			t.Fatalf("missing region %s", name)
		}
		id, err := ids.ParseNodeID(area.TargetInstance)
		if err != nil {
			t.Fatal(err)
		}
		sc.SetPosition(td.hero, sc.WorldPosition(areaNode))
		root := waitFor(id, true)
		if got, want := hudElement(t, td.app, "Hud", "1001").Text, []string{"West cache", "North relay", "East cache", "East relay"}[i]; got != want {
			t.Fatalf("inside %s got district %q, want %q", name, got, want)
		}
		marker := sc.Find(root, name+" marking 0")
		if marker.IsZero() {
			t.Fatal("region has no visible marking")
		}
		if name == "east_cache" {
			carrier := sc.Find(root, "Copper walkway/Copper carrier")
			if carrier.IsZero() {
				t.Fatal("missing mesh patrol")
			}
			crossed := false
			for range 360 {
				td.step()
				pos := sc.Local(carrier).Position
				if mathx.Abs(pos.X) < 0.9 {
					if pos.Y > -1 {
						t.Fatalf("carrier crossed the gap at %v", pos)
					}
					crossed = true
				}
				if crossed && pos.X > 1.8 && mathx.Abs(pos.Y) < 0.2 {
					break
				}
			}
			pos := sc.Local(carrier).Position
			if !crossed || pos.X < 1.8 || mathx.Abs(pos.Y) > 0.2 {
				t.Fatalf("mesh patrol missed the far dock: %v", pos)
			}
		}
		if name == "north_relay" {
			drone := sc.Find(root, "Survey drone")
			if drone.IsZero() {
				t.Fatal("relay has no navigation agent")
			}
			for range 35 {
				td.step()
			}
			pos := sc.Local(drone).Position
			if pos.X <= -1.9 || pos.X > 0 || mathx.Abs(pos.Y) < 0.1 {
				t.Fatalf("drone failed to steer around the relay wall in local coordinates: %v", pos)
			}
		}
		if name == "east_relay" {
			drone := sc.Find(root, "Survey drone")
			if drone.IsZero() {
				t.Fatal("east relay drone is missing")
			}
			crossed := false
			for range 240 {
				td.step()
				pos := sc.Local(drone).Position
				if mathx.Abs(pos.X) < 0.15 && mathx.Abs(pos.Y+0.5) < 0.25 {
					crossed = true
				}
				if pos.X > 1 {
					break
				}
			}
			if !crossed || sc.Local(drone).Position.X <= 1 {
				t.Fatalf("drone did not traverse the painted walkable crossing: %v", sc.Local(drone).Position)
			}
		}
		if i == 0 {
			td.step()
			firstDeposits = depositPattern(root)
			deposits, _ := scene.Get[tiles.Tilemap2D](sc, sc.Find(root, "Copper deposits"))
			deposits.IntGridMap()[manualCell] = 17
			deposits.LockedMap()[manualCell] = true
			first = id
			sc.SetEnabled(marker, false)
		}
		if i > 0 {
			waitFor(previous, false)
		}
		previous = id
	}
	sc.SetPosition(td.hero, sc.WorldPosition(sc.Find(sc.Root(), regions[0]+" area")))
	root := waitFor(first, true)
	td.step()
	if depositPattern(root) != firstDeposits {
		t.Fatal("west cache deposits changed across unload/reload")
	}
	restored, _ := scene.Get[tiles.Tilemap2D](sc, sc.Find(root, "Copper deposits"))
	if restored.IntGridMap()[manualCell] != 17 || !restored.LockedMap()[manualCell] {
		t.Fatal("west cache lost its logical terrain edit or manual tile lock")
	}
	marker := sc.Find(root, regions[0]+" marking 0")
	if marker.IsZero() || sc.Enabled(marker) {
		t.Fatal("visited region lost the edited marking")
	}
	waitFor(previous, false)
}

func TestTopdownVisitedRegionsThroughGameSlot(t *testing.T) {
	root := copyExample(t, "topdown")
	const prefabID = "276255fa8b8123f3d171c9978484afd0"
	for _, ext := range []string{".aeprefab", ".aeprefab.meta"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "examples", "physics-sandbox", "prefabs", "crate"+ext))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "assets", "crate"+ext), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	regionPath := filepath.Join(root, "scenes", "west_cache.aescene")
	source, err := os.ReadFile(regionPath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := aetext.Parse(source, regionPath)
	if err != nil {
		t.Fatal(err)
	}
	marker := doc.Block("node", "70d0000000000000000000000000e101")
	if marker == nil {
		t.Fatal("west cache fixture has no ledger marker")
	}
	extras, err := aetext.Parse([]byte(`node {
		component "gameplay.Health" { max=15 }
		component "engine.Script" { script "topdown.cachefield.VisitLedger" enabled=true {} }
	}`), "ledger")
	if err != nil {
		t.Fatal(err)
	}
	marker.Blocks = append(marker.Blocks, extras.Blocks...)
	if err = os.WriteFile(regionPath, aetext.Write(doc), 0644); err != nil {
		t.Fatal(err)
	}
	const ledger = `package cachefield
import "aego/save"

script VisitLedger {
	var ready bool
	func Ready() { ready = true }
	func OnSave() { save.PutInt("count", 7) }
	func OnLoad() {
		if ready {
			node.SetRotation(float(save.GetInt("count", 0)) / 10)
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(root, "scripts", "cachefield", "ledger.aes"), []byte(ledger), 0644); err != nil {
		t.Fatal(err)
	}
	td := openTopdownProject(t, root)
	store := save.NewStore(t.TempDir())
	td.app.Engine.SetService(persistence.StoreID, store)
	visit := func(name string) scene.NodeHandle {
		t.Helper()
		sc := td.app.Scene
		area := sc.Find(sc.Root(), name+" area")
		target, ok := scene.Get[tiles.StreamingArea2D](sc, area)
		if !ok {
			t.Fatalf("missing area %s", name)
		}
		id, err := ids.ParseNodeID(target.TargetInstance)
		if err != nil {
			t.Fatal(err)
		}
		sc.SetPosition(sc.Find(sc.Root(), "Hero"), sc.WorldPosition(area))
		for range 240 {
			td.step()
			if h := sc.Handle(id); !h.IsZero() {
				return h
			}
		}
		t.Fatalf("region %s did not activate", name)
		return scene.NodeHandle{}
	}
	sc := td.app.Scene
	west := visit("west_cache")
	westID := sc.ID(west)
	sp := spawn.Of(td.app.Engine.MainWorld())
	if sp == nil {
		t.Fatal("spawn service unavailable")
	}
	prefab, _ := ids.ParseAssetID(prefabID)
	spawnParent := sc.Find(west, "Copper deposits")
	crate, err := sp.Spawn(prefab, spawnParent, mathx.V2(2, 3), 0.5)
	if err != nil {
		t.Fatal(err)
	}
	sc.SetEnabled(crate, false)
	pid, _ := sp.PersistentID(crate)
	child, err := sp.Spawn(prefab, crate, mathx.V2(-1, 2), 0)
	if err != nil {
		t.Fatal(err)
	}
	childPID, _ := sp.PersistentID(child)
	hp, ok := scene.Get[gameplay.Health](sc, sc.Find(west, "west_cache marking 1"))
	if !ok {
		t.Fatal("missing test health")
	}
	hp.Current = 6
	var mined tiles.CellCoord
	verifyVisit := func(west scene.NodeHandle) {
		t.Helper()
		hp, ok := scene.Get[gameplay.Health](sc, sc.Find(west, "west_cache marking 1"))
		if !ok || hp.Current != 6 {
			t.Fatalf("region lost authored health: %+v", hp)
		}
		td.step() // Deliver Ready and OnLoad on the restored level.
		if rot := sc.Local(sc.Find(west, "west_cache marking 1")).Rotation; rot != 0.7 {
			t.Fatalf("restored script did not read its OnSave data after Ready: rotation=%g", rot)
		}
		layer, _ := scene.Get[tiles.Tilemap2D](sc, sc.Find(west, "Copper deposits"))
		if !layer.LayerState().GetCell(mined).IsEmpty() {
			t.Fatalf("harvested copper at %v returned after streaming", mined)
		}
		sp := spawn.Of(td.app.Engine.MainWorld())
		h, ok := sp.ByPersistentID(pid)
		if !ok || sc.Parent(h) != sc.Find(west, "Copper deposits") || sc.Enabled(h) || sc.Local(h).Position != mathx.V2(2, 3) {
			t.Fatalf("saved region crate lost its parent, transform or enabled state: %v", h)
		}
		child, ok := sp.ByPersistentID(childPID)
		if !ok || sc.Parent(child) != h || sc.Local(child).Position != mathx.V2(-1, 2) {
			t.Fatal("nested spawned crate lost its persistent parent or local placement")
		}
	}

	sc.SetEnabled(sc.Find(west, "west_cache marking 0"), false)
	cell := tiles.CellCoord{X: -6, Y: 1}
	deposits, ok := scene.Get[tiles.Tilemap2D](sc, sc.Find(west, "Copper deposits"))
	if !ok {
		t.Fatal("west cache has no deposits")
	}
	td.step()
	removed := false
	for i := range 128 {
		mined = tiles.CellCoord{X: int32(i%16) - 8, Y: int32(i/16) - 4}
		if deposits.LayerState().SetCell(mined, tiles.CellValue{}) {
			removed = true
			break
		}
	}
	if !removed {
		t.Fatal("no copper to harvest")
	}
	if err := deposits.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	deposits.IntGridMap()[cell] = 17
	deposits.LockedMap()[cell] = true
	east := visit("east_cache")
	eastMark := sc.Find(east, "east_cache marking 0")
	if eastMark.IsZero() {
		t.Fatal("east cache has no marking")
	}
	sc.Destroy(eastMark)
	for range 240 {
		td.step()
		if sc.Handle(westID).IsZero() {
			break
		}
	}
	if !sc.Handle(westID).IsZero() {
		t.Fatal("west cache remained active at save")
	}
	heroID := sc.ID(td.hero)
	savedPos := sc.WorldPosition(td.hero)
	const slot = "quick"
	if err := td.in.Inject(0, "QuickSave", 1); err != nil {
		t.Fatal(err)
	}
	// The save worker commits on disk time, independently of the headless simulation.
	td.step()
	deadline := time.Now().Add(10 * time.Second)
	for !store.Exists(slot) {
		if time.Now().After(deadline) {
			t.Fatal("quick save did not reach the slot store within 10s")
		}
		time.Sleep(time.Millisecond)
	}
	broken, err := store.Load(slot)
	if err != nil {
		t.Fatal(err)
	}
	section, ok := broken.Section("tiles.levels")
	if !ok {
		t.Fatal("missing saved visits")
	}
	section.Version++
	if err := store.Write("future", save.Encode(broken), nil); err != nil {
		t.Fatal(err)
	}
	service := savegame.Of(td.app.Engine.MainWorld())
	if err := service.Load("future"); err != nil {
		t.Fatal(err)
	}
	service.Flush()
	td.step()
	if td.app.Scene != sc || !sc.IsAlive(td.hero) {
		t.Fatal("loading an unsupported region version discarded the playable scene")
	}
	west = visit("west_cache")
	verifyVisit(west)
	sc.SetEnabled(sc.Find(west, "west_cache marking 0"), true)
	if err := td.in.Inject(0, "QuickLoad", 1); err != nil {
		t.Fatal(err)
	}
	for range 240 {
		td.step()
		if td.app.Scene != sc {
			break
		}
	}
	if td.app.Scene == sc {
		t.Fatal("slot did not reload the scene")
	}
	sc = td.app.Scene
	td.hero = sc.Handle(heroID)
	if td.hero.IsZero() || sc.WorldPosition(td.hero).Sub(savedPos).Len() > .1 {
		t.Fatalf("hero failed to return to saved position %v", savedPos)
	}
	east = visit("east_cache")
	if !sc.Find(east, "east_cache marking 0").IsZero() {
		t.Fatal("destroyed east marking returned after loading slot")
	}
	west = visit("west_cache")
	verifyVisit(west)
	mark := sc.Find(west, "west_cache marking 0")
	if mark.IsZero() || sc.Enabled(mark) {
		t.Fatal("disabled west marking lost across slot load")
	}
	deposits, ok = scene.Get[tiles.Tilemap2D](sc, sc.Find(west, "Copper deposits"))
	if !ok || deposits.IntGridMap()[cell] != 17 || !deposits.LockedMap()[cell] {
		t.Fatal("unloaded region lost terrain or lock across slot load")
	}
}

func TestTopdownStreamingStateAtMatchingTicks(t *testing.T) {
	digest := func(step func(*topdown), td *topdown) [][32]byte {
		t.Helper()
		var samples [][32]byte
		w := td.app.Engine.MainWorld()
		for _, tick := range []uint64{30, 60, 120} {
			for frames := 0; w.Time.Tick() < tick; frames++ {
				if frames > 8192 {
					t.Fatalf("timed out at tick %d before %d", w.Time.Tick(), tick)
				}
				td.app.Engine.Step(td.app.Driver())
				step(td)
			}
			h := rewind.NewHasher()
			w.Time.SimulationHash(h)
			td.app.Scene.Hash(h)
			tiles.LevelsOf(w).Hash(h)
			h.U64(w.Random.State())
			samples = append(samples, h.Sum())
		}
		return samples
	}
	a := digest(func(*topdown) { runtime.Gosched() }, openTopdown(t))
	b := digest(func(td *topdown) {
		if td.app.Engine.MainWorld().Time.Barrier() {
			time.Sleep(time.Millisecond)
		}
	}, openTopdown(t))
	if !slices.Equal(a, b) {
		t.Fatal("region, scene, RNG or fixed clock diverged at matching simulation ticks")
	}
}
