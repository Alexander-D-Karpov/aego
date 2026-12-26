package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tiles/authoring"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
)

func tilesCommands() []*Command {
	return []*Command{
		{Name: "tiles.capture-stamp", Doc: "Capture a rectangle from a tile layer as a reusable stamp", Write: true,
			Args: []Arg{argFile, argNode, {Name: "layers", Type: "string", Doc: "JSON object mapping additional stamp layer names to source node paths"}, {Name: "stamp", Type: "string", Required: true}, {Name: "from-x", Type: "integer", Required: true}, {Name: "from-y", Type: "integer", Required: true}, {Name: "to-x", Type: "integer", Required: true}, {Name: "to-y", Type: "integer", Required: true}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "capture " + path.Base(a.Str("stamp")) }, Summary: changes}, Run: (*Session).tilesCaptureStamp},
		{Name: "tiles.place-stamp", Doc: "Place a stamp with explicit destination layers and a cell transform", Write: true,
			Args: []Arg{argFile, argNode, {Name: "stamp", Type: "string", Required: true}, {Name: "x", Type: "integer", Required: true}, {Name: "y", Type: "integer", Required: true}, {Name: "transform", Type: "integer", Doc: "D4 transform from 0 to 7"}, {Name: "layers", Type: "string", Doc: "JSON object mapping stamp layer names to scene node paths for a multi-layer stamp"}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "place " + path.Base(a.Str("stamp")) }, Summary: changes}, Run: (*Session).tilesPlaceStamp},
		{Name: "tiles.scatter-prefabs", Doc: "Place linked prefabs using a density field in an inclusive cell rectangle", Write: true,
			Args: []Arg{argFile, argNode, {Name: "prefab", Type: "string", Required: true, Doc: "prefab asset ID or project path"},
				{Name: "from-x", Type: "integer", Required: true}, {Name: "from-y", Type: "integer", Required: true},
				{Name: "to-x", Type: "integer", Required: true}, {Name: "to-y", Type: "integer", Required: true},
				{Name: "seed", Type: "string", Required: true, Doc: "signed 64-bit decimal seed"},
				{Name: "rate", Type: "string", Required: true, Doc: "density multiplier from 0 to 1"},
				{Name: "spacing", Type: "integer", Required: true, Doc: "minimum spacing in cells"}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "scatter prefabs in " + path.Base(a.Str("file")) }, Summary: changes}, Run: (*Session).tilesScatter},
		{Name: "tiles.import-ldtk-tileset", Doc: "Create an editable .aetileset from an LDtk atlas definition", Write: true,
			Args: []Arg{argFile, {Name: "map", Type: "string", Required: true, Doc: "project-relative .ldtk path"}, {Name: "uid", Type: "integer", Required: true, Doc: "source tileset definition UID"}},
			Look: Look{Icon: "file.tileset", Title: func(a Args) string { return "import LDtk tileset " + path.Base(a.Str("file")) }, Summary: changes}, Run: (*Session).tilesImportLDtkSet},
		{Name: "tiles.import-ldtk-layer", Doc: "Merge baked tiles and IntGrid values from an LDtk layer by IID. Preview changes and conflicts with --dry-run.", Write: true,
			Args: []Arg{argFile, argNode, {Name: "map", Type: "string", Required: true, Doc: "project-relative .ldtk path"}, {Name: "level-iid", Type: "string", Required: true, Doc: "LDtk level IID"}, {Name: "layer-iid", Type: "string", Required: true, Doc: "LDtk layer instance IID"}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "import LDtk layer into " + path.Base(a.Str("file")) }, Summary: changes}, Run: (*Session).tilesImportLDtkLayer},
		{Name: "tiles.import-tiled-tileset", Doc: "Create an editable .aetileset from a Tiled map source key", Write: true,
			Args: []Arg{argFile, {Name: "map", Type: "string", Required: true, Doc: "project-relative Tiled map path"}, {Name: "key", Type: "string", Required: true, Doc: "tilesetKeys entry from map preflight"}},
			Look: Look{Icon: "file.tileset", Title: func(a Args) string { return "import tileset " + path.Base(a.Str("file")) }, Summary: changes}, Run: (*Session).tilesImportTiledSet},
		{Name: "tiles.import-tiled-layer", Doc: "Merge cells from a Tiled layer into a Tilemap2D using saved or explicit TileSet mappings (Tiled local ID + 1). Preview conflicts with --dry-run.", Write: true,
			Args: []Arg{argFile, argNode, {Name: "map", Type: "string", Doc: "project-relative TMX or TMJ path", Required: true}, {Name: "layer-id", Type: "integer", Doc: "Tiled numeric tile layer ID", Required: true}, {Name: "mapping", Type: "string", Doc: "optional project-relative JSON file mapping Tiled source keys to .aetileset paths"}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "import Tiled layer into " + path.Base(a.Str("file")) }, Summary: changes}, Run: (*Session).tilesImportTiledLayer},
		{
			Name: "tiles.preflight-ldtk",
			Doc:  "Inspect an LDtk project, its external levels, entities and baked auto-layers",
			Args: []Arg{{Name: "file", Type: "string", Doc: "project-relative .ldtk path", Required: true, Pos: true}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "inspect LDtk project " + path.Base(a.Str("file")) }, Summary: count},
			Run:  (*Session).tilesPreflightLDtk,
		},
		{
			Name: "tiles.preflight-tiled",
			Doc:  "Inspect a project TMX or TMJ map, its external tilesets, layer bounds and import diagnostics",
			Args: []Arg{{Name: "file", Type: "string", Doc: "project-relative Tiled map path", Required: true, Pos: true}},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "inspect Tiled map " + path.Base(a.Str("file")) }, Summary: count},
			Run:  (*Session).tilesPreflightTiled,
		},
		{
			Name:  "tiles.create-tileset",
			Doc:   "Create a new .aetileset source asset under assets/",
			Write: true,
			Args: []Arg{
				{Name: "file", Type: "string", Doc: "new assets/*.aetileset path", Required: true, Pos: true},
				{Name: "tile-width", Type: "integer", Doc: "tile width in pixels, default 16"},
				{Name: "tile-height", Type: "integer", Doc: "tile height in pixels, default 16"},
			},
			Look: Look{Icon: "file.tileset", Title: func(a Args) string { return "create tileset " + path.Base(a.Str("file")) }, Summary: changes},
			Run:  (*Session).tilesCreateTileSet,
		},
		{
			Name:  "tiles.set-cell",
			Doc:   "Paint or clear a cell (x, y) on a node's Tilemap2D component as one Undo step",
			Write: true,
			Args: []Arg{
				argFile, argNode,
				{Name: "x", Type: "integer", Doc: "cell X coordinate", Required: true, Pos: true},
				{Name: "y", Type: "integer", Doc: "cell Y coordinate", Required: true, Pos: true},
				{Name: "tile", Type: "integer", Doc: "TileID (0 clears the cell)", Required: true, Pos: true},
				{Name: "alt", Type: "integer", Doc: "AlternativeID, default 0"},
				{Name: "transform", Type: "integer", Doc: "TileTransform bitmask (0..7), default 0"},
			},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "paint tile in " + path.Base(a.Str("file")) }, Summary: changes},
			Run:  (*Session).tilesSetCell,
		},
		{
			Name:  "tiles.paint-terrain",
			Doc:   "Paint an IntGrid line and regenerate its terrain tiles as one Undo step",
			Write: true,
			Args: []Arg{
				argFile, argNode,
				{Name: "from-x", Type: "integer", Doc: "first cell X", Required: true},
				{Name: "from-y", Type: "integer", Doc: "first cell Y", Required: true},
				{Name: "to-x", Type: "integer", Doc: "last cell X", Required: true},
				{Name: "to-y", Type: "integer", Doc: "last cell Y", Required: true},
				{Name: "value", Type: "integer", Doc: "IntGrid value (0 erases)", Required: true},
			},
			Look: Look{Icon: "tiles.tilemap", Title: func(a Args) string { return "paint terrain in " + path.Base(a.Str("file")) }, Summary: changes},
			Run:  (*Session).tilesPaintTerrain,
		},
		{
			Name: "tiles.query-mesh", Doc: "Find a world-space route across the polygons in a NavMesh group",
			Args: []Arg{argFile, argNode,
				{Name: "from-x", Type: "string", Doc: "world start X", Required: true},
				{Name: "from-y", Type: "string", Doc: "world start Y", Required: true},
				{Name: "to-x", Type: "string", Doc: "world goal X", Required: true},
				{Name: "to-y", Type: "string", Doc: "world goal Y", Required: true},
				{Name: "radius", Type: "string", Doc: "world clearance radius, default 0.4"},
			},
			Look: Look{Icon: "tiles.path", Title: func(a Args) string { return "query mesh in " + path.Base(a.Str("file")) }, Summary: count},
			Run:  (*Session).tilesQueryMesh,
		},
		{
			Name: "tiles.query-path",
			Doc:  "Run a bounded A* path query on a node's Tilemap2D / NavGrid2D",
			Args: []Arg{
				argFile, argNode,
				{Name: "from-x", Type: "integer", Doc: "start cell X", Required: true},
				{Name: "from-y", Type: "integer", Doc: "start cell Y", Required: true},
				{Name: "to-x", Type: "integer", Doc: "goal cell X", Required: true},
				{Name: "to-y", Type: "integer", Doc: "goal cell Y", Required: true},
				{Name: "radius", Type: "string", Doc: "agent clearance radius in world units, default 0.4"},
				{Name: "mask", Type: "integer", Doc: "navigation tag mask (0..4294967295), default all tags"},
			},
			Look: Look{Icon: "tiles.path", Title: func(a Args) string { return "query path in " + path.Base(a.Str("file")) }, Summary: count},
			Run:  (*Session).tilesQueryPath,
		},
		{
			Name:  "tiles.generate",
			Doc:   "Deterministically generate a cellular cave region into a node's Tilemap2D",
			Write: true,
			Args: []Arg{
				argFile, argNode,
				{Name: "seed", Type: "integer", Doc: "world seed, default 1"},
				{Name: "width", Type: "integer", Doc: "region width in cells, default 32"},
				{Name: "height", Type: "integer", Doc: "region height in cells, default 32"},
				{Name: "wall-tile", Type: "integer", Doc: "TileID to place on generated wall cells, default 1"},
			},
			Look: Look{Icon: "tiles.generate", Title: func(a Args) string { return "generate level in " + path.Base(a.Str("file")) }, Summary: changes},
			Run:  (*Session).tilesGenerate,
		},
	}
}

