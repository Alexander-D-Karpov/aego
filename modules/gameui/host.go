package gameui

import (
	"cmp"
	"fmt"
	"slices"

	"aego/asset"
	"aego/contracts/inputactions"
	"aego/contracts/scriptevents"
	"aego/core/handle"
	"aego/core/ids"
	"aego/core/log"
	"aego/core/mathx"
	"aego/engine"
	"aego/format/uidoc"
	"aego/platform"
	"aego/render/text/shaped"
	"aego/scene"
	"aego/script/vm"
	"aego/ui/draw"
)

const maxScreens = 64
const maxCommands = 256

type slot = handle.Handle[screen]

type screen struct {
	node        scene.NodeHandle
	id          ids.NodeID
	seen        bool
	root        UIRoot
	revision    uint32
	mounted     ids.AssetID
	template    *uidoc.Template
	state       []widget
	boxes       []uidoc.Box
	err         error
	scale       float32
	viewport    uidoc.Viewport
	layoutDirty bool
}

type widget struct {
	draft  string
	layout *shaped.Layout
	run    shaped.Request
	bitmap string
	size   mathx.Vec2
	scroll mathx.Vec2
}

type target struct {
	slot  slot
	index int
	key   uidoc.ElementID
}

type command struct {
	at     target
	action string
	player int
}

type playerState struct {
	focus, hover, capture target
	pointerOwned          bool
	keys                  [4]bool
	pads                  [4]bool
}

type Host struct {
	assets                 asset.Resolver
	fonts                  fontStore
	contrast               bool
	cursor                 platform.Cursorer
	scene                  *scene.Scene
	world                  *engine.World
	action                 scriptevents.EventID
	log                    *log.ChannelLogger
	arena                  handle.Arena[screen]
	order                  []slot
	roots                  map[scene.NodeHandle]slot
	inputs                 [4]playerState
	surface                inputactions.Surface
	pending                []command
	args                   [2]vm.Value
	list                   *draw.List
	dirty                  bool
	full                   bool
	outputs                [4]mathx.Rect
	textScale, safePadding float32
}

func (h *Host) close() {
	if h.cursor != nil {
		h.cursor.SetCursor(platform.CursorDefault)
		h.cursor = nil
	}
	h.fonts.close()
	h.arena.Clear()
	*h = Host{}
}

func (h *Host) BeginInput(surface inputactions.Surface) {
	if h.scene == nil {
		return
	}
	h.assets = h.scene.Resolver()
	h.surface = surface
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		s.seen = false
	}
	scene.Query1[UIRoot](h.scene).Each(h.sync)
	alive := h.order[:0]
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.seen {
			alive = append(alive, key)
			continue
		}
		h.cancel(key)
		delete(h.roots, s.node)
		h.arena.Free(key)
	}
	h.order = alive
	if len(alive) < maxScreens {
		h.full = false
	}
	if h.dirty {
		slices.SortFunc(h.order, func(a, b slot) int {
			x, _ := h.arena.Get(a)
			y, _ := h.arena.Get(b)
			if c := cmp.Compare(x.root.Order, y.root.Order); c != 0 {
				return c
			}
			if c := cmp.Compare(x.id.Hi, y.id.Hi); c != 0 {
				return c
			}
			return cmp.Compare(x.id.Lo, y.id.Lo)
		})
		h.dirty = false
	}
	h.layout(surface.Width, surface.Height)
}

func (h *Host) sync(node scene.NodeHandle, root *UIRoot) {
	if !root.Visible || root.Document.IsZero() {
		return
	}
	key := h.roots[node]
	s, ok := h.arena.Get(key)
	if !ok {
		if h.arena.Len() >= maxScreens {
			if !h.full && h.log != nil {
				h.log.Error("UI screen limit reached", log.F("limit", maxScreens))
			}
			h.full = true
			return
		}
		key, s = h.arena.Alloc()
		if h.roots == nil {
			h.roots = map[scene.NodeHandle]slot{}
		}
		h.roots[node] = key
		s.node, s.id = node, h.scene.ID(node)
		h.order = append(h.order, key)
		h.dirty = true
	}
	s.seen = true
	r := h.scene.Resolver()
	var revision uint32
	if r != nil {
		revision = r.Generation()
	}
	if s.root.Order != root.Order {
		h.dirty = true
	}
	if s.root.Player != root.Player {
		h.cancel(key)
	}
	reload := s.root.Document.ID != root.Document.ID || revision != s.revision
	s.root = *root
	if !reload {
		return
	}
	src, _ := r.(uidoc.Source)
	fonts, _ := r.(fontSource)
	if s.mounted == root.Document.ID && s.template.Current(src) && h.fonts.current(fonts, s.template) && r.Generation() == revision {
		s.revision, s.err = revision, nil
		return
	}
	var next *uidoc.Template
	for _, other := range h.order {
		if other == key {
			continue
		}
		t, _ := h.arena.Get(other)
		if t.revision == revision && t.root.Document.ID == root.Document.ID && t.err == nil && t.template != nil {
			next = t.template
			break
		}
	}
	if next == nil {
		var err error
		next, err = uidoc.Expand(root.Document.ID, src)
		if err == nil {
			err = h.fonts.check(fonts, next, revision, false)
		}
		if err != nil {
			s.revision = revision
			s.err = err
			if h.log != nil {
				h.log.Error(CodeDocument+" "+err.Error(), log.F("node", s.id.String()))
			}
			return
		}
	}
	if r == nil || r.Generation() != revision {
		return
	}
	s.revision = revision
	s.mounted = root.Document.ID
	h.replace(key, s, next)
}

