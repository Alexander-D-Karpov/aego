package editor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	editorctx "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type auditionMixer interface {
	PrepareAudition(context.Context, ids.AssetID, []byte, int64, int64) (func() error, error)
	PreviewEpoch() uint64
	PreviewPosition() (float32, bool)
	StopPreview() error
}

type auditionResult struct {
	play func() error
	err  error
}

type audition struct {
	timeline   *timeline
	focus      string
	view       *graphView
	mixer      auditionMixer
	epoch, rev uint64
	source     previewSource
	line       string
	language   int
	start, end media.Tick
	cancel     context.CancelFunc
	done       chan auditionResult
	stopping   bool
}

func (a *audition) busy() bool { return a != nil && (a.view != nil || a.timeline != nil) }
func (a *audition) editor() *editorctx.Editor {
	if a.timeline != nil {
		return a.timeline.ed
	}
	return a.view.ed
}
func (a *audition) fail(err error) {
	if a.timeline != nil {
		a.timeline.editErr = err
	} else {
		a.view.editErr = err
	}
}
func (a *audition) current() bool {
	if !a.busy() {
		return false
	}
	ed := a.editor()
	if ed.Docs == nil || ed.Docs.InPlay() || !a.source.current(ed.Loader) || a.mixer.PreviewEpoch() != a.epoch {
		return false
	}
	if t := a.timeline; t != nil {
		return t.doc.Binding.PreviewCurrent(a.rev) && t.focus == a.focus
	}
	v := a.view
	return ed.Docs.AssetDocument(v.doc.Asset) == v.doc && v.doc.Source != nil && v.doc.Source.Code.Rev() == a.rev && v.titles.line == a.line && (a.line != "" || v.booth.open) && v.titles.language == a.language
}

func (a *audition) stop() {
	if !a.busy() {
		return
	}
	a.stopping = true
	if a.cancel != nil {
		a.cancel()
	}
	if a.done != nil {
		return
	}
	if a.mixer.PreviewEpoch() == a.epoch {
		if err := a.mixer.StopPreview(); err != nil {
			a.fail(err)
			return
		}
	}
	*a = audition{}
}

// One outstanding decode per editor. A stale worker never takes the output from another preview.
func (a *audition) tick() {
	if !a.busy() {
		return
	}
	if a.stopping || !a.current() {
		a.stop()
	}
	if a.done != nil {
		select {
		case r := <-a.done:
			a.done = nil
			if a.stopping || !a.current() {
				*a = audition{}
				return
			}
			err := r.err
			if err == nil {
				err = r.play()
			}
			if err != nil {
				a.fail(err)
				a.cancel()
				*a = audition{}
				return
			}
			a.epoch = a.mixer.PreviewEpoch()
		default:
			return
		}
	}
	if !a.busy() {
		return
	}
	pos, active := a.mixer.PreviewPosition()
	if !active {
		if a.line != "" {
			a.view.titles.seek(a.end)
		}
		a.cancel()
		*a = audition{}
		return
	}
	if a.line == "" {
		return
	}
	a.view.titles.seek(min(a.end, a.start+media.Tick(math.Round(float64(pos)*float64(media.Second)))))
}

func (v *graphView) auditionRange(clip ids.AssetID, src []byte, rate media.Rate, start, end media.Tick) error {
	return v.audio.prepare(v, nil, clip, src, rate, start, end)
}

func (a *audition) prepare(v *graphView, t *timeline, clip ids.AssetID, src []byte, rate media.Rate, start, end media.Tick) error {
	var owner audition
	if v != nil {
		owner.view = v
		owner.rev = v.rev
		owner.line = v.titles.line
		owner.language = v.titles.language
	} else {
		owner.timeline = t
		owner.rev = t.rev
		owner.focus = t.focus
	}
	ed := owner.editor()
	if a == nil || ed.Engine == nil || ed.Loader == nil {
		return errors.New(i18n.Tr("editor.dialogue.no_audio", "Audio preview is unavailable."))
	}
	mixer, ok := engine.Service[auditionMixer](ed.Engine, voiceover.PreviewID)
	if !ok || mixer.PreviewEpoch() == math.MaxUint64 {
		return errors.New(i18n.Tr("editor.dialogue.no_audio", "Audio preview is unavailable."))
	}
	first, e1 := rate.Nearest(start)
	last, e2 := rate.Nearest(end)
	if e1 != nil || e2 != nil || first < 0 || last <= first || len(src) > (64<<20)+512 {
		return errors.New(i18n.Tr("editor.dialogue.bad_range", "Choose a nonempty interval inside the clip."))
	}
	a.stop()
	if a.busy() {
		return errors.New(i18n.Tr("editor.dialogue.stop_pending", "Stopping the previous preview. Try again when it finishes."))
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan auditionResult, 1)
	owner.mixer, owner.epoch = mixer, mixer.PreviewEpoch()
	owner.source = trackPreview(ed.Loader, clip, asset.ArtAudio)
	owner.start, owner.end, owner.cancel, owner.done = start, end, cancel, done
	*a = owner
	snapshot := slices.Clone(src)
	if v != nil {
		v.titles.seek(start)
	}
	go func() {
		play, err := mixer.PrepareAudition(ctx, clip, snapshot, first, last)
		done <- auditionResult{play, err}
	}()
	return nil
}

