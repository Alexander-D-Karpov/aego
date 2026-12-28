package history

import (
	"errors"
	"fmt"
	"testing"
)

type counter struct {
	value int
}

type add struct {
	c     *counter
	delta int
	fail  bool
}

func (a *add) Label() string { return "add" }

func (a *add) Do(Target) error {
	if a.fail {
		return errors.New("boom")
	}
	a.c.value += a.delta
	return nil
}

func (a *add) Undo(Target) error {
	a.c.value -= a.delta
	return nil
}

func (a *add) Merge(next Command) bool {
	n, ok := next.(*add)
	if !ok || n.c != a.c {
		return false
	}
	a.delta += n.delta
	return true
}

func TestExecUndoRedo(t *testing.T) {
	c := &counter{}
	h := New(nil)
	h.Exec(&add{c: c, delta: 2})
	h.Exec(&add{c: c, delta: 3})
	if c.value != 5 || h.Cursor() != 2 {
		t.Fatalf("value=%d cursor=%d", c.value, h.Cursor())
	}
	h.Undo()
	if c.value != 2 {
		t.Fatalf("after undo %d", c.value)
	}
	h.Redo()
	if c.value != 5 {
		t.Fatalf("after redo %d", c.value)
	}
}

func TestTransactionIsOneStepAndMerges(t *testing.T) {
	c := &counter{}
	h := New(nil)
	tx := h.Begin("drag")
	for i := 0; i < 10; i++ {
		tx.Exec(&add{c: c, delta: 1})
	}
	if tx.Len() != 1 {
		t.Fatalf("merge failed: %d commands", tx.Len())
	}
	tx.Commit()
	if h.Cursor() != 1 || c.value != 10 {
		t.Fatalf("cursor=%d value=%d", h.Cursor(), c.value)
	}
	h.Undo()
	if c.value != 0 {
		t.Fatal("one undo must revert the whole drag")
	}
}

func TestNestedBeginCommitsOnce(t *testing.T) {
	c := &counter{}
	h := New(nil)
	outer := h.Begin("outer")
	inner := h.Begin("inner")
	inner.Exec(&add{c: c, delta: 1})
	inner.Commit()
	if !h.InTransaction() {
		t.Fatal("inner commit closed the outer transaction")
	}
	outer.Commit()
	if h.Cursor() != 1 {
		t.Fatalf("cursor = %d", h.Cursor())
	}
}

func TestAbortRollsBack(t *testing.T) {
	c := &counter{}
	h := New(nil)
	tx := h.Begin("x")
	tx.Exec(&add{c: c, delta: 4})
	tx.Abort()
	if c.value != 0 || h.Cursor() != 0 || h.InTransaction() {
		t.Fatalf("abort left state: value=%d cursor=%d", c.value, h.Cursor())
	}
	if err := h.Exec(&add{c: c, delta: 1, fail: true}); err == nil {
		t.Fatal("failed command must return its error")
	}
	if h.Cursor() != 0 {
		t.Fatal("failed command must not enter history")
	}
}

func TestDirtyTracksSavedState(t *testing.T) {
	c := &counter{}
	h := New(nil)
	if h.Dirty() {
		t.Fatal("fresh history is dirty")
	}
	h.Exec(&add{c: c, delta: 1})
	if !h.Dirty() {
		t.Fatal("exec must dirty")
	}
	h.MarkSaved()
	h.Exec(&add{c: c, delta: 1})
	h.Undo()
	if h.Dirty() {
		t.Fatal("undo back to the saved state must be clean")
	}
	h.Undo()
	if !h.Dirty() {
		t.Fatal("undo past the saved state must be dirty")
	}
	h.Redo()
	if h.Dirty() {
		t.Fatal("redo to the saved state must be clean")
	}
	h.Undo()
	h.Exec(&add{c: c, delta: 7})
	if !h.Dirty() {
		t.Fatal("a branch that drops the saved state must stay dirty")
	}
}

