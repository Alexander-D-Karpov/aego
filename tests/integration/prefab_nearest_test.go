package integration

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/prefabs"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/refactor"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/prefab"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/bind"
)

func TestApplyNearestToNodeAddedInsideNested(t *testing.T) {
	types, err := assembly.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := builtin.Default().Load(types, bind.NewManifest(), assembly.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	qid, pid := ids.AssetID{Hi: 0xa1, Lo: 1}, ids.AssetID{Hi: 0xa1, Lo: 2}
	q1 := &prefab.Node{Local: ids.NodeID{Hi: 1, Lo: 1}}
	q := &prefab.Node{Local: ids.NodeID{Hi: 1, Lo: 0}, Children: []*prefab.Node{q1}}
	x := &prefab.Node{Local: ids.NodeID{Hi: 3, Lo: 1}}
	n := &prefab.Node{Local: ids.NodeID{Hi: 2, Lo: 1}, Instance: &prefab.Instance{Prefab: qid, Overrides: prefab.Overrides{
		AddNodes: []prefab.NodeAdd{{Parent: prefab.LocalKey(q1.Local), Node: x}},
	}}}
	p := &prefab.Node{Local: ids.NodeID{Hi: 2, Lo: 0}, Children: []*prefab.Node{n}}
	lib := sceneio.NewLibrary(types.Schema(), nil)
	lib.Set(qid, q)
	lib.Set(pid, p)
	key := prefab.Key(string(prefab.LocalKey(n.Local)) + "/" + string(prefab.LocalKey(x.Local)))
	got, ok := prefabs.NearestForTest(lib, pid, key)
	if !ok || got != pid {
		t.Fatalf("nearest of a node added inside the nested instance = %v %v, want the outer prefab", got, ok)
	}
	if _, ok := prefabs.NearestForTest(lib, pid, prefab.Key(string(prefab.LocalKey(n.Local))+"/"+string(prefab.LocalKey(q1.Local)))); !ok {
		t.Fatal("a node of the nested prefab itself still routes to the nested prefab")
	}
}

func TestApplyNearestThroughAddedPrefabPlacement(t *testing.T) {
	s, ctx := openEditor(t)
	if err := ctx.NewScene("scenes/nested.aescene"); err != nil {
		t.Fatal(err)
	}
	publish := func(name string, model *prefab.Node) ids.AssetID {
		t.Helper()
		rel := "prefabs/" + name + ".aeprefab"
		if err := document.WriteAtomic(ctx.Pipeline.Abs(rel), sceneio.EncodePrefab(ctx.Types.Schema(), model)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ctx.Pipeline.Scan(); err != nil {
			t.Fatal(err)
		}
		id := assetAt(t, ctx, rel)
		batch, err := ctx.Pipeline.Import(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := batch.Failed[id]; err != nil {
			t.Fatal(err)
		}
		ctx.ApplyBatch(batch)
		return id
	}
	node := func(name string) *prefab.Node { return prefab.NewNode(ids.NewNodeID(), name, false) }
	place := func(id ids.AssetID) *prefab.Node {
		return &prefab.Node{Local: ids.NewNodeID(), Instance: &prefab.Instance{Prefab: id}}
	}
	sensor := node("Sensor")
	lens := node("Lens")
	sensor.Children = []*prefab.Node{lens}
	sensorID := publish("Sensor", sensor)
	tower := node("Tower")
	towerID := publish("Tower", tower)
	camp := node("Camp")
	towerPlacement := place(towerID)
	towerPlacement.Instance.Overrides.AddNodes = []prefab.NodeAdd{{Parent: tower.Key, Node: place(sensorID)}}
	camp.Children = []*prefab.Node{towerPlacement}
	campID := publish("Camp", camp)
	towerSource := readRel(t, ctx, "prefabs/Tower.aeprefab")
	campSource := readRel(t, ctx, "prefabs/Camp.aeprefab")
	d := ctx.Doc()
	sc := d.Scene()
	instance := func(id ids.AssetID, name string) scene.NodeHandle {
		t.Helper()
		tmpl, ok := s.App.Templates().ForAsset(asset.ArtPrefab, nil, id, name)
		if !ok {
			t.Fatal("missing template", name)
		}
		nodes, err := templates.Instantiate(ctx, tmpl, ids.NodeID{}, -1, nil)
		if err != nil || len(nodes) != 1 {
			t.Fatalf("instantiate %s: %v", name, err)
		}
		return sc.Handle(nodes[0])
	}
	inside := func(h scene.NodeHandle) scene.NodeHandle {
		t.Helper()
		l := sc.Find(h, "Tower/Sensor/Lens")
		if l.IsZero() {
			t.Fatal("missing nested Lens")
		}
		return l
	}
	source := inside(instance(campID, "Camp"))
	sibling := inside(instance(campID, "Camp"))
	direct := sc.Child(instance(sensorID, "Sensor"), "Lens")
	id := sc.ID(source)
	if err := d.Props.Rename(nil, id, "Optics"); err != nil {
		t.Fatal(err)
	}
	svc := prefabs.New(ctx)
	if err := svc.Apply(d, prefabs.Change{Node: id, Level: prefabs.LevelNode, Nearest: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readRel(t, ctx, "prefabs/Sensor.aeprefab"), `name="Optics"`) ||
		readRel(t, ctx, "prefabs/Tower.aeprefab") != towerSource || readRel(t, ctx, "prefabs/Camp.aeprefab") != campSource {
		t.Fatal("Apply wrote the wrong prefab")
	}
	check := func(want string) {
		if sc.Name(sibling) != want || sc.Name(direct) != want || sc.Name(source) != "Optics" {
			t.Fatalf("source=%s sibling=%s direct=%s", sc.Name(source), sc.Name(sibling), sc.Name(direct))
		}
	}
	check("Optics")
	if err := d.History.Undo(); err != nil {
		t.Fatal(err)
	}
	check("Lens")
	if err := d.History.Redo(); err != nil {
		t.Fatal(err)
	}
	check("Optics")
	if err := ctx.Docs.Save(d.ID); err != nil {
		t.Fatal(err)
	}
	if err := ctx.Docs.Close(d.ID, false); err != nil {
		t.Fatal(err)
	}
	reopened, err := ctx.Docs.Open("scenes/nested.aescene")
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Scene().Name(reopened.Scene().Handle(id)); got != "Optics" {
		t.Fatalf("reopened name for original ID: %q", got)
	}
	t.Run("apply an additional Sensor placement to Tower", func(t *testing.T) {
		// Duplicate an authored scene so the two documents share their original NodeIDs.
		const copyPath = "scenes/nested-copy.aescene"
		if err := document.WriteAtomic(ctx.Pipeline.Abs(copyPath), []byte(readRel(t, ctx, reopened.Path))); err != nil {
			t.Fatal(err)
		}
		copyDoc, err := ctx.Docs.Open(copyPath)
		if err != nil {
			t.Fatal(err)
		}
		ctx.Docs.SetActive(reopened.ID)
		copyScene := copyDoc.Scene()
		copyTower := copyScene.Find(copyScene.Root(), "Camp/Tower")
		copyTowerID := copyScene.ID(copyTower)
		copyBefore := copyScene.ChildCount(copyTower)
		sc := reopened.Scene()
		camp := sc.Find(sc.Root(), "Camp")
		tower := sc.Child(camp, "Tower")
		tmpl, ok := s.App.Templates().ForAsset(asset.ArtPrefab, nil, sensorID, "Sensor")
		if !ok {
			t.Fatal("missing Sensor template")
		}
		created, err := templates.Instantiate(ctx, tmpl, sc.ID(tower), -1, nil)
		if err != nil || len(created) != 1 {
			t.Fatalf("new Sensor placement: %v", err)
		}
		placed := created[0]
		descendant := sc.ID(sc.FirstChild(sc.Handle(placed)))
		if descendant.IsZero() {
			t.Fatal("missing added sensor child")
		}
		lib := sceneio.NewLibrary(sc.Registry(), ctx.Loader)
		campRoot := sc.ID(camp)
		targets := svc.PlacementTargets(reopened, placed)
		if len(targets) != 2 || targets[0].Name != "Tower" || !targets[0].Nearest || targets[1].Name != "Camp" {
			t.Fatalf("hierarchy placement targets: %+v", targets)
		}
		cursor := reopened.History.Cursor()
		if err := svc.Apply(reopened, prefabs.Change{Node: placed, Level: prefabs.LevelNode, Nearest: true}); err != nil {
			t.Fatal(err)
		}
		if reopened.History.Cursor() != cursor+1 || readRel(t, ctx, "prefabs/Tower.aeprefab") == towerSource {
			t.Fatal("Apply did not publish the placement in one history step")
		}
		copySize := func() int { return copyScene.ChildCount(copyScene.Handle(copyTowerID)) }
		if copySize() != copyBefore+1 || !copyDoc.Dirty() {
			t.Fatalf("second open scene has %d children after Apply, had %d", copySize(), copyBefore)
		}
		fresh := func() *sceneio.Library { return sceneio.NewLibrary(sc.Registry(), ctx.Loader) }
		after := string(sceneio.SaveWith(sc, fresh()))
		// Simulate a local edit made outside the history stack.
		publishedFile := readRel(t, ctx, "prefabs/Tower.aeprefab")
		child := sc.Handle(descendant)
		prevName := sc.Name(child)
		sc.SetName(child, "LocalEdit")
		if err := reopened.History.Undo(); err == nil || reopened.History.Cursor() != cursor+1 || readRel(t, ctx, "prefabs/Tower.aeprefab") != publishedFile || sc.Name(child) != "LocalEdit" {
			t.Fatal("conflicting placement Undo overwrote a later change")
		}
		sc.SetName(child, prevName)
		if err := reopened.History.Undo(); err != nil {
			t.Fatal(err)
		}
		if copySize() != copyBefore || readRel(t, ctx, "prefabs/Tower.aeprefab") != towerSource || sc.ID(sc.FirstChild(sc.Handle(placed))) != descendant {
			t.Fatal("Undo lost the original local placement")
		}
		if err := reopened.History.Redo(); err != nil {
			t.Fatal(err)
		}
		if copySize() != copyBefore+1 || string(sceneio.SaveWith(sc, fresh())) != after {
			t.Fatal("placement Redo changed scene IDs or overrides")
		}
		if err := ctx.Docs.Save(reopened.ID); err != nil {
			t.Fatal(err)
		}
		saved, err := mutate.Load([]byte(readRel(t, ctx, reopened.Path)), reopened.Path, mutate.Env{Types: sc.Types(), Resolver: ctx.Loader, Library: fresh()})
		if err != nil || saved.Scene.ID(saved.Scene.FirstChild(saved.Scene.Handle(placed))) != descendant {
			t.Fatalf("saved placement could not be reopened: %v", err)
		}
		if err := reopened.History.Undo(); err != nil {
			t.Fatal(err)
		}
		if err := ctx.Docs.Save(reopened.ID); err != nil {
			t.Fatal(err)
		}
		doc, err := mutate.Load(sceneio.SaveWith(sc, lib), reopened.Path, mutate.Env{Types: sc.Types(), Resolver: ctx.Loader, Library: lib})
		if err != nil {
			t.Fatal(err)
		}
		sc = doc.Scene
		oldTower, _ := lib.Prefab(towerID)
		change := refactor.PrefabChange{Node: placed, Level: prefab.LevelNode, Nearest: true}
		result, err := refactor.ApplyPrefab(doc, lib, ctx.Pipeline, change)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Edits) != 1 || result.Edits[0].ID != towerID {
			t.Fatal("added placement must be authored in Tower")
		}
		newTower, _ := lib.Prefab(towerID)
		verify := func(sc *scene.Scene) {
			t.Helper()
			h := sc.Handle(placed)
			if h.IsZero() || sc.ID(sc.FirstChild(h)) != descendant || sc.Parent(h) != sc.Child(sc.Handle(campRoot), "Tower") {
				t.Fatal("added prefab placement or descendant identity changed")
			}
		}
		verify(sc)
		applied := doc.Bytes()
		lib.Set(towerID, oldTower)
		if _, err := doc.Apply(result.Result.Inverse); err != nil {
			t.Fatal(err)
		}
		verify(sc)
		lib.Set(towerID, newTower)
		if _, err := doc.Apply(result.Result.Redo); err != nil {
			t.Fatal(err)
		}
		verify(sc)
		if string(applied) != string(doc.Bytes()) {
			t.Fatal("Redo changed the saved instance mappings")
		}
		back, err := mutate.Load(doc.Bytes(), reopened.Path, mutate.Env{Types: sc.Types(), Resolver: ctx.Loader, Library: lib})
		if err != nil {
			t.Fatal(err)
		}
		verify(back.Scene)

		path := reopened.Path
		if err := ctx.Docs.Close(reopened.ID, false); err != nil {
			t.Fatal(err)
		}
		p, err := project.Load(ctx.Pipeline.Abs("."))
		if err != nil {
			t.Fatal(err)
		}
		session, err := agent.Open(p, agent.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		args := agent.Args{"file": path, "node": "#" + placed.String(), "nearest": true, "level": "node", "dry-run": true}
		dry, err := agent.Run(session, "prefab.apply", args)
		if err != nil || !dry.DryRun || readRel(t, ctx, "prefabs/Tower.aeprefab") != towerSource {
			t.Fatalf("preview: %+v, %v", dry, err)
		}
		delete(args, "dry-run")
		if _, err := agent.Run(session, "prefab.apply", args); err != nil {
			t.Fatal(err)
		}
		if readRel(t, ctx, "prefabs/Tower.aeprefab") == towerSource || readRel(t, ctx, "prefabs/Camp.aeprefab") != campSource {
			t.Fatal("wrong source files after prefab.apply")
		}
		disk, err := mutate.Load([]byte(readRel(t, ctx, path)), path, mutate.Env{Types: sc.Types(), Library: session.Library})
		if err != nil {
			t.Fatal(err)
		}
		verify(disk.Scene)

	})
}
