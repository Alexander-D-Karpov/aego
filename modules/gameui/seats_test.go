package gameui

import (
	"testing"

	nav "go.akarpov.ru/aego/contracts/inputactions"
	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
)

type sessionFixture struct{ owner int }

func (*sessionFixture) Players() int        { return 2 }
func (*sessionFixture) Seat(p int) lp.Seat  { return lp.Seat{Status: lp.Ready} }
func (s *sessionFixture) SessionOwner() int { return s.owner }
func (*sessionFixture) Layout() string      { return "vertical" }
func (*sessionFixture) Output(p, w, h int) mathx.Rect {
	a, _ := lp.Divide("vertical", 3, w, h, lp.Viewports{})
	return a[p]
}

func TestSeatPointerAndOwnership(t *testing.T) {
	h, _, nodes := newScreens(t)
	h.world = engine.NewWorld("seat")
	h.world.SetView(lp.ServiceID, lp.Session(&sessionFixture{}))
	h.BeginInput(nav.Surface{Width: 201, Height: 80, Density: 1})
	s, _ := h.arena.Get(h.roots[nodes[1]])
	if s.viewport.Output.X != 100 || s.viewport.Output.W != 101 {
		t.Fatal(s.viewport)
	}
	var in raw.State
	press := raw.MouseEvent{Pos: mathx.Vec2{X: 115, Y: 17}, Button: raw.MouseLeft, PointerID: 4, Touch: true}
	in.ApplyPointer(press, true)
	for p := range 2 {
		h.Route(p, p == 0, 0, &in, &testInput{})
	}
	if !h.inputs[1].pointerOwned || h.inputs[0].pointerOwned {
		t.Fatal("touch owner", h.inputs)
	}
	in.BeginFrame()
	in.ApplyPointer(press, false)
	for p := range 2 {
		h.Route(p, p == 0, 0, &in, &testInput{})
	}
	if len(h.pending) != 1 || h.pending[0].event.Player != 1 {
		t.Fatal("touch hit wrong scope", h.pending)
	}
	h.pending = nil
	in.BeginFrame()
	in.ApplyMouseDown(press.Pos, raw.MouseLeft)
	h.Route(0, true, 0, &in, &testInput{})
	if h.inputs[0].pointerOwned {
		t.Fatal("mouse captured other player's widget")
	}
	in.BeginFrame()
	in.ApplyMouseUp(press.Pos, raw.MouseLeft)
	h.Route(0, true, 0, &in, &testInput{})
	if len(h.pending) != 0 {
		t.Fatal("mouse clicked other player's widget")
	}
}
func TestOneSharedActionAndDisconnect(t *testing.T) {
	h, _, nodes := newScreens(t)
	h.world = engine.NewWorld("seat")
	h.world.SetView(lp.ServiceID, lp.Session(&sessionFixture{}))
	r, _ := scene.Get[UIRoot](h.scene, nodes[0])
	r.Player = -1
	h.BeginInput(nav.Surface{Width: 200, Height: 80, Density: 1})
	key := h.roots[nodes[0]]
	s, _ := h.arena.Get(key)
	for p := range 2 {
		h.inputs[p].focus = s.at(key, 1)
		h.Route(p, p == 0, 0, &raw.State{}, &testInput{cmd: nav.Submit, pressed: true})
	}
	if len(h.pending) != 1 || h.pending[0].event.Player != 0 {
		t.Fatal("global submit", h.pending)
	}
	h.inputs[1].drag.source = h.inputs[1].focus
	h.SeatChanged(1, lp.Seat{Status: lp.Reserved}, 0)
	if !h.inputs[1].drag.source.slot.IsZero() || len(h.pending) != 1 {
		t.Fatal("device loss")
	}
}

func TestSharedTouchFollowsOwnerAcrossReservedArea(t *testing.T) {
	h, k, s := controls(t, controlSource(`button rect=[285,30,80,40] action="reply"`))
	h.order = []slot{k}
	s.root.Player = -1
	lobby := &sessionFixture{owner: 1}
	h.session = lobby
	var in raw.State
	tap := func(id int32) {
		e := raw.MouseEvent{Pos: mathx.Vec2{X: 320, Y: 50}, Button: raw.MouseLeft, PointerID: id, Touch: true}
		for _, down := range []bool{true, false} {
			h.lastSubmit = target{}
			in.BeginFrame()
			in.ApplyPointer(e, down)
			h.Route(0, true, 0, &in, &testInput{})
			if lobby.owner == 1 {
				h.Route(1, false, 0, &in, &testInput{})
			}
		}
	}
	tap(7)
	if len(h.pending) != 1 || h.pending[0].player != 1 {
		t.Fatal("wrong first owner", h.pending)
	}
	lobby.owner = 0
	h.SeatChanged(1, lp.Seat{Status: lp.Reserved}, 0)
	tap(8)
	if len(h.pending) != 2 || h.pending[1].player != 0 {
		t.Fatal("unreachable shared button after disconnect", h.pending)
	}
}

func TestGlobalPauseLosesOwner(t *testing.T) {
	h, k, s := controls(t, controlSource(
		"button rect=[0,0,80,40] menu=true target=node(\"00000000000000000000000000000002\")",
		"dialog rect=[100,20,100,100] duration=0.3 pause=true",
	))
	h.world = engine.NewWorld("pause")
	session := &sessionFixture{owner: 1}
	h.session = session
	s.root.Player = -1
	menu := func(p int) bool { return h.show(s.at(k, 1), p, s.template.Items[2].Element.ID) }
	if menu(0) || !menu(1) || menu(1) || h.world.Time.PauseCount() != 1 {
		t.Fatal("global pause acquired twice or by another seat")
	}
	session.owner = 0
	h.SeatChanged(1, lp.Seat{Status: lp.Reserved}, 0)
	if h.world.Time.Paused() || s.modal() >= 0 || !menu(0) {
		t.Fatal("pause inaccessible after disconnect")
	}
	h.close()
}
