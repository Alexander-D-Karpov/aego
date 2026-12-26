package tiles

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"go.akarpov.ru/aego/asset/tilechunks"
	"maps"
	"math"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/modules/tiles/tiledeps"

	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/sprite"
)

const (
	NameTilemap         = tiledeps.NameTilemap
	NameTilemapCollider = "tiles.TilemapCollider2D"
	NamePolygonMesh     = "tiles.PolygonMesh2D"
	NameSplineMesh      = "tiles.SplineMesh2D"
	NameSceneInstance   = "tiles.SceneInstance"
	NamePortal          = "tiles.Portal2D"
	NameSpawnPoint      = "tiles.SpawnPoint2D"
	NameStreamingArea   = "tiles.StreamingArea2D"
	NameNavAgent        = "tiles.NavAgent2D"
)

type Tilemap2D struct {
	LDtkImportData  string                    `aego:"ldtkImportData,omitempty,noscript,hidden"`
	TiledImportData string                    `aego:"tiledImportData,omitempty,noscript,hidden"`
	TerrainBakeData string                    `aego:"terrainBakeData,omitempty,noscript,hidden"`
	CaveBakeData    string                    `aego:"caveBakeData,omitempty,noscript,hidden"`
	NoiseProfile    data.Ref[noise.Config]    `aego:"noiseProfile,omitempty,noscript"`
	NoiseRecipe     string                    `aego:"noiseRecipe,omitempty,noscript,hidden"`
	NoiseBakeData   string                    `aego:"noiseBakeData,omitempty,noscript,hidden"`
	TerrainPatterns []TerrainPattern          `aego:"terrainPatterns,omitempty,noscript"`
	Tileset         asset.Ref[asset.TileSet]  `aego:"tileset,asset=tileset"`
	Material        asset.Ref[asset.Material] `aego:"material,asset=material,omitempty"`
	Projection      Projection                `aego:"projection"`
	CellSize        mathx.Vec2                `aego:"cellSize"`
	Origin          mathx.Vec2                `aego:"origin"`
	Sort            SortMode                  `aego:"sort"`
	SortOrigin      float32                   `aego:"sortOrigin"`
	OversizeMargin  mathx.Vec2                `aego:"oversizeMargin"`
	Layer           int32                     `aego:"layer"`
	Order           int32                     `aego:"order"`
	Tint            mathx.Color               `aego:"tint"`
	Opacity         float32                   `aego:"opacity,min=0,max=1"`
	Blend           sprite.BlendMode          `aego:"blend"`
	Filter          gpu.FilterMode            `aego:"filter"`
	ChunkData       string                    `aego:"chunkData,omitempty,noscript"`
	IntGridData     string                    `aego:"intGridData,omitempty,noscript"`
	LockedData      string                    `aego:"lockedData,omitempty,noscript"`

	runtimeLayer *TilemapLayer
	chunkSource  string
	chunkRev     uint64
	chunkHash    [sha256.Size]byte
	chunkErr     error
	failedChunks string
	failedErr    error
	intGrid      cellDataCache[int32]
	lockedCells  cellDataCache[bool]
	decodedGen   uint64
	dirtyEncode  bool
}

type TilemapCollider2D struct {
	Enabled      bool    `aego:"enabled"`
	Layer        int32   `aego:"layer,min=0,max=31"`
	Mask         int64   `aego:"mask"`
	Friction     float32 `aego:"friction,min=0"`
	Restitution  float32 `aego:"restitution,min=0"`
	OneWay       bool    `aego:"oneWay"`
	UseOccluders bool    `aego:"useOccluders"`
}

func DefaultTilemap2D() Tilemap2D {
	return Tilemap2D{
		CellSize:       mathx.V2(1, 1),
		OversizeMargin: mathx.V2(1, 1),
		Tint:           mathx.White,
		Opacity:        1,
		Blend:          sprite.BlendPremultiplied,
		Filter:         gpu.FilterNearest,
	}
}

func DefaultTilemapCollider2D() TilemapCollider2D {
	return TilemapCollider2D{
		Enabled:  true,
		Mask:     -1,
		Friction: 0.6,
	}
}

