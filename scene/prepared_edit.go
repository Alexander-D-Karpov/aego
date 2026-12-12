package scene

import "fmt"

// PreparedEdit holds an isolated editor scene until a source transaction commits.
// Prepare, Current and Publish all run on the scene owner thread.
type PreparedEdit struct {
	scene, draft *Scene
	revision     uint64
}

func (s *Scene) PrepareEdit(edit func(*Scene) error) (*PreparedEdit, error) {
	if s.Pending() != 0 {
		return nil, fmt.Errorf("cannot stage an edit while scene operations are pending")
	}
	revision := s.Revision()
	draft := New(s.types, s.resolver, Options{})
	draft.interner = s.interner.Clone()
	draft.root = s.root
	for _, st := range s.storeList {
		if _, err := draft.storeFor(st.typeID()); err != nil {
			return nil, err
		}
	}
	draft.Restore(s.Capture(nil))
	draft.revision, draft.structureRev = s.revision, s.structureRev
	if err := edit(draft); err != nil {
		return nil, err
	}
	draft.Flush()
	return &PreparedEdit{scene: s, draft: draft, revision: revision}, nil
}

func (e *PreparedEdit) Current() bool {
	return e.draft != nil && e.scene.Revision() == e.revision && e.scene.Pending() == 0
}

// Publish transfers the prepared scene. The caller checks Current immediately
// before committing and delivers the hierarchy notification after releasing locks.
func (e *PreparedEdit) Publish() func() {
	s, d := e.scene, e.draft
	e.draft = nil
	for _, st := range d.storeList {
		st.installIn(s)
	}
	d.storesByID, d.storesByGo, d.storeList = s.storesByID, s.storesByGo, s.storeList
	d.events, d.savedRev = s.events, s.savedRev
	d.tags, d.tagsChecked = nil, false
	d.revision, d.structureRev = s.revision+1, s.structureRev+1
	*s = *d
	return func() { s.emit(Event{Kind: EvHierarchyChanged}) }
}
