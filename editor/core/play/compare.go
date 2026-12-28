package play

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
)

func (c *Controller) ComparePrivateTape(name string, revision uint64) (context.PlayComparison, error) {
	var result context.PlayComparison
	if !c.CanSaveTape() || c.playRevision != revision {
		return result, errTape
	}
	raw, err := c.privateTape(name)
	if err != nil {
		return result, err
	}
	identity, err := c.tapeIdentity()
	if err != nil {
		return result, err
	}
	base, sources, digest, err := decodeTape(raw, identity, c.limit)
	if err != nil {
		return result, err
	}
	// Resolve by ID without opening scenes or changing the active document.
	for i, source := range sources {
		a, ok := c.ctx.Pipeline.Entry(source.asset)
		if !ok || a.Source == "" || a.Missing {
			return result, errTape
		}
		base.scenes[i].name = a.Source
	}
	current := c.hist
	for i := range current.inputs {
		if _, err := current.inputs[i].Recording(); err != nil {
			return result, fmt.Errorf("input %d: %w", i, err)
		}
	}
	for i, s := range current.scenes {
		if s.arrive.progressErr != nil || s.arrive.legacy != nil {
			return result, errTape
		}
		if i < len(sources) && base.scenes[i].name == s.name && sha256.Sum256(s.data) != sources[i].hash {
			return result, errTape
		}
	}
	at, what := compareJournal(base, current)
	result.Frame = at
	result.BaseFrames = len(base.frames)
	result.Frames = len(current.frames)
	result.Reason = what
	if at >= 0 {
		result.Position = current.position(min(at, len(current.frames)), revision)
	}
	now := c.StateHash()
	result.FinalMatch = digest == now && slices.Equal(base.expected, c.sections)
	result.First = base.firstFrame(len(base.scenes) - 1)
	result.ReplayStart = current.firstFrame(len(current.scenes) - 1)
	result.Sections = compareSections(base.expected, c.sections)
	compareTicks(base, current, &result, revision)
	return result, nil
}

func (c *Controller) PlayRevision() uint64 { return c.playRevision }

func compareSections(base, now []engine.StateSection) []context.PlaySection {
	out := make([]context.PlaySection, 0, len(base))
	index := make(map[[2]string]int, len(base))
	for _, v := range base {
		index[[2]string{v.Kind, v.ID}] = len(out)
		out = append(out, context.PlaySection{Kind: v.Kind, ID: v.ID, Before: v.Sum, WasCovered: v.Covered, WasPresent: true})
	}
	for _, v := range now {
		i, ok := index[[2]string{v.Kind, v.ID}]
		if !ok {
			i = len(out)
			out = append(out, context.PlaySection{Kind: v.Kind, ID: v.ID})
		}
		out[i].Present = true
		out[i].Covered = v.Covered
		out[i].After = v.Sum
	}
	return out
}

func (h *recording) controlsAt(i int) controls {
	n := h.frames[i].hitstop
	if n == 0 {
		return controls{}
	}
	return h.hitstops[n-1]
}

// Compare only evidence present in the journal. Terminal digests cannot date a transient state change.
func compareJournal(a, b *recording) (int, string) {
	limit := min(len(a.frames), len(b.frames))
	ai, bi := 0, 0
	for i := 0; i <= limit; i++ {
		if i == 0 || ai < len(a.marks) && a.marks[ai].Frame == i || bi < len(b.marks) && b.marks[bi].Frame == i {
			ai, bi = a.sceneAt(i), b.sceneAt(i)
			x, y := a.scenes[ai], b.scenes[bi]
			if ai != bi || x.name != y.name || x.arrive.record != y.arrive.record {
				return i, i18n.Tr("editor.play.diff_scene", "Scene entry")
			}
			if x.seed != y.seed {
				return i, i18n.Tr("editor.play.diff_seed", "Scene seed")
			}
			if !bytes.Equal(x.arrive.progress, y.arrive.progress) {
				return i, i18n.Tr("editor.play.diff_progress", "Progress at scene entry")
			}
		}
		if i == limit {
			break
		}
		x, y := a.frames[i], b.frames[i]
		switch {
		case x.tick != y.tick || x.dt != y.dt || x.scale != y.scale || x.paused != y.paused || x.step != y.step || x.brk != y.brk || x.mono != y.mono || a.controlsAt(i) != b.controlsAt(i):
			return i + 1, i18n.Tr("editor.play.diff_schedule", "Clock or step schedule")
		case i == 0 || x.input != a.frames[i-1].input || y.input != b.frames[i-1].input:
			u, _ := a.inputs[x.input].Recording()
			v, _ := b.inputs[y.input].Recording()
			if u != v {
				return i + 1, i18n.Tr("editor.play.diff_controls", "Gameplay controls")
			}
		}
		if !slices.Equal(a.externals[a.externalEnd(i):x.externalEnd], b.externals[b.externalEnd(i):y.externalEnd]) {
			return i + 1, i18n.Tr("editor.play.diff_external", "External results")
		}
	}
	if len(a.frames) != len(b.frames) {
		return limit + 1, i18n.Tr("editor.play.diff_length", "End of recording")
	}
	return -1, ""
}
