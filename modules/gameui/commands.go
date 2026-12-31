package gameui

import (
	"fmt"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/render/text/shaped"
	"go.akarpov.ru/aego/script/vm"
)

type stringFactory interface{ NewString(string) vm.Value }

func scriptString(s scriptevents.Strings, text string) vm.Value {
	if v, ok := s.(stringFactory); ok {
		return v.NewString(text)
	}
	return s.Intern(text)
}

func (s *screen) writeRevision(i int) (uint64, bool) {
	w := s.state[i].bound
	if w == nil || w.write < 0 {
		return 0, false
	}
	p := &s.links[w.write]
	return p.seen, p.spec.Source == "component" || p.spec.Source == "script"
}

func (h *Host) commit(s *screen, t target, ev UIEvent, expected uint64) bool {
	if w := s.state[t.index].bound; w != nil {
		w.issue = ""
		if err := h.commitValue(s, t.index, ev, expected); err != nil {
			w.issue = err.Error()
			if w.write >= 0 {
				s.links[w.write].seen = 0
			}
			h.flushModel(s)
			ev.Kind, ev.Reason = Rejected, w.issue
			h.emit(t, ev)
			return false
		}
	}
	ev.Kind = Commit
	h.emit(t, ev)
	h.announceControl(t, ev.Player, "confirm")
	_, ok := h.resolve(t)
	return ok
}

// A command can outlive the modal that created it. Ownership and enabled state still apply.
func (s *screen) accepts(player, i int) bool {
	if s.root.Player >= 0 && int(s.root.Player) != player {
		return false
	}
	for ; i >= 0; i = s.template.Items[i].Parent {
		w := s.state[i].bound
		if !s.template.Items[i].Element.Enabled || w != nil && w.disabled {
			return false
		}
	}
	return true
}

func (s *screen) recordCommand(cmd command) inputactions.Command {
	ev := cmd.event
	c := inputactions.Command{Owner: s.id, Document: s.mounted, Placement: cmd.at.key, Player: cmd.player, Action: cmd.action, Payload: ev.Key, Value: ev.Value, Checked: ev.Checked, Sequence: ev.Sequence}
	if cmd.drop != nil {
		c.Source = cmd.drop.source.key
	}
	if s.template.Items[cmd.at.index].Element.Kind == "textInput" {
		c.Payload = ev.Text
	}
	return c
}

func (h *Host) invalidCommand(sequence uint64) {
	h.replayError = fmt.Errorf("UI replay command %d no longer matches the mounted document or model", sequence)
	if h.log != nil {
		h.log.Error(h.replayError.Error(), log.F("sequence", sequence))
	}
}
func (h *Host) ReplayError() error { return h.replayError }

func (h *Host) readCommands(track inputactions.CommandTrack) {
	clear(h.pending)
	h.pending = h.pending[:0]
	for n := 0; n < maxCommands; n++ {
		c, ok := track.NextCommand()
		if !ok {
			return
		}
		key := h.roots[h.scene.Handle(c.Owner)]
		s, ok := h.arena.Get(key)
		if !ok || s.mounted != c.Document || c.Player < 0 || c.Player >= len(h.inputs) {
			h.invalidCommand(c.Sequence)
			continue
		}
		i, ok := s.byID[c.Placement]
		if !ok || !s.accepts(c.Player, i) {
			h.invalidCommand(c.Sequence)
			continue
		}
		e := &s.template.Items[i].Element
		_, fixed := s.writeRevision(i)
		hasSource := !c.Source.IsZero()
		if c.Action != e.Action || (e.Kind == "slot") != hasSource || !fixed && c.Action == "" && c.Source.IsZero() {
			h.invalidCommand(c.Sequence)
			continue
		}
		ev := s.event(i, c.Player, Applied)
		ev.Sequence, ev.Key, ev.Value, ev.Checked = c.Sequence, c.Payload, c.Value, c.Checked
		if e.Kind == "textInput" {
			ev.Text, ev.Key = c.Payload, ""
		}
		cmd := command{at: s.at(key, i), player: c.Player, action: c.Action, event: ev, replay: true}
		if !c.Source.IsZero() {
			j, found := s.byID[c.Source]
			if !found || s.template.Items[j].Element.Kind != "slot" {
				h.invalidCommand(c.Sequence)
				continue
			}
			cmd.drop = &transfer{drag: drag{source: s.at(key, j), item: c.Payload}}
		}
		h.issued = max(h.issued, c.Sequence)
		h.pending = append(h.pending, cmd)
	}
}

// Resolve each transfer after the preceding command has been applied, including same-tick chains.
func (s *screen) restoreInput(cmd *command) bool {
	i, ev := cmd.at.index, cmd.event
	w := &s.state[i]
	e := &s.template.Items[i].Element
	switch e.Kind {
	case "button":
		return ev.Key == s.event(i, cmd.player, Applied).Key
	case "slot":
		x := cmd.drop
		a := &s.state[x.source.index]
		x.revision, x.destination, x.kind = a.revision, w.revision, a.itemType
	case "textInput":
		if !validInput(ev.Text, e.Control.Validator) || len(shaped.Boundaries([]rune(ev.Text), nil)) > e.Control.MaxLength+1 {
			return false
		}
		w.committed = ev.Text
	case "toggle", "checkbox":
		w.checked = ev.Checked
	case "radio":
		if ev.Key != e.Control.Key || !ev.Checked {
			return false
		}
		s.checkRadio(i)
	case "list", "dropdown", "tabs":
		old := w.selected().Key
		w.choose(ev.Key)
		if w.selected().Key != ev.Key {
			w.choose(old)
			return false
		}
		if e.Kind == "tabs" {
			s.syncTabs(i)
		}
	case "slider", "stepper":
		r := s.numeric(i)
		if ev.Value < r.Min || ev.Value > r.Max {
			return false
		}
		w.value = ev.Value
	}
	s.layoutDirty = true
	return true
}