func (s *Session) tilesCreateTileSet(a Args) (*Output, error) {
	rel, err := s.rel(a.Str("file"))
	if err != nil {
		return nil, err
	}
	if path.Ext(rel) != ".aetileset" || !strings.HasPrefix(rel, "assets/") {
		return nil, errs.New(errs.VFSBadPath, "create under assets/ with extension .aetileset")
	}
	tw, err := a.Int("tile-width", 16)
	if err != nil {
		return nil, err
	}
	th, err := a.Int("tile-height", 16)
	if err != nil {
		return nil, err
	}
	if tw < 1 || tw > 4096 || th < 1 || th > 4096 {
		return nil, fmt.Errorf("tile dimensions must be in 1..4096")
	}
	doc := asset.NewTileSetDoc(int32(tw), int32(th))
	src := asset.MarshalTileSet(doc)
	return s.createMaterialSource(a, ".aetileset", src)
}

func (s *Session) tilesSetCell(a Args) (*Output, error) {
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	h, err := doc.Node(a.Str("node"))
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("node %s has no Tilemap2D component", a.Str("node"))
	}
	x, err := a.Int("x", 0)
	if err != nil {
		return nil, err
	}
	y, err := a.Int("y", 0)
	if err != nil {
		return nil, err
	}
	tid, err := a.Int("tile", 0)
	if err != nil {
		return nil, err
	}
	alt, err := a.Int("alt", 0)
	if err != nil {
		return nil, err
	}
	tr, err := a.Int("transform", 0)
	if err != nil {
		return nil, err
	}
	if int64(x) < math.MinInt32 || int64(x) > math.MaxInt32 || int64(y) < math.MinInt32 || int64(y) > math.MaxInt32 || tid < 0 || uint64(tid) > math.MaxUint32 || alt < 0 || alt > math.MaxUint16 || tr < 0 || tr > 7 || (tid > 0 && tm.Tileset.ID.IsZero()) {
		return nil, fmt.Errorf("invalid cell coordinates or tile reference")
	}
	layer, err := tm.EditableLayerCopy()
	if err != nil {
		return nil, err
	}
	var cv tiles.CellValue
	if tid > 0 {
		cv = tiles.CellValue{
			Ref: tiles.TileRef{
				Tileset:     tm.Tileset.ID,
				Tile:        asset.TileID(tid),
				Alternative: asset.AlternativeID(alt),
			},
			Transform: tiles.TileTransform(tr) & tiles.TransformMask,
		}
	}
	layer.SetCell(tiles.CellCoord{X: int32(x), Y: int32(y)}, cv)
	encoded := tiles.EncodeLayerChunks(layer)
	op := mutate.TilemapChunkSet(a.Str("node"), tiles.NameTilemap+".chunkData", encoded)
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Paint Tile", Ops: []mutate.Op{op}})
}

