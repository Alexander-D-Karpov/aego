package tiles

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/memfs"
)

// Tiled JSON import preserves unequal frame durations, multiple tilesets, and GID flip flags.
func TestTiledImportMultiTilesetAndAnimations(t *testing.T) {
	tmj := `{
	  "orientation": "orthogonal",
	  "width": 2,
	  "height": 1,
	  "tilewidth": 16,
	  "tileheight": 16,
	  "infinite": false,
	  "tilesets": [
	    {
	      "firstgid": 1,
	      "name": "ground",
	      "tilewidth": 16,
	      "tileheight": 16,
	      "tilecount": 4,
	      "columns": 2,
	      "image": "ground.png",
	      "tiles": [
	        {
	          "id": 0,
	          "animation": [
	            {"tileid": 0, "duration": 90},
	            {"tileid": 1, "duration": 210}
	          ]
	        }
	      ]
	    },
	    {
	      "firstgid": 10,
	      "name": "props",
	      "tilewidth": 16,
	      "tileheight": 16,
	      "tilecount": 2,
	      "columns": 2,
	      "image": "props.png"
	    }
	  ],
	  "layers": [
	    {
	      "id": 1,
	      "name": "Main",
	      "type": "tilelayer",
	      "width": 2,
	      "height": 1,
	      "data": [1, 2147483658]
	    }
	  ]
	}`
	// 2147483658 combines FlipH with the first tile of the second tileset.
	imp, err := ImportTiledJSON([]byte(tmj), func(string) ids.AssetID { return ids.NewAssetID() })
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Tilesets) != 2 || len(imp.Layers) != 1 {
		t.Fatalf("tilesets=%d layers=%d", len(imp.Tilesets), len(imp.Layers))
	}
	l := imp.Layers[0]
	c0 := l.GetCell(CellCoord{X: 0, Y: 0})
	c1 := l.GetCell(CellCoord{X: 1, Y: 0})
	if c0.IsEmpty() || c1.IsEmpty() || c0.Ref.Tileset == c1.Ref.Tileset {
		t.Fatalf("expected two different tilesets on one layer: c0=%+v c1=%+v", c0, c1)
	}
	if c1.Transform != TransformFlipH {
		t.Fatalf("expected FlipH on second cell, got %v", c1.Transform)
	}
	ts0 := imp.Tilesets[c0.Ref.Tileset]
	td := ts0.Tile(c0.Ref.Tile)
	if len(td.AnimFrames) != 2 || td.AnimFrames[0].DurationMS != 90 || td.AnimFrames[1].DurationMS != 210 {
		t.Fatalf("animation durations lost: %+v", td.AnimFrames)
	}

	// Unsupported hexagonal maps must be rejected before import.
	if _, err := ImportTiledJSON([]byte(`{"orientation":"hexagonal","tilewidth":16,"tileheight":16}`), nil); err == nil {
		t.Fatal("hexagonal map should fail preflight")
	}
}

