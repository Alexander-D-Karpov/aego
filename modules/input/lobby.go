package input

import (
	"math"
	"slices"

	"go.akarpov.ru/aego/contracts/inputactions"
	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	raw "go.akarpov.ru/aego/platform/input"
)

type lobby struct {
	mode          string
	practiceOn    bool
	practiceEpoch uint64
	slots         [MaxPlayers]lp.Seat
	owner         int
	generation    [MaxPlayers]uint64
	device        [MaxPlayers]int
	blocked       [MaxPlayers]bool
	choose        [raw.MaxPads + 1]int
	choosing      [raw.MaxPads]uint64
	changed       [MaxPlayers]bool
	notification  string
	sequence      uint64
	layout        string
	manual        lp.Viewports
}

func validMode(mode string) bool {
	return mode == "mixed" || mode == "mixedTouch" || mode == "pads" || mode == "practice"
}

// practiceFrame sends the second keyboard layout through the normal gamepad path.
func (s *Service) practiceFrame(in *raw.State) *raw.State {
	l := s.lobby
	if in == nil || l == nil || l.mode != "practice" || s.play != nil {
		return in
	}
	if in.KeyPressed(raw.KeyU) || in.PadConnected(raw.MaxPads-1) {
		l.practiceOn = false
	} else if !l.practiceOn && in.KeyPressed(raw.KeyJ) {
		l.practiceOn = true
		l.practiceEpoch++
	}
	if !l.practiceOn {
		return in
	}
	if s.practice == nil {
		s.practice = new(raw.State)
	}
	*s.practice = *in
	s.practice.MapPad(raw.MaxPads-1, l.practiceEpoch, [raw.PadButtonCount]raw.Scancode{
		raw.PadStart: raw.KeyJ, raw.PadA: raw.KeyK, raw.PadB: raw.KeyO,
		raw.PadUp: raw.KeyY, raw.PadDown: raw.KeyN, raw.PadLeft: raw.KeyI, raw.PadRight: raw.KeyM,
	})
	return s.practice
}

func newLobby() *lobby {
	l := &lobby{owner: -1, layout: "shared"}
	for p := range l.slots {
		l.slots[p].Status = lp.Free
		l.device[p] = DeviceNone
	}
	for dev := range l.choose {
		l.choose[dev] = -1
	}
	return l
}

