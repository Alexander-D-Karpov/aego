package narrative

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/animation/anim"
)

type sequenceSource struct{ sequence.Source }

// LinkSequence shares the prepared event source across editor, validation and runtime.
func LinkSequence(p *sequence.Program, id ids.AssetID, src sequence.Source) (*sequence.Program, error) {
	var wrapped sequence.Source
	if src != nil {
		wrapped = sequenceSource{src}
	}
	linked, err := p.Link(id, wrapped)
	if err != nil {
		return nil, err
	}
	if err = (&storyLinks{source: src, filmID: id, film: linked}).check(); err != nil {
		return nil, err
	}
	return linked, nil
}

func (s sequenceSource) Animation(id ids.AssetID, budget int) (sequence.Animation, error) {
	src, ok := s.Source.(asset.AnimSource)
	if !ok {
		return sequence.Animation{}, errors.New("no animation resolver")
	}
	b, ok := src.Anim(id)
	if !ok || len(b) > budget {
		return sequence.Animation{}, fmt.Errorf("missing or oversized animation %s", id.String())
	}
	c, err := anim.Unmarshal(b)
	if err != nil {
		return sequence.Animation{}, err
	}
	if len(c.Events) > sequence.MaxEvents || !(c.Length > 0) || math.IsInf(float64(c.Length), 0) {
		return sequence.Animation{}, errors.New("invalid timeline length or event count")
	}
	for i, e := range c.Events {
		if !(e.T >= 0 && e.T <= c.Length) || e.Mode > anim.EventPreview || i > 0 && c.Events[i-1].T > e.T {
			return sequence.Animation{}, errors.New("invalid animation event")
		}
	}
	return sequence.Animation{Revision: sha256.Sum256(b), Bytes: len(b), Crossings: func(first, last media.Tick, budget int) ([]sequence.Cue, error) {
		if len(c.Events) == 0 {
			return nil, nil
		}
		sec := float64(media.Second)
		t0, t1 := float64(first)/sec, float64(last)/sec
		length := float64(c.Length)
		if c.Loop == anim.LoopOnce && t0 > length+.5/sec {
			return nil, nil
		}
		// Widen by half a tick so a float32 key rounded to a split boundary is included by exactly one fragment.
		if first > 0 {
			t0 -= .5 / sec
		}
		t1 += .5 / sec
		cycles := 1
		if c.Loop != anim.LoopOnce {
			span := math.Floor(t1/length) - math.Floor(t0/length) + 1
			if span > anim.MaxCycles || t1/length >= 1<<52 {
				return nil, errors.New("split the animation interval at a cycle boundary")
			}
			cycles = int(span) + 1
		}
		if len(c.Events) > budget/cycles {
			return nil, errors.New("animation event budget exceeded")
		}
		var out []sequence.Cue
		for _, x := range anim.Crossings(c, c.Loop, t0, t1, true, nil) {
			e := c.Events[x.Event]
			if e.Mode == anim.EventPreview {
				continue
			}
			at := media.Tick(math.Round(x.T * sec))
			// The previous loop owns its terminal edge even when a split starts exactly there.
			if at < first || at > last || at == first && e.T == c.Length {
				continue
			}
			out = append(out, sequence.Cue{At: at, Name: e.Name, Payload: e.Payload, Presentation: e.Mode == anim.EventPresentation, Terminal: e.T == c.Length})
		}
		return out, nil
	}}, nil
}
