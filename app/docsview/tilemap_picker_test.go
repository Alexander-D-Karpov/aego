//go:build aego_editor

package docsview

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
)

func TestTileSetPickerUsesCurrentProjectAndHistory(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := p.Docs().Get("tiles.Tilemap2D")
	if !ok {
		t.Fatal("missing tilemap fixture")
	}
	a, err := New(Options{Headless: true, FrameTime: 1.0 / 60, Width: 1400, Height: 1200})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	code, err := p.TryCode(e.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(request{Scene: e.Try, Select: e.TrySelect, Code: code, Artifacts: e.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if r := a.Call("load", payload); r.Error != "" {
		t.Fatal(r.Error)
	}
	step := func() {
		t.Helper()
		if err := a.Step(2); err != nil {
			t.Fatal(err)
		}
	}
	step()
	const primary = "aef20000000000000000000000000002"
	const alternate = "aef20000000000000000000000000004"
	current := func() any {
		t.Helper()
		i, err := a.inspectTry(e.ID, []string{e.ID + ".Tileset"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return i.Observables[e.ID+".Tileset"]
	}
	if got := current(); got != primary {
		t.Fatalf("initial tileset %v", got)
	}
	s := a.session
	for _, bad := range []string{"bad", "aef20000000000000000000000000003", "beef0000000000000000000000000000"} {
		if err := s.SetString(e.ID, "Tileset", bad); err == nil || s.State().CanUndo {
			t.Fatalf("invalid TileSet %q reached History", bad)
		}
	}
	field, ok := a.insp.AssetFieldRect("tileset")
	if !ok {
		t.Fatal("TileSet field is absent")
	}
	mouse := a.e.Platform().(*headless.Platform)
	click := func(x, y float32) {
		t.Helper()
		m := input.MouseEvent{Pos: mathx.V2(x, y), Button: input.MouseLeft}
		for _, kind := range []platform.EventKind{platform.EvMouseMove, platform.EvMouseDown, platform.EvMouseUp} {
			mouse.Push(platform.Event{Kind: kind, Mouse: m})
			step()
		}
	}
	click(field.X+field.W+4+1.5*field.H, field.Y+field.H/2)
	if !a.ui.AnyPopup() {
		t.Fatal("TileSet picker did not open")
	}
	// Below search and None, compatible project assets appear in mount order.
	row := 0
	found := false
	for _, entry := range a.loader.Index().Entries() {
		if entry.Kind != asset.ArtTileSet {
			continue
		}
		if entry.ID.String() == alternate {
			found = true
			break
		}
		row++
	}
	if !found {
		t.Fatal("alternate TileSet missing from prepared package")
	}
	th := a.ui.Theme
	y := field.Y + field.H + th.Padding + th.RowHeight + th.Spacing + (th.RowHeight+8+th.Spacing)*float32(1+row) + (th.RowHeight+8)/2
	click(min(field.X+30, float32(a.opt.Width)-250), y)
	if got := current(); got != alternate || a.ui.AnyPopup() {
		t.Fatalf("picked %v, want limestone; field=%v row=%d y=%g", got, field, row, y)
	}
	if err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	step()
	if got := current(); got != primary {
		t.Fatalf("undo restored %v", got)
	}
	if err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	step()
	if got := current(); got != alternate {
		t.Fatalf("redo restored %v", got)
	}
}
