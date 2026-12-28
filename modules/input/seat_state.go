package input

import (
	"encoding/json"

	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
)

// seatState is shared by saves and recordings. Device leases never leave the process.
type seatState struct {
	Mode   string
	Count  int
	Owner  int
	Seats  [MaxPlayers]lp.Seat
	Layout string
	Areas  lp.Viewports
}

func (s *Service) logicalSeats() seatState {
	l := s.lobby
	return seatState{l.mode, s.players, l.owner, l.slots, l.layout, l.manual}
}
func (a seatState) valid(players int) bool {
	if !validMode(a.Mode) || a.Count != players || players < 1 || players > MaxPlayers || a.Owner < -1 || a.Owner >= players {
		return false
	}
	if _, ok := lp.Divide(a.Layout, (1<<players)-1, 1024, 1024, a.Areas); !ok {
		return false
	}
	connected := false
	for p, v := range a.Seats {
		if v.Status != lp.Free && v.Status != lp.Reserved && !v.Connected() {
			return false
		}
		if p >= players && v.Occupied() {
			return false
		}
		if v.Connected() {
			connected = true
		}
		if !v.Actor.IsZero() {
			for _, other := range a.Seats[:p] {
				if v.Actor == other.Actor {
					return false
				}
			}
		}
	}
	if connected {
		return a.Owner >= 0 && a.Seats[a.Owner].Connected()
	}
	return a.Owner == -1
}

func (s *Service) restoreSeats(a seatState) {
	l := s.lobby
	for p, v := range a.Seats[:s.players] {
		if v.Connected() && (!l.slots[p].Connected() || l.device[p] == DeviceNone) {
			v.Status = lp.Reserved
		}
		if !v.Connected() {
			l.device[p], l.generation[p], s.device[p], s.devs[p] = DeviceNone, 0, DeviceNone, 0
		}
		l.slots[p] = v
		l.blocked[p], l.changed[p] = true, true
		s.flushSeat(p)
	}
	l.owner, l.layout, l.manual = a.Owner, a.Layout, a.Areas
	if l.owner < 0 || !l.slots[l.owner].Connected() {
		l.owner = -1
		for p := range s.players {
			if l.slots[p].Connected() {
				l.owner = p
				break
			}
		}
	}
	for dev := range l.choose {
		l.choose[dev] = -1
	}
	s.rebind = rebind{}
}

func (s *Service) KeepSeats() func(lp.Session) {
	if s.lobby == nil {
		return nil
	}
	snapshot := s.logicalSeats()
	device, devs, gen := s.lobby.device, s.devs, s.lobby.generation
	return func(destination lp.Session) {
		a := snapshot
		next, ok := destination.(*Service)
		if !ok || a.Count != next.players || !next.StartLobby(a.Mode) {
			return
		}
		for p := range a.Count {
			a.Seats[p].Actor = next.Seat(p).Actor
			next.device[p] = int8(device[p])
		}
		next.lobby.device, next.devs, next.lobby.generation, next.lobby.slots = device, devs, gen, a.Seats
		next.restoreSeats(a)
	}
}

type seatSection struct{ m *Module }

func (seatSection) Version() int                         { return 1 }
func (seatSection) Migrate(*aetext.Node, int, int) error { return recErr("unsupported seats version") }
func (seatSection) Save(w *engine.World, out *save.Writer) error {
	if s := Of(w); s != nil && s.lobby != nil {
		data, err := json.Marshal(s.logicalSeats())
		if err != nil {
			return err
		}
		out.String("session", string(data))
	}
	return nil
}
func (sec seatSection) read(in *save.Reader) (seatState, error) {
	var a seatState
	if len(in.Node().Fields) == 0 {
		return a, nil
	}
	data := in.String("session", "")
	if len(data) > 4096 || json.Unmarshal([]byte(data), &a) != nil || sec.m.cfg.Lobby != "" && sec.m.cfg.Lobby != "title" && sec.m.cfg.Lobby != a.Mode || !a.valid(sec.m.cfg.Players) {
		return seatState{}, recErr("invalid logical seats for this project")
	}
	return a, nil
}
func (sec seatSection) ValidateSaved(n *aetext.Node) error {
	_, err := sec.read(save.NewReader(n, nil))
	return err
}
func (sec seatSection) Load(w *engine.World, in *save.Reader) error {
	a, err := sec.read(in)
	if err != nil || a.Count == 0 {
		return err
	}
	s := Of(w)
	if s == nil || s.players != a.Count || !s.StartLobby(a.Mode) {
		return recErr("missing local session")
	}
	s.restoreSeats(a)
	return nil
}

func (s *Service) PortalSeats() string {
	if s.lobby == nil {
		return ""
	}
	state := s.logicalSeats()
	for i := range state.Seats {
		state.Seats[i].Actor = ids.NodeID{}
	}
	b, err := json.Marshal(state)
	if err != nil {
		return ""
	}
	return string(b)
}

func (s *Service) RestorePortalSeats(raw string) bool {
	var a seatState
	if len(raw) > 4096 || json.Unmarshal([]byte(raw), &a) != nil || !a.valid(s.players) || !s.StartLobby(a.Mode) {
		return false
	}
	for p := range a.Count {
		a.Seats[p].Actor = s.Seat(p).Actor
	}
	s.restoreSeats(a)
	return true
}
