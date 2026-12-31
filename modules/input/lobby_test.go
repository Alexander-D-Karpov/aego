package input

import (
	"testing"

	lp "go.akarpov.ru/aego/contracts/localplay"
	raw "go.akarpov.ru/aego/platform/input"
)

func makeLobby(t *testing.T, mode string, n int) (*Service, *raw.State, func()) {
	t.Helper()
	c := Default()
	c.Players = n
	c.Lobby = mode
	c.Actions = append(c.Actions, act("Attack", Button, "Key.Enter", "Pad.Start"), act("Use", Button, "Pad.A", "Key.Space"))
	c.Contexts[0].Actions = append(c.Contexts[0].Actions, "Attack")
	c.Contexts = append(c.Contexts, Context{Name: "pack", Priority: 10, Consume: true, Actions: []string{"Use"}})
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	s := NewService(c, UserKeys{})
	t.Cleanup(s.Close)
	in := new(raw.State)
	step := func() { s.Frame(in, Clock{}); in.BeginFrame() }
	return s, in, step
}
func TestLobbyJoinOrderAndContexts(t *testing.T) {
	s, in, step := makeLobby(t, "pads", 2)
	for i := range 3 {
		in.ApplyPadAdded(uint32(23+i), "twin")
	}
	in.ApplyPadButton(23, raw.PadA, true)
	in.ApplyKeyDown(raw.KeyEnter, 0, 0, false)
	step()
	if s.SessionOwner() != -1 {
		t.Fatal("implicit join")
	}
	in.ApplyPadButton(23, raw.PadA, false)
	in.ApplyPadButton(24, raw.PadStart, true)
	in.ApplyPadButton(23, raw.PadStart, true)
	in.ApplyPadButton(25, raw.PadStart, true)
	step()
	if _, msg := s.LobbyNotice(); msg != "full" || s.ActiveDevice(0) != 2 || s.ActiveDevice(1) != 1 || s.Seat(0).Status != lp.Joined || s.SessionOwner() != 0 {
		t.Fatal(msg, s.lobby)
	}
	step()
	for id := uint32(23); id <= 25; id++ {
		in.ApplyPadButton(id, raw.PadStart, false)
	}
	step()
	for id := uint32(23); id < 25; id++ {
		in.ApplyPadButton(id, raw.PadA, true)
	}
	step()
	s.Tick()
	for p := range 2 {
		if s.PressedP(p, "Jump") || s.PressedP(p, "Attack") || s.Seat(p).Status != lp.Ready {
			t.Fatal("edge leaked", p)
		}
	}
	s.EndTick()
	for id := uint32(23); id < 25; id++ {
		in.ApplyPadButton(id, raw.PadA, false)
	}
	step()
	if !s.SetContextsP(1, "pack") || s.SetContextsP(1, "absent") {
		t.Fatal("seat context")
	}
	for id := uint32(23); id < 25; id++ {
		in.ApplyPadButton(id, raw.PadA, true)
	}
	step()
	if !s.PressedP(0, "Jump") || s.PressedP(1, "Jump") || !s.PressedP(1, "Use") || s.PressedP(0, "Use") {
		t.Fatal("consumption leaked")
	}
	snap := s.Capture(nil)
	s.LeaveP(1)
	s.Restore(snap)
	if !s.HeldP(1, "Use") || s.contextOrder(1)[0] != 1 {
		t.Fatal("rewind")
	}
}
func TestLobbyDisconnectAndExplicitRejoin(t *testing.T) {
	s, in, step := makeLobby(t, "pads", 3)
	for id := uint32(1); id <= 3; id++ {
		in.ApplyPadAdded(id, "identical")
		in.ApplyPadButton(id, raw.PadStart, true)
	}
	step()
	for id := uint32(1); id <= 3; id++ {
		in.ApplyPadButton(id, raw.PadStart, false)
		s.ReadyP(int(id)-1, true)
	}
	step()
	in.ApplyPadAxis(1, raw.PadLeftX, .8)
	in.ApplyPadButton(1, raw.PadA, true)
	step()
	if s.AxisP(0, "Move") == 0 || !s.PressedP(0, "Jump") {
		t.Fatal("device did not reach seat")
	}
	in.ApplyPadRemoved(1)
	in.ApplyPadRemoved(2)
	in.ApplyPadAdded(2, "identical")
	in.ApplyPadAdded(1, "identical")
	in.ApplyPadButton(1, raw.PadX, true)
	step()
	s.Tick()
	if s.Seat(0).Status != lp.Reserved || s.Seat(1).Status != lp.Reserved || s.SessionOwner() != 2 || s.AxisP(0, "Move") != 0 || s.HeldP(0, "Jump") || s.PressedP(0, "Jump") || s.BufferedP(0, "Jump", 1) {
		t.Fatal(s.lobby)
	}
	s.EndTick()
	in.ApplyPadButton(2, raw.PadStart, true)
	step()
	if s.RejoinSelection(1) != 0 || s.Seat(0).Connected() {
		t.Fatal(s.lobby)
	}
	in.ApplyPadButton(2, raw.PadStart, false)
	in.ApplyPadButton(2, raw.PadRight, true)
	step()
	in.ApplyPadButton(2, raw.PadStart, true)
	step()
	if s.ActiveDevice(1) != 1 || s.Seat(1).Status != lp.Joined || s.SessionOwner() != 2 {
		t.Fatal(s.lobby)
	}
	if !s.LeaveP(1) || s.LeaveP(1) || s.Seat(1).Status != lp.Free || s.ActiveDevice(2) != 3 || s.Seat(2).Status != lp.Ready {
		t.Fatal("renumbered")
	}
}
func TestKeyboardAndPad(t *testing.T) {
	s, in, step := makeLobby(t, "mixed", 2)
	in.ApplyPadAdded(9, "pad")
	in.ApplyPadButton(9, raw.PadStart, true)
	in.ApplyKeyDown(raw.KeyEnter, 0, 0, false)
	step()
	if s.ActiveDevice(0) != DeviceKeyboard || s.ActiveDevice(1) != 1 || s.SessionOwner() != 1 {
		t.Fatal(s.lobby)
	}
	in.ApplyKeyUp(raw.KeyEnter, 0, 0)
	in.ApplyPadButton(9, raw.PadStart, false)
	step()
	in.ApplyKeyDown(raw.KeySpace, 0, 0, false)
	in.ApplyPadButton(9, raw.PadA, true)
	step()
	in.ApplyKeyUp(raw.KeySpace, 0, 0)
	in.ApplyPadButton(9, raw.PadA, false)
	step()
	in.ApplyKeyDown(raw.KeyD, 0, 0, false)
	in.ApplyPadAxis(9, raw.PadLeftX, -.8)
	step()
	if s.AxisP(0, "Move") <= 0 || s.AxisP(1, "Move") >= 0 {
		t.Fatal(s.lobby)
	}
}

