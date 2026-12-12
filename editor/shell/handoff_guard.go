package shell

import (
	"fmt"
	"slices"
)

// checkHandoffWork requires clean structured owners; it is not a queue or shutdown barrier.
func (a *App) checkHandoffWork() error {
	if a == nil || a.ctx == nil || a.ctx.Docs == nil {
		return fmt.Errorf("document manager is unavailable")
	}
	ctx, docs, data := a.ctx, a.ctx.Docs, a.data
	if err := docs.CheckVolatileRecovery(); err != nil {
		return err
	}
	if err := data.CheckHandoffWork(ctx); err != nil {
		return err
	}
	assets := slices.Clone(docs.AssetDocuments())
	for _, d := range assets {
		if d == nil {
			return fmt.Errorf("cannot inspect an open asset document before handoff")
		}
		b := &d.Binding
		if b.Dirty != nil {
			if b.Dirty() {
				return fmt.Errorf("cannot hand off unsaved structured asset %s; save it before restarting", d.Path)
			}
			continue
		}
		// A mutable owner without a dirty predicate cannot prove it is clean.
		if b.Model != nil || len(b.Actions) != 0 || b.Save != nil || b.SaveUnchanged ||
			b.Undo != nil || b.Redo != nil || b.Discard != nil || b.Recovery != nil || b.CanUndo != nil || b.CanRedo != nil {
			return fmt.Errorf("cannot determine whether structured asset %s has unsaved work", d.Path)
		}
	}
	// Recheck registry identity and volatile journals after owner callbacks.
	if a.ctx != ctx || ctx.Docs != docs || a.data != data || !slices.Equal(assets, docs.AssetDocuments()) {
		return fmt.Errorf("asset documents changed while preparing handoff")
	}
	if err := data.CheckHandoffWork(ctx); err != nil {
		return err
	}
	return docs.CheckVolatileRecovery()
}
