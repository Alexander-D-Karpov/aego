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
	s, ok := h.resolve(x.source)
	if !ok || dest.slot != x.source.slot || dest == x.source {
		return "source"
	}
	if !h.usable(player, dest, true) || !h.usable(player, x.source, true) {
		return "owner"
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
	if h.dropReason(player, t, x) != "" || len(h.pending) >= maxCommands {
		return
	}
	h.pending = append(h.pending, command{at: t, player: player, action: s.template.Items[t.index].Element.Action, drop: &x})
}
func (h *Host) applyDrop(cmd command) bool {
	x := cmd.drop
	if h.dropReason(cmd.player, cmd.at, *x) != "" {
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
