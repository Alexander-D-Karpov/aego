package asset

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/ids"
)

func TestDependenciesIncremental(t *testing.T) {
	const n = 10000
	id := func(i int) ids.AssetID { return ids.AssetID{Lo: uint64(i + 1)} }
	idx := NewIndex()
	for i := 0; i < n; i++ {
		e := Entry{ID: id(i)}
		for j := 1; j <= 5; j++ {
			e.Deps = append(e.Deps, id((i+j)%n))
		}
		idx.Put(e)
	}
	at := time.Now()
	g := NewDependencies(idx)
	cold := time.Since(at)
	at = time.Now()
	for i := 0; i < 40; i++ {
		if len(g.Users(id(i))) != 5 {
			t.Fatal(i)
		}
	}
	page := time.Since(at)
	rng := rand.New(rand.NewPCG(1, 2))
	for turn := 0; turn < 256; turn++ {
		e := Entry{ID: id(rng.IntN(n)), Deps: []ids.AssetID{id(rng.IntN(n))}}
		version := g.Revision()
		at = time.Now()
		if err := g.Update(version, []Entry{e}, nil); err != nil {
			t.Fatal(err)
		}
		dur := time.Since(at)
		if turn == 0 {
			t.Logf("10000 assets / 50000 edges: cold=%v first 40=%v update=%v", cold, page, dur)
		}
		if g.Update(version, nil, []ids.AssetID{e.ID}) == nil {
			t.Fatal("accepted late delete")
		}
		if turn%5 == 1 {
			if err := g.Update(g.Revision(), nil, []ids.AssetID{e.ID}); err != nil {
				t.Fatal(err)
			}
			idx.Delete(e.ID)
		} else {
			idx.Put(e)
		}
	}
	if err := g.Update(g.Revision(), []Entry{{ID: id(1)}}, []ids.AssetID{id(1)}); err == nil {
		t.Fatal("accepted duplicate owner")
	}
	full := NewDependencies(idx)
	if !reflect.DeepEqual(g.entries, full.entries) || !reflect.DeepEqual(g.incoming, full.incoming) {
		t.Fatal("incremental graph differs from a clean build")
	}
}

func TestShortestCycleAndMissing(t *testing.T) {
	a, b, c, d := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}, ids.AssetID{Lo: 3}, ids.AssetID{Lo: 4}
	g := NewDependencies(nil)
	changed := []Entry{{ID: a, Deps: []ids.AssetID{c, b, c}}, {ID: b, Deps: []ids.AssetID{a, d}}, {ID: c, Deps: []ids.AssetID{d}}}
	if err := g.Update(g.Revision(), changed, nil); err != nil {
		t.Fatal(err)
	}
	changed[0].Deps[1] = d
	e, _ := g.Entry(a)
	e.Deps[0] = d
	if path := g.Shortest([]ids.AssetID{a}, d); !slices.Equal(path, []ids.AssetID{a, b, d}) {
		t.Fatal(path)
	}
	if g.Shortest([]ids.AssetID{a}, ids.AssetID{Lo: 10}) != nil {
		t.Fatal("cycle led to a phantom target")
	}
	if !slices.Equal(g.Users(d), []ids.AssetID{b, c}) {
		t.Fatal(g.Users(d))
	}
}
