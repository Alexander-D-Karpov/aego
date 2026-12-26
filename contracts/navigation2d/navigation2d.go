// Package navigation2d defines world-space path queries shared by grid and mesh navigators.
package navigation2d

import "go.akarpov.ru/aego/core/mathx"

type PathStatus uint8

const (
	NavIdle PathStatus = iota
	NavQueued
	NavRunning
	NavSuccess
	NavPartial
	NavUnreachable
	NavNeedsStreaming
	NavCancelled
	NavStale
	NavInvalid
)

var statusNames = [...]string{
	"Idle", "Queued", "Running", "Success", "Partial",
	"Unreachable", "NeedsStreaming", "Cancelled", "Stale", "Invalid",
}

func (s PathStatus) String() string {
	if int(s) < len(statusNames) {
		return statusNames[s]
	}
	return "Unknown"
}

type DiagonalPolicy uint8

const (
	DiagNever DiagonalPolicy = iota
	DiagNoCornerCut
	DiagAlways
)

type QueryProfile struct {
	AgentRadius    float32
	Mask           uint32
	AllowPartial   bool
	Diagonal       DiagonalPolicy
	MaxExpansions  int
	SmoothPath     bool
	PreserveWeight bool
}

func DefaultQueryProfile() QueryProfile {
	return QueryProfile{
		AgentRadius:   0.4,
		Mask:          0xFFFFFFFF,
		AllowPartial:  true,
		Diagonal:      DiagNoCornerCut,
		MaxExpansions: 512,
		SmoothPath:    true,
	}
}

type PathResult struct {
	RequestID      uint64
	Generation     uint64
	SourceRevision uint64
	Status         PathStatus
	Reason         string
	Waypoints      []mathx.Vec2
	TotalCost      float32
	Expansions     int
}

type Navigator2D interface {
	Revision() uint64
	QueryPath(start, goal mathx.Vec2, profile QueryProfile, dst []mathx.Vec2) PathResult
}
