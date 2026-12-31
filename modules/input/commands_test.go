package input

import (
	"bytes"
	"math"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/ids"
)

func TestCommandTrackBoundaries(t *testing.T) {
	s := newRig(t, one(act("Jump", Button, "Key.Space"))).s
	c := inputactions.Command{Owner: ids.NodeID{Hi: math.MaxUint64, Lo: 3}, Placement: ids.NodeID{Lo: 32}, Document: ids.AssetID{Lo: 99}, Payload: "λ\n🎚", Action: "rename", Sequence: 1<<60 + 42}
	s.Record(RecordMeta{Seed: 42})
	s.Tick()
	s.EndTick()
	s.Tick()
	s.RecordCommand(c)
	s.EndTick()
	data, err := s.FinishRecording()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Replay(data); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	if _, ok := s.NextCommand(); ok {
		t.Fatal("early command")
	}
	s.EndTick()
	k := s.Capture(nil)
	c.Tick = 2
	for range 2 {
		s.Restore(k)
		s.Tick()
		if out, ok := s.NextCommand(); !ok || out != c {
			t.Fatal(out, ok)
		}
		if _, ok := s.NextCommand(); ok {
			t.Fatal("duplicate command")
		}
		s.EndTick()
	}
	for _, bad := range [][]byte{bytes.Replace(data, []byte(commandHeader), []byte(recordHeader), 1), append(bytes.Clone(data), data[bytes.Index(data, []byte("\nc "))+1:]...), append(bytes.Clone(data), "c !\n"...)} {
		if _, err := DecodeRecording(bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	s.Record(RecordMeta{})
	s.Tick()
	for i := range maxTickCommands + 1 {
		c.Sequence = uint64(i) + 1
		s.RecordCommand(c)
	}
	if out, err := s.FinishRecording(); out != nil || err == nil {
		t.Fatal("partial recording exposed")
	}
}
