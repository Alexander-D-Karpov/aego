package editor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/audiosidecar"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/edit"
)

func (c *clipEdit) original(pl *pipeline.Pipeline, id ids.AssetID) (*audio.Clip, error) {
	rev := pl.Revision()
	if c.recordingPipe != pl || rev != c.recordingRev || c.id != id {
		art, err := pl.AudioRecording(id)
		c.recording, c.recordingErr, c.recordingPipe, c.recordingRev = nil, err, pl, rev
		if art != nil {
			c.recording = &audio.Clip{ID: id, Art: art, Seconds: float32(art.Frames) / float32(art.Rate)}
		}
	}
	return c.recording, c.recordingErr
}

func editOwner(ed *context.Editor, v ClipView) (*document.ScriptDocument, error) {
	if ed == nil || ed.Docs == nil || ed.Pipeline == nil || v.source == nil || v.source.Art == nil || v.source.ID != v.ID {
		return nil, errors.New("audio clip is unavailable")
	}
	d := ed.Docs.AssetDocument(v.ID)
	if d == nil || d.Path != v.Path || d.Metadata == nil || d.Metadata.Code == nil || d.Metadata.ReadOnly || d.Metadata.Conflict || d.Metadata.Code.VolatileDirty() {
		return nil, errors.New("resolve the audio metadata conflict before editing")
	}
	return d.Metadata, nil
}

func editSnapshot(ed *context.Editor, v ClipView) (audioedit.Document, error) {
	j, err := editOwner(ed, v)
	if err != nil {
		return audioedit.Document{}, err
	}
	a := v.source.Art
	if len(a.Data) == 0 || len(a.Data) > audio.MaxPrivatePreviewPayloadBytes {
		return audioedit.Document{}, errors.New("recording exceeds the source budget")
	}
	source := audioedit.Source{AssetID: v.ID.String(), Path: v.Path, Codec: strings.TrimPrefix(strings.ToLower(path.Ext(v.Path)), "."), SHA256: fmt.Sprintf("%x", sha256.Sum256(a.Data)), SampleRate: a.Rate, Channels: a.Channels, Frames: a.Frames}
	doc, present, err := audiosidecar.Decode(j.Code.Bytes(), v.Path)
	if err != nil {
		return audioedit.Document{}, err
	}
	if !present {
		return audioedit.New(source)
	}
	if doc.Source != source {
		return audioedit.Document{}, errors.New("stale audio source")
	}
	return doc, nil
}

func commitAudio(j *document.ScriptDocument, source string, doc audioedit.Document, change func(*audioedit.Document) error) error {
	if j == nil || j.ReadOnly || j.Conflict || j.Code.VolatileDirty() {
		return errors.New("audio document changed")
	}
	before := j.Code.Bytes()
	rev := j.Code.Rev()
	candidate, changed, err := audioedit.PrepareMutation(doc, doc.Revision, change)
	if err != nil || !changed {
		return err
	}
	raw, err := audiosidecar.Encode(before, source, candidate)
	if err != nil {
		return err
	}
	if j.Code.Rev() != rev || j.ReadOnly || j.Conflict {
		return errors.New("audio document changed")
	}
	j.Code.ReplaceSnapshot(raw, false)
	return nil
}

func (p *plugin) editSelection(ed *context.Editor, v ClipView, action string, value float64) error {
	j, err := editOwner(ed, v)
	if err != nil {
		return err
	}
	doc, err := editSnapshot(ed, v)
	if err != nil {
		return err
	}
	a, b, ok := p.clip.waveSelection(v.Frames)
	r := audioedit.Range{Start: a, End: b}
	if action == "reset" {
		m, err := pipeline.ParseMeta(j.Code.Bytes(), j.Path)
		if err != nil {
			return err
		}
		if !m.AudioEdit {
			return nil
		}
		m.AudioEdit = false
		delete(m.Settings, "audioEdit")
		j.Code.ReplaceSnapshot(asset.MarshalSourceMeta(m), false)
		return nil
	}
	if action == "grid" {
		return commitAudio(j, v.Path, doc, func(d *audioedit.Document) error {
			d.BPM = value
			d.Downbeat = p.clip.downbeat
			d.BeatsPerBar = int(p.clip.meter)
			return nil
		})
	}
	if !ok || r.Start < doc.Trim.Start || r.End > doc.Trim.End {
		return errors.New("select frames inside the current trim")
	}
	switch action {
	case "normalize", "export", "sfx":
		return p.analyzeOrRender(ed, v, 0, action, &doc)
	}
	return commitAudio(j, v.Path, doc, func(d *audioedit.Document) error {
		switch action {
		case "trim":
			if v.Settings.Int("loopStart", -1) >= 0 || v.Settings.Int("loopEnd", -1) >= 0 || v.LoopEnd > v.LoopStart {
				ls, le := loopOf(v)
				if ls < r.Start || le > r.End {
					return errors.New("trim would cut the playback loop")
				}
			}
			return audioedit.TrimChecked(d, r)
		case "split":
			return audioedit.Split(d, r.Start, p.clip.marker)
		case "beat":
			audioedit.AddMarker(d, audioedit.Marker{ID: fmt.Sprintf("beat-%d", r.Start), Label: p.clip.marker, Frame: r.Start, Beat: true})
		case "loop":
			audioedit.SetLoop(d, &r)
		default:
			audioedit.AddOperation(d, audioedit.Operation{Kind: audioedit.OperationKind(action), Region: r, Value: value})
		}
		return nil
	})
}

func (p *plugin) completeEdit(result sourceAnalysisResult) error {
	r := result.request
	if r == nil || r.current == nil || !r.current() || r.edit == nil || p.ed == nil || p.ed.Docs != r.docs {
		return errors.New("stale audio operation")
	}
	d := r.docs.AssetDocument(r.id)
	if d == nil || d.Metadata == nil || d.Metadata.Conflict || d.Metadata.ReadOnly {
		return errors.New("audio document unavailable")
	}
	if r.action == "normalize" {
		return commitAudio(d.Metadata, r.path, *r.edit, func(doc *audioedit.Document) error {
			audioedit.AddOperation(doc, audioedit.Operation{Kind: audioedit.Normalize, Region: r.region, Value: result.multiplier})
			return nil
		})
	}
	if len(result.wav) == 0 || p.ed.CreateAssetSources == nil {
		return errors.New("cannot create the WAV asset")
	}
	stem := strings.TrimSuffix(r.path, path.Ext(r.path))
	if r.action == "sfx" {
		stem += "-sfx"
	} else {
		stem += "-selection"
	}
	for n := 1; n <= 1000; n++ {
		name := stem + ".wav"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.wav", stem, n)
		}
		if _, exists := r.pipe.Lookup(name); exists {
			continue
		}
		m, err := r.pipe.NewSourceMeta(name)
		if err != nil {
			return err
		}
		if r.action == "sfx" {
			m.Settings["bus"] = aetext.Ident("sfx")
			m.Settings["stream"] = aetext.Bool(false)
		}
		_, err = p.ed.CreateAssetSources([]pipeline.SourceEdit{{Path: name, After: result.wav}, {Path: name + asset.MetaSuffix, After: pipeline.WriteMeta(m)}})
		if err == nil {
			p.info(name)
		}
		return err
	}
	return errors.New("no available WAV name")
}
