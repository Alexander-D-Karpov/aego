//go:build aego_editor

package docsview

import (
	"context"
	"fmt"
	"maps"

	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/editor/core/history/commands"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tiles/authoring"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
)

// The aqueduct experiments operate on the selected editable layer.
func (a *App) tileAuthor(operation string) error {
	d := a.session.Doc()
	selected := a.session.Selected()
	if d == nil || len(selected) != 1 || d.History.InTransaction() {
		return fmt.Errorf("select an editable tile layer")
	}
	sc := d.Scene()
	tm, ok := scene.Get[tiles.Tilemap2D](sc, sc.Handle(selected[0]))
	if !ok {
		return fmt.Errorf("the selected node has no tilemap")
	}
	ref := commands.Ref(selected[0])
	field := func(name, val string) mutate.Op {
		return mutate.SetValue(ref, tiles.NameTilemap+"."+name, aetext.String(val))
	}
	chunks := func(b tiles.TileBake) mutate.Op {
		return mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", b.Chunks)
	}
	var ops []mutate.Op
	switch operation {
	case "paint":
		grid, b, err := tiles.PrepareTerrainLine(tm, tiles.CellCoord{X: -5, Y: -4}, tiles.CellCoord{X: 5, Y: -4}, 2)
		if err != nil {
			return err
		}
		if tm.IntGridData != grid || tm.ChunkData != b.Chunks || tm.TerrainBakeData != b.Ownership {
			ops = []mutate.Op{field("intGridData", grid), chunks(b), field("terrainBakeData", b.Ownership)}
		}
	case "lock":
		locked, err := tm.LockedMapChecked()
		if err != nil {
			return err
		}
		locked = maps.Clone(locked)
		cell := tiles.CellCoord{Y: -4}
		if locked[cell] {
			delete(locked, cell)
		} else {
			locked[cell] = true
		}
		ops = []mutate.Op{field("lockedData", tiles.EncodeLockedCells(locked))}
	case "elevation":
		lib := data.NewLibrary(sc.Registry(), a.loader)
		rec, err := lib.Record(tm.NoiseProfile.ID)
		if err != nil {
			return err
		}
		if len(rec.Issues) > 0 {
			return fmt.Errorf("invalid noise profile: %s", rec.Issues[0])
		}
		cfg, err := tm.NoiseProfile.Get(lib)
		if err != nil {
			return err
		}
		recipe := tiles.ElevationRecipe{Version: 1, Config: *cfg, Grid: noise.Grid{X: -5, Y: -5, Width: 11, Height: 2, Center: true}}
		values, err := recipe.Generate(context.Background())
		if err != nil {
			return err
		}
		ops, err = authoring.ElevationOps(ref, tm, tm.NoiseProfile.ID, recipe, values)
		if err != nil {
			return err
		}
	case "cave":
		b, err := tiles.PrepareOwnedCaveBake(context.Background(), tm, 42, 12, 12, 1)
		if err != nil {
			return err
		}
		if b.Chunks != tm.ChunkData || b.Ownership != tm.CaveBakeData {
			ops = []mutate.Op{chunks(b), field("caveBakeData", b.Ownership)}
		}
	case "tiled":
		plan, err := tiles.ReadTiledLayerImport(tiles.AqueductImports(), "parapet.tmj", 1, tm, a.loader)
		if err != nil {
			return err
		}
		if plan.Diff.HasConflicts() {
			return fmt.Errorf("import conflicts with edited masonry")
		}
		if tm.TiledImportData != plan.Baseline || tm.ChunkData != plan.Chunks || len(plan.Diff.PropertyEdits) > 0 {
			ops = authoring.TiledLayerOps(ref, plan)
		}
	case "ldtk":
		plan, err := tiles.ReadLDtkLayerImport(tiles.AqueductImports(), "basin.ldtk", "basin", "sluice", tm, a.loader)
		if err != nil {
			return err
		}
		if plan.HasConflicts() {
			return fmt.Errorf("import conflicts with edited masonry")
		}
		if tm.LDtkImportData != plan.Baseline || tm.ChunkData != plan.Chunks || tm.IntGridData != plan.IntGrid || len(plan.Visual.PropertyEdits) > 0 {
			ops = authoring.LDtkLayerOps(ref, plan)
		}
	default:
		return fmt.Errorf("unknown tile tool %q", operation)
	}
	if len(ops) == 0 {
		return nil
	}
	return d.History.Exec(commands.NewMutation(i18n.Tr("editor.docsview.edit_tiles", "Edit tile layer"), commands.EnvFor(sc), ops...))
}
