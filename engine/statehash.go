package engine

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/rewind"
)

const StateHashVersion = 2

// StateSection separates engine fields from service IDs, including services with no hash.
type StateSection struct {
	Kind    string
	ID      string
	Covered bool
	Sum     [32]byte
}

// StateDigest reuses dst. The caller owns both the hash scratch space and the result.
func (w *World) StateDigest(h *rewind.Hasher, dst []StateSection) ([32]byte, []StateSection) {
	dst = dst[:0]
	h.Reset()
	cfg := w.Time.Config()
	h.F64(cfg.FixedDelta)
	h.F64(cfg.MaxFrameDelta)
	h.Int(cfg.MaxFixedSteps)
	w.Time.Hash(h)
	dst = append(dst, StateSection{Kind: "clock", Covered: true, Sum: h.Sum()})
	h.Reset()
	h.Bool(w.Random != nil)
	if w.Random != nil {
		h.U64(w.Random.Seed())
		h.U64(w.Random.State())
	}
	dst = append(dst, StateSection{Kind: "rng", Covered: true, Sum: h.Sum()})
	w.EachOwner(func(id string, v any) {
		k, ok := rewind.Of(v)
		s := StateSection{Kind: "owner", ID: id, Covered: ok}
		if ok {
			h.Reset()
			k.Hash(h)
			s.Sum = h.Sum()
		}
		dst = append(dst, s)
	})
	slices.SortFunc(dst[2:], func(a, b StateSection) int { return strings.Compare(a.ID, b.ID) })
	h.Reset()
	h.String("aego.world")
	h.Int(StateHashVersion)
	h.Int(len(dst))
	for i := range dst {
		s := &dst[i]
		h.String(s.Kind)
		h.String(s.ID)
		h.Bool(s.Covered)
		h.Bytes(s.Sum[:])
	}
	return h.Sum(), dst
}
