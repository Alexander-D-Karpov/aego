package clock

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"unicode/utf8"
)

const maxClockOwner = 1024

// Numeric widths are part of the snapshot format, independent of the host word size.
type clockState struct {
	Fixed, MaxFrame               float64
	MaxSteps                      uint32
	Spans                         [DomainCount]Span
	Scale                         float64
	Paused, Barrier               bool
	Pending                       uint8
	Acc, Alpha, Mono              float64
	Frame, Updates, Tick, Dropped uint64
	Clamped, Game, Real           float64
	Planned, Executed             uint32
	Stepped, Limited              bool
	PauseSeq                      PauseToken
	PauseCount                    uint8
	Pauses                        [MaxPauses]PauseToken
	HitSeq                        HitstopToken
}
type stopState struct {
	Token           HitstopToken
	Scale, Deadline float64
	Bytes           uint16
}

func (*Time) SnapshotVersion() uint16 { return 1 }

var errClock = errors.New("invalid clock snapshot")

func validTime(d float64) bool { return d >= 0 && !math.IsInf(d, 0) }
func (s clockState) valid(cfg Config) bool {
	if s.Fixed != cfg.FixedDelta || s.MaxFrame != cfg.MaxFrameDelta || int64(s.MaxSteps) != int64(cfg.MaxFixedSteps) || s.MaxSteps == 0 || !validTime(s.Fixed) || s.Fixed == 0 || !validTime(s.MaxFrame) || s.MaxFrame == 0 {
		return false
	}
	if !(s.Scale >= 0 && s.Scale <= MaxScale && s.Alpha >= 0 && s.Alpha < 1 && s.Acc >= 0 && s.Acc < s.Fixed) || s.Pending > uint8(stepFrame) || s.Executed > s.Planned || s.Planned > s.MaxSteps || s.Updates > s.Frame || s.PauseCount > MaxPauses {
		return false
	}
	if !validTime(s.Mono) || !validTime(s.Clamped) || !validTime(s.Game) || !validTime(s.Real) {
		return false
	}
	for _, v := range s.Spans {
		if !validTime(v.Elapsed) || !validTime(v.Delta) || !(v.Scale >= 0 && v.Scale <= MaxScale) {
			return false
		}
	}
	for i, token := range s.Pauses {
		if i >= int(s.PauseCount) {
			if token != 0 {
				return false
			}
			continue
		}
		if token == 0 || token > s.PauseSeq || i > 0 && token <= s.Pauses[i-1] {
			return false
		}
	}
	return true
}

func (t *Time) SnapshotBytes() ([]byte, error) {
	s := clockState{
		Fixed: t.cfg.FixedDelta, MaxFrame: t.cfg.MaxFrameDelta, MaxSteps: uint32(t.cfg.MaxFixedSteps), Spans: t.spans, Scale: t.scale, Paused: t.paused, Barrier: t.barrier, Pending: uint8(t.pending),
		Acc: t.acc, Alpha: t.alpha, Mono: t.mono, Frame: t.frame, Updates: t.updates, Tick: t.tick, Dropped: t.dropped, Clamped: t.clamped, Game: t.lastGame, Real: t.lastReal,
		Planned: uint32(t.plannedSteps), Executed: uint32(t.executedSteps), Stepped: t.stepStepped, Limited: t.budgetLimited,
		PauseSeq: t.pauses.seq, PauseCount: uint8(t.pauses.count), Pauses: t.pauses.slots, HitSeq: t.hitSeq,
	}
	if !s.valid(t.cfg) {
		return nil, errClock
	}
	var b bytes.Buffer
	if err := binary.Write(&b, binary.LittleEndian, s); err != nil {
		return nil, err
	}
	for _, slot := range t.hitstops {
		var hit stopState
		if slot.active {
			if len(slot.owner) > maxClockOwner || !utf8.ValidString(slot.owner) || !validTime(slot.deadline) || slot.token == 0 {
				return nil, errClock
			}
			hit = stopState{slot.token, slot.scale, slot.deadline, uint16(len(slot.owner))}
		}
		if err := binary.Write(&b, binary.LittleEndian, hit); err != nil {
			return nil, err
		}
		if hit.Bytes != 0 {
			b.WriteString(slot.owner)
		}
	}
	return b.Bytes(), nil
}

func (t *Time) PrepareRestore(data []byte) (func(), error) {
	r := bytes.NewReader(data)
	var s clockState
	if err := binary.Read(r, binary.LittleEndian, &s); err != nil || !s.valid(t.cfg) {
		return nil, errClock
	}
	next := Time{
		cfg: t.cfg, spans: s.Spans, scale: s.Scale, paused: s.Paused, barrier: s.Barrier, pending: step(s.Pending),
		acc: s.Acc, alpha: s.Alpha, mono: s.Mono, frame: s.Frame, updates: s.Updates, tick: s.Tick, dropped: s.Dropped,
		clamped: s.Clamped, lastGame: s.Game, lastReal: s.Real, plannedSteps: int(s.Planned), executedSteps: int(s.Executed), stepStepped: s.Stepped, budgetLimited: s.Limited,
		pauses: PauseState{s.PauseSeq, int(s.PauseCount), s.Pauses}, hitSeq: s.HitSeq,
	}
	for i := range next.hitstops {
		var h stopState
		if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
			return nil, errClock
		}
		if h.Token == 0 {
			if h != (stopState{}) {
				return nil, errClock
			}
			continue
		}
		if h.Token > s.HitSeq || h.Bytes > maxClockOwner || int(h.Bytes) > r.Len() || !(h.Scale >= 0 && h.Scale <= MaxScale) || !validTime(h.Deadline) || h.Deadline < s.Mono {
			return nil, errClock
		}
		for _, prev := range next.hitstops[:i] {
			if prev.token == h.Token {
				return nil, errClock
			}
		}
		start := len(data) - r.Len()
		owner := string(data[start : start+int(h.Bytes)])
		if !utf8.ValidString(owner) {
			return nil, errClock
		}
		r.Seek(int64(h.Bytes), 1)
		next.hitstops[i] = hitstopSlot{token: h.Token, owner: owner, scale: h.Scale, deadline: h.Deadline, active: true}
	}
	if r.Len() != 0 {
		return nil, errClock
	}
	// binary.Read accepts any nonzero byte for true. Require the canonical bytes.
	encoded, err := next.SnapshotBytes()
	if err != nil || !bytes.Equal(encoded, data) {
		return nil, errClock
	}
	return func() { *t = next }, nil
}
