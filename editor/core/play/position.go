package play

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
)

func (c *Controller) CanBrowsePlay() bool {
	return c.Held() && c.opening == nil && c.hist != nil && len(c.hist.scenes) > 0 && c.blocked == "" && !c.rebase && c.stepReq == stepNone && !c.advancing && !c.replaying && !c.ScriptStopped() && c.ctx.AssetRev == c.assetRev && c.floor <= c.hist.usable()
}

// During a host call or breakpoint the journal already contains the unfinished frame.
func (c *Controller) completedBoundary() (context.PlayPosition, bool) {
	h := c.hist
	if c.state == Stopped || c.opening != nil || h == nil || len(h.scenes) == 0 || c.blocked != "" || c.rebase || c.ctx.AssetRev != c.assetRev {
		return context.PlayPosition{}, false
	}
	last := c.cursor
	if !c.beyond {
		last--
	}
	last = min(last, h.usable())
	if last < c.floor || last < 0 {
		return context.PlayPosition{}, false
	}
	return h.position(last, c.playRevision), true
}

func (c *Controller) CanInspectPlay() bool {
	if c.advancing {
		_, ok := c.completedBoundary()
		return ok
	}
	return c.CanBrowsePlay() && !c.beyond && c.world != nil && c.cursor <= c.hist.usable()
}

func (c *Controller) PlayCoverage() (context.PlayCoverage, error) {
	if c.advancing {
		v, ok := c.completedBoundary()
		if !ok {
			return context.PlayCoverage{}, errTape
		}
		return context.PlayCoverage{
			Previous: true, Frame: v.Frame, Tick: v.Tick, Start: c.hist.firstFrame(v.Visit - 1),
			HasTrace: c.TracePlayTicks(),
		}, nil
	}
	if !c.CanInspectPlay() {
		return context.PlayCoverage{}, errTape
	}
	return context.PlayCoverage{
		Frame: c.cursor, Start: c.hist.firstFrame(c.sceneIndex), Tick: c.world.Time.Tick(),
		Hash: c.StateHash(), Owners: c.world.SnapshotCoverage(), HasTrace: c.TracePlayTicks(), CanRecord: c.CanSaveTape(),
	}, nil
}

func (c *Controller) PlayPositions(query string) []context.PlayPosition {
	if !c.CanBrowsePlay() {
		return nil
	}
	return c.hist.positions(query, c.floor, c.playRevision)
}

func (c *Controller) GoToPlay(v context.PlayPosition) error {
	if c.CanBrowsePlay() && c.playRevision == v.Revision && v.Frame >= c.floor && v.Frame <= c.hist.usable() && v == c.hist.position(v.Frame, c.playRevision) {
		return c.Seek(v.Frame)
	}
	return errors.New(i18n.Tr("editor.play.position_changed", "Play history changed. Select a position again."))
}

func (h *recording) position(n int, revision uint64) context.PlayPosition {
	i := h.sceneAt(n)
	s := h.scenes[i]
	v := context.PlayPosition{Revision: revision, Seed: s.seed, Visit: i + 1, Scene: sceneLabel(s.name), Frame: n}
	if n > h.firstFrame(i) {
		v.Tick = h.frames[n-1].tick
	}
	return v
}

// Tick numbers restart at each arrival. Several frames can finish at the same tick.
func (h *recording) positions(query string, floor int, revision uint64) []context.PlayPosition {
	q := strings.ToLower(strings.TrimSpace(query))
	ticks := strings.HasPrefix(q, "t")
	if !ticks && q != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(q, "#"))
		if err != nil || n < floor || n > h.usable() {
			return nil
		}
		return []context.PlayPosition{h.position(n, revision)}
	}
	var tick uint64
	if ticks {
		var err error
		tick, err = strconv.ParseUint(q[1:], 10, 64)
		if err != nil {
			return nil
		}
	}
	var out []context.PlayPosition
	for i := range h.scenes {
		start, end := h.firstFrame(i), h.usable()
		if i < len(h.marks) {
			end = min(end, h.marks[i].Frame-1)
		}
		first := max(start, floor)
		if end < first {
			continue
		}
		if ticks {
			// A tick inside a multi-step frame has no independent recorded boundary.
			first += sort.Search(end-first+1, func(j int) bool {
				n := first + j
				if n == start {
					return tick == 0
				}
				return h.frames[n-1].tick >= tick
			})
			if first > end {
				continue
			}
		}
		at := h.position(first, revision)
		if !ticks || at.Tick == tick {
			out = append(out, at)
		}
	}
	return out
}
