package gameui

import (
	"go.akarpov.ru/aego/asset"
	nav "go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/ui/draw"
)

// Preview owns a disposable instance with sample values and no gameplay or profile services.
type Preview struct {
	host            Host
	key             slot
	input           raw.State
	options         PreviewOptions
	scale           float32
	last, lastEvent string
	catalog         *i18n.GameCatalog
}

type PreviewOptions struct {
	Catalog                     *i18n.GameCatalog
	Language                    string
	Pseudo                      locales.Pseudo
	Size                        mathx.Vec2
	Safe                        [4]float32
	Player                      int
	Density, TextScale          float32
	Contrast, Gamepad, Interact bool
	Reveal                      uidoc.ElementID
	State                       uidoc.State
	Inputs                      map[string]schema.Value
	Generation                  uint64
}

func (p *Preview) Close()                  { p.host.close(); *p = Preview{} }
func (p *Preview) Scale() float32          { return p.scale }
func (p *Preview) LastAction() string      { return p.last }
func (p *Preview) LastScriptEvent() string { return p.lastEvent }
func (p *Preview) Elements() []ElementInfo { return p.host.Elements(scene.NodeHandle{}) }
func (p *Preview) HitStack(point mathx.Vec2) []Hit {
	return p.host.HitStack(p.options.Player, point)
}
func (p *Preview) Configure(o PreviewOptions) {
	if o.Interact != p.options.Interact || o.Generation != p.options.Generation || o.Reveal != p.options.Reveal || o.Player != p.options.Player {
		if s, ok := p.host.arena.Get(p.key); ok {
			p.host.invalidate(p.key, s)
		}
		p.last, p.lastEvent = "", ""
		p.host.inputs = [4]playerState{}
	}
	p.options = o
}

func (p *Preview) mount(t *uidoc.Template, rev uint32) *screen {
	h := &p.host
	s, ok := h.arena.Get(p.key)
	if !ok {
		h.world = engine.NewWorld("Screen preview")
		p.key, s = h.arena.Alloc()
		h.roots = map[scene.NodeHandle]slot{s.node: p.key}
		h.order = []slot{p.key}
		h.list = draw.NewList(64)
	}
	if s.template == t && s.revision == rev {
		return s
	}
	h.invalidate(p.key, s)
	s.root = DefaultRoot()
	s.root.Player = int32(max(0, min(3, p.options.Player)))
	s.revision = rev
	h.replace(p.key, s, t)
	s.values = map[string]scalar{}
	for i := range s.readers {
		r := &s.readers[i]
		if r.source == "locale" {
			continue
		}
		key := r.source + "." + r.path
		if sample, ok := p.options.Inputs[key]; ok {
			s.values[key] = convert(sample)
		}
		r.source, r.path = "param", key
	}
	for i := range s.links {
		b := &s.links[i]
		if b.spec.Source == "locale" {
			continue
		}
		b.spec.Source = "param"
		b.spec.Optional = true
		r := &s.readers[b.reader]
		if _, ok := s.values[r.path]; !ok && b.spec.Editable() {
			s.values[r.path] = s.initial(b)
		}
	}
	if !p.options.Interact {
		for j, placement := range t.Items {
			if placement.Key != p.options.Reveal {
				continue
			}
			for i := j; i >= 0; i = t.Items[i].Parent {
				w := &s.state[i]
				switch t.Items[i].Element.Kind {
				case "dialog", "popup", "notice":
					w.open = true
				}
				w.inactive = false
			}
			break
		}
	}
	h.flushModel(s)
	return s
}

func (p *Preview) Draw(dst *draw.List, area mathx.Rect, scale float32, boxes []uidoc.Box, t *uidoc.Template, e *engine.Engine, r *render.Renderer, assets asset.Resolver) ([]uidoc.Box, error) {
	if t == nil || area.W < 1 || area.H < 1 || scale <= 0 {
		return boxes[:0], nil
	}
	h := &p.host
	h.assets = assets
	if r != nil && e != nil {
		h.prepare(e, r)
	}
	rev := uint32(0)
	if assets != nil {
		rev = assets.Generation()
	}
	if o := p.options; o.Catalog != p.catalog || o.Language != h.lang.preference || o.Pseudo != h.lang.pseudo {
		if o.Catalog != nil {
			if err := h.useCatalog(o.Catalog, o.Language, o.Pseudo); err != nil {
				return boxes[:0], err
			}
		} else if p.catalog != nil {
			h.lang = translations{}
			if old, ok := h.arena.Get(p.key); ok {
				old.template = nil
			}
		}
		p.catalog = o.Catalog
	}
	s := p.mount(t, rev)
	h.flushModel(s)
	size := p.options.Size
	if size.X <= 0 || size.Y <= 0 {
		size = mathx.Vec2{X: area.W / scale, Y: area.H / scale}
	}
	density := max(1, p.options.Density)
	h.surface = nav.Surface{Width: int(size.X*density + .5), Height: int(size.Y*density + .5), LogicalW: int(size.X + .5), LogicalH: int(size.Y + .5), Density: density, SafeInsets: p.options.Safe}
	h.textScale, h.contrast = p.options.TextScale, p.options.Contrast
	h.layout(h.surface.Width, h.surface.Height)
	if s.scale <= 0 {
		return boxes[:0], s.err
	}
	scale = s.scale * area.W / float32(h.surface.Width)
	p.scale = scale
	if r != nil && e != nil && dst != nil {
		h.list.Reset()
		h.paintSample(p.key, s, p.options.Reveal, p.options.State, scale)
		dst.AppendScaled(h.list, mathx.Vec2{X: area.X, Y: area.Y}, scale)
	}
	boxes = append(boxes[:0], s.boxes...)
	for i := range boxes {
		for _, rect := range []*mathx.Rect{&boxes[i].Bounds, &boxes[i].Clip} {
			rect.X = area.X + rect.X*scale
			rect.Y = area.Y + rect.Y*scale
			rect.W *= scale
			rect.H *= scale
		}
	}
	return boxes, s.err
}

