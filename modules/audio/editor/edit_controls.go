package editor

import (
	"aego/audio/edit"
	"aego/core/mathx"
	"aego/editor/core/context"
	"aego/engine/i18n"
	"aego/ui/core"
	"aego/ui/widgets"
	"fmt"
	"math"
	"path"
	"strings"
)

type editChoice struct{ key, label string }

func editButtons(ui *core.Context, items ...editChoice) string {
	row := ui.Cursor().Next(0)
	x := row.X
	for _, item := range items {
		w := min(max(0, row.W), ui.TextSize(item.label).X+2*ui.Theme.Padding+8)
		if x > row.X && x+w > row.X+row.W {
			row = ui.Cursor().Next(0)
			x = row.X
		}
		id := ui.ID(item.key)
		r := mathx.Rect{X: x, Y: row.Y, W: w, H: row.H}
		if widgets.ButtonRect(ui, id, r, widgets.Elide(ui, item.label, max(0, w-8))) {
			return item.key
		}
		widgets.Tooltip(ui, id, item.label)
		x += w + 4
	}
	return ""
}

func (p *plugin) editControls(ed *context.Editor, v ClipView) {
	switch strings.ToLower(path.Ext(v.Path)) {
	case ".wav", ".ogg":
	default:
		return
	}
	j, err := editOwner(ed, v)
	if err != nil || v.Frames <= 0 {
		return
	}
	c, ui := &p.clip, ed.UI
	ui.PushID("audio-edit")
	defer ui.PopID()
	if !c.gridLoaded || c.gridRev != j.Code.Rev() {
		if !c.gridLoaded {
			c.opGain = 0.5
		}
		c.gridRev, c.gridLoaded = j.Code.Rev(), true
		c.bpm, c.meter, c.downbeat = 120, 4, 0
		if v.montage != nil && v.montage.BPM > 0 {
			c.bpm, c.meter, c.downbeat = v.montage.BPM, int64(v.montage.Meter()), v.montage.Downbeat
		}
	}
	widgets.LabelWrapped(ui, i18n.Tr("i18n.audio.edit_wave", "Edit selection"), false)
	widgets.LabelWrapped(ui, i18n.Tr("i18n.audio.edit_hint", "Drag across the waveform or enter the start and end frames. Ctrl + wheel zooms at the pointer. Split inserts a section at the start of the selection."), true)
	integer := func(id, label string, x *int64, lo, hi int64) {
		widgets.DragInt64(ui, ui.ID(id), widgets.Field(ui, label), x, widgets.NumberOpts{Speed: 1, HasMin: true, Min: float64(lo), HasMax: true, Max: float64(hi), Int: true})
	}
	number := func(id, label string, x *float64, hi float64) {
		widgets.DragNumber(ui, ui.ID(id), widgets.Field(ui, label), x, widgets.NumberOpts{Speed: 0.01, Prec: 3, HasMin: true, Min: 0, HasMax: true, Max: hi})
	}
	if c.selectAnchor > c.selectEnd && !c.selecting {
		c.selectAnchor, c.selectEnd = c.selectEnd, c.selectAnchor
	}
	integer("start", i18n.Tr("i18n.audio.edit_from", "Start frame"), &c.selectAnchor, 0, v.Frames-1)
	integer("end", i18n.Tr("i18n.audio.edit_until", "End frame"), &c.selectEnd, 0, v.Frames)
	if mode := editButtons(ui, editChoice{"source", i18n.Tr("i18n.audio.edit_source", "Play original")}, editChoice{"audition", i18n.Tr("i18n.audio.edit_audition", "Play edits")}, editChoice{"seam", i18n.Tr("i18n.audio.edit_seam", "Loop seam")}); mode != "" {
		p.notify(p.auditionSelection(ed, v, mode))
		return
	}
	number("factor", i18n.Tr("i18n.audio.edit_gain", "Selection gain"), &c.opGain, 100)
	widgets.TextFieldRect(ui, ui.ID("marker"), widgets.Field(ui, i18n.Tr("i18n.audio.edit_mark", "Marker name")), &c.marker, true)
	action := editButtons(ui,
		editChoice{"trim", i18n.Tr("i18n.audio.edit_trim", "Trim")},
		editChoice{"split", i18n.Tr("i18n.audio.edit_split", "Split")},
		editChoice{"fade_in", i18n.Tr("i18n.audio.edit_fadein", "Fade in")},
		editChoice{"fade_out", i18n.Tr("i18n.audio.edit_fadeout", "Fade out")},
		editChoice{"gain", i18n.Tr("i18n.audio.edit_amplify", "Apply gain")},
		editChoice{"silence", i18n.Tr("i18n.audio.edit_silence", "Silence")},
		editChoice{"reverse", i18n.Tr("i18n.audio.edit_reverse", "Reverse")},
		editChoice{"normalize", i18n.Tr("i18n.audio.edit_normalize", "Normalize")},
		editChoice{"loop", i18n.Tr("i18n.audio.edit_loop", "Loop selection")},
		editChoice{"beat", i18n.Tr("i18n.audio.edit_beat", "Add beat")},
		editChoice{"export", i18n.Tr("i18n.audio.edit_export", "Save selection as WAV")},
		editChoice{"sfx", i18n.Tr("i18n.audio.edit_sfx", "Duplicate as SFX")},
		editChoice{"reset", i18n.Tr("i18n.audio.edit_reset", "Restore recording")})
	if action != "" {
		value := 0.0
		if action == "gain" {
			value = c.opGain
		}
		p.notify(p.editSelection(ed, v, action, value))
		return
	}
	number("tempo", i18n.Tr("i18n.audio.edit_bpm", "Tempo (BPM)"), &c.bpm, 999)
	integer("meter", i18n.Tr("i18n.audio.edit_meter", "Beats per bar"), &c.meter, 1, 32)
	integer("downbeat", i18n.Tr("i18n.audio.edit_first", "First beat (frame)"), &c.downbeat, 0, v.Frames-1)
	if editButtons(ui, editChoice{"grid", i18n.Tr("i18n.audio.edit_grid", "Apply grid")}) != "" {
		p.notify(p.editSelection(ed, v, "grid", c.bpm))
		return
	}
	if v.montage != nil && v.montage.BPM > 0 {
		widgets.ToggleButton(ui, ui.ID("snap"), ui.Cursor().Next(0), i18n.Tr("i18n.audio.edit_snap", "Snap to beats"), &c.snapGrid)
	}
	if v.Channels == 2 {
		r := widgets.Field(ui, i18n.Tr("i18n.audio.edit_channels", "Visible channels"))
		r.W = max(0, (r.W-4)*.5)
		for i, label := range []string{"L", "R"} {
			visible := !c.muted[i]
			if widgets.ToggleButton(ui, ui.ID(label), r, label, &visible) {
				c.muted[i] = !visible
				c.muted[1-i] = false
			}
			r.X += r.W + 4
		}
	}
	if v.montage == nil || len(v.montage.Markers) == 0 {
		return
	}
	nav := editButtons(ui, editChoice{"prev", i18n.Tr("i18n.audio.edit_previous", "Previous marker")}, editChoice{"section", i18n.Tr("i18n.audio.edit_section", "Select section")}, editChoice{"next", i18n.Tr("i18n.audio.edit_next", "Next marker")})
	if nav == "section" {
		r := v.montage.SectionAt(c.selectAnchor)
		c.selectAnchor, c.selectEnd = r.Start, r.End
	} else if nav != "" {
		c.jumpMarker(*v.montage, nav == "next")
	}
	for _, m := range v.montage.Markers {
		if m.Frame == c.selectAnchor {
			widgets.LabelWrapped(ui, fmt.Sprintf("%s   %d", m.Label, m.Frame), false)
		}
	}
}

