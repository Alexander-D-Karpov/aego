package editor

import (
	"math"
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/ui/core"
)

// The same absolute beat indices drive the labels and grid at every zoom.
func eachVisibleBeat(d audioedit.Document, start, end int64, r mathx.Rect, draw func(int64, float32)) {
	if !(d.BPM > 0 && d.BPM <= 999) || d.Source.SampleRate <= 0 || !(r.W > 0) || end <= start {
		return
	}
	k := float64(r.W) / float64(end-start)
	step := float64(d.Source.SampleRate) * 60 / d.BPM
	n := int64(math.Floor(float64(start-d.Downbeat) / step))
	stride := int64(1)
	if step*k < 10 {
		stride = int64(d.Meter())
	}
	for step*k*float64(stride) < 10 && stride < 1<<40 {
		stride *= 2
	}
	n -= n % stride
	for i := int64(0); i < 512; i++ {
		beat := n + i*stride
		frame, ok := d.BeatFrame(beat)
		if !ok || frame < start {
			continue
		}
		if frame >= end {
			break
		}
		draw(beat, r.X+float32(float64(frame-start)*k))
	}
}

func beatLabel(n, meter int64) string {
	bar, part := n/meter, n%meter
	if part < 0 {
		bar--
		part += meter
	}
	return strconv.FormatInt(bar+1, 10) + "." + strconv.FormatInt(part+1, 10)
}

func drawMusicRuler(ui *core.Context, v ClipView) {
	d := v.montage
	if d == nil || d.BPM <= 0 {
		return
	}
	r := ui.Cursor().Next(0)
	start, end := audioWaveBounds(v.WaveStart, v.WaveEnd, v.Frames)
	meter := int64(d.Meter())
	last := r.X
	step := float64(r.W) * float64(d.Source.SampleRate) * 60 / (d.BPM * float64(end-start))
	eachVisibleBeat(*d, start, end, r, func(n int64, x float32) {
		col := ui.Theme.TextDim
		h := float32(4)
		if n%meter == 0 {
			col = ui.Theme.Text
			h = 8
		}
		ui.Rect(mathx.Rect{X: x, Y: r.Y + r.H - h, W: 1, H: h}, col)
		if x < last || n%meter != 0 && step < 60 {
			return
		}
		label := beatLabel(n, meter)
		w := ui.TextSize(label).X
		if x+4+w > r.X+r.W {
			return
		}
		ui.Text(label, mathx.Vec2{X: x + 4, Y: ui.TextY(r)}, col)
		last = x + w + 10
	})
}
