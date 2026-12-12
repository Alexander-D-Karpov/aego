package asset

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"

	"aego/contracts/shapes2d"
	"aego/core/errs"
	"aego/core/ids"
	"aego/core/mathx"
	"aego/format/aetext"
)

const (
	TileSetVersion         = 1
	tilesetMagic           = "AETS"
	tilesetArtifactVersion = 2
	maxTileSetBytes        = 16 << 20
	MaxTilesPerSet         = 1 << 20
	MaxTileAlternatives    = 256
	maxAnimFrames          = 1024
	maxShapesPerTile       = 64
)

type TileID uint32
type AlternativeID uint16

type TileClockDomain uint8

const (
	TileClockGame TileClockDomain = iota
	TileClockFixed
	TileClockUnscaled
)

type TileAnimFrame struct {
	Tile       TileID
	DurationMS uint32
}

type TileShape struct {
	Points []mathx.Vec2
	Closed bool
}

type TilePhysicsOverrides uint8

const (
	TileOverrideLayer TilePhysicsOverrides = 1 << iota
	TileOverrideMask
	TileOverrideFriction
	TileOverrideRestitution
)

type TilePhysicsMeta struct {
	Overrides   TilePhysicsOverrides
	Layer       uint32
	Mask        uint32
	Friction    float32
	Restitution float32
	Sensor      bool
	OneWay      bool
	OneWayDir   mathx.Vec2
}

type TileNavMeta struct {
	Walkable bool
	Cost     float32
	Tags     uint32
}

// TerrainPeering stores terrain IDs (-1 = none) for 4 edges (N,E,S,W) and 4 corners (NW,NE,SE,SW).
type TerrainPeering struct {
	Center  int32
	Edges   [4]int32
	Corners [4]int32
}

func EmptyTerrainPeering() TerrainPeering {
	return TerrainPeering{
		Center:  -1,
		Edges:   [4]int32{-1, -1, -1, -1},
		Corners: [4]int32{-1, -1, -1, -1},
	}
}

type TileAlternative struct {
	ID            AlternativeID
	Name          string
	Sprite        ids.AssetID
	Normal        ids.AssetID
	Emission      ids.AssetID
	Material      ids.AssetID
	Region        [4]int32 // X, Y, W, H in pixels (0 = full sprite)
	Pivot         mathx.Vec2
	TextureOffset mathx.Vec2
	Weight        float32
	Tags          []string
	DataRef       ids.AssetID
	Physics       TilePhysicsMeta
	Colliders     []TileShape
	Occluders     []TileShape
	Navigation    TileNavMeta
	Terrain       TerrainPeering
}

type TileDef struct {
	ID           TileID
	Base         TileAlternative
	Alternatives []TileAlternative
	AnimFrames   []TileAnimFrame
	AnimDomain   TileClockDomain
	AnimPhase    float32
	AnimHashSeed bool
}

type TileSetDoc struct {
	Version    int
	TileWidth  int32
	TileHeight int32
	NextTileID TileID
	Sources    []ids.AssetID
	Tiles      []TileDef
	Remap      map[TileID]TileID
}

func NewTileSetDoc(tileW, tileH int32) *TileSetDoc {
	if tileW <= 0 {
		tileW = 16
	}
	if tileH <= 0 {
		tileH = 16
	}
	return &TileSetDoc{
		Version:    TileSetVersion,
		TileWidth:  tileW,
		TileHeight: tileH,
		NextTileID: 1,
		Remap:      map[TileID]TileID{},
	}
}

// AllocateTileID advances the persistent high-water mark. Zero signals exhaustion.
func (d *TileSetDoc) AllocateTileID() TileID {
	if d.NextTileID == 0 {
		d.NextTileID = 1
	}
	for d.NextTileID < math.MaxUint32 {
		candidate := d.NextTileID
		d.NextTileID++
		if _, remapped := d.Remap[candidate]; !remapped && d.Tile(candidate) == nil {
			return candidate
		}
	}
	return 0
}

// ResolveTile follows ID remapping and returns false for missing tiles, preserving their references.
func (d *TileSetDoc) ResolveTile(id TileID) (*TileDef, TileID, bool) {
	if d == nil || id == 0 {
		return nil, 0, false
	}
	cur := id
	for range 8 {
		next, ok := d.Remap[cur]
		if !ok || next == 0 || next == cur {
			break
		}
		cur = next
	}
	if t := d.Tile(cur); t != nil {
		return t, cur, true
	}
	return nil, cur, false
}

