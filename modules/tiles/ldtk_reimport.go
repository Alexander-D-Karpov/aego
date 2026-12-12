package tiles

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"aego/asset"
	"aego/core/mathx"
)

type ldtkBaseline struct {
	Appearance *importAppearance `json:",omitempty"`
	ldtkOrigin
	Chunks, Grid string
}

type ldtkOrigin struct {
	Version                       int
	Project, Level, Layer, Target string
	HasTileset                    bool
	TilesetUID                    int
}

type LDtkGridChange struct {
	Cell                    CellCoord
	Previous, Source, Local int32
}

type LDtkLayerImport struct {
	Objects                   *ObjectLayerSource
	Visual                    ReimportDiff
	GridEdits, GridConflicts  []LDtkGridChange
	Chunks, IntGrid, Baseline string
	Diagnostics               []ImportDiagnostic
}

func (p *LDtkLayerImport) HasConflicts() bool {
	return p.Visual.HasConflicts() || len(p.GridConflicts) > 0
}

// ReadLDtkLayerImport stages visual cells and logical values together. The original IIDs
// survive layer renames and the destination TileSet supplies the permanent asset identity.
func ReadLDtkLayerImport(files fs.FS, project, levelIID, layerIID string, tm *Tilemap2D, assets asset.TileSetSource) (LDtkLayerImport, error) {
	var plan LDtkLayerImport
	if tm == nil || levelIID == "" || layerIID == "" {
		return plan, fmt.Errorf("select a destination and source level/layer IIDs")
	}
	m, err := ImportLDtkFile(files, project, nil)
	if err != nil {
		return plan, err
	}
	var level LDtkLevelResult
	var src *LDtkSourceLayer
	found := false
	for _, l := range m.Levels {
		if l.IID == levelIID {
			if found {
				return plan, fmt.Errorf("ambiguous level IID %q", levelIID)
			}
			found = true
			level = l
			src = l.SourceLayers[layerIID]
			plan.Diagnostics = l.Diags
		}
	}
	if src != nil && src.Kind == "Entities" {
		plan.Objects = ldtkObjects(src, level, project, layerIID)
		return plan, nil
	}
	if src == nil || (src.Kind != "IntGrid" && src.Kind != "AutoLayer" && src.Kind != "Tiles") {
		return plan, fmt.Errorf("missing tile or IntGrid layer %q in level %q", layerIID, levelIID)
	}
	if src.placementLoss != "" {
		return plan, fmt.Errorf("TIL005: %s", src.placementLoss)
	}
	baseline := ldtkBaseline{ldtkOrigin: ldtkOrigin{Version: 1, Project: project, Level: levelIID, Layer: layerIID}}
	if src.TilesetUID != nil {
		baseline.HasTileset = true
		baseline.TilesetUID = *src.TilesetUID
	}
	next := &TilemapLayer{}
	if src.Visual != nil {
		next = src.Visual
		if assets == nil || tm.Tileset.ID.IsZero() {
			return plan, fmt.Errorf("select a destination TileSet")
		}
		raw, ok := assets.TileSet(tm.Tileset.ID)
		if !ok {
			return plan, fmt.Errorf("destination TileSet unavailable")
		}
		target, err := asset.DecodeTileSet(raw)
		if err != nil {
			return plan, err
		}
		available := map[asset.TileID]bool{}
		for _, tile := range target.Tiles {
			available[tile.ID] = true
		}
		baseline.Target = tm.Tileset.ID.String()
		if len(next.chunks) > 4096 {
			return plan, fmt.Errorf("LDtk visual layer exceeds 4096 chunks")
		}
		for _, cc := range next.ChunkCoords(nil) {
			ch := next.Chunk(cc)
			for y := range ChunkSize {
				for x := range ChunkSize {
					v := ch.At(x, y)
					if v.IsEmpty() {
						continue
					}
					if !available[v.Ref.Tile] {
						return plan, fmt.Errorf("missing destination TileID %d", v.Ref.Tile)
					}
					v.Ref.Tileset = tm.Tileset.ID
					next.SetCell(CellFromChunk(cc, x, y), v)
				}
			}
		}
	}
	old := ldtkBaseline{}
	if tm.LDtkImportData != "" {
		if len(tm.LDtkImportData) > 16<<20 {
			return plan, fmt.Errorf("LDtk baseline exceeds 16 MiB")
		}
		if err := json.Unmarshal([]byte(tm.LDtkImportData), &old); err != nil {
			return plan, err
		}
		if old.ldtkOrigin != baseline.ldtkOrigin {
			return plan, fmt.Errorf("LDtk source identity, tileset or baseline version changed")
		}
	}
	prev := &TilemapLayer{}
	if err := DecodeLayerChunks(prev, old.Chunks); err != nil {
		return plan, err
	}
	local, err := tm.EditableLayerCopy()
	if err != nil {
		return plan, err
	}
	if err := checkMergeLayers(prev, next, local); err != nil {
		return plan, err
	}
	plan.Visual = ComputeReimportDiff(prev, next, local)
	baseline.Appearance, err = plan.Visual.mergeAppearance(old.Appearance, src.grid, src.visible, src.opacity, mathx.White, tm)
	if err != nil {
		return plan, err
	}
	previous, err := DecodeIntGridChecked(old.Grid)
	if err != nil {
		return plan, err
	}
	grid, err := tm.IntGridMapChecked()
	if err != nil {
		return plan, err
	}
	if len(previous) > 262144 || len(grid) > 262144 || len(src.IntGrid) > 262144 {
		return plan, fmt.Errorf("LDtk logical layer exceeds 262144 cells")
	}
	if EncodeIntGrid(grid) != tm.IntGridData {
		return plan, fmt.Errorf("commit pending IntGrid edits before importing")
	}
	changed := maps.Clone(previous)
	maps.Copy(changed, src.IntGrid)
	for _, c := range slices.SortedFunc(maps.Keys(changed), compareCellCoord) {
		edit := LDtkGridChange{c, previous[c], src.IntGrid[c], grid[c]}
		if edit.Previous == edit.Source || edit.Source == edit.Local {
			continue
		}
		if edit.Local != edit.Previous {
			plan.GridConflicts = append(plan.GridConflicts, edit)
		} else {
			plan.GridEdits = append(plan.GridEdits, edit)
		}
	}
	if plan.HasConflicts() {
		return plan, nil
	}
	for _, edits := range [][]CellEdit{plan.Visual.AddedCells, plan.Visual.UpdatedCells, plan.Visual.RemovedCells} {
		local.ApplyEdits(edits, false)
	}
	staged := maps.Clone(grid)
	for _, e := range plan.GridEdits {
		if e.Source == 0 {
			delete(staged, e.Cell)
		} else {
			staged[e.Cell] = e.Source
		}
	}
	plan.Chunks, plan.IntGrid = EncodeLayerChunks(local), EncodeIntGrid(staged)
	baseline.Chunks, baseline.Grid = EncodeLayerChunks(next), EncodeIntGrid(src.IntGrid)
	b, err := json.Marshal(baseline)
	if len(b) > 16<<20 {
		return LDtkLayerImport{}, fmt.Errorf("LDtk baseline exceeds 16 MiB")
	}
	plan.Baseline = string(b)
	return plan, err
}
