package pipeline

import (
	"slices"
	"sync/atomic"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

// WatchOnMain delivers imports through the frame queue. A timer may finish after a newer edit or project close.
func (p *Pipeline) WatchOnMain(quiet time.Duration, enqueue func(func()), apply func(*Batch)) (func(), error) {
	var closed atomic.Bool
	stop, err := p.Watch(quiet, func(b *Batch) {
		var deliver func()
		deliver = func() {
			if closed.Load() {
				return
			}
			if !p.mu.TryRLock() {
				// An importer owns the index. The next frame will retry without blocking the input thread.
				enqueue(deliver)
				return
			}
			p.filterWatchResult(b)
			p.mu.RUnlock()
			if !closed.Load() && !b.Empty() {
				apply(b)
			}
		}
		if !closed.Load() {
			enqueue(deliver)
		}
	})
	if err != nil {
		return nil, err
	}
	return func() {
		if !closed.Swap(true) {
			stop()
		}
	}, nil
}

// Each index Put installs a new entry. Retain other assets from a partly superseded batch.
func (p *Pipeline) filterWatchResult(b *Batch) {
	b.Imported = slices.DeleteFunc(b.Imported, func(e asset.Entry) bool {
		current, ok := p.index.Lookup(e.ID)
		return !ok || current.Missing || current != b.published[e.ID] || current.Source != e.Source
	})
	b.Removed = slices.DeleteFunc(b.Removed, func(id ids.AssetID) bool {
		current, ok := p.index.Lookup(id)
		return ok && !current.Missing
	})
	for id, err := range b.Failed {
		if r := p.byID[id]; r != nil {
			if r.err == "" || r.err != err.Error() {
				delete(b.Failed, id)
			}
		} else if current, _ := p.index.Lookup(id); current != b.published[id] || current != nil && current.Missing {
			delete(b.Failed, id)
		}
	}
	b.published = nil
}
