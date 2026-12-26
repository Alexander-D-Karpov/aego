package gameui

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render/text/shaped"
)

type loadedProfile struct {
	profile  fontpack.Profile
	faces    shaped.Family
	revision uint32
	hash     [32]byte
}

func (f *fontStore) family(src fontSource, id ids.AssetID, rev uint32) (shaped.Family, error) {
	if old, ok := f.profiles[id]; ok && old.revision == rev {
		return old.faces, nil
	}
	if face, ok := f.faces[id]; ok && face.revision == rev {
		return shaped.Family{face.face}, nil
	}
	if src == nil {
		return nil, fmt.Errorf("no prepared fonts")
	}
	blob, ok := src.FontData(id)
	if !ok {
		return nil, fmt.Errorf("missing face or family %s", id)
	}
	if !fontpack.IsProfile(blob) {
		face, err := f.load(src, id, rev)
		if err == nil {
			delete(f.profiles, id)
		}
		return shaped.Family{face}, err
	}
	if _, exists := f.profiles[id]; !exists && len(f.profiles) >= 32 {
		return nil, fmt.Errorf("too many font profiles")
	}
	p, err := fontpack.DecodeProfile(blob)
	if err != nil {
		return nil, err
	}
	var faces shaped.Family
	for _, entry := range p.Ordered() {
		faceID, _ := ids.ParseAssetID(entry.Asset)
		if faceID == id {
			return nil, fmt.Errorf("profile %s recursively includes itself", id)
		}
		face, err := f.load(src, faceID, rev)
		if err != nil {
			return nil, fmt.Errorf("font %s in profile %s: %w", faceID, id, err)
		}
		faces = append(faces, face.Limit(entry.Ranges))
	}
	if f.profiles == nil {
		f.profiles = make(map[ids.AssetID]loadedProfile)
	}
	f.profiles[id] = loadedProfile{p, faces, rev, sha256.Sum256(blob)}
	return faces, nil
}

func (f *fontStore) resolve(src fontSource, primary ids.AssetID, extra []ids.AssetID, rev uint32) (shaped.Family, error) {
	var result shaped.Family
	if !primary.IsZero() {
		faces, err := f.family(src, primary, rev)
		if err != nil {
			return nil, err
		}
		result = append(result, faces...)
	}
	for _, id := range extra {
		if id == primary {
			continue
		}
		faces, err := f.family(src, id, rev)
		if err != nil {
			return nil, err
		}
		for _, face := range faces {
			if !slices.Contains(result, face) {
				result = append(result, face)
			}
		}
	}
	if len(result) > 16 {
		return nil, fmt.Errorf("combined font family exceeds 16 faces")
	}
	return result, nil
}

func (f *fontStore) defaults(p *uidoc.Placement, st *uidoc.Style) {
	data, ok := f.profiles[st.Font]
	if !ok {
		return
	}
	var set uidoc.Property
	p.Style(0, func(layer string, fields uidoc.Property) {
		if layer != "base" {
			set |= fields
		}
	})
	if set&uidoc.FontSize == 0 {
		st.FontSize = data.profile.Size
	}
	if set&uidoc.Leading == 0 {
		st.Leading = data.profile.Leading
	}
}

func (f *fontStore) checkString(family shaped.Family, lang, where, str string) error {
	if len(family) == 0 {
		font := f.metrics()
		for _, r := range str {
			if r != '\n' && r != '\t' && (font == nil || !font.Has(r)) {
				return fmt.Errorf("%s: bitmap font lacks %U, select a font family", where, r)
			}
		}
		return nil
	}
	l, err := f.shaper.Layout(family, shaped.Request{Text: str, Language: lang, Size: 24, RTL: locales.RTL(lang)})
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if l.Missing > 0 {
		return fmt.Errorf("%s: %d missing glyphs after shaping", where, l.Missing)
	}
	return nil
}

func (f *fontStore) checkCatalog(src fontSource, p *locales.Prepared) error {
	c := i18n.NewGameCatalog(p)
	for _, language := range p.Languages {
		sel, err := c.Select(language.Tag, nil, locales.Pseudo{}, nil)
		if err != nil {
			return err
		}
		family, err := f.resolve(src, ids.AssetID{}, sel.Fonts(), 0)
		if err != nil {
			return err
		}
		if err = f.checkString(family, language.Tag, language.Tag, "0123456789.,+-"); err != nil {
			return err
		}
		chain, _ := p.Graph.Chain(language.Tag, nil)
		for i := range p.Entries {
			e := &p.Entries[i]
			for _, tag := range chain {
				tr, ok := e.Translations[tag]
				if !ok || tr.State != locales.Ready {
					continue
				}
				for category, form := range tr.Forms {
					if err := f.checkString(family, tag, strings.Join([]string{language.Tag, e.Key(), tag, category}, " / "), form); err != nil {
						return err
					}
				}
				break
			}
		}
	}
	return nil
}

func checkProjectFonts(src fontSource) error {
	a, ok := src.(asset.LocaleSource)
	if !ok {
		return nil
	}
	catalog, err := asset.ProjectCatalog(a)
	if err != nil || catalog == nil {
		return err
	}
	var fonts fontStore
	return fonts.checkCatalog(src, catalog)
}
