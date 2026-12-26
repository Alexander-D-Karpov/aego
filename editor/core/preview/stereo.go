package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"path/filepath"
	"strconv"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/modules/audio/core/edit/codecsource"
)

const (
	waveArtifactLimit = 16 << 20
	wavePeakBuckets   = 16000
)

type wavePeakItem struct {
	key       string
	data      []float32 // one peak per mono column or interleaved L/R peaks per stereo column
	pyramid   audioedit.Pyramid
	view      []float32
	viewStart int64
	viewEnd   int64
	done      bool
	task      *tasks.Task
	rate      int
	last      int64
}

// StereoPeaks queues the imported artifact, discards stale results and returns nil with done=true on failure so callers retain mono fallback.
func (s *Service) StereoPeaks(id ids.AssetID, cols int) ([]float32, bool) {
	return s.channelPeaks(id, cols, 2)
}

func (s *Service) channelPeaks(id ids.AssetID, cols, channels int) ([]float32, bool) {
	if channels < 0 || channels > 2 {
		return nil, true
	}
	e, ok := s.entry(id)
	if !ok || e.Kind != asset.ArtAudio || s.d.Tasks == nil || s.d.Pipeline == nil || cols <= 0 || cols > 4096 {
		return nil, true
	}
	// Waveform buckets describe the indexed recording. Unsaved operations and loop handles are overlays.
	key, ok := s.contentKey(e, false)
	if !ok {
		return nil, true
	}
	art, ok := e.Artifact(e.Kind)
	if !ok {
		return nil, true
	}
	cache, suffix := &s.stereoPeaks, "-stereo-"
	if channels == 1 {
		cache, suffix = &s.monoWavePeaks, "-mono-"
	}
	if channels == 0 {
		cache, suffix = &s.timelinePeaks, "-timeline-"
	}
	key += suffix + strconv.Itoa(cols)
	pk := peakKey{id, cols}
	if *cache == nil {
		*cache = make(map[peakKey]*wavePeakItem)
	}
	items := *cache
	old := items[pk]
	if old != nil && old.key == key {
		old.last = s.frame
		return old.data, old.done
	}
	if old != nil && old.task != nil {
		old.task.Cancel()
	}
	if channels == 0 && old == nil && len(items) >= 12 {
		var victim peakKey
		oldest := s.frame
		for k, it := range items {
			if it.done && it.last < oldest {
				victim, oldest = k, it.last
			}
		}
		if oldest == s.frame {
			return nil, false
		}
		delete(items, victim)
	}
	it := &wavePeakItem{key: key, last: s.frame}
	items[pk] = it
	pipe := s.d.Pipeline
	files := pipe.Artifacts()
	var out []float32
	var pyramid audioedit.Pyramid
	var rate int
	spec := tasks.Spec{Title: i18n.Tr("editor.preview.waveform_name", "Waveform {name}", i18n.Str("name", filepath.Base(e.Name))), Kind: "preview", Priority: s.frame}
	it.task = s.d.Tasks.Work(spec, func(t *tasks.Task) error {
		var a *asset.AudioArtifact
		var err error
		if channels != 0 {
			a, err = pipe.AudioRecording(id)
			if err != nil || t.Canceled() {
				return err
			}
		}
		if a == nil {
			f, err := files.Open(art.Path)
			if err != nil {
				return err
			}
			raw, err := readWaveArtifact(f, art)
			if err != nil || t.Canceled() {
				return err
			}
			a, err = asset.DecodeAudio(raw)
			if err != nil {
				return err
			}
		}
		d, err := codec.Open(bytes.NewReader(a.Data), "")
		if err != nil {
			return err
		}
		defer d.Close()
		info := d.Info()
		if channels != 0 && info.Channels != channels || info.Channels < 1 || info.Channels > 2 || info.Channels != a.Channels || info.SampleRate != a.Rate || info.Frames != a.Frames {
			return errors.New("waveform does not match its imported artifact")
		}
		reader, err := codecsource.New(d)
		if err != nil {
			return err
		}
		rate = info.SampleRate
		pyramid, err = buildWavePyramid(taskPeakReader{reader: reader, task: t}, info.Frames, info.Channels)
		if err == nil {
			out, err = wavePeakColumns(pyramid, 0, info.Frames, cols, info.Channels)
		}
		return err
	}).Then(func(t *tasks.Task) {
		if items[pk] != it {
			return
		}
		it.task, it.done = nil, true
		current, ok := s.entry(id)
		if !ok {
			delete(items, pk)
			return
		}
		currentKey, ok := s.contentKey(current, false)
		if !ok || currentKey+suffix+strconv.Itoa(cols) != it.key {
			delete(items, pk)
			return
		}
		if t.State() == tasks.Done {
			it.data, it.pyramid, it.rate = out, pyramid, rate
		}
	})
	return nil, false
}

// StereoPeaksWindow returns a read-only artifact pyramid view; edge buckets are approximate and not sample-accurate selections.
func (s *Service) StereoPeaksWindow(id ids.AssetID, start, end int64, cols int) ([]float32, bool) {
	return s.channelPeaksWindow(id, start, end, cols, 2)
}

