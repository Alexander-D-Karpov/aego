package editor

import (
	"math"
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	stripW   = 84
	stripGap = 6
	meterW   = 10
	floorDB  = -60
	holdFall = 0.6
	buttonW  = 120
)

type mixerPanel struct {
	p       *plugin
	pct     [101]string
	hold    [mix.MaxBuses][2]float32
	last    float64
	offset  int
	stats   string
	voices  int
	under   uint64
	preset  int
	weight  float32
	preview audio.SnapshotHandle
	drawn   bool
}

func newMixer(p *plugin) *mixerPanel {
	m := &mixerPanel{p: p, weight: 1}
	for i := range m.pct {
		m.pct[i] = strconv.Itoa(i) + "%"
	}
	return m
}

func (m *mixerPanel) ID() string {
	return workspace.Mixer
}

func (m *mixerPanel) Title() string {
	return i18n.Tr("i18n.audio.mixer.title", "Audio Mixer")
}

func level(x float32) float32 {
	if x <= 0 {
		return 0
	}
	db := 20 * math.Log10(float64(x))
	return mathx.Clamp(float32((db-floorDB)/-floorDB), 0, 1)
}

func decibels(amplitude float32) string {
	if amplitude <= 0 {
		return "−∞"
	}
	return strconv.FormatFloat(20*math.Log10(float64(amplitude)), 'f', 1, 32)
}

func meterColor(lv float32) mathx.Color {
	switch {
	case lv > 0.95:
		return colHigh
	case lv > 0.8:
		return colMid
	}
	return colLow
}

func (m *mixerPanel) Draw(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	mod := m.p.module()
	if mod == nil || mod.Mixer() == nil {
		widgets.LabelDim(ui, i18n.Tr("i18n.audio.the_audio_output_is_not", "The audio output is not open"))
		return
	}
	mx := mod.Mixer()
	var dt float32
	if m.last > 0 {
		dt = float32(f.Now - m.last)
	}
	m.last = f.Now
	m.drawn = true
	pad := ui.Theme.Padding
	body := mathx.Rect{X: r.X + pad, W: r.W - 2*pad}
	count := max(1, int((body.W+stripGap)/(stripW+stripGap)))
	rowH := ui.Cursor().RowH + ui.Cursor().Space
	available := r.Y + r.H - ui.Cursor().Y - pad
	if mx.BusCount() > count {
		available -= rowH
	}
	if available >= rowH*3 && body.W >= 2*buttonW+4 {
		m.header(ui, mod)
		available -= rowH
	}
	if available >= rowH*3 && body.W >= 260 {
		m.snapshots(ui, mod)
	}
	body.Y = ui.Cursor().Y
	body.H = r.Y + r.H - body.Y - pad
	if mx.BusCount() > count {
		row := ui.Cursor().Next(0)
		m.offset = min(m.offset, mx.BusCount()-count)
		if widgets.ButtonRect(ui, ui.ID("prev-buses"), mathx.Rect{X: row.X, Y: row.Y, W: 40, H: row.H}, "‹") {
			m.offset = max(0, m.offset-count)
		}
		if widgets.ButtonRect(ui, ui.ID("next-buses"), mathx.Rect{X: row.X + row.W - 40, Y: row.Y, W: 40, H: row.H}, "›") {
			m.offset = min(mx.BusCount()-count, m.offset+count)
		}
		ui.TextIn(row, strconv.Itoa(m.offset+1)+" – "+strconv.Itoa(m.offset+count)+" / "+strconv.Itoa(mx.BusCount()), ui.Theme.TextDim, core.AlignCenter)
		body.H -= ui.Cursor().Y - body.Y
		body.Y = ui.Cursor().Y
	} else {
		m.offset = 0
	}
	if body.H < ui.Theme.RowHeight || body.W < 1 {
		return
	}
	ui.PushClip(body)
	for i := m.offset; i < min(mx.BusCount(), m.offset+count); i++ {
		x := body.X + float32(i-m.offset)*(stripW+stripGap)
		m.strip(ui, mod, mx, i, mathx.Rect{X: x, Y: body.Y, W: min(stripW, body.W), H: body.H}, dt)
	}
	ui.PopClip()
}

