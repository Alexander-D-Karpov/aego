// Package grid implements bounded A* queries over a cell grid.
package grid

import (
	"math"
	"slices"
	"sync"

	"go.akarpov.ru/aego/contracts/navigation2d"
	"go.akarpov.ru/aego/core/grid2d"
	"go.akarpov.ru/aego/core/mathx"
)

type (
	CellCoord = grid2d.CellCoord
	CellRect  = grid2d.CellRect
	GridSpec  = grid2d.GridSpec
)

// Source supplies sparse cells. Its contents and minimum cost must stay fixed during a search.
type Source interface {
	Cell(CellCoord) (GridCellMeta, bool)
	MinimumCost() float32
}

type GridCellMeta struct {
	Walkable bool
	Cost     float32
	Tags     uint32
}

type NavGrid2D struct {
	Grid            GridSpec
	Bounds          CellRect
	RevisionCounter uint64
	LoadedBounds    *CellRect
	source          Source
	cells           map[CellCoord]GridCellMeta
	tempDisabled    map[CellCoord]bool
	minCost         float32
	minCostDirty    bool
	searchMu        sync.RWMutex
	gridSearchBuffers
	searchLine []CellCoord
}

type gridSearchBuffers struct {
	searchEpoch   uint32
	searchUsed    int
	searchEntries []navSearchEntry
	searchOpen    astarHeap
}

func NewNavGrid2D(grid GridSpec, bounds CellRect) *NavGrid2D {
	return &NavGrid2D{
		Grid:            grid.WithDefaults(),
		Bounds:          bounds,
		RevisionCounter: 1,
		minCost:         1,
		cells:           map[CellCoord]GridCellMeta{},
		tempDisabled:    map[CellCoord]bool{},
	}
}

// NewFromSource overlays explicit cell edits and dynamic obstacles on a sparse source.
func NewFromSource(spec GridSpec, bounds CellRect, revision uint64, source Source) *NavGrid2D {
	g := NewNavGrid2D(spec, bounds)
	g.source = source
	g.RevisionCounter = revision
	if source != nil {
		g.minCostDirty = true
	}
	return g
}

func (g *NavGrid2D) cellMeta(c CellCoord) (GridCellMeta, bool) {
	if meta, ok := g.cells[c]; ok {
		return meta, true
	}
	if g.source == nil {
		return GridCellMeta{}, false
	}
	meta, ok := g.source.Cell(c)
	return meta, ok && meta.Cost > 0 && !math.IsInf(float64(meta.Cost), 0)
}

func (g *NavGrid2D) Revision() uint64 {
	g.searchMu.RLock()
	defer g.searchMu.RUnlock()
	return g.RevisionCounter
}

func (g *NavGrid2D) SetCell(c CellCoord, walkable bool, cost float32, tags uint32) {
	g.searchMu.Lock()
	defer g.searchMu.Unlock()
	if cost <= 0 || math.IsNaN(float64(cost)) || math.IsInf(float64(cost), 0) {
		cost = 1
	}
	next := GridCellMeta{Walkable: walkable, Cost: cost, Tags: tags}
	old, exists := g.cells[c]
	if exists && old == next {
		return
	}
	if walkable && cost < g.minCost {
		g.minCost = cost
	} else if old.Walkable && old.Cost == g.minCost && g.minCost < 1 {
		g.minCostDirty = true
	}
	g.cells[c] = next
	g.RevisionCounter++
}

// SetLoadedBounds publishes the resident rectangle and invalidates paths that depend on the old extent.
func (g *NavGrid2D) SetLoadedBounds(bounds *CellRect) {
	g.searchMu.Lock()
	defer g.searchMu.Unlock()
	if bounds == nil {
		if g.LoadedBounds == nil {
			return
		}
		g.LoadedBounds = nil
	} else {
		if g.LoadedBounds != nil && *g.LoadedBounds == *bounds {
			return
		}
		copy := *bounds
		g.LoadedBounds = &copy
	}
	g.RevisionCounter++
}

