package run

import (
	"encoding/hex"
	"fmt"
	"slices"
	"unsafe"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
)

// Retain one pass only. Reject overflow instead of falling back to sparse comparisons.
const maxTraceBytes = 64 << 20

type checkpoint struct {
	frame      int
	tick       uint64
	fixed      bool
	start, end int
	sum        [32]byte
}

type stateTrace struct {
	points   []checkpoint
	sections []engine.StateSection
	read     int
	bytes    int
}

func (t *stateTrace) append(p checkpoint, parts []engine.StateSection) error {
	cost := int(unsafe.Sizeof(p))
	for i := range parts {
		size := int(unsafe.Sizeof(parts[i])) + len(parts[i].ID)
		if size > maxTraceBytes-cost {
			return fmt.Errorf("state section limit exceeded at frame %d", p.frame)
		}
		cost += size
	}
	if cost > maxTraceBytes-t.bytes {
		return fmt.Errorf("determinism trace exceeds %d bytes at frame %d", maxTraceBytes, p.frame)
	}
	t.bytes += cost
	p.start = len(t.sections)
	t.sections = append(t.sections, parts...)
	p.end = len(t.sections)
	t.points = append(t.points, p)
	return nil
}

func (t *stateTrace) compare(p checkpoint, parts []engine.StateSection, rep *DeterminismReport) {
	if t.read == len(t.points) {
		rep.Diverged, rep.Tick, rep.Fixed, rep.Section = p.frame, p.tick, p.fixed, "schedule"
		return
	}
	a := t.points[t.read]
	t.read++
	if a.frame != p.frame || a.fixed != p.fixed || a.tick != p.tick {
		rep.Diverged, rep.Tick, rep.Fixed, rep.Section = a.frame, a.tick, a.fixed, "schedule"
		rep.OtherTick = p.tick
		return
	}
	if a.sum == p.sum {
		return
	}
	rep.Diverged, rep.Tick, rep.Fixed = a.frame, a.tick, a.fixed
	before := t.sections[a.start:a.end]
	for i := 0; i < max(len(before), len(parts)); i++ {
		var left, right engine.StateSection
		if i < len(before) {
			left = before[i]
		}
		if i < len(parts) {
			right = parts[i]
		}
		if left == right {
			continue
		}
		rep.Section = left.Kind
		if rep.Section == "" {
			rep.Section = right.Kind
		}
		rep.Owner, rep.OtherOwner = left.ID, right.ID
		if left.Covered {
			rep.Before = hex.EncodeToString(left.Sum[:])
		}
		if right.Covered {
			rep.After = hex.EncodeToString(right.Sum[:])
		}
		return
	}
}

func (r *DeterminismReport) coverage(parts []engine.StateSection) {
	for i := range parts {
		part := &parts[i]
		if part.Kind != "owner" {
			continue
		}
		ids := &r.Covered
		if !part.Covered {
			ids = &r.Skipped
		}
		if !slices.Contains(*ids, part.ID) {
			*ids = append(*ids, part.ID)
		}
	}
}

func WorldHash(w *engine.World, h *rewind.Hasher) ([32]byte, []string, []string) {
	sum, parts := w.StateDigest(h, nil)
	var r DeterminismReport
	r.coverage(parts)
	return sum, r.Covered, r.Skipped
}
