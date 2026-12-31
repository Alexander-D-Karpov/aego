package tiles

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/tiles/internal/mapfile"
)

type LDtkEntity struct {
	LayerIID   string
	FieldTypes map[string]string
	IID        string
	Identifier string
	Position   mathx.Vec2
	Pivot      mathx.Vec2
	Size       mathx.Vec2
	Fields     map[string]any
	Refs       map[string]string // FieldIdentifier -> Target EntityIID
}

type LDtkSourceLayer struct {
	grid          GridSpec
	visible       bool
	opacity       float32
	placementLoss string
	Name          string
	Kind          string
	TilesetUID    *int
	Visual        *TilemapLayer
	IntGrid       map[CellCoord]int32
}

type LDtkLevelResult struct {
	SourceLayers    map[string]*LDtkSourceLayer
	WorldIID        string
	WorldIdentifier string
	IID             string
	Identifier      string
	WorldPos        mathx.Vec2
	Layers          []*TilemapLayer
	IntGrids        map[string]map[CellCoord]int32
	Entities        []LDtkEntity
	Diags           []ImportDiagnostic
}

type LDtkImportResult struct {
	tilesetImages map[int]string
	Dependencies  []string
	TilesetAssets map[int]ids.AssetID // LDtk definition UID to the TileSet used in imported cells.
	Tilesets      map[int]*asset.TileSetDoc
	Levels        []LDtkLevelResult
	Diags         []ImportDiagnostic
}

// TileSetSource returns an editable atlas using the same permanent tile IDs as layer import.
func (m *LDtkImportResult) TileSetSource(uid int) ([]byte, error) {
	doc := m.Tilesets[uid]
	if doc == nil {
		return nil, fmt.Errorf("unknown LDtk tileset UID %d", uid)
	}
	if ref := m.tilesetImages[uid]; ref != "" && len(doc.Sources) == 0 {
		return nil, fmt.Errorf("unresolved tileset image %q", ref)
	}
	if err := asset.ValidateTileSet(doc); err != nil {
		return nil, err
	}
	return asset.MarshalTileSet(doc), nil
}

type ldtkRootJSON struct {
	Worlds []ldtkWorldJSON `json:"worlds"`
	Defs   ldtkDefsJSON    `json:"defs"`
	Levels []ldtkLevelJSON `json:"levels"`
}

type ldtkWorldJSON struct {
	IID        string          `json:"iid"`
	Identifier string          `json:"identifier"`
	Levels     []ldtkLevelJSON `json:"levels"`
}

type ldtkDefsJSON struct {
	Tilesets []ldtkTilesetJSON `json:"tilesets"`
}

type ldtkTilesetJSON struct {
	UID          int    `json:"uid"`
	Identifier   string `json:"identifier"`
	RelPath      string `json:"relPath"`
	PxWid        int32  `json:"pxWid"`
	PxHei        int32  `json:"pxHei"`
	TileGridSize int32  `json:"tileGridSize"`
	Spacing      int32  `json:"spacing"`
	Padding      int32  `json:"padding"`
}

type ldtkLevelJSON struct {
	IID             string          `json:"iid"`
	Identifier      string          `json:"identifier"`
	WorldX          float32         `json:"worldX"`
	WorldY          float32         `json:"worldY"`
	ExternalRelPath string          `json:"externalRelPath"`
	LayerInstances  []ldtkLayerJSON `json:"layerInstances"`
}

type ldtkLayerJSON struct {
	IID              string           `json:"iid"`
	Identifier       string           `json:"__identifier"`
	LegacyIdentifier string           `json:"identifier"`
	Type             string           `json:"__type"`
	CWid             int32            `json:"__cWid"`
	CHei             int32            `json:"__cHei"`
	GridSize         int32            `json:"__gridSize"`
	Opacity          *float32         `json:"__opacity"`
	Visible          *bool            `json:"visible"`
	PxTotalOffsetX   float32          `json:"__pxTotalOffsetX"`
	PxTotalOffsetY   float32          `json:"__pxTotalOffsetY"`
	TilesetDefUID    *int             `json:"__tilesetDefUid"`
	IntGridCSV       []int32          `json:"intGridCsv"`
	AutoLayerTiles   []ldtkTileJSON   `json:"autoLayerTiles"`
	GridTiles        []ldtkTileJSON   `json:"gridTiles"`
	EntityInstances  []ldtkEntityJSON `json:"entityInstances"`
}

