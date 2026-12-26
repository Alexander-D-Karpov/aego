package systems

import (
	"fmt"
	"reflect"
	"slices"

	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/physics/world"
)

// The source owns the immutable geometry, and Sim owns the corresponding bodies.
type staticRecord struct {
	chunk     *physics2d.StaticChunk
	transform mathx.Mat3
	bodies    []world.BodyHandle
}

func (m *Sim) SetStaticSource(source func() physics2d.StaticGeometry) { m.staticSource = source }

func (m *Sim) syncStatic() {
	if m.staticSource == nil {
		return
	}
	source := m.staticSource()
	if source == nil && len(m.static) == 0 {
		return
	}
	if m.staticIndex == nil {
		m.staticIndex = make(map[physics2d.StaticChunkID]staticRecord)
	}
	for _, r := range m.static {
		m.staticIndex[r.chunk.ID] = r
	}
	old := m.static
	m.nextStatic = m.nextStatic[:0]
	if source != nil {
		if m.staticVisit == nil {
			m.staticVisit = m.syncStaticChunk
		}
		source.VisitStaticChunks(m.staticVisit)
	}
	// Use the previous publication order for removals so handles recycle deterministically.
	for _, r := range old {
		if _, abandoned := m.staticIndex[r.chunk.ID]; abandoned {
			m.removeStatic(r)
			m.resolve(r.chunk.ID.Node, staticKey(r.chunk.ID))
		}
	}
	clear(m.staticIndex)
	clear(old)
	m.static, m.nextStatic = m.nextStatic, old[:0]
}

func (m *Sim) syncStaticChunk(chunk *physics2d.StaticChunk) {
	prior, exists := m.staticIndex[chunk.ID]
	delete(m.staticIndex, chunk.ID)
	transform := m.s.World(chunk.ID.Node)
	if exists && prior.transform == transform && (prior.chunk == chunk || reflect.DeepEqual(prior.chunk.Groups, chunk.Groups)) {
		prior.chunk = chunk
		m.nextStatic = append(m.nextStatic, prior)
		return
	}
	rec, err := m.createStatic(chunk, transform)
	if err != nil {
		m.removeStatic(rec)
		m.report(chunk.ID.Node, staticKey(chunk.ID), CodeGeometry, err.Error(), true)
		if exists {
			m.nextStatic = append(m.nextStatic, prior)
		}
		return
	}
	if exists {
		m.removeStatic(prior)
	}
	m.resolve(chunk.ID.Node, staticKey(chunk.ID))
	m.nextStatic = append(m.nextStatic, rec)
}

func staticKey(id physics2d.StaticChunkID) string {
	return fmt.Sprintf("geometry/%s/%d/%d", id.Source, id.X, id.Y)
}

func (m *Sim) removeStatic(r staticRecord) {
	for _, h := range r.bodies {
		m.w.DestroyBody(h)
	}
}

func (m *Sim) createStatic(chunk *physics2d.StaticChunk, transform mathx.Mat3) (staticRecord, error) {
	rec := staticRecord{chunk: chunk, transform: transform}
	offset := mathx.V2(transform[6], transform[7])
	transform[6], transform[7] = 0, 0
	mirrored := transform[0]*transform[4]-transform[1]*transform[3] < 0
	owner := Pack(chunk.ID.Node)
	for _, g := range chunk.Groups {
		if len(g.Polygons)+len(g.Chains) == 0 {
			continue
		}
		b := world.DefaultBodyDef()
		b.Type, b.Position, b.Layer, b.Mask, b.UserData = world.Static, offset, g.Layer, g.Mask, owner
		h, err := m.w.CreateBody(b)
		if err != nil {
			return rec, err
		}
		rec.bodies = append(rec.bodies, h)
		add := func(geometry world.Geometry) error {
			d := world.DefaultShapeDef(geometry)
			d.Friction, d.Restitution, d.OneSided, d.IsTrigger, d.UserData = g.Friction, g.Restitution, g.OneWay, g.Sensor, owner
			_, err := m.w.AddShape(h, d)
			return err
		}
		for _, points := range g.Polygons {
			poly := world.Polygon{N: len(points)}
			if poly.N > len(poly.Pts) {
				return rec, fmt.Errorf("static polygon has %d vertices", poly.N)
			}
			for i, p := range points {
				poly.Pts[i] = transform.Apply(p)
			}
			if err := add(poly); err != nil {
				return rec, err
			}
		}
		for index, points := range g.Chains {
			chain := world.Chain{Pts: make([]mathx.Vec2, len(points))}
			for i, p := range points {
				chain.Pts[i] = transform.Apply(p)
			}
			if index < len(g.ChainNeighbors) {
				n := g.ChainNeighbors[index]
				chain.HasGhostPrev, chain.HasGhostNext = n.HasPrev, n.HasNext
				if n.HasPrev {
					chain.GhostPrev = transform.Apply(n.Prev)
				}
				if n.HasNext {
					chain.GhostNext = transform.Apply(n.Next)
				}
			}
			if mirrored && g.OneWay {
				slices.Reverse(chain.Pts)
				chain.GhostPrev, chain.GhostNext = chain.GhostNext, chain.GhostPrev
				chain.HasGhostPrev, chain.HasGhostNext = chain.HasGhostNext, chain.HasGhostPrev
			}
			if err := add(chain); err != nil {
				return rec, err
			}
		}
	}
	return rec, nil
}