func (c *clipEdit) jumpMarker(d audioedit.Document, forward bool) {
	pos := c.selectAnchor
	target := int64(-1)
	for _, m := range d.Markers {
		if forward && m.Frame > pos && (target < 0 || m.Frame < target) || !forward && m.Frame < pos && m.Frame > target {
			target = m.Frame
		}
	}
	if target < 0 {
		return
	}
	c.selectAnchor, c.selectEnd = target, min(target+1, d.Trim.End)
	a, b := audioWaveBounds(c.waveStart, c.waveEnd, d.Source.Frames)
	size := b - a
	c.waveStart = min(max(0, target-size/2), d.Source.Frames-size)
	c.waveEnd = c.waveStart + size
}

func (c *clipEdit) snap(v ClipView, at int64) int64 {
	if c.snapGrid && v.montage != nil {
		if _, frame, ok := v.montage.NearestBeat(at); ok {
			return frame
		}
	}
	return at
}

func drawBeatGrid(ui *core.Context, v ClipView, r mathx.Rect, start, end int64) {
	d := v.montage
	if d == nil || r.W <= 0 || end <= start {
		return
	}
	k := float64(r.W) / float64(end-start)
	if d.BPM > 0 {
		step := float64(v.Rate) * 60 / d.BPM
		n := int64(math.Floor(float64(start-d.Downbeat) / step))
		stride := int64(1)
		if step*k < 10 {
			stride = int64(d.Meter())
		}
		for step*k*float64(stride) < 10 && stride < 1<<40 {
			stride *= 2
		}
		n -= n % stride
		for i := 0; i < 512; i++ {
			beat := n + int64(i)*stride
			frame, ok := d.BeatFrame(beat)
			if !ok || frame < start {
				continue
			}
			if frame > end {
				break
			}
			x := r.X + float32(float64(frame-start)*k)
			col := ui.Theme.TextDim
			col.A = .18
			if beat%int64(d.Meter()) == 0 {
				col.A = .55
			}
			ui.Rect(mathx.Rect{X: x, Y: r.Y, W: 1, H: r.H}, col)
		}
	}
	for _, m := range d.Markers {
		if m.Frame < start || m.Frame > end {
			continue
		}
		x := r.X + float32(float64(m.Frame-start)*k)
		h := float32(9)
		if m.Section {
			h = r.H
		}
		ui.Rect(mathx.Rect{X: x, Y: r.Y, W: 2, H: h}, ui.Theme.Accent)
	}
	for _, bounds := range [][2]int64{{start, min(end, d.Trim.Start)}, {max(start, d.Trim.End), end}} {
		if bounds[1] > bounds[0] {
			col := ui.Theme.Background
			col.A = .74
			ui.Rect(mathx.Rect{X: r.X + float32(float64(bounds[0]-start)*k), Y: r.Y, W: float32(float64(bounds[1]-bounds[0]) * k), H: r.H}, col)
		}
	}
}

func zoomWaveAt(start, end, total int64, anchor float64, in bool) (int64, int64) {
	start, end = audioWaveBounds(start, end, total)
	if total <= 0 || math.IsNaN(anchor) || math.IsInf(anchor, 0) {
		return start, end
	}
	anchor = min(max(anchor, 0), 1)
	action := waveZoomOut
	if in {
		action = waveZoomIn
	}
	a, b := adjustAudioWave(start, end, total, action)
	size := b - a
	left := min(max(0, start+int64(math.Round(anchor*float64(end-start-size)))), total-size)
	return left, left + size
}
