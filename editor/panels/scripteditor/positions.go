package scripteditor

import (
	"fmt"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const CommandPlayPosition = "code.play_position"

type positionPicker struct {
	open     bool
	query    string
	matches  []context.PlayPosition
	selected int
	scroll   float32
}

func (h *Host) positionCommand() command.Desc {
	return command.Desc{ID: CommandPlayPosition, Name: "Go to Play Frame or Tick", Category: "Scripts", Icon: "panel.history", Order: 518,
		Enabled: func() bool {
			return h.active != nil && (h.d.Tests == nil || !h.d.Tests.Running) && h.d.Tapes.CanBrowsePlay()
		},
		Run: func() error {
			h.active.tests.positions = positionPicker{open: true, matches: h.d.Tapes.PlayPositions("")}
			return nil
		}}
}

func (p *Panel) positionPopup(ui *core.Context, b mathx.Rect) {
	d := &p.tests.positions
	id := core.IDSeq(p.fid, 858)
	if d.open {
		d.open = false
		p.openSearch(ui, id, b)
		if enterKey(ui) {
			return
		}
	}
	if !p.beginSearch(ui, id, 430) {
		*d = positionPicker{}
		return
	}
	defer ui.EndPopup()
	h := p.host
	if !h.d.Commands.Enabled(CommandPlayPosition) {
		widgets.LabelDim(ui, i18n.Tr("editor.play.position_changed", "Play history changed. Select a position again."))
		return
	}
	widgets.LabelDim(ui, i18n.Tr("editor.play.position_help", "Scene visits · 42 for frame · t42 for tick"))
	if widgets.SearchField(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), &d.query) {
		d.matches = h.d.Tapes.PlayPositions(d.query)
		d.selected, d.scroll = 0, 0
	}
	if len(d.matches) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.play.no_boundary", "No frame ends here. Try another position."))
		return
	}
	jump := func(i int) {
		v := d.matches[i]
		ui.ClosePopup(id)
		ui.CancelFocus()
		req := p.request()
		h.queue = append(h.queue, func() {
			if !p.requestCurrent(req) || !h.owns(p) || !h.d.Commands.Enabled(CommandPlayPosition) {
				return
			}
			if err := h.d.Tapes.GoToPlay(v); err != nil {
				h.d.Notices.Notify(context.LevelError, err.Error())
			}
		})
	}
	row := ui.Theme.RowHeight + 4
	box := ui.Cursor().Next(min(float32(min(10, len(d.matches)))*row, max(row, ui.Size().Y-row*4)))
	moveListCursor(ui, &d.selected, &d.scroll, len(d.matches), row, box.H)
	if enterKey(ui) {
		jump(d.selected)
		return
	}
	widgets.VirtualList(ui, core.IDSeq(id, 2), box, len(d.matches), row, &d.scroll, func(i int, r mathx.Rect) {
		key := core.IDSeq(id, 10+i)
		if ui.Clicked(key, r) {
			jump(i)
		}
		if ui.Hot() == key || d.selected == i {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		v := d.matches[i]
		title := fmt.Sprintf("#%d · t%d · %d. %s", v.Frame, v.Tick, v.Visit, v.Scene)
		ui.TextIn(r, widgets.Elide(ui, title, max(0, r.W-8)), ui.Theme.Text, core.AlignLeft)
		widgets.Tooltip(ui, key, fmt.Sprintf("%s · seed %d", title, v.Seed))
	})
}
