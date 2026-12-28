package gameui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/uidoc"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/draw"
)

type testInput struct {
	cmd              inputactions.Navigation
	strength         float32
	pressed, blocked bool
}

func (*testInput) Key(raw.Scancode)             {}
func (*testInput) Pad(int, raw.PadButton)       {}
func (*testInput) Mouse(raw.Button)             {}
func (*testInput) Wheel()                       {}
func (*testInput) Take(inputactions.Navigation) {}
func (*testInput) Glyph(string) string          { return "B" }
func (n *testInput) Read(cmd inputactions.Navigation) inputactions.Signal {
	if cmd != n.cmd {
		return inputactions.Signal{}
	}
	return inputactions.Signal{Pressed: n.pressed, Strength: n.strength}
}
func (n *testInput) BlockGameplay() { n.blocked = true }

func controls(t *testing.T, source string) (*Host, slot, *screen) {
	t.Helper()
	h, m, nodes := newScreens(t)
	t.Cleanup(h.close)
	d, err := uidoc.Parse([]byte(source), "controls.aeui")
	if err != nil {
		t.Fatal(err)
	}
	m.gen++
	m.blob = d.Binary()
	h.BeginInput(inputactions.Surface{Width: 400, Height: 240, Density: 1, Seconds: .05})
	k := h.roots[nodes[0]]
	s, _ := h.arena.Get(k)
	if s.err != nil {
		t.Fatal(s.err)
	}
	h.list = draw.NewList(16)
	return h, k, s
}
func controlSource(items ...string) string {
	var children, body []string
	for i, src := range items {
		ref := fmt.Sprintf("node(%q)", fmt.Sprintf("%032x", i+1))
		children = append(children, ref)
		kind, params, _ := strings.Cut(src, " ")
		body = append(body, kind+" "+strconv.Quote(kind)+" version=1 id="+ref+" { "+params+" }")
	}
	return fmt.Sprintf("ui version=1 {root=node(%q) size=[400,240] panel version=1 id=node(%q) {children=[%s]} %s}", fmt.Sprintf("%032x", 999), fmt.Sprintf("%032x", 999), strings.Join(children, ","), strings.Join(body, "\n"))
}
func (h *Host) sendTest(cmd inputactions.Navigation) {
	var in raw.State
	n := testInput{cmd: cmd, strength: 1, pressed: true}
	h.BeginInput(h.surface)
	h.Route(0, true, 0, &in, &n)
	h.BeginInput(h.surface)
	h.Route(0, true, 0, &in, &testInput{})
}

func TestControlIndicatorsFollowTheme(t *testing.T) {
	h, k, s := controls(t, controlSource(
		"progress rect=[0,0,160,10] fill=#b54624ff",
		"slider rect=[0,20,160,32] focusColor=#ea9132ff",
		"checkbox rect=[0,60,160,32] focusColor=#ea9132ff",
		"progress rect=[0,100,160,10]",
	))
	for i, want := range []mathx.Color{
		mathx.ColorRGB8(181, 70, 36), mathx.ColorRGB8(234, 145, 50),
		mathx.ColorRGB8(234, 145, 50), mathx.ColorRGB8(52, 201, 179),
	} {
		if got := h.paintStyle(s, i+1, h.state(k, s, i+1)).Indicator; got != want {
			t.Errorf("control %d indicator %v, want %v", i, got, want)
		}
	}
	h.SetHighContrast(true)
	for i := 1; i < len(s.state); i++ {
		st := h.paintStyle(s, i, h.state(k, s, i))
		if st.Indicator != st.Focus {
			t.Errorf("control %d ignored high contrast", i)
		}
	}
}

func TestEditChoicesBeforeFirstLayout(t *testing.T) {
	h, _, s := controls(t, controlSource(
		"list rect=[0,0,160,160] rowHeight=20 action=\"pick\"",
		"dropdown rect=[180,0,140,30] rowHeight=20 action=\"select\"",
	))
	node := s.node
	if !h.CloseScreen(s.reference(0)) {
		t.Fatal("close")
	}
	h.BeginInput(h.surface)
	root := h.Open(node)
	s, _ = h.arena.Get(h.roots[node])
	if !h.Valid(root) {
		t.Fatal("open")
	}
	for i := 1; i <= 2; i++ {
		ref := h.Find(root, s.template.Items[i].Key.String())
		if !h.Put(ref, "first", "Old") || !h.Put(ref, "last", "Last") ||
			!h.Remove(ref, "first") || !h.Put(ref, "last", "Updated") {
			t.Fatalf("editing choices in %d failed", i)
		}
	}
	h.BeginInput(h.surface)
	for i := 1; i <= 2; i++ {
		if got := s.state[i].selected(); got.Key != "last" || got.Label != "Updated" {
			t.Fatalf("choice %d after layout: %+v", i, got)
		}
	}
}

