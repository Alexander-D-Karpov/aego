package audio

import (
	"unsafe"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/core/rng"
)

var _ rewind.Keyframer = (*Service)(nil)

type audioKey struct {
	music        *musicState
	mode         string
	primary      int
	cool         []coolEntry
	zones        []zoneState
	fades, exits [busCount]float32
	rng          rng.Source
	time         float64
	seq          uint64
	ready        bool
}

func (k *audioKey) Size() int {
	extra := 0
	if k.music != nil {
		extra = int(unsafe.Sizeof(*k.music)) + len(k.music.Enabled)*int(unsafe.Sizeof(""))
	}
	return extra + int(unsafe.Sizeof(*k)) + len(k.cool)*int(unsafe.Sizeof(coolEntry{})) + len(k.zones)*int(unsafe.Sizeof(zoneState{}))
}

func (s *Service) Capture(reuse rewind.Key) rewind.Key {
	k, _ := reuse.(*audioKey)
	if k == nil {
		k = &audioKey{}
	}
	k.music = s.musicState()
	k.cool = append(k.cool[:0], s.cool...)
	k.zones = append(k.zones[:0], s.zones...)
	k.mode, k.primary = s.local.mode, s.local.primary
	k.fades, k.exits = s.fades, s.exits
	k.rng = *s.rng
	k.time, k.seq, k.ready = s.time, s.seq, s.ready
	return k
}

func (s *Service) Restore(key rewind.Key) {
	k := key.(*audioKey)
	s.pruneMix(true)
	s.restoreRooms()
	s.drop(true, 0)
	if k.music != nil {
		if err := s.restoreMusic(k.music); err != nil {
			s.m.warnAsset(k.music.ID, err)
		}
	}
	s.cool = append(s.cool[:0], k.cool...)
	s.zones = append(s.zones[:0], k.zones...)
	s.local = listeners{mode: k.mode, primary: k.primary}
	s.fades, s.exits = k.fades, k.exits
	*s.rng = k.rng
	s.time, s.seq, s.ready = k.time, k.seq, k.ready
	for b := range s.worldG {
		s.worldG[b] = -1
	}
}

func (s *Service) Hash(h *rewind.Hasher) {
	h.String("audio")
	h.Bool(s.ready)
	h.Int(len(s.cool))
	for _, c := range s.cool {
		h.U64(c.id.Hi)
		h.U64(c.id.Lo)
		h.F64(c.until)
	}
	h.Int(len(s.zones))
	for _, z := range s.zones {
		h.U32(z.node.Index)
		h.U32(z.node.Gen)
		h.Bool(z.inside)
		h.U64(z.seq)
	}
	h.U64(s.seq)
}
