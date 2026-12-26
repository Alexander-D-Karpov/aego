package editor

import (
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/ids"
)

// Loader generations cover the whole project. Only changes to the playing clip invalidate its preview.
type previewSource struct {
	loader     *loader.Loader
	generation uint32
	clip       ids.AssetID
	kind       asset.ArtifactKind
	artifacts  []asset.Artifact
}

func trackPreview(l *loader.Loader, id ids.AssetID, kind asset.ArtifactKind) previewSource {
	s := previewSource{loader: l, generation: l.Generation(), clip: id, kind: kind}
	s.artifacts = slices.Clone(s.lookup())
	return s
}

func (s *previewSource) lookup() []asset.Artifact {
	idx := s.loader.Index()
	if idx == nil {
		return nil
	}
	e, ok := idx.Lookup(s.clip)
	if !ok || e.Missing || e.Kind != s.kind {
		return nil
	}
	return e.Artifacts
}

func (s *previewSource) current(l *loader.Loader) bool {
	if l == nil || l != s.loader {
		return false
	}
	if l.Generation() == s.generation {
		return true
	}
	if !asset.IsBuiltin(s.clip) {
		if len(s.artifacts) == 0 || !slices.Equal(s.artifacts, s.lookup()) {
			return false
		}
		for _, a := range s.artifacts {
			if a.Hash == "" {
				return false
			}
		}
	}
	s.generation = l.Generation()
	return true
}
