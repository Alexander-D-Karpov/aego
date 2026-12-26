package ext

import (
	"path"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/widgets"
)

// DocumentView adapts an asset editor to a centre tab; the factory owns only view state, data/history stay in AssetDocument or its bound editor, and nil uses registered asset views.
func (r *Registry) DocumentView(factory func(*document.AssetDocument) func(*services.Frame, mathx.Rect)) func(*document.AssetDocument) error {
	return r.DocumentPanelFactory(func(d *document.AssetDocument) workspace.Panel {
		p := &assetDocumentPanel{reg: r, doc: d}
		if factory != nil {
			p.draw = factory(d)
		}
		return p
	})
}

// DocumentInspector reuses the module's registered asset inspector as a real document view.
func (r *Registry) DocumentInspector() func(*document.AssetDocument) error {
	return r.DocumentView(nil)
}

type assetDocumentPanel struct {
	reg                 *Registry
	doc                 *document.AssetDocument
	draw                func(*services.Frame, mathx.Rect)
	cleanHistoryPending bool
}

func (p *assetDocumentPanel) ID() string                        { return "asset.document/" + p.doc.Asset.String() }
func (p *assetDocumentPanel) Title() string                     { return path.Base(p.doc.Path) }
func (p *assetDocumentPanel) Icon() string                      { return p.doc.Icon }
func (p *assetDocumentPanel) Scope() string                     { return p.doc.Handler }
func (p *assetDocumentPanel) Dirty() bool                       { return p.doc.Dirty() }
func (p *assetDocumentPanel) Document() *document.AssetDocument { return p.doc }

func (p *assetDocumentPanel) Draw(f *services.Frame, area mathx.Rect) {
	ed, d, ui := p.reg.Editor(), p.doc, f.UI
	ui.PushID(p.ID())
	defer ui.PopID()
	ui.PushClip(area)
	defer ui.PopClip()
	ui.Region(area)
	defer ui.PopCursor()
	widgets.LabelDim(ui, d.Path)
	if d.Note != "" {
		widgets.LabelWrapped(ui, d.Note, true)
	}
	if d.Capabilities.Has(document.EditSource) || d.Capabilities.Has(document.EditMetadata) {
		row := ui.Cursor().Next(0)
		w := min(float32(100), (row.W-8)/3)
		if widgets.ButtonRect(ui, ui.ID("document-save"), mathx.Rect{X: row.X, Y: row.Y, W: w, H: row.H}, i18n.Tr("editor.common.save", "Save")) {
			p.report(ed.SaveAsset(d))
		}
		if widgets.ButtonRect(ui, ui.ID("undo"), mathx.Rect{X: row.X + w + 4, Y: row.Y, W: w, H: row.H}, i18n.Tr("editor.inspector.undo", "Undo")) {
			p.report(ed.UndoAsset(d))
		}
		if widgets.ButtonRect(ui, ui.ID("redo"), mathx.Rect{X: row.X + 2*w + 8, Y: row.Y, W: w, H: row.H}, i18n.Tr("editor.inspector.redo", "Redo")) {
			p.report(ed.RedoAsset(d))
		}
	}
	cur := ui.Cursor()
	body := mathx.Rect{X: cur.X, Y: cur.Y, W: cur.W, H: max(0, area.Y+area.H-cur.Y)}
	ui.PushClip(body)
	defer ui.PopClip()
	if p.draw != nil {
		p.draw(f, body)
		return
	}
	if draw := ed.AssetViews[string(d.Kind)]; draw != nil {
		draw(ed, d.Selected)
		return
	}
	widgets.LabelDim(ui, string(d.Kind)+" · "+d.Asset.String())
	widgets.LabelDim(ui, strings.Join(d.Capabilities.Names(), " · "))
	widgets.LabelWrapped(ui, i18n.Tr("editor.document.readonly_fallback", "Read-only asset information. This format has no specialized viewer in the enabled modules."), true)
	if d.Capabilities.Has(document.RevealSource) && widgets.Button(ui, i18n.Tr("editor.document.reveal_source", "Reveal Source")) && ed.RevealPath != nil {
		ed.RevealPath(d.Path)
	}
}

