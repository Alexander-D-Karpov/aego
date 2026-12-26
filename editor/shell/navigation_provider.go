package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/history/commands"
	"go.akarpov.ru/aego/editor/panels/navigation"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tiles/authoring"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
)

func (a *App) activeTilemap(unique bool) (*scene.Scene, scene.NodeHandle, *tiles.Tilemap2D) {
	if a == nil || a.ctx == nil {
		return nil, scene.NodeHandle{}, nil
	}
	sc := a.ctx.Scene()
	if sc == nil {
		return nil, scene.NodeHandle{}, nil
	}
	var foundH scene.NodeHandle
	var foundTM *tiles.Tilemap2D
	for _, id := range a.ctx.Selected() {
		if h := sc.Handle(id); !h.IsZero() && sc.IsAlive(h) {
			if tm, ok := scene.Get[tiles.Tilemap2D](sc, h); ok {
				if !unique {
					return sc, h, tm
				}
				if foundTM != nil {
					return sc, scene.NodeHandle{}, nil
				}
				foundH, foundTM = h, tm
			}
		}
	}
	if foundTM != nil {
		return sc, foundH, foundTM
	}
	count := 0
	scene.Query1[tiles.Tilemap2D](sc).Each(func(h scene.NodeHandle, tm *tiles.Tilemap2D) {
		count++
		if foundTM == nil {
			foundH, foundTM = h, tm
		}
	})
	if unique && count != 1 {
		return sc, scene.NodeHandle{}, nil
	}
	return sc, foundH, foundTM
}

func (a *App) selectedNavMesh() (*scene.Scene, scene.NodeHandle) {
	if a == nil || a.ctx == nil || len(a.ctx.Selected()) != 1 {
		return nil, scene.NodeHandle{}
	}
	sc := a.ctx.Scene()
	if sc == nil {
		return nil, scene.NodeHandle{}
	}
	h := sc.Handle(a.ctx.Selected()[0])
	if !sc.IsAlive(h) {
		return nil, scene.NodeHandle{}
	}
	if !sc.HasTag(h, "NavMesh") {
		h = sc.Parent(h)
	}
	if !h.IsZero() && sc.HasTag(h, "NavMesh") {
		return sc, h
	}
	return nil, scene.NodeHandle{}
}