func (g *NavGrid2D) SetDynamicObstacle(c CellCoord, blocked bool) {
	g.searchMu.Lock()
	defer g.searchMu.Unlock()
	if g.tempDisabled[c] == blocked {
		return
	}
	if blocked {
		g.tempDisabled[c] = true
	} else {
		delete(g.tempDisabled, c)
	}
	g.RevisionCounter++
}

// ClearanceCells converts an agent radius in world units into the integer cell clearance margin.
func (g *NavGrid2D) ClearanceCells(radius float32) int32 {
	if radius <= 0 {
		return 0
	}
	minCell := min(g.Grid.CellSize.X, g.Grid.CellSize.Y)
	if minCell <= 0 {
		minCell = 1
	}
	// If radius exceeds half a cell, require neighboring cells to be clear as well.
	half := minCell * 0.5
	if radius <= half+1e-4 {
		return 0
	}
	return int32(min(float64(math.MaxInt32), math.Ceil((float64(radius)-float64(half))/float64(minCell))))
}

func containsFootprint(bounds CellRect, c CellCoord, clearance int32) bool {
	r := int64(clearance)
	return r >= 0 && int64(c.X)-r >= int64(bounds.MinX) && int64(c.X)+r <= int64(bounds.MaxX) &&
		int64(c.Y)-r >= int64(bounds.MinY) && int64(c.Y)+r <= int64(bounds.MaxY)
}

func (g *NavGrid2D) IsCellPassable(c CellCoord, clearance int32, mask uint32) (bool, float32) {
	g.searchMu.RLock()
	defer g.searchMu.RUnlock()
	return g.isCellPassable(c, clearance, mask)
}

func (g *NavGrid2D) isCellPassable(c CellCoord, clearance int32, mask uint32) (bool, float32) {
	if !containsFootprint(g.Bounds, c, clearance) || (g.LoadedBounds != nil && !containsFootprint(*g.LoadedBounds, c, clearance)) {
		return false, 0
	}
	var cost float32
	for dy := -int64(clearance); dy <= int64(clearance); dy++ {
		for dx := -int64(clearance); dx <= int64(clearance); dx++ {
			n := CellCoord{X: c.X + int32(dx), Y: c.Y + int32(dy)}
			meta, ok := g.cellMeta(n)
			if !ok || !meta.Walkable || g.tempDisabled[n] || (mask != 0 && meta.Tags != 0 && meta.Tags&mask == 0) {
				return false, 0
			}
			if dx == 0 && dy == 0 {
				cost = meta.Cost
			}
		}
	}
	return true, cost
}

type astarNode struct {
	cell  CellCoord
	g     float32
	f     float32
	order int
}

type astarHeap []astarNode

func (h astarHeap) Len() int { return len(h) }
func (h astarHeap) Less(i, j int) bool {
	if h[i].f != h[j].f {
		return h[i].f < h[j].f
	}
	// Deterministic tie-breaker
	if h[i].cell.Y != h[j].cell.Y {
		return h[i].cell.Y < h[j].cell.Y
	}
	if h[i].cell.X != h[j].cell.X {
		return h[i].cell.X < h[j].cell.X
	}
	return h[i].order < h[j].order
}
func (h astarHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *astarHeap) Push(x any)   { *h = append(*h, x.(astarNode)) }
func (h *astarHeap) Pop() any     { old := *h; n := len(old); x := old[n-1]; *h = old[:n-1]; return x }

func (g *NavGrid2D) QueryPath(startWorld, goalWorld mathx.Vec2, profile navigation2d.QueryProfile, dst []mathx.Vec2) navigation2d.PathResult {
	g.searchMu.Lock()
	defer g.searchMu.Unlock()
	return g.queryLocked(startWorld, goalWorld, profile, dst, nil)
}

type NavGridQuery struct {
	gridSearchBuffers
	best           CellCoord
	bestH          float32
	order          int
	needsStreaming bool
	grid           *NavGrid2D
	result         navigation2d.PathResult
	start, goal    mathx.Vec2
	profile        navigation2d.QueryProfile
}

func (p *NavGridQuery) Clone() *NavGridQuery {
	if p == nil {
		return nil
	}
	copy := *p
	copy.result.Waypoints = slices.Clone(p.result.Waypoints)
	copy.searchEntries = slices.Clone(p.searchEntries)
	copy.searchOpen = slices.Clone(p.searchOpen)
	return &copy
}

