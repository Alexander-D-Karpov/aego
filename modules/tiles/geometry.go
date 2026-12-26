package tiles

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/mathx"
)

type TangentMode uint8

const (
	TangentFree TangentMode = iota
	TangentAligned
	TangentMirrored
)

type BezierPoint struct {
	Position mathx.Vec2  `aego:"position"`
	In       mathx.Vec2  `aego:"in"`  // Local control offset relative to Position
	Out      mathx.Vec2  `aego:"out"` // Local control offset relative to Position
	Mode     TangentMode `aego:"mode"`
}

// SetHandle updates In or Out while enforcing Aligned / Mirrored tangent constraints.
func (p *BezierPoint) SetHandle(isOut bool, offset mathx.Vec2) {
	if isOut {
		p.Out = offset
		switch p.Mode {
		case TangentMirrored:
			p.In = offset.Neg()
		case TangentAligned:
			if l := offset.Len(); l > 1e-6 {
				p.In = offset.Scale(-p.In.Len() / l)
			}
		}
	} else {
		p.In = offset
		switch p.Mode {
		case TangentMirrored:
			p.Out = offset.Neg()
		case TangentAligned:
			if l := offset.Len(); l > 1e-6 {
				p.Out = offset.Scale(-p.Out.Len() / l)
			}
		}
	}
}

type Curve2D struct {
	Points       []BezierPoint `aego:"points"`
	Closed       bool          `aego:"closed"`
	Subdivisions int32         `aego:"subdivisions,min=1,max=128"`

	cachePoints []BezierPoint
	cacheClosed bool
	cacheSteps  int32
	cacheErr    error
	cacheRev    uint64
	revision    uint64
	arcSamples  []mathx.Vec2
	arcTangents []mathx.Vec2
	arcLengths  []float32
}

func EvalCubicBezier(p0, p1, p2, p3 mathx.Vec2, t float32) mathx.Vec2 {
	u := 1 - t
	tt := t * t
	uu := u * u
	uuu := uu * u
	ttt := tt * t
	return p0.Scale(uuu).
		Add(p1.Scale(3 * uu * t)).
		Add(p2.Scale(3 * u * tt)).
		Add(p3.Scale(ttt))
}

func EvalCubicTangent(p0, p1, p2, p3 mathx.Vec2, t float32) mathx.Vec2 {
	u := 1 - t
	d := p1.Sub(p0).Scale(3 * u * u).
		Add(p2.Sub(p1).Scale(6 * u * t)).
		Add(p3.Sub(p2).Scale(3 * t * t))
	if d.LenSq() < 1e-12 {
		return p3.Sub(p0).Normalized()
	}
	return d.Normalized()
}

// SplitCubicBezier subdivides at t in (0,1) using de Casteljau's algorithm, preserving the curve.
func SplitCubicBezier(a, b BezierPoint, t float32) (leftA, mid, rightB BezierPoint) {
	t = mathx.Clamp(t, 0, 1)
	p0 := a.Position
	p1 := a.Position.Add(a.Out)
	p2 := b.Position.Add(b.In)
	p3 := b.Position

	q0 := p0.Lerp(p1, t)
	q1 := p1.Lerp(p2, t)
	q2 := p2.Lerp(p3, t)

	r0 := q0.Lerp(q1, t)
	r1 := q1.Lerp(q2, t)
	s := r0.Lerp(r1, t)

	leftA = a
	leftA.Out = q0.Sub(p0)
	if leftA.Mode == TangentMirrored && leftA.Out != leftA.In.Neg() {
		leftA.Mode = TangentAligned
	}

	mid = BezierPoint{
		Position: s,
		In:       r0.Sub(s),
		Out:      r1.Sub(s),
		Mode:     TangentAligned,
	}

	rightB = b
	rightB.In = q2.Sub(p3)
	if rightB.Mode == TangentMirrored && rightB.In != rightB.Out.Neg() {
		rightB.Mode = TangentAligned
	}
	return leftA, mid, rightB
}

