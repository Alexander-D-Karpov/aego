package pipeline

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

const maxDependencyEdits = 4096

type dependencyEdit struct {
	revision uint64
	id       ids.AssetID
}

type dependencyJournal struct {
	active bool
	floor  uint64
	edits  []dependencyEdit
}

// Writes occur under the pipeline lock, before publishing the batch revision.
func (p *Pipeline) dependencyChanged(id ids.AssetID) {
	j := &p.dependencies
	if !j.active {
		return
	}
	if len(j.edits) == maxDependencyEdits {
		n := len(j.edits) / 2
		j.floor = j.edits[n-1].revision + 1
		j.edits = j.edits[:copy(j.edits, j.edits[n:])]
	}
	j.edits = append(j.edits, dependencyEdit{p.rev, id})
}

func (p *Pipeline) putEntry(e asset.Entry) {
	p.index.Put(e)
	p.dependencyChanged(e.ID)
}

func (p *Pipeline) deleteEntry(id ids.AssetID) {
	p.index.Delete(id)
	p.dependencyChanged(id)
}

// DependencyView owns a private graph, including the editor's unsaved overlays.
type DependencyView struct {
	source   *Pipeline
	revision uint64
	graph    *asset.Dependencies
}

// RefreshDependencies reports invalidated overlays. A slow reader falls back to a new private graph.
func (p *Pipeline) RefreshDependencies(v *DependencyView) (graph *asset.Dependencies, touched []ids.AssetID, reset bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v.source == p && v.revision == p.rev {
		return v.graph, nil, false
	}
	j := &p.dependencies
	if v.source == p && v.revision >= j.floor {
		var changed []asset.Entry
		var removed []ids.AssetID
		seen := make(map[ids.AssetID]bool)
		for i := len(j.edits) - 1; i >= 0; i-- {
			edit := j.edits[i]
			if edit.revision < v.revision {
				break
			}
			if seen[edit.id] {
				continue
			}
			seen[edit.id] = true
			touched = append(touched, edit.id)
			if e, ok := p.index.Lookup(edit.id); ok {
				changed = append(changed, *e)
			} else {
				removed = append(removed, edit.id)
			}
		}
		if v.graph.Update(v.graph.Revision(), changed, removed) == nil {
			v.revision = p.rev
			return v.graph, touched, false
		}
	}
	j.active = true
	*v = DependencyView{source: p, revision: p.rev, graph: asset.NewDependencies(p.index)}
	return v.graph, nil, true
}

func (v *DependencyView) Current(p *Pipeline) bool {
	return p == v.source && p != nil && p.Revision() == v.revision
}
