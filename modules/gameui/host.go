package gameui

import (
	"cmp"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/handle"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text/shaped"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/ui/draw"
)

const maxScreens = 64
const maxCommands = 256

type slot = handle.Handle[screen]

type screen struct {
	captionLabels [2]int
	margins       [4]float32
	generation    uint64
	model
	node                             scene.NodeHandle
	id                               ids.NodeID
	seen                             bool
	root                             UIRoot
	revision                         uint32
	mounted                          ids.AssetID
	template                         *uidoc.Template
	state                            []widget
	byID                             map[uidoc.ElementID]int
	modals, hints, notices, animated []int
	boxes                            []uidoc.Box
	err                              error
	scale                            float32
	viewport                         uidoc.Viewport
	layoutDirty                      bool
}

type widget struct {
	accessible, placeholder, tooltip string
	bound                            *viewValue
	motion
	controlState
	lifetime float32
	draft    string
	carets   *caretMap
	textRun
	rows   []textRun
	scroll mathx.Vec2
}
type textRun struct {
	highlight     *reading
	revealed      uint32
	stops         []int
	lines         int
	fontRevision  uint32
	truncated     bool
	layout        *shaped.Layout
	run           shaped.Request
	bitmap, align string
	size          mathx.Vec2
}

type target struct {
	slot  slot
	index int
	key   uidoc.ElementID
}

type command struct {
	expected  uint64
	replay    bool
	automatic bool
	event     UIEvent
	drop      *transfer
	at        target
	action    string
	player    int
}

type playerState struct {
	focus, hover, capture         target
	pointerOwned, fromKeys        bool
	dropdown, tip                 target
	press, previous               mathx.Vec2
	pointerID                     int32
	touch, scrolling, repeatFired bool
	original, tipTime, held       float32
	drag                          drag
	pads                          uint8
	nav                           [inputactions.NavigationCount]navHold
}

type Host struct {
	profile Profile
	accessState
	captions     captions
	preferences  *preferences
	profileInput *raw.State
	trace        *traceBuffer
	restoring    *uiKey
	generation   uint64
	events
	commandEvent           scriptevents.EventID
	issued, applied        uint64
	replayError            error
	delivering             []command
	dispatching            bool
	commandArgs            [8]vm.Value
	settings               *settings.Store
	lang                   translations
	reduced                bool
	finished, interrupted  uint64
	assets                 asset.Resolver
	fonts                  fontStore
	movies                 movieSurfaces
	contrast               bool
	cursor                 platform.Cursorer
	textDevice             platform.TextInputer
	hitInstalled           bool
	textOwner              *textEdit
	clipboard              platform.Clipboard
	scene                  *scene.Scene
	world                  *engine.World
	action                 scriptevents.EventID
	log                    *log.ChannelLogger
	arena                  handle.Arena[screen]
	order                  []slot
	roots                  map[scene.NodeHandle]slot
	session                localplay.Session
	lastSubmit             target
	inputs                 [localplay.MaxSeats]playerState
	surface                inputactions.Surface
	pending                []command
	args                   [2]vm.Value
	list                   *draw.List
	dirty                  bool
	full                   bool
	outputs                [localplay.MaxSeats]mathx.Rect
	textScale, safePadding float32
	tipRuns                [localplay.MaxSeats]textRun
	dragRuns               [localplay.MaxSeats]textRun
}

func (h *Host) close() {
	h.releasePreferences()
	h.StopSpeech()
	h.captions = captions{}
	if h.lang.unsubscribe != nil {
		h.lang.unsubscribe()
	}
	for _, k := range h.order {
		s, _ := h.arena.Get(k)
		h.releaseModals(s)
	}
	if h.cursor != nil {
		h.cursor.SetCursor(platform.CursorDefault)
		h.cursor = nil
	}
	if w, ok := h.clipboard.(interface{ SetTextInputHitTest(func(mathx.Vec2) bool) }); ok && h.hitInstalled {
		w.SetTextInputHitTest(nil)
	}
	h.syncTextInput(nil)
	h.movies.close()
	h.fonts.close()
	h.arena.Clear()
	*h = Host{}
}

func (h *Host) BeginInput(surface inputactions.Surface) {
	h.lastSubmit = target{}
	if h.world != nil {
		h.session, _ = engine.ServiceOf[localplay.Session](h.world, localplay.ServiceID)
	}
	if h.scene == nil {
		return
	}
	h.syncAccess()
	h.assets = h.scene.Resolver()
	if h.surface.Width != surface.Width || h.surface.Height != surface.Height || h.surface.Density != surface.Density || h.surface.LogicalW != surface.LogicalW || h.surface.LogicalH != surface.LogicalH {
		for i := range h.inputs {
			h.cancelGesture(i)
		}
	}
	h.surface = surface
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		s.seen = false
		for _, i := range s.notices {
			w := &s.state[i]
			if w.open {
				w.lifetime -= min(.1, max(0, surface.Seconds))
				if w.lifetime <= 0 {
					w.open = false
					s.layoutDirty = true
				}
			}
		}
	}
	scene.Query1[UIRoot](h.scene).Each(h.sync)
	alive := h.order[:0]
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.seen {
			alive = append(alive, key)
			continue
		}
		h.releaseModals(s)
		h.cancel(key)
		h.forget(key)
		delete(h.roots, s.node)
		h.arena.Free(key)
	}
	h.order = alive
	if len(alive) < maxScreens {
		h.full = false
	}
	h.sortScreens()
	for _, k := range h.order {
		s, _ := h.arena.Get(k)
		h.flushModel(s)
	}
	h.layout(surface.Width, surface.Height)
	h.notifyLanguage()
	h.refreshPreferences()
}

