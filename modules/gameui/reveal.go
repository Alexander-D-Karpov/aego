package gameui

import (
	"unicode/utf8"

	"go.akarpov.ru/aego/render/text/shaped"
)

// TextTarget addresses a label by its data binding, independent of display name and depth.
func (h *Host) TextTarget(ref ElementRef, parameter string) ElementRef {
	root, s := h.lookup(ref)
	if s == nil || parameter == "" {
		return 0
	}
	var match ElementRef
	for i := root.index; i < len(s.template.Items); i++ {
		item := &s.template.Items[i]
		if i != root.index && item.Parent < root.index {
			break
		}
		if item.Element.Kind != "label" {
			continue
		}
		for _, b := range item.Element.Bindings {
			if b.Source == "param" && b.Target == "text" && b.Path == parameter {
				if match != 0 {
					return 0
				}
				match = s.reference(i)
			}
		}
	}
	return match
}

func Graphemes(text string) int {
	if len(text) > 65536 || !utf8.ValidString(text) {
		return -1
	}
	return len(shaped.Boundaries([]rune(text), nil)) - 1
}

// Reveal switches from timed presentation to manual grapheme counts.
func (h *Host) Reveal(ref ElementRef, count int64) bool {
	at, s := h.lookup(ref)
	if s == nil || count < -1 || count > 65536 || s.template.Items[at.index].Element.Kind != "label" {
		return false
	}
	w := &s.state[at.index]
	w.reading = nil
	w.reveal = uint32(count + 1)
	return true
}

func (w *textRun) visibleLimit() int {
	if w.revealed == 0 {
		return -1
	}
	if w.stops == nil {
		text := w.run.Text
		if w.layout == nil {
			text = w.bitmap
		}
		w.stops = shaped.RevealEnds(text, w.layout)
	}
	n := int(w.revealed - 1)
	if n >= len(w.stops)-1 {
		return -1
	}
	return w.stops[n]
}

func (w *textRun) visibleBitmap(limit int) string {
	if limit < 0 {
		return w.bitmap
	}
	for i := range w.bitmap {
		if limit == 0 {
			return w.bitmap[:i]
		}
		limit--
	}
	return w.bitmap
}
