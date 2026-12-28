package scripteditor

import (
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) inspectionAt(off int) string {
	frame, current := p.stoppedFrame()
	if !current || !p.synced() {
		return ""
	}
	file, ok := p.file()
	if !ok {
		return ""
	}
	return langsvc.InspectionPath(p.snap, file, frame.Point.Start, uint32(off))
}

// Each split owns a selection tied to one revision.
func (p *Panel) selectedExpression() (string, bool) {
	doc := p.doc.Code
	sel := doc.Sel
	if p.ownSet {
		if p.ownRev != doc.Rev() {
			return "", false
		}
		sel = p.own
	}
	lo, hi := sel.Range()
	if lo < 0 || hi > doc.Len() || hi-lo > 256 {
		return "", false
	}
	if lo == hi {
		expr := p.inspectionAt(lo)
		return expr, expr != ""
	}
	if _, ok := p.stoppedFrame(); !ok {
		return "", false
	}
	expr := strings.TrimSpace(string(doc.Slice(lo, hi-lo, nil)))
	return expr, expr != "" && !strings.ContainsAny(expr, "\n\r")
}

// A call owns its own filter and open branch, even when several files show the same stop.
func (i *inspection) variables(frame int) *variableList {
	if i.locals == nil {
		i.locals = make(map[int]*variableList)
	}
	if i.locals[frame] == nil {
		i.locals[frame] = &variableList{expanded: -1}
	}
	return i.locals[frame]
}

type variableList struct {
	fields           []string
	selected         int
	query            string
	scroll           float32
	expanded, cursor int
	branch           []inspectedBranch
}

// Only the open path is retained. Even a large slice contributes a count and a visible page.
type inspectedBranch struct {
	path            string
	index, children int
}

type inspectionPage struct {
	first  int
	values []debugger.Variable
}

func (p *Panel) drawVariables(ui *core.Context, box mathx.Rect, s *debugger.Session, v *variableList) {
	id := core.IDSeq(p.fid, 817)
	fields := v.fields
	st := s.Stopped()
	selected := v.selected
	requested := p.debug.localsRequested == st.ID
	p.debug.localsRequested = 0
	if widgets.ButtonRect(ui, id, box, widgets.Elide(ui, fields[selected], max(0, box.W-16))) || requested {
		p.openSearch(ui, id, box)
		ui.EditBuffer(core.IDSeq(id, 1), v.query).SelectAll()
		if enterKey(ui) {
			return
		}
	}
	if !p.beginSearch(ui, id, max(310, min(550, box.W))) {
		return
	}
	defer ui.EndPopup()
	frame := st.Stack[s.Selected]
	if widgets.SearchField(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), &v.query) {
		v.cursor, v.scroll, v.expanded = 0, 0, -1
		v.branch = nil
	}
	rows := make([]int, 0, len(frame.Variables))
	start, children := -1, 0
	q := strings.ToLower(strings.TrimSpace(v.query))
	q, fieldsOnly := strings.CutPrefix(q, "self.")
	content := 0
	for i, x := range frame.Variables {
		if (fieldsOnly && !x.Field) || (q != "" && !strings.Contains(strings.ToLower(x.Name), q)) {
			continue
		}
		rows = append(rows, i)
		content++
		if v.expanded == i {
			start = len(rows)
			children = x.Children
			for _, node := range v.branch {
				children += node.children
			}
			content += children
		}
	}
	if content == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.no_matches_for", "No matches for {query}", i18n.Str("query", v.query)))
		return
	}
	line := ui.Theme.RowHeight
	viewport := ui.Cursor().Next(min(line*float32(max(1, min(content, 10))), max(line, ui.Size().Y-3*line)))
	moveListCursor(ui, &v.cursor, &v.scroll, content, line, viewport.H)
	if enterKey(ui) {
		widgets.EnsureVisible(&v.scroll, v.cursor, line, viewport.H)
	}
	pages := make([]inspectionPage, len(v.branch)+1)
	branch, expanded := v.branch, v.expanded
	widgets.VirtualList(ui, core.IDSeq(id, 2), viewport, content, line, &v.scroll, func(k int, r mathx.Rect) {
		i := k
		child := -1
		if start >= 0 && k >= start {
			if k < start+children {
				i = start - 1
				child = k - start
			} else {
				i -= children
			}
		}
		idx := rows[i]
		x := frame.Variables[idx]
		name := x.Name
		if x.Field {
			name = "self." + name
		}
		label := fields[idx]
		expr := name
		depth := 0
		expandable := x.Children > 0
		open := expanded == idx
		if child >= 0 {
			// Descend past an expanded row, or subtract all of its descendants when it is above this row.
			remaining := children - x.Children
			for depth < len(branch) {
				node := branch[depth]
				if child <= node.index {
					break
				}
				if child > node.index+remaining {
					child -= remaining
					break
				}
				child -= node.index + 1
				remaining -= node.children
				expr = node.path
				depth++
			}
			page := &pages[depth]
			if page.values == nil || child < page.first || child-page.first >= len(page.values) {
				items, err := s.Children(st.ID, s.Selected, expr, child, 16)
				if err != nil {
					ui.TextIn(r, widgets.Elide(ui, err.Error(), r.W), ui.Theme.Error, core.AlignLeft)
					return
				}
				page.first, page.values = child, items
			}
			item := page.values[child-page.first]
			if !strings.HasPrefix(item.Name, "[") {
				expr += "."
			}
			expr += item.Name
			label = item.Name + " = " + item.Text
			expandable = item.Children > 0 && depth+1 < debugger.MaxInspectDepth && len(expr) <= 256
			open = depth < len(branch) && branch[depth].index == child
			x = item
			depth++
			indent := min(float32(depth)*line, max(0, r.W-3*line))
			r.X += indent
			r.W -= indent
		}
		wid := core.IDSeq(id, 10+k)
		if expandable {
			toggle := mathx.Rect{X: r.X, Y: r.Y, W: line, H: r.H}
			widgets.Chevron(ui, toggle, open, ui.Theme.TextDim)
			r.X += line
			r.W -= line
			if ui.Clicked(core.IDSeq(wid, 1), toggle) || k == v.cursor && ui.KeyPressed(input.KeyTab) {
				if child < 0 {
					v.expanded, v.branch = idx, nil
					if open {
						v.expanded = -1
					}
					v.cursor = i
				} else {
					v.branch = branch[: depth-1 : depth-1]
					v.cursor = start + child
					for _, parent := range v.branch {
						v.cursor += parent.index + 1
					}
					if !open {
						v.branch = append(v.branch, inspectedBranch{expr, child, x.Children})
					}
				}
				widgets.EnsureVisible(&v.scroll, v.cursor, line, viewport.H)
			}
		}
		link := core.IDSeq(wid, 2)
		selected := k == v.cursor
		if x.IsNodeReference() && p.host.referenceLink(ui, link, &r, s, expr, selected) ||
			x.IsAssetReference() && p.host.assetLink(ui, link, &r, s, expr, selected) {
			ui.ClosePopup(id)
			ui.CancelFocus()
			return
		}
		if ui.Clicked(wid, r) || k == v.cursor && enterKey(ui) {
			if ui.Primary() && ui.Clipboard != nil {
				ui.Clipboard.SetText(label)
				ui.SetFocus(core.IDSeq(id, 1))
				return
			}
			v.selected, v.cursor = idx, k
			p.host.debug.expression = expr
			ui.ClosePopup(id)
			ui.CancelFocus()
			p.wantFocus = true
		}
		if ui.RightClicked(wid, r) && ui.Clipboard != nil {
			ui.Clipboard.SetText(label)
		}
		if ui.Hot() == wid || k == v.cursor {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		ui.TextIn(r, widgets.Elide(ui, label, r.W), ui.Theme.Text, core.AlignLeft)
		widgets.Tooltip(ui, wid, label)
	})
}