func (a *App) newNavigationPanel() *navigation.Panel {
	var prefabPaths []string
	var assetRevision uint64
	var listed bool
	return navigation.New(navigation.Deps{
		Prefabs: func() []string {
			if a.ctx.Pipeline == nil {
				return nil
			}
			if !listed || assetRevision != a.ctx.AssetRev {
				listed, assetRevision = true, a.ctx.AssetRev
				prefabPaths = prefabPaths[:0]
				for _, item := range a.ctx.Pipeline.Assets() {
					if item.Kind == asset.ArtPrefab {
						prefabPaths = append(prefabPaths, item.Path)
					}
				}
			}
			return prefabPaths
		},
		Scatter: a.pickPrefabScatter, Stamp: a.pickStamp,
		GenIcon: tiles.IconGenerate, ImportTiled: a.importTiledLayer, ImportLDtk: a.importLDtkLayer,
		ActiveLayer: func() (navigation.LayerInfo, bool) {
			if sc, h := a.selectedNavMesh(); sc != nil {
				return navigation.LayerInfo{Name: sc.Name(h), Mesh: true}, true
			}
			sc, h, tm := a.activeTilemap(false)
			if tm == nil {
				return navigation.LayerInfo{}, false
			}
			layer := tm.LayerState()
			b, has := layer.Bounds()
			return navigation.LayerInfo{
				Name:      sc.Name(h),
				HasBounds: has,
				MinX:      b.MinX,
				MinY:      b.MinY,
				MaxX:      b.MaxX,
				MaxY:      b.MaxY,
				Revision:  layer.Revision,
			}, true
		},
		QueryPath: func(start, goal mathx.Vec2, radius float32) (navigation.QueryResult, bool) {
			if a.sceneView != nil {
				a.sceneView.ShowRoute(nil, nil)
			}
			var nav tiles.Navigator2D
			if sc, h := a.selectedNavMesh(); sc != nil {
				mesh, err := tiles.BakeSceneNavMesh(sc, h, radius)
				if err != nil {
					return navigation.QueryResult{Status: tiles.NavInvalid.String(), Reason: err.Error()}, true
				}
				nav = mesh
			} else {
				sc, h, tm := a.activeTilemap(false)
				if tm == nil {
					return navigation.QueryResult{}, false
				}
				layer, err := tm.LayerStateChecked()
				if err != nil {
					return navigation.QueryResult{Status: tiles.NavInvalid.String(), Reason: err.Error()}, true
				}
				b, has := layer.Bounds()
				if !has {
					b = tiles.CellRect{MinX: -16, MinY: -16, MaxX: 16, MaxY: 16}
				}
				grid, ok := tiles.NewResolvedTileNavigation(layer, b, sc.World(h), sc.Resolver())
				if !ok {
					return navigation.QueryResult{Status: tiles.NavInvalid.String(), Reason: "tilemap transform is singular"}, true
				}
				nav = grid
			}
			prof := tiles.DefaultQueryProfile()
			prof.AgentRadius = radius
			res := nav.QueryPath(start, goal, prof, nil)
			if a.sceneView != nil {
				a.sceneView.ShowRoute(a.ctx.Doc(), res.Waypoints)
			}
			return navigation.QueryResult{
				Status:     res.Status.String(),
				Waypoints:  len(res.Waypoints),
				TotalCost:  res.TotalCost,
				Expansions: res.Expansions,
				Reason:     res.Reason,
			}, true
		},
		PickLine:         a.pickNavigationLine,
		SceneTerrainLine: a.pickTerrainLine,
		PaintTerrain:     a.paintTerrainLine,
		BakeTerrain: func() error {
			sc, h, tm := a.activeTilemap(true)
			d := a.ctx.Doc()
			if tm == nil || d == nil || a.ctx.Docs.InPlay() {
				return fmt.Errorf("select an editable tilemap document")
			}
			bake, err := tiles.PrepareTerrainGrid(tm, tm.IntGridData)
			if err != nil || (bake.Chunks == tm.ChunkData && bake.Ownership == tm.TerrainBakeData) {
				return err
			}
			ref := commands.Ref(sc.ID(h))
			return d.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.bake_terrain", "Bake IntGrid Terrain"), commands.EnvFor(sc),
				mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", bake.Chunks),
				mutate.SetValue(ref, tiles.NameTilemap+".terrainBakeData", aetext.String(bake.Ownership))))
		},
		BakeCave: func(seed int64, sz int32, wallTile uint32) error {
			sc, h, tm := a.activeTilemap(true)
			d := a.ctx.Doc()
			if tm == nil || d == nil || a.ctx.Docs.InPlay() {
				return fmt.Errorf("select an editable tilemap document")
			}
			bake, err := tiles.PrepareOwnedCaveBake(context.Background(), tm, seed, int(sz), int(sz), asset.TileID(wallTile))
			if err != nil || (bake.Chunks == tm.ChunkData && bake.Ownership == tm.CaveBakeData) {
				return err
			}
			ref := commands.Ref(sc.ID(h))
			return d.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.bake", "Bake Cellular Cave to Scene"), commands.EnvFor(sc),
				mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", bake.Chunks),
				mutate.SetValue(ref, tiles.NameTilemap+".caveBakeData", aetext.String(bake.Ownership))))
		},
	})
}

func (a *App) paintTerrainLine(fx, fy, tx, ty, value int32) error {
	sc, h, tm := a.activeTilemap(true)
	d := a.ctx.Doc()
	if tm == nil || d == nil || a.ctx.Docs.InPlay() {
		return fmt.Errorf("select an editable tilemap document")
	}
	data, bake, err := tiles.PrepareTerrainLine(tm, tiles.CellCoord{X: fx, Y: fy}, tiles.CellCoord{X: tx, Y: ty}, value)
	if err != nil || (data == tm.IntGridData && bake.Chunks == tm.ChunkData && bake.Ownership == tm.TerrainBakeData) {
		return err
	}
	ref := commands.Ref(sc.ID(h))
	return d.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.paint_terrain", "Paint Terrain Line"), commands.EnvFor(sc),
		mutate.SetValue(ref, tiles.NameTilemap+".intGridData", aetext.String(data)),
		mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", bake.Chunks),
		mutate.SetValue(ref, tiles.NameTilemap+".terrainBakeData", aetext.String(bake.Ownership))))
}

