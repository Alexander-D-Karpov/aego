package code

import (
	"bytes"
	"errors"
)

// Volatile limits are independent of text history and conservatively count shared snapshots, not total process memory.
const (
	maxVolatileBytes        = 4 << 20
	maxVolatileHistoryBytes = 64 << 20
)

type volatileState struct {
	current []byte
	budget  int64
}

// AttachVolatile adds owner-thread state to the existing journal; Bytes and MarkSaved omit it, so owners must guard save, reload, close and recovery.
func (d *Doc) AttachVolatile() error {
	if d == nil || d.volatile != nil {
		return errors.New("volatile document state is already attached or unavailable")
	}
	d.volatile = &volatileState{budget: maxVolatileHistoryBytes}
	return nil
}

// Volatile returns a private copy; attached nil is the clean initial state, equivalent to empty.
func (d *Doc) Volatile() (value []byte, attached bool) {
	if d == nil || d.volatile == nil {
		return nil, false
	}
	return bytes.Clone(d.volatile.current), true
}

// VolatileDirty clears only when the state is empty; MarkSaved and SetSaved acknowledge text only.
func (d *Doc) VolatileDirty() bool {
	return d != nil && d.volatile != nil && len(d.volatile.current) != 0
}

// HasVolatileHistory inspects current and Undo/Redo state on the owner thread; text-only recovery cannot preserve it.
func (d *Doc) HasVolatileHistory() bool {
	if d == nil || d.volatile == nil {
		return false
	}
	if d.VolatileDirty() {
		return true
	}
	for _, groups := range [][]group{d.undo, d.redo} {
		for _, g := range groups {
			if g.volatile {
				return true
			}
		}
	}
	return false
}

// ReplaceVolatile adds one Undo step guarded by expectedRev, not external files or save permission; oversized state/history leaves both logs unchanged.
func (d *Doc) ReplaceVolatile(expectedRev uint64, value []byte) (bool, error) {
	if d == nil || d.volatile == nil {
		return false, errors.New("volatile document state is not attached")
	}
	if d.rev != expectedRev {
		return false, errors.New("document changed before volatile edit")
	}
	if len(value) > maxVolatileBytes {
		return false, errors.New("volatile document state exceeds its size budget")
	}
	if bytes.Equal(d.volatile.current, value) {
		return false, nil
	}
	if d.rev == ^uint64(0) {
		return false, errors.New("document revision exhausted")
	}
	// Count retained references without deduplication for a conservative bound.
	used := int64(len(d.volatile.current))
	for _, g := range d.undo {
		if g.volatile {
			used += int64(len(g.volatileBefore)) + int64(len(g.volatileAfter))
			if used > d.volatile.budget {
				return false, errors.New("volatile document history exceeds its memory budget")
			}
		}
	}
	needed := int64(len(d.volatile.current)) + 2*int64(len(value))
	if used > d.volatile.budget-needed {
		return false, errors.New("volatile document history exceeds its memory budget")
	}
	next := bytes.Clone(value)
	d.clearRedo()
	d.seal()
	d.undo = append(d.undo, group{kind: KindOther, before: d.Sel, after: d.Sel,
		sealed: true, volatile: true, volatileBefore: d.volatile.current, volatileAfter: next})
	d.trimUndo()
	d.volatile.current = next
	d.advanceVolatile()
	return true, nil
}

func (d *Doc) advanceVolatile() {
	d.rev++
	// MapSpan needs a journal entry for every revision, even without text movement.
	d.journal(0, 0, 0)
}
