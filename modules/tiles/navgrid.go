package tiles

import (
	"math"
	"slices"
	"sync"

	"aego/core/mathx"
)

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
	tileLayer       *TilemapLayer
	tileMetadata    map[TileRef]GridCellMeta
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

// NewTileNavigation uses the sparse layer as the occupancy source on the scene thread.
func NewTileNavigation(layer *TilemapLayer, bounds CellRect) *NavGrid2D {
	grid := NewNavGrid2D(layer.Grid, bounds)
	grid.tileLayer = layer
	grid.RevisionCounter = layer.Revision
	return grid
}

func (g *NavGrid2D) cellMeta(c CellCoord) (GridCellMeta, bool) {
	if meta, ok := g.cells[c]; ok {
		return meta, true
	}
	if g.tileLayer != nil {
		ref := g.tileLayer.GetCell(c).Ref
		if ref.IsZero() {
			return GridCellMeta{Walkable: true, Cost: 1, Tags: 1}, true
		}
		meta, ok := g.tileMetadata[ref]
		return meta, ok
	}
	return GridCellMeta{}, false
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

// SetLoadedBounds publishes the resident rectangle and invalidates paths that
// depend on the old extent. Nil marks the entire navigation grid as resident.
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

func (g *NavGrid2D) QueryPath(startWorld, goalWorld mathx.Vec2, profile QueryProfile, dst []mathx.Vec2) PathResult {
	return g.queryPath(startWorld, goalWorld, profile, dst, nil)
}

type gridSearchProgress struct {
	gridSearchBuffers
	best           CellCoord
	bestH          float32
	order          int
	needsStreaming bool
	placement      *PlacedTileNavigation
	start, goal    mathx.Vec2
	profile        QueryProfile
	revision       uint64
}

func (p *gridSearchProgress) clone() *gridSearchProgress {
	if p == nil {
		return nil
	}
	copy := *p
	copy.searchEntries = slices.Clone(p.searchEntries)
	copy.searchOpen = slices.Clone(p.searchOpen)
	return &copy
}

func (g *NavGrid2D) queryPath(startWorld, goalWorld mathx.Vec2, profile QueryProfile, dst []mathx.Vec2, progress *gridSearchProgress) (res PathResult) {
	g.searchMu.Lock()
	defer g.searchMu.Unlock()
	res = PathResult{SourceRevision: g.RevisionCounter}
	startCell, startValid := g.Grid.localToCellChecked(startWorld)
	goalCell, goalValid := g.Grid.localToCellChecked(goalWorld)
	if !startValid || !goalValid || !g.Bounds.Contains(startCell) || !g.Bounds.Contains(goalCell) {
		res.Status = NavInvalid
		res.Reason = "start or goal is outside navigation grid bounds"
		return res
	}
	if profile.AgentRadius < 0 || math.IsNaN(float64(profile.AgentRadius)) || math.IsInf(float64(profile.AgentRadius), 0) {
		res.Status = NavInvalid
		res.Reason = "agent radius must be finite and nonnegative"
		return res
	}
	clearance := g.ClearanceCells(profile.AgentRadius)
	if g.LoadedBounds != nil && (!containsFootprint(*g.LoadedBounds, startCell, clearance) || !containsFootprint(*g.LoadedBounds, goalCell, clearance)) {
		res.Status = NavNeedsStreaming
		res.Reason = "start or goal needs an unloaded streaming region"
		return res
	}
	if ok, _ := g.isCellPassable(startCell, clearance, profile.Mask); !ok {
		res.Status = NavInvalid
		res.Reason = "start cell is blocked for agent clearance"
		return res
	}
	if startCell == goalCell {
		res.Status = NavSuccess
		res.Waypoints = append(dst[:0], goalWorld)
		return res
	}

	maxExp := profile.MaxExpansions
	if maxExp <= 0 {
		maxExp = 1024
	}

	if g.minCostDirty {
		g.minCost = 1
		for _, meta := range g.tileMetadata {
			if meta.Walkable {
				g.minCost = min(g.minCost, meta.Cost)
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
		if profile.Diagonal == DiagNever {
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
			if res.Status != NavRunning && len(work.searchEntries) >= len(g.searchEntries) {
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
	}{
		{0, -1, false, 1},
		{1, 0, false, 1},
		{0, 1, false, 1},
		{-1, 0, false, 1},
		{1, -1, true, 1.41421356},
		{1, 1, true, 1.41421356},
		{-1, 1, true, 1.41421356},
		{-1, -1, true, 1.41421356},
	}

	for len(work.searchOpen) > 0 {
		if res.Expansions >= maxExp {
			// Budget exhaustion does not mean the destination is unreachable.
			if progress != nil {
				progress.best, progress.bestH = bestCell, bestH
				progress.order, progress.needsStreaming = order, needsStreaming
			}
			if profile.AllowPartial && bestCell != startCell {
				res.Status = NavPartial
				res.Reason = "expansion budget reached; returning partial path"
				res.Waypoints = g.reconstruct(work, startCell, bestCell, dst)
				best, _ := work.searchGet(bestCell)
				res.TotalCost = best.score
				return res
			}
			res.Status = NavRunning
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
			res.Status = NavSuccess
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

		for _, d := range dirs {
			if d.diag && profile.Diagonal == DiagNever {
				continue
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
			nextEntry, seen := work.searchGet(next)
			if seen && nextEntry.closed {
				continue
			}
			passable, cellCost := g.isCellPassable(next, clearance, profile.Mask)
			if !passable {
				continue
			}
			if d.diag && profile.Diagonal == DiagNoCornerCut {
				adj1 := CellCoord{X: cur.cell.X + d.dx, Y: cur.cell.Y}
				adj2 := CellCoord{X: cur.cell.X, Y: cur.cell.Y + d.dy}
				ok1, _ := g.isCellPassable(adj1, clearance, profile.Mask)
				ok2, _ := g.isCellPassable(adj2, clearance, profile.Mask)
				if !ok1 || !ok2 {
					continue
				}
			}
			tentativeG := cur.g + d.cost*cellCost
			if !seen || tentativeG < nextEntry.score {
				nextEntry = work.searchInsert(next)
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
		res.Status = NavNeedsStreaming
		res.Reason = "reachable search boundary touches an unloaded region"
		return res
	}
	res.Status = NavUnreachable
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
	line := BresenhamLine(ca, cb, g.searchLine[:0])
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
