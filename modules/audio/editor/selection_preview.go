package editor

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/modules/audio/core/edit/codecsource"
)

type activeEditPreview struct {
	docs      *document.Manager
	doc       document.ID
	asset     ids.AssetID
	mod       *audio.Module
	session   uint64
	selection *selectionAudition
	prepared  *audio.PreparedPreview
	current   func() bool
	trimStart int64
}

func (a *activeEditPreview) live() bool {
	return a.mod.PreviewClip() == a.asset && a.mod.PreviewSession() == a.session
}

type selectionAudition struct {
	doc           audioedit.Document
	first, second audioedit.Range
	valid         func() bool
}

func (a selectionAudition) localFrame(frame int64) (int64, bool) {
	if frame >= a.first.Start && frame < a.first.End {
		return frame - a.first.Start, true
	}
	if frame >= a.second.Start && frame < a.second.End {
		return a.first.Length() + frame - a.second.Start, true
	}
	return 0, false
}

func (a selectionAudition) position(seconds float32) float32 {
	rate := float32(a.doc.Source.SampleRate)
	frame := int64(seconds * rate)
	if a.second.Length() > 0 && frame >= a.first.Length() {
		frame = a.second.Start + frame - a.first.Length()
	} else {
		frame += a.first.Start
	}
	return float32(frame) / rate
}

func (p *plugin) auditionSelection(ed *context.Editor, v ClipView, mode string) error {
	doc, err := editSnapshot(ed, v)
	if err != nil {
		return err
	}
	start, end, selected := p.clip.waveSelection(v.Frames)
	sel := &selectionAudition{doc: doc, first: audioedit.Range{Start: start, End: end}}
	sel.valid = func() bool {
		a, b, ok := p.clip.waveSelection(v.Frames)
		return a == start && b == end && ok == selected
	}
	if mode == "seam" {
		a, b := loopOf(v)
		if doc.Loop != nil {
			a, b = doc.Loop.Start, doc.Loop.End
		}
		count := min(int64(v.Rate)/2, (b-a)/2)
		if count < 1 {
			return errors.New("loop is too short to audition")
		}
		sel.first = audioedit.Range{Start: b - count, End: b}
		sel.second = audioedit.Range{Start: a, End: a + count}
	} else {
		if !selected {
			return errors.New("select audio to audition")
		}
		if mode == "source" {
			sel.doc, err = audioedit.New(doc.Source)
			if err != nil {
				return err
			}
		}
	}
	return p.audioPreviewOwner().queueAudition(ed, audio.ModuleOf(ed.Engine), ed.Docs.AssetDocument(v.ID), false, sel)
}

func (r *workingAudioRequest) renderAudition() (*pipeline.Result, error) {
	a := r.audition
	doc := a.doc
	s := doc.Source
	if s.AssetID != r.id.String() || s.Path != r.path || fmt.Sprintf("%x", sha256.Sum256(r.source)) != s.SHA256 {
		return nil, errors.New("selection belongs to another recording")
	}
	d, err := codec.Open(bytes.NewReader(r.source), r.path)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	if info := d.Info(); info.Channels != s.Channels || info.SampleRate != s.SampleRate || info.Frames != s.Frames {
		return nil, errors.New("selection audio layout changed")
	}
	reader, err := codecsource.New(d)
	if err != nil {
		return nil, err
	}
	frames := a.first.Length() + a.second.Length()
	if frames <= 0 || frames > (32<<20)/int64(s.Channels*4) || frames > 64_000_000/int64(max(1, len(doc.Operations))) {
		return nil, errors.New("selection exceeds the audition budget")
	}
	pcm := make([]float32, 0, int(frames)*s.Channels)
	for _, window := range []audioedit.Range{a.first, a.second} {
		for at := window.Start; at < window.End; {
			end := min(at+8192, window.End)
			data, err := audioedit.RenderWindow(r.ctx, reader, doc, audioedit.Range{Start: at, End: end}, 8192)
			if err != nil {
				return nil, err
			}
			pcm = append(pcm, data...)
			at = end
		}
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	raw := wav.Encode(pcm, s.SampleRate, s.Channels, wav.EncodeOptions{Float: true})
	art := asset.EncodeAudio(&asset.AudioArtifact{Format: asset.AudioWAV, Rate: s.SampleRate, Channels: s.Channels, Frames: frames, Data: raw, Gain: 1, Bus: "ui"})
	return &pipeline.Result{Kind: asset.ArtAudio, Artifacts: []pipeline.Produced{{Kind: asset.ArtAudio, Data: art}}}, nil
}
