package editor

import (
	"errors"
	"math/bits"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

// audioResampledFrame maps a source frame to the nearest decoded frame without multiplication overflow.
func audioResampledFrame(frame int64, sourceRate, memoryRate int) (int64, bool) {
	if frame < 0 || frame > 1<<53 || sourceRate <= 0 || memoryRate <= 0 {
		return 0, false
	}
	den := uint64(sourceRate)
	hi, lo := bits.Mul64(uint64(frame), uint64(memoryRate))
	if hi >= den {
		return 0, false
	}
	whole, rem := bits.Div64(hi, lo, den)
	if whole > 1<<53 {
		return 0, false
	}
	if rem >= den/2+den%2 {
		if whole == 1<<53 {
			return 0, false
		}
		whole++
	}
	return int64(whole), true
}

func localizeAudioSeekError(err error) error {
	if errors.Is(err, audio.ErrPreviewSeekSourceChanged) {
		return errors.New(i18n.Tr("i18n.audio.seek_stale", "The preview source is different or cannot be verified."))
	}
	return err
}

func (p *plugin) seekAudioPreview(mod *audio.Module, v ClipView, frame int64) error {
	if mod == nil || !v.Playing || v.source == nil {
		return errors.New(i18n.Tr("i18n.audio.seek_stale", "The preview source is different or cannot be verified."))
	}
	if frame < 0 || frame >= v.Frames || v.Rate <= 0 {
		return errors.New(i18n.Tr("i18n.audio.seek_range", "The requested preview position is outside the playable range."))
	}
	a := p.audioPreviewOwner().activeEdit
	private := a != nil && a.mod == mod && a.asset == v.ID && a.live()
	if private && (a.current == nil || !a.current()) {
		return localizeAudioSeekError(audio.ErrPreviewSeekSourceChanged)
	}
	if private {
		if a.selection != nil {
			at, ok := a.selection.localFrame(frame)
			if !ok {
				return errors.New(i18n.Tr("i18n.audio.seek_range", "The requested preview position is outside the playable range."))
			}
			frame = at
		} else {
			frame -= a.trimStart
		}
	} else if v.playback != nil {
		frame -= v.trimStart
		v.source = v.playback
		if frame < 0 || v.source.Art == nil || frame >= v.source.Art.Frames {
			return errors.New(i18n.Tr("i18n.audio.seek_range", "The requested preview position is outside the playable range."))
		}
	}
	var current func() bool
	if ed := p.ed; ed != nil && ed.Docs != nil {
		docs, id, rev := ed.Docs, v.ID, ed.AssetRev
		if d := docs.AssetDocument(id); d != nil && d.Metadata != nil {
			meta := d.Metadata
			unchanged := docs.GuardScriptCloseDecision(meta)
			if unchanged == nil || meta.Conflict {
				return localizeAudioSeekError(audio.ErrPreviewSeekSourceChanged)
			}
			current = func() bool {
				return ed.Docs == docs && ed.AssetRev == rev && docs.AssetDocument(id) == d && d.Metadata == meta && unchanged()
			}
		}
	}
	if frames, rate, ok := mod.PreviewMemorySeekRange(); ok {
		mapped, valid := audioResampledFrame(frame, v.Rate, rate)
		if !valid || mapped >= frames {
			return errors.New(i18n.Tr("i18n.audio.seek_range", "The requested preview position is outside the playable range."))
		}
		if private {
			return localizeAudioSeekError(mod.RequestPreparedSeek(a.prepared, a.session, mapped, current))
		}
		return localizeAudioSeekError(mod.RequestRulerSeek(v.source, mapped, false, current))
	}
	if private {
		return localizeAudioSeekError(mod.RequestPreparedSeek(a.prepared, a.session, frame, current))
	}
	return localizeAudioSeekError(mod.RequestRulerSeek(v.source, frame, true, current))
}

// seekRuler changes only an already-playing preview, independently of document selection and loop handles.
func (p *plugin) seekRuler(ui *core.Context, mod *audio.Module, v ClipView, r mathx.Rect) {
	if !v.Playing || mod == nil || v.Frames <= 0 {
		return
	}
	id := ui.ID("wave-seek")
	if ui.Clicked(id, r) {
		start, end := audioWaveBounds(v.WaveStart, v.WaveEnd, v.Frames)
		if frame, ok := audioWaveFrame(ui.Mouse().X, r, start, end); ok {
			p.notify(p.seekAudioPreview(mod, v, min(frame, v.Frames-1)))
		}
	}
	widgets.Tooltip(ui, id, i18n.Tr("i18n.audio.seek_tooltip", "Click to seek the playing preview"))
}
