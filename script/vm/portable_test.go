package vm

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestImageObjectGraph(t *testing.T) {
	src := New(Options{MaxHeap: 1 << 20})
	src.Intern("constant")
	unused := src.NewString("temporary")
	name := src.HostString("сигнал")
	root := src.MakeSlice(1, 1, []Value{name, {}, name})
	vals, _, _ := src.SliceData(root)
	vals[1] = root
	src.Collect(snapshotRoots{root})
	raw, err := (Image{Machine: src}).SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	dst := New(src.Options())
	image := Image{Machine: dst}
	if _, err := image.PrepareRestore(raw); err == nil {
		t.Fatal("accepted different static tables")
	}
	dst.Intern("constant")
	before := snapshotHash(dst)
	for cut := range len(raw) {
		if _, err := image.PrepareRestore(raw[:cut]); err == nil {
			t.Fatal("accepted truncated snapshot", cut)
		}
	}
	for _, offset := range []int{32, 36, 40 + 16*hostStringCacheSize, len(raw) - 12} {
		bad := bytes.Clone(raw)
		binary.LittleEndian.PutUint32(bad[offset:], ^uint32(0))
		if _, err := image.PrepareRestore(bad); err == nil {
			t.Fatal("accepted malformed index", offset)
		}
	}
	commit, err := image.PrepareRestore(raw)
	if err != nil || snapshotHash(dst) != before {
		t.Fatal("changed before commit", err)
	}
	clear(raw)
	commit()
	if snapshotHash(dst) != snapshotHash(src) {
		t.Fatal("restored state mismatch")
	}
	vals[0] = Int(9)
	got, _, ok := dst.SliceData(root)
	if !ok || got[0] != name || got[1] != root || got[2] != name {
		t.Fatal(got)
	}
	if text, ok := dst.Str(got[0]); !ok || text != "сигнал" {
		t.Fatal(text)
	}
	if _, ok := dst.Str(unused); ok {
		t.Fatal("stale string resurrected")
	}
	if dst.NewString("next") != src.NewString("next") {
		t.Fatal("different allocation order")
	}
}
