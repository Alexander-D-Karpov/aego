package gameui

type drag struct {
	source     target
	revision   uint64
	item, kind string
}
type transfer struct {
	drag
	destination uint64
}

func (h *Host) dropReason(player int, dest target, x transfer) string {
	return h.validateDrop(player, dest, x, true)
}
func (h *Host) validateDrop(player int, dest target, x transfer, visible bool) string {
	s, ok := h.resolve(x.source)
	if !ok || dest.slot != x.source.slot || dest == x.source {
		return "source"
	}
	if s.root.Player >= 0 && int(s.root.Player) != player || visible && (!h.usable(player, dest, true) || !h.usable(player, x.source, true)) {
		return "owner"
	}
	if !s.accepts(player, x.source.index) || !s.accepts(player, dest.index) {
		return "disabled"
	}
	a, b := &s.state[x.source.index], &s.state[dest.index]
	if a.revision != x.revision || b.revision != x.destination || a.item != x.item || a.itemType != x.kind || x.item == "" {
		return "stale"
	}
	if b.item != "" {
		return "occupied"
	}
	e := &s.template.Items[dest.index].Element
	if e.Kind != "slot" || e.Control.Accept != "" && e.Control.Accept != x.kind {
		return "type"
	}
	return ""
}
func (h *Host) pickOrDrop(t target, player int) {
	s, ok := h.resolve(t)
	if !ok || !h.usable(player, t, true) {
		return
	}
	p := &h.inputs[player]
	w := &s.state[t.index]
	if p.drag.source.slot.IsZero() {
		if w.item != "" {
			p.drag = drag{source: t, item: w.item, kind: w.itemType, revision: w.revision}
		}
		return
	}
	x := transfer{p.drag, w.revision}
	p.drag = drag{}
	ev := s.event(t.index, player, DropRequest)
	ev.Key = x.item
	if why := h.dropReason(player, t, x); why != "" || len(h.pending) >= maxCommands {
		ev.Kind, ev.Reason = Rejected, why
		h.emit(t, ev)
		return
	}
	if !h.emit(t, ev) {
		return
	}
	ev.Kind = Applied
	h.enqueue(t, player, ev, &x)
}
func (h *Host) applyDrop(cmd command) bool {
	x := cmd.drop
	if h.validateDrop(cmd.player, cmd.at, *x, false) != "" {
		return false
	}
	s, _ := h.resolve(cmd.at)
	a, b := &s.state[x.source.index], &s.state[cmd.at.index]
	a.item, a.itemType, b.item, b.itemType = "", "", x.item, x.kind
	a.revision++
	b.revision++
	s.layoutDirty = true
	return true
}
