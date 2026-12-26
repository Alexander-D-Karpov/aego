package editor

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type sidebarState struct {
	debug          routeDebug
	payload        aetext.Value
	declarations   declarationForm
	offset, height float32
	scroll         widgets.ScrollState
	kind, entry    int
	scenario       dialogue.Trial
	path           []dialogue.RouteStep
	pasteTo        string
	recorded       dialogue.Trial
	narrow         bool
	hasRoute       bool
	at             int
	draft          draft
}

type draft struct {
	node     string
	field    string
	text     string
	revision uint64
}

type column struct {
	ui *core.Context
	r  mathx.Rect
}

func (c *column) row() mathx.Rect {
	row := c.r
	c.r.Y += row.H + 4
	return row
}
func halves(row mathx.Rect) (mathx.Rect, mathx.Rect) {
	row.W = (row.W - 4) * .5
	b := row
	b.X += b.W + 4
	return row, b
}
func (c *column) title(s string) {
	r := c.row()
	c.ui.TextIn(r, widgets.Elide(c.ui, s, r.W-6), c.ui.Theme.TextDim, core.AlignLeft)
}
func (c *column) button(id, text string) bool {
	return widgets.ButtonRect(c.ui, c.ui.ID(id), c.row(), text)
}

func (v *graphView) sidebar(ui *core.Context, area mathx.Rect) {
	ui.Rect(area, ui.Theme.Panel)
	p := &v.panel
	if p.height < area.H {
		p.offset = 0
	}
	if ui.MouseOver(ui.ID("inspector"), area) {
		p.offset = mathx.Clamp(p.offset-ui.ScrollY(ui.Theme.RowHeight*2), 0, max(0, p.height-area.H))
	}
	ui.PushClip(area)
	defer ui.PopClip()
	c := column{ui, mathx.Rect{X: area.X + 7, Y: area.Y + 6 - p.offset, W: area.W - 23, H: ui.Theme.RowHeight}}
	left, right := halves(c.row())
	editing := !v.runner
	if widgets.ToggleButton(ui, ui.ID("edit"), left, i18n.Tr("editor.dialogue.edit", "Edit"), &editing) {
		v.runner = false
		p.offset = 0
	}
	run := v.runner
	if widgets.ToggleButton(ui, ui.ID("test"), right, i18n.Tr("editor.dialogue.test", "Test route"), &run) {
		v.runner = true
		p.offset = 0
	}
	if v.runner {
		v.testPanel(&c)
	} else {
		v.properties(&c)
	}
	p.height = c.r.Y - area.Y + p.offset + 6
	widgets.ScrollBar(ui, ui.ID("settingsScroll"), mathx.Rect{X: area.X + area.W - 9, Y: area.Y, W: 9, H: area.H}, &p.offset, p.height, area.H, &p.scroll)
}

func (v *graphView) findNext() {
	v.readLanguages()
	query := strings.ToLower(strings.TrimSpace(v.search))
	if query == "" {
		return
	}
	for step := 1; step <= len(v.cards); step++ {
		i := (v.index[v.selected] + step) % len(v.cards)
		c := &v.cards[i]
		if strings.Contains(c.search, query) || v.lines.match(c.id, query) {
			v.focusCard(c.id)
			return
		}
	}
	v.editErr = fmt.Errorf("%s %q", i18n.Tr("editor.dialogue.not_found", "No match for"), v.search)
}

func (v *graphView) focusCard(id string) {
	if i, ok := v.index[id]; ok {
		v.selectCard(id, false)
		v.zoom = max(v.zoom, .85)
		v.center = v.cards[i].pos.Add(mathx.V2(cardWidth*.5, v.cards[i].height()*.5))
	}
}

func (v *graphView) field(c *column, n *aetext.Node, key string) {
	value, ok := n.Field(key)
	if !ok || value.Kind != aetext.VString {
		return
	}
	id := attr(n)
	c.title(key)
	d := &v.panel.draft
	text := value.Str
	if d.node == id && d.field == key {
		text = d.text
	}
	widget := c.ui.ID("prop:" + id + ":" + key)
	focused := c.ui.Focus() == widget
	edited, confirmed := widgets.TextFieldRect(c.ui, widget, c.row(), &text, true)
	if focused && c.ui.KeyPressed(input.KeyEscape) && d.node == id && d.field == key {
		*d = draft{}
		v.editErr = nil
		return
	}
	if focused && (c.ui.KeyPressed(input.KeyEnter) || c.ui.KeyPressed(input.KeyKPEnter)) && d.node == id && d.field == key {
		confirmed = true
	}
	if edited || confirmed {
		if d.node != "" && (d.node != id || d.field != key) {
			v.editErr = fmt.Errorf("%s", i18n.Tr("editor.dialogue.confirm", "Apply or discard the pending edit first."))
			return
		}
		if d.node == "" {
			*d = draft{id, key, text, v.rev}
		}
		d.text = text
		if confirmed {
			v.applyDraft()
		}
	}
}