func CloneTilemap2D(dst, src *Tilemap2D) {
	if err := src.SyncEncodedChecked(); err != nil {
		*dst = *src
		dst.TerrainPatterns = slices.Clone(src.TerrainPatterns)
		if src.runtimeLayer != nil {
			layer := *src.runtimeLayer
			layer.chunks = make(map[ChunkCoord]*Chunk, len(src.runtimeLayer.chunks))
			for coord, chunk := range src.runtimeLayer.chunks {
				layer.chunks[coord] = chunk.Clone()
			}
			layer.dirty = maps.Clone(src.runtimeLayer.dirty)
			layer.observers = nil
			dst.runtimeLayer = &layer
		}
		dst.intGrid.values = maps.Clone(src.intGrid.values)
		dst.lockedCells.values = maps.Clone(src.lockedCells.values)
		return
	}
	*dst = *src
	dst.TerrainPatterns = slices.Clone(src.TerrainPatterns)
	dst.runtimeLayer = nil
	dst.chunkSource = ""
	dst.chunkRev = 0
	dst.chunkHash = [sha256.Size]byte{}
	dst.chunkErr = nil
	dst.failedChunks = ""
	dst.failedErr = nil
	dst.intGrid = cellDataCache[int32]{}
	dst.lockedCells = cellDataCache[bool]{}
	dst.decodedGen = 0
	dst.dirtyEncode = false
}

func (tm *Tilemap2D) GridSpec() GridSpec {
	cs := tm.CellSize
	if cs.X <= 0 {
		cs.X = 1
	}
	if cs.Y <= 0 {
		cs.Y = 1
	}
	return GridSpec{
		Origin:        tm.Origin,
		CellSize:      cs,
		PixelsPerUnit: 16,
		Projection:    tm.Projection,
	}
}

// EditableLayerCopy isolates proposed edits and refuses an inconsistent Undo baseline.
func (tm *Tilemap2D) EditableLayerCopy() (*TilemapLayer, error) {
	l, err := tm.LayerStateChecked()
	if err != nil {
		return nil, err
	}
	if tm.dirtyEncode || l.Revision != tm.chunkRev || chunkStateHash(l) != tm.chunkHash {
		return nil, fmt.Errorf("tilemap has uncommitted edits")
	}
	work := NewTilemapLayer("Tilemap", tm.GridSpec())
	work.Restore(l.Capture(nil))
	return work, nil
}

// LayerStateChecked retains the layer on invalid data or conflicting edits; the component belongs to the scene thread.
func (tm *Tilemap2D) LayerStateChecked() (*TilemapLayer, error) {
	var changed CellRect
	var notify bool
	if tm.runtimeLayer == nil {
		tm.runtimeLayer = NewTilemapLayer("Tilemap", tm.GridSpec())
		tm.chunkErr = DecodeLayerChunks(tm.runtimeLayer, tm.ChunkData)
		tm.chunkSource = tm.ChunkData
		tm.chunkRev = tm.runtimeLayer.Revision
		if tm.chunkErr == nil {
			tm.chunkHash = chunkStateHash(tm.runtimeLayer)
		}
	} else if tm.ChunkData != tm.chunkSource {
		if tm.runtimeLayer.Revision != tm.chunkRev || tm.dirtyEncode || (tm.chunkErr == nil && chunkStateHash(tm.runtimeLayer) != tm.chunkHash) {
			return tm.runtimeLayer, fmt.Errorf("tilemap encoded chunks changed while layer edits are uncommitted")
		}
		if tm.failedErr != nil && tm.failedChunks == tm.ChunkData {
			return tm.runtimeLayer, tm.failedErr
		}
		candidate := NewTilemapLayer("Tilemap", tm.GridSpec())
		if err := DecodeLayerChunks(candidate, tm.ChunkData); err != nil {
			tm.failedChunks, tm.failedErr = tm.ChunkData, err
			return tm.runtimeLayer, err
		}
		changed, notify = replaceLayerChunks(tm.runtimeLayer, candidate)
		tm.chunkSource = tm.ChunkData
		tm.chunkRev = tm.runtimeLayer.Revision
		tm.chunkHash = chunkStateHash(tm.runtimeLayer)
		tm.chunkErr = nil
	}
	tm.failedChunks, tm.failedErr = "", nil
	tm.runtimeLayer.Grid = tm.GridSpec()
	tm.runtimeLayer.Sort = tm.Sort
	tm.runtimeLayer.SortOrigin = tm.SortOrigin
	tm.runtimeLayer.Opacity = tm.Opacity
	if notify {
		tm.runtimeLayer.notify(changed)
	}
	return tm.runtimeLayer, tm.chunkErr
}

func chunkStateHash(layer *TilemapLayer) [sha256.Size]byte {
	return sha256.Sum256([]byte(EncodeLayerChunks(layer)))
}

