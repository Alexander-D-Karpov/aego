package tiles

import (
	"context"
	"errors"
	"maps"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestStreamedElevationFromPackedRecipe(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	src := scene.New(types, nil, scene.Options{})
	h := src.Create(src.Root(), "Survey")
	layer := scene.Add[Tilemap2D](src, h)
	*layer = DefaultTilemap2D()
	recipe := ElevationRecipe{Version: RegionElevationVersion, Config: noise.Default(), Grid: noise.Grid{X: -35, Y: -3, Width: 8, Height: 9, Center: true}, Thresholds: DefaultElevationThresholds()}
	recipe.Config.Seed = -9007199254740993
	layer.NoiseRecipe, err = recipe.Encode()
	if err != nil {
		t.Fatal(err)
	}
	drawn := CellCoord{X: -33, Y: 0}
	layer.IntGridData = EncodeIntGrid(map[CellCoord]int32{drawn: 17})
	layer.NoiseProfile.ID = ids.NewAssetID()
	src.Flush()
	doc, err := aetext.Parse(sceneio.Save(src), "survey.aescene")
	if err != nil {
		t.Fatal(err)
	}
	raw := aetext.EncodeAESC(doc)
	world := scene.New(types, nil, scene.Options{})
	m := NewLevelManager(engine.NewWorld("survey"), world)
	instance, file := ids.NewNodeID(), ids.NewAssetID()
	want, err := recipe.Generate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want[drawn] = 17
	for visit := range 2 {
		_, err := m.ActivateLevelInstance(instance, file, raw, world.Root(), scene.IdentityTransform())
		if err != nil {
			t.Fatal(err)
		}
		got, ok := scene.Get[Tilemap2D](world, world.Handle(DeriveInstanceNodeID(instance, src.ID(h))))
		if !ok || !maps.Equal(got.IntGridMap(), want) {
			t.Fatalf("visit %d: region differs from canonical generation", visit)
		}
		if visit == 0 {
			delete(want, CellCoord{X: -34, Y: 2})
			delete(got.IntGridMap(), CellCoord{X: -34, Y: 2})
		}
		if !m.UnloadLevelInstance(instance) {
			t.Fatal("cannot save region on unload")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if prepared, err := prepareLevelScene(ctx, raw); prepared != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled region prepared: %v", err)
	}
}