func (a *App) pickNavigationLine(apply func(mathx.Vec2, mathx.Vec2) error) {
	d := a.ctx.Doc()
	if d == nil || a.sceneView == nil {
		return
	}
	sel := a.ctx.Selection.Revision()
	revision, history := d.Scene().Revision(), d.History.Version()
	a.sceneView.PickWorldLine(d, func(start, goal mathx.Vec2) error {
		if a.ctx.Doc() != d || a.ctx.Docs.InPlay() || d.Scene().Revision() != revision || d.History.Version() != history || a.ctx.Selection.Revision() != sel {
			return fmt.Errorf("%s", i18n.Tr("editor.navigation.target_changed", "The navigation target changed."))
		}
		return apply(start, goal)
	})
}

func (a *App) pickTerrainLine(value int32) error {
	sc, h, tm := a.activeTilemap(true)
	if tm == nil || a.sceneView == nil || a.ctx.Docs.InPlay() {
		return fmt.Errorf("select an editable tilemap document")
	}
	a.pickNavigationLine(func(from, to mathx.Vec2) error {
		grid := tm.GridSpec()
		start, ok := grid.WorldToCell(sc.World(h), from)
		end, endOK := grid.WorldToCell(sc.World(h), to)
		if !ok || !endOK {
			return fmt.Errorf("invalid tilemap transform or cell coordinates")
		}
		return a.paintTerrainLine(start.X, start.Y, end.X, end.Y, value)
	})
	return nil
}

func (a *App) noiseMaskTarget(profileID ids.AssetID) (string, string, func(ids.AssetID, tiles.ElevationRecipe, map[tiles.CellCoord]int32) error) {
	d := a.ctx.Doc()
	if d == nil || a.ctx.Docs.InPlay() {
		return "", "", nil
	}
	sc, h, tm := a.activeTilemap(true)
	if tm == nil || sc != d.Scene() {
		return "", "", nil
	}
	revision, version := sc.Revision(), d.History.Version()
	label := d.Name() + " / " + sc.Name(h)
	encoded := ""
	if tm.NoiseProfile.ID == profileID {
		encoded = tm.NoiseRecipe
	}
	return label, encoded, func(profile ids.AssetID, r tiles.ElevationRecipe, values map[tiles.CellCoord]int32) error {
		current, node, layer := a.activeTilemap(true)
		if a.ctx.Docs.InPlay() || a.ctx.Doc() != d || current != sc || node != h || layer != tm || sc.Revision() != revision || d.History.Version() != version || d.History.InTransaction() {
			return fmt.Errorf("the target tilemap changed before the elevation mask could be applied")
		}
		ops, err := authoring.ElevationOps(commands.Ref(sc.ID(h)), tm, profile, r, values)
		if err != nil || len(ops) == 0 {
			return err
		}
		return d.History.Exec(commands.NewMutation(i18n.Tr("editor.noise.bake", "Bake elevation mask"), commands.EnvFor(sc), ops...))
	}
}

