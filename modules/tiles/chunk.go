package tiles

import (
	"encoding/binary"

	"aego/asset"
	"aego/core/ids"
	"aego/core/rewind"
)

const CellsPerChunk = ChunkSize * ChunkSize

// TileRef is the persistent identity of a tile cell.
type TileRef struct {
	Tileset     ids.AssetID
	Tile        asset.TileID
	Alternative asset.AlternativeID
}

func (r TileRef) IsZero() bool {
	return r.Tileset.IsZero() || r.Tile == 0
}

// CellValue is a complete logical tile cell (persistent TileRef + canonical transform).
type CellValue struct {
	Ref       TileRef
	Transform TileTransform
}

func (v CellValue) IsEmpty() bool {
	return v.Ref.IsZero()
}

// Chunk stores a sparse 32x32 region; palette indices start at 1 and 0 means empty.
type Chunk struct {
	Coord    ChunkCoord
	Revision uint64
	nonEmpty int
	cow      bool
	palette  []TileRef
	cells    [CellsPerChunk]uint16
	xforms   [CellsPerChunk]TileTransform
}

func NewChunk(c ChunkCoord) *Chunk {
	return &Chunk{Coord: c, Revision: 1}
}

func (ch *Chunk) IsEmpty() bool {
	return ch == nil || ch.nonEmpty == 0
}

func (ch *Chunk) NonEmptyCount() int {
	if ch == nil {
		return 0
	}
	return ch.nonEmpty
}

func (ch *Chunk) Clone() *Chunk {
	if ch == nil {
		return nil
	}
	cp := *ch
	cp.cow = false
	cp.palette = append([]TileRef(nil), ch.palette...)
	return &cp
}

func cellIndex(lx, ly int) int {
	return ly*ChunkSize + lx
}

func (ch *Chunk) At(lx, ly int) CellValue {
	if ch == nil || lx < 0 || lx >= ChunkSize || ly < 0 || ly >= ChunkSize {
		return CellValue{}
	}
	idx := cellIndex(lx, ly)
	p := ch.cells[idx]
	if p == 0 || int(p) > len(ch.palette) {
		return CellValue{}
	}
	return CellValue{
		Ref:       ch.palette[p-1],
		Transform: ch.xforms[idx] & TransformMask,
	}
}

func (ch *Chunk) Set(lx, ly int, val CellValue) bool {
	if ch == nil || lx < 0 || lx >= ChunkSize || ly < 0 || ly >= ChunkSize {
		return false
	}
	idx := cellIndex(lx, ly)
	if val.IsEmpty() {
		if ch.cells[idx] == 0 {
			return false
		}
		ch.cells[idx] = 0
		ch.xforms[idx] = 0
		ch.nonEmpty--
		ch.Revision++
		return true
	}
	val.Transform &= TransformMask
	if ch.At(lx, ly) == val {
		return false
	}
	pIdx := ch.paletteIndex(val.Ref)
	if ch.cells[idx] == 0 {
		ch.nonEmpty++
	}
	ch.cells[idx] = pIdx
	ch.xforms[idx] = val.Transform
	ch.Revision++
	return true
}

func (ch *Chunk) paletteIndex(ref TileRef) uint16 {
	if len(ch.palette) >= int(^uint16(0)) {
		indices := make(map[uint16]uint16)
		var compact []TileRef
		for i, old := range ch.cells {
			if old == 0 {
				continue
			}
			index, ok := indices[old]
			if !ok {
				compact = append(compact, ch.palette[old-1])
				index = uint16(len(compact))
				indices[old] = index
			}
			ch.cells[i] = index
		}
		ch.palette = compact
	}
	for i, existing := range ch.palette {
		if existing == ref {
			return uint16(i + 1)
		}
	}
	ch.palette = append(ch.palette, ref)
	return uint16(len(ch.palette))
}

func (ch *Chunk) Hash(h *rewind.Hasher) {
	h.I64(int64(ch.Coord.X))
	h.I64(int64(ch.Coord.Y))
	h.Int(ch.nonEmpty)
	for i := range CellsPerChunk {
		p := ch.cells[i]
		if p == 0 {
			continue
		}
		ref := ch.palette[p-1]
		h.U32(uint32(i))
		h.U64(ref.Tileset.Hi)
		h.U64(ref.Tileset.Lo)
		h.U32(uint32(ref.Tile))
		h.U32(uint32(ref.Alternative))
		h.U32(uint32(ch.xforms[i]))
	}
}

const chunkBinaryVersion = asset.TileChunkVersion

func (ch *Chunk) EncodeBinary(dst []byte) []byte {
	le := binary.LittleEndian
	dst = le.AppendUint16(dst, chunkBinaryVersion)
	dst = le.AppendUint32(dst, uint32(ch.Coord.X))
	dst = le.AppendUint32(dst, uint32(ch.Coord.Y))
	// Cells and chunks have a fixed traversal order. Assigning palette indices
	// on first use keeps saved bytes independent of painting or job order.
	paletteCountAt := len(dst)
	dst = le.AppendUint16(dst, 0)
	palette := make(map[TileRef]uint16)
	var indices [CellsPerChunk]uint16
	for i, slot := range ch.cells {
		if slot == 0 {
			continue
		}
		r := ch.palette[slot-1]
		if index := palette[r]; index != 0 {
			indices[i] = index
			continue
		}
		index := uint16(len(palette) + 1)
		palette[r], indices[i] = index, index
		dst = le.AppendUint64(dst, r.Tileset.Hi)
		dst = le.AppendUint64(dst, r.Tileset.Lo)
		dst = le.AppendUint32(dst, uint32(r.Tile))
		dst = le.AppendUint16(dst, uint16(r.Alternative))
	}
	le.PutUint16(dst[paletteCountAt:], uint16(len(palette)))
	dst = le.AppendUint16(dst, uint16(ch.nonEmpty))
	for i, index := range indices {
		if index == 0 {
			continue
		}
		dst = le.AppendUint16(dst, uint16(i))
		dst = le.AppendUint16(dst, index)
		dst = append(dst, byte(ch.xforms[i]&TransformMask))
	}
	return dst
}
