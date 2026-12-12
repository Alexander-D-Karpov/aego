package mesh

import (
	"container/heap"
	"maps"
	"math"
	"slices"

	"aego/contracts/navigation2d"
	"aego/contracts/shapes2d"
	"aego/core/mathx"
)

type NavPoly struct {
	ID       int
	Vertices []mathx.Vec2
	Center   mathx.Vec2
	Cost     float32
	Tags     uint32
	Disabled bool
}

type NavPortal struct {
	disabled bool
	reverse  int
	ToPoly   int
	Left     mathx.Vec2
	Right    mathx.Vec2
	Cost     float32
}

type NavMesh2D struct {
	AgentRadius     float32
	SourceHash      [32]byte
	RevisionCounter uint64
	Polygons        []NavPoly
	Adjacency       [][]NavPortal
}

func NewNavMesh2D(agentRadius float32) *NavMesh2D {
	return &NavMesh2D{
		AgentRadius:     agentRadius,
		RevisionCounter: 1,
	}
}

func (m *NavMesh2D) Revision() uint64 {
	return m.RevisionCounter
}

// InsetPolygon clips a convex walkable region against its inward-offset edges.
// Either winding is supported. A region with no usable area returns nil.
func InsetPolygon(poly []mathx.Vec2, radius float32) []mathx.Vec2 {
	if radius < 0 || math.IsNaN(float64(radius)) || math.IsInf(float64(radius), 0) || shapes2d.ValidateContour(poly, true) != nil {
		return nil
	}
	type point struct{ x, y float64 }
	points := make([]point, len(poly))
	for i, p := range poly {
		points[i] = point{float64(p.X), float64(p.Y)}
	}
	area := func(vertices []point) float64 {
		var sum float64
		for j := 2; j < len(vertices); j++ {
			a, b, c := vertices[0], vertices[j-1], vertices[j]
			sum += (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
		}
		return sum
	}
	winding := area(points)
	if winding == 0 || math.IsNaN(winding) || math.IsInf(winding, 0) {
		return nil
	}
	sign := math.Copysign(1, winding)
	for i, v := range poly {
		if sign*shapes2d.Orientation(v, poly[(i+1)%len(poly)], poly[(i+2)%len(poly)]) < 0 {
			return nil
		}
	}
	region := points
	for i, a := range points {
		b := points[(i+1)%len(points)]
		dx, dy := b.x-a.x, b.y-a.y
		length := math.Hypot(dx, dy)
		if length == 0 {
			return nil
		}
		if radius == 0 {
			continue
		}
		distance := func(p point) float64 {
			return sign*(dx*(p.y-a.y)-dy*(p.x-a.x)) - float64(radius)*length
		}
		clipped := make([]point, 0, len(region)+1)
		prev := region[len(region)-1]
		dPrev := distance(prev)
		for _, curr := range region {
			dCurr := distance(curr)
			if dPrev < 0 && dCurr > 0 || dPrev > 0 && dCurr < 0 {
				t := dPrev / (dPrev - dCurr)
				clipped = append(clipped, point{prev.x + t*(curr.x-prev.x), prev.y + t*(curr.y-prev.y)})
			}
			if dCurr >= 0 {
				clipped = append(clipped, curr)
			}
			prev, dPrev = curr, dCurr
		}
		if len(clipped) < 3 {
			return nil
		}
		region = clipped
	}
	out := make([]mathx.Vec2, len(region))
	for i, p := range region {
		out[i] = mathx.V2(float32(p.x), float32(p.y))
		region[i] = point{float64(out[i].X), float64(out[i].Y)}
	}
	if sign*area(region) <= 0 {
		return nil
	}
	return out
}

func (m *NavMesh2D) AddConvexPolygon(verts []mathx.Vec2, cost float32, tags uint32) int {
	inset := InsetPolygon(verts, m.AgentRadius)
	if len(inset) < 3 || cost <= 0 || math.IsNaN(float64(cost)) || math.IsInf(float64(cost), 0) {
		return -1
	}
	return m.addRegion(inset, cost, tags)
}

func (m *NavMesh2D) addRegion(inset []mathx.Vec2, cost float32, tags uint32) int {
	var cx, cy float64
	for _, v := range inset {
		cx += float64(v.X)
		cy += float64(v.Y)
	}
	center := mathx.V2(float32(cx/float64(len(inset))), float32(cy/float64(len(inset))))
	id := len(m.Polygons)
	m.Polygons = append(m.Polygons, NavPoly{
		ID:       id,
		Vertices: inset,
		Center:   center,
		Cost:     cost,
		Tags:     tags,
	})
	m.Adjacency = append(m.Adjacency, nil)
	m.RevisionCounter++
	return id
}

func (m *NavMesh2D) ConnectPolygons(a, b int, portalLeft, portalRight mathx.Vec2) {
	if a < 0 || b < 0 || a >= len(m.Polygons) || b >= len(m.Polygons) || a == b {
		return
	}
	// Portal endpoints bound the physical opening. Reserve clearance at each jamb.
	dx := float64(portalRight.X) - float64(portalLeft.X)
	dy := float64(portalRight.Y) - float64(portalLeft.Y)
	width := math.Hypot(dx, dy)
	if math.IsNaN(width) || math.IsInf(width, 0) || width <= 2*float64(m.AgentRadius) {
		return
	}
	if m.AgentRadius > 0 {
		fraction := float64(m.AgentRadius) / width
		portalLeft = mathx.V2(float32(float64(portalLeft.X)+fraction*dx), float32(float64(portalLeft.Y)+fraction*dy))
		portalRight = mathx.V2(float32(float64(portalRight.X)-fraction*dx), float32(float64(portalRight.Y)-fraction*dy))
	}
	m.connect(a, b, portalLeft, portalRight)
}

func (m *NavMesh2D) connect(a, b int, portalLeft, portalRight mathx.Vec2) {
	dist := m.Polygons[a].Center.Sub(m.Polygons[b].Center).Len()
	m.Adjacency[a] = append(m.Adjacency[a], NavPortal{
		ToPoly: b, reverse: len(m.Adjacency[b]),
		Left:  portalLeft,
		Right: portalRight,
		Cost:  dist * m.Polygons[b].Cost,
	})
	m.Adjacency[b] = append(m.Adjacency[b], NavPortal{
		ToPoly: a, reverse: len(m.Adjacency[a]) - 1,
		Left:  portalRight,
		Right: portalLeft,
		Cost:  dist * m.Polygons[a].Cost,
	})
	m.RevisionCounter++
}

// SetRegionEnabled changes availability and invalidates paths once per change.
func (m *NavMesh2D) SetRegionEnabled(id int, enabled bool) bool {
	if id < 0 || id >= len(m.Polygons) {
		return false
	}
	if m.Polygons[id].Disabled == enabled {
		m.Polygons[id].Disabled = !enabled
		m.RevisionCounter++
	}
	return true
}

// SetPortalEnabled toggles both directions of one authored opening. Other
// openings between the same regions remain independently usable.
func (m *NavMesh2D) SetPortalEnabled(from, index int, enabled bool) bool {
	if from < 0 || from >= len(m.Adjacency) || index < 0 || index >= len(m.Adjacency[from]) {
		return false
	}
	p := &m.Adjacency[from][index]
	if p.ToPoly < 0 || p.ToPoly >= len(m.Adjacency) || p.reverse < 0 || p.reverse >= len(m.Adjacency[p.ToPoly]) {
		return false
	}
	q := &m.Adjacency[p.ToPoly][p.reverse]
	if q.ToPoly != from || q.reverse != index {
		return false
	}
	if p.disabled == enabled || q.disabled == enabled {
		p.disabled, q.disabled = !enabled, !enabled
		m.RevisionCounter++
	}
	return true
}

func (m *NavMesh2D) FindContainingPoly(pt mathx.Vec2) int {
	return m.findContainingPoly(pt, 0)
}

func (m *NavMesh2D) findContainingPoly(pt mathx.Vec2, mask uint32) int {
	if math.IsNaN(float64(pt.X)) || math.IsInf(float64(pt.X), 0) || math.IsNaN(float64(pt.Y)) || math.IsInf(float64(pt.Y), 0) {
		return -1
	}
	for i := range m.Polygons {
		p := &m.Polygons[i]
		if p.Disabled || (mask != 0 && p.Tags != 0 && mask&p.Tags == 0) {
			continue
		}
		if pointInConvexPoly(pt, p.Vertices) {
			return i
		}
	}
	return -1
}

func pointInConvexPoly(pt mathx.Vec2, verts []mathx.Vec2) bool {
	if len(verts) < 3 {
		return false
	}
	var pos, neg bool
	for i := range verts {
		a := verts[i]
		b := verts[(i+1)%len(verts)]
		cross := shapes2d.Orientation(a, b, pt)
		if cross > 0 {
			pos = true
		} else if cross < 0 {
			neg = true
		}
		if pos && neg {
			return false
		}
	}
	return true
}

type polyNode struct {
	poly int
	g    float32
}

type polyHeap struct {
	nodes []polyNode
	index map[int]int
}

func (h polyHeap) Len() int { return len(h.nodes) }
func (h polyHeap) Less(i, j int) bool {
	a, b := h.nodes[i], h.nodes[j]
	if a.g == b.g {
		return a.poly < b.poly
	}
	return a.g < b.g
}
func (h polyHeap) Swap(i, j int) {
	h.nodes[i], h.nodes[j] = h.nodes[j], h.nodes[i]
	h.index[h.nodes[i].poly], h.index[h.nodes[j].poly] = i, j
}
func (h *polyHeap) Push(x any) {
	n := x.(polyNode)
	h.index[n.poly] = len(h.nodes)
	h.nodes = append(h.nodes, n)
}
func (h *polyHeap) Pop() any {
	last := len(h.nodes) - 1
	n := h.nodes[last]
	h.nodes = h.nodes[:last]
	h.index[n.poly] = -1
	return n
}

// NavMeshQuery keeps a single caller's frontier between fixed work slices.
type NavMeshQuery struct {
	mesh                *NavMesh2D
	start, goal         mathx.Vec2
	profile             navigation2d.QueryProfile
	startPoly, goalPoly int
	result              navigation2d.PathResult
	open                polyHeap
	parents             map[int]int
	portals             map[int]NavPortal
}

func (m *NavMesh2D) BeginPath(request, generation uint64, start, goal mathx.Vec2, profile navigation2d.QueryProfile) *NavMeshQuery {
	q := &NavMeshQuery{mesh: m, start: start, goal: goal, profile: profile,
		result: navigation2d.PathResult{RequestID: request, Generation: generation, SourceRevision: m.Revision(), Status: navigation2d.NavQueued}}
	if !(profile.AgentRadius >= 0 && profile.AgentRadius <= m.AgentRadius) {
		q.result.Status, q.result.Reason = navigation2d.NavInvalid, "query radius exceeds baked clearance or is invalid"
		return q
	}
	q.startPoly, q.goalPoly = m.findContainingPoly(start, profile.Mask), m.findContainingPoly(goal, profile.Mask)
	if q.startPoly < 0 || q.goalPoly < 0 {
		q.result.Status, q.result.Reason = navigation2d.NavInvalid, "start or goal is outside NavMesh polygons available to this profile"
		return q
	}
	if q.startPoly == q.goalPoly {
		q.result.Status = navigation2d.NavSuccess
		q.result.TotalCost = goal.Sub(start).Len() * m.Polygons[q.startPoly].Cost
		return q
	}
	q.open.index = map[int]int{}
	q.open.Push(polyNode{poly: q.startPoly})
	q.parents = make(map[int]int)
	q.portals = make(map[int]NavPortal)
	return q
}

// Matches reports whether the query can continue on the current source.
func (q *NavMeshQuery) Matches(m *NavMesh2D, start, goal mathx.Vec2, profile navigation2d.QueryProfile) bool {
	return q != nil && q.mesh == m && q.result.SourceRevision == m.Revision() && q.start == start && q.goal == goal && q.profile == profile
}

func (q *NavMeshQuery) Clone() *NavMeshQuery {
	if q == nil {
		return nil
	}
	out := *q
	out.open.nodes, out.open.index = slices.Clone(q.open.nodes), maps.Clone(q.open.index)
	out.parents, out.portals = maps.Clone(q.parents), maps.Clone(q.portals)
	return &out
}

func (q *NavMeshQuery) Cancel() {
	if q.result.Status == navigation2d.NavQueued || q.result.Status == navigation2d.NavRunning {
		q.result.Status, q.result.Reason = navigation2d.NavCancelled, "navigation query cancelled"
		q.open, q.parents, q.portals = polyHeap{}, nil, nil
	}
}

// Step spends at most budget polygon expansions. Expansions reports work
// done by this call, so several queries can share one simulation allowance.
func (q *NavMeshQuery) Step(budget int, dst []mathx.Vec2) navigation2d.PathResult {
	m := q.mesh
	q.result.Expansions = 0
	if m.Revision() != q.result.SourceRevision && q.result.Status != navigation2d.NavCancelled {
		q.result.Status, q.result.Reason = navigation2d.NavStale, "navigation geometry changed"
	}
	if q.result.Status == navigation2d.NavQueued || q.result.Status == navigation2d.NavRunning {
		if budget <= 0 {
			return q.result
		}
		for q.open.Len() > 0 && q.result.Expansions < budget {
			cur := heap.Pop(&q.open).(polyNode)
			q.result.Expansions++
			if cur.poly == q.goalPoly {
				q.result.Status, q.result.Reason, q.result.TotalCost = navigation2d.NavSuccess, "", cur.g
				break
			}
			for _, edge := range m.Adjacency[cur.poly] {
				next := &m.Polygons[edge.ToPoly]
				if edge.disabled || next.Disabled || q.profile.Mask != 0 && next.Tags != 0 && next.Tags&q.profile.Mask == 0 {
					continue
				}
				cost := cur.g + edge.Cost
				if idx, seen := q.open.index[edge.ToPoly]; seen {
					if idx < 0 || q.open.nodes[idx].g <= cost {
						continue
					}
					q.open.nodes[idx].g = cost
					heap.Fix(&q.open, idx)
				} else {
					heap.Push(&q.open, polyNode{poly: edge.ToPoly, g: cost})
				}
				q.parents[edge.ToPoly], q.portals[edge.ToPoly] = cur.poly, edge
			}
		}
		if q.result.Status != navigation2d.NavSuccess {
			if q.open.Len() == 0 {
				q.result.Status, q.result.Reason = navigation2d.NavUnreachable, "no polygon corridor connects start and goal"
			} else {
				q.result.Status, q.result.Reason = navigation2d.NavRunning, "navmesh expansion budget reached"
			}
		}
	}
	r := q.result
	if r.Status == navigation2d.NavSuccess {
		if q.startPoly == q.goalPoly {
			r.Waypoints = append(dst[:0], q.start, q.goal)
		} else {
			r.Waypoints = m.buildCorridorWaypoints(q.start, q.goal, q.startPoly, q.goalPoly, q.parents, q.portals, q.profile.SmoothPath, dst)
		}
	}
	return r
}

func (m *NavMesh2D) QueryPath(start, goal mathx.Vec2, profile navigation2d.QueryProfile, dst []mathx.Vec2) navigation2d.PathResult {
	budget := profile.MaxExpansions
	if budget <= 0 {
		budget = 512
	}
	return m.BeginPath(0, 0, start, goal, profile).Step(budget, dst)
}

func (m *NavMesh2D) buildCorridorWaypoints(start, goal mathx.Vec2, startPoly, goalPoly int, cameFrom map[int]int, portals map[int]NavPortal, smooth bool, dst []mathx.Vec2) []mathx.Vec2 {
	var chain []int
	for cur := goalPoly; cur != startPoly; cur = cameFrom[cur] {
		chain = append(chain, cur)
	}
	slices.Reverse(chain)

	out := append(dst[:0], start)
	if !smooth {
		for _, id := range chain {
			p := portals[id]
			out = append(out, p.Left.Add(p.Right).Scale(.5))
		}
		return append(out, goal)
	}

	// Orient each gate relative to travel. Its endpoints may be authored in either order.
	gates := make([]NavPortal, 0, len(chain)+1)
	from := startPoly
	for _, id := range chain {
		p := portals[id]
		if shapes2d.Orientation(m.Polygons[from].Center, m.Polygons[id].Center, p.Left) < shapes2d.Orientation(m.Polygons[from].Center, m.Polygons[id].Center, p.Right) {
			p.Left, p.Right = p.Right, p.Left
		}
		gates = append(gates, p)
		from = id
	}
	gates = append(gates, NavPortal{Left: goal, Right: goal})
	apex, left, right := start, start, start
	leftIndex, rightIndex := -1, -1
	for i := 0; i < len(gates); i++ {
		gate := gates[i]
		if shapes2d.Orientation(apex, right, gate.Right) >= 0 {
			if apex == right || shapes2d.Orientation(apex, left, gate.Right) < 0 {
				right, rightIndex = gate.Right, i
			} else {
				out = append(out, left)
				apex, right = left, left
				rightIndex = leftIndex
				i = leftIndex
				continue
			}
		}
		if shapes2d.Orientation(apex, left, gate.Left) <= 0 {
			if apex == left || shapes2d.Orientation(apex, right, gate.Left) > 0 {
				left, leftIndex = gate.Left, i
			} else {
				out = append(out, right)
				apex, left = right, right
				leftIndex = rightIndex
				i = rightIndex
			}
		}
	}
	if out[len(out)-1] != goal {
		out = append(out, goal)
	}
	return out
}
