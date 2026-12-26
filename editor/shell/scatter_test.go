package shell

import (
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/format/aetext"
	"maps"
	"reflect"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tiles/authoring"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/prefab"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestPrefabScatterLinksHistoryAndOverrides(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = module.Load(types, nil, tiles.New()); err != nil {
		t.Fatal(err)
	}
	if err = types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	h := sc.Create(sc.Root(), "Ground")
	*scene.Add[tiles.Tilemap2D](sc, h) = tiles.DefaultTilemap2D()
	sc.Flush()
	source := ids.NewAssetID()
	lib := sceneio.NewLibrary(types.Schema(), nil)
	lib.Set(source, prefab.NewNode(ids.NewNodeID(), "Ore", false))
	doc := mutate.Wrap(sc, "level.aescene", false, mutate.Env{Types: types, Library: lib})
	brush := func() []mutate.Op {
		ops, err := authoring.ScatterOps(t.Context(), sc, h, source, tiles.CellRect{MinX: -5, MinY: -3, MaxX: 5, MaxY: 3}, -9007199254740993, 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		return ops
	}
	ops := brush()
	res, err := doc.Apply(mutate.Tx{Ops: ops})
	if err != nil || len(res.Created) < 2 {
		t.Fatalf("place %d ops: %v", len(ops), err)
	}
	for _, ref := range res.Created {
		id, err := ids.ParseNodeID(strings.TrimPrefix(ref, "#"))
		if err != nil {
			t.Fatal(err)
		}
		pi, ok := sceneio.InstanceOf(sc, sc.Handle(id))
		if !ok || pi.Prefab != source {
			t.Fatal("lost prefab source", ref, pi)
		}
	}
	if _, err = doc.Apply(res.Inverse); err != nil || !sc.FirstChild(h).IsZero() {
		t.Fatal("Undo", err)
	}
	if _, err = doc.Apply(res.Redo); err != nil {
		t.Fatal("Redo", err)
	}
	child := sc.FirstChild(h)
	sc.SetPosition(child, mathx.V2(17, 42))
	if again := brush(); len(again) != 0 || sc.Local(child).Position != mathx.V2(17, 42) {
		t.Fatal("repainting replaced a hand edit")
	}
}

func TestScatterUsesLayerSliceInGlobalCellCoordinates(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, tiles.New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	h := sc.Create(sc.Root(), "Layer")
	tm := scene.Add[tiles.Tilemap2D](sc, h)
	*tm = tiles.DefaultTilemap2D()
	sc.Flush()
	tm, _ = scene.Get[tiles.Tilemap2D](sc, h)
	const seed int64 = -9007199254740993
	source := ids.NewAssetID()
	config := noise.Default()
	config.Dimensions, config.Frequency = noise.D3, .375
	recipe := tiles.ElevationRecipe{Version: 1, Config: config, Z: -2.75, Grid: noise.Grid{X: -48, Y: -1, Width: 64, Height: 2, Center: true}}
	tm.NoiseRecipe, err = recipe.Encode()
	if err != nil {
		t.Fatal(err)
	}
	config.Seed, config.OutputRange = seed, noise.Unit
	sampler, err := noise.Prepare(config)
	if err != nil {
		t.Fatal(err)
	}
	plan := func(lo, hi int32) map[string]bool {
		t.Helper()
		ops, err := authoring.ScatterOps(t.Context(), sc, h, source, tiles.CellRect{MinX: lo, MaxX: hi, MinY: -1, MaxY: 0}, seed, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		placed := make(map[string]bool)
		for i := 0; i < len(ops); i += 2 {
			placed[ops[i].ID] = true
		}
		index := 0
		for y := int32(-1); y <= 0; y++ {
			for x := lo; x <= hi; x++ {
				cell := tiles.CellCoord{X: x, Y: y}
				value, err := sampler.SampleCell3(noise.Axis{Cell: int64(x), Local: .5}, noise.Axis{Cell: int64(y), Local: .5}, noise.Axis{Cell: -3, Local: .25})
				if err != nil {
					t.Fatal(err)
				}
				if tiles.CellRandFloat(uint64(config.Seed), cell, 1, 1) >= value {
					continue
				}
				if index+1 >= len(ops) {
					t.Fatalf("missing placement at %v", cell)
				}
				pos := tm.GridSpec().CellCenterLocal(cell)
				want := aetext.List(aetext.Float32(pos.X), aetext.Float32(pos.Y))
				if !reflect.DeepEqual(ops[index+1].Value, want) {
					t.Fatalf("placement %v: got %v want %v", cell, ops[index+1].Value, want)
				}
				index += 2
			}
		}
		if index != len(ops) {
			t.Fatal("unexpected extra placements")
		}
		return placed
	}
	whole := plan(-48, 15)
	pieces := plan(-31, 15)
	maps.Copy(pieces, plan(-48, -32))
	if len(whole) == 0 || !maps.Equal(whole, pieces) {
		t.Fatal("split stroke produced different instance IDs")
	}
	tm.NoiseRecipe = "{"
	if ops, err := authoring.ScatterOps(t.Context(), sc, h, source, tiles.CellRect{}, seed, 1, 1); err == nil || len(ops) != 0 {
		t.Fatal("accepted broken density recipe")
	}
}
