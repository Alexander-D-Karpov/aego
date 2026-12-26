package gameui

import (
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/scene"
)

// UIEvent uses placement IDs, so two copies of the same included control remain distinct.
type UIEvent struct {
	Kind                      EventKind
	Phase                     EventPhase
	Owner                     scene.NodeHandle
	Sender, Current           ids.NodeID
	Player                    int
	Action, Key, Text, Reason string
	Value                     float32
	Checked                   bool
	Sequence, Tick            uint64
	stop, prevent             bool
}

type EventKind string

const (
	Press            EventKind = "press"
	Activate         EventKind = "activate"
	Change           EventKind = "change"
	Commit           EventKind = "commit"
	Select           EventKind = "select"
	Cancel           EventKind = "cancel"
	Focus            EventKind = "focus"
	Blur             EventKind = "blur"
	DropRequest      EventKind = "dropRequest"
	Dropped          EventKind = "drop"
	Rejected         EventKind = "reject"
	Opened           EventKind = "open"
	Closed           EventKind = "close"
	Applied          EventKind = "applied"
	TransitionEnd    EventKind = "transitionEnd"
	TransitionCancel EventKind = "transitionCancel"
)

type EventPhase uint8

const (
	Capture EventPhase = iota
	AtTarget
	Bubble
	Unhandled
)

func (e *UIEvent) StopPropagation() { e.stop = true }
func (e *UIEvent) PreventDefault()  { e.prevent = true }

type listener struct {
	id    uint64
	root  slot
	key   ids.NodeID
	phase EventPhase
	kind  EventKind
	fn    func(*UIEvent)
}
type events struct {
	listeners []listener
	seq       uint64
	depth     int
}

func (h *Host) Listen(node scene.NodeHandle, placement ids.NodeID, kind EventKind, phase EventPhase, fn func(*UIEvent)) func() {
	key := h.roots[node]
	s, ok := h.arena.Get(key)
	if !ok || fn == nil || phase > Unhandled || len(h.listeners) >= 4096 {
		return nil
	}
	if _, ok := s.byID[placement]; !ok {
		return nil
	}
	h.seq++
	id := h.seq
	h.listeners = append(h.listeners, listener{id, key, placement, phase, kind, fn})
	return func() {
		for i := range h.listeners {
			if h.listeners[i].id == id {
				h.listeners[i].fn = nil
				break
			}
		}
		h.prune()
	}
}
func (h *Host) prune() {
	if h.depth == 0 {
		h.listeners = slices.DeleteFunc(h.listeners, func(l listener) bool { return l.fn == nil })
	}
}
func (h *Host) forget(key slot) {
	for i := range h.listeners {
		if h.listeners[i].root == key {
			h.listeners[i].fn = nil
		}
	}
	h.prune()
}

func (h *Host) emit(t target, e UIEvent) bool {
	if h.trace != nil && h.restoring == nil && !t.key.IsZero() {
		h.record(Receipt{Kind: e.Kind, Sender: t.key, Receiver: t.key, Player: e.Player, Phase: AtTarget, Sequence: e.Sequence})
	}
	if len(h.listeners) == 0 || h.restoring != nil {
		return true
	}
	if h.depth >= 8 {
		return false
	}
	s, ok := h.resolve(t)
	if !ok {
		return false
	}
	e.Owner, e.Sender = s.node, t.key
	var chain [65]ids.NodeID
	n := 0
	for i := t.index; i >= 0 && n < len(chain); i = s.template.Items[i].Parent {
		chain[n] = s.template.Items[i].Key
		n++
	}
	h.depth++
	defer func() { h.depth--; h.prune() }()
	end := len(h.listeners)
	send := func(phase EventPhase, key ids.NodeID) {
		e.Phase, e.Current = phase, key
		for j := 0; j < end; j++ {
			l := h.listeners[j]
			if l.fn != nil && l.root == t.slot && l.key == key && l.phase == phase && (l.kind == "" || l.kind == e.Kind) {
				l.fn(&e)
				if h.trace != nil && (key != t.key || e.stop || e.prevent) {
					h.record(Receipt{Kind: e.Kind, Player: e.Player, Phase: phase, Sender: t.key, Receiver: key, Consumed: e.stop || e.prevent, Sequence: e.Sequence})
				}
				if e.stop {
					break
				}
			}
		}
	}
	for i := n - 1; i > 0 && !e.stop; i-- {
		send(Capture, chain[i])
	}
	if !e.stop {
		send(AtTarget, t.key)
	}
	for i := 1; i < n && !e.stop; i++ {
		send(Bubble, chain[i])
	}
	if !e.stop && !e.prevent {
		send(Unhandled, chain[n-1])
	}
	return !e.prevent
}

func (s *screen) event(i int, player int, kind EventKind) UIEvent {
	w := &s.state[i]
	e := &s.template.Items[i].Element
	ev := UIEvent{Kind: kind, Player: player, Action: e.Action, Key: w.selected().Key, Text: w.committed, Checked: w.checked, Value: w.value, Sender: s.template.Items[i].Key, Owner: s.node}
	switch e.Kind {
	case "button":
		if w.bound != nil {
			ev.Key = w.bound.payload
		}
	case "radio":
		ev.Key = e.Control.Key
	case "slot":
		ev.Key = w.item
	}
	return ev
}

func (h *Host) notify(t target, player int, kind EventKind) bool {
	if len(h.listeners) == 0 && h.trace == nil {
		return true
	}
	s, ok := h.resolve(t)
	return ok && h.emit(t, s.event(t.index, player, kind))
}