func (s *screen) priority() int {
	if s.modal() < 0 {
		return 0
	}
	if s.root.Player < 0 {
		return 2
	}
	return 1
}

func (h *Host) sortScreens() {
	if h.dirty {
		slices.SortFunc(h.order, func(a, b slot) int {
			x, _ := h.arena.Get(a)
			y, _ := h.arena.Get(b)
			if c := cmp.Compare(x.priority(), y.priority()); c != 0 {
				return c
			}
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
		h.dirty = true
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
			h.report(s, uidoc.ElementID{}, err.Error())
			return
		}
	}
	if r == nil || r.Generation() != revision {
		return
	}
	s.revision = revision
	if s.mounted != root.Document.ID {
		h.invalidate(key, s)
		s.root = *root
	}
	s.mounted = root.Document.ID
	h.replace(key, s, next)
}

func (h *Host) replace(key slot, s *screen, next *uidoc.Template) {
	state := make([]widget, len(next.Items))
	byID := make(map[uidoc.ElementID]int, len(next.Items))
	h.releaseModals(s)
	h.dirty = true
	s.modals = s.modals[:0]
	s.hints = s.hints[:0]
	s.animated = s.animated[:0]
	s.notices = s.notices[:0]
	s.captionLabels = [2]int{}
	for i := range next.Items {
		item := &next.Items[i]
		byID[item.Key] = i
		state[i].controlState = initControl(&item.Element)
		if item.Style(0, nil).Duration > 0 || item.Style(uidoc.Hover, nil).Duration > 0 || item.Style(uidoc.Pressed, nil).Duration > 0 {
			s.animated = append(s.animated, i)
		}
		switch item.Element.Appearance.CaptionRegion {
		case "bottom":
			s.captionLabels[0] = i + 1
		case "top":
			s.captionLabels[1] = i + 1
		}
		if item.Element.Kind == "notice" {
			s.notices = append(s.notices, i)
			state[i].lifetime = max(1, item.Element.Control.Delay)
		}
		if item.Element.Kind == "hint" {
			s.hints = append(s.hints, i)
		}
		if state[i].open && (item.Element.Kind == "dialog" || item.Element.Kind == "popup") {
			if h.lockModal(&state[i], item.Element.Control.Pause) {
				s.modals = append(s.modals, i)
			} else {
				state[i].open = false
			}
		}
	}
	if s.template != nil {
		for i, p := range s.template.Items {
			if j, ok := byID[p.Key]; ok && next.Items[j].Element.Kind == p.Element.Kind {
				state[j].draft, state[j].scroll = s.state[i].draft, s.state[i].scroll
				if s.state[i].editing {
					state[j].edit, state[j].editing = s.state[i].edit, true
				}
				if selected := s.state[i].selected().Key; selected != "" {
					state[j].choose(selected)
				}
			}
		}
		for i := range h.inputs {
			p := &h.inputs[i]
			if p.focus.slot == key {
				j, ok := byID[p.focus.key]
				if ok && next.Items[j].Element.Control.Focusable {
					p.focus.index = j
				} else {
					p.focus = target{}
				}
			}
			if p.hover.slot == key {
				p.hover = target{}
			}
			if p.capture.slot == key || p.drag.source.slot == key {
				h.cancelGesture(i)
			}
			if p.dropdown.slot == key {
				p.dropdown = target{}
			}
		}
		h.dropCommands(key)
		h.forget(key)
	}
	s.template, s.state, s.err = next, state, nil
	h.generation++
	s.generation = h.generation
	s.byID = byID
	s.bind()
	h.localizeControls(s)
	for i := range state {
		if next.Items[i].Element.Kind == "tabs" {
			s.syncTabs(i)
		}
	}
	s.layoutDirty = true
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
		if p.capture.slot == key || p.drag.source.slot == key {
			h.cancelGesture(i)
		}
		if p.dropdown.slot == key {
			p.dropdown = target{}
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
	ev := s.event(t.index, player, Applied)
	if h.preferenceAction(t, ev) {
		return
	}
	_, fixed := s.writeRevision(t.index)
	if !fixed {
		if !h.commit(s, t, ev, 0) || ev.Action == "" {
			return
		}
	}
	if len(h.pending) >= maxCommands {
		if h.log != nil {
			h.log.Warn("UI command queue full", log.F("node", s.id.String()))
		}
		return
	}
	h.enqueue(t, player, ev, nil)
}

func (h *Host) enqueue(t target, player int, event UIEvent, x *transfer) *command {
	if len(h.pending) >= maxCommands {
		return nil
	}
	h.issued++
	event.Sequence = h.issued
	s, ok := h.resolve(t)
	if !ok {
		return nil
	}
	expected, _ := s.writeRevision(t.index)
	h.pending = append(h.pending, command{at: t, player: player, action: event.Action, event: event, drop: x, expected: expected})
	return &h.pending[len(h.pending)-1]
}

func (h *Host) dispatch() { h.FixedInput(nil) }

func (h *Host) FixedInput(track inputactions.CommandTrack) {
	if h.dispatching {
		return
	}
	if track != nil && track.Replaying() {
		h.readCommands(track)
	}
	if len(h.pending) == 0 {
		return
	}
	sink, _ := engine.ServiceOf[scriptevents.Sink](h.world, scriptevents.ServiceID)
	strings, ok := sink.(scriptevents.Strings)
	h.dispatching = true
	h.pending, h.delivering = h.delivering[:0], h.pending
	for _, cmd := range h.delivering {
		if !cmd.replay && cmd.event.Sequence <= h.applied {
			continue
		}
		h.applied = cmd.event.Sequence
		if h.world != nil && h.world.Time != nil {
			cmd.event.Tick = h.world.Time.Tick()
		}
		s, valid := h.resolve(cmd.at)
		if !valid || !h.scene.EffectiveEnabled(s.node) || !s.accepts(cmd.player, cmd.at.index) {
			continue
		}
		if cmd.automatic && (!h.usable(cmd.player, cmd.at, true) || cmd.event.Key != s.event(cmd.at.index, cmd.player, Applied).Key) {
			continue
		}
		if cmd.replay && !s.restoreInput(&cmd) {
			h.invalidCommand(cmd.event.Sequence)
			continue
		}
		if _, fixed := s.writeRevision(cmd.at.index); fixed && !h.commit(s, cmd.at, cmd.event, cmd.expected) {
			continue
		}
		if cmd.drop != nil {
			if !h.applyDrop(cmd) {
				if cmd.replay {
					h.invalidCommand(cmd.event.Sequence)
				}
				h.notify(cmd.at, cmd.player, Rejected)
				continue
			}
			h.notify(cmd.at, cmd.player, Dropped)
		}
		if track != nil && track.Recording() {
			c := s.recordCommand(cmd)
			if buttons, ok := track.(inputactions.ButtonRecorder); ok && s.template.Items[cmd.at.index].Element.Kind == "button" && c.Payload == "" {
				buttons.RecordButton(c)
			} else {
				track.RecordCommand(c)
			}
		}
		if h.trace != nil {
			h.record(Receipt{Kind: cmd.event.Kind, Sender: cmd.at.key, Receiver: cmd.at.key, Player: cmd.player, Command: true, Sequence: cmd.event.Sequence})
		}
		h.emit(cmd.at, cmd.event)
		if !ok || cmd.action == "" {
			continue
		}
		h.args[0] = strings.Intern(cmd.action)
		h.args[1] = vm.Int(int64(cmd.player))
		element := &s.template.Items[cmd.at.index].Element
		event := element.Control.ScriptEvent
		if event != uidoc.ScriptCommand {
			sink.Emit(s.node, h.action, h.args[:])
		}
		if listener, yes := sink.(scriptevents.Listener); event != uidoc.ScriptAction && yes && listener.ListensOn(s.node, h.commandEvent) {
			ev := cmd.event
			payload := ev.Key
			if element.Kind == "textInput" {
				payload = ev.Text
			}
			h.commandArgs = [8]vm.Value{strings.Intern(ev.Sender.String()), h.args[1], h.args[0], scriptString(strings, payload), vm.Float(ev.Value), vm.Bool(ev.Checked), vm.Int(int64(ev.Sequence)), vm.Int(int64(ev.Tick))}
			sink.Emit(s.node, h.commandEvent, h.commandArgs[:])
		}
	}
	clear(h.delivering)
	h.delivering = h.delivering[:0]
	h.dispatching = false
}

func (h *Host) ScreenError(node scene.NodeHandle) error {
	if s, ok := h.arena.Get(h.roots[node]); ok {
		return s.err
	}
	return fmt.Errorf("screen is closed")
}

// ScreenInfo describes a mounted screen after layout, without retaining the live tree.
type ScreenInfo struct {
	Safe, Canvas mathx.Rect
	Buttons      int
	Front        bool
	Focused      [localplay.MaxSeats]bool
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
	out.Safe, out.Canvas = s.viewport.Safe, s.viewport.Canvas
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
