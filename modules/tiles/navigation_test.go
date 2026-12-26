package tiles

import (
	"context"
	"maps"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

type mockMotionReceiver struct {
	intents map[scene.NodeHandle]mathx.Vec2
	cleared int
}

func (m *mockMotionReceiver) AddDisplacement(node scene.NodeHandle, d mathx.Vec2) bool {
	return true
}

func (m *mockMotionReceiver) SetMoveIntent(node scene.NodeHandle, vel mathx.Vec2) bool {
	if m.intents == nil {
		m.intents = map[scene.NodeHandle]mathx.Vec2{}
	}
	m.intents[node] = vel
	return true
}

func (m *mockMotionReceiver) ClearMoveIntent(node scene.NodeHandle) bool {
	m.cleared++
	delete(m.intents, node)
	return true
}

func TestNavGridClearanceBudgetsAndRevision(t *testing.T) {
	bounds := CellRect{MinX: 0, MinY: 0, MaxX: 9, MaxY: 9}
	grid := NewNavGrid2D(DefaultGridSpec(), bounds)
	for y := int32(0); y <= 9; y++ {
		for x := int32(0); x <= 9; x++ {
			grid.SetCell(CellCoord{X: x, Y: y}, true, 1.0, 1)
		}
	}
	// Place a narrow 1-cell gap at (5, 5) by blocking (5, 4) and (5, 6)
	for y := int32(0); y <= 9; y++ {
		if y != 5 {
			grid.SetCell(CellCoord{X: 5, Y: y}, false, 1.0, 1)
		}
	}

	// Small agent (radius 0.4 <= 0.5 cell) fits through the 1-cell gap at (5,5)
	profSmall := DefaultQueryProfile()
	profSmall.AgentRadius = 0.4
	rSmall := grid.QueryPath(mathx.V2(1.5, 5.5), mathx.V2(8.5, 5.5), profSmall, nil)
	if rSmall.Status != NavSuccess {
		t.Fatalf("small agent failed to pass 1-cell gap: %+v", rSmall)
	}

	// Large agent (radius 1.2 -> requires clearance=1 cell on each side) cannot fit through 1-cell gap
	profLarge := DefaultQueryProfile()
	profLarge.AgentRadius = 1.2
	rLarge := grid.QueryPath(mathx.V2(1.5, 5.5), mathx.V2(8.5, 5.5), profLarge, nil)
	if rLarge.Status != NavUnreachable {
		t.Fatalf("large agent should be blocked by 1-cell gap, got %v", rLarge.Status)
	}

	// Exhausting a tiny budget (2 expansions) returns NavRunning/NavPartial, NEVER NavUnreachable
	profBudget := DefaultQueryProfile()
	profBudget.MaxExpansions = 2
	profBudget.AllowPartial = false
	rBudget := grid.QueryPath(mathx.V2(1.5, 5.5), mathx.V2(8.5, 5.5), profBudget, nil)
	if rBudget.Status != NavRunning {
		t.Fatalf("budget exhaustion should return NavRunning, got %v", rBudget.Status)
	}
}

func TestNavAgentMotionContractAndTerminalStates(t *testing.T) {
	bounds := CellRect{MinX: 0, MinY: 0, MaxX: 5, MaxY: 5}
	grid := NewNavGrid2D(DefaultGridSpec(), bounds)
	for y := int32(0); y <= 5; y++ {
		for x := int32(0); x <= 5; x++ {
			grid.SetCell(CellCoord{X: x, Y: y}, true, 1.0, 1)
		}
	}

	agent := DefaultNavAgent2D()
	agent.Speed = 5.0
	agent.ArrivalDistance = 0.25
	node := scene.NodeHandle{Index: 1, Gen: 1}
	receiver := &mockMotionReceiver{}

	agent.MoveTo(mathx.V2(3.5, 0.5))
	pos := mathx.V2(0.5, 0.5)

	for tick := uint64(1); tick <= 60; tick++ {
		ev := agent.StepFixed(nil, node, pos, 1.0/60, tick, grid, receiver, nil)
		if vel, ok := receiver.intents[node]; ok {
			pos = pos.Add(vel.Scale(1.0 / 60))
		}
		if ev == AgentEventArrived {
			break
		}
	}
	if agent.Status() != NavSuccess || pos.Sub(mathx.V2(3.5, 0.5)).Len() > agent.ArrivalDistance {
		t.Fatalf("agent did not arrive: status=%v pos=%v", agent.Status(), pos)
	}
	if receiver.cleared == 0 {
		t.Fatal("ClearMoveIntent was not called on arrival")
	}
}

func TestGeneratorOrderIndependence(t *testing.T) {
	recipe := GeneratorRecipe{
		Algorithm:   GenCellularCave,
		Version:     1,
		WorldSeed:   123456789,
		Bounds:      CellRect{MinX: -32, MinY: -32, MaxX: 63, MaxY: 63},
		FillProb:    0.45,
		SmoothSteps: 3,
		WallValue:   1,
		FloorValue:  0,
	}
	chunks := []ChunkCoord{
		{X: -1, Y: -1}, {X: 0, Y: -1}, {X: 1, Y: -1},
		{X: -1, Y: 0}, {X: 0, Y: 0}, {X: 1, Y: 0},
	}

	forward := map[CellCoord]int32{}
	for _, ch := range chunks {
		part, err := GenerateChunkIntGrid(context.Background(), recipe, ch, nil)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(forward, part)
	}

	backward := map[CellCoord]int32{}
	for i := len(chunks) - 1; i >= 0; i-- {
		part, err := GenerateChunkIntGrid(context.Background(), recipe, chunks[i], nil)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(backward, part)
	}

	if !maps.Equal(forward, backward) {
		t.Fatal("procedural generation differed when chunks were evaluated in reverse order")
	}
}

func TestMovingGoalHonorsRepathIntervalAndFinishesShortRetarget(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 10, MaxY: 1})
	for x := int32(0); x <= 10; x++ {
		grid.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	agent := DefaultNavAgent2D()
	node := scene.NodeHandle{Index: 1, Gen: 1}
	pos := mathx.V2(.5, .5)
	agent.MoveTo(mathx.V2(5.5, .5))
	step := func(tick uint64) { agent.StepFixed(nil, node, pos, 1.0/60, tick, grid, nil, nil) }
	step(1)
	agent.MoveTo(mathx.V2(6.5, .5))
	for tick := uint64(2); tick <= 15; tick++ {
		step(tick)
	}
	if agent.lastRepathTick != 1 {
		t.Fatalf("premature replan at %d", agent.lastRepathTick)
	}
	step(16)
	if agent.lastRepathTick != 16 {
		t.Fatalf("goal not updated at interval: %d", agent.lastRepathTick)
	}
	pos = mathx.V2(6.5, .5)
	agent.MoveTo(mathx.V2(6.9, .5))
	step(31)
	if agent.lastRepathGoal != agent.target || agent.Velocity().X <= 0 {
		t.Fatalf("stalled at previous endpoint: %v", agent.Velocity())
	}
}