func (c *Curve2D) SegmentCount() int {
	n := len(c.Points)
	if n < 2 {
		return 0
	}
	if c.Closed {
		return n
	}
	return n - 1
}

func (c *Curve2D) SegmentPoints(seg int) (p0, p1, p2, p3 mathx.Vec2) {
	n := len(c.Points)
	a := c.Points[seg%n]
	b := c.Points[(seg+1)%n]
	return a.Position, a.Position.Add(a.Out), b.Position.Add(b.In), b.Position
}

// SplitSegment inserts a point at t in (0,1) while preserving the curve.
func (c *Curve2D) SplitSegment(seg int, t float32) bool {
	if seg < 0 || seg >= c.SegmentCount() || !(t > 0 && t < 1) {
		return false
	}
	n := len(c.Points)
	i0 := seg
	i1 := (seg + 1) % n
	leftA, mid, rightB := SplitCubicBezier(c.Points[i0], c.Points[i1], t)
	c.Points[i0] = leftA
	c.Points[i1] = rightB
	c.Points = slices.Insert(c.Points, i0+1, mid)
	c.revision++
	return true
}

func (c *Curve2D) Touch() {
	c.revision++
}

// MaxCurveSamples includes the final endpoint (also present for a closed seam).
const MaxCurveSamples = 65536

func (c *Curve2D) ensureCache() error {
	segs := c.SegmentCount()
	steps := int(c.Subdivisions)
	if steps <= 0 {
		steps = 16
	}
	steps = min(steps, 128)
	if segs > (MaxCurveSamples-1)/steps {
		return errors.New("curve exceeds the 65536 sample limit")
	}
	// Schema edits can replace points or modify a handle without calling Touch.
	if c.cacheRev != 0 && c.cacheRev == c.revision && c.cacheSteps == c.Subdivisions &&
		c.cacheClosed == c.Closed && slices.Equal(c.cachePoints, c.Points) {
		return c.cacheErr
	}
	if c.cacheRev == c.revision {
		c.revision++
	}
	c.cacheRev = c.revision
	c.cacheSteps, c.cacheClosed = c.Subdivisions, c.Closed
	c.cachePoints = slices.Clone(c.Points)
	c.cacheErr = nil
	// A copied component can still read the previous cache.
	c.arcSamples, c.arcTangents, c.arcLengths = nil, nil, nil
	if segs == 0 {
		return nil
	}

	var total float32
	for s := range segs {
		p0, p1, p2, p3 := c.SegmentPoints(s)
		startStep := 0
		if s > 0 {
			startStep = 1
		}
		for k := startStep; k <= steps; k++ {
			t := float32(k) / float32(steps)
			pt := EvalCubicBezier(p0, p1, p2, p3, t)
			tan := EvalCubicTangent(p0, p1, p2, p3, t)
			if len(c.arcSamples) > 0 {
				previous := c.arcSamples[len(c.arcSamples)-1]
				if pt == previous {
					continue
				}
				total += pt.Sub(previous).Len()
				if math.IsNaN(float64(total)) || math.IsInf(float64(total), 0) {
					c.cacheErr = errors.New("curve sample distance is not finite")
					return c.cacheErr
				}
			}
			c.arcSamples = append(c.arcSamples, pt)
			c.arcTangents = append(c.arcTangents, tan)
			c.arcLengths = append(c.arcLengths, total)
		}
	}
	return nil
}

func (c *Curve2D) Length() float32 {
	if c.ensureCache() != nil {
		return 0
	}
	if len(c.arcLengths) == 0 {
		return 0
	}
	return c.arcLengths[len(c.arcLengths)-1]
}

