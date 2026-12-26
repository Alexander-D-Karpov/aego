package gameui

import (
	"maps"
	"slices"
	"unsafe"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

type screenKey struct {
	original     slot
	owner, model ids.NodeID
	margins      [4]float32
	generation   uint64
	document     ids.AssetID
	params       map[string]scalar
	modals       []int
	controls     []controlKey
}

type controlKey struct {
	id uidoc.ElementID
	controlState
	motion
	lifetime float32
	scroll   mathx.Vec2
	draft    string
}

type uiKey struct {
	preferences     target
	profilePlayer   int
	cues            []timedCue
	issued, applied uint64
	roots           []screenKey
	pending         []command
	focus, dropdown [4]target
	bytes           int
}

func (k *uiKey) Size() int { return k.bytes }

func cloneCommand(c command) command {
	if c.drop != nil {
		x := *c.drop
		c.drop = &x
	}
	return c
}

// Options are immutable. ReplaceChoices always publishes a new backing array.
func (h *Host) Capture(reuse rewind.Key) rewind.Key {
	k, _ := reuse.(*uiKey)
	if k == nil {
		k = &uiKey{}
	}
	k.issued, k.applied = h.issued, h.applied
	k.bytes = int(unsafe.Sizeof(*k))
	k.preferences = target{}
	if h.PreferencesOpen() {
		k.preferences = h.preferences.dialog
		k.profilePlayer = h.preferences.player
	}
	clear(k.cues)
	k.cues = append(k.cues[:0], h.captions.queue...)
	for _, q := range k.cues {
		k.bytes += int(unsafe.Sizeof(q)) + q.bytes
	}
	for p := range h.inputs {
		k.focus[p], k.dropdown[p] = h.inputs[p].focus, h.inputs[p].dropdown
	}
	clear(k.pending)
	k.pending = k.pending[:0]
	for _, c := range h.pending {
		k.pending = append(k.pending, cloneCommand(c))
		k.bytes += len(c.event.Key) + len(c.event.Text) + len(c.action)
		if c.drop != nil {
			k.bytes += int(unsafe.Sizeof(transfer{})) + len(c.drop.item) + len(c.drop.kind)
		}
	}
	k.bytes += cap(k.pending) * int(unsafe.Sizeof(command{}))
	k.roots = slices.Grow(k.roots, max(0, len(h.order)-len(k.roots)))
	n := 0
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.template == nil {
			continue
		}
		if n == len(k.roots) {
			k.roots = append(k.roots, screenKey{})
		}
		sk := &k.roots[n]
		n++
		sk.original, sk.owner, sk.document, sk.generation = key, s.id, s.mounted, s.generation
		sk.margins = s.margins
		sk.model, sk.params = s.target.ID, maps.Clone(s.values)
		for name, v := range sk.params {
			k.bytes += len(name) + len(v.text) + int(unsafe.Sizeof(v)) + 32
		}
		sk.modals = append(sk.modals[:0], s.modals...)
		if n := len(s.state); cap(sk.controls) < n {
			sk.controls = make([]controlKey, n)
		} else {
			clear(sk.controls[n:cap(sk.controls)])
			sk.controls = sk.controls[:n]
		}
		for i := range s.state {
			w := &s.state[i]
			x := &sk.controls[i]
			*x = controlKey{id: s.template.Items[i].Key, controlState: w.controlState, motion: w.motion, scroll: w.scroll, lifetime: w.lifetime, draft: w.draft}
			x.hover = nil
			if r := x.reading; r != nil {
				k.bytes += int(unsafe.Sizeof(*r)) + len(r.text) + cap(r.times)*8 + cap(r.emphasis)*int(unsafe.Sizeof(highlight{}))
			}
			if x.edit != nil {
				var size int
				x.edit, size = w.edit.clone()
				k.bytes += int(unsafe.Sizeof(textEdit{})) + size
			}
			k.bytes += len(x.item) + len(x.itemType) + len(x.draft) + len(x.committed) + len(x.hint)
			if len(x.options) > 0 && !sameOptions(x.options, s.template.Items[i].Element.Control.Options) {
				k.bytes += cap(x.options) * int(unsafe.Sizeof(uidoc.Choice{}))
				for _, q := range x.options {
					k.bytes += len(q.Key) + len(q.Label)
				}
			}
		}
		k.bytes += cap(sk.modals)*int(unsafe.Sizeof(0)) + cap(sk.controls)*int(unsafe.Sizeof(controlKey{}))
	}
	clear(k.roots[n:])
	k.roots = k.roots[:n]
	k.bytes += cap(k.roots) * int(unsafe.Sizeof(screenKey{}))
	return k
}

func sameOptions(a, b []uidoc.Choice) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func (h *Host) Restore(key rewind.Key) { h.restoring = key.(*uiKey) }