// MonoPeaksWindow is the equivalent bounded imported-artifact view for a mono document.
func (s *Service) MonoPeaksWindow(id ids.AssetID, start, end int64, cols int) ([]float32, bool) {
	return s.channelPeaksWindow(id, start, end, cols, 1)
}

func (s *Service) channelPeaksWindow(id ids.AssetID, start, end int64, cols, channels int) ([]float32, bool) {
	if start < 0 || end <= start {
		return nil, true
	}
	full, done := s.channelPeaks(id, cols, channels)
	if !done || len(full) == 0 {
		return nil, done
	}
	items := s.stereoPeaks
	if channels == 0 {
		items = s.timelinePeaks
	}
	if channels == 1 {
		items = s.monoWavePeaks
	}
	it := items[peakKey{id, cols}]
	if it == nil || len(it.pyramid.Levels) == 0 || end > it.pyramid.TotalFrames {
		return nil, true
	}
	if start == 0 && end == it.pyramid.TotalFrames {
		return full, true
	}
	if it.view != nil && it.viewStart == start && it.viewEnd == end {
		return it.view, true
	}
	data, err := wavePeakColumns(it.pyramid, start, end, cols, it.pyramid.Channels)
	if err != nil {
		return nil, true
	}
	it.viewStart, it.viewEnd, it.view = start, end, data
	return it.view, true
}

func readWaveArtifact(f interface {
	io.Reader
	io.Closer
	Size() int64
}, art asset.Artifact) ([]byte, error) {
	defer f.Close()
	if f.Size() < 0 || f.Size() > waveArtifactLimit || art.Size > waveArtifactLimit {
		return nil, errors.New("waveform artifact exceeds its memory limit")
	}
	raw, err := io.ReadAll(io.LimitReader(f, waveArtifactLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > waveArtifactLimit || int64(len(raw)) != f.Size() || (art.Size > 0 && int64(len(raw)) != art.Size) {
		return nil, errors.New("waveform artifact changed during read")
	}
	sum := sha256.Sum256(raw)
	if art.Hash == "" || hex.EncodeToString(sum[:8]) != art.Hash {
		return nil, errors.New("waveform artifact hash changed")
	}
	return raw, nil
}

type taskPeakReader struct {
	reader audioedit.Reader
	task   *tasks.Task
}

func (r taskPeakReader) ReadFrames(ctx context.Context, start int64, frames int) ([]float32, error) {
	if r.task.Canceled() {
		return nil, context.Canceled
	}
	data, err := r.reader.ReadFrames(ctx, start, frames)
	if r.task.Canceled() {
		return nil, context.Canceled
	}
	return data, err
}

func buildWavePyramid(reader audioedit.Reader, frames int64, channels int) (audioedit.Pyramid, error) {
	if reader == nil || frames <= 0 || (channels != 1 && channels != 2) {
		return audioedit.Pyramid{}, errors.New("invalid waveform request")
	}
	base := 512
	for (frames-1)/int64(base)+1 > wavePeakBuckets && base < 65536 {
		base *= 2
	}
	if (frames-1)/int64(base)+1 > wavePeakBuckets {
		return audioedit.Pyramid{}, errors.New("waveform is too long")
	}
	return audioedit.BuildPyramid(context.Background(), reader, frames, channels, base)
}

func wavePeakColumns(pyramid audioedit.Pyramid, start, end int64, cols, channels int) ([]float32, error) {
	if cols <= 0 || cols > 4096 || (channels != 1 && channels != 2) || pyramid.Channels != channels {
		return nil, errors.New("invalid waveform viewport")
	}
	level, _, _, err := pyramid.Visible(start, end, cols)
	if err != nil {
		return nil, err
	}
	out := make([]float32, cols*channels)
	span := end - start
	width := int64(cols)
	whole, remainder := span/width, span%width
	// Calculate pixel boundaries without multiplying the entire frame span by the column number.
	offset := func(col int64) int64 {
		return whole*col + remainder*col/width
	}
	for col := range cols {
		left := start + offset(int64(col))
		right := start + offset(int64(col+1))
		if right == left {
			right++ // More columns than frames: repeat the visible frame.
		}
		lo := int(left / level.FramesPerBucket)
		hi := int((right-1)/level.FramesPerBucket) + 1
		for i := lo; i < hi; i++ {
			for ch := range channels {
				p := level.Samples[i*channels+ch]
				v := float32(math.Max(math.Abs(float64(p.Min)), math.Abs(float64(p.Max))))
				out[col*channels+ch] = max(out[col*channels+ch], v)
			}
		}
	}
	return out, nil
}

// TimelineAudio queues an imported clip once per artifact generation, independently of zoom.
func (s *Service) TimelineAudio(id ids.AssetID) (rate, channels int, frames int64, done bool) {
	data, done := s.channelPeaks(id, 512, 0)
	if done && len(data) > 0 {
		if item := s.timelinePeaks[peakKey{id, 512}]; item != nil && item.done && s.d.Tasks != nil && s.d.Pipeline != nil {
			return item.rate, item.pyramid.Channels, item.pyramid.TotalFrames, true
		}
	}
	return 0, 0, 0, done
}

// TimelinePeaks returns 512 columns for the given half-open range, interleaved by channel.
func (s *Service) TimelinePeaks(id ids.AssetID, start, end int64) ([]float32, bool) {
	return s.channelPeaksWindow(id, start, end, 512, 0)
}
