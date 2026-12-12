package tiles

import (
	"math"

	"aego/asset"
	"aego/core/ids"
	"aego/core/mathx"
	"aego/scene"
)

// PlacedTileNavigation queries a tile grid using world-space points and clearance.
type PlacedTileNavigation struct {
	grid            *NavGrid2D
	world, inverse  mathx.Mat3
	clearanceScale  float32
	revision        uint64
	seen            uint64
	assetGeneration uint32
}

// NewPlacedTileNavigation builds a world-space view for a nonsingular tilemap placement.
func NewPlacedTileNavigation(layer *TilemapLayer, bounds CellRect, world mathx.Mat3) (*PlacedTileNavigation, bool) {
	inverse, ok := world.Inverse()
	if !ok || layer == nil {
		return nil, false
	}
	// The largest singular value of the inverse preserves clearance under nonuniform scale.
	a, b, c, d := float64(inverse[0]), float64(inverse[1]), float64(inverse[3]), float64(inverse[4])
	scale := (math.Hypot(a+d, b-c) + math.Hypot(a-d, b+c)) / 2
	return &PlacedTileNavigation{grid: NewTileNavigation(layer, bounds), world: world, inverse: inverse, clearanceScale: float32(scale), revision: layer.Revision}, true
}

// NewResolvedTileNavigation applies the authored walkability, weight and tags
// of the exact tile alternative used by each occupied cell.
func NewResolvedTileNavigation(layer *TilemapLayer, bounds CellRect, world mathx.Mat3, res asset.Resolver) (*PlacedTileNavigation, bool) {
	nav, ok := NewPlacedTileNavigation(layer, bounds, world)
	if !ok || res == nil {
		return nav, ok
	}
	nav.assetGeneration = res.Generation()
	g := nav.grid
	g.tileMetadata = make(map[TileRef]GridCellMeta)
	docs := make(map[ids.AssetID]*asset.TileSetDoc)
	for _, chunk := range layer.chunks {
		for _, slot := range chunk.cells {
			if slot == 0 {
				continue
			}
			ref := chunk.palette[slot-1]
			if _, cached := g.tileMetadata[ref]; cached {
				continue
			}
			doc, cached := docs[ref.Tileset]
			if !cached {
				doc = loadTileSetDoc(res, ref.Tileset)
				docs[ref.Tileset] = doc
			}
			meta := GridCellMeta{}
			tile, _, _ := doc.ResolveTile(ref.Tile)
			if alt, found := tile.Alternative(ref.Alternative); found && alt.Navigation.Walkable {
				cost := alt.Navigation.Cost
				if cost == 0 {
					cost = 1
				}
				if cost > 0 && !math.IsInf(float64(cost), 0) {
					meta = GridCellMeta{Walkable: true, Cost: cost, Tags: alt.Navigation.Tags}
					g.minCost = min(g.minCost, cost)
				}
			}
			g.tileMetadata[ref] = meta
		}
	}
	return nav, true
}

func (g *PlacedTileNavigation) Revision() uint64 { return g.revision }
func (g *PlacedTileNavigation) QueryPath(start, goal mathx.Vec2, p QueryProfile, dst []mathx.Vec2) PathResult {
	return g.queryPath(start, goal, p, dst, nil)
}

func (g *PlacedTileNavigation) queryPath(start, goal mathx.Vec2, p QueryProfile, dst []mathx.Vec2, progress *gridSearchProgress) PathResult {
	p.AgentRadius *= g.clearanceScale
	r := g.grid.queryPath(g.inverse.Apply(start), g.inverse.Apply(goal), p, dst, progress)
	for i := range r.Waypoints {
		r.Waypoints[i] = g.world.Apply(r.Waypoints[i])
	}
	r.SourceRevision = g.revision
	return r
}

func (m *LevelManager) regionOf(h scene.NodeHandle) ids.NodeID {
	if len(m.active) > 0 {
		for ; !h.IsZero(); h = m.scene.Parent(h) {
			id := m.scene.ID(h)
			if _, ok := m.active[id]; ok {
				return id
			}
		}
	}
	return ids.NodeID{}
}

func (m *LevelManager) prepareNavigation() {
	if m.grids == nil {
		m.grids = make(map[ids.NodeID]*PlacedTileNavigation)
	}
	m.navFrame++
	sc := m.scene
	res := sc.Resolver()
	var generation uint32
	if res != nil {
		generation = res.Generation()
	}
	scene.Query1[Tilemap2D](sc).Each(func(h scene.NodeHandle, tm *Tilemap2D) {
		if !sc.EffectiveEnabled(h) {
			return
		}
		id := m.regionOf(h)
		g := m.grids[id]
		if g != nil && g.seen == m.navFrame {
			return
		}
		layer, err := tm.LayerStateChecked()
		if err != nil {
			return
		}
		world := sc.World(h)
		if g == nil || g.grid.tileLayer != layer || g.grid.Revision() != layer.Revision || g.grid.Grid != layer.Grid || g.world != world || g.assetGeneration != generation {
			bounds, ok := layer.Bounds()
			if !ok {
				return
			}
			g, ok = NewResolvedTileNavigation(layer, bounds, world, res)
			if !ok {
				return
			}
			m.navRevision++
			g.revision = m.navRevision
			m.grids[id] = g
		}
		g.seen = m.navFrame
	})
	for id, g := range m.grids {
		if g.seen != m.navFrame {
			delete(m.grids, id)
		}
	}
}
