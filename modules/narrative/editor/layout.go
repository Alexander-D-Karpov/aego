package editor

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type graphLayout struct {
	Selected string
	Center   mathx.Vec2
	Zoom     float32
	Folded   map[string]bool
	Lines    bool
}

func (v *graphView) initLayout() {
	rel := state.UserDir + "/dialogue/" + v.doc.Asset.String() + ".json"
	path := v.ed.Docs.Abs(rel)
	if f, err := v.ed.Docs.OpenSource(rel); err == nil {
		var l graphLayout
		data, err := io.ReadAll(io.LimitReader(f, 1<<20))
		f.Close()
		if err == nil && len(data) < 1<<20 && json.Unmarshal(data, &l) == nil && len(l.Folded) <= dialogue.MaxNodes && l.Zoom >= .000001 && l.Zoom <= 2.5 && max(l.Center.X, -l.Center.X, l.Center.Y, -l.Center.Y) <= 1<<24 {
			v.layout = l
			v.selected, v.zoom, v.center, v.lines.visible = l.Selected, l.Zoom, l.Center, l.Lines
		}
	}
	closePrevious := v.doc.Binding.Close
	v.doc.Binding.Close = func() {
		if closePrevious != nil {
			closePrevious()
		}
		if v.zoom <= 0 || v.parsed == nil {
			return
		}
		l := graphLayout{Selected: v.selected, Center: v.center, Zoom: v.zoom, Lines: v.lines.visible, Folded: map[string]bool{}}
		for _, c := range v.cards {
			if c.folded {
				l.Folded[c.id] = true
			}
		}
		b, err := json.Marshal(l)
		if err == nil {
			err = document.WriteAtomic(path, b)
		}
		if err != nil {
			v.ed.Notify(context.LevelError, err.Error())
		}
	}
}

func (v *graphView) fold() {
	folded := !v.cards[v.index[v.selected]].folded
	if v.layout.Folded == nil {
		v.layout.Folded = make(map[string]bool)
	}
	for i := range v.cards {
		c := &v.cards[i]
		if !v.isSelected(c.id) {
			continue
		}
		c.folded = folded
		if folded {
			v.layout.Folded[c.id] = true
		} else {
			delete(v.layout.Folded, c.id)
		}
	}
	v.indexLayout()
}

func (v *graphView) annotate(key string) {
	rev := v.rev
	ids := v.selectedIDs()
	title := i18n.Tr("editor.dialogue.frame", "Group frame")
	if key == "note" {
		ids = []string{v.selected}
		title = i18n.Tr("editor.dialogue.comment", "Comment")
	}
	value := stringValue(v.parsed.Blocks[v.index[v.selected]], key)
	v.ed.Ask(context.Question{Title: title, Fields: []string{title}, Values: []string{value}, Buttons: applyButtons(), Submit: func(input []string) {
		if len(input) != 1 {
			return
		}
		v.editErr = v.change(func(doc *aetext.Node) error {
			if v.rev != rev {
				return fmt.Errorf("%s", i18n.Tr("editor.dialogue.stale", "The document changed. Review your text before applying it again."))
			}
			value := strings.TrimSpace(input[0])
			for _, id := range ids {
				n := doc.Blocks[v.index[id]]
				if value == "" {
					n.RemoveField(key)
				} else {
					n.SetField(key, aetext.String(value))
				}
			}
			return nil
		})
	}})
}

func (v *graphView) annotationControls(c *column) {
	ui := c.ui
	a, b := halves(c.row())
	if widgets.ButtonRect(ui, ui.ID("frame"), a, i18n.Tr("editor.dialogue.frame", "Group frame")) {
		v.annotate("frame")
	}
	if widgets.ButtonRect(ui, ui.ID("comment"), b, i18n.Tr("editor.dialogue.comment", "Comment")) {
		v.annotate("note")
	}
	a, b = halves(c.row())
	if widgets.ButtonRect(ui, ui.ID("fold"), a, i18n.Tr("editor.dialogue.fold", "Fold / open")) {
		v.fold()
	}
	if widgets.ButtonRect(ui, ui.ID("duplicate"), b, i18n.Tr("editor.dialogue.duplicate", "Duplicate")) {
		v.duplicate()
	}
	if group := v.cards[v.index[v.selected]].frame; group != "" && c.button("selectFrame", i18n.Tr("editor.dialogue.select_group", "Select group")) {
		v.group = map[string]bool{}
		for _, c := range v.cards {
			if c.frame == group {
				v.group[c.id] = true
			}
		}
	}
}

func (v *graphView) duplicate() {
	_, v.editErr = v.paste(v.copySelection(), "")
	if v.editErr == nil {
		v.zoom = 0
	}
}

func (v *graphView) key(ui *core.Context) bool {
	if ui.Mods() != 0 {
		return false
	}
	switch {
	case ui.KeyPressed(input.KeyF):
		return true
	case ui.KeyPressed(input.KeyL):
		v.lines.visible = !v.lines.visible
		return true
	case ui.KeyPressed(input.KeySpace):
		v.fold()
	case ui.KeyPressed(input.KeyRight) || ui.KeyPressed(input.KeyLeft) || ui.KeyPressed(input.KeyUp) || ui.KeyPressed(input.KeyDown):
		i := v.index[v.selected]
		if ui.KeyPressed(input.KeyLeft) || ui.KeyPressed(input.KeyUp) {
			i--
		} else {
			i++
		}
		v.focusCard(v.cards[(i+len(v.cards))%len(v.cards)].id)
		v.panel.offset = 0
	case ui.KeyPressed(input.KeyMinus):
		v.zoom = max(.000001, v.zoom/1.2)
	case ui.KeyPressed(input.KeyEquals):
		v.zoom = min(2.5, v.zoom*1.2)
	case ui.KeyPressed(input.KeySlash):
		v.panel.narrow = true
		v.panel.offset = 0
		ui.SetFocus(ui.ID("search"))
	case !v.ed.Docs.InPlay() && !v.doc.Source.ReadOnly && v.panel.draft.node == "":
		switch {
		case ui.KeyPressed(input.KeyP):
			v.openPorts(ui)
		case ui.KeyPressed(input.KeyG):
			v.annotate("frame")
		case ui.KeyPressed(input.KeyD):
			v.duplicate()
			return v.editErr == nil
		case ui.KeyPressed(input.KeyN):
			v.annotate("note")
		}
	}
	return false
}

func (v *graphView) paintFrames(ui *core.Context, area mathx.Rect, groups []int) {
	for _, id := range groups {
		g := &v.spatial.groups[id-len(v.cards)-len(v.spatial.edges)]
		key := g.name
		origin := area.Center()
		b := mathx.AABB2{Min: origin.Add(g.box.Min.Sub(v.center).Scale(v.zoom)), Max: origin.Add(g.box.Max.Sub(v.center).Scale(v.zoom))}
		if v.dragging {
			b = v.bounds(area, g.members[0]).ToAABB()
			for _, i := range g.members[1:] {
				b = b.Union(v.bounds(area, i).ToAABB())
			}
		}
		r := mathx.Rect{X: b.Min.X - 8, Y: b.Min.Y - 26, W: b.Size().X + 16, H: b.Size().Y + 34}
		if !r.ToAABB().Intersects(area.ToAABB()) {
			continue
		}
		ui.Outline(r, ui.Theme.Border)
		if r.W < 60 || v.zoom < .25 {
			continue
		}
		r.H = 23
		r.X += 4
		ui.TextIn(r, widgets.Elide(ui, key, r.W-12), ui.Theme.TextDim, core.AlignLeft)
	}
}
