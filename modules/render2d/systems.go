package render2d

import (
	"go.akarpov.ru/aego/contracts/camera2d"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/render/material"
	"go.akarpov.ru/aego/render/mesh"
	"go.akarpov.ru/aego/render/postfx"
	"go.akarpov.ru/aego/render/shader"
	"go.akarpov.ru/aego/render/sprite"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
)

type cameras struct{}

func (cameras) Run(ctx *engine.Context) {
	r := frame.Of(ctx)
	if r == nil || r.Fixed() || r.Scene() == nil {
		return
	}
	sc := r.Scene()
	target, tw, th := r.Target()
	adj, _ := engine.ServiceOf[camera2d.Adjuster](ctx.World, camera2d.ServiceID)
	var shots []cinematic.Shot
	if layer, ok := engine.ServiceOf[cinematic.Layer](ctx.World, cinematic.ServiceID); ok {
		shots = layer.Shots()
	}
	layout, _ := adj.(camera2d.Layout)
	if layout != nil && layout.LocalViews() {
		var active uint8
		scene.Query1[Camera2D](sc).Each(func(h scene.NodeHandle, cam *Camera2D) {
			if cameraEnabled(shots, h, cam.Active) && sc.Space(h) == scene.Space2D && !sc.Under3D(h) && sc.EffectiveEnabled(h) {
				if p := layout.OutputSeat(h); p >= 0 {
					active |= 1 << p
				}
			}
		})
		layout.BeginViews(active)
	} else {
		layout = nil
	}
	scene.Query1[Camera2D](sc).Each(func(h scene.NodeHandle, cam *Camera2D) {
		if !cameraEnabled(shots, h, cam.Active) || sc.Space(h) != scene.Space2D || sc.Under3D(h) {
			return
		}
		world := sc.RenderWorld(h)
		v := view.View{
			ID:         r.ViewID(sc.ID(h)),
			OutputID:   r.OutputID(),
			Viewport:   r.Viewport(cam.Viewport),
			Target:     target,
			TargetW:    tw,
			TargetH:    th,
			PixelScale: r.PixelScale(),
			Camera: view.Camera2D{
				Position: mathx.Vec2{X: world[6], Y: world[7]},
				Rotation: Rotation(world),
				Zoom:     cam.Zoom,
			},
			Clear:   cam.ClearColor,
			DoClear: cam.Clear,
			Scale:   cam.Scale,
			Virtual: cam.Virtual,
			Layers:  view.LayerMask(uint64(cam.Mask)),
			Label:   sc.Name(h),
		}
		if layout != nil {
			full := r.Viewport(mathx.Rect{})
			var display bool
			v, display = layout.Place(h, v, int(full.W), int(full.H))
			if !display {
				return
			}
		}
		if adj != nil {
			v = adj.Adjust(h, v)
		} else {
			for _, b := range shots {
				if b.Node == h {
					v.Camera.Position, v.Camera.Rotation, v.Camera.Zoom = b.Apply(v.Camera.Position, v.Camera.Rotation, v.Camera.Zoom)
				}
			}
		}
		r.AddView(v, cam.Order)
	})
}

type extract struct{ effects *postfx.Registry }

func (e extract) Run(ctx *engine.Context) {
	r := frame.Of(ctx)
	if r == nil || r.Scene() == nil {
		return
	}
	ls, ok := engine.ServiceOf[*lightingState](ctx.World, lightingServiceID)
	if !ok || ls.scene != r.Scene() {
		Module{}.attachLighting(&module.AttachContext{World: ctx.World, Scene: r.Scene()})
		ls, _ = engine.ServiceOf[*lightingState](ctx.World, lightingServiceID)
	}
	ls.prepare(r, ctx.World)
	views := r.Views()
	for i := range views {
		mask := uint64(views[i].Layers)
		if views[i].Is3D() {
			collect3(r, r.Bucket(i), mask)
		} else {
			collect(r, r.Bucket(i), mask, ls, views[i])
			collectMeshes(r, r.Bucket(i), mask, ls)
			ls.prepareView(r, views[i], &r.Bucket(i).Lighting)
		}
	}
	ls.preparePostProcess(r, e.effects)
	ls.finish()
}

