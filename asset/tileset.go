package asset

import (
	"crypto/sha256"
	"slices"

	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/tileset"
)

const (
	tilesetMagic            = "AETS"
	tilesetArtifactVersion  = 2
	TileSetVersion          = tileset.TileSetVersion
	MaxTilesPerSet          = tileset.MaxTilesPerSet
	MaxTileAlternatives     = tileset.MaxTileAlternatives
	TileClockGame           = tileset.TileClockGame
	TileClockFixed          = tileset.TileClockFixed
	TileClockUnscaled       = tileset.TileClockUnscaled
	TileOverrideLayer       = tileset.TileOverrideLayer
	TileOverrideMask        = tileset.TileOverrideMask
	TileOverrideFriction    = tileset.TileOverrideFriction
	TileOverrideRestitution = tileset.TileOverrideRestitution
)

type TileID = tileset.TileID
type AlternativeID = tileset.AlternativeID
type TileClockDomain = tileset.TileClockDomain
type TileAnimFrame = tileset.TileAnimFrame
type TileShape = tileset.TileShape
type TilePhysicsOverrides = tileset.TilePhysicsOverrides
type TilePhysicsMeta = tileset.TilePhysicsMeta
type TileNavMeta = tileset.TileNavMeta
type TerrainPeering = tileset.TerrainPeering
type TileAlternative = tileset.TileAlternative
type TileDef = tileset.TileDef
type TileSetDoc = tileset.TileSetDoc

func EmptyTerrainPeering() TerrainPeering          { return tileset.EmptyTerrainPeering() }
func NewTileSetDoc(tileW, tileH int32) *TileSetDoc { return tileset.NewTileSetDoc(tileW, tileH) }
func ValidateTileSet(d *TileSetDoc) error          { return tileset.ValidateTileSet(d) }
func MarshalTileSet(d *TileSetDoc) []byte          { return tileset.MarshalTileSet(d) }
func ParseTileSet(src []byte, name string) (*TileSetDoc, error) {
	return tileset.ParseTileSet(src, name)
}

func badTileSet(msg string) error { return errs.New(errs.AssetBadArtifact, "tileset: "+msg) }