func TestLimitKeepsSavedStateReachable(t *testing.T) {
	c := &counter{}
	h := New(nil)
	h.SetLimit(2)
	h.Exec(&add{c: c, delta: 1})
	h.MarkSaved()
	h.Exec(&add{c: c, delta: 1})
	h.Exec(&add{c: c, delta: 1})
	h.Undo()
	h.Undo()
	if h.Dirty() {
		t.Fatal("trimmed history lost the saved state")
	}
}

func TestSeekWalksSteps(t *testing.T) {
	c := &counter{}
	h := New(nil)
	for _, d := range []int{1, 2, 4} {
		h.Exec(&add{c: c, delta: d})
	}
	h.Undo()
	if got := h.Steps(nil); len(got) != 3 || h.Cursor() != 2 {
		t.Fatalf("steps=%v cursor=%d", got, h.Cursor())
	}
	if err := h.Seek(0); err != nil || c.value != 0 || h.Cursor() != 0 {
		t.Fatalf("seek 0: value=%d err=%v", c.value, err)
	}
	if err := h.Seek(3); err != nil || c.value != 7 {
		t.Fatalf("seek 3: value=%d err=%v", c.value, err)
	}
	if err := h.Seek(99); err != nil || h.Cursor() != 3 {
		t.Fatal("seek past the end must clamp")
	}
	h.SetLocked("locked")
	if err := h.Seek(1); err == nil || c.value != 7 {
		t.Fatal("seek must refuse a locked history")
	}
	h.SetLocked("")
	tx := h.Begin("open")
	if err := h.Seek(1); err == nil {
		t.Fatal("seek must refuse an open transaction")
	}
	tx.Abort()
}

func TestWalkSkipsUndone(t *testing.T) {
	c := &counter{}
	h := New(nil)
	a, b := &add{c: c, delta: 1}, &add{c: c, delta: 2}
	h.Exec(a)
	h.Exec(b)
	h.Undo()
	var seen []Command
	h.Walk(func(cmd Command) { seen = append(seen, cmd) })
	if len(seen) != 1 || seen[0] != a {
		t.Fatalf("walk saw %d commands", len(seen))
	}
}

type externalProbe struct {
	value   *int
	prepare func() error
	undo    func() (bool, error)
	redo    func() (bool, error)
}

func (c *externalProbe) Label() string      { return "external" }
func (c *externalProbe) Do(Target) error    { *c.value = 1; return nil }
func (c *externalProbe) Undo(Target) error  { *c.value = 0; return nil }
func (c *externalProbe) Merge(Command) bool { return false }
func (c *externalProbe) PrepareUndo(Target) (func() (bool, error), error) {
	if c.prepare != nil {
		if err := c.prepare(); err != nil {
			return nil, err
		}
	}
	if c.undo != nil {
		return c.undo, nil
	}
	return func() (bool, error) { *c.value = 0; return true, nil }, nil
}
func (c *externalProbe) PrepareRedo(Target) (func() (bool, error), error) {
	if c.prepare != nil {
		if err := c.prepare(); err != nil {
			return nil, err
		}
	}
	if c.redo != nil {
		return c.redo, nil
	}
	return func() (bool, error) { *c.value = 1; return true, nil }, nil
}

func TestExternalTransitionPreservesCallbackHistory(t *testing.T) {
	for _, action := range []string{"undo", "redo"} {
		t.Run(action, func(t *testing.T) {
			var value int
			later := &counter{}
			h := New(nil)
			c := &externalProbe{value: &value}
			if err := h.Exec(c); err != nil {
				t.Fatal(err)
			}
			if action == "redo" {
				if err := h.Undo(); err != nil {
					t.Fatal(err)
				}
			}
			callback := func() (bool, error) {
				if action == "undo" {
					value = 0
				} else {
					value = 1
				}
				if err := h.Undo(); err == nil {
					t.Error("nested Undo was allowed during publication")
				}
				if err := h.Exec(&add{c: later, delta: 7}); err != nil {
					t.Fatal(err)
				}
				return true, errors.New("later callback work")
			}
			if action == "undo" {
				c.undo = callback
			} else {
				c.redo = callback
			}
			var err error
			if action == "undo" {
				err = h.Undo()
			} else {
				err = h.Redo()
			}
			label, _ := h.Top()
			if err == nil || later.value != 7 || label != "add" || h.CanRedo() {
				t.Fatalf("later work reordered or lost: err=%v later=%d top=%q redo=%v", err, later.value, label, h.CanRedo())
			}
			if err := h.Undo(); err != nil || later.value != 0 {
				t.Fatalf("cannot undo later work independently: %v, value=%d", err, later.value)
			}
		})
	}
}