// BeginPath captures one revision. Step and Clone are owned by the caller.
func (g *NavGrid2D) BeginPath(request, generation uint64, start, goal mathx.Vec2, p navigation2d.QueryProfile) *NavGridQuery {
	return &NavGridQuery{
		grid: g, start: start, goal: goal, profile: p,
		result: navigation2d.PathResult{
			RequestID: request, Generation: generation, SourceRevision: g.Revision(), Status: navigation2d.NavQueued,
		},
	}
}

func (q *NavGridQuery) Matches(g *NavGrid2D, start, goal mathx.Vec2, p navigation2d.QueryProfile) bool {
	return q != nil && q.grid == g && q.result.SourceRevision == g.Revision() &&
		q.start == start && q.goal == goal && q.profile == p &&
		(q.result.Status == navigation2d.NavQueued || q.result.Status == navigation2d.NavRunning)
}

func (q *NavGridQuery) Cancel() {
	if q.result.Status == navigation2d.NavRunning || q.result.Status == navigation2d.NavQueued {
		q.result.Status, q.result.Reason = navigation2d.NavCancelled, "navigation query cancelled"
		q.gridSearchBuffers = gridSearchBuffers{}
	}
}

// Step keeps the frontier when the budget expires and returns a caller-owned path.
func (q *NavGridQuery) Step(budget int, dst []mathx.Vec2) navigation2d.PathResult {
	g := q.grid
	g.searchMu.Lock()
	defer g.searchMu.Unlock()
	q.result.Expansions = 0
	if q.result.Status != navigation2d.NavCancelled && q.result.SourceRevision != g.RevisionCounter {
		q.result.Status, q.result.Reason = navigation2d.NavStale, "navigation grid changed"
		q.result.Waypoints = nil
		q.gridSearchBuffers = gridSearchBuffers{}
	}
	if budget > 0 && (q.result.Status == navigation2d.NavQueued || q.result.Status == navigation2d.NavRunning) {
		p := q.profile
		p.MaxExpansions = budget
		result := g.queryLocked(q.start, q.goal, p, dst, q)
		result.RequestID, result.Generation = q.result.RequestID, q.result.Generation
		q.result = result
		q.result.Waypoints = slices.Clone(result.Waypoints)
		return result
	}
	result := q.result
	result.Waypoints = append(dst[:0], result.Waypoints...)
	return result
}

