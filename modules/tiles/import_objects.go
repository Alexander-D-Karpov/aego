package tiles

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"aego/asset"
	"aego/core/ids"
	"aego/core/mathx"
)

// ObjectLayerSource contains layer-local editable shapes and stable source
// identities. Pixel coordinates include the source layer offset.
type ObjectLayerSource struct {
	Sets                          map[string]string
	Format, Project, Level, Layer string
	CellSize                      mathx.Vec2
	Objects                       []MapObject
	Diagnostics                   []ImportDiagnostic
}

type MapObject struct {
	Tile                  CellValue
	ID, Name              string
	Position, Size, Pivot mathx.Vec2
	Rotation              float32
	Color                 mathx.Color
	Polygon, Line         []mathx.Vec2
	Point, Visible        bool
	Properties            json.RawMessage
	References            map[string]string
}

func tiledObjects(m *ImportedMap, project string, layer int, tm *Tilemap2D, explicit map[string]string, assets asset.TileSetSource) (*ObjectLayerSource, error) {
	out := &ObjectLayerSource{Format: "Tiled", Project: project, Layer: strconv.Itoa(layer), CellSize: mathx.V2(float32(m.TileWidth), float32(m.TileHeight)), Diagnostics: m.Diags}
	var saved struct{ Sets map[string]string }
	if tm.TiledImportData != "" {
		if err := json.Unmarshal([]byte(tm.TiledImportData), &saved); err != nil {
			return nil, err
		}
	}
	out.Sets = saved.Sets
	if out.Sets == nil {
		out.Sets = map[string]string{}
	}
	for key, id := range explicit {
		if old := out.Sets[key]; old != "" && old != id {
			return nil, fmt.Errorf("destination for %q differs from saved mapping", key)
		}
		out.Sets[key] = id
	}
	prepared := map[ids.AssetID]*asset.TileSetDoc{}
	for _, o := range m.Objects {
		if o.LayerID != layer {
			continue
		}
		if o.ID <= 0 {
			return nil, fmt.Errorf("TIL004: object in layer %d has no stable source ID", layer)
		}
		raw, err := json.Marshal(struct {
			Class  string
			Values map[string]any
			Types  map[string]string
		}{o.Type, o.Properties, o.PropertyTypes})
		if err != nil {
			return nil, err
		}
		item := MapObject{ID: strconv.Itoa(o.ID), Name: firstNonEmpty(o.Name, firstNonEmpty(o.Type, fmt.Sprintf("Object %d", o.ID))), Position: o.Position, Size: o.Size, Rotation: o.Rotation * mathx.Pi / 180, Color: o.Tint, Polygon: slices.Clone(o.Polygon), Line: slices.Clone(o.Polyline), Point: o.Point, Visible: o.Visible, Properties: raw}
		if o.GID != 0 {
			tile := o.sourceTile
			set := m.sourceSets[tile.Ref.Tileset]
			local, found := set.localIDs[tile.Ref.Tile]
			if !found || assets == nil {
				return nil, fmt.Errorf("TIL005: object %d has unresolved tile GID %d", o.ID, o.GID)
			}
			value := out.Sets[set.key]
			if value == "" && len(m.sourceSets) == 1 {
				value = tm.Tileset.ID.String()
			}
			dest, err := ids.ParseAssetID(value)
			if err != nil || dest.IsZero() {
				return nil, fmt.Errorf("object %d needs a destination TileSet for %q", o.ID, set.key)
			}
			doc := prepared[dest]
			if doc == nil {
				data, ok := assets.TileSet(dest)
				if !ok {
					return nil, fmt.Errorf("missing destination TileSet %s", dest)
				}
				doc, err = asset.DecodeTileSet(data)
				if err != nil {
					return nil, err
				}
				prepared[dest] = doc
			}
			tile.Ref = TileRef{Tileset: dest, Tile: asset.TileID(local + 1)}
			def, _, ok := doc.ResolveTile(tile.Ref.Tile)
			if !ok || def == nil {
				return nil, fmt.Errorf("missing destination TileID %d", tile.Ref.Tile)
			}
			out.Sets[set.key] = value
			item.Tile = tile
			if item.Size.X == 0 {
				item.Size.X = float32(doc.TileWidth)
			}
			if item.Size.Y == 0 {
				item.Size.Y = float32(doc.TileHeight)
			}
			var okPivot bool
			alignment := set.alignment
			if m.Projection == ProjDiamondIso && (alignment == "" || alignment == "unspecified") {
				alignment = "bottom"
			}
			item.Pivot, okPivot = tileObjectPivot(alignment)
			if !okPivot {
				return nil, fmt.Errorf("TIL005: unknown tile object alignment %q", set.alignment)
			}
		}
		if m.Projection == ProjDiamondIso {
			// Tiled stores shape coordinates in tile-height units. The object
			// layer offset is already in screen pixels. AEGO's grid anchors cell
			// (0,0) at the origin irrespective of finite map height.
			project := func(p mathx.Vec2) mathx.Vec2 {
				return mathx.V2((p.X-p.Y)*out.CellSize.X/(2*out.CellSize.Y), (p.X+p.Y)*.5)
			}
			item.Position = project(o.Position.Sub(o.layerOffset)).Add(o.layerOffset)
			if item.Tile.IsEmpty() {
				if len(item.Polygon) == 0 && len(item.Line) == 0 && !item.Point && item.Size.X > 0 && item.Size.Y > 0 {
					item.Polygon = []mathx.Vec2{{}, mathx.V2(item.Size.X, 0), item.Size, mathx.V2(0, item.Size.Y)}
				}
				for i, p := range item.Polygon {
					item.Polygon[i] = project(p)
				}
				for i, p := range item.Line {
					item.Line[i] = project(p)
				}
			}
		}
		item.Color.A *= o.Opacity
		for field, typ := range o.PropertyTypes {
			if typ == "object" {
				if id, ok := o.Properties[field].(int64); ok && id != 0 {
					if item.References == nil {
						item.References = map[string]string{}
					}
					item.References[field] = strconv.FormatInt(id, 10)
				}
			}
		}
		out.Objects = append(out.Objects, item)
	}
	return out, nil
}

