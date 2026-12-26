package tiles

import "go.akarpov.ru/aego/core/mathx"

// TileTransform encodes the D4 square symmetries in Tiled order: FlipD, then FlipH, then FlipV.
type TileTransform uint8

const (
	TransformNone  TileTransform = 0
	TransformFlipH TileTransform = 1 << 0
	TransformFlipV TileTransform = 1 << 1
	TransformFlipD TileTransform = 1 << 2
	TransformMask  TileTransform = TransformFlipH | TransformFlipV | TransformFlipD

	// Standard 90-degree clockwise rotations built from FlipD/FlipH/FlipV:
	TransformRot90  TileTransform = TransformFlipD | TransformFlipH
	TransformRot180 TileTransform = TransformFlipH | TransformFlipV
	TransformRot270 TileTransform = TransformFlipD | TransformFlipV
)

// Tiled GID high bits.
const (
	TiledGIDFlipH    uint32 = 0x80000000
	TiledGIDFlipV    uint32 = 0x40000000
	TiledGIDFlipD    uint32 = 0x20000000
	TiledGIDRotHex   uint32 = 0x10000000
	TiledGIDFlagMask uint32 = 0xF0000000
)

// DecodeTiledGID strips all 4 high bits and returns the clean raw GID + canonical TileTransform.
func DecodeTiledGID(rawGID uint32) (uint32, TileTransform) {
	var tr TileTransform
	if rawGID&TiledGIDFlipH != 0 {
		tr |= TransformFlipH
	}
	if rawGID&TiledGIDFlipV != 0 {
		tr |= TransformFlipV
	}
	if rawGID&TiledGIDFlipD != 0 {
		tr |= TransformFlipD
	}
	return rawGID &^ TiledGIDFlagMask, tr
}

// Basis returns the matrix columns around the cell center; +X points right, +Y down, D swaps axes, H/V negate X/Y.
func (tr TileTransform) Basis() (xAxis, yAxis mathx.Vec2) {
	tr &= TransformMask
	xAxis = mathx.V2(1, 0)
	yAxis = mathx.V2(0, 1)
	if tr&TransformFlipD != 0 {
		xAxis, yAxis = yAxis, xAxis
	}
	if tr&TransformFlipH != 0 {
		xAxis.X = -xAxis.X
		yAxis.X = -yAxis.X
	}
	if tr&TransformFlipV != 0 {
		xAxis.Y = -xAxis.Y
		yAxis.Y = -yAxis.Y
	}
	return xAxis, yAxis
}

// FlipsWinding reports whether the transform has a negative determinant (odd number of reflections).
func (tr TileTransform) FlipsWinding() bool {
	x, y := tr.Basis()
	return x.X*y.Y-x.Y*y.X < 0
}

// ApplyDirection transforms a direction vector (such as a one-way platform normal or tangent basis).
func (tr TileTransform) ApplyDirection(dir mathx.Vec2) mathx.Vec2 {
	x, y := tr.Basis()
	return mathx.V2(
		dir.X*x.X+dir.Y*y.X,
		dir.X*x.Y+dir.Y*y.Y,
	)
}

// ApplyPointInCell transforms a point in cell-local coordinates [0..cellW] x [0..cellH].
func (tr TileTransform) ApplyPointInCell(pt, cellSize mathx.Vec2) mathx.Vec2 {
	if tr&TransformMask == 0 {
		return pt
	}
	// Normalize to [-0.5, +0.5] around cell center
	nx := (pt.X / cellSize.X) - 0.5
	ny := (pt.Y / cellSize.Y) - 0.5
	dir := tr.ApplyDirection(mathx.V2(nx, ny))
	return mathx.V2((dir.X+0.5)*cellSize.X, (dir.Y+0.5)*cellSize.Y)
}

// ApplyPolygon transforms cell-local points into dst, reversing vertex order as needed to preserve winding.
func (tr TileTransform) ApplyPolygon(src []mathx.Vec2, cellSize mathx.Vec2, closed bool, dst []mathx.Vec2) []mathx.Vec2 {
	n := len(src)
	if cap(dst) < n {
		dst = make([]mathx.Vec2, n)
	} else {
		dst = dst[:n]
	}
	for i, p := range src {
		dst[i] = tr.ApplyPointInCell(p, cellSize)
	}
	if closed && tr.FlipsWinding() && n >= 3 {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			dst[i], dst[j] = dst[j], dst[i]
		}
	}
	return dst
}

// ApplyUVCorners returns the 4 corner UVs (TopLeft, TopRight, BottomRight, BottomLeft) for a quad.
func (tr TileTransform) ApplyUVCorners(uvMin, uvMax mathx.Vec2) [4]mathx.Vec2 {
	corners := [4]mathx.Vec2{
		{X: 0, Y: 0},
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 0, Y: 1},
	}
	var out [4]mathx.Vec2
	span := uvMax.Sub(uvMin)
	for _, c := range corners {
		tc := tr.ApplyPointInCell(c, mathx.V2(1, 1))
		// UVs retain the source corner while its position moves on the quad.
		dest := int(tc.X)
		if tc.Y != 0 {
			dest = 3 - dest
		}
		out[dest] = mathx.V2(uvMin.X+c.X*span.X, uvMin.Y+c.Y*span.Y)
	}
	return out
}

// NormalBasis returns the normal-map tangent/bitangent matrix; source-image +Y is up, world +Y is down.
func (tr TileTransform) NormalBasis() (tangentX, tangentY mathx.Vec2) {
	x, y := tr.Basis()
	return mathx.V2(x.X, -x.Y), mathx.V2(-y.X, y.Y)
}

// Compose combines two TileTransforms (applying first a, then b).
func (a TileTransform) Compose(b TileTransform) TileTransform {
	ax, ay := a.Basis()
	bx := b.ApplyDirection(ax)
	by := b.ApplyDirection(ay)
	for cand := TileTransform(0); cand <= TransformMask; cand++ {
		cx, cy := cand.Basis()
		if cx == bx && cy == by {
			return cand
		}
	}
	return TransformNone
}

// drawTransform maps the sprite's local coordinates through the same normalized cell transform as its collision geometry, then applies the layer transform.
func (tr TileTransform) drawTransform(world mathx.Mat3, origin, size, offset mathx.Vec2) mathx.Mat3 {
	position := world.Apply(origin.Add(tr.ApplyPointInCell(offset, size)))
	if tr != TransformNone {
		x, y := tr.Basis()
		x = world.ApplyVector(mathx.V2(x.X, x.Y*(size.Y/size.X)))
		y = world.ApplyVector(mathx.V2(y.X*(size.X/size.Y), y.Y))
		world[0], world[1], world[3], world[4] = x.X, x.Y, y.X, y.Y
	}
	world[6], world[7] = position.X, position.Y
	return world
}