func collect(r *frame.Runner, b *frame.Bucket, mask uint64, ls *lightingState, camera view.View) {
	var visible mathx.AABB2
	depthReady := false
	sc, res, st := r.Scene(), r.Resolver(), r.Counters()
	scene.Query1[SpriteRenderer](sc).Each(func(h scene.NodeHandle, sr *SpriteRenderer) {
		if sc.Layers(h)&mask == 0 || sc.Space(h) != scene.Space2D || sc.Under3D(h) || r.Hidden(h) {
			return
		}
		var local SpriteRenderer
		sr = ls.presented(h, sr, &local)
		if sr == nil {
			return
		}
		region, ok := sr.Sprite.Region(res)
		if !ok {
			st.MissingAssets++
			return
		}
		var mat *material.Material
		var lanes *[16]float32
		if !sr.Material.IsZero() {
			mat, ok = sr.Material.Material(res)
			if !ok || mat.Shader().Domain != shader.DomainSprite {
				st.MissingAssets++
				return
			}
			if o, has := scene.Get[MaterialOverride](sc, h); has {
				var err error
				lanes, err = o.Lanes(mat)
				if err != nil {
					st.MissingAssets++
					return
				}
			}
		}
		world := sc.RenderWorld(h)
		draw := sprite.Draw{
			VisibilityLayers: sc.Layers(h),
			Region:           region,
			Material:         mat,
			Lanes:            lanes,
			Size:             Size(sr, region.Size()),
			Origin:           sr.Origin,
			Tint:             sr.Tint,
			Layer:            int16(sr.Layer),
			Order:            int16(sr.Order),
			Blend:            sr.Blend,
			Sampler:          r.SpriteSampler(sr.Filter),
			FlipX:            sr.FlipX,
			FlipY:            sr.FlipY,
		}
		if mat != nil && mat.Shader().Features&shader.FeatureLighting != 0 {
			draw.Lighting = true
			draw.Normal = ls.normal(mat, sr.Sprite.ID, res, sc.ID(h), "engine.SpriteRenderer.material")
			draw.Emission = ls.emission(mat, sr.Sprite.ID, res, sc.ID(h), "engine.SpriteRenderer.material")
		}
		if sr.SortByY {
			if !depthReady {
				_, w, h := r.Target()
				camera.Normalize(w, h, r.PixelScale())
				visible = camera.VisibleBounds()
				depthReady = true
			}
			draw.Order, draw.Z = sprite.DepthOrder(sr.Order, world.Apply(mathx.V2(0, sr.SortOrigin)).Y, visible, camera.ZMin, camera.ZMax)
		}
		draw.SetTransform(world)
		b.Sprites = append(b.Sprites, draw)
		st.Sprites++
	})
}

func collect3(r *frame.Runner, b *frame.Bucket, mask uint64) {
	sc, res, st := r.Scene(), r.Resolver(), r.Counters()
	scene.Query1[SpriteRenderer](sc).Each(func(h scene.NodeHandle, sr *SpriteRenderer) {
		under3D := sc.Under3D(h)
		if (!under3D && !r.Preview2DIn3D()) || sc.Layers(h)&mask == 0 || r.Hidden(h) {
			return
		}
		region, ok := sr.Sprite.Region(res)
		if !ok {
			st.MissingAssets++
			return
		}
		world := sc.World4(h)
		if !under3D {
			// Mat4Lift converts the Y-down 2D presentation transform to the Y-up 3D sprite basis, including its translation and rotation.
			world = mathx.Mat4Lift(sc.RenderWorld(h))
		}
		b.Sprites3D = append(b.Sprites3D, sprite.Draw3D{
			Region:  region,
			World:   world,
			Size:    Size(sr, region.Size()),
			Origin:  sr.Origin,
			Tint:    sr.Tint,
			Layer:   int16(sr.Layer),
			Order:   int16(sr.Order),
			Blend:   sr.Blend,
			Sampler: r.SpriteSampler(sr.Filter),
			FlipX:   sr.FlipX,
			FlipY:   sr.FlipY,
		})
		st.Sprites3D++
	})
}

func collectMeshes(r *frame.Runner, b *frame.Bucket, mask uint64, ls *lightingState) {
	sc, res, st := r.Scene(), r.Resolver(), r.Counters()
	scene.Query1[Mesh2D](sc).Each(func(h scene.NodeHandle, mr *Mesh2D) {
		if sc.Layers(h)&mask == 0 || sc.Space(h) != scene.Space2D || sc.Under3D(h) || r.Hidden(h) {
			return
		}
		geometry, ok := mr.Mesh.Mesh(res)
		if !ok {
			st.MissingAssets++
			return
		}
		var mat *material.Material
		var lanes *[16]float32
		if !mr.Material.IsZero() {
			mat, ok = mr.Material.Material(res)
			if !ok || mat.Shader().Domain != shader.DomainMesh2D {
				st.MissingAssets++
				return
			}
			if o, has := scene.Get[MaterialOverride](sc, h); has {
				var err error
				lanes, err = o.Lanes(mat)
				if err != nil {
					st.MissingAssets++
					return
				}
			}
		}
		region, _ := mr.Texture.Region(res)
		draw := mesh.Draw{VisibilityLayers: sc.Layers(h), Mesh: geometry, World: mathx.Mat4FromMat3(sc.RenderWorld(h)), Texture: region, Color: mr.Tint, Layer: int16(mr.Layer), Material: mat, Lanes: lanes, Is2D: true, Order: int16(mr.Order)}
		if mat != nil && mat.Shader().Features&shader.FeatureLighting != 0 {
			draw.Normal = ls.normal(mat, mr.Texture.ID, res, sc.ID(h), "engine.Mesh2D.material")
			draw.Emission = ls.emission(mat, mr.Texture.ID, res, sc.ID(h), "engine.Mesh2D.material")
		}
		b.Meshes = append(b.Meshes, draw)
		st.Meshes++
	})
}