// Interact routes a private copy of the input through the regular hit test and widget state machines.
func (p *Preview) Interact(in *raw.State, area mathx.Rect, dt float32) {
	h := &p.host
	s, ok := h.arena.Get(p.key)
	if !p.options.Interact || !ok || in == nil || area.W <= 0 || area.H <= 0 || s.scale <= 0 {
		return
	}
	x, y := float32(h.surface.LogicalW)/area.W, float32(h.surface.LogicalH)/area.H
	f := in.Snapshot()
	for _, pt := range []*mathx.Vec2{&f.MousePos, &f.PressPos, &f.ReleasePos} {
		pt.X = (pt.X - area.X) * x
		pt.Y = (pt.Y - area.Y) * y
	}
	f.MouseDelta.X *= x
	f.MouseDelta.Y *= y
	p.input = *in
	p.input.Restore(f)
	h.surface.Seconds = dt
	h.Route(int(s.root.Player), true, 1, &p.input, previewClaims{p})
	for _, c := range h.pending {
		if c.drop == nil || h.applyDrop(c) {
			p.last = c.action
			p.lastEvent = s.template.Items[c.at.index].Element.Control.ScriptEvent
		}
	}
	clear(h.pending)
	h.pending = h.pending[:0]
	if h.world.Time.Paused() {
		h.present(dt, 0)
	} else {
		h.present(dt, dt)
	}
}

type previewClaims struct{ p *Preview }

func (c previewClaims) Read(cmd nav.Navigation) nav.Signal {
	in := &c.p.input
	b := nav.DefaultNavigation(cmd)
	if cmd == nav.Menu {
		b.Key = raw.KeyP
	}
	var s nav.Signal
	if b.Key != 0 && (b.Key != raw.KeyTab || (in.Mods()&raw.ModShift != 0) == (cmd == nav.Previous)) {
		s.Pressed = in.KeyPressed(b.Key)
		if in.KeyDown(b.Key) {
			s.Strength = 1
		}
	}
	if c.p.options.Gamepad && b.Pad < raw.PadButtonCount {
		s.Pressed = s.Pressed || in.PadPressed(0, b.Pad)
		if in.PadDown(0, b.Pad) {
			s.Strength = 1
		}
	}
	return s
}
func (c previewClaims) Glyph(name string) string {
	if c.p.options.Gamepad {
		return "A"
	}
	return name
}
func (previewClaims) Take(nav.Navigation)    {}
func (previewClaims) BlockGameplay()         {}
func (previewClaims) Key(raw.Scancode)       {}
func (previewClaims) Pad(int, raw.PadButton) {}
func (previewClaims) Mouse(raw.Button)       {}
func (previewClaims) Wheel()                 {}

type FocusTargets struct{ Next, Previous, Left, Right, Up, Down uidoc.ElementID }

func (h *Host) focusTargets(key slot, s *screen, index, player int) FocusTargets {
	if s == nil || index < 0 || index >= len(s.boxes) || !s.eligible(index, false) {
		return FocusTargets{}
	}
	from := s.at(key, index)
	arrow := func(dir nav.Navigation) uidoc.ElementID { return h.arrowTarget(from, dir, false).key }
	return FocusTargets{h.tabTarget(player, from, 1, false).key, h.tabTarget(player, from, -1, false).key, arrow(nav.Left), arrow(nav.Right), arrow(nav.Up), arrow(nav.Down)}
}

// Neighbors evaluates the live navigation rules without scrolling or moving focus.
func (p *Preview) Neighbors(index int) FocusTargets {
	s, ok := p.host.arena.Get(p.key)
	if !ok {
		return FocusTargets{}
	}
	return p.host.focusTargets(p.key, s, index, p.options.Player)
}
