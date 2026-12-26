package editor

import (
	"fmt"
	"math"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *timeline) draw(f *services.Frame, area mathx.Rect) {
	ui := f.UI
	v.refresh()
	if v.issue != nil {
		widgets.LabelWrapped(ui, v.issue.Error(), true)
		return
	}
	h := ui.Theme.RowHeight
	if area.W < 240 || area.H < 7*(h+4) {
		widgets.LabelWrapped(ui, i18n.Tr("editor.sequence.enlarge", "Enlarge the sequence tab to edit."), true)
		return
	}
	ui.PushClip(area)
	defer ui.PopClip()
	ui.Rect(area, ui.Theme.Background)
	col := column{ui, mathx.Rect{X: area.X + 6, Y: area.Y + 6, W: area.W - 12, H: h}}
	v.advance(ui.Time)
	v.transport(&col)
	v.toolbar(&col)
	footer := col.r
	footer.Y = area.Y + area.H - 2*(h+4)
	body := col.r
	body.H = footer.Y - body.Y - 4
	if v.curve != nil {
		v.drawKeys(ui, body)
	} else {
		v.lanes(f, body)
	}
	v.preview.update(v)
	v.readout(ui, footer)
}

func timelineButton(ui *core.Context, r mathx.Rect, index, n int, key, label string) bool {
	b := cell(r, index, n)
	return timelineAction(ui, ui.ID("seq."+key), b, key, label)
}

func (v *timeline) transport(col *column) {
	ui, r := col.ui, col.row()
	button := func(i int, key, label string) bool { return timelineButton(ui, r, i, 10, key, label) }
	playKey, play := "play", i18n.Tr("editor.sequence.play", "Play")
	if v.playing {
		playKey, play = "pause", i18n.Tr("editor.dialogue.pause", "Pause")
	}
	if button(0, "start", "|<") {
		v.seek(0)
	}
	if button(1, "prev", "-1") {
		v.step(-1)
	}
	if button(2, playKey, play) {
		v.toggle(ui.Time)
	}
	if button(3, "stop", i18n.Tr("editor.sequence.stop", "Stop")) {
		v.seek(v.from)
		v.preview.close(v)
		v.stopSound()
	}
	if button(4, "next", "+1") {
		v.step(1)
	}
	if button(5, "end", ">|") {
		v.seek(v.program.Duration())
	}
	if button(6, "range", i18n.Tr("editor.sequence.range", "Range")) {
		v.editRange()
	}
	clock := cell(r, 7, 10)
	clock.W = r.X + r.W - clock.X
	if widgets.ButtonRect(ui, ui.ID("seq.clock"), clock, stamp(v.cursor)) {
		v.editRange()
	}
	r = col.row()
	if button(0, "keyPrev", "< K") {
		v.jump(false, false)
	}
	if button(1, "keyNext", "K >") {
		v.jump(true, false)
	}
	if button(2, "before", "< M") {
		v.jump(false, true)
	}
	if button(3, "after", "M >") {
		v.jump(true, true)
	}
	if button(4, "fit", i18n.Tr("editor.sequence.fit", "Fit")) {
		v.offset = 0
		v.span = v.program.Duration()
	}
	if button(5, "less", "−") {
		v.zoom(.5, -2)
	}
	if button(6, "more", "+") {
		v.zoom(.5, 2)
	}
	b := cell(r, 7, 10)
	b.W = r.X + r.W - b.X
	rate := v.program.Rate()
	widgets.Combo(ui, ui.ID("seq.snap"), b, &v.grid, []string{fmt.Sprintf("%g fps", float64(rate.Num)/float64(rate.Den)), fmt.Sprintf("%d BPM", v.bpm), "48 kHz", i18n.Tr("editor.sequence.free", "No snapping")}, false)
}