func replaceLayerChunks(dst, src *TilemapLayer) (CellRect, bool) {
	before, hadBefore := dst.Bounds()
	after, hadAfter := src.Bounds()
	if dst.dirty == nil {
		dst.dirty = make(map[ChunkCoord]bool)
	}
	for coord := range dst.chunks {
		dst.dirty[coord] = true
	}
	for coord := range src.chunks {
		dst.dirty[coord] = true
	}
	dst.chunks = src.chunks
	dst.Revision++
	if !hadBefore {
		return after, hadAfter
	}
	if !hadAfter {
		return before, true
	}
	return CellRect{
		MinX: min(before.MinX, after.MinX), MinY: min(before.MinY, after.MinY),
		MaxX: max(before.MaxX, after.MaxX), MaxY: max(before.MaxY, after.MaxY),
	}, true
}

// LayerState returns the retained layer; callers that edit it should use the checked form.
func (tm *Tilemap2D) LayerState() *TilemapLayer {
	layer, _ := tm.LayerStateChecked()
	return layer
}

type cellDataCache[T comparable] struct {
	values       map[CellCoord]T
	source       string
	hash         [sha256.Size]byte
	err          error
	failedSource string
	failedErr    error
}

func (c *cellDataCache[T]) get(source string, decode func(string) (map[CellCoord]T, error), encode func(map[CellCoord]T) string) (map[CellCoord]T, error) {
	if c.values == nil {
		values, err := decode(source)
		if values == nil {
			values = make(map[CellCoord]T)
		}
		c.values, c.source, c.err = values, source, err
		c.hash = sha256.Sum256([]byte(encode(c.values)))
	} else if c.source != source {
		if sha256.Sum256([]byte(encode(c.values))) != c.hash {
			return c.values, fmt.Errorf("tilemap auxiliary data changed while edits are uncommitted")
		}
		if c.failedErr != nil && c.failedSource == source {
			return c.values, c.failedErr
		}
		next, err := decode(source)
		if err != nil {
			c.failedSource, c.failedErr = source, err
			return c.values, err
		}
		clear(c.values)
		for key, value := range next {
			c.values[key] = value
		}
		c.source, c.err = source, nil
		c.hash = sha256.Sum256([]byte(encode(c.values)))
	}
	c.failedSource, c.failedErr = "", nil
	return c.values, c.err
}

// IntGridMapChecked rejects invalid data and conflicting source changes.
func (tm *Tilemap2D) IntGridMapChecked() (map[CellCoord]int32, error) {
	return tm.intGrid.get(tm.IntGridData, DecodeIntGridChecked, EncodeIntGrid)
}

func (tm *Tilemap2D) IntGridMap() map[CellCoord]int32 {
	values, _ := tm.IntGridMapChecked()
	return values
}

// LockedMapChecked rejects invalid data and conflicting source changes.
func (tm *Tilemap2D) LockedMapChecked() (map[CellCoord]bool, error) {
	return tm.lockedCells.get(tm.LockedData, DecodeLockedCellsChecked, EncodeLockedCells)
}

func (tm *Tilemap2D) LockedMap() map[CellCoord]bool {
	values, _ := tm.LockedMapChecked()
	return values
}

func (tm *Tilemap2D) MarkModified() {
	_ = tm.MarkModifiedChecked()
}

// MarkModifiedChecked refuses to overwrite invalid or externally changed chunks.
func (tm *Tilemap2D) MarkModifiedChecked() error {
	if _, err := tm.LayerStateChecked(); err != nil {
		return err
	}
	tm.dirtyEncode = true
	return tm.SyncEncodedChecked()
}

func (tm *Tilemap2D) SyncEncoded() {
	_ = tm.SyncEncodedChecked()
}

