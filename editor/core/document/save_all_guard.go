package document

import "slices"

// saveAllGuard watches owner-thread scenes, journals and guarded owners; unguarded state needs protection and writes remain.
type saveAllGuard struct {
	manager       *Manager
	docs          []*SceneDocument
	scripts       []*ScriptDocument
	assets        []*AssetDocument
	scenes        []*sceneSaveGuard
	texts         []func() bool
	textStates    []func() bool
	owners        []func() bool
	assetsCurrent []func() bool
}

func (m *Manager) guardSaveAll() *saveAllGuard {
	g := &saveAllGuard{manager: m, docs: append([]*SceneDocument(nil), m.docs...),
		scripts: append([]*ScriptDocument(nil), m.scripts...), assets: append([]*AssetDocument(nil), m.assets...)}
	for _, d := range g.docs {
		scene := m.guardSceneSave(d)
		if scene == nil || !scene.canMarkSaved() {
			return nil
		}
		g.scenes = append(g.scenes, scene)
	}
	for _, d := range g.scripts {
		if d == nil || d.Code == nil {
			return nil
		}
		id, path, journal, rev := d.ID, d.Path, d.Code, d.Code.Rev()
		g.texts = append(g.texts, func() bool {
			return d.ID == id && d.Path == path && d.Code == journal && journal.Rev() == rev
		})
		state := m.GuardScriptCloseDecision(d)
		if state == nil {
			return nil
		}
		g.textStates = append(g.textStates, state)
	}
	for _, d := range g.assets {
		if d == nil {
			return nil
		}
		id, docID, path, handler, kind, transient := d.Asset, d.ID, d.Path, d.Handler, d.Kind, d.Transient
		source, metadata, scene := d.Source, d.Metadata, d.Scene
		hasSaveGuard, hasCloseGuard := d.Binding.SaveGuard != nil, d.Binding.CloseGuard != nil
		g.assetsCurrent = append(g.assetsCurrent, func() bool {
			return d.Asset == id && d.ID == docID && d.Path == path && d.Handler == handler && d.Kind == kind &&
				d.Transient == transient && d.Source == source && d.Metadata == metadata && d.Scene == scene &&
				(d.Binding.SaveGuard != nil) == hasSaveGuard && (d.Binding.CloseGuard != nil) == hasCloseGuard
		})
		var owner func() bool
		if guard := d.Binding.saveGuard(); guard != nil {
			owner = guard()
			if owner == nil {
				return nil
			}
		}
		g.owners = append(g.owners, owner)
	}
	if !g.currentScenes() {
		return nil
	}
	return g
}

func (g *saveAllGuard) identities() bool {
	m := g.manager
	if len(m.docs) != len(g.docs) || len(m.scripts) != len(g.scripts) || len(m.assets) != len(g.assets) {
		return false
	}
	for i, d := range g.docs {
		if m.docs[i] != d {
			return false
		}
		if !g.scenes[i].same() {
			g.scenes[i].markChanged()
			return false
		}
	}
	for i, d := range g.scripts {
		if m.scripts[i] != d || !g.texts[i]() {
			return false
		}
	}
	for i, d := range g.assets {
		if m.assets[i] != d || !g.assetsCurrent[i]() {
			return false
		}
	}
	return true
}

func (g *saveAllGuard) current(exceptOwner int) bool {
	return g.currentExcept(exceptOwner, -1)
}

// Recapture only the saved checkpoint after checking other states across callbacks.
func (g *saveAllGuard) currentExcept(exceptOwner, exceptText int) bool {
	texts := func() bool {
		for i, state := range g.textStates {
			if i != exceptText && (state == nil || !state()) {
				return false
			}
		}
		return true
	}
	if !g.identities() {
		return false
	}
	if !texts() {
		return false
	}
	for i, owner := range g.owners {
		if i != exceptOwner && owner != nil && !owner() {
			return false
		}
	}
	return g.identities() && texts()
}

// Check serialized scenes at each save boundary; earlier writes are not rolled back.
func (g *saveAllGuard) currentScenes() bool {
	if !g.current(-1) {
		return false
	}
	for _, scene := range g.scenes {
		if !scene.current() {
			return false
		}
	}
	return g.current(-1)
}

// Permit Save's own checked checkpoint transition, then recheck other owners.
func (g *saveAllGuard) savedScene(i int) bool {
	g.scenes[i].markedSaved()
	return g.current(-1)
}

// Recapture SaveScript's checkpoint only while other documents and owners match.
func (g *saveAllGuard) savedText(i int) bool {
	after := g.manager.GuardScriptCloseDecision(g.scripts[i])
	if after == nil || !g.currentExcept(-1, i) || !after() {
		return false
	}
	g.textStates[i] = after
	return g.current(-1)
}

// The saved owner must reject newer work before accepting its checkpoint.
func (g *saveAllGuard) savedOwner(i int) bool {
	if !g.current(i) {
		return false
	}
	if g.owners[i] != nil {
		guard := g.assets[i].Binding.saveGuard()
		if guard == nil {
			return false
		}
		g.owners[i] = guard()
		if g.owners[i] == nil {
			return false
		}
	}
	return g.current(-1)
}

// GuardSaveAll binds a pending review to the open documents and their current revisions.
func (m *Manager) GuardSaveAll() func() bool {
	g := m.guardSaveAll()
	return func() bool { return g != nil && g.currentScenes() }
}

// DirtyPaths enumerates the authoring inputs absent from the saved project.
func (m *Manager) DirtyPaths() []string {
	var paths []string
	for _, d := range m.Docs() {
		if !d.IsPlay() && d.Dirty() {
			paths = append(paths, d.Path)
		}
	}
	for _, d := range m.Scripts() {
		if d.Dirty() {
			paths = append(paths, d.Path)
		}
	}
	for _, d := range m.AssetDocuments() {
		if d.Binding.Dirty != nil && d.Binding.Dirty() {
			paths = append(paths, d.Path)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}
