package tiles

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/tiles/internal/mapfile"
)

type ImportDiagnostic struct {
	Code    string
	Warning bool
	Message string
}

type ImportedObject struct {
	layerOffset   mathx.Vec2
	sourceTile    CellValue
	LayerID       int
	Tint          mathx.Color
	ID            int
	Name          string
	Type          string
	GID           uint32
	Transform     TileTransform
	Position      mathx.Vec2
	Size          mathx.Vec2
	Rotation      float32
	Polygon       []mathx.Vec2
	Polyline      []mathx.Vec2
	Point         bool
	Visible       bool
	Opacity       float32
	Properties    map[string]any
	PropertyTypes map[string]string
}

type ImportedMap struct {
	ObjectLayers   map[int]string
	SourceLayers   map[int]*TilemapLayer // Stable numeric layer IDs supplied by Tiled.
	sourceSets     map[ids.AssetID]tiledSourceSet
	invalidCellGID bool
	Dependencies   []string // Project-relative source paths when imported through ImportTiledFile.
	Projection     Projection
	TileWidth      int32
	TileHeight     int32
	Infinite       bool
	Tilesets       map[ids.AssetID]*asset.TileSetDoc
	Layers         []*TilemapLayer
	Objects        []ImportedObject
	Diags          []ImportDiagnostic
}

// TileSetSource serializes an editable TileSet using the same local-ID mapping as layer import.
func (m *ImportedMap) TileSetSource(key string) ([]byte, error) {
	var source *asset.TileSetDoc
	var mapping tiledSourceSet
	for id, s := range m.sourceSets {
		if s.key != key {
			continue
		}
		if source != nil {
			return nil, fmt.Errorf("ambiguous Tiled source key %q", key)
		}
		source, mapping = m.Tilesets[id], s
	}
	if source == nil {
		return nil, fmt.Errorf("unknown source TileSet key %q", key)
	}
	if mapping.missingImage != "" {
		return nil, fmt.Errorf("unresolved TileSet image %q", mapping.missingImage)
	}
	doc := *source
	doc.Tiles = slices.Clone(source.Tiles)
	for i := range doc.Tiles {
		tile := &doc.Tiles[i]
		tile.ID = asset.TileID(mapping.localIDs[tile.ID] + 1)
		tile.AnimFrames = slices.Clone(tile.AnimFrames)
		for j := range tile.AnimFrames {
			frame := &tile.AnimFrames[j]
			frame.Tile = asset.TileID(mapping.localIDs[frame.Tile] + 1)
		}
	}
	if err := asset.ValidateTileSet(&doc); err != nil {
		return nil, err
	}
	return asset.MarshalTileSet(&doc), nil
}

// Tiled JSON / XML structures
type tiledMapJSON struct {
	Orientation string             `json:"orientation"`
	Width       int32              `json:"width"`
	Height      int32              `json:"height"`
	TileWidth   int32              `json:"tilewidth"`
	TileHeight  int32              `json:"tileheight"`
	Infinite    bool               `json:"infinite"`
	HexSideLen  int                `json:"hexsidelength"`
	StaggerAxis string             `json:"staggeraxis"`
	Tilesets    []tiledTilesetJSON `json:"tilesets"`
	Layers      []tiledLayerJSON   `json:"layers"`
}

type tiledSourceSet struct {
	alignment    string
	missingImage string
	key          string
	localIDs     map[asset.TileID]uint32
}

type tiledTilesetJSON struct {
	ObjectAlignment string `json:"objectalignment"`
	projectPath     string
	FirstGID        uint32          `json:"firstgid"`
	Source          string          `json:"source"`
	Name            string          `json:"name"`
	TileWidth       int32           `json:"tilewidth"`
	TileHeight      int32           `json:"tileheight"`
	Margin          int32           `json:"margin"`
	Spacing         int32           `json:"spacing"`
	TileCount       int32           `json:"tilecount"`
	Columns         int32           `json:"columns"`
	Image           string          `json:"image"`
	ImageW          int32           `json:"imagewidth"`
	ImageH          int32           `json:"imageheight"`
	Tiles           []tiledTileJSON `json:"tiles"`
}

type tiledTileJSON struct {
	ID          uint32          `json:"id"`
	Type        string          `json:"type"`
	Class       string          `json:"class"`
	Probability float32         `json:"probability"`
	Image       string          `json:"image"`
	Animation   []tiledAnimJSON `json:"animation"`
	ObjectGroup *tiledLayerJSON `json:"objectgroup"`
}

type tiledAnimJSON struct {
	TileID   uint32 `json:"tileid"`
	Duration uint32 `json:"duration"`
}

type tiledLayerJSON struct {
	Tint        string            `json:"tintcolor"`
	ID          int               `json:"id"`
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Visible     *bool             `json:"visible"`
	Opacity     *float32          `json:"opacity"`
	OffsetX     float32           `json:"offsetx"`
	OffsetY     float32           `json:"offsety"`
	Width       int32             `json:"width"`
	Height      int32             `json:"height"`
	Encoding    string            `json:"encoding"`
	Compression string            `json:"compression"`
	Data        any               `json:"data"`
	Chunks      []tiledChunkJSON  `json:"chunks"`
	Layers      []tiledLayerJSON  `json:"layers"`
	Objects     []tiledObjectJSON `json:"objects"`
}

