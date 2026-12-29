package agent

import (
	"errors"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/project/refs"
	"go.akarpov.ru/aego/project/refs/scriptlinks"
)

func (s *Session) diskScriptLinks() (*refs.ScriptLinks, error) {
	var index refs.ScriptLinks
	if s.Modules == nil {
		return &index, nil
	}
	for _, v := range s.Modules.Provided(pipeline.PrefabCallKind) {
		call, ok := v.Value.(pipeline.PrefabCall)
		if !ok {
			continue
		}
		ws := s.checker()
		if ws == nil {
			return nil, errors.New("script workspace unavailable")
		}
		if err := ws.Rescan(); err != nil {
			return nil, err
		}
		index.Reset(scriptlinks.Collect(ws.Snapshot(), call))
		break
	}
	return &index, nil
}

func (s *Session) diskReferences(id ids.AssetID, outgoing bool) ([]refs.Hit, error) {
	pl := s.Pipeline
	entry, ok := pl.Entry(id)
	if outgoing {
		if !ok || entry.Kind != asset.ArtScript {
			return refs.Requires(pl, id)
		}
		index, err := s.diskScriptLinks()
		if err != nil {
			return nil, err
		}
		g, _, _ := pl.RefreshDependencies(&pipeline.DependencyView{})
		e, _ := g.Entry(id)
		places := map[ids.AssetID][]refs.Place{}
		for target, links := range index.Targets(g, e.Source) {
			e.Deps = append(e.Deps, target)
			for _, l := range links {
				places[target] = append(places[target], l.Place())
			}
		}
		return refs.Outgoing(pl, e, places), nil
	}
	if !ok || entry.Kind != asset.ArtPrefab {
		return refs.Find(s.Project, pl, id), nil
	}
	index, err := s.diskScriptLinks()
	if err != nil {
		return nil, err
	}
	uses := index.Uses(entry.Source)
	var files []refs.Ref
	for _, file := range refs.Referrers(s.Project, pl, id) {
		if _, exists := uses[file.Path]; !exists {
			files = append(files, file)
		}
	}
	for file := range uses {
		source, _ := pl.Lookup(file)
		files = append(files, refs.Ref{Path: file, Asset: source, Kind: asset.ArtScript})
	}
	refs.Sort(files)
	var hits []refs.Hit
	for _, file := range files {
		if file.Project {
			hits = append(hits, refs.ProjectHit(s.Project, file, id))
			continue
		}
		links := uses[file.Path]
		if len(links) == 0 {
			hits = append(hits, refs.FileHit(pl, file, id))
			continue
		}
		h := refs.Hit{Ref: file}
		for _, link := range links {
			h.Places = append(h.Places, link.Place())
		}
		hits = append(hits, h)
	}
	return hits, nil
}
