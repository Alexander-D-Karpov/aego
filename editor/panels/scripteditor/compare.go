package scripteditor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type sourceComparison struct {
	stop, rev    uint64
	frame, first int
	old, new     []string
	scroll       float32
}

func (d *sourceComparison) compare(old, new string) {
	before, after := strings.Split(old, "\n"), strings.Split(new, "\n")
	start := 0
	for start < len(before) && start < len(after) && before[start] == after[start] {
		start++
	}
	i, j := len(before), len(after)
	for i > start && j > start && before[i-1] == after[j-1] {
		i--
		j--
	}
	d.first = start + 1
	d.old, d.new = before[start:i], after[start:j]
	d.scroll = 0
}

func (p *Panel) sourceDiff(ui *core.Context, r mathx.Rect, title string) {
	s := p.host.debug.session
	id := core.IDSeq(p.fid, 822)
	if widgets.ButtonRect(ui, id, r, title) {
		ui.OpenPopup(id, mathx.Vec2{X: r.X, Y: r.Y + r.H})
	}
	if !ui.BeginPopup(id, min(ui.Size().X, 540)) {
		return
	}
	defer ui.EndPopup()
	st := s.Stopped()
	d := &p.debug.diff
	if d.stop != st.ID || d.frame != s.Selected || d.rev != p.doc.Code.Rev() {
		old, err := s.Source(st.ID, s.Selected)
		if err != nil {
			widgets.LabelDim(ui, err.Error())
			return
		}
		d.compare(old, string(p.doc.Code.Bytes()))
		d.stop, d.frame, d.rev = st.ID, s.Selected, p.doc.Code.Rev()
	}
	hash := st.Stack[s.Selected].SourceHash
	widgets.LabelDim(ui, fmt.Sprintf("%s · %x → %x", p.doc.Path, hash[:4], p.debug.sum[:4]))
	if widgets.Button(ui, i18n.Tr("editor.scripteditor.open_running", "Open running source in Code")) {
		ui.ClosePopup(id)
		p.host.d.Commands.Run("code.loaded_source")
		return
	}
	n := len(d.old) + len(d.new)
	h := ui.Theme.RowHeight
	widgets.VirtualList(ui, core.IDSeq(id, 1), ui.Cursor().Next(min(h*float32(min(12, n)), max(h, ui.Size().Y-4*h))), n, h, &d.scroll, func(i int, row mathx.Rect) {
		list, sign, col := d.old, "−", ui.Theme.Agent.DiffRemove
		if i >= len(d.old) {
			i -= len(d.old)
			list, sign, col = d.new, "+", ui.Theme.Agent.DiffAdd
		}
		ui.TextIn(row, fmt.Sprintf("%s %d   %s", sign, d.first+i, list[i]), col, core.AlignLeft)
	})
}
