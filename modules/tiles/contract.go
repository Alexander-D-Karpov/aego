package tiles

import "go.akarpov.ru/aego/contracts/navigation2d"

// The tile grid and mesh implement the shared navigation contract.
type (
	PathStatus     = navigation2d.PathStatus
	DiagonalPolicy = navigation2d.DiagonalPolicy
	QueryProfile   = navigation2d.QueryProfile
	PathResult     = navigation2d.PathResult
	Navigator2D    = navigation2d.Navigator2D
)

const (
	NavIdle           = navigation2d.NavIdle
	NavQueued         = navigation2d.NavQueued
	NavRunning        = navigation2d.NavRunning
	NavSuccess        = navigation2d.NavSuccess
	NavPartial        = navigation2d.NavPartial
	NavUnreachable    = navigation2d.NavUnreachable
	NavNeedsStreaming = navigation2d.NavNeedsStreaming
	NavCancelled      = navigation2d.NavCancelled
	NavStale          = navigation2d.NavStale
	NavInvalid        = navigation2d.NavInvalid
	DiagNever         = navigation2d.DiagNever
	DiagNoCornerCut   = navigation2d.DiagNoCornerCut
	DiagAlways        = navigation2d.DiagAlways
)

func DefaultQueryProfile() QueryProfile { return navigation2d.DefaultQueryProfile() }
