package editor

import (
	"fmt"
	"math"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/ui/widgets"
)

func movieTime(ns int64) string {
	ms := (ns + 500000) / 1_000_000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func movieRate(c *matroska.Clip) string {
	// PTS values may be rounded to a millisecond in external files.
	if c.Frames() > 1 {
		for i := 1; i < c.Frames(); i++ {
			expect := int64(math.Round(float64(c.Duration()) * float64(i) / float64(c.Frames())))
			if delta := c.PTS(i) - expect; delta < -1_000_000 || delta > 1_000_000 {
				return "VFR"
			}
		}
	}
	return fmt.Sprintf("%.3f fps", float64(c.Frames())*matroska.Second/float64(c.Duration()))
}

func (v *videoView) info(c *matroska.Clip) string {
	f := c.Format()
	a, b := f.Width, f.Height
	for b != 0 {
		a, b = b, a%b
	}
	audio := ""
	if f.Channels > 0 {
		audio = fmt.Sprintf("   ·   PCM16 %d Hz × %d", f.Rate, f.Channels)
	}
	return fmt.Sprintf("MJPEG   ·   %d × %d   ·   %d:%d   ·   %s   ·   %.2f MiB%s", f.Width, f.Height, f.Width/a, f.Height/a, movieRate(c), float64(v.bytes)/(1<<20), audio)
}

func (v *videoView) draw(f *services.Frame, area mathx.Rect) {
	ui := f.UI
	if v.ed.Docs == nil || v.ed.Docs.InPlay() {
		v.close()
		return
	}
	v.refresh()
	h := ui.Theme.RowHeight
	if area.W < 280 || area.H < 7*(h+4) {
		v.pause()
		widgets.LabelWrapped(ui, i18n.Tr("editor.video.enlarge", "Enlarge the tab to view the video."), true)
		return
	}
	ui.PushClip(area)
	defer ui.PopClip()
	ui.Rect(area, ui.Theme.Background)
	col := column{ui, mathx.Rect{X: area.X + 8, Y: area.Y + 6, W: area.W - 16, H: h}}
	if v.issue != nil {
		col.title(v.issue.Error())
		if col.button("video.retry", i18n.Tr("editor.video.retry", "Retry")) {
			v.close()
		}
		return
	}
	c := v.player.Clip()
	if c == nil {
		col.title(i18n.Tr("editor.video.loading", "Opening video…"))
	} else {
		if v.summary == "" {
			v.summary = v.info(c)
		}
		drawHeading(ui, col.row(), "cue.video", v.summary, ui.Theme.Text)
	}
	v.advance(ui.Time)
	screen := col.r
	screen.H = area.Y + area.H - screen.Y - 5*(h+4) - 8
	stripH := float32(0)
	if screen.H >= 240 && screen.W >= 440 {
		stripH = min(58, screen.H*.16) + 4
		screen.H -= stripH
	}
	ui.Rect(screen, mathx.ColorRGB8(12, 13, 16))
	if img := v.player.Picture().Pixels; img != nil && v.ed.Renderer != nil && v.tex.Upload(v.ed.Renderer.Device(), img) {
		w, ht := float32(img.Rect.Dx()), float32(img.Rect.Dy())
		scale := min(screen.W/w, screen.H/ht)
		r := mathx.Rect{X: screen.X + (screen.W-w*scale)/2, Y: screen.Y + (screen.H-ht*scale)/2, W: w * scale, H: ht * scale}
		ui.List().Texture(v.tex.Region, r, mathx.White)
	}
	if c == nil {
		return
	}
	col.r.Y += screen.H + 4
	at := v.player.Status().Position
	i := c.FrameAt(at)
	if stripH > 0 {
		stripRect := col.r
		stripRect.H = stripH - 4
		v.drawStrip(ui, stripRect, c)
		col.r.Y += stripH
	}
	v.drawPosition(&col, screen, c, at, i)
	v.scrub(&col, c, at)
	r := col.row()
	button := func(i, n int, id, icon, label string) bool {
		return captionButton(ui, ui.ID("video."+id), cell(r, i, n), icon, label)
	}
	if button(0, 5, "prev", "play.step_back", i18n.Tr("editor.sequence.prev_frame", "Previous frame")) {
		v.step(i - 1)
	}
	if v.playing {
		if button(1, 5, "pause", "play.pause", i18n.Tr("editor.video.pause", "Pause")) {
			v.pause()
		}
	} else if button(1, 5, "play", "play.start", i18n.Tr("editor.video.play", "Play")) {
		v.play(ui.Time)
	}
	if button(2, 5, "next", "play.step", i18n.Tr("editor.sequence.next_frame", "Next frame")) {
		v.step(i + 1)
	}
	if button(3, 5, "loop", "wave.loop", i18n.Tr("editor.video.loop", "Loop")) {
		v.editErr = v.settings(v.in, v.out, v.poster, !v.loop)
	}
	if v.loop {
		ui.Outline(cell(r, 3, 5), ui.Theme.Accent)
	}
	if c.Format().Channels > 0 {
		label := i18n.Tr("editor.video.mute", "Mute")
		icon := "audio.source"
		if v.muted {
			label = i18n.Tr("editor.video.unmute", "Enable sound")
			icon = "wave.silence"
		}
		if button(4, 5, "audio", icon, label) {
			playing := v.playing
			v.pause()
			v.muted = !v.muted
			if playing {
				v.play(ui.Time)
			}
		}
	}
	r = col.row()
	if button(0, 4, "in", "movie.in", i18n.Tr("editor.video.in", "Set In")) {
		v.editErr = v.settings(c.PTS(i), v.out, v.poster, v.loop)
	}
	if button(1, 4, "out", "movie.out", i18n.Tr("editor.video.out", "Set Out")) {
		end := c.PTS(i + 1)
		if end < 0 {
			end = c.Duration()
		}
		v.editErr = v.settings(v.in, end, v.poster, v.loop)
	}
	if button(2, 4, "poster", "movie.poster", i18n.Tr("editor.video.poster", "Set poster")) {
		v.editErr = v.settings(v.in, v.out, i, v.loop)
	}
	if button(3, 4, "insert", "movie.insert", i18n.Tr("editor.video.insert", "Insert at playhead")) {
		v.insertDialog()
	}
	if v.editErr != nil {
		col.title(v.editErr.Error())
	} else {
		col.title(fmt.Sprintf("%s #%d    ·    %s", i18n.Tr("editor.video.cover", "Poster"), v.poster+1, i18n.Tr("editor.video.profile", "Top left · full-range JPEG YCbCr · PTS in ns · desktop and web")))
	}
}

func (v *videoView) scrub(col *column, c *matroska.Clip, at int64) {
	ui, r := col.ui, col.row()
	x := func(t int64) float32 { return r.X + r.W*float32(float64(t)/float64(c.Duration())) }
	bar := r
	bar.Y += r.H * .3
	bar.H = r.H * .4
	ui.Rect(bar, ui.Theme.Border)
	bar.X = x(v.in)
	bar.W = x(v.out) - bar.X
	ui.Rect(bar, ui.Theme.Accent)
	cursor := x(at)
	ui.Line(mathx.V2(cursor, r.Y), mathx.V2(cursor, r.Y+r.H), 2, ui.Theme.Text)
	if _, drag := ui.Drag(ui.ID("video.scrub"), r); drag {
		fraction := float64((ui.Mouse().X - r.X) / r.W)
		target := min(c.Duration()-1, max(0, int64(fraction*float64(c.Duration()))))
		v.step(c.FrameAt(target))
	}
}
