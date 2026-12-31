package gameui

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
)

type testClip struct {
	platform.Clipboard
	value string
}

func (c *testClip) SetClipboardText(v string) { c.value = v }
func (c *testClip) ClipboardText() string     { return c.value }

func TestFieldCompositionCommitAndCancel(t *testing.T) {
	h, k, s := controls(t, controlSource("textInput rect=[0,0,220,36] maxLength=4096", `button text="ok"`))
	at := s.at(k, 1)
	h.inputs[0].focus = at
	h.editInput(at, 0, false)
	w := &s.state[1]
	input := func(p string, commit string, key raw.Scancode, mods raw.Mods, cmd inputactions.Navigation) {
		t.Helper()
		var in raw.State
		if p != "-" {
			in.ApplyEditing(p, 1, 1)
		}
		if commit != "" {
			in.ApplyText([]byte(commit))
		}
		if key != 0 {
			in.ApplyKeyDown(key, 0, mods, false)
		}
		n := testInput{cmd: cmd, pressed: key == raw.KeyEnter || key == raw.KeyEscape}
		h.BeginInput(h.surface)
		h.Route(0, true, 0, &in, &n)
		if !n.blocked || !w.editing {
			t.Fatalf("lost input %v %+v", key, w)
		}
	}
	input("中文", "", 0, 0, 0)
	if w.edit.preview != "中文" || w.edit.pre.Length != 1 || w.draft != "" || len(w.edit.undo) > 0 || w.committed != "" {
		t.Fatal("preedit changed draft")
	}
	input("-", "", raw.KeyEscape, 0, inputactions.Cancel)
	if w.edit.preview != "" || w.draft != "" {
		t.Fatal("cancel")
	}
	for range 2 {
		input("中", "", 0, 0, 0)
		input("", "中", raw.KeyEnter, 0, inputactions.Submit)
	}
	if w.draft != "中中" || w.committed != "" || len(w.edit.undo) != 2 {
		t.Fatal("commit", w.draft)
	}
	v := strings.Repeat("a", 31) + "界" + strings.Repeat("👨‍👩‍👧‍👦", 2000)
	input("-", v, 0, 0, 0)
	if w.draft != "中中"+v {
		t.Fatal("paste got cut", len(w.draft))
	}
	input("-", "", raw.KeyZ, raw.ModCtrl, 0)
	if w.draft != "中中" {
		t.Fatal("undo")
	}
	input("-", "", raw.KeyY, raw.ModCtrl, 0)
	if w.draft != "中中"+v {
		t.Fatal("redo")
	}
	input("-", "", raw.KeyA, raw.ModCtrl, 0)
	for _, g := range []string{"е́", "é", "🇯🇵", "👋🏾", "👨‍👩‍👧‍👦"} {
		input("-", g, 0, 0, 0)
		input("-", "", raw.KeyBackspace, 0, 0)
		if w.draft != "" {
			t.Fatalf("backspace split %q into %q", g, w.draft)
		}
	}
	text := "سلام (A12) نور"
	input("-", text, 0, 0, 0)
	c := &testClip{}
	h.clipboard = c
	w.edit.anchor, w.edit.cursor = 5, 10
	input("-", "", raw.KeyC, raw.ModCtrl, 0)
	if c.value != "(A12)" {
		t.Fatal("logical copy", c.value)
	}
	input("未完", "", 0, 0, 0)
	h.SuspendInput()
	if w.editing || w.edit != nil || w.committed != "" {
		t.Fatal("blur")
	}
}

func TestRewindEditHistoryIsolation(t *testing.T) {
	h, k, s := controls(t, controlSource("textInput rect=[0,0,240,50] maxLength=40", "button"))
	at := s.at(k, 1)
	h.inputs[0].focus = at
	idle := h.Capture(nil)
	h.editInput(at, 0, false)
	h.insertText(at, "first")
	h.insertText(at, " second")
	snap := h.Capture(nil)
	if snap.Size() <= idle.Size() {
		t.Fatal("edit history missing from snapshot budget")
	}
	for range 2 {
		s.state[1].edit.undo[1].text = "changed"
		s.state[1].edit.cursor = 0
		h.Restore(snap)
		h.AfterRestore()
		w := &s.state[1]
		if !w.editing || w.draft != "first second" || w.edit.cursor != 12 || w.edit.undo[1].text != "first" {
			t.Fatal("live edit leaked into keyframe")
		}
	}
	h.stopEdit(at, false)
	snap = h.Capture(snap)
	h.Restore(snap)
	h.AfterRestore()
	if s.state[1].edit != nil || snap.Size() != idle.Size() {
		t.Fatal("reused key retained the closed edit")
	}
}

func TestCaretPointerAndWord(t *testing.T) {
	h, k, s := controls(t, controlSource("textInput rect=[0,0,240,50] maxLength=40 multiline=true"))
	at := s.at(k, 1)
	h.inputs[0].focus = at
	h.editInput(at, 0, false)
	h.insertText(at, "one two\nthree")
	h.BeginInput(h.surface)
	w := &s.state[1]
	c := h.positions(w)
	c.move(w.edit, raw.KeyHome)
	if w.edit.cursor != 8 {
		t.Fatal("home", w.edit.cursor)
	}
	c.move(w.edit, raw.KeyUp)
	if w.edit.cursor != 0 {
		t.Fatal("up", w.edit.cursor)
	}
	c.move(w.edit, raw.KeyEnd)
	if w.edit.cursor != 7 {
		t.Fatal("end", w.edit.cursor)
	}
	b, _ := h.geometry(w, editArea(s.boxes[1].Bounds), w.run.Size)
	p := mathx.Vec2{X: b.X + c.stops[5].x, Y: b.Y + 4}
	h.placeCaret(s, 1, p, true)
	if w.edit.cursor != 5 {
		t.Fatal("pointer", w.edit.cursor)
	}
	h.placeCaret(s, 1, p, true)
	if w.edit.cursor != 7 || w.edit.anchor != 4 {
		t.Fatal("word", w.edit)
	}
	want, r, offset := h.TextInput()
	if !want || r.W > 4 || r.X <= b.X || offset != 0 {
		t.Fatal("candidate rect", r, offset)
	}
}