func TestExternalTransitionRefusesBeforePublication(t *testing.T) {
	for _, action := range []string{"undo", "redo"} {
		t.Run(action, func(t *testing.T) {
			var value int
			h := New(nil)
			c := &externalProbe{value: &value}
			if err := h.Exec(c); err != nil {
				t.Fatal(err)
			}
			if action == "redo" {
				if err := h.Undo(); err != nil {
					t.Fatal(err)
				}
			}
			fail := func() (bool, error) { return false, errors.New("not published") }
			if action == "undo" {
				c.undo = fail
				if err := h.Undo(); err == nil || !h.CanUndo() || h.CanRedo() || value != 1 {
					t.Fatal("failed Undo changed the history or value", err, value)
				}
			} else {
				c.redo = fail
				if err := h.Redo(); err == nil || h.CanUndo() || !h.CanRedo() || value != 0 {
					t.Fatal("failed Redo changed the history or value", err, value)
				}
			}
		})
	}
}

func TestExternalTransitionRejectsChangedPreparation(t *testing.T) {
	var value int
	h := New(nil)
	c := &externalProbe{value: &value}
	if err := h.Exec(c); err != nil {
		t.Fatal(err)
	}
	later := &counter{}
	c.prepare = func() error { return h.Exec(&add{c: later, delta: 4}) }
	if err := h.Undo(); err == nil || value != 1 || later.value != 4 {
		t.Fatal("preparation published a stale transition or lost later work", err, value, later.value)
	}
	if label, _ := h.Top(); label != "add" {
		t.Fatal("later work is not the latest history step", label)
	}
}

func TestExternalTransitionRejectsGroupedEntries(t *testing.T) {
	for _, direction := range []string{"undo", "redo"} {
		for _, operation := range []string{"step", "seek"} {
			for position := 0; position < 3; position++ {
				t.Run(fmt.Sprintf("%s/%s/%d", direction, operation, position), func(t *testing.T) {
					var value int
					first, second := &counter{}, &counter{}
					if direction == "undo" {
						value, first.value, second.value = 1, 10, 20
					}
					wantValue, wantFirst, wantSecond := value, first.value, second.value
					c := &externalProbe{value: &value, prepare: func() error {
						t.Error("a grouped transition must not be prepared")
						return nil
					}}
					cmds := []Command{&add{c: first, delta: 10}, &add{c: second, delta: 20}}
					cmds = append(cmds, nil)
					copy(cmds[position+1:], cmds[position:])
					cmds[position] = c
					h := New(nil)
					h.seq = 1
					e := entry{label: "legacy group", cmds: cmds, seq: 1}
					if direction == "undo" {
						h.undo = []entry{e}
					} else {
						h.redo = []entry{e}
					}
					h.MarkSaved()
					version := h.Version()
					notifications := 0
					h.Subscribe(func() { notifications++ })
					var err error
					if operation == "seek" {
						if direction == "undo" {
							err = h.Seek(0)
						} else {
							err = h.Seek(1)
						}
					} else if direction == "undo" {
						err = h.Undo()
					} else {
						err = h.Redo()
					}
					if err == nil || value != wantValue || first.value != wantFirst || second.value != wantSecond {
						t.Fatalf("group changed: err=%v external=%d peers=%d,%d", err, value, first.value, second.value)
					}
					if h.CanUndo() != (direction == "undo") || h.CanRedo() != (direction == "redo") || h.Version() != version || h.Dirty() || notifications != 0 {
						t.Fatalf("history changed: undo=%v redo=%v version=%d dirty=%v notifications=%d", h.CanUndo(), h.CanRedo(), h.Version(), h.Dirty(), notifications)
					}
				})
			}
		}
	}
}

