package editor

import (
	"fmt"
	"math"

	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func cell(row mathx.Rect, i, count int) mathx.Rect {
	width := (row.W + 4) / float32(count)
	row.X += float32(i) * width
	row.W = width - 4
	return row
}

func (v *graphView) drawTitles(ui *core.Context, area mathx.Rect) {
	s := &v.titles
	v.readLanguages()
	tr := v.titleTrack()
	cues := tr.Cues()
	marks := v.graph.Expressions(s.line)
	end := 4 * media.Second
	if len(marks) > 0 {
		end = max(end, marks[len(marks)-1].At)
	}
	for _, c := range cues {
		end = max(end, c.End)
	}
	h := ui.Theme.RowHeight
	if area.W < 240 || area.H < h*4 {
		if widgets.ButtonRect(ui, ui.ID("exitTimeline"), area, i18n.Tr("editor.dialogue.close_titles", "Back to graph")) {
			v.titles = subtitleEdit{}
		}
		return
	}
	ui.PushClip(area)
	defer ui.PopClip()
	ui.Rect(area, ui.Theme.Background)
	col := column{ui, mathx.Rect{X: area.X + 6, Y: area.Y + 5, W: area.W - 12, H: h}}
	r := col.row()
	button := func(key, label string, i, num int) bool {
		b := cell(r, i, num)
		icon := transportIcons[key]
		if key == "play" && s.playing {
			icon = "play.pause"
		}
		return captionButton(ui, ui.ID("titles."+key), b, icon, label)
	}
	if button("back", i18n.Tr("editor.dialogue.close_titles", "Back to graph"), 0, 4) || ui.KeyPressed(input.KeyEscape) && !ui.AnyPopup() && !ui.ModalActive() && !ui.WantsKeyboard() {
		v.titles = subtitleEdit{}
		v.editErr = nil
		return
	}

	play := i18n.Tr("editor.dialogue.preview_cues", "Preview")
	if s.playing {
		play = i18n.Tr("editor.dialogue.pause", "Pause")
	}
	if button("play", play, 1, 4) {
		if v.audio != nil && v.audio.view == v {
			v.audio.stop()
		}
		if s.at >= end {
			s.at = 0
		}
		s.playing = !s.playing
		s.since, s.base = ui.Time, s.at
	}
	languages := []string{"en", "ru"}
	if v.lines.table != nil && len(v.lines.table.Languages) > 0 {
		languages = nil
		for _, lang := range v.lines.table.Languages {
			languages = append(languages, lang.Tag)
		}
	}
	s.language = min(s.language, len(languages)-1)
	widgets.Combo(ui, ui.ID("titles.language"), cell(r, 2, 4), &s.language, languages, false)
	lang := languages[s.language]
	take := v.audioTrack(lang)
	end = max(end, take.length)
	s.advance(ui.Time, end)
	widgets.Combo(ui, ui.ID("titles.grid"), cell(r, 3, 4), &s.grid, []string{"ms", "24 fps", "25 fps", "23.976 fps", "29.97 fps", "60 fps", "44100 Hz", "48000 Hz"}, false)
	r = col.row()
	if button("before", "−1", 0, 6) {
		s.step(-1)
	}
	if button("after", "+1", 1, 6) {
		s.step(1)
	}
	if button("mark", i18n.Tr("editor.dialogue.mark", "Mark"), 2, 6) {
		s.marker = s.at
	}
	if button("go", i18n.Tr("editor.dialogue.to_mark", "Go to mark"), 3, 6) && s.marker >= 0 {
		s.seek(s.marker)
	}
	units, _ := titleGrids[s.grid].Nearest(s.at)
	timer := cell(r, 4, 6)
	timer.W = 2*timer.W + 4
	ui.TextIn(timer, widgets.Elide(ui, fmt.Sprintf("%s   ·   %d", stamp(s.at), units), timer.W), ui.Theme.Text, core.AlignRight)
	v.drawTake(&col, take, end)
	timeline := col.row()
	timeline.H = 2 * (h + 3)
	col.r.Y += h + 3
	ui.Rect(timeline, ui.Theme.Panel)
	pos := func(at media.Tick) float32 { return timeline.X + timeline.W*float32(float64(at)/float64(end)) }
	for _, cue := range cues {
		part := timeline
		part.X = pos(cue.Start)
		part.W = max(1, pos(cue.End)-part.X-1)
		part.H = h
		if cue.Region != "top" {
			part.Y += h + 3
		}
		ui.Rect(part, ui.Theme.PanelAlt)
		if s.selected == cue.ID || s.group[cue.ID] {
			ui.List().RectOutline(part, ui.Theme.Accent, 2)
		} else {
			ui.Outline(part, ui.Theme.Border)
		}
		if part.W > 26 {
			ui.TextIn(part, widgets.Elide(ui, cue.Key, part.W-8), ui.Theme.Text, core.AlignCenter)
		}
	}
	line := func(at media.Tick, color mathx.Color) {
		ui.Line(mathx.V2(pos(at), timeline.Y), mathx.V2(pos(at), timeline.Y+timeline.H), 2, color)
	}
	drawExpressions(ui, timeline, marks, pos)
	if s.marker >= 0 && s.marker <= end {
		line(s.marker, ui.Theme.TextDim)
	}
	line(min(s.at, end), ui.Theme.Accent)
	if ui.Pressed(ui.ID("titles.cursor"), timeline) {
		fraction := mathx.Clamp((ui.Mouse().X-timeline.X)/timeline.W, 0, 1)
		at := media.Tick(math.Round(float64(fraction) * float64(end)))
		if at < 0 {
			at = end
		}
		if snapped, err := titleGrids[s.grid].Snap(at); err == nil {
			s.seek(min(end, snapped))
		}
		top := ui.Mouse().Y < timeline.Y+timeline.H/2
		if cue, found := tr.At(s.at, top); found {
			s.selectCue(cue.ID, ui.Mods().Has(input.ModShift))
		}
	}
	v.expressionRow(&col, marks)
	r = col.row()
	if button("insert", i18n.Tr("editor.dialogue.add_cue", "+ Cue"), 0, 5) {
		v.editErr = v.addTitle()
	}
	cue, selected := tr.Find(s.selected)
	if selected {
		if button("split", i18n.Tr("editor.dialogue.split", "Split"), 1, 5) {
			v.editErr = v.splitTitle()
		}
		if button("join", i18n.Tr("editor.dialogue.join", "Join"), 2, 5) {
			v.editErr = v.joinTitle()
		}
		if button("edit", i18n.Tr("editor.dialogue.edit", "Edit"), 3, 5) {
			v.editTitle(cue)
		}
		if button("delete", i18n.Tr("editor.dialogue.delete_cue", "Delete"), 4, 5) {
			next, err := tr.Remove(cue.ID)
			v.editErr = v.writeTitles(v.rev, next, err)
		}
		r = col.row()
		if button("in", i18n.Tr("editor.dialogue.in_here", "Start here"), 0, 4) {
			v.editErr = v.trimTitle(true)
		}
		if button("out", i18n.Tr("editor.dialogue.out_here", "End here"), 1, 4) {
			v.editErr = v.trimTitle(false)
		}
		if button("move", i18n.Tr("editor.dialogue.move_here", "Move here"), 2, 4) {
			v.editErr = v.shiftTitles(s.at - cue.Start)
		}
		if button("key", i18n.Tr("editor.dialogue.open_key", "Translation"), 3, 4) {
			v.openKey(cue.Key)
		}
	}
	if v.editErr != nil {
		ui.TextIn(col.row(), widgets.Elide(ui, v.editErr.Error(), col.r.W-6), ui.Theme.Accent, core.AlignLeft)
	} else {
		text := i18n.Tr("editor.dialogue.title_hint", "Click the timeline to seek. Shift-click cues to move together.")
		if c, ok := tr.At(s.at, false); ok {
			text = v.lines.translated(c.Key, lang)
		}
		if c, ok := tr.At(s.at, true); ok {
			text = v.lines.translated(c.Key, lang) + "    " + text
		}
		ui.TextIn(col.row(), widgets.Elide(ui, text, col.r.W-6), ui.Theme.Text, core.AlignCenter)
	}
	r = col.row()
	if button("readVTT", i18n.Tr("editor.dialogue.import_vtt", "Import VTT"), 0, 4) {
		v.titleExchange(captions.WebVTT, lang, false)
	}
	if button("saveVTT", i18n.Tr("editor.dialogue.export_vtt", "Export VTT"), 1, 4) {
		v.titleExchange(captions.WebVTT, lang, true)
	}
	if button("readSRT", i18n.Tr("editor.dialogue.import_srt", "Import SRT"), 2, 4) {
		v.titleExchange(captions.SubRip, lang, false)
	}
	if button("saveSRT", i18n.Tr("editor.dialogue.export_srt", "Export SRT"), 3, 4) {
		v.titleExchange(captions.SubRip, lang, true)
	}
	r = col.r
	r.H = area.Y + area.H - r.Y - 4
	if r.H < h {
		return
	}
	ui.PushClip(r)
	defer ui.PopClip()
	stride := h + 3
	if ui.MouseOver(ui.ID("titles.list"), r) {
		s.scroll -= ui.ScrollY(stride * 2)
	}
	s.scroll = mathx.Clamp(s.scroll, 0, max(0, float32(len(cues))*stride-r.H))
	for i := int(s.scroll / stride); i < len(cues); i++ {
		cue := cues[i]
		y := r.Y + float32(i)*stride - s.scroll
		if y > r.Y+r.H {
			break
		}
		cell := mathx.Rect{X: r.X, Y: y, W: r.W, H: h}
		text := v.lines.translated(cue.Key, lang)
		speaker := cue.Speaker
		if speaker == "" && !cue.Sound {
			speaker = v.lines.names[stringValue(v.parsed.Blocks[v.index[s.line]], "speaker")]
		}
		if speaker != "" {
			text = v.lines.translated(speaker, lang) + " · " + text
		}
		hint := readingHint(text, lang, cue, take.length, max(1, area.W-40), func(s string) float32 { return ui.TextSize(s).X })
		label := stamp(cue.Start) + "  →  " + stamp(cue.End) + "    " + cue.Region + " " + cue.Style + "    " + text
		if hint != "" {
			label = "! " + hint + "    " + label
		}
		if widgets.ButtonRect(ui, ui.ID("subtitle:"+cue.ID), cell, widgets.Elide(ui, label, r.W-16)) {
			s.selectCue(cue.ID, ui.Mods().Has(input.ModShift))
			s.seek(cue.Start)
		}
		if cue.ID == s.selected || s.group[cue.ID] {
			ui.Outline(cell, ui.Theme.Accent)
		}
	}
}

func (s *subtitleEdit) selectCue(id string, extend bool) {
	if !extend {
		s.group = nil
	} else if s.selected != "" {
		if s.group == nil {
			s.group = map[string]bool{}
		}
		s.group[s.selected] = true
	}
	s.selected = id
}
