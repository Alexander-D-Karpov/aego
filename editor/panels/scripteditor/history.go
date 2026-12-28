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

const CommandCreateTest = "code.create_test"

type testDraft struct {
	src               context.PlayRange
	open              bool
	first, last       int64
	name, field, want string
}

func (h *Host) historyCommand() command.Desc {
	return command.Desc{ID: CommandCreateTest, Name: "Create Test from Paused Play", Category: "Scripts", Icon: "anim.record", Order: 518,
		Enabled: func() bool {
			return h.active != nil && !h.d.Tests.Running && h.d.PlayRange().Ticks > 0
		},
		Run: func() error {
			src := h.d.PlayRange()
			h.active.tests.history = testDraft{src: src, open: true, first: 1, last: int64(src.Ticks),
				name: fmt.Sprintf("play-%d-%d", src.Seed, src.Ticks),
			}
			return nil
		},
	}
}

func (p *Panel) historyPopup(ui *core.Context, b mathx.Rect) {
	d := &p.tests.history
	id := core.IDSeq(p.fid, 854)
	if d.open {
		d.open = false
		ui.OpenPopup(id, mathx.Vec2{X: b.X, Y: b.Y + b.H})
	}
	if !ui.BeginPopup(id, 338) {
		return
	}
	defer ui.EndPopup()
	if d.src != p.host.d.PlayRange() {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.test_stale", "Play moved. Select the range again."))
		return
	}
	widgets.LabelDim(ui, d.src.Scene)
	widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.test_name", "Test name"))
	widgets.TextField(ui, core.IDSeq(id, 1), &d.name)
	limit := int64(d.src.Ticks)
	rangeField(ui, id, 2, i18n.Tr("editor.scripteditor.test_first", "First tick"), &d.first, 1, limit)
	rangeField(ui, id, 3, i18n.Tr("editor.scripteditor.test_last", "Check at tick"), &d.last, d.first, limit)
	widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.test_warmup", "Earlier ticks replay to restore the scene."))
	widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.test_field", "Script field (Node.Script.field)"))
	widgets.TextField(ui, core.IDSeq(id, 4), &d.field)
	widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.test_value", "Expected value"))
	widgets.TextField(ui, core.IDSeq(id, 5), &d.want)
	if widgets.Button(ui, i18n.Tr("editor.scripteditor.test_save", "Save test and input")) {
		path, err := p.host.d.CreateTest(context.PlayTest{
			Seed: d.src.Seed, Revision: d.src.Revision, First: int(d.first), Last: int(d.last),
			ID: d.name, Field: d.field, Expected: d.want,
		})
		if err != nil {
			p.host.d.Notices.Notify(context.LevelError, err.Error())
			return
		}
		ui.ClosePopup(id)
		p.host.Open(path, 1)
	}
}