func TestPracticeAdapterUsesRealSeatRouting(t *testing.T) {
	s, in, step := makeLobby(t, "title", 2)
	if !s.StartLobby("practice") {
		t.Fatal("practice")
	}
	tap := func(k raw.Scancode) {
		in.ApplyKeyDown(k, 0, 0, false)
		in.ApplyKeyUp(k, 0, 0)
		step()
		step()
	}
	tap(raw.KeyJ)
	tap(raw.KeyK)
	if s.Seat(1).Status != lp.Ready || in.PadConnected(raw.MaxPads-1) || s.in == in {
		t.Fatal(s.lobby)
	}
	gen := s.in.PadGeneration(raw.MaxPads - 1)
	tap(raw.KeyU)
	if s.Seat(1).Status != lp.Reserved {
		t.Fatal(s.lobby)
	}
	tap(raw.KeyJ)
	if s.Seat(1).Status != lp.Reserved || s.in.PadGeneration(raw.MaxPads-1) == gen {
		t.Fatal(s.lobby)
	}
	tap(raw.KeyJ)
	tap(raw.KeyK)
	if s.Seat(1).Status != lp.Ready {
		t.Fatal(s.lobby)
	}
	for i := range raw.MaxPads {
		in.ApplyPadAdded(uint32(i+1), "real")
	}
	tap(raw.KeyJ)
	if s.in != in || s.Seat(1).Status != lp.Reserved {
		t.Fatal("overlaid physical controller")
	}
}

func TestSharedTitleControllerReconnect(t *testing.T) {
	s, in, step := makeLobby(t, "title", 2)
	for _, id := range []uint32{22, 59} {
		in.ApplyPadAdded(id, "Radio")
		step()
		in.ApplyPadButton(id, raw.PadStart, true)
		step()
		if !s.PressedP(0, "Attack") || s.ActiveDevice(0) != 1 || s.PressedP(1, "Attack") {
			t.Fatalf("shared title did not reclaim pad %d: devices %v, owners %v", id, s.device, s.devs)
		}
		in.ApplyPadRemoved(id)
		step()
		if s.HeldP(0, "Attack") {
			t.Fatal("stuck title action")
		}
	}
}
