package prefabs

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"sync"

	"aego/asset"
	"aego/asset/pipeline"
	"aego/core/errs"
	"aego/core/ids"
	"aego/editor/core/context"
	"aego/editor/core/document"
	"aego/editor/core/history"
	"aego/editor/core/history/commands"
	"aego/engine/i18n"
	"aego/format/aetext"
	"aego/project/refactor"
	"aego/scene"
	"aego/scene/sceneio"
)

var importingPrefabs = struct {
	sync.Mutex
	owners map[*context.Editor]int
}{owners: make(map[*context.Editor]int)}

func beginPrefabImport(ctx *context.Editor) func() {
	importingPrefabs.Lock()
	importingPrefabs.owners[ctx]++
	importingPrefabs.Unlock()
	return func() {
		importingPrefabs.Lock()
		importingPrefabs.owners[ctx]--
		if importingPrefabs.owners[ctx] == 0 {
			delete(importingPrefabs.owners, ctx)
		}
		importingPrefabs.Unlock()
	}
}

func prefabImporting(ctx *context.Editor) bool {
	importingPrefabs.Lock()
	defer importingPrefabs.Unlock()
	return importingPrefabs.owners[ctx] != 0
}

type fileChange struct {
	id     ids.AssetID
	rel    string
	before []byte
	after  []byte
}

type source struct {
	selected ids.NodeID
	doc      document.ID
	node     ids.NodeID
	before   []byte
	after    []byte
}

type target struct {
	doc    *document.SceneDocument
	node   ids.NodeID
	parent ids.NodeID
	index  int
	block  []byte
}

type group struct {
	svc     *Service
	label   string
	files   []fileChange
	src     *source
	applied bool
}

type groupCmd struct {
	g *group
}

func (c *groupCmd) Label() string {
	return c.g.label
}

func (c *groupCmd) Do(history.Target) error {
	if c.g.applied {
		return nil
	}
	return c.g.run(true)
}

func (c *groupCmd) Undo(history.Target) error {
	if !c.g.applied {
		return nil
	}
	return c.g.run(false)
}

func (c *groupCmd) Merge(history.Command) bool {
	return false
}

// Refuse legacy group transitions until instance replacement has a callback-safe commit boundary.
func (c *groupCmd) PrepareUndo(history.Target) (func() (bool, error), error) {
	return nil, errs.New(errs.EditorHistory, "prefab Undo is temporarily unavailable while instance updates are guarded")
}

func (c *groupCmd) PrepareRedo(history.Target) (func() (bool, error), error) {
	return nil, errs.New(errs.EditorHistory, "prefab Redo is temporarily unavailable while instance updates are guarded")
}

func readFile(abs string) ([]byte, error) {
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, errs.Wrap(err, errs.EditorDocument, "cannot read the prefab")
	}
	return data, nil
}

func (s *Service) files(plan *refactor.ApplyPlan) ([]fileChange, error) {
	if s.ctx.Pipeline == nil {
		return nil, errs.New(errs.EditorCommand, "the asset pipeline is not available")
	}
	edits, err := plan.Edits(s.ctx.Types.Schema(), s.ctx.Pipeline)
	if err != nil {
		return nil, err
	}
	out := make([]fileChange, len(edits))
	for i, e := range edits {
		out[i] = fileChange{id: e.ID, rel: e.Path, before: e.Before, after: e.After}
	}
	return out, nil
}

func prefabArtifactMatchesSource(got, expected []byte, name string) bool {
	if aetext.IsAESC(got) {
		doc, err := aetext.DecodeAESC(got, name)
		if err != nil {
			return false
		}
		got = aetext.Write(doc)
	}
	return bytes.Equal(got, expected)
}

func (s *Service) reimport(id ids.AssetID, rel string, source []byte) error {
	doc, err := aetext.Parse(source, rel)
	if err != nil {
		return err
	}
	expected := aetext.Write(doc)
	done := beginPrefabImport(s.ctx)
	defer done()
	batch, err := s.ctx.Pipeline.Reimport(id)
	if err != nil {
		return err
	}
	if batch == nil {
		return fmt.Errorf("prefab import returned no result: %s", rel)
	}
	for _, ferr := range batch.Failed {
		if ferr != nil {
			return ferr
		}
		return fmt.Errorf("prefab import failed: %s", rel)
	}
	if len(batch.Retry) != 0 || len(batch.Removed) != 0 {
		return fmt.Errorf("prefab import requires retry: %s", rel)
	}
	for _, e := range batch.Imported {
		if e.ID != id || e.Kind != asset.ArtPrefab {
			return fmt.Errorf("prefab import changed additional assets: %s", rel)
		}
	}
	s.ctx.ApplyBatch(batch)
	if s.ctx.Loader == nil {
		return fmt.Errorf("prefab loader is unavailable: %s", rel)
	}
	got, ok := s.ctx.Loader.Prefab(id)
	if !ok || !prefabArtifactMatchesSource(got, expected, rel) {
		return fmt.Errorf("prefab import was not published: %s", rel)
	}
	if current, ok := s.ctx.Pipeline.Lookup(rel); !ok || current != id {
		return fmt.Errorf("prefab identity changed during import: %s", rel)
	}
	return nil
}

func covered(sc *scene.Scene, h scene.NodeHandle, taken []scene.NodeHandle) bool {
	for p := sc.Parent(h); !p.IsZero(); p = sc.Parent(p) {
		if slices.Contains(taken, p) {
			return true
		}
	}
	return false
}

