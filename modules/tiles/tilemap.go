package tiles

import (
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
)

type SortMode uint8

const (
	SortChunkBatch SortMode = iota
	SortDepthY
)

type CellEdit struct {
	Cell   CellCoord
	Before CellValue
	After  CellValue
}

// TilemapLayer stores one sparse 2D tile layer with stable identity and CoW chunks.
type TilemapLayer struct {
	ID         ids.NodeID
	Name       string
	Grid       GridSpec
	Sort       SortMode
	SortOrigin float32
	Visible    bool
	Locked     bool
	Tint       mathx.Color
	Opacity    float32
	Revision   uint64
	chunks     map[ChunkCoord]*Chunk
	dirty      map[ChunkCoord]bool
	observers  []func(CellRect)
}

func NewTilemapLayer(name string, grid GridSpec) *TilemapLayer {
	if name == "" {
		name = "Tilemap"
	}
	return &TilemapLayer{
		ID:       ids.NewNodeID(),
		Name:     name,
		Grid:     grid.WithDefaults(),
		Visible:  true,
		Tint:     mathx.White,
		Opacity:  1,
		Revision: 1,
		chunks:   map[ChunkCoord]*Chunk{},
		dirty:    map[ChunkCoord]bool{},
	}
}

func (m *TilemapLayer) GetCell(c CellCoord) CellValue {
	chCoord, lx, ly := SplitCell(c)
	ch := m.chunks[chCoord]
	if ch == nil {
		return CellValue{}
	}
	return ch.At(lx, ly)
}

func (m *TilemapLayer) writableChunk(c ChunkCoord) *Chunk {
	ch := m.chunks[c]
	if ch == nil {
		ch = NewChunk(c)
		m.chunks[c] = ch
		return ch
	}
	if ch.cow {
		ch = ch.Clone()
		m.chunks[c] = ch
	}
	return ch
}

func (m *TilemapLayer) SetCell(c CellCoord, v CellValue) bool {
	chCoord, lx, ly := SplitCell(c)
	if v.IsEmpty() {
		ch := m.chunks[chCoord]
		if ch == nil {
			return false
		}
		if ch.cow {
			if ch.At(lx, ly).IsEmpty() {
				return false
			}
			ch = ch.Clone()
			m.chunks[chCoord] = ch
		}
		if !ch.Set(lx, ly, v) {
			return false
		}
		if ch.IsEmpty() {
			delete(m.chunks, chCoord)
		}
	} else {
		ch := m.writableChunk(chCoord)
		if !ch.Set(lx, ly, v) {
			return false
		}
	}
	m.dirty[chCoord] = true
	m.Revision++
	m.notify(CellRect{MinX: c.X, MinY: c.Y, MaxX: c.X, MaxY: c.Y})
	return true
}

// ApplyEdits applies a batch of cell mutations atomically and notifies observers once with the bounding rect.
func (m *TilemapLayer) ApplyEdits(edits []CellEdit, reverse bool) int {
	if len(edits) == 0 {
		return 0
	}
	changed := 0
	var bounds CellRect
	first := true
	iterate := func(i int) {
		e := edits[i]
		target := e.After
		if reverse {
			target = e.Before
		}
		chCoord, lx, ly := SplitCell(e.Cell)
		var didChange bool
		if target.IsEmpty() {
			if ch := m.chunks[chCoord]; ch != nil {
				if ch.cow {
					if !ch.At(lx, ly).IsEmpty() {
						ch = ch.Clone()
						m.chunks[chCoord] = ch
						didChange = ch.Set(lx, ly, target)
					}
				} else {
					didChange = ch.Set(lx, ly, target)
				}
				if ch.IsEmpty() {
					delete(m.chunks, chCoord)
				}
			}
		} else {
			ch := m.writableChunk(chCoord)
			didChange = ch.Set(lx, ly, target)
		}
		if didChange {
			changed++
			m.dirty[chCoord] = true
			if first {
				bounds = CellRect{MinX: e.Cell.X, MinY: e.Cell.Y, MaxX: e.Cell.X, MaxY: e.Cell.Y}
				first = false
			} else {
				bounds.MinX = min(bounds.MinX, e.Cell.X)
				bounds.MinY = min(bounds.MinY, e.Cell.Y)
				bounds.MaxX = max(bounds.MaxX, e.Cell.X)
				bounds.MaxY = max(bounds.MaxY, e.Cell.Y)
			}
		}
	}
	if reverse {
		for i := len(edits) - 1; i >= 0; i-- {
			iterate(i)
		}
	} else {
		for i := range edits {
			iterate(i)
		}
	}
	if changed > 0 {
		m.Revision++
		m.notify(bounds)
	}
	return changed
}

func (m *TilemapLayer) FillRect(r CellRect, v CellValue) int {
	var edits []CellEdit
	for y := int64(r.MinY); y <= int64(r.MaxY); y++ {
		for x := int64(r.MinX); x <= int64(r.MaxX); x++ {
			c := CellCoord{X: int32(x), Y: int32(y)}
			old := m.GetCell(c)
			if old != v {
				edits = append(edits, CellEdit{Cell: c, Before: old, After: v})
			}
		}
	}
	return m.ApplyEdits(edits, false)
}

