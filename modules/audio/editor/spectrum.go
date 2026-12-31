package editor

import (
	"fmt"
	"math"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *plugin) spectrumUI(ed *context.Editor, v ClipView) {
	if v.source == nil || !v.WaveNav {
		return
	}
	ui := ed.UI
	owner := p.audioPreviewOwner()
	q := &owner.analysis
	ui.PushID("spectrogram")
	defer ui.PopID()
	current := q.waiting
	if current == nil && q.running != nil && q.running.sequence == q.sequence {
		current = q.running
	}
	if current != nil && current.view == p && current.fft != 0 {
		if sourceAnalysisButton(ui, i18n.Tr("i18n.audio.cancel_spectrum", "Cancel spectrogram")) {
			owner.cancelSourceAnalysis()
		}
		return
	}
	row := ui.Cursor().Next(0)
	if row.W < 160 {
		return
	}
	title := i18n.Tr("i18n.audio.spectrum", "Spectrogram")
	caption := i18n.Tr("i18n.audio.spectrum_hint", "Analyze the visible source interval. A larger FFT separates nearby frequencies but blurs short sounds.")
	w := min(float32(64), (row.W-65)/3)
	label := row
	label.W -= 3 * w
	if label.W >= 90 && widgets.HasIcon(ui, "wave.spectrum") {
		widgets.IconIn(ui, mathx.Rect{X: label.X, Y: label.Y, W: 18, H: label.H}, "wave.spectrum", ui.Theme.TextDim)
		label.X += 22
		label.W -= 22
	}
	ui.TextIn(label, widgets.Elide(ui, title, label.W-5), ui.Theme.Text, core.AlignLeft)
	for i, size := range []int{256, 1024, 4096} {
		id := core.IDSeq(ui.ID("fft"), i)
		rect := row
		rect.X = label.X + label.W + float32(i)*w
		rect.W = w - 3
		if widgets.ButtonRect(ui, id, rect, fmt.Sprint(size)) {
			if q.ready == nil || q.ready.request.view != p || q.ready.request.fft != size {
				if err := p.startAnalysis(ed, v, size); err != nil {
					p.notify(err)
				}
			}
		}
		widgets.Tooltip(ui, id, caption)
	}
	if q.ready == nil || q.ready.request.view != p || q.ready.spectrum == nil {
		return
	}
	drawSpectrum(ui, q.ready.spectrum)
}

func spectrumColor(db float32) mathx.Color {
	t := mathx.Clamp((db+96)/96, 0, 1)
	cold := mathx.ColorRGB8(14, 21, 38)
	mid := mathx.ColorRGB8(31, 144, 174)
	if t < .64 {
		return cold.Lerp(mid, t/.64)
	}
	return mid.Lerp(mathx.ColorRGB8(255, 192, 95), (t-.64)/.36)
}

func drawSpectrum(ui *core.Context, s *audioedit.Spectrogram) {
	const rows = 64
	widgets.LabelWrapped(ui, fmt.Sprintf("FFT %d   ·   %.3f – %.3f s   ·   %.2f Hz/bin", s.Size, float64(s.Region.Start)/float64(s.Rate), float64(s.Region.End)/float64(s.Rate), float64(s.Rate)/float64(s.Size)), true)
	for ch := range s.Channels {
		r := ui.Cursor().Next(144)
		r.X += 60
		r.W -= 60
		if r.W < 16 {
			return
		}
		for tick := 0; tick <= 2; tick++ {
			rect := mathx.Rect{X: r.X - 60, Y: r.Y + (r.H-ui.LineHeight())*float32(tick)/2, W: 56, H: ui.LineHeight()}
			ui.TextIn(rect, fmt.Sprintf("%.1fk", float64(2-tick)*float64(s.Rate)/4000), ui.Theme.TextDim, core.AlignRight)
		}
		channel := "M"
		if s.Channels == 2 {
			channel = []string{"L", "R"}[ch]
		}
		ui.TextIn(mathx.Rect{X: r.X - 53, Y: r.Y + 28, W: 48, H: ui.LineHeight()}, channel, ui.Theme.Text, core.AlignRight)
		id := core.IDSeq(ui.ID("spectrum-values"), ch)
		hover := ui.MouseOver(id, r)
		selected := ""
		for col := range s.Columns {
			a := s.Column(ch, col)
			x := r.X + r.W*float32(col)/float32(s.Columns)
			right := r.X + r.W*float32(col+1)/float32(s.Columns)
			for row := 0; row < rows; row++ {
				lo, hi := len(a)*row/rows, len(a)*(row+1)/rows
				peak := lo
				for k := lo + 1; k < hi; k++ {
					if a[k] > a[peak] {
						peak = k
					}
				}
				y := r.Y + r.H*(1-float32(row+1)/rows)
				box := mathx.Rect{X: x, Y: y, W: right - x, H: r.H / rows}
				ui.Rect(box, spectrumColor(a[peak]))
				if hover && ui.Mouse().X >= x && ui.Mouse().X < right && ui.Mouse().Y >= y && ui.Mouse().Y < y+box.H {
					selected = fmt.Sprintf("%s   %.3f s   %.1f Hz   %.1f dBFS", channel, float64(s.Center(col))/float64(s.Rate), float64(peak*s.Rate)/float64(s.Size), a[peak])
				}
			}
		}
		if selected != "" {
			widgets.Tooltip(ui, id, selected)
		}
	}
	r := ui.Cursor().Next(0)
	w := max(0, r.W-130)
	for i := range 48 {
		x := r.X + 60 + float32(i)*w/48
		ui.Rect(mathx.Rect{X: x, Y: r.Y + r.H/2 - 3, W: float32(math.Ceil(float64(w / 48))), H: 6}, spectrumColor(-96+2*float32(i)))
	}
	ui.TextIn(r, "−96", ui.Theme.TextDim, core.AlignLeft)
	ui.TextIn(r, "0 dBFS", ui.Theme.TextDim, core.AlignRight)
}