func (h *Host) WatchLink(ui *core.Context, id core.ID, row *mathx.Rect, expr string, selected bool) bool {
	if h == nil || h.debug.session == nil || !h.debug.session.Waiting() {
		return false
	}
	s := h.debug.session
	target, ok := s.WatchReference(s.Stopped().ID, s.Selected, expr)
	if !ok {
		return false
	}
	if target.Asset {
		return h.assetLink(ui, id, row, s, target.Path, selected)
	}
	return h.referenceLink(ui, id, row, s, target.Path, selected)
}

func (h *Host) referenceLink(ui *core.Context, id core.ID, row *mathx.Rect, s *debugger.Session, expr string, selected bool) bool {
	if h.d.Docs == nil || h.docs().PlayDoc() == nil || row.W < row.H {
		return false
	}
	doc := h.docs().PlayDoc()
	sc := doc.Scene()
	stop, frame := s.Stopped().ID, s.Selected
	raw, ok := s.Reference(stop, frame, expr)
	if !ok || sc == nil {
		return false
	}
	target, err := ids.ParseNodeID(raw)
	if err != nil || !sc.IsAlive(sc.Handle(target)) {
		return false
	}
	row.W -= row.H
	icon := mathx.Rect{X: row.X + row.W, Y: row.Y, W: row.H, H: row.H}
	clicked := widgets.IconButtonRect(ui, id, icon, "panel.hierarchy")
	widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.show_reference", "Show {name} in Hierarchy (Shift+Enter)", i18n.Str("name", sc.Name(sc.Handle(target)))))
	if !clicked && !(selected && ui.Mods().Has(input.ModShift) && enterKey(ui)) {
		return false
	}
	h.queue = append(h.queue, func() {
		if h.debug.session != s || s.Selected != frame || h.docs().PlayDoc() != doc || doc.Scene() != sc {
			return
		}
		if node, live := s.Reference(stop, frame, expr); live && node == raw && sc.IsAlive(sc.Handle(target)) {
			h.showDebugNode(target)
		}
	})
	return true
}