func (m *TilemapLayer) ClearRect(r CellRect) int {
	return m.FillRect(r, CellValue{})
}

func (m *TilemapLayer) Bounds() (CellRect, bool) {
	if len(m.chunks) == 0 {
		return CellRect{}, false
	}
	first := true
	var out CellRect
	for coord, ch := range m.chunks {
		if ch.IsEmpty() {
			continue
		}
		for ly := range ChunkSize {
			for lx := range ChunkSize {
				if ch.At(lx, ly).IsEmpty() {
					continue
				}
				c := CellFromChunk(coord, lx, ly)
				if first {
					out = CellRect{MinX: c.X, MinY: c.Y, MaxX: c.X, MaxY: c.Y}
					first = false
				} else {
					out.MinX = min(out.MinX, c.X)
					out.MinY = min(out.MinY, c.Y)
					out.MaxX = max(out.MaxX, c.X)
					out.MaxY = max(out.MaxY, c.Y)
				}
			}
		}
	}
	return out, !first
}

func compareChunkCoords(a, b ChunkCoord) int {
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

func (m *TilemapLayer) ChunkCoords(dst []ChunkCoord) []ChunkCoord {
	dst = dst[:0]
	for c, ch := range m.chunks {
		if !ch.IsEmpty() {
			dst = append(dst, c)
		}
	}
	slices.SortFunc(dst, compareChunkCoords)
	return dst
}

func (m *TilemapLayer) Chunk(c ChunkCoord) *Chunk {
	return m.chunks[c]
}

func (m *TilemapLayer) ConsumeDirtyChunks(dst []ChunkCoord) []ChunkCoord {
	dst = dst[:0]
	for c := range m.dirty {
		dst = append(dst, c)
	}
	clear(m.dirty)
	slices.SortFunc(dst, func(a, b ChunkCoord) int {
		if a.Y != b.Y {
			return int(a.Y - b.Y)
		}
		return int(a.X - b.X)
	})
	return dst
}

func (m *TilemapLayer) Observe(fn func(CellRect)) {
	if fn != nil {
		m.observers = append(m.observers, fn)
	}
}

func (m *TilemapLayer) notify(r CellRect) {
	for _, fn := range m.observers {
		fn(r)
	}
}

// Rewind / CoW snapshot support.
type tilemapSnapshot struct {
	revision uint64
	chunks   map[ChunkCoord]*Chunk
}

func (s *tilemapSnapshot) Size() int {
	return 64 + len(s.chunks)*2560
}

func (m *TilemapLayer) Capture(reuse rewind.Key) rewind.Key {
	snap, _ := reuse.(*tilemapSnapshot)
	if snap == nil {
		snap = &tilemapSnapshot{chunks: make(map[ChunkCoord]*Chunk, len(m.chunks))}
	} else {
		clear(snap.chunks)
	}
	snap.revision = m.Revision
	for coord, ch := range m.chunks {
		if ch.IsEmpty() {
			continue
		}
		ch.cow = true
		snap.chunks[coord] = ch
	}
	return snap
}

func (m *TilemapLayer) Restore(k rewind.Key) {
	snap, ok := k.(*tilemapSnapshot)
	if !ok || snap == nil {
		clear(m.chunks)
		return
	}
	clear(m.chunks)
	clear(m.dirty)
	for coord, ch := range snap.chunks {
		ch.cow = true
		m.chunks[coord] = ch
		m.dirty[coord] = true
	}
	m.Revision = snap.revision
}

func (m *TilemapLayer) Hash(h *rewind.Hasher) {
	h.String("tilemap.layer")
	h.U64(m.ID.Hi)
	h.U64(m.ID.Lo)
	var coords []ChunkCoord
	coords = m.ChunkCoords(coords)
	h.Int(len(coords))
	for _, c := range coords {
		m.chunks[c].Hash(h)
	}
}

// SampleAnimatedTile resolves the active frame TileID at elapsedSec without mutating static chunk geometry.
func SampleAnimatedTile(def *asset.TileDef, cell CellCoord, elapsedSec float64) asset.TileID {
	if def == nil || len(def.AnimFrames) == 0 {
		if def != nil {
			return def.ID
		}
		return 0
	}
	var totalMS uint64
	for _, f := range def.AnimFrames {
		totalMS += uint64(f.DurationMS)
	}
	if totalMS == 0 {
		return def.ID
	}
	offsetMS := float64(def.AnimPhase) * float64(totalMS)
	if def.AnimHashSeed {
		// Deterministic spatial hash from cell coordinates
		h := uint32(cell.X)*0x9e3779b9 ^ uint32(cell.Y)*0x85ebca6b
		h ^= h >> 16
		offsetMS += float64(uint64(h) % totalMS)
	}
	nowMS := int64(elapsedSec*1000.0 + offsetMS)
	mod := uint64(nowMS % int64(totalMS))
	if nowMS < 0 {
		mod = uint64((nowMS%int64(totalMS) + int64(totalMS)) % int64(totalMS))
	}
	var acc uint64
	for _, f := range def.AnimFrames {
		acc += uint64(f.DurationMS)
		if mod < acc {
			return f.Tile
		}
	}
	return def.AnimFrames[len(def.AnimFrames)-1].Tile
}
