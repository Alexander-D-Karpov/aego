package refs

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
	prefs "go.akarpov.ru/aego/project/refs"
)

type overlay struct {
	prefs.Source
	*asset.Dependencies
}

func (o overlay) Entry(id ids.AssetID) (asset.Entry, bool) { return o.Dependencies.Entry(id) }

type stamp struct {
	document       document.ID
	revision, edit uint64
}
type draft struct {
	stamp
	places map[ids.AssetID][]Place
	err    error
}
type graphView struct {
	imports      pipeline.DependencyView
	graph        *asset.Dependencies
	version      uint64
	assetVersion uint64
	main         ids.AssetID
	builds       []project.BuildPreset
	drafts       map[ids.AssetID]draft
	scriptGen    uint64
	scriptReady  bool
	scripts      prefs.ScriptLinks
}

type graphStamp struct {
	version uint64
	scripts bool
}

func (s *Service) usesScriptLinks(id ids.AssetID) bool {
	e, ok := s.ctx.Pipeline.Entry(id)
	return ok && (e.Kind == asset.ArtPrefab || e.Kind == asset.ArtScript)
}

func (s *Service) CheckAnalysis(id ids.AssetID) error {
	if s.Scripts != nil && !s.view.scriptReady && s.usesScriptLinks(id) {
		return errors.New(i18n.Tr("editor.references.analyzing", "Wait for Code to finish analyzing scripts."))
	}
	return nil
}

// Only the endpoints of a scripted prefab lookup depend on the language service.
func (s *Service) stamp(targets ...ids.AssetID) graphStamp {
	for _, id := range targets {
		if s.usesScriptLinks(id) {
			return graphStamp{version: s.view.version, scripts: true}
		}
	}
	return graphStamp{version: s.view.assetVersion}
}

func (s *Service) current(st graphStamp) bool {
	s.Refresh()
	if st.scripts {
		return st.version == s.view.version
	}
	return st.version == s.view.assetVersion
}

func (s *Service) Refresh() uint64 {
	v, pl := &s.view, s.ctx.Pipeline
	if pl == nil {
		return 0
	}
	if !v.imports.Current(pl) {
		graph, changed, reset := pl.RefreshDependencies(&v.imports)
		v.graph = graph
		v.scripts.InvalidatePaths()
		if reset {
			v.drafts = map[ids.AssetID]draft{}
		} else {
			for _, id := range changed {
				delete(v.drafts, id)
			}
		}
		v.version++
		v.assetVersion++
	}
	if p := s.ctx.Project; p != nil && (p.MainScene != v.main || !slices.Equal(v.builds, p.Builds)) {
		v.builds = slices.Clone(p.Builds)
		v.main = p.MainScene
		v.version++
		v.assetVersion++
	}
	var gen uint64
	var ready bool
	if s.Scripts != nil {
		gen, ready = s.Scripts.ScriptRevision()
	}
	if gen != v.scriptGen || ready != v.scriptReady {
		v.scriptGen, v.scriptReady = gen, ready
		var links []ScriptLink
		if ready {
			links = s.Scripts.PrefabLinks()
		}
		v.scripts.Reset(links)
		v.version++
	}
	docs := s.ctx.Docs
	if docs == nil {
		return v.version
	}
	active := map[ids.AssetID]bool{}
	var changed []asset.Entry
	load := func(path string, st stamp, read func() []byte) {
		id, ok := pl.Lookup(path)
		if !ok {
			return
		}
		if active[id] {
			d := v.drafts[id]
			if d.err == nil {
				d.err = errors.New("conflicting open documents")
				v.drafts[id] = d
				v.version++
				v.assetVersion++
			}
			return
		}
		active[id] = true
		if prev, ok := v.drafts[id]; ok && prev.stamp == st {
			return
		}
		e, ok := pl.Entry(id)
		if !ok {
			return
		}
		places, err := prefs.Links(read(), path)
		v.drafts[id] = draft{st, places, err}
		if err == nil {
			// Preserve implicit importer edges while replacing the saved explicit links.
			saved, readErr := pl.SourceBytes(path)
			old, parseErr := prefs.Links(saved, path)
			if readErr == nil && parseErr == nil {
				e.Deps = slices.DeleteFunc(slices.Clone(e.Deps), func(target ids.AssetID) bool { return len(old[target]) != 0 })
			} else {
				e.Deps = slices.Clone(e.Deps)
			}
			for target := range places {
				e.Deps = append(e.Deps, target)
			}
		}
		changed = append(changed, e)
	}
	for _, d := range docs.Docs() {
		if d.IsPlay() || !d.Dirty() {
			continue
		}
		load(d.Path, stamp{d.ID, d.History.Version(), d.EditRevision()}, func() []byte { return docs.Snapshot(d) })
	}
	for _, d := range docs.Scripts() {
		if !d.Dirty() || strings.HasSuffix(d.Path, document.ScriptExt) || strings.HasSuffix(d.Path, ".meta") || docs.Find(d.Path) != nil {
			continue
		}
		load(d.Path, stamp{document: d.ID, revision: d.Code.Rev()}, d.Code.Bytes)
	}
	for id := range v.drafts {
		if !active[id] {
			if e, ok := pl.Entry(id); ok {
				changed = append(changed, e)
			}
			delete(v.drafts, id)
		}
	}
	if len(changed) > 0 {
		if err := v.graph.Update(v.graph.Revision(), changed, nil); err != nil {
			v.imports = pipeline.DependencyView{}
		}
		v.version++
		v.assetVersion++
	}
	return v.version
}

