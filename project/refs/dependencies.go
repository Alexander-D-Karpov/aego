package refs

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
)

func Describe(src Source, id ids.AssetID) Ref {
	r := Ref{Asset: id}
	if e, ok := src.Entry(id); ok {
		r.Path = e.Source
		r.Kind = e.Kind
	}
	if r.Path == "" {
		if b, ok := asset.LookupBuiltin(id); ok {
			r.Path = b.Name
			r.Kind = b.Kind
		} else if g, ok := src.Grave(id); ok {
			r.Path = g.Path
			r.Kind = g.Kind
		} else {
			r.Path = id.String()
		}
	}
	return r
}

func Outgoing(src Source, e asset.Entry, places map[ids.AssetID][]Place) []Hit {
	var hits []Hit
	seen := map[ids.AssetID]bool{}
	for _, id := range e.Deps {
		if seen[id] || id.IsZero() {
			continue
		}
		seen[id] = true
		h := Hit{Ref: Describe(src, id), Places: places[id]}
		if !Known(src, id) {
			h.Err = fmt.Errorf("missing %s", id)
		}
		hits = append(hits, h)
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		if c := strings.Compare(a.Ref.Path, b.Ref.Path); c != 0 {
			return c
		}
		return asset.CompareID(a.Ref.Asset, b.Ref.Asset)
	})
	return hits
}

func Requires(pl *pipeline.Pipeline, id ids.AssetID) ([]Hit, error) {
	e, ok := pl.Entry(id)
	if !ok {
		return nil, fmt.Errorf("missing asset %s", id)
	}
	var places map[ids.AssetID][]Place
	if len(e.Deps) > 0 {
		data, err := pl.SourceBytes(e.Source)
		if err != nil {
			return nil, err
		}
		places, _ = Links(data, e.Source)
	}
	return Outgoing(pl, e, places), nil
}
