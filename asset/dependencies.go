package asset

import (
	"cmp"
	"errors"
	"slices"

	"go.akarpov.ru/aego/core/ids"
)

// Dependencies is a single-owner view of the imported index. Reads never expose its mutable slices.
type Dependencies struct {
	revision uint64
	entries  map[ids.AssetID]Entry
	incoming map[ids.AssetID]map[ids.AssetID]struct{}
}

func NewDependencies(idx *Index) *Dependencies {
	g := &Dependencies{revision: 1, entries: make(map[ids.AssetID]Entry), incoming: make(map[ids.AssetID]map[ids.AssetID]struct{})}
	if idx != nil {
		idx.Each(func(e *Entry) { g.put(*e) })
	}
	return g
}

func CompareID(a, b ids.AssetID) int {
	if n := cmp.Compare(a.Hi, b.Hi); n != 0 {
		return n
	}
	return cmp.Compare(a.Lo, b.Lo)
}

func (g *Dependencies) put(e Entry) {
	e.Deps = slices.Clone(e.Deps)
	e.Artifacts = slices.Clone(e.Artifacts)
	slices.SortFunc(e.Deps, CompareID)
	e.Deps = slices.Compact(e.Deps)
	if len(e.Deps) > 0 && e.Deps[0].IsZero() {
		e.Deps = e.Deps[1:]
	}
	g.entries[e.ID] = e
	for _, id := range e.Deps {
		if g.incoming[id] == nil {
			g.incoming[id] = map[ids.AssetID]struct{}{}
		}
		g.incoming[id][e.ID] = struct{}{}
	}
}

func (g *Dependencies) Revision() uint64 { return g.revision }

func (g *Dependencies) Entry(id ids.AssetID) (Entry, bool) {
	e, ok := g.entries[id]
	e.Deps = slices.Clone(e.Deps)
	e.Artifacts = slices.Clone(e.Artifacts)
	return e, ok
}

// EachSource visits the paths from the same revision as the graph, in unspecified order.
func (g *Dependencies) EachSource(kind ArtifactKind, visit func(ids.AssetID, string)) {
	for id, e := range g.entries {
		if e.Kind == kind && e.Source != "" {
			visit(id, e.Source)
		}
	}
}

func (g *Dependencies) Users(id ids.AssetID) []ids.AssetID {
	out := make([]ids.AssetID, 0, len(g.incoming[id]))
	for src := range g.incoming[id] {
		out = append(out, src)
	}
	slices.SortFunc(out, CompareID)
	return out
}

// Update rejects late or conflicting batches before removing any reverse edges.
func (g *Dependencies) Update(expected uint64, changed []Entry, removed []ids.AssetID) error {
	if expected != g.revision {
		return errors.New("stale dependency revision")
	}
	seen := make(map[ids.AssetID]bool, len(changed)+len(removed))
	for i := 0; i < len(changed)+len(removed); i++ {
		var id ids.AssetID
		if i < len(changed) {
			id = changed[i].ID
		} else {
			id = removed[i-len(changed)]
		}
		if id.IsZero() || seen[id] {
			return errors.New("invalid or conflicting dependency source: " + id.String())
		}
		seen[id] = true
	}
	if len(seen) == 0 {
		return nil
	}
	for id := range seen {
		for _, d := range g.entries[id].Deps {
			delete(g.incoming[d], id)
			if len(g.incoming[d]) == 0 {
				delete(g.incoming, d)
			}
		}
		delete(g.entries, id)
	}
	for _, e := range changed {
		g.put(e)
	}
	g.revision++
	return nil
}

// Shortest returns a stable root-to-asset path, including a missing destination. A cycle visits each ID at most once.
func (g *Dependencies) Shortest(roots []ids.AssetID, target ids.AssetID) []ids.AssetID {
	sorted := slices.Clone(roots)
	slices.SortFunc(sorted, CompareID)
	prev := map[ids.AssetID]ids.AssetID{}
	var q []ids.AssetID
	add := func(id, parent ids.AssetID) {
		if _, seen := prev[id]; !seen && !id.IsZero() {
			prev[id] = parent
			q = append(q, id)
		}
	}
	for _, root := range sorted {
		add(root, ids.AssetID{})
	}
	for i := 0; i < len(q); i++ {
		id := q[i]
		if id == target {
			var path []ids.AssetID
			for !id.IsZero() {
				path = append(path, id)
				id = prev[id]
			}
			slices.Reverse(path)
			return path
		}
		if e, ok := g.entries[id]; ok && !e.Missing && e.Error == "" {
			for _, d := range e.Deps {
				add(d, id)
			}
		}
	}
	return nil
}