func (s *Service) affected(lib *sceneio.Library, changed map[ids.AssetID]bool, blocks bool) []target {
	var out []target
	for _, d := range s.ctx.Docs.Docs() {
		sc := d.Scene()
		var taken []scene.NodeHandle
		for _, h := range sc.PreOrder() {
			pi, ok := sceneio.InstanceOf(sc, h)
			if !ok || !pi.Owner || !sc.IsAlive(h) || covered(sc, h, taken) || !lib.DependsOn(pi.Prefab, changed) {
				continue
			}
			taken = append(taken, h)
			t := target{doc: d, node: sc.ID(h), parent: sc.ID(sc.Parent(h)), index: commands.ChildIndex(sc, h)}
			if blocks {
				t.block = sceneio.SaveSubtreeWith(sc, h, lib)
			}
			out = append(out, t)
		}
	}
	return out
}

func (g *group) changed() map[ids.AssetID]bool {
	out := make(map[ids.AssetID]bool, len(g.files))
	for _, f := range g.files {
		out[f.id] = true
	}
	return out
}

func (g *group) ids() []ids.AssetID {
	out := make([]ids.AssetID, len(g.files))
	for i, f := range g.files {
		out[i] = f.id
	}
	return out
}

func (g *group) write(forward bool) error {
	pl := g.svc.ctx.Pipeline
	if pl == nil || len(g.files) != 1 {
		return errs.New(errs.EditorDocument, "multi-file prefab changes are temporarily unavailable")
	}
	f := g.files[0]
	if id, ok := pl.Lookup(f.rel); !ok || id != f.id {
		return fmt.Errorf("prefab identity changed: %s", f.rel)
	}
	before, data := f.before, f.after
	if !forward {
		before, data = f.after, f.before
	}
	if err := pl.GuardAssetSourceWrite(f.rel, f.id, func() error {
		current, err := os.ReadFile(pl.Abs(f.rel))
		if err != nil {
			return err
		}
		if !bytes.Equal(current, before) {
			return fmt.Errorf("prefab source changed: %s", f.rel)
		}
		return document.WriteAtomic(pl.Abs(f.rel), data)
	}); err != nil {
		return err
	}
	// Do not overwrite newer external work when a post-publication import or callback fails.
	g.applied = forward
	return g.svc.reimport(f.id, f.rel, data)
}

func (g *group) run(forward bool) error {
	svc := g.svc
	if svc == nil || svc.ctx == nil || svc.ctx.Docs == nil || svc.ctx.Pipeline == nil || svc.ctx.Loader == nil || svc.fixed != nil {
		return errs.New(errs.EditorDocument, "prefab publication is unavailable")
	}
	from := svc.lib()
	docs := append([]*document.SceneDocument(nil), svc.ctx.Docs.Docs()...)
	guards := make([]*document.SceneSaveSnapshot, 0, len(docs))
	for _, d := range docs {
		guard := svc.ctx.Docs.GuardSceneSnapshot(d, from)
		if guard == nil {
			return errs.New(errs.EditorDocument, "documents changed while preparing the prefab")
		}
		guards = append(guards, guard)
	}
	current := func() bool {
		open := svc.ctx.Docs.Docs()
		if len(open) != len(docs) || svc.fixed != nil {
			return false
		}
		for i, d := range docs {
			if open[i] != d || !guards[i].Current() {
				return false
			}
		}
		open = svc.ctx.Docs.Docs()
		if len(open) != len(docs) {
			return false
		}
		for i, d := range docs {
			if open[i] != d || !guards[i].Same() {
				return false
			}
		}
		return true
	}
	if !current() {
		return errs.New(errs.EditorDocument, "documents changed while preparing the prefab")
	}
	if len(svc.affected(from, g.changed(), false)) != 0 {
		return errs.New(errs.EditorDocument, "prefab save or apply is temporarily unavailable while affected instances are open")
	}
	if !current() {
		return errs.New(errs.EditorDocument, "documents changed while preparing the prefab")
	}
	if err := g.write(forward); err != nil {
		return err
	}
	if !current() {
		return errs.New(errs.EditorDocument, "documents changed while saving the prefab; the completed source write was not rolled back")
	}
	return nil
}

func (s *Service) commit(label string, files []fileChange, src *source) error {
	if len(files) == 0 {
		s.ctx.Notify(context.LevelInfo, i18n.Note("editor.prefabs.the_prefab_already_matches", "The prefab already matches"))
		return nil
	}
	if src != nil {
		if len(files) == 1 {
			if cmd, ok := s.renameCommand(label, files[0], src); ok {
				return cmd.doc.History.ExecTransition(cmd)
			}
			if d := s.ctx.Docs.Get(src.doc); d != nil {
				return d.History.ExecTransition(&instanceApply{svc: s, doc: d, file: files[0], src: src, label: label})
			}
		}
		return errs.New(errs.EditorDocument, "prefab apply is temporarily unavailable while instance updates are guarded")
	}
	return (&group{svc: s, label: label, files: files}).run(true)
}

func (s *Service) External(b *pipeline.Batch) func() {
	if prefabImporting(s.ctx) || s.ctx.Docs.InPlay() {
		return nil
	}
	changed := map[ids.AssetID]bool{}
	for _, e := range b.Imported {
		if e.Kind == asset.ArtPrefab {
			changed[e.ID] = true
		}
	}
	if len(changed) == 0 {
		return nil
	}
	plan := s.affected(s.lib(), changed, true)
	if len(plan) == 0 {
		return nil
	}
	return func() {
		lib := s.lib()
		for _, t := range plan {
			if _, err := commands.ReplaceNode(t.doc.Scene(), t.node, t.parent, t.index, t.block, lib); err != nil {
				s.ctx.Notify(context.LevelError, i18n.Note("editor.prefabs.cannot_refresh_the_prefab_instances", "cannot refresh the prefab instances in {path}: {error}", i18n.Str("path", t.doc.Path), i18n.Str("error", err.Error())))
			}
		}
		clear(s.infos)
	}
}
