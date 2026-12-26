package gameui

import (
	"cmp"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

// ElementRef is local to a single host and mount. Persist the placement ID instead.
type ElementRef uint64
type Choice = uidoc.Choice

func (s *screen) reference(i int) ElementRef {
	return ElementRef(s.generation<<16 | uint64(i+1))
}

func (h *Host) lookup(ref ElementRef) (target, *screen) {
	if h != nil && h.scene != nil && ref != 0 {
		for _, key := range h.order {
			s, ok := h.arena.Get(key)
			if !ok || s.generation != uint64(ref)>>16 {
				continue
			}
			i := int(ref&65535) - 1
			if uint(i) >= uint(len(s.state)) {
				break
			}
			root, live := scene.Get[UIRoot](h.scene, s.node)
			if !live || !root.Visible || root.Document.ID != s.mounted || !h.scene.EffectiveEnabled(s.node) {
				break
			}
			return s.at(key, i), s
		}
	}
	return target{}, nil
}

// Root looks up an existing mount without changing its visibility.
func (h *Host) Root(node scene.NodeHandle) ElementRef {
	if h != nil {
		if s, ok := h.arena.Get(h.roots[node]); ok && len(s.state) > 0 {
			ref := s.reference(0)
			if h.Valid(ref) {
				return ref
			}
		}
	}
	return 0
}

// Open mounts the typed document from an existing UIRoot on its own player output.
func (h *Host) Open(node scene.NodeHandle) ElementRef {
	if h == nil || h.scene == nil || !h.scene.IsAlive(node) || !h.scene.EffectiveEnabled(node) {
		return 0
	}
	root, ok := scene.Get[UIRoot](h.scene, node)
	if !ok || root.validate() != nil || root.Document.IsZero() {
		return 0
	}
	root.Visible = true
	s, found := h.arena.Get(h.roots[node])
	if !found || s.mounted != root.Document.ID {
		if h.depth != 0 {
			return 0
		}
		h.assets = h.scene.Resolver()
		h.sync(node, root)
		h.sortScreens()
		s, found = h.arena.Get(h.roots[node])
	}
	if !found || s.err != nil || len(s.state) == 0 {
		return 0
	}
	return s.reference(0)
}
func (h *Host) Valid(ref ElementRef) bool { _, s := h.lookup(ref); return s != nil }
func (h *Host) Visible(ref ElementRef) bool {
	t, s := h.lookup(ref)
	if s == nil || s.scale <= 0 || t.index >= len(s.boxes) {
		return false
	}
	b := s.boxes[t.index]
	return b.Visible && b.Clip.W > 0 && b.Clip.H > 0
}
func (h *Host) CloseScreen(ref ElementRef) bool {
	_, s := h.lookup(ref)
	if s == nil {
		return false
	}
	root, _ := scene.Get[UIRoot](h.scene, s.node)
	root.Visible = false
	h.invalidate(h.roots[s.node], s)
	return true
}
func (h *Host) invalidate(key slot, s *screen) {
	h.releaseModals(s)
	h.cancel(key)
	h.forget(key)
	s.model = model{}
	s.template = nil
	s.state = nil
	s.modals = nil
	s.notices = nil
	s.animated = nil
	s.hints = nil
	s.byID = nil
	h.generation++
	s.generation = h.generation
	s.mounted = ids.AssetID{}
	s.root.Document.ID = ids.AssetID{}
	s.scale = 0
}

func (h *Host) Find(ref ElementRef, name string) ElementRef {
	t, s := h.lookup(ref)
	if s == nil || name == "" {
		return 0
	}
	id, _ := ids.ParseNodeID(name)
	var result ElementRef
	if i, ok := s.byID[id]; ok && s.descendant(i, t.index) {
		return s.reference(i)
	}
	for i := t.index; i < len(s.template.Items); i++ {
		p := &s.template.Items[i]
		if i != t.index && p.Parent < t.index {
			break
		}
		if p.Element.Name == name || !id.IsZero() && p.Element.ID == id {
			if result != 0 {
				return 0
			}
			result = s.reference(i)
		}
	}
	return result
}

func (h *Host) RequestFocus(ref ElementRef, player int) bool {
	t, s := h.lookup(ref)
	if s == nil || uint(player) >= uint(len(h.inputs)) || !h.usable(player, t, false) {
		return false
	}
	t = h.revealed(t.slot, s, t.index)
	if t.slot.IsZero() {
		return false
	}
	h.fold(player)
	h.inputs[player].focus = t
	return true
}

func (h *Host) AttachModel(ref ElementRef, node scene.NodeHandle) bool {
	_, s := h.lookup(ref)
	if s == nil || !h.scene.IsAlive(node) {
		return false
	}
	next := scene.RefTo(h.scene, node)
	if next.ID != s.target.ID {
		s.target = next
		s.bind()
	}
	return true
}

func (h *Host) SetParameter(ref ElementRef, name string, v schema.Value) error {
	_, s := h.lookup(ref)
	if s == nil {
		return fmt.Errorf("closed UI root")
	}
	x := convert(v)
	if name == "" || len(name) > 256 || x.kind == schema.KindInvalid {
		return fmt.Errorf("invalid parameter %q or type %s", name, v.Kind)
	}
	if s.values == nil {
		s.values = map[string]scalar{}
	}
	old, exists := s.values[name]
	if exists && old.kind != x.kind {
		return fmt.Errorf("%s expects %s, received %s", name, old.kind, x.kind)
	}
	if !exists && len(s.values) >= 256 {
		return fmt.Errorf("UI parameter limit reached")
	}
	s.values[name] = x
	return nil
}

func (h *Host) ApplySettings(ref ElementRef, apply bool) error {
	_, s := h.lookup(ref)
	if s == nil {
		return fmt.Errorf("closed UI root")
	}
	if s.draft == nil || s.draft.Done() {
		return nil
	}
	if apply {
		return s.draft.ApplyProfile()
	}
	s.draft.Revert()
	return nil
}

func (h *Host) SetText(ref ElementRef, name, value string) error {
	return h.SetParameter(ref, name, schema.String(value))
}
func (h *Host) SetNumber(ref ElementRef, name string, value float32) error {
	return h.SetParameter(ref, name, schema.Float32(value))
}
func (h *Host) SetFlag(ref ElementRef, name string, value bool) error {
	return h.SetParameter(ref, name, schema.Bool(value))
}
func (h *Host) Put(ref ElementRef, key, label string) bool {
	return h.updateList(ref, "put", key, label)
}
func (h *Host) Remove(ref ElementRef, key string) bool { return h.updateList(ref, "remove", key, "") }
func (h *Host) Sort(ref ElementRef) bool               { return h.updateList(ref, "sort", "", "") }
func (h *Host) Placement(ref ElementRef) ids.NodeID    { t, _ := h.lookup(ref); return t.key }

func (h *Host) updateList(ref ElementRef, operation, key, label string) bool {
	t, s := h.lookup(ref)
	if s == nil {
		return false
	}
	old := s.state[t.index].options
	if s.template.Items[t.index].Element.Kind != "list" && s.template.Items[t.index].Element.Kind != "dropdown" {
		return false
	}
	i := slices.IndexFunc(old, func(e uidoc.Choice) bool { return e.Key == key })
	var next []uidoc.Choice
	switch operation {
	case "put":
		if i < 0 {
			if len(old) >= uidoc.MaxChoices {
				return false
			}
			next = append(old[:len(old):len(old)], uidoc.Choice{Key: key, Label: label})
		} else {
			next = slices.Clone(old)
			next[i].Label = label
		}
	case "remove":
		if i < 0 {
			return false
		}
		next = slices.Delete(slices.Clone(old), i, i+1)
	case "sort":
		next = slices.Clone(old)
		slices.SortStableFunc(next, func(a, b uidoc.Choice) int {
			if result := cmp.Compare(a.Label, b.Label); result != 0 {
				return result
			}
			return cmp.Compare(a.Key, b.Key)
		})
	default:
		return false
	}
	return h.ReplaceChoices(s.node, t.key, next) == nil
}

// SetSlot restores the inventory model without generating a drop or user command.
func (h *Host) SetSlot(ref ElementRef, item, kind string) bool {
	t, s := h.lookup(ref)
	if s == nil || len(item) > 4096 || len(kind) > 256 || item == "" && kind != "" {
		return false
	}
	e := &s.template.Items[t.index].Element
	if e.Kind != "slot" || item != "" && e.Control.Accept != "" && kind != e.Control.Accept {
		return false
	}
	w := &s.state[t.index]
	if w.item == item && w.itemType == kind {
		return true
	}
	for p := range h.inputs {
		if h.inputs[p].drag.source == t {
			h.cancelGesture(p)
		}
	}
	w.item, w.itemType = item, kind
	w.revision++
	s.layoutDirty = true
	return true
}