// StartLobby switches a multiplayer project from shared title controls to explicit seat assignment.
func (s *Service) StartLobby(mode string) bool {
	if s.lobby != nil {
		return s.lobby.mode == mode
	}
	if s.players < 2 || !validMode(mode) {
		return false
	}
	s.lobby = newLobby()
	s.lobby.mode = mode
	s.rebind = rebind{}
	for p := range s.players {
		s.flushSeat(p)
		s.devs[p] = 0
		s.device[p] = DeviceNone
		s.lobby.changed[p] = true
	}
	if s.world != nil {
		s.world.SetView(lp.ServiceID, lp.Session(s))
	}
	return true
}
func (s *Service) SessionOwner() int {
	if s.lobby == nil {
		return 0
	}
	return s.lobby.owner
}
func (s *Service) Seat(p int) lp.Seat {
	if p < 0 || p >= s.players {
		return lp.Seat{Status: lp.Free}
	}
	if s.lobby == nil {
		if s.devs[p] != 0 {
			return lp.Seat{Status: lp.Ready}
		}
		return lp.Seat{Status: lp.Free}
	}
	return s.lobby.slots[p]
}
func (s *Service) SeatActor(p int, id ids.NodeID) bool {
	if s.lobby == nil || p < 0 || p >= s.players {
		return false
	}
	if !id.IsZero() {
		for i := range s.players {
			if i != p && s.lobby.slots[i].Actor == id {
				return false
			}
		}
	}
	s.lobby.slots[p].Actor = id
	return true
}
func (s *Service) LobbyNotice() (uint64, string) {
	if s.lobby == nil {
		return 0, ""
	}
	return s.lobby.sequence, s.lobby.notification
}
func (l *lobby) notice(msg string) { l.sequence++; l.notification = msg }
func (s *Service) flushSeat(p int) {
	n := len(s.cfg.Actions)
	for i := range n {
		s.states[p*n+i] = state{blockedBy: -1, pressAt: math.Inf(-1)}
	}
}
func (s *Service) transition(p int, status string) {
	l := s.lobby
	old := l.slots[p].Status
	if status == old {
		return
	}
	l.slots[p].Status = status
	l.slots[p].Epoch++
	l.changed[p] = true
	l.blocked[p] = true
	s.flushSeat(p)
	if !l.slots[p].Connected() {
		l.device[p] = DeviceNone
		s.devs[p] = 0
		s.device[p] = DeviceNone
		l.generation[p] = 0
		if status == lp.Free {
			s.local[p] = nil
			s.sortSeat(p)
		}
	}
	if l.owner < 0 || !l.slots[l.owner].Connected() {
		l.owner = -1
		for q := range s.players {
			if l.slots[q].Connected() {
				l.owner = q
				break
			}
		}
	}
	l.notice(status)
}
func (s *Service) ReadyP(p int, ready bool) bool {
	if s.lobby == nil || !s.Seat(p).Connected() {
		return false
	}
	status := lp.Joined
	if ready {
		status = lp.Ready
	}
	s.transition(p, status)
	return true
}
func (s *Service) LeaveP(p int) bool {
	if s.lobby == nil || !s.Seat(p).Occupied() {
		return false
	}
	s.transition(p, lp.Free)
	return true
}
func (s *Service) acceptSeat(p int) bool {
	return s.lobby.slots[p].Status == lp.Ready && !s.lobby.blocked[p]
}
func (s *Service) available(p, dev int) bool {
	if dev == 0 {
		return s.lobby.mode != "pads" && p == 0
	}
	return p != 0 || s.lobby.mode == "pads"
}
func (s *Service) join(p, dev int, in *raw.State) {
	l := s.lobby
	s.devs[p] = 1 << dev
	s.device[p] = int8(dev)
	l.device[p] = dev
	if dev > 0 {
		l.generation[p] = in.PadGeneration(dev - 1)
	}
	l.choose[dev] = -1
	s.transition(p, lp.Joined)
}
func (s *Service) handleJoin(dev int, in *raw.State) {
	l := s.lobby
	if s.owner(dev) >= 0 {
		return
	}
	if pick := l.choose[dev]; pick >= 0 {
		if l.slots[pick].Status == lp.Reserved || l.slots[pick].Status == lp.Free {
			s.join(pick, dev, in)
			return
		}
		l.choose[dev] = -1
		l.notice("taken")
		return
	}
	free := -1
	for p := range s.players {
		if !s.available(p, dev) {
			continue
		}
		switch l.slots[p].Status {
		case lp.Free:
			if free < 0 {
				free = p
			}
		case lp.Reserved:
			l.choose[dev] = p
			l.notice("confirm")
			return
		}
	}
	if free < 0 {
		l.notice("full")
		return
	}
	s.join(free, dev, in)
}
func (s *Service) RejoinSelection(dev int) int {
	if s.lobby == nil || dev < 0 || dev > raw.MaxPads {
		return -1
	}
	return s.lobby.choose[dev]
}
func (s *Service) chooseSeat(dev, step int) {
	l := s.lobby
	old := l.choose[dev]
	for i := 1; i <= s.players; i++ {
		p := (old + step*i + s.players) % s.players
		if s.available(p, dev) && !l.slots[p].Connected() {
			l.choose[dev] = p
			return
		}
	}
	l.choose[dev] = -1
}
func (s *Service) routeLobby(in *raw.State, router inputactions.Router) {
	l := s.lobby
	_, touch, cancelled := in.Pointer()
	// Shared taps belong to the playing crew as soon as a seat is ready.
	touchJoin := l.mode == "mixedTouch" && touch && !cancelled && in.ButtonPressed(raw.MouseLeft)
	if touchJoin {
		for p := range s.players {
			if l.slots[p].Status == lp.Ready {
				touchJoin = false
				break
			}
		}
	}
	for p := range s.players {
		seat, dev := l.slots[p], l.device[p]
		if !seat.Connected() {
			continue
		}
		if dev > 0 && (!in.PadConnected(dev-1) || in.PadGeneration(dev-1) != l.generation[p]) {
			s.transition(p, lp.Reserved)
			continue
		}
		if s.clock.Barrier {
			continue
		}
		if l.blocked[p] {
			if dev == 0 {
				l.blocked[p] = in.KeyDown(raw.KeyEnter) || in.KeyDown(raw.KeySpace) || l.mode == "mixedTouch" && touch && in.ButtonDown(raw.MouseLeft) && !in.ButtonPressed(raw.MouseLeft)
			} else {
				l.blocked[p] = in.PadDown(dev-1, raw.PadStart) || in.PadDown(dev-1, raw.PadA)
			}
			if l.blocked[p] {
				continue
			}
		}
		if seat.Status == lp.Joined && (dev == 0 && (in.KeyPressed(raw.KeySpace) || touchJoin) || dev > 0 && in.PadPressed(dev-1, raw.PadA)) {
			s.ReadyP(p, true)
		}
	}
	if !s.clock.Barrier {
		var pending [raw.MaxPads + 1]int
		n := 0
		if l.mode != "pads" && (in.KeyPressed(raw.KeyEnter) || touchJoin) && s.owner(0) < 0 {
			pending[n] = 0
			n++
		}
		for i := range raw.MaxPads {
			dev := i + 1
			if l.choosing[i] != in.PadGeneration(i) {
				l.choose[dev] = -1
				l.choosing[i] = in.PadGeneration(i)
			}
			if !in.PadConnected(i) {
				l.choose[dev] = -1
				continue
			}
			if s.owner(dev) >= 0 {
				continue
			}
			if l.choose[dev] >= 0 {
				switch {
				case in.PadPressed(i, raw.PadB):
					l.choose[dev] = -1
					continue
				case in.PadPressed(i, raw.PadLeft):
					s.chooseSeat(dev, -1)
				case in.PadPressed(i, raw.PadRight):
					s.chooseSeat(dev, 1)
				}
			}
			if in.PadPressed(i, raw.PadStart) {
				pending[n] = dev
				n++
			}
		}
		// Stable insertion by edge sequence, then by device slot for injected simultaneous input.
		for i := 1; i < n; i++ {
			for j := i; j > 0 && joinOrder(in, pending[j]) < joinOrder(in, pending[j-1]); j-- {
				pending[j-1], pending[j] = pending[j], pending[j-1]
			}
		}
		for _, dev := range pending[:n] {
			s.handleJoin(dev, in)
		}
	}
	if menu, ok := s.menu.(lp.OwnerMenu); ok {
		menu.SetOwner(l.owner)
	}
	for p := range s.players {
		if !l.changed[p] {
			continue
		}
		if u, ok := router.(lp.Router); ok {
			u.SeatChanged(p, l.slots[p], l.owner)
		}
		l.changed[p] = false
	}
}
func (s *Service) SetContextsP(p int, names ...string) bool {
	if p < 0 || p >= s.players || len(names) > len(s.ctxs) {
		return false
	}
	next := make([]int, 0, len(names))
	for _, name := range names {
		ci, ok := s.ctxs[name]
		if !ok || slices.Contains(next, ci) {
			return false
		}
		next = append(next, ci)
	}
	for _, ci := range s.local[p] {
		if s.cfg.Contexts[ci].Release && !slices.Contains(next, ci) {
			for _, ai := range s.ctxActs[ci] {
				s.states[p*len(s.cfg.Actions)+ai].release = true
			}
		}
	}
	s.local[p] = next
	s.sortSeat(p)
	return true
}
func (s *Service) sortSeat(p int) {
	if len(s.local[p]) == 0 {
		s.effective[p] = nil
		return
	}
	row := s.effective[p][:0]
	for i := len(s.local[p]) - 1; i >= 0; i-- {
		row = append(row, s.local[p][i])
	}
	for _, ci := range s.order {
		if !slices.Contains(row, ci) {
			row = append(row, ci)
		}
	}
	slices.SortStableFunc(row, func(a, b int) int { return s.cfg.Contexts[b].Priority - s.cfg.Contexts[a].Priority })
	s.effective[p] = row
}
func (s *Service) contextOrder(p int) []int {
	if len(s.local[p]) > 0 {
		return s.effective[p]
	}
	return s.order
}

func (s *Service) Layout() string {
	if s.lobby == nil {
		return "shared"
	}
	return s.lobby.layout
}
func (s *Service) SetLayout(mode string, areas lp.Viewports) bool {
	if s.lobby == nil {
		return false
	}
	if _, ok := lp.Divide(mode, (1<<s.players)-1, 1024, 1024, areas); !ok {
		return false
	}
	s.lobby.layout, s.lobby.manual = mode, areas
	return true
}
func (s *Service) Output(player, width, height int) mathx.Rect {
	if s.lobby == nil || player < 0 || player >= s.players {
		return mathx.Rect{}
	}
	var mask uint8
	for i := range s.players {
		if s.lobby.slots[i].Occupied() {
			mask |= 1 << i
		}
	}
	out, ok := lp.Divide(s.lobby.layout, mask, width, height, s.lobby.manual)
	if !ok {
		out, _ = lp.Divide("auto", mask, width, height, lp.Viewports{})
	}
	return out[player]
}

func joinOrder(in *raw.State, dev int) uint16 {
	if dev == 0 {
		return in.KeyPressOrder(raw.KeyEnter)
	}
	return in.PadPressOrder(dev-1, raw.PadStart)
}