func (m *mixerPanel) header(ui *core.Context, mod *audio.Module) {
	st := mod.Stats()
	if m.stats == "" || st.Voices != m.voices || st.Underruns != m.under {
		m.voices, m.under = st.Voices, st.Underruns
		m.stats = i18n.Tr("i18n.audio.mixer_stats", "Voices {voices}   Underruns {underruns}", i18n.Int("voices", int64(st.Voices)), i18n.Int("underruns", int64(st.Underruns)))
	}
	row := ui.Cursor().Next(0)
	if space := row.W - 2*buttonW - 10; space > 0 {
		ui.Text(widgets.Elide(ui, m.stats, space), mathx.Vec2{X: row.X, Y: ui.TextY(row)}, ui.Theme.TextDim)
	}
	save := mathx.Rect{X: row.X + row.W - buttonW, Y: row.Y, W: buttonW, H: row.H}
	reset := mathx.Rect{X: save.X - buttonW - 4, Y: row.Y, W: buttonW, H: row.H}
	if widgets.ButtonRect(ui, ui.ID("reset"), reset, i18n.Tr("i18n.audio.reset_session", "Reset Session")) {
		mod.ResetSession()
	}
	if widgets.ButtonRect(ui, ui.ID("save"), save, i18n.Tr("i18n.audio.save_to_profile", "Save to Profile")) {
		if err := mod.SaveSession(); err != nil {
			m.p.notify(err)
		} else {
			m.p.info(i18n.Tr("i18n.audio.bus_volumes_saved", "Bus volumes saved to the user settings"))
		}
	}
}

func busToggle(ui *core.Context, id core.ID, r mathx.Rect, icon, fallback, tip string, on *bool) bool {
	showIcon := r.W >= 18 && r.H >= 18 && widgets.HasIcon(ui, icon)
	if showIcon {
		fallback = ""
	}
	changed := widgets.ToggleButton(ui, id, r, fallback, on)
	if showIcon {
		widgets.IconIn(ui, r, icon, ui.Theme.Text)
	}
	widgets.Tooltip(ui, id, tip)
	return changed
}

func (m *mixerPanel) strip(ui *core.Context, mod *audio.Module, mx *mix.Mixer, i int, r mathx.Rect, dt float32) {
	th := &ui.Theme
	b := audio.Bus(i)
	border := th.Border
	if i == 0 {
		border = th.AccentDim
	}
	ui.Box(r, th.Radius.Button, th.Widget, border)
	rh := th.RowHeight
	name := mathx.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: rh}
	stats := mx.Stats(i)
	color := th.Text
	if stats.Overload {
		color = th.Error
	}
	title := audio.BusTitle(i)
	if title == "" {
		title = mod.BusName(i)
	}
	ui.TextIn(name, widgets.Elide(ui, title, name.W-4), color, core.AlignCenter)
	if id := core.IDSeq(ui.ID("route"), i); ui.MouseOver(id, name) {
		widgets.Tooltip(ui, id, mod.RouteLabel(i))
	}
	if r.H < 2*rh+8 {
		return
	}
	btn := mathx.Rect{X: r.X + 4, Y: r.Y + r.H - rh - 4, W: (r.W - 12) / 2, H: rh}
	muted := mod.BusMuted(b)
	if busToggle(ui, core.IDSeq(ui.ID("mute"), i), btn, "mixer.mute", "M", i18n.Tr("i18n.audio.mute_bus", "Mute bus"), &muted) {
		mod.SetBusMuted(b, muted)
	}
	if i > 0 {
		btn.X += btn.W + 4
		solo := mod.BusSolo(b)
		if busToggle(ui, core.IDSeq(ui.ID("solo"), i), btn, "mixer.solo", "S", i18n.Tr("i18n.audio.solo_bus", "Solo bus"), &solo) {
			mod.SetBusSolo(b, solo)
		}
	}
	v := mod.BusVolume(b)
	value := m.pct[int(mathx.Clamp(v, 0, 1)*100+0.5)]
	area := mathx.Rect{X: r.X + 8, Y: name.Y + rh + 3, W: r.W - 16, H: btn.Y - name.Y - rh - 6}
	compact := area.H < rh+24
	if !compact {
		area.H -= rh
		ui.TextIn(mathx.Rect{X: r.X, Y: btn.Y - rh, W: r.W, H: rh}, value, th.TextDim, core.AlignCenter)
	}
	if area.H < 14 || area.W < 2*meterW+16 {
		return
	}
	meter := mathx.Rect{X: area.X, Y: area.Y, W: meterW, H: area.H}
	for ch := range stats.RMS {
		peak := max(level(stats.Peak[ch]), m.hold[i][ch]-dt*holdFall)
		m.hold[i][ch] = peak
		lv := level(stats.RMS[ch])
		ui.Rect(meter, th.Background)
		ui.Rect(mathx.Rect{X: meter.X, Y: meter.Y + meter.H*(1-lv), W: meter.W, H: meter.H * lv}, meterColor(lv))
		if peak > 0 {
			ui.Rect(mathx.Rect{X: meter.X, Y: meter.Y + (meter.H-2)*(1-peak), W: meter.W, H: 2}, meterColor(peak))
		}
		ui.Outline(meter, th.Border)
		meter.X += meterW + 2
	}
	id := core.IDSeq(ui.ID("levels"), i)
	if ui.MouseOver(id, mathx.Rect{X: area.X, Y: area.Y, W: meter.X - area.X, H: area.H}) {
		duck, hold := mx.DuckLevel(i)
		details := i18n.Tr("i18n.audio.mixer_details", "Voices {voices} · L/R peak {left} / {right} dB\nUser × Session × World × Automation\n{user} × {session} × {world} × {auto}\nDucking {duck} · Hold {hold} ms",
			i18n.Int("voices", int64(stats.Voices)), i18n.Str("left", decibels(stats.Peak[0])), i18n.Str("right", decibels(stats.Peak[1])),
			i18n.Float("user", float64(stats.Layers[0]), 2), i18n.Float("session", float64(stats.Layers[1]), 2), i18n.Float("world", float64(stats.Layers[2]), 2), i18n.Float("auto", float64(stats.Layers[3]), 2),
			i18n.Float("duck", float64(duck), 2), i18n.Int("hold", int64(hold)*1000/int64(mx.SampleRate())))
		mod.EachContribution(i, func(c audio.MixContribution) {
			details += "\n" + c.Name + " (" + strconv.Itoa(c.Priority) + ") · " + strconv.FormatFloat(float64(c.Weight), 'f', 2, 32) + " × " + strconv.FormatFloat(float64(c.Gain), 'f', 2, 32)
		})
		widgets.Tooltip(ui, id, details)
	}
	track := mathx.Rect{X: meter.X + 6, Y: area.Y, W: area.W - (meter.X - area.X) - 6, H: area.H}
	m.fader(ui, mod, b, i, track, v)
	if compact {
		ui.TextIn(track, value, th.Text, core.AlignCenter)
	}
}

