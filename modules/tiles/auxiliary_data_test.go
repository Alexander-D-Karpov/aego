package tiles

import (
	"encoding/base64"
	"encoding/binary"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
)

func TestTilemapPreservesInvalidAuxiliaryData(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.IntGridData, tm.LockedData = "AQ==", "AQ=="
	_ = tm.IntGridMap()
	_ = tm.LockedMap()
	if _, err := tm.IntGridMapChecked(); err == nil {
		t.Fatal("invalid IntGrid was accepted")
	}
	if _, err := tm.LockedMapChecked(); err == nil {
		t.Fatal("invalid lock data was accepted")
	}
	tm.SyncEncoded()
	if tm.IntGridData != "AQ==" || tm.LockedData != "AQ==" {
		t.Fatal("reading invalid IntGrid or lock data destroyed the original bytes")
	}
}

func TestAuxiliaryDecodersRejectMalformedData(t *testing.T) {
	coord := CellCoord{X: -1, Y: 7}
	for _, tc := range []struct {
		name    string
		encoded string
		entry   int
		decode  func(string) error
	}{
		{"IntGrid", EncodeIntGrid(map[CellCoord]int32{coord: 5}), 12, func(s string) error { _, err := DecodeIntGridChecked(s); return err }},
		{"locks", EncodeLockedCells(map[CellCoord]bool{coord: true}), 8, func(s string) error { _, err := DecodeLockedCellsChecked(s); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.decode(tc.encoded); err != nil {
				t.Fatalf("valid data was rejected: %v", err)
			}
			raw, err := base64.StdEncoding.DecodeString(tc.encoded)
			if err != nil {
				t.Fatal(err)
			}
			var invalid [][]byte
			for i := 1; i < len(raw); i++ {
				invalid = append(invalid, slices.Clone(raw[:i]))
			}
			invalid = append(invalid, append(slices.Clone(raw), 0))
			large := slices.Clone(raw)
			binary.LittleEndian.PutUint32(large[:4], ^uint32(0))
			invalid = append(invalid, large)
			duplicate := slices.Clone(raw)
			binary.LittleEndian.PutUint32(duplicate[:4], 2)
			invalid = append(invalid, append(duplicate, raw[4:4+tc.entry]...))
			for _, data := range invalid {
				if err := tc.decode(base64.StdEncoding.EncodeToString(data)); err == nil {
					t.Fatalf("malformed data was accepted: %x", data)
				}
			}
			if err := tc.decode("!"); err == nil {
				t.Fatal("invalid base64 was accepted")
			}
		})
	}
}

func TestAuxiliaryDataConflictPreservesSourceAndPendingEdits(t *testing.T) {
	tm := DefaultTilemap2D()
	cell := CellCoord{X: 1, Y: -1}
	tm.IntGridData = EncodeIntGrid(map[CellCoord]int32{cell: 1})
	tm.LockedData = EncodeLockedCells(map[CellCoord]bool{cell: true})
	initialGrid, initialLocks := tm.IntGridData, tm.LockedData
	grid, err := tm.IntGridMapChecked()
	if err != nil {
		t.Fatal(err)
	}
	locks, err := tm.LockedMapChecked()
	if err != nil {
		t.Fatal(err)
	}
	grid[cell] = 2
	delete(locks, cell)
	replacement := EncodeIntGrid(map[CellCoord]int32{cell: 9})
	tm.IntGridData = replacement
	if _, err := tm.IntGridMapChecked(); err == nil {
		t.Fatal("concurrent source change replaced uncommitted IntGrid edits")
	}
	if err := tm.SyncEncodedChecked(); err == nil {
		t.Fatal("conflicting auxiliary data was committed")
	}
	if tm.IntGridData != replacement || tm.LockedData != initialLocks || grid[cell] != 2 || locks[cell] {
		t.Fatal("conflict changed the source or uncommitted maps")
	}
	tm.IntGridData = initialGrid
	if err := tm.SyncEncodedChecked(); err != nil {
		t.Fatalf("could not commit after restoring source: %v", err)
	}
	decodedGrid, err := DecodeIntGridChecked(tm.IntGridData)
	if err != nil || decodedGrid[cell] != 2 || tm.LockedData != "" {
		t.Fatalf("pending auxiliary edits were lost: grid=%v locks=%q err=%v", decodedGrid, tm.LockedData, err)
	}
}