// SampleByDistance evaluates position and tangent at arc-length dist in [0, Length()].
func (c *Curve2D) SampleByDistance(dist float32) (pos, tangent mathx.Vec2) {
	if c.ensureCache() != nil {
		return mathx.Vec2{}, mathx.V2(1, 0)
	}
	n := len(c.arcSamples)
	if n == 0 {
		return mathx.Vec2{}, mathx.V2(1, 0)
	}
	if n == 1 || dist <= 0 {
		return c.arcSamples[0], c.arcTangents[0]
	}
	total := c.arcLengths[n-1]
	if dist >= total {
		return c.arcSamples[n-1], c.arcTangents[n-1]
	}
	idx, _ := slices.BinarySearch(c.arcLengths, dist)
	if idx <= 0 {
		return c.arcSamples[0], c.arcTangents[0]
	}
	l0, l1 := c.arcLengths[idx-1], c.arcLengths[idx]
	span := l1 - l0
	if span <= 1e-6 {
		return c.arcSamples[idx], c.arcTangents[idx]
	}
	alpha := (dist - l0) / span
	return c.arcSamples[idx-1].Lerp(c.arcSamples[idx], alpha),
		c.arcTangents[idx-1].Lerp(c.arcTangents[idx], alpha).Normalized()
}

// PolygonVertex holds a stable ID so UV/colors survive vertex insertions and deletions.
type PolygonVertex struct {
	ID       int32       `aego:"id"`
	Position mathx.Vec2  `aego:"position"`
	UV       mathx.Vec2  `aego:"uv"`
	Color    mathx.Color `aego:"color"`
}

type PolygonMesh2D struct {
	Vertices          []PolygonVertex `aego:"vertices"`
	GenerateCollision bool            `aego:"generateCollision"`
	NextVertexID      int32           `aego:"nextVertexID"`
}

func (p *PolygonMesh2D) Validate() error {
	if len(p.Vertices) > shapes2d.MaxContourPoints {
		return shapes2d.ErrBudget
	}
	pts := make([]mathx.Vec2, len(p.Vertices))
	seen := make(map[int32]bool, len(p.Vertices))
	for i, v := range p.Vertices {
		if v.ID <= 0 || seen[v.ID] {
			return errors.New("polygon vertices must have unique nonzero IDs")
		}
		for _, channel := range [...]float32{v.UV.X, v.UV.Y, v.Color.R, v.Color.G, v.Color.B, v.Color.A} {
			if math.IsNaN(float64(channel)) || math.IsInf(float64(channel), 0) {
				return fmt.Errorf("polygon vertex %d has a non-finite UV or color", v.ID)
			}
		}
		seen[v.ID] = true
		pts[i] = v.Position
	}
	return shapes2d.ValidateContour(pts, true)
}

// SplitEdge inserts an interpolated vertex after the stable ID, including on the closing edge.
func (p *PolygonMesh2D) SplitEdge(after int32, t float32) (int32, error) {
	if !(t > 0 && t < 1) || len(p.Vertices) >= shapes2d.MaxContourPoints {
		return 0, errors.New("edge split needs a fraction inside (0,1) and room for another vertex")
	}
	if err := p.Validate(); err != nil {
		return 0, err
	}
	index := -1
	id := max(int64(1), int64(p.NextVertexID))
	for i, v := range p.Vertices {
		id = max(id, int64(v.ID)+1)
		if v.ID == after {
			index = i
		}
	}
	if index < 0 || id >= math.MaxInt32 {
		return 0, errors.New("missing edge start or exhausted polygon vertex IDs")
	}
	a, b := p.Vertices[index], p.Vertices[(index+1)%len(p.Vertices)]
	insert := PolygonVertex{ID: int32(id), Position: a.Position.Lerp(b.Position, t), UV: a.UV.Lerp(b.UV, t), Color: a.Color.Lerp(b.Color, t)}
	candidate := *p
	candidate.Vertices = slices.Insert(slices.Clone(p.Vertices), index+1, insert)
	candidate.NextVertexID = int32(id + 1)
	if err := candidate.Validate(); err != nil {
		return 0, err
	}
	*p = candidate
	return insert.ID, nil
}

