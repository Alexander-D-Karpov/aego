package play

import (
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
)

// Each row describes one completed fixed tick, even inside a multi-step frame.
type tickTrace struct {
	owners []engine.StateSection
	sums   [][32]byte
}

const maxTraceSize = 16 << 20

func (c *Controller) TracePlayTicks() bool {
	if c.hist != nil {
		return c.hist.fixed != nil
	}
	return c.traceTicks
}

func (c *Controller) TogglePlayTrace() error {
	if !c.CanOpenTape() {
		return errTape
	}
	c.traceTicks = !c.traceTicks
	return nil
}

func (t *tickTrace) size() int {
	if t == nil {
		return 0
	}
	return len(t.sums)*32 + t.ownerBytes()
}

func (t *tickTrace) ownerBytes() int {
	n := len(t.owners) * int(unsafe.Sizeof(engine.StateSection{}))
	for _, v := range t.owners {
		n += len(v.ID) + len(v.Kind)
	}
	return n
}

func (h *recording) tickCount(n int) int {
	count := 0
	start := 0
	for i := 0; start < n; i++ {
		end := n
		if i < len(h.marks) {
			end = min(n, h.marks[i].Frame)
		}
		ticks := h.frames[end-1].tick
		if ticks > uint64(maxTraceSize/32-count) {
			return -1
		}
		count += int(ticks)
		start = end
	}
	return count
}

func sameOwners(a, b []engine.StateSection) bool {
	return slices.EqualFunc(a, b, func(x, y engine.StateSection) bool {
		return x.Kind == y.Kind && x.ID == y.ID && x.Covered == y.Covered
	})
}

func (c *Controller) observeFixedTrace() {
	w := c.world
	prev := w.AfterFixed
	w.AfterFixed = func() {
		if prev != nil {
			prev()
		}
		h := c.hist
		if h == nil || h.fixed == nil || h.end >= 0 || c.world != w || len(h.frames) == 0 {
			return
		}
		if w.Replaying() {
			if job := c.opening; job != nil && job.traceError == nil {
				c.StateHash()
				job.traceError = job.verifyTick(h.fixed, c.cursor+1, w.Time.Tick(), c.sections)
			}
			return
		}
		c.StateHash()
		if err := h.appendTick(c.sections); err != nil {
			h.cutAt(len(h.frames)-1, err.Error())
			c.ctx.Notify(context.LevelWarn, err.Error())
		}
	}
}

func (h *recording) appendTick(parts []engine.StateSection) error {
	t := h.fixed
	cost := len(parts) * 32
	if len(t.owners) == 0 {
		if len(parts) < 2 || len(parts) > 2048 {
			return errTape
		}
		cost += (&tickTrace{owners: parts}).ownerBytes()
	} else if !sameOwners(t.owners, parts) {
		return errors.New(i18n.Tr("editor.play.trace_owners", "State owners changed. Start a new recording to compare fixed ticks."))
	}
	if cost > h.limit-h.bytes || cost > maxTraceSize-t.size() {
		return errors.New(i18n.Tr("editor.play.trace_full", "Fixed tick history is full. Shorten the run or turn off tick recording."))
	}
	if len(t.owners) == 0 {
		t.owners = slices.Clone(parts)
		for i := range t.owners {
			t.owners[i].Sum = [32]byte{}
		}
	}
	for _, p := range parts {
		t.sums = append(t.sums, p.Sum)
	}
	h.bytes += cost
	return nil
}

func (job *tapeLoad) verifyTick(t *tickTrace, frame int, tick uint64, parts []engine.StateSection) error {
	if !sameOwners(t.owners, parts) || len(t.sums)-job.traceOffset < len(parts) {
		return errTape
	}
	for _, part := range parts {
		before := t.sums[job.traceOffset]
		if before != part.Sum {
			return fmt.Errorf("divergence in Play #%d t%d %s %s: %x != %x", frame, tick, part.Kind, part.ID, before, part.Sum)
		}
		job.traceOffset++
	}
	return nil
}

func (h *recording) completeTrace() bool {
	t := h.fixed
	n := h.tickCount(len(h.frames))
	return n >= 0 && (n == 0 || len(t.owners) >= 2) && len(t.owners) <= 2048 && n*len(t.owners) == len(t.sums) && t.size() <= maxTraceSize
}

func (h *recording) writeTrace(b *tapeWriter) {
	t := h.fixed
	if !h.completeTrace() {
		b.err = errTape
		return
	}
	b.put(uint16(len(t.owners)))
	for i, p := range t.owners {
		if !validSection(p, t.owners[:i]) {
			b.err = errTape
			return
		}
		b.text(p.Kind, 16)
		b.text(p.ID, 256)
		b.put(flag(p.Covered))
	}
	for i := range t.sums {
		b.put(t.sums[i][:])
	}
}

func (h *recording) readTrace(r *tapeReader) bool {
	var width uint16
	r.get(&width)
	n := h.tickCount(len(h.frames))
	if r.err != nil || n < 0 || width > 2048 || width < 2 && (n != 0 || width != 0) {
		return false
	}
	t := &tickTrace{}
	for range width {
		v := engine.StateSection{Kind: r.text(16), ID: r.text(256)}
		var covered uint8
		r.get(&covered)
		v.Covered = covered == 1
		if r.err != nil || covered > 1 || !validSection(v, t.owners) {
			return false
		}
		t.owners = append(t.owners, v)
	}
	count := n * int(width)
	if count > maxTraceSize/32 || count*32 != r.Len() {
		return false
	}
	cost := count*32 + t.ownerBytes()
	if cost > maxTraceSize || cost > h.limit-h.bytes {
		return false
	}
	t.sums = make([][32]byte, count)
	for i := range t.sums {
		r.get(t.sums[i][:])
		if r.err != nil || !t.owners[i%len(t.owners)].Covered && t.sums[i] != ([32]byte{}) {
			return false
		}
	}
	h.bytes += cost
	h.fixed = t
	return true
}

func (t *tickTrace) row(index int) []engine.StateSection {
	row := slices.Clone(t.owners)
	for i := range row {
		row[i].Sum = t.sums[index*len(row)+i]
	}
	return row
}

// Do not attribute a simulation difference beyond a different input or clock schedule.
func compareTicks(a, b *recording, result *context.PlayComparison, revision uint64) {
	left, right := a.fixed, b.fixed
	if left == nil || right == nil || !a.completeTrace() || !b.completeTrace() {
		return
	}
	end := min(len(a.frames), len(b.frames))
	if result.Frame >= 0 {
		end = min(end, result.Frame-1)
	}
	same := sameOwners(left.owners, right.owners)
	width := len(left.owners)
	var previous uint64
	visit := 1
	for i := 0; i < end; i++ {
		if visit <= len(a.marks) && i == a.marks[visit-1].Frame {
			previous = 0
			visit++
		}
		for previous < a.frames[i].tick {
			previous++
			index := result.CheckedTicks
			result.CheckedTicks++
			start := index * width
			if same && slices.Equal(left.sums[start:start+width], right.sums[start:start+width]) {
				continue
			}
			result.TickDifference = &context.PlayTickDifference{Frame: i + 1, Tick: previous, Visit: visit, Sections: compareSections(left.row(index), right.row(index))}
			result.Position = b.position(i+1, revision)
			return
		}
	}
}