func (a *App) importTiledLayer(source string, layerID int, mapping string, apply bool) (string, error) {
	sc, h, tm := a.activeTilemap(true)
	d := a.ctx.Doc()
	if a.opt.Project == nil || tm == nil || d == nil || d.Scene() != sc || a.ctx.Docs.InPlay() {
		return "", fmt.Errorf("select an editable project tilemap")
	}
	root, err := os.OpenRoot(a.opt.Project.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	assets, _ := sc.Resolver().(asset.TileSetSource)
	var lookup func(string) (ids.AssetID, bool)
	if a.opt.Pipeline != nil {
		lookup = a.opt.Pipeline.Lookup
	}
	plan, err := tiles.ReadMappedTiledLayerImport(root.FS(), source, layerID, tm, assets, mapping, lookup)
	if err != nil {
		return "", err
	}
	if plan.Objects != nil {
		return a.importMapObjects(sc, h, plan.Objects, apply)
	}
	diff := plan.Diff
	msg := fmt.Sprintf(i18n.Tr("editor.navigation.tiled_summary", "%s: %d additions, %d updates, %d removals, %d conflicts"), sc.Name(h), len(diff.AddedCells), len(diff.UpdatedCells), len(diff.RemovedCells), len(diff.Conflicts)+len(diff.PropertyConflicts))
	msg += importAppearanceSummary(diff)
	if len(diff.PropertyConflicts) > 0 {
		return msg, nil
	}
	if diff.HasConflicts() {
		c := diff.Conflicts[0]
		describe := func(v tiles.CellValue) string {
			if v.IsEmpty() {
				return i18n.Tr("editor.navigation.tiled_empty", "empty")
			}
			name := v.Ref.Tileset.String()
			if a.opt.Pipeline != nil {
				if file, ok := a.opt.Pipeline.PathOf(v.Ref.Tileset); ok {
					name = file
				}
			}
			return fmt.Sprintf(i18n.Tr("editor.navigation.tiled_tile", "%s · tile %d, alternative %d, transform %d"), name, v.Ref.Tile, v.Ref.Alternative, v.Transform)
		}
		return fmt.Sprintf(i18n.Tr("editor.navigation.tiled_conflict", "%s. First conflict (%d, %d): previous %s, source %s, local %s."), msg, c.Cell.X, c.Cell.Y, describe(c.PrevImport), describe(c.NewSource), describe(c.LocalEdited)), nil
	}
	if apply && (tm.ChunkData != plan.Chunks || tm.TiledImportData != plan.Baseline) {
		ref := commands.Ref(sc.ID(h))
		err = d.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.tiled_apply", "Import cells into active layer"), commands.EnvFor(sc), authoring.TiledLayerOps(ref, plan)...))
	}
	return msg, err
}

func (a *App) importLDtkLayer(file, level, layer string, apply bool) (string, error) {
	sc, h, tm := a.activeTilemap(true)
	d := a.ctx.Doc()
	if a.opt.Project == nil || tm == nil || d == nil || d.Scene() != sc || a.ctx.Docs.InPlay() {
		return "", fmt.Errorf("select an editable project tilemap")
	}
	root, err := os.OpenRoot(a.opt.Project.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	assets, _ := sc.Resolver().(asset.TileSetSource)
	plan, err := tiles.ReadLDtkLayerImport(root.FS(), file, level, layer, tm, assets)
	if err != nil {
		return "", err
	}
	if plan.Objects != nil {
		return a.importMapObjects(sc, h, plan.Objects, apply)
	}
	v := plan.Visual
	msg := fmt.Sprintf(i18n.Tr("editor.navigation.ldtk_summary", "Tile changes: %d. IntGrid changes: %d. Conflicts: %d."), len(v.AddedCells)+len(v.RemovedCells)+len(v.UpdatedCells), len(plan.GridEdits), len(v.Conflicts)+len(plan.GridConflicts)+len(v.PropertyConflicts))
	msg += importAppearanceSummary(v)
	if len(v.PropertyConflicts) > 0 {
		return msg, nil
	}
	if plan.HasConflicts() {
		var c tiles.CellCoord
		if len(v.Conflicts) > 0 {
			c = v.Conflicts[0].Cell
		} else {
			c = plan.GridConflicts[0].Cell
		}
		return msg + fmt.Sprintf(" (%d, %d)", c.X, c.Y), nil
	}
	if apply && (plan.Baseline != tm.LDtkImportData || plan.Chunks != tm.ChunkData || plan.IntGrid != tm.IntGridData) {
		ref := commands.Ref(sc.ID(h))
		err = d.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.ldtk_apply", "Import LDtk layer"), commands.EnvFor(sc), authoring.LDtkLayerOps(ref, plan)...))
	}
	return msg, err
}

func importAppearanceSummary(diff tiles.ReimportDiff) string {
	if len(diff.PropertyConflicts) > 0 {
		c := diff.PropertyConflicts[0]
		return fmt.Sprintf(i18n.Tr("editor.navigation.import_property_conflict", " Field %s: previous %s, source %s, local %s."), c.Field, c.Previous, c.Source, c.Local)
	}
	var text string
	for _, c := range diff.PropertyEdits {
		text += fmt.Sprintf(" · %s %s → %s", c.Field, c.Local, c.Source)
	}
	return text
}

func (a *App) importMapObjects(sc *scene.Scene, h scene.NodeHandle, source *tiles.ObjectLayerSource, apply bool) (string, error) {
	p, err := authoring.PrepareObjects(sc, h, source)
	if err != nil {
		return "", err
	}
	msg := fmt.Sprintf(i18n.Tr("editor.navigation.import_objects", "Objects added: %d, updated: %d, removed: %d, conflicts: %d."), len(p.Added), len(p.Updated), len(p.Removed), len(p.Conflicts))
	if len(p.Diagnostics) > 0 {
		msg += " " + p.Diagnostics[0].Message
	}
	if len(p.Conflicts) > 0 {
		return msg + " (" + p.Conflicts[0] + ")", nil
	}
	if apply && len(p.Ops) > 0 {
		err = a.ctx.Doc().History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.apply_objects", "Import level objects"), commands.EnvFor(sc), p.Ops...))
	}
	return msg, err
}

func (a *App) pickPrefabScatter(path string, seed int64, rate float32, spacing int32) error {
	sc, h, tm := a.activeTilemap(true)
	if tm == nil || a.sceneView == nil || a.ctx.Pipeline == nil || a.ctx.Docs.InPlay() {
		return fmt.Errorf("select an editable tilemap")
	}
	var prefab ids.AssetID
	for _, entry := range a.ctx.Pipeline.Assets() {
		if entry.Path == path && entry.Kind == asset.ArtPrefab {
			prefab = entry.ID
			break
		}
	}
	if prefab.IsZero() {
		return fmt.Errorf("prefab is unavailable: %s", path)
	}
	d := a.ctx.Doc()
	a.pickNavigationLine(func(from, to mathx.Vec2) error {
		grid := tm.GridSpec()
		p, ok := grid.WorldToCell(sc.World(h), from)
		q, ok2 := grid.WorldToCell(sc.World(h), to)
		if !ok || !ok2 {
			return fmt.Errorf("invalid tilemap transform")
		}
		bounds := tiles.CellRect{MinX: min(p.X, q.X), MinY: min(p.Y, q.Y), MaxX: max(p.X, q.X), MaxY: max(p.Y, q.Y)}
		ops, err := authoring.ScatterOps(context.Background(), sc, h, prefab, bounds, seed, rate, spacing)
		if err != nil || len(ops) == 0 {
			return err
		}
		return d.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.scatter", "Scatter prefabs in Scene View"), commands.EnvFor(sc), ops...))
	})
	grid := tm.GridSpec().WithDefaults()
	world := sc.World(h)
	a.sceneView.SetWorldLinePreview(func(from, to mathx.Vec2, _ bool) {
		p, ok := grid.WorldToCell(world, from)
		q, ok2 := grid.WorldToCell(world, to)
		if ok && ok2 {
			a.tileBrushOutline(grid, world, tiles.CellCoord{X: min(p.X, q.X), Y: min(p.Y, q.Y)}, tiles.CellCoord{X: max(p.X, q.X), Y: max(p.Y, q.Y)})
		}
	})

	return nil
}

func (a *App) pickStamp(file string, capture bool, transform uint8) error {
	sc, h, tm := a.activeTilemap(false)
	if tm == nil || a.ctx.Docs.InPlay() || a.sceneView == nil {
		return fmt.Errorf("select an editable tilemap")
	}
	if !fs.ValidPath(file) || !strings.HasPrefix(file, "assets/") || path.Ext(file) != ".aestamp" {
		return fmt.Errorf("choose a .aestamp file under assets/")
	}
	targets := map[string]authoring.StampTarget{}
	selected := a.ctx.Selected()
	if len(selected) == 0 {
		_, only, unique := a.activeTilemap(true)
		if unique == nil {
			return fmt.Errorf("select the tile layers for this stamp")
		}
		selected = []ids.NodeID{sc.ID(only)}
	}
	grid, world := tm.GridSpec().WithDefaults(), sc.World(h)
	for _, id := range selected {
		node := sc.Handle(id)
		layer, ok := scene.Get[tiles.Tilemap2D](sc, node)
		if !ok {
			return fmt.Errorf("select only tile layers for this stamp")
		}
		if layer.GridSpec().WithDefaults() != grid || sc.World(node) != world {
			return fmt.Errorf("stamp layers must use the same world grid")
		}
		name := sc.Name(node)
		if _, exists := targets[name]; exists {
			return fmt.Errorf("stamp layer names must be distinct: %s", name)
		}
		targets[name] = authoring.StampTarget{Node: "#" + id.String(), Map: layer}
	}
	var stamp asset.Stamp
	if !capture {
		f, err := a.ctx.Docs.OpenSource(file)
		if err != nil {
			return err
		}
		defer f.Close()
		stamp, err = asset.ReadStamp(f)
		if err != nil {
			return err
		}
		source, _ := sc.Resolver().(asset.TileSetSource)
		if err := stamp.CheckTiles(source); err != nil {
			return err
		}
		if len(stamp.Layers) == 1 && len(targets) == 1 {
			targets = map[string]authoring.StampTarget{stamp.Layers[0].Name: {Node: "#" + sc.ID(h).String(), Map: tm}}
		} else {
			if len(stamp.Layers) != len(targets) {
				return fmt.Errorf("select one destination for each of the %d stamp layers", len(stamp.Layers))
			}
			for _, layer := range stamp.Layers {
				if _, ok := targets[layer.Name]; !ok {
					return fmt.Errorf("select destination layer %q", layer.Name)
				}
			}
		}
	}
	doc := a.ctx.Doc()
	a.pickNavigationLine(func(from, to mathx.Vec2) error {
		start, ok := grid.WorldToCell(world, from)
		end, ok2 := grid.WorldToCell(world, to)
		if !ok || !ok2 {
			return fmt.Errorf("invalid tilemap transform")
		}
		if capture {
			if a.ctx.CreateAsset == nil {
				return fmt.Errorf("project asset creation is unavailable")
			}
			s, err := authoring.CaptureStampLayers(context.Background(), targets, start, end)
			if err != nil {
				return err
			}
			data, err := json.MarshalIndent(s, "", "  ")
			if err != nil {
				return err
			}
			_, err = a.ctx.CreateAsset(file, data)
			return err
		}
		ops, err := authoring.StampOps(context.Background(), stamp, targets, end, tiles.TileTransform(transform))
		if err != nil || len(ops) == 0 {
			return err
		}
		return doc.History.Exec(commands.NewMutation(i18n.Tr("editor.navigation.stamp_place", "Place stamp in Scene View"), commands.EnvFor(sc), ops...))
	})
	a.sceneView.SetWorldLinePreview(func(from, to mathx.Vec2, _ bool) {
		start, ok := grid.WorldToCell(world, from)
		end, ok2 := grid.WorldToCell(world, to)
		if !ok || !ok2 {
			return
		}
		if capture {
			a.tileBrushOutline(grid, world, tiles.CellCoord{X: min(start.X, end.X), Y: min(start.Y, end.Y)}, tiles.CellCoord{X: max(start.X, end.X), Y: max(start.Y, end.Y)})
			return
		}
		for _, layer := range stamp.Layers {
			for _, c := range layer.Cells {
				pos, ok := authoring.StampPosition(end, c, tiles.TileTransform(transform))
				if ok {
					a.tileBrushOutline(grid, world, pos, pos)
				}
			}
		}
	})
	return nil
}