type ldtkTileJSON struct {
	Px  [2]int32 `json:"px"`
	Src [2]int32 `json:"src"`
	F   uint8    `json:"f"` // Bit 0 = FlipX, Bit 1 = FlipY
	T   uint32   `json:"t"`
}

type ldtkEntityJSON struct {
	IID            string          `json:"iid"`
	Identifier     string          `json:"__identifier"`
	Px             [2]float32      `json:"px"`
	Pivot          [2]float32      `json:"__pivot"`
	Width          float32         `json:"width"`
	Height         float32         `json:"height"`
	FieldInstances []ldtkFieldJSON `json:"fieldInstances"`
}

type ldtkFieldJSON struct {
	Identifier string `json:"__identifier"`
	Type       string `json:"__type"`
	Value      any    `json:"__value"`
}

// ImportLDtkFile reads a project and its external levels, resolving images relative to the project file.
func ImportLDtkFile(files fs.FS, name string, resolveImage func(string) ids.AssetID) (*LDtkImportResult, error) {
	if files == nil || !fs.ValidPath(name) || !strings.HasSuffix(strings.ToLower(name), ".ldtk") {
		return nil, fmt.Errorf("invalid LDtk project path %q", name)
	}
	inputs := mapfile.New(files, mapfile.DefaultLimit)
	raw, err := inputs.Read(name)
	if err != nil {
		return nil, err
	}
	deps := []string{name}
	readLevel := func(ref string) ([]byte, error) {
		path, err := mapfile.RelativePath(name, ref)
		if err != nil {
			return nil, err
		}
		deps = append(deps, path)
		return inputs.Read(path)
	}
	var imageErr error
	result, err := ImportLDtk(raw, readLevel, func(ref string) ids.AssetID {
		path, err := mapfile.RelativePath(name, ref)
		if err != nil {
			imageErr = err
			return ids.AssetID{}
		}
		deps = append(deps, path)
		if resolveImage == nil {
			return ids.AssetID{}
		}
		return resolveImage(path)
	})
	if err != nil {
		return nil, err
	}
	if imageErr != nil {
		return nil, imageErr
	}
	slices.Sort(deps)
	result.Dependencies = slices.Compact(deps)
	return result, nil
}

