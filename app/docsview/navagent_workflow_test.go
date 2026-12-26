//go:build aego_editor

package docsview

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
)

func TestNavAgentTryCompletesPatrolAroundOccupiedCells(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := p.Docs().Get("tiles.NavAgent2D")
	if !ok {
		t.Fatal("missing navigation agent demo")
	}
	code, err := p.TryCode(e.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	req, err := json.Marshal(map[string]any{"code": code, "scene": e.Try, "select": e.TrySelect, "artifacts": e.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	if r := a.Call("load", req); r.Error != "" {
		t.Fatal(r.Error)
	}
	if err := a.Step(1); err != nil {
		t.Fatal(err)
	}
	sc := a.session.Controller().Scene()
	h := sc.Find(sc.Root(), "Agent")
	tm, ok := scene.Get[tiles.Tilemap2D](sc, sc.Find(sc.Root(), "Walls"))
	if !ok {
		t.Fatal("missing navigation tilemap")
	}
	layer, err := tm.LayerStateChecked()
	if err != nil {
		t.Fatal(err)
	}
	outbound := false
	for i := 0; i < 480; i++ {
		if err := a.Step(1); err != nil {
			t.Fatal(err)
		}
		pos := sc.WorldPosition(h)
		cell := layer.Grid.LocalToCell(pos)
		if !layer.GetCell(cell).IsEmpty() {
			t.Fatalf("entered wall at %v", pos)
		}
		if pos.X > 9.25 {
			outbound = true
		}
		if outbound && pos.X < 1.75 {
			return
		}
	}
	t.Fatalf("patrol did not finish both legs: far end reached=%t, position=%v", outbound, sc.WorldPosition(h))
}
