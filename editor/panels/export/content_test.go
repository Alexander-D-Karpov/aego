package export

import (
	"context"
	"strings"
	"testing"

	dialog "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/tasks"
)

type cacheFixture struct {
	v       services.ContentVersion
	removed string
}

func (f *cacheFixture) ContentUsage(context.Context, string) (services.ContentUsage, error) {
	return services.ContentUsage{Total: "1 MB", Removable: "1 MB", Versions: []services.ContentVersion{f.v}}, nil
}
func (f *cacheFixture) PinContent(_ context.Context, _, _ string, keep bool) error {
	f.v.Pinned = keep
	return nil
}
func (f *cacheFixture) RemoveContent(_ context.Context, _, name string) error {
	f.removed = name
	return nil
}

func TestPackageManager(t *testing.T) {
	invoke := func(f func()) { f() }
	queue := tasks.New(tasks.Deps{Submit: invoke, OnMain: invoke, Workers: 1})
	var q dialog.Question
	p := New(Deps{Tasks: queue, Ask: func(question dialog.Question) { q = question }})
	store := &cacheFixture{v: services.ContentVersion{Name: strings.Repeat("b", 64), Size: "1 MB", Keep: "current"}}
	p.inspectStore(store, "store", nil)
	queue.Tick()
	q.Submit(q.Values)
	if len(q.Choices[0]) != 2 {
		t.Fatal("current version removal offered")
	}
	q.Submit(q.Choices[0][1:2])
	queue.Tick()
	if !store.v.Pinned {
		t.Fatal("did not pin")
	}
	store.v.Keep = "pinned"
	p.versionActions(store, "store", store.v)
	q.Submit(q.Choices[0][1:2])
	queue.Tick()
	if store.v.Pinned {
		t.Fatal("did not unpin")
	}
	store.v.Keep = ""
	p.versionActions(store, "store", store.v)
	q.Submit(q.Choices[0][2:])
	if !q.SafeChoice || !strings.Contains(q.Message, store.v.Name) {
		t.Fatal("missing version confirmation")
	}
	q.Then(1)
	queue.Tick()
	if store.removed != "" {
		t.Fatal("removed on cancel")
	}
	q.Then(0)
	queue.Tick()
	if store.removed != store.v.Name {
		t.Fatal("wrong version")
	}
}
