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
	"aego/editor/ext"
	"aego/engine/i18n"
	"aego/format/aetext"
	"aego/format/uidoc"
	"aego/modules/gameui"
	"aego/scene"
	"aego/ui/widgets"
)

const handlerID = gameui.ID + ".screen"

func Hook(r *ext.Registry) error {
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
	return r.DocumentHandler(document.Handler{
		ID: handlerID, Name: i18n.T("editor.gameui.screen", "Game screen"), Icon: "panel.game", Kinds: []asset.ArtifactKind{asset.ArtUIDocument}, Extensions: []string{".aeui"},
		Capabilities: document.View | document.EditSource | document.EditMetadata | document.Preview | document.RevealSource, TextSource: true,
		Open: func(d *document.AssetDocument) error {
			if d.Source == nil {
				return r.DocumentInspector()(d)
			}
			bindDocument(r.Editor(), d)
			return r.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
				v := &screenView{ed: r.Editor(), doc: doc}
				closePrevious := doc.Binding.Close
				doc.Binding.Close = func() {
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
	b := &d.Binding
	b.CanUndo = src.Code.CanUndo
	b.CanRedo = src.Code.CanRedo
	b.Dirty = src.Dirty
	b.PreviewSource = src.Code.Bytes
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

type screenView struct {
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
	if d := v.ed.Docs.AssetDocument(id); d != nil && d.Source != nil && d.Kind == asset.ArtUIDocument {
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

func (v *screenView) refresh() {
	src := v.doc.Source
	if v.loaded && v.rev == src.Code.Rev() && v.assets == v.ed.AssetRev {
		return
	}
	v.loaded, v.rev, v.assets = true, src.Code.Rev(), v.ed.AssetRev
	v.current, v.problem = uidoc.Parse(src.Code.Bytes(), v.doc.Path)
	if v.problem != nil {
		return
	}
	v.tpl, v.problem = uidoc.Expand(v.doc.Asset, v)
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
	if d == nil || d.Handler != handlerID || ed.Docs.AssetDocument(d.Asset) != d || ed.Docs.InPlay() || !d.Capabilities.Has(document.EditSource) {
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

func (v *screenView) draw(f *services.Frame, area mathx.Rect) {
	ui := f.UI
	v.refresh()
	if v.problem != nil {
		widgets.LabelWrapped(ui, v.problem.Error(), true)
		return
	}
	th := &ui.Theme
	canvas := area
	canvas.H = max(0, area.H-th.RowHeight*10-11*th.Spacing)
	size := v.current.Size
	scale := min(canvas.W/size.X, canvas.H/size.Y)
	ui.List().Rect(canvas, th.Background)
	ui.PushClip(canvas)
	var drawErr error
	var src asset.Resolver
	if v.ed.Loader != nil {
		src = v.ed.Loader
	}
	v.boxes, drawErr = v.preview.Draw(ui.List(), canvas, scale, v.boxes, v.tpl, v.ed.Engine, v.ed.Renderer, src)
	var selected *uidoc.Placement
	var fallback bool
	for i, w := range v.boxes {
		if !w.Visible || w.Clip.W <= 0 || w.Clip.H <= 0 {
			continue
		}
		p := &v.tpl.Items[i]
		e := &p.Element
		ui.PushClip(w.Clip)
		if e.ID == v.selected && p.Document == v.doc.Asset {
			selected = p
			fallback = w.PercentFallback
			ui.List().RectOutline(w.Bounds, th.Accent, 2)
		}
		ui.PopClip()
	}
	ui.PopClip()
	if ui.Pressed(ui.ID("canvas"), canvas) {
		for i := len(v.boxes) - 1; i >= 0; i-- {
			p := &v.tpl.Items[i]
			if p.Document == v.doc.Asset && v.boxes[i].Visible && v.boxes[i].Clip.Contains(ui.Mouse()) {
				v.selected = p.Element.ID
				break
			}
		}
	}
	ui.Cursor().Next(canvas.H)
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
	if v.doc.Source.ReadOnly || v.ed.Docs.InPlay() {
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
	if drawErr != nil {
		widgets.LabelWrapped(ui, drawErr.Error(), true)
	}
	if v.errorEdit != nil {
		widgets.LabelWrapped(ui, v.errorEdit.Error(), true)
	} else if err := v.doc.WorkingPreview.Error; err != "" {
		widgets.LabelWrapped(ui, err, true)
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