func (p *assetDocumentPanel) report(err error) {
	if err != nil {
		p.reg.Editor().Notify(context.LevelError, err.Error())
	}
}

func (p *assetDocumentPanel) RequestClose() {
	ed := p.reg.Editor()
	if ed == nil || ed.Docs == nil || ed.Docs.AssetDocument(p.doc.Asset) != p.doc {
		return
	}
	dirty := p.doc.Dirty()
	if p.doc.HasVolatileHistory() {
		p.requestVolatileClose()
		return
	}
	if !dirty {
		p.close(false)
		return
	}
	unchanged := ed.GuardAssetCloseDecision(p.doc)
	if unchanged == nil {
		ed.Notify(context.LevelWarn, i18n.Tr("editor.document.history_close_changed", "The document changed while confirming. Review it before closing."))
		return
	}
	p.reg.Editor().Ask(context.Question{
		Title:   i18n.Tr("editor.document.unsaved_title", "Unsaved asset changes"),
		Message: i18n.Tr("editor.document.unsaved_message", "Save changes to {path} before closing?", i18n.Str("path", p.doc.Path)),
		Buttons: []string{i18n.Tr("editor.common.save", "Save"), i18n.Tr("editor.image.discard", "Discard changes"), i18n.Tr("editor.image.cancel", "Cancel")},
		Then: func(choice int) {
			if choice == 0 || choice == 1 {
				ed := p.reg.Editor()
				if !unchanged() || p.doc.HasVolatileHistory() {
					ed.Notify(context.LevelWarn, i18n.Tr("editor.document.history_close_changed", "The document changed while confirming. Review it before closing."))
					return
				}
			}
			switch choice {
			case 0:
				revisions := ed.GuardAssetTextRevisions(p.doc)
				if revisions == nil {
					ed.Notify(context.LevelWarn, i18n.Tr("editor.document.history_close_changed", "The document changed while confirming. Review it before closing."))
					return
				}
				if err := p.reg.Editor().SaveAsset(p.doc); err != nil {
					p.report(err)
					return
				}
				if !revisions() {
					ed.Notify(context.LevelWarn, i18n.Tr("editor.document.history_close_changed", "The document changed while confirming. Review it before closing."))
					return
				}
				p.close(false)
			case 1:
				p.close(true)
			}
		},
	})
}

// Only text-journal owners use this prompt; complex structured owners remain fail-closed.
func (p *assetDocumentPanel) requestVolatileClose() {
	if p.cleanHistoryPending {
		return
	}
	ed, d := p.reg.Editor(), p.doc
	unchanged := ed.GuardTextAssetClose(d)
	if unchanged == nil {
		p.close(false)
		return
	}
	p.cleanHistoryPending = true
	ed.AskDiscardAssetHistory(d, unchanged, func(discard bool) {
		p.cleanHistoryPending = false
		if discard {
			p.close(true)
		}
	})
}

func (p *assetDocumentPanel) close(discard bool) {
	ed := p.reg.Editor()
	if ed == nil || ed.Docs == nil || ed.Docs.AssetDocument(p.doc.Asset) != p.doc {
		return
	}
	manager, assetID, panelID := ed.Docs, p.doc.Asset, p.ID()
	if err := manager.CloseAsset(assetID, discard); err != nil {
		p.report(err)
		return
	}
	// Closing may reopen the AssetID; do not stop or hide the new panel or preview.
	if ed.Docs == manager && manager.AssetDocument(assetID) == nil {
		if player, ok := ed.AssetPlayers[string(p.doc.Kind)]; ok && player.Playing != nil && player.Stop != nil && player.Playing(ed) == assetID &&
			ed.Docs == manager && manager.AssetDocument(assetID) == nil {
			player.Stop(ed)
		}
	}
	if p.reg.deps.Workspace != nil {
		panel, _ := p.reg.deps.Workspace.Panel(panelID)
		if old, ok := panel.(*safeClosingPanel); ok && old.p == p {
			p.reg.ClosePanel(panelID)
		}
	}
}
