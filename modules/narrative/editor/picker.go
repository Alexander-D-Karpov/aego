package editor

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets/palette"
)

type portPicker struct {
	widget *palette.Palette
	rev    uint64
	p      port
	kinds  int
}

func socket(r mathx.Rect, at, total int) mathx.Vec2 {
	return mathx.V2(r.X+r.W, r.Y+r.H*float32(at+1)/float32(total+1))
}

func (v *graphView) socketAt(area mathx.Rect, m mathx.Vec2) (int, int, bool) {
	if v.zoom < .35 {
		return 0, 0, false
	}
	visible, _, _ := v.visibleLayout(area)
	for k := len(visible) - 1; k >= 0; k-- {
		i := visible[k]
		r := v.bounds(area, i)
		if m.X < r.X+r.W-7 || m.X > r.X+r.W+7 {
			continue
		}
		total := len(v.cards[i].outs)
		for j := 0; j < total; j++ {
			pt := socket(r, j, total)
			if y := m.Y - pt.Y; y >= -6 && y <= 6 {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

func (v *graphView) insertKinds() []string {
	kinds := []string{"line", "choice", "action", "wait", "jump", "end", "branch", "call"}
	vars := variables(v.parsed)
	if len(vars) > 0 {
		kinds = append(kinds, "switch")
		for _, kind := range []string{"set", "add"} {
			if len(destinations(vars, kind)) > 0 {
				kinds = append(kinds, kind)
			}
		}
	}
	return kinds
}

func (v *graphView) openPorts(ui *core.Context) {
	if v.panel.draft.node != "" || v.runner || v.ed.Docs.InPlay() || v.doc.Source.ReadOnly || !v.doc.Binding.PreviewCurrent(v.rev) {
		return
	}
	var links []port
	ports(v.parsed.Blocks[v.index[v.selected]], func(_ *aetext.Node, p port) { links = append(links, p) })
	if uint(v.out) >= uint(len(links)) {
		return
	}
	p := palette.New(ui.ID("portPicker"))
	p.NoFavorites = true
	p.Title = links[v.out].owner + " → " + links[v.out].to
	p.Hint = i18n.Tr("editor.dialogue.port_hint", "Search by type, name or ID · Enter to apply · Esc to cancel")
	var items []palette.Item
	for _, kind := range v.insertKinds() {
		items = append(items, palette.Item{Key: kind, Icon: nodeIcons[kind], Label: kindTitle(kind), Category: i18n.Tr("editor.dialogue.insert", "Insert"), Keywords: []string{kind}})
	}
	v.picker = portPicker{widget: p, p: links[v.out], rev: v.rev, kinds: len(items)}
	for _, card := range v.cards {
		if card.kind == "entry" || card.id == links[v.out].to {
			continue
		}
		label := card.id
		if card.title != "" {
			label = card.title + " · " + label
		}
		items = append(items, palette.Item{Key: card.id, Icon: nodeIcons[card.kind], Label: label, Detail: kindTitle(card.kind), Keywords: []string{card.kind, card.id}, Category: i18n.Tr("editor.dialogue.connect", "Connect to existing node")})
	}
	p.SetItems(items)
	p.Show(ui)
}

func (v *graphView) drawPorts(ui *core.Context) {
	view := &v.picker
	p := view.widget
	if p == nil || !p.Active() {
		return
	}
	if v.rev != view.rev || v.ed.Docs.InPlay() || v.doc.Source.ReadOnly || v.runner || !v.doc.Binding.PreviewCurrent(v.rev) {
		p.Hide(ui)
		v.editErr = dialogue.ErrStale
		return
	}
	size := ui.Size()
	w, h := min(float32(680), max(240, size.X-32)), min(float32(420), max(200, size.Y-32))
	result := p.Draw(ui, mathx.Rect{X: (size.X - w) / 2, Y: (size.Y - h) / 2, W: w, H: h})
	if i := result.Pick; uint(i) < uint(len(p.Items())) {
		key := p.Item(i).Key
		p.Hide(ui)
		if i < view.kinds {
			v.editErr = v.insert(view.p, key, "dialogue.new")
			if v.editErr == nil {
				v.zoom = 0
			}
		} else {
			v.editErr = v.redirect(view.p, key)
		}
	} else if result.Close {
		p.Hide(ui)
	}
}
