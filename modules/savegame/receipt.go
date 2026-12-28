package savegame

import (
	"math"
	"strconv"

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
	id, err := s.world.External("save.write/"+slot, s.reserveWrite)
	if err != nil {
		return 0, err
	}
	r := request{kind: reqSave, slot: slot}
	if !s.world.Replaying() {
		r.ticket = id
	}
	s.reqs = append(s.reqs, r)
	return id, nil
}
func (s *Service) reserveWrite() (int64, error) {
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
	states := [...]string{"expired", "pending", "saved", "cancelled", "failed"}
	index, err := s.world.External("save.status/"+strconv.FormatInt(id, 10), func() (int64, error) {
		if r := s.receipt(id); r != nil {
			for i, state := range states {
				if state == r.state {
					return int64(i), nil
				}
			}
		}
		return 0, nil
	})
	if err != nil || index < 0 || index >= int64(len(states)) {
		return "expired"
	}
	return states[index]
}
