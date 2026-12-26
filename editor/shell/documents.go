package shell

import (
	"fmt"
	"path"
	"reflect"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/preview"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/panels/animation"
	"go.akarpov.ru/aego/editor/panels/animator"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/widgets"
)

// Core routes adapt existing editors; modules add handlers through the extension registry, so the Asset Browser need not enumerate types or choose editors.
func (a *App) registerDocumentHandlers() error {
	if err := animation.RegisterThumbnails(a.ext); err != nil {
		return err
	}
	a.ctx.FallbackAsset = a.ext.DocumentInspector()
	openScene := func(d *document.AssetDocument) error {
		s, err := a.ctx.Docs.Open(d.Path)
		if err != nil {
			return err
		}
		d.Scene, d.ID = s, s.ID
		a.ws.Focus(workspace.Scene)
		return nil
	}
	openCode := func(d *document.AssetDocument) error {
		if d.Source == nil {
			s, err := a.ctx.Docs.OpenScript(d.Path)
			if err != nil {
				return err
			}
			d.Source = s
		}
		if a.ctx.Code == nil {
			return fmt.Errorf("the source editor is unavailable")
		}
		a.ctx.Code.Goto(context.At(d.Path, 1, 1))
		return nil
	}
	for _, h := range []document.Handler{
		{ID: "editor.authoring-source", Name: i18n.Text{En: "Project source"}, Icon: "file.script", Kinds: []asset.ArtifactKind{preview.SourceKind}, Extensions: []string{".go", ".aego"}, Capabilities: document.View | document.RevealSource, TextSource: true, Open: openCode},
		{ID: "editor.scene", Name: i18n.T("editor.document.scene", "Scene"), Icon: "file.scene", Kinds: []asset.ArtifactKind{asset.ArtScene}, Extensions: []string{".aescene"}, Capabilities: document.View | document.EditSource | document.Preview | document.RevealSource, Open: openScene},
		{ID: "editor.prefab", Name: i18n.T("editor.document.prefab", "Prefab"), Icon: "file.prefab", Kinds: []asset.ArtifactKind{asset.ArtPrefab}, Extensions: []string{".aeprefab"}, Capabilities: document.View | document.EditSource | document.Preview | document.RevealSource, Open: openScene},
		{ID: "editor.script", Name: i18n.T("editor.document.script", "Script"), Icon: "file.script", Kinds: []asset.ArtifactKind{asset.ArtScript}, Extensions: []string{".aes"}, Capabilities: document.View | document.EditSource | document.RevealSource, TextSource: true, Open: openCode},
		{ID: "editor.tileset", Name: i18n.T("editor.document.tileset", "Tile Set"), Icon: "file.tileset", Kinds: []asset.ArtifactKind{asset.ArtTileSet}, Extensions: []string{".aetileset"}, Capabilities: document.View | document.EditSource | document.Preview | document.RevealSource, TextSource: true, Open: a.openTileSetDocument},
		{ID: "editor.data", Name: i18n.T("editor.document.data", "Data"), Icon: "file.data", Kinds: []asset.ArtifactKind{asset.ArtData}, Extensions: []string{".aedata"}, Capabilities: document.View | document.EditSource | document.RevealSource, Open: a.openDataDocument},
		{ID: "editor.table", Name: i18n.T("editor.document.table", "Table"), Icon: "file.table", Kinds: []asset.ArtifactKind{asset.ArtTable}, Extensions: []string{".aetable"}, Capabilities: document.View | document.EditSource | document.RevealSource, Open: a.openTableDocument},
		{ID: "editor.animation", Name: i18n.T("editor.document.animation", "Animation"), Icon: "anim.key", Kinds: []asset.ArtifactKind{asset.ArtAnim}, Extensions: []string{".aeanim"}, Capabilities: document.View | document.EditSource | document.RevealSource, Open: func(d *document.AssetDocument) error {
			if (d.Source == nil || !d.Source.Dirty()) && a.animPanel != nil && a.animPanel.PickClip(d.Path) {
				a.ws.Show(animation.ID)
				return nil
			}
			d.SourceHint = i18n.T("editor.document.animation_source", "Source view. To use the Timeline, save source changes and bind this clip to the selected node.")
			d.Note = d.SourceHint.String()
			return openCode(d)
		}},
		{ID: "editor.controller", Name: i18n.T("editor.document.controller", "Animation Controller"), Icon: "anim.graph", Kinds: []asset.ArtifactKind{asset.ArtCtrl}, Extensions: []string{".aectrl"}, Capabilities: document.View | document.EditSource | document.RevealSource, Open: func(d *document.AssetDocument) error {
			if (d.Source == nil || !d.Source.Dirty()) && a.animatorP != nil && a.animatorP.ShowsAsset(d.Path) {
				a.ws.Show(animator.ID)
				return nil
			}
			d.SourceHint = i18n.T("editor.document.controller_source", "Source view. To use the Animator graph, save source changes and bind this controller to the selected node.")
			d.Note = d.SourceHint.String()
			return openCode(d)
		}},
	} {
		if err := a.ext.DocumentHandler(h); err != nil {
			return err
		}
	}
	return a.registerTileSetCreate()
}