func tileLineEndpoints(a Args) (tiles.CellCoord, tiles.CellCoord, error) {
	var coords [4]int32
	for i, key := range []string{"from-x", "from-y", "to-x", "to-y"} {
		n, err := strconv.ParseInt(a.Str(key), 10, 32)
		if err != nil {
			return tiles.CellCoord{}, tiles.CellCoord{}, fmt.Errorf("invalid %s: %w", key, err)
		}
		coords[i] = int32(n)
	}
	return tiles.CellCoord{X: coords[0], Y: coords[1]}, tiles.CellCoord{X: coords[2], Y: coords[3]}, nil
}

func (s *Session) tilesPaintTerrain(a Args) (*Output, error) {
	from, to, err := tileLineEndpoints(a)
	if err != nil {
		return nil, err
	}
	value, err := strconv.ParseInt(a.Str("value"), 10, 32)
	if err != nil {
		return nil, fmt.Errorf("invalid IntGrid value: %w", err)
	}
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	ref := a.Str("node")
	h, err := doc.Node(ref)
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("node %s has no Tilemap2D component", ref)
	}
	data, bake, err := tiles.PrepareTerrainLine(tm, from, to, int32(value))
	if err != nil {
		return nil, err
	}
	if data == tm.IntGridData && tm.ChunkData == bake.Chunks && tm.TerrainBakeData == bake.Ownership {
		return &Output{DryRun: a.Bool("dry-run")}, nil
	}
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Paint Terrain", Ops: []mutate.Op{
		mutate.SetValue(ref, tiles.NameTilemap+".intGridData", aetext.String(data)),
		mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", bake.Chunks),
		mutate.SetValue(ref, tiles.NameTilemap+".terrainBakeData", aetext.String(bake.Ownership)),
	}})
}

