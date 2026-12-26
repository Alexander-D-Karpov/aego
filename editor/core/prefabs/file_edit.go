package prefabs

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene/sceneio"
)

type fileSceneEdit struct {
	current func() bool
	publish func() func()
}

func (s *Service) prepareFileEdit(target history.Target, d *document.SceneDocument, f fileChange, forward bool, saving *document.SceneDocument, stage func(*sceneio.Library, *sceneio.Library) (*fileSceneEdit, error)) (func() (bool, error), error) {
	ctx := s.ctx
	if err := s.editable(); err != nil {
		return nil, err
	}
	if s.fixed != nil || ctx.Loader == nil || ctx.Docs.Get(d.ID) != d || target.Scene() != d.Scene() {
		return nil, fmt.Errorf("prefab document changed")
	}
	before, after := f.before, f.after
	if !forward {
		before, after = after, before
	}
	lib := s.lib()
	loader := ctx.Loader
	raw, ok := loader.Prefab(f.id)
	parsed, err := aetext.Parse(before, f.rel)
	if err != nil || !ok || !prefabArtifactMatchesSource(raw, aetext.Write(parsed), f.rel) {
		return nil, fmt.Errorf("import the current prefab before applying changes: %s", f.rel)
	}
	pl := ctx.Pipeline
	if id, ok := pl.Lookup(f.rel); !ok || id != f.id {
		return nil, fmt.Errorf("prefab identity changed")
	}
	docs := slices.Clone(ctx.Docs.Docs())
	guards := make([]*document.SceneSaveSnapshot, 0, len(docs))
	var saved *document.SceneSaveSnapshot
	for _, open := range docs {
		if open.Path == f.rel && open != saving {
			return nil, fmt.Errorf("the prefab source is open for editing")
		}
		g := ctx.Docs.GuardSceneSnapshot(open, lib)
		if g == nil {
			return nil, fmt.Errorf("cannot capture the open scene before applying the prefab")
		}
		if open == saving {
			if !bytes.Equal(g.Bytes(), f.after) {
				return nil, fmt.Errorf("open prefab has changed since the save")
			}
			saved = g
		}
		guards = append(guards, g)
	}
	model, err := sceneio.ParsePrefab(after, f.rel, d.Scene().Registry())
	if err != nil {
		return nil, err
	}
	dest := s.lib()
	dest.Set(f.id, model)
	edit, err := stage(lib, dest)
	if err != nil {
		return nil, err
	}
	for _, g := range guards {
		if !g.Current() {
			return nil, fmt.Errorf("open scene changed while preparing Apply")
		}
	}
	return func() (bool, error) {
		batch, err := pl.ApplyAssetSource(f.id, pipeline.SourceEdit{Path: f.rel, Before: before, After: after}, func() bool {
			if !slices.Equal(docs, ctx.Docs.Docs()) || ctx.Docs.InPlay() || ctx.Pipeline != pl || ctx.Loader != loader || s.fixed != nil {
				return false
			}
			for _, g := range guards {
				if !g.Same() {
					return false
				}
			}
			return edit.current == nil || edit.current()
		})
		if batch == nil {
			return false, err
		}
		// A non-nil batch also identifies a durable write with a recovery error.
		notify := edit.publish()
		clear(s.infos)
		done := beginPrefabImport(ctx)
		defer done()
		ctx.ApplyBatch(batch)
		notify()
		if saved != nil {
			if forward {
				err = errors.Join(err, ctx.Docs.AcceptSceneSnapshot(saved))
			} else {
				saving.MarkDirty()
			}
		}
		published, ok := loader.Prefab(f.id)
		doc, parseErr := aetext.Parse(after, f.rel)
		if !ok || parseErr != nil || !prefabArtifactMatchesSource(published, aetext.Write(doc), f.rel) {
			err = errors.Join(err, fmt.Errorf("could not activate prepared prefab: %s", f.rel))
		}
		return true, err
	}, nil
}

// Install all staged scenes before notifying observers of the first change.
func publishDocumentEdits(edits []func() func()) func() {
	notify := make([]func(), 0, len(edits))
	for _, apply := range edits {
		notify = append(notify, apply())
	}
	return func() {
		for _, fire := range notify {
			fire()
		}
	}
}
