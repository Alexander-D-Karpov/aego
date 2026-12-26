package tiles

import (
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

type staticTileEntry struct {
	chunk     *Chunk
	revision  uint64
	assets    uint32
	grid      GridSpec
	settings  TilemapCollider2D
	geometry  *physics2d.StaticChunk
	base      *physics2d.StaticChunk
	neighbors [9]*physics2d.StaticChunk
	hasChains bool
	seen      bool
}

type staticTiles struct {
	geometry       map[physics2d.StaticChunkID]*authoredStatic
	geometryOwners []ids.NodeID
	scene          *scene.Scene
	cache          map[physics2d.StaticChunkID]*staticTileEntry
	owners         []ids.NodeID
	coords         []ChunkCoord
}

func (s *staticTiles) VisitStaticChunks(visit func(*physics2d.StaticChunk)) {
	s.visitAuthored(visit)
	res := s.scene.Resolver()
	if res == nil {
		return
	}
	s.owners = s.owners[:0]
	scene.Query1[TilemapCollider2D](s.scene).Each(func(h scene.NodeHandle, c *TilemapCollider2D) {
		if c.Enabled && s.scene.EffectiveEnabled(h) {
			s.owners = append(s.owners, s.scene.ID(h))
		}
	})
	slices.SortFunc(s.owners, compareLevelIDs)
	for _, owner := range s.owners {
		h := s.scene.Handle(owner)
		c, _ := scene.Get[TilemapCollider2D](s.scene, h)
		tm, ok := scene.Get[Tilemap2D](s.scene, h)
		if !ok {
			continue
		}
		layer, err := tm.LayerStateChecked()
		if err != nil {
			// Keep the accepted collider until a complete replacement decodes.
			s.coords = s.coords[:0]
			for id := range s.cache {
				if id.Node == h {
					s.coords = append(s.coords, ChunkCoord{X: id.X, Y: id.Y})
				}
			}
			slices.SortFunc(s.coords, compareChunkCoords)
			for _, coord := range s.coords {
				e := s.cache[physics2d.StaticChunkID{Node: h, X: coord.X, Y: coord.Y}]
				e.seen = true
				visit(e.geometry)
			}
			continue
		}
		s.coords = layer.ChunkCoords(s.coords[:0])
		for _, coord := range s.coords {
			id := physics2d.StaticChunkID{Node: h, X: coord.X, Y: coord.Y}
			chunk := layer.Chunk(coord)
			e := s.cache[id]
			if e == nil || e.chunk != chunk || e.revision != chunk.Revision || e.assets != res.Generation() || e.grid != layer.Grid || e.settings != *c {
				out := &physics2d.StaticChunk{ID: id}
				for _, group := range buildChunkColliders(layer, coord, func(a ids.AssetID) *asset.TileSetDoc { return loadTileSetDoc(res, a) }, c.OneWay) {
					out.Groups = append(out.Groups, staticSurface(c, group))
				}
				e = &staticTileEntry{chunk: chunk, revision: chunk.Revision, assets: res.Generation(), grid: layer.Grid, settings: *c, base: out, geometry: out}
				for _, g := range out.Groups {
					if len(g.Chains) > 0 {
						e.hasChains = true
						break
					}
				}
				s.cache[id] = e
			}
			e.seen = true
		}
		for _, coord := range s.coords {
			id := physics2d.StaticChunkID{Node: h, X: coord.X, Y: coord.Y}
			e := s.cache[id]
			if e.hasChains {
				var neighbors [9]*physics2d.StaticChunk
				for i := range neighbors {
					adjacent := id
					adjacent.X += int32(i%3) - 1
					adjacent.Y += int32(i/3) - 1
					if n := s.cache[adjacent]; n != nil && n.seen && n.hasChains {
						neighbors[i] = n.base
					}
				}
				if e.neighbors != neighbors {
					e.geometry = stitchTileChains(e.base, neighbors)
					e.neighbors = neighbors
				}
			}
			visit(e.geometry)
		}
	}
	for k, e := range s.cache {
		if !e.seen {
			delete(s.cache, k)
		}
		e.seen = false
	}
}

func staticSurface(c *TilemapCollider2D, g MergedCollider) physics2d.StaticSurface {
	m := g.Surface
	// A tile without authored physical properties inherits the layer defaults.
	layer, mask := c.Layer, uint32(c.Mask)
	if m.Layer != 0 || m.Overrides&asset.TileOverrideLayer != 0 {
		layer = int32(m.Layer)
	}
	if m.Mask != 0 || m.Overrides&asset.TileOverrideMask != 0 {
		mask &= m.Mask
	}
	friction, bounce := c.Friction, c.Restitution
	if m.Friction != 0 || m.Overrides&asset.TileOverrideFriction != 0 {
		friction = m.Friction
	}
	if m.Restitution != 0 || m.Overrides&asset.TileOverrideRestitution != 0 {
		bounce = m.Restitution
	}
	s := physics2d.StaticSurface{Layer: uint8(layer), Mask: mask, Friction: friction, Restitution: bounce, Sensor: m.Sensor, OneWay: c.OneWay || m.OneWay, Chains: g.Chains}
	if !s.OneWay {
		s.Polygons = g.Polygons
		return s
	}
	up := m.OneWayDir
	if up == (mathx.Vec2{}) {
		up = mathx.V2(0, -1)
	}
	for _, poly := range g.Polygons {
		s.Chains = appendFacingEdges(s.Chains, poly, up)
	}
	return s
}

func appendFacingEdges(dst [][]mathx.Vec2, poly []mathx.Vec2, up mathx.Vec2) [][]mathx.Vec2 {
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		edge := b.Sub(a)
		if mathx.V2(edge.Y, -edge.X).Dot(up) > 0 {
			dst = append(dst, []mathx.Vec2{a, b})
		}
	}
	return dst
}

