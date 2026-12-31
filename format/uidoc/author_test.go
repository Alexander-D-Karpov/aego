package uidoc

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

func TestReframePreservesPositionAcrossAnchorChanges(t *testing.T) {
	d := mustParse(t, sample)
	root := ids.NewAssetID()
	area := mathx.Rect{W: 1280, H: 720}
	key := d.Elements[1].ID
	want := d.Elements[1].Bounds
	for _, test := range []struct{ lo, hi, pivot mathx.Vec2 }{
		{mathx.Vec2{}, mathx.Vec2{X: 1, Y: 1}, mathx.Vec2{X: .5, Y: .5}},
		{mathx.Vec2{X: 1, Y: .5}, mathx.Vec2{X: 1, Y: .5}, mathx.Vec2{X: 1, Y: .5}},
		{mathx.Vec2{}, mathx.Vec2{}, mathx.Vec2{}},
	} {
		var err error
		d, err = d.Reframe(map[ElementID]FrameEdit{key: {Parent: area, Bounds: want, Reanchor: true, AnchorMin: test.lo, AnchorMax: test.hi, Pivot: test.pivot}})
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := Expand(root, files{root: d.Binary()})
		if err != nil {
			t.Fatal(err)
		}
		if got := tpl.Arrange(nil, area, 1)[1].Bounds; got != want {
			t.Fatal(got, want)
		}
	}
	managed, err := d.Change(d.Root, func(n *aetext.Node) { n.SetField("flow", aetext.Ident("row")) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = managed.Reframe(map[ElementID]FrameEdit{key: {Parent: area, Bounds: want}}); err == nil {
		t.Fatal("edited a managed position")
	}
}
func TestPaletteAndSelectionTransactions(t *testing.T) {
	d := mustParse(t, sample)
	before := d.Text()
	for _, k := range Palette() {
		next, id, err := d.Insert(d.Root, 1, k.Name, mathx.Rect{X: 5, Y: 8, W: 150, H: 40}, func(n *aetext.Node) {
			if k.Name == "include" {
				n.SetField("document", aetext.AssetRef(ids.NewAssetID().String()))
			}
		})
		if err != nil {
			t.Errorf("%s: %v", k.Name, err)
			continue
		}
		if p, j := next.Parent(id); p != d.Root || j != 1 {
			t.Fatal(k.Name, p, j)
		}
	}
	a, b := d.Elements[1].ID, d.Elements[2].ID
	next, remap, err := d.CopyManyTo([]ElementID{b, a}, d, d.Root, 1)
	if err != nil {
		t.Fatal(err)
	}
	x, _ := next.Lookup(remap[a])
	if x.FocusNext != remap[b] || x.FocusNext == b {
		t.Fatal("stale focus link")
	}
	if _, err = next.Delete(remap[b]); err == nil {
		t.Fatal("removed a referenced button")
	}
	undone, err := next.DeleteMany([]ElementID{remap[b], remap[a]})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(undone.Text(), before) || !bytes.Equal(before, d.Text()) {
		t.Fatal("unrelated changes")
	}
}
