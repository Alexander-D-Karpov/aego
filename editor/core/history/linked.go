package history

import (
	"errors"
	"fmt"
)

type linkedEntry struct {
	owners  []*History
	publish func(undo bool) error
}

func (h *History) CanStartLinked() bool {
	return h != nil && h.tx == nil && !h.transitioning && h.locked == "" && h.filter == nil && h.mode == ModeDocument
}

// CommitLinked publishes one action in all participating documents, keeping each document's own mutation records.
func CommitLinked(tx []*Transaction, publish func(undo bool) error) error {
	if len(tx) == 0 || publish == nil {
		return errors.New("a linked edit requires documents and a publisher")
	}
	group := &linkedEntry{publish: publish}
	seen := map[*History]bool{}
	for _, t := range tx {
		if t == nil || t.done || t.depth != 1 || t.h.tx != t || t.h.filter != nil || t.h.transitioning || t.h.locked != "" || t.h.mode != ModeDocument || seen[t.h] || len(t.cmds) == 0 {
			return errors.New("cannot commit a linked edit in the current document state")
		}
		seen[t.h] = true
		group.owners = append(group.owners, t.h)
	}
	for _, h := range group.owners {
		h.transitioning = true
	}
	defer group.unlock()
	if err := publish(false); err != nil {
		return err
	}
	for _, t := range tx {
		t.done = true
		t.h.tx = nil
		t.h.appendEntry(entry{label: t.label, cmds: t.cmds, group: group})
	}
	for _, t := range tx {
		t.h.notify()
		t.h.publish(t.cmds, false)
	}
	return nil
}

func (g *linkedEntry) unlock() {
	for _, h := range g.owners {
		h.transitioning = false
	}
}

func (g *linkedEntry) move(undo bool) error {
	entries := make([]entry, len(g.owners))
	for i, h := range g.owners {
		stack := h.undo
		if !undo {
			stack = h.redo
		}
		if h.tx != nil || h.transitioning || h.locked != "" || h.mode != ModeDocument || h.filter != nil || len(stack) == 0 || stack[len(stack)-1].group != g {
			return errors.New("another document has newer changes or is unavailable")
		}
		entries[i] = stack[len(stack)-1]
	}
	for _, h := range g.owners {
		h.transitioning = true
	}
	defer g.unlock()
	type action struct {
		owner *History
		cmd   Command
	}
	var done []action
	apply := func(a action, back bool) error {
		a.owner.before()
		defer a.owner.after()
		if back {
			return a.cmd.Undo(a.owner.target)
		}
		return a.cmd.Do(a.owner.target)
	}
	rollback := func(err error) error {
		for i := len(done) - 1; i >= 0; i-- {
			if e := apply(done[i], !undo); e != nil {
				err = errors.Join(err, fmt.Errorf("restore linked edit: %w", e))
			}
		}
		return err
	}
	for i, e := range entries {
		for j := range e.cmds {
			k := j
			if undo {
				k = len(e.cmds) - 1 - j
			}
			a := action{g.owners[i], e.cmds[k]}
			if err := apply(a, undo); err != nil {
				return rollback(err)
			}
			done = append(done, a)
		}
	}
	if err := g.publish(undo); err != nil {
		return rollback(err)
	}
	for i, h := range g.owners {
		src, dst := &h.undo, &h.redo
		if !undo {
			src, dst = dst, src
		}
		n := len(*src) - 1
		(*src)[n] = entry{}
		*src = (*src)[:n]
		*dst = append(*dst, entries[i])
	}
	for i, h := range g.owners {
		h.publish(entries[i].cmds, undo)
		h.notify()
	}
	return nil
}
