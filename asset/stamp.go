package asset

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"go.akarpov.ru/aego/core/ids"
)

// Stamp offsets are cell indices relative to the pivot. Each named layer is explicitly mapped to a destination by the placement tool.
type Stamp struct {
	Version int          `json:"version"`
	Layers  []StampLayer `json:"layers"`
}
type StampLayer struct {
	Name  string      `json:"name"`
	Cells []StampCell `json:"cells"`
}
type StampCell struct {
	X           int32         `json:"x"`
	Y           int32         `json:"y"`
	Tileset     string        `json:"tileset"`
	Tile        TileID        `json:"tile"`
	Alternative AlternativeID `json:"alternative,omitempty"`
	Transform   uint8         `json:"transform,omitempty"`
}

const MaxStampCells = 4096
const MaxStampBytes = 1 << 20

func (s Stamp) Dependencies() ([]ids.AssetID, error) {
	if s.Version != 1 || len(s.Layers) == 0 || len(s.Layers) > 64 {
		return nil, fmt.Errorf("invalid stamp version or layer count")
	}
	refs := make(map[ids.AssetID]bool)
	names := make(map[string]bool)
	count := 0
	for _, layer := range s.Layers {
		count += len(layer.Cells)
		if layer.Name == "" || len(layer.Name) > 256 || names[layer.Name] || len(layer.Cells) == 0 || count > MaxStampCells {
			return nil, fmt.Errorf("invalid stamp layer %q", layer.Name)
		}
		names[layer.Name] = true
		coords := make(map[[2]int32]bool, len(layer.Cells))
		for _, cell := range layer.Cells {
			pos := [2]int32{cell.X, cell.Y}
			id, err := ids.ParseAssetID(cell.Tileset)
			if err != nil || id.IsZero() || cell.Tile == 0 || cell.Transform > 7 || coords[pos] {
				return nil, fmt.Errorf("invalid stamp cell in %q at %v", layer.Name, pos)
			}
			refs[id] = true
			coords[pos] = true
		}
	}
	var deps []ids.AssetID
	for id := range refs {
		deps = append(deps, id)
	}
	slices.SortFunc(deps, func(a, b ids.AssetID) int {
		if n := cmp.Compare(a.Hi, b.Hi); n != 0 {
			return n
		}
		return cmp.Compare(a.Lo, b.Lo)
	})
	return deps, nil
}

func DecodeStamp(src []byte) (Stamp, error) {
	var s Stamp
	if len(src) > MaxStampBytes {
		return s, fmt.Errorf("stamp exceeds %d bytes", MaxStampBytes)
	}
	d := json.NewDecoder(bytes.NewReader(src))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return Stamp{}, err
	}
	if d.Decode(new(any)) != io.EOF {
		return Stamp{}, fmt.Errorf("unexpected data after stamp")
	}
	_, err := s.Dependencies()
	return s, err
}

func ReadStamp(r io.Reader) (Stamp, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxStampBytes+1))
	if err != nil {
		return Stamp{}, err
	}
	return DecodeStamp(b)
}

// CheckTiles resolves every tile before placement, including remaps and alternatives.
func (s Stamp) CheckTiles(source TileSetSource) error {
	if source == nil {
		return fmt.Errorf("stamp requires project TileSets")
	}
	sets := make(map[string]*TileSetDoc)
	for _, layer := range s.Layers {
		for _, c := range layer.Cells {
			set := sets[c.Tileset]
			if set == nil {
				id, err := ids.ParseAssetID(c.Tileset)
				if err != nil {
					return err
				}
				data, ok := source.TileSet(id)
				if !ok {
					return fmt.Errorf("map missing stamp TileSet %s into this project", c.Tileset)
				}
				set, err = DecodeTileSet(data)
				if err != nil {
					return err
				}
				sets[c.Tileset] = set
			}
			def, _, found := set.ResolveTile(c.Tile)
			if !found {
				return fmt.Errorf("missing stamp tile %d in %s", c.Tile, c.Tileset)
			}
			if _, ok := def.Alternative(c.Alternative); !ok {
				return fmt.Errorf("missing alternative %d for stamp tile %d", c.Alternative, c.Tile)
			}
		}
	}
	return nil
}
