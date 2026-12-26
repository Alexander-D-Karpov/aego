package editor

import (
	"fmt"

	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *timeline) laneTitle(ui *core.Context, t *lane, r mathx.Rect) {
	n := t.node
	id := attr(n)
	if id == v.active {
		ui.Rect(r, ui.Theme.PanelAlt)
	}
	label := id + "  ·  " + stringValue(n, "role") + "." + stringValue(n, "property")
	if a := v.actors[stringValue(n, "role")]; !a.node.IsZero() {
		label = "• " + label
	}
	if group := stringValue(n, "group"); group != "" {
		label = group + " / " + label
	}
	button := ui.ID("seq.title." + id)
	if ui.Clicked(button, r) {
		v.active = id
		v.selected, v.focus = nil, ""
	}
	ui.Box(r, ui.Theme.Radius.Button, ui.WidgetColor(button), ui.Theme.Border)
	drawHeading(ui, r, trackIcons[stringValue(n, "kind")], label, ui.Theme.Text)
	if id == v.active {
		ui.Outline(r, ui.Theme.Accent)
	}
	r.Y += r.H + 3
	for i, action := range []string{"up", "down", "locked", "muted", "solo"} {
		caption := []string{"↑", "↓", "L", "M", "S"}[i]
		actionKey := action
		switch action {
		case "up":
			actionKey = "above"
		case "down":
			actionKey = "below"
		}
		if timelineAction(ui, ui.ID("seq."+id+"."+action), cell(r, i, 5), actionKey, caption) {
			v.active = id
			if action == "solo" {
				if v.solo == id {
					v.solo = ""
				} else {
					v.solo = id
				}
			} else {
				v.editErr = v.modifyTrack(v.rev, id, action)
			}
		}
		if enabled(n, action) || action == "solo" && v.solo == id {
			ui.Outline(cell(r, i, 5), ui.Theme.Accent)
		}
	}
}

func (v *timeline) drawRuler(ui *core.Context, r mathx.Rect) int {
	hit := -1
	h := ui.Theme.RowHeight
	divisions := max(1, int(r.W/112))
	for i := 0; i <= divisions; i++ {
		t := v.offset + min(v.span, scaledTicks(v.span, float64(i)/float64(divisions)))
		x := v.position(r, t)
		ui.Line(mathx.V2(x, r.Y), mathx.V2(x, r.Y+r.H), 1, ui.Theme.Border)
		label := stamp(t)
		if v.span < media.Millisecond*media.Tick(divisions) {
			label = fmt.Sprintf("%d", t)
		}
		ui.TextIn(mathx.Rect{X: x + 3, Y: r.Y, W: 110, H: h}, label, ui.Theme.TextDim, core.AlignLeft)
	}
	for _, t := range []media.Tick{v.from, v.to} {
		if t < v.offset || t > v.offset+v.span {
			continue
		}
		x := v.position(r, t)
		ui.Line(mathx.V2(x, r.Y), mathx.V2(x, r.Y+h*2), 2, ui.Theme.Text)
	}
	for _, n := range v.markers {
		t := tickOf(n, "at")
		if t < v.offset || t > v.offset+v.span {
			continue
		}
		x := v.position(r, t)
		color := ui.Theme.TextDim
		switch stringValue(n, "kind") {
		case "add", "set":
			color = ui.Theme.Accent
		case "choice", "request":
			color = ui.Theme.Error
		}
		ui.Rect(mathx.Rect{X: x, Y: r.Y + h, W: 3, H: h}, color)
	}
	for i, j := 0, 0; i < len(v.markers); i = j {
		n := v.markers[i]
		t := tickOf(n, "at")
		j = v.cueEnd(i)
		if t < v.offset || t > v.offset+v.span {
			continue
		}
		x := v.position(r, t)
		width := min(float32(112), r.X+r.W-x)
		if j < len(v.markers) {
			width = min(width, v.position(r, tickOf(v.markers[j], "at"))-x)
		}
		if (mathx.Rect{X: x - 2, Y: r.Y + h, W: max(6, width+2), H: h}).Contains(ui.Mouse()) || x >= r.X+r.W-3 && (mathx.Rect{X: x - 7, Y: r.Y + h, W: 7, H: h}).Contains(ui.Mouse()) {
			hit = i
		}
		if width < 24 {
			continue
		}
		label := attr(n)
		if group := stringValue(n, "group"); group != "" {
			label = group
		}
		if j-i > 1 {
			label = fmt.Sprintf("×%d %s", j-i, label)
		}
		cell := mathx.Rect{X: x + 5, Y: r.Y + h, W: width - 5, H: h}
		if _, ok := n.Field("dialogue"); ok && j == i+1 {
			drawHeading(ui, cell, "file.dialogue", label, ui.Theme.Text)
		} else {
			ui.TextIn(cell, widgets.Elide(ui, label, width-8), ui.Theme.Text, core.AlignLeft)
		}
	}
	return hit
}

func (v *timeline) drawClip(ui *core.Context, r mathx.Rect, c sequence.Clip, quiet bool) mathx.Rect {
	w := c.Window
	x1, x2 := v.position(r, max(w.Start, v.offset)), v.position(r, min(w.End, v.offset+v.span))
	b := mathx.Rect{X: x1, Y: r.Y + 2, W: max(1, x2-x1-1), H: r.H - 4}
	fg, bg := ui.Theme.Text, ui.Theme.PanelAlt
	if quiet {
		fg, bg = ui.Theme.TextDim, ui.Theme.Panel
	}
	ui.Rect(b, bg)
	if v.selected[c.ID] {
		ui.List().RectOutline(b, ui.Theme.Accent, 2)
	} else {
		ui.Outline(b, ui.Theme.Border)
	}
	if b.W > 24 {
		label := c.ID
		if c.Key != "" {
			label = c.Key
		}
		ui.TextIn(b, widgets.Elide(ui, label, b.W-8), fg, core.AlignCenter)
	}
	for _, k := range c.Keys {
		if at, ok := keyTick(w, k.At); ok && at >= v.offset && at <= v.offset+v.span {
			x := v.position(r, at)
			ui.Rect(mathx.Rect{X: x - 2, Y: b.Y + b.H - 7, W: 5, H: 5}, fg)
		}
	}
	fade := func(a, z media.Tick, y1, y2 float32) {
		if z <= v.offset || a >= v.offset+v.span || a == z {
			return
		}
		lo, hi := max(a, v.offset), min(z, v.offset+v.span)
		y := func(t media.Tick) float32 { return y1 + (y2-y1)*float32(float64(t-a)/float64(z-a)) }
		ui.Line(mathx.V2(v.position(r, lo), y(lo)), mathx.V2(v.position(r, hi), y(hi)), 1, ui.Theme.Accent)
	}
	fade(w.Start, w.Start+c.FadeIn, b.Y+b.H, b.Y)
	fade(w.End-c.FadeOut, w.End, b.Y, b.Y+b.H)
	return b
}