func (s *Session) tilesQueryMesh(a Args) (*Output, error) {
	_, _, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	h, err := doc.Node(a.Str("node"))
	if err != nil {
		return nil, err
	}
	p := tiles.DefaultQueryProfile()
	var points [4]float32
	for i, name := range []string{"from-x", "from-y", "to-x", "to-y", "radius"} {
		if name == "radius" && !a.Has(name) {
			continue
		}
		v, err := strconv.ParseFloat(a.Str(name), 32)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("%s must be finite", name)
		}
		if name == "radius" {
			p.AgentRadius = float32(v)
		} else {
			points[i] = float32(v)
		}
	}
	mesh, err := tiles.BakeSceneNavMesh(doc.Scene, h, p.AgentRadius)
	if err != nil {
		return nil, err
	}
	res := mesh.QueryPath(mathx.V2(points[0], points[1]), mathx.V2(points[2], points[3]), p, nil)
	return &Output{Value: map[string]any{"status": res.Status.String(), "reason": res.Reason, "waypoints": res.Waypoints,
		"totalCost": res.TotalCost, "expansions": res.Expansions, "sourceRevision": strconv.FormatUint(res.SourceRevision, 10), "sourceHash": fmt.Sprintf("%x", mesh.SourceHash)}}, nil
}