// SyncEncodedChecked validates cached sources before writing any encoded field.
func (tm *Tilemap2D) SyncEncodedChecked() error {
	if tm.runtimeLayer != nil && tm.dirtyEncode && (tm.chunkErr != nil || tm.ChunkData != tm.chunkSource) {
		return fmt.Errorf("tilemap encoded chunks changed while committing layer edits")
	}
	if tm.intGrid.values != nil {
		if _, err := tm.IntGridMapChecked(); err != nil {
			return err
		}
	}
	if tm.lockedCells.values != nil {
		if _, err := tm.LockedMapChecked(); err != nil {
			return err
		}
	}
	if tm.runtimeLayer != nil && tm.dirtyEncode {
		tm.ChunkData = EncodeLayerChunks(tm.runtimeLayer)
		tm.chunkSource = tm.ChunkData
		tm.chunkRev = tm.runtimeLayer.Revision
		tm.chunkHash = sha256.Sum256([]byte(tm.ChunkData))
		tm.dirtyEncode = false
	}
	if tm.intGrid.values != nil {
		encoded := EncodeIntGrid(tm.intGrid.values)
		hash := sha256.Sum256([]byte(encoded))
		if hash != tm.intGrid.hash {
			tm.IntGridData = encoded
			tm.intGrid.source, tm.intGrid.hash = encoded, hash
		}
	}
	if tm.lockedCells.values != nil {
		encoded := EncodeLockedCells(tm.lockedCells.values)
		hash := sha256.Sum256([]byte(encoded))
		if hash != tm.lockedCells.hash {
			tm.LockedData = encoded
			tm.lockedCells.source, tm.lockedCells.hash = encoded, hash
		}
	}
	return nil
}