func (v *graphView) applyDraft() {
	d := &v.panel.draft
	if d.node == "" {
		return
	}
	if d.revision != v.rev {
		v.editErr = fmt.Errorf("%s", i18n.Tr("editor.dialogue.stale", "The document changed. Review your text before applying it again."))
		return
	}
	v.editErr = v.change(func(doc *aetext.Node) error {
		for _, n := range doc.Blocks {
			for _, b := range append([]*aetext.Node{n}, n.Blocks...) {
				if attr(b) == d.node {
					b.SetField(d.field, aetext.String(d.text))
					return nil
				}
			}
		}
		return fmt.Errorf("missing node %q", d.node)
	})
	if v.editErr == nil {
		*d = draft{}
	}
}

func (v *graphView) properties(c *column) {
	ui := c.ui
	s := c.row()
	s.W -= 62
	if _, commit := widgets.TextFieldRect(ui, ui.ID("search"), s, &v.search, true); commit {
		v.findNext()
	}
	s.X += s.W + 4
	s.W = 58
	if widgets.ButtonRect(ui, ui.ID("nextHit"), s, i18n.Tr("editor.dialogue.find", "Find")) {
		v.findNext()
	}
	j := v.index[v.selected]
	n := v.parsed.Blocks[j]
	c.title(kindTitle(n.Head) + " · " + attr(n))
	if v.doc.Source.ReadOnly || v.ed.Docs.InPlay() {
		return
	}
	widgets.ToggleButton(ui, ui.ID("variables"), c.row(), i18n.Tr("editor.dialogue.variables", "Variables"), &v.panel.declarations.show)
	if v.panel.declarations.show {
		v.variableForm(c)
		return
	}
	if n.Head == "action" {
		v.sequencePicker(c, n)
	}
	if n.Head == "set" || n.Head == "add" {
		v.writeEditor(c, n)
	}
	for _, key := range []string{"name", "text", "command", "argument", "result", "event"} {
		v.field(c, n, key)
	}
	if d := &v.panel.draft; d.node != "" {
		c.title(d.node + " · " + d.text)
		a, b := halves(c.row())
		if widgets.ButtonRect(ui, ui.ID("apply"), a, i18n.Tr("editor.dialogue.apply", "Apply")) {
			v.applyDraft()
			return
		}
		if widgets.ButtonRect(ui, ui.ID("discard"), b, i18n.Tr("editor.dialogue.discard", "Discard")) {
			*d = draft{}
			v.editErr = nil
			return
		}
	}
	if n.Head == "line" {
		if v.panel.narrow && c.button("titleDetails", i18n.Tr("editor.dialogue.titles", "Subtitles")) {
			v.openTitles(attr(n))
			return
		}
	}
	if n.Head == "line" || n.Head == "choice" {
		v.rolePicker(c, n)
	}
	var links []port
	ports(n, func(_ *aetext.Node, p port) { links = append(links, p) })
	if len(links) > 0 {
		c.title(i18n.Tr("editor.dialogue.edge", "Outgoing edge"))
		labels := make([]string, len(links))
		for i, p := range links {
			labels[i] = fmt.Sprintf("%d. %s → %s", i+1, p.name, p.to)
		}
		v.out = min(v.out, len(links)-1)
		widgets.Combo(ui, ui.ID("port:"+attr(n)), c.row(), &v.out, labels, false)
		p := links[v.out]
		var targets []string
		for _, b := range v.cards {
			if b.kind != "entry" {
				targets = append(targets, b.id)
			}
		}
		target := slices.Index(targets, p.to)
		if widgets.Combo(ui, ui.ID("target:"+p.edge), c.row(), &target, targets, false) {
			v.editErr = v.redirect(p, targets[target])
			return
		}
		kinds := v.insertKinds()
		v.panel.kind = min(v.panel.kind, len(kinds)-1)
		opts := make([]string, len(kinds))
		for i, k := range kinds {
			opts[i] = kindTitle(k)
		}
		a, b := halves(c.row())
		widgets.Combo(ui, ui.ID("insertKind"), a, &v.panel.kind, opts, false)
		if widgets.ButtonRect(ui, ui.ID("insert"), b, i18n.Tr("editor.dialogue.insert", "Insert")) {
			v.editErr = v.insert(p, kinds[v.panel.kind], "dialogue.new")
			if v.editErr == nil {
				v.zoom = 0
			}
			return
		}
		if c.button("searchPort", i18n.Tr("editor.dialogue.lookup_port", "Find node at port · P")) {
			v.openPorts(ui)
		}
	}
	switch n.Head {
	case "switch":
		v.switchPanel(c, n)
	case "wait", "action", "choice":
		v.deadlinePanel(c, n)
	case "call":
		v.callPanel(c, n)
	}
	if n.Head == "branch" {
		v.guardEditor(c, n, "if", i18n.Tr("editor.dialogue.condition", "Condition"))
	}
	if n.Head == "choice" && len(n.Blocks) < dialogue.MaxOptions && c.button("option", i18n.Tr("editor.dialogue.new_option", "Add reply")) {
		v.editErr = v.addOption(attr(n))
		return
	}
	for i, o := range n.Blocks {
		if o.Head != "option" {
			continue
		}
		ui.PushID(attr(o))
		a, b := halves(c.row())
		ui.TextIn(a, widgets.Elide(ui, attr(o), a.W), ui.Theme.Text, core.AlignLeft)
		if i > 0 && widgets.ButtonRect(ui, ui.ID("up"), b, i18n.Tr("editor.dialogue.up", "Move up")) {
			v.editErr = v.moveOption(attr(n), i, i-1)
		}
		v.field(c, o, "text")
		once, _ := o.Field("once")
		checked := once.Bool
		if widgets.ToggleButton(ui, ui.ID("once"), c.row(), i18n.Tr("editor.dialogue.once", "Once per conversation"), &checked) {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.Blocks[i].SetField("once", aetext.Bool(checked)) })
		}
		v.guardEditor(c, o, "visible", i18n.Tr("editor.dialogue.visible", "Visible when"))
		v.guardEditor(c, o, "enabled", i18n.Tr("editor.dialogue.enabled", "Enabled when"))
		v.field(c, o, "reason")
		if len(n.Blocks) > 1 && c.button("remove", i18n.Tr("editor.dialogue.remove", "Remove reply")) {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.Blocks = slices.Delete(b.Blocks, i, i+1) })
		}
		ui.PopID()
	}
	c.title(fmt.Sprintf("%s · %d", i18n.Tr("editor.dialogue.selection", "Selection"), len(v.selectedIDs())))
	v.annotationControls(c)
	a, b := halves(c.row())
	if widgets.ButtonRect(ui, ui.ID("align"), a, i18n.Tr("editor.dialogue.align", "Align")) {
		v.editErr = v.arrange(mathx.Vec2{}, "row")
	}
	if widgets.ButtonRect(ui, ui.ID("grid"), b, i18n.Tr("editor.dialogue.arrange", "Arrange")) {
		v.editErr = v.arrange(mathx.Vec2{}, "grid")
	}
	if v.clipboard != nil {
		a, b := halves(c.row())
		if widgets.ButtonRect(ui, ui.ID("copy"), a, i18n.Tr("editor.dialogue.copy", "Copy")) {
			*v.clipboard = v.copySelection()
		}
		if len(v.clipboard.nodes) > 0 && widgets.ButtonRect(ui, ui.ID("paste"), b, i18n.Tr("editor.dialogue.paste", "Paste")) {
			_, v.editErr = v.paste(*v.clipboard, v.panel.pasteTo)
			if v.editErr == nil {
				v.zoom = 0
			}
		}
		if v.clipboard.asset != v.doc.Asset && len(v.clipboard.nodes) > 0 {
			c.title(i18n.Tr("editor.dialogue.external", "Target for external edges"))
			choices := []string{i18n.Tr("editor.dialogue.no_link", "Do not link")}
			for _, b := range v.cards {
				if b.kind != "entry" {
					choices = append(choices, b.id)
				}
			}
			i := max(0, slices.Index(choices, v.panel.pasteTo))
			if widgets.Combo(ui, ui.ID("external"), c.row(), &i, choices, false) {
				v.panel.pasteTo = ""
				if i > 0 {
					v.panel.pasteTo = choices[i]
				}
			}
		}
	}
	for _, warning := range v.graph.Warnings() {
		c.title("! " + warning)
	}
}