type audioTake struct {
	take   dialogue.Take
	raw    []byte
	rate   media.Rate
	length media.Tick
}

func (v *graphView) audioTrack(lang string) audioTake {
	t, ok := v.graph.ActiveTake(v.titles.line, lang)
	if !ok {
		return audioTake{}
	}
	return v.takeData(t)
}

func (v *graphView) takeData(t dialogue.Take) audioTake {
	if v.ed.Loader == nil {
		return audioTake{}
	}
	raw, ok := v.ed.Loader.Audio(t.Clip)
	if !ok {
		return audioTake{take: t}
	}
	a, err := asset.DecodeAudio(raw)
	if err != nil || a.Rate > 384000 || a.Frames <= 0 {
		return audioTake{take: t}
	}
	rate := media.Rate{Num: uint32(a.Rate), Den: 1}
	end, err := rate.At(a.Frames)
	if err != nil {
		return audioTake{take: t}
	}
	return audioTake{t, raw, rate, end}
}

func (v *graphView) drawTake(col *column, a audioTake, end media.Tick) {
	if a.take.Clip.IsZero() {
		return
	}
	ui := col.ui
	r := col.row()
	if a.length <= 0 {
		ui.TextIn(r, i18n.Tr("editor.dialogue.missing_take", "The active recording is missing or invalid."), ui.Theme.Accent, core.AlignLeft)
		return
	}
	s := &v.titles
	sample, _ := a.rate.Nearest(s.at)
	name := fmt.Sprintf("%s · %s · %d Hz · %s · #%d", a.take.Language, a.take.ID, a.rate.Num, stamp(a.length), sample)
	label := cell(r, 0, 4)
	label.W = label.W*2 + 4
	ui.TextIn(label, widgets.Elide(ui, name, label.W-4), ui.Theme.Text, core.AlignLeft)
	if widgets.ButtonRect(ui, ui.ID("titles.audio"), cell(r, 3, 4), i18n.Tr("editor.dialogue.open_audio", "Audio Editor")) {
		if v.audio != nil && v.audio.view == v {
			v.audio.stop()
		}
		_, v.editErr = v.ed.OpenAsset(a.take.Clip)
	}
	selected, ok := v.titleTrack().Find(s.selected)
	btn := i18n.Tr("editor.dialogue.hear_line", "Listen")
	if ok {
		btn = i18n.Tr("editor.dialogue.hear_cue", "Listen to cue")
	}
	playing := v.audio != nil && v.audio.view == v
	action := "titles.listen"
	if playing {
		action = "titles.stop"
		btn = i18n.Tr("editor.dialogue.stop_audio", "Stop audio")
	}
	if widgets.ButtonRect(ui, ui.ID(action), cell(r, 2, 4), btn) {
		if playing {
			v.audio.stop()
		} else {
			start, finish := media.Tick(0), a.length
			if ok {
				start, finish = selected.Start, selected.End
			}
			if finish > a.length {
				v.editErr = errors.New(i18n.Tr("editor.dialogue.cue_too_long", "The selected cue extends past the recording."))
			} else {
				v.editErr = v.auditionRange(a.take.Clip, a.raw, a.rate, start, finish)
			}
		}
	}
	wave := col.row()
	ui.Rect(wave, ui.Theme.Panel)
	w := wave.W * float32(float64(a.length)/float64(end))
	ui.Rect(mathx.Rect{X: wave.X, Y: wave.Y, W: w, H: wave.H}, ui.Theme.PanelAlt)
	mid := wave.Y + wave.H/2
	if src, ok := v.ed.Thumbs.(interface {
		Peaks(ids.AssetID, int) ([]float32, bool)
	}); ok {
		peaks, _ := src.Peaks(a.take.Clip, 256)
		for i, p := range peaks {
			x := wave.X + w*(float32(i)+.5)/float32(len(peaks))
			h := mathx.Clamp(p, 0, 1) * wave.H / 2
			ui.Line(mathx.V2(x, mid-h), mathx.V2(x, mid+h), max(1, w/float32(len(peaks))), ui.Theme.Text)
		}
	}
	x := wave.X + wave.W*float32(float64(min(s.at, end))/float64(end))
	ui.Line(mathx.V2(x, wave.Y), mathx.V2(x, wave.Y+wave.H), 2, ui.Theme.Accent)
	if ui.Pressed(ui.ID("titles.seek_audio"), wave) && w > 0 {
		if playing {
			v.audio.stop()
		}
		fraction := mathx.Clamp((ui.Mouse().X-wave.X)/w, 0, 1)
		tick := media.Tick(float64(fraction) * float64(a.length))
		if snapped, err := a.rate.Snap(tick); err == nil {
			s.seek(snapped)
		}
	}
}
