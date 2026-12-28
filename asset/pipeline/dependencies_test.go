package pipeline

import (
	"os"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

func TestDependencyReaders(t *testing.T) {
	pr := newProject(t)
	file := write(t, pr, "assets/a.txt", "a")
	write(t, pr, "assets/b.txt", "b")
	p := openPipeline(t, pr, &savedDependencyImporter{calls: map[string]int{}})
	if _, _, err := p.Scan(); err != nil {
		t.Fatal(err)
	}
	batch, err := p.ImportAll()
	if err != nil || len(batch.Failed)+len(batch.Retry) != 0 {
		t.Fatal(batch, err)
	}
	a, _ := p.Lookup("assets/a.txt")
	b, _ := p.Lookup("assets/b.txt")
	var first, second DependencyView
	g, _, _ := p.RefreshDependencies(&first)
	old, _, _ := p.RefreshDependencies(&second)
	if !slices.Equal(g.Users(a), []ids.AssetID{b}) {
		t.Fatal(g.Users(a))
	}
	if err := p.Move(b, "assets/renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if first.Current(p) {
		t.Fatal("rename missed")
	}
	same, changed, reset := p.RefreshDependencies(&first)
	if reset || same != g || !slices.Equal(changed, []ids.AssetID{b}) {
		t.Fatal(changed, reset)
	}
	if v, _ := g.Entry(b); v.Source != "assets/renamed.txt" {
		t.Fatal(v)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Scan(); err != nil {
		t.Fatal(err)
	}
	if _, changed, reset = p.RefreshDependencies(&first); reset || !slices.Equal(changed, []ids.AssetID{a}) {
		t.Fatal(changed, reset)
	}
	if v, _ := g.Entry(a); !v.Missing {
		t.Fatal(v)
	}
	if v, _ := old.Entry(a); v.Missing {
		t.Fatal("other snapshot changed")
	}
	if _, changed, reset = p.RefreshDependencies(&second); reset || len(changed) != 2 {
		t.Fatal(changed, reset)
	}
	if v, _ := old.Entry(b); v.Source != "assets/renamed.txt" {
		t.Fatal(v)
	}
}

func TestDependencyUpdateCost(t *testing.T) {
	p := newPipeline(t.TempDir(), nil, nil)
	const n = 10000
	id := func(i int) ids.AssetID { return ids.AssetID{Lo: uint64(i + 1)} }
	for i := range n {
		e := asset.Entry{ID: id(i)}
		for j := range 5 {
			e.Deps = append(e.Deps, id((i+j+1)%n))
		}
		p.putEntry(e)
	}
	var v DependencyView
	start := time.Now()
	g, _, reset := p.RefreshDependencies(&v)
	cold := time.Since(start)
	if !reset || len(p.dependencies.edits) != 0 {
		t.Fatal("tracking without a reader")
	}
	var timings []time.Duration
	for i := range 201 {
		e, _ := p.index.Lookup(id(i))
		p.putEntry(*e)
		p.rev++
		start = time.Now()
		next, touched, reset := p.RefreshDependencies(&v)
		if next != g || reset || len(touched) != 1 || touched[0] != id(i) {
			t.Fatal(i, touched, reset)
		}
		for j := range 40 {
			if len(next.Users(id(i+j))) != 5 {
				t.Fatal(i, j)
			}
		}
		timings = append(timings, time.Since(start))
	}
	slices.Sort(timings)
	t.Logf("10000 assets, 50000 edges, cold %v, one leaf and 40 lookups p95 %v", cold, timings[190])
	for i := range maxDependencyEdits + 1 {
		p.putEntry(asset.Entry{ID: id(i)})
	}
	p.rev++
	if _, _, reset := p.RefreshDependencies(&v); !reset || len(v.graph.Users(id(5))) != 0 || len(p.dependencies.edits) > maxDependencyEdits {
		t.Fatal("overflow failed to resync")
	}
	p.deleteEntry(id(8))
	p.rev++
	if _, _, reset := p.RefreshDependencies(&v); reset {
		t.Fatal("unexpected rebuild")
	}
	if _, ok := v.graph.Entry(id(8)); ok {
		t.Fatal("stale deletion")
	}
}
