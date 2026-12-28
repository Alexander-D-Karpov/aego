package refs

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	prefs "go.akarpov.ru/aego/project/refs"
)

func (s *Service) scriptUses(target ids.AssetID) map[string][]ScriptLink {
	e, ok := s.view.graph.Entry(target)
	if !ok || e.Kind != asset.ArtPrefab {
		return nil
	}
	return s.view.scripts.Uses(e.Source)
}

func (s *Service) scriptHit(h prefs.Hit, links []ScriptLink) Hit {
	hit := Hit{Hit: h, Scripts: links}
	for _, a := range links {
		hit.Places = append(hit.Places, a.Place())
	}
	if s.ctx.Docs != nil {
		doc := s.ctx.Docs.Script(links[0].File)
		hit.Open, hit.Dirty = doc != nil, doc != nil && doc.Dirty()
	}
	return hit
}