func TestVirtualRowsRebindByKey(t *testing.T) {
	h, k, s := controls(t, controlSource("list rect=[0,0,160,160] rowHeight=20 action=\"pick\""))
	at := s.at(k, 1)
	for _, n := range []int{1000, 10000} {
		options := make([]uidoc.Choice, n)
		for i := range options {
			options[i] = uidoc.Choice{Key: strconv.Itoa(i + 1), Label: "same"}
		}
		if err := h.ReplaceChoices(s.node, at.key, options); err != nil {
			t.Fatal(err)
		}
		h.sendTest(inputactions.End)
		h.list.Reset()
		h.paint(k, s)
		w := &s.state[1]
		if p := h.Profile(); p.Rows != 8 || p.RowCapacity != 8 || p.RowsCreated != 8 {
			t.Fatalf("%d choices: visible %d, retained %d, created %d", n, p.Rows, p.RowCapacity, p.RowsCreated)
		}
		if len(w.rows) != 8 || w.first != n-8 || w.selected().Key != strconv.Itoa(n) {
			t.Fatal(n, w.first, len(w.rows), w.selected())
		}
		var in raw.State
		in.ApplyMouseDown(mathx.V2(20, 15), raw.MouseLeft)
		h.Route(0, true, 0, &in, &testInput{})
		if h.inputs[0].capture != at {
			t.Fatal("no capture")
		}
		slices.Reverse(options)
		count := len(h.pending)
		if err := h.ReplaceChoices(s.node, at.key, options); err != nil {
			t.Fatal(err)
		}
		in.BeginFrame()
		in.ApplyMouseUp(mathx.V2(20, 15), raw.MouseLeft)
		h.Route(0, true, 0, &in, &testInput{})
		if w.chosen != 0 || w.first != 0 || w.selected().Key != strconv.Itoa(n) || len(h.pending) != count {
			t.Fatal("stale row callback")
		}
		if err := h.ReplaceChoices(s.node, at.key, options[1:]); err != nil {
			t.Fatal(err)
		}
		if w.selected().Key != options[1].Key {
			t.Fatal("selection after removal")
		}
		if err := h.ReplaceChoices(s.node, at.key, []uidoc.Choice{options[0], options[0]}); err == nil || w.selected().Key != options[1].Key {
			t.Fatal("bad replacement published")
		}
	}
}

func TestTabsNavigationAndDeviceRepeat(t *testing.T) {
	h, k, s := controls(t, controlSource(
		"tabs rect=[10,10,360,32] options=[{id=\"one\" panel=node(\"00000000000000000000000000000002\")},{id=\"two\" panel=node(\"00000000000000000000000000000003\")}]",
		"panel rect=[0,50,100,50] hit=block", "panel rect=[100,50,100,50] hit=block",
		"button rect=[10,110,80,40] disabledExtension=true enabled=false",
		"button rect=[110,110,80,40] tabOrder=2", "button rect=[210,110,80,40] tabOrder=1"))
	if !s.boxes[2].Visible || s.boxes[3].Visible {
		t.Fatal("initial tab")
	}
	h.sendTest(inputactions.Right)
	if s.boxes[2].Visible || !s.boxes[3].Visible || !h.hit(0, mathx.V2(50, 75)).slot.IsZero() {
		t.Fatal("inactive panel intercepted a click")
	}
	h.sendTest(inputactions.Next)
	if h.inputs[0].focus != s.at(k, 6) {
		t.Fatal("tab order")
	}
	h.sendTest(inputactions.Previous)
	if h.inputs[0].focus != s.at(k, 1) {
		t.Fatal("reverse focus")
	}
	h.sendTest(inputactions.Next)
	var input raw.State
	for i, v := range []float32{.2, .31, .29, .51, .63, .48, .36, .35, .4, .34, .39} {
		h.Route(0, true, 0, &input, &testInput{cmd: inputactions.Left, strength: v})
		want := 6
		if i >= 4 {
			want = 5
		}
		if h.inputs[0].focus.index != want {
			t.Fatal("hysteresis", i, h.inputs[0].focus.index)
		}
	}
}

func TestSlotTransferIsAtomicAtTick(t *testing.T) {
	h, k, s := controls(t, controlSource("slot rect=[0,0,100,60] item=\"core\" itemType=\"chip\"", "slot rect=[120,0,100,60] accept=\"chip\""))
	for i := range 2 {
		h.sendTest(inputactions.Submit)
		h.sendTest(inputactions.Right)
		h.sendTest(inputactions.Submit)
		if s.state[1].item != "core" || s.state[2].item != "" || len(h.pending) != 1 {
			t.Fatal("changed before tick")
		}
		if i == 0 {
			s.state[2].revision++
		} else {
			h.pending = append(h.pending, h.pending[0])
		}
		h.dispatch()
		if i == 0 {
			if s.state[1].item != "core" || s.state[2].item != "" {
				t.Fatal("stale transfer applied")
			}
			h.sendTest(inputactions.Left)
		}
	}
	if s.state[2].item != "core" || s.state[1].item != "" || s.state[1].revision != 1 {
		t.Fatal("duplicate transfer", h.inputs[0].focus == s.at(k, 1))
	}
}

