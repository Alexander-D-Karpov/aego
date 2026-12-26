package editor

import (
	"cmp"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *graphView) setExpression(id string, at media.Tick, name string) error {
	if at <= 0 {
		return fmt.Errorf("expression markers require a positive tick")
	}
	list := v.graph.Expressions(id)
	index, found := slices.BinarySearchFunc(list, at, func(m dialogue.Expression, t media.Tick) int { return cmp.Compare(m.At, t) })
	if !found && name == "" {
		return nil
	}
	if !found && len(list) >= dialogue.MaxExpressions {
		return fmt.Errorf("more than %d expression markers", dialogue.MaxExpressions)
	}
	return v.edit(id, func(line *aetext.Node) {
		data, _ := line.Field("expressions")
		if name == "" {
			data.List = slices.Delete(data.List, index, index+1)
		} else {
			slot := &aetext.Node{}
			slot.SetField("at", aetext.Int(int64(at)))
			slot.SetField("emotion", aetext.String(name))
			marker := aetext.Struct(slot.Fields...)
			if found {
				data.List[index] = marker
			} else {
				data.List = slices.Insert(data.List, index, marker)
			}
		}
		if len(data.List) == 0 {
			line.RemoveField("expressions")
		} else {
			line.SetField("expressions", aetext.List(data.List...))
		}
	})
}

func (v *graphView) expressionRow(c *column, marks []dialogue.Expression) {
	s := &v.titles
	i, ok := v.index[s.line]
	if !ok {
		return
	}
	line := v.parsed.Blocks[i]
	cast, _ := v.parsed.Field("speakers")
	role := lookupRecord(cast, "id", stringValue(line, "speaker"))
	if role < 0 {
		return
	}
	images, _ := record(cast.List[role]).Field("portraits")
	if len(images.List) == 0 && len(marks) == 0 {
		return
	}
	row := c.row()
	name := stringValue(line, "emotion")
	if name == "" {
		name = "neutral"
	}
	left, right := media.Tick(-1), media.Tick(-1)
	exact := false
	for _, m := range marks {
		if m.At > s.at {
			right = m.At
			break
		}
		if m.At < s.at {
			left = m.At
		} else {
			exact = true
		}
		name = m.Emotion
	}
	ui := c.ui
	text := i18n.Tr("editor.dialogue.emotion", "Expression") + " · " + name
	first := cell(row, 0, 6)
	first.W = first.W*2 + 4
	ui.TextIn(first, widgets.Elide(ui, text, first.W-6), ui.Theme.Text, core.AlignLeft)
	move := func(key, text string, n int, to media.Tick) {
		if to >= 0 && widgets.ButtonRect(ui, ui.ID("titles.expression."+key), cell(row, n, 6), text) {
			s.seek(to)
		}
	}
	move("prev", "←", 2, left)
	move("next", "→", 3, right)
	if s.at == 0 {
		return
	}
	if exact && widgets.ButtonRect(ui, ui.ID("titles.unmark"), cell(row, 5, 6), i18n.Tr("editor.dialogue.delete_cue", "Delete")) {
		v.editErr = v.setExpression(s.line, s.at, "")
		return
	}
	pick := cell(row, 4, 6)
	if !exact {
		pick.W = pick.W*2 + 4
	}
	options := []string{i18n.Tr("editor.dialogue.at_cursor", "Set expression")}
	for _, p := range images.List {
		options = append(options, stringValue(record(p), "emotion"))
	}
	index := 0
	if widgets.Combo(ui, ui.ID("titles.expression"), pick, &index, options, false) && index > 0 {
		v.editErr = v.setExpression(s.line, s.at, options[index])
	}
}

func drawExpressions(ui *core.Context, timeline mathx.Rect, marks []dialogue.Expression, pos func(media.Tick) float32) {
	for _, m := range marks {
		x := pos(m.At)
		ui.Rect(mathx.Rect{X: x - 3, Y: timeline.Y + timeline.H/2 - 2, W: 6, H: 4}, ui.Theme.Accent)
	}
}
