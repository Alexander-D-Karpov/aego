package editor

import (
	"bytes"

	"aego/asset"
	"aego/editor/core/context"
	"aego/format/aetext"
	"aego/modules/audio"
	"aego/scene"
)

func sourceUsesOutput(raw []byte, path string, kind asset.ArtifactKind, id string) bool {
	if kind == asset.ArtData {
		name, err := audio.EventOutput(raw, path)
		return err != nil || name == id
	}
	if !bytes.Contains(raw, []byte(audio.NameSource)) && !bytes.Contains(raw, []byte(audio.NameZone)) {
		return false
	}
	root, err := aetext.ParseLimited(raw, path, aetext.Limits{MaxDepth: 256, MaxItems: 1 << 22})
	if err != nil {
		return true
	}
	return blockUsesOutput(root, id)
}

func blockUsesOutput(b *aetext.Node, id string) bool {
	switch b.Head {
	case "component":
		if b.Label == audio.NameSource {
			v, _ := b.Field("output")
			if v.Str == id {
				return true
			}
		}
		if b.Label == audio.NameZone {
			v, _ := b.Field("room")
			if v.Str == id {
				return true
			}
		}
	case "override":
		prop, _ := b.Attr("prop")
		value, _ := b.Attr("value")
		if (prop.Str == audio.NameSource+".output" || prop.Str == audio.NameZone+".room") && value.Str == id {
			return true
		}
	}
	for _, child := range b.Blocks {
		if blockUsesOutput(child, id) {
			return true
		}
	}
	return false
}

// Protect both saved sources and unsaved references until the reassignment is saved.
func editingOutputs(ed *context.Editor, id string) []string {
	if ed.Docs == nil {
		return nil
	}
	var paths []string
	for _, doc := range ed.Docs.Docs() {
		if doc.IsPlay() || doc.Scene() == nil {
			continue
		}
		audio.SceneOutputs(doc.Scene(), func(h scene.NodeHandle, name string, _ *audio.AudioZone2D) {
			if name == id {
				paths = append(paths, doc.Path+" · "+doc.Scene().Name(h))
			}
		})
	}
	for _, doc := range ed.Docs.AssetDocuments() {
		if doc.Kind != asset.ArtData && doc.Kind != asset.ArtScene && doc.Kind != asset.ArtPrefab {
			continue
		}
		if !doc.Dirty() {
			continue
		}
		if source := doc.Binding.PreviewSource; source != nil && sourceUsesOutput(source(), doc.Path, doc.Kind, id) {
			paths = append(paths, doc.Path)
			continue
		}
		if doc.Source != nil && sourceUsesOutput(doc.Source.Code.Bytes(), doc.Path, doc.Kind, id) {
			paths = append(paths, doc.Path)
		}
	}
	return paths
}
