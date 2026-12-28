// Package localplay describes logical seats shared by input, cameras, game UI and sound.
package localplay

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

const (
	MaxSeats  = 4
	ServiceID = "localplay.session"
	HandoffID = "localplay.handoff"
	Free      = "free"
	Joined    = "joined"
	Ready     = "ready"
	Reserved  = "reserved"
)

type Seat struct {
	Status string
	Epoch  uint64
	Actor  ids.NodeID
}

func (s Seat) Connected() bool { return s.Status == Joined || s.Status == Ready }
func (s Seat) Occupied() bool  { return s.Connected() || s.Status == Reserved }

type Session interface {
	Players() int
	Seat(player int) Seat
	SessionOwner() int
	Layout() string
	Output(player, width, height int) mathx.Rect
}
type Router interface {
	SeatChanged(player int, seat Seat, owner int)
}
type OwnerMenu interface{ SetOwner(player int) }

// Handoff transfers live controller leases only during an in-process scene change.
type Handoff interface{ KeepSeats() func(Session) }

// SeatTransfer carries logical seats across worlds without exporting device handles.
type SeatTransfer interface {
	PortalSeats() string
	RestorePortalSeats(string) bool
}