// ImportLDtk parses project and external levels, preserving IntGrid, baked auto-layers with diagnostics and entity references.
func ImportLDtk(projectBytes []byte, readExternal func(relPath string) ([]byte, error), resolveImage func(relPath string) ids.AssetID) (*LDtkImportResult, error) {
	var root ldtkRootJSON
	if err := json.Unmarshal(projectBytes, &root); err != nil {
		return nil, fmt.Errorf("ldtk json: %w", err)
	}
	res := &LDtkImportResult{
		Tilesets: map[int]*asset.TileSetDoc{}, tilesetImages: map[int]string{},
	}
	tsAssets := map[int]ids.AssetID{}

	for _, ts := range root.Defs.Tilesets {
		if _, exists := tsAssets[ts.UID]; exists {
			return nil, fmt.Errorf("ldtk duplicate tileset UID %d", ts.UID)
		}
		gs := ts.TileGridSize
		if gs <= 0 {
			gs = 16
		}
		doc := asset.NewTileSetDoc(gs, gs)
		tsID := ids.NewAssetID()
		var imgID ids.AssetID
		if resolveImage != nil && ts.RelPath != "" {
			imgID = resolveImage(ts.RelPath)
			if !imgID.IsZero() {
				doc.Sources = append(doc.Sources, imgID)
			}
		}
		if ts.Spacing < 0 || ts.Padding < 0 || ts.PxWid < 0 || ts.PxHei < 0 {
			return nil, fmt.Errorf("ldtk tileset %d has invalid atlas dimensions", ts.UID)
		}
		stride := int64(gs) + int64(ts.Spacing)
		cols64 := max(int64(1), (int64(ts.PxWid)-2*int64(ts.Padding)+int64(ts.Spacing))/stride)
		rows64 := max(int64(1), (int64(ts.PxHei)-2*int64(ts.Padding)+int64(ts.Spacing))/stride)
		if cols64*rows64 > asset.MaxTilesPerSet {
			return nil, fmt.Errorf("ldtk tileset %d exceeds the tile budget", ts.UID)
		}
		cols, total := int32(cols64), int32(cols64*rows64)
		for i := int32(0); i < total; i++ {
			tid := doc.NextTileID
			doc.NextTileID++
			col, row := i%cols, i/cols
			doc.Tiles = append(doc.Tiles, asset.TileDef{
				ID: tid,
				Base: asset.TileAlternative{
					Sprite: imgID,
					Region: [4]int32{
						ts.Padding + col*(gs+ts.Spacing),
						ts.Padding + row*(gs+ts.Spacing),
						gs, gs,
					},
					Terrain: asset.EmptyTerrainPeering(),
				},
			})
		}
		res.tilesetImages[ts.UID] = ts.RelPath
		res.Tilesets[ts.UID] = doc
		tsAssets[ts.UID] = tsID
	}

	res.TilesetAssets = tsAssets
	worlds := root.Worlds
	if len(root.Levels) > 0 {
		worlds = append([]ldtkWorldJSON{{Levels: root.Levels}}, worlds...)
	}
	for _, world := range worlds {
		for _, lvl := range world.Levels {
			if lvl.LayerInstances == nil && lvl.ExternalRelPath != "" {
				if readExternal == nil {
					return nil, fmt.Errorf("ldtk external level %s requires a reader", lvl.ExternalRelPath)
				}
				extBytes, err := readExternal(lvl.ExternalRelPath)
				if err != nil {
					return nil, fmt.Errorf("ldtk external level %s: %w", lvl.ExternalRelPath, err)
				}
				var extLvl ldtkLevelJSON
				if err := json.Unmarshal(extBytes, &extLvl); err != nil {
					return nil, fmt.Errorf("ldtk external level parse %s: %w", lvl.ExternalRelPath, err)
				}
				if extLvl.IID != "" && lvl.IID != "" && extLvl.IID != lvl.IID {
					return nil, fmt.Errorf("ldtk external level %s: expected iid %s, found %s", lvl.ExternalRelPath, lvl.IID, extLvl.IID)
				}
				if extLvl.LayerInstances == nil {
					return nil, fmt.Errorf("ldtk external level %s has no layerInstances", lvl.ExternalRelPath)
				}
				lvl.LayerInstances = extLvl.LayerInstances
			}

			lr := LDtkLevelResult{
				WorldIID: world.IID, WorldIdentifier: world.Identifier,
				IID:          lvl.IID,
				Identifier:   lvl.Identifier,
				WorldPos:     mathx.V2(lvl.WorldX, lvl.WorldY),
				IntGrids:     map[string]map[CellCoord]int32{},
				SourceLayers: map[string]*LDtkSourceLayer{},
			}

			for _, li := range lvl.LayerInstances {
				li.Identifier = firstNonEmpty(li.Identifier, li.LegacyIdentifier)
				gs := li.GridSize
				if gs <= 0 {
					gs = 16
				}
				source := &LDtkSourceLayer{Name: li.Identifier, Kind: li.Type, TilesetUID: li.TilesetDefUID}
				source.grid = GridSpec{Origin: mathx.V2(li.PxTotalOffsetX, li.PxTotalOffsetY), CellSize: mathx.V2(float32(gs), float32(gs))}
				source.visible = li.Visible == nil || *li.Visible
				source.opacity = 1
				if li.Opacity != nil {
					if !(*li.Opacity >= 0 && *li.Opacity <= 1) {
						return nil, fmt.Errorf("invalid opacity on LDtk layer %q", li.Identifier)
					}
					source.opacity = *li.Opacity
				}
				if li.IID != "" {
					if lr.SourceLayers[li.IID] != nil {
						return nil, fmt.Errorf("ldtk duplicate layer IID %q", li.IID)
					}
					lr.SourceLayers[li.IID] = source
				}
				if len(li.IntGridCSV) > 0 {
					if li.CWid < 1 || (li.CHei > 0 && int64(li.CWid)*int64(li.CHei) != int64(len(li.IntGridCSV))) {
						return nil, fmt.Errorf("ldtk layer %q has inconsistent IntGrid dimensions", li.Identifier)
					}
					ig := map[CellCoord]int32{}
					for idx, v := range li.IntGridCSV {
						if v != 0 {
							c := CellCoord{X: int32(idx) % li.CWid, Y: int32(idx) / li.CWid}
							ig[c] = v
						}
					}
					source.IntGrid = ig
					lr.IntGrids[li.Identifier] = ig
				}

				tiles := li.GridTiles
				if len(li.AutoLayerTiles) > 0 {
					tiles = append(tiles, li.AutoLayerTiles...)
					lr.Diags = append(lr.Diags, ImportDiagnostic{
						Code:    CodeLDtkBakedRules,
						Warning: true,
						Message: fmt.Sprintf("LDtk layer %q auto-layer rules are imported as baked visual tiles alongside the source IntGrid", li.Identifier),
					})
				}
				if len(tiles) > 0 && li.TilesetDefUID == nil {
					return nil, fmt.Errorf("ldtk layer %q has tiles without a tileset", li.Identifier)
				}
				if li.TilesetDefUID != nil {
					tsAsset, ok := tsAssets[*li.TilesetDefUID]
					if !ok {
						return nil, fmt.Errorf("ldtk layer %q refers to missing tileset UID %d", li.Identifier, *li.TilesetDefUID)
					}
					tl := NewTilemapLayer(li.Identifier, source.grid)
					tl.Visible, tl.Opacity = source.visible, source.opacity
					if id, err := ids.ParseNodeID(strings.ReplaceAll(li.IID, "-", "")); err == nil && !id.IsZero() {
						tl.ID = id
					}
					for _, t := range tiles {
						if uint64(t.T) >= uint64(len(res.Tilesets[*li.TilesetDefUID].Tiles)) {
							return nil, fmt.Errorf("ldtk layer %q tile %d is outside the atlas", li.Identifier, t.T)
						}
						var tr TileTransform
						if t.F&1 != 0 {
							tr |= TransformFlipH
						}
						if t.F&2 != 0 {
							tr |= TransformFlipV
						}
						cx := FloorDiv(t.Px[0], gs)
						cy := FloorDiv(t.Px[1], gs)
						cell := CellCoord{X: cx, Y: cy}
						if source.placementLoss == "" && (t.Px[0]%gs != 0 || t.Px[1]%gs != 0 || !tl.GetCell(cell).IsEmpty()) {
							source.placementLoss = fmt.Sprintf("LDtk layer %q has stacked or off-grid tiles at cell (%d, %d); these placements cannot be represented in a single tile layer", li.Identifier, cx, cy)
							lr.Diags = append(lr.Diags, ImportDiagnostic{Code: "TIL005", Warning: true, Message: source.placementLoss})
						}
						tl.SetCell(cell, CellValue{
							Ref:       TileRef{Tileset: tsAsset, Tile: asset.TileID(t.T + 1)},
							Transform: tr,
						})
					}
					source.Visual = tl
					lr.Layers = append(lr.Layers, tl)
				}

				for _, ent := range li.EntityInstances {
					e := LDtkEntity{
						LayerIID: li.IID, FieldTypes: map[string]string{},
						IID:        ent.IID,
						Identifier: ent.Identifier,
						Position:   mathx.V2(ent.Px[0], ent.Px[1]),
						Pivot:      mathx.V2(ent.Pivot[0], ent.Pivot[1]),
						Size:       mathx.V2(ent.Width, ent.Height),
						Fields:     map[string]any{},
						Refs:       map[string]string{},
					}
					for _, fi := range ent.FieldInstances {
						e.FieldTypes[fi.Identifier] = fi.Type
						if fi.Type == "EntityRef" {
							if m, ok := fi.Value.(map[string]any); ok {
								if targetIID, ok := m["entityIid"].(string); ok {
									e.Refs[fi.Identifier] = targetIID
								}
							}
						}
						e.Fields[fi.Identifier] = fi.Value
					}
					lr.Entities = append(lr.Entities, e)
				}
			}
			res.Levels = append(res.Levels, lr)
		}
	}
	return res, nil
}
