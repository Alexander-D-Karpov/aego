package gameui

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/uidoc"
)

func TestProjectionRevisionAndRounding(t *testing.T) {
	h, k, s := controls(t, controlSource(
		"label bindings=[{source=param path=ammo target=text format=\"x{value}\" optional=true fallback=\"none\"}]",
		"label bindings=[{source=param path=ammo target=text mode=once}]",
		"slider rect=[0,0,100,25] range=[0,10] step=0.25 bindings=[{source=param path=ammo target=value mode=commit round=nearest}]",
		"progress range=[0,10] bindings=[{source=param path=ammo target=value transform=normalize},{source=param path=capacity target=max}]",
	))
	if len(s.readers) != 2 || s.text(1) != "none" {
		t.Fatal("fallback or duplicate readers", s.text(1))
	}
	root := s.reference(0)
	set := func(name string, n int64) {
		t.Helper()
		if err := h.SetParameter(root, name, schema.Int64(n)); err != nil {
			t.Fatal(err)
		}
	}
	target := s.at(k, 3)
	commits := 0
	h.Listen(s.node, target.key, Commit, AtTarget, func(*UIEvent) { commits++ })
	set("ammo", 1)
	set("ammo", 4)
	set("capacity", 8)
	h.flushModel(s)
	if s.text(1) != "x4" || s.text(2) != "4" || s.state[4].value != .5 || s.numeric(4).Fraction(.5) != .5 {
		t.Fatal(s.text(1), s.text(2), s.state[4].value)
	}
	s.layoutDirty = false
	set("capacity", 16)
	h.flushModel(s)
	if s.layoutDirty {
		t.Fatal("range-only update invalidated layout")
	}
	if s.state[4].value != .25 || commits != 0 {
		t.Fatal("model refresh emitted commit or stale ratio")
	}
	h.adjust(target, 0, 6.75, true)
	h.flushModel(s)
	if commits != 1 || s.text(1) != "x7" || s.text(2) != "4" || s.state[3].value != 7 {
		t.Fatal(commits, s.text(1), s.text(2), s.state[3].value)
	}
	if h.SetParameter(root, "ammo", schema.String("bad")) == nil {
		t.Fatal("type changed")
	}
	if x := testing.AllocsPerRun(100, func() { h.flushModel(s) }); x != 0 {
		t.Fatal("idle allocations", x)
	}
}

func TestBindingsRejectStaleDraft(t *testing.T) {
	h, k, s := controls(t, controlSource("textInput rect=[0,0,80,30] bindings=[{source=param path=handle target=text mode=commit}]"))
	r, x := s.reference(0), s.at(k, 1)
	set := func(v string) {
		t.Helper()
		if err := h.SetParameter(r, "handle", schema.String(v)); err != nil {
			t.Fatal(err)
		}
		h.flushModel(s)
	}
	set("before")
	h.editInput(x, 0, false)
	s.state[1].draft = "mine"
	set("theirs")
	if s.text(1) != "mine" {
		t.Fatal("draft lost")
	}
	h.editInput(x, 0, true)
	if s.values["handle"].text != "theirs" || s.text(1) != "theirs" || !strings.Contains(s.state[1].bound.issue, "changed") {
		t.Fatal(s.text(1), s.state[1].bound.issue)
	}
	h.editInput(x, 0, false)
	s.state[1].draft = "accepted"
	h.editInput(x, 0, true)
	if s.values["handle"].text != "accepted" || s.state[1].bound.issue != "" {
		t.Fatal("recovery")
	}
}

func TestEventRouteAndOwnerLifetime(t *testing.T) {
	h, k, s := controls(t, controlSource("button rect=[0,0,80,30] action=\"buy\""))
	root, x := s.at(k, 0), s.at(k, 1)
	var phases []EventPhase
	record := func(e *UIEvent) {
		if e.Sender != x.key || e.Owner != s.node {
			t.Fatal("wrong sender")
		}
		phases = append(phases, e.Phase)
	}
	h.Listen(s.node, root.key, Activate, Capture, record)
	var off func()
	off = h.Listen(s.node, x.key, Activate, AtTarget, func(e *UIEvent) { record(e); e.PreventDefault(); off() })
	h.Listen(s.node, root.key, Activate, Bubble, record)
	h.Listen(s.node, root.key, Activate, Unhandled, record)
	h.submit(0, x, nil)
	if !slices.Equal(phases, []EventPhase{Capture, AtTarget, Bubble}) || len(h.pending) != 0 {
		t.Fatal(phases)
	}
	phases = nil
	h.submit(0, x, nil)
	if !slices.Equal(phases, []EventPhase{Capture, Bubble, Unhandled}) || len(h.pending) != 1 {
		t.Fatal(phases)
	}
	ref := s.reference(0)
	if !h.CloseScreen(ref) || h.Valid(ref) || len(h.pending) != 0 || len(h.listeners) != 0 {
		t.Fatal("close leaked")
	}
	if h.Open(s.node) == 0 || h.Valid(ref) {
		t.Fatal("mount generation")
	}
}
func TestButtonCarriesPresentedIdentity(t *testing.T) {
	h, k, s := controls(t, controlSource(`button action="reply" bindings=[{source=param path=token target=payload optional=true fallback=""}]`))
	root, x := s.reference(0), s.at(k, 1)
	set := func(token string) {
		t.Helper()
		if err := h.SetText(root, "token", token); err != nil {
			t.Fatal(err)
		}
		h.flushModel(s)
	}
	set("9223372036854775807/accept")
	h.submit(0, x, nil)
	if len(h.pending) != 1 || h.pending[0].event.Key != "9223372036854775807/accept" || !s.restoreInput(&h.pending[0]) {
		t.Fatal("missing answer", h.pending)
	}
	h.inputs[0].capture = x
	set("9223372036854775807/accept")
	if h.inputs[0].capture != x {
		t.Fatal("unchanged answer lost capture")
	}
	set("2/decline")
	if !h.inputs[0].capture.slot.IsZero() || s.restoreInput(&h.pending[0]) || h.pending[0].event.Key != "9223372036854775807/accept" {
		t.Fatal("a new answer reused the old input")
	}
	for _, field := range []string{`button bindings=[{source=param path=token target=payload mode=commit}]`, `label bindings=[{source=param path=token target=payload}]`, `button bindings=[{source=param path=token target=payload fallback=1}]`} {
		if _, err := uidoc.Parse([]byte(controlSource(field)), "bad.aeui"); err == nil {
			t.Fatal(field)
		}
	}
}

func TestBindingImportRejectsUnsafeRoutes(t *testing.T) {
	for _, field := range []string{"source=script path=bad target=value", "source=param path=k target=value mode=commit round=auto", "source=action path=jump target=value mode=commit", "source=param path=n target=value fallback=false", "source=param path=n target=value transform=exec"} {
		code := controlSource("slider bindings=[{" + field + "}]")
		if _, err := uidoc.Parse([]byte(code), "bad.aeui"); err == nil {
			t.Fatal(field)
		}
	}
}
