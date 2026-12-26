package gameui

import (
	"strings"

	"go.akarpov.ru/aego/scene"
)

// TextIssue locates an observed layout or localization issue in an actual preview.
type TextIssue struct {
	Document, Element, Key, Locale, Reason string
	Actual, Available                      float32
	Width, Height                          int
}

func (p *Preview) AuditText() []TextIssue {
	return p.host.audit(p.key)
}

// AuditText checks the measured runtime layout without exposing user-entered text.
func (h *Host) AuditText(node scene.NodeHandle) []TextIssue {
	return h.audit(h.roots[node])
}

func (h *Host) audit(k slot) []TextIssue {
	s, ok := h.arena.Get(k)
	if !ok || s.template == nil || len(s.boxes) != len(s.state) {
		return nil
	}
	var results []TextIssue
	for i, placement := range s.template.Items {
		e := &placement.Element
		box := s.boxes[i]
		if !box.Visible || s.collapsed(i) {
			continue
		}
		var key string
		bound := false
		for _, b := range e.Bindings {
			if b.Target == "text" {
				bound = true
				if b.Source == "locale" {
					key = b.Path
					if placement.Domain != "" && !strings.Contains(key, ".") && len(key) != 32 {
						key = placement.Domain + "." + key
					}
				}
			}
		}
		st := placement.Style(0, nil)
		available := max(0, labelWidth(e.Kind, box.Clip.W)-st.Inset.Left-st.Inset.Right)
		sample := s.text(i)
		var run textRun
		h.measureRun(s, i, labelWidth(e.Kind, box.Bounds.W), &run, sample)
		issue := TextIssue{Document: placement.Document.String(), Element: e.ID.String(), Key: key, Locale: h.Language(), Actual: run.size.X, Available: available, Width: h.surface.Width, Height: h.surface.Height}
		report := func(reason string) { item := issue; item.Reason = reason; results = append(results, item) }
		scrolling := false
		for j := i; j >= 0; j = s.template.Items[j].Parent {
			l := s.template.Items[j].Element.Layout
			if l.Flow == "scroll" || l.Overflow == "scroll" {
				scrolling = true
				break
			}
		}
		if !scrolling && box.Enabled && e.Kind == "button" && (box.Clip.W <= 0 || box.Clip.H <= 0) {
			report("inaccessible")
		}
		if !bound && e.Text != "" {
			report("literal")
		}
		if key != "" && h.lang.game != nil && !h.Translate(key, nil).Found {
			report("missing")
		}
		if sample == "" {
			continue
		}
		if run.layout != nil {
			if run.layout.Missing > 0 {
				report("glyph")
			}
		} else if f := h.fonts.metrics(); f != nil {
			for _, r := range sample {
				if r > ' ' && !f.Has(r) {
					report("glyph")
					break
				}
			}
		}
		if !scrolling && e.Kind != "textInput" {
			if run.size.X > available+.5 || run.size.Y > box.Clip.H-st.Inset.Top-st.Inset.Bottom+.5 {
				report("overflow")
			} else if e.Control.MaxLines > 0 && s.state[i].tooltip == "" && s.state[i].accessible == "" && run.truncated {
				report("truncated")
			}
		}
	}
	return results
}
