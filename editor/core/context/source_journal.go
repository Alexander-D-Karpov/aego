package context

import (
	"bytes"
	"errors"

	"go.akarpov.ru/aego/editor/core/document"
)

// BindSourceJournal keeps the editor, automation and working preview on one source history.
func (ed *Editor) BindSourceJournal(d *document.AssetDocument) {
	src := d.Source
	b := &d.Binding
	b.CanUndo = func() bool { return src.Code.CanUndo() }
	b.CanRedo = func() bool { return src.Code.CanRedo() }
	b.Dirty = src.Dirty
	b.PreviewSource = func() []byte { return src.Code.Bytes() }
	handler := d.Handler
	b.ApplySource = func(revision uint64, data []byte) error { return ed.ApplyDocumentSource(d, handler, revision, data) }
	b.PreviewRevision = func() uint64 { return src.Code.Rev() }
	b.PreviewSnapshot = func() ([]byte, uint64, error) {
		data := src.Code.Bytes()
		return data, src.Code.Rev(), src.ValidateSave(data)
	}
	b.PreviewCurrent = func(rev uint64) bool {
		return ed.Docs != nil && ed.Docs.AssetDocument(d.Asset) == d && d.Source == src && !src.Conflict && src.Code.Rev() == rev
	}
	history := func(step func() bool) error {
		if b.PreviewCurrent(src.Code.Rev()) && !src.ReadOnly && !ed.Docs.InPlay() && step() {
			return ed.refreshDocumentSource(d)
		}
		return nil
	}
	b.Undo = func() error { return history(src.Code.Undo) }
	b.Redo = func() error { return history(src.Code.Redo) }
}

func (ed *Editor) refreshDocumentSource(d *document.AssetDocument) error {
	if d.Metadata == nil || ed.Pipeline == nil || ed.Loader == nil {
		return nil
	}
	return ed.ApplyMetadataPreview(d.Asset)
}

// ApplyDocumentSource validates an entire revision before replacing the current snapshot.
func (ed *Editor) ApplyDocumentSource(d *document.AssetDocument, handler string, revision uint64, data []byte) error {
	if ed == nil || ed.Docs == nil || d == nil || d.Handler != handler || ed.Docs.AssetDocument(d.Asset) != d || ed.Docs.InPlay() || !d.Capabilities.Has(document.EditSource) {
		return errors.New("cannot edit a closed or read-only document")
	}
	src := d.Source
	if src == nil || src.ReadOnly || src.Conflict || src.Code.Rev() != revision || src.ValidateSave == nil {
		return errors.New("cannot edit a stale or conflicted document")
	}
	if err := src.ValidateSave(data); err != nil {
		return err
	}
	if bytes.Equal(data, src.Code.Bytes()) {
		return nil
	}
	src.Code.ReplaceSnapshot(data, false)
	return ed.refreshDocumentSource(d)
}
