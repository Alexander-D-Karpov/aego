//go:build aego_editor

package docsview

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/app/playground"
)

func TestTryVectorAndColorEditsUseOneHistoryStep(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := p.Docs().Get("engine.SpriteRenderer")
	if !ok {
		t.Fatal("missing SpriteRenderer Try")
	}
	a := newHeadless(t)
	load, err := json.Marshal(map[string]any{"scene": entry.Try, "select": entry.TrySelect, "artifacts": entry.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if r := a.Call("load", load); r.Error != "" {
		t.Fatal(r.Error)
	}
	read := func(field string) string {
		t.Helper()
		if err := a.Step(4); err != nil {
			t.Fatal(err)
		}
		path := "engine.SpriteRenderer." + field
		q, _ := json.Marshal(map[string]any{"component": "engine.SpriteRenderer", "fields": []string{path}})
		r := a.Call("inspect", q)
		if r.Error != "" {
			t.Fatal(r.Error)
		}
		b, err := json.Marshal(r.Inspection.Observables[path])
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, tc := range []struct{ field, value string }{
		{"Size", "[2.5,3]"}, {"Tint", "[1,0,1,1]"}, {"FlipX", "true"},
	} {
		before := read(tc.field)
		q, _ := json.Marshal(map[string]any{"component": "engine.SpriteRenderer", "field": tc.field, "value": json.RawMessage(tc.value)})
		if r := a.Call("set", q); r.Error != "" {
			t.Fatal(r.Error)
		}
		if got := read(tc.field); got != tc.value || got == before {
			t.Fatalf("%s: %s -> %s, want %s", tc.field, before, got, tc.value)
		}
		if r := a.Call("undo", nil); r.Error != "" {
			t.Fatal(r.Error)
		}
		if got := read(tc.field); got != before {
			t.Fatalf("undo %s: %s, want %s", tc.field, got, before)
		}
	}
}

func TestTryMaskPreservesAll64Bits(t *testing.T) {
	a := newHeadless(t)
	scene := `scene version=1 { node "a0d40000000000000000000000000101" name="Camera" { component "engine.Camera2D" version=1 {} } }`
	load, _ := json.Marshal(map[string]any{"scene": scene, "select": "Camera"})
	if r := a.Call("load", load); r.Error != "" {
		t.Fatal(r.Error)
	}
	for _, value := range []string{"9007199254740993", "-9007199254740993", "9223372036854775807", "-9223372036854775808"} {
		q, _ := json.Marshal(map[string]any{"component": "engine.Camera2D", "field": "Mask", "value": value})
		if r := a.Call("set", q); r.Error != "" {
			t.Fatal(r.Error)
		}
		if err := a.Step(4); err != nil {
			t.Fatal(err)
		}
		r := a.Call("inspect", []byte(`{"component":"engine.Camera2D","fields":["engine.Camera2D.Mask"]}`))
		if r.Error != "" || r.Inspection.Observables["engine.Camera2D.Mask"] != value {
			t.Fatalf("mask %s: %+v", value, r)
		}
	}
}
