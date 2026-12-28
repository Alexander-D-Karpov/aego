package scripteditor

import (
	"fmt"
	"path"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) closeInspection(ui *core.Context) {
	if p.debug.stopID == 0 {
		return
	}
	for _, n := range []int{816, 817, 822} {
		id := core.IDSeq(p.fid, n)
		if ui.PopupOpen(id) {
			ui.ClosePopup(id)
			if ui.Focus() == core.IDSeq(id, 1) {
				ui.SetFocus(0)
			}
		}
	}
	p.debug.diff = sourceComparison{}
	p.debug.stopID = 0
}

func frameLabel(i int, f *debugger.Frame) string {
	name := fmt.Sprintf("#%d  %s · %s:%d:%d", i, f.Function, path.Base(f.File), f.Line, max(1, f.Point.Column))
	if !f.Coroutine.IsZero() {
		name += fmt.Sprintf(" · #%d.%d", f.Coroutine.Index, f.Coroutine.Gen)
	}
	if f.Host != "" {
		name += " · Go " + f.Host
	}
	return name
}

func (p *Panel) callStack(ui *core.Context, box mathx.Rect, s *debugger.Session, st *debugger.Stop, where string) {
	id := core.IDSeq(p.fid, 816)
	title := frameLabel(s.Selected, &st.Stack[s.Selected]) + " · " + where
	frames := &p.host.debug.atStop(st.ID).stack
	requested := p.debug.stackRequested == st.ID
	p.debug.stackRequested = 0
	if box.W > 20 && widgets.ButtonRect(ui, id, box, widgets.Elide(ui, title, box.W-12)) || requested {
		if frames.labels == nil {
			frames.labels = make([]string, len(st.Stack))
			for i := range st.Stack {
				frames.labels[i] = frameLabel(i, &st.Stack[i])
			}
			frames.filter()
			frames.selected = s.Selected
			frames.scroll = float32(s.Selected) * (ui.Theme.RowHeight + 4)
		}
		p.openSearch(ui, id, box)
		ui.EditBuffer(core.IDSeq(id, 1), frames.query).SelectAll()
		if enterKey(ui) {
			return
		}
	}
	if node := st.Stack[s.Selected].Node; node != "" {
		title += "\n" + node
	}
	widgets.Tooltip(ui, id, title)
	if !p.beginSearch(ui, id, 520) {
		return
	}
	defer ui.EndPopup()
	frames.list(ui, id, 3, nil, func(i int) {
		ui.ClosePopup(id)
		ui.CancelFocus()
		h := p.host
		h.queue = append(h.queue, func() { h.showFrame(s, st, i) })
	})
}

func (h *Host) StopTime() string {
	if h == nil || h.debug.session == nil {
		return ""
	}
	st := h.debug.session.Stopped()
	if st == nil || st.Time == nil {
		return ""
	}
	return " · " + i18n.Tr("editor.scripteditor.stop_tick", "Tick {n} · Frame {frame}",
		i18n.Str("n", fmt.Sprint(st.Time.Tick)), i18n.Str("frame", fmt.Sprint(st.Time.Updates)))
}

// ScriptStop links Console and Problems to the live stop without retaining a frame in either history.
func (h *Host) ScriptStop(ui *core.Context, r mathx.Rect) float32 {
	s := h.debug.session
	if s == nil || !s.Waiting() || s.Selected < 0 || s.Selected >= len(s.Stopped().Stack) || r.W < r.H {
		return 0
	}
	st, i := s.Stopped(), s.Selected
	f := &st.Stack[i]
	title := stopLabel(st.Reason) + " · " + frameLabel(i, f) + h.StopTime()
	if id, ok := h.frameOwner(); ok && r.W >= r.H*3 {
		sc := h.docs().PlayDoc().Scene()
		owner := sc.Path(sc.Handle(id))
		title += " · " + owner
		r.W -= r.H + 2
		icon := mathx.Rect{X: r.X + r.W + 2, Y: r.Y, W: r.H, H: r.H}
		if d, ok := h.d.Commands.Get("code.show_owner"); ok && widgets.IconButton(ui, ui.ID("script-stop-owner"), icon, d.Icon, d.Title()+" · "+owner) {
			h.queue = append(h.queue, func() {
				if current, alive := h.frameOwner(); alive && current == id && s == h.debug.session && s.Stopped() == st && s.Selected == i {
					h.showDebugNode(id)
				}
			})
		}
	}
	id := ui.ID("script-stop-location")
	if widgets.ButtonRect(ui, id, r, widgets.Elide(ui, title, r.W-12)) {
		h.queue = append(h.queue, func() { h.showFrame(s, st, i) })
	}
	widgets.Tooltip(ui, id, title)
	return r.H + ui.Theme.Spacing
}
