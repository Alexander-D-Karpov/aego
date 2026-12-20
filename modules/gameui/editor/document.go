// Package editor provides the asset document view for game screens.
package editor

import (
	"bytes"
	"fmt"
	"strings"

	"aego/asset"
	"aego/core/ids"
	"aego/core/mathx"
	"aego/editor/core/context"
	"aego/editor/core/document"
	"aego/editor/core/services"
	"aego/editor/core/workspace"
	"aego/editor/ext"
	"aego/engine/i18n"
	"aego/format/aetext"
	"aego/format/uidoc"
	"aego/modules/gameui"
	"aego/scene"
	"aego/ui/dock"
	"aego/ui/widgets"
)

const handlerID = gameui.ID + ".screen"

func Hook(r *ext.Registry) error {
	r.Profiler(i18n.T("editor.gameui.workspace", "Game UI"), true, drawProfile)
	if err := r.Workspace(workspace.Preset{ID: "screens", Title: i18n.Tr("editor.gameui.workspace", "Game UI"), Order: 23, Explicit: true,
		Slots:  map[string]workspace.Slot{workspace.Scene: workspace.SlotCenter, workspace.Game: workspace.SlotCenter, workspace.Assets: workspace.SlotBrowser, workspace.Hierarchy: workspace.SlotLeft, workspace.Inspector: workspace.SlotRight, workspace.Problems: workspace.SlotBottom, workspace.Console: workspace.SlotBottom},
		Scopes: map[string]workspace.Slot{handlerID: workspace.SlotCenter}, LeftRatio: .14, CenterRatio: .8,
		Splits:      []workspace.PanelSplit{{Panel: workspace.Game, Anchor: workspace.Scene, Side: dock.SideBottom, Ratio: .72}},
		FrontScopes: []string{handlerID}, Front: []string{workspace.Game, workspace.Problems},
	}); err != nil {
		return err
	}
	if err := registerCreate(r); err != nil {
		return err
	}
	if err := r.AssetDrop(string(asset.ArtUIDocument), scene.Space2D, func(sc *scene.Scene, h scene.NodeHandle, id ids.AssetID) {
		c := scene.Add[gameui.UIRoot](sc, h)
		*c = gameui.DefaultRoot()
		c.Document = asset.NewRef[asset.UIDocument](id)
	}); err != nil {
		return err
	}
	clipboard := &selectionCopy{}
	views := map[*document.AssetDocument]*screenView{}
	if err := registerFamily(r); err != nil {
		return err
	}
	if err := registerCatalog(r, views); err != nil {
		return err
	}
	if ed := r.Editor(); ed != nil {
		installProbe(ed, views)
	}
	return r.DocumentHandler(document.Handler{
		ID: handlerID, Name: i18n.T("editor.gameui.screen", "Game screen"), Icon: "file.screen", Kinds: []asset.ArtifactKind{asset.ArtUIDocument}, Extensions: []string{".aeui"},
		Capabilities: document.View | document.EditSource | document.EditMetadata | document.Preview | document.RevealSource, TextSource: true,
		Open: func(d *document.AssetDocument) error {
			if d.Source == nil {
				return r.DocumentInspector()(d)
			}
			bindDocument(r.Editor(), d)
			return r.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
				v := &screenView{ed: r.Editor(), doc: doc, authoring: authoring{copy: clipboard, showSnap: true}}
				views[doc] = v
				v.actions()
				closePrevious := doc.Binding.Close
				doc.Binding.Close = func() {
					delete(views, doc)
					v.preview.Close()
					if closePrevious != nil {
						closePrevious()
					}
				}
				return v.draw
			})(d)
		},
	})
}

func bindDocument(ed *context.Editor, d *document.AssetDocument) {
	src := d.Source
	src.ExplicitSave = true
	src.ValidateSave = func(b []byte) error {
		doc, err := uidoc.Parse(b, d.Path)
		if err != nil {
			return err
		}
		view := &screenView{ed: ed, doc: d, candidate: doc}
		_, err = uidoc.Expand(d.Asset, view)
		return err
	}
	bindJournal(ed, d)
}