func TestOrdinaryGroupedEntryStillUndoesAndRedoes(t *testing.T) {
	first, second := &counter{}, &counter{}
	h := New(nil)
	tx := h.Begin("group")
	if err := tx.Exec(&add{c: first, delta: 10}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(&add{c: second, delta: 20}); err != nil {
		t.Fatal(err)
	}
	tx.Commit()
	if err := h.Undo(); err != nil || first.value != 0 || second.value != 0 {
		t.Fatalf("undo: err=%v peers=%d,%d", err, first.value, second.value)
	}
	if err := h.Redo(); err != nil || first.value != 10 || second.value != 20 {
		t.Fatalf("redo: err=%v peers=%d,%d", err, first.value, second.value)
	}
}

func TestExternalApplyPreservesRedoOnFailedWrite(t *testing.T) {
	h := New(nil)
	var count counter
	if err := h.Exec(&add{c: &count, delta: 3}); err != nil {
		t.Fatal(err)
	}
	h.MarkSaved()
	if err := h.Undo(); err != nil {
		t.Fatal(err)
	}
	c := &externalProbe{redo: func() (bool, error) { return false, errors.New("stale source") }}
	if err := h.ExecTransition(c); err == nil {
		t.Fatal("failed write accepted")
	}
	if h.Cursor() != 0 || !h.CanRedo() {
		t.Fatal("failed write consumed previous redo")
	}
	if err := h.Redo(); err != nil || h.Dirty() || count.value != 3 {
		t.Fatalf("saved branch lost: %v", err)
	}
}

func TestExternalApplyInstallsHistoryBeforeImportCallback(t *testing.T) {
	h := New(nil)
	var count counter
	c := &externalProbe{redo: func() (bool, error) {
		if h.Cursor() != 1 || h.Undo() == nil {
			t.Fatal("external edit unavailable or reentrant undo allowed")
		}
		return true, h.Exec(&add{c: &count, delta: 1})
	}}
	if err := h.ExecTransition(c); err != nil {
		t.Fatal(err)
	}
	if err := h.Undo(); err != nil || h.Cursor() != 1 || count.value != 0 {
		t.Fatalf("lost callback edit: %v", err)
	}
}

func TestLinkedEntriesNeverAdvanceOneHistory(t *testing.T) {
	a, b := New(nil), New(nil)
	x, y := &counter{}, &counter{}
	tx := []*Transaction{a.Begin("both"), b.Begin("both")}
	for i, v := range []*counter{x, y} {
		if err := tx[i].Exec(&add{c: v, delta: 4}); err != nil {
			t.Fatal(err)
		}
	}
	fail := false
	if err := CommitLinked(tx, func(back bool) error {
		if fail {
			return errors.New("disk conflict")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Exec(&add{c: y, delta: 2}); err != nil {
		t.Fatal(err)
	}
	if err := a.Undo(); err == nil || x.value != 4 || y.value != 6 {
		t.Fatal("overwrote newer step", err)
	}
	if err := b.Undo(); err != nil {
		t.Fatal(err)
	}
	fail = true
	if err := a.Undo(); err == nil || x.value != 4 || y.value != 4 || !a.CanUndo() || !b.CanUndo() {
		t.Fatal("failed callback moved a cursor", err)
	}
	fail = false
	if err := b.Undo(); err != nil || x.value != 0 || y.value != 0 || a.Dirty() || b.Dirty() {
		t.Fatal(err)
	}
	if err := a.Redo(); err != nil || x.value != 4 || y.value != 4 || !b.CanRedo() {
		t.Fatal(err)
	}
}
