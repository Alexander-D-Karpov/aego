package input

import (
	"bytes"
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestHistoryFixedEdgesAndBranch(t *testing.T) {
	rig := newRig(t, one(act("Jump", Button, "Key.Space")))
	s := rig.s
	h := s.StartFixedHistory()
	if s.Recording() {
		t.Fatal("editor observation started an explicit recording")
	}
	rig.frame(1, "Jump")
	h.ObserveTick(1)
	k := s.Capture(nil)
	rig.key(raw.KeySpace, true)
	rig.key(raw.KeySpace, false)
	rig.frame(0, "Jump")
	for i := 2; i <= 3; i++ {
		rig.frame(1, "Jump")
		h.ObserveTick(uint64(i))
	}
	before, err := h.Prefix("example", 1<<63+21, 60, 3)
	if err != nil {
		t.Fatal(err)
	}
	other := newRig(t, one(act("Jump", Button, "Key.Space")))
	if m, err := other.s.Replay(before); err != nil || m.Seed != 1<<63+21 {
		t.Fatal(err, m)
	}
	if other.frame(1, "Jump").held != 0 || other.frame(1, "Jump").pressed != 1 || other.frame(1, "Jump").released != 1 {
		t.Fatal("lost tap")
	}
	h.(inputactions.CommandTrack).RecordCommand(inputactions.Command{Payload: "private text"})
	h.ObserveTick(4)
	if data, err := h.Prefix("example", 11, 60, 4); err == nil || data != nil {
		t.Fatal("partial UI track escaped")
	}
	if prefix, err := h.Prefix("example", 1<<63+21, 60, 3); err != nil || !bytes.Equal(prefix, before) {
		t.Fatal("unrelated future input changed recording")
	}
	s.Restore(k)
	for i := 2; i <= 4; i++ {
		rig.frame(1, "Jump")
		h.ObserveTick(uint64(i))
	}
	after, err := h.Prefix("example", 11, 60, 4)
	if err != nil || bytes.Contains(after, []byte("\nt ")) || bytes.Contains(after, []byte("\ns ")) {
		t.Fatal(err, string(after))
	}
}

func TestPlayButtonsKeepTickAndPrivacy(t *testing.T) {
	rig := newRig(t, one(act("Jump", Button, "Key.Space")))
	s := rig.s
	h := s.StartFixedHistory().(*fixedHistory)
	c := inputactions.Command{Owner: ids.NodeID{Hi: 1}, Placement: ids.NodeID{Lo: 2}, Document: ids.AssetID{Lo: 3}, Action: "open", Sequence: 1<<60 + 7}
	s.Record(RecordMeta{Seed: 42, Project: "game", FixedHz: 60})
	rig.frame(1, "Jump")
	h.RecordButton(c)
	c.Sequence++
	c.Action = "close"
	h.RecordButton(c)
	h.ObserveTick(1)
	explicit, err := s.FinishRecording()
	if err != nil {
		t.Fatal(err)
	}
	prefix := func(tick int) []byte {
		t.Helper()
		data, err := h.Prefix("game", 42, 60, tick)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := prefix(1)
	check := func(data []byte, count int) {
		t.Helper()
		r, err := DecodeRecording(data)
		if err != nil || len(r.commands) != count {
			t.Fatal(err, string(data))
		}
		for i, x := range r.commands {
			if x.Sequence != 1<<60+7+uint64(i) || x.Tick != uint32(1+i/2) || x.Action != []string{"open", "close", "new"}[i] {
				t.Fatal(x)
			}
		}
	}
	check(explicit, 2)
	check(first, 2)
	c.Sequence++
	c.Action = "old"
	h.RecordButton(c)
	h.ObserveTick(2)
	c.Action = "new"
	h.RecordButton(c)
	h.ObserveTick(2)
	check(prefix(2), 3)
	if !bytes.Equal(first, prefix(1)) {
		t.Fatal("branch affected previous prefix")
	}
	c.Sequence++
	c.Payload = "private"
	h.RecordButton(c)
	h.ObserveTick(3)
	if data, err := h.Prefix("game", 42, 60, 3); err == nil || data != nil || len(h.pending) != 0 || bytes.Contains(prefix(2), []byte("private")) {
		t.Fatal("payload escaped")
	}
	c.Payload = ""
	h.RecordCommand(c)
	h.ObserveTick(3)
	if data, err := h.Prefix("game", 42, 60, 3); err == nil || data != nil {
		t.Fatal("unclassified empty text escaped")
	}
	h.ObserveTick(3)
	check(prefix(3), 3)
}

func TestRecordingRequiresExactPackages(t *testing.T) {
	cfg := one(act("Jump", Button, "Key.Space"))
	v1 := ids.ContentSet{Compatibility: strings.Repeat("a", 64), Generation: strings.Repeat("b", 64)}
	v2 := v1
	v2.Generation = strings.Repeat("c", 64)
	src := newRig(t, cfg)
	src.s.world = engine.NewWorld("source")
	src.s.world.SetView(engine.ContentSetID, v1)
	h := src.s.StartFixedHistory()
	src.s.Record(RecordMeta{Project: "example", Seed: 12, FixedHz: 60})
	src.frame(1, "Jump")
	h.ObserveTick(1)
	prefix, err := h.Prefix("example", 12, 60, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{prefix, src.s.StopRecording()} {
		s := newRig(t, cfg).s
		s.world = engine.NewWorld("target")
		s.world.SetView(engine.ContentSetID, v2)
		if _, err := s.Replay(data); err == nil || s.Replaying() {
			t.Fatal("replay accepted different packages")
		}
		s.world.SetView(engine.ContentSetID, v1)
		if _, err := s.Replay(data); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"xyz", v1.Generation + "\ncontent " + v1.Compatibility + " " + v1.Generation} {
			if _, err := DecodeRecording(bytes.Replace(data, []byte(v1.Generation), []byte(bad), 1)); err == nil {
				t.Fatal("accepted invalid package header")
			}
		}
	}
}