func TestNavAgentContinuesBudgetedPartialPath(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 10})
	for x := int32(0); x <= 10; x++ {
		grid.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	agent := DefaultNavAgent2D()
	agent.Profile.MaxExpansions = 3
	pos := mathx.V2(.5, .5)
	goal := mathx.V2(9.5, .5)
	agent.MoveTo(goal)
	receiver := &mockMotionReceiver{}
	node := scene.NodeHandle{Index: 1, Gen: 1}
	partial := false
	for tick := uint64(1); tick <= 360; tick++ {
		event := agent.StepFixed(nil, node, pos, 1.0/60, tick, grid, receiver, nil)
		partial = partial || agent.Status() == NavPartial
		if event == AgentEventArrived {
			if !partial || pos.Sub(goal).Len() > agent.ArrivalDistance {
				t.Fatalf("unexpected arrival at %v, partial=%v", pos, partial)
			}
			return
		}
		pos = pos.Add(receiver.intents[node].Scale(1.0 / 60))
	}
	t.Fatalf("budgeted path stopped at %v (%s)", pos, agent.Status())
}

func TestNavAgentPausesIntentUntilGridReturns(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 4})
	for x := int32(0); x <= 4; x++ {
		grid.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	a := DefaultNavAgent2D()
	h := scene.NodeHandle{Index: 1, Gen: 1}
	motion := &mockMotionReceiver{}
	a.MoveTo(mathx.V2(4.5, .5))
	step := func(tick uint64, nav Navigator2D) {
		a.StepFixed(nil, h, mathx.V2(.5, .5), 1.0/60, tick, nav, motion, nil)
	}
	step(1, grid)
	if motion.intents[h].X <= 0 {
		t.Fatal("missing initial move intent")
	}
	step(2, nil)
	step(3, nil)
	if a.Status() != NavNeedsStreaming || a.Velocity().X != 0 || motion.cleared != 1 || len(a.Waypoints()) != 0 {
		t.Fatalf("stale movement without source: status=%v clears=%d", a.Status(), motion.cleared)
	}
	step(4, grid)
	if motion.intents[h].X <= 0 || a.lastRepathTick != 4 {
		t.Fatal("did not resume original goal when the same grid returned")
	}
}