type tiledChunkJSON struct {
	X      int32 `json:"x"`
	Y      int32 `json:"y"`
	Width  int32 `json:"width"`
	Height int32 `json:"height"`
	Data   any   `json:"data"`
}

type tiledObjectJSON struct {
	Template   string           `json:"template" xml:"template,attr"`
	Visible    *bool            `json:"visible" xml:"visible,attr"`
	Properties []tiledProperty  `json:"properties" xml:"-"`
	ID         int              `json:"id" xml:"id,attr"`
	Name       string           `json:"name" xml:"name,attr"`
	Type       string           `json:"type" xml:"type,attr"`
	Class      string           `json:"class" xml:"class,attr"`
	GID        uint32           `json:"gid" xml:"gid,attr"`
	X          float32          `json:"x" xml:"x,attr"`
	Y          float32          `json:"y" xml:"y,attr"`
	Width      float32          `json:"width" xml:"width,attr"`
	Height     float32          `json:"height" xml:"height,attr"`
	Rotation   float32          `json:"rotation" xml:"rotation,attr"`
	Ellipse    bool             `json:"ellipse" xml:"-"`
	Point      bool             `json:"point" xml:"-"`
	Polygon    []tiledPointJSON `json:"polygon" xml:"-"`
	Polyline   []tiledPointJSON `json:"polyline" xml:"-"`
}

type tiledProperty struct {
	Name     string          `json:"name" xml:"name,attr"`
	Type     string          `json:"type" xml:"type,attr"`
	Value    json.RawMessage `json:"value" xml:"-"`
	XMLValue *string         `json:"-" xml:"value,attr"`
	Text     string          `json:"-" xml:",chardata"`
}

func (p tiledProperty) decode() (any, error) {
	kind := p.Type
	if p.Value != nil && (kind == "" || kind == "string" || kind == "file" || kind == "color") {
		var value string
		if err := json.Unmarshal(p.Value, &value); err != nil {
			return nil, err
		}
		return value, nil
	}
	v := p.Text
	if p.Value != nil {
		v = string(p.Value)
	} else if p.XMLValue != nil {
		v = *p.XMLValue
	}
	switch kind {
	case "", "string", "file", "color":
		return v, nil
	case "bool":
		return strconv.ParseBool(v)
	case "int", "object":
		return strconv.ParseInt(v, 10, 64)
	case "float":
		n, err := strconv.ParseFloat(v, 64)
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("expected finite float")
		}
		return n, err
	default:
		return nil, fmt.Errorf("unsupported Tiled property type %q", kind)
	}
}

type tiledPointJSON struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// ImportTiledJSON imports finite or infinite orthogonal/isometric maps and rejects hexagonal or staggered orientations.
func ImportTiledJSON(data []byte, resolveImage func(path string) ids.AssetID) (*ImportedMap, error) {
	var raw tiledMapJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("tiled json: %w", err)
	}
	return buildTiledMap(&raw, resolveImage)
}

// ImportTiledFile reads a TMX or TMJ map and its external tilesets from the project.
func ImportTiledFile(files fs.FS, name string, resolveImage func(string) ids.AssetID) (*ImportedMap, error) {
	if files == nil || !fs.ValidPath(name) {
		return nil, fmt.Errorf("TIL004: invalid project map path %q", name)
	}
	inputs := mapfile.New(files, mapfile.DefaultLimit)
	raw, err := inputs.Read(name)
	if err != nil {
		return nil, err
	}
	var m tiledMapJSON
	switch strings.ToLower(path.Ext(name)) {
	case ".tmx":
		if m, err = parseTMX(raw); err != nil {
			return nil, err
		}
	case ".tmj", ".json":
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("TIL004: unsupported map file %q", name)
	}
	deps := []string{name}
	for i := range m.Tilesets {
		ts := &m.Tilesets[i]
		source := name
		if ts.Source != "" {
			source, err = mapfile.RelativePath(name, ts.Source)
			if err != nil {
				return nil, err
			}
			deps = append(deps, source)
			raw, err := inputs.Read(source)
			if err != nil {
				return nil, fmt.Errorf("tileset %q: %w", source, err)
			}
			gid := ts.FirstGID
			var def tiledTilesetJSON
			switch strings.ToLower(path.Ext(source)) {
			case ".tsx":
				var x xmlTileset
				if err := xml.Unmarshal(raw, &x); err != nil {
					return nil, fmt.Errorf("tileset %q: %w", source, err)
				}
				def, err = x.definition()
				if err != nil {
					return nil, err
				}
			case ".tsj", ".json":
				if err := json.Unmarshal(raw, &def); err != nil {
					return nil, fmt.Errorf("tileset %q: %w", source, err)
				}
			default:
				return nil, fmt.Errorf("TIL004: unsupported tileset file %q", source)
			}
			def.projectPath = source
			def.FirstGID = gid
			*ts = def
		}
		if ts.Image != "" {
			if ts.Image, err = mapfile.RelativePath(source, ts.Image); err != nil {
				return nil, err
			}
		}
		if ts.Image != "" {
			deps = append(deps, ts.Image)
		}
		for j := range ts.Tiles {
			if ts.Tiles[j].Image != "" {
				if ts.Tiles[j].Image, err = mapfile.RelativePath(source, ts.Tiles[j].Image); err != nil {
					return nil, err
				}
				deps = append(deps, ts.Tiles[j].Image)
			}
		}
	}
	out, err := buildTiledMap(&m, resolveImage)
	if err != nil {
		return nil, err
	}
	slices.Sort(deps)
	out.Dependencies = slices.Compact(deps)
	return out, nil
}

