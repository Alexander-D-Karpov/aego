package input

import (
	"encoding/base64"
	"encoding/json"

	"go.akarpov.ru/aego/contracts/inputactions"
	lp "go.akarpov.ru/aego/contracts/localplay"
)

const seatHeader = "aeinput 4"

type seatChange struct {
	Step  uint32
	State seatState
}
type seatTrack struct {
	frames, ticks       []seatChange
	frameNext, tickNext int
}

func (r *Recording) recordSeats(s *Service, step uint32, fixed bool) {
	if s.lobby == nil || r.overflow {
		return
	}
	list := &r.seats.frames
	if fixed {
		list = &r.seats.ticks
	}
	v := s.logicalSeats()
	if n := len(*list); n > 0 && (*list)[n-1].State == v {
		return
	}
	if len(r.seats.ticks)+len(r.seats.frames) >= 8192 {
		r.overflow = true
		return
	}
	*list = append(*list, seatChange{step, v})
}

func appendSeats(out []byte, kind byte, rows []seatChange) []byte {
	for _, row := range rows {
		data, err := json.Marshal(row)
		if err != nil {
			return nil
		}
		out = append(out, kind, ' ')
		out = base64.RawStdEncoding.AppendEncode(out, data)
		out = append(out, '\n')
	}
	return out
}
func (r *Recording) decodeSeat(kind, payload string) error {
	if len(payload) > 8192 || len(r.seats.frames)+len(r.seats.ticks) >= 8192 {
		return recErr("seat track too long")
	}
	data, err := base64.RawStdEncoding.DecodeString(payload)
	var row seatChange
	if err != nil || json.Unmarshal(data, &row) != nil || !row.State.valid(r.players) {
		return recErr("invalid seat record")
	}
	list := &r.seats.frames
	if kind == "j" {
		list = &r.seats.ticks
	}
	n := len(*list)
	if row.Step == 0 || n > 0 && (row.Step <= (*list)[n-1].Step || row.State.Mode != (*list)[n-1].State.Mode) {
		return recErr("out of order seat record")
	}
	*list = append(*list, row)
	return nil
}

// Frame and fixed tracks advance independently when playback uses a different render rate.
func (s *Service) replaySeats(rows []seatChange, cursor *int, step uint32, router inputactions.Router) {
	if len(rows) == 0 {
		return
	}
	for *cursor < len(rows) && rows[*cursor].Step <= step {
		(*cursor)++
	}
	if *cursor == 0 {
		return
	}
	a := rows[*cursor-1].State
	if !s.StartLobby(a.Mode) {
		return
	}
	l := s.lobby
	prior := l.slots
	l.slots, l.owner, l.layout, l.manual = a.Seats, a.Owner, a.Layout, a.Areas
	if ui, ok := router.(lp.Router); ok {
		for p := range s.players {
			if prior[p] != l.slots[p] {
				ui.SeatChanged(p, l.slots[p], l.owner)
			}
		}
	}
}
