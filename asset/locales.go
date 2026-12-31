package asset

import (
	"fmt"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/locales"
)

// LocaleSource is optional so an empty project needs no translation provider.
type LocaleSource interface {
	Index() *Index
	LocaleData(ids.AssetID) ([]byte, bool)
}

func ProjectCatalog(src LocaleSource) (*locales.Prepared, error) {
	if src == nil || src.Index() == nil {
		return nil, nil
	}
	var entry *Entry
	var err error
	src.Index().Each(func(e *Entry) {
		if e.Kind != ArtLocales || e.Missing {
			return
		}
		if entry != nil {
			err = fmt.Errorf("project has multiple catalogs: %s and %s", entry.Source, e.Source)
		}
		entry = e
	})
	if err != nil || entry == nil {
		return nil, err
	}
	raw, ok := src.LocaleData(entry.ID)
	if !ok {
		return nil, fmt.Errorf("cannot read %s", entry.Source)
	}
	p, err := locales.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", entry.Source, err)
	}
	for _, r := range p.Resources {
		dep, ok := src.Index().Lookup(r.ID)
		if !ok || dep.Missing || dep.Error != "" {
			if r.Optional {
				continue
			}
			return nil, fmt.Errorf("%s: missing %s %s", entry.Source, r.Kind, r.ID)
		}
		if !LocaleResourceKind(r.Kind, dep.Kind) {
			return nil, fmt.Errorf("%s: %s requires %s, found %s", entry.Source, r.ID, r.Kind, dep.Kind)
		}
	}
	return p, nil
}

func LocaleResourceKind(kind string, art ArtifactKind) bool {
	switch kind {
	case "font":
		return art == ArtFont
	case "texture":
		return art == ArtTexture || art == ArtSpriteRegion
	case "voice":
		return art == ArtAudio
	case "video":
		return art == ArtVideo
	}
	return false
}
