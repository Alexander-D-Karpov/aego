//go:build aego_editor

package docsview

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/editor/core/play"
)

func TestPlayWithoutTimeline(t *testing.T) {
	a := newHeadless(t)
	s := a.session
	raw := []byte(`scene version=1 {
 node "00000000000000000000000000000042" name="Box" enabled=true layers=1 {
 component "physics.BoxCollider2D" version=1 {
 size=[1, 1]
 restitution=0.25
 }
 }
 }`)
	if err := s.Load(raw, "Box"); err != nil {
		t.Fatal(err)
	}
	run := func(n int) {
		t.Helper()
		if err := a.Step(n); err != nil {
			t.Fatal(err)
		}
	}
	run(5)
	c := s.Controller()
	if c.Ticks() == 0 {
		t.Fatal("clock not running")
	}
	s.TogglePause()
	start := c.Ticks()
	if result := a.Call("step", nil); result.Error != "" {
		t.Fatal(result.Error)
	}
	run(5)
	if c.Ticks() != start+1 || !c.Held() {
		t.Fatal("unexpected fixed steps", c.Ticks(), start)
	}
	if !play.RecordingEnabled && (c.Timeline().Bytes != 0 || c.CanSeekBack() || c.CanSaveTape()) {
		t.Fatal("hidden Play history")
	}
	check := func(value string) {
		t.Helper()
		run(2)
		if !bytes.Contains(s.Text(), []byte("restitution="+value)) {
			t.Fatal(string(s.Text()))
		}
	}
	if err := s.Set("physics.BoxCollider2D", "restitution", 0.75); err != nil {
		t.Fatal(err)
	}
	check("0.75")
	if err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	check("0.25")
	if err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	check("0.75")
	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	check("0.25")
	if s.State().CanUndo || s.State().CanRedo {
		t.Fatal("old edit after reset")
	}
}
