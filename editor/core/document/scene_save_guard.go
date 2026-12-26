package document

import (
	"bytes"
	"fmt"
	"os"

	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

// sceneSaveGuard checks canonical owner-thread snapshots, not preview values or filesystem CAS; completed writes remain.
type sceneSaveGuard struct {
	manager       *Manager
	doc           *SceneDocument
	id            ID
	path          string
	scene         *scene.Scene
	history       *history.History
	version       uint64
	mode          history.Mode
	forced        bool
	dirtyRevision uint64
	sceneRevision uint64
	image         []byte
	encode        func(*SceneDocument) []byte
}

func (m *Manager) guardSceneSave(d *SceneDocument) *sceneSaveGuard {
	return m.guardSceneSaveWith(d, encode)
}

func (m *Manager) guardSceneSaveWith(d *SceneDocument, enc func(*SceneDocument) []byte) *sceneSaveGuard {
	if m == nil || d == nil || d.Scene() == nil || d.History == nil || d.History.InTransaction() {
		return nil
	}
	g := &sceneSaveGuard{manager: m, doc: d, id: d.ID, path: d.Path, scene: d.Scene(), history: d.History,
		version: d.History.Version(), mode: d.History.Mode(), forced: d.forced, dirtyRevision: d.dirtyRevision,
		sceneRevision: d.Scene().Revision(), encode: enc}
	if !g.same() {
		return nil
	}
	g.image = m.guarded(d, enc)
	if !g.identity() {
		g.markChanged()
		return nil
	}
	// Guarded serialization can change preview revisions without changing the saved image.
	g.sceneRevision = g.scene.Revision()
	return g
}

func (g *sceneSaveGuard) identity() bool {
	d := g.doc
	return g.manager.Get(g.id) == d && d.ID == g.id && d.Path == g.path && d.Scene() == g.scene &&
		d.History == g.history && g.history.Version() == g.version && g.history.Mode() == g.mode &&
		!g.history.InTransaction() && d.forced == g.forced && d.dirtyRevision == g.dirtyRevision
}

// same can run under SourceWrite without entering the animation guard or pipeline.
func (g *sceneSaveGuard) same() bool {
	return g.identity() && g.scene.Revision() == g.sceneRevision
}

// Mark still-owned untracked edits dirty, including hidden Redo, without touching replacements.
func (g *sceneSaveGuard) markChanged() {
	d := g.doc
	if g.manager.Get(g.id) == d && d.ID == g.id && d.Path == g.path && d.Scene() == g.scene &&
		d.History == g.history && !d.Dirty() {
		d.MarkDirty()
	}
}

func (g *sceneSaveGuard) current() bool {
	if !g.same() {
		g.markChanged()
		return false
	}
	image := g.manager.guarded(g.doc, g.encode)
	if !g.identity() {
		g.markChanged()
		return false
	}
	if !bytes.Equal(image, g.image) {
		g.markChanged()
		return false
	}
	g.sceneRevision = g.scene.Revision()
	return true
}

// SceneSaveSnapshot is an owner-thread snapshot of a scene and its history.
type SceneSaveSnapshot struct{ guard *sceneSaveGuard }

// GuardSceneSnapshot pins state and prefab baseline; only its fast check is safe under SourceWrite, nil refuses capture, and neither is CAS.
func (m *Manager) GuardSceneSnapshot(d *SceneDocument, lib *sceneio.Library) *SceneSaveSnapshot {
	enc := encode
	if lib != nil {
		enc = func(d *SceneDocument) []byte {
			if d.IsPrefab() {
				return sceneio.SavePrefabWith(d.Scene(), lib)
			}
			return sceneio.SaveWith(d.Scene(), lib)
		}
	}
	g := m.guardSceneSaveWith(d, enc)
	if g == nil || !g.canMarkSaved() || !g.current() {
		return nil
	}
	return &SceneSaveSnapshot{guard: g}
}

func (s *SceneSaveSnapshot) Bytes() []byte { return bytes.Clone(s.guard.image) }

func (s *SceneSaveSnapshot) Current() bool { return s != nil && s.guard.current() }

// Same is the callback-free, fast identity/revision check.
func (s *SceneSaveSnapshot) Same() bool { return s != nil && s.guard.same() }

// AcceptSceneSnapshot acknowledges a published snapshot only if disk bytes and owner/history still match; this is not CAS.
func (m *Manager) AcceptSceneSnapshot(s *SceneSaveSnapshot) error {
	if s == nil || s.guard == nil || s.guard.manager != m {
		return fmt.Errorf("invalid scene save snapshot")
	}
	g, d := s.guard, s.guard.doc
	changed := func() error {
		return fmt.Errorf("scene changed while saving; completed writes were not rolled back: %s", g.path)
	}
	if !g.current() {
		return changed()
	}
	if err := m.writeSource(func() error {
		if !g.same() {
			return changed()
		}
		data, err := os.ReadFile(m.Abs(g.path))
		if err != nil {
			return err
		}
		if !bytes.Equal(data, g.image) {
			return changed()
		}
		return nil
	}); err != nil {
		if !g.same() {
			g.markChanged()
		}
		return err
	}
	if !g.current() {
		return changed()
	}
	m.stat(d)
	d.forced = false
	d.removedAck = false
	g.markedSaved()
	d.History.MarkSaved()
	if !g.current() {
		return changed()
	}
	m.ClearRecovery(g.path)
	m.emit(Event{Kind: EvSaved, Doc: g.id})
	if !g.current() {
		return changed()
	}
	return nil
}

func (g *sceneSaveGuard) canMarkSaved() bool {
	return g.mode == history.ModePlay || g.version != ^uint64(0)
}

// Save may advance the preview revision while marking the same history checkpoint.
func (g *sceneSaveGuard) markedSaved() {
	if g.mode != history.ModePlay {
		g.version++
	}
	g.forced = false
	g.sceneRevision = g.scene.Revision()
}
