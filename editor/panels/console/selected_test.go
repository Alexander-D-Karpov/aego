package console

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func TestSelectedRenderEntrySurvivesClearAndRingWrap(t *testing.T) {
	s := NewSink(16)
	lg := log.New(s)
	lg.Log(log.Render, log.Error, "shader candidate failed", log.F("code", "SHD009"), log.F("file", "assets/postfx/cold"), log.F("line", 0), log.F("err", "GL33 link/layout: MAT004: postfx shader cannot draw sprite geometry"), log.F("asset", "45e397813812442d994a810000000001"))
	selected := s.Snapshot(nil)[0]
	m := selected.Message()
	if m.Level != "ERROR" || m.Channel != "render" || m.Code != "SHD009" || m.Cause != "MAT004" || m.Path != "assets/postfx/cold" || m.Line != 0 || m.Asset == "" {
		t.Fatalf("%+v", m)
	}
	p := New(s)
	p.refresh()
	p.selected, p.selectedID = 0, selected.ID
	for n := 0; n < 32; n++ {
		lg.Log(log.Game, log.Info, "another entry", log.F("n", n))
	}
	p.refresh()
	if p.selected != -1 {
		t.Fatal("selection moved to another entry")
	}
	s.Clear()
	if !strings.Contains(selected.details(), "MAT004") || len(s.Snapshot(nil)) != 0 {
		t.Fatal("lost selected snapshot after Clear")
	}
	for _, x := range s.ring {
		if x.Text != "" {
			t.Fatal("Clear retained text references")
		}
	}
}

type consoleNav []context.Location

func (n *consoleNav) Open(l context.Location) { *n = append(*n, l) }

func TestConsoleKeyboard(t *testing.T) {
	s := NewSink(128)
	lg := log.New(s)
	const scenario = "tests/scenarios/airlock.scenario.json"
	lg.Log(log.Game, log.Error, "first", log.F("code", "AES6001"), log.F("file", "scripts/storm.aes"), log.F("line", 5), log.F("column", 9))
	for i := 1; i <= 60; i++ {
		lg.Log(log.Game, log.Error, "scenario", log.F("file", scenario), log.F("line", i))
	}
	p := New(s)
	var nav consoleNav
	p.Navigation = &nav
	ui := core.New(text.NewFont(14, 1, 16, 12))
	press := func(k input.Scancode, focused bool) {
		var in input.State
		in.ApplyKeyDown(k, 0, 0, false)
		ui.Begin(&in, mathx.V2(280, 190), 1)
		ui.PushCursor(core.Cursor{W: 280, RowH: ui.Theme.RowHeight})
		p.Draw(&services.Frame{UI: ui, Focused: focused}, mathx.Rect{W: 280, H: 190})
		ui.PopCursor()
		ui.End()
	}
	press(input.KeyUp, true)
	if p.scroll <= 0 || p.follow {
		t.Fatal("end not in view")
	}
	press(input.KeyF1, true)
	press(input.KeyEnter, false)
	press(input.KeyEnter, true)
	press(input.KeyHome, true)
	if p.scroll != 0 {
		t.Fatal(p.scroll)
	}
	press(input.KeyF1, true)
	press(input.KeyKPEnter, true)
	press(input.KeyDown, true)
	press(input.KeyEnter, true)
	p.search = "first"
	press(input.KeyEnter, true)
	if p.selected >= 0 {
		t.Fatal("hidden entry remained accessible")
	}
	want := []context.Location{context.DocsAt(context.GuideTests, ""), context.At(scenario, 60, 1), context.DocsAt("AES6001", "AES6001"), context.At("scripts/storm.aes", 5, 9), context.At(scenario, 1, 1)}
	if !slices.Equal(nav, want) {
		t.Fatal(nav)
	}
}