func (a *App) openDataDocument(d *document.AssetDocument) error {
	dd, err := a.data.Doc(d.Asset)
	if err != nil {
		d.Capabilities &^= document.EditSource
		d.Note = err.Error()
	} else {
		// dataedit.Doc keeps the model, history and typed icon bound to this document.
		if d.Binding.Model != dd {
			return fmt.Errorf("data document %s could not be bound", d.Path)
		}
	}
	return a.ext.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
		p := a.inspectorPanel.NewAssetView()
		td, _ := a.opt.Types.Schema().ByGoType(reflect.TypeFor[noise.Config]())
		if dd != nil && td != nil && dd.Type == td {
			v, ok := doc.View.(*noisePreview)
			if !ok {
				v = &noisePreview{device: a.ctx.Engine.GPU()}
				doc.View = v
				doc.Binding.Close = v.close
			}
			return func(f *services.Frame, r mathx.Rect) {
				current, err := a.data.Doc(doc.Asset)
				if err != nil || current.Type != td {
					p.DrawAsset(f, r, doc.Asset)
					return
				}
				target, recipe, bake := a.noiseMaskTarget(doc.Asset)
				v.followRecipe(recipe)
				v.draw(f, r, current, doc.Capabilities.Has(document.EditSource) && !a.data.InPlay(), func(area mathx.Rect) { p.DrawAsset(f, area, doc.Asset) }, target, bake)
			}
		}
		if dd != nil && a.ext.HasDataPreview(dd.Type) {
			doc.Capabilities |= document.Preview
			return func(f *services.Frame, r mathx.Rect) {
				if current, err := a.data.Doc(doc.Asset); err == nil && current.Type == dd.Type && !a.data.InPlay() {
					r = a.ext.DrawDataPreview(f, r, doc, current)
				}
				f.UI.PushClip(r)
				defer f.UI.PopClip()
				f.UI.Region(r)
				defer f.UI.PopCursor()
				p.DrawAsset(f, r, doc.Asset)
			}
		}
		return func(f *services.Frame, r mathx.Rect) { p.DrawAsset(f, r, doc.Asset) }
	})(d)
}

func (a *App) openTableDocument(d *document.AssetDocument) error {
	t, err := a.data.Table(d.Asset)
	if err != nil {
		d.Capabilities &^= document.EditSource
		d.Note = err.Error()
		return a.ext.DocumentInspector()(d)
	}
	d.Binding = a.data.TableBinding(t)
	a.openTable(d.Asset)
	return nil
}

// readOnlyAssetView presents identity and capabilities for a known kind without a specialized viewer, never feeding binary bytes to the text editor or pretending to preview them.
func (a *App) readOnlyAssetView(d *document.AssetDocument) {
	ui := a.ctx.UI
	widgets.Label(ui, path.Base(d.Path))
	widgets.LabelDim(ui, d.Path)
	widgets.LabelDim(ui, string(d.Kind)+" · "+d.Asset.String())
	if d.Note != "" {
		widgets.LabelWrapped(ui, d.Note, true)
	}
	widgets.LabelWrapped(ui, i18n.Tr("editor.document.readonly_fallback", "Read-only asset information. This format has no specialized viewer in the enabled modules."), true)
	if d.Capabilities.Has(document.RevealSource) && widgets.Button(ui, i18n.Tr("editor.document.reveal_source", "Reveal Source")) && a.ctx.RevealPath != nil {
		a.ctx.RevealPath(d.Path)
	}
}

func (a *App) focusedAsset() *document.AssetDocument {
	if p, ok := a.ws.Panel(a.ws.Focused()); ok {
		if owner, ok := p.(interface {
			Document() *document.AssetDocument
		}); ok {
			if d := owner.Document(); d != nil {
				return d
			}
		}
	}
	if a.ws.Focused() == workspace.Inspector && a.data != nil {
		if id := a.data.Inspected(); !id.IsZero() {
			d, _ := a.ctx.DocumentForAsset(id)
			return d
		}
	}
	return nil
}

func (a *App) undoDocument() error {
	if d := a.focusedAsset(); d != nil {
		return a.ctx.UndoAsset(d)
	}
	return a.ctx.Undo()
}

func (a *App) redoDocument() error {
	if d := a.focusedAsset(); d != nil {
		return a.ctx.RedoAsset(d)
	}
	return a.ctx.Redo()
}
