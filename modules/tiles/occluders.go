package tiles

import (
	"slices"

	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

type tileShadow struct {
	id     shapes2d.ID
	points []mathx.Vec2
	closed bool
}
type shadowChunkKey struct {
	owner ids.NodeID
	coord ChunkCoord
}
type shadowChunk struct {
	chunk      *Chunk
	revision   uint64
	generation uint32
	grid       GridSpec
	contours   []tileShadow
	seen       bool
	overflow   bool
}
type tileOcclusion struct {
	scene  *scene.Scene
	chunks map[shadowChunkKey]*shadowChunk
	coords []ChunkCoord
	owners []ids.NodeID
}

func (s *tileOcclusion) VisitOccluders(visible func(ids.NodeID) bool, visit func(shapes2d.ID, ids.NodeID, []mathx.Vec2, bool) bool) (ids.NodeID, error) {
	sc := s.scene
	res := sc.Resolver()
	if res == nil {
		return ids.NodeID{}, nil
	}
	s.owners = s.owners[:0]
	scene.Query1[TilemapCollider2D](sc).Each(func(h scene.NodeHandle, c *TilemapCollider2D) {
		if c.UseOccluders && sc.EffectiveEnabled(h) && visible(sc.ID(h)) {
			s.owners = append(s.owners, sc.ID(h))
		}
	})
	slices.SortFunc(s.owners, compareLevelIDs)
	var overflow ids.NodeID
	full := false
	for _, owner := range s.owners {
		tm, ok := scene.Get[Tilemap2D](sc, sc.Handle(owner))
		if !ok {
			continue
		}
		layer, err := tm.LayerStateChecked()
		if err != nil {
			continue
		}
		s.coords = layer.ChunkCoords(s.coords[:0])
		for _, coord := range s.coords {
			key := shadowChunkKey{owner, coord}
			chunk := layer.Chunk(coord)
			e := s.chunks[key]
			if e == nil || e.chunk != chunk || e.revision != chunk.Revision || e.generation != res.Generation() || e.grid != layer.Grid {
				e = &shadowChunk{chunk: chunk, revision: chunk.Revision, generation: res.Generation(), grid: layer.Grid}
				pointsUsed := 0
				appendCell := func(x, y int, v CellValue) {
					if e.overflow || v.IsEmpty() {
						return
					}
					ts := loadTileSetDoc(res, v.Ref.Tileset)
					if ts == nil {
						return
					}
					tile, _, ok := ts.ResolveTile(v.Ref.Tile)
					if !ok {
						return
					}
					alt, ok := tile.Alternative(v.Ref.Alternative)
					if !ok || len(alt.Occluders) == 0 {
						return
					}
					cell := CellFromChunk(coord, x, y)
					id := ids.DeriveNodeID(owner, ids.NodeID{Hi: 0x74696c6573686477, Lo: uint64(uint32(cell.X))<<32 | uint64(uint32(cell.Y))})
					origin := layer.Grid.CellToLocal(cell)
					for i, shape := range alt.Occluders {
						if len(e.contours) >= shapes2d.MaxContours || len(shape.Points) > shapes2d.MaxPoints-pointsUsed {
							e.overflow = true
							return
						}
						pointsUsed += len(shape.Points)
						points := v.Transform.ApplyPolygon(shape.Points, layer.Grid.CellSize, shape.Closed, nil)
						for j := range points {
							points[j] = points[j].Add(origin)
						}
						e.contours = append(e.contours, tileShadow{id: shapes2d.ID{Node: id, Part: uint32(i)}, points: points, closed: shape.Closed})
					}
				}
				for y := range ChunkSize {
					for x := range ChunkSize {
						appendCell(x, y, chunk.At(x, y))
					}
				}
				s.chunks[key] = e
			}
			e.seen = true
			for _, c := range e.contours {
				if !visit(c.id, owner, c.points, c.closed) {
					full = true
					break
				}
			}
			if e.overflow {
				overflow = owner
				full = true
			}
			if full {
				break
			}
		}
		if full {
			break
		}
	}
	for k, e := range s.chunks {
		if !e.seen {
			delete(s.chunks, k)
		}
		e.seen = false
	}
	if !overflow.IsZero() {
		return overflow, shapes2d.ErrBudget
	}
	return ids.NodeID{}, nil
}