func (p *PolygonMesh2D) CollisionPieces() ([][]mathx.Vec2, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	pts := make([]mathx.Vec2, len(p.Vertices))
	for i, v := range p.Vertices {
		pts[i] = v.Position
	}
	pieces := DecomposeToMax8(pts)
	if len(pieces) == 0 {
		return nil, errors.New("polygon collision decomposition failed")
	}
	return pieces, nil
}

type SplineMesh2D struct {
	Curve             Curve2D `aego:"curve"`
	Width             float32 `aego:"width,min=0.01"`
	MiterLimit        float32 `aego:"miterLimit,min=1"`
	GenerateCollision bool    `aego:"generateCollision"`
}

// BuildSplineStrip generates ribbon vertices, arc-length UVs and matching convex colliders from one curve revision.
func (s *SplineMesh2D) BuildSplineStrip() (vertices []mathx.Vec2, uvs []mathx.Vec2, colliders [][]mathx.Vec2, err error) {
	if err := s.Curve.ensureCache(); err != nil {
		return nil, nil, nil, err
	}
	n := len(s.Curve.arcSamples)
	if n < 2 || s.Curve.arcLengths[n-1] == 0 {
		return nil, nil, nil, errors.New("spline needs at least two distinct samples")
	}
	if math.IsNaN(float64(s.Width)) || math.IsInf(float64(s.Width), 0) || math.IsNaN(float64(s.MiterLimit)) || math.IsInf(float64(s.MiterLimit), 0) {
		return nil, nil, nil, errors.New("spline width and miter limit must be finite")
	}
	halfW := s.Width * 0.5
	if halfW <= 0 {
		halfW = 0.5
	}
	miterLim := s.MiterLimit
	if miterLim < 1 {
		miterLim = 2
	}
	left := make([]mathx.Vec2, n)
	right := make([]mathx.Vec2, n)
	vertices = make([]mathx.Vec2, 0, n*2)
	uvs = make([]mathx.Vec2, 0, n*2)

	points := s.Curve.arcSamples
	for i, pt := range points {
		prev, next := max(0, i-1), min(n-1, i+1)
		if s.Curve.Closed && (i == 0 || i == n-1) {
			prev, next = n-2, 1
		}
		before := pt.Sub(points[prev]).Normalized()
		after := points[next].Sub(pt).Normalized()
		if before.LenSq() == 0 {
			before = after
		}
		if after.LenSq() == 0 {
			after = before
		}
		// The two offset edges meet on the angle bisector. At a reversal there is no intersection, so use the outgoing edge normal.
		direction := before.Add(after).Normalized()
		projection := direction.Dot(after)
		offsetLength := halfW
		if projection > 1e-6 {
			offsetLength = halfW / max(projection, 1/miterLim)
		} else {
			direction = after
		}
		offset := mathx.V2(-direction.Y, direction.X).Scale(offsetLength)
		left[i] = pt.Add(offset)
		right[i] = pt.Sub(offset)
		u := s.Curve.arcLengths[i]
		vertices = append(vertices, left[i], right[i])
		uvs = append(uvs, mathx.V2(u, 0), mathx.V2(u, 1))
	}

	if s.GenerateCollision {
		for i := 0; i+1 < n; i++ {
			quad := []mathx.Vec2{left[i], right[i], right[i+1], left[i+1]}
			shapes2d.EnsureCCW(quad)
			if err := shapes2d.ValidateContour(quad, true); err != nil {
				return nil, nil, nil, fmt.Errorf("spline collision segment %d: %w", i, err)
			}
			if shapes2d.IsConvex(quad) {
				colliders = append(colliders, quad)
			} else {
				pieces := DecomposeToMax8(quad)
				if len(pieces) != 2 {
					return nil, nil, nil, fmt.Errorf("spline collision segment %d cannot be triangulated", i)
				}
				colliders = append(colliders, pieces...)
			}
		}
	}
	return vertices, uvs, colliders, nil
}
