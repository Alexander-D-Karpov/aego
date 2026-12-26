package gameui

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
)

const traceLimit = 128

type Receipt struct {
	Kind             EventKind
	Tick, Sequence   uint64
	Sender, Receiver ids.NodeID
	Player           int
	Phase            EventPhase
	Command          bool
	Consumed         bool
}
type traceBuffer struct {
	log      [traceLimit]Receipt
	n        uint64
	keyboard [4]bool
}

// Trace enables a bounded diagnostic history containing identities, never event text or field values.
func (h *Host) Trace(enabled bool) {
	if !enabled {
		h.trace = nil
	} else if h.trace == nil {
		h.trace = &traceBuffer{}
	}
}
func (h *Host) record(r Receipt) {
	tr := h.trace
	if tr == nil {
		return
	}
	if h.world != nil && h.world.Time != nil {
		r.Tick = h.world.Time.Tick()
	}
	tr.log[tr.n%traceLimit] = r
	tr.n++
}
func (h *Host) Receipts() []Receipt {
	if h.trace == nil {
		return nil
	}
	tr := h.trace
	result := make([]Receipt, min(tr.n, traceLimit))
	for i := range result {
		result[i] = tr.log[(tr.n-uint64(len(result))+uint64(i))%traceLimit]
	}
	return result
}

// Address identifies a placement in a mounted screen. The optional item is a stable list key.
type Address struct {
	Screen, Document, Element, Placement, Item string
	Player                                     *int
	Chain                                      []string
}
type Hit struct {
	Address      Address
	Bounds       mathx.Rect
	Role, Reason string
	Winner       bool
}

func (s *screen) address(i int) Address {
	p := &s.template.Items[i]
	a := Address{Screen: s.id.String(), Document: p.Document.String(), Element: p.Element.ID.String(), Placement: p.Key.String()}
	player := int(s.root.Player)
	if player >= 0 {
		a.Player = &player
	}
	for j := p.Parent; j >= 0; j = s.template.Items[j].Parent {
		el := &s.template.Items[j].Element
		if !el.Include.IsZero() {
			a.Chain = append(a.Chain, el.ID.String())
		}
	}
	slices.Reverse(a.Chain)
	return a
}
func (h *Host) locateAddress(a Address) (target, *screen, error) {
	if a.Player != nil && uint(*a.Player) >= uint(len(h.inputs)) {
		return target{}, nil, fmt.Errorf("invalid UI player %d", *a.Player)
	}
	var result target
	var found *screen
	var matches int
	var candidates, areas []string
	for _, k := range h.order {
		s, ok := h.arena.Get(k)
		if !ok || s.template == nil {
			continue
		}
		if len(areas) < 16 {
			areas = append(areas, fmt.Sprintf("%s/P%d", s.id, s.root.Player))
		}
		if a.Player != nil && s.root.Player >= 0 && int(s.root.Player) != *a.Player || a.Screen != "" && s.id.String() != a.Screen {
			continue
		}
		for i, p := range s.template.Items {
			if a.Document != "" && a.Document != p.Document.String() || a.Placement != "" && a.Placement != p.Key.String() || a.Element != "" && a.Element != p.Element.ID.String() {
				continue
			}
			if len(a.Chain) > 0 && !slices.Equal(s.address(i).Chain, a.Chain) {
				continue
			}
			if a.Item != "" && !slices.ContainsFunc(s.state[i].options, func(q uidoc.Choice) bool { return q.Key == a.Item }) {
				continue
			}
			result, found = s.at(k, i), s
			matches++
			if len(candidates) < 16 {
				candidates = append(candidates, fmt.Sprintf("%s/%s", s.id, p.Key))
			}
		}
	}
	if matches != 1 {
		return target{}, nil, fmt.Errorf("expected one UI element, matched %d in %v, candidates %v", matches, areas, candidates)
	}
	if found.scale <= 0 || result.index >= len(found.boxes) {
		return target{}, nil, fmt.Errorf("screen %s has no layout", found.id)
	}
	return result, found, nil
}
func (s *screen) inputRect(r mathx.Rect) mathx.Rect {
	a := s.viewport.ToInput(mathx.Vec2{X: r.X, Y: r.Y})
	b := s.viewport.ToInput(mathx.Vec2{X: r.X + r.W, Y: r.Y + r.H})
	return mathx.Rect{X: a.X, Y: a.Y, W: b.X - a.X, H: b.Y - a.Y}
}
func (h *Host) HitStack(player int, point mathx.Vec2) []Hit {
	if uint(player) >= uint(len(h.inputs)) {
		return nil
	}
	winner := h.hit(player, point)
	modal := h.modal(player)
	dropdown := h.inputs[player].dropdown
	var hits []Hit
	for j := len(h.order) - 1; j >= 0; j-- {
		k := h.order[j]
		s, ok := h.arena.Get(k)
		if !ok || s.scale <= 0 || s.template == nil {
			continue
		}
		at, inside := s.viewport.Pointer(point)
		for i := len(s.boxes) - 1; i >= 0; i-- {
			b := &s.boxes[i]
			e := &s.template.Items[i].Element
			t := s.at(k, i)
			r := b.Bounds
			if t == dropdown && s.optionsArea(i).Contains(at) {
				r = s.optionsArea(i)
			}
			if !r.Contains(at) {
				continue
			}
			reason := ""
			switch {
			case !inside:
				reason = "viewport"
			case s.root.Player >= 0 && int(s.root.Player) != player:
				reason = "player"
			case !b.Visible:
				reason = "hidden"
			case !dropdown.slot.IsZero() && t != dropdown:
				reason = "dropdown"
			case !modal.slot.IsZero() && modal.slot != k || !s.scoped(i):
				reason = "modal"
			case t != dropdown && !b.Clip.Contains(at):
				reason = "clip"
			case e.Control.Hit == "pass":
				reason = "pass"
			case !b.Enabled:
				reason = "disabled"
			case winner == t && !s.eligible(i, true):
				reason = "block"
			case winner == t:
				reason = "hit"
			case !e.Control.Focusable:
				reason = "decorative"
			default:
				reason = "covered"
			}
			if len(hits) < 256 {
				hits = append(hits, Hit{s.address(i), s.inputRect(r), e.Kind, reason, winner == t})
			} else if t == winner {
				hits[len(hits)-1] = Hit{s.address(i), s.inputRect(r), e.Kind, reason, true}
			}
		}
	}
	return hits
}

