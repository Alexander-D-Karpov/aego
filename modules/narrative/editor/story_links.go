package editor

import (
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/ui/widgets"
)

type storyRevision struct {
	doc *document.AssetDocument
	rev uint64
}

// Track only assets actually read by the linker. Closing or reopening a tab invalidates its snapshot.
type storySources struct {
	ed        *context.Editor
	revisions map[ids.AssetID]storyRevision
	assets    uint64
}

func revision(ed *context.Editor, id ids.AssetID) storyRevision {
	if ed != nil && ed.Docs != nil {
		if d := ed.Docs.AssetDocument(id); d != nil && d.Source != nil && d.Source.Code != nil {
			return storyRevision{d, d.Source.Code.Rev()}
		}
	}
	return storyRevision{}
}
func (s *storySources) current(ed *context.Editor) bool {
	return (ed == nil || ed.AssetRev == s.assets) && s.documentsCurrent(ed)
}
func (s *storySources) documentsCurrent(ed *context.Editor) bool {
	if ed != s.ed {
		return false
	}
	for id, r := range s.revisions {
		if revision(ed, id) != r {
			return false
		}
	}
	return true
}
func (s *storySources) reset(ed *context.Editor) {
	s.ed = ed
	if ed != nil {
		s.assets = ed.AssetRev
	}
	clear(s.revisions)
}
func (s *storySources) track(id ids.AssetID) *document.AssetDocument {
	if s.revisions == nil {
		s.revisions = make(map[ids.AssetID]storyRevision)
	}
	r := revision(s.ed, id)
	s.revisions[id] = r
	return r.doc
}
func (s *storySources) Dialogue(id ids.AssetID) ([]byte, bool) {
	if d := s.track(id); d != nil {
		g, err := dialogue.Parse(d.Source.Code.Bytes(), d.Path)
		if err != nil {
			return nil, false
		}
		return g.Binary(), true
	}
	if s.ed == nil || s.ed.Loader == nil {
		return nil, false
	}
	return s.ed.Loader.Dialogue(id)
}
func (s *storySources) Sequence(id ids.AssetID) ([]byte, bool) {
	if d := s.track(id); d != nil {
		p, err := sequence.Parse(d.Source.Code.Bytes(), d.Path)
		if err != nil {
			return nil, false
		}
		return p.Binary(), true
	}
	if s.ed == nil || s.ed.Loader == nil {
		return nil, false
	}
	return s.ed.Loader.Sequence(id)
}
func (s *storySources) Anim(id ids.AssetID) ([]byte, bool) {
	if s.ed == nil || s.ed.Loader == nil {
		return nil, false
	}
	return s.ed.Loader.Anim(id)
}

func storyChoices(ed *context.Editor, kind asset.ArtifactKind, n *aetext.Node, field string) ([]string, map[string]string, int) {
	choice, _ := n.Field(field)
	none := i18n.Tr("editor.dialogue.no_wait", "No linked wait")
	paths := []string{none}
	byPath := map[string]string{none: ""}
	selected := none
	if ed != nil && ed.Pipeline != nil {
		for _, a := range ed.Pipeline.Assets() {
			if a.Kind != kind || a.Error != "" {
				continue
			}
			paths = append(paths, a.Path)
			byPath[a.Path] = a.ID.String()
			if a.ID.String() == choice.Str {
				selected = a.Path
			}
		}
	}
	if selected == none && choice.Str != "" {
		selected = choice.Str
		paths = append(paths, selected)
		byPath[selected] = choice.Str
	}
	slices.Sort(paths[1:])
	return paths, byPath, slices.Index(paths, selected)
}
func setWait(n *aetext.Node, field, id string) {
	if id == "" {
		n.RemoveField(field)
	} else {
		n.SetField(field, aetext.AssetRef(id))
	}
}
func (v *graphView) sequencePicker(c *column, n *aetext.Node) {
	drawHeading(c.ui, c.row(), "file.sequence", i18n.Tr("editor.dialogue.wait_sequence", "Wait for sequence"), c.ui.Theme.TextDim)
	names, assets, at := storyChoices(v.ed, asset.ArtSequence, n, "sequence")
	if widgets.Combo(c.ui, c.ui.ID("sequenceWait"), c.row(), &at, names, false) {
		v.editErr = v.edit(attr(n), func(b *aetext.Node) { setWait(b, "sequence", assets[names[at]]) })
	}
}