func (v *timeline) toolbar(col *column) {
	ui, r := col.ui, col.row()
	button := func(i int, key, label string) bool { return timelineButton(ui, r, i, 8, key, label) }
	if button(0, "track", i18n.Tr("editor.sequence.track", "Track")) {
		v.trackDialog()
	}
	if button(1, "clip", i18n.Tr("editor.sequence.clip", "Clip")) {
		v.clipDialog(false)
	}
	if button(2, "add", i18n.Tr("editor.sequence.new_clip", "Add clip")) {
		v.clipDialog(true)
	}
	action, key := "addKey", i18n.Tr("editor.sequence.key", "Key")
	if v.soundSelected() {
		action, key = "listen", i18n.Tr("editor.sequence.listen", "Listen")
		if v.audio != nil && v.audio.timeline == v {
			action, key = "stopSound", i18n.Tr("editor.dialogue.stop_audio", "Stop audio")
		}
	}
	if button(3, action, key) {
		if v.soundSelected() {
			v.editErr = v.listen()
		} else {
			v.keyDialog()
		}
	}
	if button(4, "split", i18n.Tr("editor.sequence.split", "Split")) {
		v.editErr = v.editClips(clipGesture{rev: v.rev, kind: "split", base: v.cursor})
	}
	if button(5, "copy", i18n.Tr("editor.sequence.copy", "Copy")) {
		v.copySelection()
	}
	if button(6, "paste", i18n.Tr("editor.sequence.paste", "Paste")) {
		v.editErr = v.paste(v.cursor)
	}
	if button(7, "delete", i18n.Tr("editor.sequence.remove", "Remove")) {
		v.editErr = v.editClips(clipGesture{rev: v.rev, kind: "delete"})
	}
}

func (v *timeline) readout(ui *core.Context, r mathx.Rect) {
	r = v.takes.draw(v, ui, r)
	rate := v.program.Rate()
	frame, _ := rate.Nearest(v.cursor)
	status := fmt.Sprintf("#%d   %d   ·   %s – %s", frame, v.cursor, stamp(v.from), stamp(v.to))
	if v.drag != nil {
		status += fmt.Sprintf("   Δ %+d", v.drag.delta)
	}
	if _, c := v.clip(v.focus); c != nil {
		w := c.Window
		status += fmt.Sprintf("   ·   %s   %s – %s   ×%d/%d", c.ID, stamp(w.Start), stamp(w.End), w.Speed.Num, w.Speed.Den)
	}
	if v.curve == nil {
		if _, c := v.clip(v.focus); c != nil && len(c.Keys) > 0 {
			btn := r
			btn.W = min(118, r.W/3)
			btn.X += r.W - btn.W
			r.W -= btn.W + 6
			if widgets.ButtonRect(ui, ui.ID("seq.curve"), btn, i18n.Tr("editor.sequence.curve", "Curve")) {
				v.editErr = v.openKeys()
			}
		}
	}
	ui.TextIn(r, widgets.Elide(ui, status, r.W), ui.Theme.Text, core.AlignLeft)
	r.Y += r.H + 4
	if v.editErr != nil {
		ui.TextIn(r, widgets.Elide(ui, v.editErr.Error(), r.W), ui.Theme.Error, core.AlignLeft)
		return
	}
	if v.linkErr != nil {
		ui.TextIn(r, widgets.Elide(ui, v.linkErr.Error(), r.W), ui.Theme.Error, core.AlignLeft)
		return
	}
	v.samples = v.program.EvaluateSolo(v.samples, v.cursor, v.solo)
	var info []string
	for _, s := range v.samples {

		text := fmt.Sprintf("%s.%s = %.4g", s.Role, s.Property, s.Value)
		if s.Key != "" {
			text = s.Key
		}
		info = append(info, text)
	}
	if len(info) == 0 {
		info = append(info, i18n.Tr("editor.sequence.hint", "Shift selects a group. Alt disables snapping. Ctrl drags source time or stretches the right edge."))
	}
	ui.TextIn(r, widgets.Elide(ui, strings.Join(info, "    ·    "), r.W), ui.Theme.TextDim, core.AlignLeft)
}

