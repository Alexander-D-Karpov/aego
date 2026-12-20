package gameui

import (
	"slices"
	"strings"
	"testing"
)

func TestTextTargetPaintAndRestore(t *testing.T) {
	const label = `label rect=[0,10,120,90] wrap=true text="test" bindings=[{source=param path="speaker.line" target=text optional=true fallback="Á 👩‍🚀 é there again"}]`
	h, k, s := controls(t, controlSource(label))
	ref := h.TextTarget(s.reference(0), "speaker.line")
	if ref == 0 || ref != s.reference(1) || h.TextTarget(s.reference(0), "missing") != 0 {
		t.Fatal(ref)
	}
	if h.Reveal(s.reference(0), 0) || h.Reveal(ref, -2) || h.Reveal(ref, 65537) {
		t.Fatal("accepted invalid reveal")
	}
	w := &s.state[1]
	full, box := w.run, s.boxes[1]
	if !h.Reveal(ref, 3) {
		t.Fatal(ref)
	}
	h.paint(k, s)
	if text := w.visibleBitmap(w.visibleLimit()); text != "Á 👩‍🚀" {
		t.Fatalf("split grapheme: %q", text)
	}
	if w.run != full || s.boxes[1].Bounds != box.Bounds {
		t.Fatal("text reflowed")
	}
	key := h.Capture(nil)
	if !h.Reveal(ref, 0) {
		t.Fatal(ref)
	}
	h.paint(k, s)
	if w.visibleLimit() != 0 {
		t.Fatal("reveal off")
	}
	if !h.Reveal(ref, -1) {
		t.Fatal(ref)
	}
	h.paint(k, s)
	if w.visibleLimit() != -1 {
		t.Fatal("show all")
	}
	h.Restore(key)
	h.AfterRestore()
	if s.state[1].reveal != 4 {
		t.Fatal("reveal lost on rewind")
	}
	if !h.CloseScreen(s.reference(0)) || h.Reveal(ref, 2) {
		t.Fatal("stale label")
	}
	h, _, s = controls(t, controlSource(label, label))
	if h.TextTarget(s.reference(0), "speaker.line") != 0 || h.TextTarget(s.reference(1), "speaker.line") == 0 {
		t.Fatal("ambiguous role")
	}
}

func TestRevealUTF8(t *testing.T) {
	if Graphemes("á👩‍🚀") != 2 || Graphemes("") != 0 || Graphemes("\xff") != -1 || Graphemes(strings.Repeat("a", 65537)) != -1 {
		t.Fatal("invalid count")
	}
	w := textRun{bitmap: "ábcd", revealed: 2}
	if w.visibleLimit() != 2 || !slices.Equal(w.stops, []int{0, 2, 3, 4, 5}) {
		t.Fatal(w.stops)
	}
}
