package pipeline

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

// The leaf has no dependencies. The first 40 sources all refer to it.
func TestDependencyGraphScale(t *testing.T) {
	for _, format := range []string{"legacy", "current"} {
		for _, owner := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := format + "/" + owner + "/" + source
				t.Run(name, func(t *testing.T) {
					checkGraphScale(t, name, format == "legacy", owner == "extension", source == "live")
				})
			}
		}
	}
}

func checkGraphScale(t *testing.T, name string, legacy, extension, live bool) {
	const count = 10000
	leaf := ids.AssetID{Lo: count}
	pr := newProject(t)
	idx := asset.NewIndex()
	reg := NewImporterRegistry()
	imp := &savedDependencyImporter{calls: map[string]int{}}
	if extension {
		if err := reg.Register(imp); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i < count; i++ {
		e := asset.Entry{ID: ids.AssetID{Lo: uint64(i)}, Kind: asset.ArtScene, Source: fmt.Sprintf("assets/%d.aescene", i)}
		for j := 1; j <= 5; j++ {
			e.Deps = append(e.Deps, ids.AssetID{Lo: uint64((i+j-1)%(count-1) + 1)})
		}
		if i <= 40 {
			e.Deps[0] = leaf
		}
		if i <= 5 {
			e.Deps = append(e.Deps, ids.AssetID{Lo: uint64(count - 1)})
		}
		idx.Put(e)
	}
	path := "assets/leaf.aescene"
	if extension {
		path = "assets/leaf.txt"
	}
	makeRow := func(name string) asset.Entry {
		row := asset.Entry{ID: leaf, Kind: asset.ArtScene, Source: path, Name: name}
		if extension {
			owner, ok := reg.ForPath(path)
			if !ok {
				t.Fatal("unregistered extension")
			}
			out, err := owner.Import(&ImportContext{Path: path, Source: []byte(name)})
			if err != nil {
				t.Fatal(err)
			}
			art := out.Artifacts[0]
			row.Kind = out.Kind
			row.Artifacts = []asset.Artifact{{Kind: art.Kind, Path: "cache://leaf", Hash: fmt.Sprintf("%x", sha256.Sum256(art.Data)), Size: int64(len(art.Data))}}
		}
		return row
	}
	row := makeRow("first")
	idx.Put(row)
	data := asset.WriteIndex(idx)
	if !bytes.Contains(data, []byte("index version=1")) {
		t.Fatal("missing index version")
	}
	if legacy {
		data = bytes.Replace(data, []byte("index version=1"), []byte("index"), 1)
		if bytes.Contains(data, []byte("index version=")) {
			t.Fatal("legacy envelope not produced")
		}
	}
	cache := pr.CacheDir()
	if err := os.MkdirAll(cache, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "index.aetext"), data, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Open(pr, reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var v DependencyView
	start := time.Now()
	g, _, reset := p.RefreshDependencies(&v)
	cold := time.Since(start)
	if !reset || p.index.Len() != count {
		t.Fatal(reset, p.index.Len())
	}
	edges := 0
	for _, e := range p.index.Entries() {
		got, ok := g.Entry(e.ID)
		want := slices.Clone(e.Deps)
		slices.SortFunc(want, asset.CompareID)
		if !ok || !slices.Equal(got.Deps, want) {
			t.Fatal("lost edges", e.ID)
		}
		edges += len(got.Deps)
	}
	if edges != 50000 {
		t.Fatal(edges)
	}
	page := func() {
		got, ok := g.Entry(leaf)
		if !ok || got.Name != row.Name || !slices.Equal(got.Artifacts, row.Artifacts) {
			t.Fatal("stale target", got)
		}
		users := g.Users(leaf)
		if len(users) != 40 {
			t.Fatal(len(users))
		}
		for i, id := range users {
			e, ok := g.Entry(id)
			if id.Lo != uint64(i+1) || !ok || !slices.Contains(e.Deps, leaf) {
				t.Fatal("bad first page", i, id)
			}
		}
	}
	page()
	t.Logf("graph %s/full-10000-50000 checked", name)
	var updates, pages []time.Duration
	for i := range 101 {
		row = makeRow(fmt.Sprintf("leaf-%d", i))
		rev := g.Revision()
		start = time.Now()
		if live {
			if err := g.Update(rev, []asset.Entry{row}, nil); err != nil {
				t.Fatal(err)
			}
			saved, _ := p.Entry(leaf)
			if saved.Name != "first" {
				t.Fatal("draft overwrote pipeline entry")
			}
		} else {
			p.putEntry(row)
			p.rev++
			next, touched, rebuilt := p.RefreshDependencies(&v)
			if next != g || rebuilt || !slices.Equal(touched, []ids.AssetID{leaf}) {
				t.Fatal("unexpected rebuild", touched)
			}
		}
		updates = append(updates, time.Since(start))
		if g.Revision() != rev+1 || g.Update(rev, []asset.Entry{row}, nil) == nil {
			t.Fatal("invalid revision")
		}
		start = time.Now()
		page()
		pages = append(pages, time.Since(start))
	}
	if extension && imp.calls[path] != 102 {
		t.Fatal("import calls", imp.calls)
	}
	if live {
		idx.Put(row)
	} else {
		if err := p.saveIndex(); err != nil {
			t.Fatal(err)
		}
		onDisk, err := os.ReadFile(p.indexPath())
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := asset.ReadIndex(onDisk, p.indexPath())
		if err != nil {
			t.Fatal(err)
		}
		if reopened.Len() != count {
			t.Fatal("wrong count", reopened.Len())
		}
		idx = reopened
	}
	full := asset.NewDependencies(idx)
	for _, e := range idx.Entries() {
		a, ok := g.Entry(e.ID)
		b, _ := full.Entry(e.ID)
		if !ok || a.Name != b.Name || a.Source != b.Source || a.Kind != b.Kind || !slices.Equal(a.Artifacts, b.Artifacts) || !slices.Equal(a.Deps, b.Deps) || !slices.Equal(g.Users(e.ID), full.Users(e.ID)) {
			t.Fatal("incremental differs from full", e.ID)
		}
	}
	slices.Sort(updates)
	slices.Sort(pages)
	t.Logf("10000 assets 50000 edges cold=%v update-p95=%v first-40-p95=%v", cold, updates[95], pages[95])
	if pages[95] > 100*time.Millisecond {
		t.Fatal("first page exceeded 100ms")
	}
	t.Logf("graph %s/leaf checked", name)
}