// LDtk import handles external levels, IntGrid, baked auto-layers and entity references.
func TestLDtkImportExternalAndRefs(t *testing.T) {
	proj := `{
	  "defs": {
	    "tilesets": [{"uid": 1, "identifier": "Tiles", "relPath": "t.png", "pxWid": 32, "pxHei": 32, "tileGridSize": 16}]
	  },
	  "levels": [
	    {"iid": "lvl-1", "identifier": "Level_0", "worldX": 100, "worldY": 200, "externalRelPath": "Level_0.ldtkl"}
	  ]
	}`
	ext := `{
	  "iid": "lvl-1",
	  "identifier": "Level_0",
	  "layerInstances": [
	    {
	      "iid": "layer-1",
	      "identifier": "Walls",
	      "__type": "IntGrid",
	      "__cWid": 2,
	      "__cHei": 1,
	      "__gridSize": 16,
	      "__opacity": 1,
	      "__tilesetDefUid": 1,
	      "intGridCsv": [1, 0],
	      "autoLayerTiles": [{"px": [0, 0], "src": [0, 0], "f": 1, "t": 0}],
	      "entityInstances": [
	        {
	          "iid": "ent-1",
	          "__identifier": "Switch",
	          "px": [16, 16],
	          "__pivot": [0.5, 0.5],
	          "width": 16,
	          "height": 16,
	          "fieldInstances": [
	            {"__identifier": "targetDoor", "__type": "EntityRef", "__value": {"entityIid": "ent-door-9"}}
	          ]
	        }
	      ]
	    }
	  ]
	}`
	res, err := ImportLDtk([]byte(proj), func(rel string) ([]byte, error) {
		return []byte(ext), nil
	}, func(string) ids.AssetID { return ids.NewAssetID() })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Levels) != 1 {
		t.Fatalf("expected 1 level, got %d", len(res.Levels))
	}
	lvl := res.Levels[0]
	if lvl.IntGrids["Walls"][CellCoord{X: 0, Y: 0}] != 1 {
		t.Fatal("IntGrid value not imported")
	}
	if len(lvl.Layers) != 1 || len(lvl.Diags) == 0 {
		t.Fatal("expected baked auto-layer and loss diagnostic")
	}
	if lvl.Diags[0].Code != CodeLDtkBakedRules || !lvl.Diags[0].Warning {
		t.Fatalf("unexpected auto-layer diagnostic: %+v", lvl.Diags[0])
	}
	if len(lvl.Entities) != 1 || lvl.Entities[0].Refs["targetDoor"] != "ent-door-9" {
		t.Fatalf("entity reference not preserved: %+v", lvl.Entities)
	}
}

// Reimport detects source versus local edit conflicts before applying.
func TestReimportDetectsConflictsAndPreservesLocalEdits(t *testing.T) {
	ts := ids.NewAssetID()
	v1 := CellValue{Ref: TileRef{Tileset: ts, Tile: 1}}
	v2 := CellValue{Ref: TileRef{Tileset: ts, Tile: 2}}
	vLocal := CellValue{Ref: TileRef{Tileset: ts, Tile: 99}}

	prev := NewTilemapLayer("L", DefaultGridSpec())
	prev.SetCell(CellCoord{X: 0, Y: 0}, v1)
	prev.SetCell(CellCoord{X: 1, Y: 0}, v1)

	next := NewTilemapLayer("L", DefaultGridSpec())
	next.SetCell(CellCoord{X: 0, Y: 0}, v2) // Changed in external source.
	next.SetCell(CellCoord{X: 1, Y: 0}, v1) // Unchanged in external source.

	local := NewTilemapLayer("L", DefaultGridSpec())
	local.SetCell(CellCoord{X: 0, Y: 0}, vLocal) // Also edited locally: conflict.
	local.SetCell(CellCoord{X: 1, Y: 0}, vLocal) // Source unchanged: keep local.

	diff := ComputeReimportDiff(prev, next, local)
	if !diff.HasConflicts() || len(diff.Conflicts) != 1 || diff.Conflicts[0].Cell != (CellCoord{X: 0, Y: 0}) {
		t.Fatalf("expected 1 conflict at (0,0), got %+v", diff.Conflicts)
	}
	if len(diff.UpdatedCells) != 0 {
		t.Fatalf("local edit at (1,0) should be preserved without overwrite: %+v", diff.UpdatedCells)
	}
}