func (v *timeline) position(rect mathx.Rect, t media.Tick) float32 {
	return rect.X + rect.W*float32(float64(t-v.offset)/float64(v.span))
}
func (v *timeline) point(rect mathx.Rect, x float32) media.Tick {
	return v.offset + min(v.span, max(0, scaledTicks(v.span, float64((x-rect.X)/rect.W))))
}

func (v *timeline) lanes(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	h := ui.Theme.RowHeight
	left := min(226, r.W*.34)
	chart := mathx.Rect{X: r.X + left, Y: r.Y, W: r.W - left, H: r.H}
	step := 2*h + 8
	count := max(1, int((r.H-h*2)/step))
	last := max(0, len(v.tracks)-count)
	id := ui.ID("seq.chart")
	if v.drag == nil && ui.MouseOver(id, r) {
		if scroll := ui.ScrollY(1); scroll != 0 {
			if !chart.Contains(ui.Mouse()) || ui.Mods().Has(input.ModShift) {
				v.scroll -= int(math.Copysign(1, float64(scroll)))
			} else {
				v.zoom(float64((ui.Mouse().X-chart.X)/chart.W), float64(mathx.Clamp(scroll, -8, 8)))
			}
		}
		if ui.MouseDown(input.MouseMiddle) {
			step := scaledTicks(v.span, float64(-ui.MouseDelta().X/chart.W))
			next, err := v.offset.Add(step)
			if err != nil {
				next = v.program.Duration()
			}
			v.offset = min(max(0, next), v.program.Duration()-v.span)
		}
	}
	v.scroll = min(last, max(0, v.scroll))
	controls := mathx.Rect{X: r.X, Y: r.Y, W: left - 4, H: h}
	if timelineButton(ui, controls, 0, 2, "newTrack", i18n.Tr("editor.sequence.new_track", "Add track")) {
		v.newTrack()
	}
	if timelineButton(ui, controls, 1, 2, "newMarker", "+ M") {
		v.markerDialog("")
	}
	controls.Y += h + 2
	if timelineButton(ui, controls, 0, 3, "above", "↑") {
		v.scroll = max(0, v.scroll-1)
	}
	if timelineButton(ui, controls, 1, 3, "below", "↓") {
		v.scroll = min(last, v.scroll+1)
	}
	if timelineButton(ui, controls, 2, 3, "shot", i18n.Tr("editor.sequence.preview", "Preview")) {
		if v.preview.owner == v {
			v.preview.close(v)
		} else {
			v.editErr = v.preview.open(v)
		}
	}
	if v.preview.owner == v {
		ui.Outline(cell(controls, 2, 3), ui.Theme.Accent)
	}
	for i := v.scroll; i < min(len(v.tracks), v.scroll+count); i++ {
		l := &v.tracks[i]
		y := r.Y + 2*h + 4 + step*float32(i-v.scroll)
		label := mathx.Rect{X: r.X, Y: y, W: left - 4, H: h}
		v.laneTitle(ui, l, label)
		if f.DnD != nil {
			v.roleDrop(f, l, label)
		}
	}
	ui.PushClip(chart)
	defer ui.PopClip()
	ui.Rect(chart, ui.Theme.Panel)
	cue := v.drawRuler(ui, chart)
	pressed := ui.Pressed(id, chart)
	if pressed && cue >= 0 {
		v.pickCue(cue)
		pressed = false
	}
	m := ui.Mouse()
	for i := v.scroll; i < min(len(v.tracks), v.scroll+count); i++ {
		l := &v.tracks[i]
		strip := mathx.Rect{X: chart.X, Y: r.Y + 2*h + 4 + step*float32(i-v.scroll), W: chart.W, H: step - 4}
		ui.Rect(strip, ui.Theme.Background)
		if pressed && strip.Contains(m) {
			v.active = attr(l.node)
		}
		if f.DnD != nil {
			v.itemDrop(f, l, strip)
		}
		for _, j := range v.visibleClips(i) {
			c := l.clips[j]
			if g := v.drag; g != nil && v.selected[c.ID] {
				if w, err := shiftWindow(c.Window, g.kind, g.delta); err == nil {
					c.Window = w
				}
			}
			if c.Window.End <= v.offset || c.Window.Start >= v.offset+v.span {
				continue
			}
			rect := v.drawClip(ui, strip, c, enabled(l.node, "muted") || v.solo != "" && v.solo != attr(l.node))
			if laneAsset(stringValue(l.node, "kind")) == asset.ArtAudio && rect.W >= 5 {
				v.wave(ui, rect, c)
			}
			if pressed && rect.Contains(m) {
				pressed = false
				if ui.Mods().Has(input.ModShift) || !v.selected[c.ID] {
					v.choose(c.ID, ui.Mods().Has(input.ModShift))
				} else {
					v.focus = c.ID
				}
				if !v.selected[c.ID] || enabled(l.node, "locked") || v.doc.Source.ReadOnly || v.ed.Docs.InPlay() {
					continue
				}
				kind, base := "move", c.Window.Start
				edge := min(float32(7), rect.W/4)
				if m.X >= v.position(strip, c.Window.End)-edge {
					kind, base = "right", c.Window.End
					if ui.Mods().Has(input.ModCtrl) {
						kind = "stretch"
					}
				} else if m.X < v.position(strip, c.Window.Start)+edge {
					kind = "left"
				} else if ui.Mods().Has(input.ModCtrl) {
					kind = "slip"
				}
				v.playing = false
				v.drag = &clipGesture{rev: v.rev, kind: kind, base: base, down: m.X}
				ui.CaptureMouse(id)
			}
		}
	}
	if pressed {
		v.drag = &clipGesture{rev: v.rev, kind: "scrub", base: v.cursor, down: m.X}
		ui.CaptureMouse(id)
	}
	if v.drag != nil {
		v.dragAt(ui, chart)
	}
	if v.cursor >= v.offset && v.cursor <= v.offset+v.span {
		x := v.position(chart, v.cursor)
		ui.Line(mathx.V2(x, r.Y), mathx.V2(x, r.Y+r.H), 2, ui.Theme.Accent)
	}
}

