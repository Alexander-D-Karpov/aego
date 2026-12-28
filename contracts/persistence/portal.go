package persistence

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
)

// PortalArrival identifies the source portal independently of the destination scene instance.
type PortalArrival struct {
	Portal                      ids.NodeID
	Target                      ids.AssetID
	Instance, Spawn, Transition string
	Seats                       string
}

// LoopPosition is a logical playback offset in seconds, independent of device and voice handles.
type LoopPosition struct {
	Clip    ids.AssetID
	Seconds float64
}

type ReplayMusic interface {
	LoopPosition() LoopPosition
	ResumeLoop(LoopPosition) error
}

const ArrivalID = "portal.arrival"

type ArrivalReceiver interface{ Arrive(PortalArrival) error }

// RecordedPortalHost accepts immutable arrival data. The optional local function carries controller leases only.
type RecordedPortalHost interface {
	LoadArrival(PortalArrival, func(*engine.World)) error
}