type ClipInfo struct {
	Placement string
	Clip      mathx.Rect
}
type Inspection struct {
	Address                     Address
	Info                        ElementInfo
	InputRect, Authored         mathx.Rect
	Viewport                    uidoc.Viewport
	Layout                      uidoc.Layout
	Ancestors                   []ClipInfo
	FocusPath                   []string
	Order, Layer, Missing       int
	Font, Language, Events      string
	Neighbors                   FocusTargets
	Sources, Bindings, Contexts []string
	Pads                        uint8
	Keyboard                    bool
	Listeners                   int
	Hits                        []Hit
}
type contexts interface{ Contexts() []string }

func (h *Host) InspectAddress(a Address) (Inspection, error) {
	t, s, err := h.locateAddress(a)
	if err != nil {
		return Inspection{}, err
	}
	i := t.index
	p := &s.template.Items[i]
	w := &s.state[i]
	e := &p.Element
	player := max(0, int(s.root.Player))
	if a.Player != nil {
		player = *a.Player
	}
	spec, _ := uidoc.Describe(e.Kind)
	z := Inspection{Address: s.address(i), Info: h.element(t.slot, s, i), Authored: e.Bounds, Viewport: s.viewport, Layout: e.Layout, Order: i, Layer: s.priority(), Language: w.run.Language, Events: spec.Events, Neighbors: h.focusTargets(t.slot, s, i, player), Pads: h.inputs[player].pads}
	z.Address.Item = a.Item
	z.InputRect = s.inputRect(z.Info.Clip)
	if h.trace != nil {
		z.Keyboard = h.trace.keyboard[player]
	}
	if h.world != nil {
		if c, ok := engine.ServiceOf[contexts](h.world, inputactions.ReaderID); ok {
			z.Contexts = slices.Clone(c.Contexts())
		}
	}
	if w.layout != nil {
		z.Missing = w.layout.Missing
		z.Font = z.Info.Style.Font.String()
	} else {
		z.Font = "bitmap"
	}
	for j := p.Parent; j >= 0; j = s.template.Items[j].Parent {
		z.Ancestors = append(z.Ancestors, ClipInfo{s.template.Items[j].Key.String(), s.boxes[j].Clip})
	}
	if focus := h.inputs[player].focus; !focus.slot.IsZero() {
		if sc, ok := h.resolve(focus); ok {
			for j := focus.index; j >= 0; j = sc.template.Items[j].Parent {
				z.FocusPath = append(z.FocusPath, sc.template.Items[j].Key.String())
			}
		}
	}
	p.Style(h.state(t.slot, s, i), func(layer string, props uidoc.Property) {
		z.Sources = append(z.Sources, fmt.Sprintf("%s/%x", layer, props))
	})
	for _, l := range h.listeners {
		if l.fn != nil && l.root == t.slot && l.key == t.key {
			z.Listeners++
		}
	}
	for _, b := range s.links {
		if b.index == i {
			z.Bindings = append(z.Bindings, fmt.Sprintf("%s.%s → %s (%s, r%d) %s", b.spec.Source, b.spec.Path, b.spec.Target, b.spec.Mode, b.seen, b.issue))
		}
	}
	if a.Item != "" {
		j := slices.IndexFunc(w.options, func(q uidoc.Choice) bool { return q.Key == a.Item })
		z.Info.Text = w.options[j].Label
		z.Info.Enabled = z.Info.Enabled && !w.options[j].Disabled
		r := s.optionsArea(i)
		if e.Kind == "tabs" {
			r.W /= float32(len(w.options))
			r.X += float32(j) * r.W
		} else {
			r.H = e.Control.RowHeight
			r.Y += float32(j-w.first) * r.H
			z.Info.Visible = z.Info.Visible && j >= w.first && j < w.first+s.window(i) && (e.Kind != "dropdown" || w.open)
		}
		z.InputRect = s.inputRect(r)
	}
	z.Hits = h.HitStack(player, z.InputRect.Center())
	return z, nil
}