// Authored meshes use the same decomposition for their geometry provider and their fixed-step bodies.
type authoredStatic struct {
	chunk        *physics2d.StaticChunk
	polygon      []PolygonVertex
	curve        []BezierPoint
	width, miter float32
	closed       bool
	subdivisions int32
	seen         bool
}

func (s *staticTiles) visitAuthored(visit func(*physics2d.StaticChunk)) {
	sc := s.scene
	s.geometryOwners = s.geometryOwners[:0]
	scene.Query1[PolygonMesh2D](sc).Each(func(h scene.NodeHandle, p *PolygonMesh2D) {
		if p.GenerateCollision && sc.EffectiveEnabled(h) {
			s.geometryOwners = append(s.geometryOwners, sc.ID(h))
		}
	})
	scene.Query1[SplineMesh2D](sc).Each(func(h scene.NodeHandle, p *SplineMesh2D) {
		if p.GenerateCollision && sc.EffectiveEnabled(h) {
			s.geometryOwners = append(s.geometryOwners, sc.ID(h))
		}
	})
	slices.SortFunc(s.geometryOwners, compareLevelIDs)
	s.geometryOwners = slices.Compact(s.geometryOwners)
	if len(s.geometryOwners) > 0 && s.geometry == nil {
		s.geometry = make(map[physics2d.StaticChunkID]*authoredStatic)
	}
	get := func(h scene.NodeHandle, kind string) *authoredStatic {
		id := physics2d.StaticChunkID{Node: h, Source: kind}
		e := s.geometry[id]
		if e == nil {
			e = &authoredStatic{chunk: &physics2d.StaticChunk{ID: id}}
			s.geometry[id] = e
		}
		e.seen = true
		return e
	}
	for _, owner := range s.geometryOwners {
		h := sc.Handle(owner)
		if p, ok := scene.Get[PolygonMesh2D](sc, h); ok && p.GenerateCollision {
			e := get(h, NamePolygonMesh)
			if !slices.Equal(e.polygon, p.Vertices) {
				e.polygon = append(e.polygon[:0], p.Vertices...)
				pieces, err := p.CollisionPieces()
				if err == nil {
					e.publish(pieces)
				}
			}
			visit(e.chunk)
		}
		if p, ok := scene.Get[SplineMesh2D](sc, h); ok && p.GenerateCollision {
			e := get(h, NameSplineMesh)
			if e.closed != p.Curve.Closed || e.subdivisions != p.Curve.Subdivisions || e.width != p.Width || e.miter != p.MiterLimit || !slices.Equal(e.curve, p.Curve.Points) {
				e.curve = append(e.curve[:0], p.Curve.Points...)
				e.closed, e.subdivisions, e.width, e.miter = p.Curve.Closed, p.Curve.Subdivisions, p.Width, p.MiterLimit
				_, _, pieces, err := p.BuildSplineStrip()
				if err == nil {
					e.publish(pieces)
				}
			}
			visit(e.chunk)
		}
	}
	for k, e := range s.geometry {
		if !e.seen {
			delete(s.geometry, k)
		}
		e.seen = false
	}
}

func (e *authoredStatic) publish(pieces [][]mathx.Vec2) {
	e.chunk = &physics2d.StaticChunk{ID: e.chunk.ID, Groups: []physics2d.StaticSurface{{Mask: ^uint32(0), Friction: 0.6, Polygons: pieces}}}
}

// Only a unique, consistently oriented continuation with matching physics properties can supply the ghost point used by the collision solver.
func stitchTileChains(base *physics2d.StaticChunk, neighbors [9]*physics2d.StaticChunk) *physics2d.StaticChunk {
	type endpoint struct {
		point            mathx.Vec2
		layer            uint8
		mask             uint32
		friction, bounce float32
		sensor, oneWay   bool
	}
	type junction struct {
		prev, next   mathx.Vec2
		starts, ends int
	}
	key := func(g *physics2d.StaticSurface, p mathx.Vec2) endpoint {
		return endpoint{p, g.Layer, g.Mask, g.Friction, g.Restitution, g.Sensor, g.OneWay}
	}
	joints := make(map[endpoint]junction)
	for _, chunk := range neighbors {
		if chunk == nil {
			continue
		}
		for i := range chunk.Groups {
			g := &chunk.Groups[i]
			for _, points := range g.Chains {
				n := len(points)
				first, last := key(g, points[0]), key(g, points[n-1])
				j := joints[first]
				j.starts++
				j.next = points[1]
				joints[first] = j
				j = joints[last]
				j.ends++
				j.prev = points[n-2]
				joints[last] = j
			}
		}
	}
	out := *base
	out.Groups = slices.Clone(base.Groups)
	for i := range out.Groups {
		g := &out.Groups[i]
		for index, points := range g.Chains {
			a, b := joints[key(g, points[0])], joints[key(g, points[len(points)-1])]
			n := physics2d.ChainNeighbors{}
			if a.starts == 1 && a.ends == 1 && a.prev != points[1] {
				n.Prev, n.HasPrev = a.prev, true
			}
			if b.starts == 1 && b.ends == 1 && b.next != points[len(points)-2] {
				n.Next, n.HasNext = b.next, true
			}
			if n.HasPrev || n.HasNext {
				if g.ChainNeighbors == nil {
					g.ChainNeighbors = make([]physics2d.ChainNeighbors, len(g.Chains))
				}
				g.ChainNeighbors[index] = n
			}
		}
	}
	return &out
}