func (s *Session) tilesQueryPath(a Args) (*Output, error) {
	_, _, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	h, err := doc.Node(a.Str("node"))
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("node %s has no Tilemap2D component", a.Str("node"))
	}
	from, to, err := tileLineEndpoints(a)
	if err != nil {
		return nil, err
	}
	fx, fy, tx, ty := from.X, from.Y, to.X, to.Y
	layer, err := tm.LayerStateChecked()
	if err != nil {
		return nil, err
	}
	bounds, ok := layer.Bounds()
	if !ok {
		bounds = tiles.CellRect{MinX: min(fx, tx), MinY: min(fy, ty), MaxX: max(fx, tx), MaxY: max(fy, ty)}
	}
	world := doc.Scene.World(h)
	nav, ok := tiles.NewResolvedTileNavigation(layer, bounds, world, doc.Scene.Resolver())
	if !ok {
		return nil, fmt.Errorf("tilemap transform is singular")
	}
	start := layer.Grid.CellCenterLocal(tiles.CellCoord{X: int32(fx), Y: int32(fy)})
	goal := layer.Grid.CellCenterLocal(tiles.CellCoord{X: int32(tx), Y: int32(ty)})
	profile := tiles.DefaultQueryProfile()
	if a.Has("radius") {
		r, err := strconv.ParseFloat(a.Str("radius"), 32)
		if err != nil || math.IsNaN(r) || r < 0 || r > 4 {
			return nil, fmt.Errorf("radius must be within 0..4")
		}
		profile.AgentRadius = float32(r)
	}
	if a.Has("mask") {
		mask, err := strconv.ParseUint(a.Str("mask"), 10, 32)
		if err != nil {
			return nil, fmt.Errorf("mask must be an unsigned 32-bit integer")
		}
		profile.Mask = uint32(mask)
	}
	res := nav.QueryPath(world.Apply(start), world.Apply(goal), profile, nil)
	return &Output{Value: map[string]any{
		"status":         res.Status.String(),
		"reason":         res.Reason,
		"waypoints":      res.Waypoints,
		"totalCost":      res.TotalCost,
		"expansions":     res.Expansions,
		"sourceRevision": res.SourceRevision,
	}}, nil
}

func (s *Session) tilesGenerate(a Args) (*Output, error) {
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	h, err := doc.Node(a.Str("node"))
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("node %s has no Tilemap2D component", a.Str("node"))
	}
	seed := int64(1)
	if a.Has("seed") {
		seed, err = strconv.ParseInt(a.Str("seed"), 10, 64)
		if err != nil {
			return nil, err
		}
	}
	w, err := a.Int("width", 32)
	if err != nil {
		return nil, err
	}
	hgt, err := a.Int("height", 32)
	if err != nil {
		return nil, err
	}
	tile, err := a.Int("wall-tile", 1)
	if err != nil || tile <= 0 || uint64(tile) > math.MaxUint32 {
		return nil, fmt.Errorf("invalid wall tile")
	}
	bake, err := tiles.PrepareOwnedCaveBake(context.Background(), tm, seed, w, hgt, asset.TileID(tile))
	if err != nil {
		return nil, err
	}
	ref := a.Str("node")
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Generate Level", Ops: []mutate.Op{
		mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", bake.Chunks),
		mutate.SetValue(ref, tiles.NameTilemap+".caveBakeData", aetext.String(bake.Ownership)),
	}})
}

func (s *Session) tilesPreflightTiled(a Args) (*Output, error) { return s.preflightMap(a, false) }
func (s *Session) tilesPreflightLDtk(a Args) (*Output, error)  { return s.preflightMap(a, true) }