func (s *Service) Referrers(target ids.AssetID) []Ref {
	return s.referrers(target, nil)
}

func (s *Service) referrers(target ids.AssetID, links *map[string][]ScriptLink) []Ref {
	if s.Refresh() == 0 {
		return prefs.Referrers(s.ctx.Project, nil, target)
	}
	out := prefs.Referrers(s.ctx.Project, nil, target)
	scripts := s.scriptUses(target)
	if links != nil {
		*links = scripts
	}
	for _, id := range s.view.graph.Users(target) {
		ref := prefs.Describe(s.source(), id)
		if _, exists := scripts[ref.Path]; !exists {
			out = append(out, ref)
		}
	}
	for file := range scripts {
		id, _ := s.ctx.Pipeline.Lookup(file)
		out = append(out, Ref{Path: file, Asset: id, Kind: asset.ArtScript})
	}
	if s.ctx.Docs == nil {
		prefs.Sort(out)
		return out
	}
	for _, d := range s.ctx.Docs.Docs() {
		if !d.IsPlay() && d.Dirty() {
			if _, ok := s.ctx.Pipeline.Lookup(d.Path); !ok && len(s.livePlaces(d, isAsset(target))) != 0 {
				kind := asset.ArtScene
				if d.IsPrefab() {
					kind = asset.ArtPrefab
				}
				out = append(out, Ref{Path: d.Path, Kind: kind})
			}
		}
	}
	prefs.Sort(out)
	return out
}

func (s *Service) Find(target ids.AssetID) []Hit {
	hits := s.Incoming(target)
	for i := range hits {
		hits[i] = Resolve(s.ctx.Pipeline, target, hits[i])
	}
	return hits
}

// Resolve fills a copy on a worker without reading the live documents.
func Resolve(pl *pipeline.Pipeline, target ids.AssetID, h Hit) Hit {
	if h.Pending {
		h.Hit = prefs.FileHit(pl, h.Ref, target)
		h.Pending = false
	}
	return h
}

// Incoming gives the editor immediate access to all paths and unsaved locations.
func (s *Service) Incoming(target ids.AssetID) []Hit {
	var out []Hit
	var links map[string][]ScriptLink
	for _, r := range s.referrers(target, &links) {
		if list := links[r.Path]; len(list) > 0 {
			out = append(out, s.scriptHit(prefs.Hit{Ref: r}, list))
			continue
		}
		if d, ok := s.view.drafts[r.Asset]; ok {
			out = append(out, Hit{Hit: prefs.Hit{Ref: r, Places: d.places[target], Err: d.err}, Open: true, Dirty: true})
			continue
		}
		if r.Project {
			out = append(out, Hit{Hit: prefs.ProjectHit(s.ctx.Project, r, target)})
			continue
		}
		hit := Hit{Hit: prefs.Hit{Ref: r}, Pending: true}
		if docs := s.ctx.Docs; docs != nil {
			d := docs.Find(r.Path)
			hit.Open = d != nil
			if d != nil && d.Dirty() {
				out = append(out, Hit{Hit: prefs.Hit{Ref: r, Places: s.livePlaces(d, isAsset(target))}, Open: true, Dirty: true})
				continue
			}
		}
		out = append(out, hit)
	}
	return out
}

// Requires returns one row per dependency. Places belong to the source, not to the destination.
func (s *Service) Requires(source ids.AssetID) ([]Hit, error) {
	if s.Refresh() == 0 {
		return nil, errors.New("asset pipeline is unavailable")
	}
	e, ok := s.view.graph.Entry(source)
	if !ok {
		return nil, fmt.Errorf("missing asset %s", source)
	}
	d, dirty := s.view.drafts[source]
	targets := s.view.scripts.Targets(s.view.graph, e.Source)
	for id := range targets {
		e.Deps = append(e.Deps, id)
	}
	if !dirty && len(e.Deps) > 0 && e.Kind != asset.ArtScript {
		if data, err := s.ctx.Pipeline.SourceBytes(e.Source); err == nil {
			d.places, _ = prefs.Links(data, e.Source)
		} else {
			d.err = err
		}
	}
	var hits []Hit
	for _, h := range prefs.Outgoing(overlay{s.source(), s.view.graph}, e, d.places) {
		if list := targets[h.Ref.Asset]; len(list) > 0 {
			hits = append(hits, s.scriptHit(h, list))
		} else {
			hits = append(hits, Hit{Hit: h, Dirty: dirty})
		}
	}
	return hits, d.err
}

func (s *Service) Source(id ids.AssetID) Ref { s.Refresh(); return prefs.Describe(s.source(), id) }
