package references

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/project"
)

func newReferencePanel(t *testing.T) *Panel {
	t.Helper()
	pr, err := project.Create(t.TempDir(), "References", false)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := pipeline.Open(pr, pipeline.NewImporterRegistry(), log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pl.Close)
	return New(Deps{Pipeline: pl, Refs: refs.New(&context.Editor{Project: pr, Pipeline: pl})})
}

func TestFollowRestoresView(t *testing.T) {
	p := newReferencePanel(t)
	prev := navigation{target: ids.AssetID{Lo: 3}, filter: "all", outgoing: true, scroll: 71}
	p.navigation = prev
	p.inspect(ids.AssetID{Lo: 8})
	if p.target.Lo != 8 || p.scroll != 0 || !p.outgoing || p.filter != "" {
		t.Fatal(p.navigation)
	}
	p.filter, p.scroll, p.outgoing = "something", 84, false
	p.previous()
	if p.navigation != prev || len(p.back) != 0 {
		t.Fatal(p.navigation)
	}
}

func TestFileDependenciesClearsIncomingFilter(t *testing.T) {
	p := newReferencePanel(t)
	id := ids.AssetID{Lo: 3}
	p.Show(id, nil)
	p.filter, p.scroll = "room", 33
	p.ShowMatchingDependencies(id, "rooms/")
	if p.filter != "rooms/" || !p.outgoing || p.target != id || p.scroll != 0 {
		t.Fatal(p.navigation)
	}
	p.ShowDependencies(id)
	if p.target != id || !p.outgoing || len(p.deleting) > 0 || p.scroll != 0 || p.filter != "" {
		t.Fatal(p.navigation)
	}
}

func TestReportRoundTripRetainsReferenceView(t *testing.T) {
	p := newReferencePanel(t)
	id := ids.AssetID{Lo: 3}
	p.Show(id, nil)
	p.filter, p.scroll, p.outgoing = "Repairs", 55, true
	prev := p.navigation
	p.Show(id, nil)
	if p.navigation != prev {
		t.Fatal("lost filter on return from build report", p.navigation)
	}
	p.Show(id, []ids.AssetID{id})
	if p.outgoing || p.filter != "" || p.scroll != 0 || len(p.deleting) != 1 {
		t.Fatal("delete preview inherited a filtered set of references")
	}
	p.Show(id, nil)
	if len(p.deleting) != 0 {
		t.Fatal("delete mode survived a normal reference lookup")
	}
}

type scriptRevision uint64

func (r *scriptRevision) ScriptRevision() (uint64, bool) { return uint64(*r), true }
func (r *scriptRevision) PrefabLinks() []refs.ScriptLink { return nil }

func TestLatePageAfterUndo(t *testing.T) {
	p := newReferencePanel(t)
	var publish func()
	p.d.Tasks = tasks.New(tasks.Deps{Submit: func(fn func()) { fn() }, OnMain: func(fn func()) { publish = fn }})
	revision := scriptRevision(1)
	p.d.Refs.Scripts = &revision
	p.target = ids.AssetID{Lo: 20}
	p.version = p.d.Refs.Refresh()
	p.hits = []refs.Hit{{Pending: true}}
	h := &p.hits[0]
	h.Ref.Path = "assets/scene.aescene"
	name := p.d.Pipeline.Abs(h.Ref.Path)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(fmt.Sprintf("scene version=1 { sprite=asset(\"%s\") }\n", p.target)), 0600); err != nil {
		t.Fatal(err)
	}
	p.resolveNext(0)
	p.d.Tasks.Tick()
	if publish == nil {
		t.Fatal("no page prepared")
	}
	revision++
	p.d.Refs.Refresh()
	revision++
	publish()
	if !h.Pending || h.Err != nil || len(h.Places) != 0 || p.lookup != nil || len(p.rows) != 0 {
		t.Fatal("old page published after the source changed and reverted", h)
	}
	p.version = p.d.Refs.Refresh()
	p.resolveNext(0)
	p.d.Tasks.Tick()
	publish()
	if h.Pending || h.Err != nil || len(h.Places) != 1 || len(p.rows) != 2 {
		t.Fatal("new page missing", h)
	}
}

func TestIncomingPages(t *testing.T) {
	p := newReferencePanel(t)
	var commit func()
	q := tasks.New(tasks.Deps{Submit: func(fn func()) { fn() }, OnMain: func(fn func()) { commit = fn }})
	p.d.Tasks = q
	p.target = ids.AssetID{Lo: 20}
	p.version = p.d.Refs.Refresh()
	p.filter = "sprite"
	const name = "assets/scene.aescene"
	abs := p.d.Pipeline.Abs(name)
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf("scene version=1 { sprite=asset(\"%s\") }\n", p.target.String())
	if err := os.WriteFile(abs, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	for range 81 {
		h := refs.Hit{Pending: true}
		h.Ref.Path = name
		p.hits = append(p.hits, h)
	}
	p.resolveNext(0)
	q.Tick()
	if commit == nil || len(p.rows) != 0 {
		t.Fatal("published before editor tick")
	}
	commit()
	if len(p.rows) != 80 || p.hits[0].Err != nil || !p.hits[40].Pending {
		t.Fatal("bad first page", len(p.rows), p.hits[0].Err)
	}
	q.Tick()
	p.inspect(ids.AssetID{Lo: 12})
	commit()
	if len(p.rows) != 0 || p.lookup != nil || q.Busy() {
		t.Fatal("stale publication")
	}
	h := refs.Hit{Pending: true}
	h.Ref.Path = "../outside.aescene"
	p.hits = []refs.Hit{h}
	p.resolveNext(0)
	q.Tick()
	commit()
	if p.hits[0].Err == nil || p.hits[0].Pending || p.lookup != nil {
		t.Fatal("missing read error")
	}
	p.hits[0] = h
	p.resolveNext(0)
	q.CancelAll()
	q.Tick()
	if p.issue == nil || p.lookup != nil || q.Busy() {
		t.Fatal("no cancellation")
	}
	p.resolveNext(0)
	q.Tick()
	p.Close()
	commit()
	if p.lookup != nil || q.Busy() {
		t.Fatal("work after close")
	}
}

func TestReferenceCycleRestoresAncestor(t *testing.T) {
	p := newReferencePanel(t)
	a, b, c := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}, ids.AssetID{Lo: 3}
	p.ShowDependencies(a)
	p.inspect(b)
	p.filter, p.scroll = "relay", 32
	previous := p.navigation
	for range 100 {
		p.inspect(c)
		if p.ancestor(b) != 1 {
			t.Fatal("missing backlink")
		}
		p.inspect(b)
		if p.navigation != previous || len(p.back) != 1 {
			t.Fatal("cycle expanded", p.navigation, len(p.back))
		}
	}
	p.previous()
	if p.target != a || len(p.back) != 0 {
		t.Fatal("lost origin")
	}
	p.inspect(b)
	p.outgoing = false
	if p.ancestor(a) != -1 {
		t.Fatal("inverse relationship is not a cycle")
	}
}