func bindJournal(ed *context.Editor, d *document.AssetDocument) {
	src := d.Source
	b := &d.Binding
	b.CanUndo = src.Code.CanUndo
	b.CanRedo = src.Code.CanRedo
	b.Dirty = src.Dirty
	b.PreviewSource = src.Code.Bytes
	handler := d.Handler
	b.ApplySource = func(revision uint64, data []byte) error { return applyDocument(ed, d, handler, revision, data) }
	b.PreviewRevision = src.Code.Rev
	b.PreviewSnapshot = func() ([]byte, uint64, error) {
		data := src.Code.Bytes()
		return data, src.Code.Rev(), src.ValidateSave(data)
	}
	b.PreviewCurrent = func(rev uint64) bool {
		return ed.Docs.AssetDocument(d.Asset) == d && d.Source == src && !src.Conflict && src.Code.Rev() == rev
	}
	history := func(step func() bool) error {
		if !src.ReadOnly && !ed.Docs.InPlay() && step() {
			return preview(ed, d)
		}
		return nil
	}
	b.Undo = func() error { return history(src.Code.Undo) }
	b.Redo = func() error { return history(src.Code.Redo) }
}

func preview(ed *context.Editor, d *document.AssetDocument) error {
	if d.Metadata == nil || ed.Pipeline == nil || ed.Loader == nil {
		return nil
	}
	return ed.ApplyMetadataPreview(d.Asset)
}

type dependency struct {
	tab *document.AssetDocument
	rev uint64
}
type screenView struct {
	authoring
	localePanel
	issues             map[elementID]string
	dependencies       map[ids.AssetID]dependency
	ed                 *context.Editor
	doc                *document.AssetDocument
	selected           uidoc.ElementID
	rev, assets        uint64
	current, candidate *uidoc.Document
	tpl                *uidoc.Template
	boxes              []uidoc.Box
	problem, errorEdit error
	loaded             bool
	preview            gameui.Preview
	editColor          mathx.Color
	colorTarget        uidoc.ElementID
	colorRev           uint64
}

func (v *screenView) UIDocument(id ids.AssetID) ([]byte, bool) {
	if v.candidate != nil && id == v.doc.Asset {
		return v.candidate.Binary(), true
	}
	d := v.ed.Docs.AssetDocument(id)
	if v.dependencies != nil && id != v.doc.Asset {
		v.dependencies[id] = v.dependency(id)
	}
	if d != nil && d.Source != nil && d.Kind == asset.ArtUIDocument {
		src, err := uidoc.Parse(d.Source.Code.Bytes(), d.Path)
		if err != nil {
			return nil, false
		}
		return src.Binary(), true
	}
	if v.ed.Loader == nil {
		return nil, false
	}
	return v.ed.Loader.UIDocument(id)
}

func (v *screenView) dependency(id ids.AssetID) dependency {
	d := v.ed.Docs.AssetDocument(id)
	if d == nil || d.Source == nil {
		return dependency{}
	}
	return dependency{d, d.Source.Code.Rev()}
}
func (v *screenView) dependenciesChanged() bool {
	for id, old := range v.dependencies {
		if v.dependency(id) != old {
			return true
		}
	}
	return false
}
func (v *screenView) refresh() {
	src := v.doc.Source
	if v.loaded && v.rev == src.Code.Rev() && v.assets == v.ed.AssetRev && !v.dependenciesChanged() {
		return
	}
	v.loaded, v.rev, v.assets = true, src.Code.Rev(), v.ed.AssetRev
	v.dependencies = map[ids.AssetID]dependency{}
	v.tpl = nil
	v.boxes = v.boxes[:0]
	v.errorEdit = nil
	v.current, v.problem = uidoc.Parse(src.Code.Bytes(), v.doc.Path)
	if v.problem != nil {
		return
	}
	v.tpl, v.problem = uidoc.Expand(v.doc.Asset, v)
	v.auditNavigation()
	if _, ok := v.current.Lookup(v.selected); !ok {
		v.selected = v.current.Root
		for _, item := range v.current.Elements {
			if item.Kind == "button" {
				v.selected = item.ID
				break
			}
		}
	}
}

func (v *screenView) edit(id uidoc.ElementID, field, value string) error {
	if v.current == nil {
		return fmt.Errorf("no valid screen")
	}
	n := v.current.Source()
	for i, e := range v.current.Elements {
		if e.ID != id {
			continue
		}
		old, _ := n.Blocks[i].Field(field)
		if old.Str == value {
			return nil
		}
		n.Blocks[i].SetField(field, aetext.String(value))
		return Apply(v.ed, v.doc, v.rev, aetext.Write(n))
	}
	return fmt.Errorf("element %s is no longer available", id)
}

// Apply commits one candidate against the live journal shared by the tab and automation.
func Apply(ed *context.Editor, d *document.AssetDocument, revision uint64, data []byte) error {
	return applyDocument(ed, d, handlerID, revision, data)
}

