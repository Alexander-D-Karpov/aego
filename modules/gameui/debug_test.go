package gameui

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
)

func TestStableUIAddress(t *testing.T) {
	h, _, nodes := newScreens(t)
	defer h.close()
	els := h.Elements(nodes[0])
	a := Address{Element: els[1].Element.String()}
	if _, err := h.InspectAddress(a); err == nil || !strings.Contains(err.Error(), "matched 2") {
		t.Fatalf("expected candidates, got %v", err)
	}
	player := 1
	a.Player = &player
	z, err := h.InspectAddress(a)
	if err != nil || z.Info.Owner != 1 || len(z.Ancestors) != 1 || len(z.Hits) == 0 || z.Address.Screen != h.scene.ID(nodes[1]).String() {
		t.Fatal("incorrect instance", err)
	}
	if pt, err := h.ClickPoint(a); err != nil || h.hit(player, pt).key != z.Info.Placement {
		t.Fatal("point", pt, err)
	}
	player = 0
	a.Screen = h.scene.ID(nodes[1]).String()
	if _, err = h.ClickPoint(a); err == nil {
		t.Fatal("cross player hit")
	}
}
func TestInspectCoveredAndBroken(t *testing.T) {
	h, _, s := controls(t, controlSource("button rect=[10,10,100,50] bindings=[{source=param path=\"missing\" target=text}]", "button rect=[10,10,100,50]"))
	a := Address{Screen: s.id.String(), Element: s.template.Items[1].Element.ID.String()}
	z, err := h.InspectAddress(a)
	if err != nil || len(z.Hits) < 2 || !slices.ContainsFunc(z.Hits, func(hit Hit) bool {
		return hit.Address.Screen == a.Screen && hit.Address.Element == a.Element && hit.Reason == "covered"
	}) || len(z.Bindings) == 0 || z.Info.Issue == "" {
		t.Fatalf("%v, hits %v, issue %q", err, z.Hits, z.Info.Issue)
	}
	if _, err = h.ClickPoint(a); err == nil {
		t.Fatal("clicked a covered button")
	}
	h.Trace(true)
	for i := range traceLimit + 3 {
		h.record(Receipt{Sequence: uint64(i)})
	}
	if log := h.Receipts(); len(log) != traceLimit || log[0].Sequence != 3 {
		t.Fatal("unbounded trace")
	}
	h.Trace(false)
	if h.Receipts() != nil {
		t.Fatal("trace retained")
	}
}
func TestAddressedListScroll(t *testing.T) {
	h, k, s := controls(t, controlSource("list rect=[0,0,160,60] rowHeight=20"))
	it := s.at(k, 1)
	var items []uidoc.Choice
	for range 30 {
		items = append(items, uidoc.Choice{Key: ids.NewNodeID().String(), Label: "Same"})
	}
	if err := h.ReplaceChoices(s.node, it.key, items); err != nil {
		t.Fatal(err)
	}
	a := Address{Screen: s.id.String(), Placement: it.key.String(), Item: items[28].Key}
	if _, err := h.ClickPoint(a); err == nil {
		t.Fatal("implicitly scrolled list")
	}
	if err := h.ScrollTo(a); err != nil {
		t.Fatal(err)
	}
	if pos, err := h.ClickPoint(a); err != nil || pos == (mathx.Vec2{}) {
		t.Fatal("visible item", pos, err)
	}
}
