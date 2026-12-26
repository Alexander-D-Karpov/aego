package sequence

import (
	"fmt"
	"hash"
	"math"
	"strconv"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

// AnimationEvents is the adapter for the animation player's crossing rules.
type AnimationEvents interface {
	Animation(ids.AssetID, int) (Animation, error)
}
type Animation struct {
	Revision  [32]byte
	Bytes     int
	Crossings func(first, last media.Tick, budget int) ([]Cue, error)
}
type Cue struct {
	At                     media.Tick
	Name                   string
	Payload                float32
	Presentation, Terminal bool
}
type animationTable struct {
	sources     map[ids.AssetID]Animation
	bytes, work int
}

func (t *animationTable) expand(src Source, plan *playbackPlan, digest, route hash.Hash, path []subWindow, role, prefix string, c *Clip) error {
	if t.sources == nil {
		t.sources = make(map[ids.AssetID]Animation)
		t.bytes = MaxSource * 2
		t.work = MaxEvents * 4
	}
	m, ok := t.sources[c.Asset]
	if !ok {
		loader, ok := src.(AnimationEvents)
		if !ok {
			return fmt.Errorf("cannot resolve animation events for %s", c.Asset.String())
		}
		var err error
		m, err = loader.Animation(c.Asset, t.bytes)
		if err != nil {
			return err
		}
		if m.Bytes <= 0 || m.Bytes > t.bytes || m.Crossings == nil {
			return fmt.Errorf("invalid or oversized animation timeline")
		}
		t.bytes -= m.Bytes
		t.sources[c.Asset] = m
		digest.Write(m.Revision[:])
		route.Write(m.Revision[:])
	}
	w := c.Window
	out, phase, _ := w.boundary(w.End)
	last, _, _ := w.boundary(w.End - 1)
	firstCycle, finalCycle := media.Tick(0), media.Tick(0)
	if w.Loop > 0 {
		firstCycle, finalCycle = w.In/w.Loop, out/w.Loop
		if phase == 0 && out > last && out%w.Loop == 0 {
			finalCycle--
		}
	}
	if finalCycle-firstCycle >= MaxIterations {
		return fmt.Errorf("animation exceeds loop budget")
	}
	ordinal := 0
	for cycle := firstCycle; ; cycle++ {
		origin := cycle * w.Loop
		first, last := max(0, w.In-origin), out-origin
		if w.Loop > 0 {
			last = min(last, w.Loop)
		}
		t.work--
		if t.work < 0 {
			return fmt.Errorf("animation crossing budget exceeded")
		}
		cues, err := m.Crossings(first, last, t.work)
		if err != nil {
			return err
		}
		t.work -= len(cues)
		if t.work < 0 {
			return fmt.Errorf("animation event limit exceeded")
		}
		for _, cue := range cues {
			if cue.At < first || cue.At > last || !valid(cue.Name) || math.IsNaN(float64(cue.Payload)) || math.IsInf(float64(cue.Payload), 0) {
				return fmt.Errorf("invalid animation event %q", cue.Name)
			}
			if cycle == firstCycle && w.Phase > 0 && cue.At == first {
				continue
			}
			if c.Events == "presentation" && !cue.Presentation || c.Events == "gameplay" && cue.Presentation {
				continue
			}
			// The out point belongs to the next fragment, except for a terminal source event.
			if cue.At == last && !cue.Terminal && (cycle != finalCycle || phase == 0) {
				continue
			}
			at := subWindow{c, origin}.project(cue.At)
			final := cue.Terminal && at == w.End
			inside := true
			for i := len(path) - 1; i >= 0; i-- {
				sw := path[i]
				outer := sw.clip.Window
				end, fraction, _ := outer.boundary(outer.End)
				if at > math.MaxInt64-sw.origin || at+sw.origin < outer.In || at+sw.origin > end || at+sw.origin == end && fraction == 0 && !final {
					inside = false
					break
				}
				at = sw.project(at)
			}
			if !inside {
				continue
			}
			if len(plan.markers) >= MaxEvents {
				return fmt.Errorf("expanded animation limit exceeded")
			}
			plan.markers = append(plan.markers, Marker{ID: prefix + c.ID + "/event/" + strconv.Itoa(ordinal), At: at, Kind: "signal", Target: cue.Name, actor: role, presentation: cue.Presentation, Value: aetext.Float32(cue.Payload)})
			ordinal++
		}
		if cycle == finalCycle {
			break
		}
	}
	return nil
}