func (m *mixerPanel) fader(ui *core.Context, mod *audio.Module, b audio.Bus, i int, r mathx.Rect, v float32) {
	th := &ui.Theme
	id := core.IDSeq(ui.ID("fader"), i)
	ui.RoundRect(mathx.Rect{X: r.X + r.W/2 - 2, Y: r.Y, W: 4, H: r.H}, 2, th.Background)
	if d, ok := ui.Drag(id, r); ok && d.Y != 0 && r.H > 0 {
		v = mathx.Clamp(v-d.Y/r.H, 0, 1)
		mod.SetBusVolume(b, v)
	}
	if ui.DoubleClicked(id) {
		v = 1
		mod.SetBusVolume(b, v)
	}
	ky := r.Y + 5 + (r.H-10)*(1-v)
	ui.Box(mathx.Rect{X: r.X, Y: ky - 5, W: r.W, H: 10}, th.Radius.Button, ui.WidgetColor(id), th.Border)
}

func (m *mixerPanel) tick() {
	if !m.drawn && m.preview.Active() {
		m.preview.Release()
	}
	m.drawn = false
}

func (m *mixerPanel) snapshots(ui *core.Context, mod *audio.Module) {
	row := ui.Cursor().Next(0)
	if row.W < 260 {
		return
	}
	names := []widgets.IconOption{
		{Icon: "mixer.voice", Label: i18n.Tr("i18n.audio.snapshot_conversation", "Conversation")},
		{Icon: "mixer.room", Label: i18n.Tr("i18n.audio.snapshot_room", "Indoors")},
		{Icon: "play.pause", Label: i18n.Tr("i18n.audio.snapshot_pause", "Pause")},
	}
	if row.W >= 480 && widgets.HasIcon(ui, "mixer.snapshot") {
		widgets.IconIn(ui, mathx.Rect{X: row.X, Y: row.Y, W: row.H, H: row.H}, "mixer.snapshot", ui.Theme.TextDim)
		row.X += row.H + 4
		row.W -= row.H + 4
	}
	preset := []string{"conversation", "room", "pause"}
	menu := row
	menu.W = min(174, row.W*.32)
	enabled := m.preview.Active()
	if widgets.IconCombo(ui, ui.ID("preset"), menu, &m.preset, names) && enabled {
		m.preview.Release()
	}
	btn := row
	btn.W = min(158, row.W*.32)
	btn.X = row.X + row.W - btn.W
	knob := row
	knob.X = menu.X + menu.W + 5
	knob.W = btn.X - knob.X - 5
	v := float64(m.weight)
	if widgets.DragNumber(ui, ui.ID("weight"), knob, &v, widgets.NumberOpts{Min: 0, Max: 1, HasMin: true, HasMax: true, Speed: .01, Prec: 2}).Changed {
		m.weight = float32(v)
		m.preview.SetWeight(m.weight)
	}
	if widgets.ToggleButton(ui, ui.ID("mixPreview"), btn, i18n.Tr("i18n.audio.snapshot_preview", "Audition mix"), &enabled) && !enabled {
		m.preview.Release()
	}
	if enabled && !m.preview.Active() && m.preset >= 0 && m.preset < len(preset) {
		p, _ := audio.SnapshotPreset(preset[m.preset])
		h, err := mod.PreviewMix(p, m.weight)
		if err != nil {
			m.p.notify(err)
			return
		}
		m.preview = h
	}
}
