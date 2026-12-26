package gameui

import (
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine"
)

type readingInput struct {
	playing  bool
	commands []inputactions.Command
}

func (t *readingInput) Replaying() bool                      { return t.playing }
func (t *readingInput) Recording() bool                      { return !t.playing }
func (t *readingInput) RecordCommand(c inputactions.Command) { t.commands = append(t.commands, c) }
func (t *readingInput) NextCommand() (inputactions.Command, bool) {
	if len(t.commands) == 0 {
		return inputactions.Command{}, false
	}
	c := t.commands[0]
	t.commands = t.commands[1:]
	return c, true
}

func TestAutomaticButtonUsesRecordedInput(t *testing.T) {
	const next = `button action="next" rect=[8,10,100,45] scriptEvent=OnUICommand bindings=[{source=param path=token target=payload optional=true fallback="1"}]`
	h, k, s := controls(t, controlSource(next, `button action="both" rect=[140,10,100,45] bindings=[{source=param path=token target=payload optional=true fallback="1"}]`))
	h.world = engine.NewWorld("reader")
	track := &readingInput{}
	h.world.SetView(inputactions.ReaderID, track)
	root := s.reference(0)
	count := 0
	h.Listen(s.node, s.at(k, 1).key, Applied, AtTarget, func(e *UIEvent) {
		count++
		if e.Key != "1" {
			t.Fatal(e)
		}
	})
	if h.QueueButton(root, "both", "1", 0) || h.QueueButton(root, "next", "1", 1) || h.QueueButton(root, "next", "2", 0) || h.QueueButton(root, "next", "", 0) {
		t.Fatal("bad target accepted")
	}
	if !h.QueueButton(root, "next", "1", 0) || h.QueueButton(root, "next", "1", 0) || count != 0 {
		t.Fatal("not deferred or duplicated")
	}
	if err := h.SetText(root, "token", "2"); err != nil {
		t.Fatal(err)
	}
	h.flushModel(s)
	h.FixedInput(track)
	if count != 0 || len(track.commands) != 0 {
		t.Fatal("stale request applied")
	}
	if err := h.SetText(root, "token", "1"); err != nil {
		t.Fatal(err)
	}
	h.flushModel(s)
	if !h.QueueButton(root, "next", "1", 0) {
		t.Fatal("fresh request failed")
	}
	h.FixedInput(track)
	if count != 1 || len(track.commands) != 1 || track.commands[0].Payload != "1" {
		t.Fatal(count, track.commands)
	}
	track.playing = true
	if h.QueueButton(root, "next", "1", 0) {
		t.Fatal("unexpected live request while replaying")
	}
	h.FixedInput(track)
	h.FixedInput(track)
	if h.ReplayError() != nil || count != 2 || len(track.commands) != 0 {
		t.Fatal(count, h.ReplayError(), track.commands)
	}
	h, _, s = controls(t, controlSource(next, next))
	if h.QueueButton(s.reference(0), "next", "1", 0) {
		t.Fatal("ambiguous action")
	}
}