func TestAuxiliaryDataRefreshesCachedMapsInPlace(t *testing.T) {
	tm := DefaultTilemap2D()
	first, second := CellCoord{X: 1}, CellCoord{X: 2}
	tm.IntGridData = EncodeIntGrid(map[CellCoord]int32{first: 1})
	tm.LockedData = EncodeLockedCells(map[CellCoord]bool{first: true})
	grid, _ := tm.IntGridMapChecked()
	locks, _ := tm.LockedMapChecked()
	tm.IntGridData = EncodeIntGrid(map[CellCoord]int32{second: 2})
	tm.LockedData = EncodeLockedCells(map[CellCoord]bool{second: true})
	if _, err := tm.IntGridMapChecked(); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.LockedMapChecked(); err != nil {
		t.Fatal(err)
	}
	if grid[first] != 0 || grid[second] != 2 || locks[first] || !locks[second] {
		t.Fatal("source changes did not update the retained map references")
	}
}

func TestReadingValidAuxiliaryDataDoesNotRewriteItsEncoding(t *testing.T) {
	var raw []byte
	raw = binary.LittleEndian.AppendUint32(raw, 2)
	for _, x := range []uint32{2, 1} {
		raw = binary.LittleEndian.AppendUint32(raw, x)
		raw = binary.LittleEndian.AppendUint32(raw, 0)
		raw = binary.LittleEndian.AppendUint32(raw, x)
	}
	tm := DefaultTilemap2D()
	tm.IntGridData = base64.StdEncoding.EncodeToString(raw)
	before := tm.IntGridData
	if _, err := tm.IntGridMapChecked(); err != nil {
		t.Fatal(err)
	}
	if err := tm.SyncEncodedChecked(); err != nil || tm.IntGridData != before {
		t.Fatalf("reading rewrote valid source data: %v", err)
	}
}

func TestInvalidAuxiliaryDataBlocksChunkCommit(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.LockedData = "AQ=="
	_ = tm.LockedMap()
	cell := CellCoord{X: 3}
	want := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}}
	tm.LayerState().SetCell(cell, want)
	if err := tm.MarkModifiedChecked(); err == nil || tm.ChunkData != "" || tm.LockedData != "AQ==" {
		t.Fatal("invalid lock data did not block an atomic encoded commit")
	}
	tm.LockedData = ""
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatalf("could not commit after correcting the lock data: %v", err)
	}
	if tm.ChunkData == "" || tm.LayerState().GetCell(cell) != want {
		t.Fatal("pending chunk edits were lost")
	}
}

func TestCloneRetainsIndependentPendingDataWhenSyncFails(t *testing.T) {
	src := DefaultTilemap2D()
	src.LockedData = "AQ=="
	locks := src.LockedMap()
	locks[CellCoord{X: 9}] = true
	cell := CellCoord{X: 3}
	want := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}}
	src.LayerState().SetCell(cell, want)
	if err := src.MarkModifiedChecked(); err == nil {
		t.Fatal("invalid locks unexpectedly allowed a commit")
	}
	var clone Tilemap2D
	CloneTilemap2D(&clone, &src)
	if clone.ChunkData != "" || clone.LockedData != "AQ==" || clone.LayerState().GetCell(cell) != want || !clone.LockedMap()[CellCoord{X: 9}] {
		t.Fatal("clone lost the unresolved data or pending edits")
	}
	clone.LayerState().SetCell(cell, CellValue{})
	delete(clone.LockedMap(), CellCoord{X: 9})
	if src.LayerState().GetCell(cell) != want || !src.LockedMap()[CellCoord{X: 9}] {
		t.Fatal("cloned pending data aliases the original")
	}
}
