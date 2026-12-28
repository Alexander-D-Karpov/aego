package scripteditor

import (
	"errors"
	"fmt"
	"strings"

	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
)

const (
	playCoveragePreview = "aego-preview://play-state.txt"
	playDiffPreview     = "aego-preview://play.diff"
	replayPreview       = "aego-preview://scenario.txt"
	diagnosticPreview   = "aego-preview://diagnostic.txt"
	settingsPreview     = "aego-preview://project.aego.diff"
	runningPreview      = "aego-preview://running.source"
)

func previewPath(name string) bool {
	return name == playCoveragePreview || name == playDiffPreview || name == settingsPreview || name == runningPreview || name == diagnosticPreview || name == replayPreview
}

func (h *Host) ReviewDiagnostic(name string, text []byte) {
	const limit = 128 << 10
	if len(text) > limit {
		name = i18n.Tr("editor.scripteditor.truncated_file", "{file} · first 128 KiB", i18n.Str("file", name))
		text = text[:limit]
	}
	var out strings.Builder
	width := 0
	for _, ch := range string(text) {
		if ch == '\n' || width >= 512 {
			out.WriteByte('\n')
			width = 0
			if ch == '\n' {
				continue
			}
		}
		if ch < ' ' && ch != '\t' {
			continue
		}
		out.WriteRune(ch)
		width++
	}
	h.openPreview(diagnosticPreview, name, []byte(out.String()), 1)
}

func (h *Host) ReviewSettings(before, after []byte) {
	var d sourceComparison
	d.compare(string(before), string(after))
	var out strings.Builder
	if len(d.old)+len(d.new) == 0 {
		out.WriteString(i18n.Tr("editor.scripteditor.no_changes", "No pending changes to project.aego"))
	} else {
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", d.first, len(d.old), d.first, len(d.new))
		for _, line := range d.old {
			fmt.Fprintf(&out, "- %s\n", strings.TrimSuffix(line, "\r"))
		}
		for _, line := range d.new {
			fmt.Fprintf(&out, "+ %s\n", strings.TrimSuffix(line, "\r"))
		}
	}
	h.openPreview(settingsPreview, "project.aego", []byte(out.String()), 1)
}

func (h *Host) showRunningSource() error {
	s := h.debug.session
	if s == nil || !s.Waiting() {
		return errors.New("no paused script")
	}
	st := s.Stopped()
	index := s.Selected
	old, err := s.Source(st.ID, index)
	if err != nil {
		return err
	}
	f := st.Stack[index]
	note := fmt.Sprintf("%s:%d · %x", f.File, f.Line, f.SourceHash[:4])
	h.openPreview(runningPreview, note, []byte(old), f.Line)
	return nil
}

// Keep one read-only snapshot per tool, shared by every split view.
func (h *Host) openPreview(key, note string, text []byte, line int) {
	h.queue = append(h.queue, func() {
		if h.dock == nil {
			return
		}
		if p := h.panels[key]; p != nil {
			d := p.doc
			d.Code = d.Code.Replacement(text)
			d.Note = note
			h.eachView(d, func(v *Panel) {
				v.resync()
				v.ownSet = false
				v.scrollX, v.scrollY = 0, 0
			})
		} else {
			h.show(&document.ScriptDocument{Path: key, Code: code.New(text), ReadOnly: true, Note: note})
			if h.panels[key] == nil {
				return
			}
		}
		h.goTo(context.At(key, line, 1), true)
	})
}
