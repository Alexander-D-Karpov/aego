package dataedit

import (
	"fmt"

	"go.akarpov.ru/aego/editor/core/context"
)

// CheckHandoffWork refuses retained work and history on the owner thread; it is not a queue barrier.
func (s *Service) CheckHandoffWork(ctx *context.Editor) error {
	if s == nil || ctx == nil || s.ctx != ctx || ctx.Docs == nil {
		return fmt.Errorf("data asset service is unavailable")
	}
	for id, d := range s.docs {
		if d == nil || d.ID != id || d.dd == nil || d.Path == "" {
			return fmt.Errorf("cannot inspect retained data asset %s", id.Short())
		}
		if d.Dirty() {
			return fmt.Errorf("cannot hand off unsaved structured asset %s; save it before restarting", d.Path)
		}
		if d.CanUndo() || d.CanRedo() {
			return fmt.Errorf("cannot hand off structured edit history for %s; discard the history before restarting", d.Path)
		}
	}
	for id, t := range s.tables {
		if t == nil || t.ID != id || t.dd == nil || t.Path == "" {
			return fmt.Errorf("cannot inspect retained table asset %s", id.Short())
		}
		if t.Dirty() {
			return fmt.Errorf("cannot hand off unsaved structured asset %s; save it before restarting", t.Path)
		}
		if t.CanUndo() || t.CanRedo() {
			return fmt.Errorf("cannot hand off structured edit history for %s; discard the history before restarting", t.Path)
		}
	}
	return nil
}
