//go:build aego_editor

package docsview

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/modules/physics/components"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
)

func TestPolygonTryRejectsInvalidEditsAndUndoesVertexReplacement(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := p.Docs().Get(tiles.NamePolygonMesh)
	code, err := p.TryCode(entry.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	req, err := json.Marshal(map[string]any{"scene": entry.Try, "select": entry.TrySelect, "code": code})
	if err != nil {
		t.Fatal(err)
	}
	if r := a.Call("load", req); r.Error != "" {
		t.Fatal(r.Error)
	}
	read := func() int {
		t.Helper()
		if err := a.Step(4); err != nil {
			t.Fatal(err)
		}
		sc := a.session.Controller().Scene()
		v, ok := scene.Get[tiles.PolygonMesh2D](sc, sc.Find(sc.Root(), "PolygonMesh"))
		if !ok {
			t.Fatal("missing running polygon")
		}
		return len(v.Vertices)
	}
	set := func(v string) Reply {
		return a.Call("set", []byte(`{"component":"tiles.PolygonMesh2D","field":"Vertices","value":`+v+`}`))
	}
	for _, bad := range []string{`[]`, `[{"id":1,"id":2}]`, `[{"position":[0,null]}]`, `[{"typo":9}]`, `[{"id":1,"position":[0,0]},{"id":2,"position":[2,2]},{"id":3,"position":[0,2]},{"id":4,"position":[2,0]}]`} {
		if r := set(bad); r.Error == "" {
			t.Fatalf("accepted %s", bad)
		}
		if got := read(); got != 5 || a.session.State().CanUndo {
			t.Fatalf("failed edit changed polygon or history: %d", got)
		}
	}
	if r := set(`[{"id":1,"position":[0,0]},{"id":2,"position":[1,0]},{"id":3,"position":[0,1]}]`); r.Error != "" {
		t.Fatal(r.Error)
	}
	if got := read(); got != 3 {
		t.Fatalf("got %d vertices", got)
	}
	if r := a.Call("undo", nil); r.Error != "" {
		t.Fatal(r.Error)
	}
	if got := read(); got != 5 || a.session.State().CanUndo {
		t.Fatal("Undo did not restore the five-vertex source in one step")
	}
	if r := a.Call("redo", nil); r.Error != "" {
		t.Fatal(r.Error)
	}
	if got := read(); got != 3 {
		t.Fatal("Redo did not restore triangle")
	}
}

func TestPolygonColliderTryKeepsValidContourOnRejectedEdit(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := p.Docs().Get("physics.PolygonCollider2D")
	code, err := p.TryCode(entry.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	app := newHeadless(t)
	req, err := json.Marshal(map[string]any{"scene": entry.Try, "code": code, "select": entry.TrySelect, "artifacts": entry.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if r := app.Call("load", req); r.Error != "" {
		t.Fatal(r.Error)
	}
	vertices := func() int {
		t.Helper()
		if err := app.Step(4); err != nil {
			t.Fatal(err)
		}
		sc := app.session.Controller().Scene()
		c, ok := scene.Get[components.PolygonCollider2D](sc, sc.Find(sc.Root(), "Triangle"))
		if !ok {
			t.Fatal("missing collider")
		}
		return len(c.Points)
	}
	set := func(points string) Reply {
		return app.Call("set", []byte(`{"component":"physics.PolygonCollider2D","field":"Points","value":`+points+`}`))
	}
	if vertices() != 3 {
		t.Fatal("expected the authored triangle")
	}
	for _, bad := range []string{"[]", "[[0,0],[2,2],[0,2],[2,0]]", "[[0,0],[2,0],[1,0.5],[2,2],[0,2]]"} {
		if r := set(bad); r.Error == "" {
			t.Fatalf("accepted %s", bad)
		}
		if vertices() != 3 || app.session.State().CanUndo {
			t.Fatal("invalid edit modified collider or history")
		}
	}
	if r := set("[[0,0],[2,0],[2,2],[0,2]]"); r.Error != "" {
		t.Fatal(r.Error)
	}
	if vertices() != 4 {
		t.Fatal("square did not reach running collider")
	}
	if r := app.Call("undo", nil); r.Error != "" {
		t.Fatal(r.Error)
	}
	if vertices() != 3 || app.session.State().CanUndo {
		t.Fatal("undo did not restore original collider")
	}
}
