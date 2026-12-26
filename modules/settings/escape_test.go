package settings

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	es "go.akarpov.ru/aego/engine/settings"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
)

func TestEscapeOpeningEdgeDoesNotAlsoCloseView(t *testing.T) {
	world := engine.NewWorld("game")
	view := NewView(&es.Store{}, world)
	ui := core.New(nil)
	var in raw.State
	draw := func() {
		// A small surface exercises the menu keyboard dispatch without a text atlas.
		size := mathx.Vec2{X: 128, Y: 96}
		ui.Begin(&in, size, 1)
		view.DrawUI(ui, size)
		ui.End()
	}
	nextFrame := func() {
		world.Time.Begin(1.0 / 60)
		in.BeginFrame()
	}

	nextFrame()
	in.ApplyKeyDown(raw.KeyEscape, 0, 0, false)
	view.Open() // Gameplay Update bound to Escape / Start.
	draw()      // RenderUI receives the same input snapshot.
	if !view.Opened() || !world.Time.Paused() {
		t.Fatal("opening Escape was handled twice")
	}
	nextFrame()
	in.ApplyKeyDown(raw.KeyEscape, 0, 0, true)
	draw()
	if !view.Opened() {
		t.Fatal("keyboard repeat closed the settings menu")
	}
	in.ApplyKeyUp(raw.KeyEscape, 0, 0)
	nextFrame()
	in.ApplyKeyDown(raw.KeyEscape, 0, 0, false)
	in.ApplyKeyUp(raw.KeyEscape, 0, 0)
	draw()
	if view.Opened() || world.Time.Paused() {
		t.Fatal("a fresh Escape tap while paused must close the menu and resume gameplay")
	}
}

func TestSettingsOwnOnlyTheirPause(t *testing.T) {
	w := engine.NewWorld("game")
	v := NewView(&es.Store{}, w)
	w.Time.SetScale(.25)
	var in raw.State
	v.HandleInput(&in, true)
	if !v.Opened() || w.Time.PauseCount() != 1 {
		t.Fatal("F10 did not pause")
	}
	w.Time.SetPaused(true)
	confirm := w.Time.AcquirePause()
	v.HandleInput(&in, true)
	if v.Opened() || !w.Time.ManualPaused() || w.Time.PauseCount() != 1 {
		t.Fatal("F10 took another pause")
	}
	w.Time.SetPaused(false)
	if !w.Time.Paused() || !w.Time.ReleasePause(confirm) || w.Time.Paused() || w.Time.Scale() != .25 {
		t.Fatal("wrong final time")
	}
}