func (h *Host) replace(key slot, s *screen, next *uidoc.Template) {
	state := make([]widget, len(next.Items))
	if s.template != nil {
		byID := make(map[uidoc.ElementID]int, len(next.Items))
		for i, p := range next.Items {
			byID[p.Key] = i
		}
		for i, p := range s.template.Items {
			if j, ok := byID[p.Key]; ok && next.Items[j].Element.Kind == p.Element.Kind {
				state[j].draft, state[j].scroll = s.state[i].draft, s.state[i].scroll
			}
		}
		for i := range h.inputs {
			p := &h.inputs[i]
			if p.focus.slot == key {
				j, ok := byID[p.focus.key]
				if ok && next.Items[j].Element.Kind == "button" {
					p.focus.index = j
				} else {
					p.focus = target{}
				}
			}
			if p.hover.slot == key {
				p.hover = target{}
			}
			if p.capture.slot == key {
				p.capture = target{}
			}
		}
		h.dropCommands(key)
	}
	s.template, s.state, s.err = next, state, nil
	s.scale = 0
}

func (h *Host) dropCommands(key slot) {
	h.pending = slices.DeleteFunc(h.pending, func(c command) bool { return c.at.slot == key })
}

func (h *Host) cancel(key slot) {
	for i := range h.inputs {
		p := &h.inputs[i]
		if p.focus.slot == key {
			p.focus = target{}
		}
		if p.hover.slot == key {
			p.hover = target{}
		}
		if p.capture.slot == key {
			p.capture = target{}
		}
	}
	h.dropCommands(key)
}

func (h *Host) resolve(t target) (*screen, bool) {
	s, ok := h.arena.Get(t.slot)
	if !ok || s.template == nil || s.scale <= 0 || uint(t.index) >= uint(len(s.state)) || s.template.Items[t.index].Key != t.key {
		return nil, false
	}
	return s, true
}

func (h *Host) activate(t target, player int) {
	s, ok := h.resolve(t)
	if !ok {
		return
	}
	action := s.template.Items[t.index].Element.Action
	if action == "" {
		return
	}
	if len(h.pending) >= maxCommands {
		if h.log != nil {
			h.log.Warn("UI command queue full", log.F("node", s.id.String()))
		}
		return
	}
	h.pending = append(h.pending, command{at: t, player: player, action: action})
}

func (h *Host) dispatch() {
	if len(h.pending) == 0 {
		return
	}
	sink, _ := engine.ServiceOf[scriptevents.Sink](h.world, scriptevents.ServiceID)
	strings, ok := sink.(scriptevents.Strings)
	if ok {
		for _, cmd := range h.pending {
			s, valid := h.resolve(cmd.at)
			if !valid || !h.scene.EffectiveEnabled(s.node) {
				continue
			}
			h.args[0] = strings.Intern(cmd.action)
			h.args[1] = vm.Int(int64(cmd.player))
			sink.Emit(s.node, h.action, h.args[:])
		}
	}
	clear(h.pending)
	h.pending = h.pending[:0]
}

func (h *Host) ScreenError(node scene.NodeHandle) error {
	if s, ok := h.arena.Get(h.roots[node]); ok {
		return s.err
	}
	return fmt.Errorf("screen is closed")
}

// ScreenInfo describes a mounted screen after layout, without retaining the live tree.
type ScreenInfo struct {
	Buttons int
	Front   bool
	Focused [4]bool
}

func (h *Host) Inspect(node scene.NodeHandle) ScreenInfo {
	var out ScreenInfo
	if h == nil {
		return out
	}
	key, ok := h.roots[node]
	if !ok {
		return out
	}
	s, ok := h.arena.Get(key)
	if !ok || s.template == nil || s.scale <= 0 {
		return out
	}
	for i := range s.boxes {
		if s.button(i) {
			out.Buttons++
		}
	}
	for i, p := range h.inputs {
		out.Focused[i] = p.focus.slot == key
	}
	for i := len(h.order) - 1; i >= 0; i-- {
		other, ok := h.arena.Get(h.order[i])
		if ok && other.scale > 0 {
			out.Front = h.order[i] == key
			break
		}
	}
	return out
}