func (g *NavGrid2D) queryLocked(startWorld, goalWorld mathx.Vec2, profile navigation2d.QueryProfile, dst []mathx.Vec2, progress *NavGridQuery) (res navigation2d.PathResult) {
	res = navigation2d.PathResult{SourceRevision: g.RevisionCounter}
	startCell, startValid := g.Grid.LocalToCellChecked(startWorld)
	goalCell, goalValid := g.Grid.LocalToCellChecked(goalWorld)
	if !startValid || !goalValid || !g.Bounds.Contains(startCell) || !g.Bounds.Contains(goalCell) {
		res.Status = navigation2d.NavInvalid
		res.Reason = "start or goal is outside navigation grid bounds"
		return res
	}
	if profile.AgentRadius < 0 || math.IsNaN(float64(profile.AgentRadius)) || math.IsInf(float64(profile.AgentRadius), 0) {
		res.Status = navigation2d.NavInvalid
		res.Reason = "agent radius must be finite and nonnegative"
		return res
	}
	clearance := g.ClearanceCells(profile.AgentRadius)
	if g.LoadedBounds != nil && (!containsFootprint(*g.LoadedBounds, startCell, clearance) || !containsFootprint(*g.LoadedBounds, goalCell, clearance)) {
		res.Status = navigation2d.NavNeedsStreaming
		res.Reason = "start or goal needs an unloaded streaming region"
		return res
	}
	if ok, _ := g.isCellPassable(startCell, clearance, profile.Mask); !ok {
		res.Status = navigation2d.NavInvalid
		res.Reason = "start cell is blocked for agent clearance"
		return res
	}
	if startCell == goalCell {
		res.Status = navigation2d.NavSuccess
		res.Waypoints = append(dst[:0], goalWorld)
		return res
	}

	maxExp := profile.MaxExpansions
	if maxExp <= 0 {
		maxExp = 1024
	}

	if g.minCostDirty {
		g.minCost = 1
		if g.source != nil {
			cost := g.source.MinimumCost()
			if cost > 0 {
				g.minCost = min(g.minCost, cost)
			} else {
				g.minCost = 0
			}
		}
		for _, meta := range g.cells {
			if meta.Walkable {
				g.minCost = min(g.minCost, meta.Cost)
			}
		}
		g.minCostDirty = false
	}
	heuristic := func(a, b CellCoord) float32 {
		dx := float32(mathx.Abs(int64(a.X) - int64(b.X)))
		dy := float32(mathx.Abs(int64(a.Y) - int64(b.Y)))
		if profile.Diagonal == navigation2d.DiagNever {
			return dx + dy
		}
		return (dx + dy) + (1.41421356-2)*min(dx, dy)
	}

	work := &g.gridSearchBuffers
	bestCell, bestH := startCell, heuristic(startCell, goalCell)
	order := 0
	needsStreaming := false
	fresh := progress == nil || progress.searchEpoch == 0
	if progress != nil {
		work = &progress.gridSearchBuffers
		if fresh {
			*work, g.gridSearchBuffers = g.gridSearchBuffers, gridSearchBuffers{}
		}
		defer func() {
			if res.Status != navigation2d.NavRunning && len(work.searchEntries) >= len(g.searchEntries) {
				g.gridSearchBuffers, *work = *work, gridSearchBuffers{}
			}
		}()
	}
	if fresh {
		work.beginSearch()
		work.searchInsert(startCell).score = 0
		work.searchOpen.pushNode(astarNode{cell: startCell, f: g.minCost * bestH})
	} else {
		bestCell, bestH = progress.best, progress.bestH
		order, needsStreaming = progress.order, progress.needsStreaming
	}

	dirs := [8]struct {
		dx, dy int32
		diag   bool
		cost   float32
		beside [2]int // The straight steps on both sides of a diagonal one.
	}{
		{0, -1, false, 1, [2]int{}},
		{1, 0, false, 1, [2]int{}},
		{0, 1, false, 1, [2]int{}},
		{-1, 0, false, 1, [2]int{}},
		{1, -1, true, 1.41421356, [2]int{1, 0}},
		{1, 1, true, 1.41421356, [2]int{1, 2}},
		{-1, 1, true, 1.41421356, [2]int{3, 2}},
		{-1, -1, true, 1.41421356, [2]int{3, 0}},
	}

	for len(work.searchOpen) > 0 {
		if res.Expansions >= maxExp {
			// Budget exhaustion does not mean the destination is unreachable.
			if progress != nil {
				progress.best, progress.bestH = bestCell, bestH
				progress.order, progress.needsStreaming = order, needsStreaming
			}
			if progress == nil && profile.AllowPartial && bestCell != startCell {
				res.Status = navigation2d.NavPartial
				res.Reason = "expansion budget reached; returning partial path"
				res.Waypoints = g.reconstruct(work, startCell, bestCell, dst)
				best, _ := work.searchGet(bestCell)
				res.TotalCost = best.score
				return res
			}
			res.Status = navigation2d.NavRunning
			res.Reason = "work budget exhausted for this tick"
			return res
		}

		cur := work.searchOpen.popNode()
		entry, _ := work.searchGet(cur.cell)
		if entry.closed {
			continue
		}
		entry.closed = true
		res.Expansions++

		if cur.cell == goalCell {
			res.Status = navigation2d.NavSuccess
			res.Waypoints = g.reconstruct(work, startCell, goalCell, dst)
			res.TotalCost = cur.g
			if profile.SmoothPath && !profile.PreserveWeight {
				res.Waypoints = g.smoothLineOfSight(res.Waypoints, clearance, profile.Mask)
			}
			if res.Waypoints[len(res.Waypoints)-1] != goalWorld {
				res.Waypoints = append(res.Waypoints, goalWorld)
			}
			return res
		}

		hCur := heuristic(cur.cell, goalCell)
		if hCur < bestH {
			bestH = hCur
			bestCell = cur.cell
		}

		// The straight neighbours come first, so a diagonal step knows whether it cuts a corner.
		var open [4]bool
		for i, d := range dirs {
			if d.diag && profile.Diagonal == navigation2d.DiagNever {
				break
			}
			x, y := int64(cur.cell.X)+int64(d.dx), int64(cur.cell.Y)+int64(d.dy)
			if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
				continue
			}
			next := CellCoord{X: int32(x), Y: int32(y)}
			if g.LoadedBounds != nil && containsFootprint(g.Bounds, next, clearance) && !containsFootprint(*g.LoadedBounds, next, clearance) {
				needsStreaming = true
				continue
			}
			if d.diag && profile.Diagonal == navigation2d.DiagNoCornerCut && !(open[d.beside[0]] && open[d.beside[1]]) {
				continue
			}
			// Only passable cells enter the search, and cells do not change while it runs.
			nextEntry, seen := work.searchGet(next)
			var cellCost float32
			if seen {
				cellCost = nextEntry.cost
			} else {
				var passable bool
				if passable, cellCost = g.isCellPassable(next, clearance, profile.Mask); !passable {
					continue
				}
			}
			if !d.diag {
				open[i] = true
			}
			if seen && nextEntry.closed {
				continue
			}
			tentativeG := cur.g + d.cost*cellCost
			if !seen || tentativeG < nextEntry.score {
				nextEntry = work.searchInsert(next)
				nextEntry.cost = cellCost
				nextEntry.score = tentativeG
				nextEntry.parent = cur.cell
				order++
				work.searchOpen.pushNode(astarNode{
					cell:  next,
					g:     tentativeG,
					f:     tentativeG + g.minCost*heuristic(next, goalCell),
					order: order,
				})
			}
		}
	}

	if needsStreaming {
		res.Status = navigation2d.NavNeedsStreaming
		res.Reason = "reachable search boundary touches an unloaded region"
		return res
	}
	res.Status = navigation2d.NavUnreachable
	res.Reason = "no walkable path to goal"
	return res
}

