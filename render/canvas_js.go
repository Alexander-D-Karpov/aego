package render

import (
	"fmt"
	"math"
	"syscall/js"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/debug"
	"go.akarpov.ru/aego/render/lighting"
	"go.akarpov.ru/aego/render/sprite"
)

type canvasSurface interface {
	CanvasSurface(gpu.TextureHandle, bool) (js.Value, uint64)
	CanvasLinear(gpu.SamplerHandle) bool
}

func canvasClip(c js.Value, r mathx.Rect) {
	c.Call("beginPath")
	c.Call("rect", r.X, r.Y, r.W, r.H)
	c.Call("clip")
}

func canvasColor(p uint32) string {
	a := p >> 24
	if a == 0 {
		return "transparent"
	}
	// Sprite tint is premultiplied linear RGBA. Canvas takes a straight sRGB color and a separate globalAlpha.
	straight := mathx.Color{R: float32(p&255) / float32(a), G: float32(p>>8&255) / float32(a), B: float32(p>>16&255) / float32(a), A: 1}
	return fmt.Sprintf("#%06x", straight.SRGBA32()>>8)
}

func (f *ViewFrame) drawCanvas() bool {
	r := f.r
	d, ok := r.dev.(canvasSurface)
	if !ok {
		return false
	}
	v := &f.view
	target, _ := d.CanvasSurface(v.Target, true)
	if !target.Truthy() {
		return true
	}
	ctx := target.Call("getContext", "2d")
	if !ctx.Truthy() {
		return true
	}
	ctx.Call("save")
	defer ctx.Call("restore")
	if v.DoClear {
		c := v.ClearRegion()
		ctx.Call("clearRect", c.X, c.Y, c.W, c.H)
		if v.Clear.A > 0 {
			ctx.Set("fillStyle", fmt.Sprintf("#%08x", v.Clear.SRGBA32()))
			ctx.Call("fillRect", c.X, c.Y, c.W, c.H)
		}
	}
	vp := v.LetterboxViewport()
	canvasClip(ctx, vp)
	m := v.ViewMatrix()
	m[6] += vp.X + vp.W/2
	m[7] += vp.Y + vp.H/2
	b := r.batcher
	batches := b.Build()
	instances := b.Instances()
	for _, batch := range batches {
		if batch.Texture.IsZero() {
			continue
		}
		src, version := d.CanvasSurface(batch.Texture, false)
		if !src.Truthy() {
			continue
		}
		w, h := float32(src.Get("width").Int()), float32(src.Get("height").Int())
		ctx.Call("save")
		if batch.Scissor {
			canvasClip(ctx, batch.Clip)
		}
		ctx.Set("imageSmoothingEnabled", d.CanvasLinear(batch.Sampler))
		if batch.Blend == sprite.BlendAdditive {
			ctx.Set("globalCompositeOperation", "lighter")
		}
		for i, q := range instances[batch.First : batch.First+batch.Count] {
			a := q.Color >> 24
			if a == 0 || q.Size.X == 0 || q.Size.Y == 0 {
				continue
			}
			basis := [4]float32{q.SinCos.Y, q.SinCos.X, -q.SinCos.X, q.SinCos.Y}
			if batch.AuxFirst >= 0 {
				basis = b.BatchAffine(batch.AuxFirst + i)
			}
			pos := m.Apply(q.Pos)
			dx := m.ApplyVector(mathx.Vec2{X: basis[0], Y: basis[1]}).Scale(q.Size.X)
			dy := m.ApplyVector(mathx.Vec2{X: basis[2], Y: basis[3]}).Scale(q.Size.Y)
			pos = pos.Sub(dx.Scale(q.Origin.X)).Sub(dy.Scale(q.Origin.Y))
			x, y := q.UVMin.X*w, q.UVMin.Y*h
			sw, sh := q.UVMax.X*w-x, q.UVMax.Y*h-y
			if sw < 0 {
				x += sw
				sw = -sw
				pos = pos.Add(dx)
				dx = dx.Neg()
			}
			if sh < 0 {
				y += sh
				sh = -sh
				pos = pos.Add(dy)
				dy = dy.Neg()
			}
			ctx.Call("setTransform", dx.X, dx.Y, dy.X, dy.Y, pos.X, pos.Y)
			ctx.Set("globalAlpha", float64(a)/255)
			if sw <= 1.01 && sh <= 1.01 {
				ctx.Set("fillStyle", canvasColor(q.Color))
				ctx.Call("fillRect", 0, 0, 1, 1)
			} else if q.Color&0xffffff == a*0x010101 || sw > 1024 || sh > 1024 {
				ctx.Call("drawImage", src, x, y, sw, sh, 0, 0, 1, 1)
			} else {
				r.canvasTints.draw(ctx, src, tintKey{batch.Texture, version, x, y, sw, sh, q.Color})
			}
		}
		ctx.Call("restore")
		r.stats.Instances += uint32(batch.Count)
		r.stats.Batches++
	}
	if f.lighting != nil && !f.lighting.Disabled && !f.lightingInvalid {
		canvasLights(ctx, m, v.EffectiveZoom(), f.lighting.Lights)
	}
	for _, space := range []debug.Space{debug.World, debug.Overlay, debug.Screen} {
		line := r.dbg.Segments(space)
		for i := 0; i+1 < len(line); i += 2 {
			a, b := line[i], line[i+1]
			p, q := mathx.Vec2{X: a.Pos.X, Y: a.Pos.Y}, mathx.Vec2{X: b.Pos.X, Y: b.Pos.Y}
			if space != debug.Screen {
				p = m.Apply(p)
				q = m.Apply(q)
			} else {
				p = p.Scale(v.PixelScale)
				q = q.Scale(v.PixelScale)
			}
			ctx.Set("strokeStyle", canvasColor(a.Color))
			ctx.Set("globalAlpha", float64(a.Color>>24)/255)
			ctx.Call("beginPath")
			ctx.Call("moveTo", p.X, p.Y)
			ctx.Call("lineTo", q.X, q.Y)
			ctx.Call("stroke")
		}
	}
	return true
}

