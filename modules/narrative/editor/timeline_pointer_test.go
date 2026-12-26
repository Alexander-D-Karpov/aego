package editor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func TestTimelinePointerEdits(t *testing.T) {
	v := openTimeline(t, `sequence version=1 {
 duration=1024 fps=30
 role id="lead" {kind="actor"}
 track id="a" {kind="pose" role="lead" property="x"
 clip id="pan" {start=128 end=512 in=24 speed=2 den=3 key {at=0 value=5} key {at=400 value=35}}
 clip id="tail" {start=768 end=960 key {at=0 value=5}}}
 track id="b" {kind="pose" role="lead" property="y" clip id="drop" {start=160 end=400 key {at=0 value=0}}}
 marker id="B" {at=272 kind="signal" target="bridge"}
 }`)
	ui := core.New(text.NewFont(14, 1, 16, 13))
	frame := &services.Frame{UI: ui, Focused: true}
	state := &input.State{}
	v.grid = 3
	win := func(name string) sequence.Window {
		t.Helper()
		_, c := v.clip(name)
		if c == nil {
			t.Fatal("lost clip", name)
		}
		return c.Window
	}
	tail := win("tail")
	draw := func() {
		t.Helper()
		ui.Begin(state, mathx.V2(1250, 480), 1)
		v.refresh()
		v.lanes(frame, mathx.Rect{W: 1250, H: 480})
		ui.End()
		v.refresh()
		if v.editErr != nil || v.issue != nil || win("tail") != tail {
			t.Fatal(v.editErr, v.issue, win("tail"))
		}
		state.BeginFrame()
	}
	draw()
	line := 2*ui.Theme.RowHeight + 14
	drag := func(kind string, from, to, y float32, mod input.Mods, cancel bool) {
		t.Helper()
		saved := bytes.Clone(v.doc.Source.Code.Bytes())
		rev := v.rev
		start, end := mathx.V2(226+from, y), mathx.V2(226+to, y)
		if mod != 0 {
			state.ApplyKeyDown(input.KeyLCtrl, 0, mod, false)
		}
		state.ApplyMouseDown(start, input.MouseLeft)
		draw()
		if v.drag == nil || v.drag.kind != kind || ui.Captured() == 0 {
			t.Fatalf("press %v: drag=%+v", start, v.drag)
		}
		// An unrelated import can finish while the pointer is captured.
		v.ed.AssetRev++
		state.ApplyMouseMove(end, end.Sub(start))
		draw()
		if v.rev != rev || v.drag == nil || v.drag.delta == 0 || !bytes.Equal(saved, v.doc.Source.Code.Bytes()) {
			t.Fatal("gesture preview", v.drag)
		}
		if cancel {
			state.ApplyKeyDown(input.KeyEscape, 0, mod, false)
			draw()
			state.ApplyKeyUp(input.KeyEscape, 0, mod)
		}
		state.ApplyMouseUp(end, input.MouseLeft)
		draw()
		if v.drag != nil || ui.Captured() != 0 || cancel != (v.rev == rev) || cancel != bytes.Equal(saved, v.doc.Source.Code.Bytes()) {
			t.Fatal("release", cancel, v.rev, rev, v.drag)
		}
		if mod != 0 {
			state.ApplyKeyUp(input.KeyLCtrl, 0, 0)
			draw()
		}
	}
	v.choose("pan", false)
	v.choose("drop", true)
	drag("move", 200, 264, line, 0, true)
	if v.doc.Dirty() {
		t.Fatal("cancel created a change")
	}
	drag("move", 200, 264, line, 0, false)
	if a, b := win("pan"), win("drop"); a.Start != 192 || a.End != 576 || b.Start != 224 || b.End != 464 {
		t.Fatal(a, b)
	}
	v.choose("pan", false)
	drag("left", 193, 225, line, 0, false)
	drag("right", 573, 541, line, 0, false)
	trimmed := win("pan")
	if trimmed.Start != 224 || trimmed.End != 544 || trimmed.In != 45 || trimmed.Phase != 1 {
		t.Fatal(trimmed)
	}
	drag("slip", 350, 370, line, input.ModCtrl, false)
	if a := win("pan"); a.In != 65 || a.Start != 224 || a.End != 544 {
		t.Fatal(a)
	}
	drag("stretch", 541, 701, line, input.ModCtrl, false)
	stretched := win("pan")
	if stretched.Speed != (media.Rate{Num: 4, Den: 9}) || stretched.Phase != 3 {
		t.Fatal(stretched)
	}
	v.grid = 0
	drag("move", 350, 397, line, 0, false)
	moved := win("pan")
	if moved.Start != 272 || moved.End != 752 || win("drop").Start != 224 {
		t.Fatal(moved)
	}
	saved := bytes.Clone(v.doc.Source.Code.Bytes())
	if err := v.editClips(clipGesture{rev: v.rev, kind: "split", base: 483}); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.tracks[0].clips) != 3 {
		t.Fatal("split", v.tracks)
	}
	for pos := media.Tick(272); pos < 752; pos++ {
		idx := 0
		if pos >= 483 {
			idx++
		}
		w := v.tracks[0].clips[idx].Window
		got, err := w.Sample(pos)
		if err != nil || got != 65+((pos-272)*4+3)/9 {
			t.Fatal(pos, got, w, err)
		}
		if _, err = w.Sample(w.End); err != sequence.ErrOutside {
			t.Fatal("inclusive out", w.End)
		}
	}
	if err := v.doc.Binding.Undo(); err != nil || !bytes.Equal(saved, v.doc.Source.Code.Bytes()) {
		t.Fatal("undo cut", err)
	}
}
