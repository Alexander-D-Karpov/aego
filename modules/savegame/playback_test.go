package savegame

import (
	"bytes"
	"math"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestSceneProgressIsolation(t *testing.T) {
	m := New()
	s := &Service{m: m}
	m.playtime, m.autosave = 27.5, 2.75
	m.SetGlobal("coins", aetext.Int(math.MaxInt64))
	raw, err := s.SceneProgress()
	if err != nil {
		t.Fatal(err)
	}
	m.playtime, m.autosave = 99, 1
	m.SetGlobal("coins", aetext.Int(-1))
	before, err := s.SceneProgress()
	if err != nil {
		t.Fatal(err)
	}
	check := func(want []byte) {
		t.Helper()
		got, err := s.SceneProgress()
		if err != nil || !bytes.Equal(want, got) {
			t.Fatal("global progress changed", err)
		}
	}
	for _, bad := range [][]byte{nil, raw[:20], append([]byte("AESG\x02"), raw[5:]...), append(bytes.Clone(raw), 0), bytes.ReplaceAll(raw, []byte("global"), []byte("level"))} {
		if apply, err := s.PrepareSceneProgress(bad); err == nil || apply != nil {
			t.Fatal("invalid data accepted")
		}
		check(before)
	}
	apply, err := s.PrepareSceneProgress(raw)
	if err != nil {
		t.Fatal(err)
	}
	check(before)
	restore := apply()
	check(raw)
	m.SetGlobal("coins", aetext.Int(4))
	restore()
	check(before)
	restore = apply()
	check(raw)
	restore()
	check(before)
}