func (d *TileSetDoc) Tile(id TileID) *TileDef {
	if d == nil || id == 0 {
		return nil
	}
	for i := range d.Tiles {
		if d.Tiles[i].ID == id {
			return &d.Tiles[i]
		}
	}
	return nil
}

func (t *TileDef) Alternative(alt AlternativeID) (*TileAlternative, bool) {
	if t == nil {
		return nil, false
	}
	if alt == 0 {
		return &t.Base, true
	}
	for i := range t.Alternatives {
		if t.Alternatives[i].ID == alt {
			return &t.Alternatives[i], true
		}
	}
	return nil, false
}

func (d *TileSetDoc) Deps() []ids.AssetID {
	seen := map[ids.AssetID]bool{}
	var out []ids.AssetID
	add := func(id ids.AssetID) {
		if !id.IsZero() && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, s := range d.Sources {
		add(s)
	}
	addAlt := func(a *TileAlternative) {
		add(a.Sprite)
		add(a.Normal)
		add(a.Emission)
		add(a.Material)
		add(a.DataRef)
	}
	for i := range d.Tiles {
		addAlt(&d.Tiles[i].Base)
		for j := range d.Tiles[i].Alternatives {
			addAlt(&d.Tiles[i].Alternatives[j])
		}
	}
	slices.SortFunc(out, func(a, b ids.AssetID) int { return strings.Compare(a.String(), b.String()) })
	return out
}

func badTileSet(msg string) error {
	return errs.New(errs.AssetBadArtifact, "tileset: "+msg)
}

func finiteSurface(v float32) bool { return v >= 0 && !math.IsInf(float64(v), 0) }

func ValidateTileSet(d *TileSetDoc) error {
	if d == nil {
		return badTileSet("nil document")
	}
	if d.TileWidth <= 0 || d.TileHeight <= 0 || d.TileWidth > 4096 || d.TileHeight > 4096 {
		return badTileSet("tile dimensions must be in 1..4096")
	}
	if len(d.Sources) > 1024 || len(d.Remap) > MaxTilesPerSet {
		return badTileSet("source or remap count exceeds limit")
	}
	if len(d.Tiles) > MaxTilesPerSet {
		return badTileSet("tile count exceeds limit")
	}
	seen := make(map[TileID]bool, len(d.Tiles))
	maxID := TileID(0)
	checkAlt := func(tid TileID, a *TileAlternative) error {
		if len(a.Tags) > 64 {
			return badTileSet(fmt.Sprintf("tile %d exceeds tag limit", tid))
		}
		if math.IsNaN(float64(a.Weight)) || math.IsInf(float64(a.Weight), 0) || a.Weight < 0 {
			return badTileSet(fmt.Sprintf("tile %d has negative or non-finite weight", tid))
		}
		if a.Terrain.Center < -1 || slices.Min(a.Terrain.Edges[:]) < -1 || slices.Min(a.Terrain.Corners[:]) < -1 {
			return badTileSet(fmt.Sprintf("tile %d has a terrain label below -1", tid))
		}
		m := a.Physics
		if m.Layer > 31 || m.Overrides > 15 || !finiteSurface(m.Friction) || !finiteSurface(m.Restitution) {
			return badTileSet(fmt.Sprintf("tile %d has invalid physics metadata", tid))
		}
		if len(a.Colliders) > maxShapesPerTile || len(a.Occluders) > maxShapesPerTile {
			return badTileSet(fmt.Sprintf("tile %d exceeds per-tile shape budget", tid))
		}
		for _, c := range a.Colliders {
			if err := shapes2d.ValidateContour(c.Points, c.Closed); err != nil {
				return badTileSet(fmt.Sprintf("tile %d collider: %v", tid, err))
			}
		}
		for _, o := range a.Occluders {
			if err := shapes2d.ValidateContour(o.Points, o.Closed); err != nil {
				return badTileSet(fmt.Sprintf("tile %d occluder: %v", tid, err))
			}
		}
		return nil
	}
	for i := range d.Tiles {
		t := &d.Tiles[i]
		if t.ID == 0 || seen[t.ID] {
			return badTileSet(fmt.Sprintf("invalid or duplicate TileID %d", t.ID))
		}
		seen[t.ID] = true
		if t.ID > maxID {
			maxID = t.ID
		}
		if err := checkAlt(t.ID, &t.Base); err != nil {
			return err
		}
		if len(t.Alternatives) > MaxTileAlternatives {
			return badTileSet(fmt.Sprintf("tile %d exceeds alternative limit", t.ID))
		}
		altSeen := map[AlternativeID]bool{0: true}
		for j := range t.Alternatives {
			alt := &t.Alternatives[j]
			if alt.ID == 0 || altSeen[alt.ID] {
				return badTileSet(fmt.Sprintf("tile %d has invalid or duplicate alternative %d", t.ID, alt.ID))
			}
			altSeen[alt.ID] = true
			if err := checkAlt(t.ID, alt); err != nil {
				return err
			}
		}
		if len(t.AnimFrames) > maxAnimFrames {
			return badTileSet(fmt.Sprintf("tile %d animation exceeds frame limit", t.ID))
		}
		for _, f := range t.AnimFrames {
			if f.Tile == 0 || f.DurationMS == 0 {
				return badTileSet(fmt.Sprintf("tile %d animation frame must have nonzero TileID and DurationMS", t.ID))
			}
		}
	}
	if d.NextTileID <= maxID {
		d.NextTileID = TileID(min(uint64(maxID)+1, uint64(math.MaxUint32)))
	}
	return nil
}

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

func DecodeTileSet(b []byte) (*TileSetDoc, error) {
	if len(b) < 48 || len(b) > maxTileSetBytes || string(b[:4]) != tilesetMagic {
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
	srcCount := r.count(1024)
	d.Sources = make([]ids.AssetID, srcCount)
	for i := range d.Sources {
		d.Sources[i] = ids.AssetID{Hi: r.u64(), Lo: r.u64()}
	}
	remapCount := r.count(MaxTilesPerSet)
	for range remapCount {
		from := TileID(r.u32())
		to := TileID(r.u32())
		d.Remap[from] = to
	}
	tileCount := r.count(MaxTilesPerSet)
	d.Tiles = make([]TileDef, tileCount)
	for i := range d.Tiles {
		t := &d.Tiles[i]
		t.ID = TileID(r.u32())
		readTileAlt(r, &t.Base)
		altCount := r.count(MaxTileAlternatives)
		t.Alternatives = make([]TileAlternative, altCount)
		for j := range t.Alternatives {
			readTileAlt(r, &t.Alternatives[j])
		}
		t.AnimDomain = TileClockDomain(r.u8())
		t.AnimPhase = r.f32()
		t.AnimHashSeed = r.u8() != 0
		fCount := r.count(maxAnimFrames)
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
	n := r.count(maxShapesPerTile)
	if n == 0 {
		return nil
	}
	out := make([]TileShape, n)
	for i := range out {
		out[i].Closed = r.u8() != 0
		pts := r.count(shapes2d.MaxContourPoints)
		out[i].Points = make([]mathx.Vec2, pts)
		for j := range out[i].Points {
			out[i].Points[j] = mathx.V2(r.f32(), r.f32())
		}
	}
	return out
}

// MarshalTileSet writes editable .aetileset source text.
func MarshalTileSet(d *TileSetDoc) []byte {
	root := &aetext.Node{
		Head: "tileset",
		Attrs: []aetext.Field{
			{Name: "version", Value: aetext.Int(int64(TileSetVersion))},
			{Name: "tileWidth", Value: aetext.Int(int64(d.TileWidth))},
			{Name: "tileHeight", Value: aetext.Int(int64(d.TileHeight))},
			{Name: "nextTileID", Value: aetext.Int(int64(d.NextTileID))},
		},
	}
	if len(d.Sources) > 0 {
		srcs := make([]aetext.Value, len(d.Sources))
		for i, id := range d.Sources {
			srcs[i] = aetext.AssetRef(id.String())
		}
		root.Fields = append(root.Fields, aetext.Field{Name: "sources", Value: aetext.List(srcs...)})
	}
	remapKeys := make([]TileID, 0, len(d.Remap))
	for k, v := range d.Remap {
		if k != 0 && v != 0 {
			remapKeys = append(remapKeys, k)
		}
	}
	slices.Sort(remapKeys)
	for _, k := range remapKeys {
		root.Blocks = append(root.Blocks, &aetext.Node{
			Head: "remap",
			Attrs: []aetext.Field{
				{Name: "from", Value: aetext.Int(int64(k))},
				{Name: "to", Value: aetext.Int(int64(d.Remap[k]))},
			},
		})
	}
	for i := range d.Tiles {
		t := &d.Tiles[i]
		tn := encodeTileAltNode("tile", uint64(t.ID), &t.Base)
		for j := range t.Alternatives {
			tn.Blocks = append(tn.Blocks, encodeTileAltNode("alt", uint64(t.Alternatives[j].ID), &t.Alternatives[j]))
		}
		if len(t.AnimFrames) > 0 {
			an := &aetext.Node{
				Head: "anim",
				Attrs: []aetext.Field{
					{Name: "domain", Value: aetext.Int(int64(t.AnimDomain))},
					{Name: "phase", Value: aetext.Float32(t.AnimPhase)},
					{Name: "hashSeed", Value: aetext.Bool(t.AnimHashSeed)},
				},
			}
			for _, f := range t.AnimFrames {
				an.Blocks = append(an.Blocks, &aetext.Node{
					Head: "frame",
					Attrs: []aetext.Field{
						{Name: "tile", Value: aetext.Int(int64(f.Tile))},
						{Name: "durationMs", Value: aetext.Int(int64(f.DurationMS))},
					},
				})
			}
			tn.Blocks = append(tn.Blocks, an)
		}
		root.Blocks = append(root.Blocks, tn)
	}
	return aetext.Write(root)
}

func encodeTileAltNode(head string, id uint64, a *TileAlternative) *aetext.Node {
	n := &aetext.Node{
		Head:  head,
		Attrs: []aetext.Field{{Name: "id", Value: aetext.Int(int64(id))}},
	}
	if a.Name != "" {
		n.Fields = append(n.Fields, aetext.Field{Name: "name", Value: aetext.String(a.Name)})
	}
	if !a.Sprite.IsZero() {
		n.Fields = append(n.Fields, aetext.Field{Name: "sprite", Value: aetext.AssetRef(a.Sprite.String())})
	}
	if !a.Normal.IsZero() {
		n.Fields = append(n.Fields, aetext.Field{Name: "normal", Value: aetext.AssetRef(a.Normal.String())})
	}
	if !a.Emission.IsZero() {
		n.Fields = append(n.Fields, aetext.Field{Name: "emission", Value: aetext.AssetRef(a.Emission.String())})
	}
	if !a.Material.IsZero() {
		n.Fields = append(n.Fields, aetext.Field{Name: "material", Value: aetext.AssetRef(a.Material.String())})
	}
	if !a.DataRef.IsZero() {
		n.Fields = append(n.Fields, aetext.Field{Name: "dataRef", Value: aetext.AssetRef(a.DataRef.String())})
	}
	if a.Region != ([4]int32{}) {
		n.Fields = append(n.Fields, aetext.Field{Name: "region", Value: aetext.List(
			aetext.Int(int64(a.Region[0])), aetext.Int(int64(a.Region[1])),
			aetext.Int(int64(a.Region[2])), aetext.Int(int64(a.Region[3])),
		)})
	}
	if a.Pivot != (mathx.Vec2{}) {
		n.Fields = append(n.Fields, aetext.Field{Name: "pivot", Value: aetext.List(aetext.Float32(a.Pivot.X), aetext.Float32(a.Pivot.Y))})
	}
	if a.TextureOffset != (mathx.Vec2{}) {
		n.Fields = append(n.Fields, aetext.Field{Name: "offset", Value: aetext.List(aetext.Float32(a.TextureOffset.X), aetext.Float32(a.TextureOffset.Y))})
	}
	if a.Terrain != EmptyTerrainPeering() {
		labels := []aetext.Value{aetext.Int(int64(a.Terrain.Center))}
		for _, group := range [2][4]int32{a.Terrain.Edges, a.Terrain.Corners} {
			for _, id := range group {
				labels = append(labels, aetext.Int(int64(id)))
			}
		}
		n.Fields = append(n.Fields, aetext.Field{Name: "terrain", Value: aetext.List(labels...)})
	}
	if a.Weight != 0 {
		n.Fields = append(n.Fields, aetext.Field{Name: "weight", Value: aetext.Float32(a.Weight)})
	}
	if len(a.Tags) > 0 {
		tags := make([]aetext.Value, len(a.Tags))
		for i, tg := range a.Tags {
			tags[i] = aetext.String(tg)
		}
		n.Fields = append(n.Fields, aetext.Field{Name: "tags", Value: aetext.List(tags...)})
	}
	m := a.Physics
	if m.Layer != 0 || m.Overrides&TileOverrideLayer != 0 {
		n.Fields = append(n.Fields, aetext.Field{Name: "physicsLayer", Value: aetext.Int(int64(m.Layer))})
	}
	if m.Mask != 0 || m.Overrides&TileOverrideMask != 0 {
		n.Fields = append(n.Fields, aetext.Field{Name: "physicsMask", Value: aetext.Int(int64(m.Mask))})
	}
	if m.Friction != 0 || m.Overrides&TileOverrideFriction != 0 {
		n.Fields = append(n.Fields, aetext.Field{Name: "friction", Value: aetext.Float32(m.Friction)})
	}
	if m.Restitution != 0 || m.Overrides&TileOverrideRestitution != 0 {
		n.Fields = append(n.Fields, aetext.Field{Name: "restitution", Value: aetext.Float32(m.Restitution)})
	}
	if m.Sensor {
		n.Fields = append(n.Fields, aetext.Field{Name: "sensor", Value: aetext.Bool(true)})
	}
	if a.Physics.OneWay {
		n.Fields = append(n.Fields,
			aetext.Field{Name: "oneWay", Value: aetext.Bool(true)},
			aetext.Field{Name: "oneWayDir", Value: aetext.List(aetext.Float32(a.Physics.OneWayDir.X), aetext.Float32(a.Physics.OneWayDir.Y))},
		)
	}
	if a.Navigation.Walkable || a.Navigation.Cost != 0 || a.Navigation.Tags != 0 {
		n.Fields = append(n.Fields,
			aetext.Field{Name: "navWalkable", Value: aetext.Bool(a.Navigation.Walkable)},
			aetext.Field{Name: "navCost", Value: aetext.Float32(a.Navigation.Cost)},
			aetext.Field{Name: "navTags", Value: aetext.Int(int64(a.Navigation.Tags))},
		)
	}
	for _, c := range a.Colliders {
		n.Blocks = append(n.Blocks, encodeShapeNode("collider", c))
	}
	for _, o := range a.Occluders {
		n.Blocks = append(n.Blocks, encodeShapeNode("occluder", o))
	}
	return n
}

func encodeShapeNode(head string, s TileShape) *aetext.Node {
	pts := make([]aetext.Value, 0, len(s.Points)*2)
	for _, p := range s.Points {
		pts = append(pts, aetext.Float32(p.X), aetext.Float32(p.Y))
	}
	return &aetext.Node{
		Head:   head,
		Attrs:  []aetext.Field{{Name: "closed", Value: aetext.Bool(s.Closed)}},
		Fields: []aetext.Field{{Name: "points", Value: aetext.List(pts...)}},
	}
}

func tileUnsigned(n *aetext.Node, name string, maxValue int64) (uint32, error) {
	v, ok := n.Attr(name)
	if !ok || v.Kind != aetext.VInt || v.Int <= 0 || v.Int > maxValue {
		return 0, badTileSet("invalid " + n.Head + " " + name)
	}
	return uint32(v.Int), nil
}

func ParseTileSet(src []byte, name string) (*TileSetDoc, error) {
	if len(src) > maxTileSetBytes {
		return nil, badTileSet("source exceeds size limit")
	}
	doc, err := aetext.Parse(src, name)
	if err != nil {
		return nil, err
	}
	if doc.Head != "tileset" {
		return nil, badTileSet("not a tileset document")
	}
	if version, ok := doc.Attr("version"); ok && (version.Kind != aetext.VInt || version.Int != TileSetVersion) {
		return nil, badTileSet("unsupported tileset source version")
	}
	tw, _ := doc.Attr("tileWidth")
	th, _ := doc.Attr("tileHeight")
	_, hasNext := doc.Attr("nextTileID")
	out := NewTileSetDoc(int32(tw.AsInt()), int32(th.AsInt()))
	if hasNext {
		nextID, err := tileUnsigned(doc, "nextTileID", math.MaxUint32)
		if err != nil {
			return nil, err
		}
		out.NextTileID = TileID(nextID)
	}
	if v, ok := doc.Field("sources"); ok {
		for _, item := range v.List {
			id, err := ids.ParseAssetID(item.Str)
			if err != nil {
				return nil, err
			}
			out.Sources = append(out.Sources, id)
		}
	}
	var parseErr error
	doc.EachBlock("remap", func(n *aetext.Node) {
		if parseErr != nil {
			return
		}
		from, err := tileUnsigned(n, "from", math.MaxUint32)
		if err != nil {
			parseErr = err
			return
		}
		to, err := tileUnsigned(n, "to", math.MaxUint32)
		if err != nil {
			parseErr = err
			return
		}
		if _, exists := out.Remap[TileID(from)]; exists {
			parseErr = badTileSet("duplicate remap source")
			return
		}
		out.Remap[TileID(from)] = TileID(to)
	})
	doc.EachBlock("tile", func(n *aetext.Node) {
		if parseErr != nil {
			return
		}
		id, err := tileUnsigned(n, "id", math.MaxUint32)
		if err != nil {
			parseErr = err
			return
		}
		td := TileDef{ID: TileID(id), Base: TileAlternative{Terrain: EmptyTerrainPeering()}}
		if err := decodeTileAltNode(n, &td.Base); err != nil {
			parseErr = err
			return
		}
		td.Base.ID = 0
		n.EachBlock("alt", func(an *aetext.Node) {
			if parseErr != nil {
				return
			}
			altID, err := tileUnsigned(an, "id", math.MaxUint16)
			if err != nil {
				parseErr = err
				return
			}
			alt := TileAlternative{ID: AlternativeID(altID), Terrain: EmptyTerrainPeering()}
			if err := decodeTileAltNode(an, &alt); err != nil {
				parseErr = err
				return
			}
			td.Alternatives = append(td.Alternatives, alt)
		})
		if an := n.Block("anim", ""); an != nil {
			dom, _ := an.Attr("domain")
			ph, _ := an.Attr("phase")
			hs, _ := an.Attr("hashSeed")
			td.AnimDomain = TileClockDomain(dom.AsInt())
			td.AnimPhase = float32(ph.AsFloat())
			td.AnimHashSeed = hs.Bool
			an.EachBlock("frame", func(fn *aetext.Node) {
				if parseErr != nil {
					return
				}
				tid, err := tileUnsigned(fn, "tile", math.MaxUint32)
				if err != nil {
					parseErr = err
					return
				}
				dur, err := tileUnsigned(fn, "durationMs", math.MaxUint32)
				if err != nil {
					parseErr = err
					return
				}
				td.AnimFrames = append(td.AnimFrames, TileAnimFrame{
					Tile:       TileID(tid),
					DurationMS: dur,
				})
			})
		}
		out.Tiles = append(out.Tiles, td)
	})
	if parseErr != nil {
		return nil, parseErr
	}
	if err := ValidateTileSet(out); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeTileAltNode(n *aetext.Node, a *TileAlternative) error {
	if v, ok := n.Field("name"); ok {
		a.Name = v.Str
	}
	for _, ref := range []struct {
		key string
		dst *ids.AssetID
	}{
		{"sprite", &a.Sprite},
		{"normal", &a.Normal},
		{"emission", &a.Emission},
		{"material", &a.Material},
		{"dataRef", &a.DataRef},
	} {
		if v, ok := n.Field(ref.key); ok && v.Str != "" {
			id, err := ids.ParseAssetID(v.Str)
			if err != nil {
				return err
			}
			*ref.dst = id
		}
	}
	if v, ok := n.Field("region"); ok && len(v.List) == 4 {
		for i := range 4 {
			a.Region[i] = int32(v.List[i].AsInt())
		}
	}
	if v, ok := n.Field("pivot"); ok && len(v.List) == 2 {
		a.Pivot = mathx.V2(float32(v.List[0].AsFloat()), float32(v.List[1].AsFloat()))
	}
	if v, ok := n.Field("offset"); ok && len(v.List) == 2 {
		a.TextureOffset = mathx.V2(float32(v.List[0].AsFloat()), float32(v.List[1].AsFloat()))
	}
	if v, ok := n.Field("terrain"); ok {
		if v.Kind != aetext.VList || len(v.List) != 9 {
			return badTileSet("terrain needs one center, four edge and four corner labels")
		}
		var labels [9]int32
		for i, label := range v.List {
			if label.Kind != aetext.VInt || label.Int < -1 || label.Int > math.MaxInt32 {
				return badTileSet("terrain labels must be integers in -1..2147483647")
			}
			labels[i] = int32(label.Int)
		}
		a.Terrain.Center = labels[0]
		copy(a.Terrain.Edges[:], labels[1:5])
		copy(a.Terrain.Corners[:], labels[5:])
	}
	if v, ok := n.Field("weight"); ok {
		a.Weight = float32(v.AsFloat())
	}
	if v, ok := n.Field("tags"); ok {
		for _, item := range v.List {
			a.Tags = append(a.Tags, item.Str)
		}
	}
	for _, f := range []struct {
		name string
		flag TilePhysicsOverrides
		out  *uint32
		max  int64
	}{
		{"physicsLayer", TileOverrideLayer, &a.Physics.Layer, 31}, {"physicsMask", TileOverrideMask, &a.Physics.Mask, math.MaxUint32},
	} {
		if v, ok := n.Field(f.name); ok {
			if v.Kind != aetext.VInt || v.Int < 0 || v.Int > f.max {
				return badTileSet("invalid " + f.name)
			}
			*f.out = uint32(v.Int)
			a.Physics.Overrides |= f.flag
		}
	}
	for _, f := range []struct {
		name string
		flag TilePhysicsOverrides
		out  *float32
	}{
		{"friction", TileOverrideFriction, &a.Physics.Friction}, {"restitution", TileOverrideRestitution, &a.Physics.Restitution},
	} {
		if v, ok := n.Field(f.name); ok {
			if v.Kind != aetext.VInt && v.Kind != aetext.VFloat {
				return badTileSet("invalid " + f.name)
			}
			*f.out = float32(v.AsFloat())
			a.Physics.Overrides |= f.flag
		}
	}
	if v, ok := n.Field("sensor"); ok {
		if v.Kind != aetext.VBool {
			return badTileSet("invalid sensor")
		}
		a.Physics.Sensor = v.Bool
	}
	if v, ok := n.Field("oneWay"); ok {
		a.Physics.OneWay = v.Bool
	}
	if v, ok := n.Field("oneWayDir"); ok && len(v.List) == 2 {
		a.Physics.OneWayDir = mathx.V2(float32(v.List[0].AsFloat()), float32(v.List[1].AsFloat()))
	}
	if v, ok := n.Field("navWalkable"); ok {
		a.Navigation.Walkable = v.Bool
	}
	if v, ok := n.Field("navCost"); ok {
		a.Navigation.Cost = float32(v.AsFloat())
	}
	if v, ok := n.Field("navTags"); ok {
		a.Navigation.Tags = uint32(v.AsInt())
	}
	var err error
	n.EachBlock("collider", func(sn *aetext.Node) {
		if s, e := decodeShapeNode(sn); e != nil {
			err = e
		} else {
			a.Colliders = append(a.Colliders, s)
		}
	})
	n.EachBlock("occluder", func(sn *aetext.Node) {
		if s, e := decodeShapeNode(sn); e != nil {
			err = e
		} else {
			a.Occluders = append(a.Occluders, s)
		}
	})
	return err
}

func decodeShapeNode(n *aetext.Node) (TileShape, error) {
	closed, _ := n.Attr("closed")
	pts, _ := n.Field("points")
	if len(pts.List)%2 != 0 {
		return TileShape{}, badTileSet("shape points list must have even length")
	}
	out := TileShape{Closed: closed.Bool, Points: make([]mathx.Vec2, len(pts.List)/2)}
	for i := range out.Points {
		out.Points[i] = mathx.V2(float32(pts.List[i*2].AsFloat()), float32(pts.List[i*2+1].AsFloat()))
	}
	return out, nil
}
