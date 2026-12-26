package context

import (
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
)

// GuardTextAssetClose snapshots text-only owners; other state needs its own guard, and callbacks are not rolled back.
func (e *Editor) GuardTextAssetClose(d *document.AssetDocument) func() bool {
	return e.guardAssetText(d, true, true)
}

// GuardAssetCloseDecision validates the generic prompt using owner guards without replacing dedicated close behavior.
func (e *Editor) GuardAssetCloseDecision(d *document.AssetDocument) func() bool {
	if d == nil {
		return nil
	}
	if d.Binding.SaveGuard == nil {
		return e.GuardTextAssetClose(d)
	}
	if d.Scene != nil || d.Transient || d.Binding.CloseGuard != nil {
		return nil
	}
	text := e.guardAssetText(d, false, true)
	if text == nil {
		return nil
	}
	owner := d.Binding.SaveGuard()
	if owner == nil || !text() {
		return nil
	}
	return func() bool {
		return d.Scene == nil && !d.Transient && d.Binding.SaveGuard != nil && d.Binding.CloseGuard == nil &&
			text() && owner() && text()
	}
}

// GuardAssetTextRevisions checks shared journals across Save; structured owners must guard their own state.
func (e *Editor) GuardAssetTextRevisions(d *document.AssetDocument) func() bool {
	return e.guardAssetText(d, false, false)
}

func (e *Editor) guardAssetText(d *document.AssetDocument, textOnly, savedState bool) func() bool {
	if e == nil || e.Docs == nil || d == nil {
		return nil
	}
	manager := e.Docs
	id, docID, path, handler, kind, transient := d.Asset, d.ID, d.Path, d.Handler, d.Kind, d.Transient
	source, metadata := d.Source, d.Metadata
	simple := func() bool {
		b := &d.Binding
		return d.Scene == nil && !d.Transient && b.Model == nil && b.Dirty == nil && b.Close == nil &&
			b.CloseGuard == nil && b.SaveGuard == nil && b.Discard == nil && b.Recovery == nil && b.PendingRecovery == nil &&
			b.BeforeSave == nil && b.Save == nil && b.Undo == nil && b.Redo == nil && b.CanUndo == nil && b.CanRedo == nil
	}
	journal := func(s *document.ScriptDocument) func() bool {
		if s == nil {
			return func() bool { return true }
		}
		if s.Code == nil {
			return nil
		}
		var accepted func() bool
		if savedState {
			// Conflict resolution can change the accepted disk preimage without a text revision.
			accepted = manager.GuardScriptCloseDecision(s)
			if accepted == nil {
				return nil
			}
		}
		id, path, code, revision := s.ID, s.Path, s.Code, s.Code.Rev()
		dirty, undo, redo, volatile := code.Dirty(), code.CanUndo(), code.CanRedo(), code.HasVolatileHistory()
		savedEdits, conflict, readOnly, onDisk, explicitSave := s.SavedEdits, s.Conflict, s.ReadOnly, s.OnDisk, s.ExplicitSave
		return func() bool {
			return s.ID == id && s.Path == path && s.Code == code && code.Rev() == revision &&
				code.CanUndo() == undo && code.CanRedo() == redo && code.HasVolatileHistory() == volatile &&
				s.Conflict == conflict && s.ReadOnly == readOnly && s.ExplicitSave == explicitSave &&
				(!savedState || accepted() && code.Dirty() == dirty && s.SavedEdits == savedEdits && s.OnDisk == onDisk)
		}
	}
	sourceUnchanged, metadataUnchanged := journal(source), journal(metadata)
	if sourceUnchanged == nil || metadataUnchanged == nil {
		return nil
	}
	unchanged := func() bool {
		return e.Docs == manager && manager.AssetDocument(id) == d && d.Asset == id && d.ID == docID &&
			d.Path == path && d.Handler == handler && d.Kind == kind && d.Transient == transient &&
			d.Source == source && d.Metadata == metadata && (!textOnly || simple()) && sourceUnchanged() && metadataUnchanged()
	}
	if !unchanged() {
		return nil
	}
	return unchanged
}

// AskDiscardAssetHistory confirms history loss and calls finish once; the manager's close guards still apply.
func (e *Editor) AskDiscardAssetHistory(d *document.AssetDocument, unchanged func() bool, finish func(bool)) {
	answered := false
	e.Ask(Question{
		Title:      i18n.Tr("editor.document.history_close_title", "Discard in-memory history?"),
		Message:    i18n.Tr("editor.document.history_close_message", "Closing {path} discards its unsaved changes and in-memory Undo/Redo history. This history cannot be recovered. Discard them?", i18n.Str("path", d.Path)),
		Buttons:    []string{i18n.Tr("editor.image.discard", "Discard changes"), i18n.Tr("editor.image.cancel", "Cancel")},
		SafeChoice: true,
		Then: func(choice int) {
			if answered {
				return
			}
			answered = true
			if choice != 0 {
				finish(false)
				return
			}
			if unchanged == nil || !unchanged() || !d.HasVolatileHistory() {
				e.Notify(LevelWarn, i18n.Tr("editor.document.history_close_changed", "The document changed while confirming. Review it before closing."))
				finish(false)
				return
			}
			finish(true)
		},
	})
}