func buildTiledMap(raw *tiledMapJSON, resolveImage func(string) ids.AssetID) (*ImportedMap, error) {
	var proj Projection
	switch strings.ToLower(raw.Orientation) {
	case "", "orthogonal":
		proj = ProjOrtho
	case "isometric":
		proj = ProjDiamondIso
	case "hexagonal", "staggered":
		return nil, fmt.Errorf("TIL004: Tiled orientation %q is unsupported (choose orthogonal or diamond isometric)", raw.Orientation)
	default:
		return nil, fmt.Errorf("TIL004: unknown Tiled orientation %q", raw.Orientation)
	}
	if raw.TileWidth <= 0 || raw.TileHeight <= 0 {
		return nil, fmt.Errorf("TIL004: invalid map tile dimensions %dx%d", raw.TileWidth, raw.TileHeight)
	}

	out := &ImportedMap{
		ObjectLayers: map[int]string{}, SourceLayers: map[int]*TilemapLayer{}, sourceSets: map[ids.AssetID]tiledSourceSet{},
		Projection: proj,
		TileWidth:  raw.TileWidth,
		TileHeight: raw.TileHeight,
		Infinite:   raw.Infinite,
		Tilesets:   map[ids.AssetID]*asset.TileSetDoc{},
	}

	type tsBinding struct {
		firstGID uint32
		assetID  ids.AssetID
		doc      *asset.TileSetDoc
		gidToID  map[uint32]asset.TileID
	}
	var bindings []tsBinding

	firstGIDs := map[uint32]bool{}
	for _, ts := range raw.Tilesets {
		if ts.FirstGID == 0 || ts.FirstGID > 0x0fffffff || firstGIDs[ts.FirstGID] {
			return nil, fmt.Errorf("TIL004: invalid or duplicate firstgid %d", ts.FirstGID)
		}
		firstGIDs[ts.FirstGID] = true
		if ts.Source != "" {
			return nil, fmt.Errorf("TIL004: external tileset %q requires a project filesystem (ImportTiledFile)", ts.Source)
		}
		tw, th := ts.TileWidth, ts.TileHeight
		if tw <= 0 {
			tw = raw.TileWidth
		}
		if th <= 0 {
			th = raw.TileHeight
		}
		doc := asset.NewTileSetDoc(tw, th)
		tsAssetID := ids.NewAssetID()
		var missingImage string
		var sheetID ids.AssetID
		if resolveImage != nil && ts.Image != "" {
			sheetID = resolveImage(ts.Image)
			if !sheetID.IsZero() {
				doc.Sources = append(doc.Sources, sheetID)
			}
		}

		if ts.Image != "" && sheetID.IsZero() {
			missingImage = ts.Image
		}
		gidMap := map[uint32]asset.TileID{}
		if ts.Margin < 0 || ts.Spacing < 0 || ts.Columns < 0 || ts.TileCount < 0 {
			return nil, fmt.Errorf("TIL004: invalid atlas dimensions for %q", ts.Name)
		}
		count := ts.TileCount
		if ts.Image == "" && ts.Columns == 0 && len(ts.Tiles) > 0 {
			count = 0 // Image collections can have sparse IDs.
		}
		if count <= 0 && ts.Columns > 0 && ts.ImageW > 0 && ts.ImageH > 0 {
			rows := (int64(ts.ImageH) - 2*int64(ts.Margin) + int64(ts.Spacing)) / (int64(th) + int64(ts.Spacing))
			n := int64(ts.Columns) * rows
			if n < 0 || n > math.MaxInt32 {
				return nil, fmt.Errorf("TIL004: invalid atlas tile count for %q", ts.Name)
			}
			count = int32(n)
		}
		if count > asset.MaxTilesPerSet || len(ts.Tiles) > asset.MaxTilesPerSet {
			return nil, fmt.Errorf("TIL004: tileset %q exceeds the tile budget", ts.Name)
		}
		if count > 0 && ts.Columns > 0 {
			lastX := int64(ts.Margin) + int64(min(count, ts.Columns)-1)*(int64(tw)+int64(ts.Spacing)) + int64(tw)
			lastY := int64(ts.Margin) + int64((count-1)/ts.Columns)*(int64(th)+int64(ts.Spacing)) + int64(th)
			if lastX > math.MaxInt32 || lastY > math.MaxInt32 {
				return nil, fmt.Errorf("TIL004: atlas regions overflow for %q", ts.Name)
			}
		}
		for localIdx := int32(0); localIdx < count; localIdx++ {
			tid := doc.NextTileID
			doc.NextTileID++
			gidMap[uint32(localIdx)] = tid
			var reg [4]int32
			if ts.Columns > 0 {
				col := localIdx % ts.Columns
				row := localIdx / ts.Columns
				reg = [4]int32{
					ts.Margin + col*(tw+ts.Spacing),
					ts.Margin + row*(th+ts.Spacing),
					tw, th,
				}
			}
			doc.Tiles = append(doc.Tiles, asset.TileDef{
				ID: tid,
				Base: asset.TileAlternative{
					Sprite:  sheetID,
					Region:  reg,
					Terrain: asset.EmptyTerrainPeering(),
				},
			})
		}
		seenIDs := make(map[uint32]bool, len(ts.Tiles))
		for _, extra := range ts.Tiles {
			if seenIDs[extra.ID] {
				return nil, fmt.Errorf("TIL004: tileset %q declares tile %d more than once", ts.Name, extra.ID)
			}
			seenIDs[extra.ID] = true
			if uint64(extra.ID)+uint64(ts.FirstGID) > 0x0fffffff {
				return nil, fmt.Errorf("TIL004: tile ID %d exceeds Tiled GID range", extra.ID)
			}
			if _, exists := gidMap[extra.ID]; !exists {
				if len(doc.Tiles) >= asset.MaxTilesPerSet {
					return nil, fmt.Errorf("TIL004: tileset %q exceeds the tile budget", ts.Name)
				}
				tid := doc.NextTileID
				doc.NextTileID++
				gidMap[extra.ID] = tid
				doc.Tiles = append(doc.Tiles, asset.TileDef{
					ID:   tid,
					Base: asset.TileAlternative{Sprite: sheetID, Terrain: asset.EmptyTerrainPeering()},
				})
			}
		}
		for _, extra := range ts.Tiles {
			// Fresh imports append dense AEGO IDs, independent of the sparse Tiled IDs.
			td := &doc.Tiles[gidMap[extra.ID]-1]
			if extra.Image != "" && resolveImage != nil {
				td.Base.Sprite = resolveImage(extra.Image)
			}
			if extra.Image != "" && (resolveImage == nil || td.Base.Sprite.IsZero()) {
				missingImage = extra.Image
			}
			if extra.Probability > 0 {
				td.Base.Weight = extra.Probability
			}
			if tag := firstNonEmpty(extra.Class, extra.Type); tag != "" {
				td.Base.Tags = append(td.Base.Tags, tag)
			}
			if group := extra.ObjectGroup; group != nil {
				for _, obj := range group.Objects {
					shape, err := tiledCollisionShape(obj, group.OffsetX, group.OffsetY)
					if err != nil {
						out.Diags = append(out.Diags, ImportDiagnostic{Code: "TIL005", Warning: true, Message: fmt.Sprintf("Tileset %q tile %d collision object %d: %v", ts.Name, extra.ID, obj.ID, err)})
						continue
					}
					td.Base.Colliders = append(td.Base.Colliders, shape)
				}
			}
			for _, af := range extra.Animation {
				if af.Duration == 0 {
					return nil, fmt.Errorf("TIL004: tileset %q tile %d contains a zero-duration frame", ts.Name, extra.ID)
				}
				targetID, ok := gidMap[af.TileID]
				if !ok {
					return nil, fmt.Errorf("TIL004: tileset %q tile %d references missing animation tile %d", ts.Name, extra.ID, af.TileID)
				}
				td.AnimFrames = append(td.AnimFrames, asset.TileAnimFrame{
					Tile:       targetID,
					DurationMS: af.Duration,
				})
			}
		}
		key := "embedded:" + ts.Name
		if ts.projectPath != "" {
			key = "external:" + ts.projectPath
		}
		localIDs := make(map[asset.TileID]uint32, len(gidMap))
		for local, tile := range gidMap {
			localIDs[tile] = local
		}
		out.sourceSets[tsAssetID] = tiledSourceSet{alignment: ts.ObjectAlignment, key: key, localIDs: localIDs, missingImage: missingImage}
		out.Tilesets[tsAssetID] = doc
		bindings = append(bindings, tsBinding{
			firstGID: ts.FirstGID,
			assetID:  tsAssetID,
			doc:      doc,
			gidToID:  gidMap,
		})
	}

	resolveGID := func(rawGID uint32) CellValue {
		clean, tr := DecodeTiledGID(rawGID)
		if clean == 0 {
			return CellValue{}
		}
		best := -1
		for i := range bindings {
			if bindings[i].firstGID <= clean && (best < 0 || bindings[i].firstGID > bindings[best].firstGID) {
				best = i
			}
		}
		if best < 0 {
			if !out.invalidCellGID {
				out.Diags = append(out.Diags, ImportDiagnostic{Code: "TIL005", Warning: true, Message: fmt.Sprintf("Unbound tile GID %d", clean)})
			}
			out.invalidCellGID = true
			return CellValue{}
		}
		b := &bindings[best]
		local := clean - b.firstGID
		tid, ok := b.gidToID[local]
		if !ok {
			if !out.invalidCellGID {
				out.Diags = append(out.Diags, ImportDiagnostic{Code: "TIL005", Warning: true, Message: fmt.Sprintf("Unknown tile GID %d", clean)})
			}
			out.invalidCellGID = true
			tid = asset.TileID(local + 1)
		}
		return CellValue{
			Ref:       TileRef{Tileset: b.assetID, Tile: tid},
			Transform: tr,
		}
	}

	remainingCells := int64(maxTiledLayerCells)
	remainingChunks := 1 << 14
	seenLayers := map[int]bool{}
	var walkLayers func(list []tiledLayerJSON, offset mathx.Vec2, visible bool, opacity float32, parentTint mathx.Color) error
	walkLayers = func(list []tiledLayerJSON, offset mathx.Vec2, visible bool, opacity float32, parentTint mathx.Color) error {
		for _, l := range list {
			if l.ID > 0 {
				if seenLayers[l.ID] {
					return fmt.Errorf("TIL004: duplicate source layer ID %d", l.ID)
				}
				seenLayers[l.ID] = true
			}
			layerOffset := offset.Add(mathx.V2(l.OffsetX, l.OffsetY))
			tint := parentTint
			if l.Tint != "" {
				c, err := tiledTint(l.Tint)
				if err != nil {
					return fmt.Errorf("layer %q: %w", l.Name, err)
				}
				tint = mathx.Color{R: tint.R * c.R, G: tint.G * c.G, B: tint.B * c.B, A: tint.A * c.A}
			}
			show := visible && (l.Visible == nil || *l.Visible)
			alpha := opacity
			if l.Opacity != nil {
				if !(*l.Opacity >= 0 && *l.Opacity <= 1) {
					return fmt.Errorf("TIL004: invalid opacity on Tiled layer %q", l.Name)
				}
				alpha *= *l.Opacity
			}
			switch l.Type {
			case "group":
				if err := walkLayers(l.Layers, layerOffset, show, alpha, tint); err != nil {
					return err
				}
			case "tilelayer":
				tl := NewTilemapLayer(l.Name, GridSpec{
					Origin:     layerOffset,
					CellSize:   mathx.V2(float32(raw.TileWidth), float32(raw.TileHeight)),
					Projection: proj,
				})
				tl.Visible, tl.Opacity, tl.Tint = show, alpha, tint
				chunks := l.Chunks
				if len(chunks) == 0 && l.Data != nil && !(raw.Infinite && l.Width == 0 && l.Height == 0) {
					chunks = []tiledChunkJSON{{Width: l.Width, Height: l.Height, Data: l.Data}}
				}
				for _, ch := range chunks {
					n := int64(ch.Width) * int64(ch.Height)
					if ch.Width <= 0 || ch.Height <= 0 || n > remainingCells ||
						int64(ch.X)+int64(ch.Width)-1 > math.MaxInt32 || int64(ch.Y)+int64(ch.Height)-1 > math.MaxInt32 {
						return fmt.Errorf("TIL004: invalid bounds for Tiled layer %q", l.Name)
					}
					remainingCells -= n
					gids, err := decodeTiledData(ch.Data, l.Encoding, l.Compression, int(n))
					if err != nil {
						return fmt.Errorf("layer %q: %w", l.Name, err)
					}
					if len(gids) != int(n) {
						return fmt.Errorf("TIL004: Tiled layer %q has %d cells, expected %d", l.Name, len(gids), n)
					}
					for i, g := range gids {
						if g != 0 {
							cell := CellCoord{X: ch.X + int32(i)%ch.Width, Y: ch.Y + int32(i)/ch.Width}
							v := resolveGID(g)
							if v.IsEmpty() {
								continue
							}
							cc, _, _ := SplitCell(cell)
							if tl.Chunk(cc) == nil {
								if remainingChunks == 0 {
									return fmt.Errorf("TIL004: map exceeds the sparse tile chunk budget")
								}
								remainingChunks--
							}
							tl.SetCell(cell, v)
						}
					}
				}
				if l.ID > 0 {
					if out.SourceLayers[l.ID] != nil {
						return fmt.Errorf("TIL004: duplicate tile layer ID %d", l.ID)
					}
					out.SourceLayers[l.ID] = tl
				}
				out.Layers = append(out.Layers, tl)
			case "objectgroup":
				if l.ID > 0 {
					out.ObjectLayers[l.ID] = l.Name
				}
				for _, obj := range l.Objects {
					if obj.Template != "" {
						out.Diags = append(out.Diags, ImportDiagnostic{Code: CodeImportLoss, Warning: true,
							Message: fmt.Sprintf("Object %d on layer %q references template %q. Only fields written on the instance are imported", obj.ID, l.Name, obj.Template)})
					}
					if obj.Ellipse {
						out.Diags = append(out.Diags, ImportDiagnostic{
							Code:    "TIL005",
							Warning: true,
							Message: fmt.Sprintf("Object %q (id=%d) is an ellipse; approximated as bounding box", obj.Name, obj.ID),
						})
					}
					cleanGID, tr := DecodeTiledGID(obj.GID)
					io := ImportedObject{
						layerOffset: layerOffset,
						sourceTile:  resolveGID(obj.GID),
						LayerID:     l.ID,
						Tint:        tint,
						ID:          obj.ID,
						Name:        obj.Name,
						Type:        firstNonEmpty(obj.Class, obj.Type),
						GID:         cleanGID,
						Transform:   tr,
						Position:    mathx.V2(obj.X, obj.Y).Add(layerOffset),
						Size:        mathx.V2(obj.Width, obj.Height),
						Rotation:    obj.Rotation,
						Point:       obj.Point,
						Visible:     show && (obj.Visible == nil || *obj.Visible), Opacity: alpha,
					}
					if len(obj.Properties) > 0 {
						io.Properties = make(map[string]any)
						io.PropertyTypes = make(map[string]string)
						for _, prop := range obj.Properties {
							value, err := prop.decode()
							if err != nil {
								out.Diags = append(out.Diags, ImportDiagnostic{Code: "TIL005", Warning: true, Message: fmt.Sprintf("object %d property %q: %v", obj.ID, prop.Name, err)})
								continue
							}
							io.Properties[prop.Name] = value
							io.PropertyTypes[prop.Name] = firstNonEmpty(prop.Type, "string")
						}
					}
					for _, p := range obj.Polygon {
						io.Polygon = append(io.Polygon, mathx.V2(p.X, p.Y))
					}
					for _, p := range obj.Polyline {
						io.Polyline = append(io.Polyline, mathx.V2(p.X, p.Y))
					}
					out.Objects = append(out.Objects, io)
				}
			case "imagelayer":
				out.Diags = append(out.Diags, ImportDiagnostic{
					Code:    "TIL005",
					Warning: true,
					Message: fmt.Sprintf("Image layer %q is not converted to a Tilemap2D; use SpriteRenderer", l.Name),
				})
			}
		}
		return nil
	}
	if err := walkLayers(raw.Layers, mathx.Vec2{}, true, 1, mathx.White); err != nil {
		return nil, err
	}
	return out, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

const maxTiledLayerCells = 16 << 20

func decodeTiledData(raw any, encoding, compression string, cells int) ([]uint32, error) {
	switch v := raw.(type) {
	case []uint32:
		return v, nil
	case []any:
		if len(v) != cells {
			return nil, fmt.Errorf("TIL004: expected %d GIDs, got %d", cells, len(v))
		}
		out := make([]uint32, len(v))
		for i, item := range v {
			num, ok := item.(float64)
			if !ok || num < 0 || num > math.MaxUint32 || math.Trunc(num) != num {
				return nil, fmt.Errorf("TIL004: invalid GID at cell %d", i)
			}
			out[i] = uint32(num)
		}
		return out, nil
	case string:
		s := strings.TrimSpace(v)
		if encoding == "csv" {
			parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t' })
			out := make([]uint32, 0, len(parts))
			for _, p := range parts {
				u, err := strconv.ParseUint(strings.TrimSpace(p), 10, 32)
				if err != nil {
					return nil, err
				}
				out = append(out, uint32(u))
			}
			return out, nil
		}
		if encoding == "base64" || encoding == "" {
			decoded, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return nil, err
			}
			var r io.Reader = bytes.NewReader(decoded)
			switch compression {
			case "", "none":
			case "zlib":
				zr, err := zlib.NewReader(r)
				if err != nil {
					return nil, err
				}
				defer zr.Close()
				r = zr
			case "gzip":
				gr, err := gzip.NewReader(r)
				if err != nil {
					return nil, err
				}
				defer gr.Close()
				r = gr
			default:
				return nil, fmt.Errorf("TIL005: unsupported Tiled compression %q", compression)
			}
			rawBytes, err := io.ReadAll(io.LimitReader(r, int64(cells)*4+1))
			if err != nil {
				return nil, err
			}
			if len(rawBytes)%4 != 0 {
				return nil, fmt.Errorf("TIL004: base64 tile payload length %d is not a multiple of 4", len(rawBytes))
			}
			out := make([]uint32, len(rawBytes)/4)
			for i := range out {
				out[i] = binary.LittleEndian.Uint32(rawBytes[i*4 : (i+1)*4])
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("TIL004: unsupported Tiled layer data encoding %q", encoding)
}

type xmlImage struct {
	Source string `xml:"source,attr"`
	Width  int32  `xml:"width,attr"`
	Height int32  `xml:"height,attr"`
}
type xmlFrame struct {
	TileID   uint32 `xml:"tileid,attr"`
	Duration uint32 `xml:"duration,attr"`
}
type xmlPoints struct {
	Points string `xml:"points,attr"`
}
type xmlObject struct {
	tiledObjectJSON
	Props    []tiledProperty `xml:"properties>property"`
	Point    *struct{}       `xml:"point"`
	Ellipse  *struct{}       `xml:"ellipse"`
	Polygon  *xmlPoints      `xml:"polygon"`
	Polyline *xmlPoints      `xml:"polyline"`
}

func (obj xmlObject) object() (tiledObjectJSON, error) {
	o := obj.tiledObjectJSON
	o.Properties = obj.Props
	o.Point, o.Ellipse = obj.Point != nil, obj.Ellipse != nil
	if obj.Polygon != nil {
		var err error
		if o.Polygon, err = parseTiledPoints(obj.Polygon.Points); err != nil {
			return tiledObjectJSON{}, fmt.Errorf("object %d: %w", o.ID, err)
		}
	}
	if obj.Polyline != nil {
		var err error
		if o.Polyline, err = parseTiledPoints(obj.Polyline.Points); err != nil {
			return tiledObjectJSON{}, fmt.Errorf("object %d: %w", o.ID, err)
		}
	}
	return o, nil
}

type xmlTileDef struct {
	Group *struct {
		OffsetX float32     `xml:"offsetx,attr"`
		OffsetY float32     `xml:"offsety,attr"`
		Objects []xmlObject `xml:"object"`
	} `xml:"objectgroup"`
	ID          uint32     `xml:"id,attr"`
	Type        string     `xml:"type,attr"`
	Class       string     `xml:"class,attr"`
	Probability float32    `xml:"probability,attr"`
	Image       xmlImage   `xml:"image"`
	Frames      []xmlFrame `xml:"animation>frame"`
}
type xmlTileset struct {
	ObjectAlignment string       `xml:"objectalignment,attr"`
	XMLName         xml.Name     `xml:"tileset"`
	Source          string       `xml:"source,attr"`
	Margin          int32        `xml:"margin,attr"`
	Spacing         int32        `xml:"spacing,attr"`
	Tiles           []xmlTileDef `xml:"tile"`
	FirstGID        uint32       `xml:"firstgid,attr"`
	Name            string       `xml:"name,attr"`
	TileWidth       int32        `xml:"tilewidth,attr"`
	TileHeight      int32        `xml:"tileheight,attr"`
	TileCount       int32        `xml:"tilecount,attr"`
	Columns         int32        `xml:"columns,attr"`
	Image           xmlImage     `xml:"image"`
}

func (ts xmlTileset) definition() (tiledTilesetJSON, error) {
	def := tiledTilesetJSON{
		ObjectAlignment: ts.ObjectAlignment,
		Margin:          ts.Margin,
		Spacing:         ts.Spacing,
		Source:          ts.Source,
		FirstGID:        ts.FirstGID,
		Name:            ts.Name,
		TileWidth:       ts.TileWidth,
		TileHeight:      ts.TileHeight,
		TileCount:       ts.TileCount,
		Columns:         ts.Columns,
		Image:           ts.Image.Source,
		ImageW:          ts.Image.Width,
		ImageH:          ts.Image.Height,
	}
	for _, t := range ts.Tiles {
		tile := tiledTileJSON{ID: t.ID, Type: t.Type, Class: t.Class, Probability: t.Probability, Image: t.Image.Source}
		if t.Group != nil {
			tile.ObjectGroup = &tiledLayerJSON{OffsetX: t.Group.OffsetX, OffsetY: t.Group.OffsetY}
			for _, obj := range t.Group.Objects {
				o, err := obj.object()
				if err != nil {
					return tiledTilesetJSON{}, err
				}
				tile.ObjectGroup.Objects = append(tile.ObjectGroup.Objects, o)
			}
		}
		for _, f := range t.Frames {
			tile.Animation = append(tile.Animation, tiledAnimJSON(f))
		}
		def.Tiles = append(def.Tiles, tile)
	}
	return def, nil
}

// ImportTiledTMX parses XML .tmx maps and converts them through the same canonical Tiled pipeline.
func ImportTiledTMX(xmlBytes []byte, resolveImage func(path string) ids.AssetID) (*ImportedMap, error) {
	m, err := parseTMX(xmlBytes)
	if err != nil {
		return nil, err
	}
	return buildTiledMap(&m, resolveImage)
}

func parseTMX(xmlBytes []byte) (tiledMapJSON, error) {
	type xmlTile struct {
		GID uint32 `xml:"gid,attr"`
	}
	type xmlChunk struct {
		X       int32     `xml:"x,attr"`
		Y       int32     `xml:"y,attr"`
		Width   int32     `xml:"width,attr"`
		Height  int32     `xml:"height,attr"`
		Content string    `xml:",chardata"`
		Tiles   []xmlTile `xml:"tile"`
	}
	type xmlData struct {
		Chunks      []xmlChunk `xml:"chunk"`
		Tiles       []xmlTile  `xml:"tile"`
		Encoding    string     `xml:"encoding,attr"`
		Compression string     `xml:"compression,attr"`
		Content     string     `xml:",chardata"`
	}
	type xmlLayer struct {
		Tint     string `xml:"tintcolor,attr"`
		XMLName  xml.Name
		Children []xmlLayer  `xml:",any"`
		Objects  []xmlObject `xml:"object"`
		Visible  *bool       `xml:"visible,attr"`
		Opacity  *float32    `xml:"opacity,attr"`
		ID       int         `xml:"id,attr"`
		Name     string      `xml:"name,attr"`
		Width    int32       `xml:"width,attr"`
		Height   int32       `xml:"height,attr"`
		OffsetX  float32     `xml:"offsetx,attr"`
		OffsetY  float32     `xml:"offsety,attr"`
		Data     xmlData     `xml:"data"`
	}
	type xmlMap struct {
		XMLName     xml.Name     `xml:"map"`
		Orientation string       `xml:"orientation,attr"`
		Width       int32        `xml:"width,attr"`
		Height      int32        `xml:"height,attr"`
		TileWidth   int32        `xml:"tilewidth,attr"`
		TileHeight  int32        `xml:"tileheight,attr"`
		Infinite    int          `xml:"infinite,attr"`
		Tilesets    []xmlTileset `xml:"tileset"`
		Layers      []xmlLayer   `xml:",any"`
	}
	var xm xmlMap
	if err := xml.Unmarshal(xmlBytes, &xm); err != nil {
		return tiledMapJSON{}, err
	}
	jm := tiledMapJSON{
		Orientation: xm.Orientation,
		Width:       xm.Width,
		Height:      xm.Height,
		TileWidth:   xm.TileWidth,
		TileHeight:  xm.TileHeight,
		Infinite:    xm.Infinite != 0,
	}
	for _, ts := range xm.Tilesets {
		def, err := ts.definition()
		if err != nil {
			return tiledMapJSON{}, err
		}
		jm.Tilesets = append(jm.Tilesets, def)
	}
	payload := func(content string, tiles []xmlTile) any {
		if len(tiles) == 0 {
			return content
		}
		gids := make([]uint32, len(tiles))
		for i, tile := range tiles {
			gids[i] = tile.GID
		}
		return gids
	}
	var layers func([]xmlLayer) ([]tiledLayerJSON, error)
	layers = func(src []xmlLayer) ([]tiledLayerJSON, error) {
		var out []tiledLayerJSON
		for _, l := range src {
			kind := l.XMLName.Local
			switch kind {
			case "layer":
				kind = "tilelayer"
			case "group", "imagelayer", "objectgroup":
			default:
				continue
			}
			layer := tiledLayerJSON{
				Tint:    l.Tint,
				Visible: l.Visible, Opacity: l.Opacity,
				ID:          l.ID,
				Name:        l.Name,
				Type:        kind,
				Width:       l.Width,
				Height:      l.Height,
				OffsetX:     l.OffsetX,
				OffsetY:     l.OffsetY,
				Encoding:    l.Data.Encoding,
				Compression: l.Data.Compression,
				Data:        payload(l.Data.Content, l.Data.Tiles),
			}
			for _, ch := range l.Data.Chunks {
				layer.Chunks = append(layer.Chunks, tiledChunkJSON{X: ch.X, Y: ch.Y, Width: ch.Width, Height: ch.Height, Data: payload(ch.Content, ch.Tiles)})
			}
			if kind == "group" {
				var err error
				layer.Layers, err = layers(l.Children)
				if err != nil {
					return nil, err
				}
			}
			for _, obj := range l.Objects {
				o, err := obj.object()
				if err != nil {
					return nil, err
				}
				layer.Objects = append(layer.Objects, o)
			}
			out = append(out, layer)
		}
		return out, nil
	}
	var err error
	jm.Layers, err = layers(xm.Layers)
	return jm, err
}

func parseTiledPoints(points string) ([]tiledPointJSON, error) {
	var result []tiledPointJSON
	for _, pair := range strings.Fields(points) {
		sx, sy, ok := strings.Cut(pair, ",")
		x, ex := strconv.ParseFloat(sx, 32)
		y, ey := strconv.ParseFloat(sy, 32)
		if !ok || ex != nil || ey != nil || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return nil, fmt.Errorf("TIL004: invalid Tiled point %q", pair)
		}
		result = append(result, tiledPointJSON{float32(x), float32(y)})
	}
	return result, nil
}

func tiledTint(text string) (mathx.Color, error) {
	value, ok := strings.CutPrefix(text, "#")
	if ok && (len(value) == 6 || len(value) == 8) {
		n, err := strconv.ParseUint(value, 16, 32)
		if err == nil {
			if len(value) == 6 {
				n |= 0xff000000
			}
			return mathx.ColorRGBA8(uint8(n>>16), uint8(n>>8), uint8(n), uint8(n>>24)), nil
		}
	}
	return mathx.Color{}, fmt.Errorf("TIL004: invalid Tiled tint %q", text)
}

// Tiled shape vertices are offsets from the object's rotation origin, in tile pixels.
func tiledCollisionShape(obj tiledObjectJSON, dx, dy float32) (asset.TileShape, error) {
	var shape asset.TileShape
	if obj.Template != "" {
		return shape, fmt.Errorf("collision template %q is not expanded", obj.Template)
	}
	var points []tiledPointJSON
	switch {
	case obj.Ellipse || obj.Point || obj.GID != 0:
		return shape, fmt.Errorf("unsupported collision object shape")
	case obj.Polygon != nil:
		points = obj.Polygon
		shape.Closed = true
	case obj.Polyline != nil:
		points = obj.Polyline
	case obj.Width > 0 && obj.Height > 0:
		points = []tiledPointJSON{{}, {X: obj.Width}, {X: obj.Width, Y: obj.Height}, {Y: obj.Height}}
		shape.Closed = true
	default:
		return shape, fmt.Errorf("empty collision object")
	}
	sin, cos := math.Sincos(float64(obj.Rotation) * math.Pi / 180)
	for _, p := range points {
		x, y := float64(p.X), float64(p.Y)
		shape.Points = append(shape.Points, mathx.V2(obj.X+dx+float32(x*cos-y*sin), obj.Y+dy+float32(x*sin+y*cos)))
	}
	if err := shapes2d.ValidateContour(shape.Points, shape.Closed); err != nil {
		return asset.TileShape{}, err
	}
	return shape, nil
}
