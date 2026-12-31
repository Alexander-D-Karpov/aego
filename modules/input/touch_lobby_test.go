package input

import (
	"testing"

	lp "go.akarpov.ru/aego/contracts/localplay"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestTouchEntryIsExplicit(t *testing.T) {
	for _, mode := range []string{"mixed", "pads", "practice", "mixedTouch"} {
		t.Run(mode, func(t *testing.T) {
			s, in, step := makeLobby(t, "title", 2)
			if !s.StartLobby(mode) {
				t.Fatal("cannot start", mode)
			}
			tap := func(touch, cancel bool) {
				event := raw.MouseEvent{Button: raw.MouseLeft, Touch: touch, PointerID: 1}
				in.ApplyPointer(event, true)
				event.Cancelled = cancel
				in.ApplyPointer(event, false)
				step()
			}
			tap(false, false)
			tap(true, true)
			if s.SessionOwner() != -1 {
				t.Fatal("mouse or cancelled touch joined a player")
			}
			tap(true, false)
			if mode != "mixedTouch" {
				if s.SessionOwner() != -1 {
					t.Fatal("unexpected touch join")
				}
				return
			}
			if s.Seat(0).Status != lp.Joined || s.acceptSeat(0) {
				t.Fatal(s.Seat(0))
			}
			confirm := raw.MouseEvent{Button: raw.MouseLeft, Touch: true, PointerID: 7}
			in.ApplyPointer(confirm, true)
			step()
			step()
			if s.Seat(0).Status != lp.Ready || s.acceptSeat(0) {
				t.Fatal("confirmation leaked to UI")
			}
			in.ApplyPointer(confirm, false)
			step()
			if !s.acceptSeat(0) {
				t.Fatal("no seat input after release")
			}
			snap := s.Capture(nil)
			if !s.LeaveP(0) {
				t.Fatal("cannot leave")
			}
			s.Restore(snap)
			if !s.acceptSeat(0) || s.SessionOwner() != 0 {
				t.Fatal("rewind lost the touchscreen seat")
			}
		})
	}
}
func TestTouchEntryKeepsSharedPadInput(t *testing.T) {
	s, in, step := makeLobby(t, "title", 2)
	if !s.StartLobby("mixedTouch") {
		t.Fatal("no mixedTouch lobby")
	}
	in.ApplyPadAdded(91, "pad")
	in.ApplyPadButton(91, raw.PadStart, true)
	step()
	in.ApplyPadButton(91, raw.PadStart, false)
	step()
	in.ApplyPadButton(91, raw.PadA, true)
	step()
	in.ApplyPadButton(91, raw.PadA, false)
	step()
	if !s.acceptSeat(1) {
		t.Fatal(s.Seat(1))
	}
	in.ApplyPointer(raw.MouseEvent{Button: raw.MouseLeft, Touch: true, PointerID: 7}, true)
	step()
	if s.Seat(0).Status != lp.Free || s.SessionOwner() != 1 {
		t.Fatal("stole touch on a shared screen")
	}
}
