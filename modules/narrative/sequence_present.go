package narrative

import (
	"cmp"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset/animdata"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/animation/anim"
	"go.akarpov.ru/aego/scene"
)

type presentSystem struct{}

func (presentSystem) Run(c *engine.Context) {
	if s := Of(c.World); s != nil {
		s.drawSequences()
		s.refreshMovies(c)
	}
}

type FilmFrame struct {
	poses   map[scene.NodeHandle]scene.Transform2D
	sprites map[scene.NodeHandle]cinematic.Sprite
	shots   []cinematic.Shot
}

func (f *FilmFrame) Sprite(h scene.NodeHandle) (cinematic.Sprite, bool) {
	v, ok := f.sprites[h]
	return v, ok
}
func (f *FilmFrame) Pose(h scene.NodeHandle) (scene.Transform2D, bool) {
	v, ok := f.poses[h]
	return v, ok
}
func (f *FilmFrame) Shots() []cinematic.Shot { return f.shots }
func (f *FilmFrame) Clear() {
	clear(f.poses)
	clear(f.sprites)
	f.shots = f.shots[:0]
}
func (s *Service) resetPresentation() {
	s.closeMovies()
	s.clearCues()
	s.clearFilm()
}
func (s *Service) clearFilm() {
	if len(s.frame.poses) > 0 && s.sc != nil {
		s.sc.ClearRenderLayer()
	}
	s.frame.Clear()
}

func (s *Service) drawSequences() {
	s.clearFilm()
	s.beginMovies()
	s.requests = s.requests[:0]
	var a [sequenceSlots]*performanceSlot
	order := a[:0]
	for i := range s.director.slots {
		x := &s.director.slots[i]
		if x.active() && !x.prepared && !x.stop && x.fault == "" && x.run.Snapshot().Phase != sequence.Failed && enabledRole(s.sc, x.owner) {
			order = append(order, x)
		}
	}
	// A later owner composes over the current older owner, irrespective of which slot was reused.
	slices.SortFunc(order, func(a, b *performanceSlot) int { return cmp.Compare(a.id, b.id) })
	for _, x := range order {
		s.samples = x.score.Evaluate(s.samples, x.run.Snapshot().Cursor)
		resolve := func(role string) scene.NodeHandle {
			for _, b := range x.roles {
				if b.Role == role {
					return b.Target
				}
			}
			return scene.NodeHandle{}
		}
		s.frame.Compose(s.sc, s.samples, resolve)
		for _, v := range s.samples {
			switch v.Kind {
			case "music", "voice", "sound":
				s.requestCue(x, resolve(v.Role), v)
			case "video":
				s.requestMovie(x, resolve(v.Role), v)
			}
		}
	}
	s.mixCues()
	for h, t := range s.frame.poses {
		s.sc.SetRenderLocal(h, t)
	}
}

func isVirtual(sc *scene.Scene, h scene.NodeHandle) bool {
	t, ok := sc.Registry().ByName("camera.VirtualCamera2D")
	if !ok {
		return false
	}
	_, ok = sc.GetByType(h, t.ID)
	return ok
}

func (f *FilmFrame) pose(sc *scene.Scene, h scene.NodeHandle) scene.Transform2D {
	if t, ok := f.poses[h]; ok {
		return t
	}
	if f.poses == nil {
		f.poses = make(map[scene.NodeHandle]scene.Transform2D)
	}
	if t, ok := sc.PresentationLocal(h); ok {
		return t
	}
	return sc.Local(h)
}

func mix(a, b, w float32) float32 { return a*(1-w) + b*w }
func toggle(v bool) cinematic.Switch {
	if v {
		return cinematic.On
	}
	return cinematic.Off
}