func (v *timeline) dragAt(ui *core.Context, chart mathx.Rect) {
	id := ui.ID("seq.chart")
	g := v.drag
	release := ui.MouseReleased(input.MouseLeft)
	cancel := ui.Active() != id || ui.KeyPressed(input.KeyEscape) || !release && !ui.MouseDown(input.MouseLeft) || !v.doc.Binding.PreviewCurrent(g.rev)
	if !cancel {
		d := scaledTicks(v.span, float64((ui.Mouse().X-g.down)/chart.W))
		if g.kind == "scrub" {
			where := v.point(chart, ui.Mouse().X)
			if !ui.Mods().Has(input.ModAlt) {
				where = v.snap(where, scaledTicks(v.span, 5/float64(chart.W)), false)
			}
			v.seek(where)
		} else if math.Abs(float64(ui.Mouse().X-g.down)) >= 2 {
			t, err := g.base.Add(d)
			if err == nil && t >= 0 && t <= v.program.Duration() && g.kind != "slip" && !ui.Mods().Has(input.ModAlt) {
				d = v.snap(t, scaledTicks(v.span, 5/float64(chart.W)), true) - g.base
			}
			g.delta = d
		} else {
			g.delta = 0
		}
		if !release {
			return
		}
		if g.kind != "scrub" && g.delta != 0 {
			v.editErr = v.editClips(*g)
		}
	} else if g.kind == "scrub" {
		v.seek(g.base)
	}
	if ui.Active() == id {
		ui.ReleaseMouse()
	}
	v.drag = nil
}
