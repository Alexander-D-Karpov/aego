package tiles

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"aego/asset"
	"aego/core/ids"
	"aego/format/aetext"
)

// tiledLayerBaseline is stored with the tilemap so edits and their baseline
// move together through scene saves, Undo and Redo.
type tiledLayerBaseline struct {
	Appearance *importAppearance `json:",omitempty"`
	Version    int
	Map        string
	Layer      int
	SourceSet  string
	TargetSet  string
	Chunks     string
	Sets       map[string]string `json:",omitempty"`
}

type TiledLayerImport struct {
	Objects  *ObjectLayerSource
	Diff     ReimportDiff
	Chunks   string
	Baseline string
}

// ReadTiledLayerImport prepares the same cell merge for editor and command callers.
func ReadTiledLayerImport(files fs.FS, source string, layerID int, tm *Tilemap2D, assets asset.TileSetSource) (TiledLayerImport, error) {
	return ReadMappedTiledLayerImport(files, source, layerID, tm, assets, "", nil)
}

// ReadMappedTiledLayerImport resolves source keys to prepared assets. A mapping file is
// optional after the first import because the scene retains the destination asset IDs.
func ReadMappedTiledLayerImport(files fs.FS, source string, layerID int, tm *Tilemap2D, assets asset.TileSetSource, mappingFile string, lookup func(string) (ids.AssetID, bool)) (TiledLayerImport, error) {
	if tm == nil {
		return TiledLayerImport{}, fmt.Errorf("destination TileSet unavailable")
	}
	m, err := ImportTiledFile(files, source, nil)
	if err != nil {
		return TiledLayerImport{}, err
	}
	var explicit map[string]string
	if mappingFile != "" {
		if lookup == nil || !fs.ValidPath(mappingFile) {
			return TiledLayerImport{}, fmt.Errorf("invalid TileSet mapping file %q", mappingFile)
		}
		r := levelImportReader{files: files, remaining: 1 << 20}
		b, err := r.read(mappingFile)
		if err != nil {
			return TiledLayerImport{}, err
		}
		var paths map[string]string
		if err := json.Unmarshal(b, &paths); err != nil {
			return TiledLayerImport{}, fmt.Errorf("TileSet mapping: %w", err)
		}
		explicit = make(map[string]string, len(paths))
		for _, key := range slices.Sorted(maps.Keys(paths)) {
			file := paths[key]
			if !fs.ValidPath(file) || !strings.EqualFold(path.Ext(file), ".aetileset") {
				return TiledLayerImport{}, fmt.Errorf("invalid destination TileSet path %q", file)
			}
			id, ok := lookup(file)
			if !ok || id.IsZero() {
				return TiledLayerImport{}, fmt.Errorf("missing destination TileSet %q", file)
			}
			explicit[key] = id.String()
		}
	}
	if _, ok := m.ObjectLayers[layerID]; ok {
		objects, err := tiledObjects(m, source, layerID, tm, explicit, assets)
		return TiledLayerImport{Objects: objects}, err
	}
	if assets == nil {
		return TiledLayerImport{}, fmt.Errorf("destination TileSet unavailable")
	}
	return prepareTiledLayer(tm, m, source, layerID, explicit, func(id ids.AssetID) (*asset.TileSetDoc, error) {
		raw, ok := assets.TileSet(id)
		if !ok {
			return nil, fmt.Errorf("cannot load destination TileSet %s", id)
		}
		return asset.DecodeTileSet(raw)
	})
}

// PrepareTiledLayerImport imports a single source tileset into the destination's primary TileSet.
func PrepareTiledLayerImport(tm *Tilemap2D, target *asset.TileSetDoc, m *ImportedMap, source string, layerID int) (TiledLayerImport, error) {
	if target == nil || tm == nil {
		return TiledLayerImport{}, fmt.Errorf("destination TileSet unavailable")
	}
	return prepareTiledLayer(tm, m, source, layerID, nil, func(id ids.AssetID) (*asset.TileSetDoc, error) {
		if id != tm.Tileset.ID {
			return nil, fmt.Errorf("expected primary TileSet")
		}
		return target, nil
	})
}

// TiledSourceKeys returns the keys accepted in a TileSet mapping file.
func (m *ImportedMap) TiledSourceKeys() []string {
	keys := make([]string, 0, len(m.sourceSets))
	for _, s := range m.sourceSets {
		keys = append(keys, s.key)
	}
	slices.Sort(keys)
	return keys
}

