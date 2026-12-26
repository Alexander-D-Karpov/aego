package editor

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/iconuse"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *screenView) pickInclude(parent elementID) {
	if v.ed.Pipeline == nil {
		return
	}
	var options []string
	var files []ids.AssetID
	for _, item := range v.ed.Pipeline.Assets() {
		if item.Kind == asset.ArtUIDocument && item.ID != v.doc.Asset {
			options = append(options, item.Path)
			files = append(files, item.ID)
		}
	}
	if len(files) == 0 {
		v.errorEdit = fmt.Errorf("%s", i18n.Tr("editor.gameui.empty_refs", "Create another screen to use it here."))
		return
	}
	rev := v.rev
	v.ed.Ask(context.Question{
		Title:  i18n.Tr("editor.gameui.embed", "Insert screen"),
		Fields: []string{i18n.Tr("editor.gameui.screen", "Game screen")}, Values: []string{options[0]}, Choices: [][]string{options},
		Buttons: []string{i18n.Tr("editor.gameui.insert", "Insert"), i18n.Tr("editor.art.cancel", "Cancel")},
		Submit: func(values []string) {
			if len(values) != 1 || v.rev != rev || !v.writable() {
				return
			}
			i := slices.Index(options, values[0])
			if i < 0 {
				return
			}
			e, ok := v.current.Lookup(parent)
			if !ok {
				return
			}
			next, id, err := v.current.Insert(parent, len(e.Children), "include", mathx.Rect{W: 320, H: 180}, func(n *aetext.Node) { n.SetField("document", aetext.AssetRef(files[i].String())) })
			if v.commit(next, err) {
				v.choose(id, false)
			}
		},
	})
}
func (v *screenView) tree(ui *core.Context, r mathx.Rect) {
	ui.PushID("tree")
	defer ui.PopID()
	h := ui.Theme.RowHeight
	header := mathx.Rect{X: r.X, Y: r.Y, W: r.W, H: h}
	ui.TextIn(header, i18n.Tr("editor.gameui.tree", "Tree"), ui.Theme.TextDim, core.AlignLeft)
	list := mathx.Rect{X: r.X, Y: r.Y + h, W: r.W, H: max(0, (r.H-3*h)*.58)}
	v.viewOrder = v.viewOrder[:0]
	v.depth = v.depth[:0]
	for i, p := range v.tpl.Items {
		d := 0
		if p.Parent >= 0 {
			d = v.depth[p.Parent] + 1
			if d <= 0 || v.folded[v.tpl.Items[p.Parent].Key] {
				d = -1
			}
		}
		v.depth = append(v.depth, d)
		if d >= 0 {
			v.viewOrder = append(v.viewOrder, i)
		}
	}
	widgets.VirtualList(ui, ui.ID("elements"), list, len(v.viewOrder), h, &v.scrollTree, func(i int, row mathx.Rect) {
		index := v.viewOrder[i]
		p := &v.tpl.Items[index]
		local := p.Document == v.doc.Asset
		e := &p.Element
		label := e.Name
		if label != e.Kind {
			label += " · " + e.Kind
		}
		if v.locked[e.ID] {
			label = "× " + label
		}
		if !e.Visible {
			label = "— " + label
		}
		icon := iconuse.Control(e.Kind)
		if v.issue(e) != "" {
			icon = "status.warning"
		}
		id := ui.ID(p.Key.String())
		width := row.W - float32(v.depth[index]+1)*ui.Theme.Indent - 26
		short := widgets.Elide(ui, label, max(0, width))
		ev := widgets.TreeRowRect(ui, id, row, widgets.TreeRow{
			Label: short, Depth: v.depth[index], HasChildren: len(e.Children) > 0 || !e.Include.IsZero(), Open: !v.folded[p.Key],
			Selected: local && v.selectedID(e.ID), Dim: !local || !e.Visible, Guides: true, Icon: icon,
		})
		if short != label {
			widgets.Tooltip(ui, id, label)
		}
		if ev.Toggled {
			v.folded[p.Key] = !v.folded[p.Key]
		} else if ev.Pressed && local {
			v.choose(e.ID, ui.Mods().Has(input.ModShift))
			v.canvasFocus = true
		}
		if ev.DoubleClicked && !local {
			_, v.errorEdit = v.ed.OpenAsset(p.Document)
		}
	})
	header.Y = list.Y + list.H
	e, _ := v.current.Lookup(v.selected)
	visibility, lock := i18n.Tr("editor.gameui.hide", "Hide"), i18n.Tr("editor.gameui.lock", "Lock")
	if !e.Visible {
		visibility = i18n.Tr("editor.gameui.show", "Show")
	}
	if v.locked[e.ID] {
		lock = i18n.Tr("editor.gameui.unlock", "Unlock")
	}
	switch bar(ui, header, visibility, lock, "↑", "↓") {
	case 0:
		v.change("visible", aetext.Bool(!e.Visible))
	case 1:
		v.locked[e.ID] = !v.locked[e.ID]
	case 2:
		v.reorder(-1)
	case 3:
		v.reorder(1)
	}
	header.Y += h
	ui.TextIn(header, i18n.Tr("editor.gameui.palette", "Palette"), ui.Theme.TextDim, core.AlignLeft)
	list.Y = header.Y + h
	list.H = max(0, r.Y+r.H-list.Y)
	palette := uidoc.Palette()
	id := ui.ID("palette")
	widgets.VirtualList(ui, ui.ID("kinds"), list, len(palette), h, &v.scrollPalette, func(i int, row mathx.Rect) {
		kind := palette[i].Name
		if ui.MouseOver(id, row) {
			ui.Rect(row, ui.Theme.Border)
		}
		label := row
		if icon := iconuse.Control(kind); widgets.HasIcon(ui, icon) {
			widgets.IconAt(ui, mathx.Rect{X: row.X + 2, Y: row.Y + (row.H-16)/2, W: 16, H: 16}, icon, ui.Theme.TextDim)
			label.X += 22
			label.W = max(0, label.W-22)
		}
		ui.TextIn(label, kind, ui.Theme.Text, core.AlignLeft)
		if ui.Pressed(id, row) {
			ui.CaptureMouse(id)
			v.chosenKind = kind
		}
	})
	if v.chosenKind != "" {
		if ui.Active() != id || !ui.MouseDown(input.MouseLeft) && !ui.MouseReleased(input.MouseLeft) {
			v.chosenKind = ""
			return
		}
		if ui.MouseReleased(input.MouseLeft) {
			ui.ReleaseMouse()
			if list.Contains(ui.Mouse()) || v.canvas.Contains(ui.Mouse()) {
				v.add(v.chosenKind, ui.Mouse())
				v.tab = 0
			}
			v.chosenKind = ""
		}
	}
}