// Compose has no event cursor. A scrub and a replayed frame can only change presentation.
func (f *FilmFrame) Compose(sc *scene.Scene, samples []sequence.Sample, resolve func(string) scene.NodeHandle) {
	for _, v := range samples {
		if v.Kind == "animClip" && v.Weight > 0 {
			if h := resolve(v.Role); enabledRole(sc, h) {
				f.clip(sc, h, v)
			}
		}
	}
	// Explicit channels override animated ones, including when their track IDs sort earlier.
	start := len(f.shots)
	for _, v := range samples {
		if v.Weight <= 0 {
			continue
		}
		h := resolve(v.Role)
		if !enabledRole(sc, h) {
			continue
		}
		switch v.Kind {
		case "shot":
			if len(f.shots) == start || f.shots[len(f.shots)-1].Node != h {
				f.shots = append(f.shots, cinematic.Shot{Node: h, Virtual: isVirtual(sc, h)})
			}
			b := &f.shots[len(f.shots)-1]
			switch v.Property {
			case "active":
				b.Weight = v.Weight
				b.Active = toggle(v.Value > 0)
			case "zoom":
				if v.Value > 0 {
					b.Zoom.Add(v.Value, v.Weight)
				}
			case "angle":
				b.Angle.Add(mathx.Deg2Rad(v.Value), v.Weight)
			case "x":
				b.X.Add(v.Value, v.Weight)
			case "y":
				b.Y.Add(v.Value, v.Weight)
			}
		case "pose":
			t := f.pose(sc, h)
			switch v.Property {
			case "angle":
				t.Rotation = mix(t.Rotation, mathx.Deg2Rad(v.Value), v.Weight)
			case "x":
				t.Position.X = mix(t.Position.X, v.Value, v.Weight)
			case "y":
				t.Position.Y = mix(t.Position.Y, v.Value, v.Weight)
			case "scaleX":
				t.Scale.X = mix(t.Scale.X, v.Value, v.Weight)
			case "scaleY":
				t.Scale.Y = mix(t.Scale.Y, v.Value, v.Weight)
			default:
				continue
			}
			f.poses[h] = t
		case "property":
			f.sprite(h, strings.TrimPrefix(v.Property, "engine."), anim.Float(v.Value), v.Weight)
		}
	}
}

func (f *FilmFrame) sprite(h scene.NodeHandle, property string, key anim.Value, w float32) {
	b := f.sprites[h]
	v := key.L[0]
	switch property {
	case anim.SpriteProp:
		if w >= .5 {
			b.Frame = key.A
		}
	case "SpriteRenderer.visible", "visible":
		if w >= .5 {
			b.Visible = toggle(v > 0)
		}
	case anim.FlipProp:
		if w >= .5 {
			b.FlipX = toggle(key.Truth() || v > 0)
		}
	case "SpriteRenderer.flipY":
		if w >= .5 {
			b.FlipY = toggle(key.Truth() || v > 0)
		}
	case "SpriteRenderer.tint":
		b.Red.Add(v, w)
		b.Green.Add(key.L[1], w)
		b.Blue.Add(key.L[2], w)
		b.Alpha.Add(key.L[3], w)
	case "SpriteRenderer.tint.r":
		b.Red.Add(v, w)
	case "SpriteRenderer.tint.g":
		b.Green.Add(v, w)
	case "SpriteRenderer.tint.b":
		b.Blue.Add(v, w)
	case "SpriteRenderer.tint.a", "alpha":
		b.Alpha.Add(v, w)
	case "SpriteRenderer.size":
		b.Width.Add(v, w)
		b.Height.Add(key.L[1], w)
	case "SpriteRenderer.size.x":
		b.Width.Add(v, w)
	case "SpriteRenderer.size.y":
		b.Height.Add(v, w)
	default:
		return
	}
	if f.sprites == nil {
		f.sprites = map[scene.NodeHandle]cinematic.Sprite{}
	}
	f.sprites[h] = b
}

func (f *FilmFrame) clip(sc *scene.Scene, root scene.NodeHandle, v sequence.Sample) {
	c := animdata.Clip(sc.Resolver(), v.Asset)
	if c == nil {
		return
	}
	at, _ := c.Local(c.Loop, float64(v.Source)/float64(media.Second))
	var sampler anim.Sampler
	for i := range c.Tracks {
		tr := &c.Tracks[i]
		if strings.HasPrefix(tr.Target, "/") || tr.Target == ".." || strings.HasPrefix(tr.Target, "../") || strings.HasSuffix(tr.Target, "/..") || strings.Contains(tr.Target, "/../") {
			continue
		}
		h := sc.Find(root, tr.Target)
		if !enabledRole(sc, h) {
			continue
		}
		p := strings.TrimPrefix(tr.Property, "engine.")
		k := sampler.Track(c, i, at)
		if !strings.HasPrefix(p, "transform.") {
			f.sprite(h, p, k, v.Weight)
			continue
		}
		t := f.pose(sc, h)
		switch p {
		case anim.RootProp, "transform.scale":
			if tr.Kind != schema.KindVec2 {
				continue
			}
			dst := &t.Position
			if p == "transform.scale" {
				dst = &t.Scale
			}
			*dst = dst.Lerp(mathx.V2(k.L[0], k.L[1]), v.Weight)
		case "transform.rotation":
			t.Rotation = mix(t.Rotation, k.L[0], v.Weight)
		default:
			continue
		}
		f.poses[h] = t
	}
}
