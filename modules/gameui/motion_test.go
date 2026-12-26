package gameui

import (
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestPauseDialogReversal(t *testing.T) {
	h, k, s := controls(t, controlSource(
		"button rect=[0,0,80,40] menu=true target=node(\"00000000000000000000000000000002\")",
		"dialog rect=[100,20,100,100] duration=0.3 pause=true",
	))
	h.world = engine.NewWorld("pause")
	tm := h.world.Time
	var end, cancel int
	h.Listen(s.node, s.at(k, 2).key, TransitionEnd, AtTarget, func(*UIEvent) { end++ })
	h.Listen(s.node, s.at(k, 2).key, TransitionCancel, AtTarget, func(*UIEvent) { cancel++ })
	tm.SetScale(.25)
	var modal inputactions.ModalState = h
	if modal.ModalOpen() {
		t.Fatal("inactive dialog hid gameplay input")
	}
	h.sendTest(inputactions.Menu)
	w := &s.state[2]
	if tm.PauseCount() != 1 || !w.active || w.closing || !modal.ModalOpen() {
		t.Fatal("menu not opened")
	}
	h.present(.1, 0)
	v := w.progress
	if v <= 0 || v >= 1 || !h.dismiss(0) || !w.closing || w.progress != v || !modal.ModalOpen() {
		t.Fatal(v, w.motion)
	}
	h.present(.05, 0)
	if w.progress >= v {
		t.Fatal("close did not reverse")
	}
	v = w.progress
	var in raw.State
	claims := testInput{}
	h.Route(0, true, 0, &in, &claims)
	if !claims.blocked || !h.show(s.at(k, 1), 0, s.template.Items[2].Element.ID) || w.progress != v || tm.PauseCount() != 1 {
		t.Fatal("lost pause while closing")
	}
	for range 5 {
		h.present(.1, 0)
	}
	if h.finished != 1 || h.interrupted != 2 || w.progress != 1 {
		t.Fatal(h.finished, h.interrupted, w.motion)
	}
	tm.SetPaused(true)
	h.SetReducedMotion(true)
	if !h.dismiss(0) || tm.PauseCount() != 0 || !tm.Paused() || h.finished != 2 || modal.ModalOpen() {
		t.Fatal("manual pause lost")
	}
	tm.SetPaused(false)
	if end != 2 || cancel != 2 {
		t.Fatal("duplicate completion", end, cancel)
	}
	if tm.Scale() != .25 || tm.Paused() {
		t.Fatal("wrong base scale")
	}
	h.sendTest(inputactions.Menu)
	h.close()
	if tm.Paused() {
		t.Fatal("owner leaked")
	}
}