func TestWaitingNavAgentResumesOnLoadedBoundsRevision(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 4})
	for x := int32(0); x <= 4; x++ {
		grid.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	resident := CellRect{MaxX: 2}
	grid.SetLoadedBounds(&resident)
	revision := grid.Revision()
	grid.SetLoadedBounds(&resident)
	resident.MaxX = 4
	if grid.Revision() != revision || grid.LoadedBounds.MaxX != 2 {
		t.Fatal("loaded bounds changed without publication")
	}
	a := DefaultNavAgent2D()
	a.MoveTo(mathx.V2(4.5, 0.5))
	h := scene.NodeHandle{Index: 1, Gen: 1}
	receiver := &mockMotionReceiver{}
	step := func(tick uint64) { a.StepFixed(nil, h, mathx.V2(0.5, 0.5), 1.0/60, tick, grid, receiver, nil) }
	step(1)
	if a.Status() != NavNeedsStreaming || len(receiver.intents) != 0 {
		t.Fatal("agent moved towards an unloaded goal")
	}
	grid.SetLoadedBounds(&resident)
	step(2)
	if a.Status() != NavSuccess || receiver.intents[h].X <= 0 {
		t.Fatal("agent did not resume after the goal was loaded")
	}
}

func TestAgentQueriesShareExpansionAndDispatchLimits(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 24})
	for x := int32(0); x <= 24; x++ {
		grid.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	start, goal := mathx.V2(.5, .5), mathx.V2(24.5, .5)
	budget := agentQueryBudget{Navigator2D: grid, expansions: 3, queries: 2}
	partial := budget.QueryPath(start, goal, DefaultQueryProfile(), nil)
	if partial.Status != NavPartial || partial.Expansions != 3 {
		t.Fatalf("shared expansion limit: %+v", partial)
	}
	if next := budget.QueryPath(start, goal, DefaultQueryProfile(), nil); next.Status != NavQueued || next.Expansions != 0 {
		t.Fatalf("query at exhaustion: %+v", next)
	}
	budget.expansions, budget.queries = 3, 1
	if same := budget.QueryPath(start, start, DefaultQueryProfile(), nil); same.Status != NavSuccess {
		t.Fatalf("same-cell path: %+v", same)
	}
	if next := budget.QueryPath(start, start, DefaultQueryProfile(), nil); next.Status != NavQueued {
		t.Fatalf("cheap queries bypassed dispatch limit: %+v", next)
	}
}

func TestPatrolArrivalWithinBothEndpoints(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 10, MaxY: 10})
	agent := DefaultNavAgent2D()
	agent.PatrolOffset = mathx.V2(8, 0)
	agent.ArrivalDistance = 9
	node := scene.NodeHandle{Index: 1, Gen: 1}
	for tick := uint64(1); tick <= 60; tick++ {
		event := agent.StepFixed(nil, node, mathx.V2(1.5, 3.5), 1.0/60, tick, grid, nil, nil)
		if (tick == 1) != (event == AgentEventArrived) || agent.Status() != NavSuccess {
			t.Fatalf("tick %d: event %v, status %v", tick, event, agent.Status())
		}
	}
}
