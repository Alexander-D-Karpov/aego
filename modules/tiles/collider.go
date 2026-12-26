package tiles

import (
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

const MaxPhysicsPolygonVertices = 8

type surfaceKey struct {
	overrides   asset.TilePhysicsOverrides
	layer       uint32
	mask        uint32
	friction    float32
	restitution float32
	sensor      bool
	oneWay      bool
	oneWayDir   mathx.Vec2
}

type MergedCollider struct {
	Surface   asset.TilePhysicsMeta
	Polygons  [][]mathx.Vec2 // Each convex polygon has <= 8 vertices.
	Chains    [][]mathx.Vec2 // Open polylines preserve their authored direction.
	ChainSeam [][2]mathx.Vec2
}

func DecomposeToMax8(poly []mathx.Vec2) [][]mathx.Vec2 {
	return shapes2d.ConvexPieces(poly, MaxPhysicsPolygonVertices)
}

func isFullUnitBox(s asset.TileShape, cellSize mathx.Vec2) bool {
	if !s.Closed || len(s.Points) != 4 {
		return false
	}
	// Only merge exact cell rectangles. Even a small inset belongs to the authored contour and must follow the normal transform path.
	corners := [4]mathx.Vec2{{}, {X: cellSize.X}, cellSize, {Y: cellSize.Y}}
	start := slices.Index(corners[:], s.Points[0])
	if start < 0 {
		return false
	}
	forward, backward := true, true
	for i, p := range s.Points {
		forward = forward && p == corners[(start+i)%4]
		backward = backward && p == corners[(start+4-i)%4]
	}
	return forward || backward
}

// BuildChunkColliders merges full cells, decomposes polygons to <=8 vertices and preserves open tile contours.
func BuildChunkColliders(layer *TilemapLayer, chunkCoord ChunkCoord, resolve func(ids.AssetID) *asset.TileSetDoc) []MergedCollider {
	return buildChunkColliders(layer, chunkCoord, resolve, false)
}

func buildChunkColliders(layer *TilemapLayer, chunkCoord ChunkCoord, resolve func(ids.AssetID) *asset.TileSetDoc, layerOneWay bool) []MergedCollider {
	ch := layer.Chunk(chunkCoord)
	if ch.IsEmpty() || resolve == nil {
		return nil
	}
	cellSize := layer.Grid.WithDefaults().CellSize

	type fullCell struct {
		present bool
		used    bool
		key     surfaceKey
		meta    asset.TilePhysicsMeta
	}
	var grid [ChunkSize][ChunkSize]fullCell
	bySurface := map[surfaceKey]*MergedCollider{}
	var surfaceOrder []surfaceKey

	getGroup := func(k surfaceKey, meta asset.TilePhysicsMeta) *MergedCollider {
		if g, ok := bySurface[k]; ok {
			return g
		}
		g := &MergedCollider{Surface: meta}
		bySurface[k] = g
		surfaceOrder = append(surfaceOrder, k)
		return g
	}

	for ly := range ChunkSize {
		for lx := range ChunkSize {
			cv := ch.At(lx, ly)
			if cv.IsEmpty() {
				continue
			}
			ts := resolve(cv.Ref.Tileset)
			if ts == nil {
				continue
			}
			td, _, ok := ts.ResolveTile(cv.Ref.Tile)
			if !ok {
				continue
			}
			alt, ok := td.Alternative(cv.Ref.Alternative)
			if !ok || len(alt.Colliders) == 0 {
				continue
			}
			meta := alt.Physics
			meta.OneWay = meta.OneWay || layerOneWay
			if meta.OneWay {
				n := meta.OneWayDir
				if n == (mathx.Vec2{}) {
					n = mathx.V2(0, -1)
				}
				// Normals use the inverse transpose of the rectangular cell transform.
				n = cv.Transform.ApplyDirection(mathx.V2(n.X*cellSize.X, n.Y*cellSize.Y))
				meta.OneWayDir = mathx.V2(n.X/cellSize.X, n.Y/cellSize.Y).Normalized()
			}
			skey := surfaceKey{
				overrides:   meta.Overrides,
				layer:       meta.Layer,
				mask:        meta.Mask,
				friction:    meta.Friction,
				restitution: meta.Restitution,
				sensor:      meta.Sensor,
				oneWay:      meta.OneWay,
				oneWayDir:   meta.OneWayDir,
			}

			if len(alt.Colliders) == 1 && isFullUnitBox(alt.Colliders[0], cellSize) && layer.Grid.Projection == ProjOrtho {
				grid[ly][lx] = fullCell{present: true, key: skey, meta: meta}
				continue
			}

			g := getGroup(skey, meta)
			cellOrigin := layer.Grid.CellToLocal(CellFromChunk(chunkCoord, lx, ly))
			for _, shape := range alt.Colliders {
				transformed := cv.Transform.ApplyPolygon(shape.Points, cellSize, shape.Closed, nil)
				for i := range transformed {
					transformed[i] = transformed[i].Add(cellOrigin)
				}
				if shape.Closed && meta.OneWay {
					shapes2d.EnsureCCW(transformed)
					g.Chains = appendFacingEdges(g.Chains, transformed, meta.OneWayDir)
				} else if shape.Closed {
					g.Polygons = append(g.Polygons, DecomposeToMax8(transformed)...)
				} else if len(transformed) >= 2 {
					if meta.OneWay && cv.Transform.FlipsWinding() {
						slices.Reverse(transformed)
					}
					g.Chains = append(g.Chains, transformed)
				}
			}
		}
	}

	// Greedy 2D rectangle merging for compatible full cells
	for ly := range ChunkSize {
		for lx := range ChunkSize {
			fc := &grid[ly][lx]
			if !fc.present || fc.used {
				continue
			}
			k := fc.key
			w := 1
			for lx+w < ChunkSize && (!k.oneWay || k.oneWayDir.X == 0) {
				next := &grid[ly][lx+w]
				if !next.present || next.used || next.key != k {
					break
				}
				w++
			}
			h := 1
			// Keep a separate collision face for every stacked one-way platform.
			for ly+h < ChunkSize && (!k.oneWay || k.oneWayDir.Y == 0) {
				rowMatch := true
				for dx := range w {
					cand := &grid[ly+h][lx+dx]
					if !cand.present || cand.used || cand.key != k {
						rowMatch = false
						break
					}
				}
				if !rowMatch {
					break
				}
				h++
			}
			for dy := range h {
				for dx := range w {
					grid[ly+dy][lx+dx].used = true
				}
			}
			c0 := CellFromChunk(chunkCoord, lx, ly)
			minPt := layer.Grid.CellToLocal(c0)
			maxPt := mathx.V2(minPt.X+float32(w)*cellSize.X, minPt.Y+float32(h)*cellSize.Y)
			g := getGroup(k, fc.meta)
			g.Polygons = append(g.Polygons, []mathx.Vec2{
				{X: minPt.X, Y: minPt.Y},
				{X: maxPt.X, Y: minPt.Y},
				{X: maxPt.X, Y: maxPt.Y},
				{X: minPt.X, Y: maxPt.Y},
			})
		}
	}

	out := make([]MergedCollider, 0, len(surfaceOrder))
	for _, k := range surfaceOrder {
		out = append(out, *bySurface[k])
	}
	return out
}

// ContactCell maps a world-space physics contact point back to its owning cell and TileRef.
func ContactCell(layer *TilemapLayer, ownerWorld mathx.Mat3, contactWorld, contactNormal mathx.Vec2) (CellCoord, CellValue, bool) {
	// Nudge slightly into the surface opposite the contact normal so boundary contacts land inside the solid cell.
	probe := contactWorld.Sub(contactNormal.Normalized().Scale(1e-3))
	cell, ok := layer.Grid.WorldToCell(ownerWorld, probe)
	if !ok {
		return CellCoord{}, CellValue{}, false
	}
	val := layer.GetCell(cell)
	return cell, val, !val.IsEmpty()
}