func (s *Session) preflightMap(a Args, ldtk bool) (*Output, error) {
	rel, err := s.rel(a.Str("file"))
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Project.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var missing []string
	resolveImage := func(file string) ids.AssetID {
		id := s.tiledImage(file)
		if id.IsZero() {
			missing = append(missing, file)
			return ids.AssetID{}
		}
		return id
	}
	imageDiagnostics := func() []tiles.ImportDiagnostic {
		var diagnostics []tiles.ImportDiagnostic
		slices.Sort(missing)
		for _, file := range slices.Compact(missing) {
			diagnostics = append(diagnostics, tiles.ImportDiagnostic{Code: "TIL005", Warning: true, Message: "Unresolved image: " + file})
		}
		return diagnostics
	}
	if ldtk {
		m, err := tiles.ImportLDtkFile(root.FS(), rel, resolveImage)
		if err != nil {
			return nil, err
		}
		levels := make([]map[string]any, 0, len(m.Levels))
		diags := append(m.Diags, imageDiagnostics()...)
		for _, level := range m.Levels {
			diags = append(diags, level.Diags...)
			descriptions := make([]map[string]any, 0, len(level.SourceLayers))
			for _, iid := range slices.Sorted(maps.Keys(level.SourceLayers)) {
				src := level.SourceLayers[iid]
				descriptions = append(descriptions, map[string]any{"iid": iid, "name": src.Name, "kind": src.Kind, "tilesetUID": src.TilesetUID})
			}
			levels = append(levels, map[string]any{"worldIID": level.WorldIID, "worldName": level.WorldIdentifier, "iid": level.IID, "name": level.Identifier, "position": level.WorldPos, "layers": len(level.Layers), "sourceLayers": descriptions, "entities": len(level.Entities), "intGrids": len(level.IntGrids)})
		}
		return &Output{Files: m.Dependencies, Value: map[string]any{"levels": levels, "tilesets": len(m.Tilesets), "tilesetUIDs": slices.Sorted(maps.Keys(m.Tilesets)), "diagnostics": diags}, Text: fmt.Sprintf("%d levels, %d tilesets, %d diagnostics", len(levels), len(m.Tilesets), len(diags))}, nil
	}
	m, err := tiles.ImportTiledFile(root.FS(), rel, resolveImage)
	if err != nil {
		return nil, err
	}
	m.Diags = append(m.Diags, imageDiagnostics()...)
	layers := make([]map[string]any, 0, len(m.Layers))
	sourceIDs := make(map[*tiles.TilemapLayer]int, len(m.SourceLayers))
	for id, layer := range m.SourceLayers {
		sourceIDs[layer] = id
	}
	for _, layer := range m.Layers {
		entry := map[string]any{"sourceID": sourceIDs[layer], "name": layer.Name, "origin": layer.Grid.Origin, "visible": layer.Visible, "opacity": layer.Opacity, "tint": layer.Tint}
		if bounds, ok := layer.Bounds(); ok {
			entry["bounds"] = bounds
		}
		layers = append(layers, entry)
	}
	return &Output{Files: m.Dependencies, Value: map[string]any{"layers": layers, "tilesets": len(m.Tilesets), "tilesetKeys": m.TiledSourceKeys(), "objects": m.Objects, "diagnostics": m.Diags}, Text: fmt.Sprintf("%d layers, %d tilesets, %d objects, %d diagnostics", len(layers), len(m.Tilesets), len(m.Objects), len(m.Diags))}, nil
}

func (s *Session) tilesImportTiledLayer(a Args) (*Output, error) {
	source, err := s.rel(a.Str("map"))
	if err != nil {
		return nil, err
	}
	layerID, err := a.Int("layer-id", 0)
	if err != nil {
		return nil, err
	}
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	ref := a.Str("node")
	h, err := doc.Node(ref)
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("node %s has no Tilemap2D component", ref)
	}
	root, err := os.OpenRoot(s.Project.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	plan, err := tiles.ReadMappedTiledLayerImport(root.FS(), source, layerID, tm, sources{s.Pipeline}, a.Str("mapping"), s.Pipeline.Lookup)
	if err != nil {
		return nil, err
	}
	if plan.Objects != nil {
		return s.importMapObjects(a, rel, src, doc, h, plan.Objects)
	}
	if a.Bool("dry-run") {
		return &Output{DryRun: true, Value: plan.Diff}, nil
	}
	if plan.Diff.HasConflicts() {
		return nil, fmt.Errorf("%d Tiled conflicts; inspect the affected cells or properties with --dry-run", len(plan.Diff.Conflicts)+len(plan.Diff.PropertyConflicts))
	}
	if tm.TiledImportData == plan.Baseline && tm.ChunkData == plan.Chunks {
		return &Output{Value: plan.Diff}, nil
	}
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Import Tiled layer", Ops: authoring.TiledLayerOps(ref, plan)})
}

func (s *Session) tiledImage(file string) ids.AssetID {
	id, ok := s.Pipeline.Lookup(file)
	entry, found := s.Pipeline.Index().Lookup(id)
	if !ok || !found || entry.Missing || entry.Error != "" || (entry.Kind != asset.ArtTexture && entry.Kind != asset.ArtSpriteRegion && entry.Kind != asset.ArtAtlasPage) {
		return ids.AssetID{}
	}
	return id
}

