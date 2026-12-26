package tiles

import (
	"go.akarpov.ru/aego/contracts/motion2d"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

type AgentEvent uint8

const (
	AgentEventNone AgentEvent = iota
	AgentEventArrived
	AgentEventBlocked
	AgentEventFailed
)

type NeighborAgent struct {
	Position mathx.Vec2
	Velocity mathx.Vec2
	Radius   float32
}

type NavAgent2D struct {
	Speed            float32      `aego:"speed,min=0"`
	ArrivalDistance  float32      `aego:"arrivalDistance,min=0.01"`
	RepathThreshold  float32      `aego:"repathThreshold,min=0.1"`
	RepathInterval   int32        `aego:"repathInterval,min=1"`
	Radius           float32      `aego:"radius,min=0.05"`
	AvoidanceEnabled bool         `aego:"avoidanceEnabled"`
	MaxNeighbors     int32        `aego:"maxNeighbors,min=1,max=16"`
	BlockedTimeout   float32      `aego:"blockedTimeout,min=0.1"`
	DirectTransform  bool         `aego:"directTransform"`
	PatrolOffset     mathx.Vec2   `aego:"patrolOffset,omitempty"`
	Profile          QueryProfile `aego:"-"`

	gridQuery       *NavGridQuery
	meshQuery       *NavMeshQuery
	querySequence   uint64
	waitingForGrid  bool
	patrolOrigin    mathx.Vec2
	patrolStarted   bool
	manualGoal      bool
	patrolReturning bool
	target          mathx.Vec2
	lastRepathGoal  mathx.Vec2
	hasTarget       bool
	status          PathStatus
	lastEvent       AgentEvent
	waypoints       []mathx.Vec2
	wpIndex         int
	sourceRev       uint64
	lastRepathTick  uint64
	stuckTime       float32
	lastPos         mathx.Vec2
	velocity        mathx.Vec2
}

func DefaultNavAgent2D() NavAgent2D {
	return NavAgent2D{
		Speed:            4.0,
		ArrivalDistance:  0.2,
		RepathThreshold:  0.5,
		RepathInterval:   15,
		Radius:           0.4,
		AvoidanceEnabled: true,
		MaxNeighbors:     6,
		BlockedTimeout:   1.5,
		Profile:          DefaultQueryProfile(),
	}
}

func (a *NavAgent2D) Status() PathStatus      { return a.status }
func (a *NavAgent2D) LastEvent() AgentEvent   { return a.lastEvent }
func (a *NavAgent2D) Waypoints() []mathx.Vec2 { return a.waypoints }
func (a *NavAgent2D) CurrentWaypoint() int    { return a.wpIndex }
func (a *NavAgent2D) Velocity() mathx.Vec2    { return a.velocity }

func (a *NavAgent2D) MoveTo(goal mathx.Vec2) {
	a.manualGoal = true
	a.requestGoal(goal)
}

func (a *NavAgent2D) requestGoal(goal mathx.Vec2) {
	a.target = goal
	if !a.hasTarget {
		a.hasTarget = true
		a.status = NavQueued
		a.lastEvent = AgentEventNone
		a.stuckTime = 0
	}
}

func (a *NavAgent2D) Stop(node scene.NodeHandle, motion motion2d.Receiver) {
	a.manualGoal = true
	a.finishPath(node, motion)
}

func (a *NavAgent2D) finishPath(node scene.NodeHandle, motion motion2d.Receiver) {
	a.hasTarget = false
	a.gridQuery, a.meshQuery = nil, nil
	a.waitingForGrid = false
	a.status = NavIdle
	a.lastEvent = AgentEventNone
	a.clearPath(node, motion)
}

func (a *NavAgent2D) clearPath(node scene.NodeHandle, motion motion2d.Receiver) {
	a.waypoints = a.waypoints[:0]
	a.wpIndex = 0
	a.velocity = mathx.Vec2{}
	if ir, ok := motion.(motion2d.IntentReceiver); ok && !node.IsZero() {
		ir.ClearMoveIntent(node)
	}
}

func (a *NavAgent2D) Cancel(node scene.NodeHandle, motion motion2d.Receiver) {
	a.Stop(node, motion)
	a.status = NavCancelled
}

// StepFixed advances the agent, invalidates stale paths and sends overshoot-limited velocity through motion2d.IntentReceiver.
func (a *NavAgent2D) StepFixed(
	sc *scene.Scene,
	node scene.NodeHandle,
	pos mathx.Vec2,
	dt float32,
	tick uint64,
	nav Navigator2D,
	motion motion2d.Receiver,
	neighbors []NeighborAgent,
) AgentEvent {
	if dt <= 0 {
		return AgentEventNone
	}
	if nav == nil {
		a.gridQuery, a.meshQuery = nil, nil
		if a.hasTarget && !a.waitingForGrid {
			a.clearPath(node, motion)
			a.lastEvent = AgentEventNone
			a.status = NavNeedsStreaming
			a.waitingForGrid = true
			a.stuckTime = 0
		}
		return AgentEventNone
	}
	if a.waitingForGrid {
		a.waitingForGrid = false
		a.status = NavQueued
	}
	if !a.hasTarget && !a.manualGoal && a.PatrolOffset != (mathx.Vec2{}) {
		if !a.patrolStarted && a.status == NavIdle {
			a.patrolOrigin = pos
			a.patrolStarted = true
			a.requestGoal(pos.Add(a.PatrolOffset))
		} else if a.lastEvent == AgentEventArrived {
			goal := a.patrolOrigin
			if a.patrolReturning {
				goal = goal.Add(a.PatrolOffset)
			}
			// Overlapping arrival radii can put both endpoints within reach. Starting a return leg here would emit Arrived every fixed tick.
			if goal.Sub(pos).Len() > a.ArrivalDistance {
				a.patrolReturning = !a.patrolReturning
				a.requestGoal(goal)
			}
		}
	}
	a.lastEvent = AgentEventNone
	if !a.hasTarget {
		return AgentEventNone
	}

	toGoal := a.target.Sub(pos)
	if toGoal.Len() <= a.ArrivalDistance {
		a.finishPath(node, motion)
		a.status = NavSuccess
		a.lastEvent = AgentEventArrived
		return AgentEventArrived
	}

	// Invalidate paths when the navigation source changes.
	if (a.status == NavSuccess || a.status == NavPartial || a.status == NavRunning || a.status == NavNeedsStreaming) && a.sourceRev != nav.Revision() {
		a.status = NavStale
	}

	interval := uint64(max(a.RepathInterval, 1))
	goalShift := a.target.Sub(a.lastRepathGoal).Len()
	atOldGoal := pos.Sub(a.lastRepathGoal).Len() <= a.ArrivalDistance
	retarget := goalShift > 0 && (goalShift >= a.RepathThreshold || atOldGoal)
	needRepath := a.status == NavQueued || a.status == NavStale || a.meshQuery != nil || a.gridQuery != nil ||
		(tick-a.lastRepathTick >= interval && (retarget || a.status == NavRunning))

	if needRepath {
		prof := a.Profile
		prof.AgentRadius = a.Radius
		res := nav.QueryPath(pos, a.target, prof, a.waypoints[:0])
		a.lastRepathTick = tick
		a.lastRepathGoal = a.target
		a.sourceRev = res.SourceRevision
		a.status = res.Status
		if res.Status == NavSuccess || res.Status == NavPartial {
			a.waypoints = res.Waypoints
			a.wpIndex = 0
			// Skip initial waypoint if it is already behind or at current position
			if len(a.waypoints) > 1 && a.waypoints[0].Sub(pos).Len() <= a.ArrivalDistance {
				a.wpIndex = 1
			}
		} else {
			a.clearPath(node, motion)
			if res.Status == NavUnreachable || res.Status == NavInvalid {
				a.hasTarget = false
				a.lastEvent = AgentEventFailed
				return AgentEventFailed
			}
			return AgentEventNone
		}
	}

	if a.wpIndex >= len(a.waypoints) {
		return AgentEventNone
	}
	if a.status == NavPartial && a.wpIndex == len(a.waypoints)-1 &&
		a.waypoints[a.wpIndex].Sub(pos).Len() <= a.ArrivalDistance {
		// Continue the bounded search from the reached endpoint on the next replan.
		a.status = NavRunning
		a.clearPath(node, motion)
		return AgentEventNone
	}

	// Advance waypoint if within arrival radius or if step would overshoot
	stepDist := a.Speed * dt
	for a.wpIndex < len(a.waypoints) {
		wp := a.waypoints[a.wpIndex]
		dist := wp.Sub(pos).Len()
		if dist <= max(a.ArrivalDistance, stepDist*0.75) && a.wpIndex+1 < len(a.waypoints) {
			a.wpIndex++
			continue
		}
		break
	}

	wp := a.waypoints[a.wpIndex]
	toWP := wp.Sub(pos)
	dist := toWP.Len()
	var desiredVel mathx.Vec2
	if dist > 1e-5 {
		speed := a.Speed
		// Smooth arrival slowdown on the final waypoint to prevent oscillation
		if a.wpIndex == len(a.waypoints)-1 && dist < a.ArrivalDistance*3 {
			speed = a.Speed * mathx.Clamp(dist/(a.ArrivalDistance*3), 0.15, 1.0)
		}
		// Prevent overshoot in single step
		if speed*dt > dist {
			speed = dist / dt
		}
		desiredVel = toWP.Scale(speed / dist)
	}

	if a.AvoidanceEnabled && len(neighbors) > 0 {
		desiredVel = a.applyAvoidance(pos, desiredVel, neighbors)
	}
	a.velocity = desiredVel

	// Blocked detection when trying to move but making no progress
	moved := pos.Sub(a.lastPos).Len()
	a.lastPos = pos
	if desiredVel.Len() > a.Speed*0.25 && moved < a.Speed*dt*0.1 {
		a.stuckTime += dt
		if a.stuckTime >= a.BlockedTimeout {
			a.stuckTime = 0
			a.status = NavStale
			a.clearPath(node, motion)
			a.lastEvent = AgentEventBlocked
			return AgentEventBlocked
		}
	} else {
		a.stuckTime = max(0, a.stuckTime-dt*0.5)
	}

	if ir, ok := motion.(motion2d.IntentReceiver); ok && !node.IsZero() && ir.SetMoveIntent(node, desiredVel) {
		return AgentEventNone
	}
	if motion != nil && !node.IsZero() && motion.AddDisplacement(node, desiredVel.Scale(dt)) {
		return AgentEventNone
	}
	if a.DirectTransform && sc != nil && !node.IsZero() {
		local, ok := sc.World(sc.Parent(node)).Inverse()
		if ok {
			sc.SetPosition(node, local.Apply(pos.Add(desiredVel.Scale(dt))))
		}
	}
	return AgentEventNone
}

func (a *NavAgent2D) applyAvoidance(pos, desired mathx.Vec2, neighbors []NeighborAgent) mathx.Vec2 {
	limit := int(a.MaxNeighbors)
	if limit <= 0 {
		limit = 6
	}
	limit = min(limit, 16)
	var push mathx.Vec2
	count := 0
	for _, nb := range neighbors {
		if count >= limit {
			break
		}
		diff := pos.Sub(nb.Position)
		d := diff.Len()
		combined := a.Radius + nb.Radius + 0.25
		if d > 1e-4 && d < combined {
			weight := (combined - d) / combined
			push = push.Add(diff.Scale(weight / d))
			count++
		}
	}
	if count == 0 {
		return desired
	}
	combined := desired.Add(push.Scale(a.Speed * 0.5))
	if combined.Len() > a.Speed {
		combined = combined.Normalized().Scale(a.Speed)
	}
	return combined
}

// Agent queries share a fixed-tick work allowance. Direct editor and SDK queries still honor the caller's own QueryProfile independently.
const (
	maxAgentQueriesPerTick    = 32
	maxAgentExpansionsPerTick = 2048
)

type agentQueryBudget struct {
	Navigator2D
	agent               *NavAgent2D
	queries, expansions int
}

func (b *agentQueryBudget) QueryPath(start, goal mathx.Vec2, profile QueryProfile, dst []mathx.Vec2) PathResult {
	if b.queries == 0 || b.expansions == 0 {
		return PathResult{Status: NavQueued, Reason: "waiting for the next navigation work allowance", SourceRevision: b.Revision()}
	}
	b.queries--
	if profile.MaxExpansions <= 0 {
		profile.MaxExpansions = 1024
	}
	work := min(profile.MaxExpansions, b.expansions)
	var path PathResult
	if surface, ok := b.Navigator2D.(*authoredMesh); ok && surface.err == nil && b.agent != nil {
		a := b.agent
		a.gridQuery = nil
		q := a.meshQuery
		if !q.Matches(surface.mesh, start, goal, profile) {
			a.querySequence++
			q = surface.mesh.BeginPath(a.querySequence, surface.Revision(), start, goal, profile)
		}
		path = q.Step(work, dst)
		a.meshQuery = nil
		if path.Status == NavRunning {
			a.meshQuery = q
		}
	} else if placed, ok := b.Navigator2D.(*PlacedTileNavigation); ok && b.agent != nil {
		a := b.agent
		a.meshQuery = nil
		q := a.gridQuery
		localStart, localGoal := placed.inverse.Apply(start), placed.inverse.Apply(goal)
		profile.AgentRadius *= placed.clearanceScale
		if !q.Matches(placed.grid, localStart, localGoal, profile) {
			a.querySequence++
			q = placed.grid.BeginPath(a.querySequence, placed.Revision(), localStart, localGoal, profile)
		}
		path = placed.toWorld(q.Step(work, dst))
		a.gridQuery = nil
		if path.Status == NavRunning {
			a.gridQuery = q
		}
	} else {
		if b.agent != nil {
			b.agent.gridQuery, b.agent.meshQuery = nil, nil
		}
		profile.MaxExpansions = work
		path = b.Navigator2D.QueryPath(start, goal, profile, dst)
	}
	b.expansions -= path.Expansions
	return path
}
