package input

import (
	"unsafe"

	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/rewind"
	raw "go.akarpov.ru/aego/platform/input"
)

var _ rewind.Keyframer = (*Service)(nil)

type inputKey struct {
	local               [MaxPlayers][]int
	lobby               *lobby
	states              []state
	stack               []int
	order               []int
	inj                 []injection
	devs                [MaxPlayers]uint8
	device              [MaxPlayers]int8
	padsOn              [raw.MaxPads]bool
	rebind              rebind
	clock               Clock
	frame               uint64
	next                int
	fixedNext           int
	commandNext         int
	seatFrame, seatTick int
	playTick            uint32
	changed             bool
	fixed               bool
	barrier             bool
}

func (k *inputKey) Size() int {
	extra := 0
	for _, a := range k.local {
		extra += len(a) * int(unsafe.Sizeof(int(0)))
	}
	if k.lobby != nil {
		extra += int(unsafe.Sizeof(*k.lobby))
	}
	return extra + int(unsafe.Sizeof(*k)) + len(k.states)*int(unsafe.Sizeof(state{})) + 8*(len(k.stack)+len(k.order)) +
		len(k.inj)*int(unsafe.Sizeof(injection{}))
}

func (s *Service) Capture(reuse rewind.Key) rewind.Key {
	k, _ := reuse.(*inputKey)
	if k == nil {
		k = &inputKey{}
	}
	for p := range s.local {
		k.local[p] = append(k.local[p][:0], s.local[p]...)
	}
	if s.lobby != nil {
		if k.lobby == nil {
			k.lobby = &lobby{}
		}
		*k.lobby = *s.lobby
	} else {
		k.lobby = nil
	}
	k.states = append(k.states[:0], s.states...)
	k.stack = append(k.stack[:0], s.stack...)
	k.order = append(k.order[:0], s.order...)
	k.inj = append(k.inj[:0], s.inj...)
	k.devs, k.device, k.padsOn = s.devs, s.device, s.padsOn
	k.rebind, k.clock, k.frame = s.rebind, s.clock, s.frame
	k.changed, k.fixed, k.barrier = s.changed, s.fixed, s.barrier
	k.next, k.fixedNext, k.playTick, k.commandNext = 0, 0, 0, 0
	if s.play != nil {
		k.next = s.play.next
		k.commandNext = s.play.commandNext
		k.seatFrame, k.seatTick = s.play.seats.frameNext, s.play.seats.tickNext
		k.fixedNext, k.playTick = s.play.fixedNext, s.play.tick
	}
	return k
}

func (s *Service) restoreLobby(source *lobby) {
	if source != nil {
		if s.lobby == nil {
			s.lobby = newLobby()
			if s.world != nil {
				s.world.SetView(lp.ServiceID, lp.Session(s))
			}
		}
		*s.lobby = *source
	} else if s.lobby != nil {
		s.lobby = nil
		if s.world != nil {
			s.world.RemoveService(lp.ServiceID)
		}
	}
}
func (s *Service) Restore(key rewind.Key) {
	k := key.(*inputKey)
	s.states = append(s.states[:0], k.states...)
	s.stack = append(s.stack[:0], k.stack...)
	s.order = append(s.order[:0], k.order...)
	for p := range k.local {
		s.local[p] = append(s.local[p][:0], k.local[p]...)
		s.sortSeat(p)
	}
	s.restoreLobby(k.lobby)
	s.inj = append(s.inj[:0], k.inj...)
	s.devs, s.device, s.padsOn = k.devs, k.device, k.padsOn
	s.rebind, s.clock, s.frame = k.rebind, k.clock, k.frame
	s.changed, s.fixed, s.barrier = k.changed, k.fixed, k.barrier
	s.rec = nil
	if s.play != nil {
		s.play.next = k.next
		s.play.commandNext = k.commandNext
		s.play.seats.frameNext, s.play.seats.tickNext = k.seatFrame, k.seatTick
		s.play.fixedNext, s.play.tick = k.fixedNext, k.playTick
	}
}

func hashVec(h *rewind.Hasher, x, y float32) {
	h.F32(x)
	h.F32(y)
}

func (s *Service) Hash(h *rewind.Hasher) {
	h.String("input")
	h.Int(len(s.states))
	for i := range s.states {
		st := &s.states[i]
		hashVec(h, st.value.X, st.value.Y)
		hashVec(h, st.fValue.X, st.fValue.Y)
		hashVec(h, st.injVal.X, st.injVal.Y)
		for _, b := range [...]bool{st.down, st.pressed, st.released, st.fDown, st.fPressed, st.fReleased, st.consumed, st.fConsumed,
			st.active, st.release, st.rawPrev, st.latch, st.bufLive, st.inj} {
			h.Bool(b)
		}
		h.U32(uint32(st.pend[0]) | uint32(st.pend[1])<<8 | uint32(st.pend[2])<<16 | uint32(st.pend[3])<<24)
		h.U32(uint32(st.npend))
		h.I64(int64(st.blockedBy))
		h.I64(int64(st.via))
		h.I64(int64(st.why))
		h.U64(st.visit)
		h.F64(st.heldFor)
		h.F64(st.pressAt)
		h.F64(st.bufAt)
	}
	h.Int(len(s.stack))
	for _, c := range s.stack {
		h.Int(c)
	}
	if l := s.lobby; l != nil {
		h.Int(l.owner)
		h.String(l.layout)
		h.String(l.mode)
		for p := range s.players {
			a := l.slots[p]
			h.String(a.Status)
			h.U64(a.Epoch)
			h.String(a.Actor.String())
			h.Bool(l.blocked[p])
			r := l.manual[p]
			hashVec(h, r.X, r.Y)
			hashVec(h, r.W, r.H)
		}
	}
	for p := range s.devs {
		if len(s.local[p]) > 0 {
			h.String("local")
			h.Int(p)
			h.Int(len(s.local[p]))
			for _, ci := range s.local[p] {
				h.Int(ci)
			}
		}
		if s.lobby == nil {
			h.U32(uint32(s.devs[p]))
			h.I64(int64(s.device[p]))
		}
	}
	if s.lobby == nil {
		for _, on := range s.padsOn {
			h.Bool(on)
		}
	}
	h.Int(len(s.inj))
	for _, x := range s.inj {
		h.U64(x.tick)
		h.Int(x.player)
		h.Int(x.action)
		hashVec(h, x.value.X, x.value.Y)
	}
	h.U64(s.frame)
	h.Bool(s.changed)
	h.Bool(s.fixed)
	h.Bool(s.barrier)
}
