package matroska

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

type countedSource struct {
	*bytes.Reader
	reads int
}

func (c *countedSource) ReadAt(b []byte, at int64) (int, error) {
	c.reads++
	return c.Reader.ReadAt(b, at)
}

func TestIndexBoundedAndLazy(t *testing.T) {
	raw := testClip(t)
	n := int64(len(raw))
	m, err := Open(bytes.NewReader(raw), n)
	if err != nil {
		t.Fatal(err)
	}
	index := m.Index()
	source := &countedSource{Reader: bytes.NewReader(raw)}
	reopened, err := OpenIndex(index, source, n)
	if err != nil || source.reads != 0 || !bytes.Equal(reopened.Index(), index) {
		t.Fatal(err, source.reads)
	}
	for _, at := range []int64{139999999, 20000000, 42000000, 0, 40000000} {
		i := reopened.FrameAt(at)
		if i != m.FrameAt(at) || reopened.PTS(i) != m.PTS(i) {
			t.Fatal(at, i)
		}
		if _, err := reopened.Decode(i); err != nil {
			t.Fatal(at, err)
		}
	}
	pcm := make([]int16, 4)
	if _, err := reopened.ReadPCM(pcm, 1919); err != nil || pcm[2] != 1234 || pcm[3] != -213 {
		t.Fatal(pcm, err)
	}
	if source.reads == 0 {
		t.Fatal("no media decoded")
	}
	for _, at := range []int{0, 4, 8, 12, 16, 20, 24, 28, 32, 40, 48, 56, 64, 72, 76, 84, 96, 116, 124, 132} {
		damaged := bytes.Clone(index)
		binary.LittleEndian.PutUint32(damaged[at:], math.MaxUint32)
		if _, err := OpenIndex(damaged, source, n); err == nil {
			t.Fatal("accepted corrupt index", at)
		}
	}
	for i := range index {
		if _, err := OpenIndex(index[:i], source, n); err == nil {
			t.Fatal("truncated index", i)
		}
	}
}
