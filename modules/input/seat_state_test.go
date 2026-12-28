package input

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestSeatCaptureAndHandoff(t *testing.T) {
	s, in, frame := makeLobby(t, "pads", 2)
	in.ApplyPadAdded(917, "trust nothing")
	in.ApplyPadButton(917, raw.PadStart, true)
	frame()
	in.ApplyPadButton(917, raw.PadStart, false)
	frame()
	s.ReadyP(0, true)
	s.SetLayout("auto", lp.Viewports{})
	id := ids.NewNodeID()
	s.SeatActor(0, id)
	w := engine.NewWorld("session")
	w.SetService(ServiceID, s)
	out := save.NewWriter(&aetext.Node{}, nil)
	sec := seatSection{&Module{cfg: s.cfg}}
	if err := sec.Save(w, out); err != nil {
		t.Fatal(err)
	}
	rd := save.NewReader(out.Node(), nil)
	for _, k := range []string{"device", "generation", "trust nothing", "devs", "bindings"} {
		if strings.Contains(strings.ToLower(rd.String("session", "")), k) {
			t.Fatal("save contains", k)
		}
	}
	if err := sec.ValidateSaved(out.Node()); err != nil {
		t.Fatal(err)
	}
	fresh, _, _ := makeLobby(t, "pads", 2)
	dest := engine.NewWorld("other scene")
	dest.SetService(ServiceID, fresh)
	payload := s.PortalSeats()
	var state seatState
	if json.Unmarshal([]byte(payload), &state) != nil || !state.Seats[0].Actor.IsZero() || strings.Contains(payload, "trust nothing") {
		t.Fatal("portal leaked local identity", payload)
	}
	remote, _, _ := makeLobby(t, "pads", 2)
	if !remote.RestorePortalSeats(payload) || remote.Seat(0).Status != lp.Reserved || remote.SessionOwner() != -1 {
		t.Fatal("unplugged pad", remote.Seat(0))
	}
	if remote.RestorePortalSeats("{}") || remote.RestorePortalSeats(strings.Repeat("x", 4097)) || remote.Seat(0).Status != lp.Reserved {
		t.Fatal("invalid state mutated seat")
	}
	carry := s.KeepSeats()
	s.LeaveP(0)
	carry(fresh)
	if fresh.Seat(0).Status != lp.Ready || !fresh.Seat(0).Actor.IsZero() || fresh.ActiveDevice(0) != 1 || fresh.Layout() != "auto" {
		t.Fatal(fresh.Seat(0))
	}
	for range 2 {
		if err := sec.Load(dest, rd); err != nil || fresh.Seat(0).Actor != id || fresh.Seat(0).Status != lp.Ready {
			t.Fatal(err, fresh.Seat(0))
		}
	}
	if err := sec.Load(w, rd); err != nil || s.SessionOwner() != -1 || s.Seat(0).Status != lp.Reserved {
		t.Fatal(err, s.Seat(0))
	}
	out.Node().Fields[0].Value = aetext.String("{}")
	if sec.ValidateSaved(out.Node()) == nil || sec.Load(dest, rd) == nil || fresh.Seat(0).Status != lp.Ready {
		t.Fatal("invalid session was accepted")
	}
}

func TestReplayLogicalSeats(t *testing.T) {
	s, in, frame := makeLobby(t, "pads", 2)
	s.Record(RecordMeta{Project: "relay", Seed: 49, FixedHz: 60})
	var want []seatState
	for f := range 9 {
		switch f {
		case 0:
			in.ApplyPadAdded(71, "pad")
			in.ApplyPadButton(71, raw.PadStart, true)
		case 1:
			in.ApplyPadButton(71, raw.PadStart, false)
		case 2:
			in.ApplyPadButton(71, raw.PadA, true)
		case 3:
			in.ApplyPadButton(71, raw.PadA, false)
			s.SetLayout("vertical", lp.Viewports{})
			s.SeatActor(0, ids.NewNodeID())
		case 5:
			in.ApplyPadRemoved(71)
		case 7:
			s.LeaveP(0)
		}
		frame()
		s.Tick()
		want = append(want, s.logicalSeats())
		s.EndTick()
	}
	data, err := s.FinishRecording()
	if err != nil || !bytes.HasPrefix(data, []byte(seatHeader)) {
		t.Fatalf("encode: %v", err)
	}
	for _, fps := range []int{30, 60, 144} {
		p, _, draw := makeLobby(t, "pads", 2)
		if _, err := p.Replay(data); err != nil {
			t.Fatal(err)
		}
		count := 0
		for i, w := range want {
			for count*60 < (i+1)*fps {
				draw()
				count++
			}
			snap := p.Capture(nil)
			for range 2 {
				p.Restore(snap)
				p.Tick()
				if got := p.logicalSeats(); got != w {
					t.Fatalf("%d fps tick %d: %+v want %+v", fps, i, got, w)
				}
				p.EndTick()
			}
		}
		p.StopReplay()
		if p.Seat(0).Occupied() {
			t.Fatal("retained virtual seat")
		}
	}
	for _, v := range [][]byte{bytes.Replace(data, []byte(seatHeader), []byte(commandHeader), 1), append(bytes.Clone(data), "l !\n"...), bytes.Replace(data, []byte("players 2"), []byte("players 1"), 1)} {
		if _, err := DecodeRecording(v); err == nil {
			t.Fatal("corrupt track accepted")
		}
	}
}
