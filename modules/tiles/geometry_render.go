package tiles

import (
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/mesh"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
)

func polygonRenderData(p *PolygonMesh2D) (mesh.Data, error) {
	pieces, err := p.CollisionPieces()
	if err != nil {
		return mesh.Data{}, err
	}
	d := mesh.Data{Vertices: make([]mesh.Vertex, len(p.Vertices))}
	indices := make(map[mathx.Vec2]uint32, len(p.Vertices))
	for i, v := range p.Vertices {
		indices[v.Position] = uint32(i)
		d.Vertices[i] = mesh.Vertex{Pos: mathx.V3(v.Position.X, v.Position.Y, 0), Normal: mathx.V3(0, 0, 1), UV: v.UV, Color: v.Color.PackRGBA8()}
	}
	for _, part := range pieces {
		for i := 2; i < len(part); i++ {
			d.Indices = append(d.Indices, indices[part[0]], indices[part[i-1]], indices[part[i]])
		}
	}
	d.ComputeBounds()
	return d, nil
}

func splineRenderData(s *SplineMesh2D) (mesh.Data, error) {
	// The strip is identical with and without colliders.
	strip := *s
	strip.GenerateCollision = false
	points, uv, _, err := strip.BuildSplineStrip()
	if err != nil {
		return mesh.Data{}, err
	}
	d := mesh.Data{Vertices: make([]mesh.Vertex, len(points)), Indices: make([]uint32, 0, 3*(len(points)-2))}
	for i, pt := range points {
		d.Vertices[i] = mesh.Vertex{Pos: mathx.V3(pt.X, pt.Y, 0), Normal: mathx.V3(0, 0, 1), UV: uv[i], Color: mesh.White}
	}
	for i := uint32(0); int(i)+3 < len(points); i += 2 {
		d.Indices = append(d.Indices, i, i+1, i+2, i+2, i+1, i+3)
	}
	d.ComputeBounds()
	return d, nil
}

const geometryRenderService = ID + ".geometryRender"

type geometryKey struct {
	node   scene.NodeHandle
	spline bool
}

type uploadedGeometry struct {
	mesh         *mesh.Mesh
	polygon      []PolygonVertex
	curve        []BezierPoint
	width, miter float32
	closed       bool
	subdivisions int32
	seen         bool
}

type geometryRenderer struct {
	device  gpu.Device
	entries map[geometryKey]*uploadedGeometry
}

func (g *geometryRenderer) clear() {
	for _, e := range g.entries {
		e.mesh.Destroy(g.device)
	}
	clear(g.entries)
}

func (g *geometryRenderer) extract(r *frame.Runner) {
	if r.Renderer() == nil {
		return
	}
	device := r.Renderer().Device()
	if device != g.device {
		g.clear()
		g.device = device
	}
	if device == nil {
		return
	}
	sc := r.Scene()
	entry := func(k geometryKey) *uploadedGeometry {
		e := g.entries[k]
		if e == nil {
			e = &uploadedGeometry{}
			g.entries[k] = e
		}
		e.seen = true
		return e
	}
	draw := func(h scene.NodeHandle, e *uploadedGeometry) {
		if e.mesh == nil {
			return
		}
		layers := sc.Layers(h)
		world := mathx.Mat4FromMat3(sc.RenderWorld(h))
		for i, v := range r.Views() {
			if v.Is3D() || layers&uint64(v.Layers) == 0 {
				continue
			}
			b := r.Bucket(i)
			b.Meshes = append(b.Meshes, mesh.Draw{Mesh: e.mesh, World: world, Color: mathx.White, VisibilityLayers: layers, Is2D: true, DoubleSided: true})
			r.Counters().Meshes++
		}
	}
	visible := func(h scene.NodeHandle) bool {
		return sc.Space(h) == scene.Space2D && !sc.Under3D(h) && !r.Hidden(h)
	}
	upload := func(k geometryKey, e *uploadedGeometry, data mesh.Data, err error) {
		e.mesh.Destroy(g.device)
		e.mesh = nil
		if err != nil {
			return
		}
		e.mesh, err = mesh.Upload(g.device, &data, "tiles.authored")
		if err != nil {
			delete(g.entries, k) // Retry transient GPU allocation failures next frame.
		}
	}
	scene.Query1[PolygonMesh2D](sc).Each(func(h scene.NodeHandle, p *PolygonMesh2D) {
		if !visible(h) {
			return
		}
		k := geometryKey{node: h}
		e := entry(k)
		if !slices.Equal(e.polygon, p.Vertices) {
			e.polygon = append(e.polygon[:0], p.Vertices...)
			data, err := polygonRenderData(p)
			upload(k, e, data, err)
		}
		draw(h, e)
	})
	scene.Query1[SplineMesh2D](sc).Each(func(h scene.NodeHandle, s *SplineMesh2D) {
		if !visible(h) {
			return
		}
		k := geometryKey{node: h, spline: true}
		e := entry(k)
		if s.Width != e.width || s.MiterLimit != e.miter || s.Curve.Closed != e.closed || s.Curve.Subdivisions != e.subdivisions || !slices.Equal(s.Curve.Points, e.curve) {
			e.width, e.miter, e.closed, e.subdivisions = s.Width, s.MiterLimit, s.Curve.Closed, s.Curve.Subdivisions
			e.curve = append(e.curve[:0], s.Curve.Points...)
			data, err := splineRenderData(s)
			upload(k, e, data, err)
		}
		draw(h, e)
	})
	for k, e := range g.entries {
		if !e.seen {
			e.mesh.Destroy(g.device)
			delete(g.entries, k)
		}
		e.seen = false
	}
}
