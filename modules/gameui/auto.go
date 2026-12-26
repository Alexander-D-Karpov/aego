package gameui

import (
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
)

// QueueButton schedules one already presented command on the next input tick.
func (h *Host) QueueButton(root ElementRef, action, payload string, player int) bool {
	base, s := h.lookup(root)
	if s == nil || action == "" || payload == "" || uint(player) >= uint(len(h.inputs)) || len(h.pending) >= maxCommands || h.restoring != nil || h.world.Replaying() {
		return false
	}
	if track, ok := engine.ServiceOf[inputactions.CommandTrack](h.world, inputactions.ReaderID); ok && track.Replaying() {
		return false
	}
	var found target
	for i := base.index; i < len(s.template.Items); i++ {
		item := &s.template.Items[i]
		if i != base.index && item.Parent < base.index {
			break
		}
		e := &item.Element
		if e.Kind != "button" || e.Action != action {
			continue
		}
		if !found.slot.IsZero() || e.Control.ScriptEvent != uidoc.ScriptCommand || e.Control.Close || !e.Control.Target.IsZero() || e.Control.Settings != "" {
			return false
		}
		found = s.at(base.slot, i)
	}
	if found.slot.IsZero() || !h.usable(player, found, true) || !s.accepts(player, found.index) {
		return false
	}
	for _, cmd := range h.pending {
		if cmd.at == found {
			return false
		}
	}
	ev := s.event(found.index, player, Applied)
	if ev.Key != payload {
		return false
	}
	cmd := h.enqueue(found, player, ev, nil)
	if cmd == nil {
		return false
	}
	cmd.automatic = true
	return true
}
