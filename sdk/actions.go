package sdk

import (
	"aego/contracts/inputactions"
	"aego/contracts/localplay"
	"aego/engine"
	"aego/modules/input"
)

type (
	PlayerSeat     = localplay.Seat
	PlayerAreas    = localplay.Viewports
	InputActions   = input.Service
	InputConfig    = input.Config
	InputRecord    = input.RecordMeta
	InputActionSet = inputactions.Set
	InputAction    = inputactions.Action
	InputContext   = inputactions.Context
)

const (
	MaxSeats     = localplay.MaxSeats
	SeatFree     = localplay.Free
	SeatJoined   = localplay.Joined
	SeatReady    = localplay.Ready
	SeatReserved = localplay.Reserved
)

func Actions(w *engine.World) *InputActions {
	return input.Of(w)
}

func (r *Registry) ProvideInputActions(s InputActionSet) {
	r.r.Provide(inputactions.Kind, s)
}

func ProvideInputActions(r *Registry, s InputActionSet) {
	r.ProvideInputActions(s)
}