func (h *Host) AfterRestore() {
	k := h.restoring
	if k == nil {
		return
	}
	defer func() { h.restoring = nil }()
	h.StopSpeech()
	if h.preferences != nil && h.preferences.capture != nil {
		h.preferences.capture.Cancel()
	}
	h.preferences = nil
	h.profileInput = nil
	clear(h.captions.queue)
	h.captions.queue = append(h.captions.queue[:0], k.cues...)
	h.inputs = [4]playerState{}
	h.replayError = nil
	h.issued, h.applied = k.issued, k.applied
	clear(h.pending)
	h.pending = h.pending[:0]
	if len(k.roots) == 0 && len(h.order) == 0 {
		return
	}
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		for i := range s.state {
			s.state[i].token = 0
		}
		s.model = model{}
	}
	h.BeginInput(h.surface)
	byOrigin := make(map[slot]slot, len(k.roots))
	var restored [maxScreens]slot
	used := 0
	for i := range k.roots {
		sk := &k.roots[i]
		key := h.roots[h.scene.Handle(sk.owner)]
		s, ok := h.arena.Get(key)
		if !ok || s.mounted != sk.document || len(sk.controls) != len(s.state) {
			continue
		}
		match := true
		for j := range sk.controls {
			if s.template.Items[j].Key != sk.controls[j].id {
				match = false
				break
			}
		}
		if match {
			byOrigin[sk.original] = key
			restored[used] = key
			used++
		}
	}
	// A key taken before the first input frame has no mounts yet.
	for _, key := range h.order {
		if slices.Contains(restored[:used], key) {
			continue
		}
		s, _ := h.arena.Get(key)
		if s.template == nil {
			continue
		}
		h.invalidate(key, s)
	}
	remap := func(t target) target {
		if key, ok := byOrigin[t.slot]; ok {
			t.slot = key
			return t
		}
		return target{}
	}
	for i := range k.roots {
		sk := &k.roots[i]
		key, ok := byOrigin[sk.original]
		if !ok {
			for j := range sk.controls {
				if token := sk.controls[j].token; token != 0 && h.world != nil {
					h.world.Time.ReleasePause(token)
				}
			}
			continue
		}
		s, _ := h.arena.Get(key)
		s.generation = sk.generation
		s.target = scene.NodeRef{ID: sk.model}
		s.values = maps.Clone(sk.params)
		s.margins = sk.margins
		s.layoutDirty = true
		s.modals = append(s.modals[:0], sk.modals...)
		for j := range sk.controls {
			c := &sk.controls[j]
			w := &s.state[j]
			*w = widget{controlState: c.controlState, motion: c.motion, scroll: c.scroll, draft: c.draft, lifetime: c.lifetime}
			if c.edit != nil {
				w.edit, _ = c.edit.clone()
			}
			w.returnTo, w.lastFocus = remap(w.returnTo), remap(w.lastFocus)
		}
		s.bind()
		h.flushModel(s)
		s.layoutDirty = true
	}
	if d := remap(k.preferences); !d.slot.IsZero() {
		h.openPreferences(d, k.profilePlayer, slot{})
	}
	for p := range h.inputs {
		h.inputs[p].focus = remap(k.focus[p])
		h.said[p] = h.inputs[p].focus
		h.inputs[p].dropdown = remap(k.dropdown[p])
	}
	for _, c := range k.pending {
		c = cloneCommand(c)
		c.at = remap(c.at)
		if s, ok := h.arena.Get(c.at.slot); ok {
			if c.drop != nil {
				c.drop.source = remap(c.drop.source)
			}
			c.event.Owner = s.node
			c.expected, _ = s.writeRevision(c.at.index)
			h.pending = append(h.pending, c)
		}
	}
	h.dirty = true
	h.sortScreens()
	h.layout(h.surface.Width, h.surface.Height)
}

// Only logical transfers and the command stream participate in the simulation hash.
func (h *Host) Hash(hash *rewind.Hasher) {
	if h.issued == 0 && h.applied == 0 {
		return
	}
	hash.String("ui.commands")
	hash.U64(h.issued)
	hash.U64(h.applied)
	for _, cmd := range h.pending {
		hash.U64(cmd.at.key.Hi)
		hash.U64(cmd.at.key.Lo)
		hash.Int(cmd.player)
		hash.String(cmd.action)
		hash.String(cmd.event.Key)
		hash.String(cmd.event.Text)
		hash.F32(cmd.event.Value)
		hash.Bool(cmd.event.Checked)
		hash.U64(cmd.event.Sequence)
		if cmd.automatic {
			hash.String("auto")
		}
		if cmd.drop != nil {
			hash.U64(cmd.drop.source.key.Hi)
			hash.U64(cmd.drop.source.key.Lo)
		}
	}
	var buf [maxScreens]*screen
	roots := buf[:0]
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.template != nil {
			roots = append(roots, s)
		}
	}
	slices.SortFunc(roots, func(a, b *screen) int {
		if a.id.Hi < b.id.Hi || a.id.Hi == b.id.Hi && a.id.Lo < b.id.Lo {
			return -1
		}
		if a.id == b.id {
			return 0
		}
		return 1
	})
	for _, s := range roots {
		for i := range s.state {
			w := &s.state[i]
			if w.revision == 0 || s.template.Items[i].Element.Kind != "slot" {
				continue
			}
			hash.U64(s.id.Hi)
			hash.U64(s.id.Lo)
			hash.U64(s.template.Items[i].Key.Hi)
			hash.U64(s.template.Items[i].Key.Lo)
			hash.String(w.item)
			hash.String(w.itemType)
			hash.U64(w.revision)
		}
	}
}
