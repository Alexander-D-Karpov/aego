package gameui

import (
	"fmt"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

type testMount struct {
	asset.Resolver
	id        ids.AssetID
	gen       uint32
	blob      []byte
	supersede bool
}

func (m *testMount) Generation() uint32 { return m.gen }
func (m *testMount) UIDocument(id ids.AssetID) ([]byte, bool) {
	if m.supersede {
		m.gen++
		m.supersede = false
	}
	return m.blob, id == m.id
}
func (m *testMount) publish(t *testing.T, name string, n int) {
	t.Helper()
	var children, blocks string
	for i := 1; i <= n; i++ {
		if i > 1 {
			children += ","
		}
		children += fmt.Sprintf(`node("%032x")`, i)
		blocks += fmt.Sprintf(`button %q version=1 id=node("%032x") {rect=[%d,10,40,40] action="post"}
`, name, i, 50*(i-1))
	}
	doc, err := uidoc.Parse([]byte(fmt.Sprintf(`ui version=1 {
 root=node("%032x")
 size=[100,80]
 panel "Main" version=1 id=node("%032x") {children=[%s]}
 %s
}`, 44, 44, children, blocks)), "test.aeui")
	if err != nil {
		t.Fatal(err)
	}
	m.gen++
	m.blob = doc.Binary()
}

func newScreens(t *testing.T) (*Host, *testMount, [2]scene.NodeHandle) {
	t.Helper()
	types := scene.NewTypes(schema.NewRegistry())
	if err := scene.RegisterComponent[UIRoot](types, schema.Name(NameRoot)); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	m := &testMount{id: ids.NewAssetID()}
	m.publish(t, "Original", 2)
	sc := scene.New(types, m, scene.Options{})
	var nodes [2]scene.NodeHandle
	for i := range nodes {
		nodes[i] = sc.Create(sc.Root(), "same")
		c := scene.Add[UIRoot](sc, nodes[i])
		*c = DefaultRoot()
		c.Document = asset.NewRef[asset.UIDocument](m.id)
		c.Player = int32(i)
	}
	sc.Flush()
	sc.UpdateTransforms()
	h := &Host{scene: sc}
	h.BeginInput(inputactions.Surface{Width: 100, Height: 80, Density: 1})
	if len(h.order) != 2 {
		t.Fatal("missing roots", h.ScreenError(nodes[0]))
	}
	return h, m, nodes
}

func TestStagedReloadAndIndependentRoots(t *testing.T) {
	h, m, nodes := newScreens(t)
	defer h.close()
	a, b := h.roots[nodes[0]], h.roots[nodes[1]]
	s, _ := h.arena.Get(a)
	peer, _ := h.arena.Get(b)
	if s.template == nil || s.template != peer.template {
		t.Fatal("templates not shared", s.err, peer.err)
	}
	pos := mathx.Vec2{X: 51, Y: 10}
	one, two := h.hit(0, pos), h.hit(1, pos)
	if one.slot != a || two.slot != b || one.index != 2 || two.index != 2 {
		t.Fatal("player ownership", one, two)
	}
	p := &h.inputs[0]
	p.focus, p.capture = one, one
	s.state[2] = widget{draft: "only here", scroll: pos}
	if peer.state[2].draft != "" {
		t.Fatal("state shared between players")
	}
	m.gen++
	h.BeginInput(h.surface)
	if p.capture != one {
		t.Fatal("unrelated import cancelled pointer")
	}
	m.publish(t, "Changed", 2)
	h.BeginInput(h.surface)
	if p.focus != one || s.state[2].draft != "only here" || s.state[2].scroll != pos || s.template.Items[2].Element.Name != "Changed" {
		t.Fatal("compatible state lost")
	}
	old := s.template
	m.gen++
	m.blob = []byte("invalid")
	h.BeginInput(h.surface)
	if s.err == nil || s.template != old || h.hit(0, pos) != one {
		t.Fatal("invalid update replaced live screen")
	}
	p.capture = one
	h.activate(one, 0)
	m.publish(t, "Removed", 1)
	h.BeginInput(h.surface)
	if s.err != nil || !p.capture.slot.IsZero() || !p.focus.slot.IsZero() || len(h.pending) > 0 {
		t.Fatal("removed target kept its input", s.err)
	}
	if _, ok := h.resolve(one); ok {
		t.Fatal("stale target accepted")
	}
	prev := h.hit(0, mathx.Vec2{X: 10, Y: 10})
	h.scene.SetEnabled(nodes[0], false)
	h.scene.UpdateTransforms()
	h.BeginInput(h.surface)
	if _, ok := h.resolve(prev); ok || h.arena.Len() != 1 {
		t.Fatal("disabled root retained")
	}
	h.scene.SetEnabled(nodes[0], true)
	h.scene.UpdateTransforms()
	h.BeginInput(h.surface)
	if _, ok := h.resolve(prev); ok || h.arena.Len() != 2 {
		t.Fatal("handle reused")
	}
	h.close()
	if len(h.roots) != 0 || len(h.order) != 0 || h.arena.Len() != 0 {
		t.Fatal("world closure")
	}
}

func TestMinimizeAndSupersede(t *testing.T) {
	h, m, nodes := newScreens(t)
	defer h.close()
	s, _ := h.arena.Get(h.roots[nodes[0]])
	valid := h.surface
	pos := mathx.Vec2{X: 10, Y: 10}
	h.inputs[0].capture = h.hit(0, pos)
	h.BeginInput(inputactions.Surface{})
	if !h.hit(0, pos).slot.IsZero() || !h.inputs[0].capture.slot.IsZero() {
		t.Fatal("minimized surface kept pointer")
	}
	m.publish(t, "Candidate", 1)
	m.supersede = true
	h.BeginInput(valid)
	if s.template.Items[1].Element.Name != "Original" {
		t.Fatal("published across generations")
	}
	h.BeginInput(valid)
	if s.template.Items[1].Element.Name != "Candidate" {
		t.Fatal("fresh snapshot not applied")
	}
}

func TestIdleScreenFrameDoesNotAllocate(t *testing.T) {
	h, _, _ := newScreens(t)
	defer h.close()
	surface := h.surface
	if n := testing.AllocsPerRun(300, func() {
		h.BeginInput(surface)
		if h.hit(1, mathx.Vec2{X: 50, Y: 12}).slot.IsZero() {
			t.Fatal("expected button")
		}
	}); n != 0 {
		t.Fatalf("idle frame allocated %v objects", n)
	}
}
