package run

import (
	"errors"
	"image"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/render/recording"
)

type MovieRange struct {
	First, Last           int
	After                 string
	Frames, BeforeFailure int
	Audio                 bool
}

func (plan Scenario) validateMovie() error {
	m := plan.Movie
	if m == nil {
		return nil
	}
	if plan.FixedHz != 60 {
		return errors.New("movie requires a 60 Hz scenario")
	}
	if m.BeforeFailure != 0 {
		if m.BeforeFailure < 1 || m.BeforeFailure > 60 || m.First != 0 || m.Last != 0 || m.After != "" || m.Frames != 0 {
			return errors.New("beforeFailure needs 1 to 60 frames and no other range")
		}
		return nil
	}
	if m.After != "" {
		if m.First != 0 || m.Last != 0 || m.Frames < 1 || m.Frames > 3600 || m.Frames >= plan.MaxFrames {
			return errors.New("movie after a mark needs 1 to 3600 frames within maxFrames")
		}
		for _, step := range plan.Steps {
			if step.Mark == m.After {
				return nil
			}
		}
		return errors.New("unknown scenario mark for movie")
	}
	if m.First < 1 || m.Last < m.First || m.Last > plan.MaxFrames || m.Last-m.First >= 3600 || m.Frames != 0 {
		return errors.New("movie needs a range of 1 to 3600 frames within maxFrames")
	}
	return nil
}

type movieOption struct{ span *MovieRange }

func (movieOption) String() string { return "" }
func (o *movieOption) Set(value string) error {
	if o.span != nil {
		return errors.New("expected only one movie")
	}
	value, sound := strings.CutSuffix(value, "+audio")
	if kind, rest, ok := strings.Cut(value, ":"); ok {
		name, count, _ := strings.Cut(rest, ":")
		if kind == "failure" {
			count = rest
		}
		n, err := strconv.ParseUint(count, 10, 16)
		if err == nil && n > 0 {
			if kind == "failure" && n <= 60 {
				o.span = &MovieRange{BeforeFailure: int(n), Audio: sound}
				return nil
			}
			if kind == "after" && n <= 3600 && scenarioID.MatchString(name) {
				o.span = &MovieRange{After: name, Frames: int(n), Audio: sound}
				return nil
			}
		}
		return errors.New("expected failure:frames (1..60) or after:mark:frames (1..3600)")
	}
	start, stop, _ := strings.Cut(value, "..")
	first, e1 := strconv.ParseUint(start, 10, 32)
	last, e2 := strconv.ParseUint(stop, 10, 32)
	if e1 != nil || e2 != nil || first < 1 || first > last || last > maxScenarioFrames || last-first >= 3600 {
		return errors.New("expected first..last or first..last+audio, at most 3600 frames")
	}
	o.span = &MovieRange{First: int(first), Last: int(last), Audio: sound}
	return nil
}

type MovieResult struct {
	Path, Codec, Reason                             string
	First, Last, Frames, FPS                        int
	Width, Height, Rate, Channels, Samples, Dropped int
	DurationNS                                      int64
}

type scenarioMovie struct {
	clip  runClip
	ring  []heldFrame
	held  int
	span  MovieRange
	mixer *mix.Mixer
	rate  int
	block []float32
	pcm   []int16
}

func newScenarioMovie(a *App, span *MovieRange) (*scenarioMovie, error) {
	r := &scenarioMovie{span: *span}
	if span.BeforeFailure > 0 {
		r.ring = make([]heldFrame, span.BeforeFailure)
	}
	if m := audio.ModuleOf(a.Engine); m != nil && a.Engine.Config().OfflineAudio {
		r.mixer = m.Mixer()
	}
	if r.mixer == nil {
		if span.Audio {
			return nil, errors.New("movie audio requested without a mixer")
		}
		return r, nil
	}
	r.rate = r.mixer.SampleRate()
	if r.rate < 8000 || r.rate > 192000 {
		return nil, errors.New("invalid offline mixer rate")
	}
	r.block = make([]float32, 2*((r.rate+59)/60))
	if span.Audio {
		r.pcm = make([]int16, len(r.block))
	}
	return r, nil
}

func (m *scenarioMovie) includes(frame int) bool {
	return len(m.ring) > 0 || frame >= m.span.First && frame <= m.span.Last
}

func (m *scenarioMovie) frame(root string, report *ScenarioResult, img *image.RGBA, captureErr error) error {
	frame := report.Frames
	var pcm []int16
	var rate int
	if m.mixer != nil {
		if m.mixer.SampleRate() != m.rate {
			return errors.New("offline mixer rate changed during recording")
		}
		// Advance the mix before and after the range too. Absolute indices avoid drift across pauses.
		n := 2 * int((int64(frame)*int64(m.rate))/60-(int64(frame-1)*int64(m.rate))/60)
		m.mixer.Mix(m.block[:n])
		if m.includes(frame) && m.span.Audio {
			rate = m.rate
			pcm = m.pcm[:n]
			recording.Quantize(pcm, m.block[:n])
		}
	}
	if !m.includes(frame) {
		return nil
	}
	if captureErr != nil {
		return captureErr
	}
	if len(m.ring) > 0 {
		if img == nil || img.Bounds().Empty() || img.Stride != 4*img.Rect.Dx() {
			return errors.New("missing or padded capture image")
		}
		entry := &m.ring[m.held%len(m.ring)]
		if entry.img == nil {
			entry.img = image.NewRGBA(image.Rect(0, 0, 640, 360))
		}
		recording.Fit(entry.img, img.Pix, img.Rect.Dx(), img.Rect.Dy(), false)
		entry.number = frame
		entry.pcm = append(entry.pcm[:0], pcm...)
		m.held++
		return nil
	}
	if err := m.clip.write(root, img, frame, rate, pcm); err != nil {
		return err
	}
	if frame == m.span.Last {
		reason := "range"
		if m.span.After != "" {
			reason = "after:" + m.span.After
		}
		return m.finish(report, frame, reason)
	}
	return nil
}

type heldFrame struct {
	number int
	img    *image.RGBA
	pcm    []int16
}

func (m *scenarioMovie) failure(root string, r *ScenarioResult) error {
	if m.held == 0 {
		return nil
	}
	last := 0
	for i := max(0, m.held-len(m.ring)); i < m.held; i++ {
		entry := &m.ring[i%len(m.ring)]
		rate := 0
		if len(entry.pcm) > 0 {
			rate = m.rate
		}
		if err := m.clip.write(root, entry.img, entry.number, rate, entry.pcm); err != nil {
			return err
		}
		last = entry.number
	}
	return m.finish(r, last, "failure")
}

func (m *scenarioMovie) finish(report *ScenarioResult, frame int, reason string) error {
	rate := m.rate
	result, err := m.clip.finish()
	if err != nil {
		return err
	}
	out := &MovieResult{Reason: reason, Path: result.Path, Codec: "MJPEG", First: result.First, Last: frame, Frames: result.Frames, FPS: 60, Width: result.Width, Height: result.Height, DurationNS: int64(result.Frames) * matroska.Second / 60}
	if m.span.Audio {
		out.Rate = rate
		out.Channels = 2
		out.Codec += " + PCM s16le"
		out.Samples = int((int64(frame)*int64(rate))/60 - (int64(result.First-1)*int64(rate))/60)
	}
	report.Movie = out
	return nil
}