func (g *NavGrid2D) reconstruct(work *gridSearchBuffers, start, goal CellCoord, dst []mathx.Vec2) []mathx.Vec2 {
	out := dst[:0]
	cur := goal
	for {
		out = append(out, g.Grid.CellCenterLocal(cur))
		if cur == start {
			break
		}
		entry, ok := work.searchGet(cur)
		if !ok {
			break
		}
		cur = entry.parent
	}
	slices.Reverse(out)
	return out
}

func (g *NavGrid2D) smoothLineOfSight(pts []mathx.Vec2, clearance int32, mask uint32) []mathx.Vec2 {
	if len(pts) <= 2 {
		return pts
	}
	out := pts[:1]
	anchor := 0
	for anchor < len(pts)-1 {
		furthest := anchor + 1
		for cand := len(pts) - 1; cand > anchor+1; cand-- {
			if g.hasLineOfSight(pts[anchor], pts[cand], clearance, mask) {
				furthest = cand
				break
			}
		}
		out = append(out, pts[furthest])
		anchor = furthest
	}
	return out
}

func (g *NavGrid2D) hasLineOfSight(a, b mathx.Vec2, clearance int32, mask uint32) bool {
	ca := g.Grid.LocalToCell(a)
	cb := g.Grid.LocalToCell(b)
	line := grid2d.BresenhamLine(ca, cb, g.searchLine[:0])
	g.searchLine = line
	for i := range line {
		if ok, _ := g.isCellPassable(line[i], clearance, mask); !ok {
			return false
		}
		// Prevent diagonal jumps across blocked corners during LOS smoothing
		if i > 0 {
			prev := line[i-1]
			cur := line[i]
			if prev.X != cur.X && prev.Y != cur.Y {
				ok1, _ := g.isCellPassable(CellCoord{X: prev.X, Y: cur.Y}, clearance, mask)
				ok2, _ := g.isCellPassable(CellCoord{X: cur.X, Y: prev.Y}, clearance, mask)
				if !ok1 || !ok2 {
					return false
				}
			}
		}
	}
	return true
}
