package mutate

import (
	"strconv"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	KindTileSetAdd     = "tileset-tile-add"
	KindTileSetRemove  = "tileset-tile-remove"
	KindTileSetRemap   = "tileset-remap"
	KindTileSetRestore = "tileset-restore"
)

var tilesKinds = map[string]bool{
	KindTileSetAdd:     true,
	KindTileSetRemove:  true,
	KindTileSetRemap:   true,
	KindTileSetRestore: true,
}

func TileSetAdd(name, spriteAsset string) Op {
	return Op{Kind: KindTileSetAdd, Name: name, Asset: spriteAsset}
}

func TileSetRemove(tileID uint32) Op {
	return Op{Kind: KindTileSetRemove, ID: strconv.FormatUint(uint64(tileID), 10)}
}

func TileSetRemap(fromID, toID uint32) Op {
	return Op{
		Kind: KindTileSetRemap,
		Key:  strconv.FormatUint(uint64(fromID), 10),
		Name: strconv.FormatUint(uint64(toID), 10),
	}
}

// TilemapChunkSet builds a standard scene SetValue Op for updating a Tilemap2D's chunkData in one Undo step.
func TilemapChunkSet(node, compFieldPath, encodedChunks string) Op {
	return SetValue(node, compFieldPath, aetext.String(encodedChunks))
}

// TileSetDocument wraps an editable .aetileset for Inspector, CLI and MCP mutations.
type TileSetDocument struct {
	Name string
	doc  *asset.TileSetDoc
}

func LoadTileSetDocument(src []byte, name string) (*TileSetDocument, error) {
	doc, err := asset.ParseTileSet(src, name)
	if err != nil {
		return nil, err
	}
	return &TileSetDocument{Name: name, doc: doc}, nil
}

func (d *TileSetDocument) Doc() *asset.TileSetDoc { return d.doc }
func (d *TileSetDocument) Bytes() []byte          { return asset.MarshalTileSet(d.doc) }

func (d *TileSetDocument) Problems() []Problem {
	if err := asset.ValidateTileSet(d.doc); err != nil {
		return []Problem{{Error: true, Message: err.Error()}}
	}
	return nil
}

func (d *TileSetDocument) Apply(tx Tx) (*Result, error) {
	return runChecked(d, tx, false, d.Problems)
}

func (d *TileSetDocument) DryRun(tx Tx) (*Result, error) {
	return runChecked(d, tx, true, d.Problems)
}

func (d *TileSetDocument) do(op Op, _ *Result) (step, error) {
	before := d.Bytes()
	next, err := asset.ParseTileSet(before, d.Name)
	if err != nil {
		return step{}, err
	}
	ch := Change{Op: op.Kind, Path: op.Path}
	switch op.Kind {
	case KindTileSetAdd:
		id := next.AllocateTileID()
		if id == 0 {
			return step{}, errs.New(errs.EditorProps, "tileset ID space exhausted")
		}
		var spriteID ids.AssetID
		if op.Asset != "" {
			spriteID, err = ids.ParseAssetID(op.Asset)
			if err != nil {
				return step{}, err
			}
		}
		next.Tiles = append(next.Tiles, asset.TileDef{
			ID:   id,
			Base: asset.TileAlternative{Name: op.Name, Sprite: spriteID, Terrain: asset.EmptyTerrainPeering()},
		})
		ch.After = strconv.FormatUint(uint64(id), 10)
	case KindTileSetRemove:
		tid, err := strconv.ParseUint(op.ID, 10, 32)
		if err != nil || tid == 0 {
			return step{}, errs.New(errs.EditorProps, "invalid tile ID")
		}
		found := false
		for i := range next.Tiles {
			if next.Tiles[i].ID == asset.TileID(tid) {
				next.Tiles = append(next.Tiles[:i], next.Tiles[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return step{}, ErrNothing
		}
	case KindTileSetRemap:
		from, err1 := strconv.ParseUint(op.Key, 10, 32)
		to, err2 := strconv.ParseUint(op.Name, 10, 32)
		if err1 != nil || err2 != nil || from == 0 || to == 0 {
			return step{}, errs.New(errs.EditorProps, "remap needs nonzero from and to TileIDs")
		}
		next.Remap[asset.TileID(from)] = asset.TileID(to)
	case KindTileSetRestore:
		next, err = asset.ParseTileSet([]byte(op.Fragment), d.Name)
		if err != nil {
			return step{}, err
		}
	default:
		return step{}, errs.New(errs.EditorCommand, op.Kind+" does not apply to tileset documents")
	}
	if err := asset.ValidateTileSet(next); err != nil {
		return step{}, err
	}
	d.doc = next
	return step{
		inv:    Op{Kind: KindTileSetRestore, Fragment: string(before)},
		redo:   Op{Kind: KindTileSetRestore, Fragment: string(d.Bytes())},
		change: ch,
	}, nil
}
