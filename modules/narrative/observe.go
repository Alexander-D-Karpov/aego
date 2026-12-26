package narrative

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
)

// Observation contains no callbacks, mutable session references or authorization tokens.
type Observation struct {
	Revision    [32]byte
	OwnerID     ids.NodeID
	Owner, Wait string
	State       dialogue.State
	Offers      []dialogue.Offer
}

func (s *Service) forPlayer(id ids.AssetID, player int) *session {
	if s == nil || s.sc == nil || uint(player) >= uint(len(s.sessions)) {
		return nil
	}
	x := &s.sessions[player]
	if x.asset != id || x.run == nil || !s.sc.IsAlive(x.owner) {
		return nil
	}
	return x
}

// Observe reads the session on its world thread.
func (s *Service) Observe(id ids.AssetID, player int) (Observation, bool) {
	x := s.forPlayer(id, player)
	if x == nil {
		return Observation{}, false
	}
	r := x.run
	o := Observation{OwnerID: s.sc.ID(x.owner), Owner: s.sc.Name(x.owner), Revision: x.graph.Revision(), State: r.Snapshot(), Wait: r.Event()}
	if cmd, arg := r.Command(); cmd != "" {
		o.Wait = cmd + "(" + arg + ")"
	}
	for i := 0; i < r.Count(); i++ {
		offer, _ := r.Offer(i)
		o.Offers = append(o.Offers, offer)
	}
	return o, true
}

func (s *Service) ObserveValue(id ids.AssetID, player int, name string) (aetext.Value, error) {
	if x := s.forPlayer(id, player); x != nil {
		return x.run.Value(name)
	}
	return aetext.Value{}, dialogue.ErrStale
}