func applyDocument(ed *context.Editor, d *document.AssetDocument, handler string, revision uint64, data []byte) error {
	if d == nil || d.Handler != handler || ed.Docs.AssetDocument(d.Asset) != d || ed.Docs.InPlay() || !d.Capabilities.Has(document.EditSource) {
		return fmt.Errorf("cannot edit a closed or read-only screen")
	}
	src := d.Source
	if src == nil || src.ReadOnly || src.Conflict || src.Code.Rev() != revision || src.ValidateSave == nil {
		return fmt.Errorf("cannot edit a stale or conflicted screen")
	}
	if err := src.ValidateSave(data); err != nil {
		return err
	}
	if bytes.Equal(data, src.Code.Bytes()) {
		return nil
	}
	src.Code.ReplaceSnapshot(data, false)
	return preview(ed, d)
}

func (v *screenView) properties(f *services.Frame) {
	ui := f.UI
	var selected *uidoc.Placement
	fallback := false
	if i := v.at(v.selected); i >= 0 && i < len(v.boxes) {
		selected = &v.tpl.Items[i]
		fallback = v.boxes[i].PercentFallback
	}
	e, ok := v.current.Lookup(v.selected)
	if !ok {
		return
	}
	widgets.Label(ui, e.Name+" · "+e.Kind+" · "+e.ID.Short())
	switch e.Layout.Flow {
	case "row", "column", "grid", "overlay":
		widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.managed", "Layout controls child positions and distributes available space."), false)
	}
	if fallback {
		widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.percent", "Auto size uses the child's natural size before applying percentages."), true)
	}
	if !v.writable() || v.locked[v.selected] {
		return
	}
	ui.PushID(e.ID.String())
	defer ui.PopID()
	field := func(key, label, value string) {
		if _, commit := widgets.TextFieldRect(ui, ui.ID(key), widgets.Field(ui, label), &value, false); commit {
			v.errorEdit = v.edit(e.ID, key, value)
		}
	}
	if e.Kind == "button" || e.Kind == "label" {
		field("text", i18n.Tr("editor.gameui.text", "Text"), e.Text)
	}
	if e.Kind == "button" {
		field("action", i18n.Tr("editor.gameui.action", "Action"), e.Action)
	}
	if selected != nil {
		var layers []string
		fieldName, bit, label := "fill", uidoc.Fill, i18n.Tr("editor.gameui.fill", "Fill")
		if e.Kind == "label" {
			fieldName, bit, label = "ink", uidoc.Ink, i18n.Tr("editor.gameui.ink", "Text color")
		}
		if e.Kind == "image" {
			fieldName, bit, label = "tint", uidoc.Tint, i18n.Tr("editor.gameui.tint", "Tint")
		}
		local := false
		st := selected.Style(0, func(layer string, props uidoc.Property) {
			if props&bit == 0 {
				return
			}
			switch layer {
			case "base":
				layers = append(layers, i18n.Tr("editor.gameui.default", "Default"))
			case "theme":
				layers = append(layers, i18n.Tr("editor.gameui.theme", "Theme"))
			case "variant":
				layers = append(layers, e.Appearance.Variant)
			case "local":
				local = true
				layers = append(layers, i18n.Tr("editor.gameui.local", "Override"))
			}
		})
		if v.colorTarget != e.ID || v.colorRev != v.rev {
			v.colorTarget, v.colorRev = e.ID, v.rev
			v.editColor = st.Fill
			if bit == uidoc.Ink {
				v.editColor = st.Ink
			}
			if bit == uidoc.Tint {
				v.editColor = st.Tint
			}
		}
		edit := widgets.ColorField(ui, ui.ID(fieldName), widgets.Field(ui, label), &v.editColor, false)
		if edit.End {
			v.errorEdit = v.applyStyle(e.ID, fieldName, &v.editColor)
		}
		widgets.Label(ui, strings.Join(layers, " → "))
		if local && widgets.Button(ui, i18n.Tr("editor.gameui.reset", "Reset override")) {
			v.errorEdit = v.applyStyle(e.ID, fieldName, nil)
		}
	}
}

func (v *screenView) applyStyle(id uidoc.ElementID, name string, color *mathx.Color) error {
	var next *uidoc.Document
	var err error
	if color == nil {
		next, err = v.current.ResetStyle(id, name)
	} else {
		next, err = v.current.Change(id, func(n *aetext.Node) { n.SetField(name, aetext.Color(color.SRGBA32())) })
	}
	if err != nil {
		return err
	}
	return Apply(v.ed, v.doc, v.rev, next.Text())
}
