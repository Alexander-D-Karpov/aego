package asset

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"

	"aego/core/ids"
)

const (
	TileChunkVersion = 1
	TileChunkSize    = 32
	tileRefBytes     = 22
	tileCellBytes    = 5
)

// TileChunkView is a validated view of a chunk's encoded palette and occupied cells.
type TileChunkView struct {
	X, Y           int32
	palette, cells []byte
}

func (c TileChunkView) PaletteLen() int { return len(c.palette) / tileRefBytes }
func (c TileChunkView) CellCount() int  { return len(c.cells) / tileCellBytes }

// Ref reads one palette entry by its zero-based index.
func (c TileChunkView) Ref(i int) (ids.AssetID, uint32, uint16) {
	b := c.palette[i*tileRefBytes:]
	le := binary.LittleEndian
	return ids.AssetID{Hi: le.Uint64(b), Lo: le.Uint64(b[8:])}, le.Uint32(b[16:]), le.Uint16(b[20:])
}

// Cell returns the cell index, one-based palette index and transform of entry i.
func (c TileChunkView) Cell(i int) (uint16, uint16, byte) {
	b := c.cells[i*tileCellBytes:]
	return binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:]), b[4]
}

// WalkTileChunks validates the stream and visits each chunk. Publish derived state only after success.
func WalkTileChunks(encoded string, visit func(TileChunkView)) error {
	if encoded == "" {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return err
	}
	le := binary.LittleEndian
	if len(raw) < 4 {
		return fmt.Errorf("invalid tile chunks: truncated chunk count")
	}
	count := le.Uint32(raw)
	raw = raw[4:]
	if uint64(count) > uint64(len(raw)/14) {
		return fmt.Errorf("invalid tile chunks: truncated chunk headers")
	}
	seen := map[[2]int32]bool{}
	for range count {
		if len(raw) < 14 {
			return fmt.Errorf("invalid tile chunks: truncated chunk header")
		}
		if ver := le.Uint16(raw); ver != TileChunkVersion {
			return fmt.Errorf("invalid tile chunks: unsupported version %d", ver)
		}
		c := TileChunkView{X: int32(le.Uint32(raw[2:])), Y: int32(le.Uint32(raw[6:]))}
		if c.X < math.MinInt32/TileChunkSize || c.X > math.MaxInt32/TileChunkSize || c.Y < math.MinInt32/TileChunkSize || c.Y > math.MaxInt32/TileChunkSize {
			return fmt.Errorf("invalid tile chunks: chunk coordinates are out of range")
		}
		coord := [2]int32{c.X, c.Y}
		if seen[coord] {
			return fmt.Errorf("invalid tile chunks: duplicate chunk (%d, %d)", c.X, c.Y)
		}
		seen[coord] = true
		n := int(le.Uint16(raw[10:]))
		raw = raw[12:]
		if n > (len(raw)-2)/tileRefBytes {
			return fmt.Errorf("invalid tile chunks: truncated palette")
		}
		c.palette, raw = raw[:n*tileRefBytes], raw[n*tileRefBytes:]
		count := int(le.Uint16(raw))
		raw = raw[2:]
		if count > TileChunkSize*TileChunkSize || count > len(raw)/tileCellBytes {
			return fmt.Errorf("invalid tile chunks: invalid or truncated cells")
		}
		c.cells, raw = raw[:count*tileCellBytes], raw[count*tileCellBytes:]
		var occupied [TileChunkSize * TileChunkSize]bool
		for i := range count {
			index, pal, tr := c.Cell(i)
			if int(index) >= len(occupied) || pal == 0 || int(pal) > n || tr > 7 {
				return fmt.Errorf("invalid tile chunks: invalid cell entry")
			}
			id, tile, _ := c.Ref(int(pal) - 1)
			if occupied[index] || id.IsZero() || tile == 0 {
				return fmt.Errorf("invalid tile chunks: duplicate cell or empty tile reference")
			}
			occupied[index] = true
		}
		visit(c)
	}
	if len(raw) != 0 {
		return fmt.Errorf("invalid tile chunks: trailing data")
	}
	return nil
}