func prepareTiledLayer(tm *Tilemap2D, m *ImportedMap, source string, layerID int, explicit map[string]string, load func(ids.AssetID) (*asset.TileSetDoc, error)) (TiledLayerImport, error) {
	var result TiledLayerImport
	if m == nil || source == "" || layerID < 1 {
		return result, fmt.Errorf("a source map and layer ID are required")
	}
	layer := m.SourceLayers[layerID]
	if layer == nil {
		return result, fmt.Errorf("source has no tile layer with ID %d", layerID)
	}
	if m.invalidCellGID {
		return result, fmt.Errorf("map contains unresolved tile GIDs")
	}
	baseline := tiledLayerBaseline{Version: 2, Map: source, Layer: layerID, Sets: map[string]string{}}
	prev := &TilemapLayer{}
	if tm.TiledImportData != "" {
		if len(tm.TiledImportData) > 16<<20 {
			return result, fmt.Errorf("saved Tiled baseline exceeds 16 MiB")
		}
		var saved tiledLayerBaseline
		if err := json.Unmarshal([]byte(tm.TiledImportData), &saved); err != nil {
			return result, fmt.Errorf("saved Tiled baseline: %w", err)
		}
		if saved.Map != source || saved.Layer != layerID {
			return result, fmt.Errorf("saved Tiled baseline belongs to another map or layer")
		}
		baseline.Appearance = saved.Appearance
		switch saved.Version {
		case 1:
			if saved.TargetSet != tm.Tileset.ID.String() {
				return result, fmt.Errorf("primary TileSet changed since the last import")
			}
			baseline.Sets[saved.SourceSet] = saved.TargetSet
		case 2:
			if len(saved.Sets) == 0 {
				return result, fmt.Errorf("empty Tiled baseline mapping")
			}
			baseline.Sets = saved.Sets
		default:
			return result, fmt.Errorf("unsupported Tiled baseline version %d", saved.Version)
		}
		if err := DecodeLayerChunks(prev, saved.Chunks); err != nil {
			return result, fmt.Errorf("saved Tiled baseline: %w", err)
		}
	}
	keys := m.TiledSourceKeys()
	if len(keys) == 0 {
		return result, fmt.Errorf("source map has no TileSet")
	}
	for k := range explicit {
		if _, ok := slices.BinarySearch(keys, k); !ok {
			return result, fmt.Errorf("unknown source TileSet key %q", k)
		}
	}
	destinations := map[string]ids.AssetID{}
	available := map[ids.AssetID]map[asset.TileID]bool{}
	for _, key := range keys {
		if _, ok := destinations[key]; ok {
			return result, fmt.Errorf("ambiguous Tiled source key %q", key)
		}
		value := baseline.Sets[key]
		if to, ok := explicit[key]; ok {
			if value != "" && value != to {
				return result, fmt.Errorf("destination for %q differs from saved mapping", key)
			}
			value = to
		}
		if value == "" && len(keys) == 1 && tm.TiledImportData == "" && explicit == nil {
			value = tm.Tileset.ID.String()
		}
		id, err := ids.ParseAssetID(value)
		if err != nil || id.IsZero() {
			return result, fmt.Errorf("select a TileSet mapping for %q", key)
		}
		destinations[key] = id
		baseline.Sets[key] = value
		if available[id] == nil {
			doc, err := load(id)
			if err != nil {
				return result, err
			}
			tiles := make(map[asset.TileID]bool, len(doc.Tiles))
			for _, t := range doc.Tiles {
				tiles[t.ID] = true
			}
			available[id] = tiles
		}
	}
	// Retain the original one-set representation for an unchanged primary mapping.
	if len(keys) == 1 && len(baseline.Sets) == 1 && destinations[keys[0]] == tm.Tileset.ID {
		baseline.Version, baseline.SourceSet, baseline.TargetSet = 1, keys[0], tm.Tileset.ID.String()
		baseline.Sets = nil
	}
	local, err := tm.EditableLayerCopy()
	if err != nil {
		return result, err
	}
	if err := checkMergeLayers(prev, layer, local); err != nil {
		return result, err
	}
	next := NewTilemapLayer(layer.Name, layer.Grid)
	for _, cc := range layer.ChunkCoords(nil) {
		ch := layer.Chunk(cc)
		for y := range ChunkSize {
			for x := range ChunkSize {
				v := ch.At(x, y)
				if v.IsEmpty() {
					continue
				}
				set := m.sourceSets[v.Ref.Tileset]
				dest := destinations[set.key]
				n, ok := set.localIDs[v.Ref.Tile]
				tile := asset.TileID(n + 1)
				if !ok || tile == 0 || !available[dest][tile] {
					return result, fmt.Errorf("local Tiled tile %d has no destination TileID %d", n, tile)
				}
				v.Ref.Tileset, v.Ref.Tile = dest, tile
				next.SetCell(CellFromChunk(cc, x, y), v)
			}
		}
	}
	result.Diff = ComputeReimportDiff(prev, next, local)
	baseline.Appearance, err = result.Diff.mergeAppearance(baseline.Appearance, layer.Grid, layer.Visible, layer.Opacity, layer.Tint, tm)
	if err != nil {
		return result, err
	}
	if result.Diff.HasConflicts() {
		return result, nil
	}
	for _, edits := range [][]CellEdit{result.Diff.AddedCells, result.Diff.UpdatedCells, result.Diff.RemovedCells} {
		local.ApplyEdits(edits, false)
	}
	result.Chunks = EncodeLayerChunks(local)
	baseline.Chunks = EncodeLayerChunks(next)
	b, err := json.Marshal(baseline)
	if len(b) > 16<<20 {
		return TiledLayerImport{}, fmt.Errorf("saved Tiled baseline exceeds 16 MiB")
	}
	result.Baseline = string(b)
	return result, err
}

// CollectTilemapDependencies records references encoded in occupied tilemap cells.
func CollectTilemapDependencies(n *aetext.Node, out map[ids.AssetID]bool) error {
	if n.Head == "component" && n.Label == NameTilemap {
		if v, ok := n.Field("chunkData"); ok {
			if v.Kind != aetext.VString {
				return fmt.Errorf("Tilemap2D.chunkData must be a string")
			}
			if err := asset.WalkTileChunks(v.Str, func(c asset.TileChunkView) {
				for i := range c.CellCount() {
					_, p, _ := c.Cell(i)
					id, _, _ := c.Ref(int(p) - 1)
					out[id] = true
				}
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
