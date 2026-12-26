package savegame

import (
	"math"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/modules/savegame/save"
)

type writeReceipt struct {
	id    int64
	state string
}

// RequestWrite tracks a single write even when the slot already contains an older save.
func (s *Service) RequestWrite(slot string) (int64, error) {
	if !save.ValidSlot(slot) {
		return 0, badSlot(slot)
	}
	var candidate *writeReceipt
	for i := range s.writes {
		w := &s.writes[i]
		if w.state != "pending" && (candidate == nil || w.id < candidate.id) {
			candidate = w
		}
	}
	if candidate == nil || s.m.writeID == math.MaxInt64 {
		return 0, errs.New(errs.VFSIO, "no free save write tickets")
	}
	s.m.writeID++
	*candidate = writeReceipt{id: s.m.writeID, state: "pending"}
	s.reqs = append(s.reqs, request{kind: reqSave, slot: slot, ticket: candidate.id})
	return candidate.id, nil
}

func (s *Service) receipt(id int64) *writeReceipt {
	if id > 0 {
		for i := range s.writes {
			if s.writes[i].id == id {
				return &s.writes[i]
			}
		}
	}
	return nil
}

func (s *Service) completeWrite(id int64, state string) {
	if r := s.receipt(id); r != nil && r.state == "pending" {
		r.state = state
	}
}

// WriteStatus reports a session-local I/O result. A seek invalidates earlier tickets.
func (s *Service) WriteStatus(id int64) string {
	if r := s.receipt(id); r != nil {
		return r.state
	}
	return "expired"
}