func ldtkObjects(src *LDtkSourceLayer, level LDtkLevelResult, project, layer string) *ObjectLayerSource {
	out := &ObjectLayerSource{Format: "LDtk", Project: project, Level: level.IID, Layer: layer, CellSize: src.grid.CellSize, Diagnostics: level.Diags}
	for _, e := range level.Entities {
		if e.LayerIID != layer {
			continue
		}
		raw, _ := json.Marshal(struct {
			Values map[string]any
			Types  map[string]string
		}{e.Fields, e.FieldTypes})
		out.Objects = append(out.Objects, MapObject{ID: e.IID, Name: e.Identifier, Position: e.Position.Add(src.grid.Origin), Size: e.Size, Pivot: e.Pivot, Visible: src.visible, Color: mathx.Color{R: 1, G: 1, B: 1, A: src.opacity}, Properties: raw, References: e.Refs})
	}
	return out
}

func tileObjectPivot(alignment string) (mathx.Vec2, bool) {
	switch alignment {
	case "", "unspecified", "bottomleft":
		return mathx.V2(0, 1), true
	case "bottom":
		return mathx.V2(.5, 1), true
	case "bottomright":
		return mathx.V2(1, 1), true
	case "left":
		return mathx.V2(0, .5), true
	case "center":
		return mathx.V2(.5, .5), true
	case "right":
		return mathx.V2(1, .5), true
	case "topleft":
		return mathx.Vec2{}, true
	case "top":
		return mathx.V2(.5, 0), true
	case "topright":
		return mathx.V2(1, 0), true
	default:
		return mathx.Vec2{}, false
	}
}
