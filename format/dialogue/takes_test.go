package dialogue

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

func TestTakesArePresentationDependencies(t *testing.T) {
	doc, err := Parse(fixture(t), "radio")
	if err != nil {
		t.Fatal(err)
	}
	root := doc.Source()
	b := root.Blocks[1]
	line := identity(b)
	takes := []Take{
		{"A", "en", ids.AssetID{Lo: 20}, 1, true},
		{"B", "en", ids.AssetID{Lo: 21}, 2, false},
		{"A", "ru", ids.AssetID{Lo: 22}, 2, true},
	}
	if err = SetTakes(b, takes); err != nil {
		t.Fatal(err)
	}
	src := aetext.Write(root)
	d, err := Parse(src, "voiced")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Decode(d.Binary(), "voiced")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Takes(line), takes) || g.Revision() == doc.Graph().Revision() || g.LogicRevision() != doc.Graph().LogicRevision() {
		t.Fatal("recordings changed save compatibility or were lost")
	}
	for _, take := range takes {
		if !slices.Contains(g.Dependencies(), take.Clip) {
			t.Fatal("missing", take)
		}
	}
	g.Takes(line)[0].Active = false
	if en, ok := g.ActiveTake(line, "en"); !ok || en != takes[0] {
		t.Fatal(en)
	}
	if _, ok := g.ActiveTake(line, "de"); ok {
		t.Fatal("unrequested fallback")
	}
	for _, bad := range []Take{
		takes[0], {"C", "en", takes[0].Clip, 1, true}, {"C", "EN", takes[0].Clip, 1, false},
		{"C", "fr", ids.AssetID{}, 2, false}, {"C", "fr", takes[1].Clip, 0, false},
	} {
		if err := SetTakes(b, append(takes, bad)); err == nil || !bytes.Equal(src, aetext.Write(root)) {
			t.Fatal(bad, err)
		}
	}
	if err = SetTakes(b, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Field("takes"); ok {
		t.Fatal("retained empty list")
	}
}
