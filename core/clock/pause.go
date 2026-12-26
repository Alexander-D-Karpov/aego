package clock

import "go.akarpov.ru/aego/core/rewind"

// PauseToken identifies one independent reason to pause a world.
type PauseToken uint64

const MaxPauses = 64

type PauseState struct {
	seq   PauseToken
	count int
	slots [MaxPauses]PauseToken
}

// AcquirePause takes effect at the next Begin. A zero token means the owner budget is full.
func (t *Time) AcquirePause() PauseToken {
	s := &t.pauses
	if s.count == len(s.slots) {
		return 0
	}
	s.seq++
	if s.seq == 0 {
		s.seq++
	}
	s.slots[s.count] = s.seq
	s.count++
	return s.seq
}

func (t *Time) ReleasePause(token PauseToken) bool {
	if token == 0 {
		return false
	}
	s := &t.pauses
	for i, v := range s.slots[:s.count] {
		if token != v {
			continue
		}
		copy(s.slots[i:], s.slots[i+1:s.count])
		s.count--
		s.slots[s.count] = 0
		if !t.Paused() {
			t.pending = stepNone
		}
		return true
	}
	return false
}

func (t *Time) Pauses() PauseState         { return t.pauses }
func (t *Time) RestorePauses(s PauseState) { t.pauses = s }
func (t *Time) PauseCount() int            { return t.pauses.count }
func (t *Time) ManualPaused() bool         { return t.paused }

func (s *PauseState) hash(h *rewind.Hasher) {
	if s.seq == 0 {
		return
	}
	h.String("pause.tokens")
	h.U64(uint64(s.seq))
	h.Int(s.count)
	for _, v := range s.slots[:s.count] {
		h.U64(uint64(v))
	}
}
