package pipeline

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/audiosidecar"
	"go.akarpov.ru/aego/core/ids"
)

// AudioRecording resolves the original behind a rendered clip and checks the exact bytes against the saved edit.
func (p *Pipeline) AudioRecording(id ids.AssetID) (*asset.AudioArtifact, error) {
	m, ok := p.MetaOf(id)
	if !ok || !m.AudioEdit {
		return nil, nil
	}
	source, ok := p.PathOf(id)
	if !ok {
		return nil, errors.New("audio recording is no longer indexed")
	}
	doc, present, err := audiosidecar.Decode(WriteMeta(&m), source)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, errors.New("missing recording metadata")
	}
	s := doc.Source
	raw, err := p.SourceBytes(source)
	if err != nil {
		return nil, err
	}
	if s.AssetID != id.String() || s.Path != source || s.SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		return nil, errors.New("recording changed since the last edit")
	}
	format := asset.AudioWAV
	if strings.EqualFold(s.Codec, "ogg") {
		format = asset.AudioOgg
	}
	return &asset.AudioArtifact{Format: format, Rate: s.SampleRate, Channels: s.Channels, Frames: s.Frames, Data: raw, LoopStart: int64(max(m.Settings.Int("loopStart", -1), 0)), LoopEnd: int64(max(m.Settings.Int("loopEnd", -1), 0))}, nil
}

// SaveAudioMetadata commits the sidecar and imports it under the source guard. A nil batch delegates ordinary settings to the caller.
func (p *Pipeline) SaveAudioMetadata(name string, before [32]byte, data []byte, current func() bool) (*Batch, error) {
	source, ok := strings.CutSuffix(name, MetaSuffix)
	if !ok {
		return nil, nil
	}
	switch strings.ToLower(path.Ext(source)) {
	case ".wav", ".ogg":
	default:
		return nil, nil
	}
	if current == nil || !current() {
		return nil, errors.New("audio metadata owner changed")
	}
	disk, err := p.SourceBytes(name)
	if err != nil {
		return nil, err
	}
	if before != sha256.Sum256(disk) {
		return nil, errors.New("audio metadata changed on disk")
	}
	next, err := ParseMeta(data, name)
	if err != nil {
		return nil, err
	}
	prev, err := ParseMeta(disk, name)
	if err != nil {
		return nil, err
	}
	if prev.ID != next.ID || prev.Importer != next.Importer {
		return nil, errors.New("audio metadata identity changed")
	}
	if !prev.AudioEdit && !next.AudioEdit {
		return nil, nil
	}
	fingerprint, err := p.FingerprintSource(context.Background(), source, MaxSourceFingerprintBytes)
	if err != nil {
		return nil, err
	}
	// When reverting to the original, keep the previous edit's binding until the transaction has finished.
	reference := data
	if !next.AudioEdit {
		reference = disk
	}
	edit, present, err := audiosidecar.Decode(reference, source)
	if err != nil {
		return nil, err
	}
	if !present || !fingerprint.Exists || edit.Source.SHA256 != fmt.Sprintf("%x", fingerprint.SHA256) {
		return nil, errors.New("recording changed since this edit was prepared")
	}
	if prev.AudioEdit && next.AudioEdit {
		old, _, err := audiosidecar.Decode(disk, source)
		if err != nil {
			return nil, err
		}
		if old.Source != edit.Source {
			return nil, errors.New("cannot change an audio edit's source")
		}
	}
	edits := []SourceEdit{{Path: source, ReadOnlyGuard: true, Fingerprint: &fingerprint}, {Path: name, Before: disk, After: data}}
	p.mu.Lock()
	defer p.mu.Unlock()
	check := func() error {
		id, ok := p.lookup(source)
		if !ok || id != next.ID || !current() {
			return errors.New("audio document changed during import")
		}
		return nil
	}
	if err = check(); err != nil {
		return nil, err
	}
	return p.applySourcesLocked(edits, false, check)
}