func (s *Session) tilesImportTiledSet(a Args) (*Output, error) {
	source, err := s.rel(a.Str("map"))
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Project.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	m, err := tiles.ImportTiledFile(root.FS(), source, s.tiledImage)
	if err != nil {
		return nil, err
	}
	data, err := m.TileSetSource(a.Str("key"))
	if err != nil {
		return nil, err
	}
	out, err := s.createMaterialSource(a, ".aetileset", data)
	if err != nil {
		return nil, err
	}
	for _, d := range m.Diags {
		out.Notes = append(out.Notes, d.Code+" "+d.Message)
	}
	return out, nil
}

func (s *Session) tilesImportLDtkSet(a Args) (*Output, error) {
	uid, err := a.Int("uid", -1)
	if err != nil {
		return nil, err
	}
	source, err := s.rel(a.Str("map"))
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Project.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	project, err := tiles.ImportLDtkFile(root.FS(), source, s.tiledImage)
	if err != nil {
		return nil, err
	}
	data, err := project.TileSetSource(uid)
	if err != nil {
		return nil, err
	}
	return s.createMaterialSource(a, ".aetileset", data)
}

func (s *Session) tilesImportLDtkLayer(a Args) (*Output, error) {
	source, err := s.rel(a.Str("map"))
	if err != nil {
		return nil, err
	}
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	ref := a.Str("node")
	h, err := doc.Node(ref)
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("node %s has no Tilemap2D", ref)
	}
	root, err := os.OpenRoot(s.Project.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	plan, err := tiles.ReadLDtkLayerImport(root.FS(), source, a.Str("level-iid"), a.Str("layer-iid"), tm, sources{s.Pipeline})
	if err != nil {
		return nil, err
	}
	if plan.Objects != nil {
		return s.importMapObjects(a, rel, src, doc, h, plan.Objects)
	}
	out := &Output{Value: map[string]any{"visual": plan.Visual, "intGridEdits": plan.GridEdits, "intGridConflicts": plan.GridConflicts, "diagnostics": plan.Diagnostics}}
	if a.Bool("dry-run") {
		out.DryRun = true
		return out, nil
	}
	if plan.HasConflicts() {
		return nil, fmt.Errorf("LDtk layer has conflicting local edits; inspect the cells with --dry-run")
	}
	if plan.Baseline == tm.LDtkImportData && plan.Chunks == tm.ChunkData && plan.IntGrid == tm.IntGridData {
		return out, nil
	}
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Import LDtk layer", Ops: authoring.LDtkLayerOps(ref, plan)})
}

func (s *Session) importMapObjects(a Args, rel string, src []byte, doc *mutate.Document, h scene.NodeHandle, source *tiles.ObjectLayerSource) (*Output, error) {
	plan, err := authoring.PrepareObjects(doc.Scene, h, source)
	if err != nil {
		return nil, err
	}
	if a.Bool("dry-run") {
		return &Output{DryRun: true, Value: plan}, nil
	}
	if len(plan.Conflicts) > 0 {
		return nil, fmt.Errorf("source objects conflict with local edits: %v", plan.Conflicts)
	}
	if len(plan.Ops) == 0 {
		return &Output{Value: plan}, nil
	}
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Import level objects", Ops: plan.Ops})
}

func (s *Session) tilesScatter(a Args) (*Output, error) {
	from, to, err := tileLineEndpoints(a)
	if err != nil {
		return nil, err
	}
	seed, err := strconv.ParseInt(a.Str("seed"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid scatter seed: %w", err)
	}
	rate, err := strconv.ParseFloat(a.Str("rate"), 32)
	if err != nil {
		return nil, fmt.Errorf("invalid scatter density: %w", err)
	}
	spacing, err := strconv.ParseInt(a.Str("spacing"), 10, 32)
	if err != nil {
		return nil, fmt.Errorf("invalid scatter spacing: %w", err)
	}
	prefab, err := s.asset(a.Str("prefab"))
	if err != nil {
		return nil, err
	}
	if _, err := s.Library.Template(prefab); err != nil {
		return nil, err
	}
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	h, err := doc.Node(a.Str("node"))
	if err != nil {
		return nil, err
	}
	area := tiles.CellRect{MinX: min(from.X, to.X), MinY: min(from.Y, to.Y), MaxX: max(from.X, to.X), MaxY: max(from.Y, to.Y)}
	ops, err := authoring.ScatterOps(context.Background(), doc.Scene, h, prefab, area, seed, float32(rate), int32(spacing))
	if err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return &Output{DryRun: a.Bool("dry-run")}, nil
	}
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Scatter prefabs", Ops: ops})
}