// Scene instances isolate IDs, retain unloaded changes and reject stale callbacks.
func TestSceneInstanceIsolationUnloadReloadAndGenerationGuard(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	registry := module.New(types, nil)
	if err := registry.Add(New()); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Build(); err != nil {
		t.Fatal(err)
	}
	subScene := scene.New(types, nil, scene.Options{})
	enemyID := ids.NewNodeID()
	coinID := ids.NewNodeID()
	owner := subScene.CreateWithID(subScene.Root(), "Enemy", enemyID)
	authoredCell := CellCoord{X: -33, Y: 2}
	tilemap := scene.Add[Tilemap2D](subScene, owner)
	*tilemap = DefaultTilemap2D()
	tilemap.IntGridData = EncodeIntGrid(map[CellCoord]int32{authoredCell: 1})
	tilemap.LockedData = EncodeLockedCells(map[CellCoord]bool{authoredCell: true})
	subScene.CreateWithID(subScene.Root(), "Coin", coinID)
	subScene.Flush()
	subBytes := sceneio.Save(subScene)

	w := engine.NewWorld("test")
	mainScene := scene.New(types, nil, scene.Options{})
	mgr := NewLevelManager(w, mainScene)

	// Mount two instances of the same scene without colliding node IDs.
	instA := ids.NewNodeID()
	instB := ids.NewNodeID()
	sceneAssetID := ids.NewAssetID()

	rootA, err := mgr.ActivateLevelInstance(instA, sceneAssetID, subBytes, mainScene.Root(), scene.IdentityTransform())
	if err != nil {
		t.Fatal(err)
	}
	rootB, err := mgr.ActivateLevelInstance(instB, sceneAssetID, subBytes, mainScene.Root(), scene.IdentityTransform())
	if err != nil {
		t.Fatal(err)
	}
	if rootA == rootB {
		t.Fatal("two scene instances returned the same root handle")
	}
	enemyInA := mainScene.Handle(DeriveInstanceNodeID(instA, enemyID))
	enemyInB := mainScene.Handle(DeriveInstanceNodeID(instB, enemyID))
	if enemyInA.IsZero() || enemyInB.IsZero() || enemyInA == enemyInB {
		t.Fatal("derived node handles collided or failed to resolve")
	}

	// B changes its terrain and clears the authored lock. A retains the source.
	inB, _ := scene.Get[Tilemap2D](mainScene, enemyInB)
	config := noise.Default()
	config.Seed = -9007199254740993
	recipe, err := (ElevationRecipe{Version: 1, Config: config, Grid: noise.Grid{X: -33, Y: 2, Width: 1, Height: 1, Center: true}}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	profile := ids.NewAssetID()
	noiseOwned := EncodeIntGrid(map[CellCoord]int32{authoredCell: 6})
	inB.NoiseRecipe, inB.NoiseProfile.ID, inB.NoiseBakeData = recipe, profile, noiseOwned
	inB.IntGridMap()[authoredCell] = 7
	delete(inB.LockedMap(), authoredCell)
	// An external edit during a pending local change must leave B active.
	inB.IntGridData = ""
	if mgr.UnloadLevelInstance(instB) || !mainScene.IsAlive(rootB) {
		t.Fatal("unload discarded conflicting terrain edits")
	}
	inB.IntGridData = tilemap.IntGridData
	// Modify Enemy and destroy Coin in instance B before unloading it.
	coinInB := mainScene.Handle(DeriveInstanceNodeID(instB, coinID))
	mainScene.Destroy(coinInB)
	tr := mainScene.Local(enemyInB)
	tr.Position = mathx.V2(42, 77)
	mainScene.SetLocal(enemyInB, tr)
	mainScene.Flush()

	if !mgr.UnloadLevelInstance(instB) {
		t.Fatal("UnloadLevelInstance failed")
	}
	// The visited diff must record only Coin as destroyed, not Enemy.
	diff, ok := mgr.VisitedDiff(instB)
	if !ok || len(diff.DestroyedNodes) != 1 || diff.DestroyedNodes[0] != coinID {
		t.Fatalf("unexpected destroyed nodes after unload: %+v", diff.DestroyedNodes)
	}

	// Restore from serialized section bytes, including enabled flags and transforms.
	diff.NodeEnabled[enemyID] = false
	w.SetService(LevelServiceID, mgr)
	section := levelSaveSection{}
	doc := &aetext.Node{Head: "section"}
	if err := section.Save(w, save.NewWriter(doc, nil)); err != nil {
		t.Fatal(err)
	}
	raw := aetext.Write(doc)
	restored, err := aetext.Parse(raw, "visited.save")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the compatible v1 chunk-only layout for A.
	for _, block := range restored.Blocks {
		if block.Label == instA.String() {
			for _, child := range block.Blocks {
				if child.Head == "tiles" {
					child.Blocks = nil
					child.Fields = slices.DeleteFunc(child.Fields, func(f aetext.Field) bool {
						return f.Name == "intGridData" || f.Name == "lockedData"
					})
				}
			}
		}
	}
	clear(mgr.visited)
	laterVisit := ids.NewNodeID()
	mgr.visited[laterVisit] = NewVisitedLevelDiff(laterVisit, sceneAssetID)
	for _, stripBoth := range []bool{false, true} {
		badSave := restored.Clone()
		for _, block := range badSave.Blocks {
			if block.Label != instB.String() {
				continue
			}
			for _, child := range block.Blocks {
				if child.Head == "tiles" {
					child.Fields = slices.DeleteFunc(child.Fields, func(f aetext.Field) bool { return f.Name == "lockedData" || stripBoth && f.Name == "intGridData" })
				}
			}
		}
		if err := section.Load(w, save.NewReader(badSave, nil)); err == nil || len(mgr.visited) != 1 || mgr.visited[laterVisit] == nil {
			t.Fatalf("incomplete terrain partially restored a save (both fields removed: %t)", stripBoth)
		}
	}
	if err := section.Load(w, save.NewReader(restored, nil)); err != nil {
		t.Fatal(err)
	}

	if mgr.visited[laterVisit] != nil {
		t.Fatal("loading an older slot retained a subsequent visit")
	}

	// Reload B and verify the destroyed Coin and edited position persist.
	if _, err := mgr.ActivateLevelInstance(instB, sceneAssetID, subBytes, mainScene.Root(), scene.IdentityTransform()); err != nil {
		t.Fatal(err)
	}
	if h := mainScene.Handle(DeriveInstanceNodeID(instB, coinID)); !h.IsZero() && mainScene.IsAlive(h) {
		t.Fatal("destroyed Coin reappeared after reload")
	}
	reloadedEnemy := mainScene.Handle(DeriveInstanceNodeID(instB, enemyID))
	restoredMap, _ := scene.Get[Tilemap2D](mainScene, reloadedEnemy)
	if restoredMap.NoiseRecipe != recipe || restoredMap.NoiseProfile.ID != profile || restoredMap.NoiseBakeData != noiseOwned {
		t.Fatal("reloading the saved level lost its elevation settings, seed or ownership")
	}
	if restoredMap.IntGridMap()[authoredCell] != 7 || restoredMap.LockedMap()[authoredCell] {
		t.Fatal("reloaded B lost its changed terrain or restored a cleared lock")
	}
	originalMap, _ := scene.Get[Tilemap2D](mainScene, enemyInA)
	if originalMap.IntGridMap()[authoredCell] != 1 || !originalMap.LockedMap()[authoredCell] {
		t.Fatal("chunk-only save replaced the authored terrain in A")
	}
	if mainScene.Enabled(reloadedEnemy) {
		t.Fatal("saved disabled node was enabled on reload")
	}
	if got := mainScene.Local(reloadedEnemy).Position; got != mathx.V2(42, 77) {
		t.Fatalf("reloaded Enemy position = %v, want (42,77)", got)
	}

	// Scene and world services participate in the same editor keyframe.
	sceneKey, levelsKey := mainScene.Capture(nil), mgr.Capture(nil)
	hash := rewind.NewHasher()
	mgr.Hash(hash)
	before := hash.Sum()
	if !mgr.UnloadLevelInstance(instB) {
		t.Fatal("could not unload before seek")
	}
	mainScene.Restore(sceneKey)
	mgr.Restore(levelsKey)
	hash.Reset()
	mgr.Hash(hash)
	if hash.Sum() != before || !mainScene.IsAlive(mgr.active[instB].RootHandle) {
		t.Fatal("seek lost the active instance or its state")
	}
	if !mgr.UnloadLevelInstance(instB) {
		t.Fatal("restored instance cannot unload")
	}
	if !mainScene.Handle(DeriveInstanceNodeID(instB, enemyID)).IsZero() {
		t.Fatal("unload after seek left nodes in the world")
	}

	// A callback from an earlier generation must be rejected.
	instC := ids.NewNodeID()
	gen := mgr.RequestAsyncLoad(instC, sceneAssetID, mainScene.Root(), scene.IdentityTransform(), 10)
	mgr.BumpGeneration()
	if mgr.DeliverPreparedBytes(instC, gen, subBytes, nil) {
		t.Fatal("stale async callback was accepted after BumpGeneration")
	}
}

// Unmounting a level token preserves shared mounts and active leases.
func TestVFSMountTokenAndLeaseLifetime(t *testing.T) {
	coreFS := memfs.New(map[string][]byte{"core.txt": []byte("core")})
	lvlFS := memfs.New(map[string][]byte{"level1.txt": []byte("level1")})

	v, err := vfs.New(vfs.Mount{Scheme: "res", Source: coreFS, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	lvlTok, err := v.MountWithToken(vfs.Mount{Scheme: "res", Source: lvlFS, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}

	lease, ok := v.AcquireLease(lvlTok)
	if !ok {
		t.Fatal("failed to acquire lease")
	}

	// Unmount the level token while the core stays mounted.
	if !v.UnmountToken(lvlTok) {
		t.Fatal("UnmountToken failed")
	}
	if v.Exists("res://level1.txt") {
		t.Fatal("unmounted level file is still visible in VFS")
	}
	if !v.Exists("res://core.txt") {
		t.Fatal("unmounting level bundle broke core mount on the same scheme")
	}
	lease.Release()
}

func TestStreamingBarrierAcceptsOneWorkerCompletionAndAllowsRetry(t *testing.T) {
	w := engine.NewWorld("region")
	m := NewLevelManager(w, nil)
	w.SetService(LevelServiceID, m)
	id := ids.NewNodeID()
	asset := ids.NewAssetID()
	request := func() uint64 { return m.RequestAsyncLoad(id, asset, scene.NodeHandle{}, scene.IdentityTransform(), 0) }
	gen := request()
	if err := m.StepFixed(); err != nil || !w.Time.Barrier() {
		t.Fatalf("pending job at deadline: %v", err)
	}
	want := errors.New("read failed")
	var workers sync.WaitGroup
	accepted := make(chan bool, 8)
	for range cap(accepted) {
		workers.Go(func() { accepted <- m.DeliverPreparedBytes(id, gen, nil, want) })
	}
	workers.Wait()
	close(accepted)
	count := 0
	for ok := range accepted {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("accepted %d completions for one generation", count)
	}
	streamingBarrierSystem{}.Run(&engine.Context{World: w})
	if w.Time.Barrier() {
		t.Fatal("failed worker left simulation stalled")
	}
	if err := m.StepFixed(); !errors.Is(err, want) {
		t.Fatalf("missing preparation error: %v", err)
	}
	retry := request()
	if retry == gen || m.DeliverPreparedBytes(id, gen, nil, nil) {
		t.Fatal("retry accepted stale data")
	}
	m.CancelLoad(id)
}

func TestInvalidLevelIdentityPreservesVisits(t *testing.T) {
	w := engine.NewWorld("previous slot")
	m := NewLevelManager(w, nil)
	w.SetService(LevelServiceID, m)
	id, asset := ids.NewNodeID(), ids.NewAssetID()
	previous := NewVisitedLevelDiff(id, asset)
	m.visited[id] = previous
	makeLevel := func() *aetext.Node {
		return &aetext.Node{Head: "level", Label: id.String(), Fields: []aetext.Field{{Name: "scene", Value: aetext.AssetRef(asset.String())}}}
	}
	badInstance, badScene, badDestroyed := makeLevel(), makeLevel(), makeLevel()
	badInstance.Label = "broken instance"
	badScene.Fields[0].Value = aetext.AssetRef("broken scene")
	badDestroyed.Fields = append(badDestroyed.Fields, aetext.Field{Name: "destroyed", Value: aetext.List(aetext.String("broken node"))})
	badObjects := makeLevel()
	badObjects.Blocks = append(badObjects.Blocks, &aetext.Node{Head: "objects", Blocks: []*aetext.Node{{Head: "authored", Label: id.String()}, {Head: "authored", Label: id.String()}}})
	other := makeLevel()
	other.Label = ids.NewNodeID().String()
	for _, blocks := range [][]*aetext.Node{
		{other, badObjects}, {other, badInstance}, {other, badScene}, {other, badDestroyed}, {makeLevel(), makeLevel()},
	} {
		doc := &aetext.Node{Head: "section", Blocks: blocks}
		if err := (levelSaveSection{}).Load(w, save.NewReader(doc, nil)); err == nil || len(m.visited) != 1 || m.visited[id] != previous {
			t.Fatal("damaged level identity replaced the previous visit")
		}
	}
}

func TestReplacedStreamingRequestRejectsPreviousCompletion(t *testing.T) {
	w := engine.NewWorld("replaced region")
	m := NewLevelManager(w, nil)
	id, asset := ids.NewNodeID(), ids.NewAssetID()
	pose := scene.IdentityTransform()
	request := func(tick uint64) uint64 { return m.RequestAsyncLoad(id, asset, scene.NodeHandle{}, pose, tick) }
	first := request(0)
	if request(0) != first {
		t.Fatal("identical requests should share preparation")
	}
	if err := m.StepFixed(); err != nil || !w.Time.Barrier() {
		t.Fatalf("missing barrier for pending request: %v", err)
	}
	later := request(20)
	if later == first || w.Time.Barrier() {
		t.Fatal("rescheduling must release the old deadline")
	}
	asset = ids.NewAssetID()
	newAsset := request(20)
	pose.Position.X = 7
	newPose := request(20)
	for _, gen := range []uint64{first, later, newAsset} {
		if m.DeliverPreparedBytes(id, gen, nil, errors.New("obsolete read")) {
			t.Fatalf("accepted replaced worker %d", gen)
		}
	}
	if !m.DeliverPreparedBytes(id, newPose, nil, errors.New("current read")) {
		t.Fatal("rejected current worker")
	}
}

func TestDisabledStreamingOwnerRetainsNestedVisitAndCancelsPendingChild(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	registry := module.New(types, nil)
	if err := registry.Add(New()); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Build(); err != nil {
		t.Fatal(err)
	}
	source := scene.New(types, nil, scene.Options{})
	markerID := ids.NewNodeID()
	source.CreateWithID(source.Root(), "Marker", markerID)
	source.Flush()
	raw := sceneio.Save(source)
	sc := scene.New(types, nil, scene.Options{})
	mgr := NewLevelManager(engine.NewWorld("stream"), sc)
	ownerID, parentID, childID := ids.NewNodeID(), ids.NewNodeID(), ids.NewNodeID()
	owner := sc.CreateWithID(sc.Root(), "Region", ownerID)
	scene.Add[StreamingArea2D](sc, owner)
	parentAsset, childAsset := ids.NewAssetID(), ids.NewAssetID()
	activate := func(id ids.NodeID, asset ids.AssetID, parent scene.NodeHandle) scene.NodeHandle {
		t.Helper()
		root, err := mgr.ActivateLevelInstance(id, asset, raw, parent, scene.IdentityTransform())
		if err != nil {
			t.Fatal(err)
		}
		return root
	}
	parent := activate(parentID, parentAsset, owner)
	child := activate(childID, childAsset, parent)
	marker := sc.Find(child, "Marker")
	sc.SetPosition(marker, mathx.V2(4, 9))
	requestID := ids.NewNodeID()
	generation := mgr.RequestAsyncLoad(requestID, childAsset, marker, scene.IdentityTransform(), 1)
	mgr.regions = map[ids.NodeID]*streamRegion{ownerID: {instance: parentID, asset: parentAsset}}
	mgr.placements = map[ids.NodeID]*streamRegion{sc.ID(parent): {instance: childID, asset: childAsset}}
	sc.SetEnabled(owner, false)
	sc.Flush()
	mgr.stepStreamingAreas(&engine.Context{})
	if len(mgr.active) != 0 || len(mgr.regions) != 0 || len(mgr.placements) != 0 || sc.IsAlive(child) {
		t.Fatal("disabling the owner left a nested region active")
	}
	if mgr.DeliverPreparedBytes(requestID, generation, raw, nil) {
		t.Fatal("a pending child completed under an unloaded parent")
	}
	sc.SetEnabled(owner, true)
	parent = activate(parentID, parentAsset, owner)
	child = activate(childID, childAsset, parent)
	if h := sc.Find(child, "Marker"); h.IsZero() || sc.Local(h).Position != mathx.V2(4, 9) {
		t.Fatal("nested region lost its edited marker on reactivation")
	}
}

func TestPortalArrivalInTransformedParentAndRewind(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	registry := module.New(types, nil)
	if err = registry.Add(New()); err != nil {
		t.Fatal(err)
	}
	if _, err = registry.Build(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	parent := sc.Create(sc.Root(), "Lift")
	sc.SetPosition(parent, mathx.V2(5, 6))
	sc.SetScale(parent, mathx.V2(2, 3))
	player := sc.Create(parent, "Player")
	spawn := sc.Create(sc.Root(), "Lower landing")
	sc.SetPosition(spawn, mathx.V2(9, -3))
	scene.Add[SpawnPoint2D](sc, spawn).SpawnID = "landing"
	sc.Flush()
	m := NewLevelManager(engine.NewWorld("lift"), sc)
	m.arrivalSpawn = "landing"
	key := m.Capture(nil)
	for range 2 {
		m.stepPortals(&engine.Context{World: m.world}, sc)
		if got := sc.WorldPosition(player); got != sc.WorldPosition(spawn) || m.portalCooldown != 29 {
			t.Fatalf("arrived at %v, cooldown %d", got, m.portalCooldown)
		}
		sc.SetPosition(player, mathx.V2(-2, 0))
		m.Restore(key)
	}
}

func BenchmarkNoiseRegion(b *testing.B) {
	types, err := base.NewTypes()
	if err != nil {
		b.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		b.Fatal(err)
	}
	config := DefaultNoiseFieldRecipe(73)
	config.WorldSeed = -9007199254740993
	recipe := GeneratorRecipe{Algorithm: GenBiomeNoise, Bounds: CellRect{MaxX: ChunkSize - 1, MaxY: ChunkSize - 1}, Noise: config}
	source := scene.New(types, nil, scene.Options{})
	tile := scene.Add[Tilemap2D](source, source.Create(source.Root(), "Biome"))
	*tile = DefaultTilemap2D()
	b.Run("generate", func(b *testing.B) {
		ctx := b.Context()
		b.ReportAllocs()
		for b.Loop() {
			cells, err := GenerateChunkIntGrid(ctx, recipe, ChunkCoord{}, nil)
			if err != nil || len(cells) != ChunkSize*ChunkSize {
				b.Fatalf("generated %d cells: %v", len(cells), err)
			}
		}
	})
	cells, err := GenerateChunkIntGrid(b.Context(), recipe, ChunkCoord{}, nil)
	if err != nil {
		b.Fatal(err)
	}
	tile.IntGridData = EncodeIntGrid(cells)
	source.Flush()
	raw := sceneio.Save(source)
	prepared, err := sceneio.PrepareScene(raw, "biome.aescene")
	if err != nil {
		b.Fatal(err)
	}
	b.Run("prepare-scene", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := sceneio.PrepareScene(raw, "biome.aescene"); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("activate", func(b *testing.B) {
		dest := scene.New(types, nil, scene.Options{})
		mgr := NewLevelManager(engine.NewWorld("benchmark"), dest)
		instance, asset := ids.NewNodeID(), ids.NewAssetID()
		b.ReportAllocs()
		for b.Loop() {
			if _, err := mgr.activatePrepared(instance, asset, prepared, dest.Root(), scene.IdentityTransform()); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
			if !mgr.UnloadLevelInstance(instance) {
				b.Fatal("benchmark instance failed to unload")
			}
			delete(mgr.visited, instance)
			b.StartTimer()
		}
	})
}

func TestTiledTMXChunkAndSparseAnimation(t *testing.T) {
	src := `<map orientation="orthogonal" infinite="1" tilewidth="16" tileheight="16">
	<tileset firstgid="1" tilecount="2" columns="0" tilewidth="16" tileheight="16">
		<tile id="2"><image source="rock.png"/><animation><frame tileid="7" duration="45"/><frame tileid="2" duration="180"/></animation></tile>
		<tile id="7"><image source="ore.png"/></tile>
	</tileset>
	<layer id="1" name="Walls" visible="0" opacity="0.25" offsetx="4">
		<data encoding="csv"><chunk x="-33" y="2" width="2" height="1">3,2147483656</chunk></data>
	</layer></map>`
	imp, err := ImportTiledTMX([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Layers) != 1 || !imp.Infinite {
		t.Fatalf("unexpected map: %+v", imp)
	}
	layer := imp.Layers[0]
	a := layer.GetCell(CellCoord{X: -33, Y: 2})
	b := layer.GetCell(CellCoord{X: -32, Y: 2})
	doc := imp.Tilesets[a.Ref.Tileset]
	if layer.Visible || layer.Opacity != .25 || layer.Grid.Origin.X != 4 || b.Transform != TransformFlipH || doc == nil || len(doc.Tiles) != 2 {
		t.Fatal("import lost layer appearance, chunk placement or sparse tile references")
	}
	frames := doc.Tile(a.Ref.Tile).AnimFrames
	if len(frames) != 2 || frames[0].Tile != b.Ref.Tile || frames[1].Tile != a.Ref.Tile || frames[0].DurationMS != 45 || frames[1].DurationMS != 180 {
		t.Fatalf("forward frame reference or durations changed: %+v", frames)
	}
}

func TestPortalTravelsToNamedPlacement(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	m := NewLevelManager(engine.NewWorld("portal"), sc)
	m.placements = make(map[ids.NodeID]*streamRegion)
	player := sc.Create(sc.Root(), "Player")
	h := sc.Create(sc.Root(), "Portal")
	p := scene.Add[Portal2D](sc, h)
	p.TargetInstance, p.TargetSpawn = "west", "entry"
	asset := ids.NewAssetID()
	for i, name := range []string{"east", "west"} {
		owner := sc.Create(sc.Root(), name)
		placement := scene.Add[SceneInstance](sc, owner)
		placement.InstanceID, placement.Scene.ID = name, asset
		sc.SetPosition(owner, mathx.V2(float32(10+i*10), 1))
		root := sc.Create(owner, "Room")
		instance := sc.ID(root)
		m.placements[sc.ID(owner)] = &streamRegion{instance: instance, asset: asset, name: name}
		m.active[instance] = &ActiveLevelInstance{InstanceID: instance, SceneAsset: asset, RootHandle: root}
		entry := sc.Create(root, "Landing")
		scene.Add[SpawnPoint2D](sc, entry).SpawnID = "entry"
		sc.SetPosition(entry, mathx.V2(-1, 2))
	}
	sc.Flush()
	sc.UpdateTransforms()
	ctx := &engine.Context{World: m.world}
	m.portalCooldown = 0
	m.stepPortals(ctx, sc)
	if got := sc.WorldPosition(player); got != mathx.V2(19, 3) {
		t.Fatalf("arrived at %v", got)
	}
	sc.SetPosition(player, mathx.V2(0, 0))
	p, _ = scene.Get[Portal2D](sc, h)
	p.TargetScene.ID = ids.NewAssetID()
	m.portalCooldown = 0
	m.stepPortals(ctx, sc)
	if got := sc.WorldPosition(player); got != (mathx.Vec2{}) {
		t.Fatalf("mismatched scene moved traveler to %v", got)
	}
}
