package pipeline

import (
	"os"
	"testing"
	"time"
)

type controlledWatcher struct{ change func([]Change) }

func (w *controlledWatcher) Start(_ string, _ []string, _ time.Duration, fn func([]Change)) (func(), error) {
	w.change = fn
	return func() {}, nil
}

func TestWatchQueuedPublication(t *testing.T) {
	project := newProject(t)
	const (
		a = "assets/line.txt"
		b = "assets/other.txt"
	)
	path := write(t, project, a, "first")
	write(t, project, b, "second")
	p := openPipeline(t, project, &fakeImporter{version: 1})
	if _, _, err := p.Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ImportAll(); err != nil {
		t.Fatal(err)
	}
	id, _ := p.Lookup(a)
	other, _ := p.Lookup(b)
	w := new(controlledWatcher)
	p.SetWatcher(w)
	jobs := make(chan func(), 4)
	var shown []*Batch
	stop, err := p.WatchOnMain(time.Millisecond, func(job func()) { jobs <- job }, func(b *Batch) { shown = append(shown, b) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	pending := func(changes ...Change) func() {
		t.Helper()
		w.change(changes)
		select {
		case fn := <-jobs:
			return fn
		case <-time.After(4 * time.Second):
			t.Fatal("missing import")
			return nil
		}
	}
	write(t, project, a, "slow")
	write(t, project, b, "keep")
	old := pending(Change{Path: a}, Change{Path: b})
	write(t, project, a, "fast")
	next := pending(Change{Path: a})
	p.mu.Lock()
	next()
	p.mu.Unlock()
	if len(shown) != 0 {
		t.Fatal("published while another import was in flight")
	}
	select {
	case deliver := <-jobs:
		deliver()
	case <-time.After(time.Second):
		t.Fatal("busy queue lost update")
	}
	old()
	if len(shown) != 2 || len(shown[0].Imported) != 1 || shown[0].Imported[0].ID != id || len(shown[1].Imported) != 1 || shown[1].Imported[0].ID != other {
		t.Fatalf("delayed import rolled over current state: %d publications", len(shown))
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	removed := pending(Change{Path: a, Kind: ChangeRemove})
	write(t, project, a, "back")
	pending(Change{Path: a})()
	removed()
	if len(shown) != 3 || len(shown[2].Imported) != 1 || shown[2].Imported[0].ID != id {
		t.Fatal("late remove undid recreation")
	}
	write(t, project, a, "last")
	late := pending(Change{Path: a})
	stop()
	late()
	if len(shown) != 3 {
		t.Fatal("notification survived closing")
	}
}