// EncodeTileSet writes the prepared binary AETS artifact with a trailing SHA-256 checksum.
func EncodeTileSet(d *TileSetDoc) ([]byte, error) {
	if err := ValidateTileSet(d); err != nil {
		return nil, err
	}
	w := aeshW(make([]byte, 0, 4096))
	w = append(w, tilesetMagic...)
	w.u16(tilesetArtifactVersion)
	w.u16(uint16(TileSetVersion))
	w.u32(uint32(d.TileWidth))
	w.u32(uint32(d.TileHeight))
	w.u32(uint32(d.NextTileID))

	w.u32(uint32(len(d.Sources)))
	for _, s := range d.Sources {
		w.u64(s.Hi)
		w.u64(s.Lo)
	}

	remapKeys := make([]TileID, 0, len(d.Remap))
	for k, v := range d.Remap {
		if k != 0 && v != 0 {
			remapKeys = append(remapKeys, k)
		}
	}
	slices.Sort(remapKeys)
	w.u32(uint32(len(remapKeys)))
	for _, k := range remapKeys {
		w.u32(uint32(k))
		w.u32(uint32(d.Remap[k]))
	}

	w.u32(uint32(len(d.Tiles)))
	for i := range d.Tiles {
		t := &d.Tiles[i]
		w.u32(uint32(t.ID))
		writeTileAlt(&w, &t.Base)
		w.u32(uint32(len(t.Alternatives)))
		for j := range t.Alternatives {
			writeTileAlt(&w, &t.Alternatives[j])
		}
		w.u8(uint8(t.AnimDomain))
		w.f32(t.AnimPhase)
		if t.AnimHashSeed {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.u32(uint32(len(t.AnimFrames)))
		for _, f := range t.AnimFrames {
			w.u32(uint32(f.Tile))
			w.u32(f.DurationMS)
		}
	}
	sum := sha256.Sum256(w)
	return append(w, sum[:]...), nil
}

func writeTileAlt(w *aeshW, a *TileAlternative) {
	w.u16(uint16(a.ID))
	w.str(a.Name)
	for _, id := range []ids.AssetID{a.Sprite, a.Normal, a.Emission, a.Material, a.DataRef} {
		w.u64(id.Hi)
		w.u64(id.Lo)
	}
	for _, v := range a.Region {
		w.u32(uint32(v))
	}
	w.f32(a.Pivot.X)
	w.f32(a.Pivot.Y)
	w.f32(a.TextureOffset.X)
	w.f32(a.TextureOffset.Y)
	w.f32(a.Weight)
	w.strs(a.Tags)

	w.u32(a.Physics.Layer)
	w.u32(a.Physics.Mask)
	w.f32(a.Physics.Friction)
	w.f32(a.Physics.Restitution)
	pflags := uint8(a.Physics.Overrides) << 2
	if a.Physics.Sensor {
		pflags |= 1
	}
	if a.Physics.OneWay {
		pflags |= 2
	}
	w.u8(pflags)
	w.f32(a.Physics.OneWayDir.X)
	w.f32(a.Physics.OneWayDir.Y)

	writeTileShapes(w, a.Colliders)
	writeTileShapes(w, a.Occluders)

	if a.Navigation.Walkable {
		w.u8(1)
	} else {
		w.u8(0)
	}
	w.f32(a.Navigation.Cost)
	w.u32(a.Navigation.Tags)

	w.u32(uint32(a.Terrain.Center))
	for _, e := range a.Terrain.Edges {
		w.u32(uint32(e))
	}
	for _, c := range a.Terrain.Corners {
		w.u32(uint32(c))
	}
}

func writeTileShapes(w *aeshW, list []TileShape) {
	w.u32(uint32(len(list)))
	for _, s := range list {
		if s.Closed {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.u32(uint32(len(s.Points)))
		for _, p := range s.Points {
			w.f32(p.X)
			w.f32(p.Y)
		}
	}
}

// Every alternative stores five 16-byte references, even when they are empty. Use this lower bound for both tile and alternative tables before allocation.
const minTileReferencesBytes = 5 * 16

func tileCount(r *aeshR, limit, minimumBytes int) int {
	n := r.count(limit)
	if n > len(r.b)/minimumBytes {
		r.bad = true
		return 0
	}
	return n
}

func DecodeTileSet(b []byte) (*TileSetDoc, error) {
	if len(b) < 48 || len(b) > tileset.MaxTileSetBytes || string(b[:4]) != tilesetMagic {
		return nil, badTileSet("invalid AETS header")
	}
	var want [32]byte
	copy(want[:], b[len(b)-32:])
	if sha256.Sum256(b[:len(b)-32]) != want {
		return nil, badTileSet("artifact checksum mismatch")
	}
	r := &aeshR{b: b[4 : len(b)-32]}
	if version := r.u16(); (version != 1 && version != tilesetArtifactVersion) || r.u16() != TileSetVersion {
		return nil, badTileSet("unsupported AETS version")
	}
	d := &TileSetDoc{
		Version:    TileSetVersion,
		TileWidth:  int32(r.u32()),
		TileHeight: int32(r.u32()),
		NextTileID: TileID(r.u32()),
		Remap:      map[TileID]TileID{},
	}
	srcCount := tileCount(r, 1024, 16)
	d.Sources = make([]ids.AssetID, srcCount)
	for i := range d.Sources {
		d.Sources[i] = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	}
	remapCount := tileCount(r, MaxTilesPerSet, 8)
	for range remapCount {
		from := TileID(r.u32())
		to := TileID(r.u32())
		d.Remap[from] = to
	}
	nTiles := tileCount(r, MaxTilesPerSet, minTileReferencesBytes)
	d.Tiles = make([]TileDef, nTiles)
	for i := range d.Tiles {
		t := &d.Tiles[i]
		t.ID = TileID(r.u32())
		readTileAlt(r, &t.Base)
		altCount := tileCount(r, MaxTileAlternatives, minTileReferencesBytes)
		t.Alternatives = make([]TileAlternative, altCount)
		for j := range t.Alternatives {
			readTileAlt(r, &t.Alternatives[j])
		}
		t.AnimDomain = TileClockDomain(r.u8())
		t.AnimPhase = r.f32()
		t.AnimHashSeed = r.u8() != 0
		fCount := tileCount(r, tileset.MaxAnimFrames, 8)
		t.AnimFrames = make([]TileAnimFrame, fCount)
		for j := range t.AnimFrames {
			t.AnimFrames[j] = TileAnimFrame{
				Tile:       TileID(r.u32()),
				DurationMS: r.u32(),
			}
		}
	}
	if r.bad || len(r.b) != 0 {
		return nil, badTileSet("truncated or malformed AETS payload")
	}
	if err := ValidateTileSet(d); err != nil {
		return nil, err
	}
	return d, nil
}

func readTileAlt(r *aeshR, a *TileAlternative) {
	a.ID = AlternativeID(r.u16())
	a.Name = r.str()
	a.Sprite = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	a.Normal = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	a.Emission = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	a.Material = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	a.DataRef = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	for i := range a.Region {
		a.Region[i] = int32(r.u32())
	}
	a.Pivot = mathx.V2(r.f32(), r.f32())
	a.TextureOffset = mathx.V2(r.f32(), r.f32())
	a.Weight = r.f32()
	a.Tags = r.strs(64)

	a.Physics.Layer = r.u32()
	a.Physics.Mask = r.u32()
	a.Physics.Friction = r.f32()
	a.Physics.Restitution = r.f32()
	pflags := r.u8()
	a.Physics.Overrides = TilePhysicsOverrides(pflags >> 2)
	a.Physics.Sensor = pflags&1 != 0
	a.Physics.OneWay = pflags&2 != 0
	a.Physics.OneWayDir = mathx.V2(r.f32(), r.f32())

	a.Colliders = readTileShapes(r)
	a.Occluders = readTileShapes(r)

	a.Navigation.Walkable = r.u8() != 0
	a.Navigation.Cost = r.f32()
	a.Navigation.Tags = r.u32()

	a.Terrain.Center = int32(r.u32())
	for i := range a.Terrain.Edges {
		a.Terrain.Edges[i] = int32(r.u32())
	}
	for i := range a.Terrain.Corners {
		a.Terrain.Corners[i] = int32(r.u32())
	}
}

func readTileShapes(r *aeshR) []TileShape {
	n := tileCount(r, tileset.MaxShapesPerTile, 5)
	if n == 0 {
		return nil
	}
	out := make([]TileShape, n)
	for i := range out {
		out[i].Closed = r.u8() != 0
		pts := tileCount(r, shapes2d.MaxContourPoints, 8)
		out[i].Points = make([]mathx.Vec2, pts)
		for j := range out[i].Points {
			out[i].Points[j] = mathx.V2(r.f32(), r.f32())
		}
	}
	return out
}
