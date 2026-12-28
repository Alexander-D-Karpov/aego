package scripteditor

import (
	"testing"

	edws "go.akarpov.ru/aego/editor/core/workspace"
)

func TestReadOnlyPreviews(t *testing.T) {
	h := &Host{panels: map[string]*Panel{}, dock: edws.New(t.TempDir(), nil), d: Deps{Now: func() float64 { return 0 }}}
	flush := func() {
		q := h.queue
		h.queue = nil
		for _, fn := range q {
			fn()
		}
	}
	h.ReviewSettings([]byte("header\r\nold\r\nfooter"), []byte("header\r\nnew\r\nfooter"))
	flush()
	p := h.active
	if p == nil || p.Dirty() || !p.doc.ReadOnly || !p.foreignSource() || p.Icon() != "panel.diff" || string(p.doc.Code.Bytes()) != "@@ -2,1 +2,1 @@\n- old\n+ new\n" {
		t.Fatal("unexpected diff preview")
	}
	h.ReviewSettings([]byte("abc"), []byte("abc"))
	h.openPreview(runningPreview, "game.aes:2", []byte("x\ny"), 2)
	flush()
	if len(h.panels) != 2 || h.panels[settingsPreview] != p || p.doc.Code.CanUndo() || p.Dirty() || string(p.doc.Code.Bytes()) == "@@ -2,1 +2,1 @@\n- old\n+ new\n" {
		t.Fatal("preview history or tab leak")
	}
	if q := h.active; q.doc.Path != runningPreview || !q.doc.ReadOnly || q.flashLine != 1 || q.doc.Code.Cursor() != 2 || q.doc.Note != "game.aes:2" {
		t.Fatal("lost stack location")
	}
	h.ReviewDiagnostic("events.log", []byte("first\nsecond"))
	flush()
	if h.active.doc.Path != diagnosticPreview || h.active.Icon() != "panel.console" || !h.active.doc.ReadOnly || h.active.Dirty() {
		t.Fatal("diagnostic preview is editable")
	}
	h.ReviewDiagnostic("trace.json", make([]byte, 1<<19))
	flush()
	if len(h.panels) != 3 || len(h.active.doc.Code.Bytes()) != 0 {
		t.Fatal("did not replace or bound diagnostic preview")
	}
	h.close(p)
	if _, err := h.document(settingsPreview); err == nil {
		t.Fatal("reopened expired preview from disk")
	}
	h.close(h.active)
}