func (s *Session) tilesCaptureStamp(a Args) (*Output, error) {
	from, to, err := tileLineEndpoints(a)
	if err != nil {
		return nil, err
	}
	_, _, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	h, err := doc.Node(a.Str("node"))
	if err != nil {
		return nil, err
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if !ok {
		return nil, fmt.Errorf("expected a Tilemap2D layer")
	}
	targets := map[string]authoring.StampTarget{doc.Scene.Name(h): {Node: a.Str("node"), Map: tm}}
	if extra := a.Str("layers"); extra != "" {
		var paths map[string]string
		if len(extra) > 65536 {
			return nil, fmt.Errorf("stamp layer mapping exceeds 64 KiB")
		}
		if err := json.Unmarshal([]byte(extra), &paths); err != nil {
			return nil, err
		}
		for name, path := range paths {
			node, err := doc.Node(path)
			if err != nil {
				return nil, err
			}
			layer, ok := scene.Get[tiles.Tilemap2D](doc.Scene, node)
			if !ok {
				return nil, fmt.Errorf("expected Tilemap2D on %s", path)
			}
			if _, used := targets[name]; used {
				return nil, fmt.Errorf("duplicate stamp layer %q", name)
			}
			if layer.GridSpec().WithDefaults() != tm.GridSpec().WithDefaults() || doc.Scene.World(node) != doc.Scene.World(h) {
				return nil, fmt.Errorf("stamp layers must use the same world grid")
			}
			targets[name] = authoring.StampTarget{Node: path, Map: layer}
		}
	}
	stamp, err := authoring.CaptureStampLayers(context.Background(), targets, from, to)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(stamp, "", "  ")
	if err != nil {
		return nil, err
	}
	dst := maps.Clone(a)
	dst["file"] = a.Str("stamp")
	return s.createMaterialSource(dst, ".aestamp", data)
}

func (s *Session) tilesPlaceStamp(a Args) (*Output, error) {
	file, err := s.rel(a.Str("stamp"))
	if err != nil {
		return nil, err
	}
	if path.Ext(file) != ".aestamp" {
		return nil, fmt.Errorf("expected a .aestamp file")
	}
	f, err := os.OpenInRoot(s.Project.Root, file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stamp, err := asset.ReadStamp(f)
	if err != nil {
		return nil, err
	}
	rel, src, doc, err := s.scene(a)
	if err != nil {
		return nil, err
	}
	if err := stamp.CheckTiles(sources{s.Pipeline}); err != nil {
		return nil, err
	}
	dest := map[string]string{}
	if mapping := a.Str("layers"); mapping != "" {
		if err := json.Unmarshal([]byte(mapping), &dest); err != nil {
			return nil, err
		}
	} else if len(stamp.Layers) == 1 {
		dest[stamp.Layers[0].Name] = a.Str("node")
	}
	if len(dest) != len(stamp.Layers) {
		return nil, fmt.Errorf("map each stamp layer to a scene node")
	}
	targets := make(map[string]authoring.StampTarget, len(dest))
	for _, layer := range stamp.Layers {
		node := dest[layer.Name]
		if node == "" {
			return nil, fmt.Errorf("missing destination for stamp layer %q", layer.Name)
		}
		h, err := doc.Node(node)
		if err != nil {
			return nil, err
		}
		tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, h)
		if !ok {
			return nil, fmt.Errorf("expected Tilemap2D on %s", node)
		}
		targets[layer.Name] = authoring.StampTarget{Node: node, Map: tm}
	}
	x, err := strconv.ParseInt(a.Str("x"), 10, 32)
	if err != nil {
		return nil, err
	}
	y, err := strconv.ParseInt(a.Str("y"), 10, 32)
	if err != nil {
		return nil, err
	}
	tr, err := a.Int("transform", 0)
	if err != nil || tr < 0 || tr > 7 {
		return nil, fmt.Errorf("expected stamp transform 0..7")
	}
	ops, err := authoring.StampOps(context.Background(), stamp, targets, tiles.CellCoord{X: int32(x), Y: int32(y)}, tiles.TileTransform(tr))
	if err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return &Output{DryRun: a.Bool("dry-run")}, nil
	}
	return s.applyDoc(a, rel, src, doc, mutate.Tx{Label: "Place stamp", Ops: ops})
}