type tintKey struct {
	texture    gpu.TextureHandle
	version    uint64
	x, y, w, h float32
	color      uint32
}

type tintSlot struct {
	key   tintKey
	image js.Value
}

// Four slots per bucket keep the glyph cache under 7.1 MiB of RGBA pixels.
type canvasTints struct {
	buckets [32]struct {
		slots [4]tintSlot
		next  int
	}
	scratch js.Value
}

func (cache *canvasTints) draw(ctx, src js.Value, k tintKey) {
	x, y, w, h, color := k.x, k.y, k.w, k.h, k.color
	iw, ih := int(math.Ceil(float64(w))), int(math.Ceil(float64(h)))
	var slot *tintSlot
	scratch := cache.scratch
	if iw <= 48 && ih <= 48 {
		hash := (uint32(x)*31+uint32(y))*31 + k.texture.Index
		hash = (hash*31 + color) * 0x9e3779b9
		bucket := &cache.buckets[hash>>27]
		for i := range bucket.slots {
			if hit := &bucket.slots[i]; hit.key == k {
				ctx.Call("drawImage", hit.image, 0, 0, iw, ih, 0, 0, 1, 1)
				return
			}
		}
		slot = &bucket.slots[bucket.next]
		bucket.next = (bucket.next + 1) % len(bucket.slots)
		scratch = slot.image
	}
	if !scratch.Truthy() {
		scratch = js.Global().Get("document").Call("createElement", "canvas")
		if slot != nil {
			// Preserve the scratch canvas width for identical nearest-neighbour sampling.
			scratch.Set("height", 48)
		} else {
			cache.scratch = scratch
		}
	}
	if scratch.Get("width").Int() < iw {
		scratch.Set("width", iw)
	}
	if scratch.Get("height").Int() < ih {
		scratch.Set("height", ih)
	}
	c := scratch.Call("getContext", "2d")
	if !c.Truthy() {
		ctx.Call("drawImage", src, x, y, w, h, 0, 0, 1, 1)
		return
	}
	c.Set("globalCompositeOperation", "source-over")
	c.Call("clearRect", 0, 0, iw, ih)
	c.Call("drawImage", src, x, y, w, h, 0, 0, iw, ih)
	c.Set("globalCompositeOperation", "multiply")
	c.Set("fillStyle", canvasColor(color))
	c.Call("fillRect", 0, 0, iw, ih)
	c.Set("globalCompositeOperation", "destination-in")
	c.Call("drawImage", src, x, y, w, h, 0, 0, iw, ih)
	if slot != nil {
		*slot = tintSlot{k, scratch}
	}
	ctx.Call("drawImage", scratch, 0, 0, iw, ih, 0, 0, 1, 1)
}

// Approximate local lights with a bounded number of additive gradients.
func canvasLights(ctx js.Value, m mathx.Mat3, zoom float32, lights []lighting.Light) {
	ctx.Call("save")
	defer ctx.Call("restore")
	ctx.Set("globalCompositeOperation", "lighter")
	for _, l := range lights[:min(len(lights), lighting.MaxLights)] {
		if l.Type != lighting.Point && l.Type != lighting.Spot || l.Range <= 0 || l.Intensity <= 0 {
			continue
		}
		p := m.Apply(l.Position)
		radius := min(l.Range*zoom, 4096)
		if radius <= 0 || math.IsInf(float64(p.X), 0) || math.IsInf(float64(p.Y), 0) || math.IsNaN(float64(p.X+p.Y+radius)) {
			continue
		}
		g := ctx.Call("createRadialGradient", p.X, p.Y, 0, p.X, p.Y, radius)
		g.Call("addColorStop", 0, fmt.Sprintf("#%08x", l.Color.SRGBA32()))
		g.Call("addColorStop", 1, "transparent")
		ctx.Set("globalAlpha", min(l.Intensity*0.15, 0.55))
		ctx.Set("fillStyle", g)
		ctx.Call("fillRect", p.X-radius, p.Y-radius, 2*radius, 2*radius)
	}
}