func EncodeLayerChunks(l *TilemapLayer) string {
	if l == nil {
		return ""
	}
	var coords []ChunkCoord
	coords = l.ChunkCoords(coords)
	if len(coords) == 0 {
		return ""
	}
	var buf []byte
	le := binary.LittleEndian
	buf = le.AppendUint32(buf, uint32(len(coords)))
	for _, c := range coords {
		ch := l.Chunk(c)
		if ch != nil && !ch.IsEmpty() {
			buf = ch.EncodeBinary(buf)
		}
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func DecodeLayerChunks(l *TilemapLayer, encoded string) error {
	if encoded == "" || l == nil {
		return nil
	}
	chunks := map[ChunkCoord]*Chunk{}
	err := tilechunks.Walk(encoded, func(c tilechunks.View) {
		if c.CellCount() == 0 {
			return
		}
		ch := NewChunk(ChunkCoord{X: c.X, Y: c.Y})
		ch.palette = make([]TileRef, c.PaletteLen())
		for i := range ch.palette {
			id, tile, alt := c.Ref(i)
			ch.palette[i] = TileRef{Tileset: id, Tile: asset.TileID(tile), Alternative: asset.AlternativeID(alt)}
		}
		for i := range c.CellCount() {
			idx, pal, tr := c.Cell(i)
			ch.cells[idx] = pal
			ch.xforms[idx] = TileTransform(tr)
		}
		ch.nonEmpty = c.CellCount()
		chunks[ch.Coord] = ch
	})
	if err != nil {
		return err
	}
	l.chunks = chunks
	l.Revision++
	return nil
}

func EncodeIntGrid(m map[CellCoord]int32) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]CellCoord, 0, len(m))
	for k, v := range m {
		if v != 0 {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	slices.SortFunc(keys, compareCellCoord)
	le := binary.LittleEndian
	buf := make([]byte, 0, 4+len(keys)*12)
	buf = le.AppendUint32(buf, uint32(len(keys)))
	for _, k := range keys {
		buf = le.AppendUint32(buf, uint32(k.X))
		buf = le.AppendUint32(buf, uint32(k.Y))
		buf = le.AppendUint32(buf, uint32(m[k]))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func DecodeIntGrid(s string) map[CellCoord]int32 {
	out, err := DecodeIntGridChecked(s)
	if err != nil {
		return map[CellCoord]int32{}
	}
	return out
}

// DecodeIntGridChecked rejects truncated, duplicate or trailing data.
func DecodeIntGridChecked(s string) (map[CellCoord]int32, error) {
	out := make(map[CellCoord]int32)
	if s == "" {
		return out, nil
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 {
		return nil, fmt.Errorf("invalid IntGrid: truncated cell count")
	}
	le := binary.LittleEndian
	n := le.Uint32(raw[:4])
	raw = raw[4:]
	if uint64(n)*12 != uint64(len(raw)) {
		return nil, fmt.Errorf("invalid IntGrid: cell count does not match payload")
	}
	seen := make(map[CellCoord]bool)
	for range n {
		c := CellCoord{X: int32(le.Uint32(raw[0:4])), Y: int32(le.Uint32(raw[4:8]))}
		v := int32(le.Uint32(raw[8:12]))
		if seen[c] {
			return nil, fmt.Errorf("invalid IntGrid: duplicate cell")
		}
		seen[c] = true
		if v != 0 {
			out[c] = v
		}
		raw = raw[12:]
	}
	return out, nil
}

func EncodeLockedCells(m map[CellCoord]bool) string {
	if len(m) == 0 {
		return ""
	}
	var keys []CellCoord
	for k, on := range m {
		if on {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	slices.SortFunc(keys, compareCellCoord)
	le := binary.LittleEndian
	buf := make([]byte, 0, 4+len(keys)*8)
	buf = le.AppendUint32(buf, uint32(len(keys)))
	for _, k := range keys {
		buf = le.AppendUint32(buf, uint32(k.X))
		buf = le.AppendUint32(buf, uint32(k.Y))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func DecodeLockedCells(s string) map[CellCoord]bool {
	out, err := DecodeLockedCellsChecked(s)
	if err != nil {
		return map[CellCoord]bool{}
	}
	return out
}

// DecodeLockedCellsChecked rejects truncated, duplicate or trailing data.
func DecodeLockedCellsChecked(s string) (map[CellCoord]bool, error) {
	out := make(map[CellCoord]bool)
	if s == "" {
		return out, nil
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 {
		return nil, fmt.Errorf("invalid tile locks: truncated cell count")
	}
	le := binary.LittleEndian
	n := le.Uint32(raw[:4])
	raw = raw[4:]
	if uint64(n)*8 != uint64(len(raw)) {
		return nil, fmt.Errorf("invalid tile locks: cell count does not match payload")
	}
	for range n {
		c := CellCoord{X: int32(le.Uint32(raw[0:4])), Y: int32(le.Uint32(raw[4:8]))}
		if out[c] {
			return nil, fmt.Errorf("invalid tile locks: duplicate cell")
		}
		out[c] = true
		raw = raw[8:]
	}
	return out, nil
}

func compareCellCoord(a, b CellCoord) int {
	if a.Y != b.Y {
		if a.Y < b.Y {
			return -1
		}
		return 1
	}
	if a.X < b.X {
		return -1
	}
	if a.X > b.X {
		return 1
	}
	return 0
}

// ComputeDepthOrder computes a deterministic painter order for Depth-sorted / Isometric tiles.
func ComputeDepthOrder(baseOrder int32, worldY float32, cell CellCoord) int16 {
	// Keep the sum in float64 until after saturation, including on 32-bit WASM.
	yScore := math.Round(float64(worldY)*16) + float64(baseOrder)
	if yScore > math.MaxInt16 {
		return math.MaxInt16
	}
	if yScore < math.MinInt16 {
		return math.MinInt16
	}
	return int16(yScore)
}

func DefaultPolygonMesh2D() PolygonMesh2D {
	return PolygonMesh2D{
		Vertices: []PolygonVertex{
			{ID: 1, Position: mathx.V2(-0.5, -0.5), UV: mathx.V2(0, 0), Color: mathx.White},
			{ID: 2, Position: mathx.V2(0.5, -0.5), UV: mathx.V2(1, 0), Color: mathx.White},
			{ID: 3, Position: mathx.V2(0.5, 0.5), UV: mathx.V2(1, 1), Color: mathx.White},
			{ID: 4, Position: mathx.V2(-0.5, 0.5), UV: mathx.V2(0, 1), Color: mathx.White},
		},
		GenerateCollision: true,
		NextVertexID:      5,
	}
}

func DefaultSplineMesh2D() SplineMesh2D {
	return SplineMesh2D{
		Curve: Curve2D{
			Points: []BezierPoint{
				{Position: mathx.V2(-1, 0), In: mathx.V2(-0.25, 0), Out: mathx.V2(0.25, 0), Mode: TangentMirrored},
				{Position: mathx.V2(1, 0), In: mathx.V2(-0.25, 0), Out: mathx.V2(0.25, 0), Mode: TangentMirrored},
			},
			Subdivisions: 16,
		},
		Width:             0.5,
		MiterLimit:        2,
		GenerateCollision: true,
	}
}

func DefaultSceneInstance() SceneInstance {
	return SceneInstance{LoadMode: LoadEager}
}

func DefaultPortal2D() Portal2D {
	return Portal2D{Transition: "fade"}
}

func DefaultSpawnPoint2D() SpawnPoint2D {
	return SpawnPoint2D{SpawnID: "default"}
}

func DefaultStreamingArea2D() StreamingArea2D {
	return StreamingArea2D{
		Bounds:       mathx.Rect{X: -8, Y: -8, W: 16, H: 16},
		LoadMargin:   4,
		UnloadMargin: 8,
	}
}
