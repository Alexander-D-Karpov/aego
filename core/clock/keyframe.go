package clock

import "aego/core/rewind"

type TimeState struct {
	t Time
}

func (t *Time) Capture(dst *TimeState) {
	dst.t = *t
}

func (t *Time) Restore(src *TimeState) {
	*t = src.t
}

func (t *Time) Hash(h *rewind.Hasher) {
	h.String("time")
	h.U64(t.frame)
	h.U64(t.updates)
	h.U64(t.tick)
	h.U64(t.dropped)
	h.F64(t.scale)
	h.Bool(t.paused)
	h.Bool(t.barrier)
	h.U64(uint64(t.pending))
	h.F64(t.acc)
	h.F64(t.alpha)
	h.F64(t.clamped)
	h.F64(t.lastGame)
	h.U64(uint64(t.hitSeq))
	for i := range t.hitstops {
		hs := &t.hitstops[i]
		h.Bool(hs.active)
		if hs.active {
			h.U64(uint64(hs.token))
			h.String(hs.owner)
			h.F64(hs.scale)
			h.F64(hs.deadline - t.mono)
		}
	}
	for i := range t.spans {
		s := &t.spans[i]
		h.F64(s.Delta)
		h.F64(s.Elapsed)
		h.F64(s.Scale)
		h.Bool(s.Paused)
	}
}

// SimulationHash hashes fixed-tick state and active hitstop time for determinism checks.
func (t *Time) SimulationHash(h *rewind.Hasher) {
	h.String("time.sim")
	h.U64(t.tick)
	h.F64(t.scale)
	h.Bool(t.paused)
	h.F64(t.spans[Fixed].Delta)
	h.F64(t.spans[Fixed].Elapsed)
	h.U64(uint64(t.hitSeq))
	for i := range t.hitstops {
		hs := &t.hitstops[i]
		h.Bool(hs.active)
		if hs.active {
			h.U64(uint64(hs.token))
			h.String(hs.owner)
			h.F64(hs.scale)
			h.F64(hs.deadline - t.mono)
		}
	}
}

// HitstopState holds the tokens, owners and deadlines used to replay clock controls.
type HitstopState struct {
	sequence HitstopToken
	slots    [MaxHitstops]hitstopSlot
}

func (t *Time) Hitstops() HitstopState { return HitstopState{t.hitSeq, t.hitstops} }

// OwnerBytes reports the string data retained in addition to the fixed-size state.
func (s *HitstopState) OwnerBytes() int {
	n := 0
	for i := range s.slots {
		n += len(s.slots[i].owner)
	}
	return n
}

// RestoreHitstops restores controls from the start of a recorded frame. A replay
// starting from a new monotonic epoch keeps the remaining lifetime of each token.
func (t *Time) RestoreHitstops(s HitstopState, recordedMono float64) {
	t.hitSeq, t.hitstops = s.sequence, s.slots
	if t.mono != recordedMono {
		for i := range t.hitstops {
			slot := &t.hitstops[i]
			if slot.active {
				slot.deadline = t.mono + (slot.deadline - recordedMono)
			}
		}
	}
}
