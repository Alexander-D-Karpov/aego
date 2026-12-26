package editor

import (
	"errors"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/ui/core"
)

type waveReader interface {
	TimelineAudio(ids.AssetID) (int, int, int64, bool)
	TimelinePeaks(ids.AssetID, int64, int64) ([]float32, bool)
}

func (v *timeline) stopSound() {
	if v.audio != nil && v.audio.timeline == v {
		v.audio.stop()
	}
}

func (v *timeline) soundSelected() bool {
	t, c := v.clip(v.focus)
	return c != nil && laneAsset(stringValue(t.node, "kind")) == asset.ArtAudio
}

// Listen to the source at its recorded rate, starting at the cursor and stopping within two seconds.
func (v *timeline) listen() error {
	if v.audio != nil && v.audio.timeline == v {
		v.stopSound()
		return nil
	}
	if v.ed.Docs.InPlay() || v.ed.Loader == nil {
		return errors.New(i18n.Tr("editor.dialogue.no_audio", "Audio preview is unavailable."))
	}
	_, c := v.clip(v.focus)
	if c == nil {
		return sequence.ErrOutside
	}
	raw, ok := v.ed.Loader.Audio(c.Asset)
	if !ok {
		return errors.New(i18n.Tr("editor.dialogue.missing_take", "The active recording is missing or invalid."))
	}
	info, err := asset.DecodeAudio(raw)
	if err != nil {
		return err
	}
	rate := media.Rate{Num: uint32(info.Rate), Den: 1}
	end, err := rate.At(info.Frames)
	if err != nil {
		return err
	}
	at := v.cursor
	if at < c.Window.Start || at >= c.Window.End {
		at = c.Window.Start
	}
	start, err := c.Window.Sample(at)
	if err != nil {
		return err
	}
	limit, err := c.Window.Sample(c.Window.End - 1)
	if err != nil {
		return err
	}
	if c.Window.Loop > 0 {
		end = min(end, c.Window.Loop)
	}
	if limit >= start && limit < end {
		end = limit + 1
	}
	if end <= start {
		return sequence.ErrOutside
	}
	end = start + min(end-start, 2*media.Second)
	v.playing = false
	return v.audio.prepare(nil, v, c.Asset, raw, rate, start, end)
}

func (v *timeline) wave(ui *core.Context, b mathx.Rect, c sequence.Clip) {
	peaks, ok := v.ed.Thumbs.(waveReader)
	if !ok {
		return
	}
	rate, channels, frames, ready := peaks.TimelineAudio(c.Asset)
	if !ready || rate <= 0 || channels < 1 || channels > 2 || frames <= 0 {
		return
	}
	w := c.Window
	first, e1 := w.Sample(max(v.offset, w.Start))
	last, e2 := w.Sample(min(v.offset+v.span, w.End) - 1)
	if e1 != nil || e2 != nil || last < first {
		return
	}
	hz := media.Rate{Num: uint32(rate), Den: 1}
	start, e1 := hz.Nearest(first)
	end, e2 := hz.Nearest(last)
	if e1 != nil || e2 != nil || start >= frames {
		return
	}
	end = min(frames, max(start+1, end))
	samples, ready := peaks.TimelinePeaks(c.Asset, start, end)
	if !ready || len(samples) < channels {
		return
	}
	mid := b.Y + b.H - 11
	h := float32(6)
	cols := len(samples) / channels
	width := max(1, min(cols, int(b.W)-4))
	for i := range width {
		offset := (i * cols / width) * channels
		peak := samples[offset]
		if channels == 2 {
			peak = max(peak, samples[offset+1])
		}
		amp := max(.5, min(1, peak)*h)
		x := b.X + 2 + float32(i)*(b.W-4)/float32(width)
		ui.Line(mathx.V2(x, mid-amp), mathx.V2(x, mid+amp), 1, ui.Theme.TextDim)
	}
}
