package scripteditor

import (
	"path"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
)

func (h *Host) tabTitle(rel string) string {
	if rel == playCoveragePreview {
		return i18n.Tr("editor.play.state_title", "Play state")
	}
	if rel == playDiffPreview {
		return i18n.Tr("editor.play.diff_title", "Play comparison")
	}
	if rel == diagnosticPreview {
		return i18n.Tr("editor.scripteditor.local_details", "Local diagnostic")
	}
	if rel == runningPreview {
		return i18n.Tr("editor.scripteditor.running", "Running source")
	}
	base := path.Base(rel)
	stem := strings.TrimSuffix(base, path.Ext(base))
	for other := range h.panels {
		if other != rel && path.Base(other) == base {
			return stem + " — " + path.Base(path.Dir(rel))
		}
	}
	return stem
}

func (p *Panel) Icon() string {
	if p.doc.Path == playCoveragePreview {
		return "panel.history"
	}
	if p.doc.Path == diagnosticPreview {
		return "panel.console"
	}
	if p.doc.Path == settingsPreview || p.doc.Path == playDiffPreview {
		return "panel.diff"
	}
	return "file.script"
}

func (p *Panel) Dirty() bool {
	return !p.doc.ReadOnly && p.doc.Dirty()
}

func (f *FindPanel) Icon() string {
	return "panel.find"
}