func TestTouchReleaseThenMotionAndPopup(t *testing.T) {
	h, k, s := controls(t, controlSource(
		"button rect=[325,190,70,40] tooltip=\"More\" target=node(\"00000000000000000000000000000002\")",
		"popup rect=[0,0,150,100] tooltipGap=5",
		"notice rect=[0,10,150,30] open=true",
	))
	var in raw.State
	touch := raw.MouseEvent{Pos: mathx.V2(351, 210), PointerID: 42, Touch: true}
	in.ApplyPointer(touch, true)
	in.ApplyPointer(touch, false)
	in.ApplyMouseMove(mathx.V2(32, 32), mathx.V2(-319, -178))
	h.Route(0, true, 0, &in, &testInput{})
	want := mathx.Rect{X: 250, Y: 85, W: 150, H: 100}
	if s.modal() != 2 || !s.boxes[2].Visible || s.boxes[2].Clip != want {
		t.Fatal(s.modal(), s.boxes[2])
	}
	if !s.state[3].open {
		t.Fatal("notice missing")
	}
	for range 22 {
		s.layoutDirty = true
		h.BeginInput(h.surface)
	}
	if s.boxes[2].Clip != want || s.state[3].open || s.boxes[3].Visible {
		t.Fatal("incorrect timer or drift")
	}
	h.sendTest(inputactions.Cancel)
	if s.modal() >= 0 || h.inputs[0].focus != s.at(k, 1) {
		t.Fatal("focus not restored")
	}
}

func TestEllipsisLeavesWholeGraphemes(t *testing.T) {
	for _, cluster := range []string{"e\u0301", "👩‍🚀", "🇧🇷"} {
		for n := 1; n <= len([]rune(cluster)); n++ {
			got := ellipsize(cluster+"abcdef", "…", func(v string) bool { return len([]rune(v)) <= n })
			if got != "…" {
				t.Fatalf("%q split at %d into %q", cluster, n, got)
			}
		}
	}
	h, _, s := controls(t, controlSource("label rect=[0,0,95,46] maxLines=1 text=\"many words go here\""))
	w := s.state[1]
	if w.size.X > 95 || strings.Contains(w.bitmap, "\n") || !(strings.HasSuffix(w.bitmap, "…") || strings.HasSuffix(w.bitmap, "...")) {
		t.Fatalf("%q %v", w.bitmap, w.size)
	}
	h.paint(h.order[0], s)
}

func TestRestoringInventoryInvalidatesOldTransfer(t *testing.T) {
	h, _, s := controls(t, controlSource("slot rect=[0,0,100,60] item=\"core\" itemType=\"chip\"", "slot rect=[120,0,100,60] accept=\"chip\""))
	h.sendTest(inputactions.Submit)
	h.sendTest(inputactions.Right)
	h.sendTest(inputactions.Submit)
	dest := s.reference(2)
	if len(h.pending) != 1 || h.SetSlot(dest, "cell", "battery") || !h.SetSlot(dest, "adapter", "chip") {
		t.Fatal("type or restoration")
	}
	h.dispatch()
	if s.state[1].item != "core" || s.state[2].item != "adapter" || !h.SetSlot(dest, "", "") || len(h.pending) != 0 {
		t.Fatal("restoring a slot applied a stale transfer or emitted a command")
	}
}

func TestFocusSurvivesMessageReflow(t *testing.T) {
	source := controlSource(
		"label height=auto min=[0,180] text=\"Profile\"",
		"label height=auto min=[0,80] text=\"Changes pending\" bindings=[{source=param path=dirty target=visible optional=true fallback=false}]",
		"button height=auto min=[0,48] width=fill text=\"Post-processing\"",
		"button height=auto min=[0,48] width=fill text=\"Reset\"")
	h, k, s := controls(t, strings.Replace(source, "{children=", "{flow=column overflow=scroll children=", 1))
	check := s.at(k, 3)
	h.inputs[0].focus = check
	if !h.usable(0, check, true) {
		t.Fatal("unreachable checkbox", s.boxes[3])
	}
	if err := h.SetParameter(s.reference(0), "dirty", schema.Bool(true)); err != nil {
		t.Fatal(err)
	}
	h.BeginInput(h.surface)
	h.Route(0, true, 0, &raw.State{}, &testInput{})
	if h.inputs[0].focus != check || !h.usable(0, check, true) {
		t.Fatalf("message moved focus to %d, control %+v", h.inputs[0].focus.index, s.boxes[3])
	}
	h.sendTest(inputactions.Next)
	if h.inputs[0].focus != s.at(k, 4) {
		t.Fatal("next did not reveal Reset")
	}
	if !h.scroll(s, 0, mathx.V2(0, -200)) || s.boxes[0].Scroll.Y != 0 {
		t.Fatal("wheel must still scroll away from focus")
	}
}
