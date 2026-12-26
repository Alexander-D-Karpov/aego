package editor

import (
	"fmt"
	"math"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type card struct {
	folded          bool
	frame, note     string
	id, kind, title string
	pos             mathx.Vec2
	outs            []string
	detail          []string
	search          string
}

type graphView struct {
	links          storySources
	linkErr        error
	booth          recordingView
	audio          *audition
	titles         subtitleEdit
	layout         graphLayout
	spatial        canvasIndex
	picker         portPicker
	lines          lineSheet
	panel          sidebarState
	group          map[string]bool
	clipboard      *clipboard
	out            int
	graph          *dialogue.Graph
	search         string
	preview        *dialogue.Run
	report         *dialogue.Report
	runner         bool
	doc            *document.AssetDocument
	ed             *context.Editor
	rev            uint64
	parsed         *aetext.Node
	cards          []card
	index          map[string]int
	issue, editErr error
	selected       string
	zoom           float32
	center         mathx.Vec2
	dragging       bool
	down, delta    mathx.Vec2
}

func (v *graphView) refresh() {
	rev := v.doc.Source.Code.Rev()
	if rev == v.rev && (v.parsed != nil || v.issue != nil) {
		if v.parsed != nil && !v.links.current(v.ed) {
			v.links.reset(v.ed)
			v.linkErr = narrative.CheckDialogueLinks(v.graph, v.doc.Asset, &v.links)
		}
		return
	}
	v.rev = rev
	v.dragging = false
	v.delta = mathx.Vec2{}
	v.parsed = nil
	v.cards = nil
	v.spatial = canvasIndex{}
	v.index = nil
	doc, err := dialogue.Parse(v.doc.Source.Code.Bytes(), v.doc.Path)
	v.issue = err
	if err != nil {
		return
	}
	v.parsed = doc.Source()
	v.graph = doc.Graph()
	v.links.reset(v.ed)
	v.linkErr = narrative.CheckDialogueLinks(v.graph, v.doc.Asset, &v.links)
	v.lines.index(v.parsed)
	v.preview = nil
	v.report = nil
	v.index = make(map[string]int, len(v.parsed.Blocks))
	for i, n := range v.parsed.Blocks {
		id, _ := n.Attr("id")
		c := card{id: id.Str, kind: n.Head, title: n.Label, frame: stringValue(n, "frame"), note: stringValue(n, "note"), folded: v.layout.Folded[id.Str]}
		v.index[c.id] = i
		c.pos = mathx.V2(float32(i%4)*226, float32(i/4)*150)
		if p, ok := n.Field("position"); ok {
			c.pos = mathx.V2(float32(p.List[0].AsFloat()), float32(p.List[1].AsFloat()))
		}
		if c.note != "" {
			c.detail = append(c.detail, "· "+c.note)
		}
		for _, name := range []string{"name", "speaker", "emotion", "text", "command", "result", "var", "event", "entry", "value"} {
			if f, ok := n.Field(name); ok {
				if f.Kind == aetext.VString {
					c.detail = append(c.detail, f.Str)
				} else {
					c.detail = append(c.detail, aetext.FormatValue(f))
				}
			}
		}
		for _, o := range n.Blocks {
			if o.Head == "case" {
				val, _ := o.Field("value")
				c.detail = append(c.detail, aetext.FormatValue(val))
			} else {
				c.detail = append(c.detail, stringValue(o, "text"))
			}
		}
		ports(n, func(_ *aetext.Node, p port) { c.outs = append(c.outs, p.to) })
		c.search = strings.ToLower(c.id + " " + c.frame + " " + c.title + " " + c.kind + " " + strings.Join(c.detail, " "))
		v.cards = append(v.cards, c)
	}
	v.indexLayout()
	if _, ok := v.index[v.selected]; !ok {
		v.selected = v.cards[0].id
	}
}

func (v *graphView) edit(id string, apply func(*aetext.Node)) error {
	i, ok := v.index[id]
	if !ok || v.parsed == nil {
		return fmt.Errorf("unknown dialogue node %q", id)
	}
	next := v.parsed.Clone()
	apply(next.Blocks[i])
	return v.doc.Binding.ApplySource(v.rev, aetext.Write(next))
}

const cardWidth = 184

func (c *card) height() float32 {
	if c.folded {
		return 52
	}
	return 64 + float32(len(c.detail))*26
}

func (v *graphView) extents() (mathx.Vec2, mathx.Vec2) {
	lo, hi := v.cards[0].pos, v.cards[0].pos
	for i := range v.cards {
		c := &v.cards[i]
		lo.X, lo.Y = min(lo.X, c.pos.X), min(lo.Y, c.pos.Y)
		hi.X, hi.Y = max(hi.X, c.pos.X+cardWidth), max(hi.Y, c.pos.Y+c.height())
	}
	return lo, hi
}
func (v *graphView) fit(area mathx.Rect) {
	lo, hi := v.extents()
	v.zoom = mathx.Clamp(min((area.W-20)/(hi.X-lo.X), (area.H-20)/(hi.Y-lo.Y)), 0.000001, 1.25)
	v.center = lo.Add(hi).Scale(.5)
}
func (v *graphView) bounds(area mathx.Rect, i int) mathx.Rect {
	c := &v.cards[i]
	p := c.pos
	if v.dragging && v.isSelected(c.id) {
		p = p.Add(v.delta)
	}
	p = area.Center().Add(p.Sub(v.center).Scale(v.zoom))
	return mathx.Rect{X: p.X, Y: p.Y, W: cardWidth * v.zoom, H: c.height() * v.zoom}
}

func (v *graphView) interact(ui *core.Context, area mathx.Rect) {
	id := ui.ID("links")
	m := ui.Mouse()
	writable := !v.doc.Source.ReadOnly && !v.ed.Docs.InPlay() && v.doc.Binding.PreviewCurrent(v.rev)
	if ui.MouseOver(id, area) && !v.dragging {
		if wheel := ui.ScrollY(1); wheel != 0 {
			before := v.zoom
			v.zoom = mathx.Clamp(before*float32(math.Pow(1.18, float64(mathx.Clamp(wheel, -6, 6)))), .000001, 2.5)
			v.center = v.center.Add(m.Sub(area.Center()).Scale(1/before - 1/v.zoom))
		}
		if ui.MouseDown(input.MouseMiddle) {
			v.center = v.center.Sub(ui.MouseDelta().Scale(1 / v.zoom))
		}
	}
	if ui.Pressed(id, area) {
		if writable && !v.runner && v.panel.draft.node == "" {
			if i, edge, ok := v.socketAt(area, m); ok {
				v.selectCard(v.cards[i].id, false)
				v.out = edge
				v.openPorts(ui)
				return
			}
		}
		visible, _, _ := v.visibleLayout(area)
		for k := len(visible) - 1; k >= 0; k-- {
			i := visible[k]
			if !v.bounds(area, i).Contains(m) {
				continue
			}
			key := v.cards[i].id
			if ui.Mods().Has(input.ModShift) || !v.isSelected(key) {
				v.selectCard(key, ui.Mods().Has(input.ModShift))
			} else {
				v.selected = key
				v.out = 0
			}
			if writable {
				v.dragging = true
				v.down = m
				ui.CaptureMouse(id)
			}
			break
		}
	}
	if !v.dragging {
		return
	}
	release := ui.MouseReleased(input.MouseLeft)
	cancel := !writable || ui.Active() != id || ui.KeyPressed(input.KeyEscape) || !release && !ui.MouseDown(input.MouseLeft)
	if !cancel {
		v.delta = m.Sub(v.down).Scale(1 / v.zoom)
		if !release {
			return
		}
		if v.delta != (mathx.Vec2{}) {
			v.editErr = v.arrange(v.delta, "move")
		}
	}
	if ui.Active() == id {
		ui.ReleaseMouse()
	}
	v.dragging = false
	v.delta = mathx.Vec2{}
}

func kindTitle(kind string) string {
	switch kind {
	case "entry":
		return i18n.Tr("editor.dialogue.entry", "Entry")
	case "line":
		return i18n.Tr("editor.dialogue.line", "Line")
	case "choice":
		return i18n.Tr("editor.dialogue.choice", "Choice")
	case "wait":
		return i18n.Tr("editor.dialogue.wait", "Wait")
	case "set":
		return i18n.Tr("editor.dialogue.set", "Set value")
	case "add":
		return i18n.Tr("editor.dialogue.add", "Add value")
	case "switch":
		return i18n.Tr("editor.dialogue.switch", "Switch")
	case "branch":
		return i18n.Tr("editor.dialogue.branch", "Branch")
	case "call":
		return i18n.Tr("editor.dialogue.call", "Call")
	case "return":
		return i18n.Tr("editor.dialogue.return", "Return")
	case "jump":
		return i18n.Tr("editor.dialogue.jump", "Jump")
	case "end":
		return i18n.Tr("editor.dialogue.end", "End")
	case "action":
		return i18n.Tr("editor.dialogue.action", "Command")
	}
	return kind
}

func (v *graphView) paint(ui *core.Context, area mathx.Rect) {
	ui.Rect(area, ui.Theme.Background)
	ui.PushClip(area)
	defer ui.PopClip()
	cards, edges, groups := v.visibleLayout(area)
	v.paintFrames(ui, area, groups)
	for _, id := range edges {
		edge := v.spatial.edges[id-len(v.cards)]
		c := &v.cards[edge.from]
		j, to := edge.port, c.outs[edge.port]
		r := v.bounds(area, edge.from)
		q := v.bounds(area, edge.to)
		start := socket(r, j, len(c.outs))
		end := mathx.V2(q.X, q.Y+q.H*.5)
		if max(start.X, end.X) < area.X || min(start.X, end.X) > area.X+area.W || max(start.Y, end.Y) < area.Y || min(start.Y, end.Y) > area.Y+area.H {
			continue
		}
		color := ui.Theme.TextDim
		if v.isSelected(c.id) || v.isSelected(to) {
			color = ui.Theme.Accent
		}
		ui.Line(start, end, 1.5, color)
	}
	for _, i := range cards {
		c := &v.cards[i]
		r := v.bounds(area, i)
		if !r.ToAABB().Intersects(area.ToAABB()) {
			continue
		}
		ui.Rect(r, ui.Theme.Panel)
		bar := r
		bar.H = min(25, r.H)
		ui.Rect(bar, ui.Theme.PanelAlt)
		if v.isSelected(c.id) {
			ui.List().RectOutline(r, ui.Theme.Accent, 2)
		} else {
			ui.Outline(r, ui.Theme.Border)
		}
		if r.W < 54 || r.H < ui.LineHeight() {
			continue
		}
		ui.PushClip(r)
		line := bar
		line.X += 7
		line.W -= 14
		draw := func(text string, color mathx.Color) {
			ui.TextIn(line, widgets.Elide(ui, text, line.W-2*ui.Theme.Padding), color, core.AlignLeft)
		}
		kind := kindTitle(c.kind)
		if c.folded {
			kind = "+ " + kind
		}
		icon := nodeIcons[c.kind]
		if c.kind == "action" {
			if _, ok := v.parsed.Blocks[v.index[c.id]].Field("sequence"); ok {
				icon = "file.sequence"
			}
		}
		drawHeading(ui, line, icon, kind, ui.Theme.TextDim)
		line.Y += bar.H
		line.H = 20
		name := c.title
		if name == "" {
			name = c.id
		}
		if line.Y+line.H <= r.Y+r.H {
			draw(name, ui.Theme.Text)
		}
		for _, s := range c.detail {
			line.Y += 21
			if line.Y+line.H > r.Y+r.H {
				break
			}
			draw(s, ui.Theme.TextDim)
		}
		ui.PopClip()
		if v.zoom >= .35 && !v.runner {
			for j := range c.outs {
				pt := socket(r, j, len(c.outs))
				color := ui.Theme.TextDim
				if c.id == v.selected && j == v.out {
					color = ui.Theme.Accent
				}
				ui.Rect(mathx.Rect{X: pt.X - 4, Y: pt.Y - 4, W: 8, H: 8}, color)
			}
		}
	}
}

func (v *graphView) draw(f *services.Frame, area mathx.Rect) {
	ui := f.UI
	v.refresh()
	if v.issue != nil {
		widgets.LabelWrapped(ui, v.issue.Error(), true)
		return
	}
	if v.titles.line != "" {
		if i, ok := v.index[v.titles.line]; ok && v.cards[i].kind == "line" && !v.doc.Source.ReadOnly && !v.ed.Docs.InPlay() {
			v.drawTitles(ui, area)
			return
		}
		v.titles = subtitleEdit{}
	}
	if v.booth.open && !v.doc.Source.ReadOnly && !v.ed.Docs.InPlay() {
		v.drawRecordings(ui, area)
		return
	}
	row := ui.Theme.RowHeight
	if area.W < 140 || area.H < row*3 {
		return
	}
	head := area
	head.H = row
	head.W = min(118, head.W)
	area.Y += row + 5
	area.H -= row*2 + 10
	footerY := area.Y + area.H + 5
	fit := captionButton(ui, ui.ID("fit"), head, "view.zoom", i18n.Tr("editor.dialogue.fit", "Fit graph")) || v.zoom == 0
	selected := &v.cards[v.index[v.selected]]
	narrow := area.W < 525
	if area.W >= 420 && area.H >= row*6 {
		head.X += head.W + 4
		head.W = 90
		if widgets.ToggleButton(ui, ui.ID("sheet"), head, i18n.Tr("editor.dialogue.lines", "Lines"), &v.lines.visible) {
			fit = true
		}
	}
	if selected.kind == "line" && !narrow && !v.runner && !v.doc.Source.ReadOnly && !v.ed.Docs.InPlay() {
		head.X += head.W + 4
		head.W = 108
		if captionButton(ui, ui.ID("titles"), head, "cue.captions", i18n.Tr("editor.dialogue.titles", "Subtitles")) {
			v.openTitles(selected.id)
			return
		}
	}
	if !narrow && !v.runner && !v.doc.Source.ReadOnly && !v.ed.Docs.InPlay() {
		head.X += head.W + 4
		head.W = 105
		if captionButton(ui, ui.ID("booth"), head, "mixer.voice", i18n.Tr("editor.dialogue.recordings", "Recordings")) {
			v.booth = recordingView{open: true}
			v.editErr = nil
			return
		}
	}
	if narrow {
		head.W = min(head.W, area.W*.5-2)
		head.X += head.W + 4
		head.W = min(area.W-head.W-4, 148)
		widgets.ToggleButton(ui, ui.ID("details"), head, i18n.Tr("editor.dialogue.details", "Details"), &v.panel.narrow)
	}
	if area.X+area.W-head.X-head.W > 154 {
		head.X += head.W + 8
		head.W = 84
		ui.TextIn(head, i18n.Tr("editor.dialogue.name", "Label"), ui.Theme.TextDim, core.AlignLeft)
		head.X += head.W
		head.W = area.X + area.W - head.X
		label := selected.title
		if v.doc.Source.ReadOnly || v.ed.Docs.InPlay() {
			ui.TextIn(head, label, ui.Theme.Text, core.AlignLeft)
		} else if _, commit := widgets.TextFieldRect(ui, ui.ID("label:"+selected.id), head, &label, false); commit && label != selected.title {
			v.editErr = v.edit(selected.id, func(n *aetext.Node) { n.Label = label })
		}
	}
	if f.Focused && !v.runner && !v.dragging && !ui.WantsKeyboard() && !ui.AnyPopup() && !ui.ModalActive() {
		if v.key(ui) {
			fit = true
		}
	}
	if narrow && v.panel.narrow {
		v.sidebar(ui, area)
	} else {
		if !narrow && area.H >= 160 {
			side := area
			side.W = min(255, area.W*.36)
			side.X = area.X + area.W - side.W
			area.W -= side.W + 6
			v.sidebar(ui, side)
		}
		if v.lines.visible && area.H >= row*6 {
			sheet := area
			sheet.H = min(240, area.H*.42)
			sheet.Y += area.H - sheet.H
			area.H -= sheet.H + 4
			v.drawLines(ui, sheet)
		}
		if fit {
			v.fit(area)
		}
		mapRect := v.mapRect(area)
		if !mapRect.Contains(ui.Mouse()) || v.dragging {
			v.interact(ui, area)
		}
		v.paint(ui, area)
		if mapRect.W > 0 {
			v.overview(ui, area, mapRect)
		}
	}
	status := mathx.Rect{X: area.X, Y: footerY, W: area.W, H: row}
	text := v.selected + "  ·  " + i18n.Tr("editor.dialogue.usage", "Drag nodes to arrange them. Pan with the middle mouse button and zoom with the wheel.")
	color := ui.Theme.TextDim
	if f.Focused && !ui.WantsKeyboard() && !v.runner {
		text = v.selected + " · " + i18n.Tr("editor.dialogue.keys", "Arrows select · F fit · / find · L lines · Space fold · D duplicate · G frame")
	}
	if v.linkErr != nil {
		text, color = v.linkErr.Error(), ui.Theme.Error
	}
	if e := v.doc.WorkingPreview.Error; e != "" {
		text = e
		color = ui.Theme.Accent
	}
	if v.editErr != nil {
		text = v.editErr.Error()
		color = ui.Theme.Accent
	}
	ui.TextIn(status, widgets.Elide(ui, text, status.W-6), color, core.AlignLeft)
	v.drawPorts(ui)
}