// ClickPoint accepts only a point that the runtime routes to the requested widget.
func (h *Host) ClickPoint(a Address) (mathx.Vec2, error) {
	info, err := h.InspectAddress(a)
	if err != nil {
		return mathx.Vec2{}, err
	}
	t, s, err := h.locateAddress(a)
	if err != nil {
		return mathx.Vec2{}, err
	}
	if !info.Info.Visible || !info.Info.Enabled || !info.Info.Interactive {
		return mathx.Vec2{}, fmt.Errorf("element %s is hidden, disabled or outside the active scope", t.key)
	}
	player := max(0, info.Info.Owner)
	if a.Player != nil {
		player = *a.Player
	}
	r := info.InputRect
	for _, y := range [...]float32{.5, .1, .9} {
		for _, x := range [...]float32{.5, .1, .9} {
			pt := mathx.Vec2{X: r.X + x*r.W, Y: r.Y + y*r.H}
			if h.hit(player, pt) != t {
				continue
			}
			if a.Item != "" {
				local, _ := s.viewport.Pointer(pt)
				j := s.optionAt(t.index, local)
				if j < 0 || s.state[t.index].options[j].Key != a.Item {
					continue
				}
			}
			return pt, nil
		}
	}
	return mathx.Vec2{}, fmt.Errorf("pointer blocked for %s", t.key)
}

type OutlineEntry struct {
	Address Address
	Role    string
	Depth   int
	Visible bool
}

func (h *Host) Outline(offset, limit int) []OutlineEntry {
	limit = min(limit, 1024)
	if limit <= 0 || offset < 0 {
		return nil
	}
	var rows []OutlineEntry
	for _, key := range h.order {
		s, ok := h.arena.Get(key)
		if !ok || s.template == nil || s.scale <= 0 {
			continue
		}
		if offset >= len(s.boxes) {
			offset -= len(s.boxes)
			continue
		}
		for i := offset; i < len(s.boxes); i++ {
			depth := 0
			for j := s.template.Items[i].Parent; j >= 0; j = s.template.Items[j].Parent {
				depth++
			}
			rows = append(rows, OutlineEntry{s.address(i), s.template.Items[i].Element.Kind, depth, s.boxes[i].Visible})
			if len(rows) == limit {
				return rows
			}
		}
		offset = 0
	}
	return rows
}
func (h *Host) InputSize() mathx.Vec2 {
	w, y := h.surface.LogicalW, h.surface.LogicalH
	if w == 0 || y == 0 {
		w, y = h.surface.Width, h.surface.Height
	}
	return mathx.Vec2{X: float32(w), Y: float32(y)}
}

// ScrollTo explicitly reveals a keyed record without invoking selection handlers.
func (h *Host) ScrollTo(a Address) error {
	t, s, err := h.locateAddress(a)
	if err != nil {
		return err
	}
	i := t.index
	w := &s.state[i]
	el := s.template.Items[i].Element
	if a.Item != "" {
		if el.Kind != "list" && !(el.Kind == "dropdown" && w.open) {
			return fmt.Errorf("record is not in an open list")
		}
		j := slices.IndexFunc(w.options, func(q uidoc.Choice) bool { return q.Key == a.Item })
		w.first = max(0, min(j, len(w.options)-s.window(i)))
		w.scroll.Y = float32(w.first) * el.Control.RowHeight
	}
	if s.bring(i) {
		h.layout(h.surface.Width, h.surface.Height)
	}
	return nil
}

func (h *Host) ValidateMounted() error {
	for _, k := range h.order {
		s, _ := h.arena.Get(k)
		if s.err != nil {
			return s.err
		}
		for _, b := range s.links {
			if b.issue != "" {
				return fmt.Errorf("%s: %s", s.template.Items[b.index].Key, b.issue)
			}
		}
	}
	return h.ReplayError()
}
